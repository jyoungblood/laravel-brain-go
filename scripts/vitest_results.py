"""Read complete, passing Vitest JSON evidence without accepting skipped tests."""
import json
import pathlib


def passing_tests(filename, root):
    try:
        report = json.loads(pathlib.Path(filename).read_text())
    except (OSError, json.JSONDecodeError) as error:
        raise ValueError(f'{filename}: cannot read Vitest evidence: {error}') from error
    if not isinstance(report, dict) or report.get('success') is not True:
        raise ValueError(f'{filename}: Vitest run did not succeed')
    for key in ('numFailedTests', 'numPendingTests', 'numTodoTests', 'numFailedTestSuites', 'numPendingTestSuites'):
        if report.get(key) != 0:
            raise ValueError(f'{filename}: nonzero or missing {key}')
    suites = report.get('testResults')
    if not isinstance(suites, list) or not suites:
        raise ValueError(f'{filename}: no Vitest suites')
    passed = set()
    count = 0
    for suite in suites:
        if not isinstance(suite, dict) or suite.get('status') != 'passed':
            raise ValueError(f'{filename}: failed or incomplete Vitest suite')
        try:
            source = pathlib.Path(suite['name']).resolve().relative_to(root.resolve()).as_posix()
        except (KeyError, TypeError, ValueError) as error:
            raise ValueError(f'{filename}: Vitest source is outside this checkout') from error
        assertions = suite.get('assertionResults')
        if not isinstance(assertions, list) or not assertions:
            raise ValueError(f'{filename}: suite {source} has no assertions')
        for assertion in assertions:
            if not isinstance(assertion, dict) or assertion.get('status') != 'passed' or not assertion.get('fullName'):
                raise ValueError(f'{filename}: failed, skipped or incomplete test in {source}')
            count += 1
            passed.add(source + '::' + assertion['fullName'])
    if report.get('numTotalTests') != count or report.get('numPassedTests') != count:
        raise ValueError(f'{filename}: truncated or inconsistent Vitest totals')
    return passed
