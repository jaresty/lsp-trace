"""Focused shared-preparation admission controls; synthetic metadata is not OS execution."""
from pathlib import Path
import copy
import io
import json
import os
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import native_preparation as prep
import check_native_contracts as native


def local_fixture_environment():
    """Only synthetic local admission calls may opt out of the hosted guard."""
    return patch.dict(os.environ, {'GITHUB_ACTIONS': ''})


class FixtureEnvironmentTests(unittest.TestCase):
    def test_nested_context_restores_hosted_environment_even_on_error(self):
        original = dict(os.environ)
        with patch.dict(os.environ, {'CI': 'true', 'GITHUB_ACTIONS': 'true'}):
            hosted = dict(os.environ)
            with self.assertRaisesRegex(RuntimeError, 'fixture failure'):
                with local_fixture_environment():
                    local = dict(os.environ)
                    self.assertEqual(local, dict(hosted, GITHUB_ACTIONS=''))
                    with local_fixture_environment():
                        self.assertEqual(dict(os.environ), local)
                    self.assertEqual(dict(os.environ), local)
                    raise RuntimeError('fixture failure')
            self.assertEqual(dict(os.environ), hosted)
        self.assertEqual(dict(os.environ), original)


class ArtifactTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()

    def archive(self, files=None, mutate=None):
        files = files or {'catalog.json': b'{}', 'runtime/lsp-trace': b'executable'}
        entries = {n:{'sha256':prep.sha(b), 'size':len(b), 'mode':0o755 if n.startswith('runtime/') else 0o644}
                   for n,b in files.items()}
        manifest = json.dumps({'schema':prep.SCHEMA,'files':entries}).encode()
        rows = [('manifest.json',manifest,0o644,tarfile.REGTYPE)] + [(n,b,entries[n]['mode'],tarfile.REGTYPE) for n,b in files.items()]
        if mutate: mutate(rows)
        path = self.root/'input.tar'
        with tarfile.open(path,'w',format=tarfile.USTAR_FORMAT) as tar:
            for name,data,mode,kind in rows:
                info=tarfile.TarInfo(name); info.size=len(data); info.mode=mode; info.type=kind
                if kind in (tarfile.SYMTYPE,tarfile.LNKTYPE): info.linkname='/outside'
                tar.addfile(info,io.BytesIO(data))
        return path,prep.sha(path.read_bytes())

    def reject(self, files=None, mutate=None, digest=None):
        path,sha=self.archive(files,mutate)
        target=self.root/'restored'
        with self.assertRaises((RuntimeError,ValueError,tarfile.TarError)):
            prep.unpack(path,digest or sha,target)
        self.assertFalse(target.exists())

    def test_valid_bytes_and_executable_mode(self):
        path,sha=self.archive()
        prep.unpack(path,sha,self.root/'restored')
        self.assertEqual((self.root/'restored/runtime/lsp-trace').read_bytes(),b'executable')
        if os.name!='nt': self.assertEqual((self.root/'restored/runtime/lsp-trace').stat().st_mode & 0o777,0o755)

    def test_wrong_approved_digest(self):
        self.reject(digest='0'*64)

    def test_unsafe_names(self):
        for name in ('/etc/evil','../evil','raw/../evil','C:/evil','C:evil','\\\\host\\share',
                     'raw\\evil','raw//evil','raw/./evil','runtime/CON','raw/trailing.','raw/trailing '):
            with self.subTest(name=name): self.reject({name:b'x'})

    def test_links_and_directories(self):
        for kind in (tarfile.SYMTYPE,tarfile.LNKTYPE,tarfile.DIRTYPE):
            with self.subTest(kind=kind):
                self.reject(mutate=lambda rows:rows.append(('raw/link',b'',0o644,kind)))

    def test_duplicate_and_case_collision(self):
        self.reject(mutate=lambda rows:rows.append(rows[-1]))
        self.reject({'generated/A.go':b'a','generated/a.go':b'a'})
        self.reject({'generated/a.go':b'a','generated/a.go/b.go':b'a'})

    def test_digest_size_and_mode_mismatch(self):
        for field,value in ((1,b'wrong'),(1,b'executable-longer'),(2,0o644)):
            def change(rows):
                row=list(rows[-1]);row[field]=value;rows[-1]=tuple(row)
            with self.subTest(field=field,value=value):self.reject(mutate=change)

    def test_undeclared_runtime_and_mutable_state(self):
        for name in ('runtime/config.toml','raw/workflow/store/object','generated/go.mod','raw/.git/config'):
            with self.subTest(name=name):self.reject({name:b'x'})

    def test_destination_symlink_escape(self):
        path,sha=self.archive()
        (self.root/'real').mkdir()
        try:(self.root/'link').symlink_to(self.root/'real',target_is_directory=True)
        except OSError as exc:self.skipTest(str(exc))
        with self.assertRaisesRegex(RuntimeError,'symlink'):
            prep.unpack(path,sha,self.root/'link/restored')
        self.assertFalse((self.root/'real/restored').exists())

    def test_truncated_archive(self):
        path,_=self.archive();path.write_bytes(path.read_bytes()[:800])
        with self.assertRaises((RuntimeError,tarfile.TarError)):
            prep.unpack(path,prep.sha(path.read_bytes()),self.root/'restored')


class NestedTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup)
        self.raw=Path(self.temp.name)
        self.old='/producer/evidence/native/run-one'
        self.status={'evidence':self.old,'source_root':'/producer','binary':'/producer/evidence/lsp-trace',
                     'python_executable':'/python','go':{'GOOS':'darwin','GOHOSTOS':'darwin'}}
        self.cli=self.raw/'workflow/cli-one';self.actor=self.raw/'workflow/actor-author-one'
        self.cli.mkdir(parents=True);self.actor.mkdir()
        self.record(self.cli,1,['/git','init'])
        self.record(self.cli,2,['/python','/producer/tests/e2e/workflow_actor.py',self.status['binary'],
                                self.old+'/workflow/lsp-minimal-live-one/inventory','run','{}','author','valid'],
                    output={'Evidence':{'RawReceipts':self.old+'/workflow/actor-author-one'}})
        self.record(self.actor,1,[self.status['binary'],'inventory','read'])
        (self.raw/'workflow/workflow-cli.txt').write_text('PASS terminal\n')

    def record(self,directory,i,argv,output=None,success=True,rc=0,stdin=False):
        stem=directory/('%03d'%i)
        r={'version':1,'argv':argv,'cwd':self.old+'/workflow/lsp-minimal-live-one','pid':1,
           'expected_success':success,'returncode':rc,'stdin_present':stdin}
        stem.with_suffix('.json').write_text(json.dumps(r))
        stem.with_suffix('.stdout').write_text(json.dumps(output or {}))
        stem.with_suffix('.stderr').write_text('')
        if stdin:stem.with_suffix('.stdin').write_text('exact')

    def change(self,path,key,value):
        record=json.loads(path.read_text());record[key]=value;path.write_text(json.dumps(record))

    def test_expected_refusal_and_complete_bindings(self):
        self.record(self.cli,3,[self.status['binary'],'inventory','read'],success=False,rc=7,stdin=True)
        result=prep.nested(self.raw,self.status)
        self.assertEqual(result['actor_references'],['actor-author-one'])
        self.assertIn('workflow/cli-one/003.stdin',result['files'])
        self.assertIn('unrecorded',result['coverage'])

    def test_windows_git_basename_case_uses_producer_not_reviewer(self):
        self.status['go'] = {'GOOS':'windows','GOHOSTOS':'windows'}
        for executable in (r'C:\Program Files\Git\ucrt64\bin\git.EXE',
                           r'C:\Program Files\Git\bin\Git.Exe', 'C:/tools/GIT', 'C:/tools/git.exe'):
            with self.subTest(executable=executable):
                self.record(self.cli,1,[executable,'init'])
                before=(self.cli/'001.json').read_bytes()
                prep.nested(self.raw,self.status)
                self.assertEqual((self.cli/'001.json').read_bytes(),before)

    def test_nonwindows_git_case_remains_exact(self):
        for osname in ('darwin','linux'):
            self.status['go']={'GOOS':osname,'GOHOSTOS':osname}
            for executable in ('/tools/git.EXE','/tools/Git.Exe','/tools/GIT'):
                with self.subTest(osname=osname,executable=executable):
                    self.record(self.cli,1,[executable,'init'])
                    with self.assertRaisesRegex(RuntimeError,'unknown nested executable'):
                        prep.nested(self.raw,self.status)
            for executable in ('/tools/git','/tools/git.exe'):
                self.record(self.cli,1,[executable,'init'])
                prep.nested(self.raw,self.status)

    def test_windows_closed_names_traversal_and_actor_git_rejected(self):
        self.status['go']={'GOOS':'windows','GOHOSTOS':'windows'}
        for executable in ('C:/tools/git.exe.evil','C:/tools/notgit.EXE','C:/tools/cmd.exe',
                           'C:/tools/powershell.exe','C:/tools/sh','C:/tools/python.EXE',
                           'C:/tools/lsp-trace.EXE','C:/tools/../git.EXE','C:/tools/./git.EXE'):
            with self.subTest(executable=executable):
                self.record(self.cli,1,[executable,'init'])
                with self.assertRaises(RuntimeError):prep.nested(self.raw,self.status)
        self.record(self.cli,1,['C:/tools/git.EXE','init'])
        self.record(self.actor,1,['C:/tools/git.EXE','init'])
        with self.assertRaisesRegex(RuntimeError,'unknown nested executable'):
            prep.nested(self.raw,self.status)

    def test_windows_python_and_binary_keep_exact_bound_identity(self):
        self.status['go']={'GOOS':'windows','GOHOSTOS':'windows'}
        self.status['python_executable']='C:/Python/Python.EXE'
        self.status['binary']='C:/build/lsp-trace.EXE'
        argv=[self.status['python_executable'],'/producer/tests/e2e/workflow_actor.py',
              self.status['binary'],self.old+'/workflow/lsp-minimal-live-one/inventory','run','{}','author','valid']
        self.record(self.cli,2,argv,output={'Evidence':{'RawReceipts':self.old+'/workflow/actor-author-one'}})
        self.record(self.actor,1,[self.status['binary'],'inventory','read'])
        prep.nested(self.raw,self.status)
        for executable in ('C:/wrong/Python.EXE','C:/Python/python.exe'):
            self.record(self.cli,2,[executable,*argv[1:]])
            with self.assertRaisesRegex(RuntimeError,'bad actor invocation'):prep.nested(self.raw,self.status)
        self.record(self.cli,2,argv,output={'Evidence':{'RawReceipts':self.old+'/workflow/actor-author-one'}})
        for executable in ('C:/wrong/lsp-trace.EXE','C:/build/lsp-trace.exe'):
            self.record(self.actor,1,[executable,'inventory','read'])
            with self.assertRaisesRegex(RuntimeError,'unknown nested executable'):prep.nested(self.raw,self.status)

    def test_unexpected_exit_and_missing_expectation(self):
        path=self.actor/'001.json'
        self.change(path,'returncode',2)
        with self.assertRaisesRegex(RuntimeError,'outcome'):prep.nested(self.raw,self.status)
        self.change(path,'returncode',0);self.change(path,'expected_success',False)
        with self.assertRaisesRegex(RuntimeError,'outcome'):prep.nested(self.raw,self.status)

    def test_missing_or_orphan_stream(self):
        path=self.actor/'001.stderr';path.unlink()
        with self.assertRaises(RuntimeError):prep.nested(self.raw,self.status)
        path.write_text('');(self.actor/'001.stdin').write_text('orphan')
        with self.assertRaisesRegex(RuntimeError,'orphan'):prep.nested(self.raw,self.status)

    def test_missing_or_bad_actor_reference(self):
        path=self.cli/'002.stdout'
        for value in (self.old+'/workflow/actor-author-missing','/outside/actor-author-one',self.old+'/workflow/../actor-author-one'):
            path.write_text(json.dumps({'Evidence':{'RawReceipts':value}}))
            with self.assertRaises(RuntimeError):prep.nested(self.raw,self.status)

    def test_orphan_actor(self):
        other=self.raw/'workflow/actor-reviewer-two';other.mkdir()
        self.record(other,1,[self.status['binary'],'inventory','read'])
        with self.assertRaisesRegex(RuntimeError,'orphan'):prep.nested(self.raw,self.status)

    def test_wrong_interpreter_argv_cwd_order(self):
        path=self.cli/'002.json';original=path.read_text()
        for key,value in (('argv',['/wrong','/producer/tests/e2e/workflow_actor.py',self.status['binary'],'d','r','{}','author','valid']),
                          ('argv',['/python','-c','pass']),('cwd','/outside'),('cwd',self.old+'/workflow/lsp-minimal-live-other')):
            path.write_text(original);self.change(path,key,value)
            with self.assertRaises(RuntimeError):prep.nested(self.raw,self.status)
        path.write_text(original);path.rename(self.cli/'004.json')
        with self.assertRaisesRegex(RuntimeError,'order'):prep.nested(self.raw,self.status)


