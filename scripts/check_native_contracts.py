#!/usr/bin/env python3
"""All native tests are required. Optional exhaustive partition, never selection lanes."""
from pathlib import Path
from contextlib import contextmanager
from datetime import datetime, timezone
import argparse
import hashlib
import io
import json
import os
import platform
import re
import shutil
import tempfile
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parents[1]
EVIDENCE = ROOT / 'evidence' / 'native'
E2E = ROOT / 'tests' / 'e2e'
sys.path.insert(0, str(E2E))
from workflow_binary import resolve_binary, fresh_build

GOPLS_VERSION = 'golang.org/x/tools/gopls v0.23.0'
OFFLINE = dict(GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOWORK='off',
               GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly', GOENV='off')


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def options(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--include-untracked-go', action='store_true',
                        help='local archive/development custody: guard every Go file; all tests still required')
    parser.add_argument('--shard-index', type=int, help='zero-based exhaustive execution partition')
    parser.add_argument('--shard-count', type=int, help='total exhaustive partitions; all must pass aggregation')
    parser.add_argument('--aggregate', type=Path, help='verify downloaded native shard receipts, without running tests')
    parser.add_argument('--aggregate-format', choices=('legacy', 'prepared-v1', 'prepared-local-v1'), default='legacy',
                        help='explicit receipt topology; prepared-local-v1 is one-platform local archive qualification only')
    parser.add_argument('--preparation-approvals', type=Path, help='independent per-platform preparation archive digest approvals')
    parser.add_argument('--expect-platform', action='append', default=[], help='required native GOOS in aggregation')
    parser.add_argument('--expect-revision', help='required checkout commit in aggregation')
    parser.add_argument('--expected-source-root', type=Path,
                        help='local archive aggregation only: independently trusted source directory')
    parser.add_argument('--prepare-output', type=Path, help='seal immutable preparation; no Go test execution')
    parser.add_argument('--prepared-artifact', type=Path, help='consume approved preparation; never prepare on failure')
    parser.add_argument('--prepared-sha256', help='independently approved preparation archive SHA256')
    args = parser.parse_args(argv)
    sharing = args.prepare_output is not None or args.prepared_artifact is not None
    require(not (args.prepare_output and args.prepared_artifact), 'preparation modes conflict')
    require((args.prepared_artifact is not None) == (args.prepared_sha256 is not None), 'artifact and digest required together')
    require(not sharing or args.aggregate is None, 'preparation cannot aggregate')
    if sharing:
        require(args.shard_count == 8, 'shared preparation requires eight partitions')
        require((args.shard_index is None) == (args.prepare_output is not None), 'invalid preparation partition')
    if args.aggregate is not None:
        require((args.aggregate_format == 'legacy') == (args.preparation_approvals is None),
                'prepared aggregation requires explicit preparation approvals')
        require(args.shard_index is None and args.shard_count is not None and args.shard_count > 0
                and bool(args.expect_platform) and len(set(args.expect_platform)) == len(args.expect_platform)
                and ((args.expect_revision is not None and not args.include_untracked_go
                      and args.expected_source_root is None)
                     or (args.expect_revision is None and args.include_untracked_go
                         and args.expected_source_root is not None)), 'invalid aggregate parameters')
    else:
        require(not args.expect_platform and args.expect_revision is None
                and args.expected_source_root is None and args.aggregate_format == 'legacy'
                and args.preparation_approvals is None, 'aggregate-only expectations')
        require(args.prepare_output is not None or (args.shard_index is None) == (args.shard_count is None),
                'both shard parameters required')
        if args.shard_count is not None and args.prepare_output is None:
            require(args.shard_count > 0 and 0 <= args.shard_index < args.shard_count, 'invalid shard parameters')
    require(not os.environ.get('GITHUB_ACTIONS') or not args.include_untracked_go,
            'CI requires the default tracked source guard')
    return args


def new_evidence():
    EVIDENCE.mkdir(parents=True, exist_ok=True)
    return Path(tempfile.mkdtemp(prefix='run-', dir=EVIDENCE))


def provider_path(env):
    value = env.get('MINIMAL_LIVE_GOPLS') or shutil.which('gopls', path=env.get('PATH', ''))
    require(bool(value) and Path(value).is_absolute() and Path(value).is_file()
            and os.access(value, os.X_OK),
            'installed absolute executable gopls required (MINIMAL_LIVE_GOPLS or PATH); no automatic install')
    return str(Path(value).resolve())


def validate_provider(text):
    require(text.strip() == GOPLS_VERSION, 'unexpected gopls version: ' + text.strip())


def validate_tracking(tracked, present):
    require(bool(tracked), 'no tracked Go source')
    require(not (set(present) - set(tracked)),
            'untracked Go source omitted by default guard: ' + repr(sorted(set(present) - set(tracked))))


def validate_dependencies(records, root):
    main_seen = False
    for item in records:
        require(not item.get('Error') and not item.get('DepsErrors'), 'dependency load error')
        module = item.get('Module', {})
        require(not module.get('Replace'), 'replacement module refused')
        name = item.get('ImportPath', '')
        if name == 'lsp-trace' or name.startswith('lsp-trace/'):
            main_seen = True
            require(Path(item['Dir']).resolve().is_relative_to(root), 'local dependency escapes candidate')
            require(module.get('Main') is True and Path(module['Dir']).resolve() == root,
                    'local dependency has wrong module custody')
    require(main_seen, 'no candidate dependencies')


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError('duplicate JSON key: ' + repr(key))
        result[key] = value
    return result


def json_stream(text):
    decoder, objects = json.JSONDecoder(object_pairs_hook=unique_object), []
    while text.strip():
        text = text.lstrip()
        obj, end = decoder.raw_decode(text)
        objects.append(obj)
        text = text[end:]
    return objects


def atomic_json(path, value):
    """Same-directory replacement leaves either the old or complete new receipt."""
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode='w', encoding='utf-8', dir=path.parent,
                                         prefix=path.name + '-', suffix='.tmp', delete=False) as output:
            temporary = Path(output.name)
            json.dump(value, output, indent=2)
        os.replace(temporary, path)
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)


