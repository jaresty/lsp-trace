#!/usr/bin/env python3
import json
import re
import copy
import hashlib
import runpy
import os
import textwrap
from unittest import mock
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts" / "summarize-go-test-json.py"

class SummaryTest(unittest.TestCase):
    def summarize(self, lines, exit_code=0, raw_text=None):
        with tempfile.TemporaryDirectory() as td:
            raw = Path(td) / "raw.json"
            out = Path(td) / "summary.json"
            raw.write_text(raw_text if raw_text is not None else "\n".join(json.dumps(x) for x in lines) + "\n")
            subprocess.run(["python3", str(SCRIPT), "--input", str(raw), "--output", str(out), "--os", "linux", "--commit", "abc", "--job", "test-linux", "--shard", "linux-1", "--exit-code", str(exit_code)], check=True)
            return json.loads(out.read_text())

    def test_success_elapsed_and_cached(self):
        result = self.summarize([
            {"Time":"2026-01-01T00:00:00Z","Action":"start","Package":"p/a"},
            {"Time":"2026-01-01T00:00:01Z","Action":"pass","Package":"p/a","Elapsed":1.25,"Output":"ok  p/a (cached)\n"},
        ])
        self.assertEqual(result["status"], "success")
        self.assertEqual(result["packages"], [{"package":"p/a","status":"pass","elapsed":1.25,"cached":True}])
        self.assertEqual(result["os"], "linux")

    def test_failure_and_timeout(self):
        failure = self.summarize([{"Action":"fail","Package":"p/a","Elapsed":2.0}], 1)
        self.assertEqual(failure["status"], "failure")
        timeout = self.summarize([{"Action":"output","Package":"p/a","Output":"panic: test timed out after 10m0s\n"},{"Action":"fail","Package":"p/a","Elapsed":600.0}], 1)
        self.assertEqual(timeout["status"], "timeout")
        self.assertEqual(timeout["packages"][0]["status"], "timeout")

    def test_legacy_concatenation_and_wrong_exit_code_cannot_mask_failure(self):
        records = [{'Action': 'fail', 'Package': 'p/a'}, {'Action': 'pass', 'Package': 'p/a'}]
        result = self.summarize(records, exit_code=0)
        self.assertEqual(result['status'], 'failure')
        self.assertEqual(result['packages'][0]['status'], 'fail')
        self.assertEqual(result['duplicate_package_terminals'], ['p/a'])
        self.assertEqual(self.summarize(records[:1], exit_code=0)['status'], 'failure')

    def test_passing_timeout_named_subtest_is_not_a_timeout(self):
        result = self.summarize([
            {"Action":"run","Package":"p/a","Test":"TestExactTuplePrerequisitesAndNoPanic/timeout-unknown"},
            {"Action":"output","Package":"p/a","Test":"TestExactTuplePrerequisitesAndNoPanic/timeout-unknown","Output":"=== RUN   TestExactTuplePrerequisitesAndNoPanic/timeout-unknown\n"},
            {"Action":"pass","Package":"p/a","Test":"TestExactTuplePrerequisitesAndNoPanic/timeout-unknown","Elapsed":0.01},
            {"Action":"pass","Package":"p/a","Elapsed":0.02},
        ])
        self.assertEqual(result["status"], "success")
        self.assertEqual(result["packages"], [{"package":"p/a","status":"pass","elapsed":0.02,"cached":False}])

    def test_malformed_or_truncated_stream_emits_bounded_partial_summary(self):
        raw = '{"Action":"pass","Package":"p/a"}\n{"Action":'
        result = self.summarize([], exit_code=1, raw_text=raw)
        self.assertEqual(result["status"], "failure")
        self.assertEqual(result["malformed_lines"], 1)
        self.assertTrue(result["partial"])
        self.assertEqual(result["packages"], [{"package":"p/a","status":"pass","elapsed":None,"cached":False}])

def fake_gopls_identity(module, runner, base):
    base.mkdir()
    binary = base / 'gopls'
    binary.write_bytes(b'fake executable; never executed')
    binary.chmod(0o700)
    def build(argv, stdout, stderr):
        assert argv == ['go', 'version', '-m', str(binary.resolve())]
        stdout.write_text(str(binary.resolve()) + ': go1.27.4\n\tpath\tgolang.org/x/tools/gopls\n\tmod\tgolang.org/x/tools/gopls\tv0.23.0\th1:fixture\n')
        stderr.write_text('')
        return 0
    receipt = module['retain_gopls_identity'](str(binary), base, runner['capture'], build)
    return binary, receipt


