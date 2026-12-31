#!/usr/bin/env python3
"""Native qualification; Python standard library only. No installs or OS branches."""
from pathlib import Path
import argparse
import hashlib
import json
import os
import platform
import re
import tempfile
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[1]
EVIDENCE = ROOT / 'evidence' / 'native'
E2E = ROOT / 'tests' / 'e2e'
# Direct script entrypoints use this explicit test-support import location.
sys.path.insert(0, str(E2E))
from workflow_binary import resolve_binary, fresh_build

TEST_NAMES = (
    'TestCleanupRetainsOperationAndStopErrors', 'TestOwnedTransportNaturalExit',
    'TestOwnedTransportCancellation', 'TestSharedConfigurationWithoutProviderOnRead',
    'TestUnsupportedCLIHasNoEffects', 'TestStopRetainsFirstOwnedErrors',
    'TestBenignSentinelDoesNotHideJoinedFailure', 'TestStopOnlyNormalizesForcedClosedRead',
    'TestPipeAllocationRollback', 'TestForegroundServerLifecycle',
    'TestForegroundServerPreCanceledAndStartFailure', 'TestMechanisms', 'TestPortable',
    'TestFailures', 'TestTrackedAndStable', 'TestCLIProcess',
    'TestOrdinaryPortableSourceAndMetadata', 'TestStoredReadPureAbsenceAndJoinedCauses',
    'TestReservedComparisonOnly', 'TestReservedAncestryAndExactMarkers',
    'TestImmutableCleanupFailureNoReceipt', 'TestStoredMetadataMissingCorrupt',
    'TestSnapshotCleanupAndFormat', 'TestRelationshipAvailabilityDistinctions',
    'TestGroupedDescribeWorkflow', 'TestGroupedSnapshotAdmission',
    'TestGroupedNoEligibleOwner', 'TestGroupedNoEligibleDoesNotReady',
    'TestGroupedPreparationFailureAndCancellation', 'TestGroupedAssignmentPresentation',
    'TestGroupedPartitionAdmission',
    'TestLiveFixturePartitionCorrespondence', 'TestLiveFixturePaginationAndEvidence',
    'TestPreparationCanonicalPartition', 'TestPreparationPersistedPartition',
    'TestPreparationExactRootJoin', 'TestPreparationOwnerRefusal',
    'TestPreparationRejectsWithoutFallback',
    'TestReturnedSourcesFrontierAndReplay', 'TestReturnedSourcesRefusalsAndChange',
    'TestReturnedSourcesReceiptTampering', 'TestReturnedSourcesLegacyCompatibility',
    'TestReturnedSourcesQueryBindingBoundary', 'TestReturnedSourcesExcludedCaptureReplay',
    'TestReturnedSourcesLocationAndCancellation', 'TestReturnedSourcePolicyConfiguration',
    'TestReturnedSourcesLanguageReadProhibition',
    'TestReturnedCacheSelectedSupply', 'TestReturnedCacheFullAcquireReplay',
    'TestRoundTrip', 'TestSourceSetIdentityAndOccurrences', 'TestValidSharedEntryRedirection',
    'TestRepresentationStrictTypes', 'TestEncodedDepthBound',
    'TestUnusedMalformedSharedRefused', 'TestIndependentReviewInvalidUTF8Carrier',
    'TestReadingRowsAndContinuations', 'TestReadingRefusesInvalidCarrier',
    'TestTableRepresentation', 'TestTableFallbackAndMutations', 'TestNestedRowAlignment',
    'TestStructureAbsentProposalWire', 'TestCompactPartitionStorageAndReading',
    'TestCompactFreshMandatorySourceValidation', 'TestCompactPartitionDetailRefusal',
    'TestCompactCoherentInputCorrespondence', 'TestCurrentFormatOfflineConsumer',
    'TestCurrentFormatConsumerRefusesBrokenPages', 'TestCompactGroupIndexRevision',
    'TestIndependentReviewEvidencePages', 'TestIndependentReviewFailedEvidenceAccess',
    'TestTablePacketCompleteOriginals', 'TestInventoryCompactStructureHelp',
    'TestTableAssignmentRows', 'TestCensusDepthParsing', 'TestCensusDepthRouting',
    'TestFittingNestedRowAtPartStart', 'TestAssignmentEconomicalMetadata',
    'TestAssignmentsPullLifecycle', 'TestAssignmentsPersistenceAndCancellation',
    'TestAssignmentsAdmission', 'TestAssignmentsConcurrentOwner', 'TestInventoryWorkCLI',
    'TestInventoryWorkPresentationReceipt', 'TestInventoryWorkTwoProcesses',
    'TestInventorySubmissionReceipt',
    'TestAssignmentNoWorkReceipts', 'TestAssignmentImmutableFenceAdmission',
    'TestAssignmentTargetedCorrectionLifecycle', 'TestAssignmentCorrectionSupersedesGrouping',
    'TestAssignmentTargetedConcurrent', 'TestInventoryTargetedCorrectionCLI',
    'TestAssignmentTargetedGroupingLifecycle', 'TestAssignmentTargetedGroupingRejections',
    'TestAssignmentTargetedGroupingArbitration', 'TestAssignmentTargetedGroupingHistory',
    'TestInventoryTargetedGroupingCLI', 'TestInventoryTargetedGroupingGuard',
    'TestSnapshotConcurrentReadPublication', 'TestSnapshotPublicationWithOpenReader',
    'TestInventoryWriterGuardLifetime', 'TestInventoryReadersWithWriterGuard',
    'TestPacketContinuationTaskLocal', 'TestPacketContinuationFreshSourceValidation',
    'TestPacketRevisionDependencies', 'TestInventorySavedOperationRecovery',
    'TestEmbeddedSkillCommand',
    'TestReadOperationSingleAdmission', 'TestReadOperationDependencyFreshness',
    'TestReadOperationArtifactFreshness', 'TestReadOperationCancellation',
    'TestReadOperationContinuation', 'TestReadOperationAuthority',
    'TestReadOperationClaimBoundary', 'TestReadOperationImmutableBinding',
    'TestInventoryReadOperationDelivery',
    'TestInventoryClaimBundleDescribe', 'TestInventoryClaimBundlePreflight',
    'TestInventoryClaimBundleDelivery', 'TestInventoryClaimBundleFailures',
    'TestInventoryClaimBundleCommittedRetry', 'TestInventoryClaimBundlePublicationRetry',
    'TestInventoryClaimBundleLifecycle',
    'TestSubmissionOperation',
    'TestPreciseSelection', 'TestPreciseSelectionEvidence', 'TestInventoryPreciseSelection',
    'TestOwnedBoundaries', 'TestOwnedConstructionOrder', 'TestOwnedIndependentProof',
    'TestOwnedOccurrenceIsolation', 'TestOwnedNormalAPIsRemainFresh', 'TestOwnedSeparateHandles',
    'TestOwnedConnectEquivalence', 'TestOwnedSeparateConnect',
    'TestOwnedAdjacencyOverlay', 'TestOwnedOverlaySeamGuard',
    'TestStrictManifestDecode', 'TestInterruptedReadDoesNotRewrite',
    'TestStrictRetainedDetail',
    'TestComparisonCancellationProgress', 'TestFamilyAccountingContent',
    'TestFamilyAccountingSinglePairPass', 'TestJaccardChainIsolateAndGaps',
    'TestUnknownNotEmptyAndSameCommunity', 'TestSharedNeighborMinimum',
    'TestCaptureObservationStatesAndDirection', 'TestCaptureAbsentAttempts',
    'TestCaptureCandidatesAndDuplicateSets', 'TestCaptureContradictorySets',
    'TestCaptureTerminalUnscored',
    'TestExplorationQueriesInternalOnly', 'TestExplorationAdmissionGuards',
    'TestExplorationSupplyCustody', 'TestExplorationRetainedPolicyIntegrity',
    'TestExplorationLiveRefusals', 'TestExplorationRootPreflight',
    'TestCensusExplorationSelection', 'TestCensusExplorationRejectsEscape',
    'TestExplorationConsumerHandoffs',
    'TestCaptureCapabilityMatrix', 'TestCaptureMethodOutcomes',
    'TestCaptureExplicitPositions', 'TestCaptureStrictReplay',
    'TestCaptureLifecycle', 'TestCaptureCLI', 'TestCaptureObservedInitialization',
    'TestCaptureRepair', 'TestCaptureExact', 'TestCaptureQualification',
    'TestCaptureGitAdmission', 'TestCaptureGitResolve', 'TestCaptureGitObjectFormat',
    'TestCaptureGitSelection', 'TestCaptureSource', 'TestCaptureSourceIdentity',
    'TestCaptureNoConfiguration', 'TestCaptureLanguageNeutral',
    'TestCaptureSourceCLI', 'TestCaptureSourceArguments',
    'TestCaptureNoConfigSubsystem', 'TestCaptureNoAnalysisInput',
    'TestCaptureReadingSource', 'TestCaptureReadingEvidence', 'TestCaptureReadingCursor',
    'TestCaptureReadingFresh', 'TestCaptureReadingUnavailable',
    'TestCaptureReadingArguments', 'TestCaptureReadingCLI',
    'TestCoordination', 'TestPairTriageRecovery', 'TestPairTriageAdmission',
    'TestPairTriageFreshEvidence', 'TestPairTriageCLI', 'TestInventoryCoordinationProcesses',
)
TEST_PATTERN = '^(' + '|'.join(TEST_NAMES) + ')$'
LIVE_TEST = 'TestLiveCensusRetainedWorkflow'
GOPLS_VERSION = 'golang.org/x/tools/gopls v0.23.0'
PACKAGES = ['./cmd/lsp-trace', './internal/server', './scripts/platformguard',
            './internal/publication', './internal/sourceobject', './inventory',
            './internal/acquisition/provider', './internal/readablejson',
            './internal/inventoryreading', './internal/retainedpath', './internal/acquisition',
            './census', './structure', './refactoring', './internal/lsp', './internal/capturegit', './internal/workcoordination']
