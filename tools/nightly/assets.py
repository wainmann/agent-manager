import hashlib
import json
from pathlib import Path
import sys

version = json.loads(Path('dist/metadata.json').read_text())['version']
expected = {f'agent-manager_{version}_{system}_{arch}.{extension}'
            for system, extension in [('darwin', 'tar.gz'), ('linux', 'tar.gz'), ('windows', 'zip')]
            for arch in ('amd64', 'arm64')}
archives = {path.name for path in Path('dist').iterdir()
            if path.name.endswith(('.tar.gz', '.zip'))}
if archives != expected:
    raise ValueError(f'Unexpected archives: {archives ^ expected}')
checksums = ''.join(f'{hashlib.sha256((Path("dist") / name).read_bytes()).hexdigest()}  {name}\n'
                    for name in sorted(expected))
if len(sys.argv) == 1:
    Path('dist/checksums.txt').write_text(checksums)
else:
    assets = [asset for page in json.loads(Path(sys.argv[1]).read_text()) for asset in page]
    local = expected | {'checksums.txt'}
    if len(assets) != len(local) or {asset['name'] for asset in assets} != local:
        raise ValueError('Release asset set does not match local archives and checksums')
    for asset in assets:
        path = Path('dist') / asset['name']
        digest = f'sha256:{hashlib.sha256(path.read_bytes()).hexdigest()}'
        if asset['state'] != 'uploaded' or asset['size'] != path.stat().st_size or asset['digest'] != digest:
            raise ValueError(f'Invalid uploaded asset: {asset["name"]}')
