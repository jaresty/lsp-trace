"""Test-harness bridge to the native Go codec; no Python representation decoder."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
from workflow_binary import fresh_build, resolve_binary

FORMAT = 'lsp-trace.readable-json.v2'


class CodecError(subprocess.CalledProcessError):
    """Keep subprocess compatibility while surfacing captured native diagnostics."""

    def __str__(self):
        def text(value):
            return value.decode('utf-8', errors='replace') if isinstance(value, bytes) else (value or '')
        return f'{super().__str__()}\nstdout:\n{text(self.stdout)}\nstderr:\n{text(self.stderr)}'


def prepare_bridge(root, evidence, env):
    """Fresh qualification build before PATH removal; actors only call codec_bytes."""
    # Never admit an inherited test binary as evidence for this checkout. Clear
    # it before native validation too, so failure cannot hand off a stale path.
    env.pop('MINIMAL_READABLE_BRIDGE', None)
    env.pop('GORACE', None)
    env.update(GOENV='off', GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local',
               GOWORK='off', GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly')
    # Keep GOOS/GOARCH: the shared resolver must reject a cross-target request.
    native = resolve_binary(root, env, allow_override=False)
    target = Path(evidence).resolve() / ('readable-tests-' + native.name)
    fresh_build(target, lambda target: subprocess.run(
        ['go', 'test', '-c', '-o', str(target), './internal/inventoryconsumer'],
        cwd=root, env=env, check=True, capture_output=True))
    env['MINIMAL_READABLE_BRIDGE'] = str(target)
    return target


def codec_bytes(raw, operation='restore', env=None):
    env = dict(os.environ if env is None else env)
    target = Path(env.get('MINIMAL_READABLE_BRIDGE', ''))
    if not target.is_absolute() or not target.is_file():
        raise ValueError('prepare native readable codec test bridge before offline continuation')
    with tempfile.TemporaryDirectory(prefix='inventory-codec-consumer-') as temporary:
        input_path, output_path = Path(temporary) / 'input', Path(temporary) / 'output'
        input_path.write_bytes(raw)
        env.update(MINIMAL_CODEC_INPUT=str(input_path), MINIMAL_CODEC_OUTPUT=str(output_path),
                   MINIMAL_CODEC_OPERATION=operation)
        try:
            subprocess.run([str(target), '-test.run=^TestConsumerCodecBridge$', '-test.count=1'],
                           env=env, check=True, capture_output=True)
        except subprocess.CalledProcessError as error:
            raise CodecError(error.returncode, error.cmd, output=error.stdout,
                             stderr=error.stderr) from error
        return output_path.read_bytes()


def native_json(raw, restore=None):
    """Restore current metadata; already-native/historical fixtures stay unchanged."""
    value = json.loads(raw)
    if isinstance(value, dict) and 'format' in value:
        if value['format'] != FORMAT:
            raise ValueError('unknown readable representation')
        value = json.loads((restore or codec_bytes)(raw))
    return value
