"""Current capture response contracts; controlled values are not native execution."""
import ast
import base64
import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from workflow_partition import (check_partition, check_packet, full_pages, collect_packet,
    collect_structure, collect_capture_reading, packet_sections, preserve_fixture, preserve_owner_fixture, BODIES)


def encoded(value):
    return base64.b64encode(json.dumps(value).encode()).decode()


def fixture(split=False, context=False, nested=False, duplicate_seed=False, unresolved=False):
    source = b'package tiny\n' + b'\n'.join(BODIES) + b'\n'
    uri = 'file:///fixture/tiny.go'; digest = 'sha256:' + hashlib.sha256(source).hexdigest()
    git = dict(Path='tiny.go', Mode='100644', Blob='b' * 40, Digest=digest, ByteLength=len(source))
    repository = dict(Version='lsp-trace.capture-git.v1', Root='/fixture', GitDir='/fixture/.git',
                      CommonDir='/fixture/.git', Workspace='/fixture', RequestedWorkspace='/fixture',
                      Prefix='', ObjectFormat='sha1', Commit='c' * 40)
    capture = {'ID': 'a' * 64, 'Bytes': 100}
    symbols, subjects, members, attempts = [], [], [], []
    for i, (name, body) in enumerate(zip(('Caller', 'Callee'), BODIES), 1):
        outer = {'start': {'line': i, 'character': 0}, 'end': {'line': i, 'character': len(body)}}
        selection = {'start': {'line': i, 'character': 5}, 'end': {'line': i, 'character': 5 + len(name)}}
        token = 'observed-' + str(i); subject = 'q' + str(i); aid = 'prepare-' + str(i)
        loc = dict(Attempt=len(attempts), ID=aid, Method='textDocument/prepareCallHierarchy',
                   ResultPath=[{'Kind': 'result', 'Index': 0}])
        sym = dict(Occurrence=token, Subject=subject, Name=name, URI=uri, Range=outer,
                   SelectionRange=selection, Encoding='utf-16', Source=copy.deepcopy(git),
                   Repository=copy.deepcopy(repository), Path='tiny.go', Readable=True,
                   SourceResolution='verified-selected-source', Locator=loc)
        symbols.append(dict(Symbol=sym, Disposition='QUALIFIED', SelectedFile=True, SupportSource=False))
        extents = [dict(Range=outer, Occurrences=[token])]
        tokens = [token]
        if nested:
            smaller = copy.deepcopy(sym); smaller['Occurrence'] = 'a-small-' + str(i)
            smaller['Range'] = copy.deepcopy(selection)
            smaller['Locator']['ResultPath'][0]['Index'] = 1
            symbols.append(dict(Symbol=smaller, Disposition='QUALIFIED', SelectedFile=True, SupportSource=False))
            tokens.insert(0, smaller['Occurrence']); extents.append(dict(Range=smaller['Range'], Occurrences=[smaller['Occurrence']]))
        subjects.append(dict(ID=subject, Occurrences=tokens, Extents=extents,
                             DefaultOccurrence=token, ExtentDisposition='UNIQUE', SelectedFile=True))
        members.append(dict(ID=subject, NodeID=subject, Occurrence=token, URI=uri,
                            PositionEncoding='utf-16', Range=outer, SelectionRange=selection,
                            Source={'Digest': digest, 'ByteLength': len(source)}, Status='CONTENT_DEFERRED',
                            Gap='', Provenance=copy.deepcopy(sym)))
        attempts.append(dict(ID=aid, Method=loc['Method'], Attempted=True, Error='', Outcome='nonempty',
                             Result=encoded([{'name': name, 'uri': uri, 'range': outer, 'selectionRange': selection}] +
                                            ([{'name': name, 'uri': uri, 'range': selection, 'selectionRange': selection}] if nested else []))))
    caller, callee = [m['Provenance'] for m in members]
    # Two Callee sites and a self-call; duplicate observations have original ordinals.
    ranges = [dict(start=dict(line=1, character=n), end=dict(line=1, character=n+6)) for n in (55, 66, 37)]
    original = [dict(to={'uri': uri, 'selectionRange': callee['SelectionRange']}, fromRanges=ranges[:2]),
                dict(to={'uri': uri, 'selectionRange': caller['SelectionRange']}, fromRanges=ranges[2:])]
    call_attempt = len(attempts)
    attempts.append(dict(ID='outgoing', Method='callHierarchy/outgoingCalls', Attempted=True, Error='', Outcome='nonempty', Result=encoded(original)))
    attempts.append(dict(ID='empty', Method='callHierarchy/outgoingCalls', Attempted=True, Error='', Outcome='empty', Result=encoded([]), Params=encoded({'item':{'name':'Callee'}})))
    relationships, units = [], []
    for i, target in enumerate((callee, caller)):
        token = 'relationship-' + str(i)
        loc = dict(Attempt=call_attempt, ID='outgoing', Method='callHierarchy/outgoingCalls', ResultPath=[dict(Kind='result', Index=i)])
        components = [dict(Role='caller', Symbol=caller), dict(Role='callee', Symbol=target)]
        pair = dict(From=caller['Subject'], To=target['Subject'])
        units.append(dict(ID=token+'-entry', Relationship=token, Component='', Kind='call-entry', Ordinal=-1,
                          Mass=0, Disposition='CALL_ENTRY_ZERO', Locator=loc, **pair))
        for j, rng in enumerate(original[i]['fromRanges']):
            component = token + '-site-' + str(j)
            components.append(dict(Token=component, Role='call-site', Ordinal=j, Range=rng))
            units.append(dict(ID=component, Relationship=token, Component=component, Kind='call-site', Ordinal=j,
                              Mass=1, Disposition='INCLUDED', Locator=loc, **pair))
        relationships.append(dict(Occurrence=token, Locator=loc, Query={'Item': caller}, Components=components))
    root_names = ['Caller'] if context else ['Caller', 'Callee']
    if duplicate_seed: root_names.append('Caller')
    if unresolved: root_names.append(None)
    queries, roots, traversals = [], [], []
    for seed, name in enumerate(root_names):
        m = next((m for m in members if m['Provenance']['Name'] == name), None)
        query = dict(path='tiny.go', digest=digest, byteLength=len(source), encoding='utf-16',
                     position=m['SelectionRange']['start'] if m else dict(line=0, character=0),
                     prepare=True, outgoing=True, incoming=False, definition=False, references=False)
        operations = [m['Provenance']['Locator']['ID']] if m else []
        traversals.append(dict(Seed=seed, Depth=0, Operations=operations))
        roots.append(dict(Seed=seed, Query=query, Traversals=[seed], Operations=operations,
                          Candidates=[m['Occurrence']] if m else [], Subjects=[m['ID']] if m else [],
                          Subject=m['ID'] if m else '', ExtentOccurrence=m['Occurrence'] if m else '',
                          Disposition='ELIGIBLE' if m else 'UNRESOLVED'))
        queries.append(query)
    plan = dict(version='lsp-trace.capture-queries.v2', downDepth=1, upDepth=0, queries=queries)
    groups = [['q1'], ['q2']] if split else [['q1', 'q2']]
    communities, prepared, tasks, rows = [], [], [], []
    for i, group in enumerate(groups):
        seeds = [r['Seed'] for r in roots if r['Subject'] in group]
        cid = 'c' + str(i); targets = ['seed:' + str(s) for s in seeds]
        communities.append(dict(ID=cid, Members=group, Seeds=seeds, DescriptionEligible=bool(seeds),
                                Disposition='ROOTED_PROVISIONAL' if seeds else 'NO_ELIGIBLE_ROOT'))
        prepared.append(dict(ID=cid, Members=group, Targets=targets))
        if seeds:
            ref = 'e' + str(i)
            tasks.append(dict(Ref=ref, SelectorKind='community', Community=cid, Members=group,
                              Roots=sorted({roots[s]['Subject'] for s in seeds}), Targets=targets))
            rows.append(dict(Evidence=ref, Pending=True, Task=dict(ID='task'+str(i), Revision=1, Kind='describe', Evidence=ref)))
    availability = [dict(Method='callHierarchy/outgoingCalls', Attempts=[dict(Locator={'ID':'empty'}, Attempted=True, Outcome='empty', RawResult='empty-array')]),
                    dict(Method='callHierarchy/incomingCalls', Attempts=[])]
    detail = dict(Version='lsp-trace.structure-capture.v2', Request={'Mode':'communities','Occurrences':None}, Policy={'ID':'capture-exact-subject-directed-observation-units/v2'},
                  Capture=capture, Disposition='PROVISIONAL', Authority=0, Accepted=False, Completeness='UNKNOWN',
                  Absence='PROHIBITED', AnalyzedVersion='ANALYZED_VERSION_UNVERIFIED', Subjects=subjects,
                  Occurrences=symbols, Roots=roots, Traversals=traversals, Plan=plan, Relationships=relationships,
                  Units=units, Nodes=['q1','q2'], Communities=communities, RelationshipAvailability=availability,
                  Numerical=dict(Pairs=[dict(From='q1',To='q2',Numerator='2',Denominator='1'),dict(From='q1',To='q1',Numerator='1',Denominator='1')],
                                 # graphkernel.Arc: string From/To and float64 Weight.
                                 Graph=[dict(From='q1', To='q2', Weight=2.0), dict(From='q1', To='q1', Weight=1.0)],
                                 Partition={'Communities':[dict(Members=g) for g in groups]}))
    view = dict(Coverage=dict(EvidenceRecords=len(tasks), Pending=len(tasks), Reviewed=0,
                             Source=dict(EligibleSources=len(tasks), PlanMembers=len(queries))),
                Structure=dict(Capture=capture, CaptureRoots=roots, Communities=prepared, Proposal=detail),
                ReferenceEvidence=dict(Manifest={'Evidence':capture}, State=dict(Attempts=attempts, Traversals=traversals),
                    Invocation=dict(Plan=plan, Sources=[dict(File=dict(URI=uri, Path='tiny.go'), Git=git)], GitBefore={'Repository':repository})))
    refs = dict(Acquisition=capture, RevisionKind='CONTENT_SHA256', DocumentVersion='NOT_REPORTED',
                Members=members, Tasks=tasks, Sources=[dict(URI=uri, Object=members[0]['Source'])])
    return view, refs, rows, uri, source


