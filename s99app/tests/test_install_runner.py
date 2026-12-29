# s99app/tests/test_install_runner.py
import contextlib
import hashlib
import importlib.util
import io
import os
import re
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

FILES = Path(os.environ['S99APP_DIR'])
SPEC = importlib.util.spec_from_file_location('install_runner', FILES / 'install/run.py')
runner = importlib.util.module_from_spec(SPEC)
# dataclasses look their module up by name.
sys.modules['install_runner'] = runner
SPEC.loader.exec_module(runner)

VERSION = '1.0.0'
ALL_FORMATS = {'deb', 'rpm', 'pkg', 'archive'}


def release(directory: Path, formats=('deb', 'rpm', 'pkg', 'archive'), sums=True) -> Path:
    directory.mkdir(parents=True, exist_ok=True)
    lines = []
    for fmt in formats:
        path = directory / runner.artifact_name(VERSION, fmt)
        path.write_bytes(fmt.encode())
        lines.append(f'{hashlib.sha256(fmt.encode()).hexdigest()}  {path.name}')
    if sums:
        (directory / 'SHA256SUMS').write_text('\n'.join(lines) + '\n')
    return directory


class ArtifactTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.root = Path(self.directory.name)

    def tearDown(self):
        self.directory.cleanup()

    def test_release_artifacts_are_named_like_the_release_and_verified(self):
        found = runner.release_artifacts(VERSION, release(self.root / 'r'), ALL_FORMATS)
        self.assertEqual({fmt: path.name for fmt, path in found.items()}, {
            'deb': 'sample-app-1.0.0-linux-amd64.deb',
            'rpm': 'sample-app-1.0.0-linux-amd64.rpm',
            'pkg': 'sample-app-1.0.0-linux-amd64.pkg.tar.zst',
            'archive': 'sample-app-1.0.0-linux-amd64.tar.zst',
        })

    def test_checksum_lists_are_read_in_text_and_binary_mode_by_file_name(self):
        digest = 'a' * 64
        self.assertEqual(runner.read_sums(f'{digest}  dir/x.deb\n{digest} *y.rpm\nnot a line\n'),
                         {'x.deb': digest, 'y.rpm': digest})

    def test_a_changed_unlisted_or_missing_artifact_is_refused(self):
        directory = release(self.root / 'r')
        (directory / runner.artifact_name(VERSION, 'deb')).write_bytes(b'changed')
        with self.assertRaisesRegex(runner.UsageError, 'does not match its checksum'):
            runner.release_artifacts(VERSION, directory, {'deb'})
        unlisted = release(self.root / 'u', ('rpm',), sums=False)
        with self.assertRaisesRegex(runner.UsageError, 'has no SHA256SUMS'):
            runner.release_artifacts(VERSION, unlisted, {'rpm'})
        partial = release(self.root / 'p', ('deb', 'archive'))
        with self.assertRaisesRegex(runner.UsageError, 'has no sample-app-1.0.0-linux-amd64.rpm'):
            runner.release_artifacts(VERSION, partial, {'deb', 'rpm', 'archive'})
        (partial / 'sample-app-1.0.0-linux-amd64.rpm').write_bytes(b'rpm')
        with self.assertRaisesRegex(runner.UsageError, 'does not list sample-app-1.0.0-linux-amd64.rpm'):
            runner.release_artifacts(VERSION, partial, {'rpm'})

    def test_an_archive_outside_a_release_needs_its_sha256(self):
        archive = self.root / 'sample-app-1.0.0-linux-x86_64.tar.zst'
        archive.write_bytes(b'archive')
        with self.assertRaisesRegex(runner.UsageError, 'no sample-app-1.0.0-linux-x86_64.tar.zst.sha256'):
            runner.archive_artifact(archive)
        (self.root / (archive.name + '.sha256')).write_text(f'{hashlib.sha256(b"archive").hexdigest()}  {archive.name}\n')
        self.assertEqual(runner.archive_artifact(archive), {'archive': archive})
        archive.write_bytes(b'other')
        with self.assertRaisesRegex(runner.UsageError, 'does not match its checksum'):
            runner.archive_artifact(archive)

    def test_every_target_gets_its_package_and_the_archive(self):
        found = runner.release_artifacts(VERSION, release(self.root / 'r'), ALL_FORMATS)
        cases = runner.plan(list(runner.TARGETS), runner.FLOWS, found)
        self.assertEqual(len(cases), 2 * len(runner.TARGETS))
        self.assertEqual({(c.target, c.artifact.name.split('-linux-amd64')[1]) for c in cases if c.flow == 'package'}, {
            ('debian12', '.deb'), ('debian13', '.deb'), ('ubuntu2204', '.deb'), ('ubuntu2404', '.deb'),
            ('fedora45', '.rpm'), ('tumbleweed', '.rpm'), ('arch', '.pkg.tar.zst')})
        self.assertEqual({c.artifact.name for c in cases if c.flow == 'archive'},
                         {'sample-app-1.0.0-linux-amd64.tar.zst'})

    def test_a_missing_artifact_stops_the_plan_instead_of_dropping_its_flow(self):
        only_deb = {'deb': self.root / 'a.deb'}
        with self.assertRaisesRegex(runner.UsageError, 'fedora45 needs the rpm artifact for its package test'):
            runner.plan(['debian13', 'fedora45'], ('package',), only_deb)
        with self.assertRaisesRegex(runner.UsageError, 'debian13 needs the archive artifact for its archive test'):
            runner.plan(['debian13'], runner.FLOWS, only_deb)
        self.assertEqual(runner.wanted_formats(['arch', 'tumbleweed'], ('package',)), {'pkg', 'rpm'})
        self.assertEqual(runner.wanted_formats(['arch'], runner.FLOWS), {'pkg', 'archive'})
        self.assertEqual(runner.wanted_formats(['arch'], ('archive',)), {'archive'})


