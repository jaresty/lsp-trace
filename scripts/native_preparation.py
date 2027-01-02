"""Version-one immutable preparation sharing and strict raw topology verification.

Only declared immutable files travel. Raw paths are never rewritten. Observed
ChildRecorder receipts are bound; workflow_readable's unrecorded bridge processes
are NOT claimed as full process coverage. Artifact approval is an external input.
"""
from pathlib import Path, PureWindowsPath
import hashlib
import io
import json
import os
import re
import stat
import sys
import tarfile
import tempfile

import native_partition as part

SCHEMA = 'native-preparation/v1'
LIMIT = 128 * 1024 * 1024
PHASES = {'platformguard', 'native-fixture', 'python-scripts', 'python-e2e-support', 'python-workflow'}
STAGES = {'preparation', 'source-enumeration', 'source-hash', 'dependency-validation',
          'python-checks', 'fixture-validation', 'generated-snapshot', 'discovery',
          'package-discovery-validation', 'root-discovery-validation'}
COVERAGE = 'observed-ChildRecorder-only; unrecorded workflow_readable bridge processes excluded'
require = part.require


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def decode(raw):
    from check_native_contracts import unique_object
    return json.loads(raw, object_pairs_hook=unique_object)


def name(value):
    part.relative_name(value)
    require(not PureWindowsPath(value).drive, 'Windows drive/UNC path')
    for component in value.split('/'):
        require(not component.endswith((' ', '.')) and not re.match(
            r'(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)', component), 'nonportable payload path')
    return value


def allowed(value):
    name(value)
    return (value in ('catalog.json', 'runtime/lsp-trace', 'runtime/lsp-trace.exe',
                      'fixture/native-root.json', 'fixture/native-root.receipt.json', 'raw/status.json',
                      'raw/workflow/workflow-cli.txt')
            or bool(re.fullmatch(r'generated/.+\.go', value))
            or bool(re.fullmatch(r'raw/[0-9]{3,}\.(json|stdout|stderr)', value))
            or bool(re.fullmatch(r'raw/workflow/(cli|actor-(author|reviewer|group-author|group-reviewer))-[A-Za-z0-9_-]+/[0-9]{3,}\.(json|stdout|stderr|stdin)', value)))


def check_entries(entries):
    require(entries and len(entries) < 20000, 'empty or excessive artifact')
    seen = set()
    for path, meta in entries.items():
        require(allowed(path), 'undeclared payload class: ' + path)
        folded = path.casefold()
        require(folded not in seen and not any(folded.startswith(p + '/') or p.startswith(folded + '/')
                                             for p in seen), 'payload path collision')
        seen.add(folded)
        require(set(meta) == {'sha256', 'size', 'mode'} and type(meta['size']) is int
                and meta['size'] >= 0 and re.fullmatch('[0-9a-f]{64}', meta['sha256'])
                and type(meta['mode']) is int and meta['mode'] == (0o755 if path.startswith('runtime/') else 0o644),
                'invalid payload metadata')
    require(sum(m['size'] for m in entries.values()) <= LIMIT, 'artifact too large')


def unpack(archive, approved, destination):
    """Check the entire archive before creating any destination file; no extractall."""
    require(re.fullmatch('[0-9a-f]{64}', approved or ''), 'approved artifact digest required')
    require(archive.is_file() and not archive.is_symlink() and archive.stat().st_size <= LIMIT,
            'invalid artifact file')
    raw = archive.read_bytes()
    require(sha(raw) == approved, 'approved artifact digest mismatch')
    with tarfile.open(fileobj=io.BytesIO(raw), mode='r:') as tar:
        members = tar.getmembers()
        require(len(members) < 20000 and all(m.isfile() and not m.pax_headers for m in members),
                'nonregular archive entry')
        require(len({m.name for m in members}) == len(members), 'duplicate archive entry')
        require(all(m.size >= 0 for m in members) and sum(m.size for m in members) <= LIMIT,
                'archive size limit')
        table = {m.name: m for m in members}
        require('manifest.json' in table and table['manifest.json'].mode == 0o644, 'missing artifact manifest')
        manifest = decode(tar.extractfile(table['manifest.json']).read())
        require(set(manifest) == {'schema', 'files'} and manifest['schema'] == SCHEMA, 'artifact schema mismatch')
        entries = manifest['files']
        check_entries(entries)
        require(set(table) == set(entries) | {'manifest.json'}, 'artifact inventory mismatch')
        data = {}
        for path, meta in entries.items():
            member = table[path]
            require(member.size == meta['size'] and member.mode == meta['mode'], 'payload size/mode mismatch')
            data[path] = tar.extractfile(member).read()
            require(sha(data[path]) == meta['sha256'], 'payload digest mismatch')
    destination = Path(destination).absolute()
    require(not destination.exists() and not destination.is_symlink(), 'artifact destination must be new')
    require(all(not p.is_symlink() for p in destination.parents), 'destination symlink escape')
    destination.mkdir()
    for path, payload in data.items():
        target = destination / path
        target.parent.mkdir(parents=True, exist_ok=True)
        with target.open('xb') as output:
            output.write(payload)
        target.chmod(entries[path]['mode'])
    return manifest


