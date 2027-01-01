#!/usr/bin/env python3
"""Native qualification; Python standard library only. No installs or OS branches."""
from pathlib import Path
import argparse
import hashlib
import io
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
# Package identity is part of this additive coverage contract. Derive its name
# selector here rather than maintaining a second independent name list.
PORTABLE_REGRESSION_ROOTS = (
    ('lsp-trace/internal/testgit', 'TestForwarding'),
    ('lsp-trace/internal/testgit', 'TestWaitOwnershipObservation'),
    ('lsp-trace/internal/capturegit', 'TestReadScopePriorPolicyCompatibility'),
    ('lsp-trace/internal/capturegit', 'TestReadScopeConcurrent'),
    ('lsp-trace/internal/capturegit', 'TestReadScopeActiveCancellation'),
    ('lsp-trace/inventory', 'TestReadLifetimeOwnership'),
    ('lsp-trace/inventory', 'TestReadLifetimeContextBoundary'),
    ('lsp-trace/inventory', 'TestReadLifetimePairedMetrics'),
    ('lsp-trace/cmd/lsp-trace', 'TestInventoryClaimRawNormalization'),
    ('lsp-trace/internal/sourceposition', 'TestNestedExtent'),
    ('lsp-trace/census', 'TestCaptureSymbolsNestedIdentity'),
    ('lsp-trace/census', 'TestCaptureSymbolsCorrelationRepeatedGroups'),
    ('lsp-trace/census', 'TestCaptureSymbolsEncoding'),
    ('lsp-trace/structure', 'TestCaptureNestedObservedExtents'),
    ('lsp-trace/structure', 'TestCaptureNestedProjectionPermutations'),
    ('lsp-trace/structure', 'TestCaptureCrossingObservedExtents'),
    ('lsp-trace/structure', 'TestCaptureNestedVersionRevalidation'),
    ('lsp-trace/inventory', 'TestCaptureNestedInventoryReading'),
    ('lsp-trace/inventory', 'TestCaptureNestedOldPolicyCursor'),
    ('lsp-trace/census', 'TestCaptureProjectionScopeReuse'),
    ('lsp-trace/census', 'TestCaptureProjectionScopeFailureRepair'),
    ('lsp-trace/census', 'TestCaptureProjectionScopeQualification'),
    ('lsp-trace/census', 'TestCaptureProjectionScopeFirstUse'),
    ('lsp-trace/census', 'TestCaptureProjectionScopeOwnership'),
    ('lsp-trace/census', 'TestCaptureProjectionScopeDependencies'),
    ('lsp-trace/inventory', 'TestReopenAdmissionOnce'),
    ('lsp-trace/inventory', 'TestReopenAdmissionFreshDependencies'),
    ('lsp-trace/inventory', 'TestReopenAdmissionSnapshotBranches'),
    ('lsp-trace/inventory', 'TestSubmissionBodyScope'),
    ('lsp-trace/census', 'TestCaptureExactOccurrenceClosure'),
    ('lsp-trace/census', 'TestCaptureExactOccurrenceUnrelatedFault'),
    ('lsp-trace/census', 'TestCaptureExactOccurrenceBindingContexts'),
    ('lsp-trace/census', 'TestCaptureExactOccurrenceEqualBytesAndSupport'),
    ('lsp-trace/census', 'TestCaptureExactOccurrenceDecodeContext'),
    ('lsp-trace/census', 'TestCaptureExactOccurrenceIntegrityAndScope'),
    ('lsp-trace/census', 'TestCaptureExactReadScopeReuse'),
    ('lsp-trace/census', 'TestCaptureExactReadScopeOwnership'),
    ('lsp-trace/census', 'TestCaptureExactReadScopeFirstUse'),
    ('lsp-trace/census', 'TestCaptureExactReadScopeQualification'),
    ('lsp-trace/internal/capturegit', 'TestBlobBatchFraming'),
    ('lsp-trace/internal/capturegit', 'TestBlobBatchClassification'),
    ('lsp-trace/internal/capturegit', 'TestBlobBatchCancellation'),
    ('lsp-trace/internal/capturegit', 'TestCombinedLocator'),
    ('lsp-trace/internal/capturegit', 'TestBatchNativeCompatibility'),
    ('lsp-trace/internal/capturegit', 'TestStatelessBindingCounts'),
    ('lsp-trace/internal/capturegit', 'TestBlobBatchWaited'),
    ('lsp-trace/internal/capturegit', 'TestBlobBatchPreCanceled'),
    ('lsp-trace/internal/capturegit', 'TestCommitScopeNativeCounts'),
    ('lsp-trace/internal/capturegit', 'TestCommitScopeFreshRefusals'),
    ('lsp-trace/internal/capturegit', 'TestCommitScopeHistoricalType'),
    ('lsp-trace/internal/capturegit', 'TestCommitScopeSuccessPublication'),
    ('lsp-trace/internal/capturegit', 'TestCommitScopeFactOwnership'),
)
TEST_NAMES += tuple(name for _, name in PORTABLE_REGRESSION_ROOTS)
TEST_PATTERN = '^(' + '|'.join(re.escape(name) for name in TEST_NAMES) + ')$'
LIVE_TEST = 'TestLiveCensusRetainedWorkflow'
GOPLS_VERSION = 'golang.org/x/tools/gopls v0.23.0'
PACKAGES = ['./cmd/lsp-trace', './internal/server', './scripts/platformguard',
            './internal/publication', './internal/sourceobject', './inventory',
            './internal/acquisition/provider', './internal/readablejson',
            './internal/inventoryreading', './internal/retainedpath', './internal/acquisition',
            './census', './structure', './refactoring', './internal/lsp', './internal/capturegit', './internal/workcoordination',
            './internal/testgit', './internal/sourceposition']
