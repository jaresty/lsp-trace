"""Full-suite guards: discovery is the denominator, never a selection allowlist.

Replaces the old selector/shard/lane contract; durable subprocess recorder guards
below are retained unchanged. Unit fixtures use arbitrary package-qualified names.
"""
import contextlib
import io
import json
from pathlib import Path
import tempfile
import time
import threading
import unittest
from unittest.mock import patch
import check_native_contracts as check


def encoded(events):
    return '\n'.join(map(json.dumps, events))


def events_for(roots, empty=()):
    packages = sorted({p for p, _ in roots} | set(empty))
    events = [{'Action': 'start', 'Package': p} for p in packages]
    for p, n in sorted(roots):
        events.extend({'Action': a, 'Package': p, 'Test': n} for a in ('run', 'pass'))
    events.extend({'Action': 'skip' if p in empty else 'pass', 'Package': p} for p in packages)
    return events


class FullSuiteContracts(unittest.TestCase):
    ROOTS = {('lsp-trace/new-package', 'TestNew'), ('lsp-trace/inventory', 'TestSame'),
             ('lsp-trace/cmd/lsp-trace', 'TestSame'), ('lsp-trace/new-package', 'ExampleExample'),
             ('lsp-trace/new-package', 'FuzzSeed')}
    PACKAGES = {p for p, _ in ROOTS} | {'lsp-trace/no-tests'}

    def result(self, events):
        return check.validate_tests(encoded(events), self.ROOTS, self.PACKAGES)

    def test_full_terminal_accounting_and_no_tests_package(self):
        result = self.result(events_for(self.ROOTS, {'lsp-trace/no-tests'}))
        self.assertEqual(result['errors'], [])
        self.assertEqual(result['root_counts'], {'pass': 5, 'fail': 0, 'skip': 0})
        self.assertEqual(result['no_test_packages'], ['lsp-trace/no-tests'])

    def test_every_binding_and_terminal_required(self):
        base = events_for(self.ROOTS, {'lsp-trace/no-tests'})
        for p, n in self.ROOTS:
            for mutation in ('missing-run', 'missing-terminal', 'wrong-package', 'duplicate-run', 'duplicate-terminal', 'skip', 'fail'):
                with self.subTest(root=(p, n), mutation=mutation):
                    events = []
                    for original in base:
                        event = dict(original)
                        if (event.get('Package'), event.get('Test')) == (p, n):
                            if mutation == 'missing-run' and event['Action'] == 'run': continue
                            if mutation == 'missing-terminal' and event['Action'] == 'pass': continue
                            if mutation == 'wrong-package': event['Package'] = 'lsp-trace/other'
                            if mutation in ('skip', 'fail') and event['Action'] == 'pass': event['Action'] = mutation
                            if mutation == 'duplicate-run' and event['Action'] == 'run': events.append(dict(event))
                            if mutation == 'duplicate-terminal' and event['Action'] == 'pass': events.append(dict(event))
                        events.append(event)
                    self.assertTrue(self.result(events)['errors'])

    def test_subtests_and_package_failures_are_not_hidden(self):
        base = events_for(self.ROOTS, {'lsp-trace/no-tests'})
        for terminal in ('skip', 'fail', None):
            events = base + [{'Action': 'run', 'Package': 'lsp-trace/inventory', 'Test': 'TestSame/child'}]
            if terminal: events += [{'Action': terminal, 'Package': 'lsp-trace/inventory', 'Test': 'TestSame/child'}]
            self.assertTrue(self.result(events)['errors'])
        for p in self.PACKAGES:
            for mutation in ('missing', 'failed', 'duplicate'):
                events = [e for e in base if not (mutation == 'missing' and e['Package'] == p and e['Action'] in ('pass', 'skip') and not e.get('Test'))]
                if mutation != 'missing': events.append({'Action': 'fail' if mutation == 'failed' else 'pass', 'Package': p})
                self.assertTrue(self.result(events)['errors'])
        for p in {p for p, _ in self.ROOTS}:
            events = [dict(e, Action='skip') if e['Package'] == p and e['Action'] == 'pass' and not e.get('Test') else e for e in base]
            self.assertTrue(self.result(events)['errors'])

    def test_malformed_and_unexpected_events(self):
        base = events_for(self.ROOTS, {'lsp-trace/no-tests'})
        for extra in (None, [], {}, {'Action': 'mystery', 'Package': 'lsp-trace/inventory'},
                      {'Action': 'output', 'Package': 'lsp-trace/inventory'},
                      {'Action': 'build-fail', 'Package': 'lsp-trace/inventory'},
                      {'Action': 'run', 'Package': 'lsp-trace/inventory', 'Test': 'TestUnexpected'}):
            self.assertTrue(self.result(base + [extra])['errors'])
        with self.assertRaises(ValueError): check.validate_tests('not JSON', self.ROOTS, self.PACKAGES)
        with self.assertRaises(RuntimeError): check.validate_tests('', set(), self.PACKAGES)

    def test_duplicate_record_keys_are_rejected(self):
        for key in ('Action', 'Package', 'Test'):
            value = {'Action': 'skip', 'Package': 'hidden', 'Test': 'Hidden'}[key]
            wire = '{' + json.dumps(key) + ':' + json.dumps(value) + ',"Action":"pass","Package":"lsp-trace/inventory","Test":"TestSame"}'
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, 'duplicate JSON key'):
                check.validate_tests(wire, self.ROOTS, self.PACKAGES)
        with self.assertRaisesRegex(ValueError, 'duplicate JSON key'):
            check.json_stream('{"Module":{"Main":false,"Main":true}}')

    def test_native_action_field_shapes(self):
        base = events_for(self.ROOTS, {'lsp-trace/no-tests'})
        p, name = 'lsp-trace/inventory', 'TestSame'
        for action in ('run', 'pause', 'cont'):
            with self.subTest(action=action):
                self.assertTrue(self.result(base + [{'Action': action, 'Package': p}])['errors'])
        for action in ('start', 'build-output', 'build-fail'):
            with self.subTest(action=action):
                self.assertTrue(self.result(base + [{'Action': action, 'Package': p, 'Test': name, 'Output': 'x'}])['errors'])
        for value in (None, 3, [], {}):
            self.assertTrue(self.result(base + [{'Action': 'output', 'Package': p, 'Output': value}])['errors'])
        parallel = [{'Action': a, 'Package': p, 'Test': name} for a in ('pause', 'cont')]
        self.assertFalse(self.result(base + parallel)['errors'])
        # Go 1.27 `go help buildjson`: BuildEvents use ImportPath, not Package.
        output = {'Action': 'build-output', 'ImportPath': 'dependency [test variant]', 'Output': 'compiler diagnostic\n'}
        self.assertFalse(self.result(base + [output])['errors'])
        self.assertTrue(self.result(base + [{'Action': 'build-fail', 'ImportPath': 'dependency'}])['errors'])
        self.assertTrue(self.result(base + [{'Action': 'build-output', 'ImportPath': 'dependency'}])['errors'])
        self.assertTrue(self.result(base + [{'Action': 'build-start', 'ImportPath': 'dependency'}])['errors'])

    def discovery(self):
        events = []
        for p in self.PACKAGES:
            events.append({'Action': 'start', 'Package': p})
            for q, n in sorted(self.ROOTS):
                if p == q: events.append({'Action': 'output', 'Package': p, 'Output': n + '\n'})
            events.append({'Action': 'output', 'Package': p, 'Output': 'BenchmarkNotRun\n'})
            events.append({'Action': 'pass' if any(q == p for q, _ in self.ROOTS) else 'skip', 'Package': p})
        return events

    def test_unfiltered_discovery_includes_new_packages_duplicate_names_examples_fuzz(self):
        self.assertEqual(check.discover_tests(self.PACKAGES, encoded(self.discovery())), self.ROOTS)
        for event in (None, {'Action': 'fail', 'Package': 'lsp-trace/inventory'},
                      {'Action': 'output', 'Package': 'unknown', 'Output': 'TestLost\n'},
                      {'Action': 'run', 'Package': 'lsp-trace/inventory', 'Test': 'TestSame'}):
            with self.assertRaises(RuntimeError): check.discover_tests(self.PACKAGES, encoded(self.discovery() + [event]))
        with self.assertRaises(RuntimeError): check.discover_tests(self.PACKAGES | {'missing'}, encoded(self.discovery()))
        skipped = [dict(e, Action='skip') if e['Action'] == 'pass' else e for e in self.discovery()]
        with self.assertRaisesRegex(RuntimeError, 'discovery skipped package'):
            check.discover_tests(self.PACKAGES, encoded(skipped))
        output = {'Action': 'build-output', 'ImportPath': 'dependency', 'Output': 'diagnostic\n'}
        self.assertEqual(check.discover_tests(self.PACKAGES, encoded(self.discovery() + [output])), self.ROOTS)

    def test_one_full_command_failure_retains_all_counts(self):
        for code, terminal in ((0, 'pass'), (1, 'fail'), (0, 'skip'), (7, 'pass')):
            with self.subTest(code=code, terminal=terminal), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                events = events_for(self.ROOTS, {'lsp-trace/no-tests'})
                if terminal != 'pass':
                    events = [dict(e, Action=terminal) if e.get('Test') == 'TestNew' and e['Action'] == 'pass' else e for e in events]
                status = {}
                response = check.subprocess.CompletedProcess([], code, encoded(events), '')
                with patch.object(recorder, 'capture', return_value=response) as call:
                    if code or terminal != 'pass':
                        with self.assertRaisesRegex(RuntimeError, 'all tests required'): check.run_full_tests(recorder, self.ROOTS, self.PACKAGES, status)
                    else: check.run_full_tests(recorder, self.ROOTS, self.PACKAGES, status)
                self.assertEqual(call.call_count, 1)
                self.assertEqual(call.call_args.args[0], ['go', 'test', '-json', '-count=1', '-timeout=10m', './...'])
                self.assertEqual(status['go_returncode'], code)
                self.assertEqual(status['tests']['attempted_roots'], len(self.ROOTS))
                self.assertEqual(json.loads((Path(tmp) / 'status.json').read_text()), json.loads(json.dumps(status)))

    def test_all_python_discovery_and_workflow_once_even_after_failure(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder, status = check.Recorder(Path(tmp), {}), {'phases': {}}
            ok = check.subprocess.CompletedProcess([], 0, '', 'Ran 2 tests in 0.001s\n\nOK\n')
            with patch.object(recorder, 'capture', side_effect=[RuntimeError('controlled failure'), ok, ok]) as command:
                check.run_python_checks(recorder, status)
            self.assertEqual([c.args[0] for c in command.call_args_list], [
                [check.sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts', '-p', 'test_*.py', '-v'],
                [check.sys.executable, '-m', 'unittest', 'discover', '-s', 'tests/e2e', '-p', 'test_*.py', '-v'],
                [check.sys.executable, str(check.E2E / 'workflow_cli.py')]])
            self.assertIn('controlled failure', status['phases']['python-scripts'])
            self.assertEqual(status['phases']['python-workflow'], 'passed')

    def test_python_skips_empty_and_missing_summary_fail(self):
        for summary in ('Ran 0 tests in 0s\n\nOK\n', 'Ran 1 test in 0s\n\nOK (skipped=1)\n',
                        'Ran 1 test in 0s\n\nOK (expected failures=1)\n', ''):
            with self.subTest(summary=summary), tempfile.TemporaryDirectory() as tmp:
                recorder, status = check.Recorder(Path(tmp), {}), {'phases': {}}
                result = check.subprocess.CompletedProcess([], 0, '', summary)
                with patch.object(recorder, 'capture', return_value=result):
                    check.run_python_checks(recorder, status)
                self.assertNotEqual(status['phases']['python-scripts'], 'passed')
                self.assertNotEqual(status['phases']['python-e2e-support'], 'passed')
                self.assertEqual(status['phases']['python-workflow'], 'passed')

    def test_native_export_receipt_required(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp) / 'native.json'
            with self.assertRaises(RuntimeError): check.validate_native_fixture(p, 'binary')
            raw = b'[{"ID":"root"}]'
            p.write_bytes(raw)
            receipt = {'binary_sha256': 'binary', 'section': 'root', 'member_id': '-', 'roots': ['root'],
                       'section_bytes': 42, 'section_sha256': 'sha256:' + 'a'*64,
                       'native_bytes': len(raw), 'native_sha256': check.hashlib.sha256(raw).hexdigest()}
            rp = p.with_suffix('.receipt.json')
            rp.write_text(json.dumps(receipt))
            self.assertEqual(check.validate_native_fixture(p, 'binary'), receipt)
            for key, value in {'binary_sha256': 'other', 'section': 'other', 'member_id': 'other', 'roots': [],
                               'section_bytes': 0, 'section_sha256': 'bad', 'native_bytes': 0, 'native_sha256': 'bad'}.items():
                rp.write_text(json.dumps(dict(receipt, **{key: value})))
                with self.assertRaises(RuntimeError): check.validate_native_fixture(p, 'binary')

    def test_provider_resolve_and_pin_no_install(self):
        with patch.object(check.shutil, 'which', return_value=None):
            for env in ({}, {'MINIMAL_LIVE_GOPLS': 'gopls'}):
                with self.assertRaisesRegex(RuntimeError, 'installed absolute'): check.provider_path(env)
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp).resolve() / 'gopls'; p.write_bytes(b'fixture'); p.chmod(0o700)
            self.assertEqual(check.provider_path({'MINIMAL_LIVE_GOPLS': str(p)}), str(p))
            with patch.object(check.shutil, 'which', return_value=str(p)):
                self.assertEqual(check.provider_path({'PATH': 'fixture'}), str(p))
        check.validate_provider(check.GOPLS_VERSION + '\n')
        with self.assertRaises(RuntimeError): check.validate_provider('wrong version')

    def test_no_selection_options_or_constants(self):
        with contextlib.redirect_stderr(io.StringIO()):
            for argv in (['--lane', 'all'], ['--offline-only'], ['--run', 'TestOne']):
                with self.assertRaises(SystemExit): check.options(argv)
        for name in ('TEST_NAMES', 'TEST_PATTERN', 'PACKAGES', 'SHARD_NAMES', 'LANES', 'selected_shards', 'lane_shards'):
            self.assertFalse(hasattr(check, name), name)
        with patch.dict(check.os.environ, {'GITHUB_ACTIONS': 'true'}):
            with self.assertRaises(RuntimeError): check.options(['--include-untracked-go'])
        import check_checkpoint
        self.assertIs(check_checkpoint.main, check.main)

    def test_tracking_dependencies_and_unique_evidence(self):
        check.validate_tracking({'a.go'}, {'a.go'})
        for tracked, present in ((set(), set()), ({'a.go'}, {'a.go', 'ignored.go'})):
            with self.assertRaises(RuntimeError): check.validate_tracking(tracked, present)
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            record = {'ImportPath': 'lsp-trace/new', 'Dir': str(root / 'new'), 'Module': {'Main': True, 'Dir': str(root)}}
            check.validate_dependencies([record], root)
            for change in ({'Dir': str(root.parent)}, {'Module': {'Replace': {'Dir': str(root)}}},
                           {'Module': {'Main': False, 'Dir': str(root)}}, {'DepsErrors': ['broken']}):
                with self.assertRaises(RuntimeError): check.validate_dependencies([dict(record, **change)], root)
            with self.assertRaises(RuntimeError): check.validate_dependencies([], root)
            with patch.object(check, 'EVIDENCE', root): self.assertNotEqual(check.new_evidence(), check.new_evidence())

    def test_three_os_one_entrypoint_and_aggregate(self):
        workflow = (check.ROOT / '.github/workflows/minimal-contracts.yml').read_text()
        for runner in ('ubuntu-latest', 'macos-latest', 'windows-latest'):
            self.assertIn('runs-on: ' + runner, workflow)
        self.assertNotIn('matrix.lane', workflow)
        self.assertNotIn('lane:', workflow)
        self.assertEqual(workflow.count('python scripts/check_native_contracts.py --prepare-output'), 3)
        self.assertEqual(workflow.count('python scripts/check_native_contracts.py --prepared-artifact'), 3)
        self.assertIn('timeout-minutes: 20', workflow)
        self.assertIn('go install golang.org/x/tools/gopls@v0.23.0', workflow)
        self.assertIn('run: go mod download', workflow)
        self.assertIn('if-no-files-found: error', workflow)
        for platform in ('darwin', 'linux', 'windows'):
            self.assertIn('needs: prepare-' + platform, workflow)
        self.assertIn('shard: [0, 1, 2, 3, 4, 5, 6, 7]', workflow)
        self.assertIn('--shard-count 8 --shard-index "$INDEX"', workflow)
        self.assertIn('uses: actions/download-artifact@v4', workflow)
        self.assertEqual(workflow.count('git config --global core.autocrlf false'), 7)
        self.assertEqual(workflow.count('git config --global core.eol lf'), 7)
        self.assertIn('--shard-count 8 --expect-platform', workflow)
        self.assertIn('--aggregate "$RUN_BASE/input" --aggregate-format prepared-v1', workflow)
        self.assertIn('--expect-platform darwin --expect-platform linux', workflow)
        self.assertIn('--expect-platform windows --expect-revision "$GITHUB_SHA"', workflow)
        # The executable all-job result gate moved to the installed assembler.
        from export_native_contracts import approvals_from_jobs
        jobs = {}
        for index, platform in enumerate(('darwin', 'linux', 'windows')):
            jobs['prepare-' + platform] = {'result': 'success', 'outputs': {
                'platform': platform, 'revision': 'a' * 40, 'sha256': 'b' * 64,
                'artifact-id': str(index + 1), 'artifact-digest': 'c' * 64}}
            jobs['workers-' + platform] = {'result': 'success'}
        for outcome in ('success', 'failure', 'cancelled', 'skipped', '', 'unknown'):
            jobs['workers-darwin']['result'] = outcome
            if outcome == 'success': approvals_from_jobs(jobs, 'a' * 40)
            else:
                with self.assertRaises(RuntimeError): approvals_from_jobs(jobs, 'a' * 40)

    def test_e2e_entrypoints_resolve_from_unrelated_cwd(self):
        with tempfile.TemporaryDirectory() as tmp:
            env = check.os.environ.copy(); env.pop('MINIMAL_LIVE_GOPLS', None)
            result = check.subprocess.run([check.sys.executable, str(check.E2E / 'workflow_cli.py')], cwd=tmp, env=env, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('set MINIMAL_LIVE_GOPLS', result.stderr)
            self.assertNotIn('ModuleNotFoundError', result.stderr)
            result = check.subprocess.run([check.sys.executable, str(check.E2E / 'workflow_actor.py'), 'relative', 'directory', 'run', '{}', 'author', 'valid'], cwd=tmp, env=env, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('absolute executable path', result.stderr)

class MainContracts(unittest.TestCase):
    ROOTS, PACKAGES, discovery = FullSuiteContracts.ROOTS, FullSuiteContracts.PACKAGES, FullSuiteContracts.discovery
    # Reuse arbitrary discovery bindings, not a source-root allowlist.
    def exercise(self, fault=None, workflow_fault=None):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve(); (root / 'go.mod').write_text('module lsp-trace\n')
            (root / 'fixture.go').write_text('package fixture\n')
            (root / 'NATIVE-QUALIFICATION.md').write_text('fixture qualification')
            workflow = root / '.github/workflows/minimal-contracts.yml'
            workflow.parent.mkdir(parents=True); workflow.write_text('fixture workflow')
            provider = root / 'gopls'; provider.write_bytes(b'provider'); provider.chmod(0o700)
            binary = root / 'evidence' / 'binary'; binary.parent.mkdir()
            evidence = root / 'records'; evidence.mkdir()
            calls = []
            def launch(command, **kwargs):
                calls.append(command)
                out, code = '', 0
                if command[0] == 'git':
                    out = 'fixture.go\0' if command[1] == 'ls-files' else 'fixture'
                elif command == [str(provider), 'version']:
                    out = 'wrong' if fault == 'provider' else check.GOPLS_VERSION
                elif command[:2] == ['go', 'env']:
                    out = json.dumps(dict(GOMOD=str(root/'go.mod'), GOOS='native', GOHOSTOS='other' if fault=='native' else 'native', GOARCH='arch', GOHOSTARCH='arch', GOEXE=''))
                elif command[:2] == ['go', 'list']:
                    if '-deps' in command:
                        out = json.dumps({'ImportPath':'lsp-trace/new', 'Dir':str(root), 'Module': {'Main':fault!='dependency','Dir':str(root)}})
                    else:
                        self.assertTrue(any(c == [check.sys.executable, str(check.E2E/'workflow_cli.py')] for c in calls[:-1]), 'discovery must follow generated workflow evidence')
                        out = encoded([{'ImportPath':p} for p in sorted(self.PACKAGES)])
                elif command[:3] == ['go','test','-list']:
                    expected = [check.sys.executable, str(check.E2E/'workflow_cli.py')]
                    if workflow_fault:
                        index = calls.index(expected)
                        if workflow_fault == 'missing': del calls[index]
                        elif workflow_fault == 'late': calls.append(calls.pop(index))
                        elif workflow_fault == 'wrong-command': calls[index] = ['not-python', expected[-1]]
                        elif workflow_fault == 'wrong-path': calls[index] = [expected[0], str(root/'other'/'workflow_cli.py')]
                        else: raise AssertionError(workflow_fault)
                    self.assertTrue(any(c == expected for c in calls[:-1]), 'discovery must follow generated workflow evidence')
                    out = encoded(self.discovery()[:-1] if fault=='discovery' else self.discovery())
                elif command[:2] == ['go','run']:
                    if fault=='guard': code=1
                elif command[:2] == ['go','build']:
                    if fault=='build': code=1
                    else: Path(command[command.index('-o')+1]).write_bytes(b'binary')
                elif command[:3] == ['go','test','-json']:
                    self.assertTrue(any(c == [check.sys.executable, str(check.E2E/'workflow_cli.py')] for c in calls[:-1]))
                    self.assertEqual(kwargs['env']['TRIAGE_REVIEW_BINARY'], str(binary))
                    self.assertEqual(kwargs['env']['MINIMAL_CLI_BINARY'], str(binary))
                    self.assertEqual(kwargs['env']['MINIMAL_LIVE_GOPLS'], str(provider))
                    for k,v in check.OFFLINE.items(): self.assertEqual(kwargs['env'][k],v)
                    events=events_for(self.ROOTS, {'lsp-trace/no-tests'})
                    if fault=='go-failure':
                        events=[dict(e,Action='fail') if e.get('Test')=='TestSame' and e['Action']=='pass' else e for e in events]; code=1
                    out=encoded(events)
                elif command[0] == check.sys.executable:
                    out = 'Ran 2 tests in 0.001s\n\nOK\n'
                    if command == [check.sys.executable, str(check.E2E/'workflow_cli.py')]:
                        self.assertFalse(any(c[:3]==['go','test','-json'] for c in calls))
                        p=Path(kwargs['env']['LSP_TRACE_READABLE_INPUT']); raw=b'[{"ID":"root"}]'; p.write_bytes(raw)
                        p.with_suffix('.receipt.json').write_text(json.dumps({'binary_sha256':check.hashlib.sha256(binary.read_bytes()).hexdigest(),'section':'root','member_id':'-','roots':['root'],'section_bytes':42,'section_sha256':'sha256:'+'a'*64,'native_bytes':len(raw),'native_sha256':check.hashlib.sha256(raw).hexdigest()}))
                        if fault=='fixture': p.write_bytes(b'changed')
                    if fault=='python': code=1
                else: raise AssertionError(command)
                kwargs['stdout'].write(out.encode()); kwargs['stderr'].write(b'controlled diagnostic' if code else b'')
                return check.subprocess.CompletedProcess(command,code)
            if fault=='tracking': (root/'extra.go').write_text('package extra\n')
            if fault=='custody': (root/'go.mod').write_text('module lsp-trace\nreplace x => ../x\n')
            with patch.object(check.platform, 'platform', return_value='fixture-host'), patch.object(check,'ROOT',root), patch.object(check,'E2E',root/'e2e'), \
                 patch.object(check,'new_evidence',return_value=evidence), patch.object(check,'resolve_binary',return_value=binary), \
                 patch.object(check.subprocess,'run',side_effect=launch), \
                 patch.dict(check.os.environ,{'MINIMAL_LIVE_GOPLS':str(provider)},clear=True), contextlib.redirect_stdout(io.StringIO()):
                if fault:
                    with self.assertRaises(RuntimeError): check.main([])
                else: check.main([])
                if fault in ('go-failure','python','fixture'):
                    self.assertEqual(sum(c == [check.sys.executable, str(check.E2E/'workflow_cli.py')] for c in calls), 1)
            status=json.loads((evidence/'status.json').read_text())
            return status,calls

    def test_main_full_order_and_terminal_receipts(self):
        status,calls=self.exercise()
        self.assertEqual(status['status'],'passed')
        self.assertEqual([c for c in calls if c[:3]==['go','test','-json']], [['go','test','-json','-count=1','-timeout=10m','./...']])
        self.assertIn(['go','list','-json','./...'],calls)
        self.assertIn(['go','list','-deps','-test','-json','./...'],calls)
        self.assertIn(['go','test','-list','.','-json','./...'],calls)
        self.assertEqual(status['tests']['discovered_roots'],len(self.ROOTS))
        self.assertEqual(status['mode'],'all-tests-required')
        import native_partition as partition
        partition.validate_stage_timings(status['timing'])
        stages = status['timing']['stages']
        self.assertEqual(set(stages), {'preparation', 'source-enumeration', 'source-hash',
            'dependency-validation', 'python-checks', 'fixture-validation', 'discovery',
            'package-discovery-validation', 'root-discovery-validation', 'go-tests', 'test-validation'})
        self.assertEqual(stages['dependency-validation']['parent'], 'preparation')
        self.assertEqual(stages['test-validation']['parent'], 'go-tests')

    def test_main_requires_exact_workflow_before_discovery(self):
        for fault in ('missing', 'late', 'wrong-command', 'wrong-path'):
            with self.subTest(fault=fault):
                with self.assertRaisesRegex(AssertionError, 'discovery must follow generated workflow evidence'):
                    self.exercise(workflow_fault=fault)

    def test_main_preflight_refusals(self):
        for fault in ('provider','native','dependency','guard','build','discovery','tracking','custody'):
            with self.subTest(fault=fault):
                status,calls=self.exercise(fault)
                self.assertEqual(status['status'],'failed')
                self.assertFalse(any(c[:3]==['go','test','-json'] for c in calls))

    def test_main_go_and_python_failure_still_run_entire_go(self):
        for fault in ('go-failure','python','fixture'):
            with self.subTest(fault=fault):
                status,calls=self.exercise(fault)
                self.assertEqual(status['status'],'failed')
                self.assertEqual(sum(c[:3]==['go','test','-json'] for c in calls),1)
                self.assertEqual(status['tests']['attempted_roots'],len(self.ROOTS))

    def test_main_status_persistence_keeps_primary_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            primary=RuntimeError('controlled first command failure'); attempts=[]; real=check.persist_status
            def persist(recorder,status):
                attempts.append(status['status'])
                if status['status'] == 'failed': raise OSError('controlled status persistence failure')
                real(recorder,status)
            with patch.object(check,'new_evidence',return_value=Path(tmp)),patch.object(check,'persist_status',side_effect=persist),patch.object(check.Recorder,'command',side_effect=primary),contextlib.redirect_stdout(io.StringIO()):
                with self.assertRaises(RuntimeError) as caught: check.main([])
            self.assertIs(caught.exception,primary)
            self.assertIn('controlled status persistence failure',str(primary.__notes__))
            self.assertEqual(attempts,['started','started','started','failed'])
            self.assertEqual(json.loads((Path(tmp)/'status.json').read_text())['timing']['stages']['preparation']['status'], 'failed')


class PartitionContracts(unittest.TestCase):
    def test_parameters_and_new_roots_are_exhaustive(self):
        import native_partition as partition
        for argv in (['--shard-index', '0'], ['--shard-count', '4'],
                     ['--shard-index', '-1', '--shard-count', '4'],
                     ['--shard-index', '4', '--shard-count', '4'],
                     ['--shard-index', '0', '--shard-count', '0']):
            with self.assertRaises(RuntimeError): check.options(argv)
        roots = FullSuiteContracts.ROOTS | {('lsp-trace/new-package', 'TestNeverRegistered')}
        shards = [partition.selection(roots, i, 4) for i in range(4)]
        self.assertEqual(set.union(*shards), roots)
        self.assertEqual(sum(map(len, shards)), len(roots))
        for i in range(4):
            self.assertEqual(shards[i], partition.selection(set(reversed(sorted(roots))), i, 4))
        for package in FullSuiteContracts.PACKAGES:
            names = sorted(n for p, n in roots if p == package)
            for i in range(4):
                self.assertEqual({n for p, n in shards[i] if p == package}, set(names[i::4]))
        self.assertEqual(partition.command('lsp-trace/no-tests', roots)[-2:], ['^$', 'lsp-trace/no-tests'])
        self.assertEqual(partition.command('p', {('p', 'TestA+B'), ('q', 'TestOther')})[-2], '^(TestA\\+B)$')

    def fixture(self, root, new_root=False, real_go=False):
        import native_partition as partition
        paths = []
        trusted = root/'expected'; trusted.mkdir()
        files = {'go.mod': 'module lsp-trace\n\ngo 1.27.4\n', 'NATIVE-QUALIFICATION.md': 'fixture',
                 '.github/workflows/minimal-contracts.yml': 'fixture', 'scripts/guard.py': '# fixture',
                 'tests/e2e/helper.py': '# fixture'}
        files.update({p.removeprefix('lsp-trace/')+'/fixture.go': 'package fixture\n'
                      for p in FullSuiteContracts.PACKAGES})
        if real_go:
            for package in sorted({p for p, _ in FullSuiteContracts.ROOTS}):
                tests = []
                for _, name in sorted((p, n) for p, n in FullSuiteContracts.ROOTS if p == package):
                    if name.startswith('Fuzz'):
                        tests.append('func '+name+'(f *testing.F) { f.Add("seed"); f.Fuzz(func(t *testing.T, s string) {}) }')
                    elif name.startswith('Example'):
                        tests.append('func Example() {}\nfunc '+name+'() { fmt.Println("ok")\n// Output: ok\n}')
                    else: tests.append('func '+name+'(t *testing.T) {}')
                imports = 'import "testing"\n' + ('import "fmt"\n' if any('fmt.' in t for t in tests) else '')
                files[package.removeprefix('lsp-trace/')+'/fixture_test.go'] = 'package fixture\n'+imports+'\n'.join(tests)+'\n'
        for name, body in files.items():
            target = trusted/name; target.parent.mkdir(parents=True, exist_ok=True); target.write_text(body)
        sources = partition.source_manifest(trusted)
        if real_go:
            for name in sources:
                target = root/name; target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes((trusted/name).read_bytes())
        for index in range(4):
            directory = root / 'evidence' / 'native' / ('run-' + str(index)); directory.mkdir(parents=True)
            paths.append(directory)
            generated = directory / 'workflow'; generated.mkdir()
            (generated / 'tiny.go').write_text('package tiny\n')
            (generated / 'tiny_test.go').write_text('package tiny\nimport "testing"\nfunc TestGenerated(t *testing.T) {}\n')
            generated_package = 'lsp-trace/' + generated.relative_to(root).as_posix()
            roots = FullSuiteContracts.ROOTS | {(generated_package, 'TestGenerated')}
            if new_root: roots |= {('lsp-trace/new-package', 'TestAddedAfterLastRun')}
            packages = {p for p, _ in roots} | {'lsp-trace/no-tests'}
            recorder = check.Recorder(directory, {})
            def capture(argv, output):
                def launch(args, **kwargs):
                    kwargs['stdout'].write(output.encode())
                    return check.subprocess.CompletedProcess(args, 0)
                recorder.real_run = launch
                recorder.capture(argv, cwd=root, capture_output=True)
                return '%03d' % recorder.sequence
            binary_bytes = b'controlled native binary'; (directory/'native-binary').write_bytes(binary_bytes)
            binary_digest = check.hashlib.sha256(binary_bytes).hexdigest()
            go = dict(GOMOD=str(root/'go.mod'), GOOS='native', GOHOSTOS='native', GOARCH='arch', GOHOSTARCH='arch', GOVERSION='go1.27.4', GOEXE='')
            status = {'status': 'all-tests-passed-untracked-source', 'worktree_status': '', 'include_untracked_go': True,
                      'source_root': str(root), 'evidence': str(directory), 'python': check.sys.version,
                      'python_executable': check.sys.executable, 'offline': check.OFFLINE,
                      'provider': {'path': str(root/'gopls'), 'version': check.GOPLS_VERSION, 'sha256': 'e'*64},
                      'binary': str(root/'evidence/lsp-trace'), 'prerequisite_receipts': {}, 'go': go,
                      'candidate_sources': sources, 'source_sha256': {p:h for p,h in sources.items() if p.endswith('.go')},
                      'qualification_files': partition.qualification_view(sources), 'binary_sha256': binary_digest,
                      'phases': dict.fromkeys(('platformguard', 'native-fixture', 'python-scripts', 'python-e2e-support', 'python-workflow'), 'passed'),
                      'python_receipts': {}, 'python_test_counts': {'python-scripts': 2, 'python-e2e-support': 2},
                      'discovered_packages': sorted(packages), 'discovered_roots': sorted(roots)}
            for label, argv, output in (
                ('git-version', ['git', '--version'], 'git version fixture\n'),
                ('python-identity', [check.sys.executable, '-c', partition.PYTHON_IDENTITY], json.dumps({'executable': check.sys.executable, 'version': check.sys.version})),
                ('provider-version', [str(root/'gopls'), 'version'], check.GOPLS_VERSION),
                ('go-env', ['go', 'env', '-json', *partition.GO_KEYS], json.dumps(go)),
                ('dependencies', ['go', 'list', '-deps', '-test', '-json', './...'], json.dumps({'ImportPath':'lsp-trace/new-package', 'Dir':str(root/'new-package'), 'Module':{'Main':True, 'Dir':str(root)}})),
                ('platformguard', ['go', 'run', './scripts/platformguard', str(root), *[str(root/p) for p in sorted(sources) if p.endswith('.go')]], ''),
                ('binary-env', ['go', 'env', '-json', *partition.BINARY_KEYS], json.dumps({k:go[k] for k in partition.BINARY_KEYS})),
                ('build', ['go', 'build', '-o', status['binary'], './cmd/lsp-trace'], '')):
                status['prerequisite_receipts'][label] = capture(argv, output)
            for label, argv in (
                    ('python-scripts', [check.sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts', '-p', 'test_*.py', '-v']),
                    ('python-e2e-support', [check.sys.executable, '-m', 'unittest', 'discover', '-s', 'tests/e2e', '-p', 'test_*.py', '-v']),
                    ('python-workflow', [check.sys.executable, str(root/'tests/e2e/workflow_cli.py')])):
                status['python_receipts'][label] = capture(argv, 'Ran 2 tests in 0s\n\nOK\n')
            raw = b'[]'; fixture = directory/'native-root.json'; fixture.write_bytes(raw)
            status['native_fixture'] = {'binary_sha256': binary_digest, 'section': 'root', 'member_id': '-',
                'roots': ['root'], 'section_bytes': 1, 'section_sha256': 'sha256:'+'a'*64,
                'native_bytes': len(raw), 'native_sha256': check.hashlib.sha256(raw).hexdigest()}
            fixture.with_suffix('.receipt.json').write_text(json.dumps(status['native_fixture']))
            with recorder.stage(status, 'generated-snapshot', kind='phase'):
                status['generated_discovery_sources'] = partition.snapshot_generated(directory)
            records = [{'ImportPath': p, 'Dir': str(root/p.removeprefix('lsp-trace/')),
                        'GoFiles': ['tiny.go'] if p == generated_package else ['fixture.go'],
                        'TestGoFiles': ['tiny_test.go'] if p == generated_package else
                            (['fixture_test.go'] if real_go and any(q == p for q, _ in roots) else [])} for p in sorted(packages)]
            status['package_discovery_receipt'] = capture(['go', 'list', '-json', './...'], encoded(records))
            discovery = []
            for p in sorted(packages):
                discovery += [{'Action': 'start', 'Package': p}]
                discovery += [{'Action': 'output', 'Package': p, 'Output': n+'\n'} for q, n in sorted(roots) if q == p]
                discovery += [{'Action': 'pass' if any(q == p for q, _ in roots) else 'skip', 'Package': p}]
            status['root_discovery_receipt'] = capture(['go', 'test', '-list', '.', '-json', './...'], encoded(discovery))
            selected = partition.selection(roots, index, 4)
            def launch(argv, **kwargs):
                p = argv[-1]
                self.assertEqual(argv, partition.command(p, selected))
                if real_go:
                    return check.subprocess.run(argv, **dict(kwargs, env=dict(check.os.environ, **check.OFFLINE)))
                chosen = {(q, n) for q, n in selected if q == p}
                events = events_for(chosen, () if chosen else [p])
                # No selected roots in a test-bearing package is a passing build,
                # not Go's [no test files] package-level skip.
                if any(q == p for q, _ in roots):
                    events = [dict(e, Action='pass') if e['Action'] == 'skip' else e for e in events]
                if chosen and index % 2:
                    late = directory/'workflow'/('native-fixture-' + str(index))
                    late.mkdir(exist_ok=True)
                    (late/'tiny.go').write_text('package later\n')
                kwargs['stdout'].write(encoded(events).encode())
                return check.subprocess.CompletedProcess(argv, 0)
            recorder.real_run = launch
            with recorder.stage(status, 'go-tests'):
                partition.run_partition(recorder, roots, packages, status, index, 4, root)
        return paths

    def aggregate_fixture(self, root):
        import native_partition as partition
        with patch.dict(check.os.environ, {}, clear=True):
            return partition.aggregate(root/'evidence/native', 4, ['native'], None, True, expected_root=root/'expected')

    def test_real_go_regex_example_fuzz_and_empty_build(self):
        import native_partition as partition
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root/'go.mod').write_text('module example.invalid/partition\n\ngo 1.27.4\n')
            (root/'fixture_test.go').write_text('package partition\nimport ("testing"; "fmt")\n'
                'func TestSame(t *testing.T) { t.Run("child", func(t *testing.T) {}) }\n'
                'func TestSamePrefix(t *testing.T) {}\n'
                'func FuzzSeed(f *testing.F) { f.Add("seed"); f.Fuzz(func(t *testing.T, s string) {}) }\n'
                'func Example() { fmt.Println("ok")\n// Output: ok\n}\n')
            env = dict(check.os.environ, **check.OFFLINE)
            packages = {'example.invalid/partition'}
            discover = check.subprocess.run(['go', 'test', '-list', '.', '-json', './...'], cwd=root, env=env, text=True, capture_output=True, check=True)
            roots = check.discover_tests(packages, discover.stdout)
            self.assertEqual(len(roots), 4)
            for i in range(5):
                selected = partition.selection(roots, i, 5)
                result = check.subprocess.run(partition.command(next(iter(packages)), selected), cwd=root, env=env, text=True, capture_output=True, check=True)
                self.assertEqual(check.validate_tests(result.stdout, selected, packages, allow_empty=True, root_packages=packages)['errors'], [])

    def test_worker_receipts_and_disjoint_union(self):
        import native_partition as partition
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.fixture(root, new_root=True)
            result = self.aggregate_fixture(root)
            self.assertEqual(result['platforms']['native']['roots'], 7)
            self.assertEqual(sum(result['platforms']['native']['selected_counts']), 7)
            self.assertEqual(result['platforms']['native']['packages_built_per_shard'], 5)
            self.assertIn(('lsp-trace/evidence/native/$RUN/workflow', 'TestGenerated'), result['platforms']['native']['roots_manifest'])

    def test_real_go_partition_receipts_aggregate_with_timing(self):
        import native_partition as partition
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp); paths = self.fixture(root, real_go=True)
            result = self.aggregate_fixture(root)
            self.assertEqual(result['platforms']['native']['roots'], 6)
            for directory in paths:
                status = partition.load(directory/'status.json')
                partition.validate_stage_timings(status['timing'])
                for stem in status['partition']['package_receipts'].values():
                    record, output = partition.receipt(directory, stem)
                    self.assertEqual(record['timing']['stage'], 'go-tests')
                    self.assertIn('Time', check.json_stream(output)[0])
                    self.assertGreaterEqual(record['timing']['elapsed_ns'], 0)

    def test_aggregate_timing_mutations_fail_closed(self):
        import native_partition as partition
        for fault in ('missing', 'negative', 'nonfinite', 'unfinished', 'stage-missing-terminal',
                      'stage-interrupted', 'parent-cycle', 'unknown-parent', 'command-phase'):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); directory = self.fixture(root)[0]
                self.aggregate_fixture(root)
                status = partition.load(directory/'status.json')
                stem = next(iter(status['partition']['package_receipts'].values()))
                path = directory/(stem+'.json'); record = partition.load(path)
                if fault == 'missing': del record['timing']
                elif fault == 'negative': record['timing']['elapsed_ns'] = -1
                elif fault == 'nonfinite': record['timing']['elapsed_ns'] = float('nan')
                elif fault == 'unfinished': record['timing'].update(end_utc=None, elapsed_ns=None)
                elif fault == 'stage-missing-terminal': status['timing']['stages']['go-tests']['end_utc'] = None
                elif fault == 'stage-interrupted': status['timing']['stages']['go-tests']['status'] = 'interrupted'
                elif fault == 'parent-cycle': status['timing']['stages']['go-tests']['parent'] = 'go-tests'
                elif fault == 'unknown-parent': record['timing']['stage'] = 'absent'
                elif fault == 'command-phase': record['timing']['stage'] = 'generated-snapshot'
                check.atomic_json(path, record); check.atomic_json(directory/'status.json', status)
                with self.assertRaises(RuntimeError): self.aggregate_fixture(root)

    def test_receipt_mutations_fail_closed(self):
        import native_partition as partition
        mutations = ('missing-root', 'duplicate-root', 'extra-root', 'source', 'catalog', 'index', 'count',
                     'missing-shard', 'missing-package', 'wrong-command', 'missing-start', 'descendant-skip',
                     'duplicate-action', 'build-only-run', 'test-package-skip', 'python-skip', 'generated-source',
                     'missing-discovery', 'raw-root-missing', 'raw-root-duplicate', 'raw-root-extra', 'revision', 'unrecorded-generated')
        for mutation in mutations:
            with self.subTest(mutation=mutation), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); paths = self.fixture(root); directory = paths[0]
                status = partition.load(directory/'status.json'); part = status['partition']
                package = 'lsp-trace/new-package'; stem = part['package_receipts'][package]
                raw_path = directory/(stem+'.stdout'); events = check.json_stream(raw_path.read_text())
                if mutation == 'missing-root': part['selected_roots'].pop()
                elif mutation == 'duplicate-root': part['selected_roots'].append(part['selected_roots'][0])
                elif mutation == 'extra-root': part['selected_roots'].append([package, 'TestUnknown'])
                elif mutation == 'source': status['candidate_sources']['fixture.go'] = 'e'*64
                elif mutation == 'catalog': status['discovered_roots'].pop()
                elif mutation == 'index': part['index'] = 1
                elif mutation == 'count': part['count'] = 5
                elif mutation == 'revision': status['revision'] = 'f'*40
                elif mutation == 'missing-shard': (paths[3]/'status.json').unlink()
                elif mutation == 'missing-package': part['package_receipts'].pop('lsp-trace/no-tests')
                elif mutation == 'wrong-command':
                    record = partition.load(directory/(stem+'.json')); record['argv'][-2] = '.*'
                    check.atomic_json(directory/(stem+'.json'), record)
                elif mutation == 'missing-start': events = [e for e in events if e['Action'] != 'start']
                elif mutation == 'descendant-skip':
                    name = next(n for p, n in part['selected_roots'] if p == package) + '/child'
                    events += [{'Action': a, 'Package': package, 'Test': name} for a in ('run', 'skip')]
                elif mutation == 'duplicate-action':
                    raw_path.write_text(raw_path.read_text()+'\n{"Action":"pass","Action":"skip","Package":"'+package+'"}')
                elif mutation == 'build-only-run':
                    empty_stem = part['package_receipts']['lsp-trace/no-tests']
                    p = directory/(empty_stem+'.stdout'); p.write_text(p.read_text()+'\n'+encoded(events_for({('lsp-trace/no-tests', 'TestUnexpected')})))
                elif mutation == 'test-package-skip': events = [dict(e, Action='skip') if e['Action']=='pass' and not e.get('Test') else e for e in events]
                elif mutation == 'python-skip': (directory/(status['python_receipts']['python-scripts']+'.stdout')).write_text('Ran 2 tests in 0s\n\nOK (skipped=1)\n')
                elif mutation == 'generated-source': (directory/'workflow/tiny.go').write_text('package changed\n')
                elif mutation == 'unrecorded-generated': (directory/'workflow/extra.go').write_text('package extra\n')
                elif mutation == 'missing-discovery': (directory/(status['root_discovery_receipt']+'.stdout')).unlink()
                elif mutation == 'raw-root-missing': events = [e for e in events if not e.get('Test')]
                elif mutation == 'raw-root-duplicate': events += [e for e in events if e.get('Test')]
                elif mutation == 'raw-root-extra': events += [{'Action': a, 'Package': package, 'Test': 'TestUnknown'} for a in ('run', 'pass')]
                if mutation != 'duplicate-action': raw_path.write_text(encoded(events))
                check.atomic_json(directory/'status.json', status)
                with self.assertRaises((RuntimeError, ValueError, OSError)):
                    self.aggregate_fixture(root)


class AggregateAcceptanceContracts(unittest.TestCase):
    fixture = PartitionContracts.fixture
    aggregate_fixture = PartitionContracts.aggregate_fixture
    def test_independent_source_binding(self):
        import native_partition as partition
        for mutation in ('all-source', 'traversal', 'go-view', 'qualification-view', 'empty-discovery',
                         'missing-snapshot-file', 'missing-package-file', 'unknown-package-file'):
            with self.subTest(mutation=mutation), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); paths = self.fixture(root)
                self.aggregate_fixture(root)  # healthy control with independent expected bytes
                for directory in paths:
                    status = partition.load(directory/'status.json')
                    if mutation == 'all-source': status['candidate_sources']['go.mod'] = 'e'*64
                    elif mutation == 'traversal': status['candidate_sources']['../foreign.go'] = 'e'*64
                    elif mutation == 'go-view': status['source_sha256'] = {}
                    elif mutation == 'qualification-view': status['qualification_files'] = {}
                    elif mutation == 'empty-discovery':
                        status['generated_discovery_sources'] = {}; status['partition']['generated_go_sources'] = {}
                    elif mutation == 'missing-snapshot-file': (directory/partition.SNAPSHOT/'workflow/tiny_test.go').unlink()
                    else:
                        path = directory/(status['package_discovery_receipt']+'.stdout')
                        records = check.json_stream(path.read_text())
                        record = next(r for r in records if '/evidence/' in r['ImportPath'])
                        if mutation == 'missing-package-file': record['TestGoFiles'] = []
                        else: record['TestGoFiles'].append('unrecorded_test.go')
                        path.write_text(encoded(records))
                    check.atomic_json(directory/'status.json', status)
                with self.assertRaises(RuntimeError): self.aggregate_fixture(root)

    def test_all_prerequisites_and_unknown_commands(self):
        import native_partition as partition
        faults = ['git-version', 'python-identity', 'provider-version', 'go-env', 'dependencies', 'platformguard', 'binary-env', 'build',
                  'missing-guard', 'unknown-command', 'orphan-stream', 'binary-bytes', 'go-version-output', 'dependency-output', 'python-identity-output']
        for fault in faults:
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); directory = self.fixture(root)[0]; self.aggregate_fixture(root)
                status = partition.load(directory/'status.json'); refs = status['prerequisite_receipts']
                if fault in refs:
                    path = directory/(refs[fault]+'.json'); record = partition.load(path)
                    record['returncode'] = 1; check.atomic_json(path, record)
                elif fault == 'missing-guard': (directory/(refs['platformguard']+'.json')).unlink()
                elif fault == 'unknown-command':
                    check.atomic_json(directory/'999.json', {'argv':['go','test','./...'], 'cwd':str(root), 'status':'completed', 'returncode':1})
                    (directory/'999.stdout').write_text(''); (directory/'999.stderr').write_text('failed')
                elif fault == 'orphan-stream': (directory/'999.stdout').write_text('unowned')
                elif fault == 'binary-bytes': (directory/'native-binary').write_bytes(b'changed')
                elif fault == 'go-version-output':
                    path = directory/(refs['go-env']+'.stdout'); v=json.loads(path.read_text()); v['GOVERSION']='go0.0'; path.write_text(json.dumps(v))
                elif fault == 'dependency-output': (directory/(refs['dependencies']+'.stdout')).write_text('{}')
                elif fault == 'python-identity-output':
                    path = directory/(refs['python-identity']+'.stdout'); v=json.loads(path.read_text()); v['executable']='/wrong/python'; path.write_text(json.dumps(v))
                with self.assertRaises((RuntimeError, OSError)): self.aggregate_fixture(root)

    def test_package_interpreter_and_order_boundaries(self):
        import native_partition as partition
        for fault in ('swap-streams', 'wrong-interpreter', 'extra-argument', 'late-workflow', 'missing-discovery-start'):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as tmp:
                root=Path(tmp); directory=self.fixture(root)[0]; self.aggregate_fixture(root)
                status=partition.load(directory/'status.json'); py=status['python_receipts']['python-workflow']
                if fault == 'swap-streams':
                    a,b=list(status['partition']['package_receipts'].values())[:2]
                    a,b=directory/(a+'.stdout'),directory/(b+'.stdout'); av,bv=a.read_bytes(),b.read_bytes(); a.write_bytes(bv); b.write_bytes(av)
                elif fault in ('wrong-interpreter', 'extra-argument'):
                    path=directory/(py+'.json'); v=partition.load(path)
                    if fault=='wrong-interpreter': v['argv'][0]='/not-python'
                    else: v['argv'].append('extra')
                    check.atomic_json(path,v)
                elif fault=='late-workflow':
                    other=status['package_discovery_receipt']
                    for ext in ('.json','.stdout','.stderr'):
                        a,b=directory/(py+ext),directory/(other+ext); av,bv=a.read_bytes(),b.read_bytes(); a.write_bytes(bv); b.write_bytes(av)
                    status['python_receipts']['python-workflow']=other; status['package_discovery_receipt']=py
                    check.atomic_json(directory/'status.json',status)
                else:
                    path=directory/(status['root_discovery_receipt']+'.stdout')
                    path.write_text(encoded([e for e in check.json_stream(path.read_text()) if e['Action']!='start']))
                with self.assertRaises(RuntimeError): self.aggregate_fixture(root)

    def test_windows_native_paths_preserve_full_command_identity(self):
        import native_partition as partition
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp); paths=self.fixture(root)
            self.aggregate_fixture(root)
            def convert(value):
                if isinstance(value, dict): return {k:convert(v) for k,v in value.items()}
                if isinstance(value, list): return [convert(v) for v in value]
                if isinstance(value, str):
                    if value == check.sys.executable: return 'C:\\Python\\python.exe'
                    if value.startswith(str(root)): return ('D:\\checkout\\fixture'+value[len(str(root)):]).replace('/', '\\')
                return value
            for directory in paths:
                for path in directory.glob('*.json'):
                    check.atomic_json(path, convert(partition.load(path)))
                for path in directory.glob('[0-9]*.stdout'):
                    try: values=check.json_stream(path.read_text())
                    except (ValueError, json.JSONDecodeError): continue
                    if values: path.write_text(encoded([convert(v) for v in values]))
            self.assertEqual(self.aggregate_fixture(root)['platforms']['native']['roots'],6)

    def test_git_object_bytes_and_canonical_paths(self):
        import native_partition as partition
        revision='a'*40; data={'source.py':b'x\n', 'binary.dat':b'\x00\r\n\xff'}
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            for p,b in data.items(): (root/p).write_bytes(b)
            def git(argv, **kwargs):
                self.assertEqual(kwargs['cwd'],root)
                if argv[1:] == ['rev-parse','HEAD']: return (revision+'\n').encode()
                if argv[1:] == ['ls-tree','-r','-z','--full-tree',revision]:
                    return b''.join(('100644 blob '+('b'*40)+'\t'+p+'\0').encode() for p in data)
                self.assertEqual(argv[:2],['git','show']); self.assertTrue(argv[2].startswith(revision+':'))
                return data[argv[2].split(':',1)[1]]
            with patch.object(partition.subprocess,'check_output',side_effect=git):
                manifest,binding=partition.expected_sources(root,revision,None,False)
                self.assertEqual(manifest,{p:check.hashlib.sha256(b).hexdigest() for p,b in data.items()})
                self.assertEqual(binding['kind'],'git-objects')
                (root/'source.py').write_bytes(b'x\r\n')
                with self.assertRaisesRegex(RuntimeError,'checkout bytes'): partition.expected_sources(root,revision,None,False)
        for name in ('','.', '../foreign.go', '/absolute', 'C:/absolute', 'dir//x', 'dir\\x', 'dir/../x', 'dir/./x'):
            with self.subTest(name=name), self.assertRaises(RuntimeError): partition.valid_manifest({name:'a'*64})
        with patch.dict(check.os.environ, {'GITHUB_ACTIONS':'true'}):
            with self.assertRaises(RuntimeError): partition.expected_sources(Path('.'),None,Path('.'),True)
        with self.assertRaises(RuntimeError):
            check.options(['--aggregate','artifacts','--shard-count','8','--expect-platform','darwin','--include-untracked-go'])


