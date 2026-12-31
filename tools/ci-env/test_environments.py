import contextlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest import mock

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import environments  # noqa: E402
import layer  # noqa: E402


def artifact(run, created, branch='main', head=1, expired=False):
    return {'created_at': created, 'expired': expired,
            'workflow_run': {'id': run, 'head_branch': branch, 'head_repository_id': head, 'repository_id': 1}}


class ReusableRun(unittest.TestCase):
    def test_takes_the_newest_one_of_main(self):
        stored = [artifact(1, '2026-01-01'), artifact(3, '2026-01-03'), artifact(2, '2026-01-02')]
        self.assertEqual(environments.reusable_run(stored)[0], 3)

    def test_prefers_main_over_the_own_branch(self):
        stored = [artifact(1, '2026-01-01'), artifact(2, '2026-01-02', branch='fix/x')]
        self.assertEqual(environments.reusable_run(stored, 'fix/x')[0], 1)
        self.assertEqual(environments.reusable_run(stored[1:], 'fix/x')[0], 2)

    def test_refuses_other_branches_forks_and_expired_ones(self):
        for refused in (artifact(1, '2026-01-01', branch='fix/y'), artifact(1, '2026-01-01', head=2),
                        artifact(1, '2026-01-01', branch='fix/x', head=2), artifact(1, '2026-01-01', head=None),
                        artifact(1, '2026-01-01', expired=True)):
            self.assertIsNone(environments.reusable_run([refused], 'fix/x'))


class Resolve(unittest.TestCase):
    def resolve(self, stored, fresh=False):
        with contextlib.redirect_stdout(io.StringIO()):
            found = environments.resolve(fresh, '', 99,
                                         lambda name: [artifact(7, '2026-01-01')] if any(each in name for each in stored) else [])
        return {name: json.loads(value) if value else None for name, value in found.items()}

    def test_builds_nothing_when_main_has_it_all(self):
        found = self.resolve(['env-'])
        self.assertEqual({found[machine] for machine in environments.MACHINES}, {None})
        self.assertEqual({each['run'] for each in found['sources'].values()}, {7})

    def test_builds_only_the_missing_layer_and_restores_what_it_needs(self):
        found = self.resolve(['env-linux-x64-go', 'env-linux-x64-mux', 'env-linux-x64-checks'])
        machine = found['linux-x64']
        self.assertEqual(list(machine['build']), ['clis'])
        self.assertEqual(machine['restore'], 'linux-x64/go linux-x64/mux')
        self.assertEqual((found['sources']['linux-x64/clis']['run'], found['sources']['linux-x64/go']['run']), (99, 7))

    def test_fresh_reuses_nothing(self):
        found = self.resolve(['env-'], fresh=True)
        for machine, (_, _, layers) in environments.MACHINES.items():
            self.assertEqual(sorted(found[machine]['build']), sorted(layers))
            self.assertEqual(found[machine]['restore'], '')


