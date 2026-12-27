#!/usr/bin/env python3
"""Live, external-CLI acceptance on a disposable two-function workspace only."""
from pathlib import Path
import json
import os
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
BINARY = ROOT / 'evidence' / 'lsp-trace'
GOPLS = os.environ.get('MINIMAL_LIVE_GOPLS', '')
if not GOPLS or not Path(GOPLS).is_absolute():
    raise SystemExit('set MINIMAL_LIVE_GOPLS to the installed absolute executable')
env = os.environ.copy()
env.pop('GORACE', None)
env.update(GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOWORK='off',
           GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly')
log = []
try:
    with tempfile.TemporaryDirectory(prefix='lsp-minimal-live-') as temporary:
        base = Path(temporary).resolve()
        source, store, configdir = base / 'source', base / 'store', base / 'config' / 'lsp-trace'
        for path in (source, store, configdir):
            path.mkdir(parents=True)
        (source / 'go.mod').write_text('module example.invalid/tiny\n\ngo 1.27.4\n')
        (source / 'tiny.go').write_text('package tiny\nfunc Caller() int { return Callee() }\nfunc Callee() int { return 7 }\n')
        env.update(XDG_CONFIG_HOME=str(configdir.parent), GOPLSCACHE=str(base / 'gopls-cache'))
        config = configdir / 'config.toml'
        store_config = 'artifact_store = ' + json.dumps(str(store)) + '\n'
        config.write_text(store_config + 'default_profile = "go"\n[profiles.go]\ncommand = ' + json.dumps(GOPLS) + '\n')
        destination = base / 'inventory'

        def call(args, success=True):
            result = subprocess.run([str(BINARY), *map(str, args)], cwd=base, env=env,
                                    text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            log.append('$ lsp-trace ' + ' '.join(map(str, args)))
            log.append('exit=' + str(result.returncode))
            if result.stderr:
                log.append(result.stderr.rstrip())
            if (result.returncode == 0) != success:
                raise AssertionError('unexpected CLI outcome: ' + result.stdout + result.stderr)
            return json.loads(result.stdout) if success else None

        acquired = call(['census', source, destination])
        assert acquired['Status'] == 'ready' and acquired['Coverage']['EvidenceRecords'] >= 2
        assert not (destination / 'inventory.json.inventory-writer').exists()
        log.append('PASS external CLI real census ready: ' + acquired['Run'])
        config.write_text(store_config)
        source.rename(base / 'source-unavailable')
        env['PATH'] = ''
        metadata = call(['inventory', 'read', destination])
        assert metadata['Run'] == acquired['Run'] and 'DEFERRED' in metadata['ReferenceValidation']
        export = call(['inventory', 'read', destination, '{"Export":{}}'])
        assert 'GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED' in export['ReferenceValidation']
        assert export['References']['ContentValidation'] == 'DEFERRED_NOT_READ'
        log.append('PASS external CLI offline global replay; source unavailable, provider config removed, PATH empty')
        acquisition = store / ('inventory-provider-' + export['References']['Acquisition']['ID'] + '.json')
        raw = acquisition.read_bytes()
        acquisition.unlink()
        call(['inventory', 'read', destination], False)
        acquisition.write_bytes(b'x' * len(raw))
        call(['inventory', 'read', destination], False)
        acquisition.write_bytes(raw)
        global_object = store / export['ReferenceGlobalDependencies'][0]['Digest'].removeprefix('sha256:')
        raw = global_object.read_bytes()
        global_object.unlink()
        call(['inventory', 'read', destination])  # metadata makes no global-object promise
        call(['inventory', 'read', destination, '{"Export":{}}'], False)
        global_object.write_bytes(b'x' * len(raw))
        call(['inventory', 'read', destination, '{"Export":{}}'], False)
        global_object.write_bytes(raw)
        call(['inventory', 'read', destination, '{"Export":{}}'])
        log.append('PASS external CLI missing/corrupt metadata and global-object controls; restored replay passed')
except BaseException as failure:
    log.append('FAIL ' + repr(failure))
    raise
finally:
    (ROOT / 'evidence' / 'workflow-cli.txt').write_text('\n'.join(log) + '\n')
    print('\n'.join(log))
