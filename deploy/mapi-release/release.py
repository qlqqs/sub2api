#!/usr/bin/env python3
"""MAPI process reload and container blue-green deployment. Run in the docker group."""
import argparse
import copy
import fcntl
import grp
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import sys
import subprocess
import tempfile
import time
import uuid

import yaml


class ReleaseError(RuntimeError):
    pass


class ReleaseBusy(ReleaseError):
    pass


def sha(data):
    return hashlib.sha256(data).hexdigest()


def atomic(path, data):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, name = tempfile.mkstemp(prefix='.release-', dir=path.parent)
    try:
        os.fchmod(fd, 0o600)
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
        os.replace(name, path)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def update_env(text, image):
    lines = text.splitlines()
    if sum(line.startswith('APP_IMAGE=') for line in lines) != 1:
        raise ReleaseError('APP_IMAGE must occur exactly once in deployment .env')
    return '\n'.join('APP_IMAGE=' + image if line.startswith('APP_IMAGE=') else line for line in lines) + '\n'


def replace_upstream(text, old, new):
    pattern = rf'(proxy_pass\s+http://127\.0\.0\.1:){old}(\s*;)'
    result, count = re.subn(pattern, lambda m: m[1] + str(new) + m[2], text)
    if count != 1:
        raise ReleaseError('Expected exactly one active upstream in the site proxy configuration')
    return result


def tune_proxy(text):
    # Preserve every unrelated directive and location.
    if text.count('proxy_pass ') != 1:
        raise ReleaseError('Proxy tuning requires a single application location')
    for name, value in [('proxy_buffering', 'off'), ('proxy_read_timeout', '3600s'), ('proxy_send_timeout', '3600s')]:
        pattern = rf'(?m)^(\s*){name}\s+[^;]+;'
        if re.search(pattern, text):
            text = re.sub(pattern, lambda m: m[1] + name + ' ' + value + ';', text)
        else:
            text = re.sub(r'(proxy_pass\s+[^;]+;)', r'\1\n    ' + name + ' ' + value + ';', text, count=1)
    return text