def nested(raw, status):
    """Bind all observed recorder streams and actor parent-output references.

    No invented owner for bridge subprocesses; no traversal of original paths.
    """
    root = raw / 'workflow'
    directories = sorted(p for p in root.iterdir() if p.is_dir())
    cli = [p for p in directories if p.name.startswith('cli-')]
    require(len(cli) == 1, 'exactly one workflow recorder required')
    refs, actors = set(), set(directories) - set(cli)
    oldroot = part.native_path(status['evidence']) + '/workflow'
    binary, python = part.native_path(status['binary']), part.native_path(status['python_executable'])
    expected_cwd = None
    inventory = []
    for directory in [cli[0], *sorted(actors)]:
        records = sorted(directory.glob('*.json'))
        require(records and [p.stem for p in records] == ['%03d' % i for i in range(1, len(records)+1)],
                'missing or out-of-order nested receipt')
        owned, pids = set(), set()
        for path in records:
            r = part.load(path)
            require(set(r) == {'version', 'argv', 'cwd', 'pid', 'returncode', 'expected_success', 'stdin_present'}
                    and type(r['version']) is int and r['version'] == 1
                    and type(r['pid']) is int and r['pid'] > 0
                    and type(r['expected_success']) is bool and type(r['stdin_present']) is bool
                    and type(r['returncode']) is int and r['returncode'] >= 0
                    and (r['returncode'] == 0) == r['expected_success'], 'unexpected nested outcome/schema')
            argv = r['argv']
            require(isinstance(argv, list) and argv and all(isinstance(a, str) and a for a in argv), 'bad nested argv')
            cwd = part.native_path(r['cwd'])
            relative = part.under(cwd, oldroot)
            require('/' not in relative and relative.startswith('lsp-minimal-live-'), 'bad nested cwd')
            if expected_cwd is None: expected_cwd = cwd
            require(cwd == expected_cwd, 'nested cwd changed')
            pids.add(r['pid'])
            for suffix in ('.json', '.stdout', '.stderr', *(['.stdin'] if r['stdin_present'] else [])):
                stream = path.with_suffix(suffix)
                part.digest(stream)
                owned.add(stream.name)
                inventory.append(stream.relative_to(raw).as_posix())
            executable = part.native_path(argv[0])
            actor_call = len(argv) > 1 and argv[1].replace('\\', '/').endswith('/workflow_actor.py')
            if actor_call:
                require(directory == cli[0] and len(argv) == 8 and executable == python
                        and part.native_path(argv[1]) == part.native_path(status['source_root']) + '/tests/e2e/workflow_actor.py'
                        and part.native_path(argv[2]) == binary and r['expected_success'], 'bad actor invocation')
                value = part.load(path.with_suffix('.stdout'))
                target = part.under(value['Evidence']['RawReceipts'], oldroot)
                require('/' not in target, 'actor reference escapes recorder root')
                child = root / target
                require(child in actors and child not in refs and child.name.startswith('actor-' + argv[6] + '-'),
                        'missing, duplicate or wrong actor reference')
                refs.add(child)
            else:
                # Producer GOOS is checked by preflight / verify_commands, not the reviewer host.
                # Fold only this closed name class; bound Python/binary paths remain exact.
                basename = executable.rsplit('/',1)[-1]
                if status['go']['GOOS'] == 'windows': basename = basename.lower()
                require(executable == binary or (directory == cli[0] and basename in ('git','git.exe')),
                        'unknown nested executable/interpreter')
        require(len(pids) == 1, 'recorder writer changed')
        require({p.name for p in directory.iterdir()} == owned, 'orphan or missing nested stream')
    require(refs == actors, 'orphan actor recorder')
    log = (root / 'workflow-cli.txt').read_text(encoding='utf-8')
    require('PASS ' in log and not re.search(r'^FAIL ', log, re.M), 'workflow terminal log failed')
    return {'coverage': COVERAGE, 'files': sorted(inventory), 'actor_references': sorted(p.name for p in refs)}


