# CastUI multi-architecture distribution

This document describes package source and qualification policy. The frozen
Phase V source candidate is
`8d63366353c880df841578a20cada861aac1654a`; four Termux packages built with
the owner-provided NDK r29 and the existing Arch x86_64 package now share this
source. Termux candidate install and Runtime qualification remain pending, so
the artifact set is not a fully qualified or stable release. Historical
Termux packages and their Runtime evidence from `1160974d` remain separate.
Exact hashes and provenance are in `docs/RELEASE_CANDIDATE.md`. The canonical
repository remains private.

## Frozen candidate status after Phase VII packaging

- Candidate source: `8d63366353c880df841578a20cada861aac1654a`.
- Go 1.27.5: full regression suite, vet, build and the six CI-selected race
  packages passed under TCR's default 3 GiB cap and protected 1 GiB reserve.
- Arch x86_64: main/debug packages built under TCR; source SHA, package
  metadata, ELF architecture, version, checksums and isolated install/removal
  are verified. See `dist/qualified/8d63366-tcr/`.
- Termux aarch64, ARMv7, i686 and x86_64: source-matched packages are preserved
  under `dist/qualified/8d63366-ndk29-tcr/`; sidecars, control metadata,
  payload paths/modes, embedded source prefix and Android ELF/API metadata
  were checked. No candidate package installation or Runtime execution was
  performed.
- The five package artifacts now originate from the same frozen source SHA,
  but the candidate is not fully runtime-qualified and must not be published
  as a completed release. Historical `1160974d` packages and Runtime results
  remain separate.

## Toolchain and target mapping

`go.mod` declares Go 1.24 as the minimum module language/toolchain version. CI
pins Go 1.27.5. The Phase VII candidate Termux binaries report Go 1.27.5,
`CGO_ENABLED=1`, and Android API 24. They were built with the owner-provided
NDK `29.0.14206865` (r29), selected through the existing `ANDROID_NDK_HOME`
override in `packaging/termux/android-toolchain.sh`. Hosted provisioning in
`scripts/ensure-android-ndk.sh` remains pinned to `27.2.12479018` (r27c) for a
deterministic CI SDK; no documented Go/ABI incompatibility requires r27c.
The build source was not changed and no additional NDK was installed. The
executable's required shared libraries are
`libc.so`, `libdl.so` and `liblog.so`; it has no Linux desktop ABI dependency.
The build does not use a hardcoded host home/config path.

| Termux package architecture | Android ABI | Go target | Build settings |
|---|---|---|---|
| `aarch64` | `arm64-v8a` | `android/arm64` | `CGO_ENABLED=1`, NDK API 24 |
| `arm` | `armeabi-v7a` | `android/arm` | `CGO_ENABLED=1`, `GOARM=7`, NDK API 24 |
| `i686` | `x86` | `android/386` | `CGO_ENABLED=1`, NDK API 24 |
| `x86_64` | `x86_64` | `android/amd64` | `CGO_ENABLED=1`, NDK API 24 |

The candidate ELF files were statically inspected for Android API 24, ABI and
Bionic interpreter, but were not installed or run in Termux Runtime. Historical
`1160974d` packages have separate four-architecture Termux Runtime evidence.
Neither result is an APK, Android framework, physical-device, or interactive
Termux-application qualification for the candidate.

## Termux `.deb`

`packaging/termux/build.sh` produces native `.deb` files with Termux's package
architecture names. The payload is installed under
`/data/data/com.termux/files/usr/bin` and its documentation under that prefix's
`share/doc/castui`. There are no maintainer scripts, service changes, network
scans or destructive install hooks. No user configuration is package-owned;
uninstall removes package payload while leaving the user's configuration and
credentials untouched. Private parent directories in the `/data/data` payload
are mode `0700`; the executable remains `0755`, and documentation is `0644`.