class PostcheckTest(unittest.TestCase):
    def setUp(self):
        self.module = runpy.run_path(str(SCRIPT))
        self.root = 'TestSyntheticCapture'
        self.package = 'lsp-trace/cmd/lsp-trace'
        self.expected_argv = ['go', 'test', '-json', './cmd/lsp-trace', '-run', '^' + self.root + '$', '-count=1']
        self.invocation = {'id': 'synthetic-capture', 'packages': [self.package],
                           'roots': [self.root], 'selector': '^' + self.root + '$',
                           'stdout': 'raw.jsonl', 'state': 'finished', 'exit_code': 0}

    def event(self, action, test=None, **extra):
        result = dict(Action=action, Package=self.package, **extra)
        if test is not None:
            result['Test'] = test
        return result

    def passing(self):
        return [self.event('start'), self.event('run', self.root),
                self.event('pass', self.root), self.event('pass')]

    def check_records(self, records, expected='failure', **changes):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td)
            (base / 'raw.jsonl').write_text(''.join(json.dumps(e) + '\n' for e in records))
            (base / 'err.txt').write_text('')
            receipt = dict(self.invocation, argv=self.expected_argv[:], stderr='err.txt', capture_stability='parent-exit-observation',
                           stdout_sha256=hashlib.sha256((base/'raw.jsonl').read_bytes()).hexdigest(), stderr_sha256=hashlib.sha256(b'').hexdigest())
            receipt.update(changes)
            (base / 'command.json').write_text(json.dumps(receipt))
            result = self.module['summarize_postcheck'](receipt, base, expected_argv=self.expected_argv)
        self.assertEqual(result['status'], expected, result)
        return result

    def test_expected_root_run_and_pass(self):
        self.check_records(self.passing(), 'success')

    def test_historical_zero_match_success_is_failure(self):
        result = self.check_records([self.event('start'),
            self.event('output', Output='testing: warning: no tests to run\n'),
            self.event('pass', Elapsed=1.176)])
        self.assertTrue(any('missing or extra roots' in e for e in result['errors']))

    def test_missing_alternative_is_failure(self):
        self.check_records(self.passing(), roots=[self.root, 'TestMissing'],
                           selector='^(TestSyntheticCapture|TestMissing)$')

    def test_skip_unfinished_and_missing_run_are_failure(self):
        for records in ([self.event('start'), self.event('run', self.root),
                         self.event('skip', self.root), self.event('pass')],
                        self.passing()[:2] + [self.event('pass')],
                        [self.event('start'), self.event('pass', self.root), self.event('pass')]):
            with self.subTest(records=records):
                self.check_records(records)

    def test_failed_then_passed_root_or_package_cannot_mask_failure(self):
        for extra in (self.event('fail', self.root), self.event('fail')):
            with self.subTest(extra=extra):
                self.check_records(self.passing()[:2] + [extra] + self.passing()[2:])

    def test_command_exit_and_unfinished_receipt_dominate_pass(self):
        for changes in ({'exit_code': 1}, {'exit_code': -15}, {'exit_code': 130},
                        {'state': 'running'}, {'capture_stability': 'quarantined-mutable'}):
            with self.subTest(changes=changes):
                self.check_records(self.passing(), **changes)

    def test_synthetic_capture_once_retains_status_and_propagates_failure(self):
        # Synthetic script with injected launcher; no retired CI producer dependency.
        code = (ROOT / 'scripts/testdata/synthetic-postcheck.py').read_text()
        runner = runpy.run_path(str(ROOT / 'scripts/run-ci-shard.py'))
        expected_argv = ['go', 'test', '-json', '-race', '-tags', 'lsp_trace_controlled_describe_fixture',
                         './cmd/lsp-trace', '-run', '^TestSyntheticCapture$', '-count=1', '-timeout=3m']
        for mode in ('pass', 'empty', 'nonzero', 'signal', 'interrupt'):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as td:
                calls = []
                def fake(argv, stdout, stderr):
                    calls.append(argv)
                    pending = json.loads((stdout.parent.parent / 'manifest.json').read_text())
                    self.assertEqual(pending['roots'], [self.root])
                    self.assertEqual(pending['state'], 'pending')
                    records = self.passing() if mode != 'empty' else [self.event('start'), self.event('pass')]
                    stdout.write_text(''.join(json.dumps(e) + '\n' for e in records))
                    stderr.write_text('')
                    if mode == 'interrupt':
                        raise KeyboardInterrupt
                    return {'nonzero': 1, 'signal': -15}.get(mode, 0)
                local_runner = dict(runner, launch=fake)
                with mock.patch.dict(os.environ, RUNNER_TEMP=td), mock.patch('runpy.run_path', return_value=local_runner):
                    with self.assertRaises(SystemExit) as stopped:
                        exec(compile(code, 'ci-synthetic-capture-postcheck', 'exec'), {})
                self.assertEqual(stopped.exception.code, 0 if mode == 'pass' else 1)
                self.assertEqual(calls, [expected_argv])
                bases = list(Path(td).glob('go-test-synthetic-capture-*'))
                self.assertEqual(len(bases), 1)
                base = bases[0]
                receipt = json.loads((base / 'manifest.json').read_text())
                self.assertEqual(receipt['roots'], [self.root])
                self.assertEqual(receipt['argv'], expected_argv)
                result = json.loads((base / 'go-test-summary.json').read_text())
                self.assertEqual(result['status'], 'success' if mode == 'pass' else 'failure')
                for name in ('stdout.jsonl', 'stderr.txt', 'command.json'):
                    self.assertTrue((base / 'synthetic-capture' / name).is_file())
                if mode in ('signal', 'interrupt'):
                    self.assertEqual(receipt['capture_stability'], 'quarantined-mutable')
                    self.assertNotIn('stdout_sha256', receipt)

    def test_synthetic_identity_capture_and_accounting(self):
        # Capture integrity only, not native/provider qualification.
        code = (ROOT / 'scripts/testdata/synthetic-identity-postcheck.py').read_text()
        runner = runpy.run_path(str(ROOT / 'scripts/run-ci-shard.py'))
        self.root = 'TestSyntheticIdentityCapture'
        expected_argv = ['go', 'test', '-json', '-tags', 'lsp_trace_retained_native',
                         './cmd/lsp-trace', '-run', '^' + self.root + '$', '-count=1', '-timeout=2m']
        cases = {
            'pass': self.passing(),
            'missing': [self.event('start'), self.event('pass')],
            'skip': [self.event('start'), self.event('run', self.root),
                     self.event('skip', self.root), self.event('pass')],
            'unfinished': self.passing()[:2] + [self.event('pass')],
            'missing-run': [self.event('start'), self.event('pass', self.root), self.event('pass')],
            'fail-then-pass': self.passing()[:2] + [self.event('fail', self.root)] + self.passing()[2:],
            'package-fail-then-pass': self.passing()[:-1] + [self.event('fail'), self.event('pass')],
            'extra': self.passing()[:-1] + [self.event('run', 'TestExtra'),
                     self.event('pass', 'TestExtra'), self.event('pass')],
        }
        for platform, mode in ((p, m) for p in ('darwin', 'linux') for m in (*cases, 'nonzero', 'signal', 'interrupt', 'timeout', 'malformed', 'missing-hash', 'wrong-hash', 'missing-stderr-hash', 'wrong-stderr-hash', 'altered-stream', 'altered-stderr', 'wrong-argv', 'command-argv', 'binary-replaced', 'identity-missing', 'identity-version', 'identity-path', 'identity-digest', 'identity-build-version')):
            with self.subTest(platform=platform, mode=mode), tempfile.TemporaryDirectory() as td:
                calls = []
                identity_base = Path(td) / 'identity'
                binary, identity = fake_gopls_identity(self.module, runner, identity_base)
                if mode.startswith('identity-'):
                    path = identity_base / 'gopls-identity.json'
                    if mode == 'identity-missing': path.unlink()
                    elif mode == 'identity-build-version':
                        changed = copy.deepcopy(identity)
                        build = changed['build_capture']
                        source = identity_base / build['stdout']
                        source.write_text(source.read_text().replace('v0.23.0', 'v0.22.0'))
                        build['stdout_sha256'] = hashlib.sha256(source.read_bytes()).hexdigest()
                        (identity_base / 'gopls-build/command.json').write_text(json.dumps(build))
                        path.write_text(json.dumps(changed))
                    else:
                        changed = dict(identity)
                        changed[{'identity-version': 'version', 'identity-path': 'path', 'identity-digest': 'sha256'}[mode]] = 'wrong'
                        path.write_text(json.dumps(changed))
                context = {'run_id': '123', 'run_attempt': '2', 'revision': 'a' * 40,
                           'job': 'test-' + platform, 'platform': platform, 'shard': 'linux-4' if platform == 'linux' else 'darwin-1',
                           'mode': 'synthetic-identity', 'gopls_binary': str(binary.resolve()), 'gopls_pin': 'v0.23.0',
                           'backend': 'synthetic-linux' if platform == 'linux' else 'synthetic-darwin'}
                def fake(argv, stdout, stderr):
                    calls.append(argv)
                    pending = json.loads((stdout.parent.parent / 'manifest.json').read_text())
                    self.assertEqual(pending['roots'], [self.root])
                    self.assertEqual(pending['state'], 'pending')
                    self.assertEqual(pending['context'], dict(context, attempt=stdout.parent.parent.name))
                    records = cases.get(mode, self.passing())
                    stdout.write_text(''.join(json.dumps(e) + '\n' for e in records))
                    stderr.write_text('panic: test timed out after 2m0s\n' if mode == 'timeout' else '')
                    if mode == 'binary-replaced': binary.write_bytes(b'replaced during capture')
                    if mode == 'malformed': stdout.write_text('{')
                    if mode == 'interrupt': raise KeyboardInterrupt
                    return {'nonzero': 1, 'signal': -15}.get(mode, 0)
                def corrupt_capture(argv, base, label, launch):
                    receipt = runner['capture'](argv, base, label, launch)
                    if mode == 'missing-hash': receipt.pop('stdout_sha256', None)
                    if mode == 'wrong-hash': receipt['stdout_sha256'] = '0' * 64
                    if mode == 'missing-stderr-hash': receipt.pop('stderr_sha256', None)
                    if mode == 'wrong-stderr-hash': receipt['stderr_sha256'] = '0' * 64
                    if mode == 'wrong-argv': receipt['argv'] = ['go', 'test', 'wrong']
                    if mode == 'altered-stream':
                        path = base / receipt['stdout']; path.write_text(path.read_text().replace('"Action":', '"Action" :'))
                    if mode == 'altered-stderr': (base / receipt['stderr']).write_text('altered')
                    command = dict(receipt)
                    if mode == 'command-argv': command['argv'] = ['go', 'test', 'wrong']
                    (base / label / 'command.json').write_text(json.dumps(command))
                    return receipt
                env = dict(RUNNER_TEMP=td, GITHUB_RUN_ID='123', GOPLS_IDENTITY=str(identity_base), GITHUB_RUN_ATTEMPT='2',
                           GITHUB_SHA='a' * 40, GITHUB_JOB=context['job'], PLATFORM=platform,
                           RETAINED_SHARD=context['shard'], LSP_TRACE_RETAINED_GOPLS=context['gopls_binary'])
                with mock.patch.dict(os.environ, env), mock.patch('runpy.run_path', return_value=dict(runner, launch=fake, capture=corrupt_capture)):
                    with self.assertRaises(SystemExit) as stopped:
                        exec(compile(code, 'ci-synthetic-identity-postcheck', 'exec'), {})
                self.assertEqual(stopped.exception.code, 0 if mode == 'pass' else 1)
                if mode.startswith('identity-'):
                    self.assertEqual(calls, [])
                    continue
                self.assertEqual(calls, [expected_argv])
                bases = list(Path(td).glob('go-test-synthetic-identity-*'))
                self.assertEqual(len(bases), 1)
                base = bases[0]
                invocation = json.loads((base / 'manifest.json').read_text())
                result = json.loads((base / 'go-test-summary.json').read_text())
                receipt = json.loads((base / 'synthetic-identity/command.json').read_text())
                self.assertEqual(invocation['argv'], ['go', 'test', 'wrong'] if mode == 'wrong-argv' else expected_argv)
                self.assertEqual(receipt['argv'], ['go', 'test', 'wrong'] if mode in ('wrong-argv', 'command-argv') else expected_argv)
                self.assertEqual(result['id'], invocation['id'])
                self.assertEqual(invocation['context'], dict(context, attempt=base.name))
                self.assertEqual(result['context'], invocation['context'])
                self.assertEqual(result['status'], 'success' if mode == 'pass' else 'failure')
                for name in ('stdout.jsonl', 'stderr.txt', 'command.json'):
                    self.assertTrue((base / 'synthetic-identity' / name).is_file())
                if mode in ('signal', 'interrupt', 'timeout'):
                    self.assertEqual(receipt['capture_stability'], 'quarantined-mutable')
                    self.assertNotIn('stdout_sha256', receipt)
                    self.assertTrue(any('quarantined' in e for e in result['errors']))
                elif mode == 'missing':
                    self.assertTrue(any('missing or extra roots' in e for e in result['errors']))
                elif mode == 'extra':
                    self.assertTrue(any('unexpected root' in e for e in result['errors']))

    def test_expectations_cannot_be_omitted_or_inferred(self):
        for changes in ({'roots': []}, {'selector': None}, {'packages': []}):
            with self.subTest(changes=changes):
                self.check_records(self.passing(), **changes)


