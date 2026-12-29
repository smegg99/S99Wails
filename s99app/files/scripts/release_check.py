#!/usr/bin/env python3
# s99app/files/scripts/release_check.py
"""Checks release.sh runs on every program and package it ships; each command exits 1 on a failure.

  go BINARY GOOS GOARCH TAGS CGO      build settings recorded by go build
  elf BINARY GOARCH                   architecture, glibc floor and the NEEDED allowlist
  version BINARY VERSION              BINARY --version prints the release name, with no session around it
  pe EXE VERSION                      x86-64 Windows GUI program whose version resource is VERSION
  same BINARY GOARCH VERSION FILE...  every package holds exactly BINARY, menu entry, icons, license texts, labelled GOARCH and VERSION
  appimage IMAGE BINARY DIR           unpacks IMAGE into DIR: the same build of BINARY, only its WebKit and GIO modules, glibc
                                      floor, license texts
  notes CHANGELOG VERSION             CHANGELOG has a section for each of the app's languages, starting with
                                      "## PRODUCT VERSION"
  installer INSTALLER EXE VERSION DIR the NSIS installer's version resource; EXE and license texts unchanged inside (unpacked to DIR)
"""

from pathlib import Path
import gzip
import hashlib
import io
import lzma
import os
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile

APP = os.environ['APP']
PRODUCT = os.environ['APP_PRODUCT']
ICONS = Path(os.environ['S99APP_DIR'], 'icons')
GLIBC_FLOOR = (2, 35)
# The gtk3 build's libraries; a new one has to be added here on purpose.
NEEDED = frozenset({
    'libwebkit2gtk-4.1.so.0', 'libjavascriptcoregtk-4.1.so.0', 'libsoup-3.0.so.0',
    'libgtk-3.so.0', 'libgdk-3.so.0', 'libatk-1.0.so.0', 'libX11.so.6', 'libXcursor.so.1',
    'libpangocairo-1.0.so.0', 'libpango-1.0.so.0', 'libharfbuzz.so.0', 'libgdk_pixbuf-2.0.so.0',
    'libcairo-gobject.so.2', 'libcairo.so.2', 'libgio-2.0.so.0', 'libgobject-2.0.so.0',
    'libgmodule-2.0.so.0', 'libglib-2.0.so.0', 'libz.so.1', 'libresolv.so.2', 'libm.so.6', 'libc.so.6',
})
MACHINES = {'amd64': 62, 'arm64': 183}
# linuxdeploy gives the AppImage's program a RUNPATH, which rewrites these sections. Every other one stays the build's.
RUNPATH_SECTIONS = frozenset({'.dynamic', '.dynstr', '.dynsym'})
# Directories of WebKit's helper processes, e.g. usr/lib/webkit2gtk-4.1.
WEBKIT_HELPERS = re.compile(r'webkit2?gtk-[\d.]+')
# AppRun lines, after the hooks, that keep the bundled GLib from loading the host's GIO modules.
GIO_LINES = ('export GIO_MODULE_DIR="$usr/lib/gio/modules"', 'unset GIO_EXTRA_MODULES')
GIO_MODULES = 'usr/lib/gio/modules'
# glibc's libraries, which an AppImage takes from the host.
GLIBC = frozenset({'libc.so.6', 'libm.so.6', 'libdl.so.2', 'libpthread.so.0', 'librt.so.1', 'ld-linux-x86-64.so.2'})
ICON_FILES = sorted(path.relative_to(ICONS).as_posix() for path in ICONS.rglob('*') if path.is_file())
# What a system package and the per-user archive hold, with modes; nothing else may appear.
SYSTEM_FILES = {
    f'usr/bin/{APP}': 0o755,
    f'usr/share/applications/{APP}.desktop': 0o644,
    **{f'usr/share/icons/hicolor/{icon}': 0o644 for icon in ICON_FILES},
    f'usr/share/licenses/{APP}/LICENSE': 0o644,
    f'usr/share/licenses/{APP}/THIRD_PARTY_NOTICES': 0o644,
}
# Debian Policy 12.5 wants the license at this path too.
DEB_FILES = {**SYSTEM_FILES, f'usr/share/doc/{APP}/copyright': 0o644}
ARCHIVE_FILES = {APP: 0o755, 'install.sh': 0o755, 'uninstall.sh': 0o755, f'{APP}.desktop': 0o644,
                 **{f'icons/{icon}': 0o644 for icon in ICON_FILES}, 'VERSION': 0o644, 'LICENSE': 0o644,
                 'THIRD_PARTY_NOTICES': 0o644}
