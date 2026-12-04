#!/usr/bin/env python3
"""Structurally validate the CI workflow using Ruby's standard Psych YAML parser."""
import argparse
import json
import re
import shlex
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REQUIRED_NEEDS = {"quality", "elixir-companion", "test-linux", "test-darwin", "unix-vet-build", "windows"}
PARENT_PYTHON_FILES = [
    "scripts/retain-qualification.py", "scripts/check-program-c-profiles.py", "scripts/test-program-c-profiles.py",
    "scripts/check-program-c-gate-ii.py", "scripts/test-program-c-gate-ii.py", "scripts/check-program-c-gate-ii-v4.py",
    "scripts/test-program-c-gate-ii-v4.py",
]
NEW_PYTHON_FILES = [
    "scripts/check-ci-shards.py", "scripts/generate-ci-shards.py", "scripts/map-ci-affected-packages.py",
    "scripts/summarize-go-test-json.py", "scripts/check-ci-topology.py", "scripts/test-ci-shards.py",
    "scripts/test-ci-affected-packages.py", "scripts/test-summarize-go-test-json.py", "scripts/test-ci-topology.py",
    "scripts/run-ci-shard.py", "scripts/test-run-ci-shard.py",
    "scripts/darwin_assignment.py", "scripts/darwin_execution.py", "scripts/test-darwin-execution.py",
]


