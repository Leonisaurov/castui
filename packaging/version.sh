#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

requested_commit="${1:-$(git rev-parse --verify HEAD)}"
commit="$(git rev-parse --verify "${requested_commit}^{commit}")"
version="${CASTUI_VERSION:-}"

if [[ -z "$version" ]]; then
	tag="$(git describe --exact-match --tags "$commit" 2>/dev/null || true)"
	if [[ "$tag" =~ ^v?([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
		version="${BASH_REMATCH[1]}"
	else
		epoch="$(git show -s --format=%ct "$commit")"
		commit_date="$(date -u -d "@$epoch" +%Y%m%d)"
		version="0.0.0.r${commit_date}.g${commit:0:12}"
	fi
fi

if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && ! "$version" =~ ^0\.0\.0\.r[0-9]{8}\.g[0-9a-f]{12}$ ]]; then
	printf 'invalid package version: %s\n' "$version" >&2
	exit 2
fi

printf '%s\n' "$version"