def verify_preparation(payload, expected_sources=None):
    import check_native_contracts as native
    catalog = part.load(payload / 'catalog.json')
    require(set(catalog) == {'schema', 'observed_receipts'} and catalog['schema'] == SCHEMA, 'catalog schema mismatch')
    raw = payload / 'raw'
    status = part.load(raw / 'status.json')
    identity = status.get('preparation')
    require(isinstance(identity, dict) and set(identity) == {'version', 'partitions', 'generated_prefix'}
            and type(identity['version']) is int and identity['version'] == 1
            and type(identity['partitions']) is int and identity['partitions'] == 8
            and status['status'] == 'preparation-passed', 'preparation unfinished/schema mismatch')
    part.validate_stage_timings(status['timing'])
    require(set(status['timing']['stages']) == STAGES, 'missing preparation stage')
    for label, timing in status['timing']['stages'].items():
        parent = ('preparation' if label in ('source-enumeration', 'source-hash', 'dependency-validation')
                  else 'discovery' if label in ('package-discovery-validation', 'root-discovery-validation') else None)
        kind = 'stage' if label in ('preparation', 'python-checks', 'discovery') else 'phase'
        require(timing['parent'] == parent and timing['kind'] == kind, 'wrong preparation stage parent/kind')
    require(type(status['include_untracked_go']) is bool and status['mode'] == 'all-tests-required',
            'preparation source custody/mode mismatch')
    require(set(status['phases']) == PHASES and all(v == 'passed' for v in status['phases'].values()),
            'missing preparation phase')
    sources = part.valid_manifest(status['candidate_sources'])
    require(expected_sources is None or sources == expected_sources, 'preparation source mismatch')
    require(status['source_sha256'] == {p:h for p,h in sources.items() if p.endswith('.go')}
            and status['qualification_files'] == part.qualification_view(sources), 'preparation source views mismatch')
    binary = payload / 'runtime' / ('lsp-trace' + status['go']['GOEXE'])
    outputs = part.verify_commands(raw, status, sources, set(), set(), status.get('revision'),
                                   preparation=True, binary_file=binary)
    for label in ('python-scripts', 'python-e2e-support'):
        summary = outputs[label] + (raw / (status['python_receipts'][label] + '.stderr')).read_text(encoding='utf-8')
        counts = re.findall(r'^Ran (\d+) tests? in ', summary, re.M)
        require(len(counts) == 1 and int(counts[0]) > 0
                and type(status['python_test_counts'][label]) is int
                and int(counts[0]) == status['python_test_counts'][label]
                and re.search(r'^OK\s*$', summary, re.M) and not re.search(r'^OK \(', summary, re.M),
                'invalid Python preparation completion')
    require(all(type(status['native_fixture'].get(key)) is int for key in ('section_bytes', 'native_bytes')),
            'invalid native fixture numeric identity')
    require(native.validate_native_fixture(payload / 'fixture/native-root.json', status['binary_sha256'])
            == status['native_fixture'], 'fixture summary mismatch')
    records = native.json_stream(outputs['packages'])
    packages = {r['ImportPath'] for r in records}
    roots = native.discover_tests(packages, outputs['roots'])
    require(len(records) == len(packages) and sorted(packages) == status['discovered_packages']
            and roots == part.pairs(status['discovered_roots']), 'preparation discovery mismatch')
    generated = payload / 'generated'
    manifest = {p.relative_to(generated).as_posix(): part.digest(p) for p in generated.rglob('*') if p.is_file()}
    require(manifest == status['generated_discovery_sources'], 'generated source mismatch')
    prefix = status['preparation']['generated_prefix']
    require(re.fullmatch(r'lsp-trace/evidence/native/run-[A-Za-z0-9_-]+', prefix)
            and part.native_path(status['evidence']) == part.native_path(status['source_root']) + '/' + prefix.removeprefix('lsp-trace/'),
            'generated prefix mismatch')
    part.verify_package_sources(records, sources, part.native_path(status['source_root']),
                                prefix.removeprefix('lsp-trace/'), manifest)
    for refs, stage in ((status['prerequisite_receipts'], 'preparation'), (status['python_receipts'], 'python-checks'),
                        ({'packages':status['package_discovery_receipt'], 'roots':status['root_discovery_receipt']}, 'discovery')):
        for stem in refs.values():
            record, _ = part.receipt(raw, stem)
            require(record['timing']['stage'] == stage, 'wrong preparation command stage')
    require(nested(raw, status) == catalog['observed_receipts'], 'nested reference inventory mismatch')
    return status


