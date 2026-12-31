"""Docker integration test using synthetic servers. No account login or model calls."""
import concurrent.futures
import json
import os
from pathlib import Path
import subprocess
import shutil
import threading
import time
import urllib.request

import yaml

root = Path('/tmp/mapi-release-tests')
script = Path(__file__).with_name('release.py').resolve()
helper = 'local/sub2api-pool:0.2.33-native-f816c84d3149'
proxy_image = '1panel/openresty:1.31.8.1-2-1-noble'
root.mkdir(exist_ok=True)


def docker(*args):
    return subprocess.run(['docker', *args], capture_output=True, check=True).stdout


def release(*args, success=True):
    result = subprocess.run(['python3', str(script), '--profile', str(root/'profile.json'), *args], capture_output=True)
    (root/('command-' + args[0] + '.log')).write_bytes(result.stdout + result.stderr)
    if (result.returncode == 0) != success:
        raise AssertionError(result.stderr.decode() + result.stdout.decode())
    return result


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
url = 'http://127.0.0.1:16880'


def get(path='/health'):
    with opener.open(url+path, timeout=40) as response:
        return response.read().decode()


def wait_ready():
    for _ in range(100):
        try:
            if get() in ['v1','v2']:
                return
        except Exception:
            pass
        time.sleep(.1)
    raise AssertionError('fixture unavailable')


