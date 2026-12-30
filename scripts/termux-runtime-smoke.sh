#!/usr/bin/env bash
set -euo pipefail

if (( $# != 2 )); then
	printf 'usage: bash scripts/termux-runtime-smoke.sh RUNTIME_REPO ARCH\n' >&2
	exit 2
fi

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
runtime_root="$(cd -- "$1" && pwd)"
arch="$2"
runtime_cli="$runtime_root/termux-runtime/termux"

# This public, synthetic certificate is embedded into test binaries only.
# Check the source fixture before cross-compiling so Runtime failures cannot
# be confused with a missing or altered qualification asset.
fixture="$repo_root/internal/remote/credential/testdata/test-client-cert.pem"
test -s "$fixture"
printf '%s  %s\n' '9c423be4e3c580f2adaaadcc5b01f751c469691a02b6d9cc1fae2eb831a9e3f3' "$fixture" | sha256sum --check

: "${TERMUX_RUNTIME_STORE:?Set an isolated TERMUX_RUNTIME_STORE under the hosted runner temp directory}"
: "${TMPDIR:?Set TMPDIR under the hosted runner temp directory}"

case "$arch" in
	x86_64) termux_arch=x86_64 ;;
	aarch64) termux_arch=aarch64 ;;
	armv7) termux_arch=arm ;;
	i686) termux_arch=i686 ;;
	*) printf 'unsupported Termux Runtime architecture: %s\n' "$arch" >&2; exit 2 ;;
esac

bounded() {
	local seconds="$1"
	shift
	timeout --signal=TERM --kill-after=5s "${seconds}s" "$@"
}

version="$(bash "$repo_root/packaging/version.sh")"
commit="$(git -C "$repo_root" rev-parse --verify HEAD)"
package="$(bash "$repo_root/packaging/termux/build.sh" \
	"$termux_arch" "$version" "$commit" "$repo_root/dist/termux/$termux_arch")"

test_dir="$repo_root/dist/runtime-tests/$arch"
mkdir -p "$test_dir"

declare -A test_packages=(
	[cast]=./internal/cast
	[roku]=./internal/roku
	[dlna]=./internal/dlna
	[credential]=./internal/remote/credential
)
for package_name in cast roku dlna credential; do
	(
		cd "$repo_root"
		. "$repo_root/packaging/termux/android-toolchain.sh"
		castui_configure_android_toolchain "$termux_arch"
		bounded 300 go test -c -o "$test_dir/$package_name.test" "${test_packages[$package_name]}"
	)
done

bounded 1200 bash "$runtime_cli" setup --arch "$arch"
bounded 90 bash "$runtime_cli" doctor --arch "$arch" --json

install_started=0
cleanup() {
	local status=$?
	trap - EXIT
	if (( install_started )); then
		bounded 180 bash "$runtime_cli" apt --arch "$arch" remove -y castui || status=1
	fi
	exit "$status"
}
trap cleanup EXIT

install_started=1
bounded 240 bash "$runtime_cli" install --arch "$arch" "$package"

version_output="$(bounded 60 bash "$runtime_cli" run --arch "$arch" -- castui --version)"
expected_version="CastUI $version (commit ${commit:0:12})"
if [[ "$version_output" != "$expected_version" ]]; then
	printf 'version response = %s, want %s\n' "$version_output" "$expected_version" >&2
	exit 1
fi
bounded 60 bash "$runtime_cli" run --arch "$arch" -- castui --help >/dev/null 2>&1

terminal_output="$(bounded 60 bash "$runtime_cli" run --arch "$arch" -- \
	env TERM_PROGRAM=kitty TERM=xterm-kitty castui --terminal-info)"
[[ "$terminal_output" == image_backend=none* ]]

bounded 60 bash "$runtime_cli" run --arch "$arch" -- \
	sh -c 'castui --init-config >/dev/null && test -s "$HOME/.config/castui/state.json" && test "$(stat -c %a "$HOME/.config/castui/state.json")" = 600'

guest_workspace=/host
for package_name in cast roku dlna credential; do
	guest_test="$guest_workspace/dist/runtime-tests/$arch/$package_name.test"
	bounded 180 bash "$runtime_cli" run --arch "$arch" -- \
		"$guest_test" -test.timeout=120s
done

bounded 180 bash "$runtime_cli" apt --arch "$arch" remove -y castui
install_started=0
bounded 60 bash "$runtime_cli" run --arch "$arch" -- \
	sh -c 'if command -v castui >/dev/null 2>&1; then exit 1; fi; test -s "$HOME/.config/castui/state.json"'

printf 'Termux Runtime package smoke passed: arch=%s package=%s\n' "$arch" "$package"
