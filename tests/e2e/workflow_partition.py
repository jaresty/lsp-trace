"""Tiny-fixture CLI expectations, not numerical admission or semantic review."""
import base64
import hashlib
import json
from pathlib import Path
from workflow_readable import native_json

EXPECTED_BODIES = {
    'Caller': b'func Caller() int { if false { return Caller() }; return Callee() + Callee() }',
    'Callee': b'func Callee() int { return 7 }',
}
BODIES = {
    b'func Caller() int { if false { return Caller() }; return Callee() + Callee() }':
        'Caller returns Callee() + Callee() and has a self-call in an if-false branch.',
    b'func Callee() int { return 7 }': 'Callee returns integer 7.',
}

def preserve_fixture(evidence, label, destination, store, manifest_name='inventory.json'):
    # Append diagnostics to the existing runner evidence owner, not a recorder.
    assert manifest_name in ('capture.json', 'inventory.json')
    snapshot = destination / manifest_name
    if snapshot.exists():
        (evidence / (label + '-snapshot.json')).write_bytes(snapshot.read_bytes())
    records = []
    for path in sorted(store.iterdir()):
        if path.is_file():
            with path.open('rb') as stream:
                digest = hashlib.file_digest(stream, 'sha256').hexdigest()
            records.append({'Name': path.name, 'Bytes': path.stat().st_size, 'SHA256': 'sha256:' + digest})
    (evidence / (label + '-store-metadata.json')).write_text(json.dumps(records, indent=2))

def preserve_owner_fixture(evidence, args, store):
    """Only capture and inventory creation commands have manifests to retain.

    Called before checking the CLI outcome so a failed creation's diagnostic
    manifest survives too. Read/refactor/actor calls retain only ChildRecorder's
    existing receipts. No artifact bodies are copied.
    """
    if len(args) >= 4 and args[:2] == ['census', 'capture']:
        destination, manifest = Path(args[3]), 'capture.json'
    elif len(args) >= 4 and args[:2] == ['inventory', 'start']:
        destination, manifest = Path(args[3]), 'inventory.json'
    else:
        return
    label = destination.name + '-' + manifest.removesuffix('.json')
    preserve_fixture(evidence, label, destination, store, manifest)


def collect_capture_reading(call, directory, selection):
    """Consume native census reading cursors, never decode or manufacture them."""
    first = call(['census', 'reading', directory, *selection, '--size', 1])
    page, raw, count, seen, parts = first, b'', 0, set(), []
    while True:
        assert page['Capture']['Evidence'] == first['Capture']['Evidence']
        assert page['Selection'] == first['Selection']
        assert (page['Revision'], page['Total']) == (first['Revision'], first['Total'])
        assert page['Position'] == count and page['Replay']
        for part in page['Parts']:
            assert part['Offset'] == len(raw)
            raw += part['Text'].encode('utf-8')
            parts.append(part)
            count += 1
        cursor = page.get('Next', '')
        if not cursor:
            assert page['End'] and count == page['Total']
            break
        assert not page['End'] and cursor not in seen, 'repeated reading cursor'
        seen.add(cursor)
        page = call(['census', 'reading', directory, '--after', cursor, '--size', 1])
    for part in parts:
        assert part['ByteLength'] == len(raw) and part['SHA256'] == 'sha256:' + hashlib.sha256(raw).hexdigest()
    replay = call(['census', 'reading', directory, '--after', first['Replay'], '--size', 1])
    assert replay == first, 'changed exact reading replay'
    return first, raw


def unique(rows, field):
    result = {r[field]: r for r in rows}
    assert len(result) == len(rows) and all(result), 'duplicate/empty ' + field
    return result

def full_pages(read, mode):
    rows, cursor, cursors, revision, total = [], '', set(), None, None
    field = 'CoverageDetails' if mode == 'Coverage' else mode
    while True:
        view = read({mode: {'Size': 1, 'After': cursor}})
        page = view['Page']
        if total is None:
            total, revision = page['Total'], page['Revision']
        assert (total, revision) == (page['Total'], page['Revision'])
        rows.extend(view.get(field, []))
        cursor = page['Next']
        if not cursor:
            break
        assert cursor not in cursors, 'repeated cursor'
        cursors.add(cursor)
    assert len(rows) == total, 'incomplete ' + mode
    return rows

