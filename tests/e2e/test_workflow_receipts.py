"""Offline receipt contracts, not an alternate implementation of the e2e workflow."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from workflow_receipts import ChildRecorder, evidence_directory


class ReceiptTests(unittest.TestCase):
    def test_direct_runs_are_unique_and_explicit_paths_absolute(self):
        with tempfile.TemporaryDirectory() as tmp:
            first = evidence_directory(tmp, {})
            second = evidence_directory(tmp, {})
            self.assertNotEqual(first, second)
            self.assertTrue(first.is_absolute())
            self.assertEqual(evidence_directory(tmp, {'MINIMAL_EVIDENCE_DIR': str(first)}), first)
            with self.assertRaises(ValueError):
                evidence_directory(tmp, {'MINIMAL_EVIDENCE_DIR': 'relative'})

    def test_bytes_and_expected_failure_are_recorded_before_raise(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = ChildRecorder(tmp, 'test')
            argv = [sys.executable, '-c',
                    'import sys; sys.stdout.buffer.write(sys.stdin.buffer.read()); '
                    'sys.stderr.buffer.write(bytes([255,10])); raise SystemExit(7)']
            with self.assertRaises(subprocess.CalledProcessError):
                recorder.run(argv, stdin='exact input\n', check=True)
            stem = recorder.directory / '001'
            self.assertEqual(stem.with_suffix('.stdout').read_bytes(), b'exact input\n')
            self.assertEqual(stem.with_suffix('.stderr').read_bytes(), bytes([255,10]))
            self.assertEqual(stem.with_suffix('.stdin').read_bytes(), b'exact input\n')
            self.assertEqual(json.loads(stem.with_suffix('.json').read_text())['returncode'], 7)

    def test_nested_process_owns_its_own_child_receipts_with_empty_path(self):
        with tempfile.TemporaryDirectory() as tmp:
            recorder = ChildRecorder(tmp, 'outer')
            env = os.environ.copy()
            env['PATH'] = ''
            # An actual child imports the same helper and records its own child.
            code = ('from workflow_receipts import ChildRecorder; import sys; '
                    'r=ChildRecorder(sys.argv[1], "inner"); '
                    'p=r.run([sys.executable,"-c","import sys; sys.stdout.buffer.write(bytes([49,50,51,10]))"]); '
                    'sys.stdout.buffer.write(p.stdout.encode())')
            result = recorder.run([sys.executable, '-c', code, tmp], env=env,
                                  cwd=Path(__file__).parent, check=True)
            self.assertEqual(result.stdout, '123\n')
            inner = list(Path(tmp).glob('inner-*/001.stdout'))
            self.assertEqual(len(inner), 1)
            self.assertEqual(inner[0].read_bytes(), b'123\n')
            self.assertEqual((recorder.directory / '001.stdout').read_bytes(), b'123\n')


if __name__ == '__main__':
    unittest.main()
