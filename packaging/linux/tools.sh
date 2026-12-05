#!/usr/bin/env bash
set -euo pipefail
tools="$(cd "$1" && pwd)"
download() {
  local url=$1 name=$2 hash=$3
  curl --fail --location --retry 3 --silent --show-error "$url" -o "$tools/$name"
  (cd "$tools" && printf '%s  %s\n' "$hash" "$name" | sha256sum --check)
}
download https://github.com/goreleaser/nfpm/releases/download/v2.49.0/nfpm_2.49.0_Linux_x86_64.tar.gz \
  nfpm.tar.gz 2afaa5ffb5e3493402e31e7c67a5a1fb42133e3f66fc315ca0051934125561c7
download https://github.com/AppImage/appimagetool/releases/download/1.9.1/appimagetool-x86_64.AppImage \
  appimagetool ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0
download https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-x86_64 \
  runtime-x86_64 2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
download https://raw.githubusercontent.com/AppImage/type2-runtime/20251108/LICENSE \
  runtime-license.txt aa154fc9070614bbe7921f89db11efd1dba7a1f3a41685958110e2230f9c0ca1
tar -xzf "$tools/nfpm.tar.gz" -C "$tools" nfpm
chmod +x "$tools/appimagetool"
