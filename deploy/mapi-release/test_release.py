import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
from types import SimpleNamespace

spec = importlib.util.spec_from_file_location('release', Path(__file__).with_name('release.py'))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)


class ReleaseTests(unittest.TestCase):
    def test_proxy_switch_keeps_unrelated_configuration(self):
        text = 'location / { proxy_pass http://127.0.0.1:48081; proxy_read_timeout 3600s; }'
        changed = m.replace_upstream(text, 48081, 48082)
        self.assertEqual(m.replace_upstream(changed, 48082, 48081), text)
        with self.assertRaises(m.ReleaseError):
            m.replace_upstream(text + text, 48081, 48082)

    def test_stream_tuning_is_idempotent(self):
        text = 'location / {\n proxy_pass http://127.0.0.1:48081;\n proxy_read_timeout 60s;\n}\n'
        tuned = m.tune_proxy(text)
        self.assertEqual(m.tune_proxy(tuned), tuned)
        self.assertIn('proxy_buffering off;', tuned)
        self.assertIn('proxy_read_timeout 3600s;', tuned)
        self.assertEqual(tuned.count('proxy_read_timeout'), 1)

    def test_only_image_is_replaced_in_env(self):
        self.assertEqual(m.update_env('APP_IMAGE=old\nOTHER=keep\n', 'sha256:new'), 'APP_IMAGE=sha256:new\nOTHER=keep\n')
        with self.assertRaises(m.ReleaseError):
            m.update_env('OTHER=keep', 'new')

    def test_retiring_connections_are_never_forced_closed(self):
        with tempfile.TemporaryDirectory() as path:
            release = m.Release({'state_dir': path})
            release.state = {'retiring': [{'container':'old','workers':['2:100']}]}
            with patch.object(release, 'workers', return_value=['2:100']), patch.object(release, 'docker') as docker:
                release.reap(wait=0)
                docker.assert_called_once_with('update','--restart=no','old')
                self.assertEqual(len(release.state['retiring']), 1)
            with patch.object(release, 'workers', return_value=['2:200']), patch.object(release, 'docker') as docker:
                release.reap(wait=0)
                self.assertEqual([c.args for c in docker.call_args_list], [('update','--restart=no','old'),('stop','--timeout','660','old')])
                self.assertEqual(release.state['retiring'], [])
            release.lock.close()

    def test_migrations_require_unchanged_history_and_reviewed_additions(self):
        with tempfile.TemporaryDirectory() as path:
            root = Path(path)
            release = m.Release({'state_dir': str(root/'state'), 'postgres': 'isolated'})
            sql = root/'sql'
            sql.mkdir()
            (sql/'001.sql').write_text('SELECT 1;\n')
            rows = ('001.sql|' + m.sha(b'SELECT 1;') + '\n').encode()
            with patch.object(release, 'docker', return_value=SimpleNamespace(stdout=rows)):
                self.assertEqual(release.migration_check(sql, False), [])
                (sql/'002.sql').write_text('SELECT 2;')
                with self.assertRaises(m.ReleaseError):
                    release.migration_check(sql, False)
                self.assertEqual(release.migration_check(sql, True), ['002.sql'])
                (sql/'001.sql').write_text('SELECT 9;')
                with self.assertRaises(m.ReleaseError):
                    release.migration_check(sql, True)
            release.lock.close()

    def test_exclusive_site_lock(self):
        with tempfile.TemporaryDirectory() as path:
            release = m.Release({'state_dir': path})
            with self.assertRaises(m.ReleaseError):
                m.Release({'state_dir': path})
            release.lock.close()


    def test_headed_worker_assets_require_display_runtime_and_change_bundle(self):
        with tempfile.TemporaryDirectory() as path:
            root = Path(path)
            source = root/'worker'
            source.mkdir()
            for name in ['package.json','package-lock.json','worker.mjs','workspace.mjs','headed-browser.mjs']:
                (source/name).write_text('{}' if name.endswith('.json') else 'export {}')
            release = m.Release({'state_dir':str(root/'state')})
            release.state = {'active':'synthetic'}
            def docker(*args, **kwargs):
                if 'sha256sum' in args:
                    return SimpleNamespace(stdout=(m.sha(b'{}')+'  manifest').encode(),returncode=0)
                return SimpleNamespace(stdout=b'',returncode=0)
            with patch.object(release,'docker',side_effect=docker), patch.object(release,'inspect',return_value={'Config':{'Env':[]}}):
                before = release.worker_payload(source)
                self.assertIn('headed-browser.mjs',before['files'])
                (source/'headed-browser.mjs').write_text('export const changed = true')
                after = release.worker_payload(source)
                self.assertNotEqual(before['id'],after['id'])
            with patch.object(release,'docker',return_value=SimpleNamespace(stdout=(m.sha(b'{}')+'  manifest').encode(),returncode=1)), patch.object(release,'inspect',return_value={'Config':{'Env':[]}}):
                with self.assertRaises(m.ReleaseError):
                    release.worker_payload(source)
            release.lock.close()


if __name__ == '__main__':
    unittest.main()