class ModeTests(unittest.TestCase):
    def test_default_full_unchanged(self):
        args=native.options([])
        self.assertIsNone(args.shard_count);self.assertIsNone(args.prepare_output);self.assertIsNone(args.prepared_artifact)

    def test_missing_artifact_digest_and_bad_partition(self):
        for argv in (['--prepared-artifact','a'],['--prepared-sha256','0'*64],
                     ['--prepare-output','a','--shard-count','7'],
                     ['--prepared-artifact','a','--prepared-sha256','0'*64,'--shard-count','8'],
                     ['--prepare-output','a','--shard-count','8','--shard-index','0']):
            with self.subTest(argv=argv),self.assertRaises(RuntimeError):native.options(argv)

    def test_valid_sharing_modes(self):
        self.assertEqual(native.options(['--prepare-output','a','--shard-count','8']).prepare_output,Path('a'))
        self.assertEqual(native.options(['--prepared-artifact','a','--prepared-sha256','0'*64,'--shard-count','8',
                                         '--shard-index','0']).shard_index,0)

    def test_source_platform_toolchain_provider_bindings(self):
        go={'GOMOD':'/producer/go.mod','GOOS':'darwin','GOHOSTOS':'darwin','GOARCH':'arm64',
            'GOHOSTARCH':'arm64','GOVERSION':'go1.27.4','GOEXE':''}
        source={'go.mod':'a'*64}
        fixture={'candidate_sources':source,'go':go,'python':'python exact version',
                 'provider':{'version':'provider version','sha256':'b'*64}}
        worker=dict(go,GOMOD='/worker/go.mod')
        args=[fixture,source,worker,'python exact version','provider version','b'*64]
        prep.check_identity(*args)  # Path bytes differ, meaningful identities do not.
        for key,value in (('GOOS','linux'),('GOHOSTOS','linux'),('GOARCH','amd64'),
                          ('GOVERSION','go1.27.5'),('GOEXE','.exe')):
            bad=list(args);bad[2]=dict(worker,**{key:value})
            with self.subTest(key=key),self.assertRaises(RuntimeError):prep.check_identity(*bad)
        for index,value in ((1,{'go.mod':'c'*64}),(3,'other Python'),(4,'other provider'),(5,'c'*64)):
            bad=list(args);bad[index]=value
            with self.subTest(index=index),self.assertRaises(RuntimeError):prep.check_identity(*bad)

    def test_only_generated_prefix_is_mapped(self):
        self.assertEqual(prep.canonical({'lsp-trace/a','lsp-trace/evidence/native/run-a/workflow'},
                                        {('lsp-trace/a','TestA')},'lsp-trace/evidence/native/run-a'),
                         prep.canonical({'lsp-trace/a','lsp-trace/evidence/native/run-b/workflow'},
                                        {('lsp-trace/a','TestA')},'lsp-trace/evidence/native/run-b'))
        with self.assertRaises(RuntimeError):prep.canonical({'lsp-trace/evidence/native/run-c'},set(),'lsp-trace/evidence/native/run-b')


# The following receipts deliberately simulate three OS metadata sets. They are
# not native platform execution and do not claim provider/process authenticity.
def fixture_timing(stage=None):
    value={'version':1,'start_utc':'2027-01-01T00:00:00.000000Z','end_utc':'2027-01-01T00:00:00.000000Z','elapsed_ns':0}
    if stage is not None:value['stage']=stage
    return value


def fixture_stage(parent=None,kind='stage'):
    return dict(fixture_timing(),parent=parent,kind=kind,status='completed')


def fixture_archive(path, data):
    """Test producer, not verifier: fresh hashes explicitly approve each mutation."""
    entries={n:{'sha256':prep.sha(b),'size':len(b),'mode':0o755 if n.startswith('runtime/') else 0o644} for n,b in data.items()}
    files=dict(data,**{'manifest.json':json.dumps({'schema':prep.SCHEMA,'files':entries}).encode()})
    with tarfile.open(path,'w',format=tarfile.USTAR_FORMAT) as tar:
        for n,b in sorted(files.items()):
            info=tarfile.TarInfo(n);info.size=len(b);info.mode=entries[n]['mode'] if n in entries else 0o644
            tar.addfile(info,io.BytesIO(b))
    return prep.sha(path.read_bytes()), entries


