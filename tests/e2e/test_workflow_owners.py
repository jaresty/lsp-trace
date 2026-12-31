"""Injected sequencing contracts; no provider subprocess or claim of native success."""
import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from workflow_owners import initialize_owners, query_plan


class OwnerSequence(unittest.TestCase):
    def fixture(self, root, corrupt=None):
        config = root / 'config.toml'
        store_config = 'artifact_store = "controlled-store"\n'
        live_config = store_config + 'default_profile = "controlled-provider"\n'
        config.write_text(live_config)
        env = {'PATH': 'local-git-available'}
        fixtures = []
        for prefix in ('tiny', 'ambiguous'):
            source = root / (prefix + '-source'); source.mkdir()
            (source / '.git').mkdir(); (source / '.git' / 'retained').write_bytes(b'git-object')
            (source / 'tiny.go').write_bytes(b'package tiny\nfunc Caller() {}\n')
            plan = root / (prefix + '-queries.json')
            plan.write_text(json.dumps(query_plan(source, [('tiny.go', 1, 5)])))
            fixtures.append((source, root / (prefix + '-census'), plan,
                             root / (prefix + '-inventory') if prefix == 'tiny' else None))
        references = [{'ID': 'capture-' + str(i), 'Bytes': 123 + i} for i in range(2)]
        calls = []
        def call(args):
            calls.append(args)
            if args[:2] == ['census', 'capture']:
                self.assertEqual(config.read_text(), live_config)
                self.assertTrue(all((f[0] / 'tiny.go').exists() for f in fixtures))
                i = next(i for i, f in enumerate(fixtures) if f[1] == args[3])
                self.assertEqual(args, ['census', 'capture', fixtures[i][0], fixtures[i][1], '--queries', fixtures[i][2]])
                result = {'Version': 'lsp-trace.census-capture.v3', 'Status': 'completed', 'Evidence': copy.deepcopy(references[i])}
            else:
                self.assertEqual(config.read_text(), store_config)
                self.assertEqual(env['PATH'], 'local-git-available')
                for source, _, _, _ in fixtures:
                    self.assertFalse((source / 'tiny.go').exists())
                    self.assertEqual((source / '.git' / 'retained').read_bytes(), b'git-object')
                if args[:2] == ['inventory', 'start']:
                    self.assertEqual(args, ['inventory', 'start', fixtures[0][1], fixtures[0][3]])
                    result = {'Status': 'ready', 'Run': 'run-0', 'Coverage': {'Pending': 1}}
                elif args[:2] == ['inventory', 'read']:
                    self.assertEqual(args, ['inventory', 'read', fixtures[0][3], '{"Export":{}}'])
                    result = {'Run': 'run-0', 'References': {'Acquisition': copy.deepcopy(references[0])}}
                else:
                    self.assertEqual(args[:3], ['refactor', fixtures[0][1], '--direction'])
                    self.assertEqual(len(args), 4)
                    result = {'Census': copy.deepcopy(references[0]), 'Direction': args[3]}
            if corrupt: corrupt(args, result)
            return result
        return call, fixtures, config, store_config, env, calls, references

    def test_capture_both_then_start_all_owners_offline(self):
        with tempfile.TemporaryDirectory() as temp:
            call, fixtures, config, store_config, env, calls, references = self.fixture(Path(temp))
            owners = initialize_owners(call, fixtures, config, store_config, env)
            expected = [['census', 'capture', source, capture, '--queries', plan] for source, capture, plan, _ in fixtures]
            expected += [['inventory', 'start', fixtures[0][1], fixtures[0][3]],
                         ['inventory', 'read', fixtures[0][3], '{"Export":{}}']]
            expected += [['refactor', fixtures[0][1], '--direction', direction] for direction in ('outgoing', 'incoming')]
            self.assertEqual(calls, expected)
            self.assertEqual(owners[0]['export']['References']['Acquisition'], references[0])
            self.assertEqual(owners[0]['inventory']['Coverage'], {'Pending': 1})
            self.assertEqual(owners[1], {'census': {'Version': 'lsp-trace.census-capture.v3', 'Status': 'completed', 'Evidence': references[1]}})

    def test_query_plan_exact_bytes_and_intent(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp); raw = b'package tiny\nfunc Caller() {}\n'; (root / 'tiny.go').write_bytes(raw)
            plan = query_plan(root, [('tiny.go', 1, 5), ('tiny.go', 1, 5)])
            self.assertEqual(plan, {'version': 'lsp-trace.capture-queries.v2', 'downDepth': 1, 'upDepth': 0,
                'queries': [dict(path='tiny.go', digest='sha256:' + hashlib.sha256(raw).hexdigest(), byteLength=len(raw),
                                 encoding='utf-16', position={'line': 1, 'character': 5}, definition=False,
                                 references=False, prepare=True, incoming=False, outgoing=True)] * 2})

    def test_identity_and_direction_mismatches_are_rejected(self):
        for case in ('version', 'completion', 'empty-reference', 'inventory', 'run', 'refactor', 'direction'):
            with self.subTest(case=case), tempfile.TemporaryDirectory() as temp:
                def corrupt(args, result):
                    if args[:2] == ['census', 'capture']:
                        if case == 'version': result['Version'] = 'legacy'
                        if case == 'completion': result['Status'] = 'ready'
                        if case == 'empty-reference': result['Evidence']['Bytes'] = 0
                    if args[:2] == ['inventory', 'read']:
                        if case == 'inventory': result['References']['Acquisition']['Bytes'] += 1
                        if case == 'run': result['Run'] = 'foreign'
                    if args[0] == 'refactor':
                        if case == 'refactor': result['Census']['Bytes'] += 1
                        if case == 'direction': result['Direction'] = 'reversed'
                call, fixtures, config, store_config, env, *_ = self.fixture(Path(temp), corrupt)
                with self.assertRaises(AssertionError): initialize_owners(call, fixtures, config, store_config, env)

    def test_failed_capture_does_not_start_or_hide_sources(self):
        with tempfile.TemporaryDirectory() as temp:
            call, fixtures, config, store_config, env, calls, _ = self.fixture(Path(temp))
            before = config.read_bytes()
            def failed(args):
                if args[:2] == ['census', 'capture'] and args[2] == fixtures[1][0]:
                    raise RuntimeError('controlled capture failure')
                return call(args)
            with self.assertRaisesRegex(RuntimeError, 'controlled capture failure'):
                initialize_owners(failed, fixtures, config, store_config, env)
            self.assertEqual(len(calls), 1)
            self.assertEqual(config.read_bytes(), before)
            self.assertEqual(env['PATH'], 'local-git-available')
            self.assertTrue(all((f[0] / 'tiny.go').exists() for f in fixtures))

    def test_changed_plan_source_refuses_before_capture(self):
        for field in ('digest', 'byteLength'):
            with self.subTest(field=field), tempfile.TemporaryDirectory() as temp:
                call, fixtures, config, store_config, env, calls, _ = self.fixture(Path(temp))
                plan = json.loads(fixtures[0][2].read_bytes()); plan['queries'][0][field] = 'wrong'
                fixtures[0][2].write_text(json.dumps(plan))
                with self.assertRaises(AssertionError): initialize_owners(call, fixtures, config, store_config, env)
                self.assertEqual(calls, [])
                self.assertTrue((fixtures[0][0] / 'tiny.go').exists())


if __name__ == '__main__':
    unittest.main()
