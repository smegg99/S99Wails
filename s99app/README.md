# s99app

[USAGE.md](../USAGE.md#building-and-releasing-an-app) lists the commands and what they need. This page describes the
three that test and build a release.

    schema.cue   the fields of app.cue
    files/app/   templates of the files an app ships: installer, menu entry, package and version descriptions
    files/       scripts and container recipes, which take the app's values from their environment
    tests/       Python tests of those scripts, run by `go test`

`go tool s99app files --out DIR` writes what an app gets.

## ui-check

`ui-check` starts `bin/<name>` on its own Xvfb display, with temporary HOME and XDG directories and a separate D-Bus
session. `--help` lists its steps and options. It needs Xvfb, xdotool, ImageMagick (`import`, `identify`), util-linux
(`setsid`), D-Bus (`dbus-run-session`) and procps (`pgrep`, `ps`). `--stub` also needs Go, nested XWayland needs KWin
and Xwayland, and more than one monitor needs xrandr.

Give it only home, config, data and session directories made for tests. To keep a sign-in made in a test, pass
`--keep-session` with a new directory, then `--session-dir` with that directory in a later run. When that run also
needs other remembered settings, pass the test's config with `--config-dir`. The script never takes over your desktop
session.

Captures and the logs of the app and the stub go to `tests/data/NAME*`, where `NAME` is `--name`. Do not save the
output of the command itself as `tests/data/NAME.log`: the app log overwrites it. At the end, the script stops only
the processes it started and removes its temporary files.

## install-test

`install-test` installs the release files in clean containers of Debian 12 and 13, Ubuntu 22.04 and 24.04, Fedora 45,
openSUSE Tumbleweed and Arch Linux, with each distribution's own package manager. In each it tests two things.

The system package (`.deb`, `.rpm` or `.pkg.tar.zst`):

- It installs with its dependencies, and the package manager lists the release version.
- Every library resolves, and `<name> --version` prints the release version.
- The menu entry passes `desktop-file-validate`, and its icon is installed.
- The window starts as the test user on an Xvfb inside the container, connects to the stub server and asks it for
  `windowTest.request`. The first start writes the files in `windowTest.writes`.
- A second container removes the package as root. The package's files must be gone, and every file of the test user's
  settings and data must still be there.

The per-user archive: the same checks after `tar -xf` and `install.sh`. Then `uninstall.sh`, and the same check of
what is gone and what is kept.

```sh
go tool s99app install-test                     # every distribution, from dist/release/VERSION
go tool s99app install-test debian13 arch       # some of them
go tool s99app install-test --only archive      # only the per-user archive
go tool s99app install-test --release-dir dist/rehearsal/1.0.0
go tool s99app install-test --archive dist/example-app-1.0.0-linux-amd64.tar.zst debian13
go tool s99app install-test --dry-run           # print the docker commands and run nothing
```

The files are checked against `SHA256SUMS`, or an archive given with `--archive` against the `.sha256` beside it. A
missing file stops the run.

It needs Docker, Go (it builds the stub server) and a network for the image builds. The first build downloads a few
hundred MB of packages for each distribution. The images are tagged `<name>-install/TARGET:FLOW-VERSION`, take 1 to
2 GB each with shared layers, and stay as a cache; `--clean` removes only these tags. The base images are pinned by
digest in [`run.py`](files/install/run.py). The names of the test tool packages are in
[`distro.sh`](files/install/distro.sh).

Each run writes `tests/data/install/RUN/`: `summary.txt`, and for each distribution and flow the image build log, a
log per container, the window capture (`data/window.png`), the app and stub logs, and the test user's home as the
program left it.

The containers are cut off from the host:

- Only the image build has a network. A container that runs the program gets `--network none`,
  `--security-opt no-new-privileges`, no devices, no host environment, and bind mounts only from its own run directory.
- The test user's containers drop every capability. The removal container runs as root and gets a read-only copy of
  the test user's home from before the removal.
- Nothing of the host's display, Wayland or X11 sockets, D-Bus session, runtime directory, GPU or home reaches a
  container. `inside.sh` stops when it finds any of them.
- `run.py` checks every docker command line against these rules before it runs it.

## release

`release` stops unless each language of `CHANGELOG.md` starts with this version's heading, `## <product> <version>`.
It then runs the app's `build` once, and stops when `THIRD_PARTY_NOTICES` no longer matches the Go modules and the
window bundle. The files go to `dist/release/VERSION`:

- deb, rpm, Arch package and per-user archive for linux/amd64 and linux/arm64
- an AppImage for amd64
- the windows/amd64 program and its installer
- `PROVENANCE.txt` and `SHA256SUMS`

Each package is built twice, and the two must be the same byte for byte. Each must hold the same program, `LICENSE`
and `THIRD_PARTY_NOTICES`. The portable Windows program does not contain the two texts.

It refuses uncommitted changes in the app's repository, in the local replacements of `go.mod` and in linked frontend
packages. When the app uses [S99AB](https://github.com/smegg99/S99AB), the frontend's release must be the one `go.mod`
requires. `--rehearsal` builds anyway, into `dist/rehearsal/VERSION`.

It needs:

- Docker. The arm64, AppImage and NSIS builds run in containers pinned by digest, with packages from a dated Debian or
  Ubuntu snapshot. Once their images exist, they use no network.
- bsdtar, 7z, unsquashfs, zstd, cmp and desktop-file-validate.
- curl, which downloads the AppImage tools once into `~/.cache/s99app`. They are checked by SHA-256.

`THIRD_PARTY_NOTICES` names the Go toolchain, so its check passes only with the toolchain that wrote it.
