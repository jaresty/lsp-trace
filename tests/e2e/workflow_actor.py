#!/usr/bin/env python3
"""Isolated deterministic acceptance actors, NOT model/independent semantic review.

Each process reads its own exact current CLI assignment. It does not consume the
other actor's packet or reasoning. The two recognized tiny-source expressions
are controlled acceptance examples only, never a repository approval policy.
"""
import base64
import hashlib
import json
import os
import sys
import uuid
from pathlib import Path
from workflow_receipts import ChildRecorder, evidence_directory
from workflow_partition import full_pages, check_packet

binary, directory, run, encoded_task, role, variant = sys.argv[1:]
if not Path(binary).is_absolute() or not Path(binary).is_file():
    raise SystemExit('actor requires runner-resolved absolute executable path')
if os.environ.get('MINIMAL_CLI_BINARY') != binary:
    raise SystemExit('actor binary must equal MINIMAL_CLI_BINARY')
evidence = evidence_directory(Path(__file__).resolve().parents[2], os.environ)
recorder = ChildRecorder(evidence, 'actor-' + role)
task = json.loads(encoded_task)
def read(selection):
    p = recorder.run([binary, 'inventory', 'read', directory, run, '-'],
                     stdin=json.dumps(selection), check=True)
    return json.loads(p.stdout)
def digest(raw):
    return 'sha256:' + hashlib.sha256(raw).hexdigest()
def b64(raw):
    return base64.b64encode(raw).decode()
# One invocation identity; a recycled PID must not replay another actor's request.
actor = 'controlled-' + role + '-' + uuid.uuid4().hex
pull = task is None
assert not pull or (role == 'author' and variant == 'pull')
acquire_args = [binary, 'inventory', 'read', directory, '--worker', actor, '--request', actor, '--size', '1']
# Exact record targeting preserves deliberate post-approval corrections; grouping
# still uses its existing global pending stage.
if task is not None and not task['Kind'].startswith('group-'):
    acquire_args += ['--task', json.dumps(task)]
allocated = json.loads(recorder.run(acquire_args, check=True).stdout)
assert allocated['Disposition'] == 'assignment'
if pull:
    task = allocated['Assignment']['Task']
assert allocated['Assignment']['Task'] == task
assignment = allocated['Assignment']['ID']
receipt = {'Assignment': assignment, 'Actor': actor, 'Task': task, 'Qualification': 'Controlled acceptance example; not genuine semantic acceptance of arbitrary repository',
           'RawReceipts': str(recorder.directory), 'Request': actor,
           'Selection': allocated.get('Selection'), 'PassivePull': pull}
if task['Kind'].startswith('group-'):
    current = read({'Grouping': True})
    view = current['Grouping']
    assert view['Task'] == task
    complete_index = full_pages(read, 'Index')
    assert current['Coverage']['Pending'] == 0 and all(not r['Pending'] for r in complete_index)
    # Grouping ships exact last-approved descriptions. Validate/read each anew.
    descriptions = view['Unassigned']
    assert len(descriptions) == len(complete_index) == current['Coverage']['Reviewed']
    assert {d['Evidence'] for d in descriptions} == {r['Evidence'] for r in complete_index}
    for d in descriptions:
        semantic = json.loads(base64.b64decode(d['Description']))
        assert semantic['target_role'].startswith('Controlled acceptance example')
    eligible = {d['Candidate'] for d in descriptions}
    receipt['ReadCandidates'] = sorted(eligible)
    if role == 'group-author':
        proposal = {'Groups': [{'id': 'controlled-tiny', 'label': 'Controlled acceptance example: tiny arithmetic',
                               'reason': 'Only the independently checked controlled community descriptions; not a feature identity claim.',
                               'members': sorted(eligible)}],
                    'RejectionConditions': ['Reject if any exact reviewed candidate changes'],
                    'Uncertainty': 'Controlled acceptance example only; no repository completeness or semantic acceptance.'}
        answer = {'Actor': actor, 'Grouping': b64(json.dumps(proposal).encode())}
    else:
        c = view['Candidate']
        assert c and c['Author'] != actor
        proposal = json.loads(base64.b64decode(c['Description']))
        members = [m for g in proposal['Groups'] for m in g['members']]
        assert set(members) == eligible and len(members) == len(set(members))
        assert proposal['Uncertainty'].startswith('Controlled acceptance example')
        answer = {'Actor': actor, 'Review': {'Candidate': c['ID'], 'Approve': variant != 'reject',
                  'Reason': 'Controlled independent-process group check; reread exact reviewed candidate descriptions and membership. ' + ('Request a controlled correction cycle.' if variant == 'reject' else 'Fixture-only approval, not genuine semantic acceptance.')}}
