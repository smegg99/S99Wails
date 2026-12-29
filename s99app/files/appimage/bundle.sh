#!/usr/bin/env bash
# s99app/files/appimage/bundle.sh
#
# Runs inside the AppImage container (scripts/appimage.sh): bundles $APP from /work/in, corrects AppRun, repacks, and checks that
# the image answers --version with $WANT.
set -euo pipefail

appdir=/work/build/$APP-x86_64.AppDir
image=$APP-x86_64.AppImage

/work/wails3 generate appimage -binary "/work/in/$APP" -icon "/work/in/$APP.png" \
    -desktopfile "/work/in/$APP.desktop" -outputdir /work/out -builddir /work/build >/work/bundle.log 2>&1 ||
    {
        tail -n 60 /work/bundle.log >&2; exit 1
    }

# Wails' AppRun skips linuxdeploy's hooks. Without them GTK looks for its image loaders and input methods at this
# container's paths, which exist only on Debian-family hosts.
# shellcheck disable=SC2016 # AppRun's own line; $usr expands when AppRun runs
start='cd "$usr/lib"'
[ "$(grep -cxF -- "$start" "$appdir/AppRun")" = 1 ] || {
    echo "ERR: AppRun has no single line: $start" >&2; exit 1
}
# shellcheck disable=SC2016 # written into AppRun; $APPDIR and $hook expand when AppRun runs
hooks='for hook in "$APPDIR"/apprun-hooks/*.sh; do [ ! -e "$hook" ] || . "$hook"; done'
# GLib would also load the host's GIO modules, which can fail because they are built for the host's GLib. Set after
# the hooks, so no hook can point GLib elsewhere.
# shellcheck disable=SC2016 # written into AppRun; $usr expands when AppRun runs
modules='export GIO_MODULE_DIR="$usr/lib/gio/modules"'
extra='unset GIO_EXTRA_MODULES'
awk -v start="$start" -v hooks="$hooks" -v modules="$modules" -v extra="$extra" \
    '$0 == start { print hooks; print modules; print extra } { print }' "$appdir/AppRun" >/work/AppRun
install -m 0755 /work/AppRun "$appdir/AppRun"
# libproxy's GIO module stays out: it loads its plugins from this container's paths.
for module in libdconfsettings.so libgiognutls.so libgiognomeproxy.so libgioenvironmentproxy.so; do
    install -D -m 0644 "$(pkg-config --variable=giomoduledir gio-2.0)/$module" "$appdir/usr/lib/gio/modules/$module"
done
install -D -m 0644 /work/in/LICENSE "$appdir/usr/share/licenses/$APP/LICENSE"
install -D -m 0644 /work/in/THIRD_PARTY_NOTICES "$appdir/usr/share/licenses/$APP/THIRD_PARTY_NOTICES"
# Every Ubuntu package with a file in the AppDir needs its copyright file; linuxdeploy copies only some of them.
find "$appdir/usr/lib" "$appdir/usr/share" \( -type f -o -type l \) ! -path "$appdir/usr/share/doc/*" \
    ! -path "$appdir/usr/share/licenses/*" -printf '%f\n' | sort -u | while read -r name; do
        dpkg -S "*/$name" 2>/dev/null | cut -d: -f1 | grep -v -- '-dev$' | head -n 1 || true
    done | sort -u | while read -r package; do
        [ -e "$appdir/usr/share/doc/$package/copyright" ] ||
            install -D -m 0644 "/usr/share/doc/$package/copyright" "$appdir/usr/share/doc/$package/copyright"
    done
(cd /work/build && OUTPUT=$image ./linuxdeploy-x86_64.AppImage --appimage-extract-and-run --appdir "$appdir" \
    --output appimage >/work/repack.log 2>&1) || {
        tail -n 40 /work/repack.log >&2; exit 1
    }
mv -f -- "/work/build/$image" "/work/out/$image"

# LD_BIND_NOW resolves every symbol against the bundled libraries, not only those --version uses.
cd /tmp
got=$(LD_BIND_NOW=1 "/work/out/$image" --appimage-extract-and-run --version)
[ "$got" = "$WANT" ] || {
    echo "ERR: the AppImage answers --version with \"$got\", want \"$WANT\"" >&2; exit 1
}
dpkg-query -W -f '${Package} ${Version}\n' libgtk-3-0 libwebkit2gtk-4.1-0 libc6 >/work/out/bundled
