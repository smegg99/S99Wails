# s99app/tests/test_release_check.py
import contextlib
import gzip
import io
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import unittest

FILES = Path(os.environ['S99APP_DIR'])
sys.path.insert(0, str(FILES / 'scripts'))
import release_check as rc  # noqa: E402

LICENSE = Path('LICENSE').read_bytes()
NOTICES = Path('THIRD_PARTY_NOTICES').read_bytes()


def readelf(path, flag):
    return subprocess.run(['readelf', flag, '-W', str(path)], capture_output=True, text=True, check=True).stdout


def tar_bytes(entries, compress=None):
    buffer = io.BytesIO()
    with tarfile.open(fileobj=buffer, mode='w') as archive:
        for name, data, mode in entries:
            info = tarfile.TarInfo(name)
            info.size, info.mode = len(data), mode
            archive.addfile(info, io.BytesIO(data))
    raw = buffer.getvalue()
    if compress == 'gz':
        return gzip.compress(raw, mtime=0)
    if compress == 'zst':
        return subprocess.run(['zstd', '-qc'], input=raw, capture_output=True, check=True).stdout
    return raw


def ar_bytes(members):
    out = b'!<arch>\n'
    for name, data in members:
        out += f'{name:<16}{0:<12}{0:<6}{0:<6}{0o100644:<8o}{len(data):<10}`\n'.encode() + data
        out += b'\n' if len(data) % 2 else b''
    return out


def elf_bytes(needed=('libwebkit2gtk-4.1.so.0', 'libc.so.6'), text=b'code', runpath=None):
    dynstr, dynamic = b'\0', b''
    for name in needed:
        dynamic += struct.pack('<qQ', 1, len(dynstr))
        dynstr += name.encode() + b'\0'
    if runpath:
        dynamic += struct.pack('<qQ', 29, len(dynstr))
        dynstr += runpath.encode() + b'\0'
    dynamic += struct.pack('<qQ', 0, 0)
    names = b'\0.dynstr\0.dynamic\0.text\0.shstrtab\0'
    body, sections = b'', []
    for name, kind, data, link in (('.dynstr', 3, dynstr, 0), ('.dynamic', 6, dynamic, 1), ('.text', 1, text, 0),
                                   ('.shstrtab', 3, names, 0)):
        sections.append(struct.pack('<IIQQQQIIQQ', names.index(name.encode()), kind, 0, 0, 64 + len(body), len(data),
                                    link, 0, 1, 0))
        body += data
    header = bytearray(64)
    header[:7] = b'\x7fELF\x02\x01\x01'
    struct.pack_into('<HHIQQQIHHHHHH', header, 16, 2, 62, 1, 0, 0, 64 + len(body), 0, 64, 0, 0, 64, 5, 4)
    return bytes(header) + body + bytes(64) + b''.join(sections)


