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
from workflow_partition import full_pages, collect_structure, collect_packet, check_partition, check_packet, packet_sections, preserve_owner_fixture, EXPECTED_BODIES
from workflow_owners import initialize_owners
from workflow_readable import prepare_bridge, native_json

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
prepare_bridge(ROOT, evidence, env)
os.environ['MINIMAL_READABLE_BRIDGE'] = env['MINIMAL_READABLE_BRIDGE']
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
        census_directory, structure_directory, destination = base / 'census', base / 'structure', base / 'inventory'

        def call(args, success=True, text=False, stdin=None):
            snapshot = destination / 'inventory.json'
            before = snapshot.read_bytes() if not success and snapshot.exists() else None
            result = recorder.run([str(BINARY), *map(str, args)], cwd=base, env=env, stdin=stdin)
            preserve_owner_fixture(evidence, args, store)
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

        fixture_source = (source / 'tiny.go').read_bytes()
        (evidence / 'tiny.go').write_bytes(fixture_source)
        ambiguous_source = base / 'ambiguous-source'
        ambiguous_source.mkdir()
        (ambiguous_source / 'go.mod').write_text('module example.invalid/ambiguous\n\ngo 1.27.4\n')
        for package in ('a', 'b'):
            (ambiguous_source / package).mkdir()
            (ambiguous_source / package / 'shared.go').write_text('package ' + package + '\nfunc Shared() int { return 7 }\n')
        ambiguous_census = base / 'ambiguous-census'
        ambiguous_structure = base / 'ambiguous-structure'
        ambiguous_destination = base / 'ambiguous-inventory'
        primary, ambiguity = initialize_owners(call, [
            (source, census_directory, structure_directory, destination),
            (ambiguous_source, ambiguous_census, ambiguous_structure, ambiguous_destination),
        ], config, store_config, env)
        captured, acquired = primary['census'], primary['inventory']
        ambiguity_captured, ambiguity_acquired = ambiguity['census'], ambiguity['inventory']
        assert ambiguity_acquired['Status'] == 'ready'
        assert ambiguity['export']['References']['Acquisition'] == ambiguity_captured['Evidence']
        def read(selection=None):
            return call(['inventory', 'read', destination] + ([] if selection is None else [json.dumps(selection)]))
        def index():
            return full_pages(read, 'Index')
        # Both workspaces and provider configuration are already unavailable.
        # ChildRecorder persists exact Structure/native payloads, selected binding
        # export and every index/coverage page before fixture assertions.
        initial_structure = collect_structure(read)
        initial_export = read({'Export': {}})
        assert initial_export['References']['Acquisition'] == captured['Evidence']
        initial_index = index()
        full_pages(read, 'Coverage')
        fixture_tasks = check_partition(initial_structure, initial_export['References'], initial_index,
                                        (source / 'tiny.go').as_uri(), fixture_source)
        assert acquired['Status'] == 'ready' and acquired['Coverage'] == initial_structure['Coverage']
        assert not (destination / 'inventory.json.inventory-writer').exists()
        log.append('PASS external CLI independent owners ready offline: ' + acquired['Run'])
        log.append('PASS both refactor directions use the primary retained census offline')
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
        def packet(task, members=None, sections=None):
            return collect_packet(read, task, members, sections)
        first = index()[0]['Task']
        p = packet(first)
        root = next(part for part in p['Parts'] if part['Section'] == 'root')
        content = packet_sections(p['Parts'])['root', '-']
        assert root['Status'] == 'COMPLETE' and root['Total'] == len(content)
        assert root['SHA256'] == 'sha256:' + hashlib.sha256(content).hexdigest()
        assert [m['ID'] for m in native_json(content)] == p['Roots']
        bodies, _ = check_packet(p, export['References'], packet_sections(p['Parts']))
        # Additional context may come from another community; it is not a root
        # impersonation and must retain its own source identity/body.
        other = next(m['ID'] for m in export['References']['Members'] if m['ID'] != p['Members'][0])
        body_packet = packet(first, [other])
        body_sections = packet_sections(body_packet['Parts'])
        assert set(body_sections) == {('member', other)}, 'Members-only request added metadata or other bodies'
        assert not body_packet.get('Instructions')
        context_packet = packet(first, [other], [
            {'Section': 'dependencies', 'MemberID': '-'},
            {'Section': 'member-info', 'MemberID': other},
        ])
        member = next(part for part in context_packet['Parts'] if part['Section'] == 'member' and part['MemberID'] == other)
        member_bytes = packet_sections(context_packet['Parts'])['member', other]
        assert member['MemberID'] == other and member['Status'] == 'COMPLETE'
        assert member['SHA256'] == 'sha256:' + hashlib.sha256(member_bytes).hexdigest()
        context_sections = packet_sections(context_packet['Parts'])
        assert set(context_sections) == {('member', other), ('dependencies', '-'), ('member-info', other)}
        assert not context_packet.get('Instructions')
        assert member_bytes == body_sections['member', other]
        assert context_packet['RequestID'] != body_packet['RequestID']
        endpoints = native_json(context_sections['dependencies', '-'])['Endpoints']
        other_name = next(n['Node']['name'] for n in endpoints if n['ID'] == other)
        assert member_bytes == EXPECTED_BODIES[other_name] and context_packet['RequestID'] != p['RequestID']
        assert native_json(context_sections['member-info', other]) == next(m for m in export['References']['Members'] if m['ID'] == other)
        log.append('PASS precise body-only selection and explicit dependencies/member-info union; no automatic metadata')
        cursor = read({'Packet': {'Task': first, 'Page': {'Size': 1}}})['Page']['Next']
        assert 'stale' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Members': [other], 'Page': {'After': cursor}}})], False)
        assert 'invalid' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Members': ['not-a-member']}})], False)
        selected_member = next(m for m in export['References']['Members'] if m['ID'] == p['Roots'][0])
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
        stale_index = 'index/' + read({'Index': {'Size': 1}})['Page']['Revision'] + '/0'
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
        assert 'stale' in submit(review, dict(decision, Actor=first_answer['Actor']), False)
        submit(review, decision)
        rejected = read({'Rejection': first['Evidence']})['Rejection']
        assert rejected['Feedback']['Candidate'] == decision['Review']['Candidate']
        correction = next(row['Task'] for row in index() if row['Evidence'] == first['Evidence'])
        assert packet(correction)['RejectionReading']['Rejection'] == first['Evidence']
        log.append('PASS independent-process rejection, author-only correction evidence, self-review refusal, stale task/cursor and exact duplicate handling')

        completed_evidence = set()
        for row in index():
            task = row['Task']
            assert task['Kind'] == 'describe' and row['Evidence'] in fixture_tasks
            selected_packet = packet(task)
            check_packet(selected_packet, export['References'], packet_sections(selected_packet['Parts']))
            answer = actor(task, 'author')
            # Exercise the baseline author convenience adapter with exact bytes.
            description_path = base / 'description.json'
            description_path.write_bytes(base64.b64decode(answer['Description']))
            call(['inventory', 'respond', destination, run, task['ID'], task['Revision'], answer['Actor'], 'describe', description_path, '--assignment', answer['Assignment']], text=True)
            review = next(x['Task'] for x in index() if x['Evidence'] == task['Evidence'])
            approval = actor(review, 'reviewer')
            assert approval['Review']['Approve']
            reason_path = base / 'reason.txt'; reason_path.write_text(approval['Review']['Reason'])
            call(['inventory', 'respond', destination, run, review['ID'], review['Revision'], approval['Actor'], 'approve', approval['Review']['Candidate'], reason_path, '--assignment', approval['Assignment']], text=True)
            assert read({'Rejection': task['Evidence']}).get('Rejection') == (rejected if task['Evidence'] == first['Evidence'] else None)
            completed_evidence.add(row['Evidence'])
        assert completed_evidence == set(fixture_tasks)
        completed = read()
        assert completed['Coverage']['Reviewed'] == len(fixture_tasks)
        assert completed['Coverage']['Pending'] == 0 and completed['Next']['Kind'] == 'group-propose'
        log.append('PASS mechanical fixture assignments/corrections and separately executed checks for every actual community; not genuine semantic approval')
        groups = read({'Grouping': True})['Grouping']
        proposal = actor(groups['Task'], 'group-author')
        submit(groups['Task'], proposal)
        groups = read({'Grouping': True})['Grouping']
        rejection = actor(groups['Task'], 'group-reviewer', 'reject')
        assert 'stale' in submit(groups['Task'], dict(rejection, Actor=proposal['Actor']), False)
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
            bound = [next(m for m in refs['Members'] if m['ID'] == member) for member in tasks[0]['Members']]
            assert result['Sources'] == bound and 'Source' not in result
            assert tasks[0] == fixture_tasks[row['Evidence']]
            for member in bound:
                sources = [source for source in refs['Sources'] if source['URI'] == member['URI']]
                assert len(sources) == 1 and sources[0]['Object'] == member['Source']
                assert member['PositionEncoding'] == refs['Context']['position_encoding']
                assert member['NodeID'] and member['Source']['Digest'] != result['SHA256']
            assert result['Candidate'] == selection['Candidate'] and result['Revision'] == selection['Revision']
            assert result['Task'] == row['Task'] and not result['Pending']
            assert result['AdditionalReading']['Evidence'] == [row['Evidence']]
            assert 'DEFERRED' in reviewed_view['ReferenceValidation']
            assert not reviewed_view.get('ReferenceGlobalDependencies') and not reviewed_view.get('ReferenceContentVerified')
            assert not {'Body', 'Trace', 'Request'} & result.keys()
            assert all(not {'Body', 'Trace', 'Request'} & member.keys() for member in result['Sources'])
            # Current-format fresh reopen replays global admission even for
            # metadata-only Reviewed delivery. Missing dependencies must refuse it.
            unavailable = {store / member['Source']['Digest'].removeprefix('sha256:') for member in bound}
            unavailable.update(store / d['Digest'].removeprefix('sha256:') for d in export['ReferenceGlobalDependencies'])
            retained = {path: path.read_bytes() for path in unavailable}
            snapshot_before = (destination / 'inventory.json').read_bytes()
            try:
                for path in retained:
                    path.unlink()
                call(['inventory', 'read', destination, json.dumps({'Reviewed': selection})], False)
                assert (destination / 'inventory.json').read_bytes() == snapshot_before
            finally:
                for path, raw in retained.items():
                    path.write_bytes(raw)
            reviewed_before_correction[row['Evidence']] = (selection, result)
            call(['inventory', 'browse', destination, run, 'show', row['Evidence'], selection['Candidate'], selection['Revision']], text=True)
        structure = collect_structure(read)
        assert structure['Structure']['Proposal'] and structure['ReferenceEvidence']
        log.append('PASS grouping proposal/rejection/correction/independent-process approval, reviewed reopen, lossless reviewed reading and browse; structural nominations remain provisional')
        # Ordinary acquisition never automatically reopens approved descriptions.
        done = call(['inventory', 'read', destination, '--worker', 'completion-check',
                     '--request', 'completion-check'])
        assert done['Disposition'] == 'complete' and 'Assignment' not in done
        assert len(read({'Grouping': True})['Grouping']['History']) == 1
        # The actor deliberately acquires this exact current Task with --task.
        row = index()[0]
        submit(row['Task'], actor(row['Task'], 'author'))
        old_selection, old_reviewed = reviewed_before_correction[row['Evidence']]
        pending_reviewed = read({'Reviewed': old_selection})['Reviewed']
        assert pending_reviewed['Pending'] and pending_reviewed['Task']['Kind'] == 'review'
        assert pending_reviewed['Task'] == next(x['Task'] for x in index() if x['Evidence'] == row['Evidence'])
        for field in ('Description', 'Bytes', 'SHA256', 'Candidate', 'Revision', 'Sources', 'AdditionalReading'):
            assert pending_reviewed[field] == old_reviewed[field]
        stale_groups = read({'Grouping': True})['Grouping']
        assert stale_groups['Stale'] and not stale_groups['Groups'] and len(stale_groups['History']) == 1
        # The old successful complete request remains a receipt, not a fresh poll.
        retry = call(['inventory', 'read', destination, '--worker', 'completion-check',
                      '--request', 'completion-check'])
        assert retry == done
        review = next(x['Task'] for x in index() if x['Evidence'] == row['Evidence'])
        submit(review, actor(review, 'reviewer'))
        groups = read({'Grouping': True})['Grouping']
        submit(groups['Task'], actor(groups['Task'], 'group-author'))
        groups = read({'Grouping': True})['Grouping']
        submit(groups['Task'], actor(groups['Task'], 'group-reviewer'))
        assert read()['Status'] == 'reviewed'
        assert len(read({'Grouping': True})['Grouping']['History']) == 2
        log.append('PASS targeted post-approval correction stales grouping; durable history preserved and regrouped')
        assert export['References']['Acquisition'] == captured['Evidence'], 'negative control must target captured census'
        acquisition = store / ('census-native-' + captured['Evidence']['ID'] + '.json')
        raw = acquisition.read_bytes()
        assert len(raw) == captured['Evidence']['Bytes']
        assert hashlib.sha256(raw).hexdigest() == captured['Evidence']['ID']
        acquisition.unlink()
        call(['inventory', 'read', destination], False)
        acquisition.write_bytes(b'x' * len(raw))
        call(['inventory', 'read', destination], False)
        acquisition.write_bytes(raw)
        global_object = store / export['ReferenceGlobalDependencies'][0]['Digest'].removeprefix('sha256:')
        raw = global_object.read_bytes()
        global_object.unlink()
        call(['inventory', 'read', destination], False)  # fresh reopen requires global admission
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
