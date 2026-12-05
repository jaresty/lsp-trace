"""Connected SOURCE role-side startup handshake. This module does not launch processes."""
import hashlib
import json
import os
import re
import selectors
import stat
import time
from datetime import datetime

DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")

def digest(raw):
    return "sha256:" + hashlib.sha256(raw).hexdigest()


def strict(raw):
    def pairs(values):
        result = {}
        for key, value in values:
            if key in result:
                raise ValueError("duplicate key")
            result[key] = value
        return result
    return json.loads(raw.decode("utf-8"), object_pairs_hook=pairs)


def held_directory(path):
    if not os.path.isabs(path) or os.path.normpath(path) != path:
        raise ValueError("canonical directory required")
    parts = path.split("/")[1:]
    if len(parts) > 64:
        raise ValueError("directory depth")
    fd = os.open("/", os.O_RDONLY | os.O_DIRECTORY)
    try:
        for part in parts:
            if not part:
                continue
            next_fd = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = next_fd
        return fd
    except BaseException:
        os.close(fd)
        raise


def private_read(path, limit):
    parent = held_directory(os.path.dirname(path))
    try:
        return private_read_at(parent, os.path.basename(path), limit)
    finally:
        os.close(parent)


def private_read_at(parent, name, limit):
    # All relative components, including objects/shard, are held/no-follow.
    parts = name.split("/")
    if len(parts) > 8 or any(p in ("", ".", "..") for p in parts):
        raise ValueError("relative metadata path")
    owned = []
    try:
        for part in parts[:-1]:
            parent = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
            owned.append(parent)
        return private_leaf(parent, parts[-1], limit)
    finally:
        for fd in reversed(owned):
            os.close(fd)


def private_leaf(parent, name, limit):
    fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=parent)
    try:
        before = os.fstat(fd)
        if not stat.S_ISREG(before.st_mode) or stat.S_IMODE(before.st_mode) != 0o600 or before.st_nlink != 1 or before.st_uid != os.getuid() or not 0 < before.st_size <= limit:
            raise ValueError("private metadata")
        raw = os.read(fd, limit + 1)
        after = os.fstat(fd)
        visible = os.stat(name, dir_fd=parent, follow_symlinks=False)
        identity = lambda s: (s.st_dev, s.st_ino, s.st_size, s.st_mtime_ns, s.st_ctime_ns)
        if len(raw) != before.st_size or identity(before) != identity(after) or identity(after) != identity(visible):
            raise ValueError("metadata changed")
        return raw
    finally:
        os.close(fd)


def private_root(path):
    fd = held_directory(path)
    s = os.fstat(fd)
    if stat.S_IMODE(s.st_mode) != 0o700 or s.st_uid != os.getuid():
        os.close(fd)
        raise ValueError("private root")
    return fd


