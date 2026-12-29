#!/usr/bin/env bash
#
# Removes what install.sh wrote; use the same XDG_DATA_HOME as the install. Settings, unsent edits and logs stay.
set -euo pipefail

app='{{.Name}}'
title='{{.Title}}'
icons='{{join .Icons " "}}'

# In main, so the whole script is read before the installed copy removes itself.
main() {
    [ "$(id -u)" -ne 0 ] || fail "run this as the user who installed $title, not as root"
    case "${HOME:-}" in
    /*) ;;
    *) fail "HOME is not an absolute path" ;;
    esac
    local data_home=${XDG_DATA_HOME:-}
    case "$data_home" in
    /*) ;;
    *) data_home="$HOME/.local/share" ;;
    esac
    local config_home=${XDG_CONFIG_HOME:-}
    case "$config_home" in
    /*) ;;
    *) config_home="$HOME/.config" ;;
    esac
    local state_home=${XDG_STATE_HOME:-}
    case "$state_home" in
    /*) ;;
    *) state_home="$HOME/.local/state" ;;
    esac

    local lib_dir="$HOME/.local/lib/$app"
    local program="$lib_dir/$app"
    local link="$HOME/.local/bin/$app"
    local icon

    removed=0
    if [ -L "$link" ]; then
        if [ "$(readlink -- "$link")" = "$program" ]; then
            remove "$link"
        else
            echo "Note: kept $link, which links to $(readlink -- "$link"), not to this install"
        fi
    elif [ -e "$link" ]; then
        echo "Note: kept $link, which this package did not make"
    fi
    remove "$data_home/applications/$app.desktop"
    for icon in $icons; do
        remove "$data_home/icons/hicolor/$icon"
    done
    remove "$program"
    remove "$lib_dir/VERSION"
    remove "$lib_dir/LICENSE"
    remove "$lib_dir/THIRD_PARTY_NOTICES"
    remove "$lib_dir/uninstall.sh"
    if [ -d "$lib_dir" ] && ! rmdir -- "$lib_dir" 2>/dev/null; then
        echo "Note: kept $lib_dir, which holds files this package did not install"
    fi

    if [ "$removed" -eq 0 ]; then
        echo "OK: $title is not installed for $(id -un); nothing to remove"
    else
        echo "OK: $title removed"
    fi
    local kept
    for kept in "$config_home/$app" "$data_home/$app" "$state_home/$app"; do
        [ -e "$kept" ] && echo "OK: kept $kept"
    done
    return 0
}

fail() {
    echo "ERR: $*" >&2
    exit 1
}

remove() {
    if [ -e "$1" ] || [ -L "$1" ]; then
        rm -f -- "$1"
        echo "OK: removed $1"
        removed=1
    fi
}

main "$@"
