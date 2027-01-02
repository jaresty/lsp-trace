"""Exhaustive native partitions and closed, independently bound receipt verification."""
from pathlib import Path, PurePosixPath
from datetime import datetime
import hashlib
import json
import os
import re
import shutil
import subprocess

PYTHON_IDENTITY = 'import json, sys; print(json.dumps({"executable": sys.executable, "version": sys.version}))'
GO_KEYS = ('GOMOD', 'GOOS', 'GOARCH', 'GOHOSTOS', 'GOHOSTARCH', 'GOVERSION', 'GOEXE')
BINARY_KEYS = ('GOEXE', 'GOOS', 'GOARCH', 'GOHOSTOS', 'GOHOSTARCH')
SNAPSHOT = '_discovery-go'  # Go ./... excludes underscore directories; upload-artifact retains them.


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def relative_name(name):
    require(isinstance(name, str) and bool(name) and not any(c in name for c in ('\\', ':', '\0'))
            and not name.startswith('/') and all(p not in ('', '.', '..') for p in name.split('/')),
            'noncanonical source path: ' + repr(name))
    return name


def native_path(path):
    require(isinstance(path, str) and path and '\0' not in path, 'invalid native path')
    value = path.replace('\\', '/').rstrip('/')
    require((value.startswith('/') or re.match(r'^[A-Za-z]:/', value))
            and all(p not in ('.', '..') for p in value.split('/')), 'nonabsolute native path')
    return value


def under(path, root):
    value, root = native_path(path), native_path(root)
    require(value == root or value.startswith(root + '/'), 'path escapes source root')
    return value[len(root):].lstrip('/')


def digest(path):
    require(path.is_file() and not path.is_symlink(), 'missing or linked evidence: ' + str(path))
    return hashlib.sha256(path.read_bytes()).hexdigest()


def valid_manifest(value):
    require(isinstance(value, dict), 'invalid source manifest')
    for name, sha in value.items():
        relative_name(name)
        require(isinstance(sha, str) and re.fullmatch(r'[0-9a-f]{64}', sha), 'invalid source digest')
    return value


def source_manifest(root, tracked=None):
    paths = tracked if tracked is not None else [
        p.relative_to(root).as_posix() for p in root.rglob('*') if p.is_file()
        and not ({'.git', 'evidence', '__pycache__'} & set(p.relative_to(root).parts))
        and p.suffix != '.pyc']
    return {relative_name(p): digest(root / p) for p in sorted(paths) if p}


def expected_sources(checkout, revision, expected_root, allow_archive):
    """Independent input, never derived from worker reports or their mutual agreement."""
    if allow_archive:
        require(not os.environ.get('GITHUB_ACTIONS') and revision is None and expected_root is not None,
                'explicit local expected source root required; forbidden in CI')
        root = Path(expected_root).resolve()
        require(root.is_dir(), 'missing expected source root')
        manifest = source_manifest(root)
        identity = {'kind': 'explicit-local-root', 'path': str(root)}
    else:
        require(expected_root is None and isinstance(revision, str) and re.fullmatch(r'[0-9a-f]{40}', revision),
                'exact expected Git revision required')
        def git(*args):
            return subprocess.check_output(['git', *args], cwd=checkout)
        require(git('rev-parse', 'HEAD').decode().strip() == revision, 'aggregate checkout revision mismatch')
        manifest = {}
        for row in git('ls-tree', '-r', '-z', '--full-tree', revision).split(b'\0'):
            if not row: continue
            metadata, raw_name = row.split(b'\t', 1)
            mode, kind, _ = metadata.decode().split()
            name = relative_name(raw_name.decode('utf-8'))
            require(mode in ('100644', '100755') and kind == 'blob' and name not in manifest,
                    'unsupported or duplicate Git source entry')
            manifest[name] = hashlib.sha256(git('show', revision + ':' + name)).hexdigest()
        # CI explicitly disables checkout newline conversion on every OS. No
        # transformations are applied to binary or text source bytes here.
        require(source_manifest(checkout, manifest) == manifest, 'aggregate checkout bytes differ from Git objects')
        identity = {'kind': 'git-objects', 'revision': revision}
    require(bool(manifest), 'empty independent source identity')
    identity['manifest_sha256'] = hashlib.sha256(json.dumps(manifest, sort_keys=True).encode()).hexdigest()
    return manifest, identity