def seal_preparation(evidence, status, archive):
    import check_native_contracts as native
    archive = archive.absolute()
    require(not archive.exists() and not archive.is_symlink(), 'preparation output exists')
    # Select exact immutable classes, not recursive runtime directories.
    files = {'raw/status.json': evidence / 'status.json',
             'runtime/lsp-trace' + status['go']['GOEXE']: Path(status['binary']),
             'fixture/native-root.json': evidence / 'native-root.json',
             'fixture/native-root.receipt.json': evidence / 'native-root.receipt.json',
             'raw/workflow/workflow-cli.txt': evidence / 'workflow/workflow-cli.txt'}
    for p in evidence.iterdir():
        if re.fullmatch(r'[0-9]{3,}\.(json|stdout|stderr)', p.name): files['raw/' + p.name] = p
    binding = nested(evidence, status)
    for path in binding['files']: files['raw/' + path] = evidence / path
    for path in status['generated_discovery_sources']:
        files['generated/' + path] = evidence / part.SNAPSHOT / name(path)
    data = {n: p.read_bytes() for n,p in files.items() if part.digest(p)}
    data['catalog.json'] = json.dumps({'schema': SCHEMA, 'observed_receipts': binding}, sort_keys=True).encode()
    entries = {n: {'sha256':sha(b), 'size':len(b), 'mode':0o755 if n.startswith('runtime/') else 0o644}
               for n,b in data.items()}
    check_entries(entries)
    data['manifest.json'] = json.dumps({'schema': SCHEMA, 'files':entries}, sort_keys=True).encode()
    with tempfile.TemporaryDirectory(prefix='seal-', dir=archive.parent) as temporary:
        candidate = Path(temporary) / 'candidate.tar'
        with tarfile.open(candidate, 'w', format=tarfile.USTAR_FORMAT) as tar:
            for n,b in sorted(data.items()):
                info = tarfile.TarInfo(n); info.size = len(b)
                info.mode = entries[n]['mode'] if n in entries else 0o644
                tar.addfile(info, io.BytesIO(b))
        digest = part.digest(candidate)
        restored = Path(temporary) / 'admitted'
        unpack(candidate, digest, restored)
        verify_preparation(restored, status['candidate_sources'])
        os.replace(candidate, archive)
    native.atomic_json(archive.with_suffix(archive.suffix + '.receipt.json'),
                       {'schema': SCHEMA, 'sha256': digest, 'producer_evidence':str(evidence),
                        'status':'sealed', 'coverage': COVERAGE})


def canonical(packages, roots, prefix):
    mapping = {p:part.canonical_package(p,prefix) for p in packages}
    require(len(set(mapping.values())) == len(mapping), 'package mapping collision')
    return sorted(mapping.values()), sorted((mapping[p],n) for p,n in roots)


def check_identity(prep, sources, go, python_version, provider_version, provider_sha256):
    require(prep['candidate_sources'] == sources, 'preparation source mismatch')
    require({k:v for k,v in go.items() if k != 'GOMOD'} ==
            {k:v for k,v in prep['go'].items() if k != 'GOMOD'}
            and go['GOOS'] == go['GOHOSTOS'] and go['GOARCH'] == go['GOHOSTARCH'],
            'worker Go/OS/architecture mismatch')
    require(python_version == prep['python'], 'worker Python identity mismatch')
    require(provider_version == prep['provider']['version'] and provider_sha256 == prep['provider']['sha256'],
            'worker provider identity mismatch')


