#!/usr/bin/env python3
"""Install the local plugin while preserving unrelated YAML and making backups."""
import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import tempfile
import yaml

from _install_common import DEFAULT_LIBRARY, LIBRARY_NAME, REPOSITORY, fail, install_library, plugin_version, read_built_library

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--root', type=Path, default=REPOSITORY.parent,
                    help='CLIProxyAPI installation directory (default: parent of this repository)')
parser.add_argument('--config', type=Path, help='Active host config (default: ROOT/config.yaml)')
parser.add_argument('--source', type=Path, default=DEFAULT_LIBRARY,
                    help='Built shared library (default: build/%s in this repository)' % LIBRARY_NAME)
args = parser.parse_args()
version = plugin_version()
root = args.root.expanduser().resolve()
config = (args.config if args.config is not None else root / 'config.yaml').expanduser().resolve()
# No resolve(): the library is opened without following a final symlink.
source = args.source.expanduser().absolute()
target = root / 'plugins/linux/amd64' / LIBRARY_NAME
data_file = str(root / 'data/provider-balances.json')
library = read_built_library(source, version)
original = config.read_bytes()
before = yaml.safe_load(original)
plugins = before.get('plugins') if isinstance(before, dict) else None
if not isinstance(plugins, dict) or plugins.get('enabled') is not True or plugins.get('dir') != 'plugins' \
        or not isinstance(plugins.get('configs'), dict):
    fail('the active config needs an enabled plugins block with dir: plugins and a configs mapping')
if 'provider-balances' in plugins['configs']:
    fail('the plugin is already configured; use update-local.py')
if target.exists():
    fail('the plugin is already installed; use update-local.py')
text = original.decode()
section = re.search(r'^plugins:\n', text, re.M)
marker = '    configs:\n'
index = text.find(marker, section.end()) if section else -1
if index < 0:
    fail('cannot find a four-space "configs:" block under plugins; use the manual installation steps')
index += len(marker)
block = ('        provider-balances:\n'
         '            enabled: true\n'
         f'            data_file: {json.dumps(data_file)}\n')
updated = (text[:index] + block + text[index:]).encode()
after = yaml.safe_load(updated)
try:
    added = after['plugins']['configs'].pop('provider-balances')
except (KeyError, TypeError, AttributeError):
    added = None
if added != {'enabled': True, 'data_file': data_file}:
    fail('could not place the plugin entry under plugins.configs; use the manual installation steps')
if after != before:
    fail('unrelated configuration would change; use the manual installation steps')
stamp = datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
operations = root / 'operations'
operations.mkdir(mode=0o700, exist_ok=True)
# mkdtemp: unique even for two runs within one second; created with mode 0700.
backup = Path(tempfile.mkdtemp(prefix='provider-balances-' + stamp + '-', dir=operations))
shutil.copy2(config, backup / 'config.before.yaml')
os.chmod(backup / 'config.before.yaml', 0o600)
install_library(library, target)
with tempfile.NamedTemporaryFile(dir=config.parent, prefix='.balance-install-', delete=False) as temp:
    temp.write(updated)
    temp.flush()
    os.fsync(temp.fileno())
    temp_path = Path(temp.name)
os.chmod(temp_path, config.stat().st_mode & 0o777)
os.replace(temp_path, config)
record = {'version': version, 'config': str(config), 'plugin': str(target),
          'config_before_sha256': hashlib.sha256(original).hexdigest(),
          'config_after_sha256': hashlib.sha256(updated).hexdigest(),
          'plugin_sha256': hashlib.sha256(target.read_bytes()).hexdigest()}
(backup / 'installation.json').write_text(json.dumps(record, indent=2) + '\n')
print(f'Installed provider-balances {version}')
print('Backup: ' + str(backup))
