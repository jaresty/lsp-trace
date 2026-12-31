"""Thin current-carrier guards: native Go restoration, no provider or product CLI."""
import base64
import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from workflow_readable import prepare_bridge, codec_bytes
from workflow_partition import collect_structure, check_partition, check_packet, packet_sections, BODIES
from test_workflow_partition import fixture


def canonical(value):
    return json.dumps(value, separators=(',', ':'), ensure_ascii=False).encode()


def digest(raw):
    return 'sha256:' + hashlib.sha256(raw).hexdigest()


class CurrentReadableConsumer(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temporary = tempfile.TemporaryDirectory(prefix='readable-consumer-test-')
        cls.addClassCleanup(cls.temporary.cleanup)
        env = dict(os.environ)
        bridge = prepare_bridge(Path(__file__).resolve().parents[2], cls.temporary.name, env)
        cls.environment = patch.dict(os.environ, {'MINIMAL_READABLE_BRIDGE': str(bridge)})
        cls.environment.start()
        cls.addClassCleanup(cls.environment.stop)

    def test_native_exact_lexemes_and_invalid_utf8(self):
        original = '{"number":-0.2e+3,"unicode":"日本語","replacement":"�","html":"\\u003c"}'.encode()
        encoded = codec_bytes(original, 'build')
        self.assertEqual(codec_bytes(encoded), original)
        detail = b'{"Version":"lsp-trace.inventory-capture-detail.v1","Structure":' + encoded + b'}'
        self.assertEqual(codec_bytes(detail, 'detail'), original)
        malformed = encoded.replace('�'.encode(), b'\xff', 1)
        self.assertNotEqual(encoded, malformed)
        with self.assertRaises(subprocess.CalledProcessError):
            codec_bytes(malformed)

    def test_retired_detail_version_is_rejected(self):
        encoded = codec_bytes(b'{"number":-0.2e+3,"html":"\\u003c"}', 'build')
        for version in ('lsp-trace.structure.v1', 'lsp-trace.inventory-partition-detail.v1'):
            with self.subTest(version=version):
                retired = b'{"Version":' + canonical(version) + b',"Structure":' + encoded + b'}'
                with self.assertRaises(subprocess.CalledProcessError) as caught:
                    codec_bytes(retired, 'detail')
                self.assertIn('consumer: invalid typed detail', str(caught.exception))
                self.assertIn(b'consumer: invalid typed detail', caught.exception.stdout)

    def current_pages(self):
        native, refs, rows, uri, source = fixture(split=True)
        proposal = canonical(native['Structure']['Proposal'])
        encoded = codec_bytes(proposal, 'build')
        detail = b'{"Version":"lsp-trace.inventory-capture-detail.v1","Structure":' + encoded + b'}'
        evidence = codec_bytes(canonical(native['ReferenceEvidence']), 'build')
        detail_object = {'ID': hashlib.sha256(detail).hexdigest(), 'Bytes': len(detail)}
        streams = {'communities': native['Structure']['Communities'], 'roots': native['Structure']['CaptureRoots']}
        for kind, raw in (('detail', detail), ('evidence', evidence)):
            streams[kind] = [{'Section': kind, 'MemberID': '', 'Status': 'COMPLETE',
                              'SHA256': digest(raw), 'Offset': offset, 'Total': len(raw),
                              'Content': base64.b64encode(raw[offset:offset + 200]).decode()}
                             for offset in range(0, len(raw), 200)]
        calls = []
        def read(selection):
            calls.append(selection)
            self.assertEqual(set(selection), {'StructureRead'})
            q = selection['StructureRead']; kind = q['Kind']; offset = int(q['Page']['After'] or 0)
            field = {'communities': 'Communities', 'roots': 'CaptureRoots'}.get(kind, 'Parts')
            return {'Run': 'controlled-current', 'Status': 'ready', 'Coverage': native['Coverage'],
                    'Structure': {'Kind': kind, 'Capture': refs['Acquisition'], 'Detail': detail_object,
                                  'Partition': digest(proposal), field: streams[kind][offset:offset + 1]},
                    'Page': {'Total': len(streams[kind]), 'Revision': 'bound-' + kind,
                             'Next': str(offset + 1) if offset + 1 < len(streams[kind]) else ''}}
        return read, calls, refs, rows, uri, source

    def test_explicit_current_collection_preserves_exact_checks(self):
        read, calls, refs, rows, uri, source = self.current_pages()
        collected = collect_structure(read)
        check_partition(collected, refs, rows, uri, source)
        self.assertEqual({c['StructureRead']['Kind'] for c in calls}, {'communities', 'roots', 'detail', 'evidence'})
        self.assertTrue(any(c['StructureRead']['Page']['After'] for c in calls))
        bad = copy.deepcopy(collected)
        bad['ReferenceEvidence']['Invocation']['Plan']['queries'].pop()
        with self.assertRaises(AssertionError):
            check_partition(bad, refs, rows, uri, source)
        bad = copy.deepcopy(collected)
        bad['Structure']['Proposal']['Occurrences'].pop()
        with self.assertRaises(AssertionError):
            check_partition(bad, refs, rows, uri, source)

    def test_current_collection_refuses_truncation(self):
        read, _, refs, rows, uri, source = self.current_pages()
        check_partition(collect_structure(read), refs, rows, uri, source)
        def broken(selection):
            view = read(selection)
            view['Page']['Next'] = ''
            return view
        with self.assertRaises(AssertionError):
            collect_structure(broken)

    def test_compact_packet_metadata_and_original_bodies(self):
        view, refs, rows, _, _ = fixture(context=True)
        binding = refs['Tasks'][0]; members = {m['ID']: m for m in refs['Members']}
        roots = [members[id] for id in binding['Roots']]
        detail = view['Structure']['Proposal']
        context = {'CaptureUnits': [u for u in detail['Units'] if u['From'] in binding['Members'] or u['To'] in binding['Members']],
                   'CaptureRoots': detail['Roots'], 'RelationshipAvailability': detail['RelationshipAvailability'],
                   'SymbolAvailability': []}
        native_sections = {('root', '-'): roots,
                           ('manifest', '-'): {'Selector': binding, 'Roots': roots, 'Members': [members[id] for id in binding['Members']]},
                           ('dependencies', '-'): context}
        for id in binding['Members']:
            native_sections['member-info', id] = members[id]
        sections = {key: codec_bytes(canonical(value), 'build') for key, value in native_sections.items()}
        for id, body in zip(('q1', 'q2'), BODIES):
            sections['member', id] = body
        parts = []
        for (section, member), raw in sections.items():
            for offset in range(0, len(raw), 101):
                parts.append({'Section': section, 'MemberID': member, 'Offset': offset, 'Total': len(raw),
                              'SHA256': digest(raw), 'Content': base64.b64encode(raw[offset:offset + 101]).decode()})
        assembled = packet_sections(parts)
        packet = {'Task': rows[0]['Task'], 'Roots': binding['Roots'], 'Members': binding['Members']}
        bodies, _ = check_packet(packet, refs, assembled)
        self.assertEqual(list(bodies.values()), list(BODIES))
        self.assertEqual(assembled['member', 'q1'], next(iter(BODIES)))
        bad = dict(assembled); bad['member', 'q1'] = b'changed source body'
        with self.assertRaises(AssertionError):
            check_packet(packet, refs, bad)


if __name__ == '__main__':
    unittest.main()