class TimingContracts(unittest.TestCase):
    def test_monotonic_units_and_reversed_utc_labels(self):
        with patch.object(check.time, 'monotonic_ns', side_effect=[10, 2_000_000_010]), \
                patch.object(check, 'utc_now', side_effect=['2027-01-02T00:00:00.000000Z', '2027-01-01T00:00:00.000000Z']):
            timing, start = check.start_timing()
            self.assertEqual(timing, {'version': 1, 'start_utc': '2027-01-02T00:00:00.000000Z',
                                     'end_utc': None, 'elapsed_ns': None})
            check.finish_timing(timing, start)
        self.assertEqual(timing['elapsed_ns'], 2_000_000_000)
        self.assertEqual(timing['end_utc'], '2027-01-01T00:00:00.000000Z')
        import native_partition as partition
        partition.validate_timing(timing)

    def test_command_start_terminal_failure_and_interruption(self):
        import native_partition as partition
        for outcome in (0, 7, KeyboardInterrupt(), check.subprocess.TimeoutExpired(['controlled'], 1)):
            with self.subTest(outcome=outcome), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); recorder = check.Recorder(root, {})
                def launch(argv, **kwargs):
                    record = partition.load(root/'001.json')
                    self.assertEqual(record['timing']['version'], 1)
                    self.assertIsNone(record['timing']['elapsed_ns'])
                    self.assertIsNone(record['timing']['end_utc'])
                    with self.assertRaises(RuntimeError): partition.receipt(root, '001')
                    kwargs['stdout'].write(b'raw\xff\r\n')
                    if isinstance(outcome, BaseException): raise outcome
                    return check.subprocess.CompletedProcess(argv, outcome)
                recorder.real_run = launch
                with patch.object(check.time, 'monotonic_ns', side_effect=[100, 125]):
                    if outcome != 0:
                        with self.assertRaises(type(outcome) if isinstance(outcome, BaseException) else check.subprocess.CalledProcessError):
                            recorder.capture(['controlled'], capture_output=True, check=True)
                    else: recorder.capture(['controlled'], capture_output=True, check=True)
                record = partition.load(root/'001.json')
                self.assertEqual((root/'001.stdout').read_bytes(), b'raw\xff\r\n')
                self.assertIsNone(record['timing']['stage'])
                if isinstance(outcome, BaseException):
                    self.assertIsNone(record['returncode'])
                    self.assertIsNone(record['timing']['end_utc'])
                    self.assertIsNone(record['timing']['elapsed_ns'])
                else:
                    self.assertEqual(record['returncode'], outcome)
                    self.assertEqual(record['timing']['elapsed_ns'], 25)
                    self.assertIsNotNone(record['timing']['end_utc'])
                if outcome != 0:
                    with self.assertRaises(RuntimeError): partition.receipt(root, '001')

    def test_phase_parent_and_persisted_transitions(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp); recorder = check.Recorder(root, {}); status = {}
            with patch.object(check.time, 'monotonic_ns', side_effect=[10, 20, 50, 90]):
                with recorder.stage(status, 'preparation'):
                    with recorder.stage(status, 'source-hash', kind='phase'):
                        saved = json.loads((root/'status.json').read_text())['timing']['stages']
                        self.assertEqual(saved['source-hash']['status'], 'started')
                        self.assertIsNone(saved['source-hash']['elapsed_ns'])
                        self.assertEqual(saved['source-hash']['parent'], 'preparation')
            stages = json.loads((root/'status.json').read_text())['timing']['stages']
            self.assertEqual(stages['source-hash']['elapsed_ns'], 30)
            self.assertEqual(stages['preparation']['elapsed_ns'], 80)
            self.assertEqual(stages['source-hash']['kind'], 'phase')
            self.assertEqual(stages['preparation']['status'], 'completed')
            self.assertIsNone(recorder.active_stage)

    def test_phase_failed_interrupted_and_primary_persistence(self):
        for primary in (RuntimeError('phase failed'), KeyboardInterrupt()):
            with self.subTest(primary=type(primary)), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); recorder = check.Recorder(root, {}); status = {}
                with self.assertRaises(type(primary)) as caught:
                    with recorder.stage(status, 'fixture-validation', kind='phase'):
                        raise primary
                self.assertIs(caught.exception, primary)
                stage = json.loads((root/'status.json').read_text())['timing']['stages']['fixture-validation']
                self.assertEqual(stage['status'], 'failed' if isinstance(primary, Exception) else 'interrupted')
                self.assertEqual(stage['elapsed_ns'] is None, not isinstance(primary, Exception))
            with tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                real = check.persist_status
                def persist(recorder, status):
                    if recorder.timing['stages']['phase']['status'] != 'started':
                        raise OSError('timing persistence failed')
                    real(recorder, status)
                with patch.object(check, 'persist_status', side_effect=persist):
                    with self.assertRaises(type(primary)) as caught:
                        with recorder.stage({}, 'phase', kind='phase'): raise primary
                self.assertIs(caught.exception, primary)
                self.assertIn('timing persistence failed', str(primary.__notes__))

    def test_strict_timing_types_and_unknown_completion(self):
        import native_partition as partition
        base = {'version': 1, 'start_utc': '2027-01-02T00:00:00.000000Z',
                'end_utc': '2027-01-01T00:00:00.000000Z', 'elapsed_ns': 3}
        partition.validate_timing(base)
        for elapsed in (0, 10**30):
            partition.validate_timing(dict(base, elapsed_ns=elapsed))  # no performance ceiling
        for key, bad in [('version', True), ('version', 2), ('elapsed_ns', -1), ('elapsed_ns', True),
                         ('elapsed_ns', 1.5), ('elapsed_ns', float('inf')), ('elapsed_ns', float('nan')),
                         ('elapsed_ns', '3'), ('elapsed_ns', None), ('end_utc', None), ('end_utc', 1),
                         ('start_utc', '2027-02-31T00:00:00.000000Z'), ('start_utc', '2027-01-01T00:00:00+01:00')]:
            with self.subTest(key=key, bad=bad), self.assertRaises(RuntimeError):
                partition.validate_timing(dict(base, **{key: bad}))
        for key in base:
            broken = base.copy(); del broken[key]
            with self.subTest(missing=key), self.assertRaises(RuntimeError): partition.validate_timing(broken)
        for bad in (None, [], 1, dict(base, extra=True)):
            with self.subTest(bad=bad), self.assertRaises(RuntimeError): partition.validate_timing(bad)