def run_worker(args):
    import check_native_contracts as native
    root, evidence = native.ROOT, native.new_evidence()
    env = os.environ.copy(); env.pop('GORACE',None); env.update(native.OFFLINE)
    recorder = native.Recorder(evidence,env)
    status = {'status':'started', 'mode':'prepared-worker/v1', 'evidence':str(evidence),
              'source_root':str(root), 'phases':{}, 'prepared_sha256':args.prepared_sha256,
              'prepared_artifact':str(args.prepared_artifact.resolve()), 'include_untracked_go':args.include_untracked_go,
              'python':sys.version, 'python_executable':sys.executable, 'offline':native.OFFLINE,
              'prerequisite_receipts':{}}
    def preflight(label, command):
        output = recorder.command(command)
        status['prerequisite_receipts'][label] = '%03d' % recorder.sequence
        return output
    primary = None
    native.persist_status(recorder,status)
    try:
        with recorder.stage(status,'artifact-admission'):
            payload = evidence.parent / ('_prepared-' + evidence.name)
            status['prepared_payload'] = str(payload)
            admitted = unpack(args.prepared_artifact, args.prepared_sha256, payload)
            tracked = None
            if not args.include_untracked_go:
                status['worktree_status'] = preflight('git-status', ['git','status','--porcelain=v1','--untracked-files=all'])
                require(status['worktree_status'] == '',
                        'worker checkout not clean')
                tracked = preflight('git-files', ['git','ls-files','-z']).split('\0')
            sources = part.source_manifest(root,tracked)
            prep = verify_preparation(payload,sources)
            require(args.include_untracked_go == prep['include_untracked_go'], 'source custody mode mismatch')
            if not args.include_untracked_go:
                status['revision'] = preflight('git-revision', ['git','rev-parse','HEAD']).strip()
                require(status['revision'] == prep['revision'], 'worker revision mismatch')
            go = decode(preflight('go-env', ['go','env','-json',*part.GO_KEYS]))
            require(Path(go['GOMOD']).resolve() == root / 'go.mod' and
                    {k:v for k,v in go.items() if k != 'GOMOD'} == {k:v for k,v in prep['go'].items() if k != 'GOMOD'},
                    'worker Go/OS/architecture mismatch')
            identity = decode(preflight('python-identity', [sys.executable,'-c',part.PYTHON_IDENTITY]))
            require(identity == {'executable':sys.executable,'version':sys.version} and sys.version == prep['python'],
                    'worker Python identity mismatch')
            provider = native.provider_path(env)
            provider_version = preflight('provider-version', [provider,'version']).strip()
            check_identity(prep,sources,go,sys.version,provider_version,part.digest(Path(provider)))
            env['MINIMAL_LIVE_GOPLS'] = provider
            binary = payload / 'runtime' / ('lsp-trace' + go['GOEXE'])
            env['MINIMAL_CLI_BINARY'] = env['TRIAGE_REVIEW_BINARY'] = str(binary)
            env['LSP_TRACE_READABLE_INPUT'] = str(payload / 'fixture/native-root.json')
            env['MINIMAL_EVIDENCE_DIR'] = str(evidence / 'workflow')
            for path in prep['generated_discovery_sources']:
                target = evidence / name(path)
                target.parent.mkdir(parents=True,exist_ok=True)
                target.write_bytes((payload / 'generated' / path).read_bytes())
            status['generated_discovery_sources'] = part.snapshot_generated(evidence)
            require(status['generated_discovery_sources'] == prep['generated_discovery_sources'], 'worker snapshot mismatch')
            status.update(go=go, candidate_sources=sources, preparation_evidence=prep['evidence'],
                          preparation_coverage=COVERAGE,
                          provider={'path':provider, 'version':provider_version, 'sha256':part.digest(Path(provider))})
            observation = decode(preflight('worker-identity', [sys.executable, str(root/'scripts/native_preparation.py'),
                                 '--worker-identity', provider, str(payload), status['prepared_artifact']]))
            check_worker_observation(observation, status, prep, admitted['files'], sources)
        with recorder.stage(status,'discovery'):
            records = native.json_stream(recorder.command(['go','list','-json','./...']))
            status['package_discovery_receipt'] = '%03d' % recorder.sequence
            packages = {r['ImportPath'] for r in records}
            roots = native.discover_tests(packages, recorder.command(['go','test','-list','.','-json','./...']))
            status['root_discovery_receipt'] = '%03d' % recorder.sequence
            require(len(packages) == len(records), 'duplicate discovered package')
            prefix = 'lsp-trace/' + evidence.relative_to(root).as_posix()
            require(canonical(packages,roots,prefix) == canonical(prep['discovered_packages'],part.pairs(prep['discovered_roots']),
                                                                 prep['preparation']['generated_prefix']),
                    'worker catalog differs beyond generated prefix')
            status['discovered_packages'], status['discovered_roots'] = sorted(packages), sorted(roots)
        with recorder.stage(status,'go-tests'):
            part.run_partition(recorder,roots,packages,status,args.shard_index,args.shard_count,root)
        status['status'] = 'prepared-worker-passed'
        return status
    except BaseException as exc:
        primary = exc; status.update(status='failed',error=repr(exc)); raise
    finally:
        try:
            native.persist_status(recorder,status)
            print(json.dumps(status,indent=2))
        except BaseException as exc:
            if primary is None: raise
            primary.add_note('status persistence failed: ' + repr(exc))


def regular_files(directory):
    require(directory.is_dir() and not directory.is_symlink(), 'missing or linked evidence directory')
    result = {}
    for path in directory.rglob('*'):
        require(not path.is_symlink(), 'linked evidence path')
        if path.is_dir():
            continue
        require(path.is_file() and path.stat().st_nlink == 1, 'nonregular evidence file')
        result[name(path.relative_to(directory).as_posix())] = path
    return result


def worker_observation(provider, payload, artifact):
    """Raw in-process observations, launched by Recorder through the pinned interpreter."""
    import check_native_contracts as native
    root = Path(__file__).resolve().parents[1]
    files = regular_files(payload)
    binary = Path(os.environ['MINIMAL_CLI_BINARY'])
    return {'schema':'native-worker-identity/v1', 'source_root':str(root),
            'sources':part.source_manifest(root),
            'python':{'executable':sys.executable, 'version':sys.version},
            'provider':{'path':str(provider), 'sha256':part.digest(provider)},
            'artifact':{'path':str(artifact), 'sha256':part.digest(artifact)}, 'payload':str(payload),
            'payload_files':{n:{'sha256':part.digest(p), 'size':p.stat().st_size} for n,p in files.items()},
            'binary_executable':binary.suffix == '.exe' if os.name == 'nt' else os.access(binary, os.X_OK),
            'environment':{k:os.environ.get(k) for k in (*native.OFFLINE, 'MINIMAL_LIVE_GOPLS',
                           'MINIMAL_CLI_BINARY', 'TRIAGE_REVIEW_BINARY', 'LSP_TRACE_READABLE_INPUT', 'MINIMAL_EVIDENCE_DIR')}}