def version_node(key, value=b'', children=(), text=False):
    """A VS_VERSIONINFO node; the length of a text value counts characters, not bytes."""
    data = struct.pack('<HHH', 0, len(value) // 2 if text else len(value), int(text))
    data += key.encode('utf-16-le') + b'\0\0'
    data += b'\0' * (-len(data) % 4) + value
    for child in children:
        data += b'\0' * (-len(data) % 4) + child
    return struct.pack('<H', len(data)) + data[2:]


STRINGS = {'FileVersion': '1.0.0', 'ProductVersion': '1.0.0', 'ProductName': 'Sample'}


def pe_bytes(machine=0x8664, magic=0x20B, subsystem=2, version=(1, 0, 0), product=None, strings=STRINGS):
    major, minor, patch = version
    pmajor, pminor, ppatch = product or version
    fixed = struct.pack('<IIIIII', 0xFEEF04BD, 0x10000, (major << 16) | minor, patch << 16,
                        (pmajor << 16) | pminor, ppatch << 16) + bytes(28)
    table = version_node('040904b0', children=[version_node(name, f'{value}\0'.encode('utf-16-le'), text=True)
                                                for name, value in strings.items()])
    resources = version_node('VS_VERSION_INFO', fixed, [version_node('StringFileInfo', children=[table])])
    optional = bytearray(240)
    struct.pack_into('<H', optional, 0, magic)
    struct.pack_into('<H', optional, 68, subsystem)
    pe_at, section_at = 0x80, 0x80 + 24 + len(optional)
    data_at = section_at + 40
    header = bytearray(data_at)
    header[:2] = b'MZ'
    struct.pack_into('<I', header, 0x3C, pe_at)
    header[pe_at:pe_at + 4] = b'PE\0\0'
    struct.pack_into('<HHIIIHH', header, pe_at + 4, machine, 1, 0, 0, 0, len(optional), 0x22)
    header[pe_at + 24:section_at] = optional
    header[section_at:section_at + 8] = b'.rsrc\0\0\0'
    struct.pack_into('<IIII', header, section_at + 8, len(resources), 0x1000, len(resources), data_at)
    return bytes(header) + resources


class ElfTests(unittest.TestCase):
    def test_needed_and_glibc_match_readelf(self):
        for path in (shutil.which('true'), shutil.which('python3'), shutil.which('readelf')):
            with self.subTest(path=path):
                elf = rc.Elf(Path(path).resolve().read_bytes())
                want = re.findall(r'\(NEEDED\)\s+Shared library: \[([^\]]+)\]', readelf(path, '-d'))
                self.assertEqual(elf.needed(), want)
                versions = re.findall(r'Name: GLIBC_(\d+)\.(\d+)', readelf(path, '-V'))
                self.assertEqual(elf.glibc(), max((int(a), int(b)) for a, b in versions))
                self.assertEqual(elf.machine, rc.MACHINES['amd64'])

    def test_static_program_needs_no_glibc(self):
        go = Path(subprocess.run(['go', 'env', 'GOROOT'], capture_output=True, text=True, check=True).stdout.strip(), 'bin/go')
        elf = rc.Elf(go.read_bytes())
        self.assertIsNone(elf.glibc())
        self.assertEqual(elf.needed(), [])

    def test_foreign_libraries_and_symbols_fail(self):
        with self.assertRaisesRegex(rc.CheckError, 'outside the allowlist: libpython'):
            rc.check_elf(Path(shutil.which('python3')).resolve(), 'amd64')
        with self.assertRaisesRegex(rc.CheckError, 'built for ELF machine 62, not arm64'):
            rc.check_elf(shutil.which('true'), 'arm64')
        with self.assertRaisesRegex(rc.CheckError, 'not an ELF file'):
            rc.Elf(b'#!/bin/sh\n')

    def test_glibc_floor(self):
        original = rc.GLIBC_FLOOR
        try:
            rc.GLIBC_FLOOR = (2, 2)
            with self.assertRaisesRegex(rc.CheckError, r'above the 2\.2 floor'):
                rc.check_elf(shutil.which('true'), 'amd64', needed=False)
        finally:
            rc.GLIBC_FLOOR = original


class PeTests(unittest.TestCase):
    def check(self, data, version='1.0.0', program=True):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory, 'x.exe')
            path.write_bytes(data)
            rc.check_pe(path, version, program)

    def test_program(self):
        self.check(pe_bytes())
        for data, error in ((pe_bytes(subsystem=3), 'console program'), (pe_bytes(machine=0x14C), 'machine 0x14c'),
                            (pe_bytes(version=(1, 0, 1)), 'want 1.0.0'), (pe_bytes(product=(0, 0, 0)), 'want 1.0.0'),
                            (b'\x7fELF' + bytes(60), 'not a Windows program')):
            with self.subTest(error=error), self.assertRaisesRegex(rc.CheckError, error):
                self.check(data)

    def test_version_strings(self):
        for strings, error in (({'ProductVersion': '1.0.0'}, "FileVersion is None, want '1.0.0'"),
                               ({'FileVersion': '1.0.0', 'ProductVersion': '1.0.1'}, "ProductVersion is '1.0.1'"),
                               ({'FileVersion': '', 'ProductVersion': '1.0.0'}, "FileVersion is '', want")):
            with self.subTest(error=error), self.assertRaisesRegex(rc.CheckError, error):
                self.check(pe_bytes(strings=strings))

    def test_the_program_resource_from_info_json(self):
        version = os.environ['APP_VERSION']
        with tempfile.TemporaryDirectory(prefix='release-syso-test-') as directory:
            icon, syso = Path(directory, 'icon.ico'), Path(directory, 'resource.syso')
            for args in (['icons', '-input', FILES / 'icons/256x256/apps/sample-app.png', '-windowsfilename', icon,
                          '-macfilename', ''],
                         ['syso', '-arch', 'amd64', '-icon', icon, '-manifest', FILES / 'windows/wails.exe.manifest',
                          '-info', FILES / 'windows/info.json', '-out', syso]):
                subprocess.run(['go', 'tool', 'wails3', 'generate', *map(str, args)], check=True, capture_output=True)
            strings = rc.version_strings(syso.read_bytes())
        self.assertEqual((strings.get('FileVersion'), strings.get('ProductVersion')), (version, version))

    def test_installer_may_be_32_bit(self):
        self.check(pe_bytes(machine=0x14C, magic=0x10B), program=False)
        with self.assertRaisesRegex(rc.CheckError, 'console program'):
            self.check(pe_bytes(machine=0x14C, magic=0x10B, subsystem=3), program=False)


