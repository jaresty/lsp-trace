#!/usr/bin/env python3
"""Original topology guards, migrated from pipeline statuses to checked-plan exit."""
import itertools
import re
import subprocess
import copy
import runpy
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CHECK = ROOT / 'scripts/check-ci-topology.py'
WORKFLOW = ROOT / '.github/workflows/ci.yml'
COMMAND = '          exec python3 scripts/run-ci-shard.py --platform "$PLATFORM" --shard "${{ matrix.shard.id }}" --revision "$GITHUB_SHA" --output "$telemetry_dir"\n'
TELEMETRY = '          telemetry_dir=$(mktemp -d "$RUNNER_TEMP/go-test-${{ matrix.shard.id }}-XXXXXX")\n'


def eligible(expression, shard, outcomes, prior_success=True, cancelled=False):
    expression = expression.strip()
    if expression.startswith('${{'):
        expression = expression[3:-2].strip()
    explicit_status = re.search(r'\b(success|failure|cancelled|always)\(\)', expression)
    if not explicit_status and not prior_success:
        return False
    expression = expression.replace('!cancelled()', str(not cancelled))
    expression = expression.replace('success()', str(prior_success)).replace('always()', 'True')
    expression = expression.replace('steps.linux_normal.outputs.race_ready', repr(outcomes.get('race_ready', 'missing')))
    expression = expression.replace('matrix.shard.id', repr(shard))
    expression = re.sub(r'steps\.([a-z_]+)\.outcome', lambda m: repr(outcomes.get(m[1], 'skipped')), expression)
    return eval(expression.replace('&&', ' and ').replace('||', ' or '), {'__builtins__': {}}, {})