# The repository file each shipped text must equal, by its shipped path.
TEXTS = {
    f'usr/share/licenses/{APP}/LICENSE': 'LICENSE',
    f'usr/share/licenses/{APP}/THIRD_PARTY_NOTICES': 'THIRD_PARTY_NOTICES',
    f'usr/share/doc/{APP}/copyright': 'LICENSE',
    'LICENSE': 'LICENSE',
    'THIRD_PARTY_NOTICES': 'THIRD_PARTY_NOTICES',
}
FORMAT_ARCH = {
    'deb': {'amd64': 'amd64', 'arm64': 'arm64'},
    'rpm': {'amd64': 'x86_64', 'arm64': 'aarch64'},
    'pkg': {'amd64': 'x86_64', 'arm64': 'aarch64'},
}


class CheckError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise CheckError(message)


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def text(name):
    return Path(name).read_bytes()


class Elf:
    def __init__(self, data, name='ELF file'):
        require(data[:4] == b'\x7fELF', f'{name} is not an ELF file')
        require(data[4] == 2 and data[5] == 1, f'{name} is not a little-endian 64-bit ELF file')
        self.data = data
        self.machine = struct.unpack_from('<H', data, 0x12)[0]
        shoff = struct.unpack_from('<Q', data, 0x28)[0]
        shentsize, shnum, shstrndx = struct.unpack_from('<HHH', data, 0x3A)
        headers = [struct.unpack_from('<IIQQQQIIQQ', data, shoff + i * shentsize) for i in range(shnum)]
        names = headers[shstrndx] if headers else None
        self.sections = {}
        self.by_index = []
        for header in headers:
            name_offset, kind, _, _, offset, size, link = header[:7]
            label = self._string(names[4], name_offset) if names else ''
            section = {'type': kind, 'offset': offset, 'size': size, 'link': link}
            self.sections[label] = section
            self.by_index.append(section)

    def _string(self, table_offset, offset):
        start = table_offset + offset
        return self.data[start:self.data.index(b'\0', start)].decode()

    def content(self, name):
        section = self.sections.get(name)
        if section is None:
            return None
        if section['type'] == 8:  # SHT_NOBITS
            return b''
        return self.data[section['offset']:section['offset'] + section['size']]

    def _dynstr(self, section):
        return self.by_index[section['link']]['offset']

    def needed(self):
        dynamic = self.sections.get('.dynamic')
        if dynamic is None:
            return []
        strings = self._dynstr(dynamic)
        names = []
        for offset in range(dynamic['offset'], dynamic['offset'] + dynamic['size'], 16):
            tag, value = struct.unpack_from('<qQ', self.data, offset)
            if tag == 0:
                break
            if tag == 1:  # DT_NEEDED
                names.append(self._string(strings, value))
        return names

    def glibc(self):
        """The highest GLIBC_x.y version this file needs, or None."""
        verneed = next((s for s in self.by_index if s['type'] == 0x6ffffffe), None)  # SHT_GNU_verneed
        if verneed is None:
            return None
        strings = self._dynstr(verneed)
        highest = None
        entry = verneed['offset']
        while True:
            _, count, _, aux, following = struct.unpack_from('<HHIII', self.data, entry)
            at = entry + aux
            for _ in range(count):
                _, _, _, name, step = struct.unpack_from('<IHHII', self.data, at)
                match = re.fullmatch(r'GLIBC_(\d+)\.(\d+)(?:\.\d+)?', self._string(strings, name))
                if match:
                    version = (int(match[1]), int(match[2]))
                    highest = max(highest or version, version)
                if step == 0:
                    break
                at += step
            if following == 0:
                return highest
            entry += following


def label(version):
    return f'{version[0]}.{version[1]}'