class IsolationTests(unittest.TestCase):
    case_dir = Path('/work/tests/data/install/20261104-120000/debian13-package')

    def cases(self):
        artifact = Path('/work/dist/release/1.0.0/sample-app-1.0.0-linux-amd64.deb')
        for flow in runner.FLOWS:
            for name in runner.TARGETS:
                yield runner.Case(name, flow, artifact)

    def package_phases(self):
        return dict(runner.phases(runner.Case('debian13', 'package', Path('/x/a.deb')), VERSION, 'r', 1000, self.case_dir))

    def test_every_generated_command_passes_the_checks(self):
        for case in self.cases():
            with self.subTest(target=case.target, flow=case.flow):
                case_dir = self.case_dir.parent / f'{case.target}-{case.flow}'
                runner.check_build(runner.build_argv(case, VERSION, 1000, Path('/tmp/context')))
                for _, argv in runner.phases(case, VERSION, '20261104-120000', 1000, case_dir):
                    runner.check_run(argv, case_dir)
                    self.assertEqual(argv[argv.index('--network') + 1], 'none')

    def test_the_test_user_drops_capabilities_and_only_removal_runs_as_root_on_a_read_only_home(self):
        steps = self.package_phases()
        self.assertEqual(steps['package'][steps['package'].index('--user') + 1], '1000:1000')
        self.assertIn('--cap-drop', steps['package'])
        self.assertIn(f'type=bind,source={self.case_dir}/home,target=/home/tester', steps['package'])
        self.assertEqual(steps['removed'][steps['removed'].index('--user') + 1], '0:0')
        mounts = [steps['removed'][i + 1] for i, arg in enumerate(steps['removed']) if arg == '--mount']
        self.assertEqual(mounts, [f'type=bind,source={self.case_dir}/home,target=/opt/s99app-test/home-before,readonly'])
        self.assertEqual(steps['package'][-3:], ['package', VERSION, 'apt'])
        self.assertEqual(steps['removed'][-2:], ['removed', 'apt'])

    def test_a_root_container_never_gets_a_writable_mount(self):
        removed = self.package_phases()['removed']
        at = removed.index('--mount')
        for mount in (f'type=bind,source={self.case_dir}/home,target=/home/tester',
                      f'type=bind,source={self.case_dir}/data,target=/opt/s99app-test/tests/data'):
            with self.subTest(mount=mount):
                with self.assertRaisesRegex(runner.Isolation, 'read-only mounts only'):
                    runner.check_run(removed[:at] + ['--mount', mount] + removed[at + 2:], self.case_dir)
        writable = f'type=bind,source={self.case_dir}/home,target=/opt/s99app-test/home-before'
        with self.assertRaisesRegex(runner.Isolation, 'must be mounted read-only'):
            runner.check_run(removed[:at] + ['--mount', writable] + removed[at + 2:], self.case_dir)

    def test_host_display_session_devices_network_and_environment_are_refused(self):
        good = self.package_phases()['package']
        image = good.index('sample-app-install/debian13:package-1.0.0')
        forbidden = [
            ['--network', 'host'],
            ['--net', 'host'],
            ['--privileged'],
            ['--device', '/dev/dri'],
            ['--ipc', 'host'],
            ['--pid', 'host'],
            ['-it'],
            ['--tty'],
            ['-e', 'DISPLAY'],
            ['--env', 'WAYLAND_DISPLAY=wayland-0'],
            ['--env-file', '/home/anna/.env'],
            ['-v', '/tmp/.X11-unix:/tmp/.X11-unix'],
            ['--volume', '/run/user/1000:/run/user/1000'],
            ['--mount', 'type=bind,source=/tmp/.X11-unix,target=/tmp/.X11-unix'],
            ['--mount', 'type=bind,source=/run/user/1000/bus,target=/opt/s99app-test/tests/data'],
            ['--mount', f'type=bind,source={self.case_dir}/../../../../..,target=/home/tester'],
            ['--mount', f'type=bind,source={self.case_dir}/home,target=/run/user/1000'],
            ['--mount', 'type=volume,source=x,target=/home/tester'],
            ['--mount', f'type=bind,source={self.case_dir}/home,target=/home/tester,bind-propagation=shared'],
            ['--cap-add', 'SYS_ADMIN'],
            ['--security-opt', 'seccomp=unconfined'],
            ['--volumes-from', 'other'],
            ['--userns', 'host'],
        ]
        for extra in forbidden:
            with self.subTest(extra=extra):
                with self.assertRaises(runner.Isolation):
                    runner.check_run(good[:image] + extra + good[image:], self.case_dir)

    def test_a_run_without_no_network_or_capability_drop_is_refused(self):
        good = self.package_phases()['package']
        without_network = good[:good.index('--network')] + good[good.index('--network') + 2:]
        with self.assertRaisesRegex(runner.Isolation, 'without --network'):
            runner.check_run(without_network, self.case_dir)
        at = good.index('--cap-drop')
        with self.assertRaisesRegex(runner.Isolation, 'drop every capability'):
            runner.check_run(good[:at] + good[at + 2:], self.case_dir)
        foreign = good[:good.index('sample-app-install/debian13:package-1.0.0')] + ['debian:13', 'sh']
        with self.assertRaisesRegex(runner.Isolation, 'image this runner built'):
            runner.check_run(foreign, self.case_dir)

    def test_builds_never_get_the_host_network_secrets_or_unknown_arguments(self):
        good = runner.build_argv(runner.Case('arch', 'package', Path('/x/a.pkg.tar.zst')), VERSION, 1000, Path('/tmp/c'))
        for extra in (['--network', 'host'], ['--secret', 'id=x'], ['--ssh', 'default'], ['--build-arg', 'DISPLAY=:0'],
                      ['--allow', 'security.insecure'], ['--tag', 'debian:13'], ['--target', 'tools']):
            with self.subTest(extra=extra):
                with self.assertRaises(runner.Isolation):
                    runner.check_build(good[:-1] + extra + good[-1:])