class TopologyTest(unittest.TestCase):
    def check(self, text, diagnostics=None):
        with tempfile.TemporaryDirectory() as td:
            path = Path(td) / 'ci.yml'
            path.write_text(text)
            result = subprocess.run(['python3', str(CHECK), '--workflow', str(path)], cwd=ROOT, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        if diagnostics is None:
            self.assertEqual(result.returncode, 0, result.stdout)
            self.assertEqual(result.stdout, 'PASS CI workflow topology\n')
        else:
            self.assertNotEqual(result.returncode, 0, result.stdout)
            self.assertEqual(result.stdout, ''.join('FAIL ' + d + '\n' for d in diagnostics))

    def mutate_shard_run(self, old, new, text=None):
        text = WORKFLOW.read_text() if text is None else text
        self.assertEqual(text.count(old), 1)
        return text.replace(old, new)

    def both(self, diagnostic):
        return [p + ': ' + diagnostic for p in ('test-linux', 'test-darwin')]

    def test_repository_workflow(self):
        self.check(WORKFLOW.read_text())

    def test_elixir_runner_must_support_pinned_otp(self):
        for runner in ('ubuntu-latest', 'ubuntu-26.04'):
            with self.subTest(runner=runner):
                self.check(WORKFLOW.read_text().replace('runs-on: ubuntu-22.04', 'runs-on: ' + runner),
                           ['elixir-companion: pinned OTP 25.3.2.7 requires ubuntu-22.04'])

    def test_sequential_pipestatus_capture_is_rejected(self):
        # No pipeline remains: a shell wrapper that loses the runner status is refused.
        text = self.mutate_shard_run(COMMAND, COMMAND.replace('exec ', '') + '          test_status=$?\n          true\n')
        self.check(text, self.both('checked runner arguments and unmasked exit status required'))

    def test_repository_relative_telemetry_is_rejected(self):
        text = self.mutate_shard_run(COMMAND, COMMAND.replace('"$telemetry_dir"', '"."'))
        self.check(text, self.both('test telemetry must use unique absolute paths under RUNNER_TEMP'))

    def test_comment_only_telemetry_fragments_are_rejected(self):
        text = self.mutate_shard_run(TELEMETRY, '          # ' + TELEMETRY.strip() + '\n          telemetry_dir=.\n')
        self.check(text, self.both('test telemetry must use unique absolute paths under RUNNER_TEMP'))

    def test_repository_relative_upload_paths_are_rejected(self):
        text = self.mutate_shard_run('            ${{ runner.temp }}/go-test-*/**\n', '            go-test-*/**\n')
        self.check(text, self.both('uploaded telemetry must use absolute runner.temp paths'))

    def test_in_block_comment_cannot_satisfy_test_invocation_flags(self):
        text = self.mutate_shard_run(COMMAND, '          # ' + COMMAND.strip() + '\n' + COMMAND.replace('--revision "$GITHUB_SHA" ', ''))
        self.check(text, self.both('checked runner arguments and unmasked exit status required'))

    def test_in_block_comments_cannot_satisfy_status_fragments(self):
        # exec and the exact argv now own status propagation and plan admission.
        for fragment in ('exec ', '--platform "$PLATFORM" ', '--shard "${{ matrix.shard.id }}" ', '--revision "$GITHUB_SHA" '):
            with self.subTest(fragment=fragment):
                text = self.mutate_shard_run(COMMAND, '          # ' + fragment + '\n' + COMMAND.replace(fragment, ''))
                self.check(text, self.both('checked runner arguments and unmasked exit status required'))

    def test_reordered_status_exits_are_rejected(self):
        for suffix in (' || true', '; exit 0', ' | tee log'):
            with self.subTest(suffix=suffix):
                text = self.mutate_shard_run(COMMAND, COMMAND.rstrip() + suffix + '\n')
                self.check(text, self.both('checked runner arguments and unmasked exit status required'))

    def test_duplicate_and_dead_go_test_commands_are_rejected(self):
        for extra in (COMMAND, '          false && go test -json -timeout=10m ./...\n'):
            with self.subTest(extra=extra):
                self.check(self.mutate_shard_run(COMMAND, extra + COMMAND),
                           self.both('test invocation must be exactly one checked exhaustive plan'))

    def test_unrelated_job_cannot_satisfy_upload_condition(self):
        text = WORKFLOW.read_text().replace('        if: always()\n        uses: actions/upload-artifact@v4', '        uses: actions/upload-artifact@v4')
        text += '\n  unrelated-proof:\n    if: always()\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo harmless\n'
        self.check(text, self.both('upload step must use if: always()'))

    def test_artifact_names_preserved(self):
        text = self.mutate_shard_run('          name: go-test-${{ matrix.shard.id }}\n', '          name: different\n')
        self.check(text, self.both('existing shard artifact names must be preserved'))

    def test_job_timeout_not_inflated(self):
        text = WORKFLOW.read_text().replace('  test-linux:\n', '  test-linux:\n    timeout-minutes: 600\n')
        self.check(text, ['test-linux: job timeout policy must remain unchanged'])


class ExecutionEnvelopeTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.checker = runpy.run_path(str(CHECK))
        cls.workflow = cls.checker['load_workflow'](WORKFLOW)

    def changed(self, mutate):
        data = copy.deepcopy(self.workflow)
        mutate(data['jobs']['test-linux'])
        return self.checker['validate'](data)

    def setup_action_case(self, platform, index):
        data = copy.deepcopy(self.workflow)
        job = data['jobs']['test-' + platform]
        # Isolate the selected platform despite the workflow's shared YAML steps.
        job['steps'] = copy.deepcopy(job['steps'])
        return data, job['steps'][index]

    def test_setup_actions_named_and_unnamed_are_accepted(self):
        for platform in ('linux', 'darwin'):
            for index, action in enumerate(('actions/checkout@v4', 'actions/setup-go@v5')):
                for display in (None, action, 'Friendly setup display name'):
                    with self.subTest(platform=platform, action=action, display=display):
                        data, step = self.setup_action_case(platform, index)
                        self.assertEqual(step['uses'], action)
                        if display is None:
                            step.pop('name', None)
                        else:
                            step['name'] = display
                        self.assertEqual(self.checker['validate'](data), [])

    def test_setup_action_display_names_cannot_hide_wrong_or_missing_uses(self):
        for platform in ('linux', 'darwin'):
            for index, action in enumerate(('actions/checkout@v4', 'actions/setup-go@v5')):
                for replacement in ('actions/checkout@v3', 'actions/setup-go@v4', 'unrelated/action@v1', None, ''):
                    with self.subTest(platform=platform, action=action, replacement=replacement):
                        data, step = self.setup_action_case(platform, index)
                        step['name'] = action
                        if replacement is None:
                            step.pop('uses')
                        else:
                            step['uses'] = replacement
                        self.assertTrue(self.checker['validate'](data))

    def test_setup_action_display_names_cannot_hide_run_steps(self):
        for platform in ('linux', 'darwin'):
            for index, action in enumerate(('actions/checkout@v4', 'actions/setup-go@v5')):
                for keep_uses in (False, True):
                    with self.subTest(platform=platform, action=action, keep_uses=keep_uses):
                        data, step = self.setup_action_case(platform, index)
                        step['name'] = action
                        if not keep_uses:
                            step.pop('uses')
                        step['run'] = 'echo harmless'
                        self.assertTrue(self.checker['validate'](data))

    def test_job_and_runner_disable_or_mask_rejected(self):
        for owner in ('job', 'step'):
            for key, value in [('if', False), ('if', '${{ false }}'), ('if', 'always()'),
                               ('if', '${{ success() && false }}'), ('continue-on-error', True),
                               ('continue-on-error', '${{ true }}'), ('continue-on-error', 'false'),
                               ('defaults', {'run': {'shell': 'bash {0}'}})]:
                with self.subTest(owner=owner, key=key, value=value):
                    def mutate(job):
                        target = job if owner == 'job' else self.checker['step_by_name'](job, 'Run shard once and summarize')
                        target[key] = value
                    self.assertTrue(self.changed(mutate))

    def test_supported_success_conditions_preserve_previous_failure_skip(self):
        for value in (True, 'true', '${{ true }}', 'success()', '${{ success() }}'):
            with self.subTest(value=value):
                def mutate(job):
                    job['if'] = value
                    self.checker['step_by_name'](job, 'Validate manifest and resolve packages')['if'] = value
                    job['continue-on-error'] = False
                self.assertEqual(self.changed(mutate), [])

    def test_matrix_checkout_and_environment_bypasses_rejected(self):
        mutations = [lambda j: j['strategy']['matrix'].update(exclude=[{'shard': {'id': 'linux-1'}}]),
                     lambda j: j['strategy'].update({'fail-fast': True}),
                     lambda j: j['env'].update(PLATFORM='darwin'),
                     lambda j: j['env'].update(ACTIONS_RUNNER_PROCESS_CLEANUP='false'),
                     lambda j: j['steps'][0].update({'if': False}),
                     lambda j: j['steps'][0].update({'with': {'ref': 'unrelated'}}),
                     lambda j: j['steps'][1].update({'continue-on-error': True}),
                     lambda j: j['steps'].append(copy.deepcopy(j['steps'][4])),
                     lambda j: j.update(environment='manual-approval'),
                     lambda j: j['strategy']['matrix']['shard'][0].update(needs_gopls='false'),
                     lambda j: self.checker['step_by_name'](j, 'Upload shard timing').update(run='go test ./...'),
                     lambda j: self.checker['step_by_name'](j, 'Run shard once and summarize').update(shell='bash {0}'),
                     lambda j: self.checker['step_by_name'](j, 'Run shard once and summarize').update({'working-directory': '../outside'})]
        for index, mutation in enumerate(mutations):
            with self.subTest(case=index):
                self.assertTrue(self.changed(mutation))
        for key, value in [('env', {'GOFLAGS': '-run=NoTests'}), ('defaults', {'run': {'shell': 'sh'}})]:
            data = copy.deepcopy(self.workflow); data[key] = value
            self.assertTrue(self.checker['validate'](data))

    def test_postchecks_run_after_unrelated_failure_but_require_setup(self):
        # Evaluate the actual workflow's bounded Actions expression vocabulary.
        # Status functions suppress Actions' implicit success() prefix.
        names = ('Check retained ordinary originals across files', 'Check retained ordinary originals across files (Darwin)', 'Check current inventory owner', 'Check historical inventory owner')
        job = self.workflow['jobs']['test-darwin']
        good = dict.fromkeys(('checkout', 'setup_go', 'packages', 'gopls'), 'success')
        for name in names:
            with self.subTest(postcheck=name):
                step = self.checker['step_by_name'](job, name)
                self.assertIsNotNone(step, 'strict postcheck must be independent of earlier shell commands')
                expression = step['if']
                self.assertEqual(eligible(expression, 'darwin-1', good, prior_success=False), name != names[0],
                                'earlier caller failure must not suppress strict capture')
                self.assertEqual(eligible(expression, 'darwin-1', good), name != names[0])
                self.assertFalse(eligible(expression, 'darwin-1', good, cancelled=True))
                self.assertFalse(eligible(expression, 'linux-1', good))
                self.assertFalse(eligible(expression, 'darwin-2', good))
                native_good = dict(good, linux_normal='success', linux_race='success', race_ready='true')
                self.assertEqual(eligible(expression, 'linux-4', native_good, prior_success=False), name == names[0])
                for key in ('linux_normal', 'linux_race', 'race_ready'):
                    for outcome in ('missing', 'failure', 'skipped', 'cancelled', 'quarantined', 'false'):
                        self.assertFalse(eligible(expression, 'linux-4', dict(native_good, **{key: outcome}), prior_success=False))
                        self.assertEqual(eligible(expression, 'darwin-1', dict(native_good, **{key: outcome}), prior_success=False), name != names[0])
                self.assertFalse(eligible(expression, 'linux-4', good, cancelled=True))
                for prerequisite in good:
                    for outcome in ('failure', 'skipped', 'cancelled'):
                        self.assertFalse(eligible(expression, 'linux-4', dict(good, **{prerequisite: outcome}), prior_success=False))
                for prerequisite in good:
                    for outcome in ('failure', 'skipped', 'cancelled'):
                        with self.subTest(prerequisite=prerequisite, outcome=outcome):
                            bad = dict(good, **{prerequisite: outcome})
                            self.assertFalse(eligible(expression, 'darwin-1', bad, prior_success=False))
                for bad_expression in ("matrix.shard.id == 'darwin-1'", 'always()',
                                       expression.replace(" && steps.gopls.outcome == 'success'", ''),
                                       expression.replace('!cancelled()', 'always()')):
                    def mutate(job):
                        self.checker['step_by_name'](job, name)['if'] = bad_expression
                    self.assertTrue(self.changed(mutate), 'topology must reject unsafe or suppressing gates')

    def test_darwin_transport_provenance_is_not_optional(self):
        mutations = [lambda jobs: jobs['test-darwin']['outputs'].pop('darwin3'),
                     lambda jobs: jobs['repository-qualified']['steps'][2]['with'].update(
                         {'artifact-ids': '${{ needs.test-darwin.outputs.darwin3 }}'}),
                     lambda jobs: jobs['repository-qualified']['steps'][3]['with'].update({'run-id': '17'}),
                     lambda jobs: jobs['repository-qualified']['steps'][4].update({'continue-on-error': True}),
                     lambda jobs: jobs['repository-qualified']['steps'][-1]['env'].update(JOINED='success')]
        for mutate in mutations:
            data = copy.deepcopy(self.workflow)
            mutate(data['jobs'])
            self.assertTrue(self.checker['validate'](data))

    def test_early_failures_preserve_downstream_eligibility(self):
        job = self.workflow['jobs']['test-darwin']
        setup = dict.fromkeys(('checkout', 'setup_go', 'packages', 'gopls'), 'success')
        labels = ('Run shard once and summarize', 'Check controlled inventory source identity',
                  'Check Go-only normal-folder caller', 'Check durable inventory and legacy Describe across process exit')
        for bits in itertools.product((False, True), repeat=7):
            current, retained, shard, source, folder, setup_ok, cancelled = bits
            outcomes = dict(setup, gopls='success' if setup_ok else 'failure')
            prior = current and retained and setup_ok and not cancelled
            expected = setup_ok and not cancelled
            for label, result, step_id in zip(labels, (shard, source, folder, True),
                                              ('shard_run', 'source_identity', 'folder_caller', 'durable')):
                expression = self.checker['step_by_name'](job, label)['if']
                actual = eligible(expression, 'darwin-1', outcomes, prior, cancelled)
                self.assertEqual(actual, expected, (bits, label))
                outcomes[step_id] = ('success' if result else 'failure') if actual else 'skipped'
                prior = prior and (not actual or result)
                expected = expected and result

    def test_early_path_regressions_rejected(self):
        for label in ('Check current inventory owner', 'Check retained ordinary originals across files (Darwin)', 'Run shard once and summarize',
                      'Check controlled inventory source identity', 'Check Go-only normal-folder caller',
                      'Check durable inventory and legacy Describe across process exit'):
            for mode in ('omit', 'duplicate', 'late', 'mask', 'implicit-success', 'always'):
                with self.subTest(label=label, mode=mode):
                    def mutate(job):
                        step = self.checker['step_by_name'](job, label)
                        if mode == 'omit': job['steps'].remove(step)
                        elif mode == 'duplicate': job['steps'].append(copy.deepcopy(step))
                        elif mode == 'late': job['steps'].append(job['steps'].pop(job['steps'].index(step)))
                        elif mode == 'mask': step['continue-on-error'] = True
                        elif mode == 'implicit-success': del step['if']
                        else: step['if'] = 'always()'
                    self.assertTrue(self.changed(mutate))

    def test_postcheck_prerequisite_ids_are_bound_to_actual_setup(self):
        for label, expected in (('actions/checkout@v4', 'checkout'), ('actions/setup-go@v5', 'setup_go'),
                                ('Validate manifest and resolve packages', 'packages'), ('Install pinned gopls', 'gopls')):
            with self.subTest(prerequisite=label):
                def mutate(job):
                    step = next(s for s in job['steps'] if s.get('uses') == label or s.get('name') == label)
                    step['id'] = 'unrelated'
                self.assertTrue(self.changed(mutate))
        def duplicate(job):
            self.checker['step_by_name'](job, 'Run shard once and summarize')['id'] = 'gopls'
        self.assertTrue(self.changed(duplicate))
        def fake_manifest(job):
            self.checker['step_by_name'](job, 'Validate manifest and resolve packages')['run'] = 'true'
        self.assertTrue(self.changed(fake_manifest))

    def test_current_inventory_postcheck_guard_cannot_be_removed_or_masked(self):
        name = 'Check current inventory owner'
        mutations = [
            ('TestOrdinaryReviewedInventoryV3', 'TestCensusDefaultDurableInventoryProcesses'),
            ("'roots': ['TestOrdinaryReviewedInventoryV3']", "'roots': []"),
            ("'-json', ", ''),
            ("'-race', ", ''),
            ("'-timeout=3m'", "'-timeout=30m'"),
            ("result = runner['SUMMARY'].summarize_postcheck(invocation, base, expected_argv=argv)",
             "result = {'status': 'success', 'errors': []}"),
            ("raise SystemExit(0 if result['status'] == 'success' else 1)", 'raise SystemExit(0)'),
            ("python3 - <<'PY'", "python3 - <<'PY' || true"),
            ("python3 - <<'PY'", "python3 - <<'PY' | tee ignored.log"),
            ("runner['save'](base / 'manifest.json', invocation)", ''),
            ("runner['save'](base / 'go-test-summary.json', result)", ''),
            ("prefix='go-test-ordinary-reviewed-v3-'", "prefix='unuploaded-'"),
        ]
        for old, new in mutations:
            with self.subTest(old=old, new=new):
                def mutate(job):
                    step = self.checker['step_by_name'](job, name)
                    self.assertIn(old, step['run'])
                    step['run'] = step['run'].replace(old, new)
                self.assertTrue(self.changed(mutate))
        def remove_guard(job):
            step = self.checker['step_by_name'](job, name)
            prefix = step['run'].split("python3 - <<'PY'", 1)[0]
            step['run'] = prefix + "go test -race -tags lsp_trace_controlled_describe_fixture ./cmd/lsp-trace -run '^TestOrdinaryReviewedInventoryV3$' -count=1 -timeout=3m"
        self.assertTrue(self.changed(remove_guard))

    def test_historical_inventory_requires_both_owner_roots(self):
        for root in ('TestInventoryReferencePublication', 'TestInventorySemanticRefusal'):
            with self.subTest(root=root):
                def mutate(job):
                    step = self.checker['step_by_name'](job, 'Check historical inventory owner')
                    step['run'] = step['run'].replace(root, 'TestMissing')
                self.assertTrue(self.changed(mutate))

    def test_linux_retained_uses_actual_pinned_gopls(self):
        job = self.workflow['jobs']['test-linux']
        self.assertEqual([e['id'] for e in job['strategy']['matrix']['shard'] if e['needs_gopls']], ['linux-4'])
        self.assertEqual(self.checker['step_by_name'](job, 'Install pinned gopls')['run'].strip(), self.checker['PINNED_GOPLS_INSTALL'])
        for index in range(5):
            data = copy.deepcopy(self.workflow)
            matrix = data['jobs']['test-linux']['strategy']['matrix']['shard']
            matrix[index]['needs_gopls'] = not matrix[index]['needs_gopls']
            self.assertTrue(self.checker['validate'](data))
        for wrong in ('go install golang.org/x/tools/gopls@latest', 'go install golang.org/x/tools/gopls@v0.23.0', 'true'):
            def mutate(job):
                self.checker['step_by_name'](job, 'Install pinned gopls')['run'] = wrong
            self.assertTrue(self.changed(mutate))

    def test_retained_native_postcheck_is_exactly_once_and_fail_closed(self):
        name = 'Check retained ordinary originals across files'
        step = self.checker['step_by_name'](self.workflow['jobs']['test-darwin'], name)
        self.assertIsNotNone(step, 'retained native postcheck must exist')
        self.assertTrue(self.checker['condition_matches'](step, self.checker['RETAINED_NATIVE_CONDITION']))
        mutations = [
            ("'shard': os.environ['RETAINED_SHARD']", "'shard': 'darwin-1'"),
            ("os.environ['LSP_TRACE_RETAINED_GOPLS']", "'gopls'"),
            ("'ordinary-linux-v1'", "'controlled-fixture'"),
            ('lsp_trace_retained_native', 'lsp_trace_controlled_describe_fixture'),
            ('^TestHostedRetainedOrdinaryOriginalsAcrossFiles$', '^TestMissing$'),
            ("'roots': ['TestHostedRetainedOrdinaryOriginalsAcrossFiles']", "'roots': []"),
            ("'-json', ", ''),
            ("'-count=1'", "'-count=0'"),
            ("'-timeout=2m'", "'-timeout=20m'"),
            ("invocation.update(runner['capture'](argv, base, 'retained-native', checked_launch))",
             "invocation.update(runner['capture'](argv, base, 'retained-native', checked_launch))\n"
             "runner['capture'](argv, base, 'again', runner['launch'])"),
            ("result = runner['SUMMARY'].summarize_postcheck(invocation, base, expected_argv=argv)",
             "result = {'status': 'success', 'errors': []}"),
            ("raise SystemExit(0 if result['status'] == 'success' else 1)", 'raise SystemExit(0)'),
            ("python3 - <<'PY'", "python3 - <<'PY' || true"),
            ("runner['save'](base / 'manifest.json', invocation)", ''),
            ("runner['save'](base / 'go-test-summary.json', result)", ''),
            ("prefix='go-test-retained-native-'", "prefix='unuploaded-'"),
            ("'run_attempt': os.environ['GITHUB_RUN_ATTEMPT']", "'run_attempt': 'unknown'"),
        ]
        for old, new in mutations:
            with self.subTest(old=old):
                def mutate(job):
                    target = self.checker['step_by_name'](job, name)
                    self.assertIn(old, target['run'])
                    target['run'] = target['run'].replace(old, new)
                self.assertTrue(self.changed(mutate))
        for mode in ('delete', 'duplicate', 'linux', 'always', 'mask', 'env'):
            with self.subTest(mode=mode):
                def mutate(job):
                    target = self.checker['step_by_name'](job, name)
                    if mode == 'delete': job['steps'].remove(target)
                    elif mode == 'duplicate': job['steps'].append(copy.deepcopy(target))
                    elif mode == 'linux': target['if'] = "matrix.shard.id == 'linux-1'"
                    elif mode == 'always': target['if'] = 'always()'
                    elif mode == 'mask': target['continue-on-error'] = True
                    elif mode == 'env': target['env']['GOTOOLCHAIN'] = 'auto'
                self.assertTrue(self.changed(mutate))

    def test_linux_witness_gates_use_boolean_output_and_real_setup(self):
        import re
        job = self.workflow['jobs']['test-linux']
        normal = self.checker['step_by_name'](job, 'Validate Linux supervision normal witness')
        race = self.checker['step_by_name'](job, 'Check Linux supervision race witness')
        good = dict.fromkeys(('checkout', 'setup_go', 'packages', 'linux_normal'), 'success')
        def eligible(step, outcomes=good, ready='true', shard='linux-4', cancelled=False):
            expression = step['if'][3:-2].strip()
            self.assertIn('!cancelled()', expression, 'must override implicit success() after unrelated failures')
            expression = expression.replace('!cancelled()', str(not cancelled))
            expression = expression.replace('steps.linux_normal.outputs.race_ready', repr(ready))
            expression = expression.replace('matrix.shard.id', repr(shard))
            expression = re.sub(r'steps\.([a-z_]+)\.outcome', lambda m: repr(outcomes.get(m[1], 'skipped')), expression)
            return eval(expression.replace('&&', ' and '), {'__builtins__': {}}, {})
        self.assertTrue(eligible(normal))
        self.assertTrue(eligible(race))
        for value in ('false', '', 'False', None, True):
            self.assertFalse(eligible(race, ready=value), 'only the exact true output string admits race')
        for step in (normal, race):
            self.assertFalse(eligible(step, cancelled=True))
            for shard in ('linux-1', 'linux-5', 'darwin-1'):
                self.assertFalse(eligible(step, shard=shard))
            for prerequisite in ('checkout', 'setup_go', 'packages'):
                for outcome in ('failure', 'skipped', 'cancelled'):
                    self.assertFalse(eligible(step, outcomes=dict(good, **{prerequisite: outcome})))
        for outcome in ('failure', 'skipped', 'cancelled'):
            self.assertFalse(eligible(race, outcomes=dict(good, linux_normal=outcome)))
        # A failed ordinary shard does not itself suppress the non-executing witness.
        self.assertTrue(eligible(normal, outcomes=dict(good, shard_run='failure')))
        self.assertTrue(eligible(race, outcomes=dict(good, shard_run='failure')))

    def test_linux_witness_contract_mutants_are_rejected(self):
        normal_name = 'Validate Linux supervision normal witness'
        race_name = 'Check Linux supervision race witness'
        for name in (normal_name, race_name):
            for mode in ('delete', 'duplicate', 'condition', 'mask', 'environment', 'status', 'save'):
                with self.subTest(name=name, mode=mode):
                    def mutate(job):
                        step = self.checker['step_by_name'](job, name)
                        if mode == 'delete': job['steps'].remove(step)
                        elif mode == 'duplicate': job['steps'].append(copy.deepcopy(step))
                        elif mode == 'condition': step['if'] = "!cancelled() && matrix.shard.id == 'linux-4'"
                        elif mode == 'mask': step['continue-on-error'] = True
                        elif mode == 'environment': step['env']['GOFLAGS'] = '-run=NoTests'
                        elif mode == 'status': step['run'] = step['run'].replace("raise SystemExit(0 if result['status'] == 'success' else 1)", 'raise SystemExit(0)')
                        elif mode == 'save': step['run'] = step['run'].replace("runner['save'](base / 'go-test-summary.json', result)", '')
                    self.assertTrue(self.changed(mutate))
        for old, new in [("'-race', ", ''), ("'-count=1'", "'-count=0'"),
                         ("'-timeout=60s'", "'-timeout=10m'"), ('summary.LINUX_RACE_ROOTS', '[]'),
                         ('summary.LINUX_REQUIRED_SUBCASES', '()'),
                         ("invocation.update(runner['capture'](argv, base, invocation['id'], runner['launch']))",
                          "invocation.update(runner['capture'](argv, base, invocation['id'], runner['launch']))\nrunner['capture'](argv, base, 'again', runner['launch'])")]:
            with self.subTest(old=old):
                def mutate(job):
                    step = self.checker['step_by_name'](job, race_name)
                    self.assertIn(old, step['run']); step['run'] = step['run'].replace(old, new)
                self.assertTrue(self.changed(mutate))
        def wrong_output(job):
            step = self.checker['step_by_name'](job, 'Run shard once and summarize')
            step['run'] = step['run'].replace('echo "evidence=$telemetry_dir" >> "$GITHUB_OUTPUT"', 'true')
        self.assertTrue(self.changed(wrong_output))

    def test_each_postcheck_delete_selector_deadline_condition_env_rejected(self):
        names = ['Check controlled inventory source identity', 'Check Go-only normal-folder caller',
                 'Check durable inventory and legacy Describe across process exit']
        for name in names:
            for mode in ('delete', 'selector', 'deadline', 'condition', 'status', 'env', 'tag', 'count', 'always'):
                with self.subTest(name=name, mode=mode):
                    def mutate(job):
                        step = self.checker['step_by_name'](job, name)
                        if mode == 'delete': job['steps'].remove(step)
                        elif mode == 'selector': step['run'] = step['run'].replace('^Test', '^Different')
                        elif mode == 'deadline': step['run'] = step['run'].replace('-timeout=2m', '-timeout=20m')
                        elif mode == 'condition': step['if'] = '${{ false }}'
                        elif mode == 'always': step['if'] = 'always() && (' + step['if'] + ')'
                        elif mode == 'status': step['continue-on-error'] = True
                        elif mode == 'env': step['env'] = {'GOPROXY': 'on'}
                        elif mode == 'tag': step['run'] = step['run'].replace('-tags lsp_trace_controlled_describe_fixture ', '')
                        elif mode == 'count': step['run'] = step['run'].replace('-count=1', '-count=0')
                    self.assertTrue(self.changed(mutate))


if __name__ == '__main__':
    unittest.main()