class PartitionExpectations(unittest.TestCase):
    def test_historical_v2_recording_bytes_are_immutable(self):
        # Immutable historical recording remains provenance-only. It is not the
        # current CaptureResult acceptance fixture and is never adapted/rewritten.
        directory = Path(__file__).resolve().parents[2] / 'cmd/lsp-trace/testdata/live-v2-root'
        for record in json.loads((directory / 'provenance.json').read_bytes())['files']:
            raw = (directory / record['file']).read_bytes()
            self.assertEqual(len(raw), record['bytes'])
            self.assertEqual(hashlib.sha256(raw).hexdigest(), record['sha256'])
        with self.assertRaises(AssertionError):
            bad = fixture(); bad[0]['Structure']['Proposal']['Version'] = 'legacy'
            check_partition(*bad)

    def test_actual_membership_not_cardinality(self):
        for split in (False, True):
            for context in (False, True):
                for nested in (False, True):
                    with self.subTest(split=split, context=context, nested=nested):
                        check_partition(*fixture(split, context, nested), root_names=('Caller',) if context else ('Caller','Callee'))

    def test_duplicate_and_unresolved_seeds_are_accounted(self):
        check_partition(*fixture(duplicate_seed=True, unresolved=True), root_names=('Caller','Callee','Caller',None))

    def test_retired_structure_flag_current_usage_contract(self):
        # Execute only the refusal block, never import/run the live workflow.
        source = (Path(__file__).with_name('workflow_cli.py')).read_text()
        tree = ast.parse(source)
        owner = next(node for node in ast.walk(tree) if isinstance(node, ast.With))
        start = next(i for i, node in enumerate(owner.body)
                     if isinstance(node, ast.Assign) and isinstance(node.targets[0], ast.Name)
                     and node.targets[0].id == 'obsolete_destination')
        end = next(i for i in range(start, len(owner.body))
                   if isinstance(owner.body[i], ast.FunctionDef) and owner.body[i].name == 'read')
        block = compile(ast.Module(body=owner.body[start:end], type_ignores=[]), '<refusal-block>', 'exec')
        with tempfile.TemporaryDirectory() as temporary:
            base = Path(temporary); destination = base / 'inventory'; destination.mkdir()
            (destination / 'inventory.json').write_bytes(b'unchanged')
            calls = []
            def call(args, success):
                self.assertIs(success, False)  # Real call enforces nonzero exit.
                self.assertEqual(args, ['inventory', 'start', base / 'capture', base / 'obsolete-start', '--structure', 'unused'])
                calls.append(args)
                return 'usage: inventory start CAPTURE_DIRECTORY INVENTORY_DIRECTORY [--subject OCCURRENCE_TOKEN ...]'
            exec(block, dict(base=base, destination=destination, census_directory=base / 'capture', call=call))
            self.assertEqual(len(calls), 1)
            self.assertEqual((destination / 'inventory.json').read_bytes(), b'unchanged')
            self.assertFalse((base / 'obsolete-start').exists())

    def test_numerical_graph_positive(self):
        for split in (False, True):
            with self.subTest(split=split):
                args = fixture(split)
                # Arc order is not numerical identity; membership stays native.
                args[0]['Structure']['Proposal']['Numerical']['Graph'].reverse()
                check_partition(*args)

    def reject_graph(self, mutate):
        args = fixture(True, nested=True)
        check_partition(*args)
        numerical = args[0]['Structure']['Proposal']['Numerical']
        pairs = copy.deepcopy(numerical['Pairs'])
        mutate(numerical)
        self.assertEqual(numerical['Pairs'], pairs)
        with self.assertRaises(AssertionError):
            check_partition(*args)

    def test_numerical_graph_missing(self):
        self.reject_graph(lambda n: n.pop('Graph'))

    def test_numerical_graph_empty(self):
        self.reject_graph(lambda n: n.update(Graph=[]))

    def test_numerical_graph_reversed(self):
        self.reject_graph(lambda n: n['Graph'][0].update(From='q2', To='q1'))

    def test_numerical_graph_site_collapsed(self):
        self.reject_graph(lambda n: n['Graph'][0].update(Weight=1.0))

    def test_numerical_graph_duplicate(self):
        # Preserve cardinality, so duplicate detection is independently exercised.
        self.reject_graph(lambda n: n['Graph'].__setitem__(1, copy.deepcopy(n['Graph'][0])))

    def test_numerical_graph_extra_edge(self):
        self.reject_graph(lambda n: n['Graph'].append(dict(From='q2', To='q1', Weight=1.0)))

    def test_numerical_graph_malformed(self):
        for mutate in (lambda n: n.update(Graph=None),
                       lambda n: n['Graph'][0].pop('Weight'),
                       lambda n: n['Graph'][0].update(Weight='2'),
                       lambda n: n['Graph'][1].update(Weight=True)):
            with self.subTest(mutate=mutate):
                self.reject_graph(mutate)

    def test_negative_correspondence(self):
        cases = ('missing', 'duplicate', 'foreign', 'wrong-task', 'wrong-root', 'wrong-source', 'wrong-length',
                 'wrong-commit', 'wrong-extent', 'wrong-default', 'wrong-edge', 'weight', 'drop-site', 'duplicate-site',
                 'reverse-site', 'entry-mass', 'ordinal', 'original-result', 'original-site', 'missing-seed',
                 'extra-root', 'wrong-query', 'wrong-operation', 'wrong-candidate', 'coverage', 'duplicate-index',
                 'qualification', 'inferred-incoming', 'false-empty', 'fake-membership')
        for case in cases:
            with self.subTest(case=case):
                args = fixture(True, nested=True)
                # Required positive first; a malformed fixture cannot make a negative pass.
                check_partition(*args)
                view, refs, rows, uri, source = copy.deepcopy(args)
                d = view['Structure']['Proposal']; sites = [u for u in d['Units'] if u['Kind']=='call-site']
                if case == 'missing': refs['Tasks'][0]['Members'] = []
                elif case == 'duplicate': refs['Tasks'][0]['Members'] = ['q1','q1']
                elif case == 'foreign': refs['Tasks'][0]['Members'] = ['foreign']
                elif case == 'wrong-task': rows[0]['Task']['Evidence'] = 'foreign'
                elif case == 'wrong-root': refs['Tasks'][0]['Roots'] = ['q2']
                elif case == 'wrong-source': refs['Members'][0]['Source']['Digest'] = 'wrong'
                elif case == 'wrong-length': refs['Members'][0]['Source']['ByteLength'] += 1
                elif case == 'wrong-commit': refs['Members'][0]['Provenance']['Repository']['Commit'] = 'foreign'
                elif case == 'wrong-extent': refs['Members'][0]['Range']['end']['character'] -= 1
                elif case == 'wrong-default': d['Subjects'][0]['DefaultOccurrence'] = 'a-small-1'
                elif case == 'wrong-edge': d['Numerical']['Pairs'][0]['From'] = 'q2'
                elif case == 'weight': d['Numerical']['Pairs'][0]['Numerator'] = '1'
                elif case == 'drop-site': d['Units'].remove(sites[0])
                elif case == 'duplicate-site':
                    duplicate = copy.deepcopy(sites[0]); duplicate['ID'] += '-duplicate'; d['Units'].append(duplicate)
                elif case == 'reverse-site': sites[0]['From'], sites[0]['To'] = sites[0]['To'], sites[0]['From']
                elif case == 'entry-mass': d['Units'][0]['Mass'] = 1
                elif case == 'ordinal': sites[0]['Ordinal'] = 99
                elif case == 'original-result': d['Relationships'][0]['Locator']['ResultPath'][0]['Index'] = 1
                elif case == 'original-site':
                    attempt = view['ReferenceEvidence']['State']['Attempts'][2]
                    original = json.loads(base64.b64decode(attempt['Result'])); original[0]['fromRanges'].pop(); attempt['Result'] = encoded(original)
                elif case == 'missing-seed': d['Roots'].pop()
                elif case == 'extra-root': d['Roots'].append(copy.deepcopy(d['Roots'][0]))
                elif case == 'wrong-query': d['Roots'][0]['Query'] = dict(d['Roots'][0]['Query'], path='wrong.go')
                elif case == 'wrong-operation': d['Roots'][0]['Operations'] = ['empty']
                elif case == 'wrong-candidate': d['Roots'][0]['Candidates'] = ['observed-2']
                elif case == 'coverage': view['Coverage']['EvidenceRecords'] = 1
                elif case == 'duplicate-index': rows.append(copy.deepcopy(rows[0]))
                elif case == 'qualification': d['Accepted'] = True
                elif case == 'inferred-incoming': d['RelationshipAvailability'][1]['Attempts'] = [dict(Attempted=True)]
                elif case == 'false-empty': d['RelationshipAvailability'][0]['Attempts'][0]['RawResult'] = 'null'
                elif case == 'fake-membership': d['Numerical']['Partition']['Communities'][0]['Members'] = ['q2']
                with self.assertRaises(AssertionError):
                    check_partition(view, refs, rows, uri, source)

    def test_all_pages_and_truncation(self):
        calls = []
        def read(q):
            calls.append(q); n = len(calls)
            return {'Index':[{'Evidence':str(n)}], 'Page':{'Total':2,'Revision':'r','Next':'next' if n==1 else ''}}
        self.assertEqual(len(full_pages(read, 'Index')), 2)
        self.assertEqual(calls[1]['Index']['After'], 'next')
        with self.assertRaises(AssertionError):
            full_pages(lambda q: {'Page':{'Total':2,'Revision':'r','Next':''}}, 'Index')

    def test_selected_actor_claim_and_nonroot_context(self):
        for split in (False, True):
            view, refs, rows, _, _ = fixture(split, context=True)
            binding = refs['Tasks'][0]; members = {m['ID']:m for m in refs['Members']}
            roots = [members[id] for id in binding['Roots']]
            manifest = {'Selector':binding,'Roots':roots,'Members':[members[id] for id in binding['Members']]}
            d = view['Structure']['Proposal']
            context = dict(CaptureUnits=[u for u in d['Units'] if u['From'] in binding['Members'] or u['To'] in binding['Members']],
                           CaptureRoots=d['Roots'], RelationshipAvailability=d['RelationshipAvailability'], SymbolAvailability=[])
            sections = {('root','-'):json.dumps(roots).encode(), ('manifest','-'):json.dumps(manifest).encode(),
                        ('dependencies','-'):json.dumps(context).encode()}
            for id, body in zip(('q1','q2'), BODIES):
                if id in binding['Members']:
                    sections['member',id] = body; sections['member-info',id] = json.dumps(members[id]).encode()
            p = {'Task':rows[0]['Task'],'Roots':binding['Roots'],'Members':binding['Members']}
            bodies, behavior = check_packet(p, refs, sections)
            self.assertEqual(set(bodies),set(binding['Members']))
            self.assertEqual('Callee returns integer 7.' in behavior, not split)
            swapped = dict(sections); swapped['member','q1'] = next(b for b in BODIES if b.startswith(b'func Callee'))
            with self.assertRaises(AssertionError): check_packet(p, refs, swapped)
            corrupt = copy.deepcopy(sections); context['CaptureUnits'][0]['From'] = 'foreign'
            corrupt['dependencies','-'] = json.dumps(context).encode()
            with self.assertRaises(AssertionError): check_packet(p, refs, corrupt)

    def test_packet_request_selectors_survive_pagination(self):
        task = {'ID':'task','Kind':'describe','Revision':1,'Evidence':'e'}
        sections = [{'Section':'dependencies','MemberID':'-'},{'Section':'member-info','MemberID':'q2'}]
        for selectors in ({}, {'members':[]}, {'sections':[]}, {'members':['q2']}, {'members':['q2'],'sections':sections}):
            with self.subTest(selectors=selectors):
                calls = []; before = copy.deepcopy(selectors)
                def read(query):
                    calls.append(copy.deepcopy(query)); n = len(calls)
                    return {'Packet':{'Task':task,'Parts':[{'page':n}],'RequestID':'request'},'Page':{'Total':2,'Revision':'revision','Next':'cursor' if n==1 else ''}}
                packet = collect_packet(read, task, **selectors)
                expected = {key.title():value for key,value in selectors.items()}
                self.assertEqual(calls,[{'Packet':{'Task':task,'Page':{'Size':1,'After':''},**expected}},
                                        {'Packet':{'Task':task,'Page':{'Size':1,'After':'cursor'},**expected}}])
                self.assertEqual(packet['Parts'],[{'page':1},{'page':2}]); self.assertEqual(selectors,before)

    def test_packet_bytes_reject_missing_reordered_or_corrupt_parts(self):
        raw = b'one two'; digest = 'sha256:' + hashlib.sha256(raw).hexdigest()
        parts = [dict(Section='member',MemberID='q1',Offset=n,Total=len(raw),SHA256=digest,Content=base64.b64encode(raw[n:n+3]).decode()) for n in range(0,len(raw),3)]
        self.assertEqual(packet_sections(parts),{('member','q1'):raw})
        for bad in (parts[1:],list(reversed(parts)),parts+parts[-1:]):
            with self.assertRaises(AssertionError): packet_sections(bad)

    def test_capture_reading_opaque_resume_replay_and_negative_controls(self):
        raw = b'abcdef'; digest = 'sha256:' + hashlib.sha256(raw).hexdigest()
        pages = []
        for i in range(3):
            pages.append(dict(Capture={'Evidence':{'ID':'capture','Bytes':9}}, Selection={'Mode':'relationship','Relationship':'component'},
                              Revision='revision', Total=3, Position=i, Replay='opaque-replay-'+str(i), End=i==2,
                              Next='' if i==2 else 'opaque-next-'+str(i),
                              Parts=[dict(Offset=i*2, Text=raw[i*2:i*2+2].decode(), ByteLength=6, SHA256=digest)]))
        def reader(pages):
            def call(args):
                self.assertEqual(args[:3], ['census','reading',Path('/capture')])
                if '--after' not in args: return copy.deepcopy(pages[0])
                cursor = args[args.index('--after')+1]
                index = {'opaque-next-0':1,'opaque-next-1':2,'opaque-replay-0':0}[cursor]
                return copy.deepcopy(pages[index])
            return call
        first, body = collect_capture_reading(reader(pages),Path('/capture'),['--relationship-source','component'])
        self.assertEqual(body,raw); self.assertEqual(first,pages[0])
        for field, value in (('Position',0),('Revision','foreign'),('Total',4),('Selection',{'Mode':'evidence'})):
            with self.subTest(field=field):
                bad=copy.deepcopy(pages); bad[1][field]=value
                with self.assertRaises(AssertionError): collect_capture_reading(reader(bad),Path('/capture'),['--relationship-source','component'])
        bad=copy.deepcopy(pages); bad[1]['Parts'][0]['SHA256']='wrong'
        with self.assertRaises(AssertionError): collect_capture_reading(reader(bad),Path('/capture'),['--relationship-source','component'])

    def test_structure_stream_binding_and_detail_dispatch(self):
        native, refs, rows, uri, source = fixture()
        proposal = json.dumps(native['Structure']['Proposal'], separators=(',',':')).encode()
        # The injected native bridge receives exact bytes, never a Python decoder.
        detail = b'controlled exact typed envelope'
        evidence = json.dumps(native['ReferenceEvidence']).encode()
        object_id = {'ID':hashlib.sha256(detail).hexdigest(),'Bytes':len(detail)}
        streams = {'communities':native['Structure']['Communities'],'roots':native['Structure']['CaptureRoots']}
        for kind, raw in (('detail',detail),('evidence',evidence)):
            streams[kind]=[dict(Section=kind,MemberID='',Status='COMPLETE',Offset=i,Total=len(raw),
                               SHA256='sha256:'+hashlib.sha256(raw).hexdigest(), Content=base64.b64encode(raw[i:i+100]).decode()) for i in range(0,len(raw),100)]
        calls=[]
        def read(selection):
            q=selection['StructureRead']; kind=q['Kind']; cursor=q['Page']['After']
            offset=0 if not cursor else int(cursor.removeprefix('controlled-'))
            field={'communities':'Communities','roots':'CaptureRoots'}.get(kind,'Parts')
            return dict(Run='run',Status='ready',Coverage=native['Coverage'],
                        Structure=dict(Kind=kind,Capture=refs['Acquisition'],Detail=object_id,
                                       Partition='sha256:'+hashlib.sha256(proposal).hexdigest(), **{field:streams[kind][offset:offset+1]}),
                        Page=dict(Total=len(streams[kind]),Revision='bound-'+kind,
                                  Next='controlled-'+str(offset+1) if offset+1<len(streams[kind]) else ''))
        def restore(raw, operation='restore'):
            calls.append((raw,operation)); self.assertEqual((raw,operation),(detail,'detail')); return proposal
        result=collect_structure(read,restore)
        check_partition(result,refs,rows,uri,source)
        self.assertEqual(calls,[(detail,'detail')])
        for kind in ('roots','evidence','detail'):
            def broken(q):
                value=read(q)
                if q['StructureRead']['Kind']==kind: value['Structure']['Capture']={'ID':'foreign','Bytes':9}
                return value
            with self.assertRaises(AssertionError): collect_structure(broken,restore)
        bad_object=dict(object_id,Bytes=object_id['Bytes']+1)
        def wrong_length(q):
            value=read(q); value['Structure']['Detail']=bad_object; return value
        with self.assertRaises(AssertionError): collect_structure(wrong_length,restore)

    def test_preserved_diagnostics_outlive_fixture(self):
        with tempfile.TemporaryDirectory() as evidence:
            with tempfile.TemporaryDirectory() as temp:
                root=Path(temp); destination=root/'inventory'; destination.mkdir(); store=root/'store'; store.mkdir()
                (destination/'inventory.json').write_text('{"fixture":true}'); (store/'object').write_bytes(b'tiny')
                preserve_fixture(Path(evidence),'fixture',destination,store)
            self.assertEqual(json.loads((Path(evidence)/'fixture-snapshot.json').read_text()),{'fixture':True})
            records=json.loads((Path(evidence)/'fixture-store-metadata.json').read_text())
            self.assertEqual(records[0]['SHA256'],'sha256:'+hashlib.sha256(b'tiny').hexdigest())

    def test_current_owner_manifests_outlive_fixture(self):
        with tempfile.TemporaryDirectory() as evidence:
            evidence=Path(evidence)
            with tempfile.TemporaryDirectory() as temp:
                root=Path(temp); store=root/'store'; store.mkdir(); (store/'body-not-copied').write_bytes(b'only metadata is retained')
                expected={}
                for prefix in ('tiny','ambiguous'):
                    for owner in ('capture','inventory'):
                        destination=root/(prefix+'-'+owner); destination.mkdir(); manifest=owner+'.json'
                        raw=('{"owner":"'+prefix+'-'+owner+'","Status":"failed"}\n').encode(); (destination/manifest).write_bytes(raw)
                        args = ['census','capture',root/'source',destination,'--queries',root/'queries.json'] if owner=='capture' else ['inventory','start',root/'capture',destination]
                        preserve_owner_fixture(evidence,args,store); label=destination.name+'-'+owner
                        expected[label+'-snapshot.json']=raw
                        self.assertEqual((evidence/(label+'-snapshot.json')).read_bytes(),raw)
                        metadata=json.loads((evidence/(label+'-store-metadata.json')).read_text())
                        self.assertEqual(metadata[0]['Name'],'body-not-copied'); self.assertEqual(metadata[0]['Bytes'],len(b'only metadata is retained'))
                        (destination/manifest).write_bytes(b'changed later'); preserve_owner_fixture(evidence,['census','inspect',destination],store)
                        preserve_owner_fixture(evidence,['inventory','read',destination],store)
                self.assertFalse((evidence/'body-not-copied').exists())
            self.assertEqual(len(expected),4)
            for name,raw in expected.items(): self.assertEqual((evidence/name).read_bytes(),raw)

    def test_owner_creation_without_manifest_keeps_metadata(self):
        with tempfile.TemporaryDirectory() as temp:
            root=Path(temp); evidence=root/'evidence'; evidence.mkdir(); store=root/'store'; store.mkdir()
            preserve_owner_fixture(evidence,['census','capture',root/'source',root/'failed-capture','--queries',root/'q.json'],store)
            self.assertFalse((evidence/'failed-capture-capture-snapshot.json').exists())
            self.assertEqual(json.loads((evidence/'failed-capture-capture-store-metadata.json').read_text()),[])


if __name__ == '__main__':
    unittest.main()
