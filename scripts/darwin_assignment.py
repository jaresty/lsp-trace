"""Offline-only v1 assignment and evidence join. No runner or workflow calls this.

The caller supplies trusted canonical-plan directories, expected attempt and two
independently attributed runner directories. Binding metadata checks consistency,
not authenticity. It cannot prove the absence of unrecorded processes.
"""
import hashlib
import json
import re
import runpy
from pathlib import Path, PurePosixPath

HERE = Path(__file__).resolve().parent
S = runpy.run_path(str(HERE / 'summarize-go-test-json.py'))
C = runpy.run_path(str(HERE / 'check-ci-shards.py'))
G = runpy.run_path(str(HERE / 'generate-ci-shards.py'))
READ = S['read_evidence_json']
OWNERS = ('darwin-2', 'darwin-3')
CLI = 'lsp-trace/cmd/lsp-trace'
VERSION = 'darwin-execution-assignment/v1'


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def digest(obj):
    return hashlib.sha256(json.dumps(obj, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


# Retained v1 command.json has no assignment fields. Unknown fields need a new
# schema, not an implicit right to change what the verifier expects.
COMMAND_FIELDS = frozenset(('argv', 'capture_stability', 'containment_boundary',
                            'descendant_cleanup', 'exit_code', 'hash_semantics', 'state',
                            'stderr', 'stderr_sha256', 'stdout', 'stdout_sha256'))


def capture(base, prefix, argv):
    receipt = READ(base, prefix + '/command.json')
    require(isinstance(receipt, dict) and receipt.keys() == COMMAND_FIELDS, 'command receipt schema')
    require(receipt['stdout'] == prefix + '/stdout.jsonl' and receipt['stderr'] == prefix + '/stderr.txt', 'capture path')
    return receipt, S['checked_capture'](base, receipt, argv)


def assignment(bases, attempt, *, before_execution=False):
    """Derive rows from listing and committed package policy; check archived plans independently."""
    require(set(attempt) == {'repository', 'revision', 'run_id', 'run_attempt'} and
            re.fullmatch(r'[\w.-]+/[\w.-]+', attempt['repository']) and
            re.fullmatch('[0-9a-f]{40}', attempt['revision']) and
            all(re.fullmatch('[1-9][0-9]*', attempt[k]) for k in ('run_id', 'run_attempt')), 'attempt metadata')
    require(set(bases) == set(OWNERS), 'authority set')
    shards = json.loads((HERE / 'ci-shards.json').read_text())['platforms']['darwin']['shards']
    rows, custody, sources = [], {}, {}
    context = None
    for owner in OWNERS:
        base = bases[owner]
        inv = READ(base, 'inventory.json')
        ctx = inv['context']
        require(ctx['platform'] == 'darwin' and ctx['revision'] == attempt['revision'] and
                context in (None, ctx), 'source context')
        context = ctx
        env = ctx['go_env']
        C['validate_batch_environment'](env, 'darwin')
        require([ctx[k] for k in ('toolchain','goarch','goflags','cgo_enabled')] ==
                [env[k] for k in ('GOVERSION','GOARCH','GOFLAGS','CGO_ENABLED')], 'build environment')
        require(inv['version'] == 1 and inv['inventory_id'] == C['inventory_identity'](inv), 'raw inventory custody')
        # Preserve producer-side pre/post checks, not a claim of rehashing host files here.
        require(READ(base, 'checker.json') == dict(state='checked', errors=[], inventory_id=inv['inventory_id']), 'source qualification')
        if not before_execution:
            require(READ(base, 'checker-final.json') == dict(state='checked', errors=[]), 'final source qualification')
        custody[owner] = inv['inventory_id']
        shard = next(s for s in shards if s['id'] == owner)
        require(set(inv['packages']) == (set(shard['packages']) & C['BATCH_PACKAGES']), 'inventory packages')
        for pkg, rec in inv['packages'].items():
            require(pkg in C['BATCH_PACKAGES'], 'unsupported batch package')
            prefix = 'inventory/' + pkg.replace('/', '_')
            listing, raw = capture(base, prefix + '/listing', ['go','test','-json','-list','.','-count=1','-timeout=10m',pkg])
            require(listing == rec['listing'] and C['parse_listing'](raw, pkg) == rec['roots'], 'listing roots')
            metadata, raw = capture(base, prefix + '/metadata', ['go','list','-deps','-test','-json','-compiled',pkg])
            require(metadata == rec['metadata'], 'metadata receipt')
            # Paths are host custody. Compare compiler-selected paths without opening
            # archived absolute paths; source bytes themselves were checked on host.
            paths = set()
            package_directory = None
            for record in C['json_records'](raw):
                require(not any(record.get(k) for k in ('Error','DepsErrors','Incomplete')), 'incomplete metadata')
                if record.get('ImportPath','').split(' [')[0] in (pkg, pkg + '_test'):
                    module = record.get('Module', {})
                    module_dir = PurePosixPath(module.get('Dir', ''))
                    require(module.get('Path') == 'lsp-trace' and module_dir.is_absolute() and
                            str(module_dir) == module.get('Dir') and '..' not in module_dir.parts,
                            'package module directory')
                    expected_dir = module_dir / PurePosixPath(pkg).relative_to('lsp-trace')
                    require(record.get('Dir') == str(expected_dir) and
                            package_directory in (None, expected_dir), 'package source directory')
                    package_directory = expected_dir
                    for key in ('GoFiles','CgoFiles','TestGoFiles','XTestGoFiles','CompiledGoFiles'):
                        paths.update(str(expected_dir / n) for n in record.get(key, []))
            require(paths and sorted(paths) == [s['path'] for s in rec['sources']], 'selected paths')
            for source in rec['sources']:
                path = PurePosixPath(source['path']); key = pkg + '/' + path.name
                require(path.parent == package_directory and '..' not in path.parts and key not in sources and
                        re.fullmatch('[a-f0-9]{64}', source['sha256']), 'nonportable or duplicate source')
                sources[key] = source['sha256']
        plan = G['invocation_plan'](inv, shard)
        require(plan == READ(base, 'plan.json') and not plan['blocked_packages'], 'canonical plan')
        for row in plan['invocations']:
            move = owner == OWNERS[0] and row['packages'] == [CLI] and row['id'] in MOVED
            rows.append(dict(row, logical=owner, runner=OWNERS[1] if move else owner))
    require({r['id'] for r in rows if r['logical'] != r['runner']} == MOVED, 'missing transfer batch')
    # Keep each worker's ordinary invocation first; never renumber transferred rows.
    rows.sort(key=lambda row: (row['runner'], row['selector'] is not None, row['id']))
    return dict(version=VERSION, attempt=dict(attempt), rows=rows, custody=custody,
                semantic=digest([context, sources, rows]))


MOVED = {f'lsp-trace_cmd_lsp-trace-{i:04d}' for i in range(1, 91)}


def join(expected, artifacts, *, verified_custody=None):
    """expected is the trusted result of assignment(), never a worker-supplied plan."""
    require(expected['version'] == VERSION and set(artifacts) == set(OWNERS), 'assignment/runner set')
    selected_passed = 0
    selected_skips = []
    for runner, base in artifacts.items():
        binding = READ(base, 'execution-binding.json')
        rows = [r for r in expected['rows'] if r['runner'] == runner]
        require(binding['version'] == VERSION and binding['runner'] == runner and
                binding['attempt'] == expected['attempt'] and binding['semantic'] == expected['semantic'] and
                binding['custody'] == (verified_custody[runner] if verified_custody is not None else expected['custody']), 'attempt, runner or authority mismatch')
        ids = [r['id'] for r in rows]
        require(len(set(ids)) == len(ids) and sorted(p.name for p in (base/'invocations').iterdir()) == sorted(ids), 'command directory set')
        observed = binding['commands']
        require(len(observed) == len(rows), 'command count')
        for row, entry in zip(rows, observed):
            prefix = 'invocations/' + row['id']
            argv = ['go','test','-json','-timeout=10m']
            if row['selector'] is not None:
                argv += ['-count=1','-run',row['selector']]
            receipt, raw = capture(base, prefix, argv + row['packages'])
            require(entry == [row['logical'], row['id'], digest(receipt)], 'ordered command binding')
            # checked_capture has independently matched argv, status and stream
            # identities. Only canonical fields can set reconciliation expectations.
            invocation = dict(id=row['id'], packages=row['packages'], roots=row['roots'],
                              selector=row['selector'], state=receipt['state'], exit_code=receipt['exit_code'])
            report = S['reconcile_invocation'](invocation, base, capture_text=raw)
            selected = row['selector'] is not None
            statuses = ('pass',) if selected else ('pass', 'skip')
            require(not report['errors'] and all(p['status'] in statuses for p in report['packages']), 'command events')
            if selected:
                # Reconciliation requires a unique run and terminal for every root.
                # A skip is accounted-for execution, not passing coverage or a waiver.
                skipped = [s for s in report['skips'] if s['test'] in row['roots']]
                selected_skips.extend(dict(id=row['id'], logical=row['logical'], runner=runner,
                                           package=s['package'], test=s['test']) for s in skipped)
                selected_passed += len(row['roots']) - len(skipped)
    return dict(commands=len(expected['rows']), selected_passed=selected_passed,
                selected_skips=sorted(selected_skips, key=lambda s: (s['logical'], s['id'], s['test'])))
