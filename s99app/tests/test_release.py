# s99app/tests/test_release.py
"""Runs release.sh in a temporary tree whose builders, go, git and checks are fakes."""

import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

FILES = Path(os.environ['S99APP_DIR'])
APP = os.environ['APP']
VERSION = '1.2.3'
NOTES = f'check notes CHANGELOG.md {VERSION}'

# Fakes log their calls to $FAKE_LOG; FAKE_FAIL names a step that exits 1 instead.
GO = r'''#!/usr/bin/env python3
import json, os, sys
from pathlib import Path
args = sys.argv[1:]
log = Path(os.environ['FAKE_LOG'])
if args[:2] == ['env', 'GOHOSTARCH']:
    print('amd64')
elif args[:2] == ['env', 'CC']:
    print('cc')
elif args[:3] == ['mod', 'edit', '-json']:
    print(json.dumps({'Replace': [
        {'Old': {'Path': 'example.invalid/engine'}, 'New': {'Path': '../Engine'}},
        {'Old': {'Path': 'example.invalid/remote'}, 'New': {'Path': 'example.invalid/fork', 'Version': 'v1.0.0'}},
    ]}))
elif args[:2] == ['list', '-m'] and args[-1] == 'github.com/smegg99/s99ab/v2':
    print(os.environ.get('FAKE_S99AB', 'v2.0.0'))
elif args[:1] == ['version']:
    print('go version go1.0 linux/amd64')
elif args[:4] == ['tool', 'wails3', 'tool', 'package']:
    form = args[args.index('-format') + 1]
    out = Path(args[args.index('-out') + 1])
    with log.open('a') as f:
        f.write('package %s BINARY=%s PACKAGE_ARCH=%s SOURCE_DATE_EPOCH=%s GOFLAGS=%s\n' % (
            form, os.environ.get('BINARY'), os.environ.get('PACKAGE_ARCH'),
            os.environ.get('SOURCE_DATE_EPOCH'), os.environ.get('GOFLAGS')))
    if os.environ.get('FAKE_FAIL') == 'package-' + form:
        sys.exit(1)
    ext = {'deb': 'deb', 'rpm': 'rpm', 'archlinux': 'pkg.tar.zst'}[form]
    content = '%s %s %s' % (form, os.environ['PACKAGE_ARCH'], Path(os.environ['BINARY']).read_text())
    if os.environ.get('FAKE_FAIL') == 'unstable-' + form:
        content += str(os.urandom(4))
    if os.environ.get('FAKE_FAIL') != 'empty-' + form:
        (out / ('sample-app.' + ext)).write_text(content)
else:
    sys.exit('fake go: unexpected ' + ' '.join(args))
'''
GIT = r'''#!/usr/bin/env python3
import os, sys
from pathlib import Path
args = sys.argv[1:]
where = '.'
if args[:1] == ['-C']:
    where, args = args[1], args[2:]
args = [a for a in args if a != '--no-optional-locks']
dirty = any(where.rstrip('/').endswith(d) for d in os.environ.get('FAKE_DIRTY', '').split(',') if d)
if args[:2] == ['rev-parse', 'HEAD']:
    print('c0ffee' + str(len(where)).zfill(2) + '0' * 32)
elif args[:1] == ['status']:
    if dirty:
        print(' M some/file.go')
    if where == '.' and Path('changed-by-build').exists():
        print('?? changed-by-build')
elif args[:2] == ['diff', 'HEAD']:
    if dirty:
        sys.stdout.write('some/file.go\0')
elif args[:1] == ['ls-files']:
    if Path('changed-by-build').exists():
        sys.stdout.write('changed-by-build\0')
elif args[:1] == ['log']:
    print('1700000000')
elif args[:1] == ['describe']:
    print(os.environ.get('FAKE_TAG', 'v2.0.0'))
else:
    sys.exit('fake git: unexpected ' + ' '.join(args))
'''
CHECK = r'''#!/usr/bin/env python3
import os, sys
from pathlib import Path
with Path(os.environ['FAKE_LOG']).open('a') as f:
    f.write('check ' + ' '.join(sys.argv[1:]) + '\n')
if os.environ.get('FAKE_FAIL') == 'check-' + sys.argv[1]:
    sys.exit('ERR: fake check failed')
print('OK: fake check ' + sys.argv[1])
'''
S99APP = r'''#!/usr/bin/env python3
import os, sys
from pathlib import Path
if sys.argv[1] == 'node':
    os.execvp(sys.argv[2], sys.argv[2:])
with Path(os.environ['FAKE_LOG']).open('a') as f:
    f.write(' '.join(sys.argv[1:]) + '\n')
if os.environ.get('FAKE_FAIL') == 'notices':
    sys.exit('ERR: THIRD_PARTY_NOTICES is out of date; run s99app notices')
print('OK: THIRD_PARTY_NOTICES is current')
'''
BUILD = '''#!/usr/bin/env bash
set -eu
echo build >> "$FAKE_LOG"
[ "${FAKE_FAIL:-}" != build ] || exit 1
mkdir -p bin
echo "linux-amd64 program" > bin/sample-app
[ "${FAKE_FAIL:-}" != dirty-build ] || touch changed-by-build
[ "${FAKE_FAIL:-}" != rewrite-build ] || echo rewritten > some/file.go
'''
CROSS = '''#!/usr/bin/env bash
set -eu
echo "cross $*" >> "$FAKE_LOG"
[ "${FAKE_FAIL:-}" != cross ] || exit 1
echo "linux/$1: fake cross image" >> "$RELEASE_PROVENANCE"
echo "linux-$1 program" > "$2"
'''
PACKAGE = '''#!/usr/bin/env bash
set -eu
echo "archive $* SOURCE_DATE_EPOCH=$SOURCE_DATE_EPOCH" >> "$FAKE_LOG"
[ "${FAKE_FAIL:-}" != archive ] || exit 1
name="sample-app-1.2.3-linux-$3"
{ echo archive; cat "$1"; } > "$2/$name.tar.zst"
echo sum > "$2/$name.tar.zst.sha256"
'''
APPIMAGE = '''#!/usr/bin/env bash
set -eu
echo "appimage $*" >> "$FAKE_LOG"
[ "${FAKE_FAIL:-}" != appimage ] || exit 1
echo "appimage: fake image" >> "$RELEASE_PROVENANCE"
{ echo appimage; cat "$1"; } > "$2"
'''
WINDOWS = '''#!/usr/bin/env bash
set -eu
echo "windows $*" >> "$FAKE_LOG"
[ "${FAKE_FAIL:-}" != windows ] || exit 1
[ -z "${RELEASE_PROVENANCE:-}" ] || echo "windows/amd64: fake nsis" >> "$RELEASE_PROVENANCE"
mkdir -p "$1"
echo program > "$1/sample-app.exe"
case "${FAKE_FAIL:-}" in
    empty-installer) : > "$1/sample-app-installer.exe" ;;
    unstable-installer) echo "installer $1" > "$1/sample-app-installer.exe" ;;
    *) echo installer > "$1/sample-app-installer.exe" ;;
esac
'''
TOOLS = {
    'go': GO,
    'git': GIT,
    'cc': '#!/bin/sh\necho "cc (fake) 1.0"\n',
    'node': '#!/bin/sh\necho v22.0.0\n',
    'pnpm': '#!/bin/sh\necho 10.0.0\n',
    'pkg-config': '#!/bin/sh\necho 1.0\n',
    'sleep': '#!/bin/sh\nexit 0\n',
    # release.sh only looks for these; the fakes never call them.
    **{name: '#!/bin/sh\nexit 99\n' for name in ('7z', 'bsdtar', 'curl', 'desktop-file-validate', 'docker',
                                                  'unsquashfs', 'zstd')},
}
LINUX_AMD64 = [f'{APP}-{VERSION}-linux-amd64.{ext}' for ext in ('AppImage', 'deb', 'pkg.tar.zst', 'rpm', 'tar.zst')]
LINUX_ARM64 = [f'{APP}-{VERSION}-linux-arm64.{ext}' for ext in ('deb', 'pkg.tar.zst', 'rpm', 'tar.zst')]
WINDOWS_AMD64 = [f'{APP}-{VERSION}-windows-amd64-installer.exe', f'{APP}-{VERSION}-windows-amd64.exe']


