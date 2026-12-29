#!/usr/bin/env python3
# s99app/files/install/run.py
"""Install the release files in clean distribution containers, start the window there, and uninstall them again.

Only the image build reaches a network. A container that runs the program gets nothing of the host's session.
"""

from __future__ import annotations

import argparse
import datetime
import hashlib
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = Path.cwd()
APP = os.environ["APP"]
IMAGE = f"{APP}-install"
LABEL = f"{APP}.install"
ROOT = "/opt/s99app-test"
CAPTURES = f"{ROOT}/tests/data"
TESTER_HOME = "/home/tester"
# The removal phase runs as root, so it copies the test user's home from this read-only mount; root never writes to a
# host directory.
HOME_BEFORE = f"{ROOT}/home-before"
# Mount targets, and whether each must be read-only.
MOUNTS = {CAPTURES: False, TESTER_HOME: False, HOME_BEFORE: True}
BUILD_TIMEOUT = 3600
RUN_TIMEOUT = 900


@dataclass(frozen=True)
class Target:
    base: str
    family: str
    format: str


# Move a digest only together with a passing run; distro.sh names packages of these images.
TARGETS = {
    "debian12": Target("debian:12@sha256:d74df7598108a173a621eda4d58a2adbf850b2d9a9d81bc2cca1a6c21174a880", "apt", "deb"),
    "debian13": Target("debian:13@sha256:fac46bff2e02f51425b6e33b0e1169f55dfb053d83511ca28aa50c09fd5ed7a4", "apt", "deb"),
    "ubuntu2204": Target("ubuntu:22.04@sha256:0e0a0fc6d18feda9db1590da249ac93e8d5abfea8f4c3c0c849ce512b5ef8982", "apt", "deb"),
    "ubuntu2404": Target("ubuntu:24.04@sha256:4fbb8e6a8395de5a7550b33509421a2bafbc0aab6c06ba2cef9ebffbc7092d90", "apt", "deb"),
    "fedora45": Target("fedora:45@sha256:a7d72ba2745b100a3351087472e5ee7b2450af7cf331e7673007e3817612839c", "dnf", "rpm"),
    "tumbleweed": Target(
        "opensuse/tumbleweed@sha256:1f6d27e99973633290264cc85b0b6b9f61cf352d236b3ac10a55f037e38ce5ab", "zypper", "rpm"),
    "arch": Target("archlinux@sha256:ece6c971fec3c532fd508bce299a446deaf469feecbfe7c353e995bc1a5e7bba", "pacman", "pkg"),
}

FLOWS = ("package", "archive")
SUFFIXES = {"deb": ".deb", "rpm": ".rpm", "pkg": ".pkg.tar.zst", "archive": ".tar.zst"}
BUILD_ARGS = {"BASE", "FAMILY", "TESTER_UID", "ARTIFACT"}
# The values inside.sh and distro.sh read. app.cue allows no character that needs escaping in them.
APP_VALUES = ("APP", "APP_TITLE", "APP_STUB_REQUEST", "APP_WRITES")


class UsageError(Exception):
    """A run that cannot start: unknown target, missing or unverified artifact, missing tool."""


class Isolation(Exception):
    """A docker command line that would let the host reach into a test container."""


def artifact_name(version: str, fmt: str) -> str:
    return f"{APP}-{version}-linux-amd64{SUFFIXES[fmt]}"


def image_tag(target: str, flow: str, version: str) -> str:
    return f"{IMAGE}/{target}:{flow}-{version}"


def container_name(run_id: str, target: str, phase: str) -> str:
    return f"{IMAGE}-{run_id}-{target}-{phase}"


