"""Fixture capture/start sequencing; ChildRecorder remains the sole process owner."""
import hashlib
import json


def query_plan(source, selections):
    """Explicit v2 intent over exact committed fixture bytes, outside the repo."""
    queries = []
    for path, line, character in selections:
        raw = (source / path).read_bytes()
        queries.append(dict(path=path, digest='sha256:' + hashlib.sha256(raw).hexdigest(),
                            byteLength=len(raw), encoding='utf-16',
                            position=dict(line=line, character=character),
                            definition=False, references=False, prepare=True,
                            incoming=False, outgoing=True))
    return dict(version='lsp-trace.capture-queries.v2', downDepth=1, upDepth=0, queries=queries)


def initialize_owners(call, fixtures, config, store_config, env):
    """Each fixture is (source, capture, query-plan, inventory-or-None).

    The ambiguity fixture needs no numerical partition. All captures complete
    before working files/provider configuration disappear; Git stays pinned at
    its original locator and PATH remains available for offline Git reading.
    """
    captures = []
    for source, capture, plan, _ in fixtures:
        assert (source / '.git').is_dir(), 'fixture must retain its Git repository'
        intent = json.loads(plan.read_bytes())
        assert intent['version'] == 'lsp-trace.capture-queries.v2'
        for query in intent['queries']:
            raw = (source / query['path']).read_bytes()
            assert query['digest'] == 'sha256:' + hashlib.sha256(raw).hexdigest()
            assert query['byteLength'] == len(raw)
        captured = call(['census', 'capture', source, capture, '--queries', plan])
        assert captured['Version'] == 'lsp-trace.census-capture.v3'
        assert captured['Status'] == 'completed' and captured['Evidence']['ID']
        assert captured['Evidence']['Bytes'] > 0
        captures.append(captured)

    config.write_text(store_config)
    for source, _, _, _ in fixtures:
        for path in source.rglob('*'):
            if '.git' not in path.relative_to(source).parts and path.is_file():
                path.unlink()

    owners = []
    for (_, capture, _, inventory), captured in zip(fixtures, captures):
        owner = {'census': captured}
        if inventory is not None:
            acquired = call(['inventory', 'start', capture, inventory])
            assert acquired['Status'] == 'ready' and acquired['Run']
            exported = call(['inventory', 'read', inventory, '{"Export":{}}'])
            assert exported['Run'] == acquired['Run'], 'export changed inventory run'
            assert exported['References']['Acquisition'] == captured['Evidence'], 'inventory changed capture identity'
            owner.update(inventory=acquired, export=exported)
        owners.append(owner)

    for direction in ('outgoing', 'incoming'):
        report = call(['refactor', fixtures[0][1], '--direction', direction])
        assert report['Census'] == captures[0]['Evidence'], 'refactor changed capture identity'
        assert report['Direction'] == direction
    return owners
