#!/usr/bin/env bash
set -euo pipefail

ndk_version=27.2.12479018
api=24
ndk_home="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
ndk_home="${ndk_home%/}"
if [[ "${ndk_home##*/}" != "$ndk_version" ]]; then
	sdk_root="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}"
	if [[ -z "$sdk_root" ]]; then
		printf 'ANDROID_SDK_ROOT or ANDROID_HOME is required to provision the Android NDK\n' >&2
		exit 1
	fi
	ndk_home="$sdk_root/ndk/$ndk_version"
fi

toolchain="$ndk_home/toolchains/llvm/prebuilt/linux-x86_64/bin"
targets=(aarch64-linux-android armv7a-linux-androideabi i686-linux-android x86_64-linux-android)
needs_install=0
for target in "${targets[@]}"; do
	if [[ ! -x "$toolchain/${target}${api}-clang" ]]; then
		needs_install=1
	fi
done

if (( needs_install )); then
	sdk_root="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}"
	if [[ -z "$sdk_root" ]]; then
		printf 'Android SDK root is required to install Android NDK %s\n' "$ndk_version" >&2
		exit 1
	fi
	sdkmanager="$sdk_root/cmdline-tools/latest/bin/sdkmanager"
	if [[ ! -x "$sdkmanager" ]]; then
		sdkmanager="$(command -v sdkmanager || true)"
	fi
	if [[ -z "$sdkmanager" || ! -x "$sdkmanager" ]]; then
		printf 'sdkmanager is required to install Android NDK %s\n' "$ndk_version" >&2
		exit 1
	fi

	set +o pipefail
	if yes | "$sdkmanager" --licenses >/dev/null; then
		:
	else
		status=$?
		set -o pipefail
		exit "$status"
	fi
	set -o pipefail
	"$sdkmanager" --install "ndk;$ndk_version"
fi

actual_version="$(awk -F= '/^Pkg.Revision/ {gsub(/[[:space:]]/, "", $2); print $2; exit}' "$ndk_home/source.properties")"
if [[ "$actual_version" != "$ndk_version" ]]; then
	printf 'Android NDK version mismatch: found %s, expected %s\n' "$actual_version" "$ndk_version" >&2
	exit 1
fi
for target in "${targets[@]}"; do
	if [[ ! -x "$toolchain/${target}${api}-clang" ]]; then
		printf 'Android NDK compiler is missing: %s\n' "$toolchain/${target}${api}-clang" >&2
		exit 1
	fi
done

: "${GITHUB_ENV:?This script must run in GitHub Actions}"
echo "ANDROID_NDK_HOME=$ndk_home" >> "$GITHUB_ENV"
printf 'Android NDK %s ready for API %s on all four Termux architectures\n' "$actual_version" "$api"