#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."

version="$(node packaging/version.mjs)"
case "$(uname -m)" in
  x86_64) arch=x64 ;;
  arm64) arch=arm64 ;;
  *) echo "Unsupported macOS architecture." >&2; exit 1 ;;
esac
mkdir -p dist
work="$(mktemp -d "$PWD/dist/.macos.XXXXXX")"
trap 'rm -r -- "$work"' EXIT

volume="$work/volume"
app="$volume/DirSync.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources" "$work/DirSync.iconset"
install -m755 bin/dirsync "$app/MacOS/dirsync"
install -m644 LICENSE ui/public/third-party-notices.txt "$app/Resources/"
install -m644 packaging/macos/Info.plist "$app/Info.plist"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$app/Info.plist"
plutil -lint "$app/Info.plist"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" src/icons/icon.png --out "$work/DirSync.iconset/icon_${size}x${size}.png" >/dev/null
  double=$((size * 2))
  sips -z "$double" "$double" src/icons/icon.png --out "$work/DirSync.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$work/DirSync.iconset" -o "$app/Resources/DirSync.icns"

if [[ -n "${DIRSYNC_MACOS_KEYCHAIN:-}" ]]; then
  codesign --force --keychain "$DIRSYNC_MACOS_KEYCHAIN" --sign "${MACOS_SIGN_IDENTITY:?Missing signing identity}" \
    --timestamp --options runtime "$volume/DirSync.app"
else
  codesign --force --sign - "$volume/DirSync.app"
fi
codesign --verify --strict "$volume/DirSync.app"
ln -s /Applications "$volume/Applications"
output="dist/DirSync_${version}_macos_${arch}.dmg"
hdiutil create -ov -volname DirSync -fs HFS+ -format UDZO -srcfolder "$volume" "$output"
hdiutil verify "$output"
