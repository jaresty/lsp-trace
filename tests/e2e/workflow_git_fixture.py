"""Fault injection for one caller-owned disposable loose Git object only."""
from contextlib import contextmanager
import stat


@contextmanager
def damaged_loose_object(path, *, corrupt):
    original = path.read_bytes()
    mode = stat.S_IMODE(path.stat().st_mode)
    try:
        # Git loose objects are read-only, including on Windows where unlink
        # also requires clearing the read-only attribute. Never chmod a tree.
        path.chmod(mode | stat.S_IWRITE)
        if corrupt:
            path.write_bytes(b'x' * len(original))
        else:
            path.unlink()
        yield
    finally:
        try:
            path.write_bytes(original)
        finally:
            path.chmod(mode)
