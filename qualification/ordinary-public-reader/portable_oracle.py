"""Independent ordinary-pair fixture oracle. Reads ONLY the document on stdin."""
import json
import sys


def verify(doc):
    assert doc['Schema'] == 'lsp-trace.ordinary-local-inventory.v3', 'copy lacks a portable explanation'
    items = doc['Explanation']['Items']
    assert set(items) == {'item-1', 'item-2'}
    assert doc['Status'] == 'PROVISIONAL' and not doc['Accepted'] and doc['Completeness'] == 'UNKNOWN'
    assert [[m['Anchor'] for m in g['Members']] for g in doc['Groups']] == [['item-1'], ['item-2']]
    proposal = doc['Explanation']['ProposedGroups']
    assert len(proposal) == 1 and proposal[0]['Members'] == ['item-1','item-2']
    assert doc['Explanation']['AffectedProposalGroups'] == [proposal[0]['ID']]
    e = doc['Explanation']
    assert e['ReviewReason'] == 'Caller quote: function A() { A(); }. No shared consumer was established; keep the two observations separate.'
    assert (e['ProposalRole'],e['ReviewRole']) == ('CALLER_SUPPLIED','CALLER_SUPPLIED_REVIEW')
    assert e['ProposalReason'] == 'membership unresolved' and proposal[0]['Description'] == 'pending review'
    assert e['FileSemantics'] == 'workspace-relative display label; not an open path'
    assert len(doc['Groups']) == 2 and proposal[0]['ID'] == 'tentative'
    for group, name, language in zip(doc['Groups'], ['a.go','b.sample'], ['go','typescript']):
        member, = group['Members']; item = items[member['Anchor']]
        assert member['File'] == item['File'] == name
        assert item['Observation']['Identifier'] == item['Observation']['SoleCallSpelling'] == 'A'
        obs = item['Observation']
        assert obs['Status'] == 'OBSERVED_LEXICAL_FORM' and obs['Language'] == language
        assert obs['Excerpt'] == ('func     A() { A(); }' if language == 'go' else 'function A() { A(); }')
        assert (obs['Start'],obs['End']) == ({'Line':0,'Character':0},{'Line':0,'Character':len(obs['Excerpt'])})
        assert 'not a resolved target' in obs['Basis'] and item['Judgment']['ConsumerStatus']=='UNRESOLVED'
        assert item['Judgment']['Role'] == 'function A in '+name
        assert item['Judgment']['Behavior'] == 'calls A within its body'
        assert item['Judgment']['Boundary'] == language+' source-local function'
        assert item['Judgment']['Limitations'] == ['No verified consumer.']
    text = json.dumps(doc)
    for forbidden in ('file://','/private/','/Users/','/tmp/','Workspace','SessionID','ProviderName','UNRELATED_SOURCE_MARKER'):
        assert forbidden not in text, forbidden


if __name__ == '__main__':
    # Imports are complete. The oracle may consume stdin but cannot open files,
    # start a provider, or consult sockets even outside the denied fixture root.
    def no_external(event, args):
        if event == 'open' or event.startswith(('socket.', 'subprocess.', 'os.exec', 'os.spawn', 'os.system')):
            raise PermissionError(event)
    sys.addaudithook(no_external)
    doc = json.load(sys.stdin); verify(doc)
    for name in ('RunID','Review','Proposal'):
        del doc[name]
    for group in doc['Groups']:
        for member in group['Members']:
            for name in ('Evidence','Judgment','Admission'):
                del member[name]
    verify(doc)  # external audit identifiers are optional for explanation
    def must_reject():
        try: verify(doc)
        except (AssertionError, KeyError): return
        raise AssertionError('standalone checker accepted a countermodel')
    groups = doc['Explanation']['ProposedGroups'][0]['Members']; second = groups.pop(); must_reject(); groups.append(second)
    member = doc['Groups'][1]['Members'][0]; member['Anchor'] = 'item-1'; must_reject(); member['Anchor'] = 'item-2'
    obs = doc['Explanation']['Items']['item-1']['Observation']; obs['Excerpt'] = 'function A() { A(); }'; must_reject()
    print('PASS standalone WHAT WHERE WHY and uncertainty; not an authenticity verdict')
