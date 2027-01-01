#!/usr/bin/env python3
"""Finds the prebuilt test machines a workflow run can reuse, and names the layers it has to build.

Each layer of a machine is a workflow artifact named after a hash of what defines that layer, so a change rebuilds the
layers it touches. A run reuses what main built. A run of a branch of this repository also reuses what earlier runs of
that branch built. A fork reuses main's alone. Python 3.11+ standard library, gh and curl only.
"""
import argparse
import hashlib
import json
import os
import shutil
import subprocess
import time
import tomllib
import zipfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from layer import restore

ROOT = Path(__file__).resolve().parents[2]
# The runner, the WSL distribution, and for each layer the files that define it.
MACHINES = {
    'linux-x64': ('ubuntu-latest', '', {'go': ['build_go.sh'], 'mux': ['install_tmux.sh'],
                                        'checks': ['install_checks.sh'], 'clis': ['build_clis.ps1']}),
    'linux-arm64': ('ubuntu-26.04-arm', '', {'go': ['build_go.sh'], 'clis': ['build_clis.ps1']}),
    'macos-arm64': ('macos-latest', '', {'go': ['build_go.sh'], 'mux': ['install_brew.sh'], 'clis': ['build_clis.ps1']}),
    'macos-x64': ('macos-26-intel', '', {'go': ['build_go.sh'], 'mux': ['install_macos_intel.sh'],
                                       'clis': ['build_clis.ps1']}),
    'windows-x64': ('windows-latest', '', {'go': ['build_go.sh'], 'mux': ['install_psmux.ps1'], 'clis': ['build_clis.ps1']}),
    'windows-arm64': ('windows-11-arm', '', {'go': ['build_go.sh'], 'mux': ['install_psmux.ps1'], 'clis': ['build_clis.ps1']}),
    'wsl2': ('windows-latest', 'Ubuntu-24.04', {'base': ['build_wsl.ps1', 'wsl_base.sh'],
                                                'clis': ['build_wsl.ps1', 'wsl_base.sh']}),
    'wsl1': ('windows-latest', 'Ubuntu-22.04', {'ssh': ['build_wsl.ps1', 'wsl_ssh.sh']}),
}
# What building a layer needs from the same machine.
NEEDS = {'checks': ('go',), 'clis': ('go', 'mux', 'base')}
CHUNK = 128 << 20
WAITS = (0, 15, 45, 90, 180)
# GitHub signs a download address for ten minutes.
ATTEMPT_SECONDS = 600


def key(machine, layer, root=ROOT):
    runner, distribution, layers = MACHINES[machine]
    digest = hashlib.sha256(json.dumps([machine, layer, runner, distribution]).encode())
    files = [*layers[layer], *([] if distribution else ['layer.py'])]
    paths = [root / 'tools/ci-env' / name for name in files]
    if layer == 'clis':
        paths.append(root / 'tools/e2e/install_clis.py')
        for path in sorted(root.glob('clis/*/cli.toml')):
            definition = tomllib.loads(path.read_text(encoding='utf-8'))
            digest.update(json.dumps([path.parent.name, definition['command'], definition.get('not_on_windows'),
                                      definition['install']], sort_keys=True).encode())
    for path in paths:
        digest.update(path.read_bytes().replace(b'\r', b''))
    if layer in ('go', 'checks') or machine == 'wsl2':
        lines = (root / 'go.mod').read_text(encoding='utf-8').splitlines()
        digest.update(next(line for line in lines if line.startswith('go ')).encode())
    return digest.hexdigest()[:16]


def artifact(machine, layer):
    return f'env-{machine}-{layer}-{key(machine, layer)}'


def reusable_run(artifacts, branch=None):
    """The run behind the newest usable artifact. A fork can name its branch main too."""
    def usable(each, name):
        run = each['workflow_run']
        return not each['expired'] and run['head_branch'] == name and run['head_repository_id'] == run['repository_id']
    for name in ('main', branch):
        found = [each for each in artifacts if name and usable(each, name)]
        if found:
            newest = max(found, key=lambda each: each['created_at'])
            return newest['workflow_run']['id'], f'{name}, {newest["created_at"]}'
    return None


def named(name):
    found = subprocess.run(['gh', 'api', f'repos/{os.environ["GITHUB_REPOSITORY"]}/actions/artifacts?per_page=100&name={name}'],
                           check=True, capture_output=True, text=True)
    return json.loads(found.stdout)['artifacts']