def qualification_view(sources):
    return {p: h for p, h in sources.items() if p in ('.github/workflows/minimal-contracts.yml', 'NATIVE-QUALIFICATION.md')
            or (PurePosixPath(p).parent.as_posix() in ('scripts', 'tests/e2e') and p.endswith('.py'))}


def go_inventory(directory):
    return {p.relative_to(directory).as_posix(): digest(p) for p in directory.rglob('*.go')
            if p.relative_to(directory).parts[0] != SNAPSHOT}


def snapshot_generated(directory):
    manifest = go_inventory(directory)
    snapshot = directory / SNAPSHOT
    snapshot.mkdir()
    for name in manifest:
        target = snapshot / relative_name(name)
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(directory / name, target)
    return manifest


def selection(roots, index, count):
    require(type(count) is int and count > 0 and type(index) is int and 0 <= index < count, 'invalid shard parameters')
    return {(p, n) for p in {p for p, _ in roots}
            for i, n in enumerate(sorted(n for q, n in roots if q == p)) if i % count == index}


def command(package, selected):
    names = sorted(n for p, n in selected if p == package)
    require(all('/' not in n for n in names), 'invalid root name')
    pattern = '^(' + '|'.join(re.escape(n) for n in names) + ')$' if names else '^$'
    return ['go', 'test', '-json', '-count=1', '-timeout=10m', '-run', pattern, package]


def canonical_package(package, prefix):
    if package == prefix or package.startswith(prefix + '/'):
        return 'lsp-trace/evidence/native/$RUN' + package[len(prefix):]
    require(not package.startswith('lsp-trace/evidence/'), 'foreign generated package')
    return package


def package_result(text, package, selected, roots):
    from check_native_contracts import validate_tests
    result = validate_tests(text, {(p, n) for p, n in selected if p == package}, {package},
                            allow_empty=True, root_packages={p for p, _ in roots})
    require(not result['errors'], 'invalid package-local completion: ' + json.dumps(result))
    return result


def run_partition(recorder, roots, packages, status, index, count, root):
    from check_native_contracts import persist_status, validate_tests
    selected = selection(roots, index, count)
    prefix = 'lsp-trace/' + recorder.directory.relative_to(root).as_posix()
    status['partition'] = {'version': 2, 'index': index, 'count': count,
                           'generated_prefix': prefix, 'generated_go_sources': status['generated_discovery_sources'],
                           'selected_roots': sorted(selected),
                           'build_only_packages': sorted(packages - {p for p, _ in selected}), 'package_receipts': {}}
    canonical = [canonical_package(p, prefix) for p in packages]
    require(len(set(canonical)) == len(packages), 'canonical package collision')
    persist_status(recorder, status)
    outputs, codes, local_errors = [], [], []
    for package in sorted(packages):
        result = recorder.capture(command(package, selected), cwd=root, env=recorder.env,
                                  text=True, encoding='utf-8', capture_output=True)
        outputs.append(result.stdout)
        codes.append(result.returncode)
        status['partition']['package_receipts'][package] = '%03d' % recorder.sequence
        try:
            package_result(result.stdout, package, selected, roots)
        except (RuntimeError, ValueError) as exc:
            local_errors.append(str(exc))
        status['package_errors'] = local_errors[:]
        status['tests'] = validate_tests('\n'.join(outputs), selected, packages, allow_empty=True,
                                         root_packages={p for p, _ in roots})
        status['go_returncodes'] = codes[:]
        persist_status(recorder, status)
    status['partition']['post_execution_go_sources'] = go_inventory(recorder.directory)
    persist_status(recorder, status)
    require(all(code == 0 for code in codes) and not local_errors and not status['tests']['errors'],
            'all tests required; partition failed: ' + json.dumps(status['tests']))