def check_elf(path, goarch, needed=True):
    elf = Elf(Path(path).read_bytes(), str(path))
    require(elf.machine == MACHINES[goarch], f'{path} is built for ELF machine {elf.machine}, not {goarch}')
    floor = elf.glibc()
    if floor is not None and floor > GLIBC_FLOOR:
        raise CheckError(f'{path} needs GLIBC_{label(floor)}, above the {label(GLIBC_FLOOR)} floor')
    if needed:
        extra = sorted(set(elf.needed()) - NEEDED)
        require(not extra, f'{path} links libraries outside the allowlist: {", ".join(extra)}')
        require(elf.content('.symtab') is None, f'{path} still has a symbol table; build it with -ldflags "-s -w"')
    return floor


def build_settings(binary):
    out = subprocess.run(['go', 'version', '-m', str(binary)], capture_output=True, text=True)
    require(out.returncode == 0, f'go version -m {binary}: {out.stderr.strip()}')
    settings = {}
    path = None
    for line in out.stdout.splitlines():
        fields = line.strip().split('\t')
        if fields[0] == 'path' and len(fields) > 1:
            path = fields[1]
        if fields[0] == 'build' and len(fields) > 1:
            key, _, value = fields[1].partition('=')
            settings[key] = value
    return path, settings


def check_go(binary, goos, goarch, tags, cgo):
    path, settings = build_settings(binary)
    out = subprocess.run(['go', 'list', os.environ['APP_MAIN']], capture_output=True, text=True)
    require(out.returncode == 0, f'go list {os.environ["APP_MAIN"]}: {out.stderr.strip()}')
    require(path == out.stdout.strip(), f'{binary} is {path}, not {out.stdout.strip()}')
    want = {'-tags': tags, 'CGO_ENABLED': cgo, 'GOOS': goos, 'GOARCH': goarch, '-trimpath': 'true'}
    for key, value in want.items():
        require(settings.get(key) == value, f'{binary}: {key} is {settings.get(key)!r}, want {value!r}')
    stamped = sorted(key for key in settings if key.startswith('vcs'))
    require(not stamped, f'{binary} carries {", ".join(stamped)}; build with -buildvcs=false')


def check_version(binary, version):
    binary = Path(binary).resolve()
    with tempfile.TemporaryDirectory(prefix='release-version-') as home:
        runtime = Path(home, 'run')
        runtime.mkdir(mode=0o700)
        # No display, session bus or real home: --version must answer before any of them is needed.
        environment = {'PATH': '/usr/bin:/bin', 'HOME': home, 'LANG': 'C.UTF-8', 'XDG_RUNTIME_DIR': str(runtime),
                       'XDG_CONFIG_HOME': f'{home}/config', 'XDG_DATA_HOME': f'{home}/data',
                       'XDG_CACHE_HOME': f'{home}/cache', 'XDG_STATE_HOME': f'{home}/state', 'GDK_BACKEND': 'x11'}
        out = subprocess.run([str(binary), '--version'], env=environment, cwd=home, capture_output=True,
                             text=True, timeout=30)
    require(out.returncode == 0 and out.stdout == f'{APP} {version}\n',
            f'{binary} --version printed {out.stdout!r} (exit {out.returncode}), want {APP} {version}')


def check_pe(path, version, program=True):
    """The program must be x86-64; an NSIS installer may be x86."""
    data = Path(path).read_bytes()
    require(data[:2] == b'MZ', f'{path} is not a Windows program')
    pe = struct.unpack_from('<I', data, 0x3C)[0]
    require(data[pe:pe + 4] == b'PE\0\0', f'{path} has no PE header')
    machine, count, _, _, _, optional_size, _ = struct.unpack_from('<HHIIIHH', data, pe + 4)
    machines = (0x8664,) if program else (0x8664, 0x14C)
    require(machine in machines, f'{path} is built for machine {machine:#x}')
    optional = pe + 24
    if program:
        require(struct.unpack_from('<H', data, optional)[0] == 0x20B, f'{path} is not a 64-bit program')
    # Subsystem sits at the same offset in PE32 and PE32+ optional headers.
    subsystem = struct.unpack_from('<H', data, optional + 68)[0]
    require(subsystem == 2, f'{path} is a console program (subsystem {subsystem}); link it with -H windowsgui')
    resources = None
    for i in range(count):
        entry = optional + optional_size + i * 40
        if data[entry:entry + 8].rstrip(b'\0') == b'.rsrc':
            size, offset = struct.unpack_from('<II', data, entry + 16)
            resources = data[offset:offset + size]
    require(resources is not None, f'{path} has no resources')
    at = resources.find(struct.pack('<I', 0xFEEF04BD))
    require(at >= 0, f'{path} has no version resource')
    major, minor, patch = (int(part) for part in version.split('.'))
    want = ((major << 16) | minor, patch << 16)
    file_version = struct.unpack_from('<II', resources, at + 8)
    product_version = struct.unpack_from('<II', resources, at + 16)
    require(file_version == want and product_version == want,
            f'{path} carries version {file_version}/{product_version}, want {version}.0')
    # .NET's FileVersionInfo returns every string empty when the string table has no FileVersion.
    strings = version_strings(resources)
    for name in ('FileVersion', 'ProductVersion'):
        require(strings.get(name) == version,
                f'{path}: version string {name} is {strings.get(name)!r}, want {version!r}')


