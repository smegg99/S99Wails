#!/usr/bin/env python3
# s99app/files/scripts/notices.py
"""Write THIRD_PARTY_NOTICES: the licenses of every Go module, npm package and font the releases ship."""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import tempfile
import textwrap
from dataclasses import dataclass, field
from pathlib import Path

REPO = Path.cwd()
FRONTEND = REPO / os.environ["APP_FRONTEND"]
PRODUCT = os.environ["APP_PRODUCT"]
OUTPUT = REPO / "THIRD_PARTY_NOTICES"

BUILDS = (
    ("Linux", {"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "1"}, "gtk3,production"),
    ("Windows", {"GOOS": "windows", "GOARCH": "amd64", "CGO_ENABLED": "0"}, "production"),
)

GO_LIST = (
    "{{if .Standard}}std{{else}}{{with .Module}}{{if not .Main}}"
    "{{.Path}}\t{{.Version}}\t{{if .Replace}}{{.Replace.Dir}}\t{{.Replace.Path}}{{else}}{{.Dir}}\t{{end}}"
    "{{end}}{{end}}{{end}}"
)

LICENSE_FILE = re.compile(
    r"^(licen[cs]e|copying|copyright|notice|patents|unlicense|ofl)"
    r"(\.(txt|md|markdown|rst|docs|lesser|mit|apache)|-[a-z0-9.-]+)?$",
    re.IGNORECASE,
)
FONT_SUFFIXES = (".woff2", ".woff", ".ttf", ".otf", ".eot")
SPDX_LINE = re.compile(r"^[ \t]*SPDX-License-Identifier:[ \t]*(\S.*?)[ \t]*$", re.MULTILINE | re.IGNORECASE)

# Modules by this program's author without a license file of their own.
OWN_MODULES = frozenset(os.environ["APP_OWN_MODULES"].split())

# Packages published without a license file, and the component whose license file covers them.
LICENSE_FROM = {
    # Published from the repository of the v3 module.
    ("npm", "@wailsio/runtime"): ("go", "github.com/wailsapp/wails/v3"),
}

# The full terms of these licenses must ship; a file that only names the license gets a pointer to them.
FULL_TERMS = {"Apache-2.0": "TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION"}

# Where Go distributions keep the toolchain's license when GOROOT has none (Arch Linux).
GO_LICENSE_ELSEWHERE = (Path("/usr/share/licenses/go/LICENSE"),)


class Failure(Exception):
    """A notice that cannot be written truthfully."""


@dataclass
class Component:
    kind: str
    name: str
    version: str
    license: str
    where: str = ""
    files: list[tuple[str, str]] = field(default_factory=list)
    note: str = ""


def normalize(text: str) -> str:
    lines = [line.rstrip() for line in text.replace("\r\n", "\n").replace("\r", "\n").split("\n")]
    while lines and not lines[0]:
        lines.pop(0)
    while lines and not lines[-1]:
        lines.pop()
    return "\n".join(lines)


def read_text(path: Path) -> str:
    data = path.read_bytes()
    try:
        return normalize(data.decode("utf-8"))
    except UnicodeDecodeError:
        return normalize(data.decode("latin-1"))


def license_rank(name: str) -> tuple[int, str]:
    lower = name.lower()
    order = ("licen", "copying", "unlicense", "ofl", "copyright", "notice", "patents")
    rank = next(index for index, prefix in enumerate(order) if lower.startswith(prefix))
    return rank, lower


def license_files(directory: Path) -> list[tuple[str, str]]:
    """The license itself comes first, because classify_files reads only the first text."""
    names = [entry.name for entry in directory.iterdir() if entry.is_file() and LICENSE_FILE.match(entry.name)]
    return [(name, read_text(directory / name)) for name in sorted(names, key=license_rank)]


def classify(text: str) -> str:
    """The SPDX expression a text declares, else the common licenses it holds, else "see text"."""
    declared = list(dict.fromkeys(SPDX_LINE.findall(text)))
    if declared:
        # Brackets keep a choice such as "Unlicense OR MIT" one choice beside another expression.
        return " AND ".join(f"({item})" if len(declared) > 1 and " OR " in item.upper() else item for item in declared)
    lower = " ".join(text.split()).lower()
    names = []
    # The OFL also grants permission "free of charge", but to a copy of the Font Software.
    if "permission is hereby granted, free of charge, to any person obtaining a copy of this software" in lower:
        names.append("MIT")
    if "redistribution and use in source and binary forms" in lower:
        names.append("BSD-3-Clause" if "neither the name" in lower or "names of its contributors" in lower else "BSD-2-Clause")
    if "permission to use, copy, modify, and/or distribute this software for any purpose" in lower or (
        "permission to use, copy, modify, and distribute this software for any purpose" in lower
    ):
        names.append("ISC")
    if "apache license" in lower and "version 2.0" in lower:
        names.append("Apache-2.0")
    if "mozilla public license" in lower and ("version 2.0" in lower or "v. 2.0" in lower):
        names.append("MPL-2.0")
    if "sil open font license" in lower and "version 1.1" in lower:
        names.append("OFL-1.1")
    if "this is free and unencumbered software released into the public domain" in lower:
        names.append("Unlicense")
    return " AND ".join(names) or "see text"


def license_names(expression: str) -> list[str]:
    return [name for name in re.split(r"\s+(?:AND|OR)\s+", expression.replace("(", " ").replace(")", " ").strip()) if name]


def classify_files(files: list[tuple[str, str]]) -> str:
    return classify(files[0][1]) if files else "see text"


def parse_go_list(text: str) -> tuple[bool, dict[str, dict[str, str]]]:
    uses_std = False
    modules: dict[str, dict[str, str]] = {}
    for line in text.splitlines():
        if not line:
            continue
        if line == "std":
            uses_std = True
            continue
        path, version, directory, replace = (line.split("\t") + ["", "", ""])[:4]
        modules[path] = {"version": version, "dir": directory, "replace": replace}
    return uses_std, modules


def go_env(name: str) -> str:
    return subprocess.run(["go", "env", name], cwd=REPO, capture_output=True, text=True, check=True).stdout.strip()


def go_license() -> list[tuple[str, str]]:
    goroot = Path(go_env("GOROOT"))
    found = license_files(goroot) if goroot.is_dir() else []
    if found:
        return found
    for path in GO_LICENSE_ELSEWHERE:
        if path.is_file():
            return [(path.name, read_text(path))]
    raise Failure(f"no license file for the Go toolchain in {goroot} or {', '.join(map(str, GO_LICENSE_ELSEWHERE))}")


def go_components() -> tuple[list[Component], list[Component]]:
    """The shipped Go components, and the same-author modules without a license file."""
    builds: dict[str, list[str]] = {}
    modules: dict[str, dict[str, str]] = {}
    std_builds: list[str] = []
    for build, env, tags in BUILDS:
        result = subprocess.run(
            ["go", "list", "-deps", "-tags", tags, "-f", GO_LIST, os.environ["APP_MAIN"]],
            cwd=REPO, env={**os.environ, **env}, capture_output=True, text=True,
        )
        if result.returncode != 0:
            raise Failure(f"go list for the {build} build failed:\n{result.stderr.strip()}")
        uses_std, found = parse_go_list(result.stdout)
        if uses_std:
            std_builds.append(build)
        for path, module in found.items():
            modules.setdefault(path, module)
            builds.setdefault(path, []).append(build)

    shipped = [Component("go", "Go standard library and runtime", go_env("GOVERSION"), "", where_of(std_builds), go_license())]
    shipped[0].license = classify_files(shipped[0].files)
    unlicensed = []
    for path in sorted(modules):
        module = modules[path]
        where = where_of(builds[path])
        files = license_files(Path(module["dir"])) if module["dir"] else []
        if not files and path in OWN_MODULES:
            unlicensed.append(Component("go", path, module["replace"] or module["version"], "", where))
            continue
        if not files:
            raise Failure(f"Go module {path} {module['version']} has no license file in {module['dir'] or 'the module cache'}")
        shipped.append(Component("go", path, module["version"] or module["replace"], classify_files(files), where, files))
    return shipped, unlicensed


def where_of(builds: list[str]) -> str:
    return " and ".join(builds)


def bundle_sources(frontend: Path) -> dict:
    if not (frontend / "node_modules").is_dir():
        raise Failure(f"{frontend}/node_modules is missing; install the frontend packages first")
    with tempfile.TemporaryDirectory(prefix="s99app-notices-") as scratch:
        out = Path(scratch) / "bundle.json"
        result = subprocess.run(
            [os.environ["S99APP"], "node", "node", str(Path(__file__).with_name("notices-bundle.mjs")), str(frontend), str(out)],
            cwd=REPO, capture_output=True, text=True,
        )
        if result.returncode != 0 or not out.is_file():
            log = (result.stdout + result.stderr).strip().splitlines()
            raise Failure("the window build for the notices failed:\n" + "\n".join(log[-30:]))
        return json.loads(out.read_text(encoding="utf-8"))


def package_root(path: Path) -> Path:
    parts = path.parts
    if "node_modules" in parts:
        at = len(parts) - 1 - parts[::-1].index("node_modules")
        width = 2 if at + 1 < len(parts) and parts[at + 1].startswith("@") else 1
        return Path(*parts[: at + 1 + width])
    for parent in path.parents:
        manifest = parent / "package.json"
        if manifest.is_file() and json.loads(manifest.read_text(encoding="utf-8")).get("name"):
            return parent
    raise Failure(f"{path} belongs to no package")


def first_party(path: Path, repo: Path) -> bool:
    return path.is_relative_to(repo) and "node_modules" not in path.relative_to(repo).parts


def source_path(source: str, virtual: dict[str, str]) -> Path:
    """The file a bundle module id names; a helper the bundler writes stands for its package's manifest."""
    source = source.split("?", 1)[0]
    for prefix, directory in virtual.items():
        if source.startswith(prefix):
            return Path(directory) / "package.json"
    if source.startswith("\0") or not os.path.isabs(source):
        raise Failure(f"the bundle holds {source!r}, which names no file; add its package to notices-bundle.mjs in s99app")
    return Path(source)


@dataclass
class FontSet:
    root: Path
    directory: str
    names: list[str] = field(default_factory=list)


def bundle_packages(sources: dict, repo: Path) -> tuple[list[Path], list[FontSet]]:
    virtual = sources["virtual"]
    roots: set[Path] = set()
    for module in sources["modules"]:
        path = source_path(module, virtual)
        if not first_party(path, repo):
            roots.add(package_root(path))
    fonts: dict[tuple[Path, str], FontSet] = {}
    for asset in sources["assets"]:
        path = Path(asset)
        if first_party(path, repo):
            continue
        root = package_root(path)
        roots.add(root)
        if path.suffix.lower() in FONT_SUFFIXES:
            directory = path.parent.relative_to(root).as_posix()
            fonts.setdefault((root, directory), FontSet(root, directory)).names.append(path.name)
    for font in fonts.values():
        font.names.sort()
    return sorted(roots, key=lambda root: package_name(root)), sorted(fonts.values(), key=lambda f: (package_name(f.root), f.directory))


def manifest_of(root: Path) -> dict:
    return json.loads((root / "package.json").read_text(encoding="utf-8"))


def package_name(root: Path) -> str:
    return manifest_of(root)["name"]


def license_field(manifest: dict) -> str:
    value = manifest.get("license")
    if isinstance(value, dict):
        value = value.get("type")
    if isinstance(value, list):
        value = " OR ".join(item.get("type", "") if isinstance(item, dict) else str(item) for item in value)
    return value or ""


def npm_components(roots: list[Path], fonts: list[FontSet], go: list[Component]) -> tuple[list[Component], list[Component]]:
    by_kind_name = {("go", component.name): component for component in go}
    packages = []
    for root in roots:
        manifest = manifest_of(root)
        name = manifest["name"]
        files = license_files(root)
        note = ""
        if not files and ("npm", name) in LICENSE_FROM:
            kind, source = LICENSE_FROM[("npm", name)]
            covering = by_kind_name.get((kind, source))
            if covering is None:
                raise Failure(f"{name} takes its license from {source}, which is not in the build")
            files = covering.files
            note = f"license file from {source} {covering.version}, the repository it is published from"
        if not files:
            raise Failure(f"npm package {name} {manifest.get('version', '')} has no license file in {root}")
        packages.append(Component("npm", name, manifest.get("version", ""), license_field(manifest) or classify_files(files), "", files, note))
    font_components = []
    for font in fonts:
        manifest = manifest_of(font.root)
        directory = font.root / font.directory
        files = license_files(directory) or license_files(font.root)
        if not files:
            raise Failure(f"no license file for the fonts in {directory}")
        own = classify_files(files)
        license = own if own != "see text" else license_field(manifest) or own
        label = f"{manifest['name']} {manifest.get('version', '')}, {font.directory}: {', '.join(font.names)}"
        font_components.append(Component("font", label, "", license, "", files))
    return packages, font_components


def render(go: list[Component], npm: list[Component], fonts: list[Component], unlicensed: list[Component]) -> str:
    """Identical texts are printed once and numbered in order of first use."""
    ids: dict[str, int] = {}
    texts: list[tuple[int, list[str], str, str]] = []

    def text_ids(component: Component) -> list[int]:
        numbers = []
        for name, text in component.files:
            if text not in ids:
                ids[text] = len(ids) + 1
                texts.append((ids[text], [], name, text))
            numbers.append(ids[text])
            users = texts[ids[text] - 1][1]
            label = f"{component.name} {component.version}".strip()
            if label not in users:
                users.append(label)
        return numbers

    numbered = [(component, text_ids(component)) for component in go + npm + fonts]
    full_terms = {}
    for license, marker in FULL_TERMS.items():
        for number, _, _, text in texts:
            if marker in text and license in license_names(classify(text)):
                full_terms[license] = number
                break

    def line(component: Component, numbers: list[int]) -> str:
        label = f"{component.name} {component.version}".strip()
        parts = [component.license]
        if component.where:
            parts.append(component.where)
        parts.append("text " + ", ".join(f"T{number}" for number in numbers))
        out = f"- {label}: {'; '.join(parts)}"
        for license in license_names(component.license):
            marker = FULL_TERMS.get(license)
            if not marker or any(marker in text for _, text in component.files):
                continue
            if license not in full_terms:
                raise Failure(f"{label} is under {license}, whose full text no listed component carries")
            out += f" (the full {license} terms it names are T{full_terms[license]})"
        if component.note:
            out += f" ({component.note})"
        return out

    sections = [
        ("Go modules linked into the program", [c for c in numbered if c[0].kind == "go"]),
        ("JavaScript packages in the window, on every platform", [c for c in numbered if c[0].kind == "npm"]),
        ("Fonts in the window, on every platform", [c for c in numbered if c[0].kind == "font"]),
    ]
    out = [
        f"Third-party software in {PRODUCT}",
        "",
        textwrap.fill(f"{PRODUCT} is under the {os.environ['APP_LICENSE']} license in LICENSE. It also contains the software "
                      "listed below, each under its own license. The license texts follow the lists; each entry names its "
                      "texts by number.", width=77),
    ]
    for title, entries in sections:
        out += ["", title, "-" * len(title), ""]
        out += [line(component, numbers) for component, numbers in entries]
    if unlicensed:
        title = "By the same author, with no license file of their own"
        out += ["", title, "-" * len(title), ""]
        out += [f"- {component.name} ({component.version}): {component.where}" for component in unlicensed]
    out += ["", "License texts", "-------------"]
    for number, users, name, text in texts:
        out += ["", "=" * 78, f"T{number}: {name} of {', '.join(users)}", "=" * 78, "", text]
    return "\n".join(out) + "\n"


def generate() -> str:
    go, unlicensed = go_components()
    roots, font_sets = bundle_packages(bundle_sources(FRONTEND), REPO)
    npm, fonts = npm_components(roots, font_sets, go)
    return render(go, npm, fonts, unlicensed)


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Write THIRD_PARTY_NOTICES from the Go build and the window bundle.")
    parser.add_argument("--check", action="store_true", help="fail when the file differs from a fresh run")
    parser.add_argument("--output", type=Path, default=OUTPUT, help="file to write or check (default: THIRD_PARTY_NOTICES)")
    args = parser.parse_args(argv)
    try:
        notices = generate()
    except (Failure, subprocess.CalledProcessError) as error:
        print(f"ERR: {error}", file=sys.stderr)
        return 1
    if args.check:
        current = args.output.read_text(encoding="utf-8") if args.output.is_file() else ""
        if current != notices:
            print(f"ERR: {args.output} is out of date; run s99app notices", file=sys.stderr)
            return 1
        print(f"OK: {args.output} is current")
        return 0
    staged = args.output.with_name(args.output.name + ".part")
    staged.write_text(notices, encoding="utf-8")
    staged.replace(args.output)
    print(f"OK: wrote {args.output}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