class GoTests(unittest.TestCase):
    def check(self, report, *want):
        with tempfile.TemporaryDirectory() as directory:
            go = Path(directory, 'go')
            go.write_text('#!/bin/sh\n[ "$1" != list ] || exec echo example.com/sample/backend\ncat <<"EOF"\n' + report + 'EOF\n')
            go.chmod(0o755)
            path = os.environ['PATH']
            os.environ['PATH'] = f'{directory}{os.pathsep}{path}'
            try:
                rc.check_go('program', *want)
            finally:
                os.environ['PATH'] = path

    REPORT = ('program: go1.27.3\n\tpath\texample.com/sample/backend\n'
              '\tbuild\t-tags=gtk3,production\n\tbuild\t-trimpath=true\n\tbuild\tCGO_ENABLED=1\n'
              '\tbuild\tGOARCH=arm64\n\tbuild\tGOOS=linux\n')

    def test_release_settings(self):
        self.check(self.REPORT, 'linux', 'arm64', 'gtk3,production', '1')
        for report, error in ((self.REPORT.replace('gtk3,production', 'gtk3,devauth'), '-tags'),
                              (self.REPORT.replace('-trimpath=true', '-trimpath=false'), '-trimpath'),
                              (self.REPORT + '\tbuild\tvcs.revision=abc\n', 'vcs.revision'),
                              (self.REPORT.replace('sample/backend', 'other'), 'not example.com/sample/backend')):
            with self.subTest(error=error), self.assertRaisesRegex(rc.CheckError, error):
                self.check(report, 'linux', 'arm64', 'gtk3,production', '1')


class VersionTests(unittest.TestCase):
    def test_prints_the_release_name_without_a_session(self):
        with tempfile.TemporaryDirectory() as directory:
            program = Path(directory, 'program')
            program.write_text('#!/bin/sh\n'
                               '[ -z "$DISPLAY$WAYLAND_DISPLAY$DBUS_SESSION_BUS_ADDRESS" ] || exit 9\n'
                               f'[ "$HOME" != "{Path.home()}" ] || exit 8\n'
                               'echo "sample-app 1.0.0"\n')
            program.chmod(0o755)
            environment = os.environ.copy()
            os.environ.update({'DISPLAY': ':0', 'WAYLAND_DISPLAY': 'wayland-0'})
            try:
                rc.check_version(program, '1.0.0')
                with self.assertRaisesRegex(rc.CheckError, 'want sample-app 1.0.1'):
                    rc.check_version(program, '1.0.1')
            finally:
                os.environ.clear()
                os.environ.update(environment)


