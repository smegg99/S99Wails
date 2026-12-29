#!/usr/bin/env bash
# s99app/files/scripts/install.sh
#
# Packs the built program and installs it for this user, the way a user of the archive does.
set -euo pipefail

stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
bash "$S99APP_DIR/scripts/package.sh" "bin/$APP" "$stage" >/dev/null
name="$APP-$APP_VERSION-linux-$(go env GOARCH)"
tar --zstd -xf "$stage/$name.tar.zst" -C "$stage"
"$stage/$name/install.sh"
