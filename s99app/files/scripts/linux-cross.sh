#!/usr/bin/env bash
# s99app/files/scripts/linux-cross.sh
#
# Builds the release program for another Linux architecture (arm64) in a Debian container with a cross compiler and
# that architecture's GTK 3 and WebKitGTK 4.1, from the frontend the app's build left.
# With RELEASE_PROVENANCE set, appends the container's compiler, GTK and WebKitGTK versions to that file.
set -euo pipefail

[ "$#" -eq 2 ] || {
    echo "Usage: linux-cross.sh ARCH OUTPUT" >&2; exit 2
}
arch=$1
output=$2
case "$arch" in
arm64) debian=arm64 triplet=aarch64-linux-gnu ;;
*)
    echo "ERR: no cross toolchain for linux/$arch" >&2; exit 2
    ;;
esac
[[ -s $APP_WINDOW/index.html ]] || {
    echo "ERR: build the app first" >&2; exit 1
}
for command_name in docker go python3 sha256sum; do
    command -v "$command_name" >/dev/null 2>&1 || {
        echo "ERR: missing command: $command_name" >&2; exit 127
    }
done

root=$(pwd -P)
tree=$(basename -- "$root")
containerfile=$S99APP_DIR/cross/Containerfile
image="s99app-cross:$debian-$(sha256sum "$containerfile" | cut -c1-12)"
if ! docker image inspect "$image" >/dev/null 2>&1; then
    docker build --quiet --build-arg "DEBIAN_ARCH=$debian" --build-arg "TRIPLET=$triplet" \
        --tag "$image" --file "$containerfile" "$S99APP_DIR/cross" >/dev/null
fi

# Local replacements stay beside the tree, so go.mod's ../ paths resolve inside the container.
siblings=$(go mod edit -json | python3 -c 'import json, sys
for r in json.load(sys.stdin).get("Replace") or []:
    p = r["New"]["Path"]
    if not r["New"].get("Version"):
        if not p.startswith("../"):
            sys.exit(f"ERR: local replacement {p} is not beside the tree")
        print(p.split("/")[1])' | sort -u)
mounts=(--volume "$root:/src/$tree:ro")
for sibling in $siblings; do
    mounts+=(--volume "$(cd -- "$root/../$sibling" && pwd -P):/src/$sibling:ro")
done

cache=${XDG_CACHE_HOME:-$HOME/.cache}/s99app/go-build-linux-$arch
out=$(mktemp -d)
trap 'rm -rf -- "$out"' EXIT
mkdir -p -- "$cache"
docker run --rm --network none --security-opt no-new-privileges --cap-drop ALL --user "$(id -u):$(id -g)" \
    "${mounts[@]}" --volume "$(go env GOROOT):/usr/local/go:ro" --volume "$(go env GOMODCACHE):/gomod:ro" \
    --volume "$cache:/gocache" --volume "$out:/out" \
    --env "GOARCH=$arch" --env "CC=$triplet-gcc" --env "PKG_CONFIG_LIBDIR=/usr/lib/$triplet/pkgconfig:/usr/share/pkgconfig" \
    --env HOME=/tmp --env PATH=/usr/local/go/bin:/usr/bin:/bin --env GOMODCACHE=/gomod --env GOCACHE=/gocache \
    --env GOTOOLCHAIN=local --env GOPROXY=off --env GOFLAGS=-mod=readonly --env CGO_ENABLED=1 --env GOOS=linux \
    --workdir "/src/$tree" "$image" \
    go build -tags gtk3,production -trimpath -buildvcs=false -ldflags "-s -w" -o "/out/$APP" "$APP_MAIN"
if [ -n "${RELEASE_PROVENANCE:-}" ]; then
    packages=$(docker run --rm --network none "$image" dpkg-query -W -f '${Package} ${Version}\n' "gcc-$triplet" \
        "libc6-dev:$debian" "libgtk-3-dev:$debian" "libwebkit2gtk-4.1-dev:$debian" | paste -sd ',' | sed 's/,/, /g')
    printf 'linux/%s: %s, %s\n' "$arch" "$(sed -n 's/^FROM //p' "$containerfile")" "$packages" >>"$RELEASE_PROVENANCE"
fi
mkdir -p -- "$(dirname -- "$output")"
mv -f -- "$out/$APP" "$output"
echo "OK: linux/$arch -> $output"