def collect_packet(read, task, members=None, sections=None):
    """Read exact packet pages without adding unrequested bodies or metadata."""
    all_parts, cursor, seen, identity = [], '', set(), None
    while True:
        q = {'Packet': {'Task': task, 'Page': {'Size': 1, 'After': cursor}}}
        if members is not None:
            q['Packet']['Members'] = members
        if sections is not None:
            q['Packet']['Sections'] = sections
        v = read(q)
        assert v['Packet']['Task'] == task
        current = (v['Page']['Total'], v['Page']['Revision'], v['Packet']['RequestID'])
        if identity is None:
            identity = current
        assert current == identity, 'changed packet binding'
        all_parts.extend(v['Packet']['Parts'])
        cursor = v['Page']['Next']
        if not cursor:
            break
        assert cursor not in seen, 'repeated packet cursor'
        seen.add(cursor)
    assert len(all_parts) == identity[0], 'incomplete packet'
    p = v['Packet']; p['Parts'] = all_parts
    return p


def collect_structure(read, restore=None):
    """Explicit current-format collection; materialization is local to the consumer."""
    base, identity, streams = None, None, {}
    for kind in ('communities', 'roots', 'detail', 'evidence'):
        cursor, seen, revision, total = '', set(), None, None
        rows, parts = [], []
        while True:
            view = read({'StructureRead': {'Kind': kind, 'Page': {'Size': 2, 'After': cursor}}})
            structure, page = view['Structure'], view['Page']
            assert structure['Kind'] == kind and structure['Capture'] and structure['Detail']
            assert not structure.get('Proposal') and not view.get('ReferenceEvidence') and not view.get('Source')
            current = (view['Run'], view['Status'], structure.get('Partition', ''), view['Coverage'],
                       structure['Capture'], structure['Detail'])
            if base is None:
                base, identity = dict(view), current
            assert current == identity, 'changed run/partition/coverage'
            if total is None:
                total, revision = page['Total'], page['Revision']
            assert total >= 0 and revision and (total, revision) == (page['Total'], page['Revision'])
            field = {'communities': 'Communities', 'roots': 'CaptureRoots'}.get(kind)
            if field:
                rows.extend(structure.get(field, []))
            else:
                for part in structure.get('Parts', []):
                    assert part['Section'] == kind and part['MemberID'] == '' and part['Status'] == 'COMPLETE'
                    parts.append(part)
            assert len(rows) + len(parts) <= total
            cursor = page['Next']
            if not cursor:
                break
            assert cursor not in seen, 'repeated cursor'
            seen.add(cursor)
        assert len(rows) + len(parts) == total, 'incomplete ' + kind
        streams[kind] = rows if field else packet_sections(parts)[kind, '']
    # Pass the exact typed envelope to Go: Python reserialization would change
    # nested numeric lexemes or escapes before reconstruction could validate them.
    from workflow_readable import codec_bytes
    proposal_raw = (restore or codec_bytes)(streams['detail'], operation='detail')
    if identity[2]:
        assert 'sha256:' + hashlib.sha256(proposal_raw).hexdigest() == identity[2]
    assert identity[5] == {'ID': hashlib.sha256(streams['detail']).hexdigest(), 'Bytes': len(streams['detail'])}
    proposal = json.loads(proposal_raw)
    assert proposal['Version'] == 'lsp-trace.structure-capture.v2'
    assert proposal['Policy']['ID'] == 'capture-exact-subject-directed-observation-units/v2'
    assert proposal['Capture'] == identity[4]
    assert (proposal['Roots'] or []) == streams['roots'], 'detail/root correspondence'
    assert [(c['ID'], c['Members']) for c in proposal['Communities'] or []] == [(c['ID'], c['Members']) for c in streams['communities']]
    if proposal['Request']['Mode'] == 'subjects':
        assert not identity[2] and proposal['Numerical'] is None and not proposal['Communities']
    else:
        assert proposal['Request']['Mode'] == 'communities' and identity[2]
    base['Structure'] = dict(base['Structure'], Communities=streams['communities'],
                             CaptureRoots=streams['roots'], Proposal=proposal)
    base['ReferenceEvidence'] = native_json(streams['evidence'], restore)
    assert base['ReferenceEvidence']['Manifest']['Evidence'] == identity[4]
    assert base['ReferenceEvidence']['Invocation']['Plan'] == proposal['Plan']
    assert base['ReferenceEvidence']['State']['Traversals'] == proposal['Traversals']
    base.pop('Page', None)
    return base