class Run:
    """What one release run left, read before its temporary tree is deleted."""

    def __init__(self, result, root, out):
        self.result = result
        self.contents = {p.name: p.read_bytes() for p in out.iterdir()} if out.is_dir() else {}
        self.files = sorted(self.contents)
        self.log = (root / 'fake.log').read_text().splitlines() if (root / 'fake.log').exists() else []
        self.leftover = sorted(p.name for p in (root / 'dist').iterdir()) if (root / 'dist').is_dir() else []

    def text(self, name):
        return self.contents[name].decode()

    def failed(self):
        lines = [line for line in self.result.stderr.splitlines() if line.startswith('failed: ')]
        return lines[-1].split()[1:] if lines else []


class ReleaseTests(unittest.TestCase):
    def release(self, *targets, env=None, setup=None, layer='github:smegg99/S99AB#v2.0.0'):
        with tempfile.TemporaryDirectory(prefix='release-test-') as temporary:
            base = Path(temporary)
            root = base / 'app'
            tools = base / 'tools'
            shared = base / 's99app/scripts'
            for directory in (root / 'scripts', root / 'frontend', tools, shared, base / 'Engine', base / 'S99AB'):
                directory.mkdir(parents=True)
            (root / 'frontend/package.json').write_text(json.dumps(
                {'dependencies': {'@smegg99/s99ab': layer, 'vue': '3.0.0'}}))
            shutil.copy(FILES / 'scripts/release.sh', shared)
            files = {shared / name: body for name, body in (
                ('release_check.py', CHECK), ('linux-cross.sh', CROSS), ('package.sh', PACKAGE),
                ('appimage.sh', APPIMAGE), ('windows.sh', WINDOWS))}
            files |= {root / 'scripts/build.sh': BUILD, base / 's99app/s99app': S99APP}
            files.update({tools / name: body for name, body in TOOLS.items()})
            for path, body in files.items():
                path.write_text(body)
                path.chmod(0o755)
            if setup:
                setup(root, tools)
            environment = {key: value for key, value in os.environ.items()
                           if key not in ('SOURCE_DATE_EPOCH', 'GOFLAGS')}
            environment |= {'PATH': f'{tools}{os.pathsep}{os.environ["PATH"]}', 'FAKE_LOG': str(root / 'fake.log'),
                            'S99APP': str(base / 's99app/s99app'), 'S99APP_DIR': str(shared.parent), 'APP_VERSION': VERSION}
            environment |= env or {}
            result = subprocess.run(['bash', str(shared / 'release.sh'), *targets], cwd=root, env=environment,
                                    capture_output=True, text=True, timeout=60)
            kind = 'rehearsal' if '--rehearsal' in targets else 'release'
            return Run(result, root, root / 'dist' / kind / VERSION)

    def test_every_target_with_sums_and_provenance(self):
        run = self.release('linux/amd64', 'linux/arm64', 'windows/amd64')
        self.assertEqual(run.result.returncode, 0, run.result.stderr)
        artifacts = sorted(LINUX_AMD64 + LINUX_ARM64 + WINDOWS_AMD64)
        self.assertEqual(run.files, sorted(artifacts + ['PROVENANCE.txt', 'SHA256SUMS']))
        summed = sorted(line.split()[1] for line in run.text('SHA256SUMS').splitlines())
        self.assertEqual(summed, sorted(artifacts + ['PROVENANCE.txt']))
        self.assertEqual(run.text('PROVENANCE.txt').splitlines()[-3:],
                         ['appimage: fake image', 'linux/arm64: fake cross image', 'windows/amd64: fake nsis'])
        provenance = hashlib.sha256(run.contents['PROVENANCE.txt']).hexdigest()
        self.assertIn(f'{provenance}  PROVENANCE.txt', run.text('SHA256SUMS').splitlines())
        self.assertEqual(run.leftover, ['release'])
        self.assertIn('built:  linux/amd64 linux/arm64 windows/amd64', run.result.stdout)
        self.assertIn(f'tag: v{VERSION} ', run.result.stdout)

    def test_provenance_names_every_tree_and_its_state(self):
        run = self.release('linux/amd64')
        provenance = run.text('PROVENANCE.txt').splitlines()
        self.assertEqual(provenance[:3], [f'{APP} {VERSION}', 'kind: release', 'targets: linux/amd64'])
        self.assertRegex(provenance[3], r'^repository: c0ffee\w{34} clean$')
        self.assertRegex(provenance[4], r'^replace example\.invalid/engine => \.\./Engine: c0ffee\w{34} clean$')
        self.assertEqual(provenance[5], '@smegg99/s99ab => github:smegg99/S99AB#v2.0.0')
        self.assertFalse(any('example.invalid/remote' in line for line in provenance))
        self.assertIn('source_date_epoch: 1700000000 (2023-11-14T22:13:20Z)', provenance)

    def test_each_program_and_package_is_checked(self):
        run = self.release('linux/amd64', 'linux/arm64', 'windows/amd64')
        checks = [line.split()[1:3] for line in run.log if line.startswith('check ')]
        stage = lambda path: path.split('/dist/')[-1]
        names = [(kind, stage(path)) for kind, path in checks]
        for want in (('go', 'linux-amd64/sample-app'), ('elf', 'linux-amd64/sample-app'),
                     ('version', 'linux-amd64/sample-app'), ('same', 'linux-amd64/sample-app'),
                     ('appimage', f'linux-amd64/{APP}-{VERSION}-linux-amd64.AppImage'),
                     ('go', 'linux-arm64/sample-app'), ('elf', 'linux-arm64/sample-app'),
                     ('same', 'linux-arm64/sample-app'), ('go', 'windows-amd64/first/sample-app.exe'),
                     ('pe', 'windows-amd64/first/sample-app.exe'),
                     ('installer', 'windows-amd64/first/sample-app-installer.exe')):
            self.assertIn(want, [(kind, name.split('/', 1)[-1]) for kind, name in names])
        # A foreign architecture cannot run here.
        self.assertNotIn(('version', 'linux-arm64/sample-app'), [(k, n.split('/', 1)[-1]) for k, n in names])
        self.assertIn('arm64 does not run', run.result.stdout)

    def test_packages_get_the_binary_arch_and_a_fixed_time(self):
        run = self.release('linux/arm64')
        packaging = [line for line in run.log if line.startswith('package ')]
        self.assertEqual(len(packaging), 6)
        for line in packaging:
            self.assertRegex(line, r'BINARY=/\S+/linux-arm64/sample-app PACKAGE_ARCH=arm64 '
                                   r'SOURCE_DATE_EPOCH=1700000000 GOFLAGS=-mod=readonly$')
        self.assertIn('cross arm64', ' '.join(run.log))
        self.assertTrue(any(line.startswith('archive ') and line.endswith('arm64 SOURCE_DATE_EPOCH=1700000000')
                            for line in run.log))

    def test_usage_errors_build_nothing(self):
        for targets in (('linux/riscv64',), ('linux/amd64', 'darwin/arm64')):
            with self.subTest(targets=targets):
                run = self.release(*targets)
                self.assertEqual(run.result.returncode, 2, run.result.stderr)
                self.assertEqual(run.log, [])

    def test_a_dirty_tree_is_refused_unless_rehearsed(self):
        for dirty in ('.', 'Engine'):
            with self.subTest(dirty=dirty):
                run = self.release('linux/amd64', env={'FAKE_DIRTY': dirty})
                self.assertEqual(run.result.returncode, 1, run.result.stdout)
                self.assertIn('clean, committed trees', run.result.stderr)
                self.assertEqual(run.log, [NOTES])
                self.assertEqual(run.leftover, [])
        run = self.release('--rehearsal', 'linux/amd64', env={'FAKE_DIRTY': '.,Engine'})
        self.assertEqual(run.result.returncode, 0, run.result.stderr)
        self.assertEqual(run.leftover, ['rehearsal'])
        provenance = run.text('PROVENANCE.txt')
        self.assertIn('kind: rehearsal (dirty trees allowed)', provenance)
        self.assertRegex(provenance, r'repository: \w+ dirty')
        self.assertRegex(provenance, r'example\.invalid/engine => \.\./Engine: \w+ dirty')

    def test_the_ui_layer_must_be_the_release_go_requires(self):
        run = self.release('linux/amd64', env={'FAKE_S99AB': 'v2.1.0'})
        self.assertEqual(run.result.returncode, 1, run.result.stdout)
        self.assertIn('go.mod requires s99ab v2.1.0', run.result.stderr)

    def test_a_linked_ui_layer_must_be_committed_and_carry_its_tag(self):
        run = self.release('linux/amd64', layer='link:../../S99AB')
        self.assertEqual(run.result.returncode, 0, run.result.stderr)
        self.assertRegex(run.text('PROVENANCE.txt'), r'(?m)^@smegg99/s99ab => link:\.\./\.\./S99AB: c0ffee\w{34} clean$')
        for env in ({'FAKE_DIRTY': 'S99AB'}, {'FAKE_TAG': 'v1.8.1'}):
            with self.subTest(env=env):
                run = self.release('linux/amd64', layer='link:../../S99AB', env=env)
                self.assertEqual(run.result.returncode, 1, run.result.stdout)
                self.assertIn('S99AB', run.result.stderr)

    def test_a_failed_step_fails_its_target_and_withholds_the_sums(self):
        for step, target in (('check-elf', 'linux/amd64'), ('check-same', 'linux/arm64'), ('check-pe', 'windows/amd64'),
                             ('check-installer', 'windows/amd64'), ('check-appimage', 'linux/amd64'),
                             ('check-version', 'linux/amd64'), ('cross', 'linux/arm64'), ('appimage', 'linux/amd64'),
                             ('archive', 'linux/amd64'), ('package-rpm', 'linux/amd64'), ('windows', 'windows/amd64')):
            with self.subTest(step=step):
                run = self.release('linux/amd64', 'linux/arm64', 'windows/amd64', env={'FAKE_FAIL': step})
                self.assertNotEqual(run.result.returncode, 0, run.result.stdout)
                self.assertIn(target, run.failed())
                self.assertNotIn('SHA256SUMS', run.files)

    def test_release_notes_must_name_the_version_before_anything_runs(self):
        run = self.release('linux/amd64', env={'FAKE_FAIL': 'check-notes'})
        self.assertEqual(run.result.returncode, 1, run.result.stdout)
        self.assertEqual(run.log, [NOTES])
        self.assertEqual(run.leftover, [])

    def test_the_notices_are_checked_after_the_build_before_any_target(self):
        run = self.release('linux/amd64', 'windows/amd64')
        self.assertEqual(run.result.returncode, 0, run.result.stderr)
        self.assertEqual(run.log[:3], [NOTES, 'build', 'notices --check'])

    def test_a_failed_build_or_stale_notices_stop_the_release(self):
        for step in ('build', 'notices'):
            with self.subTest(step=step):
                run = self.release('linux/amd64', 'windows/amd64', env={'FAKE_FAIL': step})
                self.assertNotEqual(run.result.returncode, 0)
                self.assertNotIn('SHA256SUMS', run.files)
                self.assertEqual([line for line in run.log if not line.startswith(('build', 'notices'))], [NOTES])
        self.assertIn('run s99app notices', run.result.stderr)

    def test_packages_must_be_reproducible_and_present(self):
        for step in ('unstable-deb', 'unstable-archlinux', 'empty-rpm', 'empty-installer', 'unstable-installer'):
            with self.subTest(step=step):
                run = self.release('linux/amd64', 'windows/amd64', env={'FAKE_FAIL': step})
                self.assertNotEqual(run.result.returncode, 0, run.result.stdout)
                self.assertNotIn('SHA256SUMS', run.files)
        run = self.release('linux/amd64', env={'FAKE_FAIL': 'unstable-deb'})
        self.assertIn('two builds of sample-app.deb differ', run.result.stderr)

    def test_collection_failures_are_fatal(self):
        def failing(tool):
            def setup(_root, tools):
                (tools / tool).write_text('#!/bin/sh\nexit 23\n')
                (tools / tool).chmod(0o755)
            return setup
        for tool, target in (('mv', 'linux/amd64'), ('mv', 'windows/amd64'), ('cmp', 'linux/amd64'),
                             ('sha256sum', 'linux/amd64')):
            with self.subTest(tool=tool, target=target):
                run = self.release(target, setup=failing(tool))
                self.assertNotEqual(run.result.returncode, 0, run.result.stdout)
                self.assertNotIn('SHA256SUMS', run.files)

    def test_a_build_that_changes_the_tree_fails(self):
        run = self.release('linux/amd64', env={'FAKE_FAIL': 'dirty-build'})
        self.assertNotEqual(run.result.returncode, 0)
        self.assertIn('the build changed the working tree', run.result.stderr)
        self.assertIn('working-tree', run.failed())
        self.assertNotIn('SHA256SUMS', run.files)

    def test_a_rehearsal_sees_a_rewrite_of_a_file_that_was_already_changed(self):
        def changed(root, _tools):
            (root / 'some').mkdir()
            (root / 'some/file.go').write_text('edited before the release\n')
        env = {'FAKE_DIRTY': '.'}
        run = self.release('--rehearsal', 'linux/amd64', env=env, setup=changed)
        self.assertEqual(run.result.returncode, 0, run.result.stderr)
        run = self.release('--rehearsal', 'linux/amd64', env=env | {'FAKE_FAIL': 'rewrite-build'}, setup=changed)
        self.assertNotEqual(run.result.returncode, 0)
        self.assertIn('the build changed the working tree', run.result.stderr)
        self.assertNotIn('SHA256SUMS', run.files)

    def test_earlier_artifacts_go_and_foreign_files_stop_the_run(self):
        def stale(root, _tools):
            out = root / 'dist/release' / VERSION
            out.mkdir(parents=True)
            (out / f'{APP}-{VERSION}-windows-amd64.exe').write_text('old')
            (out / 'SHA256SUMS').write_text('old')
        run = self.release('linux/amd64', setup=stale)
        self.assertEqual(run.result.returncode, 0, run.result.stderr)
        self.assertNotIn(f'{APP}-{VERSION}-windows-amd64.exe', run.files)

        def foreign(root, _tools):
            out = root / 'dist/release' / VERSION
            out.mkdir(parents=True)
            (out / 'notes.txt').write_text('mine')
        run = self.release('linux/amd64', setup=foreign)
        self.assertEqual(run.result.returncode, 1, run.result.stdout)
        self.assertIn('did not write', run.result.stderr)
        self.assertEqual(run.log, [NOTES])


if __name__ == '__main__':
    unittest.main()
