#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"

if [[ -n "$(git -C "$repo_root" status --porcelain --untracked-files=all)" ]]; then
	printf 'refusing to package a dirty source tree; use a clean, committed revision\n' >&2
	exit 2
fi

if (( $# < 1 || $# > 4 )); then
	printf 'usage: bash packaging/termux/build.sh ARCH [VERSION [COMMIT [OUTPUT_DIR]]]\n' >&2
	exit 2
fi

termux_arch="$1"
case "$termux_arch" in
	armv7) termux_arch=arm ;;
	aarch64|arm|i686|x86_64) ;;
	*) printf 'unsupported Termux architecture: %s\n' "$termux_arch" >&2; exit 2 ;;
esac

commit="${3:-$(git -C "$repo_root" rev-parse --verify HEAD)}"
version="${2:-$(bash "$repo_root/packaging/version.sh" "$commit")}"
version="$(CASTUI_VERSION="$version" bash "$repo_root/packaging/version.sh" "$commit")"
output_dir="${4:-$repo_root/dist/termux/$termux_arch}"

if ! command -v dpkg-deb >/dev/null 2>&1; then
	printf 'dpkg-deb is required to create Termux .deb packages\n' >&2
	exit 127
fi

commit="$(git -C "$repo_root" rev-parse --verify "${commit}^{commit}")"
short_commit="${commit:0:12}"
export SOURCE_DATE_EPOCH="$(git -C "$repo_root" show -s --format=%ct "$commit")"
if [[ -n "${TMPDIR:-}" ]]; then
	stage="$(mktemp -d "${TMPDIR%/}/castui-termux.XXXXXX")"
else
	stage="$(mktemp -d)"
fi
trap 'rm -rf -- "$stage"' EXIT

prefix="$stage/data/data/com.termux/files/usr"
docdir="$prefix/share/doc/castui"
mkdir -p "$prefix/bin" "$docdir" "$stage/DEBIAN" "$output_dir"

(
	cd "$repo_root"
	. "$repo_root/packaging/termux/android-toolchain.sh"
	castui_configure_android_toolchain "$termux_arch"
	go build -trimpath -buildvcs=false \
		-ldflags "-s -w -X main.version=$version -X main.commit=$short_commit" \
		-o "$prefix/bin/castui" ./cmd/castui
)
install -m 0644 "$repo_root/README.md" "$docdir/README.md"
install -m 0644 "$repo_root/LICENSE" "$docdir/LICENSE"
chmod 0700 \
	"$stage/data" \
	"$stage/data/data" \
	"$stage/data/data/com.termux" \
	"$stage/data/data/com.termux/files" \
	"$prefix" "$prefix/bin" "$prefix/share" "$prefix/share/doc" "$docdir"

cat >"$stage/DEBIAN/control" <<EOF
Package: castui
Version: $version
Section: net
Priority: optional
Architecture: $termux_arch
Maintainer: CastUI contributors
Homepage: https://github.com/Leonisaurov/castui
Suggests: ffmpeg, yt-dlp, android-tools
Description: Terminal multimedia streaming and television remote control
 CastUI streams local media to Google Cast, Roku and UPnP AV receivers and
 provides independent television remote-control sessions.
EOF

deb="$output_dir/castui_${version}_${termux_arch}.deb"
if [[ -e "$deb" ]]; then
	printf 'refusing to overwrite existing package: %s\n' "$deb" >&2
	exit 1
fi
dpkg-deb --build --root-owner-group "$stage" "$deb" >/dev/null

[[ "$(dpkg-deb -f "$deb" Package)" == castui ]]
[[ "$(dpkg-deb -f "$deb" Version)" == "$version" ]]
[[ "$(dpkg-deb -f "$deb" Architecture)" == "$termux_arch" ]]
dpkg-deb --contents "$deb" | awk '
	$1 == "-rwxr-xr-x" && $NF == "./data/data/com.termux/files/usr/bin/castui" { found_binary = 1 }
	{ path = $NF; sub(/\/$/, "", path) }
	$1 == "drwx------" && path == "./data/data/com.termux/files/usr/bin" { found_prefix = 1 }
	END { exit !(found_binary && found_prefix) }
'

printf '%s\n' "$deb"