def check_worker_observation(observed, status, preparation, payload_files, expected):
    import check_native_contracts as native
    require(set(observed) == {'schema','source_root','sources','python','provider','artifact','payload',
                             'payload_files','binary_executable','environment'}
            and observed['schema'] == 'native-worker-identity/v1', 'worker observation schema mismatch')
    root, payload = part.native_path(status['source_root']), part.native_path(status['prepared_payload'])
    require(part.native_path(observed['source_root']) == root and observed['sources'] == expected
            == status['candidate_sources'], 'fresh source observation mismatch')
    require(observed['python'] == {'executable':status['python_executable'], 'version':status['python']},
            'worker interpreter observation mismatch')
    require(observed['provider'] == {'path':status['provider']['path'], 'sha256':status['provider']['sha256']},
            'worker provider observation mismatch')
    require(observed['artifact'] == {'path':status['prepared_artifact'], 'sha256':status['prepared_sha256']}
            and part.native_path(observed['payload']) == payload, 'worker artifact observation mismatch')
    require(observed['payload_files'] == {n:{'sha256':m['sha256'], 'size':m['size']} for n,m in payload_files.items()}
            and all(type(m['size']) is int for m in observed['payload_files'].values())
            and observed['binary_executable'] is True, 'worker payload observation mismatch')
    binary = payload + '/runtime/lsp-trace' + status['go']['GOEXE']
    paths = {'MINIMAL_LIVE_GOPLS':part.native_path(status['provider']['path']), 'MINIMAL_CLI_BINARY':binary,
             'TRIAGE_REVIEW_BINARY':binary, 'LSP_TRACE_READABLE_INPUT':payload+'/fixture/native-root.json',
             'MINIMAL_EVIDENCE_DIR':part.native_path(status['evidence'])+'/workflow'}
    actual = observed['environment']
    require(set(actual) == set(native.OFFLINE) | set(paths)
            and all(actual[k] == v for k,v in native.OFFLINE.items())
            and all(part.native_path(actual[k]) == v for k,v in paths.items()), 'worker runtime environment mismatch')
    check_identity(preparation, expected, status['go'], status['python'], status['provider']['version'], status['provider']['sha256'])


