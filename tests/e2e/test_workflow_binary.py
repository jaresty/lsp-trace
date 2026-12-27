import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest

from workflow_binary import fresh_build, resolve_binary


class BinaryContractTests(unittest.TestCase):
    def test_toolchain_suffix_not_platform_switch(self):
        with tempfile.TemporaryDirectory() as folder:
            for suffix in ('', '.exe', '.toolchain-suffix'):
                def query(args, **kwargs):
                    self.assertEqual(args, ['go', 'env', '-json', 'GOEXE', 'GOOS', 'GOARCH', 'GOHOSTOS', 'GOHOSTARCH'])
                    return SimpleNamespace(stdout=json.dumps(dict(GOEXE=suffix, GOOS='host-os', GOARCH='host-arch', GOHOSTOS='host-os', GOHOSTARCH='host-arch')))
                self.assertEqual(resolve_binary(folder, {}, query=query), Path(folder).resolve() / 'evidence' / ('lsp-trace' + suffix))

    def test_explicit_absolute_binary_needs_no_path_or_query(self):
        with tempfile.TemporaryDirectory() as folder:
            binary = Path(folder).resolve() / 'runner-output'
            def query(*args, **kwargs):
                self.fail('offline explicit-path handoff must not query toolchain')
            self.assertEqual(resolve_binary(folder, {'PATH': '', 'MINIMAL_CLI_BINARY': str(binary)}, query=query), binary)
            with self.assertRaises(ValueError):
                resolve_binary(folder, {'MINIMAL_CLI_BINARY': 'relative'})

    def test_cross_compile_is_not_native(self):
        def query(*args, **kwargs):
            return SimpleNamespace(stdout=json.dumps(dict(GOEXE='.exe', GOOS='target', GOARCH='a', GOHOSTOS='host', GOHOSTARCH='a')))
        with self.assertRaisesRegex(ValueError, 'cross-compilation'):
            resolve_binary('.', {}, query=query)

    def test_invalid_suffix_and_override_cannot_redirect_runner_build(self):
        for suffix in ('/bad', '\\bad'):
            def query(*args, **kwargs):
                return SimpleNamespace(stdout=json.dumps(dict(GOEXE=suffix, GOOS='host', GOARCH='a', GOHOSTOS='host', GOHOSTARCH='a')))
            with self.assertRaisesRegex(ValueError, 'suffix'):
                resolve_binary('.', {}, query=query)
        def query(*args, **kwargs):
            return SimpleNamespace(stdout=json.dumps(dict(GOEXE='.exe', GOOS='host', GOARCH='a', GOHOSTOS='host', GOHOSTARCH='a')))
        self.assertEqual(resolve_binary('.', {'MINIMAL_CLI_BINARY': '/untrusted'}, allow_override=False, query=query),
                         Path('.').resolve() / 'evidence' / 'lsp-trace.exe')

    def test_failed_build_cannot_reuse_stale_binary(self):
        with tempfile.TemporaryDirectory() as folder:
            binary = Path(folder) / 'selected'
            binary.write_bytes(b'stale')
            def fail(target):
                self.assertFalse(target.exists())
                raise RuntimeError('controlled build failure')
            with self.assertRaisesRegex(RuntimeError, 'controlled build failure'):
                fresh_build(binary, fail)
            self.assertFalse(binary.exists())
            fresh_build(binary, lambda target: target.write_bytes(b'fresh'))
            self.assertEqual(binary.read_bytes(), b'fresh')
            with self.assertRaisesRegex(RuntimeError, 'did not produce'):
                fresh_build(binary, lambda target: None)
            self.assertFalse(binary.exists())


if __name__ == '__main__':
    unittest.main()
