import base64
import hashlib
import json
import shutil
import os
import pathlib
import resource
import signal
import subprocess
import unittest

from describe_oracle import describe_input, verify_delivery


class SingleProfile(unittest.TestCase):
    def test_configured_route(self):
        root = pathlib.Path(os.environ['RUN']).resolve()
        binary = root / 'reader'
        template = pathlib.Path(__file__).resolve().with_name('stdio_fixture.py')
        def limits():
            resource.setrlimit(resource.RLIMIT_CPU, (30, 30))
            resource.setrlimit(resource.RLIMIT_FSIZE, (64 << 20, 64 << 20))
        for label in ('backend-fixture', 'renamed-fixture', 'drift-fixture', 'argv-drift-fixture'):
            with self.subTest(label=label):
                case = root / label; case.mkdir(); ws = case / 'folder'; ws.mkdir()
                pub = case / 'publication'; pub.mkdir(); log = case / 'wire.jsonl'
                fixture = case / 'original.py'; shutil.copyfile(template, fixture)
                alternative = case / 'alternative.py'; shutil.copyfile(template, alternative)
                fixture_body = b'function A() { A(); }\n'
                source = ws / 'a.ts'; source.write_bytes(fixture_body)
                source_digest = 'sha256:'+hashlib.sha256(source.read_bytes()).hexdigest()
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
                    result = json.loads((case/(name+'.json')).read_bytes())
                    if name == 'acquire':
                        return code, result  # refusal can still report the post-attempt public head
                    self.assertEqual(code, 0, (case/(name+'.err')).read_text()[:2048]); return result
                start = call('start', ['lsp-trace','census',str(ws),'--publication-root',str(pub),'--acquisition-batches','1','--acquisition-bytes','1073741824'])
                self.assertIn('acquire', start['Operations'], 'configured workspace profile must enable ordinary acquisition')
                if 'drift' in label:
                    alternative.chmod(0o700)
                    cfg = ws / '.lsp-trace.toml'
                    # Prove that an attempted alternative reaches its independent
                    # launch sentinel even when it rejects the test argument.
                    control = subprocess.run([alternative, 'changed-argument', str(log)], env={'PATH':''},
                        cwd=case, capture_output=True, timeout=5, preexec_fn=limits)
                    self.assertNotEqual(control.returncode,0)
                    launch = alternative.with_suffix('.launch')
                    self.assertEqual(json.loads(launch.read_text()), [str(alternative), 'changed-argument', str(log)])
                    launch.rename(case/'alternative-control.json')
                    changed = cfg.read_text().replace('fixture-only','changed-argument')
                    if label == 'drift-fixture':
                        changed = changed.replace('/usr/bin/python3',str(alternative)).replace(json.dumps(str(fixture))+', ', '').replace('typescript','javascript')
                    cfg.write_text(changed)
                acquire_code, end = call('acquire',start['Operations']['acquire']); self.assertEqual(start['RunID'],end['RunID'])
                rows = [json.loads(s) for s in log.read_text().splitlines()]; self.assertIn({'document':source.as_uri(),'language':'typescript'},rows)
                self.assertIn({'argv':[str(fixture),'fixture-only',str(log)]},rows)
                self.assertFalse(alternative.with_suffix('.launch').exists())
                self.assertEqual(fixture.with_suffix('.launch').read_text().splitlines(), [json.dumps([str(fixture),'fixture-only',str(log)])])
                print('PASS frozen wire:', label, source.as_uri(), 'typescript', flush=True)
                self.assertEqual(end['Admissions'],1, 'expected one admission from this acquire')
                self.assertEqual(acquire_code,0)
                self.assertIn('task',end['Operations'])
                ws.rename(case/'removed')
                expected = describe_input(pathlib.Path(start['Store']),start['RunID'],end['Head'],end['TaskID'],source.as_uri(),fixture_body)
                (case/'expected-describe.json').write_bytes(expected)
                task = call('task',end['Operations']['task']); self.assertEqual(task['Status'],'INPUT_AVAILABLE')
                self.assertEqual((task['RunID'],task['TaskID']), (start['RunID'],end['TaskID']))
                data = bytearray()
                for page in range(128):
                    argv = task['Contract']['Operations']['read'].copy(); argv[7:9] = [str(len(data)),'1024']
                    result = call('read-'+str(page),argv)
                    self.assertEqual((result['RunID'],result['TaskID'],result['Offset']), (start['RunID'],task['TaskID'],len(data)))
                    self.assertEqual(result['Total'],len(expected))
                    chunk = base64.b64decode(result['Data'],validate=True); self.assertTrue(0 < len(chunk) <= 1024); data.extend(chunk)
                    if len(data) == result['Total']: break
                else: self.fail('bounded read did not complete')
                self.assertGreater(page,0)
                verify_delivery(expected,data,task['InputSHA256'])
                # Same length, source, run, admission, task and framing. Even a
                # matching digest for this counterfeit cannot satisfy the oracle.
                field = b'"Interpreter":"CALLER_SUPPLIED"'
                self.assertEqual(data.count(field),1)
                counterfeit = data.replace(field,b'"Interpreter":"CALLER_REPLACED"')
                with self.assertRaisesRegex(AssertionError,'^independent Describe input mismatch$'):
                    verify_delivery(expected,counterfeit,'sha256:'+hashlib.sha256(counterfeit).hexdigest())
                verify_delivery(expected,data,task['InputSHA256'])
                print('PASS independent bytes / reject rehashed Interpreter mutation / original bytes:',label,flush=True)
                evidence = json.loads(data); self.assertEqual(evidence['RunID'],start['RunID']); self.assertEqual(evidence['Unit']['URI'],source.as_uri())
                self.assertEqual(evidence['Unit']['SourceDigest'],source_digest)
                self.assertEqual(evidence['Request']['envelope']['admission_id'],evidence['Unit']['ID'])
                self.assertEqual(evidence['LeadID'],start['RunID']+'-000000')
                self.assertEqual(evidence['Accounting']['Disposition'],'OBSERVED')
                self.assertEqual(len(fixture.with_suffix('.launch').read_text().splitlines()),1)
                print('PASS same-run admission + fresh exact read:',label,len(data),task['InputSHA256'],flush=True)

if __name__ == '__main__': unittest.main()
