"""CI transport guards. Three-OS metadata below are synthetic, not native runs."""
from pathlib import Path
import copy
import json
import os
import re
import shutil
import tempfile
import unittest
from unittest.mock import patch

import export_native_contracts as export
import native_preparation as prep
import native_partition as part
from test_native_preparation import local_fixture_environment, prepared_fixture


class ExportTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix='export with spaces-')
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.fixture = prepared_fixture(self.root)
        self.serial = 0

    def worker(self, platform='darwin', index=0):
        root = self.root / ('runs-' + platform + '-' + str(index))
        if not root.exists():
            shutil.copytree(self.fixture['root'] / 'workers' / platform / str(index), root / 'run-fixture')
        return root

    def execute(self, platform='darwin', index=0, exit_code=0, kind='worker', run_root=None, approved=None):
        self.serial += 1
        out = self.root / ('export-' + str(self.serial))
        diag = self.root / ('diagnostics-' + str(self.serial))
        self.out, self.diag = out, diag
        with local_fixture_environment():
            return export.export_run(root=self.fixture['expected'], run_root=run_root or self.worker(platform,index),
                output=out, diagnostics=diag, kind=kind,
                archive=self.fixture['root'] / 'preparations' / (platform + '.tar'),
                approved=approved or self.fixture['preparations'][platform]['digest'],
                platform=platform, revision=None, index=index, local=True, exit_code=exit_code)

    def test_contract_roundtrip_preserves_bytes_windows_goexe_and_spaces(self):
        assembled = self.root / 'exported topology'
        shutil.copytree(self.fixture['root'] / 'preparations', assembled / 'preparations')
        for p in export.PLATFORMS:
            for i in range(8):
                self.execute(p,i)
                source = self.worker(p,i) / 'run-fixture'
                self.assertEqual({n: q.read_bytes() for n,q in prep.regular_files(source).items()},
                                 {n: q.read_bytes() for n,q in prep.regular_files(self.out).items()})
                target = assembled / 'workers' / p / str(i)
                target.parent.mkdir(parents=True,exist_ok=True)
                self.out.rename(target)
        with local_fixture_environment():
            result = part.aggregate(assembled,8,list(export.PLATFORMS),None,True,
                expected_root=self.fixture['expected'],format='prepared-v1',approvals=self.fixture['approvals'])
        self.assertEqual((result['preparations'],result['workers']),(3,24))
        self.assertEqual(result['status'],'local-archive-prepared-topology-passed')

    def test_download_assembly_roundtrip_and_tampered_tar_rejection(self):
        downloads=self.root/'downloads';downloads.mkdir()
        jobs=CustodyTests().jobs()
        for p in export.PLATFORMS:
            entry=downloads/('native-preparation-'+p+'-'+'a'*40);entry.mkdir()
            shutil.copyfile(self.fixture['root']/'preparations'/(p+'.tar'),entry/'preparation.tar')
            jobs['prepare-'+p]['outputs']['sha256']=part.digest(entry/'preparation.tar')
            for i in range(8):
                shutil.copytree(self.fixture['root']/'workers'/p/str(i),downloads/(f'native-worker-{p}-{i}-'+'a'*40))
        out=self.root/'assembled';approvals=self.root/'job-approvals.json'
        export.assemble(downloads,out,approvals,jobs,'a'*40)
        with local_fixture_environment():
            result=part.aggregate(out,8,list(export.PLATFORMS),None,True,expected_root=self.fixture['expected'],
                                  format='prepared-v1',approvals=approvals)
        self.assertEqual(result['workers'],24)
        tar=downloads/('native-preparation-darwin-'+'a'*40)/'preparation.tar'
        tar.write_bytes(tar.read_bytes()+b'tampered')
        with self.assertRaisesRegex(RuntimeError,'TAR digest'):
            export.assemble(downloads,self.root/'bad',self.root/'bad-approvals.json',jobs,'a'*40)
        self.assertFalse((self.root/'bad').exists())

    def test_preparation_tar_not_manifest_digest(self):
        run_root = self.root / 'preparation runs'
        run = run_root / 'run-fixture'
        data = self.fixture['preparations']['darwin']['data']
        for n,b in data.items():
            if n.startswith('raw/'):
                target=run/n[4:];target.parent.mkdir(parents=True,exist_ok=True);target.write_bytes(b)
        for name in export.PREPARATION_DIAGNOSTICS:
            (run/name).write_bytes(b'forensic snapshot, not runtime store')
        digest = self.execute(kind='preparation',run_root=run_root)
        for name in export.PREPARATION_DIAGNOSTICS:
            self.assertEqual((self.diag/'raw'/name).read_bytes(),(run/name).read_bytes())
        unknown=run/'workflow/unknown-inventory-snapshot.json';unknown.write_bytes(b'unknown')
        with self.assertRaises(RuntimeError):self.execute(kind='preparation',run_root=run_root)
        self.assertFalse(self.out.exists());unknown.unlink()
        digest = self.execute(kind='preparation',run_root=run_root)
        self.assertEqual(digest,part.digest(self.out/'preparation.tar'))
        self.assertEqual((self.out/'preparation.tar').read_bytes(),
                         (self.fixture['root']/'preparations/darwin.tar').read_bytes())
        self.assertNotEqual(digest,prep.sha(json.dumps(self.fixture['preparations']['darwin']['entries']).encode()))
        self.assertTrue((self.diag/'raw/workflow/cli-fixture/002.stdin').is_file())
        for name in ('unexpected.go', '999.stdout', 'workflow/cli-fixture/999.stdin'):
            path=run/name;path.write_bytes(b'undeclared original output')
            with self.subTest(name=name),self.assertRaises(RuntimeError):
                self.execute(kind='preparation',run_root=run_root)
            self.assertFalse(self.out.exists());path.unlink()
        path=run/'001.stdout';raw=path.read_bytes();path.write_bytes(raw+b'tampered')
        with self.assertRaisesRegex(RuntimeError,'run/archive mismatch'):
            self.execute(kind='preparation',run_root=run_root)
        path.write_bytes(raw)
        self.execute(kind='preparation',run_root=run_root)

    def test_missing_unknown_orphan_and_empty_directory_refused(self):
        run = self.worker() / 'run-fixture'
        missing=run/'001.stderr';original=missing.read_bytes();missing.unlink()
        with self.assertRaises(RuntimeError):self.execute()
        self.assertFalse(self.out.exists());self.assertTrue((self.diag/'raw/status.json').exists())
        missing.write_bytes(original)
        for n in ('999.stdout','unknown.bin','orphan.go','workflow/native-fixture-1/unknown.json'):
            path=run/n;path.parent.mkdir(parents=True,exist_ok=True);path.write_bytes(b'unknown')
            with self.subTest(path=n),self.assertRaises(RuntimeError):self.execute()
            self.assertFalse(self.out.exists());path.unlink()
            # Remove only newly introduced empty parents.
            while path.parent != run and path.parent.is_dir() and not any(path.parent.iterdir()):
                path=path.parent;path.rmdir()
        (run/'empty').mkdir()
        with self.assertRaisesRegex(RuntimeError,'directory'):self.execute()
        (run/'empty').rmdir();self.execute()

    def test_diagnostics_are_separate_inventoried_and_tamper_visible(self):
        run=self.worker()/'run-fixture'
        path=run/'workflow/native-fixture-123/census.stderr'
        path.parent.mkdir(parents=True,exist_ok=True);path.write_bytes(b'original native diagnostics\r\n')
        self.execute()
        self.assertFalse((self.out/path.relative_to(run)).exists())
        report=part.load(self.diag/'inventory.json')
        stored=self.diag/'raw'/path.relative_to(run)
        self.assertEqual(report['files'][path.relative_to(run).as_posix()]['sha256'],part.digest(stored))
        export.verify_diagnostics(self.diag)
        stored.write_bytes(b'tampered')
        with self.assertRaisesRegex(RuntimeError,'tampered'):export.verify_diagnostics(self.diag)
        stored.unlink()
        with self.assertRaisesRegex(RuntimeError,'missing'):export.verify_diagnostics(self.diag)

    def test_failed_and_interrupted_preserve_primary_and_refuse_strict(self):
        run=self.worker()/'run-fixture';status=run/'status.json';original=status.read_bytes()
        for state,code in (('failed',1),('started',None),('prepared-worker-passed',1)):
            st=prep.decode(original);st['status']=state;status.write_text(json.dumps(st))
            with self.subTest(state=state),self.assertRaises(RuntimeError):self.execute(exit_code=code)
            self.assertFalse(self.out.exists())
            self.assertEqual((self.diag/'raw/status.json').read_bytes(),status.read_bytes())
            self.assertEqual((self.diag/'raw/001.stdout').read_bytes(),(run/'001.stdout').read_bytes())
            self.assertEqual(part.load(self.diag/'inventory.json')['status'],'incomplete')
            with local_fixture_environment(), self.assertRaises(RuntimeError):
                part.aggregate(self.diag,8,list(export.PLATFORMS),None,True,
                    expected_root=self.fixture['expected'],format='prepared-v1',approvals=self.fixture['approvals'])
        status.write_bytes(original);self.execute()

    def test_tampered_output_approval_status_and_duplicate_refs_reject(self):
        run=self.worker()/'run-fixture'
        for name,raw in (('001.stdout',b'{}'),('001.json',b'{}'),('status.json',b'{}')):
            path=run/name;original=path.read_bytes();path.write_bytes(raw)
            with self.subTest(name=name),self.assertRaises((RuntimeError,KeyError)):self.execute()
            self.assertFalse(self.out.exists());path.write_bytes(original)
        with self.assertRaisesRegex(RuntimeError,'digest'):self.execute(approved='0'*64)
        st=part.load(run/'status.json');st['prerequisite_receipts']['other']='001'
        (run/'status.json').write_text(json.dumps(st))
        with self.assertRaisesRegex(RuntimeError,'duplicate'):self.execute()

    def test_unsafe_and_duplicate_run_refused(self):
        run=self.worker()/'run-fixture'
        # Corrupt only the declared path, never create a nonportable filename.
        # Full export must reach worker_owned's path validator before publishing.
        status=run/'status.json';original=status.read_bytes();value=part.load(status)
        value['partition']['post_execution_go_sources']['unsafe\\path']='0'*64
        status.write_text(json.dumps(value))
        try:
            with self.assertRaisesRegex(RuntimeError, r'noncanonical source path:.*unsafe'):
                self.execute()
            self.assertFalse(self.out.exists())
        finally:
            status.write_bytes(original)
        (run.parent/'run-extra').mkdir()
        with self.assertRaisesRegex(RuntimeError,'exactly one'):self.execute()
        (run.parent/'run-extra').rmdir()
        for name in ('../escape','C:/escape','raw/CON','x//y'):
            with self.subTest(name=name),self.assertRaises(RuntimeError):prep.name(name)
        self.execute()

    def test_ci_rejects_local_export_before_admission(self):
        argv=['worker', '--local', '--platform', 'darwin',
              '--run-root', str(self.root/'runs'), '--archive', str(self.root/'input.tar'),
              '--output', str(self.root/'out'), '--diagnostics', str(self.root/'diag'),
              '--exit-code-file', str(self.root/'exit-code')]
        with patch.dict(os.environ, {'CI': 'true', 'GITHUB_ACTIONS': 'true'}):
            with self.assertRaisesRegex(RuntimeError, 'local export forbidden in CI'):
                export.main(argv)
        self.assertFalse((self.root/'out').exists())
        self.assertFalse((self.root/'diag').exists())

    def test_no_run_still_exports_failure_inventory(self):
        empty=self.root/'empty-run-root';empty.mkdir()
        with self.assertRaises(RuntimeError):self.execute(run_root=empty,exit_code=None)
        self.assertFalse(self.out.exists())
        self.assertTrue(part.load(self.diag/'inventory.json')['errors'])