class RequiredSubsetTest(unittest.TestCase):
    setUp = PostcheckTest.setUp
    event = PostcheckTest.event
    passing = PostcheckTest.passing

    def check_records(self, records, expected='failure', **changes):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td)
            (base / 'raw.jsonl').write_text(''.join(json.dumps(e) + '\n' for e in records))
            invocation = dict(self.invocation, selector=None, roots=[])
            invocation.update(changes)
            result = self.module['summarize_required_subset'](invocation, base, [self.root])
        self.assertEqual(result['status'], expected, result)
        return result

    def test_subset_controls(self):
        passing = self.passing()
        self.check_records(passing, 'success')
        self.check_records(passing[:-1] + [self.event('run', 'TestExtra'),
                           self.event('pass', 'TestExtra'), self.event('pass')], 'success')
        for label, records in {
            'missing': [self.event('start'), self.event('pass')],
            'missing-run': [self.event('start'), self.event('pass', self.root), self.event('pass')],
            'skip': [dict(e, Action='skip') if e.get('Test') and e['Action']=='pass' else e for e in passing],
            'unfinished': passing[:2] + passing[-1:],
            'duplicate': passing[:2] + passing[1:],
            'duplicate-pass': passing[:-1] + [passing[-2], passing[-1]],
            'fail-then-pass': passing[:2] + [self.event('fail', self.root)] + passing[2:],
            'package-fail-then-pass': passing[:-1] + [self.event('fail'), self.event('pass')],
            'extra-fail': passing[:-1] + [self.event('run', 'TestExtra'), self.event('fail', 'TestExtra'), self.event('pass')],
            'cached-replay': passing[:-1] + [self.event('output', Output='ok  \t' + self.package + '\t(cached)\n'), self.event('pass')],
            'wrong-package': [dict(e, Package='wrong') for e in passing],
        }.items():
            with self.subTest(label=label):
                self.check_records(records)
        for changes in ({'state': 'pending'}, {'exit_code': 1}, {'capture_stability': 'quarantined-mutable'}):
            self.check_records(passing, **changes)

    def test_expected_subcase_and_child_output_not_cache(self):
        self.root += '/expected'
        self.check_records(self.passing(), 'success')
        self.check_records([self.event('start'), self.event('pass')])
        self.check_records(self.passing()[:-1] + [self.event('output', self.root, Output='ok  \tp/a\t(cached)\n'), self.event('pass')], 'success')


