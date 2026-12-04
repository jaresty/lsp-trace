"""Controlled offline producer-to-join; no Go, providers, GitHub or shared stores."""
import json
from pathlib import Path
import runpy
import tempfile
import unittest

import darwin_execution as d

HERE = Path(__file__).resolve().parent
R = runpy.run_path(str(HERE/'run-ci-shard.py'))
F = runpy.run_path(str(HERE/'test-run-ci-shard.py'))


class ExecutionTest(unittest.TestCase):
    def test_independent_workers_and_fail_closed_aggregate(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td).resolve(); paths = {}; dispatches = {}
            env = dict(GITHUB_ACTIONS='true', GITHUB_JOB='test-darwin', GITHUB_REPOSITORY='fixture/local',
                       GITHUB_SHA='a'*40, GITHUB_RUN_ID='17', GITHUB_RUN_ATTEMPT='2')
            # Consumer first: it cannot rely on any state from Darwin-2.
            for runner in reversed(d.a.OWNERS):
                base = root/runner; base.mkdir(); paths[runner]=base
                src = base/'checkout/cmd/lsp-trace'; src.mkdir(parents=True)
                ctx, _, names, _, fake = F['RunnerTest']().fixture(src,'darwin')
                names.extend(f'TestMore{i:03d}' for i in range(310))
                seen=[]
                def launch(argv,out,err):
                    if argv[:2]==['go','test'] and '-list' not in argv:
                        last=json.loads((base/'sequence.jsonl').read_text().splitlines()[-1])
                        self.assertEqual(last[0], 'dispatch'); self.assertEqual(last[3], argv)
                        seen.append((last[1],last[2]))
                    return fake(argv,out,err)
                self.assertEqual(d.produce(R,runner,ctx,base,launch,env),0)
                dispatches[runner]=seen
            self.assertEqual(len(dispatches['darwin-3']),91)
            self.assertTrue(set(dispatches['darwin-3']).isdisjoint(dispatches['darwin-2']))
            aggregate_env = dict(env,GITHUB_JOB='repository-qualified')
            result = d.aggregate(paths,aggregate_env)
            self.assertEqual(result['commands'],sum(map(len,dispatches.values())))
            self.assertEqual(result['selected_passed'],len(names)-2)  # one benchmark, one explicit helper skip
            self.assertEqual([s['test'] for s in result['selected_skips']],['TestHelper'])
            for bad in (dict(aggregate_env,GITHUB_RUN_ATTEMPT='1'), dict(aggregate_env,GITHUB_JOB='quality')):
                with self.assertRaises(ValueError): d.aggregate(paths,bad)
            with self.assertRaises(ValueError): d.aggregate({'darwin-2': paths['darwin-3'], 'darwin-3': paths['darwin-2']},aggregate_env)
            for relative in ('sequence.jsonl','invocations/ordinary/stdout.jsonl','authority/darwin-2/checker-final.json'):
                p=paths['darwin-3']/relative; raw=p.read_bytes(); p.write_bytes(b'')
                with self.assertRaises(ValueError): d.aggregate(paths,aggregate_env)
                p.write_bytes(raw)
            p = paths['darwin-3']/'sequence.jsonl'; original = p.read_bytes()
            p.write_bytes(b''.join(original.splitlines(keepends=True)[2:]))
            with self.assertRaisesRegex(ValueError, 'dispatch/return sequence'): d.aggregate(paths,aggregate_env)
            p.write_bytes(original)
            self.assertEqual(d.aggregate(paths,aggregate_env),result)

    def test_source_change_during_assigned_command_never_finalizes_binding(self):
        with tempfile.TemporaryDirectory() as td:
            base = Path(td).resolve(); src = base/'cmd/lsp-trace'; src.mkdir(parents=True)
            ctx, _, names, _, fake = F['RunnerTest']().fixture(src,'darwin')
            names.extend(f'TestMore{i:03d}' for i in range(310))
            env = dict(GITHUB_ACTIONS='true', GITHUB_JOB='test-darwin', GITHUB_REPOSITORY='fixture/local',
                       GITHUB_SHA='a'*40, GITHUB_RUN_ID='17', GITHUB_RUN_ATTEMPT='2')
            def changed(argv,out,err):
                if '-run' in argv: (src/'selected.go').write_text('package changed\n')
                return fake(argv,out,err)
            with self.assertRaisesRegex(ValueError,'post-execution source qualification'):
                d.produce(R,'darwin-2',ctx,base,changed,env)
            self.assertFalse((base/'execution-binding.json').exists())


if __name__=='__main__': unittest.main()
