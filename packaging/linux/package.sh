#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

export DIRSYNC_VERSION
DIRSYNC_VERSION="$(node packaging/version.mjs)"
[[ "$(uname -m)" == x86_64 ]] || { echo "Build the Linux packages on x86-64." >&2; exit 1; }
mkdir -p dist

nfpm package --config packaging/linux/nfpm.yaml --packager deb --target "dist/dirsync_${DIRSYNC_VERSION}_amd64.deb"
nfpm package --config packaging/linux/nfpm.yaml --packager rpm --target "dist/dirsync-${DIRSYNC_VERSION}-1.x86_64.rpm"
nfpm package --config packaging/linux/nfpm.yaml --packager archlinux --target "dist/dirsync-${DIRSYNC_VERSION}-1-x86_64.pkg.tar.zst"

work="$(mktemp -d "$PWD/dist/.linux.XXXXXX")"
trap 'rm -r -- "$work"' EXIT
appdir="$work/DirSync.AppDir"
install -Dm755 bin/dirsync "$appdir/usr/bin/dirsync"
install -Dm755 packaging/linux/AppRun "$appdir/AppRun"
install -Dm644 packaging/linux/app.dirsync.desktop.desktop "$appdir/app.dirsync.desktop.desktop"
install -Dm644 src/icons/icon.png "$appdir/app.dirsync.desktop.png"
install -Dm644 LICENSE "$appdir/usr/share/licenses/dirsync/LICENSE"
install -Dm644 ui/public/third-party-notices.txt "$appdir/usr/share/licenses/dirsync/third-party-notices.txt"
runtime="${APPIMAGE_RUNTIME:?Set APPIMAGE_RUNTIME to the x86-64 AppImage runtime file}"
install -Dm644 "$(dirname "$runtime")/runtime-license.txt" "$appdir/usr/share/licenses/dirsync/appimage-runtime.txt"
install -Dm644 packaging/linux/appimage-source.txt "$appdir/usr/share/licenses/dirsync/appimage-source.txt"
ln -s app.dirsync.desktop.png "$appdir/.DirIcon"

ARCH=x86_64 VERSION="$DIRSYNC_VERSION" APPIMAGE_EXTRACT_AND_RUN=1 \
  "${APPIMAGETOOL:-appimagetool}" --runtime-file "$runtime" \
  "$appdir" "dist/DirSync_${DIRSYNC_VERSION}_linux_x64.AppImage"