class PackageTests(unittest.TestCase):
    PROGRAM = b'\x7fELF program'
    ENTRY = (FILES / 'linux/menu.desktop').read_bytes()
    SYSTEM = './usr/share/applications/sample-app.desktop', './usr/share/icons/hicolor/scalable/apps/sample-app.svg'
    PNGS = [(f'./usr/share/icons/hicolor/{size}x{size}/apps/sample-app.png', b'PNG', 0o644) for size in (256, 48)]
    LICENSES = './usr/share/licenses/sample-app/LICENSE', './usr/share/licenses/sample-app/THIRD_PARTY_NOTICES'
    COPYRIGHT = './usr/share/doc/sample-app/copyright'

    def write(self, directory, name, data):
        path = Path(directory, name)
        path.write_bytes(data)
        return str(path)

    def system(self, program, mode, entry=ENTRY, extra=(), notices=NOTICES):
        files = [('./usr/bin/sample-app', program, mode), (self.SYSTEM[0], entry, 0o644),
                 (self.SYSTEM[1], b'<svg/>', 0o644), (self.LICENSES[0], LICENSE, 0o644),
                 (self.LICENSES[1], notices, 0o644), *self.PNGS, *extra]
        return [file for file in files if file[1] is not None]

    def deb(self, program=PROGRAM, arch='amd64', version='1.0.0-1', mode=0o755, copyright_text=LICENSE, extra=(), **kw):
        control = f'Package: sample-app\nVersion: {version}\nArchitecture: {arch}\n'.encode()
        files = self.system(program, mode, extra=[(self.COPYRIGHT, copyright_text, 0o644), *extra], **kw)
        return ar_bytes([('debian-binary', b'2.0\n'),
                         ('control.tar.gz', tar_bytes([('./control', control, 0o644)], 'gz')),
                         ('data.tar.gz', tar_bytes(files, 'gz'))])

    def pkg(self, program=PROGRAM, arch='x86_64', mode=0o755, **kw):
        info = f'pkgname = sample-app\npkgver = 1.0.0-1\narch = {arch}\n'.encode()
        entries = [(name.removeprefix('./'), data, m) for name, data, m in self.system(program, mode, **kw)]
        return tar_bytes([('.PKGINFO', info, 0o644), ('.MTREE', b'', 0o644), *entries], 'zst')

    def archive(self, program=PROGRAM, recorded=b'1.0.0\n', top='sample-app-1.0.0-linux-amd64', notices=NOTICES):
        files = [('sample-app', program, 0o755), ('install.sh', b'#!/bin/sh\n', 0o755),
                 ('uninstall.sh', b'#!/bin/sh\n', 0o755), ('sample-app.desktop', self.ENTRY, 0o644),
                 ('icons/scalable/apps/sample-app.svg', b'<svg/>', 0o644),
                 *((f'icons/{size}x{size}/apps/sample-app.png', b'PNG', 0o644) for size in (256, 48)),
                 ('VERSION', recorded, 0o644),
                 ('LICENSE', LICENSE, 0o644), ('THIRD_PARTY_NOTICES', notices, 0o644)]
        return tar_bytes([(f'{top}/{name}', data, mode) for name, data, mode in files if data is not None], 'zst')

    def test_the_same_program_in_every_package(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = self.write(directory, 'sample-app', self.PROGRAM)
            files = [self.write(directory, 'a.deb', self.deb()), self.write(directory, 'a.pkg.tar.zst', self.pkg()),
                     self.write(directory, 'a.tar.zst', self.archive())]
            rc.check_same(binary, 'amd64', '1.0.0', files)

    def test_wrong_program_label_mode_contents_or_version_fails(self):
        cases = (('a.deb', self.deb(program=b'other'), 'holds a program'),
                 ('a.deb', self.deb(arch='arm64'), 'labelled arm64, not amd64'),
                 ('a.deb', self.deb(version='0.1.0-1'), 'version 0.1.0-1'),
                 ('a.deb', self.deb(extra=[('./usr/local/bin/sample-app', b'x', 0o755)]), 'usr/local/bin'),
                 ('a.deb', self.deb(entry=b'[Desktop Entry]\nType=Nonsense\n'), 'menu entry is not valid'),
                 ('a.deb', self.deb(copyright_text=None), '; want .*usr/share/doc/sample-app/copyright 644'),
                 ('a.deb', self.deb(copyright_text=NOTICES), "copyright is not the repository's LICENSE"),
                 ('a.deb', self.deb(notices=b'stale'), "THIRD_PARTY_NOTICES is not the repository's THIRD_PARTY_NOTICES"),
                 ('a.pkg.tar.zst', self.pkg(notices=None), '; want .*usr/share/licenses/sample-app/THIRD_PARTY_NOTICES'),
                 ('a.pkg.tar.zst', self.pkg(extra=[(self.COPYRIGHT, LICENSE, 0o644)]), 'holds .*/copyright 644.*; want'),
                 ('a.pkg.tar.zst', self.pkg(arch='aarch64'), 'labelled aarch64'),
                 ('a.pkg.tar.zst', self.pkg(mode=0o644), 'holds usr/bin/sample-app 644,'),
                 ('a.tar.zst', self.archive(program=b'other'), 'holds a program'),
                 ('a.tar.zst', self.archive(recorded=b'0.1.0\n'), "records version '0.1.0'"),
                 ('a.tar.zst', self.archive(top='other'), 'outside sample-app-1.0.0-linux-amd64/'),
                 ('a.tar.zst', self.archive(notices=None), '; want .*THIRD_PARTY_NOTICES 644'),
                 ('a.tar.zst', self.archive(notices=b'stale'), "THIRD_PARTY_NOTICES is not the repository's"),
                 ('a.zip', b'PK', 'not a Linux package'))
        for name, data, error in cases:
            with self.subTest(error=error), tempfile.TemporaryDirectory() as directory:
                binary = self.write(directory, 'sample-app', self.PROGRAM)
                with self.assertRaisesRegex(rc.CheckError, error):
                    rc.check_same(binary, 'amd64', '1.0.0', [self.write(directory, name, data)])


# AppRun as deploy/linux/appimage/bundle.sh leaves Wails' one.
APPRUN = '''#!/bin/sh
APPDIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
usr="$APPDIR/usr"
for hook in "$APPDIR"/apprun-hooks/*.sh; do [ ! -e "$hook" ] || . "$hook"; done
export GIO_MODULE_DIR="$usr/lib/gio/modules"
unset GIO_EXTRA_MODULES
cd "$usr/lib"
exec "$usr/bin/sample-app" "$@"
'''
GIO = {'libdconfsettings.so': ('libgio-2.0.so.0', 'libc.so.6'), 'libgiognutls.so': ('libgnutls.so.30', 'libc.so.6')}


class AppImageTests(unittest.TestCase):
    """A type 2 AppImage: an ELF runtime marked AI 2 at byte 8, then a squashfs image of the AppDir."""

    def setUp(self):
        if not (shutil.which('mksquashfs') and shutil.which('unsquashfs')):
            self.skipTest('no squashfs tools')
        self.directory = tempfile.TemporaryDirectory(prefix='release-appimage-test-')
        self.root = Path(self.directory.name)
        self.binary = self.root / 'sample-app'
        self.binary.write_bytes(elf_bytes())

    def tearDown(self):
        self.directory.cleanup()

    def image(self, program, helpers=('webkit2gtk-4.1',), extra=None, marker=b'AI\x02', notices=NOTICES, apprun=APPRUN,
              modules=GIO):
        appdir = self.root / 'AppDir'
        shutil.rmtree(appdir, ignore_errors=True)
        (appdir / 'usr/bin').mkdir(parents=True)
        (appdir / 'usr/bin/sample-app').write_bytes(program)
        (appdir / 'AppRun').write_text(apprun)
        (appdir / 'usr/lib/gio/modules').mkdir(parents=True)
        for name in ('libgio-2.0.so.0', 'libgnutls.so.30'):
            (appdir / 'usr/lib' / name).write_bytes(b'library')
        for name, needed in modules.items():
            (appdir / 'usr/lib/gio/modules' / name).write_bytes(elf_bytes(needed=needed))
        licenses = appdir / 'usr/share/licenses/sample-app'
        licenses.mkdir(parents=True)
        (licenses / 'LICENSE').write_bytes(LICENSE)
        if notices is not None:
            (licenses / 'THIRD_PARTY_NOTICES').write_bytes(notices)
        for helper in helpers:
            (appdir / 'usr/lib' / helper).mkdir(parents=True)
        if extra:
            shutil.copy(extra, appdir / 'usr/lib' / Path(extra).name)
        squashfs = self.root / 'AppDir.squashfs'
        squashfs.unlink(missing_ok=True)
        subprocess.run(['mksquashfs', str(appdir), str(squashfs), '-quiet', '-noappend', '-all-root'],
                       check=True, capture_output=True)
        runtime = bytearray(Path(shutil.which('true')).resolve().read_bytes())
        runtime[8:11] = marker
        image = self.root / 'x.AppImage'
        image.write_bytes(bytes(runtime[:rc.appimage_offset(runtime)]) + squashfs.read_bytes())
        return image

    def check(self, image):
        target = self.root / 'unpacked'
        shutil.rmtree(target, ignore_errors=True)
        return rc.check_appimage(image, self.binary, target)

    def test_the_build_with_a_runpath_and_its_own_webkit(self):
        self.assertIsNone(self.check(self.image(elf_bytes(runpath='$ORIGIN/../lib'))))
        floor = self.check(self.image(elf_bytes(), extra=shutil.which('true')))
        self.assertGreaterEqual(floor, (2, 2))

    def test_another_build_another_webkit_or_a_new_glibc_fails(self):
        cases = (({'program': elf_bytes(text=b'other')}, 'holds another build: .text differs'),
                 ({'program': elf_bytes(needed=('libc.so.6',))}, "holds another build: it links \\['libc.so.6'\\]"),
                 ({'helpers': ('webkit2gtk-4.1', 'webkitgtk-6.0')}, 'bundles WebKit helpers'),
                 ({'helpers': ()}, 'bundles WebKit helpers'),
                 ({'notices': None}, "does not hold the repository's THIRD_PARTY_NOTICES"),
                 ({'notices': b'stale'}, "does not hold the repository's THIRD_PARTY_NOTICES"),
                 ({'marker': b'\0\0\0'}, 'not a type 2 AppImage'),
                 ({'apprun': APPRUN.replace('export GIO_MODULE_DIR="$usr/lib/gio/modules"\n', '')},
                  "does not run 'export GIO_MODULE_DIR=.*' after its hooks"),
                 ({'apprun': APPRUN.replace('unset GIO_EXTRA_MODULES\n', '')},
                  "does not run 'unset GIO_EXTRA_MODULES' after its hooks"),
                 ({'apprun': APPRUN.replace('cd "$usr/lib"\n', 'cd "$usr/lib"\n' + 'for hook in apprun-hooks/*; do :; done\n')},
                  'GIO_MODULE_DIR.* after its hooks'),
                 ({'modules': {'libgiognutls.so': GIO['libgiognutls.so']}}, 'no dconf GSettings backend'),
                 ({'modules': {**GIO, 'libgiolibproxy.so': ('libproxy.so.1', 'libgio-2.0.so.0', 'libc.so.6')}},
                  'the GIO module libgiolibproxy.so links libproxy.so.1, which it does not hold'))
        for options, error in cases:
            with self.subTest(error=error), self.assertRaisesRegex(rc.CheckError, error):
                self.check(self.image(**({'program': elf_bytes()} | options)))
        original = rc.GLIBC_FLOOR
        try:
            rc.GLIBC_FLOOR = (2, 2)
            with self.assertRaisesRegex(rc.CheckError, r'above the 2\.2 floor'):
                self.check(self.image(elf_bytes(), extra=shutil.which('true')))
        finally:
            rc.GLIBC_FLOOR = original


    def test_bundle_writes_the_lines_the_check_wants(self):
        bundle = (FILES / 'appimage/bundle.sh').read_text()
        for line in rc.GIO_LINES:
            self.assertIn(f"'{line}'", bundle)
        self.assertIn('libdconfsettings.so', re.search(r'(?m)^for module in (.*); do$', bundle)[1].split())


class InstallerTests(unittest.TestCase):
    FILES = {'sample-app.exe': b'program', 'LICENSE.txt': LICENSE, 'THIRD_PARTY_NOTICES.txt': NOTICES}

    def check(self, files):
        with tempfile.TemporaryDirectory(prefix='release-installer-test-') as directory:
            root = Path(directory)
            payload = root / 'payload'
            (payload / '$INSTDIR').mkdir(parents=True)
            for name, data in files.items():
                (payload / '$INSTDIR' / name).write_bytes(data)
            installer = root / 'installer.exe'
            installer.write_bytes(pe_bytes(machine=0x14C, magic=0x10B))
            exe = root / 'sample-app.exe'
            exe.write_bytes(b'program')
            tools = root / 'tools'
            tools.mkdir()
            # 7z x -y -oDIR INSTALLER
            (tools / '7z').write_text(f'#!/bin/sh\nexec cp -R "{payload}" "${{3#-o}}"\n')
            (tools / '7z').chmod(0o755)
            path = os.environ['PATH']
            os.environ['PATH'] = f'{tools}{os.pathsep}{path}'
            try:
                rc.check_installer(installer, exe, '1.0.0', root / 'unpacked')
            finally:
                os.environ['PATH'] = path

    def test_the_program_and_the_license_texts_unchanged_inside(self):
        self.check(self.FILES)
        for files, error in (({**self.FILES, 'sample-app.exe': b'other'}, 'does not hold sample-app.exe'),
                             ({**self.FILES, 'LICENSE.txt': NOTICES}, "repository's LICENSE as LICENSE.txt"),
                             ({name: data for name, data in self.FILES.items() if name != 'THIRD_PARTY_NOTICES.txt'},
                              "repository's THIRD_PARTY_NOTICES as THIRD_PARTY_NOTICES.txt")):
            with self.subTest(error=error), self.assertRaisesRegex(rc.CheckError, error):
                self.check(files)


class CommandTests(unittest.TestCase):
    def test_usage_and_failures_exit_codes(self):
        with contextlib.redirect_stderr(io.StringIO()), contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(rc.main([]), 2)
            self.assertEqual(rc.main(['elf']), 2)
            self.assertEqual(rc.main(['pe', 'x', '1.0.0', '--gui']), 2)
            self.assertEqual(rc.main(['elf', '/nonexistent/program', 'amd64']), 1)
            self.assertEqual(rc.main(['elf', shutil.which('true'), 'amd64']), 0)
        self.assertIn('NEEDED within the allowlist', out.getvalue())


class NotesTests(unittest.TestCase):
    GOOD = ('<!-- lang:en -->\n\n## Sample Desktop 1.2.3\n\nText.\n\n'
            '<!-- lang:pl -->\n\n## Sample Desktop 1.2.3\n\nTekst.\n')

    def check(self, content, version='1.2.3'):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'CHANGELOG.md'
            path.write_text(content, encoding='utf-8')
            rc.check_notes(str(path), version)

    def test_good_file(self):
        self.check(self.GOOD)

    def test_failures(self):
        for content, version, error in (
                (self.GOOD.split('<!-- lang:pl -->')[0], '1.2.3', 'no pl section'),
                (self.GOOD, '1.2.4', "en section starts with"),
                (self.GOOD.replace('## Sample Desktop 1.2.3\n\nTekst.', 'Tekst.\n\n## Sample Desktop 1.2.3'),
                 '1.2.3', "pl section starts with"),
                (self.GOOD.replace('<!-- lang:en -->\n\n## Sample Desktop 1.2.3', '<!-- lang:en -->\n\n## Sample Desktop 1.2.30'),
                 '1.2.3', "en section starts with"),
                (self.GOOD.replace('Text.\n', 'Text.\n\n## Sample Desktop 1.2.2\n\nOlder.\n'),
                 '1.2.3', "en section has 2")):
            with self.subTest(error=error, version=version), self.assertRaisesRegex(rc.CheckError, error):
                self.check(content, version)

    def test_continued_bullet_refused(self):
        content = self.GOOD.replace('Text.\n', '- First line\n  continued here.\n')
        with self.assertRaisesRegex(rc.CheckError, r'line 6.*cannot continue a list item'):
            self.check(content)

    def test_one_line_bullets_and_wrapped_paragraph_accepted(self):
        self.check(self.GOOD.replace('Text.\n', '- One\n- Two\n\nA paragraph\n  wrapped on a second line.\n'))
        self.check(self.GOOD.replace('Text.\n', '- One\n  - Nested bullet\n'))

    def test_command(self):
        with tempfile.TemporaryDirectory() as directory, contextlib.redirect_stderr(io.StringIO()) as err, \
                contextlib.redirect_stdout(io.StringIO()) as out:
            path = Path(directory) / 'CHANGELOG.md'
            path.write_text(self.GOOD, encoding='utf-8')
            self.assertEqual(rc.main(['notes', str(path), '1.2.3']), 0)
            self.assertEqual(rc.main(['notes', str(path), '9.9.9']), 1)
        self.assertIn('OK:', out.getvalue())
        self.assertIn('ERR:', err.getvalue())


if __name__ == '__main__':
    unittest.main()
