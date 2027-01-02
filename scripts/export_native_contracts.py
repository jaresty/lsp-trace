#!/usr/bin/env python3
"""Closed native CI transport. Approval comes from successful preparation job outputs.

Diagnostic exports are never aggregate input. Original receipt bytes/paths survive.
The GitHub ZIP digest is not the preparation TAR digest. download-artifact performs
its ZIP validation; TAR admission independently fails closed on the approved hash.
"""
from pathlib import Path
import argparse
import json
import os
import re
import shutil
import sys
import tempfile

import native_partition as part
import native_preparation as prep

PLATFORMS = ('darwin', 'linux', 'windows')
DIAGNOSTIC = re.compile(r'workflow/native-fixture-[0-9]+/(final/(inventory|store-metadata)\.json|'
    r'read-[0-9]+\.(selection|stdout|stderr)|capture\.json|census\.(stdout|stderr)|'
    r'cleanup-failure-snapshot\.json|cleanup-failure\.(stdout|stderr)|'
    r'(index-collected|queries|references|store-metadata|structure-collected)\.json)')
# Exact preparation-only forensic names emitted by workflow_partition.preserve_owner_fixture.
# These are snapshots/metadata, never the mutable content-addressed store bodies.
PREPARATION_DIAGNOSTICS = {
    'workflow/' + label + suffix
    for label in ('census-capture', 'ambiguous-census-capture', 'inventory-inventory', 'pull-inventory-inventory')
    for suffix in ('-snapshot.json', '-store-metadata.json')
} | {'workflow/obsolete-start-inventory-store-metadata.json'}
NUMBERED = re.compile(r'[0-9]{3,}\.(json|stdout|stderr)')
NESTED = re.compile(r'workflow/(cli|actor-(author|reviewer|group-author|group-reviewer))-[A-Za-z0-9_-]+/[0-9]{3,}\.(json|stdout|stderr|stdin)')
require = part.require


def safe_directory(path):
    path = Path(path).absolute()
    require(not path.exists() and not path.is_symlink(), 'output already exists: ' + str(path))
    require(all(not p.is_symlink() for p in path.parents), 'linked output parent')
    path.mkdir(parents=True)
    return path


def copy_file(source, target):
    require(source.is_file() and not source.is_symlink() and source.stat().st_nlink == 1,
            'missing or linked export file: ' + str(source))
    target.parent.mkdir(parents=True, exist_ok=True)
    with target.open('xb') as output:
        output.write(source.read_bytes())
    require(part.digest(source) == part.digest(target), 'export changed during copy')


def inventory(path):
    return {'sha256': part.digest(path), 'size': path.stat().st_size}


def verify_diagnostics(directory):
    """Check diagnostic transport integrity, never confer aggregate acceptance."""
    report = part.load(directory / 'inventory.json')
    require(report.get('schema') == 'native-ci-diagnostics/v1', 'unknown diagnostic schema')
    files = prep.regular_files(directory)
    require(set(files) == {'inventory.json'} | {'raw/' + prep.name(n) for n in report['files']},
            'missing or unexpected diagnostic output')
    for n, meta in report['files'].items():
        require(inventory(directory / 'raw' / n) == {k: meta[k] for k in ('sha256', 'size')},
                'tampered diagnostic output: ' + n)
    return report


def worker_owned(status):
    refs = list(status['prerequisite_receipts'].values())
    refs += [status['package_discovery_receipt'], status['root_discovery_receipt']]
    refs += list(status['partition']['package_receipts'].values())
    require(all(isinstance(s, str) and re.fullmatch(r'[0-9]{3,}', s) for s in refs)
            and len(refs) == len(set(refs)), 'duplicate or invalid receipt reference')
    owned = {'status.json'} | {s + ext for s in refs for ext in ('.json', '.stdout', '.stderr')}
    owned |= {part.SNAPSHOT + '/' + prep.name(n) for n in status['generated_discovery_sources']}
    owned |= {prep.name(n) for n in status['partition']['post_execution_go_sources']}
    for n in owned: prep.name(n)
    return owned


