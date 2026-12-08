#!/usr/bin/env python3
"""Exercise an installed standalone binary from outside its source checkout."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import urllib.request
import urllib.parse


def require(condition, message):
    if not condition:
        raise SystemExit(message)


repo = Path(__file__).resolve().parent.parent
binary = Path(sys.argv[1] if len(sys.argv) > 1 else repo / 'artifacts/laravel-brain').resolve()
with tempfile.TemporaryDirectory(prefix='brain-go-package-') as work:
    project = Path(work) / 'app'
    shutil.copytree(repo / 'fixtures/laravel', project)
    common = ['--project', str(project)]
    def run(*args):
        return subprocess.run([str(binary), *args], cwd=work, check=True, text=True, capture_output=True)
    require('Laravel Brain' in run('--help').stdout, "Verification failed: 'Laravel Brain' in run('--help').stdout")
    run('scan', *common)
    manifest = json.loads(run('status', *common).stdout)
    require(manifest['totalRoutes'] >= 7, "Verification failed: manifest['totalRoutes'] >= 7")
    require(run('export-context', *common, '--route', '/orders').stdout.startswith('# '), "Verification failed: run('export-context', *common, '--route', '/orders').stdout.startswith('# ')")
    run('generate-rules', *common, '--target', 'agents', '--dry-run')
    require(not (project / 'AGENTS.md').exists(), "Verification failed: not (project / 'AGENTS.md').exists()")
    run('generate-rules', *common, '--target', 'agents')
    require('Go' in (project / 'AGENTS.md').read_text(), "Verification failed: 'Go' in (project / 'AGENTS.md').read_text()")
    process = subprocess.Popen([str(binary), 'serve', *common, '--port', '0'], cwd=work, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    try:
        # serve prints its URL only after scanning and binding the listener.
        line = process.stdout.readline().strip()
        require(line.startswith('Open http://127.0.0.1:'), line)
        base = line.removeprefix('Open ')
        def get(path):
            with urllib.request.urlopen(base + path, timeout=10) as response:
                require(response.status == 200, 'Verification failed: response.status == 200')
                return response.read()
        html = get('').decode()
        require('<div id="root"' in html, 'Verification failed: \'<div id="root"\' in html')
        import re
        asset = re.search(r'src="([^\"]+\.js)"', html)
        require(asset, 'embedded viewer has no JS entrypoint')
        asset_path = asset[1].removeprefix('/_laravel-brain/')
        require(len(get(asset_path)) > 10000, 'Verification failed: len(get(asset_path)) > 10000')
        live = json.loads(get('.graph-manifest.json'))
        require(live['totalRoutes'] == manifest['totalRoutes'], "Verification failed: live['totalRoutes'] == manifest['totalRoutes']")
        graph = json.loads(get('graph.json'))
        require(graph['nodes'] and graph['edges'], "Verification failed: graph['nodes'] and graph['edges']")
        source = next(n['data']['file'] for n in graph['nodes'] if n.get('data', {}).get('file', '').endswith('.go'))
        require('package ' in json.loads(get('api/source?path=' + urllib.parse.quote(source)))['content'], "Verification failed: 'package ' in json.loads(get('api/source?path=' + urllib.parse.quote(source)))['content']")
        for tab in live['tabs']:
            payload = json.loads(get('.graph-' + tab['id'] + '.json'))
            require(isinstance(payload['nodes'], list) and isinstance(payload['edges'], list), "Verification failed: isinstance(payload['nodes'], list) and isinstance(payload['edges'], list)")
    finally:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(timeout=5)
    require(process.returncode == 0, 'Verification failed: process.returncode == 0')
print('Standalone package: embedded viewer, all tabs, source, context, CLI and rules passed outside checkout')
