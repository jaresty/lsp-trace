"""Darwin scripted ordinary-CLI receipt gate. No real provider or source edits.

Run with a private HOME, TMPDIR and offline Go caches. Pass a new absolute
artifact directory outside the checkout and /private/tmp. Keep all logs.
"""
import argparse
import json
import os
from pathlib import Path
import platform
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('artifacts', type=Path)
    parser.add_argument('--go', default='go')
    args = parser.parse_args()
    repo = Path(__file__).resolve().parents[1]
    out = args.artifacts.resolve()
    if (platform.system() != 'Darwin' or not args.artifacts.is_absolute()
            or out.is_relative_to(repo) or out.is_relative_to('/private/tmp')):
        parser.error('requires Darwin and an absolute external artifact directory')
    out.mkdir(mode=0o700, exist_ok=False)
    env = {**os.environ, 'GOPROXY': 'off', 'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local'}
    for var in ('HOME', 'TMPDIR'):
        directory = out / var.lower()
        directory.mkdir(mode=0o700)
        env[var] = str(directory)

    def run(argv, **extra):
        return subprocess.run(argv, cwd=repo, env={**env, **extra}, check=True,
                              timeout=180, capture_output=False)

    src = repo / 'sessionruntime/private_discovery_slice.go'
    old = 'func (x FolderSelectionSummary) Bytes() uint64   { return x.bytes }'
    new = old.replace('return x.bytes', 'if x.bytes != 0 { return 10711311 }; return 0')
    text = src.read_text()
    if text.count(old) != 1:
        raise SystemExit('legacy price injection seam changed: review the gate')
    patched = out / 'price.go'
    patched.write_text(text.replace(old, new))
    overlay = out / 'overlay.json'
    overlay.write_text(json.dumps({'Replace': {str(src): str(patched)}}))
    driver = out / 'driver'
    run([args.go, 'test', '-tags', 'lsp_trace_controlled_describe_fixture', '-c',
         '-o', driver, './cmd/lsp-trace'])
    test = 'TestOrdinaryCompactSymbolReceipt'
    for arm in ('control', 'overprice'):
        cli = out / (arm + '-cli')
        run([args.go, 'build', *(['-overlay', overlay] if arm == 'overprice' else []),
             '-o', cli, './cmd/lsp-trace'])
        log = out / (arm + '.log')
        with log.open('x') as f:
            result = subprocess.run([driver, '-test.run', '^' + test + '$', '-test.v',
                                     '-test.timeout', '90s'], cwd=repo, timeout=100,
                                    env={**env, 'CENSUS_TEST_ORDINARY_CLI': str(cli)},
                                    stdout=f, stderr=subprocess.STDOUT)
        output = log.read_text()
        if result.returncode or not all(marker in output for marker in (
                '--- PASS: ' + test, 'verified 100 ordered candidates',
                'fresh status=READY_NEXT_RANGE Next=1', 'p1 absent')):
            raise SystemExit(f'{arm}: receipt gate failed; see {log}')
        print(f'{arm}: verified receipt; {log}', flush=True)


if __name__ == '__main__':
    main()
