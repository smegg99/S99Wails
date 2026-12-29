#!/usr/bin/env bash
# s99app/files/scripts/release.sh
#
# Builds and checks the artifacts of each TARGET in dist/release/VERSION, with PROVENANCE.txt and SHA256SUMS.
# A dirty tree is refused; --rehearsal builds it anyway into dist/rehearsal/VERSION.
# Nothing is tagged, pushed or uploaded.
set -euo pipefail
umask 022

app=$APP
version=$APP_VERSION
check=(python3 -B "$S99APP_DIR/scripts/release_check.py")
node=("$S99APP" node)

rehearsal=0
if [ "${1:-}" = --rehearsal ]; then
    rehearsal=1
    shift
fi
targets=()
for target in "$@"; do
    case "$target" in
    linux/amd64 | linux/arm64 | windows/amd64) ;;
    *)
        echo "ERR: no release path for $target" >&2; exit 2
        ;;
    esac
    [[ " ${targets[*]} " == *" $target "* ]] || targets+=("$target")
done
for command_name in 7z bsdtar cmp curl desktop-file-validate docker git go python3 sha256sum unsquashfs zstd; do
    command -v "$command_name" >/dev/null 2>&1 || {
        echo "ERR: missing command: $command_name" >&2; exit 127
    }
done
"${check[@]}" notes CHANGELOG.md "$version"
export GOFLAGS=-mod=readonly

state() {
    local commit changes
    commit=$(git -C "$1" rev-parse HEAD)
    changes=$(git -C "$1" --no-optional-locks status --porcelain --untracked-files=all -- .)
    if [ -z "$changes" ]; then echo "$commit clean"; else echo "$commit dirty"; fi
}

# Hashes, not names, so a build that rewrites a source is caught even in a tree that was already dirty.
changes() {
    {
        git --no-optional-locks diff HEAD --name-only --no-renames -z
        git ls-files --others --exclude-standard -z
    } |
        sort -zu | while IFS= read -r -d '' file; do
            if [ -e "$file" ]; then sha256sum -- "$file"; else echo "deleted  $file"; fi
        done
}

tree_before=$(changes)
provenance=("$app $version" "kind: $([ "$rehearsal" = 1 ] && echo 'rehearsal (dirty trees allowed)' || echo release)"
    "targets: ${targets[*]}")
