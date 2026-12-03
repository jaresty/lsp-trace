#!/usr/bin/python3
"""Single-document, bounded stdio LSP fixture. No server discovery."""
import json
import sys
from pathlib import Path

assert len(sys.argv) == 3 and sys.argv[1] == 'fixture-only'
trace = Path(sys.argv[2])
pos = {'line': 0, 'character': 9}
rng = {'start': pos, 'end': {'line': 0, 'character': 10}}
uri = None
with trace.open('a') as log:
    def record(value):
        assert log.tell() < 65536
        print(json.dumps(value), file=log, flush=True)
    record({'argv': sys.argv})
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
        item = dict(name='A', kind=12, uri=uri, range=rng, selectionRange=rng)
        location = dict(uri=uri, range=rng)
        results = {'initialize': {'capabilities': dict(textDocumentSync=1, documentSymbolProvider=True, definitionProvider=True, referencesProvider=True, callHierarchyProvider=True)}, 'shutdown': None, 'textDocument/documentSymbol': [{k:v for k,v in item.items() if k != 'uri'}], 'textDocument/definition': location, 'textDocument/references': [location], 'textDocument/prepareCallHierarchy': [item], 'callHierarchy/incomingCalls': [{'from': item, 'fromRanges':[rng]}], 'callHierarchy/outgoingCalls': [{'to': item,'fromRanges':[rng]}]}
        response = dict(jsonrpc='2.0', id=msg['id'])
        if m in results: response['result'] = results[m]
        else: response['error'] = dict(code=-32601, message='Method not found')
        payload = json.dumps(response).encode(); sys.stdout.buffer.write(b'Content-Length: %d\r\n\r\n'%len(payload)+payload); sys.stdout.buffer.flush()
