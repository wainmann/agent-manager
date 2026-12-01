import json
import os
import re
import subprocess
import sys
from urllib.parse import quote


def api(path, method='GET'):
    command = ['gh', 'api', '--method', method, f'repos/{os.environ["GITHUB_REPOSITORY"]}/{path}']
    result = subprocess.run(command, text=True, stdout=subprocess.PIPE, check=True)
    return json.loads(result.stdout) if result.stdout else None


def pages(path, key=None):
    result = []
    page = 1
    while True:
        data = api(f'{path}{"&" if "?" in path else "?"}per_page=100&page={page}')
        items = data[key] if key else data
        result.extend(items)
        if len(items) < 100:
            return result
        page += 1


def nightlies(releases):
    return sorted((release for release in releases
                   if release['tag_name'].startswith('nightly-')
                   and release['prerelease'] and not release['draft']),
                  key=lambda release: (release['published_at'], release['id']), reverse=True)


def eligible(runs, sha):
    applicable = [run for run in runs if run['head_sha'] == sha
                  and run['event'] == 'push' and run['head_branch'] == 'main']
    latest = max(applicable, key=lambda run: run['id'], default=None)
    return latest is not None and latest['status'] == 'completed' and latest['conclusion'] == 'success'


def gate():
    sha = api('commits/main')['sha']
    if not re.fullmatch('[0-9a-f]{40}', sha):
        raise ValueError('Invalid main SHA')
    ready = sha == os.environ['GITHUB_SHA']
    if not ready:
        print('::notice::Main advanced after this run started; defer to the next run to preserve provenance')
    for workflow in ('ci.yml', 'codeql.yml'):
        runs = pages(f'actions/workflows/{workflow}/runs?event=push&branch=main&head_sha={sha}', 'workflow_runs')
        if not eligible(runs, sha):
            print(f'::notice::{workflow} has no completed successful push run for {sha}')
            ready = False
    marker = f'Source SHA: {sha}'
    if any(marker in (release['body'] or '').splitlines() for release in nightlies(pages('releases'))):
        print(f'::notice::A published nightly already exists for {sha}')
        ready = False
    with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
        output.write(f'sha={sha}\nready={str(ready).lower()}\n')


def cleanup():
    for release in nightlies(pages('releases'))[5:]:
        tag = release['tag_name']
        api(f'releases/{release["id"]}', 'DELETE')
        api(f'git/refs/tags/{quote(tag, safe="")}', 'DELETE')
        print(f'Removed {tag}')


if __name__ == '__main__':
    {'gate': gate, 'cleanup': cleanup}[sys.argv[1]]()
