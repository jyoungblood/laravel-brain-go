#!/usr/bin/env python3
"""Exercise completion gates with controlled evidence, never editing live manifests."""
import ast
import json
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parent.parent


def events_for(tests):
    events = []
    packages = {}
    for package, name in sorted(tests):
        packages.setdefault(package, []).append(name)
    for package, names in packages.items():
        events.append({'Action': 'start', 'Package': package})
        for name in names:
            events.extend({'Action': action, 'Package': package, 'Test': name} for action in ('run', 'pass'))
        events.append({'Action': 'pass', 'Package': package})
    return events


class VerificationGates(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory(prefix='brain-gates-')
        cls.root = pathlib.Path(cls.temp.name)
        (cls.root / 'scripts').mkdir()
        (cls.root / 'docs').mkdir()
        for name in ('check-acceptance.py', 'check-parity.py', 'go_test_results.py', 'vitest_results.py', 'check-ui-fidelity.py'):
            shutil.copyfile(ROOT / 'scripts' / name, cls.root / 'scripts' / name)
        for source in (ROOT / 'docs').glob('*.json'):
            shutil.copyfile(source, cls.root / 'docs' / source.name)
        manifest = json.loads((cls.root / 'docs/acceptance.json').read_text())
        # Unfinished work may intentionally have no selected regressions yet.
        # The live manifest gate rejects it; this isolated fixture tests evidence.
        manifest['regressions'] = [item for item in manifest['regressions'] if item.get('tests')]
        cls.required = {}
        cls.vitest = {}
        sources = set()
        for item in manifest['regressions']:
            # Status review is tested separately; positive fixtures isolate test evidence.
            item.update(status='resolved', review='Isolated verification gate test fixture')
            for test in item['tests']:
                sources.add(test['source'])
                if test.get('runner', 'go') == 'vitest':
                    cls.vitest.setdefault(test['stage'], set()).add((test['source'], test['name']))
                else:
                    cls.required.setdefault(test['stage'], set()).add((test['package'], test['name']))
        cls.vitest.setdefault('frontend', set()).add(('frontend/tests/gate.test.tsx', 'required frontend check'))
        manifest['regressions'].append({'id': 'isolated-frontend', 'status': 'resolved', 'review': 'Test fixture', 'tests': [{'runner': 'vitest', 'stage': 'frontend', 'source': 'frontend/tests/gate.test.tsx', 'name': 'required frontend check'}]})
        (cls.root / 'docs/acceptance.json').write_text(json.dumps(manifest))
        acceptance_tests = set(cls.required['go'])
        parity_tests = set()
        module = 'github.com/jyoungblood/laravel-brain-go'
        for source in (cls.root / 'docs').glob('dispositions-*.json'):
            for row in json.loads(source.read_text()):
                if row.get('evidence'):
                    sources.add(row['evidence'])
                if row['status'] == 'covered':
                    package, name = row['test'].split('.', 1)
                    package = module if package == 'brain' else module + ('/cmd/laravel-brain' if package == 'laravel-brain' else '/' + package)
                    cls.required.setdefault('go', set()).add((package, name))
                    parity_tests.add((package, name))
        for name in sources:
            destination = cls.root / name
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, destination)
        synthetic = cls.root / 'frontend/tests/gate.test.tsx'
        synthetic.parent.mkdir(parents=True, exist_ok=True)
        synthetic.write_text("test('required frontend check', () => {})\n")
        cls.good = {stage: events_for(tests) for stage, tests in cls.required.items()}
        cls.test = sorted(acceptance_tests & parity_tests)[0]

    @classmethod
    def tearDownClass(cls):
        cls.temp.cleanup()

    def invoke(self, script, arguments, success):
        # Every positive/negative probe uses -O: no production guard may rely on assert.
        result = subprocess.run([sys.executable, '-O', str(self.root / 'scripts' / script), *arguments], text=True, capture_output=True)
        if success:
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        return result

    def evidence(self, changes=None):
        paths = {}
        for stage, original in self.good.items():
            events = changes.get(stage, original) if changes else original
            path = self.root / (stage + '.jsonl')
            path.write_text(''.join(json.dumps(event) + '\n' for event in events))
            paths[stage] = path
        return paths

    def check_both(self, changes=None, success=False):
        paths = self.evidence(changes)
        arguments = self.acceptance_arguments(paths)
        self.invoke('check-acceptance.py', arguments, success)
        self.invoke('check-parity.py', ['--require-complete', '--test-results', str(paths['go'])], success)

    def acceptance_arguments(self, paths):
        arguments = [value for stage, path in paths.items() for value in ('--results', stage + '=' + str(path))]
        for stage, tests in self.vitest.items():
            files = {}
            for source, name in sorted(tests):
                files.setdefault(source, []).append({'fullName': name, 'status': 'passed'})
            report = {'success': True, 'numTotalTests': len(tests), 'numPassedTests': len(tests), 'numFailedTests': 0, 'numPendingTests': 0, 'numTodoTests': 0, 'numFailedTestSuites': 0, 'numPendingTestSuites': 0, 'testResults': [{'name': str(self.root / source), 'status': 'passed', 'assertionResults': assertions} for source, assertions in files.items()]}
            path = self.root / (stage + '.json')
            path.write_text(json.dumps(report))
            arguments.extend(['--vitest-results', stage + '=' + str(path)])
        return arguments

    def test_complete_evidence_with_no_test_package_passes(self):
        extra = [{'Action': 'start', 'Package': 'app/no_tests'}, {'Action': 'skip', 'Package': 'app/no_tests'}]
        self.check_both({'go': self.good['go'] + extra}, success=True)
        path = self.root / 'no-tests.jsonl'
        path.write_text('\n'.join(json.dumps(row) for row in extra))
        self.invoke('go_test_results.py', [str(path)], True)

    def test_missing_required_test_fails(self):
        package, name = self.test
        rows = [row for row in self.good['go'] if (row.get('Package'), row.get('Test')) != (package, name)]
        self.check_both({'go': rows})

    def test_failed_or_skipped_test_fails_even_after_pass(self):
        package, name = self.test
        for action in ('fail', 'skip'):
            with self.subTest(action=action):
                self.check_both({'go': self.good['go'] + [{'Action': action, 'Package': package, 'Test': name}]})

    def test_package_failure_after_test_pass_fails(self):
        self.check_both({'go': self.good['go'] + [{'Action': 'fail', 'Package': self.test[0]}]})

    def test_truncated_package_completion_fails(self):
        rows = [row for row in self.good['go'] if not (row['Package'] == self.test[0] and row['Action'] == 'pass' and not row.get('Test'))]
        self.check_both({'go': rows})

    def test_unfinished_test_fails_even_when_package_claims_pass(self):
        rows = self.good['go'] + [{'Action': 'run', 'Package': self.test[0], 'Test': 'TestStillRunning'}]
        self.check_both({'go': rows})

    def test_a_new_incomplete_run_cannot_reuse_previous_package_pass(self):
        self.check_both({'go': self.good['go'] + [{'Action': 'start', 'Package': self.test[0]}]})

    def test_dotted_package_names_do_not_inherit_sibling_test_results(self):
        parent, sibling = 'example.test/lib', 'example.test/lib.test'
        extra = [{'Action': 'start', 'Package': parent}, {'Action': 'skip', 'Package': parent}]
        extra += events_for({(sibling, 'TestSibling')})
        self.check_both({'go': self.good['go'] + extra}, success=True)

    def test_test_pass_without_run_cannot_certify_evidence(self):
        package, name = self.test
        rows = [row for row in self.good['go'] if not (row.get('Package') == package and row.get('Test') == name and row['Action'] == 'run')]
        self.check_both({'go': rows})

    def test_completed_package_cannot_accept_later_test_events(self):
        package, name = self.test
        rows = self.good['go'] + [{'Action': action, 'Package': package, 'Test': name} for action in ('run', 'pass')]
        self.check_both({'go': rows})

    def test_missing_package_start_cannot_certify_evidence(self):
        rows = [row for row in self.good['go'] if row['Action'] != 'start']
        self.check_both({'go': rows})

    def test_same_leaf_foreign_package_cannot_satisfy_original_case(self):
        original = 'github.com/jyoungblood/laravel-brain-go/transport'
        rows = [dict(row, Package='unrelated.example/transport') if row['Package'] == original else row for row in self.good['go']]
        path = self.evidence({'go': rows})['go']
        self.invoke('check-parity.py', ['--require-complete', '--test-results', str(path)], False)

    def test_missing_and_duplicate_stages_fail(self):
        paths = self.evidence()
        self.invoke('check-acceptance.py', [], False)
        argument = 'go=' + str(paths['go'])
        self.invoke('check-acceptance.py', ['--results', argument, '--results', argument], False)

    def test_invalid_and_empty_evidence_fail(self):
        for text in ('', '{"Action":', 'null\n'):
            path = self.root / 'invalid.jsonl'
            path.write_text(text)
            self.invoke('go_test_results.py', [str(path)], False)

    def test_framework_missing_failed_and_skipped_tests_fail(self):
        package, name = sorted(self.required['framework'])[0]
        missing = [row for row in self.good['framework'] if (row.get('Package'), row.get('Test')) != (package, name)]
        cases = [missing]
        cases.extend(self.good['framework'] + [{'Action': action, 'Package': package, 'Test': name}] for action in ('fail', 'skip'))
        for rows in cases:
            paths = self.evidence({'framework': rows})
            arguments = self.acceptance_arguments(paths)
            self.invoke('check-acceptance.py', arguments, False)

    def test_open_or_unreviewed_acceptance_fails(self):
        path = self.root / 'docs/acceptance.json'
        previous = path.read_text()
        paths = self.evidence()
        arguments = self.acceptance_arguments(paths)
        try:
            for field, value in (('status', 'open'), ('review', None)):
                manifest = json.loads(previous)
                manifest['regressions'][0][field] = value
                path.write_text(json.dumps(manifest))
                self.invoke('check-acceptance.py', arguments, False)
        finally:
            path.write_text(previous)

    def test_unreviewed_ui_change_fails_under_optimization(self):
        path = self.root / 'docs/upstream-frontend.json'
        previous = path.read_text()
        try:
            path.write_text(json.dumps({'files': {}, 'adaptations': {'unknown.tsx': 'not in baseline'}}))
            self.invoke('check-ui-fidelity.py', [], False)
        finally:
            path.write_text(previous)

    def test_vitest_missing_failed_skipped_or_foreign_evidence_fails(self):
        paths = self.evidence()
        for mutation in ('missing', 'failed', 'pending', 'foreign', 'truncated'):
            with self.subTest(mutation=mutation):
                arguments = self.acceptance_arguments(paths)
                path = self.root / 'frontend.json'
                report = json.loads(path.read_text())
                suite = next(suite for suite in report['testResults'] if suite['name'].endswith('/gate.test.tsx'))
                if mutation == 'missing':
                    suite['assertionResults'][0]['fullName'] = 'different check'
                elif mutation in ('failed', 'pending'):
                    suite['assertionResults'][0]['status'] = mutation
                elif mutation == 'foreign':
                    suite['name'] = '/outside/checkout/frontend/tests/gate.test.tsx'
                else:
                    report['testResults'].remove(suite)
                path.write_text(json.dumps(report))
                self.invoke('check-acceptance.py', arguments, False)

    def test_production_verification_scripts_have_no_erasable_asserts(self):
        for path in (ROOT / 'scripts').glob('*.py'):
            if path.name == pathlib.Path(__file__).name:
                continue
            with self.subTest(script=path.name):
                self.assertFalse(any(isinstance(node, ast.Assert) for node in ast.walk(ast.parse(path.read_text()))), 'Use an explicit failure; Python -O removes assert')


if __name__ == '__main__':
    unittest.main()