class LinuxWitnessTest(unittest.TestCase):
    def setUp(self):
        self.runner = runpy.run_path(str(ROOT / 'scripts/run-ci-shard.py'))
        self.summary = self.runner['SUMMARY']
        self.revision = 'a' * 40
        self.toolchain = self.runner['CHECK'].POLICY['root_batching']['toolchain']
        self.ownership = json.loads((ROOT / 'scripts/ci-shards.json').read_text())
        self.package_census = {p: [pkg for shard in value['shards'] for pkg in shard['packages']]
                               for p, value in self.ownership['platforms'].items()}
        self.owner = self.runner['CHECK'].canonical_owner(self.ownership, self.package_census, 'linux', self.summary.LINUX_PACKAGE)
        self.non_owners = [s['id'] for s in self.ownership['platforms']['linux']['shards'] if s['id'] != self.owner]

    def records(self, roots=None, subcases=None, package=None):
        package = package or self.summary.LINUX_PACKAGE
        roots = self.summary.LINUX_REQUIRED_ROOTS if roots is None else roots
        subcases = self.summary.LINUX_REQUIRED_SUBCASES if subcases is None else subcases
        events = [{'Action': 'start', 'Package': package}]
        for root in roots:
            events.append({'Action': 'run', 'Package': package, 'Test': root})
            for child in subcases:
                if child.startswith(root + '/'):
                    events.extend({'Action': a, 'Package': package, 'Test': child} for a in ('run', 'pass'))
            events.append({'Action': 'pass', 'Package': package, 'Test': root})
        events.append({'Action': 'pass', 'Package': package})
        return events

    def fixture(self, base, records=None, exit_code=0):
        save = self.runner['save']
        env = {'GOOS': 'linux', 'GOARCH': 'amd64', 'GOVERSION': self.toolchain, 'GOFLAGS': '', 'CGO_ENABLED': '1'}
        context = dict(platform='linux', goarch='amd64', revision=self.revision,
                       toolchain=self.toolchain, goflags='', cgo_enabled='1', go_env=env)
        def capture(name, argv, content, code=0):
            def launch(argv, out, err):
                out.write_text(content); err.write_text(''); return code
            return self.runner['capture'](argv, base, name, launch)
        capture('context/revision', ['git', 'rev-parse', 'HEAD'], self.revision + '\n')
        env_argv = ['go', 'env', '-json', 'GOOS', 'GOARCH', 'GOVERSION', 'GOFLAGS', 'CGO_ENABLED', 'GOTOOLCHAIN',
                    'GOEXPERIMENT', 'GOAMD64', 'GOARM64', 'CGO_CFLAGS', 'CGO_CPPFLAGS', 'CGO_CXXFLAGS',
                    'CGO_FFLAGS', 'CGO_LDFLAGS', 'CC', 'CXX']
        capture('context/toolchain', env_argv, json.dumps(env))
        # Actual generator groups ordinary packages; arbitrary filename guesses are wrong.
        definition = dict(id='ordinary', packages=['other/package', self.summary.LINUX_PACKAGE], roots=[], selector=None)
        events = self.records(['TestOther'], [], 'other/package') + (self.records() if records is None else records)
        receipt = capture('invocations/ordinary', ['go', 'test', '-json', '-timeout=10m'] + definition['packages'],
                          ''.join(json.dumps(e) + '\n' for e in events), exit_code)
        save(base / 'context.json', context)
        save(base / 'package-checker.json', dict(errors=[], packages=self.package_census))
        save(base / 'plan.json', dict(shard=self.owner, context=context, invocations=[definition]))
        save(base / 'manifest.json', dict(state='finished', errors=[], context=context,
             evidence_qualification='parent-exit-observation', cleanup_status='not_observed',
             invocations=[dict(definition, **receipt)]))
        for name in ('checker.json', 'checker-final.json'):
            save(base / name, dict(state='checked', errors=[]))
        return context

    def normal(self, base):
        return self.summary.summarize_linux_normal(base, self.revision, self.toolchain)

    def mutate_json(self, base, name, mutate):
        value = json.loads((base / name).read_text()); mutate(value)
        self.runner['save'](base / name, value)

    def test_inventory_matches_all_named_declarations_and_exact_race_selector(self):
        sources = [ROOT / 'internal/managedprocess' / name for name in
                   ('process_linux_supervision_test.go', 'linux_census_adapter_linux_test.go')]
        declarations = [re.findall(r'^func (Test\w+)\(t \*testing.T\)', p.read_text(), re.M) for p in sources]
        self.assertEqual(list(map(len, declarations)), [29, 5])
        self.assertEqual(set(sum(declarations, [])), set(self.summary.LINUX_REQUIRED_ROOTS))
        self.assertEqual(len(self.summary.LINUX_REQUIRED_ROOTS), 34)
        roots = self.summary.LINUX_REQUIRED_ROOTS
        groups = [sum(r == 'TestOwnedLinuxFixture' for r in roots),
                  sum(r.startswith('TestOwnedLinuxNative') for r in roots),
                  sum(r.startswith('TestOwnedLinux') and r != 'TestOwnedLinuxFixture' and not r.startswith('TestOwnedLinuxNative') for r in roots),
                  sum(r.startswith('TestLinuxExportV1Owner') for r in roots),
                  sum(r.startswith('TestLinuxHistoryPure') for r in roots),
                  sum(r.startswith('TestNativeLinuxCensus') for r in roots)]
        self.assertEqual(groups, [1, 6, 11, 4, 7, 5])
        selected = {r for r in roots if re.fullmatch(self.summary.LINUX_RACE_SELECTOR, r)}
        self.assertEqual(selected, set(self.summary.LINUX_RACE_ROOTS))
        self.assertEqual(len(self.summary.LINUX_RACE_ROOTS), 16)
        for r in roots:
            self.assertIsNone(re.fullmatch(self.summary.LINUX_RACE_SELECTOR, r + 'Extra'))
        text = sources[0].read_text()
        for child in self.summary.LINUX_REQUIRED_SUBCASES:
            root, case = child.split('/')
            body = re.search(r'^func ' + root + r'\(.*?(?=^func |\Z)', text, re.M | re.S)[0]
            self.assertIn('"' + case + '"', body)
            self.assertIn('t.Run(', body)
        self.assertEqual(len(self.summary.LINUX_REQUIRED_SUBCASES), 8)

    def test_normal_complete_and_every_missing_root_or_subcase(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td); self.fixture(base)
            self.assertTrue(self.normal(base)['race_ready'])
            for test in self.summary.LINUX_REQUIRED_ROOTS + self.summary.LINUX_REQUIRED_SUBCASES:
                records = [e for e in self.records() if e.get('Test') != test]
                self.fixture(base, records)
                result = self.normal(base)
                self.assertEqual(result['status'], 'failure', test)
                self.assertFalse(result['race_ready'], test)

    def test_normal_owner_comes_from_canonical_manifest_not_evidence(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td); self.fixture(base)
            plan = json.loads((base / 'plan.json').read_text())
            self.assertEqual(plan['shard'], self.owner)
            self.assertEqual(self.normal(base)['status'], 'success')
            for old_owner in self.non_owners:  # includes the displaced linux-4 owner
                self.mutate_json(base, 'plan.json', lambda v: v.update(shard=old_owner))
                self.assertEqual(self.normal(base)['status'], 'failure')
            self.fixture(base)
            self.mutate_json(base, 'package-checker.json', lambda v: v['packages']['linux'].remove(self.summary.LINUX_PACKAGE))
            self.assertEqual(self.normal(base)['status'], 'failure')
            self.fixture(base)
            self.mutate_json(base, 'package-checker.json', lambda v: v.update(errors=['failed']))
            self.assertEqual(self.normal(base)['status'], 'failure')

    def test_normal_identity_and_quarantine_gates(self):
        mutations = [
            ('manifest.json', lambda v: v.update(state='quarantined')),
            ('manifest.json', lambda v: v.update(evidence_qualification='quarantined-mutable')),
            ('manifest.json', lambda v: v.update(cleanup_status='externally-unresolved')),
            ('manifest.json', lambda v: v['invocations'][0].update(capture_stability='quarantined-mutable')),
            ('manifest.json', lambda v: v.update(invocations=[])),
            ('manifest.json', lambda v: v['invocations'].append(copy.deepcopy(v['invocations'][0]))),
            ('manifest.json', lambda v: v['invocations'][0].update(id='wrong')),
            ('manifest.json', lambda v: v['invocations'][0].update(stdout='missing.jsonl')),
            ('manifest.json', lambda v: v['invocations'][0].update(stdout_sha256='wrong')),
            ('manifest.json', lambda v: v['invocations'][0].update(state='running')),
            ('manifest.json', lambda v: v['invocations'].append(dict(id='unrelated', packages=['unrelated'], state='running'))),
            ('plan.json', lambda v: v.update(shard=self.non_owners[0])),
            ('plan.json', lambda v: v['invocations'][0].update(selector='^TestMissing$')),
            ('plan.json', lambda v: v['invocations'][0].update(packages=['wrong/package'])),
            ('context.json', lambda v: v.update(revision='b' * 40)),
            ('context.json', lambda v: v.update(toolchain='wrong')),
            ('context.json', lambda v: v.update(goarch='arm64')),
            ('context.json', lambda v: v.update(cgo_enabled='0')),
            ('context/toolchain/command.json', lambda v: v.update(stdout_sha256='wrong')),
            ('context/revision/command.json', lambda v: v.update(argv=['wrong'])),
            ('invocations/ordinary/command.json', lambda v: v.update(argv=['wrong'])),
            ('checker-final.json', lambda v: v.update(state='not_run')),
        ]
        for name, mutate in mutations:
            with self.subTest(file=name, mutate=mutate), tempfile.TemporaryDirectory() as td:
                base = Path(td); self.fixture(base); self.mutate_json(base, name, mutate)
                result = self.normal(base)
                self.assertEqual(result['status'], 'failure', result)
                self.assertFalse(result['race_ready'], result)
        with tempfile.TemporaryDirectory() as td:
            self.assertFalse(self.normal(Path(td))['race_ready'])

    def test_other_package_failure_retained_but_own_failure_blocks(self):
        for failed_package in ('other/package', self.summary.LINUX_PACKAGE):
            with self.subTest(package=failed_package), tempfile.TemporaryDirectory() as td:
                base = Path(td); self.fixture(base)
                raw = base / 'invocations/ordinary/stdout.jsonl'
                events = [json.loads(line) for line in raw.read_text().splitlines()]
                for event in events:
                    if event['Package'] == failed_package and event['Action'] == 'pass': event['Action'] = 'fail'
                raw.write_text(''.join(json.dumps(e) + '\n' for e in events))
                digest = hashlib.sha256(raw.read_bytes()).hexdigest()
                self.mutate_json(base, 'invocations/ordinary/command.json', lambda v: v.update(stdout_sha256=digest, exit_code=1))
                self.mutate_json(base, 'manifest.json', lambda v: v['invocations'][0].update(stdout_sha256=digest, exit_code=1))
                result = self.normal(base)
                self.assertEqual(result['race_ready'], failed_package != self.summary.LINUX_PACKAGE, result)
                self.assertIn({'package': failed_package, 'status': 'fail'}, result['packages'])
                self.mutate_json(base, 'manifest.json', lambda v: v.update(cleanup_status='externally-unresolved'))
                self.assertFalse(self.normal(base)['race_ready'])

    def workflow_code(self, name):
        text = (ROOT / '.github/workflows/ci.yml').read_text()
        block = text.split('      - name: ' + name + '\n', 1)[1].split('      - name:', 1)[0]
        return textwrap.dedent(block.split("          python3 - <<'PY'\n", 1)[1].split('          PY\n', 1)[0])

    def test_normal_workflow_nonexecuting_and_missing_is_failure(self):
        code = self.workflow_code('Validate Linux supervision normal witness')
        for valid in (True, False):
            with self.subTest(valid=valid), tempfile.TemporaryDirectory() as td:
                base = Path(td) / 'normal'; self.fixture(base)
                env = dict(RUNNER_TEMP=td, GITHUB_SHA=self.revision, GITHUB_OUTPUT=str(Path(td)/'outputs'),
                           NORMAL_EVIDENCE=str(base) if valid else '')
                runner = dict(self.runner, launch=mock.Mock(side_effect=AssertionError('normal must not execute')))
                real_run_path = runpy.run_path
                def load(path):
                    return runner if Path(path).name == 'run-ci-shard.py' else real_run_path(path)
                with mock.patch.dict(os.environ, env), mock.patch('runpy.run_path', side_effect=load), \
                     mock.patch('subprocess.run', side_effect=AssertionError('normal must not execute')):
                    with self.assertRaises(SystemExit) as stopped: exec(compile(code, 'normal-workflow', 'exec'), {})
                self.assertEqual(stopped.exception.code, 0 if valid else 1)
                runner['launch'].assert_not_called()
                outputs = dict(line.split('=', 1) for line in Path(env['GITHUB_OUTPUT']).read_text().splitlines())
                self.assertEqual(outputs['race_ready'], str(valid).lower())
                self.assertEqual(json.loads((Path(outputs['evidence'])/'go-test-summary.json').read_text())['race_ready'], valid)

    def test_race_workflow_capture_exactly_once_and_fail_closed(self):
        code = self.workflow_code('Check Linux supervision race witness')
        roots = self.summary.LINUX_RACE_ROOTS
        passing = self.records(roots)
        cases = {
            'pass': passing,
            'missing': [e for e in passing if e.get('Test') != roots[0]],
            'subcase': [e for e in passing if e.get('Test') != self.summary.LINUX_REQUIRED_SUBCASES[0]],
            'skip': [dict(e, Action='skip') if e.get('Test') == roots[0] and e['Action']=='pass' else e for e in passing],
            'extra': self.records(roots + ('TestExtra',)),
            'missing-run': [e for e in passing if not(e.get('Test') == roots[0] and e['Action']=='run')],
            'fail-then-pass': passing[:2] + [dict(passing[1], Action='fail')] + passing[2:],
        }
        for mode in (*cases, 'nonzero', 'timeout', 'signal', 'blocked'):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as td:
                base = Path(td)/'normal'; self.fixture(base)
                normal = self.normal(base); normal['normal_evidence'] = str(base)
                if mode == 'blocked': normal['race_ready'] = False
                self.runner['save'](base/'go-test-summary.json', normal)
                calls = []
                def fake(argv, out, err):
                    calls.append(argv)
                    pending = json.loads((out.parent.parent/'manifest.json').read_text())
                    self.assertEqual(pending['state'], 'pending')
                    out.write_text(''.join(json.dumps(e)+'\n' for e in cases.get(mode, passing)))
                    err.write_text('panic: test timed out after 1m0s\n' if mode == 'timeout' else '')
                    return {'nonzero': 1, 'signal': -15}.get(mode, 0)
                env = dict(RUNNER_TEMP=td, NORMAL_WITNESS=str(base))
                with mock.patch.dict(os.environ, env), mock.patch('runpy.run_path', return_value=dict(self.runner, launch=fake)):
                    with self.assertRaises(SystemExit) as stopped: exec(compile(code, 'race-workflow', 'exec'), {})
                self.assertEqual(stopped.exception.code == 0, mode == 'pass')
                if mode == 'blocked':
                    self.assertEqual(calls, []); continue
                self.assertEqual(calls, [['go', 'test', '-json', '-race', '-count=1', '-timeout=60s',
                                         '-run', self.summary.LINUX_RACE_SELECTOR, './internal/managedprocess']])
                racebase, = Path(td).glob('go-test-linux-supervision-race-*')
                receipt = json.loads((racebase/'manifest.json').read_text())
                result = json.loads((racebase/'go-test-summary.json').read_text())
                self.assertEqual(receipt['roots'], list(roots))
                self.assertEqual(receipt['context'], normal['context'])
                self.assertEqual(result['context'], normal['context'])
                self.assertEqual(result['status'], 'success' if mode == 'pass' else 'failure')
                for file in ('stdout.jsonl', 'stderr.txt', 'command.json'):
                    self.assertTrue((racebase/'linux-supervision-race'/file).is_file())
                if mode in ('timeout', 'signal'):
                    self.assertEqual(receipt['capture_stability'], 'quarantined-mutable')
                    self.assertNotIn('stdout_sha256', receipt)


