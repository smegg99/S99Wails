#!/usr/bin/env bash
# s99app/files/scripts/appimage.sh
#
# Builds OUTPUT, an x86_64 AppImage of BINARY, in an Ubuntu 22.04 container (appimage/bundle.sh), so every
# bundled library needs glibc 2.35 at most.
# With RELEASE_PROVENANCE set, appends the bundled GTK, WebKitGTK and glibc versions to that file.
set -euo pipefail

linuxdeploy_url=https://github.com/linuxdeploy/linuxdeploy/releases/download/1-alpha-20251107-1/linuxdeploy-x86_64.AppImage
linuxdeploy_sha256=c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d
runtime_url=https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-x86_64
runtime_sha256=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d

[ "$#" -eq 2 ] || {
    echo "Usage: appimage.sh BINARY OUTPUT" >&2; exit 2
}
binary=$1
output=$2
[ -f "$binary" ] && [ -x "$binary" ] || {
    echo "ERR: no program at $binary" >&2; exit 1
}
[ "$(go env GOHOSTARCH)" = amd64 ] || {
    echo "ERR: the AppImage is bundled natively; this host is not amd64" >&2; exit 1
}
for command_name in curl docker go sha256sum; do
    command -v "$command_name" >/dev/null 2>&1 || {
        echo "ERR: missing command: $command_name" >&2; exit 127
    }
done

cache=${XDG_CACHE_HOME:-$HOME/.cache}/s99app
fetch() {
    local url=$1 sum=$2 file=$3
    if [ -f "$file" ] && [ "$(sha256sum <"$file" | cut -d ' ' -f 1)" = "$sum" ]; then
        return 0
    fi
    mkdir -p -- "$(dirname -- "$file")"
    curl --fail --silent --show-error --location --output "$file.part" -- "$url"
    local got
    got=$(sha256sum <"$file.part" | cut -d ' ' -f 1)
    if [ "$got" != "$sum" ]; then
        rm -f -- "$file.part"
        echo "ERR: $url has SHA-256 $got, expected $sum" >&2
        return 1
    fi
    mv -f -- "$file.part" "$file"
}
fetch "$linuxdeploy_url" "$linuxdeploy_sha256" "$cache/linuxdeploy-$linuxdeploy_sha256.AppImage"
fetch "$runtime_url" "$runtime_sha256" "$cache/runtime-x86_64-$runtime_sha256"

containerfile=$S99APP_DIR/appimage/Containerfile
image="s99app-appimage:$(sha256sum "$containerfile" | cut -c1-12)"
if ! docker image inspect "$image" >/dev/null 2>&1; then
    docker build --quiet --tag "$image" --file "$containerfile" "$S99APP_DIR/appimage" >/dev/null
fi

mkdir -p -- "$(dirname -- "$output")"
work=$(mktemp -d "$(cd -- "$(dirname -- "$output")" && pwd -P)/.appimage.XXXXXX")
trap 'rm -rf -- "$work"' EXIT
mkdir -- "$work/in" "$work/build" "$work/out"
install -m 0755 -- "$binary" "$work/in/$APP"
install -m 0644 -- "$S99APP_DIR/linux/menu.desktop" "$work/in/$APP.desktop"
install -m 0644 -- "$S99APP_DIR/icons/256x256/apps/$APP.png" "$work/in/$APP.png"
install -m 0644 -- LICENSE THIRD_PARTY_NOTICES "$work/in/"
# Wails downloads linuxdeploy from a moving release unless the build directory already has it.
install -m 0755 -- "$cache/linuxdeploy-$linuxdeploy_sha256.AppImage" "$work/build/linuxdeploy-x86_64.AppImage"
install -m 0644 -- "$cache/runtime-x86_64-$runtime_sha256" "$work/runtime-x86_64"
# Static, so it runs on the container's older glibc.
CGO_ENABLED=0 go build -trimpath -o "$work/wails3" github.com/wailsapp/wails/v3/cmd/wails3

# NO_STRIP keeps the program byte-identical apart from linuxdeploy's RUNPATH; LDAI_RUNTIME_FILE stops appimagetool
# from downloading a runtime.
docker run --rm --network none --security-opt no-new-privileges --cap-drop ALL --user "$(id -u):$(id -g)" \
    --volume "$work:/work" --volume "$S99APP_DIR/appimage/bundle.sh:/bundle.sh:ro" --env HOME=/tmp \
    --env NO_STRIP=1 --env LDAI_NO_APPSTREAM=1 --env LDAI_RUNTIME_FILE=/work/runtime-x86_64 \
    --env "APP=$APP" --env "WANT=$APP $APP_VERSION" "$image" bash /bundle.sh
if [ -n "${RELEASE_PROVENANCE:-}" ]; then
    base=$(sed -n 's/^FROM //p' "$containerfile")
    printf 'appimage: %s, linuxdeploy %s, runtime %s, %s\n' "$base" "$linuxdeploy_sha256" "$runtime_sha256" \
        "$(paste -sd ',' "$work/out/bundled" | sed 's/,/, /g')" >>"$RELEASE_PROVENANCE"
fi
mv -f -- "$work/out/$APP-x86_64.AppImage" "$output"
echo "OK: AppImage -> $output"
