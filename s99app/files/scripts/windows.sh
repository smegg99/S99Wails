#!/usr/bin/env bash
# s99app/files/scripts/windows.sh
#
# Builds the portable windows/amd64 program and its NSIS installer into OUTDIR, from the frontend the app's build
# left.
# With RELEASE_PROVENANCE set, appends the NSIS version and the WebView2 bootstrapper's checksum to that file.
set -euo pipefail

# The WebView2 bootstrapper embedded in Wails v3.0.0, which the installer runs when WebView2 is missing.
webview2_sha256=7ebc4ce80143ef89cea86a61ea151502868db6caaa678b8b43660a66ace11c3a

[ "$#" -eq 1 ] || {
    echo "Usage: windows.sh OUTDIR" >&2; exit 2
}
out=$1
[[ -s $APP_WINDOW/index.html ]] || {
    echo "ERR: build the app first" >&2; exit 1
}
for command_name in docker go sha256sum; do
    command -v "$command_name" >/dev/null 2>&1 || {
        echo "ERR: missing command: $command_name" >&2; exit 127
    }
done
mkdir -p -- "$out"
out=$(cd -- "$out" && pwd -P)
program=$out/$APP.exe
installer=$out/$APP-installer.exe
rm -f -- "$program" "$installer"

# The icon, manifest and version resource reach the program through a .syso object in the main package.
syso=$APP_MAIN/wails_windows_amd64.syso
work=$(mktemp -d)
trap 'rm -rf -- "$work"; rm -f -- "$syso"' EXIT
mkdir -- "$work/windows"
cp -- "$S99APP_DIR/windows/info.json" "$S99APP_DIR/windows/wails.exe.manifest" "$work/windows/"
cp -R -- "$S99APP_DIR/nsis" "$work/windows/nsis"
go tool wails3 generate icons -input "$S99APP_DIR/icons/256x256/apps/$APP.png" -windowsfilename "$work/windows/icon.ico" \
    -macfilename ''
go tool wails3 generate syso -arch amd64 -icon "$work/windows/icon.ico" -manifest "$work/windows/wails.exe.manifest" \
    -info "$work/windows/info.json" -out "$syso"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false \
    -ldflags "-s -w -H windowsgui" -o "$program" "$APP_MAIN"
rm -f -- "$syso"

go tool wails3 generate webview2bootstrapper -dir "$work/windows/nsis" >/dev/null
bootstrapper=$work/windows/nsis/MicrosoftEdgeWebview2Setup.exe
got=$(sha256sum <"$bootstrapper" | cut -d ' ' -f 1)
[ "$got" = "$webview2_sha256" ] ||
    {
        echo "ERR: the WebView2 bootstrapper has SHA-256 $got, expected $webview2_sha256" >&2; exit 1
    }
install -m 0644 -- LICENSE "$work/windows/nsis/LICENSE.txt"
install -m 0644 -- THIRD_PARTY_NOTICES "$work/windows/nsis/THIRD_PARTY_NOTICES.txt"

containerfile=$S99APP_DIR/nsis/Containerfile
image="s99app-nsis:$(sha256sum "$containerfile" | cut -c1-12)"
if ! docker image inspect "$image" >/dev/null 2>&1; then
    docker build --quiet --tag "$image" --file "$containerfile" "$S99APP_DIR/nsis" >/dev/null
fi
docker run --rm --network none --security-opt no-new-privileges --cap-drop ALL --user "$(id -u):$(id -g)" \
    --volume "$work/windows:/windows:ro" --volume "$out:/out" --env HOME=/tmp "$image" \
    makensis -V2 "-DINFO_PROJECTNAME=$APP" "-DINFO_PRODUCTNAME=$APP_TITLE" "-DINFO_COMPANYNAME=$APP_PUBLISHER" \
    "-DINFO_PRODUCTVERSION=$APP_VERSION" "-DINFO_COPYRIGHT=$APP_COPYRIGHT" "-DINFO_HOMEPAGE=$APP_HOMEPAGE" \
    "-DARG_WAILS_AMD64_BINARY=/out/$APP.exe" "-DARG_OUTFILE=/out/$APP-installer.exe" \
    /windows/nsis/project.nsi
[ -s "$installer" ] || {
    echo "ERR: makensis wrote no installer" >&2; exit 1
}
if [ -n "${RELEASE_PROVENANCE:-}" ]; then
    printf 'windows/amd64: %s, %s, WebView2 bootstrapper %s\n' "$(sed -n 's/^FROM //p' "$containerfile")" \
        "$(docker run --rm --network none "$image" dpkg-query -W -f '${Package} ${Version}' nsis)" "$webview2_sha256" \
        >>"$RELEASE_PROVENANCE"
fi
echo "OK: windows/amd64 -> $program, $installer"
