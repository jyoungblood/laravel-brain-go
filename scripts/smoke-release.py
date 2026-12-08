#!/usr/bin/env python3
"""Exercise the installed Brain server against the fresh release app."""
import hashlib
import json
from pathlib import Path
import re
import select
import shutil
import subprocess
import sys
import tempfile
import urllib.parse
import urllib.request

def require(condition, message):
    if not condition:
        raise SystemExit(message)


repo = Path(__file__).resolve().parent.parent
binary = Path(sys.argv[1]).resolve()
with tempfile.TemporaryDirectory(prefix='brain-release-') as work:
    project = Path(work) / 'app'
    shutil.copytree(repo / 'fixtures/release-app', project,
                    ignore=shutil.ignore_patterns('node_modules', '.brain', 'storage'))
    def hashes():
        return {str(path.relative_to(project)): hashlib.sha256(path.read_bytes()).hexdigest()
                for path in project.rglob('*') if path.is_file()}
    before = hashes()
    store = Path(work) / 'snapshot.json'
    common = ['--project', str(project), '--store', str(store)]
    def run(*args):
        result = subprocess.run([str(binary), *args, *common], cwd=work,
                                capture_output=True, text=True, timeout=30)
        require(result.returncode == 0, f'{args[0]} failed: {result.stderr}')
        return result
    run('scan', '--full')
    context = run('export-context', '--route', 'POST /api/tickets').stdout
    require('/api/tickets' in context and 'Ticket' in context, 'CLI context lost the ticket route')
    run('generate-rules', '--target', 'agents', '--dry-run')
    process = subprocess.Popen([str(binary), 'serve', *common, '--port', '0'],
                               cwd=work, text=True, stdout=subprocess.PIPE,
                               stderr=subprocess.PIPE)
    try:
        require(select.select([process.stdout], [], [], 30)[0], 'server startup timed out')
        line = process.stdout.readline().strip()
        require(line.startswith('Open http://127.0.0.1:'), f'server failed to start: {line}')
        base = line.removeprefix('Open ')
        def get(path):
            with urllib.request.urlopen(base + path, timeout=10) as response:
                require(response.status == 200, f'HTTP failed: {path}')
                return response.read()
        html = get('').decode()
        entry = re.search(r'src="([^\"]+\.js)"', html)
        require(entry and '<div id="root"' in html, 'embedded viewer missing')
        require(len(get(entry[1].removeprefix('/_laravel-brain/'))) > 10000, 'viewer bundle missing')
        manifest = json.loads(get('.graph-manifest.json'))
        require(manifest['totalRoutes'] == 13, 'fresh app route count changed')
        for tab in manifest['tabs']:
            graph = json.loads(get('.graph-' + tab['id'] + '.json'))
            require(isinstance(graph['nodes'], list) and isinstance(graph['edges'], list), f'invalid tab: {tab}')
        source = json.loads(get('api/source?' + urllib.parse.urlencode({'path': 'actions/tickets.go'})))
        require(source['content'] == (project / 'actions/tickets.go').read_text(), 'source content mismatch')
        flow = json.loads(get('api/method-flow?' + urllib.parse.urlencode({
            'fqcn': 'app/jobs.RecordTicket', 'method': 'Handle'})))
        require(flow['flowSteps'], 'job method flow missing')
        context = get('api/context?' + urllib.parse.urlencode({'nodeId': 'route::POST::/api/tickets'})).decode()
        require('OpenTicket' in context and 'POST /api/tickets' in context, 'HTTP context lost its selected route/action')
    finally:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(timeout=5)
    require(process.returncode == 0, 'server did not shut down cleanly')
    require(hashes() == before, 'Brain changed the application files')
print('Fresh-app package check: viewer/assets, every tab, source, method flow, '
      'context, rules dry-run, clean shutdown and unchanged application passed.')
