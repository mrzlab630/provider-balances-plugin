"""Shared checks for install-local.py and update-local.py."""
import datetime
import grp
import hashlib
import os
from pathlib import Path
import pwd
import re
import stat
import sys
import tempfile

REPOSITORY = Path(__file__).resolve().parent
LIBRARY_NAME = 'provider-balances-v0.1.0.so'
# Build output stays inside the checkout (ignored by git), never in shared /tmp.
DEFAULT_LIBRARY = REPOSITORY / 'build' / LIBRARY_NAME


def fail(message):
    sys.exit('error: ' + message)


def add_common_arguments(parser):
    parser.add_argument('--root', type=Path, default=REPOSITORY.parent,
                        help='CLIProxyAPI installation directory (default: parent of this repository)')
    parser.add_argument('--source', type=Path, default=DEFAULT_LIBRARY,
                        help='Built shared library (default: build/%s in this repository)' % LIBRARY_NAME)


def common_paths(args):
    """Return (root, source, target) for the parsed common arguments."""
    root = args.root.expanduser().resolve()
    # No resolve(): the library is opened without following a final symlink.
    source = args.source.expanduser().absolute()
    return root, source, root / 'plugins/linux/amd64' / LIBRARY_NAME


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def create_backup_dir(root, prefix):
    """Create a new mode-0700 backup directory under ROOT/operations; the
    random suffix keeps two runs within one second apart."""
    operations = root / 'operations'
    operations.mkdir(mode=0o700, exist_ok=True)
    stamp = datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
    return Path(tempfile.mkdtemp(prefix=f'{prefix}-{stamp}-', dir=operations))


def plugin_version():
    """Return pluginVersion from main.go: the single source of the version."""
    match = re.search(r'^const pluginVersion = "([^"]+)"$', (REPOSITORY / 'main.go').read_text(), re.M)
    if not match:
        fail('pluginVersion not found in main.go')
    return match.group(1)


def _private_group(gid):
    """True for the user's own primary group with no other members (Ubuntu's
    default umask 002 makes build output group-writable)."""
    try:
        group, user = grp.getgrgid(gid), pwd.getpwuid(os.getuid())
    except KeyError:
        return False
    return gid == user.pw_gid and group.gr_name == user.pw_name and not set(group.gr_mem) - {user.pw_name}


def read_built_library(path, version):
    """Read and verify the built library through one no-follow descriptor.

    The returned bytes are exactly the verified bytes, so the file cannot be
    swapped between the checks and installation.
    """
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    except OSError as error:
        fail(f'cannot open built library {path}: {error.strerror}')
    with os.fdopen(fd, 'rb') as library:
        info = os.fstat(library.fileno())
        if not stat.S_ISREG(info.st_mode):
            fail(f'{path} is not a regular file')
        if info.st_uid != os.getuid():
            fail(f'{path} is owned by another user')
        if info.st_mode & stat.S_IWOTH:
            fail(f'{path} is writable by others')
        if info.st_mode & stat.S_IWGRP and not _private_group(info.st_gid):
            fail(f'{path} is writable by a shared group')
        data = library.read()
    if not data.startswith(b'\x7fELF') or b'cliproxy_plugin_init' not in data:
        fail(f'{path} is not a CLIProxyAPI plugin library')
    if b'provider-balances' not in data or version.encode() not in data:
        fail(f'{path} is not provider-balances {version}; rebuild it from this checkout')
    return data


def install_library(data, target):
    """Atomically place the library: stage next to the target, then rename."""
    target.parent.mkdir(parents=True, exist_ok=True)
    staged = None
    try:
        with tempfile.NamedTemporaryFile(dir=target.parent, prefix='.provider-balances-staged-', delete=False) as temp:
            staged = Path(temp.name)
            temp.write(data)
            temp.flush()
            os.fsync(temp.fileno())
        os.chmod(staged, 0o644)
        os.replace(staged, target)
        staged = None
    finally:
        if staged is not None:
            staged.unlink(missing_ok=True)