provenance+=("repository: $(state .)")
replacements=$(go mod edit -json | python3 -c 'import json, sys
for r in json.load(sys.stdin).get("Replace") or []:
    if not r["New"].get("Version"):
        print(r["Old"]["Path"], r["New"]["Path"])')
while read -r module path; do
    [ -n "$module" ] || continue
    provenance+=("replace $module => $path: $(state "$path")")
done <<<"$replacements"
# Packages linked from a checkout count too, and the S99AB layer has to be the release its Go module is.
packages=$(python3 -c 'import json, sys
for name, spec in sorted(json.load(open(sys.argv[1])).get("dependencies", {}).items()):
    if name == "@smegg99/s99ab" or spec.startswith("link:"):
        print(name, spec)' "$APP_FRONTEND/package.json")
while read -r package spec; do
    [ -n "$package" ] || continue
    line="$package => $spec" got=${spec##*#}
    if [[ "$spec" == link:* ]]; then
        line+=": $(state "$APP_FRONTEND/${spec#link:}")"
        got=$(git -C "$APP_FRONTEND/${spec#link:}" describe --tags --exact-match 2>/dev/null || echo untagged)
    fi
    if [ "$package" = @smegg99/s99ab ]; then
        want=$(go list -m -f '{{.Version}}' github.com/smegg99/s99ab/v2)
        [ "$got" = "$want" ] || line+=" dirty: it is $got, go.mod requires s99ab $want"
    fi
    provenance+=("$line")
done <<<"$packages"
dirty=$(printf '%s\n' "${provenance[@]}" | grep ' dirty' || true)
if [ -n "$dirty" ]; then
    if [ "$rehearsal" = 1 ]; then
        echo "REHEARSAL: building from trees that are not clean, committed releases:"
        printf '  %s\n' "$dirty"
    else
        echo "ERR: a release builds only from clean, committed trees; these are not:" >&2
        printf '  %s\n' "$dirty" >&2
        echo "ERR: commit them, or rehearse with --rehearsal" >&2
        exit 1
    fi
fi

export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}
[[ "$SOURCE_DATE_EPOCH" =~ ^[0-9]+$ ]] || {
    echo "ERR: SOURCE_DATE_EPOCH is not whole seconds" >&2; exit 1
}
provenance+=("source_date_epoch: $SOURCE_DATE_EPOCH ($(date -u -d "@$SOURCE_DATE_EPOCH" +%Y-%m-%dT%H:%M:%SZ))")
provenance+=("go: $(go version)" "cc: $($(go env CC) --version | head -n 1)")
provenance+=("node: $("${node[@]}" node --version 2>/dev/null)" "pnpm: $("${node[@]}" pnpm --version 2>/dev/null)")
provenance+=("gtk: $(pkg-config --modversion gtk+-3.0 2>/dev/null || echo unknown), webkit2gtk: $(pkg-config --modversion webkit2gtk-4.1 2>/dev/null || echo unknown)")

if [ "$rehearsal" = 1 ]; then out=dist/rehearsal/$version; else out=dist/release/$version; fi
mkdir -p -- "$out"
# Earlier artifacts go. Any other file stops the run, because SHA256SUMS would cover it.
rm -f -- "$out/$app-$version"-* "$out/SHA256SUMS" "$out/SHA256SUMS.part" "$out/PROVENANCE.txt"
shopt -s nullglob dotglob
leftovers=("$out"/*)
shopt -u nullglob dotglob
[ ${#leftovers[@]} -eq 0 ] || {
    echo "ERR: $out holds files this script did not write: ${leftovers[*]}" >&2; exit 1
}
printf '%s\n' "${provenance[@]}" >"$out/PROVENANCE.txt"
# The container builds add the toolchains and libraries they used.
export RELEASE_PROVENANCE=$PWD/$out/PROVENANCE.txt

stage=$(mktemp -d "$PWD/dist/.release.XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
host=$(go env GOHOSTARCH)
built=()
failed=()

require() {
    [[ -s "$1" ]] || {
        echo "ERR: missing or empty release artifact: $1" >&2; exit 1
    }
}

same() {
    cmp -s -- "$1" "$2" || {
        echo "ERR: two builds of $(basename -- "$1") differ" >&2; exit 1
    }
    echo "OK: $(basename -- "$1") is the same when built twice"
}

linux() {
    local arch=$1 name="$app-$version-linux-$1" dir="$stage/linux-$1" copy format ext
    local binary="$dir/$app"
    mkdir -p -- "$dir/first" "$dir/second"
    if [ "$arch" = "$host" ]; then
        cp -- "bin/$app" "$binary"
    else
        bash "$S99APP_DIR/scripts/linux-cross.sh" "$arch" "$binary"
    fi
    require "$binary"
    "${check[@]}" go "$binary" linux "$arch" gtk3,production 1
    "${check[@]}" elf "$binary" "$arch"
    if [ "$arch" = "$host" ]; then
        "${check[@]}" version "$binary" "$version"
    else
        echo "NOTE: linux/$arch does not run on this $host host; its --version is not checked"
    fi
    # Each package is built twice, a second apart, so a time stamp that leaks into one shows.
    for copy in first second; do
        [ "$copy" = first ] || sleep 1
        for format in deb rpm archlinux; do
            BINARY=$binary PACKAGE_ARCH=$arch go tool wails3 tool package -name "$app" -format "$format" \
                -config "$S99APP_DIR/linux/nfpm.yaml" -out "$dir/$copy"
        done
        bash "$S99APP_DIR/scripts/package.sh" "$binary" "$dir/$copy" "$arch" >/dev/null
    done
    for ext in deb rpm pkg.tar.zst; do
        require "$dir/first/$app.$ext"
        same "$dir/first/$app.$ext" "$dir/second/$app.$ext"
        mv -f -- "$dir/first/$app.$ext" "$out/$name.$ext"
    done
    require "$dir/first/$name.tar.zst"
    same "$dir/first/$name.tar.zst" "$dir/second/$name.tar.zst"
    mv -f -- "$dir/first/$name.tar.zst" "$out/$name.tar.zst"
    "${check[@]}" same "$binary" "$arch" "$version" "$out/$name.deb" "$out/$name.rpm" "$out/$name.pkg.tar.zst" \
        "$out/$name.tar.zst"
    if [ "$arch" = "$host" ] && [ "$arch" = amd64 ]; then
        bash "$S99APP_DIR/scripts/appimage.sh" "$binary" "$dir/$name.AppImage"
        require "$dir/$name.AppImage"
        "${check[@]}" appimage "$dir/$name.AppImage" "$binary" "$dir/appimage"
        mv -f -- "$dir/$name.AppImage" "$out/$name.AppImage"
    fi
}

windows() {
    local arch=$1 name="$app-$version-windows-$1" dir="$stage/windows-$1" file
    bash "$S99APP_DIR/scripts/windows.sh" "$dir/first"
    sleep 1
    RELEASE_PROVENANCE='' bash "$S99APP_DIR/scripts/windows.sh" "$dir/second"
    for file in "$app.exe" "$app-installer.exe"; do
        require "$dir/first/$file"
        same "$dir/first/$file" "$dir/second/$file"
    done
    "${check[@]}" go "$dir/first/$app.exe" windows "$arch" production 0
    "${check[@]}" pe "$dir/first/$app.exe" "$version"
    "${check[@]}" installer "$dir/first/$app-installer.exe" "$dir/first/$app.exe" "$version" "$dir/unpacked"
    mv -f -- "$dir/first/$app.exe" "$out/$name.exe"
    mv -f -- "$dir/first/$app-installer.exe" "$out/$name-installer.exe"
}

# Every target embeds this one frontend build; the host's Linux program comes with it.
# shellcheck disable=SC2086 # the app's build command and its arguments
$APP_BUILD
"$S99APP" notices --check
for target in "${targets[@]}"; do
    os=${target%%/*}
    arch=${target##*/}
    echo "==> $app $version :: $target"
    # A subshell outside any condition, so set -e still stops the target at its first failure.
    set +e
    (
        set -e
        "$os" "$arch"
    )
    status=$?
    set -e
    if [ "$status" -eq 0 ]; then built+=("$target"); else failed+=("$target"); fi
done

tree_after=$(changes)
if [ "$tree_after" != "$tree_before" ]; then
    echo "ERR: the build changed the working tree:" >&2
    diff <(echo "$tree_before") <(echo "$tree_after") >&2 || true
    failed+=("working-tree")
fi

echo
if [ ${#failed[@]} -eq 0 ]; then
    files=()
    for f in "$out"/*; do files+=("$(basename -- "$f")"); done
    (cd -- "$out" && sha256sum -- "${files[@]}" >SHA256SUMS.part && mv -f -- SHA256SUMS.part SHA256SUMS)
    (cd -- "$out" && sha256sum --check --quiet SHA256SUMS)
    echo "OK: SHA256SUMS covers ${#files[@]} files and checks"
    echo "tag: v$version (the GitHub release must carry this tag; the app offers only tags of that form)"
else
    echo "NOTE: no SHA256SUMS, because a target failed"
fi
echo "release $version -> $out"
(cd -- "$out" && for f in *; do printf '%12s  %s  %s\n' "$(stat -c %s -- "$f")" "$(sha256sum <"$f" | cut -c1-64)" "$f"; done)
[ ${#built[@]} -eq 0 ] || echo "built:  ${built[*]}"
[ ${#failed[@]} -eq 0 ] || echo "failed: ${failed[*]}" >&2
[[ ${#built[@]} -gt 0 && ${#failed[@]} -eq 0 ]]
