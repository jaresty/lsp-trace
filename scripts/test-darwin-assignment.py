"""Offline artifact replay. Usage: python3 scripts/test-darwin-assignment.py /tmp/model-{47361809262,47284830926}

The adapter *simulates* new attempt, order and runner attribution; it copies
original command.json and both captured streams verbatim. Never hosted proof.
"""
import copy
import hashlib
import json
import shutil
import sys
import tempfile
from pathlib import Path

import darwin_assignment as a


def save(path, obj):
    path.write_text(json.dumps(obj))


def replay(root):
    bases = {k: next((root / ('go-test-' + k)).glob('*/plan.json')).parent for k in a.OWNERS}
    revision = a.READ(bases['darwin-2'], 'plan.json')['context']['revision']
    attempt = dict(repository='fixture/archive-replay', revision=revision, run_id='1', run_attempt='1')
    expected = a.assignment(bases, attempt)
    with tempfile.TemporaryDirectory() as td:
        artifacts = {k: Path(td)/k for k in a.OWNERS}
        for runner, dest in artifacts.items():
            dest.mkdir()
            commands = []
            # Discover observed directories independently of the expected row list.
            for logical in (runner, *(k for k in a.OWNERS if k != runner)):
                for src in sorted((bases[logical]/'invocations').iterdir(), key=lambda p:(p.name != 'ordinary', p.name)):
                    slug = src.name.removeprefix('lsp-trace_cmd_lsp-trace-')
                    target = 'darwin-3' if logical == 'darwin-2' and slug.isdigit() and 1 <= int(slug) <= 90 else logical
                    if target == runner:
                        shutil.copytree(src, dest/'invocations'/src.name)
                        commands.append([logical,src.name,a.digest(a.READ(src,'command.json'))])
            save(dest/'execution-binding.json',dict(version=a.VERSION, attempt=attempt, runner=runner,
                 custody=expected['custody'], semantic=expected['semantic'], commands=commands))
        assert a.join(expected, artifacts) == 220
        counts = [len(a.READ(p,'execution-binding.json')['commands']) for p in artifacts.values()]
        assert counts == [129,91]
        print('TEST DATA, not authenticated execution:', root.name, counts, expected['semantic'])
        # Perturb just one small command, leaving both expected plans intact.
        dest = artifacts['darwin-3']; key = 'lsp-trace_cmd_lsp-trace-0001'
        cmd = dest/'invocations'/key/'command.json'; stream = cmd.with_name('stdout.jsonl')
        binding = dest/'execution-binding.json'; receipt = json.loads(cmd.read_text()); header = json.loads(binding.read_text())
        original = stream.read_bytes()
        def refused(label):
            try: a.join(expected, artifacts)
            except ValueError: print('rejected:', label); return
            raise AssertionError('accepted ' + label)
        # Check binding before traversing the larger unchanged shard.
        artifacts = dict(reversed(artifacts.items()))
        for label in ('omit','duplicate','swap','stale','missing attempt','wrong runner','foreign inventory','wrong logical ordinary'):
            h = copy.deepcopy(header); entries=h['commands']
            if label=='omit': entries.pop()
            elif label=='duplicate': entries.append(entries[-1])
            elif label=='swap': entries[1], entries[2] = entries[2], entries[1]
            elif label=='stale': h['attempt']['run_attempt']='2'
            elif label=='missing attempt': del h['attempt']['run_id']
            elif label=='wrong runner': h['runner']='darwin-2'
            elif label=='foreign inventory': h['custody']['darwin-2']='0'*64
            else: entries[0][0]='darwin-2'
            save(binding,h); refused(label)
        save(binding,header)
        original_dir = cmd.parent
        parked = Path(td)/'parked'
        original_dir.rename(parked); refused('missing actual command directory'); parked.rename(original_dir)
        extra = original_dir.with_name('unexpected-launch'); extra.mkdir()
        refused('undeclared launch directory'); extra.rmdir()
        for label in ('argv','nonzero','empty','wrong root'):
            r=copy.deepcopy(receipt); h=copy.deepcopy(header); data=original
            if label=='argv': r['argv'][-1]='lsp-trace/wrong'
            elif label=='nonzero': r['exit_code']=1
            elif label=='empty': data=b''
            else:
                row=next(x for x in expected['rows'] if x['id']==key)
                data=data.replace(row['roots'][0].encode(), b'TestForeignRoot')
                assert data!=original
            # Rehash the corrupted fixture: rejection must not rely on stale hashes.
            stream.write_bytes(data); r['stdout_sha256']=hashlib.sha256(data).hexdigest(); save(cmd,r)
            h['commands'][1][2]=a.digest(r); save(binding,h); refused(label)
        stream.write_bytes(original); save(cmd,receipt); save(binding,header)
        assert a.join(expected, artifacts)==220


if __name__=='__main__':
    if len(sys.argv)<2: sys.exit('supply one or more extracted artifact roots (offline only)')
    for path in sys.argv[1:]: replay(Path(path))
