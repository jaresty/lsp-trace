#!/usr/bin/env python3
"""Retain and check bounded native source-reader evidence; never launch tests/providers.

The workflow owns the literal Go invocation and its pipefail-checked exit. This
checker additionally refuses a successful Go invocation with no selected tests,
missing roots, skips, or incomplete JSON. It is not whole-repository qualification.
"""
import argparse
import json
import os
import platform
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PACKAGE = 'lsp-trace/internal/graphprovenance'
SELECTOR = '^Test(SourceReaderPrivateV1|V2WorkspacePortableValidation|V2WorkspaceNativeCapture|SourceWithholdingPrivate|PrivateSourceCodec)'
COMMAND = ['go', 'test', '-json', '-count=1', './internal/graphprovenance', '-run', SELECTOR]
# Reviewed shared declarations at 44f809ab8, not inferred from successful output
# or selected per platform. A newly matching root requires review and list update.
EXPECTED_ROOTS = frozenset([
    # source_reader_private_test.go
    'TestSourceReaderPrivateV1Ordinary',
    'TestSourceReaderPrivateV1Bounds',
    'TestSourceReaderPrivateV1RootBounds',
    'TestSourceReaderPrivateV1SymlinkContainment',
    'TestSourceReaderPrivateV1RootAlias',
    'TestSourceReaderPrivateV1OpenedIdentity',
    'TestSourceReaderPrivateV1ReadBound',
    'TestSourceReaderPrivateV1Faults',
    'TestSourceReaderPrivateV1WorkspaceURI',
    'TestSourceReaderPrivateV1RootClosure',
    # v2_workspace_portability_test.go
    'TestV2WorkspacePortableValidation',
    'TestV2WorkspaceNativeCapture',
    # source_withholding_private_v1_test.go
    'TestSourceWithholdingPrivateWorkspaceURI',
    'TestSourceWithholdingPrivateV1CanonicalKeyPreflight',
    'TestSourceWithholdingPrivateV1Capture',
    'TestSourceWithholdingPrivateV1ClosedContract',
    'TestSourceWithholdingPrivateV1ActualReadAccounting',
    'TestSourceWithholdingPrivateV1PreallocationBounds',
    'TestSourceWithholdingPrivateV1ExactCapabilityIdentity',
    'TestSourceWithholdingPrivateV1CapabilityAndV2Isolation',
    # source_withholding_private_v2_test.go
    'TestSourceWithholdingPrivateV2Capture',
    'TestSourceWithholdingPrivateV2ClosedWire',
    'TestSourceWithholdingPrivateV2NoV1RelabelWithoutFrontier',
    'TestSourceWithholdingPrivateV2ReadFaults',
    'TestSourceWithholdingPrivateV2PolicyBounds',
    'TestSourceWithholdingPrivateV2QueryRefusal',
    # source_withholding_codec_private_v1_test.go
    'TestPrivateSourceCodecRetainedContextRoundtrip',
    # source_withholding_codec_private_v2_test.go
    'TestSourceWithholdingPrivateV2RetainedContext',
    'TestSourceWithholdingPrivateV2ArtifactLength',
    'TestSourceWithholdingPrivateV2EncodedArtifactLimit',
    'TestSourceWithholdingPrivateV2ExcludedSymlink',
    'TestSourceWithholdingPrivateV2NominationSeeds',
    'TestSourceWithholdingPrivateV2CancellationNoOutput',
    # source_withholding_symlink_private_test.go / preallocation_private_test.go
    'TestSourceWithholdingPrivateV1SymlinkCapture',
    'TestSourceWithholdingPrivatePreallocationKeys',
])


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError('duplicate JSON key: ' + key)
        result[key] = value
    return result


def decode(text):
    return json.loads(text, object_pairs_hook=unique_object)


