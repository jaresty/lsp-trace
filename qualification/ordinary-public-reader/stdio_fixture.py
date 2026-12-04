#!/usr/bin/python3
"""Single-document, bounded stdio LSP fixture. No server discovery."""
import json
import sys
import os
from pathlib import Path

# First fixture action: distinguish startup even when the tag is wrong.
with Path(__file__).resolve().with_suffix('.launch').open('a') as launch:
    assert launch.tell() < 65536
    print(json.dumps(sys.argv), file=launch)
assert len(sys.argv) in (3, 4, 5) and sys.argv[1] == 'fixture-only'
shape = sys.argv[4] if len(sys.argv) == 5 else 'reference'
assert shape in ('reference', 'empty', 'ambiguous')
trace = Path(sys.argv[2])
pos = {'line': 0, 'character': 9}
rng = {'start': pos, 'end': {'line': 0, 'character': 10}}
whole = {'start': {'line': 0, 'character': 0}, 'end': {'line': 0, 'character': 21}}
site = {'start': {'line': 0, 'character': 15}, 'end': {'line': 0, 'character': 16}}
uri = None
with trace.open('a') as log:
    def record(value):
        assert log.tell() < 65536
        print(json.dumps(value), file=log, flush=True)
    record({'argv': sys.argv})
    record({'isolated': 'FIXTURE_SECRET' not in os.environ and 'FIXTURE_MAPPED' not in os.environ})
    for _ in range(256):
        headers = {}
        for _ in range(12):
            line = sys.stdin.buffer.readline(1024)
            if line == b'\r\n': break
            key, val = line.decode().split(':', 1)
            headers[key.lower()] = val.strip()
        size = int(headers['content-length'])
        assert 0 < size <= 1 << 20
        msg = json.loads(sys.stdin.buffer.read(size))
        m = msg['method']; record({'method': m})
        if m == 'exit': break
        if m == 'textDocument/didOpen':
            doc = msg['params']['textDocument']; uri = doc['uri']
            record({'document': uri, 'language': doc['languageId']})
        if 'id' not in msg: continue
        item = dict(name='A', kind=12, uri=uri, range=whole, selectionRange=rng)
        location = dict(uri=uri, range=site)
        results = {'initialize': {'serverInfo': {'name':sys.argv[3] if len(sys.argv) >= 4 else 'ordinary-stdio-fixture','version':'fixture-1'}, 'capabilities': dict(positionEncoding='utf-16',textDocumentSync=1, documentSymbolProvider=True, definitionProvider=True, referencesProvider=True, callHierarchyProvider=True)}, 'shutdown': None, 'textDocument/documentSymbol': [{k:v for k,v in item.items() if k != 'uri'}], 'textDocument/definition': [], 'textDocument/references': [location], 'textDocument/prepareCallHierarchy': [item], 'callHierarchy/incomingCalls': [{'from': item, 'fromRanges':[site]}], 'callHierarchy/outgoingCalls': [{'to': item,'fromRanges':[site]}]}
        if shape == 'empty': results['textDocument/references'] = []
        if shape == 'ambiguous': results['textDocument/definition'] = [location]
        response = dict(jsonrpc='2.0', id=msg['id'])
        if m in results: response['result'] = results[m]
        else: response['error'] = dict(code=-32601, message='Method not found')
        payload = json.dumps(response).encode(); sys.stdout.buffer.write(b'Content-Length: %d\r\n\r\n'%len(payload)+payload); sys.stdout.buffer.flush()