def load_workflow(path):
    ruby = "require 'yaml'; require 'json'; puts JSON.generate(YAML.safe_load(File.read(ARGV[0]), aliases: true))"
    result = subprocess.run(["ruby", "-e", ruby, str(path)], text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if result.returncode:
        raise ValueError("workflow YAML parse failed: " + result.stderr.strip())
    return json.loads(result.stdout)


def fail(errors, message):
    errors.append(message)


def step_by_name(job, name):
    return next((step for step in job.get("steps", []) if step.get("name") == name), None)


def strip_shell_comment(line):
    """Remove an unquoted shell comment; this is deliberately not a full shell parser."""
    quote = None
    escaped = False
    for index, char in enumerate(line):
        if escaped:
            escaped = False
            continue
        if char == "\\" and quote != "'":
            escaped = True
            continue
        if quote:
            if char == quote:
                quote = None
            continue
        if char in "'\"":
            quote = char
        elif char == "#" and (index == 0 or line[index - 1].isspace()):
            return line[:index]
    return line


def executable_shell_lines(script):
    """Return normalized non-comment lines for the simple CI shell form we enforce."""
    return [
        " ".join(line.split())
        for raw in script.splitlines()
        if (line := strip_shell_comment(raw).strip())
    ]


def validate_shard_script(script):
    """One checked plan replaces one pipeline, not the exact-execution invariant.

    Exact shell form prevents extra/dead commands, status masking, unchecked runner
    variants and relative telemetry. Runner unit tests own argv/plan/exit semantics.
    """
    lines = executable_shell_lines(script)
    runners = [line for line in lines if 'scripts/run-ci-shard.py' in line]
    if len(runners) != 1 or any(re.search(r'\bgo\s+test\b', line) for line in lines):
        return False, False, False
    telemetry = 'telemetry_dir=$(mktemp -d "$RUNNER_TEMP/go-test-${{ matrix.shard.id }}-XXXXXX")'
    command = ('exec python3 scripts/run-ci-shard.py --platform "$PLATFORM" '
               '--shard "${{ matrix.shard.id }}" --revision "$GITHUB_SHA" --output "$telemetry_dir"')
    telemetry_ok = telemetry in lines and '--output "$telemetry_dir"' in runners[0] and lines.index(telemetry) < lines.index(runners[0])
    output = 'echo "evidence=$telemetry_dir" >> "$GITHUB_OUTPUT"'
    return True, lines == [telemetry, output, command], telemetry_ok


# Normative postchecks, not derived from the candidate under validation.
# Preserve ownership and commands. Strict captures are independent of unrelated
# test failures but require real successful prerequisites and no cancellation.
INDEPENDENT_POSTCHECK_CONDITION = (
    "!cancelled() && matrix.shard.id == 'darwin-1'"
    " && steps.checkout.outcome == 'success' && steps.setup_go.outcome == 'success'"
    " && steps.packages.outcome == 'success' && steps.gopls.outcome == 'success'")
SHARD_CONDITION = f"success() || ({INDEPENDENT_POSTCHECK_CONDITION})"
PREREQUISITE_IDS = {'Check controlled inventory source identity': 'source_identity',
                    'Check Go-only normal-folder caller': 'folder_caller',
                    'Check Linux supervision race witness': 'linux_race','Run shard once and summarize': 'shard_run',
                    'Validate Linux supervision normal witness': 'linux_normal',
                    'actions/checkout@v4': 'checkout', 'actions/setup-go@v5': 'setup_go',
                    'Validate manifest and resolve packages': 'packages', 'Install pinned gopls': 'gopls'}
CURRENT_INVENTORY_POSTCHECK = """python3 - <<'PY'
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
base = Path(tempfile.mkdtemp(prefix='go-test-ordinary-reviewed-v3-', dir=os.environ['RUNNER_TEMP']))
invocation = {'id': 'ordinary-reviewed-v3', 'packages': ['lsp-trace/cmd/lsp-trace'],
              'roots': ['TestOrdinaryReviewedInventoryV3'], 'selector': '^TestOrdinaryReviewedInventoryV3$'}
argv = ['go', 'test', '-json', '-race', '-tags', 'lsp_trace_controlled_describe_fixture',
        './cmd/lsp-trace', '-run', invocation['selector'], '-count=1', '-timeout=3m']
runner['save'](base / 'manifest.json', dict(invocation, argv=argv, state='pending'))
invocation.update(runner['capture'](argv, base, 'ordinary-reviewed-v3', runner['launch']))
runner['save'](base / 'manifest.json', invocation)
result = runner['SUMMARY'].summarize_postcheck(invocation, base, expected_argv=argv)
runner['save'](base / 'go-test-summary.json', result)
print('Current inventory postcheck:', result['status'], result['errors'])
raise SystemExit(0 if result['status'] == 'success' else 1)
PY"""
RETAINED_NATIVE_CONDITION = INDEPENDENT_POSTCHECK_CONDITION.replace("matrix.shard.id == 'darwin-1'", "(matrix.shard.id == 'linux-4' && steps.linux_normal.outcome == 'success' && steps.linux_normal.outputs.race_ready == 'true' && steps.linux_race.outcome == 'success')")
PINNED_GOPLS_INSTALL = r"""go install golang.org/x/tools/gopls@v0.23.0
GOPLS_INSTALL_PATH="$(go env GOPATH)/bin/gopls" python3 - <<'PY'
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
base = Path(tempfile.mkdtemp(prefix='go-test-gopls-identity-', dir=os.environ['RUNNER_TEMP']))
receipt = runner['SUMMARY'].retain_gopls_identity(os.environ['GOPLS_INSTALL_PATH'], base, runner['capture'], runner['launch'])
with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
    output.write('binary=' + receipt['path'] + '\nidentity=' + str(base) + '\n')
PY"""
RETAINED_NATIVE_POSTCHECK = """python3 - <<'PY'
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
base = Path(tempfile.mkdtemp(prefix='go-test-retained-native-', dir=os.environ['RUNNER_TEMP']))
identity_base = Path(os.environ['GOPLS_IDENTITY'])
try:
    identity = runner['SUMMARY'].verify_gopls_identity(identity_base, os.environ['LSP_TRACE_RETAINED_GOPLS'])
except (OSError, ValueError, KeyError) as error:
    print('gopls identity prerequisite refused; retained capture not started')
    raise SystemExit(1)
def checked_launch(argv, stdout, stderr):
    if runner['SUMMARY'].verify_gopls_identity(identity_base, os.environ['LSP_TRACE_RETAINED_GOPLS']) != identity:
        raise ValueError('gopls identity changed before launch')
    return runner['launch'](argv, stdout, stderr)
context = {'run_id': os.environ['GITHUB_RUN_ID'], 'run_attempt': os.environ['GITHUB_RUN_ATTEMPT'],
           'revision': os.environ['GITHUB_SHA'], 'job': os.environ['GITHUB_JOB'],
           'platform': os.environ['PLATFORM'], 'shard': os.environ['RETAINED_SHARD'], 'mode': 'retained-native',
           'attempt': base.name, 'gopls_binary': os.environ['LSP_TRACE_RETAINED_GOPLS'],
           'gopls_pin': identity['version'], 'backend': 'ordinary-linux-v1' if os.environ['PLATFORM'] == 'linux' else 'retained-darwin-v1'}
invocation = {'id': 'retained-native', 'packages': ['lsp-trace/cmd/lsp-trace'],
              'roots': ['TestHostedRetainedOrdinaryOriginalsAcrossFiles'],
              'selector': '^TestHostedRetainedOrdinaryOriginalsAcrossFiles$', 'context': context, 'gopls_identity': identity}
# Two sequential 15s acquisition leases, then remaining last-lease wait;
# 2m adds setup/reopen/inspection allowance, not a measured runtime claim.
argv = ['go', 'test', '-json', '-tags', 'lsp_trace_retained_native',
        './cmd/lsp-trace', '-run', invocation['selector'], '-count=1', '-timeout=2m']
runner['save'](base / 'manifest.json', dict(invocation, argv=argv, state='pending'))
invocation.update(runner['capture'](argv, base, 'retained-native', checked_launch))
runner['save'](base / 'manifest.json', invocation)
result = runner['SUMMARY'].summarize_postcheck(invocation, base, expected_argv=argv)
if invocation.get('capture_stability') != 'quarantined-mutable':
    try:
        if runner['SUMMARY'].verify_gopls_identity(identity_base, os.environ['LSP_TRACE_RETAINED_GOPLS']) != identity:
            raise ValueError('gopls identity changed after capture')
    except (OSError, ValueError, KeyError) as error:
        result['status'] = 'failure'
        result['errors'].append(str(error))
result['context'] = context
result['gopls_identity'] = identity
runner['save'](base / 'go-test-summary.json', result)
# Child output stays in the artifact; only fixed diagnostic categories reach the log.
reason = 'capture identity mismatch or unsuccessful exit' if 'unsuccessful or mismatched capture identity' in result['errors'] else 'see shard timing artifact'
print('Retained native postcheck:', 'success' if result['status'] == 'success' else 'failure: ' + reason)
raise SystemExit(0 if result['status'] == 'success' else 1)
PY"""
LINUX_NORMAL_CONDITION = "!cancelled() && matrix.shard.id == 'linux-4' && steps.checkout.outcome == 'success' && steps.setup_go.outcome == 'success' && steps.packages.outcome == 'success'"
LINUX_RACE_CONDITION = "!cancelled() && matrix.shard.id == 'linux-4' && steps.checkout.outcome == 'success' && steps.setup_go.outcome == 'success' && steps.packages.outcome == 'success' && steps.linux_normal.outcome == 'success' && steps.linux_normal.outputs.race_ready == 'true'"
LINUX_NORMAL_POSTCHECK = r"""python3 - <<'PY'
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
base = Path(tempfile.mkdtemp(prefix='go-test-linux-supervision-normal-', dir=os.environ['RUNNER_TEMP']))
source = os.environ.get('NORMAL_EVIDENCE', '')
result = (runner['SUMMARY'].summarize_linux_normal(Path(source), os.environ['GITHUB_SHA'],
          runner['CHECK'].POLICY['root_batching']['toolchain']) if source else
          {'status': 'failure', 'race_ready': False, 'errors': ['normal shard evidence path missing']})
result['normal_evidence'] = source
runner['save'](base / 'go-test-summary.json', result)
with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
    output.write('race_ready=' + str(result['race_ready']).lower() + '\n')
    output.write('evidence=' + str(base) + '\n')
print('Linux normal witness:', result['status'], result['errors'])
raise SystemExit(0 if result['status'] == 'success' else 1)
PY"""
LINUX_RACE_POSTCHECK = r"""python3 - <<'PY'
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
summary = runner['SUMMARY']
normal = summary.read_evidence_json(Path(os.environ['NORMAL_WITNESS']), 'go-test-summary.json')
if normal.get('race_ready') is not True or normal.get('status') != 'success':
    raise SystemExit('Linux race unavailable: normal witness did not pass')
base = Path(tempfile.mkdtemp(prefix='go-test-linux-supervision-race-', dir=os.environ['RUNNER_TEMP']))
invocation = {'id': 'linux-supervision-race', 'packages': [summary.LINUX_PACKAGE],
              'roots': list(summary.LINUX_RACE_ROOTS), 'selector': summary.LINUX_RACE_SELECTOR,
              'context': normal['context'], 'normal_invocation': normal['id'],
              'normal_evidence': normal['normal_evidence']}
# 60s is a NEW provisional bound, not a measured runtime or a change to ordinary 10m.
argv = ['go', 'test', '-json', '-race', '-count=1', '-timeout=60s',
        '-run', invocation['selector'], './internal/managedprocess']
runner['save'](base / 'manifest.json', dict(invocation, argv=argv, state='pending'))
invocation.update(runner['capture'](argv, base, invocation['id'], runner['launch']))
runner['save'](base / 'manifest.json', invocation)
result = summary.summarize_postcheck(invocation, base, summary.LINUX_REQUIRED_SUBCASES, expected_argv=argv)
result['context'] = invocation['context']
runner['save'](base / 'go-test-summary.json', result)
print('Linux race witness:', result['status'], result['errors'])
raise SystemExit(0 if result['status'] == 'success' else 1)
PY"""
POSTCHECKS = {
    'Validate Linux supervision normal witness': (
        LINUX_NORMAL_CONDITION, LINUX_NORMAL_POSTCHECK,
        {'NORMAL_EVIDENCE': '${{ steps.shard_run.outputs.evidence }}'}),
    'Check Linux supervision race witness': (
        LINUX_RACE_CONDITION, LINUX_RACE_POSTCHECK,
        {'NORMAL_WITNESS': '${{ steps.linux_normal.outputs.evidence }}'}),
    'Check controlled inventory source identity': (
        "(success() && matrix.shard.id == 'linux-1') || (!cancelled() && matrix.shard.id == 'darwin-1' && steps.shard_run.outcome == 'success')",
        "go test -tags lsp_trace_controlled_describe_fixture ./cmd/lsp-trace -run '^TestCensusFreshIdentityCaptureV3$' -count=1 -timeout=2m", {}),
    'Check Go-only normal-folder caller': (
        "(!cancelled() && matrix.shard.id == 'darwin-1' && steps.source_identity.outcome == 'success')",
        "go test -tags lsp_trace_controlled_describe_fixture ./cmd/lsp-trace -run '^TestCensusFolder(GoHost|HostNeutralBuild|AdmissionRequest|CrossFileInventory)$' -count=1 -timeout=2m", {}),
    'Check durable inventory and legacy Describe across process exit': (
        "(!cancelled() && matrix.shard.id == 'darwin-1' && steps.folder_caller.outcome == 'success')",
        "go test -race ./internal/inventorysuccessor -run '^TestDurableDescribe(ProcessBoundary|CompetingProcesses|KilledClaim)$' -count=1 -timeout=2m\n"
        "go test -race ./internal/inventorysuccessor/sourcecontinuation -run '^TestDurableMutationDeadline$' -count=1 -timeout=1m\n"
        "go test -race ./cmd/lsp-trace -run '^TestCensusDurable(HeldOpenInput|InputComplete|InputDeadlineNotification)$' -count=1 -timeout=1m\n"
        "go test -race -tags lsp_trace_controlled_describe_fixture ./cmd/lsp-trace -run '^TestCensusDurableNormalFolderProcesses$' -count=1 -timeout=3m\n"
        "go test -race ./internal/publication -run '^TestTimedCompletion(KilledWriter|RejectsLateProof)$' -count=1 -timeout=1m",
        {'GOPROXY': 'off', 'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local', 'GOTELEMETRY': 'off'}),
    'Check current inventory owner': (
        INDEPENDENT_POSTCHECK_CONDITION, CURRENT_INVENTORY_POSTCHECK.replace(
            "print('Current inventory postcheck:', result['status'], result['errors'])",
            """# Child output stays in the artifact; only fixed diagnostic categories reach the log.
reason = 'capture identity mismatch or unsuccessful exit' if 'unsuccessful or mismatched capture identity' in result['errors'] else 'see shard timing artifact'
print('Current inventory postcheck:', 'success' if result['status'] == 'success' else 'failure: ' + reason)"""),
        {'GOPROXY': 'off', 'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local', 'GOTELEMETRY': 'off'}),
    'Check historical inventory owner': (
        INDEPENDENT_POSTCHECK_CONDITION, CURRENT_INVENTORY_POSTCHECK
        .replace('ordinary-reviewed-v3', 'historical-inventory-owner')
        .replace('cmd/lsp-trace', 'internal/applicationinventory')
        .replace("['TestOrdinaryReviewedInventoryV3']", "['TestInventoryReferencePublication', 'TestInventorySemanticRefusal']")
        .replace('^TestOrdinaryReviewedInventoryV3$', '^(TestInventoryReferencePublication|TestInventorySemanticRefusal)$')
        .replace('Current inventory postcheck:', 'Historical inventory postcheck:'),
        {'GOPROXY': 'off', 'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local', 'GOTELEMETRY': 'off'}),
    'Check retained ordinary originals across files': (
        RETAINED_NATIVE_CONDITION, RETAINED_NATIVE_POSTCHECK,
        {'RETAINED_SHARD': '${{ matrix.shard.id }}', 'LSP_TRACE_RETAINED_GOPLS': '${{ steps.gopls.outputs.binary }}', 'GOPLS_IDENTITY': '${{ steps.gopls.outputs.identity }}',
         'GOPROXY': 'off', 'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local', 'GOTELEMETRY': 'off'}),
}


EARLY_CHECKS = ('Check current inventory owner', 'Check retained ordinary originals across files (Darwin)')
POSTCHECKS[EARLY_CHECKS[1]] = (INDEPENDENT_POSTCHECK_CONDITION, *POSTCHECKS['Check retained ordinary originals across files'][1:])


def condition_matches(owner, expected='success()'):
    """Only baseline conditions and harmless expression wrappers are supported.

    No condition/true has Actions' implicit success() guard. always()/cancelled()
    do not, so they are NOT interchangeable with true, even if currently truthy.
    YAML booleans are tested by identity, never Python truthiness of strings.
    """
    if 'if' not in owner:
        return expected == 'success()'
    value = owner['if']
    if type(value) is bool:
        return value is True and expected == 'success()'
    if not isinstance(value, str):
        return False
    value = value.strip()
    if value.startswith('${{') and value.endswith('}}'):
        value = value[3:-2].strip()
    return value == expected or (expected == 'success()' and value == 'true')


def unmasked(owner):
    return 'continue-on-error' not in owner or owner['continue-on-error'] is False


def validate_shard_envelope(job, platform, errors):
    """Bounded contract for the existing shared steps, including their containers."""
    name = 'test-' + platform
    allowed_job_keys = {'strategy', 'runs-on', 'env', 'steps', 'if', 'continue-on-error', 'timeout-minutes'}
    if platform == 'darwin':
        allowed_job_keys.add('outputs')
        outputs = {f'darwin{i}': "${{ matrix.shard.id == 'darwin-%d' && steps.timing.outputs.artifact-id || '' }}" % i for i in (2, 3)}
        if job.get('outputs') != outputs:
            fail(errors, 'test-darwin: producer artifact ID mapping mismatch')
    if not condition_matches(job) or not unmasked(job) or set(job) - allowed_job_keys:
        fail(errors, f'{name}: required job execution contract mismatch')
    if job.get('env') != {'PLATFORM': platform}:
        fail(errors, f'{name}: native platform/environment contract mismatch')
    strategy = job.get('strategy', {})
    if (set(strategy) != {'matrix', 'fail-fast'} or strategy.get('fail-fast') is not False
            or set(strategy.get('matrix', {})) != {'shard'}):
        fail(errors, f'{name}: full matrix execution contract mismatch')
    expected_steps = ['actions/checkout@v4', 'actions/setup-go@v5', 'Validate manifest and resolve packages',
                      'Install pinned gopls', *EARLY_CHECKS, 'Run shard once and summarize',
                      *(label for label in POSTCHECKS if label not in EARLY_CHECKS), 'Upload shard timing']
    steps = job.get('steps', [])
    ids = [s['id'] for s in steps if 'id' in s]
    if len(ids) != len(set(ids)):
        fail(errors, f'{name}: step IDs must be unique')
    # The first two roles are action identities, never human-facing display names.
    if [s.get('uses') if i < 2 else s.get('name', s.get('uses'))
            for i, s in enumerate(steps)] != expected_steps:
        fail(errors, f'{name}: required steps must occur exactly once in baseline order')
    for index, step in enumerate(steps):
        label = expected_steps[index] if index < 2 else step.get('name', step.get('uses', '<unnamed>'))
        allowed_keys = {'name', 'id', 'uses', 'with', 'run', 'if', 'env', 'shell', 'working-directory', 'continue-on-error'}
        if label in PREREQUISITE_IDS and step.get('id') != PREREQUISITE_IDS[label]:
            fail(errors, f'{name}: {label} prerequisite ID mismatch')
        environment = POSTCHECKS.get(label, (None, None, {}))[2]
        common_ok = (unmasked(step) and not (set(step) - allowed_keys)
                     and step.get('env', {}) == environment
                     and step.get('working-directory', '.') == '.'
                     and step.get('shell', 'bash') == 'bash')
        if label not in {*POSTCHECKS, 'Install pinned gopls', 'Upload shard timing'}:
            expected = SHARD_CONDITION if label == 'Run shard once and summarize' else 'success()'
            common_ok = common_ok and condition_matches(step, expected)
        if label == 'Validate manifest and resolve packages':
            manifest_script = ('python3 scripts/check-ci-shards.py\n'
                               'packages=$(python3 scripts/check-ci-shards.py --platform "$PLATFORM" --shard "${{ matrix.shard.id }}" | tail -1)\n'
                               'test -n "$packages"\n'
                               'echo "packages=$packages" >> "$GITHUB_OUTPUT"')
            common_ok = common_ok and step.get('run', '').strip() == manifest_script and 'uses' not in step
        if label == 'Run shard once and summarize':
            common_ok = common_ok and step.get('shell') == 'bash' and 'uses' not in step
        if label == 'Upload shard timing':
            common_ok = (common_ok and step.get('id') == 'timing' and step.get('uses') == 'actions/upload-artifact@v4'
                         and 'run' not in step and set(step.get('with', {})) == {'name', 'path'})
        if not common_ok:
            fail(errors, f'{name}: {label} execution contract mismatch')
        if label == 'actions/checkout@v4' and (step.get('uses') != 'actions/checkout@v4'
                                               or step.get('with', {}) or 'run' in step):
            fail(errors, f'{name}: checkout must use the default exact workflow revision')
        if label == 'actions/setup-go@v5' and (step.get('uses') != 'actions/setup-go@v5'
                                               or step.get('with') != {'go-version-file': 'go.mod'} or 'run' in step):
            fail(errors, f'{name}: setup-go contract mismatch')
        if label in POSTCHECKS:
            condition, command, _ = POSTCHECKS[label]
            if (not condition_matches(step, condition) or step.get('run', '').strip() != command
                    or 'uses' in step):
                fail(errors, f'{name}: {label} postcheck contract mismatch')


def validate(data):
    errors = []
    jobs = data.get("jobs")
    if not isinstance(jobs, dict):
        return ["workflow jobs must be a mapping"]
    if data.get('env') or data.get('defaults'):
        fail(errors, 'workflow: unsupported inherited environment/defaults')
    for platform, runner, count in (("linux", "ubuntu-latest", 5), ("darwin", "macos-latest", 4)):
        name = f"test-{platform}"
        job = jobs.get(name, {})
        validate_shard_envelope(job, platform, errors)
        matrix = job.get("strategy", {}).get("matrix", {}).get("shard", [])
        expected_ids = [f"{platform}-{i}" for i in range(1, count + 1)]
        if any(set(entry) != {'id', 'needs_gopls'} or type(entry.get('needs_gopls')) is not bool for entry in matrix):
            fail(errors, f'{name}: unsupported matrix entry schema')
        if job.get("runs-on") != runner:
            fail(errors, f"{name}: wrong runner")
        if [entry.get("id") for entry in matrix] != expected_ids:
            fail(errors, f"{name}: shard matrix mismatch")
        marked = [entry for entry in matrix if entry.get("needs_gopls") is True]
        if platform == "linux" and [entry.get("id") for entry in marked] != ["linux-4"]:
            fail(errors, "test-linux: only linux-4 may own gopls")
        if platform == "darwin" and [entry.get("id") for entry in marked] != ["darwin-1"]:
            fail(errors, "test-darwin: only darwin-1 may own gopls")
        run_step = step_by_name(job, "Run shard once and summarize") or {}
        pipeline_ok, script_ok, telemetry_ok = validate_shard_script(run_step.get("run", ""))
        if not pipeline_ok:
            fail(errors, f"{name}: test invocation must be exactly one checked exhaustive plan")
        elif not telemetry_ok:
            fail(errors, f"{name}: test telemetry must use unique absolute paths under RUNNER_TEMP")
        elif not script_ok:
            fail(errors, f"{name}: checked runner arguments and unmasked exit status required")
        upload = step_by_name(job, "Upload shard timing") or {}
        if upload.get("if") != "always()":
            fail(errors, f"{name}: upload step must use if: always()")
        if upload.get("with", {}).get("path") != "${{ runner.temp }}/go-test-*/**\n":
            fail(errors, f"{name}: uploaded telemetry must use absolute runner.temp paths")
        if upload.get('with', {}).get('name') != 'go-test-${{ matrix.shard.id }}':
            fail(errors, f'{name}: existing shard artifact names must be preserved')
        if 'timeout-minutes' in job:
            fail(errors, f'{name}: job timeout policy must remain unchanged')
        install = step_by_name(job, "Install pinned gopls") or {}
        if install.get("if") != "matrix.shard.needs_gopls" or install.get("run", "").strip() != PINNED_GOPLS_INSTALL:
            fail(errors, f"{name}: gopls step mismatch")
    elixir = jobs.get("elixir-companion", {})
    if elixir.get("runs-on") != "ubuntu-22.04":
        fail(errors, "elixir-companion: pinned OTP 25.3.2.7 requires ubuntu-22.04")
    quality = jobs.get("quality", {})
    syntax = step_by_name(quality, "Check Python syntax") or {}
    expected_syntax = "python3 -m py_compile " + " ".join(PARENT_PYTHON_FILES + NEW_PYTHON_FILES)
    if syntax.get("run") != expected_syntax:
        fail(errors, "quality: Python syntax command mismatch")
    aggregate = jobs.get("repository-qualified", {})
    if aggregate.get("if") != "always()":
        fail(errors, "repository-qualified: must use if: always()")
    if set(aggregate.get("needs", [])) != REQUIRED_NEEDS:
        fail(errors, "repository-qualified: needs mismatch")
    ids = {f'D{i}': '${{ needs.test-darwin.outputs.darwin%d }}' % i for i in (2, 3)}
    required_prefix = [{'uses': 'actions/checkout@v4'},
                       {'name': 'Require distinct Darwin producer artifact IDs', 'env': ids,
                        'run': '[[ "$D2" =~ ^[1-9][0-9]*$ && "$D3" =~ ^[1-9][0-9]*$ && "$D2" != "$D3" ]]'}]
    required_prefix += [{'uses': 'actions/download-artifact@v4', 'with': {
        'artifact-ids': ids[f'D{i}'], 'path': '${{ runner.temp }}/darwin-join/darwin-%d' % i,
        'merge-multiple': True}} for i in (2, 3)]
    required_prefix.append({'name':'Join Darwin execution evidence', 'id':'darwin_join', 'run':'python3 scripts/darwin_execution.py "$RUNNER_TEMP/darwin-join"'})
    aggregate_steps = aggregate.get('steps', [])
    final = aggregate_steps[-1] if aggregate_steps else {}
    expected_env = {'RESULTS': '${{ toJSON(needs) }}', 'JOINED': '${{ steps.darwin_join.outcome }}'}
    if (aggregate_steps[:-1] != required_prefix or final.get('if') != 'always()'
            or not unmasked(aggregate) or not unmasked(final) or final.get('env') != expected_env
            or "if os.environ['JOINED'] != 'success':" not in final.get('run', '')):
        fail(errors, 'repository-qualified: unmasked same-run Darwin evidence join required')
    aggregate_run = "\n".join(str(step.get("run", "")) for step in aggregate.get("steps", []))
    if 'value["result"] != "success"' not in aggregate_run:
        fail(errors, "repository-qualified: must require every needs result == success")
    for name in ("unix-vet-build", "windows"):
        runs = [step.get("run") for step in jobs.get(name, {}).get("steps", [])]
        if "go vet ./..." not in runs or "go build ./..." not in runs:
            fail(errors, f"{name}: vet/build coverage missing")
    triggers = data.get("on", data.get("true", {}))
    if not isinstance(triggers, dict) or "pull_request" not in triggers:
        fail(errors, "workflow: pull_request qualification missing")
    return errors


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--workflow", default=str(ROOT / ".github/workflows/ci.yml"))
    args = parser.parse_args()
    try:
        errors = validate(load_workflow(args.workflow))
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        errors = [str(exc)]
    for error in errors:
        print("FAIL " + error)
    if not errors:
        print("PASS CI workflow topology")
    return bool(errors)


if __name__ == "__main__":
    sys.exit(main())
