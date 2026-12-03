import base64,hashlib,json,os,pathlib,subprocess,tempfile
n=pathlib.Path(__file__).resolve().parent
os.umask(0o077); p=pathlib.Path(tempfile.mkdtemp(prefix='public-',dir=n/'tmp')); ws=p/'folder'; ws.mkdir();pub=p/'publication';pub.mkdir();body='package fixture\nfunc A() { A() }\n';(ws/'a.go').write_text(body);(ws/'go.mod').write_text('module fixture\n\ngo 1.24\n');env={'HOME':str(n/'home'),'TMPDIR':str(n/'tmp'),'PATH':'/usr/bin:/bin'};trace=p/'argv.jsonl';print('RUN',p,flush=True)
cfg=n/'home'/'.config'/'lsp-trace'/'config.toml';cfg.parent.mkdir(parents=True);cfg.write_text('[profiles.gopls]\ncommand = "/usr/bin/true"\nlanguage_ids = ["go"]\n')
def call(binary,argv,op):
 assert argv[0:2]==['lsp-trace','census'] and (op=='start' or argv[2:4]==['durable',op]);r=subprocess.run(argv,executable=n/binary,env=env,capture_output=True,timeout=30);(p/f'{call.i}.json').write_bytes(r.stdout);line={'index':call.i,'binary':binary,'argv':argv,'exit':r.returncode,'stderr':r.stderr.decode()};call.i+=1;print(json.dumps(line),flush=True);trace.open('a').write(json.dumps(line)+'\n');assert r.returncode==0 and r.stderr.count(b'ORDINARY_IO_PIPE')==int(op=='acquire');return json.loads(r.stdout)
call.i=0
start=call('producer',['lsp-trace','census',str(ws),'--publication-root',str(pub),'--acquisition-batches','1','--acquisition-bytes','1073741824'],'start');run=start['RunID'];store=pathlib.Path(start['Store']);end=call('producer',start['Operations']['acquire'],'acquire');assert end['RunID']==run and end['Capability']=='PREPARED_DESCRIBE_INPUT_AVAILABLE',end
ws.rename(p/'removed-source')
assert 'inspect-retained' in end['Operations'], 'admitted head must advertise paid original inspection'
headpath=store/('inventory-run-'+run+'.json'); before_inspect=json.loads(headpath.read_bytes())['Content']
inspect=call('reader',end['Operations']['inspect-retained'],'inspect-retained')['Inspection']
assert inspect['RunID']==run and inspect['Record']==end['Acquisition']['Prefix'] and inspect['Artifacts']
refs={r['ID']:r['Bytes'] for family in inspect['Evidence']['Families'] for k in ('Original','Proof','Composite') if (r:=family.get(k)) and r['ID']}
assert len(refs)==6 and set(refs)==set(inspect['Artifacts'])
for name,encoded in inspect['Artifacts'].items():
 raw=base64.b64decode(encoded,validate=True); assert len(raw)==refs[name] and hashlib.sha256(raw).hexdigest()==name and (store/('inventory-retained-original-'+name+'.json')).read_bytes()==raw
assert inspect['Head']!=end['Head'] and 'VERIFIED' in inspect['Qualification']
paid_raw=headpath.read_bytes(); paid=json.loads(paid_raw)['Content']; quote=end['InspectionBudget']
assert quote['Currency']=='H_LOGICAL_BYTES' and quote['Required']>0 and paid['Used']==before_inspect['Used']+quote['Required'] and paid['Packets']==before_inspect['Packets']+1 and paid['OrdinaryReader']['Inspections']==1
assert all(before_inspect[k]==paid[k] for k in ('Acquisition','RetainedInput','Input','Sequence','Status'))
# Stale head and a foreign record under the current head are pre-debit refusals.
old=end['Operations']['inspect-retained']; foreign=old.copy(); foreign[5:6]=[inspect['Head'],'0'*64,'1']
for rejected in (old,foreign):
 result=subprocess.run(rejected,executable=n/'reader',env=env,capture_output=True,timeout=30); assert result.returncode!=0 and not result.stdout and headpath.read_bytes()==paid_raw
print('PASS admitted original inspection, exact debit, stale and foreign refusals',len(refs),flush=True)
t=call('reader',end['Operations']['task'],'task');assert t['RunID']==run and t['Status']=='INPUT_AVAILABLE' and t['Phase']=='Describe' and set(t['Contract']['Operations'])=={'task','exact_task','current_task','read'}
# Read-only independent oracle: authenticate store refs and preserve exact JSON lexemes.
def digest(b):return hashlib.sha256(b).hexdigest()
def obj(prefix,ref):
 raw=(store/(prefix+ref['ID']+'.json')).read_bytes();assert len(raw)==ref['Bytes'] and digest(raw)==ref['ID'];return raw
def fields(raw):
 s=raw.decode();d=json.JSONDecoder();i=1;out={};assert s[0]=='{'
 while s[i]!='}':
  key,j=d.raw_decode(s,i);assert key not in out and s[j]==':';_,k=d.raw_decode(s,j+1);out[key]=s[j+1:k];i=k
  if s[i]==',':i+=1
 return out
head=json.loads((store/('inventory-run-'+run+'.json')).read_bytes())['Content'];a=json.loads(obj('inventory-admission-',head['Input']));raw=obj('inventory-evidence-',a['Evidence']);ev=json.loads(raw);orig=ev['Request']['Original']; assert a['RunID']==ev['RunID']==run and a['Index']==0 and a['LeadID']==ev['LeadID'] and ev['Unit']['URI']==(ws/'a.go').as_uri() and 'A()' in ev['Unit']['Body'] and a['Binding']['SourceUnitID']==ev['Unit']['ID'] and a['Binding']['RequestID']==orig['record_id'] and ev['Accounting']['Windows']==3
f=fields(raw);f['Request']=fields(f['Request'].encode())['Original'];keys='Schema RunID LeadID Selected Accounting Unit Request Handoff Checkpoint Interpreter Host Limits'.split();assert set(keys)==set(f);want=('{'+','.join(json.dumps(k)+':'+f[k] for k in keys)+'}').encode();assert want!=raw;(p/'oracle.json').write_bytes(want)
assert head['Sequence']==1 and head['Status']=='INPUT_ADMITTED' and head['RunID']==run and a['LeadID']==run+'-000000' and a['Binding']['Provenance']==head['RetainedInput']['Parent'] and orig['envelope']['admission_id']==ev['Unit']['ID'] and ev['Accounting']['Disposition']=='OBSERVED' and ev['Handoff'] and ev['Checkpoint']
assert 'Original' not in json.loads(want)['Request'] and json.loads(want)['Request']==orig
acq=head['Acquisition'];actual=b'';pages=0
while len(actual)<len(want):
 argv=t['Contract']['Operations']['read'].copy();argv[7:9]=[str(len(actual)),'1024'];v=call('reader',argv,'read');assert (v['RunID'],v['TaskID'],v['Offset'],v['Total'])==(run,t['TaskID'],len(actual),len(want));chunk=base64.b64decode(v['Data'],validate=True);assert 0<len(chunk)<=1024;actual+=chunk;pages+=1
after=json.loads((store/('inventory-run-'+run+'.json')).read_bytes())['Content']; assert after['Acquisition']==acq and after['Input']==head['Input'] and after['Sequence']==head['Sequence'] and after['Packets']==head['Packets']+pages
assert actual==want and pages>1 and t['InputSHA256']=='sha256:'+digest(actual) and not ws.exists();(p/'assembled.json').write_bytes(actual);print('PASS',run,pages,len(actual),digest(actual))
