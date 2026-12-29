#!/usr/bin/env bash
# s99app/files/install/inside.sh
#
# One phase of an install test inside its container, started by run.py. package and archive run as the test user,
# removed runs as root.
set -euo pipefail

here=/opt/s99app-test
cd -- "$here"
# Exported, because ui-check.sh reads them too.
set -a
# shellcheck source=/dev/null
. "$here/app.env"
set +a
captures=$here/tests/data
home=/home/tester
failures=0

pass() { echo "PASS: $*"; }
fail() {
    echo "FAIL: $*"
    failures=$((failures + 1))
}
stop() {
    echo "FAIL: $*"; exit 1
}

# Refuses to go on when anything of the host's session or network reached the container.
guard() {
    local name interfaces
    for name in DISPLAY WAYLAND_DISPLAY XAUTHORITY DBUS_SESSION_BUS_ADDRESS XDG_RUNTIME_DIR PULSE_SERVER; do
        [ -z "${!name:-}" ] || stop "$name is set inside the container"
    done
    if [ -d /tmp/.X11-unix ] && [ -n "$(ls -A /tmp/.X11-unix)" ]; then
        stop "/tmp/.X11-unix holds X sockets that did not come from this test"
    fi
    [ ! -e /dev/dri ] || stop "/dev/dri is visible inside the container"
    [ ! -e /run/user ] || [ -z "$(ls -A /run/user)" ] || stop "/run/user holds a runtime directory from outside"
    interfaces=(/sys/class/net/*)
    interfaces=("${interfaces[@]##*/}")
    [ "${interfaces[*]}" = lo ] || stop "the container has a network besides loopback: ${interfaces[*]}"
    pass "no display, D-Bus session, GPU or network from outside"
}

expect_version() {
    local program=$1 version=$2 output
    if output=$("$program" --version </dev/null 2>&1) && [ "$output" = "$APP $version" ]; then
        pass "$program --version printed: $output"
    else
        fail "$program --version printed: $output (expected $APP $version)"
    fi
}

check_libraries() {
    local program=$1 report
    report=$(ldd -r "$program" 2>&1 || true)
    if grep -E 'not found|undefined symbol' <<<"$report" >/dev/null; then
        fail "$program has unresolved libraries or symbols:"
        grep -E 'not found|undefined symbol' <<<"$report" | sed 's/^/  /'
    else
        pass "every library and symbol of $program resolves"
    fi
}

check_entry() {
    local entry=$1 icons=$2 output name
    if output=$(desktop-file-validate "$entry" 2>&1); then
        pass "desktop-file-validate $entry"
    else
        fail "desktop-file-validate $entry: $output"
    fi
    name=$(sed -n 's/^TryExec=//p' "$entry" | head -n 1)
    if [ -n "$name" ] && command -v -- "$name" >/dev/null; then
        pass "the entry's TryExec $name is runnable"
    else
        fail "the entry's TryExec '$name' is not a runnable program"
    fi
    name=$(sed -n 's/^Icon=//p' "$entry" | head -n 1)
    if [ -n "$name" ] && grep -E "/$name\.(svg|png)$" <<<"$icons" >/dev/null; then
        pass "the entry's icon $name is installed"
    else
        fail "the entry's icon '$name' is not among the installed icons"
    fi
}

# This first start also writes the user's settings and device name, which check_kept looks for after the removal.
check_window() {
    local program=$1 name=$2 address='' stub_pid
    local stub_log=$captures/$name-stub.log
    : >"$stub_log"
    setsid "$here/stubserver" --addr 127.0.0.1:0 >"$stub_log" 2>&1 &
    stub_pid=$!
    for _ in $(seq 1 100); do
        address=$(sed -n 's/^url //p' "$stub_log" | head -n 1)
        [ -n "$address" ] && break
        kill -0 "$stub_pid" 2>/dev/null || break
        sleep 0.1
    done
    if [ -z "$address" ]; then
        fail "the stub server did not start: $(tail -5 "$stub_log")"
        return
    fi
    if "$here/ui/ui-check.sh" --name "$name" --binary "$program" --address "$address" \
        --home "$home" --config-dir "$home/.config" --data-dir "$home/.local/share"; then
        pass "the window opened and painted on its own Xvfb"
    else
        fail "the window check failed; see $name.log"
    fi
    if grep -oE 'request method=[A-Z]+ path=[^ ]+$' "$stub_log" |
        grep -xF "request method=${APP_STUB_REQUEST%% *} path=${APP_STUB_REQUEST#* }" >/dev/null; then
        pass "the program asked the stub for $APP_STUB_REQUEST"
    else
        fail "the stub was never asked for $APP_STUB_REQUEST"
    fi
    kill -TERM "$stub_pid" 2>/dev/null || true
    wait "$stub_pid" 2>/dev/null || true
    for file in $APP_WRITES; do
        if [ -f "$home/$file" ]; then pass "the first start wrote $file"; else fail "the first start did not write $file"; fi
    done
}

user_files() {
    find "$home/.config/$APP" "$home/.local/share/$APP" -type f 2>/dev/null | sort
}

check_kept() {
    local before=$1 path missing=0
    if [ -z "$before" ]; then
        fail "the first start left no settings or data that a removal could be shown to keep"
        return
    fi
    while IFS= read -r path; do
        if [ ! -f "$path" ]; then
            fail "removed $path, which belongs to the user"
            missing=$((missing + 1))
        fi
    done <<<"$before"
    [ "$missing" -ne 0 ] || pass "kept all $(wc -l <<<"$before") of the user's settings and data files"
}

