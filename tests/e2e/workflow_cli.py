#!/usr/bin/env python3
"""Live, external-CLI acceptance on a disposable two-function workspace only."""
from pathlib import Path
import json
import base64
import hashlib
import sys
import os
import tempfile
import shutil
import stat
from workflow_git_fixture import damaged_loose_object
from workflow_binary import resolve_binary
from workflow_receipts import ChildRecorder, evidence_directory
from workflow_partition import full_pages, collect_structure, collect_packet, collect_capture_reading, check_partition, check_packet, packet_sections, preserve_owner_fixture, EXPECTED_BODIES, native_range
from workflow_owners import initialize_owners, query_plan
from workflow_readable import prepare_bridge, native_json, codec_bytes

ROOT = Path(__file__).resolve().parents[2]
GOPLS = os.environ.get('MINIMAL_LIVE_GOPLS', '')
if not GOPLS or not Path(GOPLS).is_absolute():
    raise SystemExit('set MINIMAL_LIVE_GOPLS to the installed absolute executable')
env = os.environ.copy()
env.pop('GORACE', None)
env.update(GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOWORK='off',
           GOTELEMETRY='off', GOPACKAGESDRIVER='off', GOFLAGS='-mod=readonly', GOENV='off')
BINARY = resolve_binary(ROOT, env)  # Resolve once; all host/actor invocations use this exact executable.
if not BINARY.is_file():
    raise SystemExit('build the selected executable first: ' + str(BINARY))