def find_run(root):
    require(root.is_dir() and not root.is_symlink(), 'missing run root')
    runs = [p for p in root.iterdir() if p.name.startswith('run-')]
    require(len(runs) == 1 and runs[0].is_dir() and not runs[0].is_symlink(), 'exactly one run required')
    # Restored immutable payload is runtime input, not a second producer or export.
    extras = {p.name for p in root.iterdir()} - {runs[0].name, '_prepared-' + runs[0].name}
    require(not extras, 'unexpected run-root entry: ' + repr(sorted(extras)))
    return runs[0]


def capture_diagnostics(run, destination, kind):
    """Preserve available primary streams even when a command was killed mid-write.

    Only preparation's named temporary workflow checkout is excluded, inventoried
    as mutable state. Unknown entries fail export; they are never blessed as raw.
    """
    copied, excluded, errors = {}, [], []
    try:
        status = part.load(run / 'status.json')
        declared = status.get('generated_discovery_sources', {})
        generated = {n for n in declared if isinstance(n, str)} if isinstance(declared, dict) else set()
    except (OSError, ValueError, RuntimeError, AttributeError):
        generated = set()  # Preserve malformed primary bytes below, never admit them.
    # Before snapshot persistence, the workflow's one explicit generated fixture
    # may already exist. Other Go evidence must have a declared snapshot owner.
    preparation_go = generated | {part.SNAPSHOT + '/' + n for n in generated}
    preparation_go |= {'workflow/tiny.go', part.SNAPSHOT + '/workflow/tiny.go'}
    for path in sorted(run.rglob('*')):
        rel = path.relative_to(run).as_posix()
        if path.is_symlink():
            errors.append('linked evidence path: ' + rel)
            continue
        if kind == 'preparation' and re.match(r'^workflow/lsp-minimal-live-[A-Za-z0-9_-]+(?:/|$)', rel):
            if len(path.relative_to(run).parts) == 2:
                excluded.append({'path': rel, 'reason': 'mutable workflow checkout; not transported'})
            continue
        if path.is_dir():
            continue
        if kind == 'preparation' and rel in ('native-binary', 'workflow/readable-tests-lsp-trace',
                                             'workflow/readable-tests-lsp-trace.exe'):
            excluded.append(dict(path=rel, reason='runtime binary, not diagnostic evidence', **inventory(path)))
            continue
        try:
            prep.name(rel)
            allowed = (rel == 'status.json' or NUMBERED.fullmatch(rel) or rel.endswith('.go')
                       or DIAGNOSTIC.fullmatch(rel))
            if kind == 'preparation':
                allowed = allowed or rel in PREPARATION_DIAGNOSTICS or NESTED.fullmatch(rel) or rel in (
                    'workflow/workflow-cli.txt', 'native-root.json', 'native-root.receipt.json', 'native-binary')
                if rel.endswith('.go'):
                    allowed = rel in preparation_go
            require(allowed, 'unknown evidence file: ' + rel)
            target = destination / 'raw' / rel
            copy_file(path, target)
            copied[rel] = dict(inventory(target), original_path=str(path))
        except Exception as exc:
            errors.append(str(exc))
    return copied, excluded, errors


