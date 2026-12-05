import base64
import hashlib
import json
import shutil
import os
import pathlib
import resource
import re
import signal
import stat
import subprocess
import sys
import unittest
import time

from describe_oracle import describe_input, verify_delivery


def mixed_role_evidence(case, role):
    # Presence is a file observation, not an outcome of the provider process.
    try:
        marker = 'present' if stat.S_ISREG((case/(role+'.launch')).lstat().st_mode) else 'unknown'
    except FileNotFoundError:
        marker = 'absent'
    except OSError:
        marker = 'unknown'
    methods = ('initialize', 'initialized', 'textDocument/didOpen', 'textDocument/documentSymbol',
               'textDocument/definition', 'textDocument/references', 'textDocument/prepareCallHierarchy',
               'callHierarchy/incomingCalls', 'callHierarchy/outgoingCalls', 'shutdown', 'exit')
    last = 'unavailable'
    try:
        fd = os.open(case/(role+'.wire'), os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
        with os.fdopen(fd, 'rb') as stream:
            if stat.S_ISREG(os.fstat(fd).st_mode):
                raw = stream.read(65537)
                if len(raw) > 65536:
                    last = 'unknown'
                else:
                    for line in raw.splitlines():
                        row = json.loads(line)
                        if not isinstance(row, dict):
                            last = 'unknown'; break
                        if 'method' in row:
                            last = row['method'] if row['method'] in methods else 'unknown'
    except (ValueError, RecursionError):
        last = 'unknown'
    except OSError:
        last = 'unavailable'
    return f'{role}={marker}/{last}'


def mixed_post_status(prior, reader, ws, env):
    # Only the advertised, exact read-only command. Never reconstruct a missing
    # operation or follow another operation returned by this diagnostic.
    import tempfile
    try:
        run, store = prior['RunID'], prior['Store']
        argv = prior['Operations']['status']
        if argv != ['lsp-trace', 'census', 'durable', 'status', run, '--store', store]:
            return {}
        cap = 1 << 20
        def limit_output():
            resource.setrlimit(resource.RLIMIT_FSIZE, (cap+1, cap+1))
        with tempfile.TemporaryFile(dir=env['TMPDIR']) as out:
            result = subprocess.run(argv, executable=reader, cwd=ws, env=env, timeout=5,
                                    stdin=subprocess.DEVNULL, stdout=out, stderr=subprocess.DEVNULL,
                                    preexec_fn=limit_output)
            if result.returncode or out.tell() > cap:
                return {}
            out.seek(0)
            post = json.load(out)
        if (isinstance(post, dict) and post.get('Schema') == 'lsp-trace.census-owner.v1'
                and post.get('RunID') == run and post.get('Store') == store):
            return post
    except (KeyError, TypeError, OSError, ValueError, RecursionError, subprocess.SubprocessError):
        pass  # Diagnostic failure must not displace the original acquire refusal.
    return {}


def mixed_status_fields(prior, post):
    def count(value, maximum):
        return value if type(value) is int and 0 <= value <= maximum else 'unknown'
    fields = []
    for label, state in [('prior', prior), ('post', post)]:
        acq = state.get('Acquisition')
        if not isinstance(acq, dict):
            acq = {}
        slot = ('absent' if acq and 'Slot' not in acq else
                'present' if isinstance(acq.get('Slot'), dict) else 'unknown')
        done = acq.get('Done')
        fields.extend([f"{label}_retained={count(acq.get('Retained'), 2)}", f'{label}_slot={slot}',
                       f"{label}_done={str(done).lower() if type(done) is bool else 'unknown'}",
                       f"{label}_admissions={count(state.get('Admissions'), 2)}"])
    a, b = (count(s.get('Packets'), 2**64-1) for s in (prior, post))
    delta = b-a if type(a) is int and type(b) is int and b >= a else 'unknown'
    return ' '.join([*fields, f'packet_delta={delta}', 'child_disposition=unavailable'])


def second_mixed_boundary(prior, post, attempted):
    # Only called for the failed second command in a fresh, single-writer fixture.
    # A reopened head can witness commits, never an in-memory eligibility decision.
    unknown = 'unknown'

    def hex_id(value):
        return type(value) is str and re.fullmatch('[0-9a-f]{64}', value) is not None

    def digest(value):
        return type(value) is str and value.startswith('sha256:') and hex_id(value[7:])

    def reference(obj, empty=False):
        if type(obj) is not dict or obj.keys() != {'ID', 'Bytes'} or type(obj['Bytes']) is not int:
            return False
        if empty:
            return obj['ID'] == '' and obj['Bytes'] == 0
        return hex_id(obj['ID']) and 0 < obj['Bytes'] <= 8 << 20

    try:
        run, store, head = (prior[k] for k in ('RunID', 'Store', 'Head'))
        if not hex_id(run) or type(store) is not str or not store or not digest(head) or not digest(post['Head']):
            return unknown
        cli = ['lsp-trace', 'census', 'durable']
        status_cmd = cli + ['status', run, '--store', store]
        if (prior['Schema'] != 'lsp-trace.census-owner.v1' or post['Schema'] != prior['Schema']
                or post['Head'] == head or post['RunID'] != run or post['Store'] != store
                or attempted != cli + ['acquire', run, head, '--store', store]
                or prior['Operations'] != {'acquire': attempted, 'status': status_cmd}
                or (prior['Phase'], prior['Status'], prior['Capability'], prior['TaskID']) !=
                   ('RetainedAcquisition', 'PARTIAL', 'RETAINED_PREFIX_CHECK_REQUIRED', '')
                or 'RetainedInput' in prior):
            return unknown
        a, b = prior['Acquisition'], post['Acquisition']
        if (type(prior['Admissions']) is not int or prior['Admissions'] != 1
                or type(a['Retained']) is not int or a['Retained'] != 1 or a['Done'] is not False
                or type(b['Retained']) is not int or b['Retained'] != 2 or b['Done'] is not True
                or any('Slot' in x or 'Inspection' in x or x['Unknown'] is not False
                       or type(x['Batches']) is not int or x['Batches'] != x['Retained']
                       or not reference(x['Prefix']) for x in (a, b))
                or not digest(a['Denominator']) or a['Denominator'] != b['Denominator']
                or a['Prefix']['ID'] == b['Prefix']['ID'] or type(post['Admissions']) is not int):
            return unknown
        phase, status, n = post['Phase'], post['Status'], post['Admissions']
        cap, task = post['Capability'], post['TaskID']
        ops = {'status': status_cmd}
        if (phase, status) == ('Describe', 'PENDING'):
            if not hex_id(task):
                return unknown
            ops['task'] = cli + ['task', run, task, '--store', store]
        elif task != '':
            return unknown
        if post['Operations'] != ops:
            return unknown
        unavailable = 'RETAINED_ACQUISITION_CONTINUATION_UNAVAILABLE'
        spent = 'SPENT_OR_IN_PROGRESS_NO_REPLAY'
        if 'RetainedInput' not in post:
            return ('retained-committed' if (n, phase, status, cap) ==
                    (1, 'RetainedAcquisition', 'PARTIAL', unavailable) else unknown)
        claim = post['RetainedInput']
        if (claim['RunID'] != run or claim['Mixed'] is not True or type(claim['Batch']) is not int
                or claim['Batch'] != 1 or not reference(claim['Prefix']) or claim['Prefix'] != b['Prefix']
                or claim['Denominator'] != b['Denominator'] or not reference(claim['Output'], empty=n == 1)):
            return unknown
        if n == 1 and (phase, status, cap) == ('RetainedPreparation', 'PARTIAL_UNCERTAIN', spent):
            return 'claim-committed'
        if n == 2:
            if (phase, status, cap) == ('RetainedPreparation', 'INPUT_ADMITTED', unavailable):
                return 'admission-committed'
            if (phase, status, cap) == ('Sealing', 'PARTIAL_UNCERTAIN', spent):
                return 'seal-claimed'
            if (phase, status, cap) == ('Describe', 'PENDING', 'ORDINARY_CALLER_DESCRIBE'):
                return 'seal-committed'
    except (KeyError, TypeError):
        pass
    return unknown


def second_mixed_fields(prior, post, attempted):
    boundary = second_mixed_boundary(prior, post, attempted)
    debit = 'unavailable'
    if boundary == 'claim-committed':
        # The CLI omits zero CallerBytes. Absence is not an observed zero.
        value = post['RetainedInput'].get('CallerBytes')
        if type(value) is int and 0 <= value < 1 << 64:
            debit = 'charged' if value else 'zero'
    return f' second_boundary={boundary} caller_debit={debit}'


def outcome_sink(tmp):
    # The parent retains the original fd; only the child maps it to slot 3.
    import tempfile
    f = None
    try:
        f = tempfile.TemporaryFile(dir=tmp)
        header = os.urandom(32)
        os.pwrite(f.fileno(), header, 0)
        st = os.fstat(f.fileno())
        proof = hashlib.sha256(header + st.st_dev.to_bytes(8, 'big') + st.st_ino.to_bytes(8, 'big')).hexdigest()
        return f, 'outcomes:' + proof
    except OSError:
        pass
    if f is not None:
        f.close()
    return None, ''


def outcome_handoff(sink):
    if sink is None:
        return {}
    fd = sink.fileno()
    if fd == 3:
        return {'pass_fds': (3,)}
    # Single-threaded fixture. In the fork only, replace fd 3 and remove the
    # source alias before exec. pass_fds preserves the remapped slot through
    # subprocess's close_fds sweep. The tagged reader validates and consumes it.
    def map_in_child():
        os.dup2(fd, 3, inheritable=True)
        os.close(fd)
    return {'pass_fds': (3, fd), 'preexec_fn': map_in_child}


def second_operation(record, prior, post, attempted, uri):
    try:
        run, head, store = (prior[k] for k in ('RunID', 'Head', 'Store'))
        a, b = prior['Acquisition'], post['Acquisition']
        slot = b['Slot']
        if not (prior['Schema'] == post['Schema'] == 'lsp-trace.census-owner.v1'
                and re.fullmatch('[0-9a-f]{64}', run) and post['RunID'] == run and post['Store'] == store
                and re.fullmatch('sha256:[0-9a-f]{64}', head) and post['Head'] != head
                and re.fullmatch('sha256:[0-9a-f]{64}', post['Head']) and store
                and prior['Operations']['acquire'] == attempted == ['lsp-trace','census','durable','acquire',run,head,'--store',store]
                and type(a['Retained']) is int and type(b['Retained']) is int and a['Retained'] == b['Retained'] == 1
                and a['Done'] is False and b['Done'] is False and 'Slot' not in a
                and slot['ParentHead'] == head and slot['URI'] == uri and slot['Disposition'] in ('CLAIMED','UNCERTAIN_SPENT')
                and re.fullmatch('sha256:[0-9a-f]{64}', a['Denominator']) and a['Denominator'] == b['Denominator'] == slot['Denominator']):
            return 'unknown'
        return {b'FF':'execute_failed', b'FS':'execute_failed', b'SF':'complete_failed', b'SS':'later_retention_failed'}.get(record, 'unknown')
    except (TypeError, KeyError):
        return 'unknown'


def verify_mixed_wire(expected, transcripts):
    # Expected roles originate in the trusted test configuration, not CLI outputs.
    actual = {role: [row for row in rows if 'document' in row]
              for role, rows in transcripts.items()}
    if actual != expected:
        raise AssertionError('mixed provider/document attribution mismatch')


class SingleProfile(unittest.TestCase):
    def test_mixed_wire_countermodels(self):
        go = {'document':'file:///w/a.go', 'language':'go'}
        ts = {'document':'file:///w/b.sample', 'language':'typescript'}
        expected = {'go':[go], 'typescript':[ts]}
        verify_mixed_wire(expected, {'go':[go], 'typescript':[ts]})
        for bad in ({'go':[ts], 'typescript':[go]}, {'go':[], 'typescript':[]},
                    {'go':[go,go], 'typescript':[ts]}):
            with self.assertRaisesRegex(AssertionError, '^mixed provider/document attribution mismatch$'):
                verify_mixed_wire(expected, bad)

    def test_named_effective_languages(self):
        root = pathlib.Path(os.environ['RUN']).resolve()
        cases = [('gopls', ids, [workspace], workspace == 'go')
                 for ids in (None, ['go']) for workspace in ('rust', 'go')]
        cases.append(('two-languages', ['go', 'rust'], ['go', 'rust'], True))
        for index, (name, ids, workspace_ids, compatible) in enumerate(cases):
            with self.subTest(name=name, trusted=ids, workspace=workspace_ids):
                case = root / f'effective-{index}'; case.mkdir()
                ws = case / 'workspace'; ws.mkdir(); pub = case / 'publication'; pub.mkdir(mode=0o700)
                source = ws / 'a.go'; source.write_text('func     A() { A(); }\n')
                cfg = case / 'home/.config/lsp-trace/config.toml'; cfg.parent.mkdir(parents=True)
                fixture = case / 'provider.py'; shutil.copyfile(pathlib.Path(__file__).with_name('stdio_fixture.py'), fixture)
                wire = case / 'wire.jsonl'; args = [str(fixture), 'fixture-only', str(wire)]
                cfg.write_text(f'[profiles.{name}]\ncommand="/usr/bin/python3"\nargs={json.dumps(args)}\n' +
                               ('' if ids is None else 'language_ids='+json.dumps(ids)+'\n'))
                (ws/'.lsp-trace.toml').write_text(f'[profiles.{name}]\nlanguage_ids={json.dumps(workspace_ids)}\n')
                def invoke(argv):
                    return subprocess.run(argv, executable=root/'reader', cwd=ws, timeout=45, capture_output=True,
                                          env={'HOME':str(case/'home'), 'TMPDIR':str(root/'tmp'), 'PATH':'/nonexistent'})
                start = invoke(['lsp-trace','census',str(ws),'--profile',name,'--publication-root',str(pub),
                                '--acquisition-batches','1','--acquisition-bytes','1073741824'])
                marker = fixture.with_suffix('.launch')
                self.assertFalse(marker.exists())
                if not compatible:
                    self.assertNotEqual(start.returncode, 0, 'incompatible effective IDs accepted')
                    self.assertEqual(list(pub.iterdir()), [])
                    continue
                self.assertEqual(start.returncode, 0, start.stderr[:2048])
                acquire = invoke(json.loads(start.stdout)['Operations']['acquire'])
                self.assertEqual(acquire.returncode, 0, acquire.stderr[:2048])
                self.assertEqual(marker.read_text().splitlines(), [json.dumps(args)])
                self.assertIn({'document':source.as_uri(), 'language':'go'},
                              [json.loads(line) for line in wire.read_text().splitlines()])

    def test_mixed_acquisition(self):
        self.qualify_mixed(False)

    def test_mixed_stale_acquire(self):
        self.qualify_mixed(False, check_stale=True)

    def test_mixed_acquisition_after_admission(self):
        self.qualify_mixed(True, acquisition_only=True)

    def test_mixed_describe(self):
        self.qualify_mixed(True)

    def test_outcome_handoff_occupied_slot(self):
        import tempfile
        with tempfile.TemporaryFile() as holder:
            # If the launcher already owns 3, leave it untouched; otherwise
            # holder occupies it for the test. The sink must use another fd.
            before = os.fstat(3)
            sink, _ = outcome_sink(None)
            self.assertIsNotNone(sink)
            with sink:
                self.assertNotEqual(sink.fileno(), 3)
                probe = ('import os,sys\n'
                         'try: os.fstat(int(sys.argv[1]))\n'
                         'except OSError: pass\n'
                         'else: sys.exit(1)\n'
                         'os.pwrite(3,b"FS",32)')
                subprocess.run([sys.executable, '-IBc', probe, str(sink.fileno())],
                               check=True, **outcome_handoff(sink))
                self.assertEqual(os.pread(sink.fileno(), 3, 32), b'FS')
                after = os.fstat(3)
                self.assertEqual((before.st_dev, before.st_ino, before.st_size),
                                 (after.st_dev, after.st_ino, after.st_size))

    def test_second_operation_projection(self):
        run, head, digest = '0'*64, 'sha256:'+'1'*64, 'sha256:'+'2'*64
        argv = ['lsp-trace','census','durable','acquire',run,head,'--store','/fixture']
        prior = dict(Schema='lsp-trace.census-owner.v1', RunID=run, Store='/fixture', Head=head,
                     Operations={'acquire':argv}, Acquisition=dict(Retained=1, Done=False, Denominator=digest))
        slot = dict(ParentHead=head, URI='file:///b.sample', Disposition='UNCERTAIN_SPENT', Denominator=digest)
        post = dict(prior, Head=digest, Acquisition=dict(prior['Acquisition'], Slot=slot))
        for record, label in [(b'FS','execute_failed'), (b'FF','execute_failed'), (b'SF','complete_failed'),
                              (b'SS','later_retention_failed'), (b'','unknown'), (b'SS!','unknown')]:
            self.assertEqual(second_operation(record, prior, post, argv, slot['URI']), label)
        for wrong in [{}, dict(post, RunID='3'*64), dict(post, Acquisition=prior['Acquisition'])]:
            self.assertEqual(second_operation(b'SS', prior, wrong, argv, slot['URI']), 'unknown')
        self.assertEqual(second_operation(b'SS', prior, post, argv, 'file:///a.go'), 'unknown')

    def test_mixed_reviewed_v3(self):
        self.qualify_mixed(True, negative='group-proposal')

    def test_mixed_status_unavailable(self):
        from unittest.mock import patch
        run, store = 'test-run', 'test-store'
        status = ['lsp-trace', 'census', 'durable', 'status', run, '--store', store]
        state = {'RunID':run, 'Store':store, 'Operations':{'status':status}}
        env = {'TMPDIR':os.environ['TMPDIR']}
        with patch.object(subprocess, 'run', side_effect=OSError('PRIVATE_CANARY')) as launch:
            self.assertEqual(mixed_post_status(state, 'unused', '.', env), {})
            launch.assert_called_once()
            self.assertEqual(launch.call_args.args[0], status)
            launch.reset_mock()
            state['Operations']['status'] = [*status[:3], 'acquire', *status[4:]]
            self.assertEqual(mixed_post_status(state, 'unused', '.', env), {})
            launch.assert_not_called()
        self.assertEqual(mixed_status_fields({}, {}),
                         'prior_retained=unknown prior_slot=unknown prior_done=unknown prior_admissions=unknown '
                         'post_retained=unknown post_slot=unknown post_done=unknown post_admissions=unknown '
                         'packet_delta=unknown child_disposition=unavailable')

    def test_mixed_acquire_failure_evidence(self):
        from contextlib import redirect_stderr
        from io import StringIO
        from tempfile import TemporaryDirectory
        from unittest.mock import patch

        root = pathlib.Path(os.environ['RUN']).resolve()
        copyfile = shutil.copyfile
        for ordinal, role in enumerate(('go', 'typescript')):
            with self.subTest(role=role), TemporaryDirectory(dir=root) as scratch:
                work = pathlib.Path(scratch)
                (work/'tmp').mkdir()
                (work/'reader').symlink_to(root/'reader')
                def copy_with_fault(src, dst):
                    if dst.name != role+'.py':
                        return copyfile(src, dst)
                    # Refuse during real acquisition after writing controlled evidence.
                    dst.write_text("from pathlib import Path\nimport sys\n"
                                   "Path(__file__).with_suffix('.launch').write_text('PRIVATE_CANARY')\n"
                                   "Path(sys.argv[2]).write_text(" + repr(
                                       '{\"method\":\"initialize\"}\n' + ('{\"method\":\"PRIVATE_CANARY\"}\n' if ordinal else 'PRIVATE_CANARY\n')) + ")\n")
                log = StringIO()
                with patch.dict(os.environ, RUN=scratch), patch.object(shutil, 'copyfile', copy_with_fault), redirect_stderr(log):
                    with self.assertRaisesRegex(AssertionError, 'REFUSED_OR_UNCERTAIN'):
                        self.qualify_mixed(True, negative='group-proposal')
                expected = ('go=present/unknown typescript=absent/unavailable' if ordinal == 0 else
                            'go=present/exit typescript=present/unknown')
                prior = ('prior_retained=unknown prior_slot=unknown prior_done=unknown' if ordinal == 0 else
                         'prior_retained=1 prior_slot=absent prior_done=false')
                self.assertEqual(log.getvalue(), f'mixed-acquire ordinal={ordinal} role={role} {prior} '
                                 f'prior_admissions={ordinal} post_retained={ordinal} post_slot=present '
                                 f'post_done=false post_admissions={ordinal} packet_delta=1 '
                                 f'child_disposition=unavailable' + (' second_boundary=unknown caller_debit=unavailable' if ordinal else '') + f' {expected}\n')

    @unittest.skipUnless(os.environ.get('QUALIFY_GROUP_PROPOSAL') == '1', 'opt-in grouping qualification')
    def test_mixed_group_proposal(self):
        for mode in ('group-bad-proposal', 'group-invalid-member', 'group-wrong-revision', 'group-oversize', 'group-finish-race', 'group-result-overflow'):
            with self.subTest(mode=mode):
                self.qualify_mixed(True, negative=mode)

    @unittest.skipUnless(os.environ.get('OLD_ORDINARY_READER'), 'requires pinned pre-local-result reader')
    def test_review_old_ordinary_run(self):
        self.qualify_mixed(True, negative='group-proposal', legacy_start=os.environ['OLD_ORDINARY_READER'])

    def test_mixed_duplicate_submit(self):
        self.qualify_mixed(True, negative='duplicate')

    def test_mixed_stale_submit(self):
        self.qualify_mixed(True, negative='stale')

    def test_mixed_foreign_submit(self):
        foreign = self.qualify_mixed(True, negative='donor')
        self.qualify_mixed(True, negative='foreign', foreign=foreign)

    def test_mixed_wrong_member_submit(self):
        self.qualify_mixed(True, negative='wrong-member')

    def test_mixed_exact_limits(self):
        self.qualify_mixed(True, negative='limits')

    def test_mixed_semantic_over(self):
        self.qualify_mixed(True, negative='semantic-over')

    def test_mixed_last_page_fault(self):
        self.qualify_mixed(True, negative='page-fault')

    def test_mixed_terminal_replay(self):
        self.qualify_mixed(True, negative='terminal')

    def test_mixed_first_admission(self):
        self.qualify_mixed(True, first_only=True)

    def test_mixed_ineligible_first(self):
        for shape in ('empty', 'ambiguous'):
            with self.subTest(shape=shape):
                self.qualify_mixed(True, first_only=True, shape=shape)

    def qualify_mixed(self, require_task, first_only=False, shape='reference', acquisition_only=False, check_stale=False, negative=None, foreign=None, legacy_start=None):
        root = pathlib.Path(os.environ['RUN']).resolve()
        case = root / ('mixed-'+negative if negative else 'mixed-first-'+shape if first_only else 'mixed-after-admission' if acquisition_only else 'mixed-describe' if require_task else 'mixed-stale' if check_stale else 'mixed-positive'); case.mkdir()
        ws = case / 'workspace'; ws.mkdir()
        pub = case / 'publication'; pub.mkdir(mode=0o700)
        home = case / 'home'; home.mkdir(mode=0o700)
        cfg = home / '.config/lsp-trace/config.toml'; cfg.parent.mkdir(parents=True)
        project = ws / '.lsp-trace.toml'
        project.write_text('[file_associations]\n"*.sample" = "typescript"\n')
        roles = [('go', 'a.go', 'func     A() { A(); }'),
                 ('typescript', 'b.sample', 'function A() { A(); }')]
        if negative == 'group-proposal':
            roles = [(role,name,body+'\n// UNRELATED_SOURCE_MARKER') for role,name,body in roles]
        for role, filename, body in roles:
            (ws / filename).write_text(body+'\n')
            provider = case / (role+'.py')
            shutil.copyfile(pathlib.Path(__file__).with_name('stdio_fixture.py'), provider)
            args = [str(provider), 'fixture-only', str(case / (role+'.wire')), role+'-fixture']
            if role == 'go' and shape != 'reference': args.append(shape)
            with cfg.open('a') as f:
                f.write(f'[profiles.{role}-fixture]\ncommand="/usr/bin/python3"\nargs={json.dumps(args)}\nlanguage_ids=["{role}"]\n')
        def invoke(argv, stale=False, answer=None, sink=None, proof=''):
            with (case/'invocations.jsonl').open('a') as log:
                log.write(json.dumps(argv)+'\n')
            reader = legacy_start if legacy_start and argv[2] == str(ws) else root/'reader'
            p = subprocess.run(argv, executable=reader, cwd=ws if ws.exists() else case, timeout=45,
                               capture_output=True, input=answer, **outcome_handoff(sink),
                               env={'HOME':str(home), 'TMPDIR':str(root/'tmp'), 'PATH':'/nonexistent',
                                    **({'LSP_TRACE_QUALIFICATION_STAGE_BINDING':proof} if sink else {})})
            if stale:
                return p.returncode
            self.assertEqual(p.returncode, 0, p.stderr[:2048]); return json.loads(p.stdout)
        state = invoke(['lsp-trace','census',str(ws),'--publication-root',str(pub),
                        '--acquisition-batches','2','--acquisition-bytes','2147483648'])
        run = state['RunID']; self.assertFalse(list(case.glob('*.launch')))
        # Both commands and the suffix map must come from the frozen run.
        cfg.write_text(cfg.read_text().replace('typescript.py', 'go.py'))
        project.write_text('[file_associations]\n"*.sample" = "go"\n')
        for ordinal, (role, filename, _) in enumerate(roles):
            self.assertIn('acquire', state['Operations'], state.get('Capability'))
            acquire = state['Operations']['acquire']
            observe = (self._testMethodName == 'test_mixed_reviewed_v3' and ordinal == 1 and role == 'typescript')
            sink, proof = (outcome_sink(root/'tmp') if observe and acquire == ['lsp-trace','census','durable','acquire',run,state['Head'],'--store',state['Store']] else (None, ''))
            try:
                state = invoke(acquire, sink=sink, proof=proof)
            except (OSError, subprocess.SubprocessError):
                if observe:
                    print('mixed-acquire ordinal=1 role=typescript second_acquire_operation=unknown', file=sys.stderr)
                raise
            except AssertionError:
                try:
                    post = mixed_post_status(state, root/'reader', ws,
                                             {'HOME':str(home), 'TMPDIR':str(root/'tmp'), 'PATH':'/nonexistent'})
                    operation = ''
                    if observe:
                        try:
                            record = os.pread(sink.fileno(), 3, 32) if sink else b''
                        except OSError:
                            record = b''
                        operation = ' second_acquire_operation=' + second_operation(record, state, post, acquire, (ws/filename).as_uri())
                    boundary = (second_mixed_fields(state, post, acquire)
                                if ordinal == 1 and role == 'typescript' else '')
                    print(f'mixed-acquire ordinal={ordinal} role={role}', mixed_status_fields(state, post) + boundary + operation,
                          *(mixed_role_evidence(case, r) for r in ('go', 'typescript')), file=sys.stderr)
                except (OSError, ValueError, TypeError, KeyError, RecursionError, subprocess.SubprocessError):
                    pass  # An unavailable diagnostic must not replace the original refusal.
                raise
            finally:
                if sink:
                    sink.close()
            if check_stale:  # dedicated stale-command regression only
                self.assertNotEqual(invoke(acquire, stale=True), 0)
            self.assertEqual(invoke(state['Operations']['status']), state)
            self.assertEqual(state['RunID'], run)
            self.assertEqual(state['Acquisition']['Retained'], ordinal+1)
            self.assertEqual(state['Enumeration']['Counts']['supported_unacquired'], 2)
            rows = [json.loads(line) for line in (case/(role+'.wire')).read_text().splitlines()]
            self.assertEqual([r for r in rows if 'document' in r],
                             [{'document':(ws/filename).as_uri(), 'language':role}])
            if first_only:
                fresh = invoke(state['Operations']['status'])
                if shape != 'reference':
                    self.assertEqual(fresh['Admissions'], 0)
                    self.assertFalse(fresh.get('RetainedInput'))
                    self.assertIn('acquire', fresh['Operations'])
                    return
                self.assertEqual(fresh['Admissions'], 1, 'first eligible mixed member has no durable admission')
                describe_input(pathlib.Path(fresh['Store']), run, fresh['Head'], None,
                               (ws/filename).as_uri(), (roles[ordinal][2]+'\n').encode())
                self.assertFalse((case/'typescript.launch').exists())
                return
        verify_mixed_wire({role:[{'document':(ws/filename).as_uri(), 'language':role}]
                           for role, filename, _ in roles},
                          {role:[json.loads(s) for s in (case/(role+'.wire')).read_text().splitlines()]
                           for role, _, _ in roles})
        self.assertNotIn('acquire', state['Operations'])
        store = pathlib.Path(state['Store'])
        ws.rename(case/'moved')
        reopened = invoke(state['Operations']['status'])
        self.assertEqual((reopened['RunID'], reopened['Head'], reopened['Acquisition']['Retained']),
                         (run, state['Head'], 2))
        records = sorted((json.loads(f.read_bytes()) for f in store.glob('inventory-retained-batch-*.json')),
                         key=lambda r:r['Index'])
        self.assertEqual(len(records), 2)
        sessions = set(); ordinal = 0
        for i, (role, filename, body) in enumerate(roles):
            evidence = records[i]['Evidence']
            self.assertEqual((records[i]['Index'], evidence['RunID'], evidence['BatchOrdinal']), (i,run,i))
            uri = (ws/filename).as_uri()
            local = set()
            self.assertEqual([f['Family'] for f in evidence['Families']], ['SYMBOLS','D','R','INCOMING','OUTGOING'])
            for family in evidence['Families']:
                self.assertEqual((family['Ordinal'],family['URI']), (ordinal,uri)); ordinal += 1
                ref = family['Original']; raw = (store/('inventory-retained-original-'+ref['ID']+'.json')).read_bytes()
                self.assertEqual((len(raw), hashlib.sha256(raw).hexdigest()), (ref['Bytes'],ref['ID']))
                original = json.loads(raw); supply = original['Supply']; local.add(supply['SessionID'])
                self.assertEqual(original['Metadata']['ProviderName'], role+'-fixture')
                direction = {'INCOMING':'from', 'OUTGOING':'to'}.get(family['Family'])
                if direction:
                    self.assertEqual(original['Session']['SessionID'], supply['SessionID'])
                    self.assertEqual(original['Process']['Args'], [str(case/(role+'.py')), 'fixture-only',
                                     str(case/(role+'.wire')), role+'-fixture'])
                    method = 'callHierarchy/'+family['Family'].lower()+'Calls'
                    [targets] = [r['Result'] for r in original['Requests'] if r['Method'] == method]
                    self.assertEqual([edge[direction]['uri'] for edge in targets], [uri])
                else:
                    self.assertEqual(original['Pair']['SessionID'], supply['SessionID'])
                self.assertEqual((supply['URI'], supply['Params']['textDocument']['languageId'],
                                  base64.b64decode(supply['Content'])), (uri,role,(body+'\n').encode()))
            self.assertEqual(len(local), 1); self.assertTrue(local.isdisjoint(sessions)); sessions.update(local)
            self.assertEqual(len((case/(role+'.launch')).read_text().splitlines()), 1)

        if acquisition_only:
            self.assertGreaterEqual(reopened['Admissions'], 1)
            describe_input(store, run, reopened['Head'], None, (ws/roles[0][1]).as_uri(),
                           (roles[0][2]+'\n').encode())
            return
        if not require_task:
            return
        # Only the fresh public status is a handoff. The evidence inspection
        # above qualifies the fixture; it does not supply any caller arguments.
        self.assertEqual(reopened['Admissions'], 2,
                         'second retained routed original has no durable admission')
        self.assertIn('task', reopened['Operations'],
                      'two retained routed originals but fresh mixed Describe task not advertised')
        task = invoke(reopened['Operations']['task'])
        self.assertEqual((task['RunID'], task['TaskID']), (run, reopened['TaskID']))
        self.assertIn('read', task['Contract']['Operations'])
        # The caller follows public argv only. The oracle independently qualifies
        # the delivered bytes; nothing it reads supplies a command or judgment.
        if negative == 'donor':
            return run
        def snapshot():
            status = invoke(reopened['Operations']['status'])
            judgments = {p.name:hashlib.sha256(p.read_bytes()).hexdigest()
                         for p in store.glob('inventory-caller-judgment-*.json')}
            return {k:status[k] for k in ('Head','Phase','Status','TaskID','Used','Packets','Operations')}, judgments
        def rejected(argv, payload):
            before = snapshot()
            rc = invoke(argv, stale=True, answer=payload)
            after = snapshot()
            print(negative, 'exit', rc, 'before', before, 'after', after, flush=True)
            self.assertEqual((rc != 0, after), (True, before), negative+' must reject without effects')
        receipt_refs = []
        for i, (language, filename, body) in enumerate(roles):
            tid = task['TaskID']; ops = task['Contract']['Operations']
            self.assertEqual(task['Status'], 'PENDING')
            self.assertIn('submit', ops)
            current = invoke(reopened['Operations']['status'])
            expected = describe_input(store, run, current['Head'], None,
                                      (ws/filename).as_uri(), (body+'\n').encode(), i)
            data = bytearray()
            while len(data) < len(expected):
                argv = ops['read'].copy(); argv[7:9] = [str(len(data)), '1024']
                if negative == 'page-fault' and i == 0 and 0 < len(expected)-len(data) <= 1024:
                    # Independent fault injection only: never use the store to construct an argv.
                    path = store / ('inventory-input-'+task['InputSHA256'][7:]+'.json')
                    original = path.read_bytes(); before, _ = snapshot()
                    try:
                        path.write_bytes(original[:-1]+bytes([original[-1]^1]))
                        self.assertNotEqual(invoke(argv, stale=True), 0)
                    finally:
                        path.write_bytes(original)
                    after, _ = snapshot()
                    self.assertEqual(after['Packets']-before['Packets'], 1)
                    self.assertEqual(after['Used']-before['Used'], 6*len(expected)+2*(len(expected)-len(data))+16384)
                    rejected(ops['submit'],task['Contract']['Example'].encode())
                page = invoke(argv)
                self.assertEqual((page['TaskID'], page['Offset'], page['Total']), (tid, len(data), len(expected)))
                part = base64.b64decode(page['Data'], validate=True); self.assertTrue(part); data.extend(part)
            verify_delivery(expected, data, task['InputSHA256'])
            supplied = json.loads(data)
            semantic = dict(verdict='COMPLETE',target_role='function A in '+filename,
                consumer_need=dict(status='UNRESOLVED',value=''),
                provided_behavior=dict(value='calls A within its body',consumer_relative=False),
                boundary_contribution=language+' source-local function',limitations=['No verified consumer.'])
            self.assertIn('A()', supplied['Unit']['Body'])
            if negative == 'limits':
                semantic['target_role']='recursive local function'; semantic['boundary_contribution']='source-local function'
            adapter = dict(status='COMPLETE',text=json.dumps(semantic,separators=(',',':')),tokens=0,
                load_ms=0,run_ms=0,cancelled=False,decode_status=0,grammar='',context_tokens=0)
            header = task['Contract']['RouteHeader']
            self.assertEqual(header.split(), ['mixed-describe.v2', run, tid, f'{run}-{i:06d}', task['InputSHA256']])
            raw = (header+'\n'+json.dumps(adapter,separators=(',',':'))+'\n').encode()
            if negative in ('limits','semantic-over'):
                target = 2048 + int(negative == 'semantic-over')
                adapter['text'] += ' ' * (target-len(adapter['text'].encode()))
                self.assertEqual(len(adapter['text'].encode()),target)
                def frame():
                    return (header+'\n'+json.dumps(adapter,separators=(',',':'))+'\n').encode()
                if negative == 'semantic-over':
                    before, judgments = snapshot()
                    self.assertNotEqual(invoke(ops['submit'], stale=True, answer=frame()),0)
                    after, saved = snapshot(); self.assertEqual(saved, judgments)
                    self.assertEqual((after['Used']-before['Used'], after['Packets']-before['Packets']), (1<<20,1))
                    spent=invoke(after['Operations']['task']);self.assertEqual(spent['Status'],'UNCERTAIN_SPENT');return
                # Replace trailing spaces by tabs: identical decoded length, one extra encoded byte per tab.
                padding=4096-len(frame()); self.assertGreater(padding,0)
                self.assertEqual(adapter['text'][-padding:],' '*padding)
                adapter['text']=adapter['text'][:-padding]+'\t'*padding; raw=frame()
                self.assertEqual(len(raw),4096); rejected(ops['submit'],raw+b' ')
                if i: self.assertEqual(raw.split(b'\n',1)[1],prior_raw.split(b'\n',1)[1])
            if i == 0:
                prior, prior_raw = ops['submit'].copy(), raw
                if negative == 'foreign':
                    self.assertNotEqual(run, foreign)
                    cross = prior.copy(); cross[cross.index(run)] = foreign
                    rejected(cross, raw)
            elif negative == 'stale':
                rejected(prior, raw)
            elif negative == 'wrong-member':
                rejected(ops['submit'], prior_raw)
            task = invoke(ops['submit'], answer=raw)
            if (i == 0 and negative == 'duplicate') or (i == 1 and negative == 'terminal'):
                rejected(ops['submit'], raw)
            self.assertNotEqual(task['TaskID'], tid)
            self.assertEqual(task['RunID'],run)
            # A fresh process reopens the saved judgment with exact evidence links.
            task = invoke(invoke(current['Operations']['status'])['Operations']['task'])
            receipt = invoke(task['Contract']['Operations'][f'judgment-{i}'])
            saved = json.loads(base64.b64decode(receipt['Data'],validate=True))
            self.assertEqual((saved['TaskID'],saved['RunID'],saved['Judgment']), (tid,run,semantic))
            self.assertEqual((saved['Authority'],saved['Accepted']), (0,False))
            self.assertEqual(saved['VerifiedRouteHeader'], header)
            self.assertEqual(saved['Item']['Request'],supplied['Request']['record_id'])
            self.assertEqual(saved['Item']['Unit'],supplied['Unit']['ID'])
            self.assertEqual(saved['Item']['Input']['ID'],hashlib.sha256(data).hexdigest())
            admission_raw = (store/('inventory-admission-'+saved['Item']['Admission']['ID']+'.json')).read_bytes()
            self.assertEqual(hashlib.sha256(admission_raw).hexdigest(),saved['Item']['Admission']['ID'])
            self.assertEqual(json.loads(admission_raw)['Evidence'],saved['Item']['Evidence'])
            receipt_refs.append(saved['Item']['Admission']['ID'])
            (case/f'judgment-{i}.json').write_text(json.dumps(saved))
        self.assertNotEqual(*receipt_refs)
        if (negative or '').startswith('group-'):
            ops = task['Contract']['Operations']
            self.assertIn('propose', ops, 'two verified reopened judgments but no advertised propose command')
            decision = json.loads(task['Contract']['Example'])
            receipts = [json.loads((case/f'judgment-{i}.json').read_bytes()) for i in range(2)]
            decision['groups'] = [dict(id='tentative', label='caller hypothesis', reason='pending review',
                                       members=[j['Item']['Evidence']['ID'] for j in receipts])]
            if negative == 'group-result-overflow':
                # Both individual decisions fit. Go's HTML-safe JSON encoding
                # expands each '&' to six bytes when their histories are combined.
                decision['groups'][0].update(label='&'*4000, reason='&'*4000)
            raw = json.dumps(decision).encode()
            for pos in (4, 5):  # wrong run, then wrong task
                wrong = ops['propose'].copy(); wrong[pos] = '0' * 64
                rejected(wrong, raw)
            premature = ops['propose'].copy(); premature[3] = 'review'; premature.insert(6,'sha256:'+'0'*64); rejected(premature,raw)
            def open_input(argv):
                with (case/'invocations.jsonl').open('a') as log: print(json.dumps(argv),file=log)
                return subprocess.Popen(argv, executable=root/'reader', cwd=case, stdin=subprocess.PIPE,
                                        stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                        env={'HOME':str(home),'TMPDIR':str(root/'tmp'),'PATH':'/nonexistent'})
            def refuse_before_eof(argv):
                with open_input(argv) as other:
                    try: self.assertNotEqual(other.wait(timeout=5),0)
                    finally:
                        if other.poll() is None: other.kill()
            if negative in ('group-proposal','group-bad-proposal'):
                before,_=snapshot()
                wrong_task = ops['propose'].copy(); wrong_task[5] = '0'*64
                refuse_before_eof(wrong_task); self.assertEqual(snapshot()[0],before)
                with open_input(ops['propose']) as writer:
                    try:
                        deadline=time.monotonic()+5
                        while True:
                            claim,_=snapshot()
                            if claim['Status']=='UNCERTAIN_SPENT': break
                            self.assertLess(time.monotonic(),deadline,'no paid proposer claim before stdin'); time.sleep(0.02)
                        self.assertEqual((claim['Used']-before['Used'],claim['Packets']-before['Packets']),(16<<20,1))
                        refuse_before_eof(ops['propose']); self.assertEqual(snapshot()[0],claim)
                        print(negative, 'paid before stdin: bytes',claim['Used']-before['Used'],'packets',claim['Packets']-before['Packets'],'loser refused before EOF',flush=True)
                        self.assertFalse(list(store.glob('inventory-group-proposal-*.json')))
                        bad = negative=='group-bad-proposal'
                        out,err=writer.communicate(json.dumps(dict(decision,predecessor='sha256:'+'0'*64)).encode() if bad else raw,timeout=10)
                    finally:
                        if writer.poll() is None: writer.kill()
                if bad:
                    self.assertNotEqual(writer.returncode,0); self.assertEqual(snapshot()[0],claim)
                    spent=invoke(ops['current_task']); self.assertNotIn('proposal',spent['Contract']['Operations']); self.assertNotIn('propose',spent['Contract']['Operations'])
                    self.assertFalse(list(store.glob('inventory-group-proposal-*.json'))); return
                self.assertEqual(writer.returncode,0,err); result=json.loads(out)
            else: result = invoke(ops['propose'], answer=raw)
            self.assertEqual(result['Status'], 'PROPOSAL_RETAINED')
            proposal_task = invoke(ops['current_task']); proposal = invoke(proposal_task['Contract']['Operations']['proposal'])
            self.assertEqual((proposal['RunID'], proposal['Decision'], proposal['Authority'], proposal['Accepted']),
                             (run, decision, 0, False))
            self.assertEqual(proposal['Items'], [j['Item'] for j in receipts])
            self.assertEqual([j['ID'] for j in proposal['Judgments']],
                             [hashlib.sha256((store/('inventory-caller-judgment-'+r['ID']+'.json')).read_bytes()).hexdigest()
                              for r in proposal['Judgments']])
            self.assertIn('review', proposal_task['Contract']['Operations'], 'reopened proposal has no separate review')
            for r, receipt in zip(proposal['Judgments'], receipts):
                self.assertEqual(json.loads((store/('inventory-caller-judgment-'+r['ID']+'.json')).read_bytes()), receipt)
            rejected(ops['propose'], raw)
            self.assertNotIn('result', proposal_task['Contract']['Operations'])
            publication = ops['propose'].copy(); publication[3] = 'result'; rejected(publication, None)
            review = proposal_task['Contract']['Operations']['review']
            self.assertEqual(snapshot()[0]['Status'], 'PROPOSAL_RETAINED')
            revision = review[6]; self.assertTrue(revision.startswith('sha256:'))
            self.assertEqual(json.loads((store/('inventory-group-proposal-'+revision[7:]+'.json')).read_bytes()), proposal)
            correction = dict(predecessor=revision, actor=proposal_task['Actor'], reason='Caller quote: function A() { A(); }. No shared consumer was established; keep the two observations separate.', affected=['tentative'], groups=[dict(id=f'observation-{i}', label=f'Observation {i}', reason='Independent evidence pending consumer verification', members=[j['Item']['Evidence']['ID']]) for i,j in enumerate(receipts)])
            if negative == 'group-result-overflow':
                for group in correction['groups']:
                    group.update(label='&'*4000,reason='&'*4000)
            answer = json.dumps(correction).encode()
            for pos in (4,5,6):
                wrong = review.copy(); wrong[pos] = '0'*64; rejected(wrong,answer)
            # Withhold stdin until a fresh process sees the paid claim. The loser
            # must not ingest its response, reserve again, or finish the claim.
            before,_ = snapshot()
            with (case/'invocations.jsonl').open('a') as log: log.write(json.dumps(review)+'\n')
            proc = subprocess.Popen(review, executable=root/'reader', cwd=case, stdin=subprocess.PIPE,
                                    stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                    env={'HOME':str(home),'TMPDIR':str(root/'tmp'),'PATH':'/nonexistent'})
            try:
                deadline=time.monotonic()+5
                while True:
                    claimed,_ = snapshot()
                    if claimed['Status']=='UNCERTAIN_SPENT': break
                    self.assertLess(time.monotonic(),deadline); time.sleep(0.02)
                self.assertEqual((claimed['Used']-before['Used'],claimed['Packets']-before['Packets']), ((16 if legacy_start else 32)<<20,1))
                rejected(review,answer)
                if negative=='group-finish-race':
                    self.assertEqual(invoke(proposal_task['Contract']['Operations']['proposal']),proposal)
                    claimed,_=snapshot()  # paid read moves head, invalidating review's finish CAS
                if negative=='group-invalid-member':
                    correction['groups'][0]['members']=['unknown']; answer=json.dumps(correction).encode()
                if negative=='group-wrong-revision': answer=json.dumps(dict(correction,predecessor='sha256:'+'0'*64)).encode()
                if negative=='group-oversize': answer=b' '*65537
                out,err=proc.communicate(answer,timeout=10)
            finally:
                if proc.poll() is None: proc.kill(); proc.wait()
            if negative!='group-proposal':
                self.assertNotEqual(proc.returncode,0); self.assertEqual(snapshot()[0],claimed)
                failed_ops = invoke(ops['current_task'])['Contract']['Operations']
                self.assertNotIn('review-decision',failed_ops); self.assertNotIn('local-result',failed_ops)
                self.assertNotIn(b'InventoryPath',out)
                # A lost finish CAS may leave an unreferenced content object, never a disposition.
                if negative=='group-result-overflow':
                    self.assertTrue(list(store.glob('inventory-caller-review-*.json')), 'must reach aggregate output encoding after retaining review bytes')
                    self.assertFalse(list(store.glob('inventory-local-provisional-*.json')))
                elif negative!='group-finish-race': self.assertFalse(list(store.glob('inventory-caller-review-*.json')))
                return
            self.assertEqual(proc.returncode,0,err); reviewed=json.loads(out)
            if legacy_start:
                self.assertEqual(reviewed['Status'],'REVIEW_RETAINED')
                self.assertNotIn('InventoryPath',reviewed); self.assertNotIn('local-result',reviewed['Contract']['Operations'])
                self.assertFalse(list(store.glob('inventory-local-provisional-*.json')))
                self.assertEqual(invoke(reviewed['Contract']['Operations']['review-decision'])['Decision'],correction)
                return
            self.assertTrue(reviewed.get('InventoryPath'), 'completed review did not return a saved inventory path')
            path = pathlib.Path(reviewed['InventoryPath']); self.assertEqual(path.parent,store)
            inventory = reviewed['Inventory']; self.assertEqual(json.loads(path.read_bytes()),inventory)
            self.assertEqual(list(inventory)[0],'Groups')
            self.assertEqual((inventory['RunID'],inventory['Proposal']['ID'],inventory['Status'],inventory['Accepted']), (run,revision[7:],'PROVISIONAL',False))
            self.assertEqual([g['Name'] for g in inventory['Groups']], [g['label'] for g in correction['groups']])
            self.assertEqual([[m['Evidence'] for m in g['Members']] for g in inventory['Groups']], [[j['Item']['Evidence']] for j in receipts])
            self.assertEqual([[m['Judgment'] for m in g['Members']] for g in inventory['Groups']], [[j] for j in proposal['Judgments']])
            self.assertEqual([[m['File'] for m in g['Members']] for g in inventory['Groups']], [[role[1]] for role in roles])
            alone = root / 'standalone'; alone.mkdir(mode=0o700)
            only = alone/'inventory.json'; shutil.copyfile(path,only)
            # The child receives only document bytes and checker source; deny opening any
            # fixture data (including workspace, store and the copied path) after exec.
            checker = pathlib.Path(__file__).with_name('portable_oracle.py').read_text()
            policy = '(version 1)(allow default)(deny network*)(deny file-read* (subpath '+json.dumps(str(root))+'))'
            checked = subprocess.run(['/usr/bin/sandbox-exec','-p',policy,'/usr/bin/python3','-IB','-c',checker],
                                     cwd=alone,env={'PATH':'/nonexistent'},input=only.read_bytes(),capture_output=True)
            self.assertEqual(checked.returncode,0,checked.stderr)
            self.assertEqual(checked.stdout.strip(), b'PASS standalone WHAT WHERE WHY and uncertainty; not an authenticity verdict')
            self.assertEqual(list(alone.iterdir()),[only])
            reopen = reviewed['Contract']['Operations']['local-result']; self.assertIn('sha256:'+inventory['Review']['ID'],reopen)
            self.assertEqual(invoke(reopen),inventory)
            self.assertEqual([g['Description'] for g in inventory['Groups']], [g['reason'] for g in correction['groups']])
            self.assertEqual((inventory['Schema'],inventory['Authority'],inventory['Completeness']), ('lsp-trace.ordinary-local-inventory.v3',0,'UNKNOWN'))
            self.assertIn(str(path),reviewed['Summary']); self.assertIn('2 groups',reviewed['Summary'])
            self.assertEqual((reviewed['Phase'], reviewed['Status']), ('Reviewed','REVIEW_RETAINED'))
            status,_ = snapshot(); self.assertEqual((status['Phase'],status['Status']), ('Reviewed','REVIEW_RETAINED'))
            rops = invoke(ops['current_task'])['Contract']['Operations']; self.assertNotIn('review',rops)
            disposition = invoke(rops['review-decision']); self.assertEqual(disposition['Decision'],correction)
            review_file = store/('inventory-caller-review-'+inventory['Review']['ID']+'.json')
            self.assertEqual(hashlib.sha256(review_file.read_bytes()).hexdigest(),inventory['Review']['ID'])
            self.assertEqual(json.loads(review_file.read_bytes()),disposition)
            self.assertEqual((disposition['RunID'],disposition['Items'],disposition['Judgments'],disposition['Authority'],disposition['Accepted']), (run,proposal['Items'],proposal['Judgments'],0,False))
            self.assertFalse(ws.exists(), 'reopen witness requires the original source path to be absent')
            original = invoke(rops['proposal'])
            self.assertEqual(original, proposal)
            members = [j['Item']['Evidence']['ID'] for j in receipts]
            def partition(record):
                return [group['members'] for group in record['Decision']['groups']]
            self.assertEqual((partition(original), partition(disposition)),
                             ([members], [[m] for m in members]),
                             'fresh public readers must distinguish together from keep apart')
            rejected(review,answer); rejected(publication,None)
            wrong = reopen.copy(); wrong[6] = revision; rejected(wrong,None)
            self.assertEqual([len((case/(role+'.launch')).read_text().splitlines()) for role,_,_ in roles],[1,1])
            # Damage one independently named link at a time, without changing the ordinary run head.
            for target in (path, review_file, store/('inventory-group-proposal-'+revision[7:]+'.json'),
                           *(store/('inventory-caller-judgment-'+j['ID']+'.json') for j in proposal['Judgments']),
                           *(store/('inventory-evidence-'+j['Item']['Evidence']['ID']+'.json') for j in receipts)):
                saved = target.read_bytes(); target.write_bytes(b'!' + saved[1:])
                try:
                    self.assertNotEqual(invoke(reopen,stale=True),0,'verified reader accepted corruption: '+target.name)
                finally:
                    target.write_bytes(saved)
            self.assertEqual(invoke(reopen),inventory)
            print('PASS fresh reviewed v3: standalone copy verified', flush=True)
            return
        self.assertEqual((task['Phase'],task['Status']),('AwaitingReview','JUDGMENTS_RETAINED'))
        self.assertNotIn('submit',task['Contract']['Operations'])
        self.assertNotIn('result',task['Contract']['Operations'])

    def test_default_go_start_only(self):
        root = pathlib.Path(os.environ['RUN']).resolve()
        case = root / 'no-config'; case.mkdir()
        ws = case / 'workspace'; ws.mkdir(); (ws/'a.go').write_text('package sample\n')
        (ws/'go.mod').write_text('module example.test/sample\n\ngo 1.26\n')
        pub = case/'publication'; pub.mkdir(mode=0o700)
        home = case/'home'; home.mkdir()
        result = subprocess.run(['lsp-trace', 'census', str(ws), '--publication-root', str(pub),
            '--acquisition-batches', '1', '--acquisition-bytes', '1073741824'],
            executable=root/'reader', cwd=ws, env={'HOME':str(home), 'PATH':'/nonexistent'},
            capture_output=True, timeout=15)
        self.assertEqual(result.returncode, 0, result.stderr[:2048])
        self.assertIn('acquire', json.loads(result.stdout)['Operations'])  # do not launch gopls

    def test_configured_route(self):
        root = pathlib.Path(os.environ['RUN']).resolve()
        binary = root / 'reader'
        template = pathlib.Path(__file__).resolve().with_name('stdio_fixture.py')
        def limits():
            resource.setrlimit(resource.RLIMIT_CPU, (30, 30))
            resource.setrlimit(resource.RLIMIT_FSIZE, (64 << 20, 64 << 20))
        for label in ('backend-fixture', 'renamed-fixture', 'drift-fixture', 'argv-drift-fixture', 'named-fixture'):
            with self.subTest(label=label):
                case = root / label; case.mkdir(); ws = case / 'folder'; ws.mkdir()
                pub = case / 'publication'; pub.mkdir(); log = case / 'wire.jsonl'
                fixture = case / 'original.py'; shutil.copyfile(template, fixture)
                alternative = case / 'alternative.py'; shutil.copyfile(template, alternative)
                fixture_body = b'function A() { A(); }\n'
                suffix = '.sample' if label == 'renamed-fixture' else '.ts'
                source = ws / ('a'+suffix); source.write_bytes(fixture_body)
                source_digest = 'sha256:'+hashlib.sha256(source.read_bytes()).hexdigest()
                (ws/'package.json').write_text('{}')
                cfg = case/'home'/'.config'/'lsp-trace'/'config.toml'; cfg.parent.mkdir(parents=True)
                project = ws/'.lsp-trace.toml'; project.write_text(f'[file_associations]\n"*{suffix}" = "typescript"\n')
                cfg.write_text(f'[profiles.go-fixture]\ncommand = "/usr/bin/python3"\nargs = {json.dumps([str(alternative), "go-only", str(log)])}\nlanguage_ids = ["go"]\n[profiles.{label}]\ncommand = "/usr/bin/python3"\nargs = {json.dumps([str(fixture), "fixture-only", str(log)])}\nlanguage_ids = ["typescript"]\n')
                def call(name, argv):
                    self.assertEqual(argv[:2], ['lsp-trace', 'census'])
                    env = {'HOME':str(case/'home'), 'TMPDIR':str(root/'tmp'), 'PATH':str(case/'no-programs')}
                    if name=='acquire' or name.startswith('untrusted'): env['FIXTURE_SECRET']='private-test-value-not-for-storage'
                    with (case/(name+'.json')).open('wb') as out, (case/(name+'.err')).open('wb') as err:
                        p = subprocess.Popen(argv, executable=binary, cwd=ws if ws.exists() else case, env=env, stdout=out, stderr=err, start_new_session=True, preexec_fn=limits)
                        try: code = p.wait(timeout=45)
                        finally:
                            try: os.killpg(p.pid, signal.SIGKILL)
                            except ProcessLookupError: pass
                            p.wait()
                    if name.startswith('untrusted'):
                        self.assertNotEqual(code, 0, name)
                        self.assertFalse(alternative.with_suffix('.launch').exists(), name)
                        self.assertFalse(fixture.with_suffix('.launch').exists(), name)
                        self.assertEqual(list(pub.iterdir()), [], name)
                        return
                    result = json.loads((case/(name+'.json')).read_bytes())
                    if name == 'acquire':
                        return code, result  # refusal can still report the post-attempt public head
                    self.assertEqual(code, 0, (case/(name+'.err')).read_text()[:2048]); return result
                start_argv = ['lsp-trace','census',str(ws),'--publication-root',str(pub),'--acquisition-batches','1','--acquisition-bytes','1073741824']
                named = label == 'named-fixture'
                if named: start_argv.extend(['--profile', label])
                associations = project.read_text(); trusted = cfg.read_text()
                if named:
                    alternative.chmod(0o700)
                    control = subprocess.run([alternative, 'control', str(log)], env={'PATH':''}, cwd=case, capture_output=True, timeout=5, preexec_fn=limits)
                    self.assertNotEqual(control.returncode, 0)
                    self.assertEqual(json.loads(alternative.with_suffix('.launch').read_text()), [str(alternative), 'control', str(log)])
                    alternative.with_suffix('.launch').rename(case/'alternative-control.json')
                    cfg.write_text(''); project.write_text(associations+f'[profiles.{label}]\ncommand={json.dumps(str(alternative))}\nlanguage_ids=["typescript"]\n'); call('untrusted-workspace-only',start_argv); cfg.write_text(trusted)
                for field, value in [('command', json.dumps(str(alternative))), ('args',json.dumps([str(alternative)])), ('env',json.dumps(['RENAMED=${FIXTURE_SECRET}']))]:
                    project.write_text(associations + f'[profiles.{label}]\n{field} = {value}\n'); call('untrusted-'+field,start_argv)
                project.write_text(associations+'[profiles.added]\ncommand = '+json.dumps(str(alternative))+'\nlanguage_ids=["typescript"]\n'); call('untrusted-add',start_argv)
                project.write_text(associations)
                if named:
                    project.write_text(associations + f'[profiles.{label}]\nlanguage_ids=["rust"]\n'); call('untrusted-language-conflict', start_argv); project.write_text(associations)
                    cfg.write_text(trusted+'env = ["RENAMED=${FIXTURE_SECRET}"]\n'); call('untrusted-reference',start_argv); cfg.write_text(trusted)
                    project.write_text(associations+f'[profiles.{label}]\nlanguage_ids=["typescript"]\n')
                else:
                    cfg.write_text(trusted + 'env = ["FIXTURE_MAPPED=${FIXTURE_SECRET}"]\n'); blocked=call('trusted-env',start_argv); self.assertEqual(blocked['Capability'],'ENVIRONMENT_REFERENCES_UNAVAILABLE'); self.assertNotIn('acquire',blocked['Operations']); cfg.write_text(trusted)
                    extra = ws/'extra.go'; extra.write_text('package fixture\n'); mixed = call('mixed',start_argv); extra.unlink()
                    self.assertEqual(mixed['Capability'],'MULTIPLE_LANGUAGES'); self.assertNotIn('acquire',mixed['Operations'])
                    for name, language, expected in [('ambiguous','typescript','AMBIGUOUS'),('no-match','rust','NO_MATCH')]:
                        if name=='ambiguous': cfg.write_text(trusted.replace('["go"]','["typescript"]'))
                        else: project.write_text(associations.replace('typescript',language))
                        state=call(name,start_argv); self.assertEqual(state['Capability'],expected); self.assertNotIn('acquire',state['Operations']); cfg.write_text(trusted); project.write_text(associations)
                    print('PASS pre-start launch fields/addition refused, ambiguity/no match/mixed withheld:',label,flush=True)
                start = call('start',start_argv)
                self.assertIn('acquire', start['Operations'], 'matched trusted profile must enable ordinary acquisition')
                if 'drift' in label:
                    alternative.chmod(0o700)
                    # Prove that an attempted alternative reaches its independent
                    # launch sentinel even when it rejects the test argument.
                    control = subprocess.run([alternative, 'changed-argument', str(log)], env={'PATH':''},
                        cwd=case, capture_output=True, timeout=5, preexec_fn=limits)
                    self.assertNotEqual(control.returncode,0)
                    launch = alternative.with_suffix('.launch')
                    self.assertEqual(json.loads(launch.read_text()), [str(alternative), 'changed-argument', str(log)])
                    launch.rename(case/'alternative-control.json')
                    changed = cfg.read_text().replace('fixture-only','changed-argument')
                    if label == 'drift-fixture':
                        changed = changed.replace('/usr/bin/python3',str(alternative)).replace(json.dumps(str(fixture))+', ', '').replace('typescript','javascript')
                    cfg.write_text(changed)
                acquire_code, end = call('acquire',start['Operations']['acquire']); self.assertEqual(start['RunID'],end['RunID'])
                self.assertFalse(any(b'private-test-value-not-for-storage' in f.read_bytes() for f in pub.rglob('*') if f.is_file()))
                rows = [json.loads(s) for s in log.read_text().splitlines()]; self.assertIn({'isolated':True},rows); self.assertIn({'document':source.as_uri(),'language':'typescript'},rows)
                self.assertIn({'argv':[str(fixture),'fixture-only',str(log)]},rows)
                self.assertFalse(alternative.with_suffix('.launch').exists())
                self.assertEqual(fixture.with_suffix('.launch').read_text().splitlines(), [json.dumps([str(fixture),'fixture-only',str(log)])])
                print('PASS frozen wire:', label, source.as_uri(), 'typescript', flush=True)
                self.assertEqual(end['Admissions'],1, 'expected one admission from this acquire')
                self.assertEqual(acquire_code,0)
                self.assertIn('task',end['Operations'])
                ws.rename(case/'removed')
                expected = describe_input(pathlib.Path(start['Store']),start['RunID'],end['Head'],end['TaskID'],source.as_uri(),fixture_body)
                (case/'expected-describe.json').write_bytes(expected)
                task = call('task',end['Operations']['task']); self.assertEqual(task['Status'],'INPUT_AVAILABLE')
                self.assertEqual((task['RunID'],task['TaskID']), (start['RunID'],end['TaskID']))
                data = bytearray()
                for page in range(128):
                    argv = task['Contract']['Operations']['read'].copy(); argv[7:9] = [str(len(data)),'1024']
                    result = call('read-'+str(page),argv)
                    self.assertEqual((result['RunID'],result['TaskID'],result['Offset']), (start['RunID'],task['TaskID'],len(data)))
                    self.assertEqual(result['Total'],len(expected))
                    chunk = base64.b64decode(result['Data'],validate=True); self.assertTrue(0 < len(chunk) <= 1024); data.extend(chunk)
                    if len(data) == result['Total']: break
                else: self.fail('bounded read did not complete')
                self.assertGreater(page,0)
                verify_delivery(expected,data,task['InputSHA256'])
                # Same length, source, run, admission, task and framing. Even a
                # matching digest for this counterfeit cannot satisfy the oracle.
                field = b'"Interpreter":"CALLER_SUPPLIED"'
                self.assertEqual(data.count(field),1)
                counterfeit = data.replace(field,b'"Interpreter":"CALLER_REPLACED"')
                with self.assertRaisesRegex(AssertionError,'^independent Describe input mismatch$'):
                    verify_delivery(expected,counterfeit,'sha256:'+hashlib.sha256(counterfeit).hexdigest())
                verify_delivery(expected,data,task['InputSHA256'])
                print('PASS independent bytes / reject rehashed Interpreter mutation / original bytes:',label,flush=True)
                evidence = json.loads(data); self.assertEqual(evidence['RunID'],start['RunID']); self.assertEqual(evidence['Unit']['URI'],source.as_uri())
                self.assertEqual(evidence['Unit']['SourceDigest'],source_digest)
                self.assertEqual(evidence['Request']['envelope']['admission_id'],evidence['Unit']['ID'])
                self.assertEqual(evidence['LeadID'],start['RunID']+'-000000')
                self.assertEqual(evidence['Accounting']['Disposition'],'OBSERVED')
                self.assertEqual(len(fixture.with_suffix('.launch').read_text().splitlines()),1)
                print('PASS same-run admission + fresh exact read:',label,len(data),task['InputSHA256'],flush=True)

if __name__ == '__main__': unittest.main()