def align(offset):
    return (offset + 3) & ~3


def version_nodes(data, start, end):
    """VS_VERSIONINFO nodes as (key, value length, value offset, end)."""
    while start + 6 <= end:
        length, value_length, _ = struct.unpack_from('<HHH', data, start)
        require(length >= 6 and start + length <= end, 'the version resource is damaged')
        key_end = start + 6
        while key_end + 2 <= start + length and data[key_end:key_end + 2] != b'\0\0':
            key_end += 2
        yield data[start + 6:key_end].decode('utf-16-le'), value_length, align(key_end + 2), start + length
        start = align(start + length)


def version_strings(resources):
    at = resources.find('VS_VERSION_INFO'.encode('utf-16-le'))
    require(at >= 6, 'no version resource')
    _, fixed_length, fixed, end = next(version_nodes(resources, at - 6, len(resources)))
    strings = {}
    for key, _, start, stop in version_nodes(resources, align(fixed + fixed_length), end):
        if key == 'StringFileInfo':
            for _, _, table, table_end in version_nodes(resources, start, stop):
                for name, _, value, value_end in version_nodes(resources, table, table_end):
                    strings[name] = resources[value:value_end].decode('utf-16-le').split('\0')[0]
    return strings


def ar_members(data, name):
    require(data[:8] == b'!<arch>\n', f'{name} is not an ar archive')
    members = {}
    at = 8
    while at + 60 <= len(data):
        header = data[at:at + 60]
        member = header[:16].decode().strip().rstrip('/')
        size = int(header[48:58].decode().strip())
        members[member] = data[at + 60:at + 60 + size]
        at += 60 + size + (size % 2)
    return members


def untar(data, name):
    if name.endswith('.gz'):
        data = gzip.decompress(data)
    elif name.endswith('.xz'):
        data = lzma.decompress(data)
    elif name.endswith('.zst'):
        data = subprocess.run(['zstd', '-dcq'], input=data, capture_output=True, check=True).stdout
    return tarfile.open(fileobj=io.BytesIO(data), mode='r:')


def payload(archive, hidden=True):
    """Mode and bytes of every regular file, by path without './'."""
    files = {}
    for member in archive.getmembers():
        path = member.name.removeprefix('./')
        if member.isfile() and (hidden or not path.startswith('.')):
            files[path] = (member.mode & 0o7777, archive.extractfile(member).read())
    return files


def deb_package(data, name):
    members = ar_members(data, name)
    control = next(key for key in members if key.startswith('control.tar'))
    files = next(key for key in members if key.startswith('data.tar'))
    fields = dict(re.findall(r'(?m)^([A-Za-z-]+): (.*)$', payload(untar(members[control], control))['control'][1].decode()))
    return payload(untar(members[files], files)), fields['Architecture'], fields['Version']


def rpm_header(data, at):
    require(data[at:at + 3] == b'\x8e\xad\xe8', 'rpm header is damaged')
    count, size = struct.unpack_from('>II', data, at + 8)
    index = at + 16
    store = index + count * 16
    tags = {}
    for i in range(count):
        tag, kind, offset, _ = struct.unpack_from('>IIII', data, index + i * 16)
        if kind == 6:  # STRING
            tags[tag] = data[store + offset:data.index(b'\0', store + offset)].decode()
    return tags, store + size


