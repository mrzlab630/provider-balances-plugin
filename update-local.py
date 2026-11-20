#!/usr/bin/env python3
"""Back up and atomically replace the installed plugin without changing config/data."""
import argparse
import datetime
import hashlib
import json
from pathlib import Path
import shutil
import sys
import tempfile

from _install_common import DEFAULT_LIBRARY, LIBRARY_NAME, REPOSITORY, fail, install_library, plugin_version, read_built_library

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--root', type=Path, default=REPOSITORY.parent,
                    help='CLIProxyAPI installation directory (default: parent of this repository)')
parser.add_argument('--source', type=Path, default=DEFAULT_LIBRARY,
                    help='Built shared library (default: build/%s in this repository)' % LIBRARY_NAME)
parser.add_argument('--data-file', type=Path,
                    help='Provider data file to back up: the data_file from the active config '
                         '(default: ROOT/data/provider-balances.json)')
args = parser.parse_args()
version = plugin_version()
root = args.root.expanduser().resolve()
# No resolve(): the library is opened without following a final symlink.
source = args.source.expanduser().absolute()
target = root / 'plugins/linux/amd64' / LIBRARY_NAME
data = (args.data_file or root / 'data/provider-balances.json').expanduser().resolve()
library = read_built_library(source, version)
if not target.is_file():
    fail(f'{target} is not installed; use install-local.py for a first installation')
digest = lambda raw: hashlib.sha256(raw).hexdigest()
stamp = datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
operations = root / 'operations'
operations.mkdir(mode=0o700, exist_ok=True)
# mkdtemp: unique even for two runs within one second; created with mode 0700.
backup = Path(tempfile.mkdtemp(prefix='provider-balances-update-' + stamp + '-', dir=operations))
before_sha = digest(target.read_bytes())
shutil.copy2(target, backup / target.name)
data_sha = None
if data.is_file():
    data_sha = digest(data.read_bytes())
    shutil.copy2(data, backup / data.name)
    (backup / data.name).chmod(0o600)
else:
    print(f'warning: provider data file {data} not found; it was not backed up. '
          'Pass --data-file with the data_file from the active config.', file=sys.stderr)
install_library(library, target)
after_sha = digest(target.read_bytes())
if after_sha != digest(library):
    fail('installed library checksum mismatch')
record = {'version': version, 'plugin': str(target),
          'plugin_before_sha256': before_sha, 'plugin_after_sha256': after_sha,
          'data_file': str(data), 'data_backup_sha256': data_sha, 'configuration_changed': False}
(backup / 'installation.json').write_text(json.dumps(record, indent=2) + '\n')
print(f'Installed provider-balances {version}; restart the CLIProxyAPI service to load it')
print('Backup: ' + str(backup))
