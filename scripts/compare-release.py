#!/usr/bin/env python3
"""Compare independent native inventories with a source-only Brain snapshot."""
import argparse
import json
from pathlib import Path
import shlex


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def compare(snapshot_path, runtime_path):
    snapshot = json.loads(Path(snapshot_path).read_text())
    runtime = json.loads(Path(runtime_path).read_text())
    nodes = {node['id']: node for node in snapshot['graph']['nodes']}
    edges = snapshot['graph']['edges']
    scanned = {
        (node['data']['method'], node['data']['uri']): node
        for node in nodes.values() if node['type'] == 'route'
    }
    expected = {}
    excluded = []
    for route in runtime['routes']:
        if not route['handler'].startswith('app/') and route['handler'] != 'health check':
            excluded.append({'uri': route['uri'], 'handler': route['handler']})
            continue
        methods = route['methods'] or ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']
        for method in methods:
            if method == 'HEAD':
                continue  # Brain records GET's native implicit HEAD as metadata.
            expected[(method, route['uri'])] = route
    require(expected, 'runtime inventory contains no application routes')
    require(set(expected) == set(scanned),
            f'route mismatch: missing={set(expected)-set(scanned)}, extra={set(scanned)-set(expected)}')
    for key, route in expected.items():
        node = scanned[key]
        require(node['data'].get('name', '') == route['name'], f'route name mismatch: {key}')
        if not route['methods']:
            require(node['data'].get('acceptsAnyMethod'), f'fallback lost arbitrary-method semantics: {key}')
        if 'HEAD' in route['methods']:
            require(node['data'].get('implicitHead'), f'implicit HEAD missing: {key}')
        if route['handler'] == 'health check':
            require(node['data'].get('frameworkGenerated'), 'health route lacks generated provenance')
            continue
        targets = [edge['target'] for edge in edges
                   if edge['source'] == node['id'] and edge['type'] == 'route-to-action']
        if '.func' in route['handler']:
            require(len(targets) == 1 and '.closure@' in targets[0], f'fallback handler missing: {key}')
        else:
            require(targets == ['fn::' + route['handler']], f'handler mismatch: {key}: {targets}')
    expected_schedules = {}
    for item in runtime['schedules']:
        command = shlex.split(item['command'])
        require(len(command) == 2 and command[0] == 'app', 'unexpected runtime schedule command')
        expected_schedules[command[1]] = (item['expression'], item['timezone'])
    scanned_schedules = {
        node['data']['name']: (node['data']['expression'], node['data']['timezone'])
        for node in nodes.values() if node['type'] == 'schedule'
    }
    require(expected_schedules and expected_schedules == scanned_schedules, 'schedule cadence/timezone mismatch')
    # Exclusions are an explicit pinned starter boundary, not a catch-all filter.
    require({item['uri'] for item in excluded} == {
        '/broadcasting/auth', '/api/{fallback...}',
        '/storage/private/local/{fallback...}', '/storage/{fallback...}',
    }, f'framework route boundary changed: {excluded}')
    print(f'Release comparison: {len(expected)} source/health route-method entries and '
          f'{len(expected_schedules)} schedules match native execution; '
          f'{len(excluded)} framework-owned routes explicitly outside source inventory.')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('snapshot')
    parser.add_argument('runtime')
    args = parser.parse_args()
    compare(args.snapshot, args.runtime)