class HarnessTests(unittest.TestCase):
    def test_every_family_and_action_the_runner_uses_exists_in_distro_sh(self):
        distro = (FILES / 'install/distro.sh').read_text()
        labels = set(re.findall(r'^\s*([a-z]+:[a-z]+)\)', distro, re.MULTILINE))
        for target in runner.TARGETS.values():
            for action in ('tools', 'runtime', 'install', 'files', 'version', 'remove'):
                self.assertIn(f'{target.family}:{action}', labels)

    def test_inside_sh_takes_the_phases_the_runner_starts(self):
        inside = (FILES / 'install/inside.sh').read_text()
        cases = set(re.findall(r'^\s*([a-z]+:[0-9])\)', inside, re.MULTILINE))
        for case in [runner.Case('arch', flow, Path('/x/a')) for flow in runner.FLOWS]:
            for _, argv in runner.phases(case, VERSION, 'r', 1000, Path('/w/c')):
                command = argv[argv.index('/opt/s99app-test/inside.sh') + 1:]
                self.assertIn(f'{command[0]}:{len(command)}', cases)

    def test_base_images_are_pinned_by_digest(self):
        for name, target in runner.TARGETS.items():
            with self.subTest(target=name):
                self.assertRegex(target.base, r'@sha256:[0-9a-f]{64}$')

    def test_dry_run_prints_isolated_commands_and_runs_nothing(self):
        with tempfile.TemporaryDirectory() as directory:
            directory = release(Path(directory), ('deb', 'archive'))
            out = io.StringIO()
            with patch.object(runner.subprocess, 'run', side_effect=AssertionError('nothing may run')), \
                    contextlib.redirect_stdout(out):
                code = runner.main(['--dry-run', '--version', VERSION, '--release-dir', str(directory), 'ubuntu2204'])
            self.assertEqual(code, 0)
            commands = [line for line in out.getvalue().splitlines() if line.startswith('docker ')]
            # The package case is a build and two runs, the archive case a build and one run.
            self.assertEqual(len(commands), 5)
            self.assertTrue(all('--network none' in line for line in commands if line.startswith('docker run')))

    def test_an_archive_run_tests_the_archive_only(self):
        with tempfile.TemporaryDirectory() as directory:
            archive = Path(directory) / 'sample-app-1.0.0-linux-x86_64.tar.zst'
            archive.write_bytes(b'archive')
            archive.with_name(archive.name + '.sha256').write_text(
                f'{hashlib.sha256(b"archive").hexdigest()}  {archive.name}\n')
            out = io.StringIO()
            with patch.object(runner.subprocess, 'run', side_effect=AssertionError('nothing may run')), \
                    contextlib.redirect_stdout(out):
                code = runner.main(['--dry-run', '--version', VERSION, '--archive', str(archive), 'debian13', 'arch'])
            self.assertEqual(code, 0)
            builds = [line for line in out.getvalue().splitlines() if line.startswith('docker build')]
            self.assertEqual(len(builds), 2)
            self.assertTrue(all('--target archive' in line for line in builds))
            with contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(runner.main(['--dry-run', '--archive', str(archive), '--only', 'package']), 2)

    def test_the_release_files_come_from_dist_release_version_by_default(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            self.assertEqual(runner.main(['--dry-run', '--version', '9.9.9', 'arch']), 2)
        self.assertIn(f'{Path.cwd() / "dist/release/9.9.9"} has no SHA256SUMS', err.getvalue())

    def test_unknown_targets_and_missing_artifacts_exit_2(self):
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(runner.main(['--dry-run', 'windows']), 2)
            self.assertEqual(runner.main(['--dry-run', '--release-dir', '/nonexistent', 'arch']), 2)
            self.assertEqual(runner.main(['--dry-run', '--archive', '/nonexistent.tar.zst', 'arch']), 2)


if __name__ == '__main__':
    unittest.main()
