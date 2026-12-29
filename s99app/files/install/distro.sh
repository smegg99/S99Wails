#!/usr/bin/env bash
# s99app/files/install/distro.sh
#
# The package manager steps of one install test, run as root inside the test image.
# A wrong package name fails the image build, so try a new one on the images in run.py first.
set -euo pipefail

[ "$#" -ge 2 ] || {
    echo "Usage: distro.sh FAMILY tools|runtime|install FILE|files|version|remove|user UID" >&2; exit 2
}
family=$1
action=$2
shift 2
# shellcheck source=/dev/null
. "$(dirname -- "${BASH_SOURCE[0]}")/app.env"

# Only what the test itself needs, never GTK or WebKitGTK: the artifact must bring those.
apt_tools=(xvfb xdotool imagemagick dbus procps util-linux desktop-file-utils zstd tar libgl1-mesa-dri libegl-mesa0 fonts-dejavu-core)
dnf_tools=(xorg-x11-server-Xvfb xdotool ImageMagick dbus-daemon dbus-tools procps-ng util-linux desktop-file-utils zstd tar mesa-dri-drivers mesa-libEGL dejavu-sans-fonts shadow-utils)
zypper_tools=(xorg-x11-server-Xvfb xdotool ImageMagick dbus-1-daemon procps util-linux findutils desktop-file-utils zstd tar Mesa-dri Mesa-libEGL1 dejavu-fonts shadow)
pacman_tools=(xorg-server-xvfb xdotool imagemagick dbus procps-ng util-linux desktop-file-utils zstd tar mesa ttf-dejavu shadow)

# What install.sh tells a user of the per-user archive to install.
apt_runtime=(libgtk-3-0 libwebkit2gtk-4.1-0)
dnf_runtime=(gtk3 webkit2gtk4.1)
zypper_runtime=(libgtk-3-0 libwebkit2gtk-4_1-0)
pacman_runtime=(gtk3 webkit2gtk-4.1)

pacman_clean() {
    find /var/cache/pacman/pkg -mindepth 1 -delete
}

apt_get() {
    DEBIAN_FRONTEND=noninteractive apt-get -o Dpkg::Use-Pty=0 "$@"
}

# The commands a user runs for each format, without sudo.
case "$family:$action" in
apt:tools) apt_get update && apt_get install -y --no-install-recommends "${apt_tools[@]}" && rm -rf /var/lib/apt/lists/* ;;
apt:runtime) apt_get update && apt_get install -y "${apt_runtime[@]}" && rm -rf /var/lib/apt/lists/* ;;
apt:install) apt_get update && apt_get install -y "$1" && rm -rf /var/lib/apt/lists/* ;;
apt:files) dpkg -L "$APP" ;;
apt:version) dpkg-query -W -f '${Version}\n' "$APP" ;;
apt:remove) apt_get remove -y "$APP" ;;

dnf:tools) dnf install -y --setopt=install_weak_deps=False "${dnf_tools[@]}" && dnf clean all ;;
dnf:runtime) dnf install -y "${dnf_runtime[@]}" && dnf clean all ;;
dnf:install) dnf install -y "$1" && dnf clean all ;;
dnf:files) rpm -ql "$APP" ;;
dnf:version) rpm -q --qf '%{VERSION}-%{RELEASE}\n' "$APP" ;;
dnf:remove) dnf remove -y --disablerepo='*' "$APP" ;;

zypper:tools) zypper --non-interactive install --no-recommends "${zypper_tools[@]}" && zypper clean --all ;;
zypper:runtime) zypper --non-interactive install "${zypper_runtime[@]}" && zypper clean --all ;;
zypper:install) zypper --non-interactive install --allow-unsigned-rpm "$1" && zypper clean --all ;;
zypper:files) rpm -ql "$APP" ;;
zypper:version) rpm -q --qf '%{VERSION}-%{RELEASE}\n' "$APP" ;;
zypper:remove) zypper --non-interactive --no-refresh remove "$APP" ;;

# Arch takes no partial upgrades, so every step that installs upgrades the whole image first.
pacman:tools) pacman -Syu --noconfirm --needed "${pacman_tools[@]}" && pacman_clean ;;
pacman:runtime) pacman -Syu --noconfirm --needed "${pacman_runtime[@]}" && pacman_clean ;;
pacman:install) pacman -Syu --noconfirm && pacman -U --noconfirm "$1" && pacman_clean ;;
pacman:files) pacman -Qlq "$APP" ;;
pacman:version) pacman -Q "$APP" | cut -d ' ' -f 2 ;;
pacman:remove) pacman -R --noconfirm "$APP" ;;

*:user)
    [ "$#" -eq 1 ] || {
        echo "ERR: user needs a UID" >&2; exit 2
    }
    # The base image may already have a user with this uid, as ubuntu:24.04 has; the test user takes it over.
    taken=$(getent passwd "$1" | cut -d: -f1 || true)
    [ -z "$taken" ] || userdel --remove "$taken" 2>/dev/null || userdel "$taken"
    getent group "$1" >/dev/null || groupadd --gid "$1" tester
    useradd --uid "$1" --gid "$1" --create-home --home-dir /home/tester --shell /bin/bash tester
    ;;
*)
    echo "ERR: unknown family or action: $family $action" >&2
    exit 2
    ;;
esac
