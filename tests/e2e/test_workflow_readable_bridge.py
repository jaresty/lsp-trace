"""Mocked qualification build boundary; shared native resolver, no second codec."""
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import workflow_binary
import workflow_readable as readable


class ReadableBridgeBuild(unittest.TestCase):
    def test_offline_fresh_override_suffix_and_empty_path_handoff(self):
        offline = dict(GOENV='off', GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local',
                       GOWORK='off', GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly')
        for suffix in ('', '.exe', '.toolchain-suffix'):
            with self.subTest(suffix=suffix), tempfile.TemporaryDirectory() as folder:
                root = Path(folder).resolve()
                stale = root / 'inherited'
                stale.write_bytes(b'stale override')
                target = root / ('readable-tests-lsp-trace' + suffix)
                target.write_bytes(b'stale selected')
                env = dict.fromkeys(offline, 'hostile')
                env.update(PATH='native-tools', GOOS='host', GOARCH='arch', GORACE='hostile',
                           MINIMAL_READABLE_BRIDGE=str(stale), MINIMAL_CLI_BINARY=str(stale))
                calls = []

                def query(args, **kwargs):
                    calls.append('query')
                    self.assertEqual({k: kwargs['env'].get(k) for k in offline}, offline)
                    self.assertNotIn('GORACE', kwargs['env'])
                    self.assertEqual((kwargs['env']['GOOS'], kwargs['env']['GOARCH']), ('host', 'arch'))
                    self.assertEqual(kwargs['env']['PATH'], 'native-tools')
                    return SimpleNamespace(stdout=json.dumps(dict(GOEXE=suffix, GOOS='host', GOARCH='arch', GOHOSTOS='host', GOHOSTARCH='arch')))

                def resolve(root, env, **kwargs):
                    self.assertFalse(kwargs['allow_override'])
                    return workflow_binary.resolve_binary(root, env, query=query, **kwargs)

                def run(args, **kwargs):
                    if args[0] == 'go':
                        calls.append('build')
                        self.assertEqual(args, ['go', 'test', '-c', '-o', str(target), './internal/inventoryconsumer'])
                        self.assertFalse(target.exists())
                        self.assertEqual({k: kwargs['env'].get(k) for k in offline}, offline)
                        self.assertNotIn('GORACE', kwargs['env'])
                        target.write_bytes(b'fresh')
                    else:
                        calls.append('codec')
                        self.assertEqual(args[0], str(target))
                        self.assertEqual(kwargs['env']['PATH'], '')
                        self.assertEqual(Path(kwargs['env']['MINIMAL_CODEC_INPUT']).read_bytes(), b'raw')
                        Path(kwargs['env']['MINIMAL_CODEC_OUTPUT']).write_bytes(b'exact-result')
                    return SimpleNamespace(returncode=0)

                with patch.object(readable, 'resolve_binary', side_effect=resolve), patch.object(readable.subprocess, 'run', side_effect=run):
                    self.assertEqual(readable.prepare_bridge(root, root, env), target)
                    self.assertEqual(env['MINIMAL_READABLE_BRIDGE'], str(target))
                    env['PATH'] = ''
                    self.assertEqual(readable.codec_bytes(b'raw', env=env), b'exact-result')
                self.assertEqual(calls, ['query', 'build', 'codec'])
                self.assertEqual(stale.read_bytes(), b'stale override')

    def test_inherited_override_cannot_bypass_native_rejection(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder).resolve()
            stale = root / 'stale'
            stale.write_bytes(b'stale')
            env = dict(MINIMAL_READABLE_BRIDGE=str(stale), GOOS='other', GOARCH='arch')
            def query(args, **kwargs):
                self.assertEqual(kwargs['env']['GOOS'], 'other')
                return SimpleNamespace(stdout=json.dumps(dict(GOEXE='.exe', GOOS='other', GOARCH='arch', GOHOSTOS='host', GOHOSTARCH='arch')))
            def resolve(root, env, **kwargs):
                return workflow_binary.resolve_binary(root, env, query=query, **kwargs)
            with patch.object(readable, 'resolve_binary', side_effect=resolve), patch.object(readable.subprocess, 'run') as build:
                with self.assertRaisesRegex(ValueError, 'cross-compilation'):
                    readable.prepare_bridge(root, root, env)
                build.assert_not_called()
            self.assertNotIn('MINIMAL_READABLE_BRIDGE', env)


if __name__ == '__main__':
    unittest.main()
