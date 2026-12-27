"""Shared native-toolchain executable filename contract; no OS-specific names.

A runner may resolve/build once and inject MINIMAL_CLI_BINARY. Direct harness
invocation queries the toolchain before PATH is emptied for offline assertions.
"""
from pathlib import Path
import json
import subprocess


def resolve_binary(root, env, *, allow_override=True, query=subprocess.run):
    explicit = env.get('MINIMAL_CLI_BINARY') if allow_override else None
    if explicit:
        path = Path(explicit)
        if not path.is_absolute():
            raise ValueError('MINIMAL_CLI_BINARY must be an explicit absolute path')
        return path
    result = query(['go', 'env', '-json', 'GOEXE', 'GOOS', 'GOARCH', 'GOHOSTOS', 'GOHOSTARCH'],
                   cwd=root, env=env, text=True, capture_output=True, check=True)
    toolchain = json.loads(result.stdout)
    if (toolchain['GOOS'], toolchain['GOARCH']) != (toolchain['GOHOSTOS'], toolchain['GOHOSTARCH']):
        raise ValueError('native workflow refuses inherited cross-compilation target')
    suffix = toolchain['GOEXE']
    if '/' in suffix or '\\' in suffix:
        raise ValueError('invalid toolchain executable suffix')
    return Path(root).resolve() / 'evidence' / ('lsp-trace' + suffix)


def fresh_build(binary, build):
    """A failed build cannot leave an earlier executable as apparent evidence."""
    binary.unlink(missing_ok=True)
    build(binary)
    if not binary.is_file():
        raise RuntimeError('build did not produce the selected executable')