class Release:
    def __init__(self, profile):
        self.p = profile
        self.root = Path(profile['state_dir'])
        self.root.mkdir(parents=True, exist_ok=True)
        self.root.chmod(0o700)
        self.lock = (self.root / 'lock').open('a')
        try:
            fcntl.flock(self.lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            self.lock.close()
            raise ReleaseBusy('Another deployment for this site is running') from None
        self.log = None
        self.state_path = self.root / 'state.json'
        self.state = json.loads(self.state_path.read_text()) if self.state_path.exists() else None

    def docker(self, *args, data=None, check=True):
        result = subprocess.run(['docker', *args], input=data, capture_output=True)
        if self.log:
            with self.log.open('ab') as log:
                log.write(result.stdout + result.stderr)
        if check and result.returncode:
            raise ReleaseError('Docker operation failed. Private operation log contains the details.')
        return result

    def inspect(self, name, kind='container'):
        return json.loads(self.docker(kind, 'inspect', name).stdout)[0]

    def files(self, values=None, names=None):
        # Deployment files can contain secrets. Transfer them on stdin only.
        script = r'''const fs=require('fs');let input='';process.stdin.on('data',x=>input+=x);process.stdin.on('end',()=>{const q=JSON.parse(input),out={};for(const name of (q.names||Object.keys(q.values))){if(!/^[a-zA-Z0-9_.-]+$/.test(name))throw Error('invalid filename');const path='/deployment/'+name;if(q.values){const tmp=path+'.release-next';const stat=fs.existsSync(path)?fs.statSync(path):null;fs.writeFileSync(tmp,q.values[name],{mode:0o600});if(stat)fs.chownSync(tmp,stat.uid,stat.gid);fs.renameSync(tmp,path);}else out[name]=fs.readFileSync(path,'utf8');}process.stdout.write(JSON.stringify(out));});'''
        result = self.docker('run', '--rm', '-i', '--network', 'none', '--read-only', '--mount',
                             'type=bind,src=' + self.p['deployment_dir'] + ',dst=/deployment' + (',readonly' if values is None else ''),
                             '--entrypoint', 'node', self.p['helper_image'], '-e', script,
                             data=json.dumps({'names': names, 'values': values}).encode())
        return json.loads(result.stdout)

    def proxy(self, text=None):
        script = r'''import os,sys,tempfile
p=sys.argv[1]
if len(sys.argv)==2: sys.stdout.write(open(p).read())
else:
 s=os.stat(p);fd,t=tempfile.mkstemp(prefix='.release-',dir=os.path.dirname(p))
 with os.fdopen(fd,'w') as f:f.write(sys.stdin.read())
 os.chmod(t,s.st_mode & 0o777);os.chown(t,s.st_uid,s.st_gid);os.replace(t,p)
'''
        args = ['exec', '-i', self.p['nginx'], 'python3', '-c', script, self.p['proxy_file']]
        if text is not None:
            args.append('write')
        return self.docker(*args, data=None if text is None else text.encode()).stdout.decode()

    def workers(self):
        script = r'''import glob,json
out=[]
for p in glob.glob('/proc/[0-9]*'):
 try:
  cmd=open(p+'/cmdline','rb').read()
  if b'nginx: worker process' in cmd: out.append(p.split('/')[-1]+':'+open(p+'/stat').read().rsplit(')',1)[1].split()[19])
 except (OSError,IndexError): pass
print(json.dumps(out))'''
        return json.loads(self.docker('exec', self.p['nginx'], 'python3', '-c', script).stdout)

    def nginx(self, *args):
        options = ['-c', self.p['nginx_config']] if self.p.get('nginx_config') else []
        return self.docker('exec', self.p['nginx'], 'nginx', *options, *args)

    def reload_proxy(self, text):
        before = self.proxy()
        workers = self.workers()
        self.proxy(text)
        try:
            self.nginx('-t')
            self.nginx('-s', 'reload')
        except Exception:
            self.proxy(before)
            self.nginx('-t')
            raise
        return workers

    def health(self, port=None):
        if port is not None:
            url = f'http://127.0.0.1:{port}/health'
            args = []
        else:
            url = self.p.get('edge_health', 'https://' + self.p['domain'] + '/health')
            args = ['--resolve', self.p['domain'] + ':443:127.0.0.1'] if url.startswith('https:') else []
        result = subprocess.run(['curl', '--noproxy', '*', '--silent', '--show-error', '--max-time', '4',
                                 '-D', '-', '-o', '/dev/null', *args, url], capture_output=True)
        if result.returncode:
            return None
        headers = result.stdout.decode(errors='replace')
        codes = re.findall(r'^HTTP/\S+ (\d+)', headers, re.M)
        if not codes or codes[-1] != '200':
            return None
        boot = re.search(r'^x-sub2api-boot-id:\s*(\S+)', headers, re.I | re.M)
        return boot[1] if boot else ''

    def wait_health(self, port=None, expected=None, different=None, timeout=None, binary=None):
        deadline = time.monotonic() + (timeout or self.p.get('health_timeout', 90))
        stable = 0
        while time.monotonic() < deadline:
            boot = self.health(port)
            binary_ok = binary is None or self.ready_digest(binary[0]) == binary[1]
            if boot and binary_ok and (expected is None or boot == expected) and (different is None or boot != different):
                stable += 1
                if stable >= 3:
                    return boot
            else:
                stable = 0
            time.sleep(0.3)
        raise ReleaseError('Replacement did not pass health and process identity checks')

    def ready_digest(self, name):
        since = str(getattr(self, 'journal', {}).get('started', int(time.time()) - 120))
        result = subprocess.run(['docker', 'logs', '--since', since, name], capture_output=True)
        text = (result.stdout + result.stderr).decode(errors='replace')
        pids = re.findall(r'(?:Worker|green worker) \(pid=(\d+),[^\n]*?is READY', text)
        if not pids:
            return None
        result = self.docker('exec', '-u', 'sub2api', name, 'sha256sum', '/proc/' + pids[-1] + '/exe', check=False)
        return result.stdout.decode().split()[0] if result.returncode == 0 else None

    def save_state(self):
        atomic(self.state_path, json.dumps(self.state, indent=2).encode())

    def begin(self, mode):
        if not self.state:
            raise ReleaseError('Register this site with init first')
        if (self.root / 'pending.json').exists():
            raise ReleaseError('An interrupted deployment needs recover before another release')
        active = self.inspect(self.state['active'])
        if active['Id'] != self.state['container_id'] or not active['State']['Running']:
            raise ReleaseError('Active container changed outside this release workflow')
        self.wait_health(self.state['port'])
        self.nginx('-t')
        folder = self.root / ('release-' + time.strftime('%Y%m%d-%H%M%S') + '-' + uuid.uuid4().hex[:6])
        folder.mkdir(mode=0o700)
        self.log = folder / 'operations.log'
        self.log.touch(mode=0o600)
        # Avoid logging successful reads of files or container inspect output.
        self.log = None
        files = self.files(names=['.env', 'docker-compose.yml'])
        for name, text in files.items():
            atomic(folder / (name + '.before'), text.encode())
        atomic(folder / 'proxy.before', self.proxy().encode())
        atomic(folder / 'state.before.json', json.dumps(self.state).encode())
        self.log = folder / 'operations.log'
        if self.p.get('postgres'):
            result = subprocess.run(
                ['docker', 'exec', self.p['postgres'], 'sh', '-c', 'exec pg_dump -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"'], capture_output=True)
            if result.returncode:
                raise ReleaseError('Database backup failed')
            atomic(folder / 'database.before.dump', result.stdout)
        self.journal = {'started': int(time.time()) - 2, 'mode': mode, 'folder': str(folder), 'phase': 'prepared', 'before': self.state.copy()}
        self.write_journal()
        return folder, files

    def write_journal(self):
        atomic(self.root / 'pending.json', json.dumps(self.journal).encode())

    def finish(self):
        atomic(Path(self.journal['folder']) / 'result.json', json.dumps(self.state, indent=2).encode())
        (self.root / 'pending.json').unlink()

    def init(self, tune=False):
        if self.state:
            raise ReleaseError('Site already registered')
        name = self.p['initial_container']
        active = self.inspect(name)
        files = self.files(names=['.env', 'docker-compose.yml'])
        image = next(line.split('=', 1)[1] for line in files['.env'].splitlines() if line.startswith('APP_IMAGE='))
        pinned = self.inspect(image, 'image')['Id']
        image_digest = self.docker('run', '--rm', '--network', 'none', '--read-only', '--entrypoint', 'sha256sum', pinned, '/app/sub2api').stdout.split()[0]
        live_digest = self.docker('exec', name, 'sha256sum', '/app/sub2api').stdout.split()[0]
        if image_digest != live_digest:
            raise ReleaseError('Persistent image and running binary differ. Reconcile the image before registration.')
        self.wait_health(self.p['ports'][0])
        self.state = {'active': name, 'service': self.p['initial_service'], 'port': self.p['ports'][0],
                      'image': pinned, 'container_id': active['Id'], 'retiring': []}
        if tune:
            backup = self.root / 'proxy.before-init'
            atomic(backup, self.proxy().encode())
            tuned = tune_proxy(backup.read_text())
            if tuned != backup.read_text():
                self.reload_proxy(tuned)
        try:
            self.wait_health(expected=self.health(self.state['port']))
        except Exception:
            if tune:
                self.reload_proxy(backup.read_text())
            raise
        self.save_state()
        print('Site registered. Current application version is retained.')

    def migration_check(self, directory, reviewed):
        if not self.p.get('postgres'):
            return
        if directory is None:
            raise ReleaseError('Provide the SQL migration directory packaged with this candidate')
        query = b'SELECT filename,checksum FROM schema_migrations ORDER BY filename;'
        rows = self.docker('exec', '-i', self.p['postgres'], 'sh', '-c',
                           'exec psql -XAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"', data=query).stdout.decode()
        source = {p.name: sha(p.read_bytes().strip()) for p in Path(directory).glob('*.sql')}
        applied = dict(line.split('|', 1) for line in rows.splitlines())
        if any(source.get(name) != checksum for name, checksum in applied.items()):
            raise ReleaseError('Candidate is missing an applied migration or changes its checksum')
        pending = sorted(set(source) - set(applied))
        if pending and not reviewed:
            raise ReleaseError('New SQL migrations need backward-compatibility review before overlapping versions: ' + ', '.join(pending))
        return pending

    def compose(self, filename, *args):
        self.docker('run', '--rm', '--network', 'none', '--read-only', '--mount',
                    'type=bind,src=/usr/libexec/docker/cli-plugins/docker-compose,dst=/usr/local/bin/docker-compose,readonly',
                    '--mount', 'type=bind,src=/var/run/docker.sock,dst=/var/run/docker.sock', '--mount',
                    'type=bind,src=' + self.p['deployment_dir'] + ',dst=' + self.p['deployment_dir'] + ',readonly',
                    '--entrypoint', '/usr/local/bin/docker-compose', self.p['helper_image'],
                    '--project-directory', self.p['deployment_dir'], '-p', self.p['project'], '-f',
                    self.p['deployment_dir'] + '/' + filename, *args)

    def replace_binary(self, name, path):
        self.docker('cp', str(path), name + ':/app/.sub2api-release-next')
        self.docker('exec', name, 'chown', 'sub2api:sub2api', '/app/.sub2api-release-next')
        self.docker('exec', name, 'chmod', '755', '/app/.sub2api-release-next')
        result = self.docker('exec', '-u', 'sub2api', name, '/app/.sub2api-release-next', '-graceful-check')
        if not result.stdout.strip().endswith(b'sub2api-graceful-v1'):
            raise ReleaseError('Candidate does not support supervised reload')
        self.docker('exec', name, 'mv', '/app/.sub2api-release-next', '/app/sub2api')

    def worker_payload(self, directory):
        root = Path(directory).resolve()
        name = self.state['active']
        for manifest in ['package.json', 'package-lock.json']:
            expected = sha((root / manifest).read_bytes())
            current = self.docker('exec', name, 'sha256sum', '/app/oauth-import/' + manifest).stdout.decode().split()[0]
            if current != expected:
                raise ReleaseError('OAuth dependencies changed. Use a complete image and bluegreen for this release.')
        info = self.inspect(name)
        env = dict(v.split('=', 1) for v in info['Config'].get('Env', []) if '=' in v)
        if env.get('OAUTH_IMPORT_WORKER', '/app/oauth-import/worker.mjs') != '/app/oauth-import/worker.mjs':
            raise ReleaseError('OAuth worker uses a custom path that this asset publisher does not manage')
        if (root / 'headed-browser.mjs').exists():
            display = self.docker('exec', name, 'sh', '-c', 'command -v Xvfb >/dev/null && command -v xauth >/dev/null', check=False)
            if display.returncode:
                raise ReleaseError('Headed OAuth requires Xvfb and xauth. Use bluegreen with the complete runtime image.')
        paths = [root / 'worker.mjs']
        for module in ['workspace.mjs', 'headed-browser.mjs']:
            if (root / module).exists():
                paths.append(root / module)
        if (root / 'vendor').exists():
            paths.extend(p for p in (root / 'vendor').rglob('*') if p.is_file())
        files = {}
        for path in paths:
            if path.is_symlink() or not path.resolve().is_relative_to(root):
                raise ReleaseError('OAuth asset must be a regular file inside its source directory')
            files[path.relative_to(root).as_posix()] = path.read_bytes()
        digest = sha(json.dumps({k: sha(v) for k, v in sorted(files.items())}, sort_keys=True).encode())
        launcher = ("import { fileURLToPath } from 'node:url'\n"
                    "const target = new URL('./releases/" + digest + "/worker.mjs', import.meta.url)\n"
                    "process.argv[1] = fileURLToPath(target)\nawait import(target.href)\n").encode()
        return {'id': digest, 'files': files, 'launcher': launcher}

    def copy_worker_launcher(self, name, source):
        temporary = '/app/oauth-import/.worker-release-next.mjs'
        self.docker('cp', str(source), name + ':' + temporary)
        self.docker('exec', name, 'chown', 'sub2api:sub2api', temporary)
        self.docker('exec', name, 'chmod', '644', temporary)
        self.docker('exec', name, 'mv', temporary, '/app/oauth-import/worker.mjs')

    def prepare_worker_files(self, folder, payload):
        for name, data in payload['files'].items():
            path = folder / 'oauth-bundle' / name
            atomic(path, data)
            path.chmod(0o644)
        for path in (folder / 'oauth-bundle').rglob('*'):
            if path.is_dir():
                path.chmod(0o755)
        (folder / 'oauth-bundle').chmod(0o755)
        atomic(folder / 'worker-launcher.mjs', payload['launcher'])
        return ('COPY --chown=sub2api:sub2api oauth-bundle/ /app/oauth-import/releases/' + payload['id'] + '/\n'
                'COPY --chown=sub2api:sub2api --chmod=644 worker-launcher.mjs /app/oauth-import/worker.mjs\n')

    def stage_worker(self, folder, payload):
        name = self.state['active']
        self.docker('cp', name + ':/app/oauth-import/worker.mjs', str(folder / 'worker.before.mjs'))
        destination = '/app/oauth-import/releases/' + payload['id']
        self.docker('exec', name, 'mkdir', '-p', destination)
        self.docker('cp', str(folder / 'oauth-bundle') + '/.', name + ':' + destination)
        self.docker('exec', name, 'chown', '-R', 'sub2api:sub2api', destination)
        self.docker('exec', name, 'chmod', '-R', 'a+rX', destination)
        self.docker('exec', '-u', 'sub2api', name, 'node', '--check', destination + '/worker.mjs')
        self.journal['worker_changed'] = True
        self.write_journal()
        self.copy_worker_launcher(name, folder / 'worker-launcher.mjs')

    def hot(self, binary, migrations=None, reviewed=False, worker_dir=None):
        self.migration_check(migrations, reviewed)
        path = Path(binary).resolve()
        name = self.state['active']
        current = self.docker('exec', name, 'sha256sum', '/app/sub2api').stdout.decode().split()[0]
        payload = self.worker_payload(worker_dir) if worker_dir else None
        same_worker = payload is None or self.docker('exec', name, 'sha256sum', '/app/oauth-import/worker.mjs').stdout.decode().split()[0] == sha(payload['launcher'])
        if sha(path.read_bytes()) == current and same_worker:
            print('Binary is already active. No process was reloaded.')
            return
        folder, files = self.begin('hot')
        try:
            self.docker('cp', name + ':/app/sub2api', str(folder / 'sub2api.before'))
            atomic(folder / 'sub2api', path.read_bytes())
            base_tag = self.p['image_prefix'] + ':base-' + self.state['image'].split(':')[-1][:16]
            self.docker('tag', self.state['image'], base_tag)
            extra = self.prepare_worker_files(folder, payload) if payload else ''
            atomic(folder / 'Dockerfile', ('FROM ' + base_tag + '\nCOPY --chown=sub2api:sub2api --chmod=755 sub2api /app/sub2api\n' + extra).encode())
            atomic(folder / '.dockerignore', b'*\n!Dockerfile\n!sub2api\n!oauth-bundle/\n!oauth-bundle/**\n!worker-launcher.mjs\n')
            tag = self.p['image_prefix'] + ':hot-' + sha(path.read_bytes() + (payload['launcher'] if payload else b''))[:16]
            self.docker('build', '-t', tag, str(folder))
            image = self.inspect(tag, 'image')['Id']
            old_boot = self.health(self.state['port'])
            self.journal.update(phase='reloading', image=image, old_boot=old_boot)
            self.write_journal()
            if payload:
                self.stage_worker(folder, payload)
            self.replace_binary(name, folder / 'sub2api')
            self.docker('kill', '--signal=HUP', name)
            new_boot = self.wait_health(self.state['port'], different=old_boot, binary=(name, sha(path.read_bytes())))
            self.wait_health(expected=new_boot)
            self.journal['phase'] = 'persisting'
            self.write_journal()
            config = yaml.safe_load(files['docker-compose.yml'])
            config['services'][self.state['service']]['image'] = image
            self.files(values={'.env': update_env(files['.env'], image), 'docker-compose.yml': yaml.safe_dump(config, sort_keys=False)})
            self.state['image'] = image
            self.save_state()
            self.finish()
            print('Hot update completed. The container was retained and retiring requests may finish.')
        except BaseException:
            self.recover()
            raise

    def bluegreen(self, image, migrations=None, reviewed=False, wait=60):
        self.migration_check(migrations, reviewed)
        self.reap(wait=0)
        if self.state['retiring']:
            raise ReleaseError('A previous container still owns draining connections. Its slot cannot be reused yet.')
        image = self.inspect(image, 'image')['Id']
        folder, files = self.begin('bluegreen')
        old = self.state.copy()
        port = next(p for p in self.p['ports'] if p != old['port'])
        slot = self.p['initial_container'] if port == self.p['ports'][0] else self.p['initial_container'] + '-green'
        service = self.p['initial_service'] if port == self.p['ports'][0] else self.p['initial_service'] + '-green'
        self.journal.update(candidate=slot, candidate_service=service, candidate_port=port, image=image)
        self.write_journal()
        try:
            existing = self.docker('container', 'inspect', slot, check=False)
            if existing.returncode == 0:
                record = json.loads(existing.stdout)[0]
                labels = record['Config'].get('Labels') or {}
                if record['State']['Running'] or labels.get('com.docker.compose.project') != self.p['project']:
                    raise ReleaseError('Inactive slot is occupied by a running or unrelated container')
                # Only a stopped container in this same Compose project is removed.
                # Its persistent mounts and pinned rollback image are retained.
                self.docker('rm', slot)
            config = yaml.safe_load(files['docker-compose.yml'])
            candidate = copy.deepcopy(config['services'][old['service']])
            candidate.update(image=image, container_name=slot, ports=[f'127.0.0.1:{port}:8080'], restart='unless-stopped')
            candidate.pop('profiles', None)
            # Keep the retired image pinned, even when APP_IMAGE changes later.
            config['services'][old['service']]['image'] = old['image']
            config['services'][old['service']]['profiles'] = ['retired']
            config['services'][service] = candidate
            next_text = yaml.safe_dump(config, sort_keys=False)
            self.files(values={'release.next.yml': next_text})
            self.compose('release.next.yml', 'config', '--quiet')
            self.journal['phase'] = 'starting'
            self.write_journal()
            self.compose('release.next.yml', 'up', '-d', '--no-deps', '--pull', 'never', '--force-recreate', service)
            boot = self.wait_health(port)
            self.journal.update(phase='switching', workers=self.workers())
            self.write_journal()
            workers = self.reload_proxy(replace_upstream(self.proxy(), old['port'], port))
            self.journal['workers'] = workers
            self.write_journal()
            self.wait_health(expected=boot)
            self.journal['phase'] = 'persisting'
            self.write_journal()
            self.files(values={'.env': update_env(files['.env'], image), 'docker-compose.yml': next_text})
            self.state = {'active': slot, 'service': service, 'port': port, 'image': image,
                          'container_id': self.inspect(slot)['Id'],
                          'retiring': [{'container': old['active'], 'workers': workers}]}
            self.save_state()
            self.finish()
        except BaseException:
            self.recover()
            raise
        self.reap(wait)
        print('Container switch completed. Connections still draining retain their previous container.')

    def reap(self, wait=60):
        if (self.root / 'pending.json').exists():
            return
        if not self.state:
            return
        deadline = time.monotonic() + wait
        while self.state['retiring']:
            live = set(self.workers())
            pending = []
            for item in self.state['retiring']:
                # Retired services must not reappear after a Docker/host restart.
                self.docker('update', '--restart=no', item['container'])
                if live.intersection(item['workers']):
                    pending.append(item)
                    continue
                # No old proxy worker can still forward to this container.
                self.docker('stop', '--timeout', '660', item['container'])
            self.state['retiring'] = pending
            self.save_state()
            if not pending or time.monotonic() >= deadline:
                break
            time.sleep(1)

    def recover(self):
        pending = self.root / 'pending.json'
        if not pending.exists():
            return
        j = json.loads(pending.read_text())
        self.journal = j
        self.journal['started'] = int(time.time()) - 2
        folder = Path(j['folder'])
        old = j['before']
        self.log = folder / 'operations.log'
        if j.get('worker_changed'):
            self.copy_worker_launcher(old['active'], folder / 'worker.before.mjs')
        if j['mode'] == 'hot' and j['phase'] in ['reloading', 'persisting']:
            boot = self.health(old['port'])
            self.replace_binary(old['active'], folder / 'sub2api.before')
            if boot != j.get('old_boot'):
                self.docker('kill', '--signal=HUP', old['active'])
                self.wait_health(old['port'], different=boot, binary=(old['active'], sha((folder / 'sub2api.before').read_bytes())))
            else:
                # Cancel a replacement that could still become READY by explicitly
                # requesting the restored binary, then verify the service is available.
                self.docker('kill', '--signal=HUP', old['active'])
                self.wait_health(old['port'], binary=(old['active'], sha((folder / 'sub2api.before').read_bytes())))
        if j['mode'] == 'bluegreen' and j['phase'] in ['switching', 'persisting']:
            workers = self.reload_proxy((folder / 'proxy.before').read_text())
            self.wait_health(expected=self.health(old['port']))
            old['retiring'] = [{'container': j['candidate'], 'workers': workers}]
        elif j['mode'] == 'bluegreen' and j['phase'] == 'starting':
            # The candidate has never been exposed through the site proxy.
            self.docker('stop', '--timeout', '660', j['candidate'], check=False)
        self.files(values={name: (folder / (name + '.before')).read_text() for name in ['.env', 'docker-compose.yml']})
        self.state = old
        self.save_state()
        atomic(folder / 'recovered', b'Previous application and deployment configuration restored. Database retained.\n')
        pending.unlink()
        print('Previous release restored. Database changes were retained.')


def main():
    docker_gid = grp.getgrnam('docker').gr_gid
    if os.geteuid() != 0 and docker_gid not in [os.getegid(), *os.getgroups()]:
        os.execvp('sg', ['sg', 'docker', '-c', shlex.join([sys.executable, str(Path(__file__).resolve()), *sys.argv[1:]])])
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--profile', required=True)
    commands = parser.add_subparsers(dest='command', required=True)
    init = commands.add_parser('init')
    init.add_argument('--tune-proxy', action='store_true')
    commands.add_parser('status')
    commands.add_parser('recover')
    reap = commands.add_parser('reap')
    reap.add_argument('--wait', type=int, default=60)
    for mode in ['hot', 'bluegreen']:
        p = commands.add_parser(mode)
        p.add_argument('--binary' if mode == 'hot' else '--image', required=True)
        if mode == 'hot':
            p.add_argument('--oauth-worker-dir')
        p.add_argument('--migrations')
        p.add_argument('--backward-compatible-migrations', action='store_true')
        if mode == 'bluegreen':
            p.add_argument('--wait', type=int, default=60)
    args = parser.parse_args()
    os.umask(0o077)
    release = Release(json.loads(Path(args.profile).read_text()))
    if args.command == 'init':
        release.init(args.tune_proxy)
    elif args.command == 'status':
        print(json.dumps(release.state, indent=2))
    elif args.command == 'recover':
        release.recover()
    elif args.command == 'reap':
        release.reap(args.wait)
    elif args.command == 'hot':
        release.hot(args.binary, args.migrations, args.backward_compatible_migrations, args.oauth_worker_dir)
    else:
        release.bluegreen(args.image, args.migrations, args.backward_compatible_migrations, args.wait)


if __name__ == '__main__':
    try:
        main()
    except ReleaseBusy as error:
        print(str(error), file=sys.stderr)
        raise SystemExit(75)
    except (ReleaseError, OSError, ValueError, KeyError) as error:
        print(str(error), file=__import__('sys').stderr)
        raise SystemExit(1)