def prepared_fixture(root):
    import shutil
    import native_partition as part
    from test_native_contracts import PartitionContracts, encoded
    seed=root/'seed';seed.mkdir()
    previous=PartitionContracts().fixture(seed)[0]
    original=part.load(previous/'status.json')
    topology=root/'topology';(topology/'preparations').mkdir(parents=True);(topology/'workers').mkdir()
    approvals={'schema':'native-preparation-approvals/v1','preparations':{}}
    output={'root':topology,'expected':seed/'expected','approvals':root/'approvals.json','preparations':{}}
    for osname in ('darwin','linux','windows'):
        status=copy.deepcopy(original)
        for key in ('partition','package_errors','tests','go_returncodes'):status.pop(key,None)
        status.update(status='preparation-passed',mode='all-tests-required')
        status['preparation']={'version':1,'partitions':8,'generated_prefix':'lsp-trace/'+previous.relative_to(seed).as_posix()}
        go=status['go'];go.update(GOOS=osname,GOHOSTOS=osname,GOARCH='arm64' if osname=='darwin' else 'amd64',
                                  GOHOSTARCH='arm64' if osname=='darwin' else 'amd64',GOEXE='.exe' if osname=='windows' else '')
        status['binary']=str(seed/'evidence'/('lsp-trace'+go['GOEXE']))
        stages={}
        for label in ('preparation','source-enumeration','source-hash','dependency-validation','python-checks',
                      'fixture-validation','generated-snapshot','discovery','package-discovery-validation','root-discovery-validation'):
            parent='preparation' if label in ('source-enumeration','source-hash','dependency-validation') else \
                   'discovery' if label in ('package-discovery-validation','root-discovery-validation') else None
            stages[label]=fixture_stage(parent,'stage' if label in ('preparation','python-checks','discovery') else 'phase')
        status['timing']={'version':1,'stages':stages}
        data={}
        for i in range(1,int(status['root_discovery_receipt'])+1):
            stem='%03d'%i
            for ext in ('.json','.stdout','.stderr'):data['raw/'+stem+ext]=(previous/(stem+ext)).read_bytes()
            r=json.loads(data['raw/'+stem+'.json'])
            stage='preparation' if stem in status['prerequisite_receipts'].values() else \
                  'python-checks' if stem in status['python_receipts'].values() else 'discovery'
            r['timing']=fixture_timing(stage)
            if stem==status['prerequisite_receipts']['build']:r['argv']=['go','build','-o',status['binary'],'./cmd/lsp-trace']
            data['raw/'+stem+'.json']=json.dumps(r).encode()
        data['raw/'+status['prerequisite_receipts']['go-env']+'.stdout']=json.dumps(go).encode()
        data['raw/'+status['prerequisite_receipts']['binary-env']+'.stdout']=json.dumps({k:go[k] for k in part.BINARY_KEYS}).encode()
        data['runtime/lsp-trace'+go['GOEXE']]=(previous/'native-binary').read_bytes()
        for n in ('native-root.json','native-root.receipt.json'):data['fixture/'+n]=(previous/n).read_bytes()
        for n in status['generated_discovery_sources']:data['generated/'+n]=(previous/part.SNAPSHOT/n).read_bytes()
        base=status['evidence']+'/workflow/lsp-minimal-live-fixture';child=status['evidence']+'/workflow/actor-author-fixture'
        nested_files=[]
        def nested(owner,number,argv,success=True,rc=0,stdin=None,stdout=None):
            stem='workflow/'+owner+'/%03d'%number
            record={'version':1,'argv':argv,'cwd':base,'pid':10 if owner.startswith('cli') else 11,
                    'expected_success':success,'returncode':rc,'stdin_present':stdin is not None}
            values={'.json':json.dumps(record).encode(),'.stdout':json.dumps(stdout or {}).encode(),'.stderr':b''}
            if stdin is not None:values['.stdin']=stdin
            for ext,b in values.items():data['raw/'+stem+ext]=b;nested_files.append(stem+ext)
        nested('cli-fixture',1,[status['binary'],'inventory','read'])
        nested('cli-fixture',2,[status['binary'],'inventory','submit'],False,7,b'{"expected":"refusal"}')
        nested('cli-fixture',3,[status['python_executable'],str(seed/'tests/e2e/workflow_actor.py'),status['binary'],
                              base+'/inventory','run','{}','author','valid'],stdout={'Evidence':{'RawReceipts':child}})
        nested('actor-author-fixture',1,[status['binary'],'inventory','read'])
        data['raw/workflow/workflow-cli.txt']=b'PASS synthetic recorded workflow terminal\n'
        data['catalog.json']=json.dumps({'schema':prep.SCHEMA,'observed_receipts':{'coverage':prep.COVERAGE,
             'files':sorted(nested_files),'actor_references':['actor-author-fixture']}}).encode()
        data['raw/status.json']=json.dumps(status).encode()
        artifact=topology/'preparations'/(osname+'.tar');digest,entries=fixture_archive(artifact,data)
        approvals['preparations'][osname]=digest
        output['preparations'][osname]={'status':status,'data':data,'entries':entries,'digest':digest}
        for index in range(8):
            directory=topology/'workers'/osname/str(index);directory.mkdir(parents=True)
            source=('C:/workers/w' if osname=='windows' else '/workers/w')+str(index)
            evidence=source+'/evidence/native/run-worker-'+str(index)
            payload=source+'/evidence/native/_prepared-run-worker-'+str(index)
            artifact_path=('C:/incoming/' if osname=='windows' else '/incoming/')+osname+'.tar'
            python='C:/Python/python.exe' if osname=='windows' else '/python/worker'
            provider='C:/tools/gopls.exe' if osname=='windows' else '/tools/gopls'
            wgo=dict(go,GOMOD=source+'/go.mod')
            prefix='lsp-trace/evidence/native/run-worker-'+str(index)
            oldprefix=status['preparation']['generated_prefix']
            def mapping(package):return prefix+package[len(oldprefix):] if package.startswith(oldprefix+'/') else package
            packages={mapping(p) for p in status['discovered_packages']}
            roots={(mapping(p),n) for p,n in status['discovered_roots']}
            selected={(p,n) for p in packages for n in sorted(n for q,n in roots if q==p)[index::8]}
            generated=status['generated_discovery_sources']
            for n in generated:
                for target in (directory/n,directory/part.SNAPSHOT/n):target.parent.mkdir(parents=True,exist_ok=True);target.write_bytes(data['generated/'+n])
            st={'status':'prepared-worker-passed','mode':'prepared-worker/v1','evidence':evidence,'source_root':source,
                'phases':{},'prepared_sha256':digest,'prepared_artifact':artifact_path,'include_untracked_go':True,
                'python':status['python'],'python_executable':python,'offline':native.OFFLINE,'prerequisite_receipts':{},
                'timing':{'version':1,'stages':{n:fixture_stage() for n in ('artifact-admission','discovery','go-tests')}},
                'prepared_payload':payload,'generated_discovery_sources':generated,'go':wgo,'candidate_sources':status['candidate_sources'],
                'preparation_evidence':status['evidence'],'preparation_coverage':prep.COVERAGE,
                'provider':dict(status['provider'],path=provider),'discovered_packages':sorted(packages),'discovered_roots':sorted(roots),
                'partition':{'version':2,'index':index,'count':8,'generated_prefix':prefix,'generated_go_sources':generated,
                    'selected_roots':sorted(selected),'build_only_packages':sorted(packages-{p for p,n in selected}),
                    'package_receipts':{},'post_execution_go_sources':generated},'package_errors':[], 'go_returncodes':[0]*len(packages)}
            executable=payload+'/runtime/lsp-trace'+go['GOEXE']
            observation={'schema':'native-worker-identity/v1','source_root':source,'sources':status['candidate_sources'],
                'python':{'executable':python,'version':status['python']},'provider':{'path':provider,'sha256':status['provider']['sha256']},
                'artifact':{'path':artifact_path,'sha256':digest},'payload':payload,
                'payload_files':{n:{'sha256':m['sha256'],'size':m['size']} for n,m in entries.items()},'binary_executable':True,
                'environment':dict(native.OFFLINE,MINIMAL_LIVE_GOPLS=provider,MINIMAL_CLI_BINARY=executable,
                    TRIAGE_REVIEW_BINARY=executable,LSP_TRACE_READABLE_INPUT=payload+'/fixture/native-root.json',
                    MINIMAL_EVIDENCE_DIR=evidence+'/workflow')}
            seq=0
            def command(argv,text,stage):
                nonlocal seq
                seq+=1;stem='%03d'%seq
                record={'argv':argv,'cwd':source,'status':'completed','returncode':0,'timing':fixture_timing(stage)}
                (directory/(stem+'.json')).write_text(json.dumps(record));(directory/(stem+'.stdout')).write_text(text)
                (directory/(stem+'.stderr')).write_text('');return stem
            for label,argv,text in [('go-env',['go','env','-json',*part.GO_KEYS],json.dumps(wgo)),
                ('python-identity',[python,'-c',part.PYTHON_IDENTITY],json.dumps(observation['python'])),
                ('provider-version',[provider,'version'],status['provider']['version']),
                ('worker-identity',[python,source+'/scripts/native_preparation.py','--worker-identity',provider,payload,artifact_path],json.dumps(observation))]:
                st['prerequisite_receipts'][label]=command(argv,text,'artifact-admission')
            pkg_records=json.loads('['+','.join(json.dumps(r) for r in native.json_stream(data['raw/'+status['package_discovery_receipt']+'.stdout'].decode()))+']')
            for r in pkg_records:r['ImportPath']=mapping(r['ImportPath']);r['Dir']=source+'/'+r['ImportPath'].removeprefix('lsp-trace/')
            st['package_discovery_receipt']=command(['go','list','-json','./...'],encoded(pkg_records),'discovery')
            discovery=[]
            for p in sorted(packages):
                discovery.append({'Action':'start','Package':p})
                discovery.extend({'Action':'output','Package':p,'Output':n+'\n'} for q,n in sorted(roots) if q==p)
                discovery.append({'Action':'pass' if any(q==p for q,n in roots) else 'skip','Package':p})
            st['root_discovery_receipt']=command(['go','test','-list','.','-json','./...'],encoded(discovery),'discovery')
            terminals={}
            for p in sorted(packages):
                chosen=sorted(n for q,n in selected if q==p)
                pattern='^('+'|'.join(__import__('re').escape(n) for n in chosen)+')$' if chosen else '^$'
                events=[{'Action':'start','Package':p}]
                for n in chosen:events.extend({'Action':a,'Package':p,'Test':n} for a in ('run','pass'))
                terminals[p]='pass' if any(q==p for q,n in roots) else 'skip'
                events.append({'Action':terminals[p],'Package':p})
                st['partition']['package_receipts'][p]=command(['go','test','-json','-count=1','-timeout=10m','-run',pattern,p],encoded(events),'go-tests')
            st['tests']={'discovered_roots':len(selected),'attempted_roots':len(selected),'root_counts':{'pass':len(selected),'fail':0,'skip':0},
                         'subtest_counts':{'pass':0,'fail':0,'skip':0},'failed_roots':[],'skipped_tests':[],
                         'no_test_packages':sorted(p for p,a in terminals.items() if a=='skip'),'package_terminals':terminals,'errors':[]}
            (directory/'status.json').write_text(json.dumps(st))
    output['approvals'].write_text(json.dumps(approvals))
    return output


class PreparedAggregateTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name).resolve();self.fixture=prepared_fixture(self.root)

    def aggregate(self,**kwargs):
        import native_partition as part
        args=dict(expected_root=self.fixture['expected'],format='prepared-v1',approvals=self.fixture['approvals'])
        args.update(kwargs)
        with local_fixture_environment():
            return part.aggregate(self.fixture['root'],8,['darwin','linux','windows'],None,True,**args)

    def worker(self,index=0,osname='darwin'):
        return self.fixture['root']/'workers'/osname/str(index)

    def edit_json(self,path,fn):
        value=json.loads(path.read_text());fn(value);path.write_text(json.dumps(value))

    def test_three_platform_fixture_exact_accounting(self):
        result=self.aggregate()
        self.assertEqual(result['schema'],'native-prepared-aggregate/v1')
        self.assertEqual((result['preparations'],result['workers']),(3,24))
        self.assertEqual(result['status'],'local-archive-prepared-topology-passed')
        for osname in ('darwin','linux','windows'):
            self.assertEqual(result['platforms'][osname]['roots'],6)
            self.assertEqual(sum(result['platforms'][osname]['selected_counts']),6)
            self.assertEqual(result['platforms'][osname]['shards'],8)

    def test_windows_git_case_admission_requires_verified_producer_platform(self):
        # Synthetic Windows producer on any reviewer OS, not native execution.
        original=self.fixture['preparations']['windows']['data']
        for mutation in ('none','declared-only','cross-compiled','unknown-name'):
            with self.subTest(mutation=mutation),tempfile.TemporaryDirectory(dir=self.root) as temporary:
                data=dict(original);status=json.loads(data['raw/status.json'])
                path='raw/workflow/cli-fixture/001.json';record=json.loads(data[path])
                record['argv']=[r'C:\Program Files\Git\ucrt64\bin\git.EXE','init']
                if mutation=='unknown-name':record['argv'][0]='C:/tools/git.exe.evil'
                data[path]=json.dumps(record).encode()
                if mutation=='declared-only':
                    # A Windows declaration cannot override the recorded environment.
                    go=dict(status['go'],GOOS='linux',GOHOSTOS='linux')
                    data['raw/'+status['prerequisite_receipts']['go-env']+'.stdout']=json.dumps(go).encode()
                if mutation=='cross-compiled':
                    status['go']['GOHOSTOS']='linux'
                    data['raw/'+status['prerequisite_receipts']['go-env']+'.stdout']=json.dumps(status['go']).encode()
                data['raw/status.json']=json.dumps(status).encode()
                directory=Path(temporary);digest,_=fixture_archive(directory/'input.tar',data)
                prep.unpack(directory/'input.tar',digest,directory/'payload')
                if mutation=='none':
                    admitted=prep.verify_preparation(directory/'payload',status['candidate_sources'])
                    self.assertEqual(admitted['go']['GOOS'],'windows')
                    self.assertEqual((directory/'payload'/path).read_bytes(),data[path])
                else:
                    error='unknown nested executable' if mutation=='unknown-name' else 'native Go environment mismatch'
                    with self.assertRaisesRegex(RuntimeError,error):prep.verify_preparation(directory/'payload')

    def test_full_archive_typed_identity_admission(self):
        original=self.fixture['preparations']['darwin']['data']
        for key,value in (('version',True),('version',1.0),('partitions',8.0),('partitions',True),('unknown',1)):
            with self.subTest(key=key,value=value),tempfile.TemporaryDirectory(dir=self.root) as temporary:
                data=dict(original);status=json.loads(data['raw/status.json']);status['preparation'][key]=value
                data['raw/status.json']=json.dumps(status).encode();directory=Path(temporary)
                digest,_=fixture_archive(directory/'changed.tar',data)
                self.assertNotEqual(digest,self.fixture['preparations']['darwin']['digest'])
                prep.unpack(directory/'changed.tar',digest,directory/'payload')
                with self.assertRaisesRegex(RuntimeError,'schema'):prep.verify_preparation(directory/'payload')
        self.aggregate()  # integer identities still admit

    def test_missing_duplicate_and_unknown_topology(self):
        root=self.fixture['root']
        cases=[root/'preparations/darwin.tar',root/'workers/linux/7',root/'workers/windows/0/status.json']
        for path in cases:
            hidden=self.root/'hidden';path.rename(hidden)
            try:
                with self.subTest(path=path),self.assertRaises((RuntimeError,OSError)):self.aggregate()
            finally:hidden.rename(path)
        for path in (root/'preparations/extra.tar',root/'extra',root/'workers/linux/8'):
            path.write_bytes(b'unexpected')
            try:
                with self.subTest(path=path),self.assertRaises(RuntimeError):self.aggregate()
            finally:path.unlink()
        st=self.worker()/'status.json';raw=st.read_bytes()
        for value in (1,True,0.0):
            self.edit_json(st,lambda s:s['partition'].update(index=value))
            with self.subTest(index=value),self.assertRaises(RuntimeError):self.aggregate()
            st.write_bytes(raw)

    def test_worker_binding_stage_and_schema_negatives(self):
        st=self.worker()/'status.json';raw=st.read_bytes()
        mutations=[lambda s:s.update(status='started'),lambda s:s.update(status='failed'),
                   lambda s:s.update(prepared_sha256='0'*64),lambda s:s.update(mode='all-tests-required'),
                   lambda s:s['partition'].update(version=2.0),lambda s:s['partition'].update(count=8.0),
                   lambda s:s['go'].update(GOOS='linux'),lambda s:s['go'].update(GOVERSION='other'),
                   lambda s:s['provider'].update(sha256='0'*64),lambda s:s.update(python='other'),
                   lambda s:s['candidate_sources'].update({'go.mod':'0'*64}),
                   lambda s:s['timing']['stages'].pop('discovery'),lambda s:s['timing']['stages']['go-tests'].update(status='interrupted'),
                   lambda s:s['partition']['selected_roots'].append(s['partition']['selected_roots'][0]),
                   lambda s:s['partition']['selected_roots'].pop(),lambda s:s['prerequisite_receipts'].pop('worker-identity'),
                   lambda s:s['prerequisite_receipts'].update({'worker-identity':'001'})]
        for i,change in enumerate(mutations):
            self.edit_json(st,change)
            with self.subTest(mutation=i),self.assertRaises(RuntimeError):self.aggregate()
            st.write_bytes(raw)

    def test_worker_commands_payload_and_stream_negatives(self):
        directory=self.worker();st=json.loads((directory/'status.json').read_text())
        package=next(p for p,n in st['partition']['selected_roots'])
        stem=st['partition']['package_receipts'][package]
        for key,value in (('cwd','/foreign'),('argv',['go','test','./...']),('returncode',1)):
            path=directory/(stem+'.json');raw=path.read_bytes();self.edit_json(path,lambda r:r.update({key:value}))
            with self.subTest(key=key),self.assertRaises(RuntimeError):self.aggregate()
            path.write_bytes(raw)
        for slot in (0,1,3,4,5):
            path=directory/'004.json';raw=path.read_bytes()
            self.edit_json(path,lambda r:r['argv'].__setitem__(slot,'/wrong'))
            with self.subTest(slot=slot),self.assertRaises(RuntimeError):self.aggregate()
            path.write_bytes(raw)
        path=directory/'004.stdout';raw=path.read_bytes()
        for change in (lambda r:r['payload_files'].pop('fixture/native-root.json'),lambda r:r['artifact'].update(sha256='0'*64),
                       lambda r:r['environment'].update(MINIMAL_CLI_BINARY='/wrong'),lambda r:r['sources'].update({'go.mod':'0'*64})):
            self.edit_json(path,change)
            with self.assertRaises(RuntimeError):self.aggregate()
            path.write_bytes(raw)
        orphan=directory/'999.stderr';orphan.write_text('orphan')
        with self.assertRaises(RuntimeError):self.aggregate()
        orphan.unlink();path=directory/(stem+'.stderr');raw=path.read_bytes();path.unlink()
        with self.assertRaisesRegex(RuntimeError,'missing or linked command evidence'):self.aggregate()
        path.write_bytes(raw)

    def test_raw_root_terminal_skip_and_build_only_negatives(self):
        directory=self.worker();st=json.loads((directory/'status.json').read_text())
        package=next(p for p,n in st['partition']['selected_roots']);path=directory/(st['partition']['package_receipts'][package]+'.stdout')
        raw=path.read_bytes();events=native.json_stream(raw.decode())
        changes=[lambda e:[r for r in e if not r.get('Test')],lambda e:e+[r for r in e if r.get('Test')],
                 lambda e:[r for r in e if not (r.get('Test') and r['Action']=='pass')],
                 lambda e:[dict(r,Action='skip') if r.get('Test') and r['Action']=='pass' else r for r in e],
                 lambda e:e+[{'Action':'run','Package':package,'Test':'TestUnknown'}],
                 lambda e:[dict(r,Action='skip') if not r.get('Test') and r['Action']=='pass' else r for r in e]]
        for i,change in enumerate(changes):
            path.write_text('\n'.join(json.dumps(r) for r in change(events)))
            with self.subTest(change=i),self.assertRaises(RuntimeError):self.aggregate()
            path.write_bytes(raw)
        no_tests=directory/(st['partition']['package_receipts']['lsp-trace/no-tests']+'.stdout');raw=no_tests.read_bytes()
        no_tests.write_text(raw.decode()+'\n'+json.dumps({'Action':'run','Package':'lsp-trace/no-tests','Test':'TestForeign'}))
        with self.assertRaises(RuntimeError):self.aggregate()

    def test_preparation_mutants_with_new_approval(self):
        osname='darwin';record=self.fixture['preparations'][osname];original=record['data']
        archive=self.fixture['root']/'preparations/darwin.tar';archive_raw=archive.read_bytes()
        approval_raw=self.fixture['approvals'].read_bytes()
        cli='raw/workflow/cli-fixture/'
        mutations=[('raw/status.json',lambda r:r.update(status='started')),
                   ('raw/status.json',lambda r:r['phases'].pop('python-workflow')),
                   ('raw/status.json',lambda r:r['timing']['stages'].pop('preparation')),
                   ('raw/status.json',lambda r:r['python_test_counts'].update({'python-scripts':2.0})),
                   ('raw/001.json',lambda r:r.update(argv=['git','wrong'])),
                   ('raw/001.json',lambda r:r.update(cwd='/wrong')),
                   (cli+'002.json',lambda r:r.update(expected_success=True)),
                   (cli+'003.stdout',lambda r:r['Evidence'].update(RawReceipts='/wrong'))]
        for name,change in mutations:
            data=dict(original);v=json.loads(data[name]);change(v);data[name]=json.dumps(v).encode()
            digest,_=fixture_archive(archive,data)
            self.edit_json(self.fixture['approvals'],lambda a:a['preparations'].update({osname:digest}))
            with self.subTest(name=name),self.assertRaises(RuntimeError):self.aggregate()
            archive.write_bytes(archive_raw);self.fixture['approvals'].write_bytes(approval_raw)
        # Missing stdin/stream or orphan recorder remain invalid even when the changed archive itself is approved.
        for name in (cli+'002.stdin',cli+'001.stderr'):
            data=dict(original);data.pop(name);digest,_=fixture_archive(archive,data)
            self.edit_json(self.fixture['approvals'],lambda a:a['preparations'].update({osname:digest}))
            with self.subTest(missing=name),self.assertRaises((RuntimeError,OSError)):self.aggregate()
            archive.write_bytes(archive_raw);self.fixture['approvals'].write_bytes(approval_raw)

    def test_explicit_local_mode_is_not_production_topology(self):
        import native_partition as part
        for osname in ('linux','windows'):
            (self.fixture['root']/'preparations'/(osname+'.tar')).rename(self.root/(osname+'.tar'))
            (self.fixture['root']/'workers'/osname).rename(self.root/osname)
        self.edit_json(self.fixture['approvals'],lambda a:a.update(preparations={'darwin':a['preparations']['darwin']}))
        args=dict(expected_root=self.fixture['expected'],approvals=self.fixture['approvals'])
        with local_fixture_environment():
            result=part.aggregate(self.fixture['root'],8,['darwin'],None,True,format='prepared-local-v1',**args)
        self.assertEqual(result['schema'],'native-prepared-local-aggregate/v1')
        self.assertEqual((result['preparations'],result['workers']),(1,8))
        with self.assertRaises(RuntimeError):part.aggregate(self.fixture['root'],8,['darwin'],None,True,format='prepared-v1',**args)

    def test_ci_rejects_local_archive_and_prepared_local_modes(self):
        import native_partition as part
        with patch.dict(os.environ, {'CI': 'true', 'GITHUB_ACTIONS': 'true'}):
            with self.assertRaisesRegex(RuntimeError, 'CI requires the default tracked source guard'):
                native.options(['--include-untracked-go'])
            with self.assertRaisesRegex(RuntimeError, 'forbidden in CI'):
                part.expected_sources(self.fixture['expected'], None, self.fixture['expected'], True)
            with self.assertRaisesRegex(RuntimeError, 'one-platform qualification is explicit and local-only'):
                part.aggregate(self.fixture['root'], 8, ['darwin'], None, True,
                               expected_root=self.fixture['expected'], format='prepared-local-v1',
                               approvals=self.fixture['approvals'])

    def test_bad_digest_has_no_command_or_preparation_fallback(self):
        import contextlib
        evidence=self.root/'fresh-run';evidence.mkdir()
        argv=['--include-untracked-go','--prepared-artifact',str(self.fixture['root']/'preparations/darwin.tar'),
              '--prepared-sha256','0'*64,'--shard-count','8','--shard-index','0']
        with local_fixture_environment(), \
             patch.object(native,'new_evidence',return_value=evidence), \
             patch.object(native.Recorder,'command',side_effect=AssertionError('command must not run')), \
             patch.object(native,'run_python_checks',side_effect=AssertionError('no fallback')), \
             contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(RuntimeError,'approved artifact digest mismatch'):native.main(argv)
        self.assertEqual(list(evidence.glob('[0-9]*.json')),[])

    def test_git_objects_independently_bind_new_topology(self):
        import native_partition as part
        revision='a'*40
        sources=self.fixture['preparations']['darwin']['status']['candidate_sources']
        for osname in ('darwin','linux','windows'):
            data=dict(self.fixture['preparations'][osname]['data'])
            status=json.loads(data['raw/status.json']);status.update(include_untracked_go=False,revision=revision,worktree_status='')
            old={k:v for k,v in data.items() if __import__('re').fullmatch(r'raw/[0-9]+\.(json|stdout|stderr)',k)}
            for k in old:data.pop(k)
            for k,b in old.items():
                stem,ext=k[4:].split('.',1);number=int(stem);new='%03d'%(number if number==1 else number+4)
                if ext=='json':
                    record=json.loads(b)
                    if stem==status['prerequisite_receipts']['platformguard']:record['argv']=record['argv'][:4]
                    b=json.dumps(record).encode()
                data['raw/'+new+'.'+ext]=b
            for number,label,argv,stdout in (
                (2,'git-revision',['git','rev-parse','HEAD'],revision+'\n'),
                (3,'git-status',['git','status','--porcelain=v1','--untracked-files=all'],''),
                (4,'git-diff',['git','diff','--binary','HEAD'],''),
                (5,'git-files',['git','ls-files','-z'],'\0'.join(sorted(sources))+'\0')):
                stem='%03d'%number
                data['raw/'+stem+'.json']=json.dumps({'argv':argv,'cwd':status['source_root'],'status':'completed','returncode':0,
                                                      'timing':fixture_timing('preparation')}).encode()
                data['raw/'+stem+'.stdout']=stdout.encode();data['raw/'+stem+'.stderr']=b''
            for refs in (status['prerequisite_receipts'],status['python_receipts']):
                for key,stem in refs.items():refs[key]='%03d'%(int(stem) if stem=='001' else int(stem)+4)
            status['prerequisite_receipts'].update({'git-revision':'002','git-status':'003','git-diff':'004','git-files':'005'})
            for key in ('package_discovery_receipt','root_discovery_receipt'):status[key]='%03d'%(int(status[key])+4)
            data['raw/status.json']=json.dumps(status).encode()
            digest,entries=fixture_archive(self.fixture['root']/'preparations'/(osname+'.tar'),data)
            self.edit_json(self.fixture['approvals'],lambda a:a['preparations'].update({osname:digest}))
            for index in range(8):
                directory=self.worker(index,osname);st=json.loads((directory/'status.json').read_text())
                numbered={p.name:p.read_bytes() for p in directory.glob('[0-9]*.*')}
                for p in directory.glob('[0-9]*.*'):p.unlink()
                for n,b in numbered.items():
                    stem,ext=n.split('.',1);(directory/('%03d.'%(int(stem)+3)+ext)).write_bytes(b)
                for number,label,argv,stdout in (
                    (1,'git-status',['git','status','--porcelain=v1','--untracked-files=all'],''),
                    (2,'git-files',['git','ls-files','-z'],'\0'.join(sorted(sources))+'\0'),
                    (3,'git-revision',['git','rev-parse','HEAD'],revision+'\n')):
                    stem='%03d'%number
                    (directory/(stem+'.json')).write_text(json.dumps({'argv':argv,'cwd':st['source_root'],'status':'completed',
                        'returncode':0,'timing':fixture_timing('artifact-admission')}))
                    (directory/(stem+'.stdout')).write_text(stdout);(directory/(stem+'.stderr')).write_text('')
                for refs in (st['prerequisite_receipts'],st['partition']['package_receipts']):
                    for key,stem in refs.items():refs[key]='%03d'%(int(stem)+3)
                st['prerequisite_receipts'].update({'git-status':'001','git-files':'002','git-revision':'003'})
                for key in ('package_discovery_receipt','root_discovery_receipt'):st[key]='%03d'%(int(st[key])+3)
                st.update(include_untracked_go=False,revision=revision,worktree_status='',prepared_sha256=digest)
                (directory/'status.json').write_text(json.dumps(st))
                observation=json.loads((directory/'007.stdout').read_text())
                observation['artifact']['sha256']=digest
                observation['payload_files']={n:{'sha256':m['sha256'],'size':m['size']} for n,m in entries.items()}
                (directory/'007.stdout').write_text(json.dumps(observation))
        # Mock only Git object transport, using independently retained object bytes.
        checkout=self.fixture['expected'];objects={n:(checkout/n).read_bytes() for n in sources};calls=[]
        def git(argv,**kwargs):
            self.assertEqual(kwargs['cwd'],checkout);calls.append(argv)
            if argv==['git','rev-parse','HEAD']:return (revision+'\n').encode()
            if argv==['git','ls-tree','-r','-z','--full-tree',revision]:
                return b''.join(('100644 blob '+('b'*40)+'\t'+n+'\0').encode() for n in sorted(objects))
            self.assertEqual(argv[:2],['git','show']);self.assertTrue(argv[2].startswith(revision+':'))
            return objects[argv[2][41:]]
        with patch.object(part.subprocess,'check_output',side_effect=git):
            result=part.aggregate(self.fixture['root'],8,['darwin','linux','windows'],revision,False,
                                  checkout=checkout,format='prepared-v1',approvals=self.fixture['approvals'])
            self.assertEqual(result['expected_source']['kind'],'git-objects')
            self.assertEqual(result['status'],'all-native-prepared-shards-passed')
            self.assertTrue(any(c[:2]==['git','show'] for c in calls))
            (checkout/'go.mod').write_bytes(objects['go.mod']+b'\n')
            with self.assertRaisesRegex(RuntimeError,'differ from Git objects'):
                part.aggregate(self.fixture['root'],8,['darwin','linux','windows'],revision,False,
                               checkout=checkout,format='prepared-v1',approvals=self.fixture['approvals'])

    def test_approval_corruption_source_and_format_boundaries(self):
        archive=self.fixture['root']/'preparations/linux.tar';raw=archive.read_bytes();archive.write_bytes(raw[:-1]+b'x')
        with self.assertRaisesRegex(RuntimeError,'digest'):self.aggregate()
        archive.write_bytes(raw)
        expected=self.fixture['expected']/'go.mod';raw=expected.read_bytes();expected.write_bytes(raw+b'\n')
        with self.assertRaisesRegex(RuntimeError,'source'):self.aggregate()
        expected.write_bytes(raw)
        with self.assertRaises(RuntimeError):self.aggregate(format='legacy')
        with self.assertRaises(RuntimeError):self.aggregate(format='prepared-local-v1')
        with self.assertRaises(RuntimeError):self.aggregate(approvals=None)


if __name__=='__main__':unittest.main()
