#!/bin/sh
# Installs asyno.
#
# Download the latest release (no Go needed):
#   curl -fsSL https://raw.githubusercontent.com/ctamakloe/asyno/main/scripts/install.sh | sh
#
# From a checkout, build from source instead:
#   scripts/install.sh
#
# Options, set as environment variables:
#   PREFIX=$HOME/.local   install to ~/.local/bin instead of /usr/local/bin (no sudo)
#   ASYNO_VERSION=0.1.0   download this release instead of the latest
#   ASYNO_FROM_SOURCE=0   download a release even when run from a checkout
#
# Everything runs inside main, so a download cut off halfway runs nothing.
set -eu

repo_url="${ASYNO_REPO_URL:-https://github.com/ctamakloe/asyno}"

fail() {
	echo "asyno: $*" >&2
	exit 1
}

# The checkout this script lives in, if it was run from one (not piped from curl).
checkout() {
	[ -f "$0" ] || return 1
	dir=$(cd "$(dirname "$0")/.." && pwd)
	[ -f "$dir/cmd/asyno/main.go" ] || return 1
	echo "$dir"
}

build_from_source() {
	src=$1
	if ! command -v go >/dev/null 2>&1; then
		echo "asyno: Go is not on your PATH." >&2
		if [ -x /opt/homebrew/bin/go ] || [ -x /usr/local/go/bin/go ]; then
			echo "Go is installed but your shell can't find it. For Homebrew, add this to ~/.zprofile:" >&2
			echo '  eval "$(/opt/homebrew/bin/brew shellenv)"' >&2
		else
			echo "Install Go 1.24 or newer (for example: brew install go), then run this again." >&2
		fi
		exit 1
	fi
	xcode-select -p >/dev/null 2>&1 ||
		fail "the Xcode Command Line Tools are missing. Run: xcode-select --install"

	echo "Building asyno with $(go version | cut -d' ' -f3)…"
	(cd "$src" && go build -o asyno ./cmd/asyno)
	binary="$src/asyno"
}

download_release() {
	version="${ASYNO_VERSION:-}"
	if [ -z "$version" ]; then
		# /releases/latest redirects to /releases/tag/v<version>.
		latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$repo_url/releases/latest") ||
			fail "couldn't find a published release at $repo_url/releases"
		case "$latest" in
		*/tag/v*) version=${latest##*/tag/v} ;;
		*) fail "no release has been published yet. Build from source instead: see $repo_url#install" ;;
		esac
	fi
	version=${version#v}

	tarball="asyno-$version-darwin-universal.tar.gz"
	base="$repo_url/releases/download/v$version"
	echo "Downloading Asyno $version…"
	curl -fsSL -o "$tmp/$tarball" "$base/$tarball" || fail "couldn't download $base/$tarball"
	curl -fsSL -o "$tmp/$tarball.sha256" "$base/$tarball.sha256" ||
		fail "couldn't download the checksum for $tarball"
	(cd "$tmp" && shasum -a 256 -c "$tarball.sha256" >/dev/null) ||
		fail "the download doesn't match its checksum, so nothing was installed"

	tar -xzf "$tmp/$tarball" -C "$tmp" asyno
	binary="$tmp/asyno"
}

main() {
	[ "$(uname -s)" = Darwin ] || fail "Asyno only supports macOS for now."

	bindir="${PREFIX:-/usr/local}/bin"
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT

	if [ "${ASYNO_FROM_SOURCE:-1}" != 0 ] && [ -z "${ASYNO_VERSION:-}" ] && src=$(checkout); then
		build_from_source "$src"
	else
		download_release
	fi

	mkdir -p "$bindir" 2>/dev/null || true
	if [ -w "$bindir" ]; then
		install -m 0755 "$binary" "$bindir/asyno"
	else
		echo "Installing to $bindir needs your password."
		sudo install -d "$bindir"
		sudo install -m 0755 "$binary" "$bindir/asyno"
	fi

	echo "Installed $bindir/asyno ($("$bindir/asyno" version))"
	case ":$PATH:" in
	*":$bindir:"*) ;;
	*) echo "Note: $bindir is not on your PATH, so add it before running asyno." ;;
	esac
	echo "Next: plug in your button and run: asyno devices"
}

main "$@"
