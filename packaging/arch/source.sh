#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
version="$(node packaging/version.mjs)"
mkdir -p dist
work="$(mktemp -d "$PWD/dist/.arch.XXXXXX")"
trap 'rm -r -- "$work"' EXIT
git archive --format=tar.gz -o "$work/dirsync-source.tar.gz" HEAD \
  go.mod go.sum main.go LICENSE package.json package-lock.json src ui packaging/linux/app.dirsync.desktop.desktop
hash="$(sha256sum "$work/dirsync-source.tar.gz" | cut -d ' ' -f 1)"
sed -e "s/@VERSION@/$version/" -e "s/@SHA256@/$hash/" packaging/arch/PKGBUILD.in > "$work/PKGBUILD"
tar -czf "dist/dirsync-${version}-arch-source.tar.gz" -C "$work" PKGBUILD dirsync-source.tar.gz
