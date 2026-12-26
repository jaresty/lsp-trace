#!/usr/bin/env python3
"""Original topology guards, migrated from pipeline statuses to checked-plan exit."""
import itertools
import json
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
    expression = expression.replace('env.PLATFORM', repr(shard.split('-')[0]))
    for output in ('owns_linux_supervision', 'needs_gopls'):
        expression = expression.replace('steps.packages.outputs.' + output, repr(outcomes.get(output, 'missing')))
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

    def test_surviving_darwin_chain_has_no_retired_prerequisites(self):
        job = self.workflow['jobs']['test-darwin']
        setup = dict.fromkeys(('checkout', 'setup_go', 'packages', 'gopls'), 'success')
        labels = ('Run shard once and summarize',
                  'Check publication completion across process exit')
        for bits in itertools.product((False, True), repeat=3):
            shard, setup_ok, cancelled = bits
            outcomes = dict(setup, gopls='success' if setup_ok else 'failure')
            prior = setup_ok and not cancelled
            expected = prior
            for label, result, step_id in zip(labels, (shard, True), ('shard_run', 'publication')):
                expression = self.checker['step_by_name'](job, label)['if']
                actual = eligible(expression, 'darwin-1', outcomes, prior, cancelled)
                self.assertEqual(actual, expected, (bits, label))
                outcomes[step_id] = ('success' if result else 'failure') if actual else 'skipped'
                prior = prior and (not actual or result)
                expected = expected and result

    def test_private_cli_source_identity_postcheck_is_retired(self):
        for platform in ('linux', 'darwin'):
            job = self.workflow['jobs']['test-' + platform]
            text = json.dumps(job)
            for retired in ('Check controlled inventory source identity',
                            'TestCensusFreshIdentityCaptureV3', 'source_identity'):
                self.assertNotIn(retired, text)
        def reintroduce(job):
            job['steps'].insert(-1, {'name': 'Check controlled inventory source identity',
                                    'id': 'source_identity', 'run': 'true'})
        self.assertTrue(self.changed(reintroduce))

    def test_publication_postcheck_requires_successful_native_prerequisites(self):
        name = 'Check publication completion across process exit'
        step = self.checker['step_by_name'](self.workflow['jobs']['test-darwin'], name)
        good = dict.fromkeys(('checkout', 'setup_go', 'packages', 'gopls', 'shard_run'), 'success')
        self.assertTrue(eligible(step['if'], 'darwin-1', good, prior_success=False))
        self.assertFalse(eligible(step['if'], 'darwin-1', good, cancelled=True))
        for shard in ('linux-1', 'linux-4', 'darwin-2', 'darwin-3', 'darwin-4'):
            self.assertFalse(eligible(step['if'], shard, good))
        for prerequisite in good:
            for outcome in ('failure', 'skipped', 'cancelled'):
                self.assertFalse(eligible(step['if'], 'darwin-1', dict(good, **{prerequisite: outcome})))
        for clause in ("env.PLATFORM == 'darwin'", "matrix.shard.id == 'darwin-1'",
                       *("steps.%s.outcome == 'success'" % key for key in good)):
            def mutate(job):
                target = self.checker['step_by_name'](job, name)
                self.assertIn(' && ' + clause, target['if'])
                target['if'] = target['if'].replace(' && ' + clause, '')
            self.assertTrue(self.changed(mutate))

    def test_early_path_regressions_rejected(self):
        for label in ('Check publication completion across process exit',):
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

    def test_native_shards_keep_actual_pinned_gopls(self):
        job = self.workflow['jobs']['test-linux']
        install = self.checker['step_by_name'](job, 'Install pinned gopls')
        self.assertEqual(install['run'].strip(), self.checker['PINNED_GOPLS_INSTALL'])
        good = dict.fromkeys(('checkout', 'setup_go', 'packages'), 'success')
        good['needs_gopls'] = 'true'
        for shard in ('linux-1', 'linux-3', 'linux-4', 'darwin-1'):
            self.assertTrue(eligible(install['if'], shard, good, prior_success=False))
            for marker in ('false', '', 'True', True, None):
                self.assertFalse(eligible(install['if'], shard, dict(good, needs_gopls=marker), prior_success=False))
        for prerequisite in ('checkout', 'setup_go', 'packages'):
            self.assertFalse(eligible(install['if'], 'linux-3', dict(good, **{prerequisite: 'failure'}), prior_success=False))
        self.assertFalse(eligible(install['if'], 'linux-3', good, cancelled=True))
        for wrong in ('go install golang.org/x/tools/gopls@latest', 'go install golang.org/x/tools/gopls@v0.23.0', 'true'):
            def mutate(job):
                self.checker['step_by_name'](job, 'Install pinned gopls')['run'] = wrong
            self.assertTrue(self.changed(mutate))
        for wrong in ('matrix.shard.needs_gopls', "matrix.shard.id == 'linux-4'", 'always()'):
            def mutate(job):
                self.checker['step_by_name'](job, 'Install pinned gopls')['if'] = wrong
            self.assertTrue(self.changed(mutate))

    def test_retired_producers_are_absent(self):
        text = WORKFLOW.read_text() + CHECK.read_text()
        for retired in ('TestOrdinaryReviewedInventoryV3', 'TestHostedRetainedOrdinaryOriginalsAcrossFiles',
                        'TestCensusFolder(GoHost', 'TestCensusDurableNormalFolderProcesses',
                        'steps.folder_caller', 'retained-command', 'retained-env'):
            self.assertNotIn(retired, text)

    def test_linux_witness_gates_use_boolean_output_and_real_setup(self):
        import re
        job = self.workflow['jobs']['test-linux']
        normal = self.checker['step_by_name'](job, 'Validate Linux foreground direct-child normal witness')
        race = self.checker['step_by_name'](job, 'Check Linux foreground direct-child race witness')
        good = dict.fromkeys(('checkout', 'setup_go', 'packages', 'linux_normal'), 'success')
        good['owns_linux_supervision'] = 'true'
        def eligible(step, outcomes=good, ready='true', shard='linux-3', cancelled=False):
            expression = step['if'][3:-2].strip()
            self.assertIn('!cancelled()', expression, 'must override implicit success() after unrelated failures')
            expression = expression.replace('!cancelled()', str(not cancelled))
            expression = expression.replace('steps.linux_normal.outputs.race_ready', repr(ready))
            expression = expression.replace('env.PLATFORM', repr(shard.split('-')[0]))
            expression = expression.replace('steps.packages.outputs.owns_linux_supervision', repr(outcomes.get('owns_linux_supervision', 'missing')))
            expression = expression.replace('matrix.shard.id', repr(shard))
            expression = re.sub(r'steps\.([a-z_]+)\.outcome', lambda m: repr(outcomes.get(m[1], 'skipped')), expression)
            return eval(expression.replace('&&', ' and '), {'__builtins__': {}}, {})
        self.assertTrue(eligible(normal))
        self.assertTrue(eligible(race))
        for value in ('false', '', 'False', None, True):
            self.assertFalse(eligible(race, ready=value), 'only the exact true output string admits race')
        for step in (normal, race):
            self.assertFalse(eligible(step, cancelled=True))
            self.assertFalse(eligible(step, shard='darwin-1'))
            for shard in ('linux-1', 'linux-4', 'linux-5'):
                self.assertFalse(eligible(step, shard=shard, outcomes=dict(good, owns_linux_supervision='false')))
                self.assertTrue(eligible(step, shard=shard))  # validated owner may move
            for marker in ('false', '', 'True', True, None):
                self.assertFalse(eligible(step, outcomes=dict(good, owns_linux_supervision=marker)))
            for prerequisite in ('checkout', 'setup_go', 'packages'):
                for outcome in ('failure', 'skipped', 'cancelled'):
                    self.assertFalse(eligible(step, outcomes=dict(good, **{prerequisite: outcome})))
        for outcome in ('failure', 'skipped', 'cancelled'):
            self.assertFalse(eligible(race, outcomes=dict(good, linux_normal=outcome)))
        # A failed ordinary shard does not itself suppress the non-executing witness.
        self.assertTrue(eligible(normal, outcomes=dict(good, shard_run='failure')))
        self.assertTrue(eligible(race, outcomes=dict(good, shard_run='failure')))

    def test_linux_witness_contract_mutants_are_rejected(self):
        normal_name = 'Validate Linux foreground direct-child normal witness'
        race_name = 'Check Linux foreground direct-child race witness'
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
        names = ['Check publication completion across process exit']
        for name in names:
            for mode in ('delete', 'selector', 'deadline', 'condition', 'status', 'env', 'count', 'always'):
                with self.subTest(name=name, mode=mode):
                    def mutate(job):
                        step = self.checker['step_by_name'](job, name)
                        if mode == 'delete': job['steps'].remove(step)
                        elif mode == 'selector': step['run'] = step['run'].replace('^Test', '^Different')
                        elif mode == 'deadline': step['run'] = step['run'].replace('-timeout=1m', '-timeout=20m')
                        elif mode == 'condition': step['if'] = '${{ false }}'
                        elif mode == 'always': step['if'] = 'always() && (' + step['if'] + ')'
                        elif mode == 'status': step['continue-on-error'] = True
                        elif mode == 'env': step['env'] = {'GOPROXY': 'on'}
                        elif mode == 'count': step['run'] = step['run'].replace('-count=1', '-count=0')
                    self.assertTrue(self.changed(mutate))


class PlatformIndependenceTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.checker = runpy.run_path(str(CHECK))
        cls.workflow = cls.checker['load_workflow'](WORKFLOW)

    def test_required_job_cannot_be_missing(self):
        data = copy.deepcopy(self.workflow)
        data['jobs'].pop('platform-independence', None)
        self.assertIn('platform-independence: independent full guard execution required',
                      self.checker['validate'](data))

    def test_guard_dependency_is_required(self):
        data = copy.deepcopy(self.workflow)
        needs = data['jobs']['repository-qualified']['needs']
        data['jobs']['repository-qualified']['needs'] = [n for n in needs if n != 'platform-independence']
        self.assertIn('repository-qualified: needs mismatch', self.checker['validate'](data))

    def test_independent_job_has_only_setup_and_full_guard(self):
        self.assertEqual(self.checker['validate'](self.workflow), [])
        job = self.workflow['jobs']['platform-independence']
        self.assertEqual(set(job), {'runs-on', 'steps'})
        self.assertEqual(job['runs-on'], 'ubuntu-latest')
        self.assertEqual(job['steps'], [
            {'uses': 'actions/checkout@v4'},
            {'uses': 'actions/setup-go@v5', 'with': {'go-version-file': 'go.mod'}},
            {'name': 'Enforce platform independence', 'run': 'go run ./scripts/platformguard .'},
        ])

    def test_job_and_every_step_reject_execution_overrides(self):
        overrides = [('if', False), ('if', '${{ false }}'), ('if', 'success()'),
                     ('if', True), ('continue-on-error', True),
                     ('continue-on-error', '${{ true }}'), ('continue-on-error', False),
                     ('env', {'GOFLAGS': '-tags=ignore'}),
                     ('defaults', {'run': {'shell': 'bash {0}'}}),
                     ('needs', ['quality']), ('environment', 'approval'),
                     ('working-directory', 'scripts'), ('shell', 'bash {0}')]
        for index in (None, 0, 1, 2):
            for key, value in overrides:
                with self.subTest(step=index, key=key, value=value):
                    data = copy.deepcopy(self.workflow)
                    job = data['jobs']['platform-independence']
                    owner = job if index is None else job['steps'][index]
                    owner[key] = value
                    self.assertIn('platform-independence: independent full guard execution required',
                                  self.checker['validate'](data))

    def test_narrowed_masked_dead_and_alternate_commands_rejected(self):
        command = 'go run ./scripts/platformguard .'
        for replacement in ('true', command + ' internal/example.go',
                            'go run ./scripts/platformguard ./internal',
                            command + ' || true', command + '; exit 0',
                            command + ' | tee guard.log', 'false && ' + command,
                            'echo "' + command + '"', '# ' + command,
                            'if false; then ' + command + '; fi',
                            command + '\ntrue', 'exec ' + command,
                            './scripts/check-platformguard.sh'):
            with self.subTest(command=replacement):
                data = copy.deepcopy(self.workflow)
                data['jobs']['platform-independence']['steps'][-1]['run'] = replacement
                self.assertIn('platform-independence: independent full guard execution required',
                              self.checker['validate'](data))

    def test_missing_extra_reordered_and_changed_setup_rejected(self):
        mutations = [lambda j: j['steps'].pop(0),
                     lambda j: j['steps'].pop(1),
                     lambda j: j['steps'].pop(2),
                     lambda j: j['steps'].append({'run': 'true'}),
                     lambda j: j['steps'].reverse(),
                     lambda j: j['steps'][0].update({'with': {'ref': 'other'}}),
                     lambda j: j['steps'][1].update({'with': {'go-version': '1.20'}}),
                     lambda j: j['steps'][0].update({'uses': 'unrelated/action@v1'}),
                     lambda j: j.update({'strategy': {'matrix': {'skip': [True]}}})]
        for index, mutate in enumerate(mutations):
            with self.subTest(case=index):
                data = copy.deepcopy(self.workflow)
                mutate(data['jobs']['platform-independence'])
                self.assertIn('platform-independence: independent full guard execution required',
                              self.checker['validate'](data))

    def test_local_guard_is_last_and_unmasked(self):
        script = (ROOT / 'scripts/check-ci.sh').read_text()
        validate = self.checker['validate_ci_script']
        self.assertEqual(validate(script), [])
        command = 'go run ./scripts/platformguard .'
        self.assertEqual(script.count(command), 1)
        for replacement in ('', '# ' + command, command + ' internal/example.go',
                            command + ' || true', command + '; exit 0',
                            command + ' | tee guard.log', 'false && ' + command,
                            'if false; then ' + command + '; fi',
                            'echo "' + command + '"', 'true'):
            with self.subTest(command=replacement):
                self.assertTrue(validate(script.replace(command, replacement)))
        for modified in (script.replace('#!/bin/sh', '#!/usr/bin/true'),
                         script.replace('#!/bin/sh\n', ''),
                         script.replace('set -eu', 'set +e'),
                         script.replace('cd "$root"', 'cd /tmp'),
                         script.replace(command, '') + 'if false; then\n' + command + '\nfi\n',
                         script.replace(command, '').replace('set -eu', 'set -eu\n' + command),
                         script.replace('python3 scripts/check-ci-topology.py\n', ''),
                         script + 'true\n'):
            self.assertTrue(validate(modified))


class SharedContractsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.checker = runpy.run_path(str(CHECK))
        cls.workflow = cls.checker['load_workflow'](WORKFLOW)

    def test_required_job_cannot_be_missing(self):
        data = copy.deepcopy(self.workflow)
        data['jobs'].pop('shared-contracts', None)
        self.assertIn('shared-contracts: native evidence contract mismatch', self.checker['validate'](data))

    def test_required_aggregate_dependency(self):
        data = copy.deepcopy(self.workflow)
        needs = data['jobs']['repository-qualified']['needs']
        data['jobs']['repository-qualified']['needs'] = [n for n in needs if n != 'shared-contracts']
        self.assertIn('repository-qualified: needs mismatch', self.checker['validate'](data))

    def changed(self, mutate):
        data = copy.deepcopy(self.workflow)
        mutate(data['jobs']['shared-contracts'])
        self.assertIn('shared-contracts: native evidence contract mismatch', self.checker['validate'](data))

    def test_three_native_runners_and_same_command(self):
        self.assertEqual(self.checker['validate'](self.workflow), [])
        job = self.workflow['jobs']['shared-contracts']
        self.assertEqual(job['strategy'], {'fail-fast': False, 'matrix': {
            'os': ['ubuntu-latest', 'macos-latest', 'windows-latest']}})
        self.assertEqual(job['runs-on'], '${{ matrix.os }}')
        self.assertNotIn('needs', job)
        run = job['steps'][2]['run']
        self.assertEqual(run.count('go test '), 1)
        self.assertIn("go test -json -count=1 ./internal/graphprovenance -run '^Test(SourceReaderPrivateV1|V2WorkspacePortableValidation|V2WorkspaceNativeCapture|SourceWithholdingPrivate|PrivateSourceCodec)'", run)

    def test_matrix_dependency_and_overrides_rejected(self):
        mutations = [lambda j: j['strategy']['matrix']['os'].pop(),
                     lambda j: j['strategy']['matrix'].update(exclude=[{'os': 'windows-latest'}]),
                     lambda j: j['strategy'].update({'fail-fast': True}),
                     lambda j: j.update({'needs': ['platform-independence']}),
                     lambda j: j.update({'runs-on': 'ubuntu-latest'}),
                     lambda j: j.update({'env': {'GOOS': 'linux'}}),
                     lambda j: j.update({'defaults': {'run': {'shell': 'bash {0}'}}})]
        for mutate in mutations:
            self.changed(mutate)
        for index in (None, 0, 1, 2, 3, 4):
            for key, value in [('if', False), ('continue-on-error', True),
                               ('working-directory', 'other'), ('env', {'GOFLAGS': '-skip=Test'})]:
                with self.subTest(step=index, key=key):
                    self.changed(lambda j: (j if index is None else j['steps'][index]).update({key: value}))

    def test_command_validation_and_artifact_bypasses_rejected(self):
        for old, new in [('-count=1', '-count=0'), ('-json ', ''),
                         ('^Test(', '^TestMissing('), ('set -o pipefail', 'true'),
                         (' | tee ', ' || true | tee '),
                         ('go test ', 'GOOS=linux go test '),
                         ('--revision "$GITHUB_SHA"', '--revision stale'),
                         ('prepare', 'validate')]:
            self.changed(lambda j: j['steps'][2].update(run=j['steps'][2]['run'].replace(old, new)))
        for index in (0, 1, 2, 3, 4):
            self.changed(lambda j: j['steps'].pop(index))
        self.changed(lambda j: j['steps'].append({'run': 'true'}))
        self.changed(lambda j: j['steps'][0].update({'with': {'ref': 'other'}}))
        self.changed(lambda j: j['steps'][1].update({'with': {'go-version': '1.20'}}))
        self.changed(lambda j: j['steps'][3].update(run='true'))
        self.changed(lambda j: j['steps'][3].pop('if'))
        self.changed(lambda j: j['steps'][4].pop('if'))
        self.changed(lambda j: j['steps'][4]['with'].update({'if-no-files-found': 'warn'}))
        self.changed(lambda j: j['steps'][4]['with'].update({'path': 'wrong'}))
        self.changed(lambda j: j['steps'][4]['with'].update({'name': 'shared-contracts'}))


if __name__ == '__main__':
    unittest.main()
