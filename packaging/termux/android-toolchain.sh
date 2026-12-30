#!/usr/bin/env bash

castui_configure_android_toolchain() {
	local termux_arch="${1:-}"
	local goarch goarm target api=24 ndk_home toolchain cc sdk_root

	case "$termux_arch" in
		aarch64) goarch=arm64; goarm=; target=aarch64-linux-android ;;
		arm) goarch=arm; goarm=7; target=armv7a-linux-androideabi ;;
		i686) goarch=386; goarm=; target=i686-linux-android ;;
		x86_64) goarch=amd64; goarm=; target=x86_64-linux-android ;;
		*) printf 'unsupported Termux Android architecture: %s\n' "$termux_arch" >&2; return 2 ;;
	esac

	ndk_home="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-${ANDROID_NDK_LATEST_HOME:-}}}"
	if [[ -z "$ndk_home" ]]; then
		sdk_root="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}"
		if [[ -n "$sdk_root" ]]; then
			ndk_home="$sdk_root/ndk/27.2.12479018"
		fi
	fi
	if [[ -z "$ndk_home" ]]; then
		printf 'Android NDK 27.2.12479018 is required for Termux target %s\n' "$termux_arch" >&2
		return 1
	fi

	toolchain="$ndk_home/toolchains/llvm/prebuilt/linux-x86_64/bin"
	cc="$toolchain/${target}${api}-clang"
	if [[ ! -x "$cc" ]]; then
		printf 'Android NDK compiler is missing for %s API %s: %s\n' "$termux_arch" "$api" "$cc" >&2
		return 1
	fi

	export CGO_ENABLED=1 GOOS=android GOARCH="$goarch" CC="$cc"
	unset GOARM
	if [[ -n "$goarm" ]]; then
		export GOARM="$goarm"
	fi
}