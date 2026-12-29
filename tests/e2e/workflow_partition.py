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
    assert manifest_name in ('census.json', 'structure.json', 'inventory.json')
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
    """Only the three explicit creation commands have owner manifests to retain.

    Called before checking the CLI outcome so a failed creation's diagnostic
    manifest survives too. Read/refactor/actor calls retain only ChildRecorder's
    existing receipts. No artifact bodies are copied.
    """
    if len(args) == 3 and args[0] == 'census' and args[1] != 'read':
        destination, manifest = Path(args[2]), 'census.json'
    elif len(args) == 4 and args[:2] == ['structure', 'derive']:
        destination, manifest = Path(args[3]), 'structure.json'
    elif len(args) in (4, 6) and args[:2] == ['inventory', 'start']:
        destination, manifest = Path(args[3]), 'inventory.json'
    else:
        return
    label = destination.name + '-' + manifest.removesuffix('.json')
    preserve_fixture(evidence, label, destination, store, manifest)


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
    all_parts, cursor = [], ''
    while True:
        q = {'Packet': {'Task': task, 'Page': {'Size': 1, 'After': cursor}}}
        if members is not None:
            q['Packet']['Members'] = members
        if sections is not None:
            q['Packet']['Sections'] = sections
        v = read(q)
        assert v['Packet']['Task'] == task
        all_parts.extend(v['Packet']['Parts'])
        cursor = v['Page']['Next']
        if not cursor:
            break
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
            assert structure['Kind'] == kind and structure['Partition']
            assert not structure.get('Proposal') and not view.get('ReferenceEvidence') and not view.get('Source')
            current = (view['Run'], view['Status'], structure['Partition'], view['Coverage'])
            if base is None:
                base, identity = dict(view), current
            assert current == identity, 'changed run/partition/coverage'
            if total is None:
                total, revision = page['Total'], page['Revision']
            assert total >= 0 and revision and (total, revision) == (page['Total'], page['Revision'])
            field = {'communities': 'Communities', 'roots': 'Roots'}.get(kind)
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
    assert 'sha256:' + hashlib.sha256(proposal_raw).hexdigest() == identity[2]
    base['Structure'] = dict(base['Structure'], Communities=streams['communities'],
                             Roots=streams['roots'], Proposal=json.loads(proposal_raw))
    base['ReferenceEvidence'] = native_json(streams['evidence'], restore)
    base.pop('Page', None)
    return base