def export_run(*, root, run_root, output, diagnostics, kind, archive, approved,
               platform, revision, index=None, local=False, exit_code=0):
    """No strict output survives failure; diagnostics always retain available raw bytes."""
    diag = safe_directory(diagnostics)
    report = {'schema': 'native-ci-diagnostics/v1', 'kind': kind, 'platform': platform,
              'revision': revision, 'index': index, 'runner_exit_code': exit_code,
              'status': 'incomplete', 'files': {}, 'excluded_mutable': [], 'errors': []}
    try:
        require(platform in PLATFORMS, 'invalid platform')
        require(not output.exists() and not output.is_symlink(), 'output already exists')
        require(not output.resolve().is_relative_to(root.resolve())
                and not diag.resolve().is_relative_to(root.resolve()), 'exports must be outside checkout')
        run = find_run(run_root)
        report['files'], report['excluded_mutable'], errors = capture_diagnostics(run, diag, kind)
        report['errors'].extend(errors)
        require(not errors, 'unclassified or unsafe evidence')
        require(type(exit_code) is int and exit_code == 0, 'native runner failed or interrupted')
        expected, _ = part.expected_sources(root, revision, root if local else None, local)
        with tempfile.TemporaryDirectory(prefix='native-ci-export-', dir=diag.parent) as temporary:
            temporary = Path(temporary)
            digest = part.digest(archive) if kind == 'preparation' else approved
            manifest = prep.unpack(archive, digest, temporary / 'payload')
            preparation = prep.verify_preparation(temporary / 'payload', expected)
            require(preparation['go']['GOOS'] == platform and preparation.get('revision') == revision
                    and preparation['include_untracked_go'] == local, 'preparation platform/revision/custody mismatch')
            candidate = temporary / 'bundle'
            candidate.mkdir()
            if kind == 'preparation':
                raw_names = {n.removeprefix('raw/') for n in manifest['files'] if n.startswith('raw/')}
                observed_raw = {n for n in report['files'] if n == 'status.json' or NUMBERED.fullmatch(n)
                                or NESTED.fullmatch(n) or n == 'workflow/workflow-cli.txt'}
                require(observed_raw == raw_names, 'orphan or missing preparation command evidence')
                for n in raw_names:
                    require((run / n).read_bytes() == (temporary / 'payload/raw' / n).read_bytes(),
                            'preparation run/archive mismatch: ' + n)
                copy_file(archive, candidate / 'preparation.tar')
            else:
                status = part.load(run / 'status.json')
                owned = worker_owned(status)
                files = prep.regular_files(run)
                require(set(files) == owned | {n for n in files if DIAGNOSTIC.fullmatch(n)},
                        'unknown, orphan or missing worker file')
                parents = {p.as_posix() for n in files for p in Path(n).parents if p.as_posix() != '.'}
                require(all(p.relative_to(run).as_posix() in parents for p in run.rglob('*') if p.is_dir()),
                        'unknown empty worker directory')
                for n in sorted(owned): copy_file(files[n], candidate / n)
                observed, shard, _, _ = prep.verify_prepared_worker(candidate, preparation,
                    manifest['files'], approved, expected, revision, local)
                require(observed == platform and shard == index, 'worker platform/index mismatch')
            # A single directory rename publishes only an already verified bundle.
            require(all(not p.is_symlink() for p in output.absolute().parents), 'linked output parent')
            output.parent.mkdir(parents=True, exist_ok=True)
            os.replace(candidate, output)
            report.update(status='exported', preparation_sha256=digest)
            return digest
    except BaseException as exc:
        report['errors'].append(repr(exc))
        raise
    finally:
        (diag / 'inventory.json').write_text(json.dumps(report, indent=2) + '\n', encoding='utf-8')


def approvals_from_jobs(jobs, revision):
    """Input is toJSON(needs), supplied by workflow evaluation, never bundle files."""
    require(re.fullmatch(r'[0-9a-f]{40}', revision or ''), 'expected Git revision required')
    require(set(jobs) == {'prepare-' + p for p in PLATFORMS} | {'workers-' + p for p in PLATFORMS},
            'missing or unexpected job results')
    approvals = {}
    for p in PLATFORMS:
        job = jobs['prepare-' + p]
        require(job.get('result') == 'success', 'preparation job did not succeed: ' + p)
        out = job.get('outputs', {})
        require(out.get('platform') == p and out.get('revision') == revision
                and re.fullmatch(r'[0-9a-f]{64}', out.get('sha256', ''))
                and re.fullmatch(r'[0-9]+', out.get('artifact-id', ''))
                and int(out['artifact-id']) > 0
                and re.fullmatch(r'[0-9a-f]{64}', out.get('artifact-digest', '')),
                'missing or invalid independent preparation outputs: ' + p)
        require(jobs['workers-' + p].get('result') == 'success', 'worker matrix did not succeed: ' + p)
        approvals[p] = out['sha256']
    require(len({jobs['prepare-' + p]['outputs']['artifact-id'] for p in PLATFORMS}) == 3,
            'duplicate preparation artifact ID')
    return {'schema': 'native-preparation-approvals/v1', 'preparations': approvals}


