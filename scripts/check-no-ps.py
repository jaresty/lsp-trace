#!/usr/bin/env python3
"""Check tracked and nonignored new source in the worktree, not Git blobs."""
import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys

# A frozen module can only be excepted together with its unconditional refusal.
FILES = ('cmd/qualify/main.go', 'cmd/qualify-gate-ii/main.go', 'runner_test.go', 'supervisor.go', 'retired.go')
PINS = {
    'leiden': ('693853d9cdfe2488bfb107b5037717108e5db65f3050ca56b7a8a4cccc0b5c8e', 'cf01da701fb9d2b5ca51041eb9e66a033c696a9910671206ff00a0fddf84c9a5', '71c6940b87dd6299551a3a693534f55777fab33ce439fd42215a867d061aebac', '573906c55e110f42170e7da8f4f5f03478b0662efd54a0c71670ddd65f597245', '90923969a9682489f7ccdf444cefa805d46257eac3637857b7ff749e33ddb266'),
    'louvain': ('eeb14890335a59bee586c1e855b1b80e91d8e477911be9f09aba84ed332ed9f5', 'ca980a79890d886b666ba71f56d2b92c2efd135e560ef7b99bf020859002a86d', '2008ccc687c54b5a59a45b4ad9fd4fb303c165ad3e6ec6557cd02cef24ec10c1', 'cc1d356618bdc3172db2b5051c17c6966f5dcf0c176007bd9d77d56f2247e709', '33d07e61f959a91b0ed5dace276c23e2068931f6f111cb9eed0980b81e1d8daf'),
}
FROZEN = {Path(f'qualification/program-c/candidates/gonum-{name}') / file: digest
          for name, pins in PINS.items() for file, digest in zip(FILES, pins)}
EXT = set('.go .py .sh .bash .zsh .yml .yaml .js .ts .mjs .cjs .rb .pl .mk .ps1 .tsx .jsx .swift .rs .c .cc .cpp .ex .exs .fish'.split())
TARGET = r'(?:/[\w./+-]*/)?ps'
LITERAL = re.compile(r'''(["'`])''' + TARGET + r'\1|\bPSPath\b')
SHELL = re.compile(r'(?:^\s*[@+-]?|[;&|(`]\s*|\brun:\s*|\b(?:if|then|do|exec|env|sudo|which|command(?:\s+-[vV])?|type|sha256sum|shasum(?:\s+-a\s+256)?)\s+)' + TARGET + r'(?=\s|[;|)&`]|$)')


def check(root):
    errors = []
    for path, digest in FROZEN.items():
        file = root / path
        if not file.is_file() or file.is_symlink() or hashlib.sha256(file.read_bytes()).hexdigest() != digest:
            errors.append(f'{path}: immutable archive or refusal changed')
    paths = subprocess.check_output(['git', 'ls-files', '-co', '--exclude-standard', '-z'], cwd=root)
    for name in paths.split(b'\0'):
        if not name:
            continue
        path = Path(os.fsdecode(name))
        file = root / path
        if path in FROZEN or not file.is_file():
            continue
        if path.suffix not in EXT and path.name != 'package.json' and not path.name.startswith(('Makefile', 'Dockerfile', 'Justfile')):
            if not os.access(file, os.X_OK):
                continue
            with file.open('rb') as f:
                if f.read(2) != b'#!':
                    continue
        for n, line in enumerate(file.read_text(errors='replace').splitlines(), 1):
            shell_source = path.suffix not in {'.go', '.py', '.js', '.ts', '.rb', '.pl', '.mjs', '.cjs', '.tsx', '.jsx', '.swift', '.rs', '.c', '.cc', '.cpp', '.ex', '.exs'}
            embedded_shell = re.search(r'''["'`]\s*(?:exec\s+)?''' + TARGET + r'''\s+-''', line)
            identity_path = shell_source and re.search(r'/(?:[\w.+-]+/)+ps\b', line)
            if LITERAL.search(line) or embedded_shell or identity_path or (shell_source and SHELL.search(line)):
                errors.append(f'{path}:{n}: prohibited process utility reference')
    return errors


if __name__ == '__main__':
    errors = check(Path(__file__).resolve().parents[1])
    print('\n'.join(errors) if errors else 'active no-ps guard: PASS')
    sys.exit(bool(errors))
