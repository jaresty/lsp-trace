"""Per-process raw child receipts; a parent never claims to capture grandchildren."""
import json
import os
from pathlib import Path
import subprocess
import tempfile


def evidence_directory(root, env):
    explicit = env.get('MINIMAL_EVIDENCE_DIR')
    if explicit:
        directory = Path(explicit)
        if not directory.is_absolute():
            raise ValueError('MINIMAL_EVIDENCE_DIR must be absolute')
        directory.mkdir(parents=True, exist_ok=True)
    else:
        parent = Path(root) / 'evidence' / 'native'
        parent.mkdir(parents=True, exist_ok=True)
        directory = Path(tempfile.mkdtemp(prefix='workflow-', dir=parent))
    return directory


class ChildRecorder:
    def __init__(self, directory, role):
        self.directory = Path(tempfile.mkdtemp(prefix=role + '-', dir=directory))
        self.sequence = 0

    def run(self, argv, *, env=None, cwd=None, stdin=None, check=False, expected_success=True):
        self.sequence += 1
        stem = self.directory / ('%03d' % self.sequence)
        metadata = {'argv': list(map(str, argv)), 'cwd': str(cwd or Path.cwd()),
                    'pid': os.getpid(), 'version': 1,
                    'expected_success': expected_success, 'stdin_present': stdin is not None}
        if type(expected_success) is not bool:
            raise ValueError('expected_success must be boolean')
        if stdin is not None:
            stem.with_suffix('.stdin').write_bytes(stdin.encode('utf-8'))
        try:
            result = subprocess.run(argv, env=env, cwd=cwd,
                                    input=None if stdin is None else stdin.encode('utf-8'),
                                    stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            metadata['returncode'] = result.returncode
            stem.with_suffix('.stdout').write_bytes(result.stdout)
            stem.with_suffix('.stderr').write_bytes(result.stderr)
            if check:
                result.check_returncode()
            return subprocess.CompletedProcess(result.args, result.returncode,
                                               result.stdout.decode('utf-8'),
                                               result.stderr.decode('utf-8'))
        except BaseException as error:
            metadata['error'] = repr(error)
            raise
        finally:
            stem.with_suffix('.json').write_text(json.dumps(metadata, indent=2), encoding='utf-8')