The executable has no mandatory external runtime dependencies. Optional
`ffmpeg`, `yt-dlp` and `android-tools` integrations are suggested by package
metadata. Android `PlatformBackend` still returns `ErrBackendUnavailable`.
The development branch contains the optional signer/certificate contract and
now journals only device IDs requiring credential deletion under the private
user config directory; markers contain no keys or pairing secrets and do not
replace secure storage. No Android/Termux provider or consent UI is wired, and
Termux Keystore still needs supported certificate provisioning, a consent
bridge and four-ABI qualification. The cleanup implementation is not part of
the frozen release candidate.

The version is a matching `vMAJOR.MINOR.PATCH` tag when available. Otherwise,
`packaging/version.sh` derives a deterministic `0.0.0.rYYYYMMDD.g<commit>` from
the source commit's timestamp and SHA. This supplies reproducible package
metadata without pretending that an untagged commit is a stable product
release. Invocations:

```sh
bash packaging/version.sh [COMMIT]
bash packaging/termux/build.sh aarch64
bash packaging/termux/build.sh arm
bash packaging/termux/build.sh i686
bash packaging/termux/build.sh x86_64
```

The script requires `dpkg-deb`; each package is validated for package name,
version, architecture, private prefix and executable mode/path before it is
reported. The workflow uploads a SHA-256 sidecar with each package. It refuses
to overwrite a package with the same output filename and refuses to package a
dirty source tree; use a clean, committed revision so package versions and
payload correspond to the same source.

The candidate `.deb` set is preserved under
`dist/qualified/8d63366-ndk29-tcr/`; package metadata, contents, checksums and
Android ELF targets are recorded in `docs/RELEASE_CANDIDATE.md`. The isolated
`dpkg-deb 1.23.12` came from the previously signature-verified Arch package and
was not installed on the host. `x86_64` is a Termux architecture label that
causes a standard Debian architecture-name warning; candidate Termux Runtime
installation has not been tested. The r27 CI provisioning script remains
pinned, while the local package artifacts report NDK r29 from the explicit
environment override.

Install a downloaded package with `dpkg -i ./castui_VERSION_ARCH.deb`; remove
the application package with `apt remove castui`. No package removal script
deletes user-owned configuration or credentials.

## Arch Linux x86_64

`packaging/arch/PKGBUILD` builds a native x86_64 package from the exact full
source commit supplied by CI. It installs the binary in `/usr/bin`, documents
under `/usr/share/doc/castui`, and the MIT license under
`/usr/share/licenses/castui`. Go and Git are build dependencies; the Go binary
has no mandatory dynamic runtime dependencies. Optional `ffmpeg`, `yt-dlp`,
`libsecret`, `glib2` and `android-tools` provide optional probing, URL
resolution, Linux credential helpers and ADB integration.

The package is not in the official Arch repositories or AUR. The workflow
builds an x86_64 artifact from a pinned Arch `base-devel` container digest,
while Arch's rolling package repositories remain an external build-time
input. Package publication is not configured.

The Phase V candidate's current main/debug artifacts were built locally from
full source SHA `8d63366353c880df841578a20cada861aac1654a` under the default TCR
policy. Their hashes, `.PKGINFO`/`.BUILDINFO` data and isolated pacman install,
CLI/config smoke and removal evidence are recorded in
`docs/RELEASE_CANDIDATE.md`. This is not a hosted workflow result; the package
is unsigned and was not installed on the primary system.

CI sets `CASTUI_SOURCE_URL` to a `file://` URL for the exact checked-out Git
repository. This avoids an unauthenticated GitHub fetch and works while the
canonical repository is private; standalone builds default to the public
repository URL.

For a local build from a clean committed revision (including a private local
checkout), export
`CASTUI_SOURCE_COMMIT`, `CASTUI_PACKAGE_VERSION` and `SOURCE_DATE_EPOCH` (the
commit timestamp) before running `makepkg` in `packaging/arch`; this builds
without installing the package. The hosted workflow derives all three from its
checked-out commit and includes a checksum sidecar with the package artifact.
From the repository root:

```sh
cd packaging/arch
export CASTUI_SOURCE_COMMIT="$(git -C ../.. rev-parse HEAD)"
export CASTUI_PACKAGE_VERSION="$(bash ../version.sh "$CASTUI_SOURCE_COMMIT")"
export SOURCE_DATE_EPOCH="$(git -C ../.. show -s --format=%ct "$CASTUI_SOURCE_COMMIT")"
export CASTUI_SOURCE_URL="file://$(git -C ../.. rev-parse --show-toplevel)"
makepkg --cleanbuild --noconfirm
```

Remove an installed package with `pacman -Rns castui`; user configuration is
not package-owned and is retained.

## Hosted build artifacts and Runtime qualification

At source SHA `1160974d53b3f542aae5bd19da6ca2a27f94c377`, CI run
`52256051483` passed the Linux build/smoke, `go vet`, full Go tests, protocol
fixtures and selected race tests. This includes the TUI remote-target chooser
tests. The tested TUI is not exercised by the Termux Runtime workflow.

Package run `52256051489` produced four actual Termux `.deb` artifacts and
SHA-256 sidecars. Package metadata, executable location/mode, Android ELF
machine, API 24 interpreter and required Bionic libraries were checked; the
sidecar checksums verified. The four package files and original sidecars are
preserved under `dist/qualified/1160974d`; local archive inspection confirms
their version, architecture and embedded build identifier. The Arch job failed
before package construction because it attempted to fetch the private source
over HTTPS. The recipe and CI now accept an exact local Git source URL in
commit `d7c6a1ce3fcb0b1917d2906e23cc2241c9f8acb3`. The workspace contains the
local main/debug package outputs, and a fresh main/debug pair was produced
under the default TCR policy from the exact d7 source. Package metadata, recipe
hash, source commit, ELF architecture, binary version string and checksums are
recorded under `dist/qualified/d7c6a1ce-tcr` and in
`docs/RELEASE_CANDIDATE.md`; the original outputs under
`dist/qualified/d7c6a1ce` remain unchanged. The TCR build is not a hosted runner
result, package installation or Runtime qualification. The d7 package
workflow `52258648431` was blocked before any step by the account spending
gate; no workflow was re-dispatched.

Termux Runtime run `52256051485` passed install, version, help, config
initialization, headless terminal detection, Cast/Roku/DLNA/credential fixture
tests, package removal and preservation of user configuration for all four
architectures. The actual doctor backends were: aarch64 and ARMv7
`proot+qemu`; i686 and x86_64 `proot`. The x86_64 doctor reports that
unprivileged user namespaces are unavailable, but the PRoot path completed.
This verifies Runtime rootfs execution, not native Android hardware or an
interactive Termux application.

The repository is currently private while GitHub Support reviews detached
historical attribution metadata. The Actions artifacts are not publicly
downloadable; the four recovered Termux packages and sidecars are retained in
the private repository tree and described by `docs/RELEASE_CANDIDATE.md`.
These workflows do not perform physical discovery, pairing, playback or
remote-control operations, and they do not create a release or publish packages
to a third-party repository.

CI `52258648359` and Runtime `52258648343` for d7 were blocked before any job
step with the same account payment/spending-limit annotation. There are no
hosted d7 test results or artifacts; the separately built local Arch packages
do not change that status. Do not retry until the owner resolves the billing
gate; no billing setting was changed.

## References

- [Go downloads and supported toolchains](https://go.dev/dl/)
- [Go command build documentation](https://pkg.go.dev/cmd/go)
- [Termux package builder](https://github.com/termux/termux-create-package)
- [Termux Runtime source](https://github.com/Leonisaurov/proot-termux)
- [Arch Linux PKGBUILD documentation](https://wiki.archlinux.org/title/PKGBUILD)