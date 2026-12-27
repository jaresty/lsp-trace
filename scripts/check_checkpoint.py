#!/usr/bin/env python3
"""Repeat offline checks; opt into the tiny live workflow with MINIMAL_LIVE_GOPLS."""
from pathlib import Path
import os
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
ENV = os.environ.copy()
ENV.pop('GORACE', None)
ENV.update(GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOWORK='off',
           GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly')
EVIDENCE = ROOT / 'evidence'
EVIDENCE.mkdir(exist_ok=True)


def command(name, args):
    result = subprocess.run(args, cwd=ROOT, env=ENV, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    (EVIDENCE / name).write_text('$ ' + ' '.join(args) + '\n' + result.stdout)
    print(result.stdout, end='')
    if result.returncode:
        raise SystemExit(result.returncode)
    return result.stdout


# Explicit files include untracked admissions; the guard's default Git discovery
# would otherwise omit the entire additive experiment.
files = sorted(ROOT.rglob('*.go'))
for p in ROOT.rglob('*'):
    if p.name == '.git':
        continue  # registered worktree administration, not a source dependency
    if p.is_symlink() or (p.is_file() and p.stat().st_nlink != 1):
        raise SystemExit('source custody: link refused: ' + str(p))
if any(line.strip().startswith('replace') for line in (ROOT / 'go.mod').read_text().splitlines()):
    raise SystemExit('source custody: replace refused')
actual = command('gomod.txt', ['go', 'env', 'GOMOD']).strip()
if Path(actual).resolve() != ROOT / 'go.mod':
    raise SystemExit('source custody: unexpected module ' + actual)
listing = command('dependencies.tsv', ['go', 'list', '-deps', '-f',
    '{{if not .Standard}}{{.ImportPath}}\t{{.Dir}}\t{{join .GoFiles ","}}{{end}}',
    './cmd/lsp-trace', './scripts/platformguard'])
for line in listing.splitlines():
    if not line.strip():
        continue
    name, directory, _ = line.split('\t')
    if name == 'lsp-trace' or name.startswith('lsp-trace/'):
        if not Path(directory).resolve().is_relative_to(ROOT):
            raise SystemExit('source custody: local dependency escapes candidate: ' + line)
print('PASS candidate-local dependency custody')
command('platformguard.txt', ['go', 'run', './scripts/platformguard', str(ROOT), *map(str, files)])
print('PASS zero-exception platform guard (' + str(len(files)) + ' Go files)')
command('build.txt', ['go', 'build', '-o', str(EVIDENCE / 'lsp-trace'), './cmd/lsp-trace'])
pattern = '^(TestCleanupRetainsOperationAndStopErrors|TestOwnedTransportNaturalExit|TestOwnedTransportCancellation|TestSharedConfigurationWithoutProviderOnRead|TestUnsupportedCLIHasNoEffects|TestStopRetainsFirstOwnedErrors|TestBenignSentinelDoesNotHideJoinedFailure|TestStopOnlyNormalizesForcedClosedRead|TestPipeAllocationRollback|TestForegroundServerLifecycle|TestForegroundServerPreCanceledAndStartFailure|TestMechanisms|TestPortable|TestFailures|TestTrackedAndStable|TestCLIProcess|TestOrdinaryPortableSourceAndMetadata|TestStoredReadPureAbsenceAndJoinedCauses|TestReservedComparisonOnly|TestReservedAncestryAndExactMarkers|TestImmutableCleanupFailureNoReceipt|TestStoredMetadataMissingCorrupt|TestSnapshotCleanupAndFormat)$'
command('tests.txt', ['go', 'test', './cmd/lsp-trace', './internal/server', './scripts/platformguard', './internal/publication', './internal/sourceobject', './inventory', '-run', pattern, '-count=1'])
print('PASS named configuration, storage, process, and guard tests')
if ENV.get('MINIMAL_LIVE_GOPLS'):
    command('workflow-live.txt', ['go', 'test', './cmd/lsp-trace', '-run', '^TestLiveCensusRetainedWorkflow$', '-count=1', '-v'])
    print('PASS real census, cleanup-before-ready, offline replay and failure controls')
    command('workflow-cli-invocation.txt', [sys.executable, str(ROOT / 'scripts' / 'workflow_cli.py')])
else:
    print('LIVE WORKFLOW NOT RUN: set MINIMAL_LIVE_GOPLS to the installed executable')
