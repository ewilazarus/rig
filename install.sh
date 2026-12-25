#!/bin/sh
# Installs the latest rig on Linux or macOS:
#   curl -fsSL https://raw.githubusercontent.com/ewilazarus/rig/main/install.sh | sh
# It goes in ~/.local/bin; set RIG_INSTALL_DIR to choose another folder.
set -eu

releases=https://github.com/ewilazarus/rig/releases/latest

fail() {
	echo "rig: $*" >&2
	exit 1
}

download() {
	curl -fsSL -o "$tmp/$1" "$releases/download/$1" || fail "could not download $1"
}

sha256() {
	if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1
}

# Everything runs from main, on the last line, so that a download cut short
# does nothing.
main() {
	case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=macos ;;
	*) fail "this script is for Linux and macOS; on Windows, use install.ps1 from PowerShell" ;;
	esac
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "there is no download for $(uname -m) processors; build it with Go instead" ;;
	esac
	archive="rig_${os}_${arch}.tar.gz"
	dir="${RIG_INSTALL_DIR:-$HOME/.local/bin}"

	if [ -e "$dir/rig" ]; then
		case "$("$dir/rig" --version 2>/dev/null </dev/null || true)" in
		"rig "*) ;;
		*) fail "$dir/rig is a different program; set RIG_INSTALL_DIR to install somewhere else" ;;
		esac
	fi

	tmp="$(mktemp -d)"
	new=
	trap 'rm -rf "$tmp" ${new:+"$new"}' EXIT
	trap 'exit 1' HUP INT TERM

	download "$archive"
	download checksums.txt
	want="$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp/checksums.txt")"
	if [ -z "$want" ] || [ "$(sha256 "$tmp/$archive")" != "$want" ]; then
		fail "the checksum of $archive is wrong; nothing was installed"
	fi

	tar -xzf "$tmp/$archive" -C "$tmp" rig
	mkdir -p "$dir"
	new="$dir/.rig.$$"
	cp "$tmp/rig" "$new"
	chmod 755 "$new"
	mv -f "$new" "$dir/rig"

	echo "installed $("$dir/rig" --version </dev/null) in $dir"
	case ":$PATH:" in
	*":$dir:"*) ;;
	*) echo "$dir is not on your PATH; add it to run rig by name" ;;
	esac
}

main