def load(path):
    from check_native_contracts import unique_object
    return json.loads(path.read_text(encoding='utf-8'), object_pairs_hook=unique_object)


def validate_timing(value, extra=()):
    """Completed observation shape, never a speed/deadline acceptance threshold."""
    require(isinstance(value, dict) and set(value) ==
            {'version', 'start_utc', 'end_utc', 'elapsed_ns'} | set(extra), 'invalid timing fields')
    require(type(value['version']) is int and value['version'] == 1, 'invalid timing version')
    require(type(value['elapsed_ns']) is int and value['elapsed_ns'] >= 0, 'invalid elapsed nanoseconds')
    for key in ('start_utc', 'end_utc'):
        label = value[key]
        require(isinstance(label, str) and re.fullmatch(r'\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{6}Z', label),
                'invalid UTC timing label')
        try:
            datetime.strptime(label, '%Y-%m-%dT%H:%M:%S.%fZ')
        except ValueError as exc:
            raise RuntimeError('invalid UTC timing label') from exc
    # Do not compare UTC order or subtract labels: wall time can move backwards.


def validate_stage_timings(value):
    require(isinstance(value, dict) and set(value) == {'version', 'stages'}
            and type(value['version']) is int and value['version'] == 1
            and isinstance(value['stages'], dict), 'invalid stage timing metadata')
    seen = {}
    for name, timing in value['stages'].items():
        require(isinstance(name, str) and re.fullmatch(r'[a-z][a-z0-9-]*', name), 'invalid timing stage name')
        validate_timing(timing, ('parent', 'kind', 'status'))
        require(timing['kind'] in ('stage', 'phase') and timing['status'] == 'completed', 'unfinished timing stage')
        parent = timing['parent']
        require(parent is None or (isinstance(parent, str) and parent in seen and seen[parent]['kind'] == 'stage'),
                'invalid timing parent')
        seen[name] = timing


def receipt(directory, stem, argv=None):
    require(isinstance(stem, str) and re.fullmatch(r'[0-9]{3,}', stem), 'invalid receipt reference')
    record = load(directory / (stem + '.json'))
    require(set(record) == {'argv', 'cwd', 'status', 'returncode', 'timing'}
            and record['status'] == 'completed' and type(record['returncode']) is int and record['returncode'] == 0,
            'incomplete or failed command receipt')
    validate_timing(record['timing'], ('stage',))
    require(record['timing']['stage'] is None or (isinstance(record['timing']['stage'], str)
            and re.fullmatch(r'[a-z][a-z0-9-]*', record['timing']['stage'])), 'invalid command timing stage')
    require(isinstance(record['argv'], list) and record['argv']
            and all(isinstance(a, str) and a for a in record['argv']), 'malformed command argv')
    native_path(record['cwd'])
    require(argv is None or record['argv'] == argv, 'command receipt argv mismatch')
    for suffix in ('.json', '.stdout', '.stderr'):
        require((directory / (stem + suffix)).is_file() and not (directory / (stem + suffix)).is_symlink(),
                'missing or linked command evidence')
    return record, (directory / (stem + '.stdout')).read_text(encoding='utf-8')


def pairs(value):
    require(isinstance(value, list) and all(isinstance(row, list) and len(row) == 2
            and all(isinstance(s, str) and s for s in row) for row in value), 'invalid root manifest')
    result = {tuple(row) for row in value}
    require(len(result) == len(value), 'duplicate manifest root')
    return result


def expect_command(record, argv, paths=()):
    actual, expected = record['argv'][:], argv[:]
    require(len(actual) == len(expected), 'command argument count mismatch')
    for i in paths:
        actual[i], expected[i] = native_path(actual[i]), native_path(expected[i])
    require(actual == expected, 'command receipt argv mismatch: ' + repr(record['argv']))


