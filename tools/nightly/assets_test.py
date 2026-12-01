import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).with_name('assets.py').resolve()


class AssetsTest(unittest.TestCase):
    def test_exact_assets_and_digests(self):
        with tempfile.TemporaryDirectory() as directory:
            dist = Path(directory) / 'dist'
            dist.mkdir()
            (dist / 'metadata.json').write_text(json.dumps({'version': 'nightly-abcdef'}))
            for system, extension in [('darwin', 'tar.gz'), ('linux', 'tar.gz'), ('windows', 'zip')]:
                for arch in ('amd64', 'arm64'):
                    (dist / f'agent-manager_nightly-abcdef_{system}_{arch}.{extension}').write_bytes(b'archive')
            subprocess.run([sys.executable, str(SCRIPT)], cwd=directory, check=True)
            self.assertEqual(len((dist / 'checksums.txt').read_text().splitlines()), 6)
            assets = [dict(name=path.name, size=path.stat().st_size, state='uploaded',
                           digest='sha256:' + hashlib.sha256(path.read_bytes()).hexdigest())
                      for path in dist.iterdir() if path.name != 'metadata.json']
            fixture = Path(directory) / 'assets.json'
            fixture.write_text(json.dumps([assets]))
            subprocess.run([sys.executable, str(SCRIPT), str(fixture)], cwd=directory, check=True)
            assets[0]['digest'] = 'sha256:wrong'
            fixture.write_text(json.dumps([assets]))
            result = subprocess.run([sys.executable, str(SCRIPT), str(fixture)], cwd=directory, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            (dist / 'unexpected.zip').write_bytes(b'bad')
            result = subprocess.run([sys.executable, str(SCRIPT)], cwd=directory, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