def rpm_package(data, name):
    require(data[:4] == b'\xed\xab\xee\xdb', f'{name} is not an rpm package')
    _, end = rpm_header(data, 96)
    tags, _ = rpm_header(data, end + (-end % 8))
    out = subprocess.run(['bsdtar', '-cf', '-', '--format', 'pax', f'@{name}'], capture_output=True)
    require(out.returncode == 0, f'bsdtar cannot read {name}: {out.stderr.decode().strip()}')
    files = payload(tarfile.open(fileobj=io.BytesIO(out.stdout), mode='r:'))
    return files, tags[1022], f'{tags[1001]}-{tags[1002]}'


def pkg_package(data, name):
    archive = untar(data, name)
    fields = dict(re.findall(r'(?m)^(\w+) = (.*)$', payload(archive)['.PKGINFO'][1].decode()))
    return payload(archive, hidden=False), fields['arch'], fields['pkgver']


def archive_package(data, name, goarch, version):
    top = f'{APP}-{version}-linux-{goarch}/'
    files = payload(untar(data, name))
    outside = sorted(path for path in files if not path.startswith(top))
    require(not outside, f'{name} has files outside {top}: {", ".join(outside)}')
    files = {path.removeprefix(top): entry for path, entry in files.items()}
    recorded = files.get('VERSION', (0, b''))[1].decode()
    require(recorded == f'{version}\n', f'{name} records version {recorded.strip()!r}, not {version}')
    return files


def check_entry(name, entry):
    with tempfile.TemporaryDirectory(prefix='release-entry-') as directory:
        path = Path(directory, f'{APP}.desktop')
        path.write_bytes(entry)
        try:
            out = subprocess.run(['desktop-file-validate', str(path)], capture_output=True, text=True)
        except FileNotFoundError:
            raise CheckError('missing command: desktop-file-validate') from None
    require(out.returncode == 0 and not out.stdout.strip(), f'{name}: menu entry is not valid: {out.stdout.strip()}')


def check_same(binary, goarch, version, names):
    want = Path(binary).read_bytes()
    for name in names:
        data = Path(name).read_bytes()
        layout, program, entry, kind = SYSTEM_FILES, f'usr/bin/{APP}', f'usr/share/applications/{APP}.desktop', None
        if name.endswith('.deb'):
            files, arch, package_version = deb_package(data, name)
            layout, kind = DEB_FILES, 'deb'
        elif name.endswith('.rpm'):
            files, arch, package_version = rpm_package(data, name)
            kind = 'rpm'
        elif name.endswith('.pkg.tar.zst'):
            files, arch, package_version = pkg_package(data, name)
            kind = 'pkg'
        elif name.endswith('.tar.zst'):
            files = archive_package(data, name, goarch, version)
            layout, program, entry = ARCHIVE_FILES, APP, f'{APP}.desktop'
        else:
            raise CheckError(f'{name} is not a Linux package this check knows')
        modes = {path: mode for path, (mode, _) in files.items()}
        require(modes == layout, f'{name} holds {listing(modes)}; want {listing(layout)}')
        got = files[program][1]
        require(got == want, f'{name} holds a program {sha256(got)[:16]}, not {Path(binary).name} {sha256(want)[:16]}')
        for path in sorted(layout.keys() & TEXTS.keys()):
            require(files[path][1] == text(TEXTS[path]), f"{name}: {path} is not the repository's {TEXTS[path]}")
        check_entry(name, files[entry][1])
        if kind:
            require(arch == FORMAT_ARCH[kind][goarch], f'{name} is labelled {arch}, not {FORMAT_ARCH[kind][goarch]}')
            require(package_version == f'{version}-1', f'{name} is version {package_version}, not {version}-1')


def listing(modes):
    return ', '.join(f'{path} {mode:o}' for path, mode in sorted(modes.items()))


def appimage_offset(data):
    """The squashfs image starts after the ELF runtime's section headers."""
    shoff = struct.unpack_from('<Q', data, 0x28)[0]
    shentsize, shnum = struct.unpack_from('<HH', data, 0x3A)
    return shoff + shentsize * shnum


