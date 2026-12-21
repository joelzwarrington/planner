#!/bin/sh
# Installs planner from its latest release on GitHub.
#
#   curl -fsSL https://planner.example.com/install.sh | sh
#
# PLANNER_INSTALL_DIR is where it goes, ~/.local/bin unless it's set.
# PLANNER_VERSION is a release to install instead of the latest, such as v1.2.0.
set -eu

repo="joelzwarrington/planner"
dir="${PLANNER_INSTALL_DIR:-$HOME/.local/bin}"

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "there's no planner for $(uname -s), install it with: go install joelw.dev/planner/cmd/planner@latest" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "there's no planner for $(uname -m), install it with: go install joelw.dev/planner/cmd/planner@latest" ;;
esac

if [ -n "${PLANNER_VERSION:-}" ]; then
	url="https://github.com/$repo/releases/download/$PLANNER_VERSION"
else
	url="https://github.com/$repo/releases/latest/download"
fi
archive="planner_${os}_${arch}.tar.gz"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $archive"
curl -fsSL -o "$tmp/$archive" "$url/$archive" || fail "couldn't download $url/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$url/checksums.txt" || fail "couldn't download $url/checksums.txt"

want="$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")"
[ -n "$want" ] || fail "checksums.txt doesn't have $archive"
if command -v sha256sum >/dev/null 2>&1; then
	got="$(sha256sum "$tmp/$archive" | awk '{ print $1 }')"
else
	got="$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')"
fi
[ "$got" = "$want" ] || fail "$archive doesn't match its checksum"

tar -xzf "$tmp/$archive" -C "$tmp" planner
mkdir -p "$dir"
mv "$tmp/planner" "$dir/planner"
chmod 755 "$dir/planner"
echo "Installed planner in $dir"

case ":$PATH:" in
*":$dir:"*) ;;
*) echo "Add $dir to your PATH to run it" ;;
esac