class Download(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder = Path(folder.name) / 'environment/linux-x64-go'
        packed = io.BytesIO()
        with zipfile.ZipFile(packed, 'w') as archive:
            archive.writestr('layer.json', 'x' * 300)
        self.packed = packed.getvalue()
        self.ranges, self.waits = [], []

    def download(self, broken=(), damaged=()):
        def curl(*args, stdout):
            start, end = map(int, args[args.index('--range') + 1].split('-'))
            self.ranges.append(start)
            part = self.packed[start:end + 1]
            if len(self.ranges) in broken:
                stdout.write(part[:10])
                raise ConnectionError('operation timed out')
            stdout.write(bytes(len(part)) if len(self.ranges) in damaged else part)
        with mock.patch.multiple(environments, CHUNK=100, curl=curl, locate=lambda _: (len(self.packed), 'address')), \
                mock.patch.object(environments.time, 'sleep', self.waits.append), contextlib.redirect_stdout(io.StringIO()):
            return environments.download('linux-x64/go', {'name': 'env', 'run': 7}, self.folder)

    def assert_restored(self):
        self.assertEqual((self.folder / 'layer.json').read_text(), 'x' * 300)
        self.assertEqual(list(self.folder.parent.iterdir()), [self.folder])

    def test_continues_with_the_chunk_that_broke_off(self):
        self.download(broken=[3])
        self.assert_restored()
        self.assertEqual(self.ranges[:4], [0, 100, 200, 200])
        self.assertEqual(self.waits, [0, 15])

    def test_starts_over_when_the_archive_is_damaged(self):
        self.download(damaged=[1])
        self.assert_restored()
        self.assertEqual(self.ranges.count(0), 2)

    def test_names_the_layer_and_leaves_nothing_after_the_last_attempt(self):
        with self.assertRaisesRegex(SystemExit, 'linux-x64/go from run 7 .* 5 attempts: operation timed out'):
            self.download(broken=range(1, 100))
        self.assertEqual(self.waits, [0, 15, 45, 90, 180])
        self.assertEqual(list(self.folder.parent.iterdir()), [])

    def test_only_the_intel_mac_downloads_one_layer_at_a_time(self):
        for system, arch, workers in (('macOS', 'X64', 1), ('macOS', 'ARM64', 4), ('Linux', 'X64', 4)):
            with mock.patch.dict(os.environ, RUNNER_OS=system, RUNNER_ARCH=arch), \
                    mock.patch.object(environments, 'ThreadPoolExecutor', wraps=environments.ThreadPoolExecutor) as pool, \
                    mock.patch.object(environments, 'download', lambda layer, source, folder: folder), \
                    contextlib.redirect_stdout(io.StringIO()):
                environments.use('{"a/b": {}}', 'a/b', self.folder)
            pool.assert_called_once_with(workers)


class Workflow(unittest.TestCase):
    def setUp(self):
        self.text = (environments.ROOT / '.github/workflows/ci.yml').read_text(encoding='utf-8')
        self.jobs = re.split(r'(?m)^  (?=[a-z][\w-]*:$)', self.text[self.text.index('\njobs:\n'):])

    def test_every_job_waits_for_the_machines_it_uses(self):
        checked = set()
        for job in self.jobs:
            used = {machine for machine, layer in re.findall(r'\b([a-z]+\d?(?:-[a-z]+\d+)?)/([a-z]+)\b', job)
                    if layer in environments.MACHINES.get(machine, (0, 0, {}))[2]}
            for machine in used:
                self.assertIn(f'build-{machine}', re.search(r'needs: (.*)', job).group(1), job.split(':')[0])
            checked |= used
        self.assertEqual(checked, set(environments.MACHINES))

    def test_every_machine_has_one_build_job(self):
        for machine in environments.MACHINES:
            self.assertEqual(self.text.count(f'machine: ${{{{ needs.environments.outputs.{machine} }}}}'), 1)


class Key(unittest.TestCase):
    def test_changes_only_with_what_defines_the_layer(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            shutil.copytree(environments.ROOT / 'tools/ci-env', root / 'tools/ci-env', ignore=shutil.ignore_patterns('__pycache__'))
            (root / 'tools/e2e').mkdir()
            shutil.copy(environments.ROOT / 'tools/e2e/install_clis.py', root / 'tools/e2e')
            (root / 'clis/x').mkdir(parents=True)
            cli, module = root / 'clis/x/cli.toml', root / 'go.mod'

            def definition(label, unix):
                cli.write_text(f'command = "x"\nlabel = "{label}"\n[install]\nunix = "{unix}"\n')

            def keys():
                return {(machine, layer): environments.key(machine, layer, root)
                        for machine, (_, _, layers) in environments.MACHINES.items() for layer in layers}

            def changed(before):
                return {layer for (_, layer), now in keys().items() if now != before[_, layer]}
            definition('a', 'one')
            module.write_text('module m\n\ngo 1.27.5\n')
            first = keys()
            self.assertEqual(len(set(first.values())), len(first))
            definition('b', 'one')
            module.write_text('module m\n\ngo 1.27.5\n\nrequire a/b v1.0.0\n')
            self.assertEqual(changed(first), set())
            definition('b', 'two')
            self.assertEqual(changed(first), {'clis'})
            second = keys()
            (root / 'tools/ci-env/install_tmux.sh').write_text('two')
            self.assertEqual(changed(second), {'mux'})
            third = keys()
            module.write_text('module m\n\ngo 1.28.0\n')
            self.assertTrue({'go', 'base'} <= changed(third) and 'mux' not in changed(third))


class RestoreLinks(unittest.TestCase):
    def restore(self, links):
        made = []
        with mock.patch.object(layer, 'link', lambda path, *_: made.append(path)):
            layer.restore_links(links, lambda target: target == 'release' or target.removesuffix('/bin') in made)
        return made

    def test_makes_a_junction_after_the_link_its_target_lies_behind(self):
        self.assertEqual(self.restore([['bin', 'current/bin', True, True], ['tool', 'any', False, False],
                                       ['current', 'release', True, True]]), ['tool', 'current', 'bin'])

    def test_names_a_junction_to_nothing(self):
        with self.assertRaisesRegex(SystemExit, 'gone'):
            self.restore([['bin', 'gone', True, True]])


@unittest.skipUnless(shutil.which('zstd'), 'needs zstd')
class Layer(unittest.TestCase):
    def test_restores_what_an_installation_added_and_changed(self):
        with tempfile.TemporaryDirectory() as folder:
            root, out = Path(folder) / 'machine', Path(folder) / 'layer'
            root.mkdir()
            (root / 'kept').write_text('kept')
            (root / 'profile').write_text('before')

            def layer(*args, **env):
                return subprocess.run([sys.executable, HERE / 'layer.py', *args], check=True, capture_output=True,
                                      text=True, env=dict(os.environ, **env))
            layer('snapshot', '--out', f'{folder}/before.json', str(root))
            (root / 'profile').write_text('after!')
            (root / 'empty').mkdir()
            (root / 'bin').mkdir()
            (root / 'bin/tool').write_text('é')
            (root / 'bin/tool').chmod(0o755)
            (root / 'bin/link').symlink_to('tool')
            layer('pack', '--since', f'{folder}/before.json', '--out', str(out), '--search-path', '/first', '--search-path', '/second')
            for path in ('bin/link', 'bin/tool', 'kept'):
                (root / path).unlink()
            (root / 'bin').rmdir()
            (root / 'empty').rmdir()
            (root / 'profile').write_text('before')
            layer('restore', str(out), GITHUB_PATH=f'{folder}/path')
            self.assertEqual((root / 'profile').read_text(), 'after!')
            self.assertEqual((root / 'bin/link').read_text(), 'é')
            self.assertTrue(os.access(root / 'bin/tool', os.X_OK))
            self.assertTrue((root / 'empty').is_dir())
            self.assertFalse((root / 'kept').exists())
            self.assertEqual((Path(folder) / 'path').read_text(), '/second\n/first\n')


if __name__ == '__main__':
    unittest.main()
