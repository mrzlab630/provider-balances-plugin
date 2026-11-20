#!/usr/bin/env python3
"""Back up and atomically replace the installed plugin without changing config/data."""
import argparse
import json
from pathlib import Path
import shutil
import sys

from _install_common import (add_common_arguments, common_paths, create_backup_dir, fail,
                             install_library, plugin_version, read_built_library, sha256)

parser = argparse.ArgumentParser(description=__doc__)
add_common_arguments(parser)
parser.add_argument('--data-file', type=Path,
                    help='Provider data file to back up: the data_file from the active config '
                         '(default: ROOT/data/provider-balances.json)')
args = parser.parse_args()
version = plugin_version()
root, source, target = common_paths(args)
data = (args.data_file or root / 'data/provider-balances.json').expanduser().resolve()
library = read_built_library(source, version)
if not target.is_file():
    fail(f'{target} is not installed; use install-local.py for a first installation')
backup = create_backup_dir(root, 'provider-balances-update')
before_sha = sha256(target.read_bytes())
shutil.copy2(target, backup / target.name)
data_sha = None
if data.is_file():
    data_sha = sha256(data.read_bytes())
    shutil.copy2(data, backup / data.name)
    (backup / data.name).chmod(0o600)
else:
    print(f'warning: provider data file {data} not found; it was not backed up. '
          'Pass --data-file with the data_file from the active config.', file=sys.stderr)
install_library(library, target)
after_sha = sha256(target.read_bytes())
if after_sha != sha256(library):
    fail('installed library checksum mismatch')
record = {'version': version, 'plugin': str(target),
          'plugin_before_sha256': before_sha, 'plugin_after_sha256': after_sha,
          'data_file': str(data), 'data_backup_sha256': data_sha, 'configuration_changed': False}
(backup / 'installation.json').write_text(json.dumps(record, indent=2) + '\n')
print(f'Installed provider-balances {version}; restart the CLIProxyAPI service to load it')
print('Backup: ' + str(backup))
