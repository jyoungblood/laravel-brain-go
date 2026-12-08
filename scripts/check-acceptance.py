#!/usr/bin/env python3
"""Fail completion while independently discovered regressions remain open."""
import argparse
import json
import pathlib
import re
import sys
from go_test_results import passing_tests
from vitest_results import passing_tests as passing_vitest_tests

ROOT = pathlib.Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser()
parser.add_argument('--results', action='append', default=[], metavar='STAGE=JSONL')
parser.add_argument('--vitest-results', action='append', default=[], metavar='STAGE=JSON')
args = parser.parse_args()


def fail(message):
    print('NOT COMPLETE: ' + message, file=sys.stderr)
    raise SystemExit(1)


passed = {}
runners = {}
for argument, runner in [(value, 'go') for value in args.results] + [(value, 'vitest') for value in args.vitest_results]:
    stage, separator, filename = argument.partition('=')
    if not separator or not stage or not filename:
        fail('results must be STAGE=JSONL')
    if stage in passed:
        fail('duplicate evidence stage ' + stage)
    try:
        passed[stage] = passing_tests(filename) if runner == 'go' else passing_vitest_tests(filename, ROOT)
        runners[stage] = runner
    except ValueError as error:
        fail(str(error))
    if not passed[stage]:
        fail(f'{stage}: no passing test evidence')

manifest = json.loads((ROOT / 'docs/acceptance.json').read_text())
if not manifest.get('regressions'):
    fail('regression acceptance inventory is empty')
seen = set()
for item in manifest['regressions']:
    if item['id'] in seen:
        fail('duplicate regression ' + item['id'])
    seen.add(item['id'])
    if item['status'] != 'resolved':
        fail(item['id'] + ' remains open: ' + item['behavior'])
    if not item.get('review') or not item.get('tests'):
        fail(item['id'] + ' lacks independent review or executable tests')
    for test in item['tests']:
        source = ROOT / test['source']
        name = test['name']
        runner = test.get('runner', 'go')
        if runner not in ('go', 'vitest'):
            fail(item['id'] + ': unknown test runner ' + runner)
        if not source.is_file() or runner == 'go' and not re.search(r'func\s+' + re.escape(name) + r'\s*\(\s*\w+\s+\*testing\.T\s*\)', source.read_text()):
            fail(item['id'] + ': missing test ' + name)
        stage = test['stage']
        if stage not in passed:
            fail(item['id'] + ': missing current-run evidence for ' + stage)
        if runners[stage] != runner:
            fail(item['id'] + ': evidence runner mismatch for ' + stage)
        required = test['package'] + '.' + name if runner == 'go' else test['source'] + '::' + name
        if required not in passed[stage]:
            fail(item['id'] + ': test did not pass: ' + name)
print(f'Acceptance: {len(seen)} independently reviewed regressions passed their required current-run tests.')