def verify_commands(directory, status, sources, packages, selected, revision, *, preparation=False, binary_file=None):
    """Fixed runner sequence, not a scheduler: every numbered file has one owner."""
    from check_native_contracts import OFFLINE, GOPLS_VERSION, json_stream, unique_object
    archive, root = status['include_untracked_go'], native_path(status['source_root'])
    python = native_path(status['python_executable'])
    provider = status['provider']; provider_path = native_path(provider['path'])
    binary = native_path(status['binary'])
    refs = status['prerequisite_receipts']
    stages = [('git-version', ['git', '--version'], ())]
    if not archive:
        stages += [('git-revision', ['git', 'rev-parse', 'HEAD'], ()),
                   ('git-status', ['git', 'status', '--porcelain=v1', '--untracked-files=all'], ()),
                   ('git-diff', ['git', 'diff', '--binary', 'HEAD'], ()),
                   ('git-files', ['git', 'ls-files', '-z'], ())]
    guard = ['go', 'run', './scripts/platformguard', root]
    if archive: guard += [root + '/' + p for p in sorted(sources) if p.endswith('.go')]
    stages += [('python-identity', [python, '-c', PYTHON_IDENTITY], (0,)),
               ('provider-version', [provider_path, 'version'], (0,)),
               ('go-env', ['go', 'env', '-json', *GO_KEYS], ()),
               ('dependencies', ['go', 'list', '-deps', '-test', '-json', './...'], ()),
               ('platformguard', guard, tuple(range(3, len(guard)))),
               ('binary-env', ['go', 'env', '-json', *BINARY_KEYS], ()),
               ('build', ['go', 'build', '-o', binary, './cmd/lsp-trace'], (3,))]
    require(set(refs) == {label for label, _, _ in stages}, 'missing or unknown prerequisite reference')
    ordered = [(refs[label], label, argv, paths) for label, argv, paths in stages]
    py = status['python_receipts']
    require(set(py) == {'python-scripts', 'python-e2e-support', 'python-workflow'}, 'missing Python receipts')
    for label, folder in (('python-scripts', 'scripts'), ('python-e2e-support', 'tests/e2e')):
        ordered.append((py[label], label, [python, '-m', 'unittest', 'discover', '-s', folder, '-p', 'test_*.py', '-v'], (0,)))
    ordered += [(py['python-workflow'], 'python-workflow', [python, root + '/tests/e2e/workflow_cli.py'], (0, 1)),
                (status['package_discovery_receipt'], 'packages', ['go', 'list', '-json', './...'], ()),
                (status['root_discovery_receipt'], 'roots', ['go', 'test', '-list', '.', '-json', './...'], ())]
    if not preparation:
        ordered += [(status['partition']['package_receipts'][p], p, command(p, selected), ()) for p in sorted(packages)]
    stems = ['%03d' % i for i in range(1, len(ordered) + 1)]
    require([stem for stem, _, _, _ in ordered] == stems, 'missing, duplicate or out-of-order command receipt')
    numbered = {p.name for p in directory.iterdir() if re.match(r'^\d', p.name)}
    require(numbered == {stem + ext for stem in stems for ext in ('.json', '.stdout', '.stderr')},
            'unaccounted or missing numbered command evidence')
    outputs = {}
    for stem, label, argv, paths in ordered:
        record, output = receipt(directory, stem)
        stage = record['timing']['stage']
        require(stage is None or (stage in status['timing']['stages']
                and status['timing']['stages'][stage]['kind'] == 'stage'), 'unknown command timing stage')
        require(native_path(record['cwd']) == root, 'wrong command working directory')
        expect_command(record, argv, paths)
        outputs[label] = output
    def object_output(label):
        return json.loads(outputs[label], object_pairs_hook=unique_object)
    require(outputs['git-version'].startswith('git version '), 'invalid Git version evidence')
    if not archive:
        require(outputs['git-revision'].strip() == revision and outputs['git-status'] == outputs['git-diff'] == '',
                'Git source custody mismatch')
        listed = outputs['git-files'].split('\0')
        require(listed[-1] == '' and len(listed[:-1]) == len(set(listed[:-1]))
                and set(listed[:-1]) == set(sources), 'tracked source enumeration mismatch')
    identity = object_output('python-identity')
    require(set(identity) == {'executable', 'version'} and native_path(identity['executable']) == python
            and identity['version'] == status['python'], 'Python interpreter identity mismatch')
    require(outputs['provider-version'].strip() == provider['version'] == GOPLS_VERSION
            and re.fullmatch(r'[0-9a-f]{64}', provider['sha256']), 'provider evidence mismatch')
    go = object_output('go-env')
    require(go == status['go'] and set(go) == set(GO_KEYS) and go['GOVERSION'] == 'go1.27.4'
            and go['GOOS'] == go['GOHOSTOS'] and go['GOARCH'] == go['GOHOSTARCH']
            and native_path(go['GOMOD']) == root + '/go.mod', 'native Go environment mismatch')
    require(object_output('binary-env') == {k: go[k] for k in BINARY_KEYS}, 'binary resolver environment mismatch')
    require('/' not in go['GOEXE'] and '\\' not in go['GOEXE']
            and binary == root + '/evidence/lsp-trace' + go['GOEXE'], 'binary build path mismatch')
    require(status['offline'] == OFFLINE, 'offline execution configuration mismatch')
    main_seen = False
    for item in json_stream(outputs['dependencies']):
        require(not item.get('Error') and not item.get('DepsErrors') and not item.get('Module', {}).get('Replace'),
                'invalid dependency evidence')
        name = item.get('ImportPath', '')
        if name == 'lsp-trace' or name.startswith('lsp-trace/'):
            main_seen = True
            under(item['Dir'], root)
            module = item['Module']
            require(module.get('Main') is True and native_path(module['Dir']) == root, 'wrong dependency source custody')
    require(main_seen, 'missing candidate dependency evidence')
    require(digest(binary_file or directory / 'native-binary') == status['binary_sha256'], 'native binary digest mismatch')
    return outputs