SHARD_NAMES = ('core', 'cli-a', 'cli-b', 'inventory-submission', 'inventory-a', 'inventory-b',
               'portable-regressions')
LANES = ('all', *SHARD_NAMES, 'live')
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
    parser.add_argument('--lane', choices=LANES, default='all',
                        help='one CI lane, or all lanes sequentially (default); one lane is NOT full qualification')
    args = parser.parse_args(argv)
    require(not (args.lane == 'live' and args.offline_only),
            '--lane live is incompatible with --offline-only')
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
    # Subtract before alternating: adding a CLI/inventory root must not reshuffle
    # any of the six existing process memberships.
    regressions = expected & set(PORTABLE_REGRESSION_ROOTS)
    existing = expected - regressions
    inventory, cli = 'lsp-trace/inventory', 'lsp-trace/cmd/lsp-trace'
    heavy = (inventory, 'TestSubmissionOperation')
    remaining = sorted(root for root in existing if root[0] == inventory and root != heavy)
    cli_roots = sorted(root for root in existing if root[0] == cli)
    groups = [('core', sorted(root for root in existing if root[0] not in (inventory, cli))),
              ('cli-a', cli_roots[::2]), ('cli-b', cli_roots[1::2]),
              ('inventory-submission', sorted(existing & {heavy})),
              ('inventory-a', remaining[::2]), ('inventory-b', remaining[1::2]),
              ('portable-regressions', sorted(regressions))]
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


def lane_shards(expected, lane):
    require(lane in LANES, 'unknown lane: ' + lane)
    shards = selected_shards(expected)
    if lane in SHARD_NAMES:
        shards = [shard for shard in shards if shard['name'] == lane]
        require(bool(shards), 'requested empty shard: ' + lane)
    return [] if lane == 'live' else shards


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


def run_selected_tests(recorder, expected, status):
    shards = lane_shards(expected, status['lane'])
    status['test_shards'] = shards
    persist_status(recorder, status)
    for shard in shards:
        output = recorder.command(['go', 'test', '-json', *shard['packages'],
                                   '-run', shard['pattern'], '-count=1',
                                   '-timeout=' + shard['timeout']])
        validate_tests(output, set(shard['roots']))
        status['validated_roots'] = sorted(set(map(tuple, status['validated_roots'])) | set(shard['roots']))
        status['selected_roots'] = status['validated_roots']
        status['completed_shards'].append(shard['name'])
        persist_status(recorder, status)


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


def main(argv=None):
    args = options(argv)
    evidence = new_evidence()
    env = os.environ.copy()
    env.pop('GORACE', None)
    # Keep GOOS/GOARCH so inherited cross-targets are rejected, not hidden.
    env.update(OFFLINE)
    env['MINIMAL_EVIDENCE_DIR'] = str(evidence / 'workflow')
    recorder = Recorder(evidence, env)
    status = {'status': 'started', 'host': platform.platform(), 'python': sys.version,
              'offline': OFFLINE, 'hosted': bool(env.get('GITHUB_ACTIONS')),
              'mode': 'offline-only' if args.offline_only else 'required-live',
              'include_untracked_go': args.include_untracked_go, 'lane': args.lane,
              'evidence': str(evidence), 'planned_roots': [], 'validated_roots': [],
              'selected_roots': [], 'completed_shards': [], 'test_shards': [],
              'live': 'NOT RUN'}
    primary = None
    persist_status(recorder, status)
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
        added_names = {name for _, name in PORTABLE_REGRESSION_ROOTS}
        require({root for root in expected if root[1] in added_names} == set(PORTABLE_REGRESSION_ROOTS),
                'portable regression discovery has missing or unexpected package bindings')
        status['discovered_roots'] = sorted(expected)
        shards = lane_shards(expected, args.lane)
        run_live = not args.offline_only and args.lane in ('all', 'live')
        live = {('lsp-trace/cmd/lsp-trace', LIVE_TEST)} if run_live else set()
        status['planned_roots'] = sorted({root for shard in shards for root in shard['roots']} | live)
        run_selected_tests(recorder, expected, status)
        if args.offline_only:
            status['status'] = 'offline-only-passed-NOT-FULL-QUALIFICATION'
            status['live'] = 'NOT RUN (explicit local mode)'
        elif run_live:
            status['live'] = 'started'
            persist_status(recorder, status)
            validate_tests(recorder.command(['go', 'test', '-json', './cmd/lsp-trace', '-run',
                                            '^' + LIVE_TEST + '$', '-count=1']), live)
            status['validated_roots'] = sorted(set(map(tuple, status['validated_roots'])) | live)
            status['selected_roots'] = status['validated_roots']
            status['live'] = 'Go root passed; Python workflow pending'
            persist_status(recorder, status)
            # The harness and each actor record their own child boundaries.
            # This parent captures the Python process, not unobserved grandchildren.
            recorder.command([sys.executable, str(E2E / 'workflow_cli.py')])
            status['live'] = 'passed'
            status['status'] = ('lane-passed-NOT-FULL-QUALIFICATION' if args.lane != 'all' else
                                'development-live-passed-NOT-TRACKED-QUALIFICATION' if args.include_untracked_go else 'passed')
        else:
            status['live'] = 'NOT RUN (selected lane)'
            status['status'] = 'lane-passed-NOT-FULL-QUALIFICATION'
    except BaseException as exc:
        primary = exc
        status.update(status='failed', error=repr(exc))
        raise
    finally:
        try:
            persist_status(recorder, status)
            print(json.dumps(status, indent=2))
        except BaseException as persistence_error:
            if primary is None:
                raise
            primary.add_note('status persistence failed: ' + repr(persistence_error))


if __name__ == '__main__':
    main()