def resolve(fresh, branch, run, find=named):
    layers = [(machine, layer) for machine, (_, _, known) in MACHINES.items() for layer in known]
    with ThreadPoolExecutor(8) as pool:
        found = dict(zip(layers, pool.map(lambda each: None if fresh else reusable_run(find(artifact(*each)), branch), layers)))
    sources, outputs = {}, {}
    for (machine, layer), reused in found.items():
        sources[f'{machine}/{layer}'] = {'name': artifact(machine, layer), 'run': reused[0] if reused else run}
        print(f'{machine}/{layer}: ' + (f'reused from {reused[1]}, run {reused[0]}' if reused else 'built in this run'))
    for machine, (runner, distribution, known) in MACHINES.items():
        build = {layer: artifact(machine, layer) for layer in known if not found[machine, layer]}
        restore = {need for layer in build for need in NEEDS.get(layer, ()) if need in known and need not in build}
        outputs[machine] = json.dumps({'runner': runner, 'distribution': distribution, 'build': build,
                                       'restore': ' '.join(f'{machine}/{each}' for each in sorted(restore))}) if build else ''
    return {'sources': json.dumps(sources), **outputs}


def request(*command, stdout=subprocess.PIPE, **options):
    done = subprocess.run(command, stdout=stdout, stderr=subprocess.PIPE, **options)
    if done.returncode:
        raise ConnectionError(done.stderr.decode(errors='replace').strip() or f'{command[0]} exit code {done.returncode}')
    return done.stdout


def curl(*args, **options):
    return request('curl', '--silent', '--show-error', '--fail', '--connect-timeout', '30', *args, **options)


def locate(source):
    """The size of the newest artifact of that name in the run, and a signed address to download it from."""
    api = f'repos/{os.environ["GITHUB_REPOSITORY"]}/actions'
    listed = request('gh', 'api', f'{api}/runs/{source["run"]}/artifacts?per_page=100&name={source["name"]}', timeout=60)
    found = json.loads(listed)['artifacts']
    if not found:
        raise ConnectionError(f'the run holds no artifact {source["name"]}')
    newest = max(found, key=lambda each: each['created_at'])
    signed = curl('--max-time', '60', '--header', '@-', '--output', os.devnull, '--write-out', '%{redirect_url}',
                  f'https://api.github.com/{api}/artifacts/{newest["id"]}/zip',
                  input=f'Authorization: Bearer {os.environ["GH_TOKEN"]}'.encode())
    return newest['size_in_bytes'], signed.decode()


def fetch(source, archive):
    """Adds the chunks the archive still lacks. A chunk that breaks off is removed, the finished ones stay."""
    deadline = time.monotonic() + ATTEMPT_SECONDS
    size, address = locate(source)
    archive.touch()
    with open(archive, 'r+b', buffering=0) as out:
        for start in range(out.seek(0, os.SEEK_END), size, CHUNK):
            end = min(start + CHUNK, size)
            try:
                curl('--speed-time', '60', '--max-time', str(max(1, int(deadline - time.monotonic()))),
                     '--range', f'{start}-{end - 1}', address, stdout=out)
            except ConnectionError:
                out.truncate(start)
                raise


def download(layer, source, folder):
    archive = folder.with_name(f'{folder.name}.zip')
    archive.parent.mkdir(parents=True, exist_ok=True)
    for attempt, wait in enumerate(WAITS, 1):
        time.sleep(wait)
        try:
            fetch(source, archive)
            with zipfile.ZipFile(archive) as stored:
                stored.extractall(folder)
            archive.unlink()
            return folder
        except zipfile.BadZipFile as error:
            archive.unlink()
            shutil.rmtree(folder, ignore_errors=True)
            reason = str(error)
        except (ConnectionError, subprocess.TimeoutExpired) as error:
            reason = str(error)
        print(f'{layer}: attempt {attempt} of {len(WAITS)} failed: {reason}', flush=True)
    archive.unlink(missing_ok=True)
    raise SystemExit(f'{layer} from run {source["run"]} did not download in {len(WAITS)} attempts: {reason}')


def use(sources, layers, folder):
    if not sources:
        raise SystemExit('The environments job did not finish. Its log says why.')
    began = time.monotonic()
    # Parallel downloads time out on the Intel Mac runner.
    intel_mac = (os.environ['RUNNER_OS'], os.environ['RUNNER_ARCH']) == ('macOS', 'X64')
    with ThreadPoolExecutor(1 if intel_mac else 4) as pool:
        folders = list(pool.map(lambda each: download(each, json.loads(sources)[each], folder / each.replace('/', '-')),
                                layers.split()))
    print(f'downloaded in {time.monotonic() - began:.0f}s')
    for each in folders:
        if (each / 'layer.json').exists():
            restore(each)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='command', required=True)
    commands.add_parser('resolve')
    each = commands.add_parser('use')
    each.add_argument('--layers', required=True)
    each.add_argument('--folder', type=Path, required=True)
    args = parser.parse_args()
    if args.command == 'use':
        use(os.environ['SOURCES'], args.layers, args.folder)
        return
    found = resolve(os.environ['FRESH'] == 'true', os.environ['OWN_BRANCH'], int(os.environ['GITHUB_RUN_ID']))
    with open(os.environ['GITHUB_OUTPUT'], 'a', encoding='utf-8') as out:
        out.write(''.join(f'{name}={value}\n' for name, value in found.items()))


if __name__ == '__main__':
    main()