check_package_version() {
    local family=$1 version=$2 found
    found=$(bash "$here/distro.sh" "$family" version 2>&1 || true)
    case "$found" in
    "$version" | "$version"-*) pass "the package manager lists $APP $found" ;;
    *) fail "the package manager lists $APP '$found', not $version" ;;
    esac
}

phase_package() {
    local version=$1 family=$2 files program=/usr/bin/$APP found entries icons entry
    guard
    files=$(cat "$here/package-files.txt")
    if grep -xF "$program" <<<"$files" >/dev/null && [ -x "$program" ]; then
        pass "the package installed $program"
    else
        stop "the package did not install $program"
    fi
    # Fedora links /usr/sbin to /usr/bin and puts it first on PATH, so compare the files, not the names.
    found=$(command -v "$APP" || true)
    if [ -n "$found" ] && [ "$(readlink -f -- "$found")" = "$(readlink -f -- "$program")" ]; then
        pass "$APP on PATH is $program"
    else
        fail "$APP on PATH is '$found', not $program"
    fi
    check_package_version "$family" "$version"
    check_libraries "$program"
    expect_version "$APP" "$version"
    entries=$(grep -E '^/usr/share/applications/[^/]+\.desktop$' <<<"$files" || true)
    icons=$(grep -E '^/usr/share/icons/' <<<"$files" || true)
    [ -n "$entries" ] || fail "the package installed no menu entry under /usr/share/applications"
    for entry in $entries; do check_entry "$entry" "$icons"; done
    check_window "$program" window
}

phase_removed() {
    local family=$1 owned=() path left=() before
    guard
    # The home the package phase left, copied in, so root only reads the host directory.
    cp -a "$here/home-before/." "$home/" || stop "could not copy the test user's home into the container"
    before=$(user_files)
    while IFS= read -r path; do
        if [ -f "$path" ] || [ -L "$path" ]; then owned+=("$path"); fi
    done <"$here/package-files.txt"
    [ "${#owned[@]}" -gt 0 ] || stop "the package list names no installed file"
    bash "$here/distro.sh" "$family" remove || stop "the package manager could not remove the package"
    for path in "${owned[@]}"; do
        if [ -e "$path" ] || [ -L "$path" ]; then left+=("$path"); fi
    done
    if [ "${#left[@]}" -eq 0 ]; then
        pass "removing the package removed its ${#owned[@]} files"
    else
        fail "removing the package left: ${left[*]}"
    fi
    if command -v "$APP" >/dev/null; then
        fail "$APP is still on PATH at $(command -v "$APP")"
    else
        pass "$APP is no longer on PATH"
    fi
    check_kept "$before"
}

phase_archive() {
    local version=$1 archive=$2 unpacked top output before program=$home/.local/bin/$APP
    local lib=$home/.local/lib/$APP entry=$home/.local/share/applications/$APP.desktop
    local theme=$home/.local/share/icons/hicolor icon
    local icons=()
    guard
    unpacked=$(mktemp -d)
    # As a user unpacks it.
    tar -xf "$here/artifact/$archive" -C "$unpacked" || stop "tar -xf $archive failed"
    top=$(find "$unpacked" -mindepth 1 -maxdepth 1)
    [ "$(wc -l <<<"$top")" -eq 1 ] && [ -d "$top" ] || stop "$archive does not hold exactly one directory"
    if [ "$(tr -d '[:space:]' <"$top/VERSION")" = "$version" ]; then
        pass "the archive is version $version"
    else
        fail "the archive's VERSION is $(cat "$top/VERSION"), not $version"
    fi
    while IFS= read -r icon; do icons+=("$theme/$icon"); done < <(find "$top/icons" -type f -printf '%P\n')
    if output=$("$top/install.sh" 2>&1); then
        pass "install.sh: $(head -n 1 <<<"$output")"
    else
        stop "install.sh failed: $output"
    fi
    grep -xF "OK: $APP_TITLE $version installed" <<<"$output" >/dev/null ||
        fail "install.sh did not report $APP_TITLE $version installed"
    expect_version "$program" "$version"
    check_libraries "$lib/$APP"
    for icon in "${icons[@]}"; do
        if [ -f "$icon" ]; then pass "install.sh installed $icon"; else fail "install.sh did not install $icon"; fi
    done
    check_entry "$entry" "$(printf '%s\n' "${icons[@]}")"
    check_window "$program" window
    before=$(user_files)
    if output=$("$lib/uninstall.sh" 2>&1); then
        pass "uninstall.sh: $(grep -F "OK: $APP_TITLE removed" <<<"$output" || head -n 1 <<<"$output")"
    else
        fail "uninstall.sh failed: $output"
    fi
    for path in "$program" "$lib" "$entry" "${icons[@]}"; do
        if [ -e "$path" ] || [ -L "$path" ]; then fail "uninstall.sh left $path"; fi
    done
    check_kept "$before"
    rm -rf -- "$unpacked"
}

usage="Usage: inside.sh package VERSION FAMILY | removed FAMILY | archive VERSION FILE"
[ "$#" -ge 2 ] || {
    echo "$usage" >&2; exit 2
}
case "$1:$#" in
package:3) phase_package "$2" "$3" ;;
removed:2) phase_removed "$2" ;;
archive:3) phase_archive "$2" "$3" ;;
*)
    echo "$usage" >&2; exit 2
    ;;
esac
if [ "$failures" -ne 0 ]; then
    echo "FAIL: $1: $failures checks failed"
    exit 1
fi
echo "OK: $1 passed"
