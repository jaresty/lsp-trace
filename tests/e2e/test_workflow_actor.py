"""Invocation identity regression; real CLI replay is covered by workflow_cli.py."""
import base64
from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import runpy
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch
from uuid import UUID


class ActorIdentityTests(unittest.TestCase):
    def test_reused_pid_keeps_distinct_invocations_and_consistent_identity(self):
        actor_path = Path(__file__).with_name('workflow_actor.py')
        fixtures = [UUID('11111111-1111-4111-8111-111111111111'),
                    UUID('22222222-2222-4222-8222-222222222222')]
        completed, observed = {}, []
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / 'fixture-binary'
            binary.touch()
            for revision, variant in enumerate(('reject', 'valid'), 7):
                task = {'ID': 'group-task', 'Kind': 'group-review', 'Revision': revision}
                acquisition = []

                def command(argv, *, stdin=None, check=False):
                    self.assertTrue(check)
                    if '--worker' in argv:
                        worker = argv[argv.index('--worker') + 1]
                        request = argv[argv.index('--request') + 1]
                        acquisition.append((worker, request))
                        result = completed.get(request, {
                            'Disposition': 'assignment',
                            'Assignment': {'ID': 'assignment-' + str(revision), 'Task': task}})
                    elif json.loads(stdin).get('Grouping'):
                        proposal = {'Groups': [], 'Uncertainty': 'Controlled acceptance example'}
                        result = {'Grouping': {'Task': task, 'Unassigned': [], 'Candidate': {
                            'ID': 'candidate-' + str(revision), 'Author': 'different-author',
                            'Description': base64.b64encode(json.dumps(proposal).encode()).decode()}},
                            'Coverage': {'Pending': 0, 'Reviewed': 0}}
                    else:
                        self.assertEqual(json.loads(stdin), {'Index': {'Size': 1, 'After': ''}})
                        result = {'Index': [], 'Page': {'Total': 0, 'Revision': revision, 'Next': ''}}
                    return SimpleNamespace(stdout=json.dumps(result))

                recorder = SimpleNamespace(directory=Path(tmp), run=command)
                argv = [str(actor_path), str(binary), tmp, 'run', json.dumps(task),
                        'group-reviewer', variant]
                output = io.StringIO()
                with patch.dict(os.environ, MINIMAL_CLI_BINARY=str(binary), MINIMAL_EVIDENCE_DIR=tmp), \
                        patch.object(sys, 'argv', argv), patch('os.getpid', return_value=4708), \
                        patch('uuid.uuid4', return_value=fixtures[revision - 7]) as fresh, \
                        patch('workflow_receipts.ChildRecorder', return_value=recorder), \
                        redirect_stdout(output):
                    runpy.run_path(str(actor_path), run_name='__main__')
                result = json.loads(output.getvalue())
                evidence, answer = result['Evidence'], result['Answer']
                observed.append((acquisition, evidence['Actor'], evidence['Request'],
                                 answer['Actor'], fresh.call_count))
                # Model a completed request, so PID-derived identity reproduces
                # the stale-completed acquisition failure on the second invocation.
                completed[evidence['Request']] = {'Disposition': 'completed',
                    'Assignment': {'ID': answer['Assignment'], 'Task': task}}
            expected = ['controlled-group-reviewer-' + fixture.hex for fixture in fixtures]
            self.assertEqual(observed, [([(identity, identity)], identity, identity, identity, 1)
                                        for identity in expected])


if __name__ == '__main__':
    unittest.main()
