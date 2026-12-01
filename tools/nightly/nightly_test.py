import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import nightly

FIXTURE = json.loads(Path(__file__).with_name('testdata').joinpath('api.json').read_text())
SHA = FIXTURE['run']['head_sha']


def run(**changes):
    return FIXTURE['run'] | dict(id=1, head_sha=SHA) | changes


def release(index, **changes):
    return FIXTURE['release'] | dict(id=index, tag_name=f'nightly-{index}', prerelease=True, draft=False,
                                   published_at=f'2026-11-{index:02}T00:00:00Z', body='') | changes


class NightlyTest(unittest.TestCase):
    def test_exact_sha_and_latest_run(self):
        self.assertTrue(nightly.eligible([run()], SHA))
        for changes in ({'head_sha': 'b' * 40}, {'event': 'pull_request'},
                        {'head_branch': 'other'}, {'status': 'in_progress'},
                        {'conclusion': 'failure'}, {'conclusion': 'cancelled'}):
            self.assertFalse(nightly.eligible([run(**changes)], SHA))
        self.assertFalse(nightly.eligible([], SHA))
        self.assertFalse(nightly.eligible([run(), run(id=2, status='queued')], SHA))

    def test_main_advanced_skips(self):
        with tempfile.NamedTemporaryFile() as output, patch.dict(
                os.environ, GITHUB_OUTPUT=output.name, GITHUB_SHA='b' * 40):
            with patch.object(nightly, 'api', return_value={'sha': SHA}), patch.object(
                    nightly, 'pages', side_effect=[[run()], [run()], []]):
                nightly.gate()
            self.assertTrue(Path(output.name).read_text().endswith('ready=false\n'))

    def test_gate_pending_skips(self):
        with tempfile.NamedTemporaryFile() as output, patch.dict(os.environ, GITHUB_OUTPUT=output.name, GITHUB_SHA=SHA):
            with patch.object(nightly, 'api', return_value={'sha': SHA}), patch.object(
                    nightly, 'pages', side_effect=[[], [run(status='queued')], []]):
                nightly.gate()
            self.assertTrue(Path(output.name).read_text().endswith('ready=false\n'))

    def test_pagination(self):
        with patch.object(nightly, 'api', side_effect=[[release(i) for i in range(100)], [release(101)]]) as api:
            self.assertEqual(len(nightly.pages('releases')), 101)
            self.assertIn('page=2', api.call_args.args[0])

    def test_cleanup_filters_and_order(self):
        releases = [release(i) for i in range(1, 8)] + [
            release(10, tag_name='v1.0.0'), release(11, prerelease=False), release(12, draft=True)]
        with patch.object(nightly, 'pages', return_value=releases), patch.object(nightly, 'api') as api:
            nightly.cleanup()
            self.assertEqual([call.args for call in api.call_args_list], [
                ('releases/2', 'DELETE'), ('git/refs/tags/nightly-2', 'DELETE'),
                ('releases/1', 'DELETE'), ('git/refs/tags/nightly-1', 'DELETE')])
        with patch.object(nightly, 'pages', return_value=releases), patch.object(nightly, 'api', side_effect=RuntimeError):
            with self.assertRaises(RuntimeError):
                nightly.cleanup()

    def test_gate_skip_and_api_failure(self):
        with tempfile.NamedTemporaryFile() as output, patch.dict(os.environ, GITHUB_OUTPUT=output.name, GITHUB_SHA=SHA):
            for releases, ready in (([], True), ([release(1, body=f'Source SHA: {SHA}')], False),
                                    ([release(1, body=f'Source SHA: {SHA}', draft=True)], True)):
                with patch.object(nightly, 'api', return_value={'sha': SHA}), patch.object(
                        nightly, 'pages', side_effect=[[run()], [run()], releases]):
                    nightly.gate()
                self.assertTrue(Path(output.name).read_text().endswith(f'ready={str(ready).lower()}\n'))
            with patch.object(nightly, 'api', side_effect=RuntimeError):
                with self.assertRaises(RuntimeError):
                    nightly.gate()


if __name__ == '__main__':
    unittest.main()