evidence = evidence_directory(ROOT, env)
env['MINIMAL_EVIDENCE_DIR'] = str(evidence)
prepare_bridge(ROOT, evidence, env)
os.environ['MINIMAL_READABLE_BRIDGE'] = env['MINIMAL_READABLE_BRIDGE']
recorder = ChildRecorder(evidence, 'cli')
log = []
try:
    with tempfile.TemporaryDirectory(prefix='lsp-minimal-live-', dir=evidence) as temporary:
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
        census_directory, destination = base / 'census', base / 'inventory'

        def call(args, success=True, text=False, stdin=None):
            selected_directory = Path(args[2]) if len(args) > 2 and args[0] == 'inventory' else destination
            snapshot = selected_directory / 'inventory.json'
            before = snapshot.read_bytes() if not success and snapshot.exists() else None
            result = recorder.run([str(BINARY), *map(str, args)], cwd=base, env=env, stdin=stdin,
                                  expected_success=success)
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
        # These repositories are owned disposable fixtures, never the checkout.
        git = shutil.which('git', path=env.get('PATH'))
        assert git and Path(git).is_absolute(), 'installed Git is required'
        for workspace in (source, ambiguous_source):
            for args in (['init'], ['config', 'core.autocrlf', 'false'], ['add', '--all'],
                         ['-c', 'user.name=Controlled Fixture', '-c', 'user.email=fixture@example.invalid',
                          '-c', 'commit.gpgsign=false', 'commit', '-m', 'controlled capture fixture']):
                recorder.run([git, '-C', str(workspace), *args], cwd=base, env=env, check=True)
            clean = recorder.run([git, '-C', str(workspace), 'status', '--porcelain'], cwd=base, env=env, check=True)
            assert not clean.stdout.strip()
        primary_plan, ambiguous_plan = base / 'queries.json', base / 'ambiguous-queries.json'
        primary_plan.write_text(json.dumps(query_plan(source, [('tiny.go', 1, 5), ('tiny.go', 2, 5)])))
        ambiguous_plan.write_text(json.dumps(query_plan(ambiguous_source, [('a/shared.go', 1, 5), ('b/shared.go', 1, 5)])))
        primary, ambiguity = initialize_owners(call, [
            (source, census_directory, primary_plan, destination),
            (ambiguous_source, ambiguous_census, ambiguous_plan, None),
        ], config, store_config, env)
        captured, acquired = primary['census'], primary['inventory']
        ambiguity_captured = ambiguity['census']
        assert (census_directory / 'capture.json').exists() and (ambiguous_census / 'capture.json').exists()
        obsolete_destination = base / 'obsolete-start'
        assert not obsolete_destination.exists()
        inventory_before = (destination / 'inventory.json').read_bytes()
        # call(..., False) explicitly requires nonzero exit; the parser returns
        # current usage, not an echo of the retired flag.
        refusal = call(['inventory', 'start', census_directory, obsolete_destination, '--structure', 'unused'], False)
        assert 'inventory start CAPTURE_DIRECTORY INVENTORY_DIRECTORY [--subject OCCURRENCE_TOKEN ...]' in refusal
        assert not obsolete_destination.exists(), 'refused start created output'
        assert (destination / 'inventory.json').read_bytes() == inventory_before
        def read(selection=None):
            return call(['inventory', 'read', destination] + ([] if selection is None else [json.dumps(selection)]))
        def index():
            return full_pages(read, 'Index')
        # Working source/provider configuration are gone; pinned Git and capture manifests remain.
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
        assert export['ReferenceValidation'] == 'EXACT_CAPTURE_REPLAY_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY'
        assert export['References']['ContentValidation'] == 'DEFERRED_NOT_READ'
        log.append('PASS external CLI offline exact capture replay; source content validated only on selection; working files/provider config removed, pinned Git and capture manifests retained')
        # Expansion acceptance starts at the public boundary, before owner changes.
        selected = call(['inventory', 'read', destination,
                         json.dumps({'Discovery': {'Name': 'Caller', 'Page': {'Size': 1}}})])
        assert selected['Discovery']['Availability'] == 'UNAVAILABLE'
        assert not selected['Discovery']['Candidates'] and 'StructureRead' in selected['Discovery']['Reason']
        log.append('PASS explicit unsupported legacy projection; positive capture APIs checked separately')
        # Exact public selections always reopen through a fresh CLI process.
        run = acquired['Run']
        def submit(task, answer, success=True):
            return call(['inventory', 'submit', destination, run, task['ID'], task['Revision'], answer['Actor'], '-'],
                        success, stdin=json.dumps(answer))
        def actor(task, role, variant='valid', directory=None, actor_run=None, details=False):
            p = recorder.run([sys.executable, str(Path(__file__).with_name('workflow_actor.py')), str(BINARY),
                              str(directory or destination), actor_run or run, json.dumps(task), role, variant],
                             env=env, cwd=base, check=True)
            value = json.loads(p.stdout)
            log.append('ACTOR EVIDENCE ' + json.dumps(value['Evidence'], sort_keys=True))
            return value if details else value['Answer']
        def packet(task, members=None, sections=None):
            return collect_packet(read, task, members, sections)
        first = index()[0]['Task']
        p = packet(first)
        root = next(part for part in p['Parts'] if part['Section'] == 'root')
        content = packet_sections(p['Parts'])['root', '-']
        assert root['Status'] == 'COMPLETE' and root['Total'] == len(content)
        assert root['SHA256'] == 'sha256:' + hashlib.sha256(content).hexdigest()
        assert [m['ID'] for m in native_json(content)] == p['Roots']
        # Export genuine canonical native bytes only after the complete section's
        # membership, digest and length checks. Never Python-reserialize it.
        retained_input = env.get('LSP_TRACE_READABLE_INPUT')
        if retained_input:
            native = codec_bytes(content, 'restore', env)
            assert native, 'empty native root section'
            target = Path(retained_input)
            assert target.is_absolute(), 'native section export must be absolute'
            target.write_bytes(native)
            target.with_suffix('.receipt.json').write_text(json.dumps({
                'binary_sha256': hashlib.sha256(BINARY.read_bytes()).hexdigest(),
                'section': 'root', 'member_id': '-', 'section_sha256': root['SHA256'],
                'section_bytes': root['Total'], 'roots': p['Roots'],
                'native_sha256': hashlib.sha256(native).hexdigest(), 'native_bytes': len(native),
            }, indent=2), encoding='utf-8')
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
        context = native_json(context_sections['dependencies', '-'])
        assert 'CaptureUnits' in context and 'Endpoints' not in context
        other_name = next(m['Provenance']['Name'] for m in export['References']['Members'] if m['ID'] == other)
        assert member_bytes == EXPECTED_BODIES[other_name] and context_packet['RequestID'] != p['RequestID']
        assert native_json(context_sections['member-info', other]) == next(m for m in export['References']['Members'] if m['ID'] == other)
        log.append('PASS precise body-only selection and explicit dependencies/member-info union; no automatic metadata')
        cursor = read({'Packet': {'Task': first, 'Page': {'Size': 1}}})['Page']['Next']
        assert 'stale' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Members': [other], 'Page': {'After': cursor}}})], False)
        assert 'invalid' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Members': ['not-a-member']}})], False)
        selected_member = next(m for m in export['References']['Members'] if m['ID'] == p['Roots'][0])
        provenance = selected_member['Provenance']
        blob = provenance['Source']['Blob']
        source_object = Path(provenance['Repository']['CommonDir']) / 'objects' / blob[:2] / blob[2:]
        assert source_object.is_file(), 'fixture must retain its actual loose Git blob'
        source_raw = source_object.read_bytes()
        source_mode = stat.S_IMODE(source_object.stat().st_mode)
        for corrupt in (False, True):
            with damaged_loose_object(source_object, corrupt=corrupt):
                # Fresh admission may refuse before packet delivery; do not claim
                # this reaches a later body or submit guard.
                q = json.dumps({'Packet': {'Task': first, 'Page': {'Size': 1}}})
                call(['inventory', 'read', destination, q], False)
            assert source_object.read_bytes() == source_raw
            restored_mode = stat.S_IMODE(source_object.stat().st_mode)
            if os.name == 'nt':
                assert restored_mode & stat.S_IWRITE == source_mode & stat.S_IWRITE
            else:
                assert restored_mode == source_mode
            assert packet(first)['RequestID'] == p['RequestID']
        assignment = call(['inventory', 'assignment', destination, run, first['ID'], first['Revision'], first['Evidence'], first['Kind'], '--size', 1], text=True)
        assert 'Page.Next:' in assignment and 'Controlled' not in assignment
        log.append('PASS selected exact root bytes/digest, paged assignment, missing/corrupt selected source refused without fallback')

        for verb, name in [('callees', 'Caller'), ('callers', 'Callee')]:
            refused = call(['inspect', destination, verb, name, '--json'], False)
            assert 'UNAVAILABLE' in refused or 'unavailable' in refused
        # Shared capture APIs own exact names/occurrences and the four independent
        # relationship facets. These positive assertions are not legacy substitutes.
        symbols = call(['census', 'symbols', census_directory, '--name', 'Caller'])
        caller_subjects = {s['Subject'] for s in symbols['Occurrences']}
        assert len(caller_subjects) == 1 and '' not in caller_subjects
        assert symbols['Capture']['Evidence'] == captured['Evidence']
        for symbol in symbols['Occurrences']:
            inspected = call(['census', 'symbol', census_directory, '--occurrence', symbol['Occurrence']])
            assert inspected['Symbol'] == symbol and symbol['Name'] == 'Caller'
        ambiguous = call(['census', 'symbols', ambiguous_census, '--name', 'Shared'])
        assert ambiguous['Capture']['Evidence'] == ambiguity_captured['Evidence']
        assert len({s['Subject'] for s in ambiguous['Occurrences']}) == 2
        assert len({s['Occurrence'] for s in ambiguous['Occurrences']}) == len(ambiguous['Occurrences'])
        refined = call(['census', 'symbols', ambiguous_census, '--name', 'Shared', '--path', 'a/shared.go'])
        assert refined['Occurrences'] and len({s['Subject'] for s in refined['Occurrences']}) == 1
        assert all(s['Path'] == 'a/shared.go' for s in refined['Occurrences'])
        missing = call(['census', 'symbols', census_directory, '--name', 'Missing'])
        assert not missing['Occurrences'] and missing['Availability']
        facets = {}
        for method in ('definition', 'references', 'incoming', 'outgoing'):
            facet = call(['census', 'relationships', census_directory, '--method', method])
            assert facet['Capture']['Evidence'] == captured['Evidence']
            facets[method] = facet
            # Filtering rows must not silently remove availability of other facets.
            assert len(facet['Availability']) == 4
        detail = initial_structure['Structure']['Proposal']
        assert facets['outgoing']['Occurrences'] == detail['Relationships']
        for method in ('definition', 'references', 'incoming'):
            assert not facets[method]['Occurrences'], 'disabled facet inferred from outgoing'
        outgoing = next(a for a in facets['outgoing']['Availability'] if a['Method'] == 'callHierarchy/outgoingCalls')
        assert any(a['Attempted'] and a['Outcome'] == 'empty' and a['RawResult'] == 'empty-array' for a in outgoing['Attempts'])
        for method in ('textDocument/definition', 'textDocument/references', 'callHierarchy/incomingCalls'):
            availability = next(a for a in facets['outgoing']['Availability'] if a['Method'] == method)
            assert not any(a['Attempted'] for a in availability['Attempts'] or [])
        # Host-supplied capture directory is explicit. It is NOT the global store
        # and is NOT a claim of manifest-free or product-generated command handoff.
        handed_reading = None
        for relationship in facets['outgoing']['Occurrences']:
            inspected = call(['census', 'relationship', census_directory, '--occurrence', relationship['Occurrence']])
            assert inspected['Relationship'] == relationship
            for component in relationship['Components']:
                if not component['Readable']:
                    continue
                first_page, body = collect_capture_reading(call, census_directory,
                                                          ['--relationship-source', component['Token']])
                assert first_page['Relationship']['Component'] == component
                assert first_page['Capture']['Evidence'] == captured['Evidence']
                (startline, startchar), (endline, endchar) = native_range(component['Range'])
                assert startline == endline
                assert body == fixture_source.splitlines()[startline][startchar:endchar]
                assert first_page['Source']['Source'] == component['Source']
                assert first_page['Source']['Repository'] == component['Repository']
                handed_reading = first_page
        assert handed_reading is not None
        call(['census', 'reading', ambiguous_census, '--after', handed_reading['Replay']], False)
        call(['census', 'relationship', census_directory, '--occurrence', handed_reading['Relationship']['Component']['Token']], False)
        call(['census', 'reading', census_directory, '--relationship-source', handed_reading['Relationship']['Component']['Token'],
              '--after', handed_reading['Replay']], False)
        old_path = env['PATH']
        try:
            env['PATH'] = ''
            call(['census', 'reading', census_directory, '--after', handed_reading['Replay']], False)
        finally:
            env['PATH'] = old_path
        collect_capture_reading(call, census_directory, ['--relationship-source', handed_reading['Relationship']['Component']['Token']])
        log.append('PASS capture symbols, independent facets, original relationship/component reading and native replay; host-supplied capture directory retained')

        # Dedicated passive pull: exact subjects guarantee two eligible tasks
        # without changing or predicting numerical community membership.
        pull_directory = base / 'pull-inventory'
        subject_args = []
        for member in export['References']['Members']:
            subject_args += ['--subject', member['Occurrence']]
        assert len(subject_args) == 4
        pull_started = call(['inventory', 'start', census_directory, pull_directory, *subject_args])
        pull_run = pull_started['Run']
        def pull_read(q):
            return call(['inventory', 'read', pull_directory, json.dumps(q)])
        pull_export = pull_read({'Export': {}})['References']
        assert pull_export['Acquisition'] == captured['Evidence'] and len(pull_export['Tasks']) == 2
        assert all(t['SelectorKind'] == 'subject' for t in pull_export['Tasks'])
        pull_structure = collect_structure(pull_read)
        assert not pull_structure['Structure'].get('Partition')
        assert pull_structure['Structure']['Proposal']['Request']['Mode'] == 'subjects'
        assert pull_structure['Structure']['Proposal']['Numerical'] is None
        pulled = actor(None, 'author', 'pull', directory=pull_directory, actor_run=pull_run, details=True)
        answer, receipt = pulled['Answer'], pulled['Evidence']
        assert receipt['PassivePull'] and receipt['Pages'] > 1 and receipt['MemberSHA256']
        pull_task = receipt['Task']; payload = json.dumps(answer)
        submit_args = ['inventory', 'submit', pull_directory, pull_run, pull_task['ID'], pull_task['Revision'], answer['Actor'], '-']
        call(submit_args, text=True, stdin=payload)  # Lose acknowledgement deliberately; receipt remains on disk.
        ack = call(submit_args, stdin=payload)
        assert ack['Receipt']['Duplicate'] and ack['Receipt']['Current']['Task']['Kind'] == 'review'
        original_description = base64.b64decode(answer['Description'])
        original_value = json.loads(original_description)
        changed_description = original_description + b' \n'
        assert changed_description != original_description
        assert json.loads(changed_description) == original_value
        changed_payload = dict(answer, Description=base64.b64encode(changed_description).decode())
        assert 'stale' in call(submit_args, False, stdin=json.dumps(changed_payload))
        request_args = ['inventory', 'read', pull_directory, '--worker', answer['Actor'], '--request', receipt['Request'], '--size', 1]
        replayed = call(request_args)
        assert replayed['Disposition'] == 'completed'
        assert call(request_args) == replayed
        next_claim = call(['inventory', 'read', pull_directory, '--worker', answer['Actor'], '--request', receipt['Request'] + '-next'])
        next_assignment = next_claim['Assignment']; next_task = next_assignment['Task']
        assert next_task['Kind'] == 'describe' and next_task['ID'] != pull_task['ID']
        assert next_task['Evidence'] in {t['Ref'] for t in pull_export['Tasks']}
        call(['inventory', 'read', pull_directory, '--worker', 'foreign-worker', '--request', receipt['Request'] + '-next'], False)
        call(['inventory', 'release', pull_directory, pull_run, next_assignment['ID'], 'foreign-worker'], False)
        call(['inventory', 'release', pull_directory, pull_run, next_assignment['ID'], answer['Actor']])
        review_task = ack['Receipt']['Current']['Task']
        reviewed = actor(review_task, 'reviewer', directory=pull_directory, actor_run=pull_run, details=True)
        assert reviewed['Answer']['Actor'] != answer['Actor'] and reviewed['Answer']['Review']['Approve']
        assert 'candidate' in reviewed['Evidence']['Sections']
        call(['inventory', 'submit', pull_directory, pull_run, review_task['ID'], review_task['Revision'], reviewed['Answer']['Actor'], '-'],
             stdin=json.dumps(reviewed['Answer']))
        log.append('PASS passive pull/read/native resume/submit/lost-ack exact retry/completed-claim replay/claim-more/release/independent review on two explicit subjects')

        # Every author/reviewer reads its own packet in a separate process.
        # Obtain a real cursor. Coverage rows may be a singleton; packet cursor
        # always has another part and binds the actual task revision.
        stale_packet = read({'Packet': {'Task': first, 'Page': {'Size': 1}}})['Page']['Next']
        assert stale_packet
        first_answer = actor(first, 'author', 'wrong')
        submitted = submit(first, first_answer)
        assert not submitted['Receipt']['Duplicate']
        assert 'stale' in call(['inventory', 'read', destination, json.dumps({'Packet': {'Task': first, 'Page': {'After': stale_packet}}})], False)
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
                assert member['PositionEncoding'] == member['Provenance']['Encoding']
                assert member['ID'] == member['Provenance']['Subject'] and member['Source']['Digest'] != result['SHA256']
            assert result['Candidate'] == selection['Candidate'] and result['Revision'] == selection['Revision']
            assert result['Task'] == row['Task'] and not result['Pending']
            assert result['AdditionalReading']['Evidence'] == [row['Evidence']]
            assert 'DEFERRED' in reviewed_view['ReferenceValidation']
            assert not reviewed_view.get('ReferenceGlobalDependencies') and not reviewed_view.get('ReferenceContentVerified')
            assert not {'Body', 'Trace', 'Request'} & result.keys()
            assert all(not {'Body', 'Trace', 'Request'} & member.keys() for member in result['Sources'])
            # Current-format fresh reopen replays global admission even for
            # metadata-only Reviewed delivery. Missing dependencies must refuse it.
            unavailable = {store / d['Digest'].removeprefix('sha256:') for d in export['ReferenceGlobalDependencies']}
            assert unavailable, 'must exercise actual declared global dependencies'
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
        acquisition = store / ('census-capture-' + captured['Evidence']['ID'] + '.json')
        raw = acquisition.read_bytes()
        assert len(raw) == captured['Evidence']['Bytes']
        assert hashlib.sha256(raw).hexdigest() == captured['Evidence']['ID']
        try:
            acquisition.unlink()
            call(['inventory', 'read', destination], False)
            acquisition.write_bytes(b'x' * len(raw))
            call(['inventory', 'read', destination], False)
        finally:
            acquisition.write_bytes(raw)
        assert read({'Export': {}})['References']['Acquisition'] == captured['Evidence']
        global_object = store / export['ReferenceGlobalDependencies'][0]['Digest'].removeprefix('sha256:')
        raw = global_object.read_bytes()
        try:
            global_object.unlink()
            call(['inventory', 'read', destination], False)  # fresh reopen requires global admission
            call(['inventory', 'read', destination, '{"Export":{}}'], False)
            global_object.write_bytes(b'x' * len(raw))
            call(['inventory', 'read', destination, '{"Export":{}}'], False)
        finally:
            global_object.write_bytes(raw)
        call(['inventory', 'read', destination, '{"Export":{}}'])
        log.append('PASS external CLI missing/corrupt metadata and global-object controls; restored replay passed')
        # Separate owner contract: inventory retained-reference reads survive loss
        # of the mutable capture manifest. Census directory commands are NOT run
        # while it is absent and no cross-surface manifest-free claim is made.
        manifest = census_directory / 'capture.json'; manifest_raw = manifest.read_bytes()
        inventory_snapshot = (destination / 'inventory.json').read_bytes()
        try:
            manifest.unlink()
            assert read({'Export': {}})['References']['Acquisition'] == captured['Evidence']
            retained = collect_structure(read)
            assert retained['ReferenceEvidence']['Manifest']['Evidence'] == captured['Evidence']
            current = index()[0]['Task']
            retained_packet = packet(current)
            check_packet(retained_packet, refs, packet_sections(retained_packet['Parts']))
            assert (destination / 'inventory.json').read_bytes() == inventory_snapshot
        finally:
            manifest.write_bytes(manifest_raw)
        collect_capture_reading(call, census_directory, ['--relationship-source', handed_reading['Relationship']['Component']['Token']])
        log.append('PASS separate inventory-native manifest-loss reading; capture manifest restored before census continuation')
except BaseException as failure:
    log.append('FAIL ' + repr(failure))
    raise
finally:
    (evidence / 'workflow-cli.txt').write_text('\n'.join(log) + '\n', encoding='utf-8')
    print('\n'.join(log))