def verify_prepared_worker(directory, preparation, payload_files, approved, expected, revision, allow_archive):
    """Consume a preparation already admitted once by aggregate_prepared, never summaries alone."""
    import check_native_contracts as native
    status = part.load(directory/'status.json')
    required = {'status','mode','evidence','source_root','phases','prepared_sha256','prepared_artifact',
                'include_untracked_go','python','python_executable','offline','prerequisite_receipts',
                'timing','prepared_payload','generated_discovery_sources','go','candidate_sources',
                'preparation_evidence','preparation_coverage','provider','package_discovery_receipt',
                'root_discovery_receipt','discovered_packages','discovered_roots','partition','package_errors',
                'tests','go_returncodes'}
    require(set(status) == required | (set() if allow_archive else {'revision','worktree_status'}), 'worker status schema mismatch')
    require(status['mode'] == 'prepared-worker/v1' and status['status'] == 'prepared-worker-passed', 'prepared worker unfinished/failed')
    require(type(status['include_untracked_go']) is bool and status['include_untracked_go'] == allow_archive
            and preparation['include_untracked_go'] == allow_archive and status.get('revision') == revision
            == preparation.get('revision'), 'prepared source custody/revision mismatch')
    require(status['prepared_sha256'] == approved and status['preparation_evidence'] == preparation['evidence']
            and status['preparation_coverage'] == COVERAGE and status['phases'] == {}, 'wrong preparation binding')
    require(status['candidate_sources'] == expected and status['offline'] == native.OFFLINE, 'prepared worker source/offline mismatch')
    part.validate_stage_timings(status['timing'])
    stages = status['timing']['stages']
    require(list(stages) == ['artifact-admission','discovery','go-tests']
            and all(t['kind'] == 'stage' and t['parent'] is None for t in stages.values()), 'wrong prepared worker stages')
    root, evidence = part.native_path(status['source_root']), part.native_path(status['evidence'])
    relative = part.under(evidence, root)
    require(re.fullmatch(r'evidence/native/run-[A-Za-z0-9_-]+', relative), 'invalid worker evidence path')
    require(part.native_path(status['prepared_payload']) == root + '/evidence/native/_prepared-' + relative.rsplit('/',1)[-1],
            'wrong prepared runtime path')
    python, provider = part.native_path(status['python_executable']), part.native_path(status['provider']['path'])
    go = status['go']
    require(set(go) == set(part.GO_KEYS) and part.native_path(go['GOMOD']) == root+'/go.mod', 'worker Go environment mismatch')
    check_identity(preparation, expected, go, status['python'], status['provider']['version'], status['provider']['sha256'])
    partition = status['partition']
    require(set(partition) == {'version','index','count','generated_prefix','generated_go_sources','selected_roots',
                              'build_only_packages','package_receipts','post_execution_go_sources'}
            and type(partition['version']) is int and partition['version'] == 2
            and type(partition['count']) is int and partition['count'] == 8
            and type(partition['index']) is int and 0 <= partition['index'] < 8, 'invalid prepared partition identity')
    prefix = partition['generated_prefix']
    require(prefix == 'lsp-trace/' + relative, 'wrong worker generated prefix')
    refs = status['prerequisite_receipts']
    commands = []
    if not allow_archive:
        commands += [('git-status',['git','status','--porcelain=v1','--untracked-files=all'],()),
                     ('git-files',['git','ls-files','-z'],()), ('git-revision',['git','rev-parse','HEAD'],())]
    commands += [('go-env',['go','env','-json',*part.GO_KEYS],()),
                 ('python-identity',[python,'-c',part.PYTHON_IDENTITY],(0,)),
                 ('provider-version',[provider,'version'],(0,)),
                 ('worker-identity',[python,root+'/scripts/native_preparation.py','--worker-identity',provider,
                                     status['prepared_payload'],status['prepared_artifact']],(0,1,3,4,5))]
    require(set(refs) == {label for label,_,_ in commands}, 'missing or extra worker prerequisite')
    ordered = [(refs[label],label,argv,paths,'artifact-admission') for label,argv,paths in commands]
    ordered += [(status['package_discovery_receipt'],'packages',['go','list','-json','./...'],(),'discovery'),
                (status['root_discovery_receipt'],'roots',['go','test','-list','.','-json','./...'],(),'discovery')]
    outputs = {}
    def read_ordered(rows):
        for stem,label,argv,paths,stage in rows:
            record, output = part.receipt(directory,stem)
            require(part.native_path(record['cwd']) == root and record['timing']['stage'] == stage, 'worker command cwd/stage mismatch')
            part.expect_command(record,argv,paths)
            outputs[label] = output
    read_ordered(ordered)
    if not allow_archive:
        listed = outputs['git-files'].split('\0')
        require(outputs['git-status'] == status['worktree_status'] == '' and outputs['git-revision'].strip() == revision
                and listed[-1] == '' and len(listed[:-1]) == len(set(listed[:-1])) and set(listed[:-1]) == set(expected),
                'worker Git observation mismatch')
    require(decode(outputs['go-env']) == go and decode(outputs['python-identity']) ==
            {'executable':status['python_executable'],'version':status['python']}
            and outputs['provider-version'].strip() == status['provider']['version'], 'worker toolchain raw output mismatch')
    check_worker_observation(decode(outputs['worker-identity']),status,preparation,payload_files,expected)
    records = native.json_stream(outputs['packages'])
    packages = {r['ImportPath'] for r in records}
    roots = native.discover_tests(packages, outputs['roots'])
    require(len(records) == len(packages) and sorted(packages) == status['discovered_packages']
            and roots == part.pairs(status['discovered_roots']), 'prepared discovery summary mismatch')
    require(canonical(packages,roots,prefix) == canonical(preparation['discovered_packages'],part.pairs(preparation['discovered_roots']),
                                                         preparation['preparation']['generated_prefix']), 'prepared catalog mismatch')
    selected = part.pairs(partition['selected_roots'])
    require(selected == part.selection(roots,partition['index'],8)
            and partition['build_only_packages'] == sorted(packages - {p for p,_ in selected})
            and set(partition['package_receipts']) == packages, 'prepared partition ownership mismatch')
    tests_order = [(partition['package_receipts'][p],p,part.command(p,selected),(),'go-tests') for p in sorted(packages)]
    ordered += tests_order
    stems = ['%03d'%i for i in range(1,len(ordered)+1)]
    require([r[0] for r in ordered] == stems, 'worker command receipt order mismatch')
    read_ordered(tests_order)
    for p in packages: part.package_result(outputs[p],p,selected,roots)
    tests = native.validate_tests('\n'.join(outputs[p] for p in sorted(packages)),selected,packages,
                                   allow_empty=True,root_packages={p for p,_ in roots})
    require(not tests['errors'] and status['package_errors'] == [] and json.loads(json.dumps(tests)) == status['tests']
            and status['go_returncodes'] == [0]*len(packages)
            and all(type(code) is int for code in status['go_returncodes']), 'prepared test completion mismatch')
    generated = part.verify_generated(directory,status,records,expected)
    require(generated == preparation['generated_discovery_sources'], 'prepared generated snapshot mismatch')
    files = regular_files(directory)
    owned = {'status.json'} | {s+ext for s in stems for ext in ('.json','.stdout','.stderr')}
    owned |= set(partition['post_execution_go_sources']) | {part.SNAPSHOT+'/'+n for n in generated}
    require(set(files) == owned, 'unexpected or missing worker evidence file')
    permitted_dirs = {part.SNAPSHOT} | {parent.as_posix() for n in owned for parent in Path(n).parents if parent.as_posix() != '.'}
    require(all(p.relative_to(directory).as_posix() in permitted_dirs for p in directory.rglob('*') if p.is_dir()),
            'unexpected worker evidence directory')
    return go['GOOS'], partition['index'], {(part.canonical_package(p,prefix),n) for p,n in selected}, tests