def provider_position(value):
    """Exact LSP/JSON-tagged graph position, not native sourceposition.Position."""
    assert isinstance(value, dict) and set(value) == {'line', 'character'}, 'malformed provider position'
    assert all(type(value[k]) is int and value[k] >= 0 for k in ('line', 'character')), 'malformed provider coordinates'
    return value['line'], value['character']


def native_position(value):
    """Exact untagged Go Position JSON; no legacy lowercase acceptance."""
    assert isinstance(value, dict) and set(value) == {'Line', 'Character'}, 'malformed native position'
    assert all(type(value[k]) is int and value[k] >= 0 for k in ('Line', 'Character')), 'malformed native coordinates'
    return value['Line'], value['Character']


def provider_range(value):
    assert isinstance(value, dict) and set(value) == {'start', 'end'}, 'malformed provider range'
    return provider_position(value['start']), provider_position(value['end'])


def native_range(value):
    assert isinstance(value, dict) and set(value) == {'Start', 'End'}, 'malformed native range'
    return native_position(value['Start']), native_position(value['End'])


def check_partition(view, refs, rows, uri, source, names=('Caller', 'Callee'),
                    root_names=('Caller', 'Callee'), edges=None):
    # Fixture expectations are independent of the kernel's actual community count.
    if edges is None:
        edges = {('Caller', 'Callee'): 2, ('Caller', 'Caller'): 1}
    structure = view['Structure']; d = structure['Proposal']
    retained = view['ReferenceEvidence']; state = retained['State']; invocation = retained['Invocation']
    assert d['Version'] == 'lsp-trace.structure-capture.v2'
    assert d['Policy']['ID'] == 'capture-exact-subject-directed-observation-units/v2'
    assert d['Disposition'] == 'PROVISIONAL' and not d['Accepted'] and d['Authority'] == 0
    assert (d['Completeness'], d['Absence'], d['AnalyzedVersion']) == ('UNKNOWN', 'PROHIBITED', 'ANALYZED_VERSION_UNVERIFIED')
    assert refs['RevisionKind'] == 'CONTENT_SHA256' and refs['DocumentVersion'] == 'NOT_REPORTED'
    assert d['Capture'] == structure['Capture'] == refs['Acquisition'] == retained['Manifest']['Evidence']
    assert d['Plan'] == invocation['Plan'] and d['Traversals'] == state['Traversals']
    subjects = unique(d['Subjects'], 'ID')
    occurrences = unique([o['Symbol'] for o in d['Occurrences']], 'Occurrence')
    members = unique(refs['Members'], 'ID'); assert members.keys() == subjects.keys()
    byname = {}
    for id, subject in subjects.items():
        assert set(subject['Occurrences']) <= occurrences.keys(), 'missing original symbol'
        observed = [occurrences[t] for t in subject['Occurrences']]
        assert observed and all(o['Subject'] == id for o in observed)
        assert set(subject['Occurrences']) == {token for token, o in occurrences.items() if o.get('Subject') == id}
        for symbol in observed:
            loc = symbol['Locator']; attempt = state['Attempts'][loc['Attempt']]
            assert loc['ID'] == attempt['ID'] and loc['Method'] == attempt['Method']
            assert attempt['Attempted'] and not attempt['Error']
            original = json.loads(base64.b64decode(attempt['Result']))
            for step in loc['ResultPath']:
                if step['Kind'] != 'result':
                    assert step['Kind'] in original
                    original = original[step['Kind']]
                if step['Index'] >= 0:
                    assert isinstance(original, list) and step['Index'] < len(original)
                    original = original[step['Index']]
            assert isinstance(original, dict) and original.get('name') == symbol['Name'], 'wrong original symbol locator'
            assert provider_range(original.get('range')) == native_range(symbol.get('Range')) and provider_range(original.get('selectionRange')) == native_range(symbol.get('SelectionRange')), 'rewritten original symbol extent'
            assert symbol['URI'] == uri and symbol['Encoding'] == 'utf-16'
            assert symbol['Source']['Digest'] == 'sha256:' + hashlib.sha256(source).hexdigest()
            assert symbol['Source']['ByteLength'] == len(source)
        buckets = {(json.dumps(e['Range'], sort_keys=True), tuple(sorted(e['Occurrences']))) for e in subject['Extents']}
        ranges = {json.dumps(o['Range'], sort_keys=True) for o in observed}
        assert len(buckets) == len(subject['Extents']) == len(ranges)
        assert buckets == {(r, tuple(sorted(o['Occurrence'] for o in observed if json.dumps(o['Range'], sort_keys=True) == r))) for r in ranges}

        # Independent maximal-observed-range oracle: never union or pick first.
        def contains(a, b):
            a_start, a_end = native_range(a); b_start, b_end = native_range(b)
            return a_start <= b_start and a_end >= b_end
        assert all(contains(a['Range'], b['Range']) or contains(b['Range'], a['Range'])
                   for a in observed for b in observed), 'conflicting fixture extents'
        maximal = [o for o in observed if all(contains(o['Range'], x['Range']) for x in observed)]
        chosen = min(maximal, key=lambda o: o['Occurrence'])
        assert subject['DefaultOccurrence'] == chosen['Occurrence'] and subject['ExtentDisposition'] == 'UNIQUE'
        m = members[id]
        assert m['Provenance'] == chosen and m['Occurrence'] == chosen['Occurrence']
        assert m['URI'] == chosen['URI'] == uri
        # ReferenceMember uses JSON-tagged graph.Range, unlike CaptureSymbol.
        assert provider_range(m.get('Range')) == native_range(chosen.get('Range')) and provider_range(m.get('SelectionRange')) == native_range(chosen.get('SelectionRange'))
        start, end = provider_range(m['Range'])
        assert start[0] == end[0]
        assert source.splitlines()[start[0]][start[1]:end[1]] == EXPECTED_BODIES[chosen['Name']], 'wrong original fixture extent'
        assert m['PositionEncoding'] == chosen['Encoding'] == 'utf-16'
        assert m['Source'] == {'Digest': 'sha256:' + hashlib.sha256(source).hexdigest(), 'ByteLength': len(source)}
        assert chosen['Source']['Digest'] == m['Source']['Digest'] and chosen['Source']['ByteLength'] == len(source)
        src = next(s for s in invocation['Sources'] if s['File']['URI'] == uri)
        assert chosen['Source'] == src['Git'] and chosen['Repository'] == invocation['GitBefore']['Repository']
        assert chosen['Repository']['Commit'] and chosen['Source']['Blob'] and chosen['Path'] == src['File']['Path']
        assert m['Status'] == 'CONTENT_DEFERRED' and not m['Gap']
        assert sum(s['URI'] == uri and s['Object'] == m['Source'] for s in refs['Sources']) == 1
        assert chosen['Name'] not in byname
        byname[chosen['Name']] = id
    assert set(byname) == set(names)
    expected_edges = {(byname[a], byname[b]): w for (a, b), w in edges.items()}
    check_original_units(d, state, expected_edges)
    pairs = {(p['From'], p['To']): (p['Numerator'], p['Denominator']) for p in d['Numerical']['Pairs']}
    assert len(pairs) == len(d['Numerical']['Pairs'])
    assert pairs == {pair: (str(weight), '1') for pair, weight in expected_edges.items()}
    # Pairs and original units do not prove the retained numerical graph.
    assert 'Graph' in d['Numerical'], 'missing numerical Graph'
    graph = d['Numerical']['Graph']
    assert isinstance(graph, list) and len(graph) == len(expected_edges), 'numerical Graph cardinality'
    arcs = {}
    for arc in graph:
        assert isinstance(arc, dict) and {'From', 'To', 'Weight'} <= arc.keys(), 'malformed numerical arc'
        assert isinstance(arc['From'], str) and isinstance(arc['To'], str), 'non-string numerical endpoint'
        assert type(arc['Weight']) in (int, float), 'non-numeric numerical weight'
        pair = arc['From'], arc['To']
        assert pair not in arcs, 'duplicate numerical arc'
        arcs[pair] = arc['Weight']
    assert arcs == expected_edges, 'wrong numerical directed arcs/weights'
    roots = d['Roots']; assert roots == structure['CaptureRoots']
    queries = invocation['Plan']['queries']
    assert len(roots) == len(queries) == len(root_names)
    attempts = unique(state['Attempts'], 'ID')
    traversal_operations = []
    seen_operations = set()
    for tr in state['Traversals']:
        assert isinstance(tr, dict) and {'Operations', 'Reused'} <= tr.keys(), 'missing traversal Operations/Reused'
        operations, reused = tr['Operations'], tr['Reused']
        assert operations is None or isinstance(operations, list), 'malformed traversal Operations'
        direction, depth = tr.get('Direction'), tr.get('Depth')
        assert direction in ('down', 'up'), 'invalid traversal direction'
        assert type(depth) is int and depth >= 0, 'invalid traversal depth'
        limit = invocation['Plan'][direction + 'Depth']
        if operations is None or tr.get('Reason') == 'depth-frontier':
            # This fixture's pre-operation cutoff retains nil slices. Other native
            # refusal/interruption cases need their own fixture qualification.
            assert tr.get('Reason') == 'depth-frontier' and depth == limit, 'invalid fixture depth-frontier'
            assert operations is None and reused is None, 'fixture frontier must retain null Operations/Reused'
            traversal_operations.append(())  # local iteration only; never rewrite evidence
            continue
        assert depth < limit, 'operations beyond fixture depth limit'
        # The native expanded path issues its positional operation unconditionally,
        # even when that operation is unqueried. Do not invent a reason enum.
        assert tr.get('Reason') != 'expanded' or operations, 'expanded traversal without operations'
        assert isinstance(reused, list) and len(reused) == len(operations), 'malformed traversal Reused'
        assert all(type(flag) is bool for flag in reused), 'non-boolean traversal Reused'
        assert all(isinstance(op, str) and op and op in attempts for op in operations), 'invalid traversal operation ID'
        for op, flag in zip(operations, reused):
            assert flag == (op in seen_operations), 'traversal reuse correspondence'
            seen_operations.add(op)
        traversal_operations.append(operations)
    for seed, (root, query, name) in enumerate(zip(roots, queries, root_names)):
        assert root['Seed'] == seed and root['Query'] == query
        traversals = [i for i, tr in enumerate(state['Traversals']) if tr['Seed'] == seed and tr['Depth'] == 0]
        assert root['Traversals'] == traversals and traversals
        operations = sorted({op for i in traversals for op in traversal_operations[i]})
        assert root['Operations'] == operations
        candidates = [occurrences[t] for t in root['Candidates'] or []]
        if name is None:
            assert root['Disposition'] == 'UNRESOLVED' and not root['Subject'] and not candidates
            continue
        assert candidates and all(o['Subject'] == byname[name] for o in candidates)
        # Seed preparation is an original attempt; an extra document symbol is not a seed.
        origins = {op for op in operations if attempts[op]['Method'] == 'textDocument/prepareCallHierarchy'
                   and attempts[op]['Attempted'] and not attempts[op]['Error']}
        assert any(o['Locator']['ID'] in origins for o in candidates)
        assert root['Subjects'] == [byname[name]] and root['Subject'] == byname[name]
        assert root['Disposition'] == 'ELIGIBLE'
        assert root['ExtentOccurrence'] == subjects[byname[name]]['DefaultOccurrence']
        chosen = occurrences[root['ExtentOccurrence']]
        assert chosen['Path'] == query['path'] and native_range(chosen.get('SelectionRange'))[0] == provider_position(query.get('position'))
    math_members = [c['Members'] for c in d['Numerical']['Partition']['Communities']]
    flattened = [id for group in math_members for id in group]
    assert all(math_members) and len(flattened) == len(set(flattened)) and set(flattened) == set(d['Nodes'])
    communities = unique(d['Communities'], 'ID')
    prepared = unique(structure['Communities'], 'ID'); assert prepared.keys() == communities.keys()
    assert sorted(sorted(c['Members']) for c in communities.values()) == sorted(sorted(m) for m in math_members)
    tasks = unique(refs['Tasks'], 'Ref'); used = set()
    for c in communities.values():
        seeds = [r['Seed'] for r in roots if r['Disposition'] == 'ELIGIBLE' and r['Subject'] in c['Members']]
        assert c['Seeds'] == seeds and c['DescriptionEligible'] == bool(seeds)
        selected = sorted({roots[s]['Subject'] for s in seeds}); targets = ['seed:' + str(s) for s in seeds]
        pc = prepared[c['ID']]
        assert pc['Members'] == c['Members'] and (pc.get('Targets') or []) == targets
        matches = [t for t in tasks.values() if t['Community'] == c['ID']]
        if not selected:
            assert not matches and c['Disposition'] == 'NO_ELIGIBLE_ROOT'
            continue
        assert c['Disposition'] == 'ROOTED_PROVISIONAL' and len(matches) == 1
        task = matches[0]; used.add(task['Ref'])
        assert task['SelectorKind'] == 'community' and task['Members'] == c['Members']
        assert task['Roots'] == selected and task['Targets'] == targets
    assert used == set(tasks) and used
    indexed = unique(rows, 'Evidence'); assert indexed.keys() == tasks.keys()
    unique([r['Task'] for r in rows], 'ID')
    for r in rows:
        assert r['Task']['Evidence'] == r['Evidence'] and r['Task']['Kind'] == 'describe' and r['Task']['Revision']
    coverage = view['Coverage']
    assert coverage['EvidenceRecords'] == coverage['Pending'] == coverage['Source']['EligibleSources'] == len(tasks)
    assert coverage['Reviewed'] == 0 and coverage['Source']['PlanMembers'] == len(queries)
    return tasks


