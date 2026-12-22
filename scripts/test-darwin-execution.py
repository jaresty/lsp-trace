"""Controlled offline producer-to-join; no Go, providers, GitHub or shared stores."""
import json
import hashlib
import copy
from pathlib import Path
import runpy
import tempfile
import unittest

import darwin_execution as d

HERE = Path(__file__).resolve().parent
R = runpy.run_path(str(HERE/'run-ci-shard.py'))
F = runpy.run_path(str(HERE/'test-run-ci-shard.py'))


class ExecutionTest(unittest.TestCase):
    def setUp(self):
        # Pure fixture: validate the checkout's accounting/LPT, without Go or
        # provider execution. check-ci.sh separately checks its package census.
        self.manifest = json.loads((HERE / 'ci-shards.json').read_text())
        packages = {platform: [p for shard in value['shards'] for p in shard['packages']]
                    for platform, value in self.manifest['platforms'].items()}
        self.owners = {package: d.a.C['canonical_owner'](self.manifest, packages, 'darwin', package)
                       for package in d.a.C['BATCH_PACKAGES']}
        self.lineage = 'lsp-trace/internal/censuslineagepilot'
        self.lineage_owner = self.owners[self.lineage]
        self.assertIn(self.lineage_owner, d.a.OWNERS)

    def fixture(self, base):
        launchers, names = {}, {}
        for package in sorted(d.a.C['BATCH_PACKAGES']):
            src = base / 'checkout' / package.removeprefix('lsp-trace/')
            src.mkdir(parents=True)
            ctx, _, roots, _, launch = F['RunnerTest']().fixture(src, 'darwin', package)
            if package == d.a.CLI:
                roots.extend(f'TestMore{i:03d}' for i in range(310))
            launchers[package], names[package] = launch, roots
        def fake(argv, out, err):
            package = argv[-1] if argv[-1] in launchers else d.a.CLI
            return launchers[package](argv, out, err)
        return ctx, names, fake

    def test_independent_workers_and_fail_closed_aggregate(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td).resolve(); paths = {}; dispatches = {}
            env = dict(GITHUB_ACTIONS='true', GITHUB_JOB='test-darwin', GITHUB_REPOSITORY='fixture/local',
                       GITHUB_SHA='a'*40, GITHUB_RUN_ID='17', GITHUB_RUN_ATTEMPT='2')
            # Consumer first: it cannot rely on any state from Darwin-2.
            for runner in reversed(d.a.OWNERS):
                base = root/runner; base.mkdir(); paths[runner]=base
                ctx, names, fake = self.fixture(base)
                seen=[]
                def launch(argv,out,err):
                    if argv[:2]==['go','test'] and '-list' not in argv:
                        last=json.loads((base/'sequence.jsonl').read_text().splitlines()[-1])
                        self.assertEqual(last[0], 'dispatch'); self.assertEqual(last[3], argv)
                        seen.append((last[1],last[2]))
                    return fake(argv,out,err)
                self.assertEqual(d.produce(R,runner,ctx,base,launch,env),0)
                dispatches[runner]=seen
            # Independently enumerate expected command IDs from controlled roots
            # and policy, not producer rows or observed dispatch counts.
            cap = d.a.C['POLICY']['root_batching']['max_roots']
            moves = {f'lsp-trace_cmd_lsp-trace-{i:04d}' for i in range(1, 91)}
            self.assertEqual(d.a.MOVED, moves)
            expected_commands = {runner: {(runner, 'ordinary')} for runner in d.a.OWNERS}
            batches = {}
            for package, roots in names.items():
                runnable = [name for name in roots if not name.startswith('Benchmark')]
                batches[package] = (len(runnable) + cap - 1) // cap
                owner = self.owners[package]
                for index in range(1, batches[package] + 1):
                    identity = package.replace('/', '_') + f'-{index:04d}'
                    runner = 'darwin-3' if package == d.a.CLI and identity in moves else owner
                    expected_commands[runner].add((owner, identity))
            self.assertEqual(batches[self.lineage], 17)
            self.assertEqual(len(dispatches['darwin-3']),
                             1 + len(moves) + (17 if self.lineage_owner == 'darwin-3' else 0))
            for runner in d.a.OWNERS:
                self.assertEqual(len(dispatches[runner]), len(expected_commands[runner]))
                self.assertEqual(set(dispatches[runner]), expected_commands[runner])
            expected = d.a.assignment(d.authorities(paths['darwin-3']), {k: env['GITHUB_' + v] for k, v in
                                      [('repository', 'REPOSITORY'), ('revision', 'SHA'), ('run_id', 'RUN_ID'), ('run_attempt', 'RUN_ATTEMPT')]})
            moved = [row for row in expected['rows'] if row['logical'] != row['runner']]
            self.assertEqual({row['id'] for row in moved}, d.a.MOVED)
            self.assertTrue(all(row['packages'] == [d.a.CLI] for row in moved))
            lineage = [row for row in expected['rows'] if row['packages'] == [self.lineage]]
            self.assertEqual(len(lineage), 17)
            self.assertTrue(all(row['runner'] == row['logical'] == self.lineage_owner for row in lineage))
            self.assertTrue(set(dispatches['darwin-3']).isdisjoint(dispatches['darwin-2']))
            aggregate_env = dict(env,GITHUB_JOB='repository-qualified')
            result = d.aggregate(paths,aggregate_env)
            self.assertEqual(result['commands'], sum(map(len, expected_commands.values())))
            self.assertEqual(result['selected_passed'],sum(len(n)-2 for n in names.values()))  # one benchmark, one explicit helper skip
            self.assertEqual([s['test'] for s in result['selected_skips']],['TestHelper', 'TestHelper'])
            for bad in (dict(aggregate_env,GITHUB_RUN_ATTEMPT='1'), dict(aggregate_env,GITHUB_JOB='quality')):
                with self.assertRaises(ValueError): d.aggregate(paths,bad)
            with self.assertRaises(ValueError): d.aggregate({'darwin-2': paths['darwin-3'], 'darwin-3': paths['darwin-2']},aggregate_env)
            # A lineage receipt cannot claim a different logical owner even when
            # its capture is otherwise intact and its command count is unchanged.
            binding_path = paths[self.lineage_owner] / 'execution-binding.json'
            raw_binding = binding_path.read_bytes()
            binding = json.loads(raw_binding)
            lineage_id = self.lineage.replace('/', '_') + '-0001'
            entry = next(row for row in binding['commands'] if row[1] == lineage_id)
            entry[0] = next(owner for owner in d.a.OWNERS if owner != self.lineage_owner)
            binding_path.write_text(json.dumps(binding))
            with self.assertRaisesRegex(ValueError, 'ordered command binding'):
                d.aggregate(paths, aggregate_env)
            binding_path.write_bytes(raw_binding)
            for relative in ('sequence.jsonl','invocations/ordinary/stdout.jsonl','authority/darwin-2/checker-final.json'):
                p=paths['darwin-3']/relative; raw=p.read_bytes(); p.write_bytes(b'')
                with self.assertRaises(ValueError): d.aggregate(paths,aggregate_env)
                p.write_bytes(raw)
            p = paths['darwin-3']/'sequence.jsonl'; original = p.read_bytes()
            p.write_bytes(b''.join(original.splitlines(keepends=True)[2:]))
            with self.assertRaisesRegex(ValueError, 'dispatch/return sequence'): d.aggregate(paths,aggregate_env)
            p.write_bytes(original)
            self.assertEqual(d.aggregate(paths,aggregate_env),result)

    def test_lineage_correspondence_rejects_foreign_swapped_and_omitted_evidence(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td).resolve()
            ctx, names, launch = self.fixture(base)
            env = dict(GITHUB_ACTIONS='true', GITHUB_JOB='test-darwin', GITHUB_REPOSITORY='fixture/local',
                       GITHUB_SHA='a'*40, GITHUB_RUN_ID='17', GITHUB_RUN_ATTEMPT='2')
            self.assertEqual(d.produce(R, self.lineage_owner, ctx, base, launch, env), 0)
            bases = d.authorities(base)
            attempt = d.ci_attempt(env, 'test-darwin')
            expected = d.a.assignment(bases, attempt)
            directory = bases[self.lineage_owner]
            package = self.lineage
            inventory_path = directory / 'inventory.json'
            original = json.loads(inventory_path.read_text())
            record = original['packages'][package]
            receipt = record['metadata']
            source = directory / receipt['stdout']
            raw = source.read_bytes()
            command_path = source.parent / 'command.json'
            original_command = command_path.read_bytes()
            # Rebind all transport hashes so these mutants challenge semantic
            # package/directory correspondence rather than merely stale digests.
            for mode, diagnostic in [('foreign', 'package source directory'),
                                     ('suffix-lookalike', 'package source directory'),
                                     ('swapped', 'selected paths'),
                                     ('module', 'package module directory')]:
                with self.subTest(mode=mode):
                    metadata = json.loads(raw)
                    if mode == 'foreign': metadata['Dir'] = str(base / 'foreign')
                    elif mode == 'suffix-lookalike': metadata['Dir'] += '-lookalike'
                    elif mode == 'swapped': metadata['ImportPath'] = d.a.CLI
                    else: metadata['Module']['Path'] = 'foreign-module'
                    source.write_text(json.dumps(metadata))
                    changed = copy.deepcopy(original)
                    capture = changed['packages'][package]['metadata']
                    capture['stdout_sha256'] = hashlib.sha256(source.read_bytes()).hexdigest()
                    command_path.write_text(json.dumps(capture))
                    changed['inventory_id'] = d.a.C['inventory_identity'](changed)
                    inventory_path.write_text(json.dumps(changed))
                    R['save'](directory / 'checker.json', dict(state='checked', errors=[], inventory_id=changed['inventory_id']))
                    with self.assertRaisesRegex(ValueError, diagnostic): d.a.assignment(bases, attempt)
            source.write_bytes(raw); command_path.write_bytes(original_command)
            inventory_path.write_text(json.dumps(original))
            R['save'](directory / 'checker.json', dict(state='checked', errors=[], inventory_id=original['inventory_id']))
            for name, diagnostic, mutate in [
                ('inventory.json', 'inventory packages', lambda v: v['packages'].pop(package)),
                ('plan.json', 'canonical plan', lambda v: v['invocations'].pop())]:
                path = directory / name; before = path.read_bytes(); changed = json.loads(before)
                mutate(changed)
                if name == 'inventory.json':
                    changed['inventory_id'] = d.a.C['inventory_identity'](changed)
                    R['save'](directory / 'checker.json', dict(state='checked', errors=[], inventory_id=changed['inventory_id']))
                path.write_text(json.dumps(changed))
                with self.assertRaisesRegex(ValueError, diagnostic): d.a.assignment(bases, attempt)
                path.write_bytes(before)
                R['save'](directory / 'checker.json', dict(state='checked', errors=[], inventory_id=original['inventory_id']))
            self.assertEqual(d.a.assignment(bases, attempt), expected)

    def test_missing_lineage_root_fails_execution_accounting(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td).resolve(); ctx, names, fake = self.fixture(base)
            package = 'lsp-trace/internal/censuslineagepilot'
            env = dict(GITHUB_ACTIONS='true', GITHUB_JOB='test-darwin', GITHUB_REPOSITORY='fixture/local',
                       GITHUB_SHA='a'*40, GITHUB_RUN_ID='17', GITHUB_RUN_ATTEMPT='2')
            def omit(argv, out, err):
                code = fake(argv, out, err)
                if '-run' in argv and argv[-1] == package:
                    events = [json.loads(line) for line in out.read_text().splitlines()]
                    out.write_text(''.join(json.dumps(e) + '\n' for e in events if e.get('Test') != 'Test000'))
                return code
            self.assertEqual(d.produce(R, self.lineage_owner, ctx, base, omit, env), 1)
            summary = json.loads((base / 'go-test-summary.json').read_text())
            self.assertEqual(summary['status'], 'failure')

    def test_source_change_during_assigned_command_never_finalizes_binding(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td).resolve()
            ctx, names, fake = self.fixture(base)
            src = base/'checkout/cmd/lsp-trace'
            env = dict(GITHUB_ACTIONS='true', GITHUB_JOB='test-darwin', GITHUB_REPOSITORY='fixture/local',
                       GITHUB_SHA='a'*40, GITHUB_RUN_ID='17', GITHUB_RUN_ATTEMPT='2')
            def changed(argv,out,err):
                if '-run' in argv: (src/'selected.go').write_text('package changed\n')
                return fake(argv,out,err)
            with self.assertRaisesRegex(ValueError,'post-execution source qualification'):
                d.produce(R,'darwin-2',ctx,base,changed,env)
            self.assertFalse((base/'execution-binding.json').exists())


if __name__=='__main__': unittest.main()
