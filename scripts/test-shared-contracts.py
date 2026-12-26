#!/usr/bin/env python3
"""Offline evidence/parser counterexamples; no Go tests, providers or downloads."""
import copy
import json
import re
import runpy
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / 'scripts/check-shared-contracts.py'
CHECK = runpy.run_path(str(SCRIPT))
ROOTS = sorted(CHECK['EXPECTED_ROOTS'])
REVISION = 'a' * 40


def event(action, test=None):
    row = {'Action': action, 'Package': CHECK['PACKAGE']}
    if test is not None:
        row['Test'] = test
    return row


def successful_events():
    rows = [event('start')]
    for name in ROOTS:
        rows.extend([event('run', name), event('pass', name)])
    return rows + [event('pass')]


def lines(rows):
    return [json.dumps(row) + '\n' for row in rows]


class SharedEvidenceTest(unittest.TestCase):
    def check(self, rows):
        return CHECK['validate_events'](lines(rows))

    def test_reviewed_roots_match_exact_current_selection(self):
        selected = set()
        for path in (ROOT / 'internal/graphprovenance').glob('*_test.go'):
            declarations = re.findall(r'^func (Test\w+)\(t \*testing\.T\)', path.read_text(), re.M)
            selected.update(name for name in declarations if re.match(CHECK['SELECTOR'], name))
        self.assertEqual(len(ROOTS), 35)
        self.assertEqual(set(ROOTS), selected)
        topology = runpy.run_path(str(ROOT / 'scripts/check-ci-topology.py'))
        self.assertEqual(CHECK['SELECTOR'], topology['SHARED_CONTRACT_SELECTOR'])
        self.assertEqual(CHECK['COMMAND'], ['go', 'test', '-json', '-count=1',
                                          './internal/graphprovenance', '-run', CHECK['SELECTOR']])

    def test_full_native_roots_pass(self):
        self.assertEqual(self.check(successful_events()), ROOTS)

    def test_nested_uri_labels_parallel_and_output_pass(self):
        rows = successful_events()
        name = ROOTS[0] + '/public/file:///C:/Workspace'
        rows[2:2] = [event('run', name), event('pause', name), event('cont', name),
                     dict(event('output', name), Output='ordinary output\n'), event('pass', name)]
        self.assertEqual(self.check(rows), ROOTS)

    def test_zero_missing_and_unexpected_roots_fail(self):
        cases = [[event('start'), event('pass')],
                 [r for r in successful_events() if r.get('Test') != ROOTS[0]],
                 successful_events()[:-1] + [event('run', 'TestUnexpected'), event('pass', 'TestUnexpected'), event('pass')]]
        for rows in cases:
            with self.subTest(rows=len(rows)), self.assertRaises(ValueError):
                self.check(rows)

    def test_fail_and_skip_at_every_level_are_not_success(self):
        for action in ('skip', 'fail'):
            for level in ('package', 'root', 'child'):
                with self.subTest(action=action, level=level):
                    rows = successful_events()
                    if level == 'package':
                        rows[-1]['Action'] = action
                    elif level == 'root':
                        rows[2]['Action'] = action
                    else:
                        rows[2:2] = [event('run', ROOTS[0] + '/symlink'), event(action, ROOTS[0] + '/symlink')]
                    with self.assertRaisesRegex(ValueError, action):
                        self.check(rows)

    def test_incomplete_duplicate_and_forged_lifecycles_fail(self):
        rows = successful_events()
        cases = [[], rows[:-1], rows[1:], rows[:2] + rows[3:],
                 rows[:1] + rows[2:], rows + [event('pass')],
                 rows[:2] + [event('run', ROOTS[0])] + rows[2:],
                 rows[:3] + [event('pass', ROOTS[0])] + rows[3:],
                 rows[:2] + [event('run', ROOTS[0] + '/unfinished')] + rows[2:],
                 rows[:1] + [event('run', ROOTS[0] + '/orphan')] + rows[1:],
                 rows[:2] + [event('pause', ROOTS[0])] + rows[2:],
                 rows[:1] + [event('pass')] + rows[1:]]
        for index, candidate in enumerate(cases):
            with self.subTest(case=index), self.assertRaises(ValueError):
                self.check(candidate)

    def test_malformed_wrong_package_and_unknown_action_fail(self):
        for raw in ('', '{', '[]', 'null', '"text"', '{"Action":"start","Action":"pass"}'):
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                CHECK['validate_events']([raw])
        for change in ({'Package': 'other/package'}, {'Action': 'unknown'}, {'Test': 3}, {'Action': None}):
            rows = successful_events()
            rows[1].update(change)
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.check(rows)

    def fixture(self, directory):
        context = {'schema': 'shared-contracts/v1', 'revision': REVISION, 'runner': 'fixture',
                   'system': 'synthetic', 'machine': 'synthetic', 'go_version': 'synthetic',
                   'command': CHECK['COMMAND'], 'expected_roots': ROOTS}
        CHECK['save'](directory / 'context.json', context)
        (directory / 'go-test.jsonl').write_text(''.join(lines(successful_events())), encoding='utf-8')
        (directory / 'go-test.stderr').write_text('', encoding='utf-8')
        return context

    def test_identity_and_all_evidence_files_required(self):
        with tempfile.TemporaryDirectory() as td:
            directory = Path(td)
            context = self.fixture(directory)
            self.assertEqual(CHECK['validate_evidence'](directory, REVISION, 'fixture'), ROOTS)
            for key, value in [('revision', 'b' * 40), ('runner', 'other'), ('command', ['true']),
                               ('expected_roots', []), ('system', ''), ('machine', None), ('go_version', '')]:
                with self.subTest(key=key):
                    bad = copy.deepcopy(context)
                    bad[key] = value
                    CHECK['save'](directory / 'context.json', bad)
                    with self.assertRaises(ValueError):
                        CHECK['validate_evidence'](directory, REVISION, 'fixture')
            for name in ('context.json', 'go-test.jsonl', 'go-test.stderr'):
                self.fixture(directory)
                (directory / name).unlink()
                with self.subTest(missing=name), self.assertRaises((OSError, ValueError)):
                    CHECK['validate_evidence'](directory, REVISION, 'fixture')

    def test_prepare_checks_revision_and_refuses_stale_directory(self):
        with tempfile.TemporaryDirectory() as td:
            directory = Path(td) / 'evidence'
            with patch('subprocess.check_output', side_effect=[REVISION + '\n', 'go version fixture\n']):
                CHECK['prepare'](directory, REVISION, 'fixture')
            context = json.loads((directory / 'context.json').read_text())
            self.assertEqual(context['revision'], REVISION)
            self.assertEqual(context['command'], CHECK['COMMAND'])
            with patch('subprocess.check_output', side_effect=[REVISION + '\n', 'go version fixture\n']):
                with self.assertRaises(FileExistsError):
                    CHECK['prepare'](directory, REVISION, 'fixture')
            with patch('subprocess.check_output', return_value='b' * 40):
                with self.assertRaisesRegex(ValueError, 'checkout revision'):
                    CHECK['prepare'](Path(td) / 'wrong', REVISION, 'fixture')

    def test_cli_retains_success_or_failure_summary_and_exit(self):
        with tempfile.TemporaryDirectory() as td:
            directory = Path(td)
            self.fixture(directory)
            argv = [sys.executable, str(SCRIPT), 'validate', td, '--revision', REVISION, '--runner', 'fixture']
            result = subprocess.run(argv, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual(json.loads((directory / 'summary.json').read_text())['passed_roots'], ROOTS)
            (directory / 'go-test.jsonl').write_text(''.join(lines([event('start'), event('pass')])))
            result = subprocess.run(argv, capture_output=True, text=True)
            self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
            summary = json.loads((directory / 'summary.json').read_text())
            self.assertEqual(summary['status'], 'failure')
            self.assertEqual(summary['passed_roots'], [])
            self.assertIn('missing expected roots', result.stdout)


if __name__ == '__main__':
    unittest.main()
