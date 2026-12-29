#!/usr/bin/env bash
#
# Per-user install without root: ./install.sh from the unpacked package. Rerun to upgrade.
# Writes ~/.local/lib/{{.Name}}, ~/.local/bin/{{.Name}}, and the menu entry and icons under $XDG_DATA_HOME.
set -euo pipefail

app='{{.Name}}'
title='{{.Title}}'
# Below the archive's icons directory and the user's hicolor theme.
icons='{{join .Icons " "}}'

pending=()
trap 'rm -f -- "${pending[@]}"' EXIT

main() {
    local here
    here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)

    [ "$(id -u)" -ne 0 ] || fail "run this as the user who will use $title, not as root"
    case "${HOME:-}" in
    /*) ;;
    *) fail "HOME is not an absolute path" ;;
    esac
    local data_home=${XDG_DATA_HOME:-}
    case "$data_home" in
    /*) ;;
    *) data_home="$HOME/.local/share" ;;
    esac

    local lib_dir="$HOME/.local/lib/$app"
    local program="$lib_dir/$app"
    local link="$HOME/.local/bin/$app"
    local entry="$data_home/applications/$app.desktop"
    local theme="$data_home/icons/hicolor"

    # Everything is checked before anything is written.
    local file icon
    for file in VERSION LICENSE THIRD_PARTY_NOTICES "$app" "$app.desktop" uninstall.sh; do
        [ -f "$here/$file" ] || fail "the package has no $file; unpack it again"
    done
    for icon in $icons; do
        [ -f "$here/icons/$icon" ] || fail "the package has no icons/$icon; unpack it again"
    done
    local version
    version=$(tr -d '[:space:]' <"$here/VERSION")

    case "$program" in
    *'"'* | *'`'* | *'$'* | *\\* | *'%'* | *$'\n'*)
        fail "the path $program has a character a menu entry cannot quote"
        ;;
    esac

    command -v ldd >/dev/null 2>&1 || fail "missing command: ldd"
    local libraries
    if ! libraries=$(ldd "$here/$app" 2>&1); then
        fail "the program does not run on this machine ($(uname -m)): $libraries"
    fi
    local missing
    missing=$(printf '%s\n' "$libraries" | sed -n 's/^[[:space:]]*\([^[:space:]]*\) => not found$/\1/p')
    if [ -n "$missing" ]; then
        echo "ERR: these libraries are missing:" >&2
        printf '%s\n' "$missing" | sed 's/^/  /' >&2
        echo "ERR: install GTK 3 and WebKitGTK 4.1 (Arch: gtk3 webkit2gtk-4.1; Debian and Ubuntu: libgtk-3-0 libwebkit2gtk-4.1-0; Fedora: gtk3 webkit2gtk4.1; openSUSE: libgtk-3-0 libwebkit2gtk-4_1-0), then run install.sh again" >&2
        exit 1
    fi

    if [ -L "$link" ]; then
        [ "$(readlink -- "$link")" = "$program" ] ||
            fail "$link already links to $(readlink -- "$link"); remove it, then run install.sh again"
    elif [ -e "$link" ]; then
        fail "$link already exists and is not this package's link; remove it, then run install.sh again"
    fi

    local previous=''
    [ -f "$lib_dir/VERSION" ] && previous=$(tr -d '[:space:]' <"$lib_dir/VERSION")

    place "$here/$app" "$program" 0755
    place "$here/uninstall.sh" "$lib_dir/uninstall.sh" 0755
    place "$here/VERSION" "$lib_dir/VERSION" 0644
    place "$here/LICENSE" "$lib_dir/LICENSE" 0644
    place "$here/THIRD_PARTY_NOTICES" "$lib_dir/THIRD_PARTY_NOTICES" 0644
    for icon in $icons; do
        place "$here/icons/$icon" "$theme/$icon" 0644
    done

    # The menu starts the program by its full path: ~/.local/bin is often not on the session's PATH.
    local staged line
    staged=$(stage "$entry")
    pending+=("$staged")
    while IFS= read -r line || [ -n "$line" ]; do
        case "$line" in
        TryExec=*) printf 'TryExec=%s\n' "$program" ;;
        Exec=*) printf 'Exec="%s"\n' "$program" ;;
        *) printf '%s\n' "$line" ;;
        esac
    done <"$here/$app.desktop" >"$staged"
    settle "$staged" "$entry" 0644

    mkdir -p -- "$(dirname -- "$link")"
    [ -L "$link" ] || ln -s -- "$program" "$link"

    if [ -n "$previous" ] && [ "$previous" != "$version" ]; then
        echo "OK: $title $previous replaced by $version"
    else
        echo "OK: $title $version installed"
    fi
    echo "OK: start it from the application menu, or run $link"
    case ":${PATH:-}:" in
    *":$HOME/.local/bin:"*) ;;
    *) echo "Note: $HOME/.local/bin is not on PATH, so the command $app is not found in a terminal; the menu entry works." ;;
    esac
    echo "OK: remove it with $lib_dir/uninstall.sh"
}

fail() {
    echo "ERR: $*" >&2
    exit 1
}

# Beside the target, so the later rename replaces it atomically.
stage() {
    local dir
    dir=$(dirname -- "$1")
    mkdir -p -- "$dir"
    mktemp -- "$dir/.$app.XXXXXXXX"
}

settle() {
    chmod "$3" -- "$1"
    mv -f -- "$1" "$2"
}

place() {
    local staged
    staged=$(stage "$2")
    pending+=("$staged")
    cp -- "$1" "$staged"
    settle "$staged" "$2" "$3"
}

main "$@"