class InvocationSummaryTest(unittest.TestCase):
    def setUp(self):
        self.module = runpy.run_path(str(SCRIPT))
        self.definition = {'id': 'batch-1', 'packages': ['p/a'],
                           'roots': ['TestA', 'TestHelper', 'Example', 'FuzzSeeds'],
                           'selector': '^(TestA|TestHelper|Example|FuzzSeeds)$'}

    def stream(self):
        result = [{'Action': 'start', 'Package': 'p/a'}]
        for root in self.definition['roots']:
            result.append({'Action': 'run', 'Package': 'p/a', 'Test': root})
            if root == 'FuzzSeeds':
                result.extend([{'Action': 'run', 'Package': 'p/a', 'Test': root + '/seed#0'},
                               {'Action': 'pass', 'Package': 'p/a', 'Test': root + '/seed#0'}])
            result.append({'Action': 'skip' if root == 'TestHelper' else 'pass', 'Package': 'p/a', 'Test': root})
        result.append({'Action': 'pass', 'Package': 'p/a'})
        return result

    def reconcile(self, records, **changes):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td)
            (base / 'raw').write_text(''.join(json.dumps(e) + '\n' for e in records))
            invocation = dict(self.definition, stdout='raw', state='finished', exit_code=0)
            invocation.update(changes)
            return self.module['reconcile_invocation'](invocation, base)

    def test_go_examples_fuzz_seeds_and_explicit_skip(self):
        result = self.reconcile(self.stream())
        self.assertEqual(result['errors'], [])
        self.assertEqual(result['root_count'], 4)
        self.assertEqual(result['skips'][0]['test'], 'TestHelper')
        self.assertTrue(result['skips'][0]['explanation'])

    def test_pure_red_root_accounting_controls(self):
        records = self.stream()
        cases = {
            'omit-root': [e for e in records if e.get('Test') != 'TestA'],
            'duplicate-run': records[:2] + [records[1]] + records[2:],
            'duplicate-terminal': records[:3] + [records[2]] + records[3:],
            'extra-root': [dict(e, Test='TestExtra') if e.get('Test') == 'TestA' else e for e in records],
            'unfinished-root': [e for e in records if not (e.get('Test') == 'TestA' and e['Action'] == 'pass')],
            'unfinished-child': [e for e in records if not (e.get('Test') == 'FuzzSeeds/seed#0' and e['Action'] == 'pass')],
            'missing-package-terminal': records[:-1],
            'duplicate-package-terminal': records + [records[-1]],
            'terminal-before-run': records[:1] + [records[2], records[1]] + records[3:],
        }
        for name, mutated in cases.items():
            with self.subTest(control=name):
                self.assertTrue(self.reconcile(mutated)['errors'])
        self.assertTrue(self.reconcile(records, state='running')['errors'])
        self.assertTrue(self.reconcile(records, exit_code=1)['errors'])

    def test_unsafe_manifest_paths_rejected_before_any_stream_open(self):
        for state in ('finished', 'pending', 'cancelled'):
            for stream in ('stdout', 'stderr'):
                for unsafe in ('../outside', '/outside', 'nested/../../outside'):
                    item = dict(self.definition, stdout='raw', stderr='err', state=state, exit_code=0)
                    item[stream] = unsafe
                    with self.subTest(state=state, stream=stream, unsafe=unsafe), mock.patch.object(Path, 'open', side_effect=OSError('spy blocked read')) as opened, mock.patch.object(self.module['os'], 'open', side_effect=OSError('spy blocked descriptor')) as descriptor:
                        summary = self.module['summarize_manifest']({'state': 'finished', 'invocations': [item]},
                            {'invocations': [self.definition]}, Path('/safe'))
                        self.assertEqual(summary['status'], 'failure')
                        opened.assert_not_called()
                        descriptor.assert_not_called()

    def test_symlink_escape_rejected_before_read(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td) / 'artifact'; base.mkdir()
            outside = Path(td) / 'outside'; outside.mkdir()
            (outside / 'raw').write_text('must never be read')
            (base / 'link').symlink_to(outside, target_is_directory=True)
            for target in ('link/raw', 'link'):
                item = dict(self.definition, stdout=target, stderr='err', state='pending', exit_code=None)
                with self.subTest(target=target), mock.patch.object(Path, 'open', side_effect=OSError('spy blocked read')) as opened, mock.patch.object(self.module['os'], 'open', side_effect=OSError('spy blocked descriptor')) as descriptor:
                    summary = self.module['summarize_manifest']({'state': 'finished', 'invocations': [item]},
                        {'invocations': [self.definition]}, base)
                    self.assertEqual(summary['status'], 'failure')
                    opened.assert_not_called()
                    descriptor.assert_not_called()

    def test_symlink_swap_between_admission_and_open_cannot_read_outside(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td) / 'artifact'; base.mkdir()
            outside = Path(td) / 'outside'; outside.write_text('must never be read')
            (base / 'raw').write_text('initial regular file')
            original_open = self.module['os'].open
            def swapped(path, flags, **kwargs):
                if path == 'raw':
                    (base / 'raw').unlink()
                    (base / 'raw').symlink_to(outside)
                return original_open(path, flags, **kwargs)
            with mock.patch.object(self.module['os'], 'open', swapped), mock.patch.object(self.module['os'], 'fdopen', side_effect=AssertionError('outside read')) as reader:
                result = self.module['reconcile_invocation'](dict(self.definition, stdout='raw', state='finished', exit_code=0), base)
                self.assertTrue(result['errors'])
                reader.assert_not_called()

    def test_child_output_is_not_an_event(self):
        records = self.stream()
        records.insert(2, {'Action': 'output', 'Package': 'p/a', 'Test': 'TestA',
                           'Output': '{"Action":"pass","Package":"child","Test":"TestExtra"}\n'})
        self.assertFalse(self.reconcile(records)['errors'])

    def test_first_failure_and_unfinished_tail_cannot_be_masked(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td)
            definitions = [dict(self.definition, id='batch-1'), dict(self.definition, id='batch-2')]
            invocations = []
            for index, definition in enumerate(definitions):
                records = self.stream()
                records[-1]['Action'] = 'fail' if index == 0 else 'pass'
                name = str(index) + '.jsonl'
                (base / name).write_text(''.join(json.dumps(e) + '\n' for e in records))
                (base / (name + '.stderr')).write_text('')
                invocations.append(dict(definition, stdout=name, stderr=name + '.stderr', state='finished',
                                        stdout_sha256=hashlib.sha256((base / name).read_bytes()).hexdigest(),
                                        stderr_sha256=hashlib.sha256(b'').hexdigest(), exit_code=1 if index == 0 else 0))
            manifest = {'state': 'finished', 'invocations': invocations, 'blocked_packages': []}
            plan = {'invocations': definitions, 'blocked_packages': []}
            summary = self.module['summarize_manifest'](manifest, plan, base)
            self.assertEqual(summary['status'], 'failure')
            self.assertEqual(summary['packages'], [{'package': 'p/a', 'status': 'fail'}])
            self.assertEqual(summary['logical_package_count'], 1)
            self.assertEqual(summary['invocation_count'], 2)
            # Positive control: same valid receipts and complete work, no early failure.
            (base / '0.jsonl').write_text(''.join(json.dumps(e) + '\n' for e in self.stream()))
            manifest['invocations'][0]['stdout_sha256'] = hashlib.sha256((base / '0.jsonl').read_bytes()).hexdigest()
            manifest['invocations'][0]['exit_code'] = 0
            self.assertEqual(self.module['summarize_manifest'](manifest, plan, base)['status'], 'success')
            del manifest['invocations'][-1]
            self.assertEqual(self.module['summarize_manifest'](manifest, plan, base)['status'], 'failure')


