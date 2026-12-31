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
    collect_structure, collect_capture_reading, packet_sections, preserve_fixture, preserve_owner_fixture,
    provider_position, native_position, provider_range, native_range, BODIES)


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
        # Independently authored producer representations, never one shared schema.
        outer = {'Start': {'Line': i, 'Character': 0}, 'End': {'Line': i, 'Character': len(body)}}
        selection = {'Start': {'Line': i, 'Character': 5}, 'End': {'Line': i, 'Character': 5 + len(name)}}
        raw_outer = {'start': {'line': i, 'character': 0}, 'end': {'line': i, 'character': len(body)}}
        raw_selection = {'start': {'line': i, 'character': 5}, 'end': {'line': i, 'character': 5 + len(name)}}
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
                            PositionEncoding='utf-16', Range=raw_outer, SelectionRange=raw_selection,
                            Source={'Digest': digest, 'ByteLength': len(source)}, Status='CONTENT_DEFERRED',
                            Gap='', Provenance=copy.deepcopy(sym)))
        attempts.append(dict(ID=aid, Method=loc['Method'], Attempted=True, Error='', Outcome='nonempty',
                             Result=encoded([{'name': name, 'uri': uri, 'range': raw_outer, 'selectionRange': raw_selection}] +
                                            ([{'name': name, 'uri': uri, 'range': raw_selection, 'selectionRange': raw_selection}] if nested else []))))
    caller, callee = [m['Provenance'] for m in members]
    # Two Callee sites and a self-call; duplicate observations have original ordinals.
    ranges = [dict(start=dict(line=1, character=n), end=dict(line=1, character=n+6)) for n in (57, 68, 38)]
    original = [dict(to={'uri': uri, 'selectionRange': {'start': {'line': 2, 'character': 5}, 'end': {'line': 2, 'character': 11}}}, fromRanges=ranges[:2]),
                dict(to={'uri': uri, 'selectionRange': {'start': {'line': 1, 'character': 5}, 'end': {'line': 1, 'character': 11}}}, fromRanges=ranges[2:])]
    native_sites = [dict(Start=dict(Line=1, Character=n), End=dict(Line=1, Character=n+6)) for n in (57, 68, 38)]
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
        for j in range(len(original[i]['fromRanges'])):
            component = token + '-site-' + str(j)
            components.append(dict(Token=component, Role='call-site', Ordinal=j, Range=native_sites[j if i == 0 else 2]))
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
                     position=dict(line=1 if name == 'Caller' else 2, character=5) if m else dict(line=0, character=0),
                     prepare=True, outgoing=True, incoming=False, definition=False, references=False)
        operations = [m['Provenance']['Locator']['ID']] if m else ['unqueried-seed-' + str(seed)]
        if not m:
            attempts.append(dict(ID=operations[0], Method='textDocument/definition', Attempted=False,
                                 Error='', Outcome='unqueried', Result=''))
        seen = {op for tr in traversals for op in tr['Operations']}
        traversals.append(dict(Seed=seed, Direction='down', Depth=0, Reason='expanded',
                               Operations=operations, Reused=[op in seen for op in operations]))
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


