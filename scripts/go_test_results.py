"""Validate complete Go test JSON streams before treating passes as evidence."""
import json
import pathlib
import sys


def passing_tests(filename):
    """Return fully qualified passing tests; reject failed, skipped or partial runs.

    Go's package-level skip means a package has no test files. That is valid,
    unlike a skipped actual testcase. A test pass alone does not prove its
    package completed successfully (TestMain or a later test can still fail).
    """
    packages = set()
    packages_with_tests = set()
    completed = {}
    active = set()
    passed = set()
    try:
        lines = pathlib.Path(filename).read_text().splitlines()
    except OSError as error:
        raise ValueError(f'{filename}: cannot read evidence: {error}') from error
    for number, line in enumerate(lines, 1):
        try:
            event = json.loads(line)
        except json.JSONDecodeError as error:
            raise ValueError(f'{filename}:{number}: invalid JSON evidence') from error
        if not isinstance(event, dict):
            raise ValueError(f'{filename}:{number}: event must be an object')
        action = event.get('Action')
        package, test = event.get('Package'), event.get('Test')
        if action in ('fail', 'build-fail') or action == 'skip' and test:
            raise ValueError(f'{filename}: failed or skipped check {package} {test or ""}')
        if not isinstance(package, str) or not package:
            raise ValueError(f'{filename}:{number}: event lacks a package')
        if action not in ('start', 'run', 'pause', 'cont', 'output', 'pass', 'skip', 'bench'):
            raise ValueError(f'{filename}:{number}: unknown test action {action!r}')
        if test is not None and (not isinstance(test, str) or not test):
            raise ValueError(f'{filename}:{number}: invalid test name')
        if action == 'start':
            if test or package in packages:
                raise ValueError(f'{filename}:{number}: invalid or repeated package start: {package}')
            packages.add(package)
        elif package not in packages:
            raise ValueError(f'{filename}:{number}: package event without a start: {package}')
        if package in completed:
            raise ValueError(f'{filename}:{number}: event after package completion: {package}')
        if test:
            packages_with_tests.add(package)
            key = package + '.' + test
            if action == 'run':
                if key in active:
                    raise ValueError(f'{filename}:{number}: test restarted before completion: {key}')
                active.add(key)
            elif action in ('pass', 'pause', 'cont'):
                if key not in active:
                    raise ValueError(f'{filename}:{number}: test event without an active run: {key}')
                if action == 'pass':
                    active.remove(key)
                    passed.add(key)
        elif action in ('pass', 'skip'):
            completed[package] = action
    if not packages:
        raise ValueError(f'{filename}: empty test evidence')
    unfinished = packages - completed.keys()
    if unfinished or active:
        raise ValueError(f'{filename}: incomplete test evidence: {sorted(unfinished | active)}')
    for package, status in completed.items():
        if status == 'skip' and package in packages_with_tests:
            raise ValueError(f'{filename}: package with tests cannot finish as no-test skip: {package}')
    return passed


if __name__ == '__main__':
    if len(sys.argv) != 2:
        raise SystemExit('Usage: go_test_results.py JSONL')
    try:
        passed = passing_tests(sys.argv[1])
    except ValueError as error:
        raise SystemExit('NOT COMPLETE: ' + str(error)) from error
    print(f'Go: {len(passed)} test cases passed; complete package results, no failed or skipped tests.')
