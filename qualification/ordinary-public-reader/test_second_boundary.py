"""Offline fault controls. Run with the same isolated Go environment as single-profile.sh.
Only the qualification binary built in the private scratch directory is altered.
"""
import contextlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import test_single_profile as fixture


class SecondBoundary(unittest.TestCase):
    def test_real_commit_edges(self):
        root = Path(__file__).resolve().parents[2]
        source = root / 'internal/applicationinventory/durable_preparer_input.go'
        anchor = '\tif _, e = s.change(ctx, b, h); e != nil {\n\t\treturn publication.StoredObject{}, e\n\t}\n'
        stop = '\tif mixed && g.Batch == 1 { return publication.StoredObject{}, ErrDurableInventory }\n'
        seal = root / 'internal/applicationinventory/durable_mixed_describe.go'
        prep_claim = '\tproof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, b)'
        # Runtime condition keeps the real success path compilable and unchanged on other batches.
        seal_stop = '\tif h.Sequence == 2 { return DurableTask{}, ErrDurableInventory }\n'
        final_seal = '\tif _, err = s.change(ctx, claimed, h); err != nil {\n\t\treturn DurableTask{}, err\n\t}\n'
        self.assertEqual(os.environ['GOPROXY'], 'off')
        self.assertEqual(os.environ['GOTOOLCHAIN'], 'local')
        self.assertEqual(os.environ['GOSUMDB'], 'off')
        self.assertEqual(os.environ['GOENV'], 'off')
        self.assertIn('-mod=readonly', os.environ['GOFLAGS'].split())
        for name in ('HOME', 'TMPDIR'):
            info = Path(os.environ[name]).stat()
            self.assertEqual((info.st_uid, info.st_mode & 0o777), (os.getuid(), 0o700))
        self.assertEqual(subprocess.check_output(['go', 'env', 'GOVERSION', 'GOTELEMETRY'], cwd=root).splitlines(),
                         [b'go1.27.4', b'off'])
        before = '\t\tg.CallerBytes = policy.CallerBytes + policy.ReaderBytes\n'
        after = '\t\tdeadline := time.Unix(0, g.Deadline)\n'
        refuse = '\t\tif mixed && g.Batch == 1 { return ErrDurableInventory }\n'
        cases = [(source, before, refuse+before, 'claim-committed', 1),
                 (source, after, refuse+after, 'claim-committed', 1),
                 (source, prep_claim, stop+prep_claim, 'retained-committed', 1),
                 (source, anchor, stop+anchor, 'claim-committed', 1),
                 (source, anchor, anchor+stop, 'admission-committed', 2),
                 (seal, '\tlast := h.Input\n', seal_stop+'\tlast := h.Input\n', 'seal-claimed', 2),
                 (seal, final_seal, final_seal+seal_stop, 'seal-committed', 2)]
        for path, old, new, boundary, count in cases:
            expected_debit = 'charged' if old in (after, anchor) and boundary == 'claim-committed' else 'unavailable'
            with self.subTest(boundary=boundary, debit=expected_debit), tempfile.TemporaryDirectory(dir=os.environ['TMPDIR']) as scratch:
                work = Path(scratch)
                (work/'tmp').mkdir(mode=0o700)
                replacement = work/'replacement.go'
                original = path.read_text()
                self.assertEqual(original.count(old), 1, 'fault site must remain unique')
                replacement.write_text(original.replace(old, new))
                overlay = work/'overlay.json'
                overlay.write_text(json.dumps({'Replace': {str(path): str(replacement)}}))
                subprocess.run(['go', 'build', '-overlay='+str(overlay), '-o', str(work/'reader'), './cmd/lsp-trace'], cwd=root, check=True, timeout=120)
                log = io.StringIO()
                def classify(prior, post, attempted):
                    for unrelated in ({}, dict(post, RunID='foreign'), dict(post, Store='foreign')):
                        self.assertEqual(real_boundary(prior, unrelated, attempted), 'unknown')
                    self.assertEqual(real_boundary(prior, post, attempted[:-1]), 'unknown')
                    if old == before:
                        self.assertNotIn('CallerBytes', post['RetainedInput'])
                    elif old == after:
                        value = post['RetainedInput']['CallerBytes']
                        self.assertIs(type(value), int)
                        self.assertGreater(value, 0)
                    return real_boundary(prior, post, attempted)
                real_boundary = fixture.second_mixed_boundary
                with patch.dict(os.environ, RUN=scratch), contextlib.redirect_stderr(log), \
                        patch.object(fixture, 'second_mixed_boundary', side_effect=classify) as observed:
                    with self.assertRaisesRegex(AssertionError, 'REFUSED_OR_UNCERTAIN'):
                        fixture.SingleProfile().qualify_mixed(True)
                observed.assert_called_once()
                lines = log.getvalue().splitlines()
                self.assertEqual(len(lines), 1)
                self.assertTrue(lines[0].startswith('mixed-acquire ordinal=1 role=typescript '))
                self.assertIn(f'post_admissions={count}', lines[0].split())
                self.assertIn('second_boundary='+boundary, lines[0].split())
                self.assertIn('caller_debit='+expected_debit, lines[0].split())
                if boundary == 'claim-committed' and old == anchor:
                    # Fresh run, no command replay. A closed diagnostic sink cannot
                    # displace the exact refusal already raised by this child.
                    again = work/'separate'; again.mkdir(mode=0o700)
                    (again/'reader').symlink_to(work/'reader'); (again/'tmp').mkdir(mode=0o700)
                    closed = io.StringIO(); closed.close()
                    with patch.dict(os.environ, RUN=str(again)), contextlib.redirect_stderr(closed):
                        with self.assertRaisesRegex(AssertionError, 'REFUSED_OR_UNCERTAIN'):
                            fixture.SingleProfile().qualify_mixed(True)


if __name__ == '__main__':
    unittest.main()
