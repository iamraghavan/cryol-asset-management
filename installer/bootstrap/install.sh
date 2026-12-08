#!/bin/sh
set -eu
url= sha256= config=
while [ "$#" -gt 0 ]; do
 case "$1" in
  --url) url=$2; shift 2 ;;
  --sha256) sha256=$2; shift 2 ;;
  --config) config=$2; shift 2 ;;
  *) echo 'Usage: install.sh --url HTTPS_RELEASE_TAR_GZ --sha256 PUBLISHED_SHA256 --config CONFIG_JSON' >&2; exit 2 ;;
 esac
done
case "$url" in https://*) ;; *) echo 'An HTTPS release URL is required.' >&2; exit 2 ;; esac
case "$sha256" in *[!0-9a-fA-F]*|'') echo 'A published SHA-256 checksum is required.' >&2; exit 2 ;; esac
[ "${#sha256}" -eq 64 ] && [ -f "$config" ]
config=$(cd "$(dirname "$config")" && pwd)/$(basename "$config")
temp=$(mktemp -d "${TMPDIR:-/tmp}/cryol-setup.XXXXXXXX")
trap 'rm -rf "$temp"' EXIT HUP INT TERM
curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' "$url" -o "$temp/release.tar.gz"
if command -v sha256sum >/dev/null 2>&1; then actual=$(sha256sum "$temp/release.tar.gz" | cut -d ' ' -f 1); else actual=$(shasum -a 256 "$temp/release.tar.gz" | cut -d ' ' -f 1); fi
[ "$(printf %s "$sha256" | tr A-F a-f)" = "$actual" ] || { echo 'Release checksum mismatch.' >&2; exit 1; }
tar -tzf "$temp/release.tar.gz" | while IFS= read -r file; do case "$file" in /*|../*|*/../*) exit 1 ;; esac; done
mkdir "$temp/release"
tar -xzf "$temp/release.tar.gz" -C "$temp/release"
"$temp/release/engine/cryol-setup" apply "$config" --silent --package "$temp/release/payload"