class CustodyTests(unittest.TestCase):
    def jobs(self):
        jobs={}
        for i,p in enumerate(export.PLATFORMS):
            jobs['prepare-'+p]={'result':'success','outputs':{'sha256':str(i)*64,'platform':p,
                'revision':'a'*40,'artifact-id':str(i+1),'artifact-digest':'b'*64}}
            jobs['workers-'+p]={'result':'success','outputs':{}}
        return jobs

    def test_approvals_require_own_successful_job_revision_platform_outputs(self):
        good=self.jobs();approved=export.approvals_from_jobs(good,'a'*40)
        self.assertEqual(approved['preparations']['darwin'],'0'*64)
        for p in export.PLATFORMS:
            for value in ('failure','cancelled','skipped',''):
                for kind in ('prepare-','workers-'):
                    bad=copy.deepcopy(good);bad[kind+p]['result']=value
                    with self.subTest(p=p,kind=kind,value=value),self.assertRaises(RuntimeError):
                        export.approvals_from_jobs(bad,'a'*40)
            for key in ('sha256','platform','revision','artifact-id','artifact-digest'):
                bad=copy.deepcopy(good);bad['prepare-'+p]['outputs'][key]=''
                with self.subTest(p=p,key=key),self.assertRaises(RuntimeError):export.approvals_from_jobs(bad,'a'*40)
        bad=copy.deepcopy(good);bad['prepare-linux']['outputs']['artifact-id']='1'
        with self.assertRaises(RuntimeError):export.approvals_from_jobs(bad,'a'*40)
        bad=copy.deepcopy(good);bad.pop('prepare-darwin')
        with self.assertRaises(RuntimeError):export.approvals_from_jobs(bad,'a'*40)

    def test_missing_or_diagnostic_download_is_not_strict_payload(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp);downloads=root/'downloads';downloads.mkdir()
            for name in ('native-diagnostics-workers-darwin-0-'+'a'*40,'unexpected'):
                (downloads/name).mkdir()
                with self.assertRaisesRegex(RuntimeError,'downloaded artifact'):
                    export.assemble(downloads,root/'input',root/'approvals.json',self.jobs(),'a'*40)
                self.assertFalse((root/'input').exists());(downloads/name).rmdir()