def verify_generated(directory, status, records, sources):
    part, root = status['partition'], native_path(status['source_root'])
    prefix = part['generated_prefix']
    require(re.fullmatch(r'lsp-trace/evidence/native/run-[A-Za-z0-9_-]+', prefix), 'invalid generated prefix')
    evidence_relative = prefix.removeprefix('lsp-trace/')
    require(native_path(status['evidence']) == root + '/' + evidence_relative, 'evidence directory identity mismatch')
    snapshot = directory / SNAPSHOT
    require(snapshot.is_dir() and not snapshot.is_symlink(), 'missing discovery snapshot')
    snapshots = {p.relative_to(snapshot).as_posix(): digest(p) for p in snapshot.rglob('*') if p.is_file()}
    require(all(p.endswith('.go') for p in snapshots), 'unexpected discovery snapshot file')
    manifest = valid_manifest(part['generated_go_sources'])
    require(snapshots == manifest == status['generated_discovery_sources'], 'discovery snapshot manifest mismatch')
    verify_package_sources(records, sources, root, evidence_relative, snapshots)
    final = go_inventory(directory)
    require(final == valid_manifest(part['post_execution_go_sources']), 'final generated Go source mismatch')
    require(all(final.get(p) == h for p, h in snapshots.items()), 'discovery generated source changed')
    return manifest


