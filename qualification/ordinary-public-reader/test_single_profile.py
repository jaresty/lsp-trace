import json
import os
import pathlib
import resource
import signal
import subprocess
import unittest


class SingleProfile(unittest.TestCase):
    def test_configured_route(self):
        root = pathlib.Path(os.environ['RUN']).resolve()
        binary = root / 'reader'
        fixture = pathlib.Path(__file__).resolve().with_name('stdio_fixture.py')
        def limits():
            resource.setrlimit(resource.RLIMIT_CPU, (30, 30))
            resource.setrlimit(resource.RLIMIT_FSIZE, (64 << 20, 64 << 20))
        for label in ('backend-fixture', 'renamed-fixture'):
            with self.subTest(label=label):
                case = root / label; case.mkdir(); ws = case / 'folder'; ws.mkdir()
                pub = case / 'publication'; pub.mkdir(); log = case / 'wire.jsonl'
                source = ws / 'a.ts'; source.write_text('function A() { A(); }\n')
                (ws/'package.json').write_text('{}')
                (ws/'.lsp-trace.toml').write_text(f'[profiles.{label}]\ncommand = "/usr/bin/python3"\nargs = {json.dumps([str(fixture), "fixture-only", str(log)])}\nlanguage_ids = ["typescript"]\n')
                def call(name, argv):
                    self.assertEqual(argv[:2], ['lsp-trace', 'census'])
                    env = {'HOME':str(root/'home'), 'TMPDIR':str(root/'tmp'), 'PATH':str(case/'no-programs')}
                    with (case/(name+'.json')).open('wb') as out, (case/(name+'.err')).open('wb') as err:
                        p = subprocess.Popen(argv, executable=binary, cwd=ws if ws.exists() else case, env=env, stdout=out, stderr=err, start_new_session=True, preexec_fn=limits)
                        try: code = p.wait(timeout=45)
                        finally:
                            try: os.killpg(p.pid, signal.SIGKILL)
                            except ProcessLookupError: pass
                            p.wait()
                    self.assertEqual(code, 0, (case/(name+'.err')).read_text()[:2048]); return json.loads((case/(name+'.json')).read_bytes())
                start = call('start', ['lsp-trace','census',str(ws),'--publication-root',str(pub),'--acquisition-batches','1','--acquisition-bytes','1073741824'])
                self.assertIn('acquire', start['Operations'], 'configured workspace profile must enable ordinary acquisition')
                end = call('acquire',start['Operations']['acquire']); self.assertEqual(start['RunID'],end['RunID'])
                rows = [json.loads(s) for s in log.read_text().splitlines()]; self.assertIn({'document':source.as_uri(),'language':'typescript'},rows)
                self.assertIn({'argv':[str(fixture),'fixture-only',str(log)]},rows)
                ws.rename(case/'removed'); task = call('task',end['Operations']['task']); self.assertEqual(task['Status'],'INPUT_AVAILABLE')

if __name__ == '__main__': unittest.main()