def check_original_units(detail, state, expected_edges):
    """Join raw attempts/results/sites independently to the projected original units."""
    relationships = unique(detail['Relationships'], 'Occurrence')
    units = unique(detail['Units'], 'ID'); expected, mass, observed_rows = {}, {}, set()
    original_rows = set()
    for index, attempt in enumerate(state['Attempts']):
        if attempt['Method'] == 'callHierarchy/outgoingCalls' and attempt['Attempted'] and not attempt['Error']:
            raw = json.loads(base64.b64decode(attempt['Result']))
            assert isinstance(raw, list), 'fixture requires original arrays, not null/absent'
            original_rows.update((index, i) for i in range(len(raw)))
    for token, relationship in relationships.items():
        loc = relationship['Locator']; attempt = state['Attempts'][loc['Attempt']]
        assert loc['Method'] == attempt['Method'] == 'callHierarchy/outgoingCalls'
        assert loc['ID'] == attempt['ID'] and attempt['Attempted'] and not attempt['Error']
        raw = json.loads(base64.b64decode(attempt['Result']))
        path = loc['ResultPath']; assert len(path) == 1 and path[0]['Kind'] == 'result'
        ordinal = path[0]['Index']
        assert 0 <= ordinal < len(raw)
        key = loc['Attempt'], ordinal
        assert key not in observed_rows, 'duplicate original result'
        observed_rows.add(key)
        original = raw[ordinal]
        components = relationship['Components']
        caller = next(c['Symbol'] for c in components if c['Role'] == 'caller')
        callee = next(c['Symbol'] for c in components if c['Role'] == 'callee')
        assert callee['URI'] == original['to']['uri'] and native_range(callee.get('SelectionRange')) == provider_range(original['to'].get('selectionRange'))
        assert caller == relationship['Query']['Item']
        pair = caller['Subject'], callee['Subject']
        sites = [c for c in components if c['Role'] == 'call-site']
        assert len(sites) == len(original['fromRanges'])
        expected[token, '', 'call-entry', -1] = (pair, 0, loc)
        for ordinal, site in enumerate(sites):
            assert site['Ordinal'] == ordinal and native_range(site.get('Range')) == provider_range(original['fromRanges'][ordinal])
            expected[token, site['Token'], 'call-site', ordinal] = (pair, 1, loc)
            mass[pair] = mass.get(pair, 0) + 1
    actual = {}
    for u in units.values():
        key = u['Relationship'], u['Component'], u['Kind'], u['Ordinal']
        assert key not in actual, 'duplicate original unit'
        actual[key] = ((u['From'], u['To']), u['Mass'], u['Locator'])
        assert u['Disposition'] == ('INCLUDED' if u['Kind'] == 'call-site' else 'CALL_ENTRY_ZERO')
    assert observed_rows == original_rows, 'original result coverage'
    assert actual == expected, 'dropped/duplicated/reversed original units'
    assert mass == expected_edges, 'fixture site multiplicity changed'
    outgoing = next(a for a in detail['RelationshipAvailability'] if a['Method'] == 'callHierarchy/outgoingCalls')
    empty_ids = {a['Locator']['ID'] for a in outgoing['Attempts']
                 if a['Attempted'] and a['Outcome'] == 'empty' and a['RawResult'] == 'empty-array'}
    assert any(a['ID'] in empty_ids and a['Method'] == 'callHierarchy/outgoingCalls'
               and a['Attempted'] and not a['Error'] and json.loads(base64.b64decode(a['Result'])) == []
               and json.loads(base64.b64decode(a['Params']))['item']['name'] == 'Callee'
               for a in state['Attempts']), 'Callee successful empty must join its original attempt'
    incoming = next(a for a in detail['RelationshipAvailability'] if a['Method'] == 'callHierarchy/incomingCalls')
    assert not any(a['Attempted'] for a in incoming['Attempts'] or []), 'disabled incoming inferred'


