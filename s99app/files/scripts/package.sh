#!/usr/bin/env bash
# s99app/files/scripts/package.sh
#
# Builds OUTDIR/$APP-VERSION-linux-ARCH.tar.zst and .sha256 for a per-user install.
# Every entry gets SOURCE_DATE_EPOCH as its time when set, otherwise the program's modification time.
set -euo pipefail

[ "$#" -eq 2 ] || [ "$#" -eq 3 ] || {
    echo "Usage: package.sh BINARY OUTDIR [ARCH]" >&2; exit 2
}
binary=$1
out_dir=$2
arch=${3:-$(go env GOARCH)}

case "$arch" in
amd64 | arm64) ;;
*)
    echo "ERR: ARCH must be amd64 or arm64, not $arch" >&2; exit 2
    ;;
esac
[ -f "$binary" ] && [ -x "$binary" ] || {
    echo "ERR: no program at $binary; build the app first" >&2; exit 1
}
for command_name in tar zstd sha256sum; do
    command -v "$command_name" >/dev/null 2>&1 || {
        echo "ERR: missing command: $command_name" >&2; exit 127
    }
done
mtime=${SOURCE_DATE_EPOCH:-$(stat -c %Y -- "$binary")}
[[ "$mtime" =~ ^[0-9]+$ ]] || {
    echo "ERR: SOURCE_DATE_EPOCH must be whole seconds, not $mtime" >&2; exit 2
}

name="$APP-$APP_VERSION-linux-$arch"
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
root="$stage/$name"
mkdir -m 0755 -- "$root"
install -m 0755 -- "$binary" "$root/$APP"
install -m 0755 -- "$S99APP_DIR/linux/install.sh" "$S99APP_DIR/linux/uninstall.sh" "$root/"
install -m 0644 -- "$S99APP_DIR/linux/menu.desktop" "$root/$APP.desktop"
install -m 0644 -- LICENSE THIRD_PARTY_NOTICES "$root/"
cp -R -- "$S99APP_DIR/icons" "$root/icons"
find "$root/icons" -type d -exec chmod 0755 -- {} +
find "$root/icons" -type f -exec chmod 0644 -- {} +
printf '%s\n' "$APP_VERSION" >"$root/VERSION"
chmod 0644 -- "$root/VERSION"

# Sorted, without owners and with one time, so the same program gives the same archive.
mkdir -p -- "$out_dir"
archive="$out_dir/$name.tar.zst"
trap 'rm -rf -- "$stage"; rm -f -- "$archive.part" "$archive.sha256.part"' EXIT
tar --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$mtime" \
    -C "$stage" -cf - "$name" | zstd -q -19 -T0 -f -o "$archive.part"
mv -f -- "$archive.part" "$archive"
(cd -- "$out_dir" && sha256sum -- "$name.tar.zst" >"$name.tar.zst.sha256.part")
mv -f -- "$archive.sha256.part" "$archive.sha256"
echo "OK: package=$archive"
echo "OK: sha256=$(cut -d ' ' -f 1 <"$archive.sha256")"