def check_appimage(image, binary, directory):
    data = Path(image).read_bytes()
    require(data[:4] == b'\x7fELF' and data[8:11] == b'AI\x02', f'{image} is not a type 2 AppImage')
    target = Path(directory)
    require(not target.exists(), f'{target} already exists')
    out = subprocess.run(['unsquashfs', '-q', '-n', '-o', str(appimage_offset(data)), '-d', str(target), str(image)],
                         capture_output=True, text=True)
    require(out.returncode == 0, f'unsquashfs {image}: {out.stderr.strip()}')
    packed = Elf((target / 'usr/bin' / APP).read_bytes(), f'{image}:usr/bin/{APP}')
    staged = Elf(Path(binary).read_bytes(), str(binary))
    require(packed.sections.keys() == staged.sections.keys(), f'{image} holds another build: its sections differ')
    require(packed.needed() == staged.needed(), f'{image} holds another build: it links {packed.needed()}')
    for name in staged.sections.keys() - RUNPATH_SECTIONS:
        require(packed.content(name) == staged.content(name), f'{image} holds another build: {name} differs')
    # Wails copies the helpers of every WebKit on the build machine; only those of the linked one belong here.
    linked = {re.sub(r'^lib|\.so.*$', '', name) for name in staged.needed()}
    helpers = {path.name for path in target.rglob('*') if path.is_dir() and WEBKIT_HELPERS.fullmatch(path.name)}
    require(helpers and helpers <= linked, f'{image} bundles WebKit helpers {sorted(helpers)}, the program links '
            f'{sorted(name for name in linked if WEBKIT_HELPERS.fullmatch(name))}')
    for path in (f'usr/share/licenses/{APP}/LICENSE', f'usr/share/licenses/{APP}/THIRD_PARTY_NOTICES'):
        shipped = target / path
        require(shipped.is_file() and shipped.read_bytes() == text(TEXTS[path]),
                f"{image} does not hold the repository's {TEXTS[path]} as {path}")
    check_gio(image, target)
    floors = [check_elf(path, 'amd64', needed=False) for path in elf_files(target)]
    return max((floor for floor in floors if floor), default=None)


def check_gio(image, target):
    """GLib may load GIO modules only from the AppImage, and they may link only what it holds."""
    lines = [line.strip() for line in (target / 'AppRun').read_text().splitlines()]
    hooks = max((at for at, line in enumerate(lines) if 'apprun-hooks' in line), default=-1)
    start = next((at for at, line in enumerate(lines) if line.startswith('exec ')), len(lines))
    for line in GIO_LINES:
        require(line in lines[hooks + 1:start],
                f"{image}: AppRun does not run {line!r} after its hooks, so GLib may load the host's GIO modules")
    modules = sorted((target / GIO_MODULES).glob('*.so'))
    require('libdconfsettings.so' in {module.name for module in modules},
            f'{image} has no dconf GSettings backend in {GIO_MODULES}; GTK would not keep its settings')
    bundled = {path.name for path in (target / 'usr/lib').iterdir()}
    for module in modules:
        missing = sorted(set(Elf(module.read_bytes(), str(module)).needed()) - bundled - GLIBC)
        require(not missing, f'{image}: the GIO module {module.name} links {", ".join(missing)}, which it does not hold')


def elf_files(directory):
    for path in sorted(Path(directory).rglob('*')):
        if path.is_file() and not path.is_symlink():
            with path.open('rb') as file:
                if file.read(4) == b'\x7fELF':
                    yield path


def check_installer(installer, exe, version, directory):
    check_pe(installer, version, program=False)
    target = Path(directory)
    require(not target.exists(), f'{target} already exists')
    out = subprocess.run(['7z', 'x', '-y', f'-o{target}', str(installer)], capture_output=True, text=True)
    require(out.returncode == 0, f'7z cannot unpack {installer}: {out.stdout.strip()[-400:]}')
    want = Path(exe).read_bytes()
    found = [path for path in target.rglob(f'{APP}.exe') if path.read_bytes() == want]
    require(found, f'{installer} does not hold {Path(exe).name}')
    # The installer names them .txt, so Windows opens them in a text editor.
    for name in ('LICENSE', 'THIRD_PARTY_NOTICES'):
        want = text(name)
        require(any(path.read_bytes() == want for path in target.rglob(f'{name}.txt')),
                f"{installer} does not hold the repository's {name} as {name}.txt")


