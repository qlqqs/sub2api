#!/usr/bin/env python3
"""Build a local scheduling controller package using the repository Go toolchain."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import zipfile

parser = argparse.ArgumentParser()
parser.add_argument('--output', type=Path, required=True)
parser.add_argument('--signing-key', type=Path)
parser.add_argument('--key-id', default='pool-tier-scheduler-v1')
args = parser.parse_args()
root = Path(__file__).resolve().parents[2]
with tempfile.TemporaryDirectory(prefix='tier-scheduler-') as temporary:
    binary = Path(temporary) / 'tier-scheduler'
    subprocess.run(['go', 'build', '-trimpath', '-o', str(binary), './cmd/tier-scheduler'], cwd=root / 'backend', env={**os.environ, 'CGO_ENABLED': '0'}, check=True)
    platform = subprocess.check_output(['go', 'env', 'GOOS', 'GOARCH'], cwd=root / 'backend', text=True).split()
    runtime = f'runtimes/{platform[0]}-{platform[1]}/tier-scheduler'
    files = {
        runtime: binary.read_bytes(),
        'ui/index.html': '<!doctype html><html lang="zh"><meta charset="utf-8"><title>分层调度</title><body><p>请使用支持分层调度控制能力的 Pool 宿主打开配置页。配置界面复用宿主现有组件。</p></body></html>'.encode(),
    }
    manifest = {
        'schema_version': 1, 'id': 'pool.tier-scheduler', 'name': '分层调度控制', 'version': '0.2.0',
        'description': '按分组和层级调度账号，结合数学检测、额度和首字延迟选择候选账号。',
        'author': 'Pool',
        'requires': {'sub2api': '=0.2.33', 'tested_sub2api_versions': ['0.2.33'], 'recommended_sub2api_version': '0.2.33', 'plugin_protocol': 1, 'transport_api': 1, 'ui_bridge': 1},
        'capabilities': [{'id': 'openai.oauth.scheduling_control.v1', 'platform': 'openai', 'account_type': 'oauth'}],
        'runtimes': {f'{platform[0]}-{platform[1]}': {'path': runtime}},
        'ui': {'entrypoint': 'ui/index.html'},
        'files': {name: hashlib.sha256(data).hexdigest() for name, data in files.items()},
    }
    manifest_raw = json.dumps(manifest, ensure_ascii=False, separators=(',', ':')).encode()
    signature = None
    if args.signing_key:
        import base64
        from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
        key = Ed25519PrivateKey.from_private_bytes(args.signing_key.read_bytes())
        signature = {'algorithm': 'ed25519', 'key_id': args.key_id, 'signature': base64.b64encode(key.sign(manifest_raw)).decode()}
    args.output.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(args.output, 'w', zipfile.ZIP_DEFLATED) as package:
        package.writestr('manifest.json', manifest_raw)
        if signature:
            package.writestr('signature.json', json.dumps(signature))
        for name, data in files.items():
            package.writestr(name, data)
print(args.output.resolve())
