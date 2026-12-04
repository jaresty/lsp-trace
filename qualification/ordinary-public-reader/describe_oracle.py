"""Read-only v1 Describe expectation. No projected-object or reader input here."""
import hashlib
import json
import re


FIELDS = 'Schema RunID LeadID Selected Accounting Unit Request Handoff Checkpoint Interpreter Host Limits'.split()


def sha(data):
    return hashlib.sha256(data).hexdigest()


def fields(raw):
    """Take exact value lexemes from one compact evidence object, not re-encoded JSON."""
    text = raw.decode('utf-8')
    decoder = json.JSONDecoder()
    assert text.startswith('{')
    i, values = 1, {}
    while True:
        key, colon = decoder.raw_decode(text, i)
        assert isinstance(key, str) and key not in values and text[colon] == ':'
        _, end = decoder.raw_decode(text, colon + 1)
        values[key] = text[colon + 1:end].encode('utf-8')
        if text[end:] == '}':
            return values
        assert text[end] == ','
        i = end + 1


def describe_input(store, run, head_id, task_id, uri, source, index=0):
    """Only head, admission, and evidence are read. Never follow OrdinaryReader.Input."""
    def object_at(prefix, ref):
        assert re.fullmatch('[0-9a-f]{64}', ref['ID'])
        assert 0 < ref['Bytes'] <= 128 << 10
        raw = (store / (prefix + ref['ID'] + '.json')).read_bytes()
        assert len(raw) == ref['Bytes'] and sha(raw) == ref['ID']
        return raw

    assert re.fullmatch('[0-9a-f]{64}', run)
    raw_head = (store / ('inventory-run-' + run + '.json')).read_bytes()
    assert 'sha256:' + sha(raw_head) == head_id
    outer = fields(raw_head)
    assert 'sha256:' + sha(outer['Content']) == json.loads(outer['Digest'])
    h = json.loads(outer['Content'])
    assert h['RunID'] == run
    if task_id is None:  # Follow the first mixed receipt, not a purported task.
        assert h['MixedAdmission']['Claim']['Mixed'] is True
        assert index in (0, 1)
        admission = h['MixedAdmission']['Admission'] if index == 0 else h['Input']
    else:
        assert h['Sequence'] == 1 and h['Status'] == 'INPUT_ADMITTED'
        assert h['OrdinaryReader']['ID'] == task_id
        admission = h['Input']
    a = json.loads(object_at('inventory-admission-', admission))
    assert a['Schema'] == 'lsp-trace.ordinary-input-admission.v1'
    assert a['RunID'] == run and a['Index'] == a['Binding']['Index'] == index
    assert a['Previous'] == ({'ID':'','Bytes':0} if index == 0 else h['MixedAdmission']['Admission'])
    assert a['Binding']['Provenance'] == (h['RetainedInput'] if task_id or index else h['MixedAdmission']['Claim'])['Parent']
    raw = object_at('inventory-evidence-', a['Evidence'])
    e = json.loads(raw)
    assert e['Schema'] == 'lsp-trace.inventory-prepared-evidence.v1'
    assert e['RunID'] == run and e['LeadID'] == a['LeadID'] == f'{run}-{index:06d}'
    unit, request, host = e['Unit'], e['Request'], e['Host']
    assert unit['URI'] == uri and source in (unit['Body'].encode()+b'\n', unit['Body'].encode()+b'\n// UNRELATED_SOURCE_MARKER\n')
    assert unit['SourceDigest'] == 'sha256:' + sha(source)
    original = request['Original']
    env = original['envelope']
    assert env['protocol'] == 'adr0007-semantic-worker' and env['message_type'] == 'request'
    assert env['admission_id'] == unit['ID'] == a['Binding']['SourceUnitID'] == request['Envelope']['AdmissionID']
    assert original['record_id'] == request['RecordID'] == host['request_record_id'] == a['Binding']['RequestID']
    assert env['source_revision'] == sha(source) and original['lineage']['packet_id'] == unit['ID']
    assert env['message_id'] == host['message_id'] and host['attempt_id'] == a['LeadID']
    prompt = env['prompt'].encode()
    assert sha(prompt) == env['input_sha256'] and len(prompt) == env['input_bytes']
    assert e['Accounting']['Disposition'] == 'OBSERVED' and e['Handoff'] and e['Checkpoint']

    # Protocol orientation: prepared evidence wraps the original wire record;
    # Describe presents the original itself at Request. Compact framing, no LF.
    values = fields(raw)
    assert set(values) == set(FIELDS)
    values['Request'] = fields(values['Request'])['Original']
    return b'{' + b','.join(b'"'+key.encode()+b'":'+values[key] for key in FIELDS) + b'}'


def verify_delivery(expected, delivered, advertised):
    if 'sha256:' + sha(delivered) != advertised:
        raise AssertionError('advertised digest mismatch')
    if expected != delivered:
        raise AssertionError('independent Describe input mismatch')