def fifo(fd, name, flags):
    handle = os.open(name, flags | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    s = os.fstat(handle)
    if not stat.S_ISFIFO(s.st_mode) or s.st_uid != os.getuid() or stat.S_IMODE(s.st_mode) != 0o600 or s.st_nlink != 1:
        os.close(handle)
        raise ValueError("private fifo")
    return handle


def source_encoded(value):
    return json.dumps(value, ensure_ascii=False, allow_nan=False, separators=(',', ':')).replace('&', '\\u0026').replace('<', '\\u003c').replace('>', '\\u003e').replace('\u2028', '\\u2028').replace('\u2029', '\\u2029').encode()


def source_deadline(value):
    d = datetime.fromisoformat(value.replace('Z', '+00:00'))
    if d.tzinfo is None:
        raise ValueError('SOURCE deadline timezone')
    return d.timestamp()


def source_capability(path, pin):
    raw = private_read(path, 4096)
    c = strict(raw)
    if (digest(raw) != pin or set(c) != {'Schema', 'ConfigSHA256', 'ConfigPin', 'Invocation',
            'ProducerSession', 'ReviewerSession', 'RoleID', 'Mailbox', 'Control', 'SourceTotalMS', 'Nonce', 'LaunchDeadline', 'ApproveParentStart'}
            or c['Schema'] != 'private-source-start-capability.v1' or c['ApproveParentStart'] is not True
            or not all(isinstance(c[k], str) and DIGEST.fullmatch(c[k]) for k in ('ConfigSHA256', 'ConfigPin'))
            or not isinstance(c['Nonce'], str) or not __import__('re').fullmatch('[0-9a-f]{64}', c['Nonce'])
            or any(not isinstance(c[k], str) or not 0 < len(c[k]) <= 256 for k in
                   ('Invocation', 'ProducerSession', 'ReviewerSession', 'RoleID'))
            or type(c['SourceTotalMS']) is not int or c['SourceTotalMS'] not in (15000, 95000)
            or c['ProducerSession'] == c['ReviewerSession']):
        raise ValueError('SOURCE startup capability')
    source_deadline(c['LaunchDeadline'])
    return c


def source_live(fd, capability):
    if time.time() >= source_deadline(capability['LaunchDeadline']):
        raise ValueError('SOURCE startup expired')
    for name in ('stop.json', 'actual-exit.json', 'source-completion.json'):
        try:
            os.stat(name, dir_fd=fd, follow_symlinks=False)
        except FileNotFoundError:
            continue
        raise ValueError('SOURCE startup cancelled')


def source_receive(fd, end):
    raw = bytearray()
    with selectors.DefaultSelector() as sel:
        sel.register(fd, selectors.EVENT_READ)
        for _ in range(513):
            left = end - time.monotonic()
            if left <= 0 or not sel.select(left):
                raise ValueError('SOURCE startup expired')
            part = os.read(fd, 513 - len(raw))
            if not part:
                raise ValueError('SOURCE startup EOF')
            raw.extend(part)
            if len(raw) > 512:
                raise ValueError('SOURCE startup size')
            if raw.endswith(b'\n'):
                return bytes(raw)
    raise ValueError('SOURCE startup bound')


def source_send(fd, raw):
    if len(raw) > 512 or os.write(fd, raw) != len(raw):
        raise ValueError('SOURCE startup short write')


def source_ready(raw, capability):
    r = strict(raw)
    # PrivateProviderControlV2.String: fixed path/version followed by the
    # CONTROL head, not a bare digest. This checks transport shape, not custody.
    receipt_prefix = 'fixed-provider-control/v2 /Users/schwa/.local/bin/gopls v0.23.0 '
    receipt = r.get('ControlReceipt')
    if (set(r) != {'Schema', 'Invocation', 'ConfigPin', 'SourceTemplatePin', 'ControlReceipt', 'LaunchDeadline'}
            or r['Schema'] != 'private-connected-source-ready.v2'
            or any(r[k] != capability[k] for k in ('Invocation', 'ConfigPin', 'LaunchDeadline'))
            or not isinstance(r['SourceTemplatePin'], str) or not DIGEST.fullmatch(r['SourceTemplatePin'])
            or not isinstance(receipt, str) or not receipt.startswith(receipt_prefix)
            or not DIGEST.fullmatch(receipt[len(receipt_prefix):])):
        raise ValueError('SOURCE connected identity')
    return r


def source_ack(raw, ready_raw, capability, pin):
    expected = dict(Schema='private-source-connected-ack.v1', CapabilitySHA256=pin,
                    DriverReadySHA256=digest(ready_raw), Nonce=capability['Nonce'], ProducerWaiterActive=True)
    ack = strict(raw)
    if ack != expected or ack.get('ProducerWaiterActive') is not True:
        raise ValueError('SOURCE handler identity')


def source_handler(control, capability_path, capability_pin):
    capability = source_capability(capability_path, capability_pin)
    if control != capability['Control']:
        raise ValueError('SOURCE handler control binding')
    fd = private_root(control)
    ready, ack = None, None
    try:
        source_live(fd, capability)
        end = time.monotonic() + source_deadline(capability['LaunchDeadline']) - time.time()
        ready = fifo(fd, 'source-ready.fifo', os.O_RDONLY)
        ack = fifo(fd, 'source-ack.fifo', os.O_WRONLY)
        raw = source_receive(ready, end)
        source_ready(raw, capability)
        source_live(fd, capability)
        source_send(ack, source_encoded(dict(Schema='private-source-connected-ack.v1',
            CapabilitySHA256=capability_pin, DriverReadySHA256=digest(raw),
            Nonce=capability['Nonce'], ProducerWaiterActive=True)) + b'\n')
        if strict(source_receive(ready, end)) != {'Event': 'START_COMMITTED'}:
            raise ValueError('SOURCE start acknowledgement')
        return capability
    finally:
        for handle in (ready, ack, fd):
            if handle is not None:
                os.close(handle)