def retained_shape_fixture():
    """Six extent/locator shapes from genuine-python-20261231T123019Z.

    Coordinates and result paths match all six proof.json records; identities and
    repository paths remain controlled values, not a claimed native execution.
    Document bodies are larger than prepare/outgoing name extents. Outgoing row
    zero is Caller and row one is Callee, exactly as in the retained gopls result.
    """
    args = fixture()
    view, refs, _, uri, _ = args
    d = view['Structure']['Proposal']; state = view['ReferenceEvidence']['State']
    documents = [o['Symbol'] for o in d['Occurrences']]
    raw_documents = [json.loads(base64.b64decode(a['Result']))[0] for a in state['Attempts'][:2]]
    raw_items = [dict(row, range=copy.deepcopy(row['selectionRange'])) for row in raw_documents]
    raw_calls = [dict(to=raw_items[0], fromRanges=[{'start': {'line': 1, 'character': 38}, 'end': {'line': 1, 'character': 44}}]),
                 dict(to=raw_items[1], fromRanges=[{'start': {'line': 1, 'character': 57}, 'end': {'line': 1, 'character': 63}},
                                                  {'start': {'line': 1, 'character': 68}, 'end': {'line': 1, 'character': 74}}])]
    attempts = [dict(ID='capture-'+str(i), Method='disabled', Attempted=False, Error='', Result='') for i in range(8)]
    for index, method, result in ((1, 'textDocument/documentSymbol', raw_documents),
                                  (3, 'textDocument/prepareCallHierarchy', [raw_items[0]]),
                                  (4, 'callHierarchy/outgoingCalls', raw_calls),
                                  (6, 'textDocument/prepareCallHierarchy', [raw_items[1]]),
                                  (7, 'callHierarchy/outgoingCalls', [])):
        attempts[index].update(Method=method, Attempted=True, Outcome='nonempty' if result else 'empty', Result=encoded(result))
    attempts[7]['Params'] = encoded({'item': raw_items[1]})
    state['Attempts'] = attempts
    for i, document in enumerate(documents):
        document['Locator'] = dict(Attempt=1, ID='capture-1', Method='textDocument/documentSymbol', ResultPath=[dict(Kind='result', Index=i)])
        prepare = copy.deepcopy(document)
        prepare['Occurrence'] = 'prepare-'+document['Name']
        prepare['Range'] = copy.deepcopy(document['SelectionRange'])
        index = 3 if i == 0 else 6
        prepare['Locator'] = dict(Attempt=index, ID='capture-'+str(index), Method='textDocument/prepareCallHierarchy', ResultPath=[dict(Kind='result', Index=0)])
        outgoing = copy.deepcopy(prepare)
        outgoing['Occurrence'] = 'outgoing-'+document['Name']
        outgoing['Locator'] = dict(Attempt=4, ID='capture-4', Method='callHierarchy/outgoingCalls', ResultPath=[dict(Kind='result', Index=i), dict(Kind='to', Index=-1)])
        for symbol in (prepare, outgoing):
            d['Occurrences'].append(dict(Symbol=symbol, Disposition='QUALIFIED', SelectedFile=True, SupportSource=False))
        subject = d['Subjects'][i]
        subject['Occurrences'] = [outgoing['Occurrence'], prepare['Occurrence'], document['Occurrence']]
        subject['Extents'].append(dict(Range=copy.deepcopy(prepare['Range']), Occurrences=[prepare['Occurrence'], outgoing['Occurrence']]))
        refs['Members'][i]['Provenance'] = copy.deepcopy(document)
        d['Roots'][i]['Candidates'] = [prepare['Occurrence']]
        d['Roots'][i]['Operations'] = ['capture-'+str(index)]
        state['Traversals'][i]['Operations'] = ['capture-'+str(index)]
    # Preserve actual retained subject/occurrence traversal order.
    d['Subjects'].reverse()
    caller_subject = d['Subjects'][1]
    caller_subject['Occurrences'] = ['outgoing-Caller', 'observed-1', 'prepare-Caller']
    for relationship in d['Relationships']:
        callee = next(c['Symbol'] for c in relationship['Components'] if c['Role'] == 'callee')
        i = 0 if callee['Name'] == 'Caller' else 1
        relationship['Locator'].update(Attempt=4, ID='capture-4', ResultPath=[dict(Kind='result', Index=i)])
        starts = (38,) if i == 0 else (57, 68)
        for site, start in zip((c for c in relationship['Components'] if c['Role'] == 'call-site'), starts):
            site['Range'] = {'Start': {'Line': 1, 'Character': start}, 'End': {'Line': 1, 'Character': start+6}}
    d['RelationshipAvailability'][0]['Attempts'][0]['Locator']['ID'] = 'capture-7'
    # Exact six traversal contributions from the retained primary capture. These
    # controlled records do not substitute for native codec/replay validation.
    traversals = [
        dict(Seed=0, Direction='down', Depth=0, Reason='expanded',
             Operations=['capture-2', 'capture-3', 'capture-4'], Reused=[False]*3),
        dict(Seed=0, Direction='down', Depth=1, Reason='depth-frontier', Operations=None, Reused=None),
        dict(Seed=0, Direction='down', Depth=1, Reason='depth-frontier', Operations=None, Reused=None),
        dict(Seed=0, Direction='up', Depth=0, Reason='depth-frontier', Operations=None, Reused=None),
        dict(Seed=1, Direction='down', Depth=0, Reason='expanded',
             Operations=['capture-5', 'capture-6', 'capture-7'], Reused=[False]*3),
        dict(Seed=1, Direction='up', Depth=0, Reason='depth-frontier', Operations=None, Reused=None),
    ]
    for index in (2, 5):
        attempts[index].update(Method='textDocument/definition', Outcome='unqueried', Reason='not-requested')
    state['Traversals'] = d['Traversals'] = traversals
    for root, indices in zip(d['Roots'], ([0, 3], [4, 5])):
        root['Traversals'] = indices
        root['Operations'] = list(traversals[indices[0]]['Operations'])
    return args