def aggregate_prepared(directory, count, platforms, revision, allow_archive, *, expected_root, checkout, approvals, local=False):
    """Closed layout: preparations/GOOS.tar and workers/GOOS/INDEX/ (only)."""
    require(type(count) is int and count == 8 and type(allow_archive) is bool, 'prepared aggregation requires eight partitions')
    require(len(platforms) == len(set(platforms)) and set(platforms) <= {'darwin','linux','windows'}, 'invalid prepared platforms')
    require((not local and set(platforms) == {'darwin','linux','windows'}) or
            (local and allow_archive and not os.environ.get('GITHUB_ACTIONS') and len(platforms) == 1),
            'prepared topology must be three OSes; one-platform qualification is explicit and local-only')
    directory = Path(directory).resolve()
    require(approvals is not None and not Path(approvals).resolve().is_relative_to(directory), 'independent preparation approvals required')
    require(expected_root is None or not Path(expected_root).resolve().is_relative_to(directory), 'expected source must be independent')
    approved = part.load(Path(approvals))
    require(set(approved) == {'schema','preparations'} and approved['schema'] == 'native-preparation-approvals/v1'
            and set(approved['preparations']) == set(platforms)
            and all(isinstance(v,str) and re.fullmatch('[0-9a-f]{64}',v) for v in approved['preparations'].values()),
            'invalid preparation approval schema/platforms')
    expected, binding = part.expected_sources(checkout,revision,expected_root,allow_archive)
    def children(path, wanted, directories):
        require(path.is_dir() and not path.is_symlink() and {p.name for p in path.iterdir()} == set(wanted),
                'missing, duplicate or unexpected topology entry: '+str(path))
        for p in path.iterdir():
            require(not p.is_symlink() and (p.is_dir() if directories else p.is_file()), 'invalid topology entry type')
    children(directory, ('preparations','workers'), True)
    children(directory/'preparations', (p+'.tar' for p in platforms), False)
    children(directory/'workers', platforms, True)
    result = {}
    with tempfile.TemporaryDirectory(prefix='native-aggregate-') as temporary:
        temp = Path(temporary).resolve()
        for platform in sorted(platforms):
            archive = directory/'preparations'/(platform+'.tar')
            digest = approved['preparations'][platform]
            payload = temp/platform
            manifest = unpack(archive,digest,payload)
            preparation = verify_preparation(payload,expected)
            require(preparation['go']['GOOS'] == platform and preparation['include_untracked_go'] == allow_archive
                    and preparation.get('revision') == revision, 'wrong preparation OS/source custody')
            children(directory/'workers'/platform, (str(i) for i in range(8)), True)
            union, descendants, counts = set(), 0, []
            for index in range(8):
                osname, observed_index, selected, tests = verify_prepared_worker(directory/'workers'/platform/str(index),
                    preparation,manifest['files'],digest,expected,revision,allow_archive)
                require(osname == platform and observed_index == index, 'worker OS/index mismatch')
                require(not union & selected, 'duplicate prepared root ownership')
                union |= selected; counts.append(len(selected)); descendants += tests['subtest_counts']['pass']
            packages, roots = canonical(preparation['discovered_packages'],part.pairs(preparation['discovered_roots']),
                                         preparation['preparation']['generated_prefix'])
            require(union == set(roots), 'incomplete prepared root union')
            result[platform] = {'preparation_sha256':digest,'shards':8,'roots':len(union),'descendants':descendants,
                                'selected_counts':counts,'packages_built_per_shard':len(packages),'roots_manifest':sorted(union)}
    return {'schema':'native-prepared-local-aggregate/v1' if local else 'native-prepared-aggregate/v1',
            'status':'local-prepared-platform-passed' if local else
                     ('local-archive-prepared-topology-passed' if allow_archive else 'all-native-prepared-shards-passed'),
            'qualification':'one local platform only; not three-OS admission' if local else 'three-OS receipt topology',
            'revision':revision,'expected_source':binding,'preparations':len(platforms),'workers':8*len(platforms),
            'coverage':COVERAGE,'platforms':result}


if __name__ == '__main__':
    require(len(sys.argv) == 5 and sys.argv[1] == '--worker-identity', 'internal worker identity invocation required')
    print(json.dumps(worker_observation(Path(sys.argv[2]),Path(sys.argv[3]),Path(sys.argv[4])),sort_keys=True))
