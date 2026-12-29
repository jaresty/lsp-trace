"""Tiny fixture owner startup; injected call keeps ChildRecorder as receipt owner."""


def initialize_owners(call, fixtures, config, store_config, env):
    """Capture each (source, census, structure, inventory), then continue offline.

    No subprocess runner, fallback capture, compatibility reader or receipt store
    lives here. Returned inventory views retain the actor workflow's Run/Coverage
    meaning; census manifests remain separate identities.
    """
    captures = []
    for source, census, _, _ in fixtures:
        captured = call(['census', source, census])
        assert captured['Status'] == 'ready' and captured['Evidence']
        captures.append(captured)

    config.write_text(store_config)
    for source, _, _, _ in fixtures:
        source.rename(source.with_name(source.name + '-unavailable'))
    env['PATH'] = ''

    owners = []
    for (_, census, structure, inventory), captured in zip(fixtures, captures):
        derived = call(['structure', 'derive', census, structure])
        assert derived['Census'] == captured['Evidence'], 'structure changed census identity'
        acquired = call(['inventory', 'start', census, inventory, '--structure', structure])
        assert acquired['Status'] == 'ready' and acquired['Run']
        exported = call(['inventory', 'read', inventory, '{"Export":{}}'])
        assert exported['Run'] == acquired['Run'], 'export changed inventory run'
        assert exported['References']['Acquisition'] == captured['Evidence'], 'inventory changed census identity'
        owners.append({'census': captured, 'structure': derived,
                       'inventory': acquired, 'export': exported})

    # Directional reports use the primary SAME retained census, never recapture.
    _, census, structure, _ = fixtures[0]
    for direction in ('outgoing', 'incoming'):
        report = call(['refactor', census, '--direction', direction, '--structure', structure])
        assert report['Census'] == captures[0]['Evidence'], 'refactor changed census identity'
        assert report['Direction'] == direction
    return owners