class GoplsBuildIdentityTest(unittest.TestCase):
    def setUp(self):
        self.module = runpy.run_path(str(SCRIPT))
        self.path = '/not-executed/gopls'
        self.text = (self.path + ': go1.27.4\n\tpath\tgolang.org/x/tools/gopls\n'
                     '\tmod\tgolang.org/x/tools/gopls\tv0.23.0\th1:fixture\n')

    def test_supported_build_identity(self):
        # Metadata-only qualification; no executable is opened or launched.
        self.module['_gopls_build_identity'](self.text, self.path)

    def test_rejects_other_build_identities(self):
        cases = {
            'old-toolchain': self.text.replace('go1.27.4', 'go1.26.5'),
            'earlier-patch': self.text.replace('go1.27.4', 'go1.27.3'),
            'later-patch': self.text.replace('go1.27.4', 'go1.27.5'),
            'future-toolchain': self.text.replace('go1.27.4', 'go1.28.0'),
            'development-toolchain': self.text.replace('go1.27.4', 'devel go1.27.4'),
            'wrong-executable-path': self.text.replace(self.path, '/other/gopls'),
            'wrong-module-version': self.text.replace('v0.23.0', 'v0.23.1'),
            'wrong-module': self.text.replace('\tmod\tgolang.org/x/tools/gopls', '\tmod\texample.org/gopls'),
            'wrong-path-entry': self.text.replace('\tpath\tgolang.org/x/tools/gopls', '\tpath\texample.org/gopls'),
            'duplicate-module': self.text + '\tmod\tgolang.org/x/tools/gopls\tv0.23.0\th1:fixture\n',
            'duplicate-path': self.text + '\tpath\tgolang.org/x/tools/gopls\n',
            'replacement': self.text + '\t=>\tlocal/replacement\n',
            'leading-output': 'unexpected\n' + self.text,
            'empty': '',
        }
        for name, text in cases.items():
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'module/version/toolchain identity mismatch'):
                self.module['_gopls_build_identity'](text, self.path)


if __name__ == "__main__":
    unittest.main()
