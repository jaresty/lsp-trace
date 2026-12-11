"""Run the real scanner against an isolated worktree with one mutation at a time."""
from pathlib import Path
import runpy
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
GUARD = runpy.run_path(str(ROOT / 'scripts/check-no-ps.py'))
UTILITY = 'p' + 's'


class Policy(unittest.TestCase):
    def test_worktree(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            subprocess.run(['git', 'init', '-q', directory], check=True)
            for path in GUARD['FROZEN']:
                (root / path).parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(ROOT / path, root / path)
            check = GUARD['check']
            self.assertEqual(check(root), [])
            for name, source in [
                ('cmd.go', 'exec.Command("{}", "-axo")'),
                ('lookup.go', 'exec.LookPath("{}")'),
                ('identity.py', 'file_id("/bin/{}")'),
                ('run.sh', '#!/bin/sh\n{} -ef'),
                ('Makefile', 'all:\n\t@command -v {}'),
                ('.github/workflows/ci.yml', '  - run: /bin/{} -ef'),
                ('qualification/program-c/new.py', 'subprocess.run(["{}"])'),
            ]:
                with self.subTest(name=name):
                    file = root / name
                    file.parent.mkdir(parents=True, exist_ok=True)
                    file.write_text(source.format(UTILITY))
                    self.assertEqual(len(check(root)), 1, name)
                    self.assertIn(name, check(root)[0])
                    file.unlink()
            (root / 'ordinary.go').write_text('if ps := cmd.ProcessState; ps != nil {}')
            self.assertEqual(check(root), [])
            for path in GUARD['FROZEN']:
                with self.subTest(pin=path):
                    file = root / path
                    original = file.read_bytes()
                    file.write_bytes(original + b'\n')
                    self.assertIn(str(path), check(root)[0])
                    file.write_bytes(original)


if __name__ == '__main__':
    unittest.main()