OFFLINE = dict(GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOWORK='off',
               GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly', GOENV='off')


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def options(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--offline-only', action='store_true',
                        help='local checks only; NOT full qualification')
    parser.add_argument('--include-untracked-go', action='store_true',
                        help='local development: guard every Go file, including ignored files')
    args = parser.parse_args(argv)
    require(not os.environ.get('GITHUB_ACTIONS') or not
            (args.offline_only or args.include_untracked_go),
            'CI requires live workflow and the default tracked guard')
    return args


def new_evidence():
    EVIDENCE.mkdir(parents=True, exist_ok=True)
    return Path(tempfile.mkdtemp(prefix='run-', dir=EVIDENCE))


def provider_path(env):
    value = env.get('MINIMAL_LIVE_GOPLS', '')
    require(bool(value) and Path(value).is_absolute() and Path(value).is_file(),
            'MINIMAL_LIVE_GOPLS must name an installed absolute executable (live is required)')
    return value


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


def json_stream(text):
    decoder, objects = json.JSONDecoder(), []
    while text.strip():
        text = text.lstrip()
        obj, end = decoder.raw_decode(text)
        objects.append(obj)
        text = text[end:]
    return objects


def validate_tests(text, expected):
    require(bool(expected), 'no selected roots')
    ran, passed, packages = set(), set(), set()
    for event in json_stream(text):
        require(isinstance(event, dict), 'malformed test event')
        action = event.get('Action')
        require(action not in ('skip', 'fail', 'build-fail'), 'test skipped/failed: ' + repr(event))
        package, test = event.get('Package'), event.get('Test')
        require(action in ('start', 'run', 'pause', 'cont', 'pass', 'bench', 'output', 'build-output')
                and isinstance(package, str) and bool(package)
                and (test is None or isinstance(test, str) and bool(test)),
                'malformed test event: ' + repr(event))
        if test and '/' not in test:
            if action == 'run':
                ran.add((package, test))
            if action == 'pass':
                passed.add((package, test))
        if not test and action == 'pass':
            packages.add(package)
    require(ran == set(expected) and passed == set(expected), 'selected roots absent or unexpected')
    require(packages == {p for p, _ in expected}, 'selected package did not pass')


def selected_shards(expected):
    """Partition package-qualified roots; process budgets, not faster assertions."""
    expected = set(expected)
    require(bool(expected), 'no selected roots')
    inventory = 'lsp-trace/inventory'
    heavy = (inventory, 'TestSubmissionOperation')
    remaining = sorted(root for root in expected if root[0] == inventory and root != heavy)
    groups = [('noninventory', sorted(root for root in expected if root[0] != inventory)),
              ('inventory-submission', sorted(expected & {heavy})),
              ('inventory-a', remaining[::2]), ('inventory-b', remaining[1::2])]
    shards = []
    for name, roots in groups:
        if not roots:
            continue
        packages = [p for p in PACKAGES if 'lsp-trace/' + p[2:] in {pkg for pkg, _ in roots}]
        require({'lsp-trace/' + p[2:] for p in packages} == {pkg for pkg, _ in roots},
                'shard package absent from selection')
        pattern = '^(' + '|'.join(re.escape(n) for n in sorted({n for _, n in roots})) + ')$'
        shards.append({'name': name, 'roots': roots, 'packages': packages,
                       'pattern': pattern, 'timeout': '10m'})
    covered = [root for shard in shards for root in shard['roots']]
    require(set(covered) == expected and len(covered) == len(expected),
            'shard partition lost or duplicated roots')
    return shards


def run_selected_tests(recorder, expected, status):
    shards = selected_shards(expected)
    status['test_shards'] = shards
    for shard in shards:
        output = recorder.command(['go', 'test', '-json', *shard['packages'],
                                   '-run', shard['pattern'], '-count=1',
                                   '-timeout=' + shard['timeout']])
        validate_tests(output, set(shard['roots']))


class Recorder:
    def __init__(self, directory, env):
        self.directory, self.env, self.sequence = directory, env, 0
        self.real_run = subprocess.run

    def capture(self, args, **kwargs):
        self.sequence += 1
        stem = self.directory / ('%03d' % self.sequence)
        record = {'argv': list(map(str, args)), 'cwd': str(kwargs.get('cwd', ROOT))}
        checked = kwargs.pop('check', False)
        try:
            result = self.real_run(args, **kwargs)
            record['returncode'] = result.returncode
            for label in ('stdout', 'stderr'):
                value = getattr(result, label)
                if value is not None:
                    (stem.with_suffix('.' + label)).write_bytes(value.encode('utf-8') if isinstance(value, str) else value)
            if checked:
                result.check_returncode()
            return result
        except BaseException as exc:
            record['error'] = repr(exc)
            raise
        finally:
            stem.with_suffix('.json').write_text(json.dumps(record, indent=2), encoding='utf-8')

    def command(self, args):
        result = self.capture(args, cwd=ROOT, env=self.env, text=True, encoding='utf-8',
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        require(result.returncode == 0, 'command failed: ' + repr(args) + '\n' + result.stdout + result.stderr)
        return result.stdout


def main(argv=None):
    args = options(argv)
    evidence = new_evidence()
    env = os.environ.copy()
    env.pop('GORACE', None)
    # Keep GOOS/GOARCH so inherited cross-targets are rejected, not hidden.
    env.update(OFFLINE)
    env['MINIMAL_EVIDENCE_DIR'] = str(evidence / 'workflow')
    recorder = Recorder(evidence, env)
    status = {'status': 'failed', 'host': platform.platform(), 'python': sys.version,
              'offline': OFFLINE, 'hosted': bool(env.get('GITHUB_ACTIONS')),
              'mode': 'offline-only' if args.offline_only else 'required-live',
              'include_untracked_go': args.include_untracked_go,
              'evidence': str(evidence)}
    try:
        status['revision'] = recorder.command(['git', 'rev-parse', 'HEAD']).strip()
        status['worktree_status'] = recorder.command(['git', 'status', '--porcelain=v1', '--untracked-files=all'])
        recorder.command(['git', 'diff', '--binary', 'HEAD'])
        qualification_files = [*sorted((ROOT / 'scripts').glob('*.py')),
                               *sorted(E2E.glob('*.py')),
                               ROOT / '.github/workflows/minimal-contracts.yml',
                               ROOT / 'NATIVE-QUALIFICATION.md']
        status['qualification_files'] = {str(p.relative_to(ROOT)): hashlib.sha256(p.read_bytes()).hexdigest()
                                         for p in qualification_files}
        if not args.offline_only:
            gopls = provider_path(env)
            status['provider'] = {'path': gopls, 'version': recorder.command([gopls, 'version']).strip()}
            validate_provider(status['provider']['version'])
        tracked = recorder.command(['git', 'ls-files', '-z']).split('\0')
        tracked_go = {p for p in tracked if p.endswith('.go')}
        present_go = {p.relative_to(ROOT).as_posix() for p in ROOT.rglob('*.go')}
        if not args.include_untracked_go:
            validate_tracking(tracked_go, present_go)
        for p in ROOT.rglob('*'):
            if p.name == '.git':
                continue
            require(not p.is_symlink() and (not p.is_file() or p.stat().st_nlink == 1),
                    'source custody: link refused: ' + str(p))
        require(not re.search(r'^\s*replace\b', (ROOT / 'go.mod').read_text(), re.MULTILINE),
                'source custody: replace refused')
        goenv = json.loads(recorder.command(['go', 'env', '-json', 'GOMOD', 'GOOS', 'GOARCH',
                                           'GOHOSTOS', 'GOHOSTARCH', 'GOVERSION', 'GOEXE']))
        status['go'] = goenv
        require(Path(goenv['GOMOD']).resolve() == ROOT / 'go.mod', 'unexpected GOMOD')
        require(goenv['GOOS'] == goenv['GOHOSTOS'] and goenv['GOARCH'] == goenv['GOHOSTARCH'],
                'cross compilation is not native qualification')
        validate_dependencies(json_stream(recorder.command(['go', 'list', '-deps', '-test', '-json', *PACKAGES])), ROOT)
        guard_files = sorted(str(ROOT / p) for p in present_go) if args.include_untracked_go else []
        recorder.command(['go', 'run', './scripts/platformguard', str(ROOT), *guard_files])
        binary = resolve_binary(ROOT, env, allow_override=False,
                                query=lambda command, **kwargs: recorder.capture(command, **kwargs))
        env['MINIMAL_CLI_BINARY'] = str(binary)
        status['binary'] = str(binary)
        fresh_build(binary, lambda target: recorder.command(
            ['go', 'build', '-o', str(target), './cmd/lsp-trace']))
        status['binary_sha256'] = hashlib.sha256(binary.read_bytes()).hexdigest()
        pattern = TEST_PATTERN
        names = set(TEST_NAMES)
        expected = set()
        for package in PACKAGES:
            found = recorder.command(['go', 'test', package, '-list', pattern]).splitlines()
            roots = {line for line in found if line.startswith('Test')}
            require(bool(roots), 'no selected roots for ' + package)
            expected.update(('lsp-trace/' + package[2:], name) for name in roots)
        require({name for _, name in expected} == names, 'named checkpoint selection lost roots')
        run_selected_tests(recorder, expected, status)
        status['selected_roots'] = sorted(expected)
        if args.offline_only:
            status['status'] = 'offline-only-passed-NOT-FULL-QUALIFICATION'
            status['live'] = 'NOT RUN (explicit local mode)'
        else:
            live = {('lsp-trace/cmd/lsp-trace', LIVE_TEST)}
            validate_tests(recorder.command(['go', 'test', '-json', './cmd/lsp-trace', '-run',
                                            '^' + LIVE_TEST + '$', '-count=1']), live)
            # The harness and each actor record their own child boundaries.
            # This parent captures the Python process, not unobserved grandchildren.
            recorder.command([sys.executable, str(E2E / 'workflow_cli.py')])
            status['selected_roots'] = sorted(expected | live)
            status['status'] = 'development-live-passed-NOT-TRACKED-QUALIFICATION' if args.include_untracked_go else 'passed'
    except BaseException as exc:
        status['error'] = repr(exc)
        raise
    finally:
        (evidence / 'status.json').write_text(json.dumps(status, indent=2), encoding='utf-8')
        print(json.dumps(status, indent=2))


if __name__ == '__main__':
    main()
