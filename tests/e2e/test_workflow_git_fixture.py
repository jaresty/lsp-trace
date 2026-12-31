"""Real read-only local files; these tests do not qualify a Windows runner."""
import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest.mock import patch
import zlib

from workflow_git_fixture import damaged_loose_object


class LooseObjectFixture(unittest.TestCase):
    def assert_mode(self, path, expected):
        actual = stat.S_IMODE(path.stat().st_mode)
        if os.name == 'nt':
            self.assertEqual(actual & stat.S_IWRITE, expected & stat.S_IWRITE)
        else:
            self.assertEqual(actual, expected)

    def exercise(self, corrupt, *, assertion=False, mutation_failure=False):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / 'owned-blob'
            original = zlib.compress(b'blob 7\0fixture')
            path.write_bytes(original)
            path.chmod(stat.S_IRUSR | stat.S_IRGRP)
            mode = stat.S_IMODE(path.stat().st_mode)
            self.assertFalse(mode & stat.S_IWRITE)
            error = PermissionError('injected partial mutation') if mutation_failure else AssertionError('body failure')
            method = 'write_bytes' if corrupt else 'unlink'
            operation = getattr(Path, method)
            attempted = False

            def fail_once(target, *args, **kwargs):
                nonlocal attempted
                if target == path and not attempted:
                    attempted = True
                    self.assertTrue(target.stat().st_mode & stat.S_IWRITE)
                    # The real mutation happens first: cleanup must repair it.
                    operation(target, *args, **kwargs)
                    raise error
                return operation(target, *args, **kwargs)

            def run():
                with damaged_loose_object(path, corrupt=corrupt):
                    self.assertFalse(mutation_failure, 'failed mutation entered body')
                    if corrupt:
                        self.assertEqual(path.read_bytes(), b'x' * len(original))
                        self.assertTrue(path.stat().st_mode & stat.S_IWRITE)
                    else:
                        self.assertFalse(path.exists())
                    if assertion:
                        raise error

            try:
                if mutation_failure:
                    with patch.object(Path, method, fail_once):
                        with self.assertRaises(PermissionError) as caught:
                            run()
                    self.assertTrue(attempted)
                    self.assertIs(caught.exception, error)
                elif assertion:
                    with self.assertRaises(AssertionError) as caught:
                        run()
                    self.assertIs(caught.exception, error)
                else:
                    run()
                self.assertEqual(path.read_bytes(), original)
                self.assertEqual(zlib.decompress(path.read_bytes()), b'blob 7\0fixture')
                self.assert_mode(path, mode)
            finally:
                if path.exists():
                    path.chmod(mode | stat.S_IWRITE)

    def test_missing_restores_bytes_and_mode(self):
        self.exercise(False)

    def test_corrupt_restores_bytes_and_mode(self):
        self.exercise(True)

    def test_missing_restores_after_assertion(self):
        self.exercise(False, assertion=True)

    def test_corrupt_restores_after_assertion(self):
        self.exercise(True, assertion=True)

    def test_missing_restores_after_failed_mutation(self):
        self.exercise(False, mutation_failure=True)

    def test_corrupt_restores_after_failed_mutation(self):
        self.exercise(True, mutation_failure=True)


if __name__ == '__main__':
    unittest.main()