try:
    if (root/'state').exists():
        shutil.rmtree(root/'state')
    for version in ['v1','v2','broken']:
        subprocess.run(['go','build','-p','2','-ldflags','-s -w -X main.version='+version,'-o',str(root/version),'./cmd/release-fixture'], cwd=script.parents[2]/'backend', env={**os.environ,'CGO_ENABLED':'0'}, check=True)
        context = root/(version+'-image')
        context.mkdir(exist_ok=True)
        (context/'sub2api').write_bytes((root/version).read_bytes())
        (context/'Dockerfile').write_text('FROM '+helper+'\nCOPY --chown=sub2api:sub2api --chmod=755 sub2api /app/sub2api\n')
        docker('build','-t','local/mapi-release-fixture:'+version,str(context))
    deployment=root/'deploy'
    deployment.mkdir(exist_ok=True)
    (deployment/'data').mkdir(exist_ok=True)
    (deployment/'.env').write_text('APP_IMAGE=local/mapi-release-fixture:v1\n')
    compose={'services':{'app':{'image':'${APP_IMAGE}','container_name':'mapi-release-fixture','ports':['127.0.0.1:16881:8080'],'volumes':['./data:/app/data'],'restart':'unless-stopped'}}}
    (deployment/'docker-compose.yml').write_text(yaml.safe_dump(compose))
    nginx=root/'nginx'
    nginx.mkdir(exist_ok=True)
    (nginx/'nginx.conf').write_text('''worker_processes 1;
pid /tmp/release-nginx.pid;
events {worker_connections 256;}
http { access_log off; server {listen 16880;
 location / {
  proxy_pass http://127.0.0.1:16881;
  proxy_http_version 1.1;
  proxy_set_header Upgrade $http_upgrade;
  proxy_set_header Connection $http_connection;
 }
}}
''')
    profile={'state_dir':str(root/'state'),'deployment_dir':str(deployment),'helper_image':helper,'initial_container':'mapi-release-fixture','initial_service':'app','ports':[16881,16882],'project':'mapi-release-fixture','nginx':'mapi-release-proxy','nginx_config':'/etc/release-nginx/nginx.conf','proxy_file':'/etc/release-nginx/nginx.conf','domain':'fixture.invalid','edge_health':url+'/health','image_prefix':'local/mapi-release-fixture','health_timeout':12}
    (root/'profile.json').write_text(json.dumps(profile))
    docker('run','-d','--name','mapi-release-fixture','--label','com.docker.compose.project=mapi-release-fixture','--label','com.docker.compose.service=app','-p','127.0.0.1:16881:8080','-v',str(deployment/'data')+':/app/data','local/mapi-release-fixture:v1')
    docker('run','-d','--name','mapi-release-proxy','--network','host','-v',str(nginx)+':/etc/release-nginx','--entrypoint','/usr/local/openresty/nginx/sbin/nginx',proxy_image,'-c','/etc/release-nginx/nginx.conf','-g','daemon off;')
    worker=root/'worker-source'
    worker.mkdir(exist_ok=True)
    for filename in ['package.json','package-lock.json']:
        (worker/filename).write_bytes((script.parents[2]/'tools/oauth-import'/filename).read_bytes())
    (worker/'worker.mjs').write_text("import {pathToFileURL} from 'node:url'; import {marker} from './workspace.mjs'; if(import.meta.url===pathToFileURL(process.argv[1]).href)process.stdout.write(marker)\n")
    (worker/'workspace.mjs').write_text("export const marker='worker-v2'\n")
    wait_ready()
    release('init','--tune-proxy')
    stop=threading.Event()
    failures=[]
    successes=[]
    def requests():
        while not stop.is_set():
            try:
                successes.append(get())
            except Exception as e:
                failures.append(type(e).__name__)
            time.sleep(.03)
    monitor=threading.Thread(target=requests)
    monitor.start()
    with concurrent.futures.ThreadPoolExecutor() as pool:
        stream=pool.submit(get,'/stream')
        time.sleep(.5)
        release('hot','--binary',str(root/'v2'),'--oauth-worker-dir',str(worker))
        assert docker('exec','mapi-release-fixture','node','/app/oauth-import/worker.mjs')==b'worker-v2'
        image=json.loads((root/'state/state.json').read_text())['image']
        assert docker('run','--rm','--network','none','--entrypoint','node',image,'/app/oauth-import/worker.mjs')==b'worker-v2'
        assert not stream.done(), 'stream must still be in flight at the switch'
        text=stream.result()
        assert 'data: DONE' in text and text.count('data: v1-')==80
        assert get()=='v2'
        stream=pool.submit(get,'/stream')
        time.sleep(.5)
        release('bluegreen','--image','local/mapi-release-fixture:v1','--wait','0')
        state=json.loads((root/'state/state.json').read_text())
        assert state['retiring'], 'old stream should retain its container'
        assert json.loads(docker('inspect','mapi-release-fixture'))[0]['State']['Running']
        text=stream.result()
        assert 'data: DONE' in text and text.count('data: v2-')==80
        release('reap','--wait','15')
        assert not json.loads((root/'state/state.json').read_text())['retiring']
        assert get()=='v1'
        # An invalid replacement must leave traffic on the previous healthy server.
        active=json.loads((root/'state/state.json').read_text())['active']
        worker_before=docker('exec',active,'sha256sum','/app/oauth-import/worker.mjs')
        (worker/'workspace.mjs').write_text("export const marker='worker-broken'\n")
        release('hot','--binary',str(root/'broken'),'--oauth-worker-dir',str(worker),success=False)
        assert docker('exec',active,'sha256sum','/app/oauth-import/worker.mjs')==worker_before
        assert get()=='v1'
        release('bluegreen','--image','local/mapi-release-fixture:broken','--wait','0',success=False)
        assert get()=='v1'
        # A subsequent successful switch can reuse the retired slot.
        release('bluegreen','--image','local/mapi-release-fixture:v2','--wait','15')
        assert get()=='v2'
    stop.set()
    monitor.join()
    assert not failures, failures
    (root/'result.json').write_text(json.dumps({'requests':len(successes),'failures':len(failures),'hot_stream_complete':True,'bluegreen_stream_complete':True,'failed_replacements_rolled_back':True,'worker_assets_persisted_and_rolled_back':True}))
    print((root/'result.json').read_text())
finally:
    if 'stop' in globals():
        stop.set()
        monitor.join(timeout=5)
    for name in ['mapi-release-fixture','mapi-release-fixture-green','mapi-release-proxy']:
        subprocess.run(['docker','rm','-f',name],capture_output=True)