class WorkflowTests(unittest.TestCase):
    def test_run_base_is_initialized_at_step_scope_and_persisted_for_all_jobs(self):
        # Exact workflow-shape regression, not a general YAML/context validator.
        text=(Path(__file__).resolve().parents[1]/'.github/workflows/minimal-contracts.yml').read_text()
        sections=re.split(r'^  ([a-z][a-z-]+):\n',text.split('jobs:\n',1)[1],flags=re.M)
        jobs=dict(zip(sections[1::2],sections[2::2]))
        suffixes={kind+'-'+p: 'native-'+kind+'-'+p+('-${{ matrix.shard }}' if kind=='workers' else '')
                  for kind in ('prepare','workers') for p in export.PLATFORMS}
        suffixes.update({'native-qualified': 'native-aggregate'})
        self.assertEqual(set(jobs),set(suffixes))
        for job,suffix in suffixes.items():
            with self.subTest(job=job):
                header,steps=jobs[job].split('    steps:\n',1)
                self.assertNotIn('RUN_BASE:',header)
                self.assertNotIn('runner.',header)
                expected_header_env=('    env:\n      NATIVE_JOB_RESULTS: ${{ toJSON(needs) }}\n'
                                     if job=='native-qualified' else '')
                self.assertEqual('    env:\n'+header.split('    env:\n',1)[1]
                                 if '    env:\n' in header else '',expected_header_env)
                first,*later=re.split(r'(?=^      - )',steps,flags=re.M)[1:]
                expected=('      - name: Initialize external diagnostics\n'
                          '        env:\n'
                          '          RUN_BASE: ${{ runner.temp }}/'+suffix+'\n'
                          '        run: |\n'
                          '          printf \'RUN_BASE=%s\\n\' "$RUN_BASE" >> "$GITHUB_ENV"\n'
                          '          mkdir -p "$RUN_BASE/diagnostics"\n')
                if job=='native-qualified':
                    expected+='          printf \'%s\\n\' "$NATIVE_JOB_RESULTS" > "$RUN_BASE/diagnostics/job-results.json"\n'
                self.assertEqual(first,expected)
                self.assertIn('${{ env.RUN_BASE }}',''.join(later))
                self.assertIn('$RUN_BASE',''.join(later))
                self.assertEqual(jobs[job].count('RUN_BASE:'),1)

    def test_independent_os_graph_pins_custody_limits_and_always_diagnostics(self):
        # Deliberately bounded structural check, not a general YAML parser or hosted execution.
        text=(Path(__file__).resolve().parents[1]/'.github/workflows/minimal-contracts.yml').read_text()
        sections=re.split(r'^  ([a-z][a-z-]+):\n',text.split('jobs:\n',1)[1],flags=re.M)
        jobs=dict(zip(sections[1::2],sections[2::2]))
        self.assertEqual(set(jobs),{kind+'-'+p for kind in ('prepare','workers') for p in export.PLATFORMS}|{'native-qualified'})
        for p,runner in [('darwin','macos-latest'),('linux','ubuntu-latest'),('windows','windows-latest')]:
            for kind in ('prepare','workers'):
                block=jobs[kind+'-'+p]
                self.assertIn('runs-on: '+runner,block)
                self.assertIn('timeout-minutes: 20',block)
                self.assertIn('shell: bash',block)
                for pin in ("python-version: '3.12'","go-version: '1.27.4'",'cache: false',
                            'gopls@v0.23.0','go mod download','ref: ${{ github.sha }}'):
                    self.assertIn(pin,block)
                self.assertIn('if: always()\n        uses: actions/upload-artifact@v4',block)
                self.assertIn('--exit-code-file "$RUN_BASE/diagnostics/exit-code"',block)
                self.assertIn('--revision "$GITHUB_SHA"',block)
                self.assertNotIn('continue-on-error',block)
            worker=jobs['workers-'+p];preparation=jobs['prepare-'+p]
            self.assertEqual(re.findall(r'^    needs: (.*)$',worker,re.M),['prepare-'+p])
            self.assertNotIn('needs:',preparation)
            self.assertIn('shard: [0, 1, 2, 3, 4, 5, 6, 7]',worker)
            self.assertIn('fail-fast: false',worker)
            self.assertNotIn('--prepare-output',worker)
            self.assertIn('--prepared-artifact "$RUN_BASE/preparation/preparation.tar"',worker)
            self.assertIn('needs.prepare-'+p+'.outputs.sha256',worker)
            self.assertIn('artifact-ids: ${{ needs.prepare-'+p+'.outputs.artifact-id }}',worker)
            self.assertIn('--prepare-output "$RUN_BASE/preparation.tar" --shard-count 8',preparation)
            self.assertIn('sha256: ${{ steps.export.outputs.sha256 }}',preparation)
            self.assertNotIn('matrix:',preparation)
        final=jobs['native-qualified']
        self.assertIn('needs: [prepare-darwin, workers-darwin, prepare-linux, workers-linux, prepare-windows, workers-windows]',final)
        self.assertIn('    if: always()',final)
        self.assertIn('NATIVE_JOB_RESULTS: ${{ toJSON(needs) }}',final)
        self.assertIn('pattern: native-worker-*-${{ github.sha }}',final)
        self.assertIn('merge-multiple: false',final)
        for arg in ('--aggregate-format prepared-v1','--preparation-approvals "$RUN_BASE/approvals.json"',
                    '--expect-platform darwin','--expect-platform linux','--expect-platform windows',
                    '--expect-revision "$GITHUB_SHA"','--shard-count 8'):
            self.assertIn(arg,final)
        for forbidden in ('--include-untracked-go','--expected-source-root','prepared-local-v1','github-token:','run-id:'):
            self.assertNotIn(forbidden,text)
        self.assertEqual(text.count('if-no-files-found: error'),13)


if __name__ == '__main__':
    unittest.main()
