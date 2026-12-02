"""Exercise build_demo's Docker CLI contract without a daemon or network."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[2] / 'test/scripts/deviceshifu-demo-aio.sh'


class DemoImageExports(unittest.TestCase):
    def run_exports(self, arch, host_os, fail_repo=''):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            docker = root / 'docker'
            docker.write_text('''#!/usr/bin/env bash
printf '%s\\n' "$*" >> calls
image=${!#}
if [[ "$1" == save && "${image%:*}" == "$FAIL_REPO" ]]; then exit 47; fi
''')
            docker.chmod(0o755)
            # Stop at the first binary download; these tests cover image exports only.
            curl = root / 'curl'
            curl.write_text('#!/bin/sh\nexit 67\n')
            curl.chmod(0o755)
            result = subprocess.run(
                ['bash', str(SCRIPT), 'build_demo', arch, host_os], cwd=root,
                env={**os.environ, 'PATH': tmp + os.pathsep + os.environ['PATH'],
                     'FAIL_REPO': fail_repo}, capture_output=True, text=True,
            )
            calls = [line.split() for line in (root / 'calls').read_text().splitlines()]
            return result, calls

    def test_each_export_matches_the_linux_platform_pulled(self):
        for arch, host_os in [('amd64', 'linux'), ('arm64', 'linux'), ('arm64', 'darwin')]:
            with self.subTest(arch=arch, host_os=host_os):
                result, calls = self.run_exports(arch, host_os)
                self.assertEqual(result.returncode, 67, result.stderr)
                pulls = [args for command, *args in calls if command == 'pull']
                saves = [args for command, *args in calls if command == 'save']
                self.assertTrue(any(args[-1].startswith('edgehub/') for args in pulls))
                self.assertTrue(any(not args[-1].startswith('edgehub/') for args in pulls))
                for args in pulls:
                    self.assertEqual(args[:-1], ['--platform=linux/' + arch])
                self.assertCountEqual(saves, pulls)

    def test_failed_save_is_not_masked_by_gzip(self):
        for repo in ['edgehub/shifu-controller', 'nginx']:
            with self.subTest(repo=repo):
                result, calls = self.run_exports('amd64', 'linux', repo)
                self.assertEqual(result.returncode, 47, result.stderr)
                self.assertEqual(calls[-1][-1].rsplit(':', 1)[0], repo)