def verify_package_sources(records, sources, root, evidence_relative, snapshots):
    """Same source-file custody for preparation and both worker formats."""
    listed = set()
    for item in records:
        require(not item.get('Error') and not item.get('DepsErrors'), 'invalid package discovery evidence')
        relative_dir = under(item['Dir'], root)
        if relative_dir: relative_name(relative_dir)
        require(item['ImportPath'] == 'lsp-trace' + ('/' + relative_dir if relative_dir else ''), 'package path identity mismatch')
        generated = relative_dir == evidence_relative or relative_dir.startswith(evidence_relative + '/')
        require(any(item.get(k) for k in ('GoFiles', 'CgoFiles', 'TestGoFiles', 'XTestGoFiles')),
                'package discovery has no active Go source files')
        for field in ('GoFiles', 'CgoFiles', 'TestGoFiles', 'XTestGoFiles', 'IgnoredGoFiles'):
            for filename in item.get(field, []):
                relative_name(filename)
                require('/' not in filename, 'nonlocal package source filename')
                source = relative_dir + '/' + filename if relative_dir else filename
                if generated:
                    listed.add(source[len(evidence_relative):].lstrip('/'))
                else:
                    require(source in sources and source.endswith('.go'), 'package source missing from expected candidate')
    require(listed == set(snapshots), 'generated package file inventory differs from discovery snapshot')


def verify_worker(directory, count, revision, allow_archive, expected):
    from check_native_contracts import discover_tests, json_stream, validate_tests, validate_native_fixture
    status = load(directory / 'status.json')
    validate_stage_timings(status.get('timing'))
    require(status.get('mode', 'all-tests-required') == 'all-tests-required', 'not a legacy worker receipt')
    archive = status.get('include_untracked_go')
    require(type(archive) is bool and archive == allow_archive, 'source custody mode mismatch')
    require(status.get('status') == ('all-tests-passed-untracked-source' if archive else 'passed'), 'worker did not pass')
    require(status.get('revision') == revision and (archive or status.get('worktree_status') == ''), 'source revision mismatch')
    sources = valid_manifest(status['candidate_sources'])
    require(sources == expected, 'worker source differs from independent expected bytes')
    require(valid_manifest(status['source_sha256']) == {p: h for p, h in expected.items() if p.endswith('.go')},
            'Go source view mismatch')
    require(valid_manifest(status['qualification_files']) == qualification_view(expected), 'qualification source view mismatch')
    go, part = status['go'], status['partition']
    require(type(part['version']) is int and part['version'] == 2 and type(part['count']) is int
            and part['count'] == count, 'partition version/count mismatch')
    index = part['index']
    require(type(index) is int and 0 <= index < count, 'invalid shard index')
    _, package_text = receipt(directory, status['package_discovery_receipt'], ['go', 'list', '-json', './...'])
    records = json_stream(package_text)
    packages = {r['ImportPath'] for r in records}
    require(len(records) == len(packages) and sorted(packages) == status['discovered_packages'], 'package discovery mismatch')
    _, discovery = receipt(directory, status['root_discovery_receipt'], ['go', 'test', '-list', '.', '-json', './...'])
    roots = discover_tests(packages, discovery)
    require(roots == pairs(status['discovered_roots']), 'root discovery mismatch')
    selected = pairs(part['selected_roots'])
    require(selected == selection(roots, index, count), 'selection mismatch')
    require(part['build_only_packages'] == sorted(packages - {p for p, _ in selected}), 'build-only mismatch')
    require(set(part['package_receipts']) == packages, 'missing package build coverage')
    outputs = verify_commands(directory, status, expected, packages, selected, revision)
    for package in sorted(packages):
        package_result(outputs[package], package, selected, roots)
    tests = validate_tests('\n'.join(outputs[p] for p in sorted(packages)), selected, packages,
                           allow_empty=True, root_packages={p for p, _ in roots})
    require(not tests['errors'] and not status['package_errors'], 'invalid completion stream')
    require(json.loads(json.dumps(tests)) == status['tests'], 'completion summary mismatch')
    require(status.get('go_returncodes') == [0] * len(packages), 'package exit summary mismatch')
    phases = {'platformguard', 'native-fixture', 'python-scripts', 'python-e2e-support', 'python-workflow'}
    require(set(status['phases']) == phases and all(v == 'passed' for v in status['phases'].values()), 'missing required phase')
    for label in ('python-scripts', 'python-e2e-support'):
        stem = status['python_receipts'][label]
        summary = outputs[label] + (directory / (stem + '.stderr')).read_text(encoding='utf-8')
        counts = re.findall(r'^Ran (\d+) tests? in ', summary, re.MULTILINE)
        require(len(counts) == 1 and int(counts[0]) > 0 and status['python_test_counts'][label] == int(counts[0])
                and re.search(r'^OK\s*$', summary, re.MULTILINE) and not re.search(r'^OK \(', summary, re.MULTILINE),
                'invalid Python completion')
    require(validate_native_fixture(directory / 'native-root.json', status['binary_sha256']) == status['native_fixture'],
            'native fixture summary mismatch')
    generated = verify_generated(directory, status, records, expected)
    canonical = {p: canonical_package(p, part['generated_prefix']) for p in packages}
    require(len(set(canonical.values())) == len(packages), 'canonical package collision')
    identity = {'revision': revision, 'archive': archive, 'sources': sources,
                'generated_go_sources': generated, 'arch': go['GOARCH'], 'version': go['GOVERSION'],
                'packages': sorted(canonical.values()), 'roots': sorted((canonical[p], n) for p, n in roots)}
    return go['GOOS'], index, identity, {(canonical[p], n) for p, n in selected}, tests