def check_partition(view, refs, rows, uri, source, names=('Caller', 'Callee'),
                    root_names=('Caller', 'Callee'), edges=None):
    # Expected graph comes from THIS declared source fixture, never community count.
    if edges is None:
        edges = {('Caller', 'Callee'): 2, ('Caller', 'Caller'): 1}
    structure = view['Structure']; d = structure['Proposal']
    assert d['Status'] == 'PROVISIONAL' and not d['Accepted'] and d['Authority'] == 0
    assert (d['Completeness'], d['Absence'], d['SourceCeiling']) == ('UNKNOWN', 'PROHIBITED', 'ANALYZED_VERSION_UNVERIFIED')
    assert refs['RevisionKind'] == 'CONTENT_SHA256' and refs['DocumentVersion'] == 'NOT_REPORTED'
    nodes = unique(d['Input']['Nodes'], 'ID')
    byname = unique([dict(n, Name=n['Node']['name']) for n in nodes.values()], 'Name')
    assert set(byname) == set(names)
    members = unique(refs['Members'], 'ID'); assert members.keys() == nodes.keys()
    expected_hash = hashlib.sha256(source).hexdigest()
    for id, n in nodes.items():
        m = members[id]
        assert n['Node']['uri'] == n['Source']['uri'] == m['URI'] == uri
        assert n['Source']['language_id'] == m['LanguageID'] == 'go'
        assert n['Source']['content_sha256'].removeprefix('sha256:') == expected_hash
        assert m['NodeID'] == n['Node']['id'] and m['PositionEncoding'] == refs['Context']['position_encoding']
        assert m['PositionEncoding'] and m['Range']['start'] != m['Range']['end']
        assert m['Status'] == 'CONTENT_DEFERRED' and not m['Gap']
        assert m['Source'] == {'Digest': 'sha256:' + expected_hash, 'ByteLength': len(source)}
        assert sum(s['URI'] == uri and s['Object'] == m['Source'] for s in refs['Sources']) == 1
    expected_edges = {(byname[a]['ID'], byname[b]['ID']): w for (a, b), w in edges.items()}
    graph = {(e['From'], e['To']): e['Weight'] for e in d['Math']['Graph']}
    assert len(graph) == len(d['Math']['Graph']) and graph == expected_edges
    units = {}
    for occurrence in d['Input']['Dispositions']:
        if occurrence['Disposition'] == 'INCLUDED_UNIT':
            assert occurrence['Kind'] == 'CALLS' and occurrence['Key']['Method'] == 'callHierarchy/outgoingCalls'
            assert occurrence['Key']['SiteOrdinal'] >= 0
            assert (occurrence['WeightNumerator'], occurrence['WeightDenominator']) == (1, 1)
            pair = occurrence['From'], occurrence['To']; units[pair] = units.get(pair, 0) + 1
        else:
            assert occurrence['Disposition'] in ('ENTRY_EVIDENCE_NOT_WEIGHT', 'IDENTITY_ONLY_EVIDENCE_NOT_WEIGHT')
    assert units == expected_edges and not d['Input'].get('SourceExclusions')
    roots = unique(structure['Roots'], 'Target')
    assert len(roots) == len(root_names)
    assert {r['Endpoint'] for r in roots.values()} == {byname[name]['ID'] for name in root_names}
    for r in roots.values():
        assert r['Disposition'] == 'BOUND' and r['Root'] == nodes[r['Endpoint']]['Node']['id']
    # Provider grouping Input.Roots is not the discovery ledger. Always join
    # the retained requested/resolved targets and discovery to prepared roots.
    retained = view['ReferenceEvidence']; execution = retained['Execution']
    requested = unique([execution['Request']['root']] + execution['Request']['required_targets'], 'id')
    resolved = unique([dict(r, ID=r['requested']['id']) for r in execution['Targets']], 'ID')
    assert requested.keys() == resolved.keys() == roots.keys()
    discoveries = retained['Discovery']['Targets']; seen_discovery = set()
    for target, r in resolved.items():
        assert r['requested'] == requested[target]
        loc = r['requested']['locator']; resolution = r['resolution']
        n = nodes[roots[target]['Endpoint']]
        assert resolution['status'] == 'RESOLVED'
        assert loc['uri'] == n['Node']['uri'] and loc['language_id'] == n['Source']['language_id']
        for field in ('id', 'name', 'kind', 'detail', 'uri', 'range', 'selection_range'):
            assert resolution['identity'].get(field) == n['Node'].get(field)
        assert any(w['Role'] == 'RETURNED' and w['ExecutionID'] in resolution['request_ids'] for w in n['Witnesses'])
        matches = [i for i, discovered in enumerate(discoveries)
                   if discovered['URI'] == loc['uri'] and discovered['LanguageID'] == loc['language_id']
                   and discovered['Name'] == n['Node']['name']
                   and discovered['SelectionRange']['start'] == {'line': loc['line'], 'character': loc['character']}]
        assert len(matches) == 1 and matches[0] not in seen_discovery
        seen_discovery.add(matches[0])
        assert members[n['ID']]['Range'] == discoveries[matches[0]]['Range']
    assert len(seen_discovery) == len(discoveries) == len(roots)
    math_members = [c['Members'] for c in d['Math']['Partition']['Communities']]
    flattened = [id for group in math_members for id in group]
    assert all(math_members) and len(flattened) == len(set(flattened)) and set(flattened) == set(nodes)
    communities = unique(structure['Communities'], 'ID')
    assert sorted(sorted(c['Members']) for c in communities.values()) == sorted(sorted(m) for m in math_members)
    tasks = unique(refs['Tasks'], 'Ref'); used = set()
    for c in communities.values():
        selected = sorted(r['Endpoint'] for r in roots.values() if r['Endpoint'] in c['Members'])
        targets = sorted(r['Target'] for r in roots.values() if r['Endpoint'] in c['Members'])
        assert c['Targets'] == targets
        if not selected:
            assert not c.get('Evidence') and c['Disposition'] == 'NO_SELECTED_TARGET'
            continue
        assert c['Disposition'] == 'DESCRIBE_TASK' and c['Evidence'] not in used
        task = tasks[c['Evidence']]; used.add(c['Evidence'])
        assert task['Community'] == c['ID'] and task['Members'] == c['Members']
        assert task['Roots'] == selected and task['Targets'] == targets
    assert used == set(tasks) and used
    indexed = unique(rows, 'Evidence'); assert indexed.keys() == tasks.keys()
    unique([r['Task'] for r in rows], 'ID')
    for r in rows:
        assert r['Task']['Evidence'] == r['Evidence'] and r['Task']['Kind'] == 'describe' and r['Task']['Revision']
    coverage = view['Coverage']
    assert coverage['EvidenceRecords'] == coverage['Pending'] == coverage['Source']['EligibleSources'] == len(tasks)
    assert coverage['Reviewed'] == 0 and coverage['Source']['PlanMembers'] == len(root_names)
    return tasks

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
    context_nodes = unique(context['Endpoints'], 'ID')
    assert {id for section, id in sections if section == 'member'} == set(binding['Members'])
    bodies = {}
    for id in binding['Members']:
        assert native_json(sections['member-info', id]) == members[id]
        bodies[id] = sections['member', id]
        assert bodies[id] == EXPECTED_BODIES[context_nodes[id]['Node']['name']], 'wrong selected fixture body'
    # Cross-community/non-root context retains its own qualified source, not the first root's.
    for n in context['Endpoints']:
        m = members[n['ID']]
        assert m['NodeID'] == n['Node']['id'] and m['URI'] == n['Source']['uri']
        assert m['Source']['Digest'].removeprefix('sha256:') == n['Source']['content_sha256'].removeprefix('sha256:')
    behavior = 'Controlled acceptance example: ' + ' '.join(BODIES[b] for b in sorted(bodies.values()))
    return bodies, behavior
