#!/usr/bin/env python3
"""All native tests are required. No selection lanes, installs or OS branches."""
from pathlib import Path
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
    args = parser.parse_args(argv)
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


def persist_status(recorder, status):
    atomic_json(recorder.directory / 'status.json', status)


class Recorder:
    def __init__(self, directory, env):
        self.directory, self.env, self.sequence = directory, env, 0
        self.real_run = subprocess.run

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
        record = {'argv': list(map(str, args)), 'cwd': str(kwargs.get('cwd') or Path.cwd()),
                  'status': 'started', 'returncode': None}
        primary = None
        try:
            # Unbuffered binary handles go directly to the child. A runner kill can
            # leave started/unknown status, but cannot discard bytes already written.
            with stem.with_suffix('.stdout').open('wb', buffering=0) as stdout, \
                    stem.with_suffix('.stderr').open('wb', buffering=0) as stderr:
                atomic_json(receipt, record)
                result = self.real_run(args, **dict(kwargs, stdout=stdout, stderr=stderr))
                record['returncode'] = result.returncode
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
    roots, terminal = set(), {}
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
        if action in ('pass', 'skip'):
            require(package not in terminal, 'duplicate discovery package terminal')
            terminal[package] = action
        if action == 'output':
            require(isinstance(event.get('Output'), str), 'malformed discovery output')
            for name in event['Output'].splitlines():
                if re.fullmatch(r'(?:Test|Example|Fuzz)\S*', name):
                    require((package, name) not in roots, 'duplicate discovered root')
                    roots.add((package, name))
    require(set(terminal) == set(packages), 'discovery missing package coverage')
    require(not any(terminal[p] == 'skip' for p, _ in roots),
            'discovery skipped package containing discovered roots')
    require(bool(roots), 'no discovered roots')
    return roots


def validate_tests(text, expected, packages):
    """Account for the entire stream even on failure; no test skip is excused."""
    expected, packages = set(expected), set(packages)
    require(bool(expected) and {p for p, _ in expected} <= packages, 'invalid discovery denominator')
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
                if action == 'fail' or (action == 'skip' and any(p == package for p, _ in expected)):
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
            'no_test_packages': sorted(p for p, a in package_terminals.items() if a == 'skip' and not any(q == p for q, _ in expected)),
            'package_terminals': package_terminals, 'errors': errors}


def run_full_tests(recorder, expected, packages, status):
    result = recorder.capture(['go', 'test', '-json', '-count=1', '-timeout=10m', './...'],
                              cwd=ROOT, env=recorder.env, text=True, encoding='utf-8', capture_output=True)
    status['go_returncode'] = result.returncode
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
    for label, args in (
        ('python-scripts', [sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts', '-p', 'test_*.py', '-v']),
        ('python-e2e-support', [sys.executable, '-m', 'unittest', 'discover', '-s', 'tests/e2e', '-p', 'test_*.py', '-v']),
        ('python-workflow', [sys.executable, str(E2E / 'workflow_cli.py')]),
    ):
        try:
            result = recorder.capture(args, cwd=ROOT, env=recorder.env, text=True,
                                      encoding='utf-8', capture_output=True)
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
              'include_untracked_go': args.include_untracked_go, 'phases': {}}
    primary = None
    persist_status(recorder, status)
    try:
        recorder.command(['git', '--version'])
        if not args.include_untracked_go:
            status['revision'] = recorder.command(['git', 'rev-parse', 'HEAD']).strip()
            status['worktree_status'] = recorder.command(['git', 'status', '--porcelain=v1', '--untracked-files=all'])
            recorder.command(['git', 'diff', '--binary', 'HEAD'])
        present_go = {p.relative_to(ROOT).as_posix() for p in ROOT.rglob('*.go')}
        if not args.include_untracked_go:
            tracked = recorder.command(['git', 'ls-files', '-z']).split('\0')
            validate_tracking({p for p in tracked if p.endswith('.go')}, present_go)
        for p in ROOT.rglob('*'):
            if '.git' in p.relative_to(ROOT).parts:
                continue
            require(not p.is_symlink() and (not p.is_file() or p.stat().st_nlink == 1),
                    'source custody: link refused: ' + str(p))
        status['source_sha256'] = {p: hashlib.sha256((ROOT / p).read_bytes()).hexdigest() for p in sorted(present_go)}
        qualification_files = [*sorted((ROOT / 'scripts').glob('*.py')), *sorted(E2E.glob('*.py')),
                               ROOT / '.github/workflows/minimal-contracts.yml', ROOT / 'NATIVE-QUALIFICATION.md']
        status['qualification_files'] = {str(p.relative_to(ROOT)): hashlib.sha256(p.read_bytes()).hexdigest()
                                         for p in qualification_files}
        require(not re.search(r'^\s*replace\b', (ROOT / 'go.mod').read_text(), re.MULTILINE),
                'source custody: replace refused')
        gopls = provider_path(env)
        env['MINIMAL_LIVE_GOPLS'] = gopls
        status['provider'] = {'path': gopls, 'version': recorder.command([gopls, 'version']).strip(),
                              'sha256': hashlib.sha256(Path(gopls).read_bytes()).hexdigest()}
        validate_provider(status['provider']['version'])
        goenv = json.loads(recorder.command(['go', 'env', '-json', 'GOMOD', 'GOOS', 'GOARCH',
                                           'GOHOSTOS', 'GOHOSTARCH', 'GOVERSION', 'GOEXE']), object_pairs_hook=unique_object)
        status['go'] = goenv
        require(Path(goenv['GOMOD']).resolve() == ROOT / 'go.mod', 'unexpected GOMOD')
        require(goenv['GOOS'] == goenv['GOHOSTOS'] and goenv['GOARCH'] == goenv['GOHOSTARCH'],
                'cross compilation is not native qualification')
        validate_dependencies(json_stream(recorder.command(['go', 'list', '-deps', '-test', '-json', './...'])), ROOT)
        guard_files = sorted(str(ROOT / p) for p in present_go) if args.include_untracked_go else []
        recorder.command(['go', 'run', './scripts/platformguard', str(ROOT), *guard_files])
        status['phases']['platformguard'] = 'passed'
        binary = resolve_binary(ROOT, env, allow_override=False, query=recorder.capture)
        env['MINIMAL_CLI_BINARY'] = env['TRIAGE_REVIEW_BINARY'] = str(binary)
        fresh_build(binary, lambda target: recorder.command(['go', 'build', '-o', str(target), './cmd/lsp-trace']))
        status['binary'], status['binary_sha256'] = str(binary), hashlib.sha256(binary.read_bytes()).hexdigest()
        persist_status(recorder, status)
        run_python_checks(recorder, status)
        try:
            status['native_fixture'] = validate_native_fixture(fixture, status['binary_sha256'])
            status['phases']['native-fixture'] = 'passed'
        except Exception as exc:
            status['phases']['native-fixture'] = repr(exc)
        # Workflow evidence may contain Go files. Discover after generation so
        # ./... has exactly the same package denominator during execution.
        records = json_stream(recorder.command(['go', 'list', '-json', './...']))
        packages = {item['ImportPath'] for item in records}
        require(len(packages) == len(records) and bool(packages), 'invalid package discovery')
        expected = discover_tests(packages, recorder.command(['go', 'test', '-list', '.', '-json', './...']))
        status['discovered_packages'], status['discovered_roots'] = sorted(packages), sorted(expected)
        persist_status(recorder, status)
        # Every discovered Go root must execute; no historical prerequisite
        # or root selection remains.
        run_full_tests(recorder, expected, packages, status)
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
