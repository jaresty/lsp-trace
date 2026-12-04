"""Independent ordinary-pair fixture oracle. Reads ONLY the document on stdin."""
import json
import sys


def verify(doc):
    assert doc['Schema'] == 'lsp-trace.ordinary-local-inventory.v2', 'copy lacks a portable explanation'
    items = doc['Explanation']['Items']
    assert set(items) == {'item-1', 'item-2'}
    assert doc['Status'] == 'PROVISIONAL' and not doc['Accepted'] and doc['Completeness'] == 'UNKNOWN'
    assert [[m['Anchor'] for m in g['Members']] for g in doc['Groups']] == [['item-1'], ['item-2']]
    proposal = doc['Explanation']['ProposedGroups']
    assert len(proposal) == 1 and proposal[0]['Members'] == ['item-1','item-2']
    assert doc['Explanation']['AffectedProposalGroups'] == [proposal[0]['ID']]
    assert 'keep the two observations separate' in doc['Explanation']['ReviewReason']
    for group, name, language in zip(doc['Groups'], ['a.go','b.sample'], ['go','typescript']):
        member, = group['Members']; item = items[member['Anchor']]
        assert member['File'] == item['File'] == name
        assert item['Observation']['Identifier'] == item['Observation']['SoleCallSpelling'] == 'A'
        assert item['Judgment']['Role'] == 'function A in '+name
        assert item['Judgment']['Behavior'] == 'calls A within its body'
        assert item['Judgment']['Boundary'] == language+' source-local function'
        assert item['Judgment']['Limitations'] == ['No verified consumer.']
    text = json.dumps(doc)
    for forbidden in ('file://','/private/','/Users/','/tmp/','Workspace','SessionID','ProviderName','function A()','func     A()'):
        assert forbidden not in text, forbidden


if __name__ == '__main__':
    verify(json.load(sys.stdin)); print('PASS standalone WHAT WHERE WHY; not an authenticity verdict')
