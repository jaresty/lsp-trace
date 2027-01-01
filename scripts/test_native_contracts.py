"""Small negative contract tests; no Go or language-server subprocesses."""
import contextlib
import io
import json
from pathlib import Path
import tempfile
import time
import threading
import unittest
from unittest.mock import patch
import check_native_contracts as check


class NativeContracts(unittest.TestCase):
    def test_required_provider(self):
        for env in ({}, {'MINIMAL_LIVE_GOPLS': 'gopls'}):
            with self.assertRaisesRegex(RuntimeError, 'live is required'):
                check.provider_path(env)
        with tempfile.NamedTemporaryFile() as f:
            self.assertEqual(check.provider_path({'MINIMAL_LIVE_GOPLS': f.name}), f.name)
        check.validate_provider(check.GOPLS_VERSION + '\n')
        with self.assertRaisesRegex(RuntimeError, 'unexpected gopls'):
            check.validate_provider('golang.org/x/tools/gopls v0.0.0')

    def test_missing_provider_fails_default_before_go_and_records_status(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            with patch.dict(check.os.environ, {}, clear=True), \
                    patch.object(check, 'new_evidence', return_value=directory), \
                    patch.object(check.Recorder, 'command', return_value='fixture revision') as command, \
                    contextlib.redirect_stdout(io.StringIO()):
                with self.assertRaisesRegex(RuntimeError, 'live is required'):
                    check.main([])
            self.assertTrue(all(call.args[0][0] == 'git' for call in command.call_args_list))
            status = json.loads((directory / 'status.json').read_text())
            self.assertEqual(status['mode'], 'required-live')
            self.assertEqual(status['status'], 'failed')
            self.assertIn('live is required', status['error'])

    def test_main_status_persistence_keeps_primary_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            primary = RuntimeError('controlled first command failure')
            real_persist = check.persist_status
            attempts = []
            def persist(recorder, status):
                attempts.append(status['status'])
                if len(attempts) > 1:
                    raise OSError('controlled status persistence failure')
                real_persist(recorder, status)
            with patch.dict(check.os.environ, {}, clear=True), \
                    patch.object(check, 'new_evidence', return_value=directory), \
                    patch.object(check, 'persist_status', side_effect=persist), \
                    patch.object(check.Recorder, 'command', side_effect=primary), \
                    contextlib.redirect_stdout(io.StringIO()):
                with self.assertRaises(RuntimeError) as caught:
                    check.main([])
            self.assertIs(caught.exception, primary)
            self.assertIn('controlled status persistence failure', str(primary.__notes__))
            self.assertEqual(attempts, ['started', 'failed'])
            self.assertEqual(json.loads((directory / 'status.json').read_text())['status'], 'started')

    def test_untracked_including_ignored_go(self):
        check.validate_tracking({'a.go'}, {'a.go'})
        with self.assertRaisesRegex(RuntimeError, 'untracked Go'):
            check.validate_tracking({'a.go'}, {'a.go', 'ignored.go'})
        with self.assertRaisesRegex(RuntimeError, 'no tracked'):
            check.validate_tracking(set(), set())

    def test_dependency_custody(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            record = {'ImportPath': 'lsp-trace/cmd/lsp-trace', 'Dir': str(root / 'cmd'),
                      'Module': {'Main': True, 'Dir': str(root)}}
            check.validate_dependencies([record], root)
            for change in ({'Dir': str(root.parent)}, {'Module': {'Replace': {'Dir': str(root)}}},
                           {'Module': {'Main': False, 'Dir': str(root)}}, {'DepsErrors': ['broken']}):
                with self.assertRaises(RuntimeError):
                    check.validate_dependencies([dict(record, **change)], root)
            with self.assertRaisesRegex(RuntimeError, 'no candidate'):
                check.validate_dependencies([], root)

    def test_selected_test_events(self):
        expected = {('p', 'TestOne')}
        events = [{'Action': 'run', 'Package': 'p', 'Test': 'TestOne'},
                  {'Action': 'pass', 'Package': 'p', 'Test': 'TestOne'},
                  {'Action': 'pass', 'Package': 'p'}]
        encode = lambda values: '\n'.join(map(json.dumps, values))
        check.validate_tests(encode(events), expected)
        for values, selected in (([], expected), (events, set()), (events[:-1], expected),
                                 (events[1:], expected)):
            with self.assertRaises(RuntimeError):
                check.validate_tests(encode(values), selected)
        for action in ('skip', 'fail'):
            for test in ('TestOne', 'TestOne/subcase', None):
                with self.assertRaisesRegex(RuntimeError, 'skipped/failed'):
                    check.validate_tests(encode(events + [{'Action': action, 'Package': 'p', 'Test': test}]), expected)
        with self.assertRaises(ValueError):
            check.validate_tests('not JSON', expected)
        for malformed in ([], None, {}, {'Action': 'mystery', 'Package': 'p'},
                          {'Action': 'pass', 'Package': 1}):
            with self.assertRaisesRegex(RuntimeError, 'malformed'):
                check.validate_tests(encode(events + [malformed]), expected)
        unexpected = {'Action': 'run', 'Package': 'p', 'Test': 'TestUnexpected'}
        with self.assertRaisesRegex(RuntimeError, 'absent or unexpected'):
            check.validate_tests(encode(events + [unexpected]), expected)

    def test_nonzero_and_raw_capture(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            def launch(args, **kwargs):
                kwargs['stdout'].write(b'{"raw":true}')
                kwargs['stderr'].write(b'diagnostic')
                return check.subprocess.CompletedProcess(args, 7)
            recorder.real_run = launch
            with self.assertRaisesRegex(RuntimeError, 'command failed'):
                recorder.command(['controlled'])
            self.assertEqual((Path(tmp) / '001.stdout').read_text(), '{"raw":true}')
            self.assertEqual(json.loads((Path(tmp) / '001.json').read_text())['returncode'], 7)
            def success(args, **kwargs):
                kwargs['stdout'].write(b'ok')
                return check.subprocess.CompletedProcess(args, 0)
            recorder.real_run = success
            self.assertEqual(recorder.command(['controlled']), 'ok')

    def test_single_selection_owner(self):
        self.assertIn('TestOwnedTransportCancellation', check.TEST_NAMES)
        self.assertEqual({n for n in check.TEST_NAMES if n.startswith('TestLiveFixture')}, {
            'TestLiveFixturePartitionCorrespondence', 'TestLiveFixturePaginationAndEvidence'})
        self.assertNotIn(check.LIVE_TEST, check.TEST_NAMES)
        self.assertTrue({'TestPreparationCanonicalPartition', 'TestPreparationPersistedPartition',
                         'TestPreparationExactRootJoin', 'TestPreparationOwnerRefusal',
                         'TestPreparationRejectsWithoutFallback'}.issubset(check.TEST_NAMES))
        self.assertTrue({'TestReturnedSourcesFrontierAndReplay', 'TestReturnedSourcesRefusalsAndChange',
                         'TestReturnedSourcesReceiptTampering', 'TestReturnedSourcesLegacyCompatibility',
                         'TestReturnedSourcesQueryBindingBoundary', 'TestReturnedSourcesExcludedCaptureReplay',
                         'TestReturnedSourcesLocationAndCancellation',
                         'TestReturnedSourcePolicyConfiguration',
                         'TestReturnedSourcesLanguageReadProhibition'}.issubset(check.TEST_NAMES))
        self.assertEqual({name for name in check.TEST_NAMES if name.startswith('TestGrouped')}, {
            'TestGroupedDescribeWorkflow', 'TestGroupedSnapshotAdmission',
            'TestGroupedNoEligibleOwner', 'TestGroupedNoEligibleDoesNotReady',
            'TestGroupedPreparationFailureAndCancellation', 'TestGroupedAssignmentPresentation',
            'TestGroupedPartitionAdmission'})
        self.assertEqual({name for name in check.TEST_NAMES if name.startswith('TestReturnedCache')}, {
            'TestReturnedCacheSelectedSupply', 'TestReturnedCacheFullAcquireReplay'})
        self.assertFalse({'TestReviewedReferenceSource', 'TestReviewedReferenceMalformedBinding',
                          'TestReviewedReferenceSelectionAndCorrection'} & set(check.TEST_NAMES))
        self.assertIn('./internal/acquisition/provider', check.PACKAGES)
        self.assertTrue({'./internal/readablejson', './internal/inventoryreading'}.issubset(check.PACKAGES))
        self.assertTrue({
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
        }.issubset(check.TEST_NAMES))
        self.assertFalse({'TestRetainedInput', 'TestConsumerCodecBridge', 'TestOfflineBlockedCommunity',
                          'TestOfflineTableAssignmentWindows'} & set(check.TEST_NAMES))
        self.assertNotIn('./internal/inventoryconsumer', check.PACKAGES)
        self.assertTrue({
            'TestSnapshotConcurrentReadPublication', 'TestSnapshotPublicationWithOpenReader',
            'TestInventoryWriterGuardLifetime', 'TestInventoryReadersWithWriterGuard',
            'TestPacketContinuationTaskLocal', 'TestPacketContinuationFreshSourceValidation',
            'TestPacketRevisionDependencies', 'TestInventorySavedOperationRecovery',
        }.issubset(check.TEST_NAMES))
        self.assertIn('TestEmbeddedSkillCommand', check.TEST_NAMES)
        self.assertTrue({
            'TestReadOperationSingleAdmission', 'TestReadOperationDependencyFreshness',
            'TestReadOperationArtifactFreshness', 'TestReadOperationCancellation',
            'TestReadOperationContinuation', 'TestReadOperationAuthority',
            'TestReadOperationClaimBoundary', 'TestReadOperationImmutableBinding',
            'TestInventoryReadOperationDelivery',
        }.issubset(check.TEST_NAMES))
        self.assertTrue({
            'TestInventoryClaimBundleDescribe', 'TestInventoryClaimBundlePreflight',
            'TestInventoryClaimBundleDelivery', 'TestInventoryClaimBundleFailures',
            'TestInventoryClaimBundleCommittedRetry', 'TestInventoryClaimBundlePublicationRetry',
            'TestInventoryClaimBundleLifecycle',
        }.issubset(check.TEST_NAMES))
        self.assertIn('TestSubmissionOperation', check.TEST_NAMES)
        self.assertTrue({'TestPreciseSelection', 'TestPreciseSelectionEvidence',
                         'TestInventoryPreciseSelection'}.issubset(check.TEST_NAMES))
        self.assertTrue({
            'TestOwnedBoundaries', 'TestOwnedConstructionOrder', 'TestOwnedIndependentProof',
            'TestOwnedOccurrenceIsolation', 'TestOwnedNormalAPIsRemainFresh', 'TestOwnedSeparateHandles',
            'TestOwnedConnectEquivalence', 'TestOwnedSeparateConnect',
            'TestOwnedAdjacencyOverlay', 'TestOwnedOverlaySeamGuard',
        }.issubset(check.TEST_NAMES))
        self.assertTrue({'./internal/retainedpath', './internal/acquisition'}.issubset(check.PACKAGES))
        self.assertTrue({
            'TestAssignmentTargetedGroupingLifecycle', 'TestAssignmentTargetedGroupingRejections',
            'TestAssignmentTargetedGroupingArbitration', 'TestAssignmentTargetedGroupingHistory',
            'TestInventoryTargetedGroupingCLI', 'TestInventoryTargetedGroupingGuard',
        }.issubset(check.TEST_NAMES))
        self.assertEqual(len(check.PACKAGES), 19)
        self.assertEqual(len(check.TEST_NAMES), len(set(check.TEST_NAMES)))
        import check_checkpoint
        self.assertIs(check_checkpoint.main, check.main)

    def test_current_owner_and_exploration_selection(self):
        selected = {
            './census': {'TestStrictManifestDecode', 'TestInterruptedReadDoesNotRewrite'},
            './structure': {'TestStrictRetainedDetail'},
            './refactoring': {
                'TestComparisonCancellationProgress', 'TestFamilyAccountingContent',
                'TestFamilyAccountingSinglePairPass', 'TestJaccardChainIsolateAndGaps',
                'TestUnknownNotEmptyAndSameCommunity', 'TestSharedNeighborMinimum',
                'TestCaptureObservationStatesAndDirection', 'TestCaptureAbsentAttempts',
                'TestCaptureCandidatesAndDuplicateSets', 'TestCaptureContradictorySets',
                'TestCaptureTerminalUnscored'},
            './internal/acquisition/provider': {
                'TestExplorationQueriesInternalOnly', 'TestExplorationAdmissionGuards',
                'TestExplorationSupplyCustody', 'TestExplorationRetainedPolicyIntegrity',
                'TestExplorationLiveRefusals', 'TestExplorationRootPreflight'},
            './cmd/lsp-trace': {
                'TestCensusExplorationSelection', 'TestCensusExplorationRejectsEscape',
                'TestExplorationConsumerHandoffs'},
        }
        import re
        for package, names in selected.items():
            with self.subTest(package=package):
                self.assertIn(package, check.PACKAGES)
                self.assertTrue(names.issubset(check.TEST_NAMES), names - set(check.TEST_NAMES))
                for name in names:
                    self.assertIsNotNone(re.fullmatch(check.TEST_PATTERN, name))
                    self.assertIsNone(re.fullmatch(check.TEST_PATTERN, name + 'NotSelected'))
        retired = {'TestObservationStatesAndDirection',
                   'TestDuplicateEntriesAndContradictoryObservations',
                   'TestMissingReturnedSourceIsPartial'}
        self.assertTrue(retired.isdisjoint(check.TEST_NAMES))
        self.assertEqual(check.LIVE_TEST, 'TestLiveCensusRetainedWorkflow')
        self.assertEqual(check.GOPLS_VERSION, 'golang.org/x/tools/gopls v0.23.0')

    def test_explicit_local_modes_never_downgrade_ci(self):
        with patch.dict(check.os.environ, {}, clear=True):
            self.assertFalse(check.options([]).offline_only)
            self.assertFalse(check.options([]).include_untracked_go)
            self.assertTrue(check.options(['--offline-only']).offline_only)
            self.assertTrue(check.options(['--include-untracked-go']).include_untracked_go)
        with patch.dict(check.os.environ, {'GITHUB_ACTIONS': 'true'}):
            for flag in ('--offline-only', '--include-untracked-go'):
                with self.assertRaisesRegex(RuntimeError, 'CI requires live'):
                    check.options([flag])

    def test_unique_evidence_runs(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(check, 'EVIDENCE', Path(tmp)):
            first, second = check.new_evidence(), check.new_evidence()
            self.assertNotEqual(first, second)
            self.assertTrue(first.is_dir() and second.is_dir())

    def test_actual_python_subprocess_receipt(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), check.os.environ.copy())
            output = recorder.command([check.sys.executable, '-c',
                                       'import sys; print("child stdout"); print("child stderr", file=sys.stderr)'])
            self.assertEqual(output, 'child stdout\n')
            self.assertEqual((Path(tmp) / '001.stderr').read_text(), 'child stderr\n')

    def test_e2e_entrypoints_resolve_from_unrelated_cwd(self):
        # No provider, no binary, no live subprocess: imports must succeed first.
        with tempfile.TemporaryDirectory() as tmp:
            env = check.os.environ.copy()
            env.pop('MINIMAL_LIVE_GOPLS', None)
            p = check.subprocess.run([check.sys.executable, str(check.E2E / 'workflow_cli.py')],
                                     cwd=tmp, env=env, capture_output=True, text=True)
            self.assertNotEqual(p.returncode, 0)
            self.assertIn('set MINIMAL_LIVE_GOPLS', p.stderr)
            self.assertNotIn('ModuleNotFoundError', p.stderr)
            p = check.subprocess.run([check.sys.executable, str(check.E2E / 'workflow_actor.py'),
                                     'relative', 'directory', 'run', '{}', 'author', 'valid'],
                                     cwd=tmp, env=env, capture_output=True, text=True)
            self.assertNotEqual(p.returncode, 0)
            self.assertIn('absolute executable path', p.stderr)

    def test_checked_failure_keeps_raw_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            with self.assertRaises(check.subprocess.CalledProcessError):
                recorder.capture([check.sys.executable, '-c', 'print("raw failure"); raise SystemExit(3)'],
                                 capture_output=True, check=True)
            self.assertEqual((Path(tmp) / '001.stdout').read_text(), 'raw failure\n')


class ShardContracts(unittest.TestCase):
    PACKAGES = ['./b', './inventory', './a', './cmd/lsp-trace']
    ROOTS = {'./b': {'TestSame', 'TestSubmissionOperation'},
             './inventory': {'TestSubmissionOperation', 'TestA', 'TestB', 'TestC', 'TestSame'},
             './a': {'TestSame', 'TestOnlyA'},
             './cmd/lsp-trace': {'TestA', 'TestB', 'TestSame', 'TestSubmissionOperation'}}

    def expected(self):
        return {('lsp-trace/' + p[2:], n) for p, names in self.ROOTS.items() for n in names}

    def test_partition_exact_deterministic(self):
        expected = self.expected()
        with patch.object(check, 'PACKAGES', self.PACKAGES):
            shards = check.selected_shards(expected)
            self.assertEqual(shards, check.selected_shards(list(reversed(sorted(expected)))))
        flat = [root for shard in shards for root in shard['roots']]
        self.assertEqual(set(flat), expected)
        self.assertEqual(len(flat), len(expected))
        self.assertTrue(all(shard['roots'] and shard['packages'] for shard in shards))
        self.assertEqual(shards[0]['packages'], ['./b', './a'])
        self.assertEqual([s['name'] for s in shards],
                         ['core', 'cli-a', 'cli-b', 'inventory-submission', 'inventory-a', 'inventory-b'])
        self.assertEqual(shards[3]['roots'], [('lsp-trace/inventory', 'TestSubmissionOperation')])
        self.assertIn(('lsp-trace/b', 'TestSubmissionOperation'), shards[0]['roots'])
        self.assertEqual([n for _, n in shards[1]['roots']], ['TestA', 'TestSame'])
        self.assertEqual([n for _, n in shards[2]['roots']], ['TestB', 'TestSubmissionOperation'])
        self.assertEqual([n for _, n in shards[4]['roots']], ['TestA', 'TestC'])
        self.assertEqual([n for _, n in shards[5]['roots']], ['TestB', 'TestSame'])
        self.assertEqual(sum(n == 'TestSame' for _, n in flat), 4)

    def test_partition_empty_groups_and_unknown_package(self):
        with patch.object(check, 'PACKAGES', self.PACKAGES):
            for root in [('lsp-trace/a', 'TestSame'),
                         ('lsp-trace/inventory', 'TestSubmissionOperation'),
                         ('lsp-trace/inventory', 'TestOnly')]:
                shards = check.selected_shards({root})
                self.assertEqual(len(shards), 1)
                self.assertEqual(shards[0]['roots'], [root])
            for expected in (set(), {('unknown/package', 'TestLost')}):
                with self.assertRaises(RuntimeError):
                    check.selected_shards(expected)

    def test_partition_escaped_anchored_pattern(self):
        with patch.object(check, 'PACKAGES', self.PACKAGES):
            shard, = check.selected_shards({('lsp-trace/b', 'TestA.+'), ('lsp-trace/b', 'TestB')})
        self.assertEqual(shard['pattern'], r'^(TestA\.\+|TestB)$')
        for name in ('TestA.+', 'TestB'):
            self.assertIsNotNone(check.re.fullmatch(shard['pattern'], name))
        for name in ('TestAxx', 'TestBExtra', 'OtherTestB'):
            self.assertIsNone(check.re.fullmatch(shard['pattern'], name))

    def fake_main(self, fault=None, live=True, lane='all', untracked=False,
                  discovery_transform=None, event_transform=None):
        # Exercise the real main success/failure boundary with no Go/provider process.
        calls, selected, live_calls, workflow_calls = [], [], [], []
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            for name, content in [('go.mod', 'module lsp-trace\n'), ('fixture.go', 'package fixture\n'),
                                  ('NATIVE-QUALIFICATION.md', 'fixture'),
                                  ('.github/workflows/minimal-contracts.yml', 'fixture'),
                                  ('binary', 'fixture binary'), ('gopls', 'fixture provider')]:
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(content, encoding='utf-8')
            def command(argv):
                retained = json.loads((root / 'status.json').read_text())
                self.assertEqual(retained['status'], 'started')
                self.assertEqual(retained['lane'], lane)
                if not calls:
                    self.assertEqual(retained['validated_roots'], [])
                    self.assertEqual(retained['planned_roots'], [])
                calls.append(argv)
                if argv[:3] == ['git', 'ls-files', '-z']:
                    return 'fixture.go\0'
                if argv[0] == 'git':
                    return 'fixture' if argv[1] == 'rev-parse' else ''
                if argv == [str(root / 'gopls'), 'version']:
                    return 'wrong provider' if fault == 'provider' else check.GOPLS_VERSION
                if argv[:2] == ['go', 'env']:
                    return json.dumps({'GOMOD': str(root / 'go.mod'), 'GOOS': 'fixture',
                                       'GOHOSTOS': 'other' if fault == 'native' else 'fixture',
                                       'GOARCH': 'fixture', 'GOHOSTARCH': 'fixture'})
                if argv[:2] == ['go', 'list']:
                    return json.dumps({'ImportPath': 'lsp-trace/fixture', 'Dir': str(root),
                                       'Module': {'Main': fault != 'dependency', 'Dir': str(root)}})
                if argv[:2] in (['go', 'run'], ['go', 'build']):
                    return ''
                if argv[:2] == ['go', 'test'] and '-list' in argv:
                    names = self.ROOTS[argv[2]]
                    if fault == 'discovery' and argv[2] == './b':
                        names = set()
                    if discovery_transform:
                        names = discovery_transform(argv[2], set(names))
                    return '\n'.join(sorted(names)) + '\nok fixture'
                if argv[:3] == ['go', 'test', '-json']:
                    pattern = argv[argv.index('-run') + 1]
                    if pattern == '^' + check.LIVE_TEST + '$':
                        self.assertEqual(retained['live'], 'started')
                        live_calls.append(len(selected))
                        roots = {('lsp-trace/cmd/lsp-trace', check.LIVE_TEST)}
                    else:
                        self.assertEqual(len(retained['completed_shards']), len(selected))
                        self.assertTrue(retained['planned_roots'])
                        self.assertEqual(retained['selected_roots'], retained['validated_roots'])
                        selected.append(argv)
                        packages = argv[3:argv.index('-run')]
                        roots = {('lsp-trace/' + p[2:], n) for p in packages
                                 for n in self.ROOTS[p] if check.re.fullmatch(pattern, n)}
                    events = [{'Action': action, 'Package': p, 'Test': n}
                              for p, n in sorted(roots) for action in ('run', 'pass')]
                    events += [{'Action': 'pass', 'Package': p} for p in sorted({p for p, _ in roots})]
                    if fault == 'live-root' and pattern == '^' + check.LIVE_TEST + '$':
                        events.append({'Action': 'skip', 'Package': 'lsp-trace/cmd/lsp-trace', 'Test': check.LIVE_TEST})
                    if fault and len(selected) == 2:
                        if fault == 'command':
                            raise RuntimeError('controlled command failed')
                        if fault == 'omitted':
                            events = [e for e in events if 'Test' not in e]
                        elif fault == 'unexpected':
                            events.append({'Action': 'run', 'Package': 'lsp-trace/inventory', 'Test': 'TestUnexpected'})
                        elif fault in ('fail', 'skip'):
                            events.append({'Action': fault, 'Package': 'lsp-trace/inventory', 'Test': 'TestSubmissionOperation/child'})
                        elif fault == 'package':
                            events = [e for e in events if 'Test' in e]
                        elif fault == 'run':
                            events = [e for e in events if e['Action'] != 'run']
                    if event_transform:
                        events = event_transform(events)
                    return '\n'.join(map(json.dumps, events))
                if argv[0] == check.sys.executable:
                    self.assertEqual(retained['live'], 'Go root passed; Python workflow pending')
                    self.assertIn(['lsp-trace/cmd/lsp-trace', check.LIVE_TEST], retained['validated_roots'])
                    workflow_calls.append(len(selected))
                    if fault == 'workflow':
                        raise RuntimeError('controlled workflow failure')
                    return ''
                raise AssertionError('unexpected fake command: ' + repr(argv))
            names = sorted({n for names in self.ROOTS.values() for n in names})
            pattern = '^(' + '|'.join(names) + ')$'
            if fault == 'tracking':
                (root / 'untracked.go').write_text('package fixture\n')
            if fault == 'custody':
                (root / 'go.mod').write_text('module lsp-trace\nreplace other => ../other\n')
            argv = ['--lane', lane]
            if not live:
                argv.append('--offline-only')
            if untracked:
                argv.append('--include-untracked-go')
            def build(binary, action):
                action(binary)
                if fault == 'build':
                    raise RuntimeError('controlled build failure')
            with patch.object(check, 'ROOT', root), patch.object(check, 'E2E', root / 'e2e'), \
                    patch.object(check, 'PACKAGES', self.PACKAGES), patch.object(check, 'TEST_NAMES', names), \
                    patch.object(check, 'PORTABLE_REGRESSION_ROOTS', getattr(self, 'REGRESSION_ROOTS', ())), \
                    patch.object(check, 'TEST_PATTERN', pattern), patch.object(check, 'new_evidence', return_value=root), \
                    patch.object(check, 'resolve_binary', return_value=root / 'binary'), \
                    patch.object(check, 'fresh_build', side_effect=build), patch.object(check.Recorder, 'command', side_effect=command), \
                    patch.dict(check.os.environ, {'MINIMAL_LIVE_GOPLS': str(root / 'gopls')}, clear=True), \
                    contextlib.redirect_stdout(io.StringIO()):
                if fault or discovery_transform or event_transform:
                    with self.assertRaises(RuntimeError):
                        check.main(argv)
                else:
                    check.main(argv)
            status = json.loads((root / 'status.json').read_text())
        if not (fault or discovery_transform or event_transform):
            self.assertIn(['go', 'list', '-deps', '-test', '-json', *self.PACKAGES], calls)
            self.assertEqual([c[2] for c in calls if c[:2] == ['go', 'test'] and '-list' in c], self.PACKAGES)
            for prefix in (['git', 'ls-files'], ['go', 'env'], ['go', 'run'], ['go', 'build']):
                self.assertTrue(any(c[:2] == prefix for c in calls), prefix)
            self.assertEqual(any(c[-1] == 'version' for c in calls), live)
        return status, selected, live_calls, workflow_calls

    def test_main_process_sharding(self):
        status, commands, live, workflow = self.fake_main()
        self.assertEqual(len(commands), 6, 'P1 selected execution must use six nonempty processes')
        expected_members = [{r for r in self.expected() if r[0] not in ('lsp-trace/inventory', 'lsp-trace/cmd/lsp-trace')},
                            {('lsp-trace/cmd/lsp-trace', n) for n in ('TestA', 'TestSame')},
                            {('lsp-trace/cmd/lsp-trace', n) for n in ('TestB', 'TestSubmissionOperation')},
                            {('lsp-trace/inventory', 'TestSubmissionOperation')},
                            {('lsp-trace/inventory', n) for n in ('TestA', 'TestC')},
                            {('lsp-trace/inventory', n) for n in ('TestB', 'TestSame')}]
        for i, (argv, members) in enumerate(zip(commands, expected_members)):
            packages = ['./b', './a'] if i == 0 else (['./cmd/lsp-trace'] if i in (1, 2) else ['./inventory'])
            pattern = '^(' + '|'.join(check.re.escape(n) for n in sorted({n for _, n in members})) + ')$'
            self.assertEqual(argv, ['go', 'test', '-json', *packages, '-run', pattern, '-count=1', '-timeout=10m'])
            self.assertEqual(status['test_shards'][i]['roots'], [list(r) for r in sorted(members)])
            self.assertEqual(status['test_shards'][i]['timeout'], '10m')
        self.assertEqual(status['status'], 'passed')
        self.assertEqual(status['selected_roots'], [list(r) for r in sorted(self.expected() | {('lsp-trace/cmd/lsp-trace', check.LIVE_TEST)})])
        self.assertEqual(live, [6])
        self.assertEqual(workflow, [6])
        offline, _, live, workflow = self.fake_main(live=False)
        self.assertEqual(offline['status'], 'offline-only-passed-NOT-FULL-QUALIFICATION')
        self.assertEqual(offline['selected_roots'], [list(r) for r in sorted(self.expected())])
        self.assertEqual((live, workflow), ([], []))

    def test_main_shard_failure_never_succeeds(self):
        for fault in ('omitted', 'unexpected', 'fail', 'skip', 'package', 'run', 'command'):
            with self.subTest(fault=fault):
                status, commands, live, workflow = self.fake_main(fault)
                self.assertEqual(status['status'], 'failed')
                self.assertEqual(status['selected_roots'], status['validated_roots'])
                self.assertEqual(status['completed_shards'], ['core'])
                self.assertNotEqual(status['planned_roots'], status['validated_roots'])
                self.assertIn('error', status)
                self.assertEqual(len(commands), 2)
                self.assertEqual((live, workflow), ([], []))


class LaneContracts(unittest.TestCase):
    PACKAGES, ROOTS = ShardContracts.PACKAGES, ShardContracts.ROOTS
    expected, fake_main = ShardContracts.expected, ShardContracts.fake_main
    LANES = ('core', 'cli-a', 'cli-b', 'inventory-submission', 'inventory-a', 'inventory-b', 'live')

    def test_all_lane_dispatch_and_status(self):
        with patch.object(check, 'PACKAGES', self.PACKAGES):
            partitions = {s['name']: s['roots'] for s in check.selected_shards(self.expected())}
        for lane in self.LANES:
            with self.subTest(lane=lane):
                status, commands, live, workflow = self.fake_main(lane=lane)
                roots = ({('lsp-trace/cmd/lsp-trace', check.LIVE_TEST)} if lane == 'live'
                         else set(partitions[lane]))
                self.assertEqual(status['status'], 'lane-passed-NOT-FULL-QUALIFICATION')
                self.assertEqual(status['lane'], lane)
                self.assertEqual(status['planned_roots'], [list(r) for r in sorted(roots)])
                self.assertEqual(status['validated_roots'], status['planned_roots'])
                self.assertEqual(status['selected_roots'], status['validated_roots'])
                self.assertEqual(status['discovered_roots'], [list(r) for r in sorted(self.expected())])
                self.assertEqual(len(commands), 0 if lane == 'live' else 1)
                self.assertEqual(live, [0] if lane == 'live' else [])
                self.assertEqual(workflow, live)
                self.assertEqual(status['live'], 'passed' if lane == 'live' else 'NOT RUN (selected lane)')
                self.assertEqual(status['completed_shards'], [] if lane == 'live' else [lane])

    def test_every_lane_global_failures(self):
        for lane in self.LANES:
            for fault in ('provider', 'native', 'dependency', 'tracking', 'custody', 'build', 'discovery'):
                with self.subTest(lane=lane, fault=fault):
                    status, commands, live, workflow = self.fake_main(fault=fault, lane=lane)
                    self.assertEqual(status['status'], 'failed')
                    self.assertEqual(status['validated_roots'], [])
                    self.assertEqual((commands, live, workflow), ([], [], []))

    def test_local_lane_and_all_modes(self):
        status, _, live, workflow = self.fake_main(lane='cli-a', live=False)
        self.assertEqual(status['status'], 'offline-only-passed-NOT-FULL-QUALIFICATION')
        self.assertEqual((live, workflow), ([], []))
        status, _, _, _ = self.fake_main(untracked=True)
        self.assertEqual(status['status'], 'development-live-passed-NOT-TRACKED-QUALIFICATION')
        status, _, _, _ = self.fake_main(lane='cli-b', untracked=True)
        self.assertEqual(status['status'], 'lane-passed-NOT-FULL-QUALIFICATION')
        self.assertTrue(status['include_untracked_go'])

    def test_live_failure_preserves_only_validated_roots(self):
        for lane in ('all', 'live'):
            for fault in ('live-root', 'workflow'):
                with self.subTest(lane=lane, fault=fault):
                    status, _, live, workflow = self.fake_main(fault=fault, lane=lane)
                    self.assertEqual(status['status'], 'failed')
                    self.assertEqual(len(live), 1)
                    self.assertEqual(len(workflow), int(fault == 'workflow'))
                    root = ['lsp-trace/cmd/lsp-trace', check.LIVE_TEST]
                    self.assertIn(root, status['planned_roots'])
                    self.assertEqual(root in status['validated_roots'], fault == 'workflow')
                    self.assertNotEqual(status['live'], 'passed')

    def test_invalid_lanes_before_effects(self):
        for argv in (['--lane', 'unknown'], ['--lane', 'live', '--offline-only']):
            with self.subTest(argv=argv), patch.dict(check.os.environ, {}, clear=True), \
                    patch.object(check, 'new_evidence') as evidence, \
                    patch.object(check.subprocess, 'run') as run, contextlib.redirect_stderr(io.StringIO()):
                with self.assertRaises((SystemExit, RuntimeError)):
                    check.main(argv)
                evidence.assert_not_called()
                run.assert_not_called()
        with patch.dict(check.os.environ, {}, clear=True):
            self.assertEqual(check.options([]).lane, 'all')
            for lane in ('all', *self.LANES):
                self.assertEqual(check.options(['--lane', lane]).lane, lane)
        with patch.dict(check.os.environ, {'GITHUB_ACTIONS': 'true'}):
            for lane in ('all', *self.LANES):
                for flag in ('--offline-only', '--include-untracked-go'):
                    with self.assertRaises(RuntimeError):
                        check.options(['--lane', lane, flag])

    def test_requested_empty_shard_refused(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(check, 'PACKAGES', self.PACKAGES):
            recorder = check.Recorder(Path(tmp), {})
            with patch.object(recorder, 'command') as command:
                with self.assertRaisesRegex(RuntimeError, 'empty.*cli-b'):
                    check.run_selected_tests(recorder, {('lsp-trace/a', 'TestSame')},
                                             {'lane': 'cli-b', 'validated_roots': [], 'completed_shards': []})
                command.assert_not_called()


# Independent expected bindings: do not derive the oracle from the runner manifest.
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


class PortableRegressionContracts(unittest.TestCase):
    REGRESSION_ROOTS = PORTABLE_REGRESSION_ROOTS
    PACKAGES = [*ShardContracts.PACKAGES, './internal/capturegit', './census',
                './structure', './internal/testgit', './internal/sourceposition']
    ROOTS = {p: set(names) for p, names in ShardContracts.ROOTS.items()}
    for _package, _name in REGRESSION_ROOTS:
        # A surviving root prevents the package-nonempty guard from concealing a
        # missing/misplaced required tuple, including the single-root package.
        ROOTS.setdefault('./' + _package.removeprefix('lsp-trace/'), {'TestSame'}).add(_name)
    expected, fake_main = ShardContracts.expected, ShardContracts.fake_main

    def test_literal_manifest_names_packages_and_anchors(self):
        self.assertEqual(tuple(check.PORTABLE_REGRESSION_ROOTS), self.REGRESSION_ROOTS)
        self.assertEqual(len(self.REGRESSION_ROOTS), 52)
        self.assertEqual(len(set(self.REGRESSION_ROOTS)), 52)
        self.assertEqual(len({p for p, _ in self.REGRESSION_ROOTS}), 7)
        self.assertEqual(len(check.TEST_NAMES), 247)
        self.assertEqual(len(set(check.TEST_NAMES)), 247)
        self.assertEqual(check.PACKAGES, [
            './cmd/lsp-trace', './internal/server', './scripts/platformguard',
            './internal/publication', './internal/sourceobject', './inventory',
            './internal/acquisition/provider', './internal/readablejson',
            './internal/inventoryreading', './internal/retainedpath', './internal/acquisition',
            './census', './structure', './refactoring', './internal/lsp',
            './internal/capturegit', './internal/workcoordination',
            './internal/testgit', './internal/sourceposition'])
        self.assertNotIn('TestInventoryReadLifetimeNative', check.TEST_NAMES)
        self.assertIsNone(check.re.fullmatch(check.TEST_PATTERN, 'TestInventoryReadLifetimeNative'))
        for _, name in self.REGRESSION_ROOTS:
            self.assertIn(name, check.TEST_NAMES)
            self.assertIsNotNone(check.re.fullmatch(check.TEST_PATTERN, name))
            for extension in (name + 'Extra', 'Prefix' + name, name + '/child'):
                self.assertIsNone(check.re.fullmatch(check.TEST_PATTERN, extension))

    def test_static_original_membership_fingerprints_and_production_command(self):
        # Static declaration accounting, not native discovery/qualification. The
        # hashes pin all 202 old tuples, independently of current shard routing.
        found = set()
        for package in check.PACKAGES:
            for path in (check.ROOT / package[2:]).glob('*_test.go'):
                names = check.re.findall(r'^func (Test\w+)\(', path.read_text(encoding='utf-8'), check.re.MULTILINE)
                found.update(('lsp-trace/' + package[2:], n) for n in names if n in check.TEST_NAMES)
        old = found - set(self.REGRESSION_ROOTS)
        def digest(roots):
            return check.hashlib.sha256(json.dumps(sorted(roots), separators=(',', ':')).encode()).hexdigest()
        self.assertEqual(len(found), 254)
        self.assertEqual(len(old), 202)
        self.assertEqual(digest(old), '6c01374edbe00968ff5f08c19c247b6483ab5e43fcffcdf5bd25d25f866f6a67')
        shards = check.selected_shards(found)
        self.assertEqual([(s['name'], len(s['roots']), digest(s['roots'])) for s in shards[:-1]], [
            ('core', 102, 'e8c7a1e691437fcf991343b030ba65ecf9a6fbd6ea077e43224c6a2114b31ad8'),
            ('cli-a', 24, 'a1d771481005090c0ce7ce37f14b9ce40d221274e6be15d2b49c819f8ecf4f38'),
            ('cli-b', 23, 'f0708af4171d06ed4615404176fc2f43521cb903f2ff71eecf8c946f54929825'),
            ('inventory-submission', 1, '5e98a014e4b6943311351c711685896dee193e729df61b4e8a401a8bc242db92'),
            ('inventory-a', 26, 'bd40a0489c8898c98f59f7f6462e631d74548016b064abf128ffc53f89ca20e2'),
            ('inventory-b', 26, '08698d30556a5485c53144880dcfce000677cdbdce4a92a3873bc7a5b1206d08'),
        ])
        pattern = '^(' + '|'.join(check.re.escape(n) for n in sorted(n for _, n in self.REGRESSION_ROOTS)) + ')$'
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            events = [{'Action': a, 'Package': p, 'Test': n}
                      for p, n in self.REGRESSION_ROOTS for a in ('run', 'pass')]
            events += [{'Action': 'pass', 'Package': p} for p in {p for p, _ in self.REGRESSION_ROOTS}]
            status = {'lane': 'portable-regressions', 'validated_roots': [], 'completed_shards': []}
            with patch.object(recorder, 'command', return_value='\n'.join(map(json.dumps, events))) as command:
                check.run_selected_tests(recorder, found, status)
            command.assert_called_once_with([
                'go', 'test', '-json', './cmd/lsp-trace', './inventory', './census', './structure',
                './internal/capturegit', './internal/testgit', './internal/sourceposition',
                '-run', pattern, '-count=1', '-timeout=10m'])
        self.assertEqual(status['validated_roots'], sorted(self.REGRESSION_ROOTS))

    def test_regression_pattern_escapes_names(self):
        roots = {('lsp-trace/internal/testgit', 'TestLiteral.+')}
        with patch.object(check, 'PORTABLE_REGRESSION_ROOTS', roots):
            shard, = check.lane_shards(roots, 'portable-regressions')
        self.assertEqual(shard['pattern'], r'^(TestLiteral\.\+)$')
        self.assertIsNotNone(check.re.fullmatch(shard['pattern'], 'TestLiteral.+'))
        for name in ('TestLiteralZZ', 'TestLiteral.+Extra', 'PrefixTestLiteral.+'):
            self.assertIsNone(check.re.fullmatch(shard['pattern'], name))

    def test_old_fixture_partitions_unchanged_with_additions(self):
        old = ShardContracts.expected(self)
        # Remove only the literal additions, not all roots sharing their packages.
        old -= set(self.REGRESSION_ROOTS)
        with patch.object(check, 'PACKAGES', self.PACKAGES):
            before = check.selected_shards(old)
            after = check.selected_shards(self.expected())
        self.assertEqual(before, after[:-1])
        self.assertEqual([s['name'] for s in before], list(LaneContracts.LANES[:-1]))
        self.assertEqual(after[-1]['name'], 'portable-regressions')
        self.assertEqual(set(after[-1]['roots']), set(self.REGRESSION_ROOTS))
        flattened = [r for s in after for r in s['roots']]
        self.assertEqual(set(flattened), self.expected())
        self.assertEqual(len(flattened), len(set(flattened)))
        # Keep the existing fixture's independently pinned parity expectations.
        for name, roots in (
            ('cli-a', [('lsp-trace/cmd/lsp-trace', 'TestA'), ('lsp-trace/cmd/lsp-trace', 'TestSame')]),
            ('cli-b', [('lsp-trace/cmd/lsp-trace', 'TestB'), ('lsp-trace/cmd/lsp-trace', 'TestSubmissionOperation')]),
            ('inventory-a', [('lsp-trace/inventory', 'TestA'), ('lsp-trace/inventory', 'TestC')]),
            ('inventory-b', [('lsp-trace/inventory', 'TestB'), ('lsp-trace/inventory', 'TestSame')]),
        ):
            self.assertEqual(next(s['roots'] for s in after if s['name'] == name), roots)

    def test_additive_regressions_preserve_all_previous_lane_memberships(self):
        # Pin every additive transition: eight batch/locator roots, then five
        # historical commit-type fact roots; no prior lane member moves.
        for previous_count, current_count in ((19, 29), (29, 39), (39, 47), (47, 52)):
            with self.subTest(previous=previous_count, current=current_count):
                previous = self.REGRESSION_ROOTS[:previous_count]
                current = self.REGRESSION_ROOTS[:current_count]
                additions = set(current) - set(previous)
                self.assertEqual(len(previous), previous_count)
                self.assertEqual(len(current), current_count)
                self.assertEqual(len(additions), current_count - previous_count)
                selected = self.expected() - set(self.REGRESSION_ROOTS[current_count:])
                old = selected - additions
                with patch.object(check, 'PACKAGES', self.PACKAGES):
                    with patch.object(check, 'PORTABLE_REGRESSION_ROOTS', previous):
                        before = check.selected_shards(old)
                    with patch.object(check, 'PORTABLE_REGRESSION_ROOTS', current):
                        after = check.selected_shards(selected)
                self.assertEqual(before[:-1], after[:-1])
                self.assertEqual(set(before[-1]['roots']), set(previous))
                self.assertEqual(set(after[-1]['roots']) - additions, set(before[-1]['roots']))
                self.assertEqual([s['name'] for s in before], [s['name'] for s in after])
                self.assertTrue(all(s['timeout'] == '10m' for s in before + after))

    def test_exact_regression_command_receipts_and_isolation(self):
        status, commands, live, workflow = self.fake_main(lane='portable-regressions')
        pattern = '^(' + '|'.join(check.re.escape(n) for n in sorted(n for _, n in self.REGRESSION_ROOTS)) + ')$'
        packages = ['./inventory', './cmd/lsp-trace', './internal/capturegit', './census',
                    './structure', './internal/testgit', './internal/sourceposition']
        self.assertEqual(commands, [['go', 'test', '-json', *packages, '-run', pattern,
                                     '-count=1', '-timeout=10m']])
        self.assertEqual((live, workflow), ([], []))
        self.assertEqual(status['status'], 'lane-passed-NOT-FULL-QUALIFICATION')
        self.assertEqual(status['completed_shards'], ['portable-regressions'])
        self.assertEqual(status['planned_roots'], [list(r) for r in sorted(self.REGRESSION_ROOTS)])
        self.assertEqual(status['validated_roots'], status['planned_roots'])
        self.assertEqual(status['selected_roots'], status['validated_roots'])
        self.assertEqual(status['discovered_roots'], [list(r) for r in sorted(self.expected())])
        all_status, all_commands, live, workflow = self.fake_main()
        self.assertEqual(len(all_commands), 7)
        self.assertEqual(all_commands[-1], commands[0])
        self.assertEqual(all_status['completed_shards'], [*LaneContracts.LANES[:-1], 'portable-regressions'])
        self.assertEqual((live, workflow), ([7], [7]))
        self.assertEqual(all_status['status'], 'passed')
        live_status, selected, live, workflow = self.fake_main(lane='live')
        self.assertEqual(selected, [])
        self.assertEqual((live, workflow), ([0], [0]))
        self.assertEqual(live_status['validated_roots'], [['lsp-trace/cmd/lsp-trace', check.LIVE_TEST]])

    def test_each_discovery_binding_required_before_every_lane_dispatch(self):
        for package, name in self.REGRESSION_ROOTS:
            local = './' + package.removeprefix('lsp-trace/')
            for mutation in ('missing', 'wrong-package', 'duplicate-binding'):
                def transform(p, names):
                    if p == local and mutation != 'duplicate-binding':
                        names.remove(name)
                    if p == './b' and mutation != 'missing':
                        names.add(name)
                    self.assertTrue(names, 'package stays nonempty')
                    return names
                for lane in ('all', *LaneContracts.LANES, 'portable-regressions'):
                    with self.subTest(root=(package, name), mutation=mutation, lane=lane):
                        status, selected, live, workflow = self.fake_main(
                            lane=lane, discovery_transform=transform)
                        self.assertEqual(status['status'], 'failed')
                        self.assertEqual(status['planned_roots'], [])
                        self.assertEqual(status['validated_roots'], [])
                        self.assertEqual(status['completed_shards'], [])
                        self.assertEqual((selected, live, workflow), ([], [], []))

    def test_each_regression_event_failure_never_claims_validation(self):
        for package, name in self.REGRESSION_ROOTS:
            for mutation in ('missing-run', 'missing-pass', 'wrong-package', 'skip', 'fail', 'package-pass'):
                def transform(events):
                    result = []
                    for event in events:
                        same = (event.get('Package'), event.get('Test')) == (package, name)
                        if same and mutation == 'missing-' + event['Action']:
                            continue
                        if mutation == 'package-pass' and event == {'Action': 'pass', 'Package': package}:
                            continue
                        if same and mutation == 'wrong-package':
                            event = dict(event, Package='lsp-trace/elsewhere')
                        result.append(event)
                    if mutation in ('skip', 'fail'):
                        result.append({'Action': mutation, 'Package': package, 'Test': name + '/child'})
                    return result
                with self.subTest(root=(package, name), mutation=mutation):
                    status, selected, live, workflow = self.fake_main(
                        lane='portable-regressions', event_transform=transform)
                    self.assertEqual(len(selected), 1)
                    self.assertEqual(status['status'], 'failed')
                    self.assertEqual(status['planned_roots'], [list(r) for r in sorted(self.REGRESSION_ROOTS)])
                    self.assertEqual(status['validated_roots'], [])
                    self.assertEqual(status['selected_roots'], [])
                    self.assertEqual(status['completed_shards'], [])
                    self.assertEqual((live, workflow), ([], []))

    def test_malformed_and_unexpected_regression_events(self):
        for extra in (None, {}, {'Action': 'mystery', 'Package': 'lsp-trace/inventory'},
                      {'Action': 'run', 'Package': 'lsp-trace/inventory', 'Test': 'TestUnexpected'}):
            with self.subTest(extra=extra):
                status, _, live, workflow = self.fake_main(
                    lane='portable-regressions', event_transform=lambda events: events + [extra])
                self.assertEqual(status['status'], 'failed')
                self.assertEqual(status['validated_roots'], [])
                self.assertEqual((live, workflow), ([], []))

    def test_new_lane_retains_global_preflight_checks(self):
        for fault in ('provider', 'native', 'dependency', 'tracking', 'custody', 'build', 'discovery'):
            with self.subTest(fault=fault):
                status, selected, live, workflow = self.fake_main(fault=fault, lane='portable-regressions')
                self.assertEqual(status['status'], 'failed')
                self.assertEqual(status['validated_roots'], [])
                self.assertEqual((selected, live, workflow), ([], [], []))
        with patch.dict(check.os.environ, {'GITHUB_ACTIONS': 'true'}):
            for flag in ('--offline-only', '--include-untracked-go'):
                with self.assertRaises(RuntimeError):
                    check.options(['--lane', 'portable-regressions', flag])

    def test_empty_regression_lane_refused_before_dispatch(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(check, 'PACKAGES', self.PACKAGES):
            recorder = check.Recorder(Path(tmp), {})
            with patch.object(recorder, 'command') as command:
                with self.assertRaisesRegex(RuntimeError, 'empty.*portable-regressions'):
                    check.run_selected_tests(recorder, {('lsp-trace/b', 'TestSame')},
                                             {'lane': 'portable-regressions', 'validated_roots': [],
                                              'completed_shards': []})
                command.assert_not_called()


class DurableRecorderContracts(unittest.TestCase):
    def test_started_receipt_and_raw_bytes_visible_before_return(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            recorder = check.Recorder(root, {})
            def launch(args, **kwargs):
                self.assertTrue((root / '001.json').is_file(), 'started receipt must precede launch')
                receipt = json.loads((root / '001.json').read_text())
                self.assertEqual(receipt['status'], 'started')
                self.assertIsNone(receipt['returncode'])
                self.assertEqual(receipt['argv'], ['controlled'])
                self.assertEqual(receipt['cwd'], str(Path.cwd()))
                self.assertTrue((root / '001.stdout').is_file())
                self.assertTrue((root / '001.stderr').is_file())
                self.assertNotIn('capture_output', kwargs)
                self.assertFalse(kwargs.get('check', False))
                for label in ('stdout', 'stderr'):
                    self.assertNotEqual(kwargs[label], check.subprocess.PIPE)
                    kwargs[label].write(b'partial\xff\r\n')
                    self.assertEqual((root / ('001.' + label)).read_bytes(), b'partial\xff\r\n')
                return check.subprocess.CompletedProcess(args, 0)
            recorder.real_run = launch
            result = recorder.capture(['controlled'], capture_output=True)
            self.assertEqual(result.stdout, b'partial\xff\r\n')
            self.assertEqual(result.stderr, result.stdout)
            self.assertEqual(json.loads((root / '001.json').read_text())['status'], 'completed')
            self.assertEqual(sorted(p.name for p in root.iterdir()), ['001.json', '001.stderr', '001.stdout'])

    def test_text_binary_encoding_and_newlines(self):
        script = 'import os; os.write(1, b"a\\r\\nb\\rc\\n\\xff"); os.write(2, b"err\\r\\n")'
        for kwargs in ({}, {'text': True, 'encoding': 'latin-1'},
                       {'universal_newlines': True, 'encoding': 'utf-8', 'errors': 'replace'},
                       {'encoding': 'latin-1'}, {'text': True}):
            with self.subTest(kwargs=kwargs), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                command = [check.sys.executable, '-c', script if kwargs != {'text': True} else 'print("ok")']
                expected = check.subprocess.run(command, capture_output=True, **kwargs)
                actual = recorder.capture(command, capture_output=True, check=True, **kwargs)
                self.assertEqual((actual.args, actual.returncode, actual.stdout, actual.stderr),
                                 (expected.args, expected.returncode, expected.stdout, expected.stderr))
                if kwargs != {'text': True}:
                    self.assertEqual((Path(tmp) / '001.stdout').read_bytes(), b'a\r\nb\rc\n\xff')

    def test_input_compatibility(self):
        for payload, kwargs in ((b'\xff\r\n', {}), ('hello\n', {'text': True, 'encoding': 'utf-8'})):
            with tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                result = recorder.capture([check.sys.executable, '-c',
                                           'import sys; sys.stdout.buffer.write(sys.stdin.buffer.read())'],
                                          input=payload, capture_output=True, **kwargs)
                self.assertEqual(result.stdout, payload)

    def test_checked_failure_has_actual_returncode_and_streams(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            with self.assertRaises(check.subprocess.CalledProcessError) as caught:
                recorder.capture([check.sys.executable, '-c',
                                  'import sys; sys.stdout.buffer.write(b"failure\\n"); sys.stderr.buffer.write(b"diagnostic\\n"); sys.exit(7)'],
                                 capture_output=True, text=True, check=True)
            self.assertEqual((caught.exception.returncode, caught.exception.stdout, caught.exception.stderr),
                             (7, 'failure\n', 'diagnostic\n'))
            receipt = json.loads((Path(tmp) / '001.json').read_text())
            self.assertEqual(receipt['returncode'], 7)
            self.assertIn('CalledProcessError', receipt['error'])
            self.assertEqual((Path(tmp) / '001.stdout').read_bytes(), b'failure\n')

    def test_errors_unknown_returncode_and_partial_output(self):
        for failure in (FileNotFoundError('missing executable'), KeyboardInterrupt(),
                        check.subprocess.TimeoutExpired(['controlled'], 1)):
            with self.subTest(failure=type(failure)), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                recorder = check.Recorder(root, {})
                def launch(*args, **kwargs):
                    kwargs['stdout'].write(b'partial')
                    raise failure
                recorder.real_run = launch
                with self.assertRaises(type(failure)) as caught:
                    recorder.capture(['controlled'], capture_output=True)
                self.assertIs(caught.exception, failure)
                receipt = json.loads((root / '001.json').read_text())
                self.assertIsNone(receipt['returncode'])
                self.assertEqual(receipt['status'], 'error')
                self.assertEqual((root / '001.stdout').read_bytes(), b'partial')
                if isinstance(failure, check.subprocess.TimeoutExpired):
                    self.assertEqual(failure.output, b'partial')
                    self.assertEqual(failure.stderr, b'')

    def test_real_launch_and_decode_failures(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            recorder = check.Recorder(root, {})
            with self.assertRaises(OSError):
                recorder.capture([str(root / 'missing-executable')], capture_output=True)
            self.assertIsNone(json.loads((root / '001.json').read_text())['returncode'])
            with self.assertRaises(UnicodeDecodeError):
                recorder.capture([check.sys.executable, '-c', 'import os; os.write(1, b"\\xff")'],
                                 capture_output=True, text=True, encoding='utf-8')
            self.assertEqual(json.loads((root / '002.json').read_text())['returncode'], 0)
            self.assertEqual((root / '002.stdout').read_bytes(), b'\xff')

    def test_incompatible_kwargs_rejected_without_launch(self):
        for kwargs in ({}, {'stdout': check.subprocess.PIPE}, {'capture_output': True, 'stdout': check.subprocess.PIPE},
                       {'stdout': check.subprocess.PIPE, 'stderr': check.subprocess.STDOUT},
                       {'capture_output': True, 'text': False, 'universal_newlines': True}):
            with self.subTest(kwargs=kwargs), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                with patch.object(recorder, 'real_run') as run:
                    with self.assertRaises((ValueError, TypeError)):
                        recorder.capture(['controlled'], **kwargs)
                    run.assert_not_called()

    def test_final_persistence_does_not_mask_primary(self):
        for primary in (RuntimeError('primary'), None):
            with self.subTest(primary=primary), tempfile.TemporaryDirectory() as tmp:
                recorder = check.Recorder(Path(tmp), {})
                def launch(*args, **kwargs):
                    if primary:
                        raise primary
                    return check.subprocess.CompletedProcess(args[0], 0)
                recorder.real_run = launch
                real_replace = check.os.replace
                count = 0
                def replace(source, target):
                    nonlocal count
                    count += 1
                    if count == 2:
                        raise OSError('receipt persistence failure')
                    real_replace(source, target)
                with patch.object(check.os, 'replace', side_effect=replace):
                    with self.assertRaises(RuntimeError if primary else OSError) as caught:
                        recorder.capture(['controlled'], capture_output=True)
                if primary:
                    self.assertIs(caught.exception, primary)
                    self.assertIn('receipt persistence failure', str(caught.exception.__notes__))
                receipt = json.loads((Path(tmp) / '001.json').read_text())
                self.assertEqual(receipt['status'], 'started')
                self.assertIsNone(receipt['returncode'])

    def test_large_raw_output_is_not_truncated(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = check.Recorder(Path(tmp), {})
            size = 1024 * 1024 + 31
            result = recorder.capture([check.sys.executable, '-c',
                                       'import sys; n=int(sys.argv[1]); '
                                       'sys.stdout.buffer.write(b"x"*n); sys.stderr.buffer.write(b"y"*n)', str(size)],
                                      capture_output=True, check=True)
            self.assertEqual(result.stdout, b'x' * size)
            self.assertEqual(result.stderr, b'y' * size)
            self.assertEqual((Path(tmp) / '001.stdout').read_bytes(), result.stdout)
            self.assertEqual((Path(tmp) / '001.stderr').read_bytes(), result.stderr)

    def test_resolver_uses_real_capture_api(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            recorder = check.Recorder(root, {})
            def launch(args, **kwargs):
                self.assertEqual(args[:3], ['go', 'env', '-json'])
                self.assertTrue(kwargs['text'])
                kwargs['stdout'].write(json.dumps(dict(GOEXE='.suffix', GOOS='host', GOARCH='arch',
                                                       GOHOSTOS='host', GOHOSTARCH='arch')).encode())
                return check.subprocess.CompletedProcess(args, 0)
            recorder.real_run = launch
            self.assertEqual(check.resolve_binary(root, {}, allow_override=False, query=recorder.capture),
                             root.resolve() / 'evidence/lsp-trace.suffix')
            self.assertEqual(json.loads((root / '001.json').read_text())['returncode'], 0)

    def test_real_child_partial_evidence_while_blocked(self):
        # The helper is our immediate Python child; release/timeout/join own its lifetime.
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            release = root / 'release'
            script = ('import os,pathlib,sys,time; '
                      'os.write(1,b"partial stdout\\n"); os.write(2,b"partial stderr\\n"); '
                      'release=pathlib.Path(sys.argv[1]); deadline=time.monotonic()+8\n'
                      'while not release.exists() and time.monotonic()<deadline: time.sleep(.01)\n'
                      'sys.exit(0 if release.exists() else 9)')
            recorder = check.Recorder(root, {})
            results, failures = [], []
            def execute():
                try:
                    results.append(recorder.capture([check.sys.executable, '-c', script, str(release)],
                                                     capture_output=True, timeout=10))
                except BaseException as exc:
                    failures.append(exc)
            worker = threading.Thread(target=execute)
            worker.start()
            try:
                deadline = time.monotonic() + 5
                while time.monotonic() < deadline:
                    if all((root / ('001.' + label)).exists() and (root / ('001.' + label)).stat().st_size
                           for label in ('stdout', 'stderr')):
                        break
                    time.sleep(.01)
                self.assertTrue(worker.is_alive(), 'child must still be blocked')
                self.assertEqual((root / '001.stdout').read_bytes(), b'partial stdout\n')
                self.assertEqual((root / '001.stderr').read_bytes(), b'partial stderr\n')
                self.assertEqual(json.loads((root / '001.json').read_text())['status'], 'started')
            finally:
                release.touch()
                worker.join(timeout=12)
            self.assertFalse(worker.is_alive(), 'owned child cleanup must complete')
            self.assertEqual(failures, [])
            self.assertEqual(results[0].returncode, 0)


class PreflightContracts(unittest.TestCase):
    STEPS = (
        ('Validate qualification guard', 'qualification-guard',
         ['-s', 'scripts', '-p', 'test_native_contracts.py', '-v']),
        ('Validate e2e support contracts', 'e2e-support',
         ['-s', 'tests/e2e', '-p', 'test_*.py', '-v']),
    )

    def wrapper(self, name):
        # Deliberately bounded to these named steps, not a general YAML parser.
        workflow = Path(__file__).resolve().parents[1] / '.github/workflows/minimal-contracts.yml'
        lines = workflow.read_text(encoding='utf-8').splitlines()
        start = lines.index('      - name: ' + name) + 1
        self.assertEqual(lines[start], '        shell: python {0}')
        run = lines.index('        run: |', start)
        body = []
        for line in lines[run + 1:]:
            if line and not line.startswith('          '):
                break
            body.append(line[10:])
        return compile('\n'.join(body), str(workflow) + ':' + name, 'exec')

    def test_workflow_matrix_and_aggregate(self):
        workflow = (Path(__file__).resolve().parents[1] / '.github/workflows/minimal-contracts.yml').read_text()
        self.assertIn('  push:\n  pull_request:\n  workflow_dispatch:\n', workflow)
        self.assertIn('        os: [ubuntu-latest, macos-latest, windows-latest]', workflow)
        self.assertIn('        lane: [core, cli-a, cli-b, inventory-submission, inventory-a, inventory-b, live, portable-regressions]', workflow)
        axes = {key: [v.strip() for v in
                workflow.split('        ' + key + ': [', 1)[1].split(']', 1)[0].split(',')]
                for key in ('os', 'lane')}
        self.assertEqual(len(axes['os']) * len(axes['lane']), 24)
        self.assertEqual(axes['lane'][:-1], list(LaneContracts.LANES))
        self.assertIn('    name: native (${{ matrix.os }}, ${{ matrix.lane }})', workflow)
        self.assertIn('      fail-fast: false', workflow)
        self.assertEqual(workflow.count('    timeout-minutes: 20'), 1)
        self.assertIn('run: python scripts/check_native_contracts.py --lane ${{ matrix.lane }}', workflow)
        self.assertIn('name: minimal-contracts-${{ matrix.os }}-${{ matrix.lane }}', workflow)
        self.assertIn('      - name: Retain raw native qualification evidence\n        if: always()', workflow)
        self.assertIn('          if-no-files-found: error', workflow)
        aggregate = workflow.split('  native-qualified:\n', 1)[1]
        self.assertIn('    name: native-qualified', aggregate)
        self.assertIn('    needs: native', aggregate)
        self.assertIn('    if: always()', aggregate)
        self.assertIn('NATIVE_RESULT: ${{ needs.native.result }}', aggregate)
        self.assertNotIn('--offline-only', workflow)
        self.assertNotIn('--include-untracked-go', workflow)
        code = self.wrapper('Require entire native matrix')
        for result in ('success', 'failure', 'cancelled', 'skipped', '', 'unknown'):
            with self.subTest(result=result), patch.dict(check.os.environ, {'NATIVE_RESULT': result}, clear=True):
                if result == 'success':
                    exec(code, {})
                else:
                    with self.assertRaises(SystemExit) as caught:
                        exec(code, {})
                    self.assertNotEqual(caught.exception.code, 0)

    def test_workflow_preflight_evidence_and_propagation(self):
        payload = b'child stdout\nchild stderr\nnon-UTF8: \xff\n'
        for name, stem, selection in self.STEPS:
            code = self.wrapper(name)
            for outcome in (0, 7, 'startup-error'):
                for binary_stdout in (False, True):
                    with self.subTest(step=name, outcome=outcome, binary_stdout=binary_stdout), \
                            tempfile.TemporaryDirectory() as tmp:
                        root = Path(tmp)
                        directory = root / 'evidence/native/preflight'
                        log = directory / (stem + '.log')
                        record = directory / (stem + '.json')
                        argv = [check.sys.executable, '-m', 'unittest', 'discover', *selection]
                        failure = OSError('controlled launch failure')
                        def launch(command, *, stdout, stderr):
                            self.assertEqual(command, argv)
                            self.assertEqual(stderr, check.subprocess.STDOUT)
                            self.assertTrue(log.is_file())
                            self.assertEqual(json.loads(record.read_text(encoding='utf-8')),
                                             {'argv': argv, 'status': 'started', 'returncode': None})
                            if outcome == 'startup-error':
                                raise failure
                            stdout.write(payload)
                            return check.subprocess.CompletedProcess(command, outcome)
                        stream = io.TextIOWrapper(io.BytesIO(), encoding='utf-8') if binary_stdout else io.StringIO()
                        with contextlib.chdir(root), contextlib.redirect_stdout(stream), \
                                patch.object(check.subprocess, 'run', side_effect=launch) as run:
                            if outcome == 'startup-error':
                                with self.assertRaises(OSError) as raised:
                                    exec(code, {})
                                self.assertIs(raised.exception, failure)
                            else:
                                with self.assertRaises(SystemExit) as raised:
                                    exec(code, {})
                                self.assertEqual(raised.exception.code, outcome)
                        run.assert_called_once()
                        receipt = json.loads(record.read_text(encoding='utf-8'))
                        self.assertEqual(receipt['argv'], argv)
                        retained = log.read_bytes()
                        if outcome == 'startup-error':
                            self.assertEqual(receipt['status'], 'launch-or-wrapper-error')
                            self.assertIsNone(receipt['returncode'])
                            self.assertEqual(receipt['error'], repr(failure))
                            self.assertIn(b'Traceback (most recent call last)', retained)
                            self.assertIn(b'OSError: controlled launch failure', retained)
                        else:
                            self.assertEqual(receipt['status'], 'completed')
                            self.assertEqual(receipt['returncode'], outcome)
                            self.assertEqual(retained, payload)
                        stream.flush()
                        if binary_stdout:
                            self.assertEqual(stream.buffer.getvalue(), retained)
                        else:
                            self.assertEqual(stream.getvalue(), retained.decode('utf-8', errors='replace'))
                        stream.close()


class CaptureSelectorContracts(unittest.TestCase):
    def test_capture_selector_count(self):
        self.assertEqual(len(check.TEST_NAMES), 247, 'P6 exact selector cardinality')

    def test_capture_git_package(self):
        self.assertIn('./internal/capturegit', check.PACKAGES, 'P7 Git capture package')

    def test_capture_lsp_package(self):
        self.assertIn('./internal/lsp', check.PACKAGES, 'P6 observed initialization package')


def _capture_selector_test(root):
    def test(self):
        self.assertIn(root, check.TEST_NAMES, f'P6 capture selector root {root}')
    return test


for _capture_root in (
    'TestCaptureCapabilityMatrix', 'TestCaptureMethodOutcomes',
    'TestCaptureExplicitPositions', 'TestCaptureStrictReplay',
    'TestCaptureLifecycle', 'TestCaptureCLI',
    'TestCaptureObservedInitialization', 'TestCaptureRepair',
    'TestCaptureExact', 'TestCaptureQualification',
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
):
    setattr(CaptureSelectorContracts, 'test_capture_selector_' + _capture_root,
            _capture_selector_test(_capture_root))


if __name__ == '__main__':
    unittest.main()
