"""Owner-sequence contracts with injected calls; no CLI or provider subprocess."""
import copy
from pathlib import Path
import tempfile
import unittest
from workflow_owners import initialize_owners


class OwnerSequence(unittest.TestCase):
    def fixture(self, root, corrupt=None):
        config = root / 'config.toml'
        store_config = 'artifact_store = "controlled-store"\n'
        live_config = store_config + 'default_profile = "controlled-provider"\n'
        config.write_text(live_config)
        env = {'PATH': 'provider-available'}
        fixtures = []
        for prefix in ('tiny', 'ambiguous'):
            source = root / (prefix + '-source'); source.mkdir()
            fixtures.append((source, root / (prefix + '-census'),
                             root / (prefix + '-structure'), root / (prefix + '-inventory')))
        references = [{'ID': 'census-' + str(i), 'Bytes': 123 + i} for i in range(2)]
        calls = []

        def call(args):
            calls.append(args)
            if args[0] == 'census':
                self.assertEqual(config.read_text(), live_config)
                self.assertEqual(env['PATH'], 'provider-available')
                self.assertTrue(all(source.exists() for source, _, _, _ in fixtures))
                i = next(i for i, f in enumerate(fixtures) if f[1] == args[2])
                self.assertEqual(args, ['census', fixtures[i][0], fixtures[i][1]])
                result = {'Status': 'ready', 'Evidence': copy.deepcopy(references[i])}
            else:
                self.assertEqual(config.read_text(), store_config)
                self.assertEqual(env['PATH'], '', 'offline owners ran with provider PATH')
                self.assertTrue(all(not source.exists() for source, _, _, _ in fixtures),
                                'offline owner ran before both workspaces were unavailable')
                self.assertTrue(all(source.with_name(source.name + '-unavailable').is_dir()
                                    for source, _, _, _ in fixtures))
                if args[:2] == ['structure', 'derive']:
                    i = next(i for i, f in enumerate(fixtures) if f[1] == args[2])
                    self.assertEqual(args[3], fixtures[i][2])
                    result = {'Census': copy.deepcopy(references[i])}
                elif args[:2] == ['inventory', 'start']:
                    i = next(i for i, f in enumerate(fixtures) if f[1] == args[2])
                    self.assertEqual(args[3:], [fixtures[i][3], '--structure', fixtures[i][2]])
                    result = {'Status': 'ready', 'Run': 'run-' + str(i), 'Coverage': {'Pending': i + 1}}
                elif args[:2] == ['inventory', 'read']:
                    i = next(i for i, f in enumerate(fixtures) if f[3] == args[2])
                    self.assertEqual(args[3], '{"Export":{}}')
                    result = {'Run': 'run-' + str(i), 'References': {'Acquisition': copy.deepcopy(references[i])}}
                else:
                    self.assertEqual(args[0], 'refactor')
                    self.assertEqual(args[1], fixtures[0][1])
                    self.assertEqual(args[2], '--direction')
                    self.assertEqual(args[4:], ['--structure', fixtures[0][2]])
                    result = {'Census': copy.deepcopy(references[0]), 'Direction': args[3]}
            if corrupt:
                corrupt(args, result)
            return result

        return call, fixtures, config, store_config, env, calls, references

    def test_capture_both_then_start_all_owners_offline(self):
        with tempfile.TemporaryDirectory() as temp:
            call, fixtures, config, store_config, env, calls, references = self.fixture(Path(temp))
            owners = initialize_owners(call, fixtures, config, store_config, env)
            expected = [['census', source, census] for source, census, _, _ in fixtures]
            for _, census, structure, inventory in fixtures:
                expected.extend([
                    ['structure', 'derive', census, structure],
                    ['inventory', 'start', census, inventory, '--structure', structure],
                    ['inventory', 'read', inventory, '{"Export":{}}'],
                ])
            for direction in ('outgoing', 'incoming'):
                expected.append(['refactor', fixtures[0][1], '--direction', direction,
                                 '--structure', fixtures[0][2]])
            self.assertEqual(calls, expected)
            self.assertEqual(len(owners), 2)
            for i, owner in enumerate(owners):
                self.assertEqual(owner['census']['Evidence'], references[i])
                self.assertNotIn('Run', owner['census'])
                self.assertEqual(owner['inventory']['Run'], 'run-' + str(i))
                self.assertEqual(owner['inventory']['Coverage'], {'Pending': i + 1})
                self.assertEqual(owner['structure']['Census'], references[i])
                self.assertEqual(owner['export']['References']['Acquisition'], references[i])

    def test_identity_and_direction_mismatches_are_rejected(self):
        for case in ('structure', 'inventory', 'run', 'refactor', 'direction'):
            with self.subTest(case=case), tempfile.TemporaryDirectory() as temp:
                def corrupt(args, result):
                    if case == 'structure' and args[:2] == ['structure', 'derive']:
                        result['Census']['ID'] = 'foreign'
                    elif case == 'inventory' and args[:2] == ['inventory', 'read']:
                        result['References']['Acquisition']['Bytes'] += 1
                    elif case == 'run' and args[:2] == ['inventory', 'read']:
                        result['Run'] = 'foreign'
                    elif case == 'refactor' and args[0] == 'refactor':
                        result['Census']['Bytes'] += 1
                    elif case == 'direction' and args[0] == 'refactor':
                        result['Direction'] = 'reversed'
                call, fixtures, config, store_config, env, *_ = self.fixture(Path(temp), corrupt)
                with self.assertRaises(AssertionError):
                    initialize_owners(call, fixtures, config, store_config, env)

    def test_failed_capture_does_not_start_or_hide_sources(self):
        with tempfile.TemporaryDirectory() as temp:
            call, fixtures, config, store_config, env, calls, _ = self.fixture(Path(temp))
            before = config.read_bytes()
            def failed(args):
                if args[0] == 'census' and args[1] == fixtures[1][0]:
                    raise RuntimeError('controlled capture failure')
                return call(args)
            with self.assertRaisesRegex(RuntimeError, 'controlled capture failure'):
                initialize_owners(failed, fixtures, config, store_config, env)
            self.assertEqual(calls, [['census', fixtures[0][0], fixtures[0][1]]])
            self.assertEqual(config.read_bytes(), before)
            self.assertEqual(env['PATH'], 'provider-available')
            self.assertTrue(all(source.exists() for source, _, _, _ in fixtures))


if __name__ == '__main__':
    unittest.main()
