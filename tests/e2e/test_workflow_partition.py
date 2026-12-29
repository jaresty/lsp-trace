"""Response-shape contracts only; no provider or CLI subprocesses."""
import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from workflow_partition import check_partition, check_packet, full_pages, preserve_fixture, preserve_owner_fixture, BODIES


def fixture(split=False, context=False):
    source = b'package tiny\n' + b'\n'.join(BODIES) + b'\n'
    uri = 'file:///fixture/tiny.go'; digest = 'sha256:' + hashlib.sha256(source).hexdigest()
    nodes, members = [], []
    for i, name in enumerate(('Caller', 'Callee'), 1):
        id = 'q' + str(i)
        nodes.append({'ID': id, 'Node': {'id': 'n'+str(i), 'name': name, 'uri': uri},
                      'Source': {'uri': uri, 'language_id': 'go', 'content_sha256': digest}})
        members.append({'ID': id, 'NodeID': 'n'+str(i), 'URI': uri, 'LanguageID': 'go',
                        'PositionEncoding': 'utf-16', 'Status': 'CONTENT_DEFERRED', 'Gap': '',
                        'Range': {'start': {'line': i, 'character': 0}, 'end': {'line': i, 'character': 10}},
                        'Source': {'Digest': digest, 'ByteLength': len(source)}})
    roots = [{'Target': 't'+str(i), 'Root': 'n'+str(i), 'Endpoint': 'q'+str(i), 'Disposition': 'BOUND'}
             for i in ((1,) if context else (1, 2))]
    groups = [['q1'], ['q2']] if split else [['q1', 'q2']]
    communities, tasks, rows = [], [], []
    for i, group in enumerate(groups):
        selected = [r for r in roots if r['Endpoint'] in group]
        targets = sorted(r['Target'] for r in selected)
        c = {'ID': 'c'+str(i), 'Members': group, 'Targets': targets, 'Disposition': 'NO_SELECTED_TARGET'}
        if selected:
            c['Evidence'] = 'e'+str(i); c['Disposition'] = 'DESCRIBE_TASK'
            tasks.append({'Ref': c['Evidence'], 'Community': c['ID'], 'Members': group,
                          'Roots': sorted(r['Endpoint'] for r in selected), 'Targets': targets})
            rows.append({'Evidence': c['Evidence'], 'Pending': True, 'Task': {
                'ID': 'task'+str(i), 'Revision': 1, 'Kind': 'describe', 'Evidence': c['Evidence']}})
        communities.append(c)
    dispositions = [{'From': 'q1', 'To': to, 'Disposition': 'INCLUDED_UNIT', 'Kind': 'CALLS',
                     'Key': {'Method': 'callHierarchy/outgoingCalls', 'SiteOrdinal': i},
                     'WeightNumerator': 1, 'WeightDenominator': 1} for i, to in enumerate(('q2', 'q2', 'q1'))]
    view = {'Coverage': {'EvidenceRecords': len(tasks), 'Pending': len(tasks), 'Reviewed': 0,
                         'Source': {'PlanMembers': len(roots), 'EligibleSources': len(tasks)}},
            'Structure': {'Roots': roots, 'Communities': communities, 'Proposal': {
                'Status': 'PROVISIONAL', 'Accepted': False, 'Authority': 0, 'Completeness': 'UNKNOWN',
                'Absence': 'PROHIBITED', 'SourceCeiling': 'ANALYZED_VERSION_UNVERIFIED',
                'Input': {'Nodes': nodes, 'Dispositions': dispositions, 'Roots': None},
                'Math': {'Graph': [{'From': 'q1', 'To': 'q2', 'Weight': 2}, {'From': 'q1', 'To': 'q1', 'Weight': 1}],
                         'Partition': {'Communities': [{'Members': g} for g in groups]}}}}}
    refs = {'Members': members, 'Tasks': tasks, 'RevisionKind': 'CONTENT_SHA256', 'DocumentVersion': 'NOT_REPORTED',
            'Context': {'position_encoding': 'utf-16'}, 'Sources': [{'URI': uri, 'Object': members[0]['Source']}]}
    discoveries, targets = [], []
    for root in roots:
        i = next(i for i, n in enumerate(nodes) if n['ID'] == root['Endpoint'])
        n, m = nodes[i], members[i]
        request_id = 'execution-' + str(i)
        n['Witnesses'] = [{'Role': 'RETURNED', 'ExecutionID': request_id}]
        target = {'id': root['Target'], 'locator': {'uri': uri, 'language_id': 'go', **m['Range']['start']}}
        targets.append({'requested': target, 'resolution': {'status': 'RESOLVED', 'identity': n['Node'], 'request_ids': [request_id]}})
        discoveries.append({'URI': uri, 'LanguageID': 'go', 'Name': n['Node']['name'], 'Range': m['Range'], 'SelectionRange': m['Range']})
    view['ReferenceEvidence'] = {'Discovery': {'Targets': discoveries}, 'Execution': {
        'Request': {'root': targets[0]['requested'], 'required_targets': [r['requested'] for r in targets[1:]]}, 'Targets': targets}}
    return view, refs, rows, uri, source