# S99Base's mdlocale splits the release notes at this marker.
LANG_MARKER = re.compile(r'(?im)^[ \t]*<!--[ \t]*lang:[ \t]*([A-Za-z0-9_-]+)[ \t]*-->[ \t\r]*$')


# The app's notes dialog ends a list at any line that is not a bullet, so a wrapped bullet would show cut in two.
NOTES_BULLET = re.compile(r'^\s*(?:[-*+]|\d+[.)])\s+')


def check_notes_bullets(changelog, content):
    lines = content.splitlines()
    for number, (above, line) in enumerate(zip(lines, lines[1:]), start=2):
        require(not (NOTES_BULLET.match(above) and line.strip() and line[0].isspace() and not NOTES_BULLET.match(line)),
                f'{changelog}: line {number} continues the bullet above it; the app\'s notes cannot continue a '
                f'list item, so put the whole bullet on one line')


def check_notes(changelog, version):
    content = Path(changelog).read_text(encoding='utf-8')
    check_notes_bullets(changelog, content)
    marks = list(LANG_MARKER.finditer(content))
    sections = {}
    for index, mark in enumerate(marks):
        end = marks[index + 1].start() if index + 1 < len(marks) else len(content)
        sections.setdefault(mark.group(1).lower(), content[mark.end():end])
    heading = f'## {PRODUCT} {version}'
    for language in os.environ['APP_LANGUAGES'].split():
        require(language in sections, f'{changelog} has no {language} section')
        lines = [line.strip() for line in sections[language].splitlines() if line.strip()]
        require(lines and lines[0] == heading,
                f'{changelog}: the {language} section starts with {lines[0] if lines else "nothing"!r}, not {heading!r}')
        headings = sum(line.startswith(f'## {PRODUCT} ') for line in lines)
        require(headings == 1, f'{changelog}: the {language} section has {headings} "## {PRODUCT} " lines, not 1')


def main(argv):
    if not argv:
        print(__doc__, file=sys.stderr)
        return 2
    command, args = argv[0], argv[1:]
    try:
        if command == 'go' and len(args) == 5:
            check_go(*args)
            print(f'OK: {args[0]}: -tags={args[3]} CGO_ENABLED={args[4]} {args[1]}/{args[2]} -trimpath, no VCS stamp')
        elif command == 'elf' and len(args) == 2:
            floor = check_elf(args[0], args[1])
            print(f'OK: {args[0]}: {args[1]}, glibc floor {label(floor) if floor else "none"}, NEEDED within the allowlist')
        elif command == 'version' and len(args) == 2:
            check_version(*args)
            print(f'OK: {args[0]} --version prints {APP} {args[1]}')
        elif command == 'pe' and len(args) == 2:
            check_pe(*args)
            print(f'OK: {args[0]}: x86-64 GUI program, version resource {args[1]}.0')
        elif command == 'same' and len(args) >= 4:
            check_same(args[0], args[1], args[2], args[3:])
            print(f'OK: {", ".join(Path(name).name for name in args[3:])} hold the same {APP} ({args[1]}, {args[2]})')
        elif command == 'appimage' and len(args) == 3:
            floor = check_appimage(*args)
            print(f'OK: {args[0]}: same build as {args[1]}, only its WebKit and GIO modules, '
                  f'highest glibc need {label(floor) if floor else "none"}')
        elif command == 'notes' and len(args) == 2:
            check_notes(*args)
            print(f'OK: {args[0]}: the notes in every language start with "## {PRODUCT} {args[1]}"')
        elif command == 'installer' and len(args) == 4:
            check_installer(*args)
            print(f'OK: {args[0]}: GUI installer, version resource {args[2]}.0, installs {Path(args[1]).name} unchanged')
        else:
            print(__doc__, file=sys.stderr)
            return 2
    except CheckError as error:
        print(f'ERR: {error}', file=sys.stderr)
        return 1
    except (OSError, ValueError, KeyError, StopIteration, struct.error, tarfile.TarError,
            subprocess.SubprocessError) as error:
        print(f'ERR: {command} {" ".join(args)}: {error!r}', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