class PartitionExpectations(unittest.TestCase):
    def test_retained_traversal_frontiers_and_operation_distinctions(self):
        args = retained_shape_fixture(); before = copy.deepcopy(args)
        check_partition(*args)
        self.assertEqual(args, before)
        view = args[0]; d = view['Structure']['Proposal']; state = view['ReferenceEvidence']['State']
        self.assertEqual([r['Traversals'] for r in d['Roots']], [[0, 3], [4, 5]])
        self.assertEqual([r['Operations'] for r in d['Roots']],
                         [['capture-2', 'capture-3', 'capture-4'], ['capture-5', 'capture-6', 'capture-7']])
        self.assertEqual([i for i, tr in enumerate(state['Traversals']) if tr['Operations'] is None], [1, 2, 3, 5])
        for index in (2, 5):
            self.assertFalse(state['Attempts'][index]['Attempted'])
            self.assertEqual(state['Attempts'][index]['Outcome'], 'unqueried')
        empty = state['Attempts'][7]
        self.assertTrue(empty['Attempted'])
        self.assertEqual(empty['Outcome'], 'empty')
        self.assertEqual(json.loads(base64.b64decode(empty['Result'])), [])

    def test_all_traversal_operation_and_reuse_shapes(self):
        missing = object()
        cases = [('Operations', value) for value in (missing, {}, 'capture-2', True, 3, 1.5,
                                                     [None], [True], [3], [[]], [{}], [''], ['unknown'])]
        cases += [('Reused', value) for value in (missing, None, {}, 'false', False, 0, [],
                                                [False], [False]*4, [0]*3, ['false']*3)]
        for index in range(6):
            for field, value in cases:
                with self.subTest(index=index, field=field, value=value):
                    args = retained_shape_fixture(); check_partition(*args)
                    tr = args[0]['ReferenceEvidence']['State']['Traversals'][index]
                    # null Reused is the positive representation for frontiers.
                    if field == 'Reused' and value is None and index in (1, 2, 3, 5):
                        continue
                    if value is missing: tr.pop(field)
                    else: tr[field] = copy.deepcopy(value)
                    with self.assertRaises(AssertionError): check_partition(*args)

    def test_frontier_qualification_and_null_serialization(self):
        for index in (1, 2, 3, 5):
            for change in (dict(Reason='expanded'), dict(Reason='interrupted'), dict(Direction='sideways'),
                           dict(Direction=None), dict(Depth=-1), dict(Depth=True), dict(Depth='0'),
                           dict(Depth=99), dict(Operations=[]), dict(Operations=[], Reused=[]),
                           dict(Operations=['capture-2'], Reused=[False])):
                with self.subTest(index=index, change=change):
                    args = retained_shape_fixture(); check_partition(*args)
                    tr = args[0]['ReferenceEvidence']['State']['Traversals'][index]
                    tr.update(change)
                    with self.assertRaises(AssertionError): check_partition(*args)
            args = retained_shape_fixture(); check_partition(*args)
            tr = args[0]['ReferenceEvidence']['State']['Traversals'][index]
            tr['Direction'] = 'up' if tr['Direction'] == 'down' else 'down'
            with self.assertRaises(AssertionError): check_partition(*args)
        # Null and [] have equal local cardinality, but are not interchangeable
        # retained serialization: the oracle rejects an allocated frontier list.
        args = retained_shape_fixture(); check_partition(*args)
        args[0]['ReferenceEvidence']['State']['Traversals'][0].update(Operations=None, Reused=None)
        with self.assertRaises(AssertionError): check_partition(*args)
        for index in (0, 4):
            args = retained_shape_fixture(); check_partition(*args)
            args[0]['ReferenceEvidence']['State']['Traversals'][index].update(Operations=[], Reused=[])
            with self.assertRaisesRegex(AssertionError, 'expanded traversal without operations'):
                check_partition(*args)

    def test_root_union_keeps_every_depth_zero_use_and_unqueried_id(self):
        for seed in (0, 1):
            for case in ('drop-unqueried', 'replace', 'frontier-index', 'duplicate-operation', 'unsorted'):
                with self.subTest(seed=seed, case=case):
                    args = retained_shape_fixture(); check_partition(*args)
                    root = args[0]['Structure']['Proposal']['Roots'][seed]
                    if case == 'drop-unqueried': root['Operations'].pop(0)
                    elif case == 'replace': root['Operations'][0] = 'capture-1'
                    elif case == 'frontier-index': root['Traversals'].pop()
                    elif case == 'duplicate-operation': root['Operations'].append(root['Operations'][0])
                    else: root['Operations'].reverse()
                    with self.assertRaises(AssertionError): check_partition(*args)

    def test_duplicate_seed_reuse_and_unique_union(self):
        args = fixture(duplicate_seed=True)
        check_partition(*args, root_names=('Caller', 'Callee', 'Caller'))
        view = args[0]; d = view['Structure']['Proposal']; tr = d['Traversals'][2]
        self.assertEqual(tr['Reused'], [True])
        # A second depth-zero use contributes the same ID, not a second root ID.
        d['Traversals'].append(copy.deepcopy(tr)); d['Roots'][2]['Traversals'].append(3)
        before = copy.deepcopy(args)
        check_partition(*args, root_names=('Caller', 'Callee', 'Caller'))
        self.assertEqual(args, before)
        for index, flag in ((0, True), (2, False), (3, False)):
            bad = copy.deepcopy(args)
            bad[0]['Structure']['Proposal']['Traversals'][index]['Reused'] = [flag]
            with self.assertRaisesRegex(AssertionError, 'reuse correspondence'):
                check_partition(*bad, root_names=('Caller', 'Callee', 'Caller'))

    def test_successful_empty_and_prepare_checks_remain_separate(self):
        for case in ('empty-raw', 'empty-unqueried', 'prepare-unqueried'):
            with self.subTest(case=case):
                args = retained_shape_fixture(); check_partition(*args)
                state = args[0]['ReferenceEvidence']['State']
                if case == 'empty-raw': state['Attempts'][7]['Result'] = encoded(None)
                elif case == 'empty-unqueried': state['Attempts'][7]['Attempted'] = False
                else: state['Attempts'][3]['Attempted'] = False
                with self.assertRaises(AssertionError): check_partition(*args)

    def test_retained_six_occurrence_coordinates_and_custody(self):
        args = retained_shape_fixture()
        before = copy.deepcopy(args)
        check_partition(*args)
        self.assertEqual(args, before, 'oracle must not mutate original bytes or records')
        d = args[0]['Structure']['Proposal']
        symbols = {o['Symbol']['Occurrence']: o['Symbol'] for o in d['Occurrences']}
        # Exact twelve coordinate pairs from diagnosis proof.json, in retained order.
        expected = [(2, 5, 2, 11), (2, 5, 2, 11), (2, 0, 2, 30),
                    (1, 5, 1, 11), (1, 0, 1, 78), (1, 5, 1, 11)]
        observed = [symbols[token] for subject in d['Subjects'] for token in subject['Occurrences']]
        self.assertEqual(len(observed), 6)
        for symbol, coordinates in zip(observed, expected):
            loc = symbol['Locator']
            raw = json.loads(base64.b64decode(args[0]['ReferenceEvidence']['State']['Attempts'][loc['Attempt']]['Result']))
            for step in loc['ResultPath']:
                if step['Kind'] != 'result': raw = raw[step['Kind']]
                if step['Index'] >= 0: raw = raw[step['Index']]
            for lower, upper, want in (('range', 'Range', coordinates),
                                       ('selectionRange', 'SelectionRange', (coordinates[0], 5, coordinates[0], 11))):
                self.assertNotEqual(raw[lower], symbol[upper])
                self.assertEqual(provider_range(raw[lower]), native_range(symbol[upper]))
                self.assertEqual(tuple(n for point in native_range(symbol[upper]) for n in point), want)

    def test_every_original_extent_coordinate_is_exact(self):
        for representation in ('provider', 'native'):
            for field in ('Range', 'SelectionRange'):
                for endpoint in ('Start', 'End'):
                    for coordinate in ('Line', 'Character'):
                        with self.subTest(representation=representation, field=field, endpoint=endpoint, coordinate=coordinate):
                            args = retained_shape_fixture(); check_partition(*args)
                            symbol = args[0]['Structure']['Proposal']['Occurrences'][0]['Symbol']
                            if representation == 'native':
                                symbol[field][endpoint][coordinate] += 1
                            else:
                                attempt = args[0]['ReferenceEvidence']['State']['Attempts'][1]
                                raw = json.loads(base64.b64decode(attempt['Result']))
                                raw[0][field[0].lower()+field[1:]][endpoint.lower()][coordinate.lower()] += 1
                                attempt['Result'] = encoded(raw)
                            with self.assertRaisesRegex(AssertionError, 'rewritten original symbol extent'):
                                check_partition(*args)

    def test_wrong_locator_and_maximal_default_rejected(self):
        for case in ('result-index', 'wrapper', 'missing-wrapper', 'out-of-bounds', 'attempt', 'default'):
            with self.subTest(case=case):
                args = retained_shape_fixture(); check_partition(*args)
                d = args[0]['Structure']['Proposal']
                outgoing = next(o['Symbol'] for o in d['Occurrences'] if o['Symbol']['Occurrence'] == 'outgoing-Callee')
                if case == 'result-index': outgoing['Locator']['ResultPath'][0]['Index'] = 0
                elif case == 'wrapper': outgoing['Locator']['ResultPath'][1]['Kind'] = 'from'
                elif case == 'missing-wrapper': outgoing['Locator']['ResultPath'].pop()
                elif case == 'out-of-bounds': outgoing['Locator']['ResultPath'][0]['Index'] = 99
                elif case == 'attempt': outgoing['Locator']['Attempt'] = 3
                else: d['Subjects'][0]['DefaultOccurrence'] = 'prepare-Callee'
                with self.assertRaises(AssertionError): check_partition(*args)

    def test_strict_coordinate_schemas(self):
        for reader, good, wrong in (
                (provider_position, {'line': 2, 'character': 5}, {'Line': 2, 'Character': 5}),
                (native_position, {'Line': 2, 'Character': 5}, {'line': 2, 'character': 5}),
                (provider_range, {'start': {'line': 2, 'character': 5}, 'end': {'line': 2, 'character': 11}},
                 {'Start': {'Line': 2, 'Character': 5}, 'End': {'Line': 2, 'Character': 11}}),
                (native_range, {'Start': {'Line': 2, 'Character': 5}, 'End': {'Line': 2, 'Character': 11}},
                 {'start': {'line': 2, 'character': 5}, 'end': {'line': 2, 'character': 11}})):
            malformed = [None, [], {}, wrong, dict(good, unexpected=0)]
            for key in good:
                missing = copy.deepcopy(good); missing.pop(key); malformed.append(missing)
                for value in (None, True, -1, 2.0, '2', []):
                    bad = copy.deepcopy(good)
                    if isinstance(bad[key], dict):
                        for coordinate in bad[key]:
                            changed = copy.deepcopy(bad); changed[key][coordinate] = value; malformed.append(changed)
                        bad[key] = value
                    else: bad[key] = value
                    malformed.append(bad)
            for bad in malformed:
                with self.subTest(reader=reader.__name__, bad=bad):
                    reader(good)
                    with self.assertRaises(AssertionError): reader(bad)

    def test_malformed_symbol_extents_fail_as_assertions(self):
        for field in ('Range', 'SelectionRange'):
            for malformed in (None, {}, {'start': {'line': 1, 'character': 0}, 'end': {'line': 1, 'character': 78}},
                              {'Start': {'line': 1, 'character': 0}, 'End': {'Line': 1, 'Character': 78}}):
                args = retained_shape_fixture(); check_partition(*args)
                args[0]['Structure']['Proposal']['Occurrences'][0]['Symbol'][field] = malformed
                with self.assertRaises(AssertionError): check_partition(*args)
            args = retained_shape_fixture(); check_partition(*args)
            args[0]['Structure']['Proposal']['Occurrences'][0]['Symbol'].pop(field)
            with self.assertRaises(AssertionError): check_partition(*args)

    def test_downstream_coordinate_boundaries_remain_exact(self):
        for case in ('member-range', 'member-selection', 'member-native-schema', 'query-position',
                     'query-native-schema', 'callee-selection', 'native-site', 'provider-site',
                     'site-lowercase-schema', 'missing-site-range'):
            with self.subTest(case=case):
                args = retained_shape_fixture(); check_partition(*args)
                view, refs = args[:2]; d = view['Structure']['Proposal']
                relationship = d['Relationships'][0]
                if case == 'member-range': refs['Members'][0]['Range']['end']['line'] += 1
                elif case == 'member-selection': refs['Members'][0]['SelectionRange']['start']['character'] += 1
                elif case == 'member-native-schema': refs['Members'][0]['Range'] = copy.deepcopy(refs['Members'][0]['Provenance']['Range'])
                elif case == 'query-position': d['Roots'][0]['Query']['position']['character'] += 1
                elif case == 'query-native-schema': d['Roots'][0]['Query']['position'] = {'Line': 1, 'Character': 5}
                elif case == 'callee-selection':
                    component = next(c for c in relationship['Components'] if c['Role'] == 'callee')
                    component['Symbol'] = copy.deepcopy(component['Symbol'])
                    component['Symbol']['SelectionRange']['End']['Character'] += 1
                elif case == 'provider-site':
                    attempt = view['ReferenceEvidence']['State']['Attempts'][4]
                    raw = json.loads(base64.b64decode(attempt['Result']))
                    raw[1]['fromRanges'][0]['start']['character'] += 1
                    attempt['Result'] = encoded(raw)
                else:
                    site = next(c for c in relationship['Components'] if c['Role'] == 'call-site')
                    if case == 'native-site': site['Range']['End']['Line'] += 1
                    elif case == 'missing-site-range': site.pop('Range')
                    else: site['Range'] = {'start': {'line': 1, 'character': 57}, 'end': {'line': 1, 'character': 63}}
                with self.assertRaises(AssertionError): check_partition(*args)

    def test_equal_maximal_extents_use_lexicographic_occurrence(self):
        args = fixture(nested=True); check_partition(*args)
        view, refs = args[:2]; d = view['Structure']['Proposal']
        original = d['Occurrences'][0]['Symbol']; duplicate = copy.deepcopy(original)
        duplicate['Occurrence'] = 'a-maximal'
        state = view['ReferenceEvidence']['State']
        attempt = copy.deepcopy(state['Attempts'][0]); attempt['ID'] = 'another-prepare'
        duplicate['Locator'].update(Attempt=len(state['Attempts']), ID=attempt['ID'])
        state['Attempts'].append(attempt)
        d['Occurrences'].append(dict(Symbol=duplicate, Disposition='QUALIFIED', SelectedFile=True, SupportSource=False))
        subject = d['Subjects'][0]
        subject['Occurrences'].append(duplicate['Occurrence'])
        subject['Extents'][0]['Occurrences'].append(duplicate['Occurrence'])
        subject['DefaultOccurrence'] = duplicate['Occurrence']
        refs['Members'][0].update(Occurrence=duplicate['Occurrence'], Provenance=copy.deepcopy(duplicate))
        d['Roots'][0]['ExtentOccurrence'] = duplicate['Occurrence']
        check_partition(*args)
        subject['DefaultOccurrence'] = original['Occurrence']
        with self.assertRaises(AssertionError): check_partition(*args)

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

    def run_export_validation_block(self, export):
        # Execute the actual uniquely anchored owner block, without importing the
        # live workflow or copying its validation predicates into this regression.
        source = Path(__file__).with_name('workflow_cli.py').read_text()
        tree = ast.parse(source)
        owners = [node for node in ast.walk(tree) if isinstance(node, ast.With)
                  and any(isinstance(child, ast.Assign)
                          and any(isinstance(target, ast.Name) and target.id == 'fixture_tasks'
                                  for target in child.targets) for child in node.body)]
        self.assertEqual(len(owners), 1)
        body = owners[0].body
        starts = [i for i, node in enumerate(body) if isinstance(node, ast.Assign)
                  and any(isinstance(target, ast.Name) and target.id == 'export' for target in node.targets)]
        ends = [i for i, node in enumerate(body) if isinstance(node, ast.Assign)
                and any(isinstance(target, ast.Name) and target.id == 'selected' for target in node.targets)]
        self.assertEqual(len(starts), 1)
        self.assertEqual(len(ends), 1)
        self.assertLess(starts[0], ends[0])
        block = compile(ast.Module(body=body[starts[0]:ends[0]], type_ignores=[]), '<export-validation-block>', 'exec')
        calls, log = [], []
        destination = Path('/controlled-inventory')
        def call(args):
            self.assertEqual(args, ['inventory', 'read', destination, '{"Export":{}}'])
            calls.append(args)
            return copy.deepcopy(export)
        exec(block, dict(call=call, destination=destination, log=log))
        self.assertEqual(len(calls), 1)
        self.assertEqual(log, ['PASS external CLI offline exact capture replay; source content validated only on selection; working files/provider config removed, pinned Git and capture manifests retained'])

    def test_current_export_validation_block(self):
        # Minimal projection of native receipt 028 from genuine-candidate-fc6107;
        # the retained full receipt is replayed separately, not vendored here.
        export = dict(ReferenceValidation='EXACT_CAPTURE_REPLAY_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY',
                      References=dict(ContentValidation='DEFERRED_NOT_READ'))
        self.run_export_validation_block(export)
        for case in ('legacy-label', 'missing-selected-qualification', 'wrong-content-validation'):
            with self.subTest(case=case):
                bad = copy.deepcopy(export)
                if case == 'legacy-label':
                    bad['ReferenceValidation'] = 'GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED'
                elif case == 'missing-selected-qualification':
                    bad['ReferenceValidation'] = 'EXACT_CAPTURE_REPLAY_VALIDATED'
                else:
                    bad['References']['ContentValidation'] = 'VALIDATED'
                with self.assertRaises(AssertionError):
                    self.run_export_validation_block(bad)

    def run_component_coordinate_block(self, component, fixture_source, body):
        # Select the actual coordinate checks between unique neighboring owner
        # assertions; do not import the live workflow or duplicate its oracle.
        tree = ast.parse(Path(__file__).with_name('workflow_cli.py').read_text())
        owners = [node for node in ast.walk(tree) if isinstance(node, ast.For)
                  and isinstance(node.target, ast.Name) and node.target.id == 'component'
                  and isinstance(node.iter, ast.Subscript)
                  and isinstance(node.iter.slice, ast.Constant) and node.iter.slice.value == 'Components']
        self.assertEqual(len(owners), 1)
        statements = owners[0].body
        def anchors(expression):
            return [i for i, node in enumerate(statements) if isinstance(node, ast.Assert)
                    and ast.unparse(node.test) == expression]
        starts = anchors("first_page['Capture']['Evidence'] == captured['Evidence']")
        ends = anchors("first_page['Source']['Source'] == component['Source']")
        self.assertEqual(len(starts), 1)
        self.assertEqual(len(ends), 1)
        self.assertLess(starts[0] + 1, ends[0])
        block = compile(ast.Module(body=statements[starts[0]+1:ends[0]], type_ignores=[]),
                        '<component-coordinate-block>', 'exec')
        exec(block, dict(component=component, fixture_source=fixture_source, body=body, native_range=native_range))

    def test_current_component_coordinate_block(self):
        # Seven readable component ranges from retained genuine-candidate-fc6107
        # detail, in original relationship/component order. Controlled projection
        # only; the full retained native components are replayed separately.
        source = (b'package tiny\n'
                  b'func Caller() int { if false { return Caller() }; return Callee() + Callee() }\n'
                  b'func Callee() int { return 7 }\n')
        shapes = [('caller', 1, 5, 11, b'Caller'), ('callee', 1, 5, 11, b'Caller'),
                  ('call-site', 1, 38, 44, b'Caller'), ('caller', 1, 5, 11, b'Caller'),
                  ('callee', 2, 5, 11, b'Callee'), ('call-site', 1, 57, 63, b'Callee'),
                  ('call-site', 1, 68, 74, b'Callee')]
        for role, line, start, end, body in shapes:
            with self.subTest(role=role, line=line, start=start):
                component = dict(Role=role, Range=dict(Start=dict(Line=line, Character=start),
                                                       End=dict(Line=line, Character=end)))
                self.run_component_coordinate_block(component, source, body)
                malformed = [None, {},
                             dict(start=dict(line=line, character=start), end=dict(line=line, character=end))]
                for endpoint in ('Start', 'End'):
                    for coordinate in ('Line', 'Character'):
                        for value in (None, True, -1, 1.5, '1'):
                            changed = copy.deepcopy(component['Range'])
                            changed[endpoint][coordinate] = value
                            malformed.append(changed)
                for value in malformed:
                    with self.subTest(malformed=value):
                        with self.assertRaises(AssertionError):
                            self.run_component_coordinate_block(dict(component, Range=value), source, body)
                different_line = copy.deepcopy(component)
                different_line['Range']['End']['Line'] += 1
                with self.assertRaises(AssertionError):
                    self.run_component_coordinate_block(different_line, source, body)
                with self.assertRaises(AssertionError):
                    self.run_component_coordinate_block(component, source, body + b'!')


if __name__ == '__main__':
    unittest.main()