class PartitionExpectations(unittest.TestCase):
    def test_recorded_v2_native_contract(self):
        directory = Path(__file__).resolve().parents[2] / 'cmd/lsp-trace/testdata/live-v2-root'
        def load(name): return json.loads((directory / name).read_bytes())
        for record in load('provenance.json')['files']:
            raw = (directory / record['file']).read_bytes()
            self.assertEqual(len(raw), record['bytes'])
            self.assertEqual(hashlib.sha256(raw).hexdigest(), record['sha256'])
        view = load('read-001.json'); refs = load('read-002.json')['References']
        self.assertIsNone(view['Structure']['Proposal']['Input']['Roots'])
        rows = full_pages(lambda q: load('read-004.json' if q['Index']['After'] else 'read-003.json'), 'Index')
        full_pages(lambda q: load('read-005.json'), 'Coverage')
        uri = view['ReferenceEvidence']['Discovery']['Targets'][0]['URI']
        source = (directory / 'tiny.txt').read_bytes()
        check_partition(view, refs, rows, uri, source, edges={('Caller', 'Callee'): 1})
        for case in ('missing-prepared', 'wrong-prepared', 'missing-discovery', 'wrong-resolution', 'missing-witness'):
            with self.subTest(case=case):
                bad = copy.deepcopy(view)
                if case == 'missing-prepared': bad['Structure']['Roots'].pop()
                elif case == 'wrong-prepared': bad['Structure']['Roots'][0]['Endpoint'] = bad['Structure']['Roots'][1]['Endpoint']
                elif case == 'missing-discovery': bad['ReferenceEvidence']['Discovery']['Targets'].pop()
                elif case == 'wrong-resolution': bad['ReferenceEvidence']['Execution']['Targets'][0]['resolution']['identity']['id'] = 'wrong'
                else: bad['Structure']['Proposal']['Input']['Nodes'][0]['Witnesses'] = []
                with self.assertRaises((AssertionError, KeyError)):
                    check_partition(bad, refs, rows, uri, source, edges={('Caller', 'Callee'): 1})

    def test_actual_membership_not_cardinality(self):
        for split in (False, True):
            for context in (False, True):
                with self.subTest(split=split, context=context):
                    args = fixture(split, context)
                    check_partition(*args, root_names=('Caller',) if context else ('Caller', 'Callee'))

    def test_negative_correspondence(self):
        for case in ('missing', 'duplicate', 'foreign', 'wrong-task', 'wrong-root', 'wrong-source',
                     'wrong-edge', 'weight', 'occurrence', 'coverage', 'duplicate-index', 'qualification'):
            with self.subTest(case=case):
                view, refs, rows, uri, source = fixture(True)
                if case == 'missing': refs['Tasks'][0]['Members'] = []
                elif case == 'duplicate': refs['Tasks'][0]['Members'] = ['q1', 'q1']
                elif case == 'foreign': refs['Tasks'][0]['Members'] = ['foreign']
                elif case == 'wrong-task': rows[0]['Task']['Evidence'] = 'foreign'
                elif case == 'wrong-root': refs['Tasks'][0]['Roots'] = ['q2']
                elif case == 'wrong-source': refs['Members'][0]['NodeID'] = 'n2'
                elif case == 'wrong-edge': view['Structure']['Proposal']['Math']['Graph'][0]['From'] = 'q2'
                elif case == 'weight': view['Structure']['Proposal']['Math']['Graph'][0]['Weight'] = 1
                elif case == 'occurrence': view['Structure']['Proposal']['Input']['Dispositions'].pop()
                elif case == 'coverage': view['Coverage']['EvidenceRecords'] = 1
                elif case == 'duplicate-index': rows.append(copy.deepcopy(rows[0]))
                elif case == 'qualification': view['Structure']['Proposal']['Accepted'] = True
                with self.assertRaises((AssertionError, KeyError)):
                    check_partition(view, refs, rows, uri, source)

    def test_all_pages_and_truncation(self):
        calls = []
        def read(q):
            calls.append(q); n = len(calls)
            return {'Index': [{'Evidence': str(n)}], 'Page': {'Total': 2, 'Revision': 'r', 'Next': 'next' if n == 1 else ''}}
        self.assertEqual(len(full_pages(read, 'Index')), 2)
        self.assertEqual(calls[1]['Index']['After'], 'next')
        with self.assertRaises(AssertionError):
            full_pages(lambda q: {'Page': {'Total': 2, 'Revision': 'r', 'Next': ''}}, 'Index')

    def test_selected_actor_claim_and_nonroot_context(self):
        for split in (False, True):
            view, refs, rows, _, _ = fixture(split, context=True)
            binding = refs['Tasks'][0]; members = {m['ID']: m for m in refs['Members']}
            roots = [members[id] for id in binding['Roots']]
            manifest = {'Selector': binding, 'Roots': roots, 'Members': [members[id] for id in binding['Members']]}
            sections = {('root', '-'): json.dumps(roots).encode(), ('manifest', '-'): json.dumps(manifest).encode(),
                        ('dependencies', '-'): json.dumps({'Endpoints': view['Structure']['Proposal']['Input']['Nodes']}).encode()}
            for id, body in zip(('q1', 'q2'), BODIES):
                if id in binding['Members']:
                    sections['member', id] = body
                    sections['member-info', id] = json.dumps(members[id]).encode()
            p = {'Task': rows[0]['Task'], 'Roots': binding['Roots'], 'Members': binding['Members']}
            bodies, behavior = check_packet(p, refs, sections)
            self.assertEqual(set(bodies), set(binding['Members']))
            self.assertEqual('Callee returns integer 7.' in behavior, not split)
            swapped = dict(sections)
            swapped['member', 'q1'] = next(body for body in BODIES if body.startswith(b'func Callee'))
            with self.assertRaises(AssertionError): check_packet(p, refs, swapped)
            corrupt = copy.deepcopy(sections)
            context = json.loads(corrupt['dependencies', '-']); context['Endpoints'][1]['Source']['content_sha256'] = 'wrong'
            corrupt['dependencies', '-'] = json.dumps(context).encode()
            with self.assertRaises(AssertionError): check_packet(p, refs, corrupt)

    def test_packet_request_selectors_survive_pagination(self):
        from workflow_partition import collect_packet
        task = {'ID': 'task', 'Kind': 'describe', 'Revision': 1, 'Evidence': 'e'}
        sections = [{'Section': 'dependencies', 'MemberID': '-'},
                    {'Section': 'member-info', 'MemberID': 'q2'}]
        # Omission is orientation; explicit empty stays empty; Members alone
        # requests bodies only. Metadata must be supplied explicitly by callers.
        for selectors in ({}, {'members': []}, {'sections': []},
                          {'members': ['q2']}, {'members': ['q2'], 'sections': sections}):
            with self.subTest(selectors=selectors):
                calls = []
                before = copy.deepcopy(selectors)
                def read(query):
                    calls.append(copy.deepcopy(query))
                    n = len(calls)
                    return {'Packet': {'Task': task, 'Parts': [{'page': n}]},
                            'Page': {'Next': 'cursor' if n == 1 else ''}}
                packet = collect_packet(read, task, **selectors)
                expected = {key.title(): value for key, value in selectors.items()}
                self.assertEqual(calls, [
                    {'Packet': {'Task': task, 'Page': {'Size': 1, 'After': ''}, **expected}},
                    {'Packet': {'Task': task, 'Page': {'Size': 1, 'After': 'cursor'}, **expected}},
                ])
                self.assertEqual(packet['Parts'], [{'page': 1}, {'page': 2}])
                self.assertEqual(selectors, before)

    def test_preserved_diagnostics_outlive_fixture(self):
        with tempfile.TemporaryDirectory() as evidence:
            with tempfile.TemporaryDirectory() as temp:
                root = Path(temp); destination = root / 'inventory'; destination.mkdir()
                store = root / 'store'; store.mkdir()
                (destination / 'inventory.json').write_text('{"fixture":true}')
                (store / 'object').write_bytes(b'tiny')
                preserve_fixture(Path(evidence), 'fixture', destination, store)
            self.assertEqual(json.loads((Path(evidence) / 'fixture-snapshot.json').read_text()), {'fixture': True})
            records = json.loads((Path(evidence) / 'fixture-store-metadata.json').read_text())
            self.assertEqual(records[0]['SHA256'], 'sha256:' + hashlib.sha256(b'tiny').hexdigest())

    def test_current_owner_manifests_outlive_fixture(self):
        with tempfile.TemporaryDirectory() as evidence:
            evidence = Path(evidence)
            with tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                store = root / 'store'; store.mkdir()
                (store / 'body-not-copied').write_bytes(b'only metadata is retained')
                expected = {}
                for prefix in ('tiny', 'ambiguous'):
                    for owner in ('census', 'structure', 'inventory'):
                        destination = root / (prefix + '-' + owner); destination.mkdir()
                        manifest = owner + '.json'
                        raw = ('{"owner":"' + prefix + '-' + owner + '","Status":"failed"}\n').encode()
                        (destination / manifest).write_bytes(raw)
                        args = {'census': ['census', root / 'source', destination],
                                'structure': ['structure', 'derive', root / 'census', destination],
                                'inventory': ['inventory', 'start', root / 'census', destination,
                                              '--structure', root / 'structure']}[owner]
                        preserve_owner_fixture(evidence, args, store)
                        label = destination.name + '-' + owner
                        expected[label + '-snapshot.json'] = raw
                        self.assertTrue((evidence / (label + '-snapshot.json')).is_file(),
                                        'owner-specific manifest was not preserved: ' + manifest)
                        self.assertEqual((evidence / (label + '-snapshot.json')).read_bytes(), raw)
                        metadata = json.loads((evidence / (label + '-store-metadata.json')).read_text())
                        self.assertEqual(metadata[0]['Name'], 'body-not-copied')
                        self.assertEqual(metadata[0]['Bytes'], len(b'only metadata is retained'))
                        # Read calls must not overwrite creation-time diagnostics.
                        (destination / manifest).write_bytes(b'changed later')
                        preserve_owner_fixture(evidence, [owner, 'read', destination], store)
                self.assertFalse((evidence / 'body-not-copied').exists())
            self.assertEqual(len(expected), 6)
            for name, raw in expected.items():
                self.assertEqual((evidence / name).read_bytes(), raw)

    def test_owner_creation_without_manifest_keeps_metadata(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            evidence = root / 'evidence'; evidence.mkdir()
            store = root / 'store'; store.mkdir()
            missing = root / 'failed-census'
            preserve_owner_fixture(evidence, ['census', root / 'source', missing], store)
            self.assertFalse((evidence / 'failed-census-census-snapshot.json').exists())
            self.assertEqual(json.loads((evidence / 'failed-census-census-store-metadata.json').read_text()), [])


if __name__ == '__main__':
    unittest.main()
