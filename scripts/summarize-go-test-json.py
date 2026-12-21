#!/usr/bin/env python3
"""Summarize one captured `go test -json` stream without rerunning tests."""
import argparse
import datetime as dt
import json
import hashlib
import io
import re
import os
import runpy
import stat
from contextlib import contextmanager
from pathlib import Path


def parse_time(value):
    if not value:
        return None
    return dt.datetime.fromisoformat(value.replace("Z", "+00:00"))


def evidence_path(base, name):
    """Admit a manifest-relative regular-file path, never an outside operand.

    The caller's artifact root is trusted/canonicalized; symlinks anywhere BELOW
    it are unsupported, including in pending invocations. No file is opened here.
    """
    if not isinstance(name, str) or not name or '\x00' in name:
        raise ValueError('unsafe invocation stream path')
    path = Path(name)
    if path.is_absolute() or '..' in path.parts or not path.parts:
        raise ValueError('unsafe invocation stream path')
    root = Path(base).resolve()
    cursor = root
    for part in path.parts:
        cursor = cursor / part
        if cursor.is_symlink():
            raise ValueError('symlink invocation stream path')
    return root, path.parts


@contextmanager
def open_evidence(base, name, binary=False):
    """No-follow descriptor walk also closes the preflight/open symlink race.

    Supported on the existing Linux/Darwin artifact readers. No fallback to an
    unsafe path open on a platform without dir_fd/O_NOFOLLOW support.
    """
    root, parts = evidence_path(base, name)
    directory = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    fd = None
    try:
        for part in parts[:-1]:
            child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=directory)
            os.close(directory)
            directory = child
        fd = os.open(parts[-1], os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
        if not stat.S_ISREG(os.fstat(fd).st_mode):
            raise ValueError('invocation stream is not a regular file')
        stream = os.fdopen(fd, 'rb' if binary else 'r', **({} if binary else {'encoding': 'utf-8'}))
        fd = None
        with stream:
            yield stream
    finally:
        if fd is not None:
            os.close(fd)
        os.close(directory)


def reconcile_invocation(invocation, base, required_tests=(), required_package=None, allow_test_failure_exit=False, capture_text=None):
    """Reconcile actual Go 1.26 root/child events, without parsing child output as JSON."""
    errors = []
    packages = invocation['packages']
    expected = set(invocation['roots']) if invocation['selector'] is not None else None
    started, terminal, runs, ends, outputs = {}, {}, {}, {}, {}
    failures = set()
    try:
        if invocation.get('capture_stability') == 'quarantined-mutable':
            raise ValueError('capture quarantined; external cleanup unobserved')
        with (io.StringIO(capture_text) if capture_text is not None else open_evidence(base, invocation['stdout'])) as stream:
            for line in stream:
                event = json.loads(line)
                if not isinstance(event, dict):
                    raise ValueError('non-object event')
                package, action, test = event.get('Package'), event.get('Action'), event.get('Test')
                # Go 1.26 may emit build diagnostics as build-output/build-fail.
                if action in {'build-output', 'build-fail'}:
                    if action == 'build-fail':
                        failures.update(packages)
                    continue
                if package not in packages:
                    errors.append('unexpected package: ' + str(package)); continue
                if package in terminal:
                    errors.append('event after package terminal: ' + package)
                if action == 'start' and not test:
                    started[package] = started.get(package, 0) + 1
                    continue
                if started.get(package) != 1:
                    errors.append('event without unique package start: ' + package)
                if required_tests and package == (required_package or packages[0]) and not test and re.search(r'\(cached\)', event.get('Output', '')):
                    errors.append('cached required-test evidence')
                if test:
                    if not isinstance(test, str):
                        raise ValueError('invalid test name')
                    root = test.split('/')[0]
                    if expected is not None and root not in expected:
                        errors.append('unexpected root: ' + root)
                    key = (package, test)
                    if action == 'run':
                        runs[key] = runs.get(key, 0) + 1
                        if runs[key] != 1 or key in ends:
                            errors.append('duplicate test run: ' + test)
                    elif action in {'pass', 'fail', 'skip'}:
                        if key in ends or runs.get(key) != 1:
                            errors.append('duplicate or unstarted test terminal: ' + test)
                        ends[key] = action
                        if action == 'fail':
                            failures.add(package)
                    elif action == 'output':
                        # Bounded skip explanation, not a second event parser.
                        outputs[key] = (outputs.get(key, '') + event.get('Output', ''))[-2048:]
                    elif action not in {'pause', 'cont', 'attr', 'artifacts'}:
                        errors.append('unknown test event: ' + str(action))
                elif action in {'pass', 'fail', 'skip'}:
                    if package in terminal:
                        errors.append('duplicate package terminal: ' + package)
                    terminal[package] = action
                    if action == 'fail':
                        failures.add(package)
                elif action != 'output':
                    errors.append('unknown package event: ' + str(action))
        explained_test_failure = (allow_test_failure_exit and invocation.get('exit_code') == 1
                                  and any(action == 'fail' for action in terminal.values()))
        if invocation.get('state') != 'finished' or (invocation.get('exit_code') != 0 and not explained_test_failure):
            errors.append('invocation failed or unfinished')
            failures.update(packages)
        if set(terminal) != set(packages) or any(started.get(p) != 1 for p in packages):
            errors.append('missing package start/terminal')
        for key in runs.keys() | ends.keys():
            if runs.get(key) != 1 or key not in ends:
                errors.append('unfinished test: ' + key[1])
        target = required_package or packages[0]
        for test in required_tests:
            if target not in packages or runs.get((target, test)) != 1 or ends.get((target, test)) != 'pass':
                errors.append('required test did not run and pass exactly once: ' + test)
        required_roots = {test.split('/')[0] for test in required_tests}
        if any(p == target and action == 'skip' and test.split('/')[0] in required_roots for (p, test), action in ends.items()):
            errors.append('required test tree emitted skip')
        if expected is not None:
            actual = {test for (_, test) in runs if '/' not in test}
            if actual != expected:
                errors.append('missing or extra roots: ' + repr(sorted(actual ^ expected)))
    except (OSError, ValueError, TypeError) as exc:
        errors.append('capture unreadable: ' + str(exc))
    if errors:
        failures.update(packages)
    return {'id': invocation['id'], 'errors': errors,
            'packages': [{'package': p, 'status': 'fail' if p in failures else terminal.get(p, 'unfinished')} for p in packages],
            'root_count': sum('/' not in test for _, test in runs),
            'skips': [{'package': p, 'test': t, 'explanation': outputs.get((p, t), '') or 'Go emitted an explicit skip terminal after run'}
                      for (p, t), action in sorted(ends.items()) if action == 'skip']}


def summarize_required_subset(invocation, base, required_tests, package=None):
    """Observe ALL events; subset success never clears other packages' failures."""
    packages = invocation.get('packages', [])
    package = package or (packages[0] if len(packages) == 1 else None)
    if package not in packages or not required_tests or invocation.get('selector') is not None:
        return {'status': 'failure', 'errors': ['ordinary package and explicit required tests required']}
    result = reconcile_invocation(invocation, base, required_tests, package, allow_test_failure_exit=True)
    result['required_package'] = package
    result['status'] = ('success' if not result['errors']
                        and any(p['package'] == package and p['status'] == 'pass' for p in result['packages']) else 'failure')
    return result


# CI instrumentation only, never product/native grant accounting. Only the one
# named installed executable is hashed; inputs have explicit finite CI bounds.
def _gopls_digest(path):
    if not isinstance(path, str) or len(path) > 4096 or not Path(path).is_absolute() or str(Path(path).resolve(strict=True)) != path:
        raise ValueError('gopls path must be the canonical absolute installed file')
    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    with os.fdopen(fd, 'rb') as stream:
        before = os.fstat(stream.fileno())
        if not stat.S_ISREG(before.st_mode) or not 0 < before.st_size <= 512 * 1024 * 1024:
            raise ValueError('gopls executable size/type refused')
        digest = hashlib.sha256()
        left = before.st_size
        while left:
            block = stream.read(min(left, 65536))
            if not block:
                raise ValueError('gopls executable shortened')
            digest.update(block)
            left -= len(block)
        if stream.read(1):
            raise ValueError('gopls executable grew')
        after = os.fstat(stream.fileno())
        current = os.stat(path, follow_symlinks=False)
        identity = lambda s: (s.st_dev, s.st_ino, s.st_size, s.st_mtime_ns, s.st_ctime_ns)
        if identity(before) != identity(after) or identity(after) != identity(current):
            raise ValueError('gopls executable changed while observed')
        return digest.hexdigest()


def _gopls_build_identity(text, path):
    lines = text.splitlines()
    modules = [line.split() for line in lines if line.split()[:1] == ['mod']]
    # Exact renewed CI compiler identity, not a moving environment-derived version.
    # This admits build metadata only; executable/receipt/native gates stay separate.
    if (not lines or lines[0] != path + ': go1.27.4' or len(modules) != 1
            or modules[0][:3] != ['mod', 'golang.org/x/tools/gopls', 'v0.23.0']
            or [line.split() for line in lines if line.split()[:1] == ['path']] != [['path', 'golang.org/x/tools/gopls']]
            or any(line.strip().startswith('=>') for line in lines)):
        raise ValueError('gopls checked module/version/toolchain identity mismatch')


def retain_gopls_identity(binary, base, capture, launch):
    path = str(Path(binary).resolve(strict=True))
    before = _gopls_digest(path)
    argv = ['go', 'version', '-m', path]
    command = capture(argv, base, 'gopls-build', launch)
    text = checked_capture(base, command, argv, max_bytes=65536)
    _gopls_build_identity(text, path)
    if _gopls_digest(path) != before:
        raise ValueError('gopls changed during build identification')
    receipt = {'schema': 'gopls-ci-identity.v1', 'path': path, 'sha256': before,
               'version': 'v0.23.0', 'build_capture': command}
    Path(base, 'gopls-identity.json').write_text(json.dumps(receipt, sort_keys=True) + '\n')
    return receipt


def verify_gopls_identity(base, expected_path):
    with open_evidence(base, 'gopls-identity.json') as stream:
        raw = stream.read(32769)
    if len(raw) > 32768:
        raise ValueError('gopls identity receipt over bound')
    receipt = json.loads(raw)
    if (receipt.get('schema') != 'gopls-ci-identity.v1' or receipt.get('path') != expected_path
            or receipt.get('version') != 'v0.23.0' or _gopls_digest(expected_path) != receipt.get('sha256')):
        raise ValueError('gopls executable receipt mismatch')
    command = read_evidence_json(base, 'gopls-build/command.json')
    if command != receipt.get('build_capture'):
        raise ValueError('gopls build receipt mismatch')
    text = checked_capture(base, command, ['go', 'version', '-m', expected_path], max_bytes=65536)
    _gopls_build_identity(text, expected_path)
    return receipt


def summarize_postcheck(invocation, base, required_tests=(), *, expected_argv=None):
    """Required-root postcheck policy; ordinary shard helper skips stay supported.

    Expectations come from the caller's predeclared invocation, never observed RUNs.
    Reuse the root/terminal and command-status reconciliation without rerunning Go.
    """
    if (len(invocation.get('packages', [])) != 1 or not invocation.get('roots')
            or not invocation.get('selector')):
        return {'status': 'failure', 'errors': ['explicit package, roots and selector required']}
    try:
        if not isinstance(expected_argv, list) or not expected_argv:
            raise ValueError('independent expected argv required')
        if invocation.get('capture_stability') == 'quarantined-mutable':
            raise ValueError('capture quarantined; external cleanup unobserved')
        command = read_evidence_json(base, str(Path(invocation['stdout']).parent / 'command.json'))
        for key in ('argv', 'state', 'exit_code', 'capture_stability', 'stdout', 'stderr', 'stdout_sha256', 'stderr_sha256'):
            if key not in invocation or command.get(key) != invocation[key]:
                raise ValueError('command receipt identity mismatch: ' + key)
        capture_text = checked_capture(base, invocation, expected_argv)
    except (KeyError, OSError, ValueError, TypeError) as exc:
        return {'id': invocation.get('id'), 'status': 'failure', 'errors': [str(exc)]}
    result = reconcile_invocation(invocation, base, tuple(invocation['roots']) + tuple(required_tests), capture_text=capture_text)
    if result['skips']:
        result['errors'].append('required postcheck emitted skipped tests')
    result['status'] = ('success' if not result['errors']
                        and all(p['status'] == 'pass' for p in result['packages']) else 'failure')
    return result


def summarize_manifest(manifest, plan, base):
    """v2 layout: never collapse repeated package terminals across invocations."""
    errors = list(manifest.get('errors', []))
    planned = plan.get('invocations', [])
    actual = manifest.get('invocations', [])
    if [i['id'] for i in actual] != [i['id'] for i in planned]:
        errors.append('manifest does not account for every planned invocation')
    expected_by_id = {i['id']: i for i in planned}
    if len(expected_by_id) != len(planned):
        errors.append('duplicate planned invocation ID')
    # Admit ALL stream paths before any reconciliation or hashing, including
    # pending/cancelled entries. One bad operand refuses the entire read batch.
    paths_ok = True
    for item in actual:
        for stream in ('stdout', 'stderr'):
            try:
                evidence_path(base, item[stream])
            except (KeyError, OSError, ValueError, TypeError) as exc:
                errors.append(str(exc))
                paths_ok = False
    quarantined = (manifest.get('cleanup_status') == 'externally-unresolved'
                   or manifest.get('evidence_qualification') == 'quarantined-mutable'
                   or any(i.get('capture_stability') == 'quarantined-mutable' for i in actual))
    if quarantined:
        # Never read/hash possibly live inherited stream descriptors. Uploads may
        # retain diagnostic bytes, but neither a stable capture nor a join is proven.
        errors.append('evidence quarantined; external job teardown/cleanup unobserved')
        packages = sorted({p for i in planned for p in i['packages']} | set(manifest.get('blocked_packages', [])))
        return {'version': 2, 'layout': 'per-invocation-json-v1', 'status': 'failure', 'partial': True,
                'evidence_qualification': 'quarantined-mutable', 'cleanup_status': 'externally-unresolved',
                'errors': errors, 'invocation_count': len(planned),
                'finished_invocation_count': sum(i.get('state') == 'finished' for i in actual),
                'logical_package_count': len(packages), 'packages': [{'package': p, 'status': 'fail'} for p in packages],
                'invocations': [{'id': i['id'], 'state': i.get('state'), 'reconciled': False} for i in actual]}
    results = []
    for item in actual:
        definition = {k: item.get(k) for k in ('id', 'packages', 'roots', 'selector')}
        if definition != expected_by_id.get(item['id']):
            errors.append('invocation definition differs from checked plan: ' + item['id'])
        if paths_ok:
            results.append(reconcile_invocation(item, base))
    blocked = manifest.get('blocked_packages', [])
    if blocked or blocked != plan.get('blocked_packages', []):
        errors.append('blocked inventory packages: ' + repr(blocked))
    logical = {p: 'unfinished' for i in planned for p in i['packages']}
    logical.update({p: 'fail' for p in blocked})
    actual_ids = {i['id'] for i in actual}
    missing_packages = {p for i in planned if i['id'] not in actual_ids for p in i['packages']}
    if not paths_ok:
        missing_packages.update(logical)
    for item in actual:
        if paths_ok and item.get('state') == 'finished':
            for stream in ('stdout', 'stderr'):
                try:
                    digest = hashlib.sha256()
                    with open_evidence(base, item[stream], binary=True) as raw:
                        for chunk in iter(lambda: raw.read(1024 * 1024), b''):
                            digest.update(chunk)
                    if item.get(stream + '_sha256') != digest.hexdigest():
                        raise ValueError('invocation stream identity mismatch')
                except (KeyError, OSError, ValueError) as exc:
                    errors.append(str(exc))
                    missing_packages.update(item['packages'])
    for result in results:
        errors.extend(result['errors'])
        for package in result['packages']:
            name, status = package['package'], package['status']
            previous = logical.get(name)
            logical[name] = 'fail' if previous == 'fail' or status not in {'pass', 'skip'} else ('pass' if 'pass' in {previous, status} else 'skip')
    for package in missing_packages:
        logical[package] = 'fail'
    if manifest.get('state') != 'finished':
        errors.append('shard execution unfinished')
    context = manifest.get('context', {})
    return {'version': 2, 'layout': 'per-invocation-json-v1', 'status': 'failure' if errors or 'fail' in logical.values() else 'success',
            'os': context.get('platform'), 'commit': context.get('revision'), 'shard': plan.get('shard'),
            'evidence_qualification': manifest.get('evidence_qualification', 'parent-exit-observation'),
            'cleanup_status': manifest.get('cleanup_status', 'not_observed'),
            'partial': bool(errors), 'errors': errors, 'invocation_count': len(planned),
            'finished_invocation_count': sum(i.get('state') == 'finished' for i in actual),
            'logical_package_count': len(logical), 'packages': [{'package': p, 'status': logical[p]} for p in sorted(logical)],
            'invocations': results}


# Explicit accepted-series inventory, not inferred from RUNs or a substring selector.
# TestOwnedLinuxFixture's ordinary parent returns PASS; it is not a native claim.
LINUX_PACKAGE = 'lsp-trace/internal/managedprocess'
LINUX_REQUIRED_ROOTS = (
    'TestOwnedLinuxFixture',
    'TestOwnedLinuxNativeExitFence',
    'TestOwnedLinuxNativeCancelEscalation',
    'TestOwnedLinuxNativeLeaderExitInheritedPipes',
    'TestOwnedLinuxNativeBlockedWriterHistory',
    'TestOwnedLinuxNativeWriteFailure',
    'TestOwnedLinuxPrestartRefusal',
    'TestLinuxExportV1OwnerDenialAndCleanup',
    'TestLinuxExportV1OwnerPendingCharges',
    'TestLinuxExportV1OwnerNoBudget',
    'TestLinuxExportV1OwnerCachedAndGranted',
    'TestOwnedLinuxSnapshotCompletionCoherent',
    'TestOwnedLinuxFinalSignalReturnFence',
    'TestOwnedLinuxFenceState',
    'TestOwnedLinuxObserverWaitFence',
    'TestOwnedLinuxObserverErrorPolicy',
    'TestOwnedLinuxNativeBindingFailureOwnsCleanup',
    'TestOwnedLinuxLostCustodyFence',
    'TestOwnedLinuxSignalSerialization',
    'TestLinuxHistoryPureExports',
    'TestLinuxHistoryPurePending',
    'TestLinuxHistoryPurePendingUnlocked',
    'TestLinuxHistoryPureConcurrentExports',
    'TestLinuxHistoryPureCompletion',
    'TestLinuxHistoryPureClose',
    'TestLinuxHistoryPurePhasesAndResources',
    'TestOwnedLinuxReservedObservationLateV1',
    'TestOwnedLinuxReconciliationRetainsUncertainty',
    'TestOwnedLinuxReconciliationPhases',
    'TestNativeLinuxCensusIdentityAndRecord',
    'TestNativeLinuxCensusDirentABI',
    'TestNativeLinuxCensusRefusalsAndBadFD',
    'TestNativeLinuxCensusNoFollow',
    'TestNativeLinuxCensusEngineRecord',
)
LINUX_REQUIRED_SUBCASES = (
    'TestOwnedLinuxNativeExitFence/exit0',
    'TestOwnedLinuxNativeExitFence/exit7',
    'TestOwnedLinuxSnapshotCompletionCoherent/stdout-error',
    'TestOwnedLinuxSnapshotCompletionCoherent/stderr-error',
    'TestOwnedLinuxSnapshotCompletionCoherent/stderr-truncation',
    'TestOwnedLinuxSnapshotCompletionCoherent/stdout-success',
    'TestOwnedLinuxReservedObservationLateV1/cancel',
    'TestOwnedLinuxReservedObservationLateV1/expired',
)
LINUX_RACE_ROOTS = (
    'TestOwnedLinuxNativeExitFence',
    'TestOwnedLinuxNativeCancelEscalation',
    'TestOwnedLinuxNativeLeaderExitInheritedPipes',
    'TestOwnedLinuxNativeBlockedWriterHistory',
    'TestOwnedLinuxNativeWriteFailure',
    'TestOwnedLinuxNativeBindingFailureOwnsCleanup',
    'TestOwnedLinuxSnapshotCompletionCoherent',
    'TestOwnedLinuxFinalSignalReturnFence',
    'TestOwnedLinuxReservedObservationLateV1',
    'TestOwnedLinuxReconciliationRetainsUncertainty',
    'TestOwnedLinuxReconciliationPhases',
    'TestNativeLinuxCensusIdentityAndRecord',
    'TestNativeLinuxCensusDirentABI',
    'TestNativeLinuxCensusRefusalsAndBadFD',
    'TestNativeLinuxCensusNoFollow',
    'TestNativeLinuxCensusEngineRecord',
)
LINUX_RACE_SELECTOR = ('^(TestOwnedLinux(Native(ExitFence|CancelEscalation|LeaderExitInheritedPipes|'
                       'BlockedWriterHistory|WriteFailure|BindingFailureOwnsCleanup)|SnapshotCompletionCoherent|'
                       'FinalSignalReturnFence|ReservedObservationLateV1|Reconciliation(RetainsUncertainty|Phases))|'
                       'TestNativeLinuxCensus(IdentityAndRecord|DirentABI|RefusalsAndBadFD|NoFollow|EngineRecord))$')


def read_evidence_json(base, name):
    with open_evidence(base, name) as stream:
        return json.load(stream)


def checked_capture(base, receipt, argv, allowed_exit_codes=(0,), max_bytes=None):
    """Verify existing capture metadata, including context commands; no execution."""
    if (receipt.get('argv') != argv or receipt.get('state') != 'finished'
            or type(receipt.get('exit_code')) is not int or receipt['exit_code'] not in allowed_exit_codes
            or receipt.get('capture_stability') != 'parent-exit-observation'):
        raise ValueError('unsuccessful or mismatched capture identity')
    data = {}
    for name in ('stdout', 'stderr'):
        with open_evidence(base, receipt[name], binary=True) as stream:
            data[name] = stream.read() if max_bytes is None else stream.read(max_bytes + 1)
            if max_bytes is not None and len(data[name]) > max_bytes:
                raise ValueError('capture exceeds declared identity bound')
        if hashlib.sha256(data[name]).hexdigest() != receipt.get(name + '_sha256'):
            raise ValueError('capture stream identity mismatch')
    return data['stdout'].decode('utf-8')


def summarize_linux_normal(base, revision, toolchain):
    """Find the ordinary package in its checked plan, never guess a raw filename.

    Whole-package success is deliberately stricter than required-root success.
    Unrelated ordinary FAIL is allowed; ANY quarantine blocks further native work.
    This does not renew historical qualification or certify descendant cleanup.
    """
    result = {'status': 'failure', 'race_ready': False, 'errors': []}
    try:
        manifest = read_evidence_json(base, 'manifest.json')
        plan = read_evidence_json(base, 'plan.json')
        if (manifest.get('state') != 'finished' or manifest.get('errors')
                or manifest.get('cleanup_status') == 'externally-unresolved'
                or manifest.get('evidence_qualification') != 'parent-exit-observation'
                or any(i.get('state') != 'finished' or i.get('capture_stability') != 'parent-exit-observation'
                       for i in manifest['invocations'])):
            raise ValueError('normal shard incomplete or quarantined; race blocked')
        context = read_evidence_json(base, 'context.json')
        env = context.get('go_env', {})
        checker = runpy.run_path(str(Path(__file__).with_name('check-ci-shards.py')))
        ownership = json.loads(Path(__file__).with_name('ci-shards.json').read_text())
        package_check = read_evidence_json(base, 'package-checker.json')
        if package_check.get('errors') != []:
            raise ValueError('normal package accounting missing or failed')
        owner = checker['canonical_owner'](ownership, package_check['packages'], 'linux', LINUX_PACKAGE)
        if (plan.get('shard') != owner or plan.get('context') != context or manifest.get('context') != context
                or context.get('revision') != revision or not re.fullmatch('[0-9a-f]{40}', revision)
                or context.get('platform') != 'linux' or context.get('goarch') != 'amd64'
                or context.get('toolchain') != toolchain or context.get('goflags') != ''
                or context.get('cgo_enabled') != '1'
                or any(env.get(k) != v for k, v in {'GOOS': 'linux', 'GOARCH': 'amd64', 'GOVERSION': toolchain,
                                                  'GOFLAGS': '', 'CGO_ENABLED': '1'}.items())):
            raise ValueError('normal revision/toolchain/architecture context mismatch')
        revision_receipt = read_evidence_json(base, 'context/revision/command.json')
        if checked_capture(base, revision_receipt, ['git', 'rev-parse', 'HEAD']).strip() != revision:
            raise ValueError('normal revision receipt mismatch')
        env_argv = ['go', 'env', '-json', 'GOOS', 'GOARCH', 'GOVERSION', 'GOFLAGS', 'CGO_ENABLED', 'GOTOOLCHAIN',
                    'GOEXPERIMENT', 'GOAMD64', 'GOARM64', 'CGO_CFLAGS', 'CGO_CPPFLAGS', 'CGO_CXXFLAGS',
                    'CGO_FFLAGS', 'CGO_LDFLAGS', 'CC', 'CXX']
        env_receipt = read_evidence_json(base, 'context/toolchain/command.json')
        if json.loads(checked_capture(base, env_receipt, env_argv)) != env:
            raise ValueError('normal toolchain receipt mismatch')
        for name in ('checker.json', 'checker-final.json'):
            checked = read_evidence_json(base, name)
            if checked.get('state') != 'checked' or checked.get('errors') != []:
                raise ValueError('normal plan validation missing or failed')
        definitions = [i for i in plan['invocations'] if LINUX_PACKAGE in i['packages']]
        actual = [i for i in manifest['invocations'] if LINUX_PACKAGE in i['packages']]
        if len(definitions) != 1 or len(actual) != 1:
            raise ValueError('normal package must have exactly one planned/captured invocation')
        definition, invocation = definitions[0], actual[0]
        if (definition['packages'].count(LINUX_PACKAGE) != 1 or definition['selector'] is not None or definition['roots'] != []
                or {k: invocation.get(k) for k in ('id', 'packages', 'roots', 'selector')} != definition):
            raise ValueError('normal package invocation differs from plan')
        command = read_evidence_json(base, str(Path(invocation['stdout']).parent / 'command.json'))
        if any(invocation.get(k) != v for k, v in command.items()):
            raise ValueError('normal command receipt differs from manifest')
        checked_capture(base, command, ['go', 'test', '-json', '-timeout=10m'] + definition['packages'], (0, 1))
        result = summarize_required_subset(invocation, base, LINUX_REQUIRED_ROOTS + LINUX_REQUIRED_SUBCASES, LINUX_PACKAGE)
        result.update(context=context, required_roots=list(LINUX_REQUIRED_ROOTS),
                      required_subcases=list(LINUX_REQUIRED_SUBCASES), race_ready=result['status'] == 'success')
    except (OSError, ValueError, KeyError, TypeError) as exc:
        result['errors'].append(str(exc))
    return result


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--input")
    parser.add_argument("--manifest", help="v2 per-invocation evidence manifest")
    parser.add_argument("--plan")
    parser.add_argument("--output", required=True)
    parser.add_argument("--os")
    parser.add_argument("--commit")
    parser.add_argument("--job")
    parser.add_argument("--shard")
    parser.add_argument("--exit-code", type=int)
    args = parser.parse_args()
    if args.manifest:
        base = Path(args.manifest).parent
        manifest = json.loads(Path(args.manifest).read_text())
        plan = json.loads(Path(args.plan or base / 'plan.json').read_text())
        summary = summarize_manifest(manifest, plan, base)
        Path(args.output).write_text(json.dumps(summary, indent=2, sort_keys=True) + '\n')
        return 0 if summary['status'] == 'success' else 1
    if not args.input or args.exit_code is None:
        parser.error('legacy mode requires --input and --exit-code')
    events = []
    malformed_lines = 0
    for line in Path(args.input).read_text(errors="replace").splitlines():
        if not line.strip():
            continue
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            malformed_lines += 1
            continue
        if isinstance(event, dict):
            events.append(event)
        else:
            malformed_lines += 1
    cached = set()
    timeout_diagnostics = set()
    timeout_pattern = re.compile(r"^panic: test timed out after\s+\S+", re.IGNORECASE)
    for event in events:
        package = event.get("Package")
        output = event.get("Output", "")
        if package and "(cached)" in output:
            cached.add(package)
        if package and any(timeout_pattern.match(line.strip()) for line in output.splitlines()):
            timeout_diagnostics.add(package)
    terminal_events = {}
    duplicate_terminals = set()
    for event in events:
        package = event.get("Package")
        action = event.get("Action")
        if package and action in {"pass", "fail", "skip"} and "Test" not in event:
            if package in terminal_events:
                duplicate_terminals.add(package)
                # Legacy mode cannot identify invocation boundaries. Refuse a
                # concatenated stream, and never erase an earlier failure.
                if terminal_events[package]['Action'] == 'fail' or action != 'fail':
                    continue
            terminal_events[package] = event
    timed_out = {
        package
        for package in timeout_diagnostics
        if args.exit_code != 0 and terminal_events.get(package, {}).get("Action") == "fail"
    }
    terminal = {}
    for package, event in terminal_events.items():
        action = event["Action"]
        terminal[package] = {
            "package": package,
            "status": "timeout" if package in timed_out else action,
            "elapsed": event.get("Elapsed"),
            "cached": package in cached,
        }
    times = [parse_time(e.get("Time")) for e in events]
    times = [value for value in times if value is not None]
    total = (max(times) - min(times)).total_seconds() if len(times) >= 2 else None
    failed_terminal = any(e['Action'] == 'fail' for e in terminal_events.values())
    status = "timeout" if timed_out else ("failure" if args.exit_code or failed_terminal or duplicate_terminals or malformed_lines else "success")
    summary = {
        "os": args.os,
        "commit": args.commit,
        "job": args.job,
        "shard": args.shard,
        "status": status,
        "exit_code": args.exit_code,
        "packages": [terminal[p] for p in sorted(terminal)],
        "shard_total_seconds": total,
        "setup_seconds": None,
        "cached": bool(cached),
        "malformed_lines": malformed_lines,
        "partial": malformed_lines > 0 or bool(duplicate_terminals),
        "duplicate_package_terminals": sorted(duplicate_terminals),
    }
    Path(args.output).write_text(json.dumps(summary, indent=2, sort_keys=True) + "\n")


if __name__ == "__main__":
    raise SystemExit(main())