def packet_sections(parts):
    sections = {}
    for part in parts:
        key = part['Section'], part['MemberID']; raw = base64.b64decode(part['Content'])
        assert part['Offset'] == len(sections.get(key, b''))
        sections[key] = sections.get(key, b'') + raw
    for part in parts:
        raw = sections[part['Section'], part['MemberID']]
        assert part['Total'] == len(raw) and part['SHA256'] == 'sha256:' + hashlib.sha256(raw).hexdigest()
    return sections

def check_packet(p, refs, sections):
    tasks = unique(refs['Tasks'], 'Ref'); binding = tasks[p['Task']['Evidence']]
    members = unique(refs['Members'], 'ID')
    assert p['Members'] == binding['Members'] and p['Roots'] == binding['Roots']
    roots = native_json(sections['root', '-'])
    assert roots == [members[id] for id in binding['Roots']]
    manifest = native_json(sections['manifest', '-'])
    assert manifest['Selector'] == binding and manifest['Roots'] == roots
    assert manifest['Members'] == [members[id] for id in binding['Members']]
    context = native_json(sections['dependencies', '-'])
    assert 'Endpoints' not in context
    assert all(key in context for key in ('CaptureUnits', 'CaptureRoots', 'RelationshipAvailability', 'SymbolAvailability'))
    assert {id for section, id in sections if section == 'member'} == set(binding['Members'])
    bodies = {}
    for id in binding['Members']:
        assert native_json(sections['member-info', id]) == members[id]
        bodies[id] = sections['member', id]
        provenance = members[id]['Provenance']
        assert provenance['Subject'] == id and provenance['Occurrence'] == members[id]['Occurrence']
        assert members[id]['URI'] == provenance['URI'] and provider_range(members[id].get('Range')) == native_range(provenance.get('Range'))
        assert members[id]['Source'] == {k: provenance['Source'][k] for k in ('Digest', 'ByteLength')}
        assert bodies[id] == EXPECTED_BODIES[provenance['Name']], 'wrong selected fixture body'
    # Context units retain their own endpoints; they never add root membership.
    for unit in context['CaptureUnits'] or []:
        assert unit['From'] in members and unit['To'] in members
        assert unit['From'] in binding['Members'] or unit['To'] in binding['Members']
    behavior = 'Controlled acceptance example: ' + ' '.join(BODIES[b] for b in sorted(bodies.values()))
    return bodies, behavior