def read_sums(text: str) -> dict[str, str]:
    sums = {}
    for line in text.splitlines():
        match = re.fullmatch(r"([0-9a-f]{64}) [ *](.+)", line.strip())
        if match:
            sums[Path(match.group(2)).name] = match.group(1)
    return sums


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as file:
        for block in iter(lambda: file.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def verified(path: Path, sums: dict[str, str], listing: Path) -> Path:
    if path.name not in sums:
        raise UsageError(f"{listing} does not list {path.name}")
    if sha256(path) != sums[path.name]:
        raise UsageError(f"{path} does not match its checksum in {listing}")
    return path


def release_artifacts(version: str, release_dir: Path, formats: set[str]) -> dict[str, Path]:
    listing = release_dir / "SHA256SUMS"
    if not listing.is_file():
        raise UsageError(f"{release_dir} has no SHA256SUMS; build the release first")
    sums = read_sums(listing.read_text(encoding="utf-8"))
    found = {}
    for fmt in sorted(formats):
        path = release_dir / artifact_name(version, fmt)
        if not path.is_file():
            raise UsageError(f"{release_dir} has no {path.name}")
        found[fmt] = verified(path, sums, listing)
    return found


def archive_artifact(archive: Path) -> dict[str, Path]:
    """An archive outside a release, such as `s99app package` writes, with its .sha256 beside it."""
    if not archive.is_file():
        raise UsageError(f"no archive at {archive}")
    listing = archive.with_name(archive.name + ".sha256")
    if not listing.is_file():
        raise UsageError(f"{archive} has no {listing.name} beside it")
    return {"archive": verified(archive, read_sums(listing.read_text(encoding="utf-8")), listing)}


@dataclass(frozen=True)
class Case:
    target: str
    flow: str
    artifact: Path


def wanted_formats(targets: list[str], flows: tuple[str, ...]) -> set[str]:
    formats = {TARGETS[name].format for name in targets} if "package" in flows else set()
    return formats | ({"archive"} if "archive" in flows else set())


def plan(targets: list[str], flows: tuple[str, ...], found: dict[str, Path]) -> list[Case]:
    """A flow whose artifact is missing stops the run instead of being skipped."""
    cases = []
    for name in targets:
        for flow in flows:
            fmt = TARGETS[name].format if flow == "package" else "archive"
            if fmt not in found:
                raise UsageError(f"{name} needs the {fmt} artifact for its {flow} test, and there is none")
            cases.append(Case(name, flow, found[fmt]))
    return cases


def build_argv(case: Case, version: str, uid: int, context: Path) -> list[str]:
    target = TARGETS[case.target]
    return [
        "docker", "build", "--progress", "plain", "--file", str(HERE / "Containerfile"), "--target", case.flow,
        "--build-arg", f"BASE={target.base}", "--build-arg", f"FAMILY={target.family}",
        "--build-arg", f"TESTER_UID={uid}", "--build-arg", f"ARTIFACT={case.artifact.name}",
        "--tag", image_tag(case.target, case.flow, version), str(context),
    ]


def run_argv(name: str, image: str, run_id: str, user: str, mounts: list[tuple[Path, str]], command: list[str]) -> list[str]:
    argv = [
        "docker", "run", "--rm", "--init", "--name", name, "--label", f"{LABEL}={run_id}", "--network", "none",
        "--security-opt", "no-new-privileges", "--shm-size", "512m", "--user", user,
    ]
    if not user.startswith("0:"):
        argv += ["--cap-drop", "ALL"]
    for source, target in mounts:
        argv += ["--mount", f"type=bind,source={source},target={target}" + (",readonly" if MOUNTS[target] else "")]
    return argv + [image, f"{ROOT}/inside.sh", *command]


def check_build(argv: list[str]) -> None:
    """Allows only the options this runner writes, so a build never gets the host network, secrets or ssh."""
    if argv[:2] != ["docker", "build"]:
        raise Isolation(f"not a docker build: {argv[:2]}")
    rest = argv[2:]
    index = 0
    while index < len(rest) - 1:
        option, value = rest[index], rest[index + 1]
        if option == "--progress" and value == "plain":
            pass
        elif option == "--file" and Path(value) == HERE / "Containerfile":
            pass
        elif option == "--target" and value in FLOWS:
            pass
        elif option == "--build-arg" and "=" in value and value.split("=", 1)[0] in BUILD_ARGS:
            pass
        elif option == "--tag" and value.startswith(IMAGE + "/"):
            pass
        else:
            raise Isolation(f"docker build option not allowed: {option} {value}")
        index += 2
    if index != len(rest) - 1:
        raise Isolation("docker build must end with its context directory")


def check_run(argv: list[str], case_dir: Path) -> None:
    """Allows only the options this runner writes: no network, devices, host namespaces or host environment."""
    if argv[:2] != ["docker", "run"]:
        raise Isolation(f"not a docker run: {argv[:2]}")
    rest = argv[2:]
    flags = {"--rm", "--init"}
    seen: set[str] = set()
    mounts: list[dict[str, str]] = []
    index = 0
    while index < len(rest) and rest[index].startswith("-"):
        option = rest[index]
        if option in flags:
            seen.add(option)
            index += 1
            continue
        if index + 1 >= len(rest):
            raise Isolation(f"docker run option without a value: {option}")
        value = rest[index + 1]
        if option == "--name" and value.startswith(IMAGE + "-"):
            pass
        elif option == "--label" and value.startswith(LABEL + "="):
            pass
        elif option == "--network" and value == "none":
            pass
        elif option == "--security-opt" and value == "no-new-privileges":
            pass
        elif option == "--shm-size" and re.fullmatch(r"[0-9]+[kmg]", value):
            pass
        elif option == "--user" and re.fullmatch(r"[0-9]+:[0-9]+", value):
            pass
        elif option == "--cap-drop" and value == "ALL":
            pass
        elif option == "--mount":
            mounts.append(check_mount(value, case_dir))
        else:
            raise Isolation(f"docker run option not allowed: {option} {value}")
        seen.add(option)
        index += 2
    for required in ("--rm", "--name", "--label", "--network", "--security-opt", "--user"):
        if required not in seen:
            raise Isolation(f"docker run without {required}")
    user = argv[argv.index("--user") + 1]
    if user.startswith("0:"):
        if any("readonly" not in mount for mount in mounts):
            raise Isolation("a root container gets read-only mounts only")
    elif "--cap-drop" not in seen:
        raise Isolation("the test user's container must drop every capability")
    if index >= len(rest) or not rest[index].startswith(IMAGE + "/"):
        raise Isolation("docker run must start an image this runner built")


def check_mount(value: str, case_dir: Path) -> dict[str, str]:
    fields = dict(field.split("=", 1) if "=" in field else (field, "") for field in value.split(","))
    if set(fields) - {"type", "source", "target", "readonly"} or fields.get("type") != "bind":
        raise Isolation(f"mount not allowed: {value}")
    source = Path(fields.get("source", ""))
    if not source.is_absolute() or ".." in source.parts or not source.is_relative_to(case_dir):
        raise Isolation(f"mount source outside this case's directory: {source}")
    target = fields.get("target", "")
    if target not in MOUNTS:
        raise Isolation(f"mount target not allowed: {target}")
    if MOUNTS[target] and "readonly" not in fields:
        raise Isolation(f"{target} must be mounted read-only")
    return fields


def phases(case: Case, version: str, run_id: str, uid: int, case_dir: Path) -> list[tuple[str, list[str]]]:
    image = image_tag(case.target, case.flow, version)
    home = case_dir / "home"
    tester = [(case_dir / "data", CAPTURES), (home, TESTER_HOME)]
    user = f"{uid}:{uid}"
    if case.flow == "archive":
        return [("archive", run_argv(container_name(run_id, case.target, "archive"), image, run_id, user, tester,
                                     ["archive", version, case.artifact.name]))]
    family = TARGETS[case.target].family
    return [
        ("package", run_argv(container_name(run_id, case.target, "package"), image, run_id, user, tester,
                             ["package", version, family])),
        ("removed", run_argv(container_name(run_id, case.target, "removed"), image, run_id, "0:0",
                             [(home, HOME_BEFORE)], ["removed", family])),
    ]


def prepare_context(context: Path, case: Case, stub: Path) -> None:
    shutil.copy2(HERE / "distro.sh", context / "distro.sh")
    (context / "app.env").write_text("".join(f"{name}='{os.environ[name]}'\n" for name in APP_VALUES), encoding="utf-8")
    (context / "artifact").mkdir()
    shutil.copy2(case.artifact, context / "artifact" / case.artifact.name)
    harness = context / "harness"
    (harness / "tests" / "data").mkdir(parents=True)
    shutil.copy2(HERE / "inside.sh", harness / "inside.sh")
    shutil.copytree(HERE.parent / "ui", harness / "ui")
    shutil.copy2(stub, harness / "stubserver")


def build_stub(directory: Path) -> Path:
    """Static, so it runs in every distribution."""
    out = directory / "stubserver"
    subprocess.run(["go", "build", "-trimpath", "-o", str(out), os.environ["APP_STUB"]], cwd=REPO,
                   env={**os.environ, "CGO_ENABLED": "0"}, check=True)
    return out


def execute(argv: list[str], log: Path, timeout: int, name: str | None = None) -> tuple[bool, str]:
    """On a timeout only the named container of this run is removed."""
    with log.open("w", encoding="utf-8") as out:
        out.write("$ " + shlex.join(argv) + "\n")
        out.flush()
        try:
            result = subprocess.run(argv, stdout=out, stderr=subprocess.STDOUT, timeout=timeout)
        except subprocess.TimeoutExpired:
            if name:
                subprocess.run(["docker", "rm", "--force", name], capture_output=True)
            return False, f"timed out after {timeout} s"
    return result.returncode == 0, "" if result.returncode == 0 else f"exit {result.returncode}"


def run_case(case: Case, version: str, run_id: str, uid: int, out: Path, stub: Path, dry_run: bool) -> tuple[bool, str]:
    case_dir = out / f"{case.target}-{case.flow}"
    steps = phases(case, version, run_id, uid, case_dir)
    with tempfile.TemporaryDirectory(prefix="s99app-install-") as scratch:
        context = Path(scratch)
        build = build_argv(case, version, uid, context)
        check_build(build)
        for _, argv in steps:
            check_run(argv, case_dir)
        if dry_run:
            for argv in [build] + [argv for _, argv in steps]:
                print(shlex.join(argv))
            return True, "dry run"
        (case_dir / "data").mkdir(parents=True, exist_ok=True)
        (case_dir / "home").mkdir(mode=0o700, exist_ok=True)
        prepare_context(context, case, stub)
        ok, why = execute(build, case_dir / "build.log", BUILD_TIMEOUT)
        if not ok:
            return False, f"image build failed ({why}); see {case_dir / 'build.log'}"
    # Every phase runs, so a failed window check still shows what removing the package does.
    failed = []
    for log_name, argv in steps:
        name = argv[argv.index("--name") + 1]
        ok, why = execute(argv, case_dir / f"{log_name}.log", RUN_TIMEOUT, name)
        if not ok:
            failed.append(f"{log_name} ({why})")
    if failed:
        return False, f"{', '.join(failed)} failed; see the logs in {case_dir}"
    return True, f"logs and captures in {case_dir}"


def clean() -> int:
    """Removes the images this runner tagged, and nothing else."""
    listed = subprocess.run(["docker", "image", "ls", "--format", "{{.Repository}}:{{.Tag}}",
                             "--filter", f"reference={IMAGE}/*"], capture_output=True, text=True, check=True)
    tags = sorted(set(line for line in listed.stdout.splitlines() if line.startswith(IMAGE + "/")))
    for tag in tags:
        subprocess.run(["docker", "image", "rm", tag], check=True, stdout=subprocess.DEVNULL)
        print(f"OK: removed {tag}")
    if not tags:
        print("OK: no images to remove")
    return 0


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(
        prog="s99app install-test",
        description="Install the release artifacts in clean distribution containers and start the window there.")
    parser.add_argument("targets", nargs="*", metavar="TARGET", help=f"default: all ({', '.join(TARGETS)})")
    parser.add_argument("--version", help="release version (default: VERSION)")
    source = parser.add_mutually_exclusive_group()
    source.add_argument("--release-dir", type=Path, help="artifacts and SHA256SUMS (default: dist/release/VERSION)")
    source.add_argument("--archive", type=Path,
                        help="test only this per-user archive, with its .sha256 beside it, such as s99app package writes")
    parser.add_argument("--only", choices=FLOWS, help="test only the system packages or only the per-user archive")
    parser.add_argument("--out", type=Path, default=REPO / "tests" / "data" / "install",
                        help="where each run's logs, captures and test homes go (default: tests/data/install)")
    parser.add_argument("--dry-run", action="store_true", help="print the docker commands instead of running them")
    parser.add_argument("--clean", action="store_true", help=f"remove the {IMAGE}/* images and exit")
    args = parser.parse_args(argv)
    if "APP_STUB" not in os.environ:
        parser.error("app.cue has no windowTest")

    if args.clean:
        return clean()
    try:
        unknown = [name for name in args.targets if name not in TARGETS]
        if unknown:
            raise UsageError(f"unknown target {', '.join(unknown)}; targets: {', '.join(TARGETS)}")
        uid = os.getuid()
        if uid == 0:
            raise UsageError("run this as an ordinary user: the test user inside takes your uid")
        version = args.version or (REPO / "VERSION").read_text(encoding="utf-8").strip()
        targets = args.targets or list(TARGETS)
        if args.archive:
            if args.only == "package":
                raise UsageError("--archive tests the per-user archive only; leave out --only package")
            flows: tuple[str, ...] = ("archive",)
            found = archive_artifact(args.archive.resolve())
        else:
            flows = (args.only,) if args.only else FLOWS
            release_dir = args.release_dir or REPO / "dist" / "release" / version
            found = release_artifacts(version, release_dir, wanted_formats(targets, flows))
        cases = plan(targets, flows, found)
        if not args.dry_run:
            for tool in ("docker", "go"):
                if shutil.which(tool) is None:
                    raise UsageError(f"missing command: {tool}")
    except UsageError as error:
        print(f"ERR: {error}", file=sys.stderr)
        return 2

    run_id = datetime.datetime.now().strftime("%Y%m%d-%H%M%S")
    out = args.out.resolve() / run_id
    results = []
    with tempfile.TemporaryDirectory(prefix="s99app-install-stub-") as scratch:
        stub = Path(scratch) / "stubserver" if args.dry_run else build_stub(Path(scratch))
        for case in cases:
            print(f"== {case.target} {case.flow}: {case.artifact.name}", flush=True)
            ok, detail = run_case(case, version, run_id, uid, out, stub, args.dry_run)
            print(f"{'OK' if ok else 'FAIL'}: {case.target} {case.flow}: {detail}", flush=True)
            results.append((case, ok, detail))
    if args.dry_run:
        return 0
    lines = [f"{'PASS' if ok else 'FAIL'} {case.target} {case.flow} {case.artifact.name} {TARGETS[case.target].base}"
             for case, ok, _ in results]
    out.mkdir(parents=True, exist_ok=True)
    (out / "summary.txt").write_text("\n".join(lines) + "\n", encoding="utf-8")
    print("\n".join(lines))
    return 0 if all(ok for _, ok, _ in results) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