def assemble(downloads, output, approvals_path, jobs, revision):
    """Download only strict artifact names from this workflow run, never diagnostics."""
    approval = approvals_from_jobs(jobs, revision)
    names = {f'native-preparation-{p}-{revision}' for p in PLATFORMS}
    names |= {f'native-worker-{p}-{i}-{revision}' for p in PLATFORMS for i in range(8)}
    require(downloads.is_dir() and not downloads.is_symlink()
            and {p.name for p in downloads.iterdir()} == names, 'missing, duplicate or unexpected downloaded artifact')
    require(not approvals_path.resolve().is_relative_to(output.resolve()), 'approval must be outside aggregate input')
    require(not output.exists() and not approvals_path.exists(), 'aggregate output already exists')
    # Check all downloaded bytes/types before publishing; final aggregate owns semantics.
    copies = []
    for p in PLATFORMS:
        source = downloads / f'native-preparation-{p}-{revision}'
        files = prep.regular_files(source)
        require(set(files) == {'preparation.tar'} and len(list(source.iterdir())) == 1, 'bad preparation export')
        require(part.digest(files['preparation.tar']) == approval['preparations'][p], 'approved TAR digest mismatch')
        copies.append((files['preparation.tar'], 'preparations/' + p + '.tar'))
        for i in range(8):
            worker = downloads / f'native-worker-{p}-{i}-{revision}'
            files = prep.regular_files(worker)
            owned = worker_owned(part.load(worker / 'status.json'))
            require(set(files) == owned, 'bad worker export file set')
            parents = {q.as_posix() for n in owned for q in Path(n).parents if q.as_posix() != '.'}
            require(all(q.relative_to(worker).as_posix() in parents for q in worker.rglob('*') if q.is_dir()),
                    'bad worker export directory set')
            copies.extend((path, f'workers/{p}/{i}/' + n) for n, path in files.items())
    safe_directory(output)
    for source, name in copies: copy_file(source, output / name)
    approvals_path.parent.mkdir(parents=True, exist_ok=True)
    with approvals_path.open('x', encoding='utf-8') as f: json.dump(approval, f)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest='command', required=True)
    for kind in ('preparation', 'worker'):
        p = sub.add_parser(kind)
        p.add_argument('--run-root', type=Path, required=True)
        p.add_argument('--archive', type=Path, required=True)
        p.add_argument('--approved-sha256')
        p.add_argument('--output', type=Path, required=True)
        p.add_argument('--diagnostics', type=Path, required=True)
        p.add_argument('--platform', choices=PLATFORMS, required=True)
        p.add_argument('--revision')
        p.add_argument('--index', type=int)
        p.add_argument('--local', action='store_true', help='archive qualification only, forbidden in GitHub Actions')
        p.add_argument('--exit-code-file', type=Path, required=True)
    p = sub.add_parser('verify-diagnostics')
    p.add_argument('directory', type=Path)
    p = sub.add_parser('assemble')
    p.add_argument('--downloads', type=Path, required=True)
    p.add_argument('--output', type=Path, required=True)
    p.add_argument('--approvals', type=Path, required=True)
    p.add_argument('--revision', required=True)
    args = parser.parse_args(argv)
    root = Path(__file__).resolve().parents[1]
    if args.command == 'verify-diagnostics':
        verify_diagnostics(args.directory)
        return
    if args.command == 'assemble':
        assemble(args.downloads, args.output, args.approvals, prep.decode(os.environ['NATIVE_JOB_RESULTS']), args.revision)
        return
    require(not args.local or not os.environ.get('GITHUB_ACTIONS'), 'local export forbidden in CI')
    require((args.revision is None) == args.local, 'explicit revision or local mode required')
    try:
        exit_code = int(args.exit_code_file.read_text(encoding='utf-8').strip())
    except (OSError, ValueError):
        exit_code = None
    digest = export_run(root=root, run_root=args.run_root, output=args.output, diagnostics=args.diagnostics,
                        kind=args.command, archive=args.archive, approved=args.approved_sha256,
                        platform=args.platform, revision=args.revision, index=args.index,
                        local=args.local, exit_code=exit_code)
    if args.command == 'preparation' and not args.local:
        with open(os.environ['GITHUB_OUTPUT'], 'a', encoding='utf-8') as f:
            f.write(f'sha256={digest}\nplatform={args.platform}\nrevision={args.revision}\n')
    print(json.dumps({'status': 'exported', 'preparation_sha256': digest}))


if __name__ == '__main__':
    main()