class DurableRecorderContracts(unittest.TestCase):
    def test_started_receipt_and_raw_bytes_visible_before_return(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            recorder = check.Recorder(root, {})
            def launch(args, **kwargs):
                self.assertTrue((root / '001.json').is_file(), 'started receipt must precede launch')
                receipt = json.loads((root / '001.json').read_text())
                self.assertEqual(receipt['status'], 'started')
                self.assertIsNone(receipt['returncode'])
                self.assertEqual(receipt['argv'], ['controlled'])
                self.assertEqual(receipt['cwd'], str(Path.cwd()))
                self.assertTrue((root / '001.stdout').is_file())
                self.assertTrue((root / '001.stderr').is_file())
                self.assertNotIn('capture_output', kwargs)
                self.assertFalse(kwargs.get('check', False))
                for label in ('stdout', 'stderr'):
                    self.assertNotEqual(kwargs[label], check.subprocess.PIPE)
                    kwargs[label].write(b'partial\xff\r\n')
                    self.assertEqual((root / ('001.' + label)).read_bytes(), b'partial\xff\r\n')
                return check.subprocess.CompletedProcess(args, 0)
            recorder.real_run = launch
            result = recorder.capture(['controlled'], capture_output=True)
            self.assertEqual(result.stdout, b'partial\xff\r\n')
            self.assertEqual(result.stderr, result.stdout)
            self.assertEqual(json.loads((root / '001.json').read_text())['status'], 'completed')
            self.assertEqual(sorted(p.name for p in root.iterdir()), ['001.json', '001.stderr', '001.stdout'])

    def test_text_binary_encoding_and_newlines(self):
        script = 'import os; os.write(1, b"a\\r\\nb\\rc\\n\\xff"); os.write(2, b"err\\r\\n")'
        for kwargs in ({}, {'text': True, 'encoding': 'latin-1'},
                       {'universal_newlines': True, 'encoding': 'utf-8', 'errors': 'replace'},
                       {'encoding': 'latin-1'}, {'text': True}):
            with self.subTest(kwargs=kwargs), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                command = [check.sys.executable, '-c', script if kwargs != {'text': True} else 'print("ok")']
                expected = check.subprocess.run(command, capture_output=True, **kwargs)
                actual = recorder.capture(command, capture_output=True, check=True, **kwargs)
                self.assertEqual((actual.args, actual.returncode, actual.stdout, actual.stderr),
                                 (expected.args, expected.returncode, expected.stdout, expected.stderr))
                if kwargs != {'text': True}:
                    self.assertEqual((Path(tmp) / '001.stdout').read_bytes(), b'a\r\nb\rc\n\xff')

    def test_input_compatibility(self):
        for payload, kwargs in ((b'\xff\r\n', {}), ('hello\n', {'text': True, 'encoding': 'utf-8'})):
            with tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                result = recorder.capture([check.sys.executable, '-c',
                                           'import sys; sys.stdout.buffer.write(sys.stdin.buffer.read())'],
                                          input=payload, capture_output=True, **kwargs)
                self.assertEqual(result.stdout, payload)

    def test_checked_failure_has_actual_returncode_and_streams(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            with self.assertRaises(check.subprocess.CalledProcessError) as caught:
                recorder.capture([check.sys.executable, '-c',
                                  'import sys; sys.stdout.buffer.write(b"failure\\n"); sys.stderr.buffer.write(b"diagnostic\\n"); sys.exit(7)'],
                                 capture_output=True, text=True, check=True)
            self.assertEqual((caught.exception.returncode, caught.exception.stdout, caught.exception.stderr),
                             (7, 'failure\n', 'diagnostic\n'))
            receipt = json.loads((Path(tmp) / '001.json').read_text())
            self.assertEqual(receipt['returncode'], 7)
            self.assertIn('CalledProcessError', receipt['error'])
            self.assertEqual((Path(tmp) / '001.stdout').read_bytes(), b'failure\n')

    def test_errors_unknown_returncode_and_partial_output(self):
        for failure in (FileNotFoundError('missing executable'), KeyboardInterrupt(),
                        check.subprocess.TimeoutExpired(['controlled'], 1)):
            with self.subTest(failure=type(failure)), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                recorder = check.Recorder(root, {})
                def launch(*args, **kwargs):
                    kwargs['stdout'].write(b'partial')
                    raise failure
                recorder.real_run = launch
                with self.assertRaises(type(failure)) as caught:
                    recorder.capture(['controlled'], capture_output=True)
                self.assertIs(caught.exception, failure)
                receipt = json.loads((root / '001.json').read_text())
                self.assertIsNone(receipt['returncode'])
                self.assertEqual(receipt['status'], 'error')
                self.assertEqual((root / '001.stdout').read_bytes(), b'partial')
                if isinstance(failure, check.subprocess.TimeoutExpired):
                    self.assertEqual(failure.output, b'partial')
                    self.assertEqual(failure.stderr, b'')

    def test_real_launch_and_decode_failures(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            recorder = check.Recorder(root, {})
            with self.assertRaises(OSError):
                recorder.capture([str(root / 'missing-executable')], capture_output=True)
            self.assertIsNone(json.loads((root / '001.json').read_text())['returncode'])
            with self.assertRaises(UnicodeDecodeError):
                recorder.capture([check.sys.executable, '-c', 'import os; os.write(1, b"\\xff")'],
                                 capture_output=True, text=True, encoding='utf-8')
            self.assertEqual(json.loads((root / '002.json').read_text())['returncode'], 0)
            self.assertEqual((root / '002.stdout').read_bytes(), b'\xff')

    def test_incompatible_kwargs_rejected_without_launch(self):
        for kwargs in ({}, {'stdout': check.subprocess.PIPE}, {'capture_output': True, 'stdout': check.subprocess.PIPE},
                       {'stdout': check.subprocess.PIPE, 'stderr': check.subprocess.STDOUT},
                       {'capture_output': True, 'text': False, 'universal_newlines': True}):
            with self.subTest(kwargs=kwargs), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                with patch.object(recorder, 'real_run') as run:
                    with self.assertRaises((ValueError, TypeError)):
                        recorder.capture(['controlled'], **kwargs)
                    run.assert_not_called()

    def test_final_persistence_does_not_mask_primary(self):
        for primary in (RuntimeError('primary'), None):
            with self.subTest(primary=primary), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                def launch(*args, **kwargs):
                    if primary:
                        raise primary
                    return check.subprocess.CompletedProcess(args[0], 0)
                recorder.real_run = launch
                real_replace = check.os.replace
                count = 0
                def replace(source, target):
                    nonlocal count
                    count += 1
                    if count == 2:
                        raise OSError('receipt persistence failure')
                    real_replace(source, target)
                with patch.object(check.os, 'replace', side_effect=replace):
                    with self.assertRaises(RuntimeError if primary else OSError) as caught:
                        recorder.capture(['controlled'], capture_output=True)
                if primary:
                    self.assertIs(caught.exception, primary)
                    self.assertIn('receipt persistence failure', str(caught.exception.__notes__))
                receipt = json.loads((Path(tmp) / '001.json').read_text())
                self.assertEqual(receipt['status'], 'started')
                self.assertIsNone(receipt['returncode'])

    def test_large_raw_output_is_not_truncated(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            size = 1024 * 1024 + 31
            result = recorder.capture([check.sys.executable, '-c',
                                       'import sys; n=int(sys.argv[1]); '
                                       'sys.stdout.buffer.write(b"x"*n); sys.stderr.buffer.write(b"y"*n)', str(size)],
                                      capture_output=True, check=True)
            self.assertEqual(result.stdout, b'x' * size)
            self.assertEqual(result.stderr, b'y' * size)
            self.assertEqual((Path(tmp) / '001.stdout').read_bytes(), result.stdout)
            self.assertEqual((Path(tmp) / '001.stderr').read_bytes(), result.stderr)

    def test_resolver_uses_real_capture_api(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            recorder = check.Recorder(root, {})
            def launch(args, **kwargs):
                self.assertEqual(args[:3], ['go', 'env', '-json'])
                self.assertTrue(kwargs['text'])
                kwargs['stdout'].write(json.dumps(dict(GOEXE='.suffix', GOOS='host', GOARCH='arch',
                                                       GOHOSTOS='host', GOHOSTARCH='arch')).encode())
                return check.subprocess.CompletedProcess(args, 0)
            recorder.real_run = launch
            self.assertEqual(check.resolve_binary(root, {}, allow_override=False, query=recorder.capture),
                             root.resolve() / 'evidence/lsp-trace.suffix')
            self.assertEqual(json.loads((root / '001.json').read_text())['returncode'], 0)

    def test_real_child_partial_evidence_while_blocked(self):
        # The helper is our immediate Python child; release/timeout/join own its lifetime.
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            release = root / 'release'
            script = ('import os,pathlib,sys,time; '
                      'os.write(1,b"partial stdout\\n"); os.write(2,b"partial stderr\\n"); '
                      'release=pathlib.Path(sys.argv[1]); deadline=time.monotonic()+8\n'
                      'while not release.exists() and time.monotonic()<deadline: time.sleep(.01)\n'
                      'sys.exit(0 if release.exists() else 9)')
            recorder = check.Recorder(root, {})
            results, failures = [], []
            def execute():
                try:
                    results.append(recorder.capture([check.sys.executable, '-c', script, str(release)],
                                                     capture_output=True, timeout=10))
                except BaseException as exc:
                    failures.append(exc)
            worker = threading.Thread(target=execute)
            worker.start()
            try:
                deadline = time.monotonic() + 5
                while time.monotonic() < deadline:
                    if all((root / ('001.' + label)).exists() and (root / ('001.' + label)).stat().st_size
                           for label in ('stdout', 'stderr')):
                        break
                    time.sleep(.01)
                self.assertTrue(worker.is_alive(), 'child must still be blocked')
                self.assertEqual((root / '001.stdout').read_bytes(), b'partial stdout\n')
                self.assertEqual((root / '001.stderr').read_bytes(), b'partial stderr\n')
                self.assertEqual(json.loads((root / '001.json').read_text())['status'], 'started')
            finally:
                release.touch()
                worker.join(timeout=12)
            self.assertFalse(worker.is_alive(), 'owned child cleanup must complete')
            self.assertEqual(failures, [])
            self.assertEqual(results[0].returncode, 0)



if __name__ == '__main__':
    unittest.main()