else:
    selection = json.loads(json.dumps(allocated['Selection'])) if pull else {'Packet': {'Task': task, 'Page': {'Size': 1}}}
    assert selection['Packet']['Task'] == task
    sections, parts, pages, seen = {}, [], 0, set()
    while True:
        # Pull consumes the actually returned first page, then resumes its exact
        # native selector in fresh CLI processes. Targeted corrections stay explicit.
        v = allocated['View'] if pull and pages == 0 else read(selection)
        p = v['Packet']; assert p['Task'] == task
        pages += 1
        for part in p['Parts']:
            key = (part['Section'], part['MemberID'])
            value = base64.b64decode(part['Content'])
            old = sections.get(key, b'')
            assert part['Offset'] == len(old)
            sections[key] = old + value
            parts.append(part)
        if not v['Page']['Next']:
            break
        assert v['Page']['Next'] not in seen, 'repeated actor cursor'
        seen.add(v['Page']['Next'])
        selection['Packet']['Page']['After'] = v['Page']['Next']
    for part in parts:
        raw = sections[(part['Section'], part['MemberID'])]
        assert len(raw) == part['Total'] and digest(raw) == part['SHA256']
    refs = read({'Export': {}})['References']
    bodies, behavior = check_packet(p, refs, sections)
    body_digests = {member: digest(body) for member, body in bodies.items()}
    receipt.update(Pages=pages, MemberSHA256=body_digests, RequestID=p['RequestID'], InputSHA256=p['InputSHA256'], Sections=[k[0] for k in sections])
    if role == 'author':
        assert task['Kind'] == 'describe'
        assert ('instructions', '') in sections
        semantic = {'verdict': 'COMPLETE', 'target_role': 'Controlled acceptance example: tiny retained Go community',
                    'consumer_need': {'status': 'UNRESOLVED', 'value': ''},
                    'provided_behavior': {'value': behavior if variant != 'wrong' else 'Controlled acceptance example: returns 99', 'consumer_relative': False},
                    'boundary_contribution': 'Controlled fixture implementation detail; consumer purpose is not established.',
                    'limitations': ['Controlled acceptance example, not genuine semantic acceptance of arbitrary repository.',
                                    'All community member bodies, plural root bindings and delivered manifest/dependencies read; unrelated run evidence not selected.',
                                    'Provider-reported, analyzed version unverified; completeness unknown; absence prohibited.']}
        answer = {'Actor': actor, 'Description': b64(json.dumps(semantic).encode())}
    else:
        assert task['Kind'] == 'review' and 'RejectionReading' not in p
        assert ('instructions', '') not in sections and ('review-instructions', '') in sections
        c = p['Candidate']; assert c['Author'] != actor
        candidate = sections[('candidate', '')]
        assert digest(candidate) == c['SHA256'] and len(candidate) == c['Bytes']
        semantic = json.loads(candidate)
        approved = semantic['provided_behavior']['value'] == behavior and semantic['target_role'].startswith('Controlled acceptance example')
        answer = {'Actor': actor, 'Review': {'Candidate': c['ID'], 'Approve': approved,
                  'Reason': 'Controlled independent-process review: read every selected packet page, exact candidate and community body digests ' + json.dumps(body_digests, sort_keys=True) + '. ' + ('Fixture claim matches selected bodies; not genuine semantic acceptance.' if approved else 'Unsupported fixture behavior; correct the claim against the community bodies.')}}
answer['Assignment'] = assignment
print(json.dumps({'Answer': answer, 'Evidence': receipt}))
