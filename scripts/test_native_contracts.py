"""Small negative contract tests; no Go or language-server subprocesses."""
import contextlib
import io
import json
from pathlib import Path
import tempfile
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
            recorder.real_run = lambda *a, **k: check.subprocess.CompletedProcess(a[0], 7, '{"raw":true}', 'diagnostic')
            with self.assertRaisesRegex(RuntimeError, 'command failed'):
                recorder.command(['controlled'])
            self.assertEqual((Path(tmp) / '001.stdout').read_text(), '{"raw":true}')
            self.assertEqual(json.loads((Path(tmp) / '001.json').read_text())['returncode'], 7)
            recorder.real_run = lambda *a, **k: check.subprocess.CompletedProcess(a[0], 0, 'ok', '')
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
        self.assertEqual(len(check.PACKAGES), 17)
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
    PACKAGES = ['./b', './inventory', './a']
    ROOTS = {'./b': {'TestSame', 'TestSubmissionOperation'},
             './inventory': {'TestSubmissionOperation', 'TestA', 'TestB', 'TestC', 'TestSame'},
             './a': {'TestSame', 'TestOnlyA'}}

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
        self.assertEqual(shards[1]['roots'], [('lsp-trace/inventory', 'TestSubmissionOperation')])
        self.assertIn(('lsp-trace/b', 'TestSubmissionOperation'), shards[0]['roots'])
        self.assertEqual([n for _, n in shards[2]['roots']], ['TestA', 'TestC'])
        self.assertEqual([n for _, n in shards[3]['roots']], ['TestB', 'TestSame'])
        self.assertEqual(sum(n == 'TestSame' for _, n in flat), 3)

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

    def fake_main(self, fault=None, live=True):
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
                calls.append(argv)
                if argv[:3] == ['git', 'ls-files', '-z']:
                    return 'fixture.go\0'
                if argv[0] == 'git':
                    return 'fixture' if argv[1] == 'rev-parse' else ''
                if argv == [str(root / 'gopls'), 'version']:
                    return check.GOPLS_VERSION
                if argv[:2] == ['go', 'env']:
                    return json.dumps({'GOMOD': str(root / 'go.mod'), 'GOOS': 'fixture',
                                       'GOHOSTOS': 'fixture', 'GOARCH': 'fixture', 'GOHOSTARCH': 'fixture'})
                if argv[:2] == ['go', 'list']:
                    return json.dumps({'ImportPath': 'lsp-trace/fixture', 'Dir': str(root),
                                       'Module': {'Main': True, 'Dir': str(root)}})
                if argv[:2] in (['go', 'run'], ['go', 'build']):
                    return ''
                if argv[:2] == ['go', 'test'] and '-list' in argv:
                    return '\n'.join(sorted(self.ROOTS[argv[2]])) + '\nok fixture'
                if argv[:3] == ['go', 'test', '-json']:
                    pattern = argv[argv.index('-run') + 1]
                    if pattern == '^' + check.LIVE_TEST + '$':
                        live_calls.append(len(selected))
                        roots = {('lsp-trace/cmd/lsp-trace', check.LIVE_TEST)}
                    else:
                        selected.append(argv)
                        packages = argv[3:argv.index('-run')]
                        roots = {('lsp-trace/' + p[2:], n) for p in packages
                                 for n in self.ROOTS[p] if check.re.fullmatch(pattern, n)}
                    events = [{'Action': action, 'Package': p, 'Test': n}
                              for p, n in sorted(roots) for action in ('run', 'pass')]
                    events += [{'Action': 'pass', 'Package': p} for p in sorted({p for p, _ in roots})]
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
                    return '\n'.join(map(json.dumps, events))
                if argv[0] == check.sys.executable:
                    workflow_calls.append(len(selected))
                    return ''
                raise AssertionError('unexpected fake command: ' + repr(argv))
            names = sorted({n for names in self.ROOTS.values() for n in names})
            pattern = '^(' + '|'.join(names) + ')$'
            with patch.object(check, 'ROOT', root), patch.object(check, 'E2E', root / 'e2e'), \
                    patch.object(check, 'PACKAGES', self.PACKAGES), patch.object(check, 'TEST_NAMES', names), \
                    patch.object(check, 'TEST_PATTERN', pattern), patch.object(check, 'new_evidence', return_value=root), \
                    patch.object(check, 'resolve_binary', return_value=root / 'binary'), \
                    patch.object(check, 'fresh_build'), patch.object(check.Recorder, 'command', side_effect=command), \
                    patch.dict(check.os.environ, {'MINIMAL_LIVE_GOPLS': str(root / 'gopls')}, clear=True), \
                    contextlib.redirect_stdout(io.StringIO()):
                if fault:
                    with self.assertRaises(RuntimeError):
                        check.main([] if live else ['--offline-only'])
                else:
                    check.main([] if live else ['--offline-only'])
            status = json.loads((root / 'status.json').read_text())
        return status, selected, live_calls, workflow_calls

    def test_main_process_sharding(self):
        status, commands, live, workflow = self.fake_main()
        self.assertEqual(len(commands), 4, 'P1 selected execution must use four nonempty processes')
        expected_members = [self.expected() - {r for r in self.expected() if r[0] == 'lsp-trace/inventory'},
                            {('lsp-trace/inventory', 'TestSubmissionOperation')},
                            {('lsp-trace/inventory', n) for n in ('TestA', 'TestC')},
                            {('lsp-trace/inventory', n) for n in ('TestB', 'TestSame')}]
        for i, (argv, members) in enumerate(zip(commands, expected_members)):
            packages = ['./b', './a'] if i == 0 else ['./inventory']
            pattern = '^(' + '|'.join(check.re.escape(n) for n in sorted({n for _, n in members})) + ')$'
            self.assertEqual(argv, ['go', 'test', '-json', *packages, '-run', pattern, '-count=1', '-timeout=10m'])
            self.assertEqual(status['test_shards'][i]['roots'], [list(r) for r in sorted(members)])
            self.assertEqual(status['test_shards'][i]['timeout'], '10m')
        self.assertEqual(status['status'], 'passed')
        self.assertEqual(status['selected_roots'], [list(r) for r in sorted(self.expected() | {('lsp-trace/cmd/lsp-trace', check.LIVE_TEST)})])
        self.assertEqual(live, [4])
        self.assertEqual(workflow, [4])
        offline, _, live, workflow = self.fake_main(live=False)
        self.assertEqual(offline['status'], 'offline-only-passed-NOT-FULL-QUALIFICATION')
        self.assertEqual(offline['selected_roots'], [list(r) for r in sorted(self.expected())])
        self.assertEqual((live, workflow), ([], []))

    def test_main_shard_failure_never_succeeds(self):
        for fault in ('omitted', 'unexpected', 'fail', 'skip', 'package', 'run', 'command'):
            with self.subTest(fault=fault):
                status, commands, live, workflow = self.fake_main(fault)
                self.assertEqual(status['status'], 'failed')
                self.assertNotIn('selected_roots', status)
                self.assertIn('error', status)
                self.assertEqual(len(commands), 2)
                self.assertEqual((live, workflow), ([], []))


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
        self.assertEqual(lines[start:start + 2], ['        shell: python {0}', '        run: |'])
        body = []
        for line in lines[start + 2:]:
            if line and not line.startswith('          '):
                break
            body.append(line[10:])
        return compile('\n'.join(body), str(workflow) + ':' + name, 'exec')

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
        self.assertEqual(len(check.TEST_NAMES), 195, 'P6 exact selector cardinality')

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