def aggregate(directory, count, platforms, revision, allow_archive=False, *, expected_root=None, checkout=None,
              format='legacy', approvals=None):
    from check_native_contracts import ROOT
    require(format in ('legacy', 'prepared-v1', 'prepared-local-v1'), 'unsupported aggregate format')
    if format != 'legacy':
        from native_preparation import aggregate_prepared
        return aggregate_prepared(directory, count, platforms, revision, allow_archive,
                                  expected_root=expected_root, checkout=checkout or ROOT,
                                  approvals=approvals, local=format == 'prepared-local-v1')
    require(approvals is None, 'legacy aggregate cannot consume preparation approvals')
    require(type(count) is int and count > 0 and platforms and len(set(platforms)) == len(platforms), 'invalid aggregate expectations')
    if expected_root is not None:
        require(not Path(expected_root).resolve().is_relative_to(directory.resolve()), 'expected source must be independent of artifacts')
    expected, binding = expected_sources(checkout or ROOT, revision, expected_root, allow_archive)
    groups = {platform: {} for platform in platforms}
    for path in sorted(directory.rglob('status.json')):
        if not path.parent.name.startswith('run-'):
            continue
        platform, index, identity, selected, tests = verify_worker(path.parent, count, revision, allow_archive, expected)
        require(platform in groups, 'unexpected platform')
        require(index not in groups[platform], 'duplicate shard index')
        groups[platform][index] = (identity, selected, tests)
    result = {}
    for platform, workers in groups.items():
        require(set(workers) == set(range(count)), 'missing shard: ' + platform)
        identity, union, descendants = workers[0][0], set(), 0
        for current, selected, tests in workers.values():
            require(current == identity, 'mismatched shard catalog/source: ' + platform)
            require(not union & selected, 'duplicate root ownership')
            union.update(selected)
            descendants += tests['subtest_counts']['pass']
        require(union == {tuple(pair) for pair in identity['roots']}, 'incomplete root union')
        result[platform] = {'shards': count, 'roots': len(union), 'descendants': descendants,
                            'packages_built_per_shard': len(identity['packages']),
                            'selected_counts': [len(workers[i][1]) for i in range(count)],
                            'source_identity_sha256': hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest(),
                            'roots_manifest': sorted(union)}
    return {'status': 'all-native-shards-passed' if not allow_archive else 'local-archive-shards-passed',
            'revision': revision, 'expected_source': binding, 'platforms': result}
