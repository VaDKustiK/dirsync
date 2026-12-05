#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
: "${MACOS_CERTIFICATE:?Missing MACOS_CERTIFICATE}"
: "${MACOS_CERTIFICATE_PASSWORD:?Missing MACOS_CERTIFICATE_PASSWORD}"
: "${MACOS_SIGN_IDENTITY:?Missing MACOS_SIGN_IDENTITY}"
: "${APPLE_ID:?Missing APPLE_ID}"
: "${APPLE_TEAM_ID:?Missing APPLE_TEAM_ID}"
: "${APPLE_APP_PASSWORD:?Missing APPLE_APP_PASSWORD}"
[[ "$MACOS_SIGN_IDENTITY" == "Developer ID Application: "* ]] || { echo "A Developer ID Application identity is required." >&2; exit 1; }

work="$(mktemp -d)"
keychain="$work/dirsync.keychain-db"
trap 'security delete-keychain "$keychain" >/dev/null 2>&1 || true; rm -r -- "$work"' EXIT
password="$(openssl rand -hex 32)"
printf '%s' "$MACOS_CERTIFICATE" | base64 -D > "$work/cert.p12"
security create-keychain -p "$password" "$keychain"
security set-keychain-settings -lut 5400 "$keychain"
security unlock-keychain -p "$password" "$keychain"
security import "$work/cert.p12" -k "$keychain" -P "$MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" >/dev/null
rm -- "$work/cert.p12"

DIRSYNC_MACOS_KEYCHAIN="$keychain" bash packaging/macos/package.sh
images=(dist/*.dmg)
[[ ${#images[@]} == 1 && -f "${images[0]}" ]] || { echo "Expected one disk image." >&2; exit 1; }
image="${images[0]}"
codesign --keychain "$keychain" --sign "$MACOS_SIGN_IDENTITY" --timestamp "$image"
# The machine-readable status prevents a rejected submission from continuing.
xcrun notarytool submit "$image" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" \
  --password "$APPLE_APP_PASSWORD" --wait --timeout 25m --output-format json > "$work/notary.json"
status="$(plutil -extract status raw -o - "$work/notary.json")"
[[ "$status" == Accepted ]] || { echo "Notarization result: $status" >&2; exit 1; }
xcrun stapler staple "$image"
xcrun stapler validate "$image"
codesign --verify --strict "$image"
hdiutil verify "$image"