def utc_now():
    return datetime.now(timezone.utc).isoformat(timespec='microseconds').replace('+00:00', 'Z')


def start_timing():
    # UTC labels are descriptive only: clock adjustment never changes elapsed time.
    start = time.monotonic_ns()
    return {'version': 1, 'start_utc': utc_now(), 'end_utc': None, 'elapsed_ns': None}, start


def finish_timing(timing, start):
    elapsed = time.monotonic_ns() - start
    timing.update(end_utc=utc_now(), elapsed_ns=elapsed)


def persist_status(recorder, status):
    status['timing'] = recorder.timing
    atomic_json(recorder.directory / 'status.json', status)


class Recorder:
    def __init__(self, directory, env):
        self.directory, self.env, self.sequence = directory, env, 0
        self.real_run = subprocess.run
        self.timing = {'version': 1, 'stages': {}}
        self.active_stage = None

    @contextmanager
    def stage(self, status, name, *, kind='stage'):
        # Inclusive parent stages overlap their nested commands/phases: never sum
        # across levels. A phase is in-process work, not another command receipt.
        require(name not in self.timing['stages'], 'duplicate timing stage: ' + name)
        timing, start = start_timing()
        parent = self.active_stage
        timing.update(parent=parent, kind=kind, status='started')
        self.timing['stages'][name] = timing
        persist_status(self, status)  # durable start before work, including on kill
        self.active_stage = name
        primary = None
        try:
            yield
        except BaseException as exc:
            primary = exc
            timing['status'] = 'failed' if isinstance(exc, Exception) else 'interrupted'
            raise
        finally:
            self.active_stage = parent
            try:
                if primary is None or isinstance(primary, Exception):
                    finish_timing(timing, start)
                    if primary is None: timing['status'] = 'completed'
                persist_status(self, status)
            except BaseException as persistence_error:
                if primary is None: raise
                primary.add_note('timing persistence failed: ' + repr(persistence_error))

    def capture(self, args, **kwargs):
        # This recorder requires separate capture of both streams. Reject redirection,
        # merging or inheritance rather than silently changing subprocess semantics.
        capture_output = kwargs.pop('capture_output', False)
        if capture_output:
            if kwargs.get('stdout') is not None or kwargs.get('stderr') is not None:
                raise ValueError('stdout and stderr arguments may not be used with capture_output')
            kwargs.update(stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        if any(kwargs.get(label) != subprocess.PIPE for label in ('stdout', 'stderr')):
            raise ValueError('recorder requires separate stdout/stderr PIPE or capture_output=True')
        if (kwargs.get('text') is not None and kwargs.get('universal_newlines') is not None
                and bool(kwargs['text']) != bool(kwargs['universal_newlines'])):
            raise ValueError('text and universal_newlines disagree')
        text_mode = bool(kwargs.get('text') or kwargs.get('universal_newlines')
                         or kwargs.get('encoding') or kwargs.get('errors'))
        checked = kwargs.pop('check', False)
        self.sequence += 1
        stem = self.directory / ('%03d' % self.sequence)
        receipt = stem.with_suffix('.json')
        timing, start = start_timing()
        timing['stage'] = self.active_stage
        record = {'argv': list(map(str, args)), 'cwd': str(kwargs.get('cwd') or Path.cwd()),
                  'status': 'started', 'returncode': None, 'timing': timing}
        primary = None
        try:
            # Unbuffered binary handles go directly to the child. A runner kill can
            # leave started/unknown status, but cannot discard bytes already written.
            with stem.with_suffix('.stdout').open('wb', buffering=0) as stdout, \
                    stem.with_suffix('.stderr').open('wb', buffering=0) as stderr:
                atomic_json(receipt, record)
                result = self.real_run(args, **dict(kwargs, stdout=stdout, stderr=stderr))
                record['returncode'] = result.returncode
                # Only an observed process completion has a terminal duration.
                # Decode/check errors retain it; interruption/timeout leaves nulls.
                finish_timing(timing, start)
            for label in ('stdout', 'stderr'):
                raw = stem.with_suffix('.' + label).read_bytes()
                if text_mode:
                    # TextIOWrapper matches subprocess default encoding, errors and
                    # universal-newline translation without rewriting the raw file.
                    with io.TextIOWrapper(io.BytesIO(raw), encoding=kwargs.get('encoding'),
                                          errors=kwargs.get('errors')) as stream:
                        value = stream.read()
                else:
                    value = raw
                setattr(result, label, value)
            record['status'] = 'completed'
            if checked:
                result.check_returncode()
            return result
        except BaseException as exc:
            primary = exc
            record.update(status='error', error=repr(exc))
            if isinstance(exc, subprocess.TimeoutExpired):
                # subprocess timeout exceptions expose bytes even in text mode.
                for label in ('stdout', 'stderr'):
                    path = stem.with_suffix('.' + label)
                    if path.exists():
                        setattr(exc, label, path.read_bytes())
            raise
        finally:
            try:
                atomic_json(receipt, record)
            except BaseException as persistence_error:
                if primary is None:
                    raise
                primary.add_note('receipt persistence failed: ' + repr(persistence_error))

    def command(self, args):
        result = self.capture(args, cwd=ROOT, env=self.env, text=True, encoding='utf-8',
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        require(result.returncode == 0, 'command failed: ' + repr(args) + '\n' + result.stdout + result.stderr)
        return result.stdout


def discover_tests(packages, text):
    """Unfiltered native discovery; package identity is never inferred from names."""
    roots, terminal, starts = set(), {}, set()
    for event in json_stream(text):
        require(isinstance(event, dict), 'malformed discovery event')
        action, package = event.get('Action'), event.get('Package')
        if action == 'build-output':
            require(isinstance(event.get('ImportPath'), str) and bool(event['ImportPath'])
                    and 'Package' not in event and 'Test' not in event
                    and isinstance(event.get('Output'), str), 'malformed discovery build output')
            continue
        require(package in packages and action in ('start', 'output', 'pass', 'skip'),
                'invalid discovery event: ' + repr(event))
        require('Test' not in event, 'discovery unexpectedly executed a test')
        if action == 'start':
            require(package not in starts and package not in terminal, 'duplicate or late discovery start')
            starts.add(package)
        else:
            require(package in starts and package not in terminal, 'discovery event outside package lifetime')
        if action in ('pass', 'skip'):
            require(package not in terminal, 'duplicate discovery package terminal')
            terminal[package] = action
        if action == 'output':
            require(isinstance(event.get('Output'), str), 'malformed discovery output')
            for name in event['Output'].splitlines():
                if re.fullmatch(r'(?:Test|Example|Fuzz)\S*', name):
                    require((package, name) not in roots, 'duplicate discovered root')
                    roots.add((package, name))
    require(starts == set(packages) == set(terminal), 'discovery missing package coverage')
    require(not any(terminal[p] == 'skip' for p, _ in roots),
            'discovery skipped package containing discovered roots')
    require(bool(roots), 'no discovered roots')
    return roots


def validate_tests(text, expected, packages, *, allow_empty=False, root_packages=None):
    """Account for the entire stream even on failure; no test skip is excused."""
    expected, packages = set(expected), set(packages)
    require((bool(expected) or allow_empty) and bool(packages)
            and {p for p, _ in expected} <= packages, 'invalid discovery denominator')
    root_packages = {p for p, _ in expected} if root_packages is None else set(root_packages)
    runs, terminals, package_starts, package_terminals, errors = set(), {}, set(), {}, []
    for event in json_stream(text):
        if not isinstance(event, dict):
            errors.append('malformed test event: ' + repr(event)); continue
        action, package, test = event.get('Action'), event.get('Package'), event.get('Test')
        # Go BuildEvents are distinct from TestEvents: their ImportPath may name
        # an external dependency or test variant, not a discovered test package.
        if action in ('build-output', 'build-fail'):
            if (not isinstance(event.get('ImportPath'), str) or not event['ImportPath']
                    or 'Package' in event or 'Test' in event
                    or (action == 'build-output' and not isinstance(event.get('Output'), str))):
                errors.append('malformed build event: ' + repr(event))
            if action == 'build-fail': errors.append('build failure: ' + repr(event))
            continue
        if (action not in ('start', 'run', 'pause', 'cont', 'pass', 'skip', 'fail', 'bench', 'output')
                or not isinstance(package, str) or package not in packages
                or ('Test' in event and (not isinstance(test, str) or not test))
                or (action in ('run', 'pause', 'cont', 'bench') and not test)
                or (action == 'start' and 'Test' in event)):
            errors.append('malformed or unknown package event: ' + repr(event)); continue
        key = (package, test)
        if action == 'output' and not isinstance(event.get('Output'), str):
            errors.append('malformed output event: ' + repr(event))
        if test:
            if (package, test.split('/')[0]) not in expected:
                errors.append('unexpected test: ' + repr(key))
            if action == 'run':
                if key in runs: errors.append('duplicate test run: ' + repr(key))
                runs.add(key)
            if action in ('pass', 'skip', 'fail'):
                if key in terminals: errors.append('duplicate test terminal: ' + repr(key))
                terminals[key] = action
                if key not in runs: errors.append('terminal without run: ' + repr(key))
                if action != 'pass': errors.append('test skipped/failed: ' + repr(key))
        else:
            if action == 'start':
                if package in package_starts: errors.append('duplicate package start: ' + package)
                package_starts.add(package)
            if action in ('pass', 'skip', 'fail'):
                if package in package_terminals: errors.append('duplicate package terminal: ' + package)
                package_terminals[package] = action
                if action == 'fail' or (action == 'skip' and package in root_packages):
                    errors.append('package failed or skipped discovered tests: ' + package)
    root_runs = {key for key in runs if '/' not in key[1]}
    root_terminals = {key: value for key, value in terminals.items() if '/' not in key[1]}
    if root_runs != expected: errors.append('discovered roots absent or unexpected')
    if set(root_terminals) != expected: errors.append('missing or unexpected root terminals')
    if runs != set(terminals): errors.append('unfinished test or subtest')
    if package_starts != packages or set(package_terminals) != packages: errors.append('missing package coverage')
    return {'discovered_roots': len(expected), 'attempted_roots': len(root_runs),
            'root_counts': {a: sum(v == a for v in root_terminals.values()) for a in ('pass', 'fail', 'skip')},
            'subtest_counts': {a: sum(v == a and '/' in k[1] for k, v in terminals.items()) for a in ('pass', 'fail', 'skip')},
            'failed_roots': sorted(k for k, v in root_terminals.items() if v == 'fail'),
            'skipped_tests': sorted(k for k, v in terminals.items() if v == 'skip'),
            'no_test_packages': sorted(p for p, a in package_terminals.items() if a == 'skip' and p not in root_packages),
            'package_terminals': package_terminals, 'errors': errors}


def run_full_tests(recorder, expected, packages, status):
    with recorder.stage(status, 'go-tests'):
        result = recorder.capture(['go', 'test', '-json', '-count=1', '-timeout=10m', './...'],
                                  cwd=ROOT, env=recorder.env, text=True, encoding='utf-8', capture_output=True)
        status['go_returncode'] = result.returncode
        with recorder.stage(status, 'test-validation', kind='phase'):
            status['tests'] = validate_tests(result.stdout, expected, packages)
        persist_status(recorder, status)
        require(result.returncode == 0 and not status['tests']['errors'],
                'all tests required; full Go suite failed: ' + json.dumps(status['tests']))


def validate_native_fixture(path, binary_digest):
    require(path.is_file() and path.stat().st_size > 0, 'native workflow section fixture missing or empty')
    receipt = json.loads(path.with_suffix('.receipt.json').read_text(encoding='utf-8'), object_pairs_hook=unique_object)
    raw = path.read_bytes()
    require(receipt.get('binary_sha256') == binary_digest and receipt.get('section') == 'root'
            and receipt.get('member_id') == '-' and bool(receipt.get('roots'))
            and isinstance(receipt.get('section_bytes'), int) and receipt['section_bytes'] > 0
            and re.fullmatch(r'sha256:[0-9a-f]{64}', receipt.get('section_sha256', ''))
            and receipt.get('native_bytes') == len(raw)
            and receipt.get('native_sha256') == hashlib.sha256(raw).hexdigest(),
            'native workflow section generation receipt mismatch')
    return receipt


def run_python_checks(recorder, status):
    with recorder.stage(status, 'python-checks'):
        for label, args in (
            ('python-scripts', [sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts', '-p', 'test_*.py', '-v']),
            ('python-e2e-support', [sys.executable, '-m', 'unittest', 'discover', '-s', 'tests/e2e', '-p', 'test_*.py', '-v']),
            ('python-workflow', [sys.executable, str(E2E / 'workflow_cli.py')]),
        ):
            try:
                result = recorder.capture(args, cwd=ROOT, env=recorder.env, text=True,
                                          encoding='utf-8', capture_output=True)
                status.setdefault('python_receipts', {})[label] = '%03d' % recorder.sequence
                require(result.returncode == 0, label + ' failed: ' + str(result.returncode))
                if label != 'python-workflow':
                    summary = result.stderr + result.stdout
                    counts = re.findall(r'^Ran (\d+) tests? in ', summary, re.MULTILINE)
                    require(len(counts) == 1 and int(counts[0]) > 0
                            and re.search(r'^OK\s*$', summary, re.MULTILINE) is not None
                            and not re.search(r'^OK \(', summary, re.MULTILINE),
                            label + ' must run nonempty tests with no skips or expected failures')
                    status.setdefault('python_test_counts', {})[label] = int(counts[0])
                status['phases'][label] = 'passed'
            except Exception as exc:
                status['phases'][label] = repr(exc)
            persist_status(recorder, status)


def main(argv=None):
    args = options(argv)
    if args.aggregate is not None:
        from native_partition import aggregate
        result = aggregate(args.aggregate, args.shard_count, args.expect_platform,
                           args.expect_revision, args.include_untracked_go,
                           expected_root=args.expected_source_root, checkout=ROOT,
                           format=args.aggregate_format, approvals=args.preparation_approvals)
        print(json.dumps(result, indent=2))
        return result
    if args.prepared_artifact is not None:
        from native_preparation import run_worker
        return run_worker(args)
    evidence = new_evidence()
    env = os.environ.copy()
    env.pop('GORACE', None)
    env.update(OFFLINE)  # Keep GOOS/GOARCH: reject cross-targets, never hide them.
    env['MINIMAL_EVIDENCE_DIR'] = str(evidence / 'workflow')
    fixture = evidence / 'native-root.json'
    env['LSP_TRACE_READABLE_INPUT'] = str(fixture)
    recorder = Recorder(evidence, env)
    status = {'status': 'started', 'host': platform.platform(), 'python': sys.version,
              'offline': OFFLINE, 'mode': 'all-tests-required', 'evidence': str(evidence),
              'include_untracked_go': args.include_untracked_go, 'phases': {},
              'source_root': str(ROOT), 'python_executable': sys.executable,
              'prerequisite_receipts': {}}
    def preflight(label, command):
        output = recorder.command(command)
        status['prerequisite_receipts'][label] = '%03d' % recorder.sequence
        return output
    primary = None
    persist_status(recorder, status)
    try:
        with recorder.stage(status, 'preparation'):
            preflight('git-version', ['git', '--version'])
            if not args.include_untracked_go:
                status['revision'] = preflight('git-revision', ['git', 'rev-parse', 'HEAD']).strip()
                status['worktree_status'] = preflight('git-status', ['git', 'status', '--porcelain=v1', '--untracked-files=all'])
                preflight('git-diff', ['git', 'diff', '--binary', 'HEAD'])
            with recorder.stage(status, 'source-enumeration', kind='phase'):
                present_go = {p.relative_to(ROOT).as_posix() for p in ROOT.rglob('*.go')}
            if not args.include_untracked_go:
                tracked = preflight('git-files', ['git', 'ls-files', '-z']).split('\0')
                validate_tracking({p for p in tracked if p.endswith('.go')}, present_go)
            with recorder.stage(status, 'source-hash', kind='phase'):
                for p in ROOT.rglob('*'):
                    if '.git' in p.relative_to(ROOT).parts:
                        continue
                    require(not p.is_symlink() and (not p.is_file() or p.stat().st_nlink == 1),
                            'source custody: link refused: ' + str(p))
                status['source_sha256'] = {p: hashlib.sha256((ROOT / p).read_bytes()).hexdigest() for p in sorted(present_go)}
                if args.shard_count is not None:
                    from native_partition import source_manifest
                    status['candidate_sources'] = source_manifest(ROOT, None if args.include_untracked_go else tracked)
                    require(not os.environ.get('GITHUB_ACTIONS') or not status.get('worktree_status'),
                            'CI partition requires clean candidate source before generation')
                qualification_files = [*sorted((ROOT / 'scripts').glob('*.py')), *sorted(E2E.glob('*.py')),
                                       ROOT / '.github/workflows/minimal-contracts.yml', ROOT / 'NATIVE-QUALIFICATION.md']
                status['qualification_files'] = {p.relative_to(ROOT).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest()
                                                 for p in qualification_files}
                require(not re.search(r'^\s*replace\b', (ROOT / 'go.mod').read_text(), re.MULTILINE),
                        'source custody: replace refused')
            if args.shard_count is not None:
                from native_partition import PYTHON_IDENTITY
                preflight('python-identity', [sys.executable, '-c', PYTHON_IDENTITY])
            gopls = provider_path(env)
            env['MINIMAL_LIVE_GOPLS'] = gopls
            status['provider'] = {'path': gopls, 'version': preflight('provider-version', [gopls, 'version']).strip(),
                                  'sha256': hashlib.sha256(Path(gopls).read_bytes()).hexdigest()}
            validate_provider(status['provider']['version'])
            goenv = json.loads(preflight('go-env', ['go', 'env', '-json', 'GOMOD', 'GOOS', 'GOARCH',
                                               'GOHOSTOS', 'GOHOSTARCH', 'GOVERSION', 'GOEXE']), object_pairs_hook=unique_object)
            status['go'] = goenv
            require(Path(goenv['GOMOD']).resolve() == ROOT / 'go.mod', 'unexpected GOMOD')
            require(goenv['GOOS'] == goenv['GOHOSTOS'] and goenv['GOARCH'] == goenv['GOHOSTARCH'],
                    'cross compilation is not native qualification')
            dependencies = preflight('dependencies', ['go', 'list', '-deps', '-test', '-json', './...'])
            with recorder.stage(status, 'dependency-validation', kind='phase'):
                validate_dependencies(json_stream(dependencies), ROOT)
            guard_files = sorted(str(ROOT / p) for p in present_go) if args.include_untracked_go else []
            preflight('platformguard', ['go', 'run', './scripts/platformguard', str(ROOT), *guard_files])
            status['phases']['platformguard'] = 'passed'
            binary = resolve_binary(ROOT, env, allow_override=False, query=recorder.capture)
            status['prerequisite_receipts']['binary-env'] = '%03d' % recorder.sequence
            env['MINIMAL_CLI_BINARY'] = env['TRIAGE_REVIEW_BINARY'] = str(binary)
            fresh_build(binary, lambda target: preflight('build', ['go', 'build', '-o', str(target), './cmd/lsp-trace']))
            status['binary'], status['binary_sha256'] = str(binary), hashlib.sha256(binary.read_bytes()).hexdigest()
            if args.shard_count is not None:
                shutil.copyfile(binary, evidence / 'native-binary')
            persist_status(recorder, status)
        run_python_checks(recorder, status)
        try:
            with recorder.stage(status, 'fixture-validation', kind='phase'):
                status['native_fixture'] = validate_native_fixture(fixture, status['binary_sha256'])
            status['phases']['native-fixture'] = 'passed'
        except Exception as exc:
            status['phases']['native-fixture'] = repr(exc)
        # Workflow evidence may contain Go files. Discover after generation so
        # ./... has exactly the same package denominator during execution.
        if args.shard_count is not None:
            from native_partition import snapshot_generated
            with recorder.stage(status, 'generated-snapshot', kind='phase'):
                status['generated_discovery_sources'] = snapshot_generated(evidence)
        with recorder.stage(status, 'discovery'):
            package_output = recorder.command(['go', 'list', '-json', './...'])
            status['package_discovery_receipt'] = '%03d' % recorder.sequence
            with recorder.stage(status, 'package-discovery-validation', kind='phase'):
                records = json_stream(package_output)
                packages = {item['ImportPath'] for item in records}
                require(len(packages) == len(records) and bool(packages), 'invalid package discovery')
            root_output = recorder.command(['go', 'test', '-list', '.', '-json', './...'])
            status['root_discovery_receipt'] = '%03d' % recorder.sequence
            with recorder.stage(status, 'root-discovery-validation', kind='phase'):
                expected = discover_tests(packages, root_output)
            status['discovered_packages'], status['discovered_roots'] = sorted(packages), sorted(expected)
            persist_status(recorder, status)
        # Every discovered Go root must execute; no historical prerequisite
        # or root selection remains.
        if args.prepare_output is not None:
            from native_preparation import seal_preparation
            require(all(value == 'passed' for value in status['phases'].values()), 'required preparation phase failed')
            status['status'] = 'preparation-passed'
            status['preparation'] = {'version': 1, 'partitions': 8,
                                     'generated_prefix': 'lsp-trace/' + evidence.relative_to(ROOT).as_posix()}
            persist_status(recorder, status)
            seal_preparation(evidence, status, args.prepare_output)
            return status
        if args.shard_count is None:
            run_full_tests(recorder, expected, packages, status)
        else:
            from native_partition import run_partition
            with recorder.stage(status, 'go-tests'):
                run_partition(recorder, expected, packages, status, args.shard_index, args.shard_count, ROOT)
        require(all(value == 'passed' for value in status['phases'].values()), 'required Python/fixture phase failed')
        status['status'] = 'passed' if not args.include_untracked_go else 'all-tests-passed-untracked-source'
    except BaseException as exc:
        primary = exc
        status.update(status='failed', error=repr(exc))
        raise
    finally:
        try:
            persist_status(recorder, status)
            print(json.dumps(status, indent=2))
        except BaseException as persistence_error:
            if primary is None: raise
            primary.add_note('status persistence failed: ' + repr(persistence_error))


if __name__ == '__main__':
    main()