def validate_events(lines):
    """Require one complete package run and one run/pass per root and observed child."""
    package_state = None
    states = {}
    roots = set()
    for number, line in enumerate(lines, 1):
        try:
            event = decode(line)
        except ValueError as exc:
            raise ValueError(f'line {number}: invalid JSON: {exc}') from exc
        if not isinstance(event, dict) or event.get('Package') != PACKAGE:
            raise ValueError(f'line {number}: wrong or missing package')
        action, test = event.get('Action'), event.get('Test', '')
        if not isinstance(test, str) or not isinstance(action, str):
            raise ValueError(f'line {number}: invalid action/test')
        if action in ('fail', 'skip'):
            raise ValueError(f'line {number}: {action}: {test or PACKAGE}')
        if not test:
            if action == 'start' and package_state is None:
                package_state = 'running'
            elif action == 'output' and package_state == 'running':
                pass
            elif action == 'pass' and package_state == 'running':
                package_state = 'passed'
            else:
                raise ValueError(f'line {number}: invalid package lifecycle: {action}')
            continue
        if package_state != 'running':
            raise ValueError(f'line {number}: test outside package run')
        root = test.split('/')[0]
        if root not in EXPECTED_ROOTS:
            raise ValueError(f'line {number}: unexpected root: {root}')
        state = states.get(test)
        if action == 'run' and state is None:
            # A single t.Run label may itself contain slashes (URI fixtures do).
            if '/' in test and states.get(root) not in ('running', 'paused'):
                raise ValueError(f'line {number}: child without running root: {test}')
            states[test] = 'running'
            if test == root:
                roots.add(root)
        elif action == 'output' and state in ('running', 'paused'):
            pass
        elif action == 'pause' and state == 'running':
            states[test] = 'paused'
        elif action == 'cont' and state == 'paused':
            states[test] = 'running'
        elif action == 'pass' and state == 'running':
            states[test] = 'passed'
        else:
            raise ValueError(f'line {number}: invalid test lifecycle: {test} {action}')
    if package_state != 'passed':
        raise ValueError('missing successful package termination')
    missing = EXPECTED_ROOTS - roots
    if missing:
        raise ValueError('missing expected roots: ' + ', '.join(sorted(missing)))
    unfinished = sorted(name for name, state in states.items() if state != 'passed')
    if unfinished:
        raise ValueError('incomplete tests: ' + ', '.join(unfinished))
    return sorted(roots)


def save(path, data):
    path.write_text(json.dumps(data, indent=2, sort_keys=True) + '\n', encoding='utf-8')


def prepare(directory, revision, runner):
    actual = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=ROOT, text=True).strip()
    if actual != revision:
        raise ValueError('checkout revision does not match requested revision')
    go_version = subprocess.check_output(['go', 'version'], cwd=ROOT, text=True).strip()
    # Never merge a previous attempt's evidence into this run.
    directory.mkdir(parents=True, exist_ok=False)
    save(directory / 'context.json', {
        'schema': 'shared-contracts/v1', 'revision': actual, 'runner': runner,
        'system': platform.system(), 'machine': platform.machine(),
        'runner_name': os.environ.get('RUNNER_NAME', ''),
        'image_os': os.environ.get('ImageOS', ''), 'image_version': os.environ.get('ImageVersion', ''),
        'run_id': os.environ.get('GITHUB_RUN_ID', ''), 'run_attempt': os.environ.get('GITHUB_RUN_ATTEMPT', ''),
        'go_version': go_version, 'command': COMMAND, 'expected_roots': sorted(EXPECTED_ROOTS),
    })


def validate_evidence(directory, revision, runner):
    context = decode((directory / 'context.json').read_text(encoding='utf-8'))
    expected = {'schema': 'shared-contracts/v1', 'revision': revision, 'runner': runner,
                'command': COMMAND, 'expected_roots': sorted(EXPECTED_ROOTS)}
    if not isinstance(context, dict) or any(context.get(key) != value for key, value in expected.items()):
        raise ValueError('evidence identity/selection mismatch')
    for key in ('system', 'machine', 'go_version'):
        if not isinstance(context.get(key), str) or not context[key]:
            raise ValueError('missing runtime metadata: ' + key)
    if not (directory / 'go-test.stderr').is_file():
        raise ValueError('missing retained test stderr')
    with (directory / 'go-test.jsonl').open(encoding='utf-8') as stream:
        return validate_events(stream)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('mode', choices=('prepare', 'validate'))
    parser.add_argument('directory', type=Path)
    parser.add_argument('--revision', required=True)
    parser.add_argument('--runner', required=True)
    args = parser.parse_args()
    errors, roots = [], []
    try:
        if not re.fullmatch('[0-9a-f]{40}', args.revision) or not args.runner.strip():
            raise ValueError('exact revision and nonempty runner identity required')
        if args.mode == 'prepare':
            prepare(args.directory, args.revision, args.runner)
        else:
            roots = validate_evidence(args.directory, args.revision, args.runner)
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        errors.append(str(exc))
    if args.mode == 'validate' and args.directory.is_dir():
        save(args.directory / 'summary.json', {
            'schema': 'shared-contracts/v1', 'revision': args.revision, 'runner': args.runner,
            'status': 'failure' if errors else 'success', 'errors': errors, 'passed_roots': roots,
        })
    if errors:
        for error in errors:
            print('FAIL shared contracts: ' + error)
    else:
        print('PASS shared contracts ' + args.mode + (f': {len(roots)} roots' if args.mode == 'validate' else ''))
    return bool(errors)


if __name__ == '__main__':
    sys.exit(main())
