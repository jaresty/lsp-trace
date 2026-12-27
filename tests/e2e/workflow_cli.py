#!/usr/bin/env python3
"""Live, external-CLI acceptance on a disposable two-function workspace only."""
from pathlib import Path
import json
import base64
import hashlib
import shlex
import sys
import os
import tempfile
from workflow_binary import resolve_binary
from workflow_receipts import ChildRecorder, evidence_directory

ROOT = Path(__file__).resolve().parents[2]
GOPLS = os.environ.get('MINIMAL_LIVE_GOPLS', '')
if not GOPLS or not Path(GOPLS).is_absolute():
    raise SystemExit('set MINIMAL_LIVE_GOPLS to the installed absolute executable')
env = os.environ.copy()
env.pop('GORACE', None)
env.update(GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOWORK='off',
           GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly', GOENV='off')
BINARY = resolve_binary(ROOT, env)  # Resolve once, before offline PATH removal.
if not BINARY.is_file():
    raise SystemExit('build the selected executable first: ' + str(BINARY))
evidence = evidence_directory(ROOT, env)
env['MINIMAL_EVIDENCE_DIR'] = str(evidence)
recorder = ChildRecorder(evidence, 'cli')
log = []
try:
    with tempfile.TemporaryDirectory(prefix='lsp-minimal-live-') as temporary:
        base = Path(temporary).resolve()
        source, store, configdir = base / 'source', base / 'store', base / 'config' / 'lsp-trace'
        for path in (source, store, configdir):
            path.mkdir(parents=True)
        (source / 'go.mod').write_text('module example.invalid/tiny\n\ngo 1.27.4\n')
        (source / 'tiny.go').write_text('package tiny\nfunc Caller() int { if false { return Caller() }; return Callee() + Callee() }\nfunc Callee() int { return 7 }\n')
        env.update(XDG_CONFIG_HOME=str(configdir.parent), GOPLSCACHE=str(base / 'gopls-cache'))
        config = configdir / 'config.toml'
        store_config = 'artifact_store = ' + json.dumps(str(store)) + '\n'
        config.write_text(store_config + 'default_profile = "go"\n[profiles.go]\ncommand = ' + json.dumps(GOPLS) + '\n')
        destination = base / 'inventory'

        def call(args, success=True, text=False, stdin=None):
            snapshot = destination / 'inventory.json'
            before = snapshot.read_bytes() if not success and snapshot.exists() else None
            result = recorder.run([str(BINARY), *map(str, args)], cwd=base, env=env, stdin=stdin)
            log.append('$ lsp-trace ' + ' '.join(map(str, args)))
            log.append('exit=' + str(result.returncode))
            if result.stderr:
                log.append(result.stderr.rstrip())
            if (result.returncode == 0) != success:
                raise AssertionError('unexpected CLI outcome: exit=' + str(result.returncode) + ' stderr=' + result.stderr + ' stdout=' + result.stdout[:1000])
            if not success:
                if before is not None:
                    assert snapshot.read_bytes() == before, 'refused operation changed persisted state'
                return result.stdout + result.stderr
            return result.stdout if text else json.loads(result.stdout)

        acquired = call(['census', source, destination])
        assert acquired['Status'] == 'ready' and acquired['Coverage']['EvidenceRecords'] >= 2
        assert not (destination / 'inventory.json.inventory-writer').exists()
        ambiguous_source = base / 'ambiguous-source'
        ambiguous_source.mkdir()
        (ambiguous_source / 'go.mod').write_text('module example.invalid/ambiguous\n\ngo 1.27.4\n')
        for package in ('a', 'b'):
            (ambiguous_source / package).mkdir()
            (ambiguous_source / package / 'shared.go').write_text('package ' + package + '\nfunc Shared() int { return 7 }\n')
        ambiguous_destination = base / 'ambiguous-inventory'
        ambiguity_acquired = call(['census', ambiguous_source, ambiguous_destination])
        assert ambiguity_acquired['Status'] == 'ready'
        ambiguous_source.rename(base / 'ambiguous-source-unavailable')
        log.append('PASS external CLI real census ready: ' + acquired['Run'])
        config.write_text(store_config)
        source.rename(base / 'source-unavailable')
        env['PATH'] = ''
        metadata = call(['inventory', 'read', destination])
        assert metadata['Run'] == acquired['Run'] and 'DEFERRED' in metadata['ReferenceValidation']
        export = call(['inventory', 'read', destination, '{"Export":{}}'])
        assert 'GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED' in export['ReferenceValidation']
        assert export['References']['ContentValidation'] == 'DEFERRED_NOT_READ'
        log.append('PASS external CLI offline global replay; source unavailable, provider config removed, PATH empty')
        # Expansion acceptance starts at the public boundary, before owner changes.
        selected = call(['inventory', 'read', destination,
                         json.dumps({'Discovery': {'Name': 'Caller', 'Page': {'Size': 1}}})])
        assert selected['Discovery']['Matches'] == 1
        assert selected['Discovery']['Availability'] == 'AVAILABLE'
        log.append('PASS offline exact discovery')
        # Exact public selections always reopen through a fresh CLI process.
        def read(selection=None):
            return call(['inventory', 'read', destination] + ([] if selection is None else [json.dumps(selection)]))
        def index():
            return read({'Index': {'Size': 100}})['Index']
        run = acquired['Run']
        def submit(task, answer, success=True):
            return call(['inventory', 'submit', destination, run, task['ID'], task['Revision'], answer['Actor'], '-'],
                        success, stdin=json.dumps(answer))
        def actor(task, role, variant='valid'):
            p = recorder.run([sys.executable, str(Path(__file__).with_name('workflow_actor.py')), str(BINARY),
                              str(destination), run, json.dumps(task), role, variant],
                             env=env, cwd=base, check=True)
            value = json.loads(p.stdout)
            log.append('ACTOR EVIDENCE ' + json.dumps(value['Evidence'], sort_keys=True))
            return value['Answer']
        def packet(task, members=None):
            all_parts, cursor = [], ''
            while True:
                q = {'Packet': {'Task': task, 'Page': {'Size': 1, 'After': cursor}}}
                if members is not None:
                    q['Packet']['Members'] = members
                v = read(q)
                all_parts.extend(v['Packet']['Parts'])
                cursor = v['Page']['Next']
                if not cursor:
                    break
            p = v['Packet']; p['Parts'] = all_parts
            return p
        first = index()[0]['Task']
        p = packet(first)
        root = next(part for part in p['Parts'] if part['Section'] == 'root')
        content = base64.b64decode(root['Content'])
        assert root['Status'] == 'COMPLETE' and root['Total'] == len(content)
        assert root['SHA256'] == 'sha256:' + hashlib.sha256(content).hexdigest()
        assert content in (b'func Caller() int { if false { return Caller() }; return Callee() + Callee() }', b'func Callee() int { return 7 }')
        assert not any(part['Section'] == 'member' for part in p['Parts'])
        other = next(m['ID'] for m in export['References']['Members'] if m['ID'] != p['Root'])
        context_packet = packet(first, [other])
        member = next(part for part in context_packet['Parts'] if part['Section'] == 'member')
        member_bytes = base64.b64decode(member['Content'])
        assert member['MemberID'] == other and member['Status'] == 'COMPLETE'
        assert member['SHA256'] == 'sha256:' + hashlib.sha256(member_bytes).hexdigest()
        assert member_bytes != content and context_packet['RequestID'] != p['RequestID']
        cursor = read({'Packet': {'Task': first, 'Page': {'Size': 1}}})['Page']['Next']
        assert 'stale' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Members': [other], 'Page': {'After': cursor}}})], False)
        assert 'invalid' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Members': ['not-a-member']}})], False)
        selected_member = next(m for m in export['References']['Members'] if m['ID'] == p['Root'])
        source_object = store / selected_member['Source']['Digest'].removeprefix('sha256:')
        source_raw = source_object.read_bytes()
        for corrupt in (False, True):
            if corrupt:
                source_object.write_bytes(b'x' * len(source_raw))
            else:
                source_object.unlink()
            read()  # Metadata does not claim source-body validation.
            q = json.dumps({'Packet': {'Task': first, 'Page': {'Size': 1}}})
            refused = call(['inventory', 'read', destination, q], False)
            assert ('CORRUPT' if corrupt else 'MISSING') in refused
            source_object.write_bytes(source_raw)
        assert packet(first)['RequestID'] == p['RequestID']
        assignment = call(['inventory', 'assignment', destination, run, first['ID'], first['Revision'], first['Evidence'], first['Kind'], '--size', 1], text=True)
        assert 'Page.Next:' in assignment and 'Controlled' not in assignment
        log.append('PASS selected exact root bytes/digest, paged assignment, missing/corrupt selected source refused without fallback')

        for verb, name in [('callees', 'Caller'), ('callers', 'Callee'), ('callees', 'Callee'), ('callers', 'Caller')]:
            answer = call(['inspect', destination, verb, name, '--size', 1, '--json'])
            assert answer['Graph']['Relations']['Kind'] == 'graph'
            assert answer['Observations']['Relations']['Kind'] == 'observations'
            summary = answer['Graph']['Relations']['Summary']['Directions']
            log.append('RELATION ' + verb + ' ' + name + ' ' + json.dumps(summary))
            if verb == 'callees' and name == 'Caller':
                assert answer['Graph']['Page']['Total'] >= 2
                assert answer['Observations']['Page']['Total'] >= 2
                assert answer.get('Next')
                # End cursors preserve independent section navigation.
                while answer.get('Next'):
                    answer = call(shlex.split(answer['Next'])[1:])
            if verb == 'callees' and name == 'Callee':
                assert any(s['SuccessfulEmptyUses'] > 0 for s in summary)
            if verb == 'callers':
                # Default census up=0: graph context is not a provider incoming query.
                assert all(s['OperationUses'] == 0 and s['SuccessfulEmptyUses'] == 0 for s in summary)
                assert all(s['State'] in ('FRONTIER', 'UNKNOWN') for s in summary)
        ambiguous = call(['inspect', ambiguous_destination, 'callers', 'Shared', '--size', 1, '--json'], False)
        assert 'Ambiguous retained name' in ambiguous
        refined = call(['inspect', ambiguous_destination, 'callers', 'Shared', '--file', 'a/shared.go', '--json'])
        assert refined['Discovery']['Discovery']['Matches'] == 1
        assert 'Not found in retained capture' in call(['inspect', destination, 'callers', 'Missing', '--json'], False)
        discovery = read({'Discovery': {'Page': {'Size': 1}}})
        assert discovery['Discovery']['Ambiguous'] and discovery['Discovery']['Matches'] == 2
        more = read({'Discovery': {'Page': {'Size': 1, 'After': discovery['Page']['Next']}}})
        assert more['Page']['Next'] == ''
        assert more['Discovery']['Candidates'][0]['NodeID'] != discovery['Discovery']['Candidates'][0]['NodeID']
        assert 'stale' in call(['inventory', 'read', destination, json.dumps({'Discovery': {'Name': 'Caller', 'Page': {'After': discovery['Page']['Next']}}})], False)
        log.append('PASS offline incoming/outgoing, successful-empty, absent, ambiguous discovery and bound pagination; graph/observations remain separate')

        # Every author/reviewer reads its own packet in a separate process.
        stale_index = read({'Index': {'Size': 1}})['Page']['Next']
        first_answer = actor(first, 'author', 'wrong')
        submitted = submit(first, first_answer)
        assert not submitted['Receipt']['Duplicate']
        assert submit(first, first_answer)['Receipt']['Duplicate']
        changed = dict(first_answer, Actor='different-execution')
        assert 'stale' in submit(first, changed, False)
        assert 'stale' in call(['inventory', 'read', destination, json.dumps({'Index': {'After': stale_index}})], False)
        assert 'stale' in call(['inventory', 'assignment', destination, run, first['ID'], first['Revision'], first['Evidence'], first['Kind']], False)
        review = next(row['Task'] for row in index() if row['Evidence'] == first['Evidence'])
        decision = actor(review, 'reviewer')
        assert not decision['Review']['Approve']
        assert 'invalid' in submit(review, dict(decision, Actor=first_answer['Actor']), False)
        submit(review, decision)
        rejected = read({'Rejection': first['Evidence']})['Rejection']
        assert rejected['Feedback']['Candidate'] == decision['Review']['Candidate']
        correction = next(row['Task'] for row in index() if row['Evidence'] == first['Evidence'])
        assert packet(correction)['RejectionReading']['Rejection'] == first['Evidence']
        log.append('PASS independent-process rejection, author-only correction evidence, self-review refusal, stale task/cursor and exact duplicate handling')

        for row in index():
            task = row['Task']
            answer = actor(task, 'author')
            # Exercise the baseline author convenience adapter with exact bytes.
            description_path = base / 'description.json'
            description_path.write_bytes(base64.b64decode(answer['Description']))
            call(['inventory', 'respond', destination, run, task['ID'], task['Revision'], answer['Actor'], 'describe', description_path], text=True)
            review = next(x['Task'] for x in index() if x['Evidence'] == task['Evidence'])
            approval = actor(review, 'reviewer')
            assert approval['Review']['Approve']
            reason_path = base / 'reason.txt'; reason_path.write_text(approval['Review']['Reason'])
            call(['inventory', 'respond', destination, run, review['ID'], review['Revision'], approval['Actor'], 'approve', approval['Review']['Candidate'], reason_path], text=True)
            assert read({'Rejection': task['Evidence']}).get('Rejection') == (rejected if task['Evidence'] == first['Evidence'] else None)
        completed = read()
        assert completed['Coverage']['Pending'] == 0 and completed['Next']['Kind'] == 'group-propose'
        log.append('PASS real assignments, grounded controlled descriptions, correction and separately executed evidence-reading reviewers; all descriptions reopened approved')
        groups = read({'Grouping': True})['Grouping']
        proposal = actor(groups['Task'], 'group-author')
        submit(groups['Task'], proposal)
        groups = read({'Grouping': True})['Grouping']
        rejection = actor(groups['Task'], 'group-reviewer', 'reject')
        assert 'invalid' in submit(groups['Task'], dict(rejection, Actor=proposal['Actor']), False)
        submit(groups['Task'], rejection)
        groups = read({'Grouping': True})['Grouping']
        assert groups['Rejection']['Candidate']['ID'] == rejection['Review']['Candidate']
        proposal = actor(groups['Task'], 'group-author')
        submit(groups['Task'], proposal)
        groups = read({'Grouping': True})['Grouping']
        approval = actor(groups['Task'], 'group-reviewer')
        submit(groups['Task'], approval)
        groups = read({'Grouping': True})['Grouping']
        assert len(groups['Groups']) == 1 and len(groups['History']) == 1 and not groups['Stale']
        assert read()['Status'] == 'reviewed'
        browse = call(['inventory', 'browse', destination, run, 'list', '--size', 1], text=True)
        assert 'Page.Next:' in browse
        reviewed_before_correction = {}
        refs = export['References']
        def locator_range(r):
            return {end.title(): {axis.title(): value for axis, value in position.items()}
                    for end, position in r.items()}
        for row in index():
            approved = next(d for d in groups['History'][0]['Descriptions'] if d['Evidence'] == row['Evidence'])
            selection = {'Evidence': row['Evidence'], 'Candidate': approved['Candidate'], 'Revision': row['ReviewedRevision']}
            reviewed_view = read({'Reviewed': selection})
            result = reviewed_view['Reviewed']
            assert result['Description'] == approved['Description']
            assert result['Bytes'] == len(base64.b64decode(result['Description']))
            assert result['SHA256'] == 'sha256:' + hashlib.sha256(base64.b64decode(result['Description'])).hexdigest()
            tasks = [t for t in refs['Tasks'] if t['Ref'] == row['Evidence']]
            assert len(tasks) == 1
            roots = [m for m in refs['Members'] if m['ID'] == tasks[0]['Root']]
            assert len(roots) == 1
            root_metadata = roots[0]
            sources = [s for s in refs['Sources'] if s['URI'] == root_metadata['URI']]
            assert len(sources) == 1 and sources[0]['Object'] == root_metadata['Source']
            whole_digest = root_metadata['Source']['Digest']
            assert result['Source'] == {
                'Version': 'lsp-trace.private.source-admission.v1', 'ID': row['Evidence'],
                'InputID': root_metadata['ID'], 'SymbolID': root_metadata['ID'],
                'URI': root_metadata['URI'], 'SourceDigest': whole_digest, 'Revision': whole_digest,
                'Privacy': '', 'Workspace': refs['Workspace'],
                'SessionID': refs['Context']['session_id'], 'Generation': refs['Context']['generation'],
                'PositionEncoding': refs['Context']['position_encoding'], 'DocumentVersion': 'NOT_REPORTED',
                'DisplayRange': locator_range(root_metadata['Range']),
                'SelectionRange': locator_range(root_metadata['SelectionRange']),
                'ClaimCeiling': 'SOURCE_UNIT_ONLY;AUTHORITY_0;ACCEPTED_FALSE;IDENTITY_UNRESOLVED;COMPLETENESS_UNKNOWN;ABSENCE_PROHIBITED',
            }
            assert result['Source']['SourceDigest'] not in (result['SHA256'], root['SHA256'])
            assert result['Candidate'] == selection['Candidate'] and result['Revision'] == selection['Revision']
            assert result['Task'] == row['Task'] and not result['Pending']
            assert result['AdditionalReading']['Evidence'] == [row['Evidence']]
            assert 'DEFERRED' in reviewed_view['ReferenceValidation']
            assert not reviewed_view.get('ReferenceGlobalDependencies') and not reviewed_view.get('ReferenceContentVerified')
            assert not {'Body', 'Trace', 'Request'} & (result.keys() | result['Source'].keys())
            # Fresh ordinary reopen still admits acquisition metadata, but neither
            # selected source nor global evidence objects are needed by Reviewed.
            unavailable = {store / whole_digest.removeprefix('sha256:')}
            unavailable.update(store / d['Digest'].removeprefix('sha256:') for d in export['ReferenceGlobalDependencies'])
            retained = {path: path.read_bytes() for path in unavailable}
            snapshot_before = (destination / 'inventory.json').read_bytes()
            try:
                for path in retained:
                    path.unlink()
                assert read({'Reviewed': selection}) == reviewed_view
                assert (destination / 'inventory.json').read_bytes() == snapshot_before
            finally:
                for path, raw in retained.items():
                    path.write_bytes(raw)
            reviewed_before_correction[row['Evidence']] = (selection, result)
            call(['inventory', 'browse', destination, run, 'show', row['Evidence'], selection['Candidate'], selection['Revision']], text=True)
        structure = read({'Structure': True})
        assert structure['Structure']['Proposal'] and structure['ReferenceEvidence']
        log.append('PASS grouping proposal/rejection/correction/independent-process approval, reviewed reopen, lossless reviewed reading and browse; structural nominations remain provisional')
        # A new description invalidates current grouping without erasing history.
        row = index()[0]
        submit(row['Task'], actor(row['Task'], 'author'))
        old_selection, old_reviewed = reviewed_before_correction[row['Evidence']]
        pending_reviewed = read({'Reviewed': old_selection})['Reviewed']
        assert pending_reviewed['Pending'] and pending_reviewed['Task']['Kind'] == 'review'
        assert pending_reviewed['Task'] == next(x['Task'] for x in index() if x['Evidence'] == row['Evidence'])
        for field in ('Description', 'Bytes', 'SHA256', 'Candidate', 'Revision', 'Source', 'AdditionalReading'):
            assert pending_reviewed[field] == old_reviewed[field]
        stale_groups = read({'Grouping': True})['Grouping']
        assert stale_groups['Stale'] and not stale_groups['Groups'] and len(stale_groups['History']) == 1
        review = next(x['Task'] for x in index() if x['Evidence'] == row['Evidence'])
        submit(review, actor(review, 'reviewer'))
        groups = read({'Grouping': True})['Grouping']
        submit(groups['Task'], actor(groups['Task'], 'group-author'))
        groups = read({'Grouping': True})['Grouping']
        submit(groups['Task'], actor(groups['Task'], 'group-reviewer'))
        assert read()['Status'] == 'reviewed'
        assert len(read({'Grouping': True})['Grouping']['History']) == 2
        log.append('PASS post-approval description correction stales grouping; historical revisions preserved and regrouped')
        acquisition = store / ('inventory-provider-' + export['References']['Acquisition']['ID'] + '.json')
        raw = acquisition.read_bytes()
        acquisition.unlink()
        call(['inventory', 'read', destination], False)
        acquisition.write_bytes(b'x' * len(raw))
        call(['inventory', 'read', destination], False)
        acquisition.write_bytes(raw)
        global_object = store / export['ReferenceGlobalDependencies'][0]['Digest'].removeprefix('sha256:')
        raw = global_object.read_bytes()
        global_object.unlink()
        call(['inventory', 'read', destination])  # metadata makes no global-object promise
        call(['inventory', 'read', destination, '{"Export":{}}'], False)
        global_object.write_bytes(b'x' * len(raw))
        call(['inventory', 'read', destination, '{"Export":{}}'], False)
        global_object.write_bytes(raw)
        call(['inventory', 'read', destination, '{"Export":{}}'])
        log.append('PASS external CLI missing/corrupt metadata and global-object controls; restored replay passed')
except BaseException as failure:
    log.append('FAIL ' + repr(failure))
    raise
finally:
    (evidence / 'workflow-cli.txt').write_text('\n'.join(log) + '\n', encoding='utf-8')
    print('\n'.join(log))
