# CastUI distribution recovery manifest

**Status: frozen Phase V source `8d63366353c880df841578a20cada861aac1654a`;
source-identical packages now exist for all five targets, but Termux install
and Runtime qualification remain incomplete. This is not a stable or
publishable release.** The source remains frozen by tag
`rc/phase-v-8d633663`; development changes must not replace it.

## Phase V source candidate

| Target | Candidate package | Source SHA | Build environment | SHA-256 | Qualification |
|---|---|---|---|---|---|
| Termux aarch64 | `dist/qualified/8d63366-ndk29-tcr/castui_0.0.0.r20261228.g8d63366353c8_aarch64.deb` | `8d63366353c880df841578a20cada861aac1654a` | Go 1.27.5, NDK r29/API 24, isolated `dpkg-deb` 1.23.12, TCR-labeled local set | `b6d282a7e5cdb9a62b21616c0417048c1fc6aeacf9aad122369e78f281a34271` | Metadata/payload/ELF/source prefix verified; install and Runtime pending |
| Termux ARMv7 (`arm`) | `dist/qualified/8d63366-ndk29-tcr/castui_0.0.0.r20261228.g8d63366353c8_arm.deb` | `8d63366353c880df841578a20cada861aac1654a` | Go 1.27.5, NDK r29/API 24, isolated `dpkg-deb` 1.23.12, TCR-labeled local set | `d612fb0dac3464b5797e41101f506442c46cf63272bc23d24f841958f911ee21` | Metadata/payload/ELF/source prefix verified; install and Runtime pending |
| Termux i686 | `dist/qualified/8d63366-ndk29-tcr/castui_0.0.0.r20261228.g8d63366353c8_i686.deb` | `8d63366353c880df841578a20cada861aac1654a` | Go 1.27.5, NDK r29/API 24, isolated `dpkg-deb` 1.23.12, TCR-labeled local set | `bcd694fdfe98111645fd3653203a3bb823153ede6fd6c851bac9dfcd0e382680` | Metadata/payload/ELF/source prefix verified; install and Runtime pending |
| Termux x86_64 | `dist/qualified/8d63366-ndk29-tcr/castui_0.0.0.r20261228.g8d63366353c8_x86_64.deb` | `8d63366353c880df841578a20cada861aac1654a` | Go 1.27.5, NDK r29/API 24, isolated `dpkg-deb` 1.23.12, TCR-labeled local set | `92149c23d2631c13f61a292457c59ac2876e42346bc8e320a8b66b798df3c019` | Metadata/payload/ELF/source prefix verified; install and Runtime pending |
| Arch Linux x86_64 main | `dist/qualified/8d63366-tcr/castui-0.0.0.r20261228.g8d63366353c8-1-x86_64.pkg.tar.zst` | `8d63366353c880df841578a20cada861aac1654a` | Local `makepkg`, Go 1.27.5, TCR | `7bae48fc67cab590d91b000d0614dd567207b9cb680f763e341c234b7a2a90c5` | Isolated install/CLI/config/removal verified; no hosted build |

The four Termux artifacts and the Arch main package share the frozen full
source SHA. This is a source-coherent package set, not a fully runtime-qualified
distribution. Historical Termux packages from `1160974d` remain separate.

The main candidate Arch package and optional debug package are preserved outside
Git history under `dist/qualified/8d63366-tcr/`:

| Artifact | Size (bytes) | SHA-256 |
|---|---:|---|
| `castui-0.0.0.r20261228.g8d63366353c8-1-x86_64.pkg.tar.zst` | 4,574,284 | `7bae48fc67cab590d91b000d0614dd567207b9cb680f763e341c234b7a2a90c5` |
| `castui-debug-0.0.0.r20261228.g8d63366353c8-1-x86_64.pkg.tar.zst` | 13,960 | `68f9c141deaefb765368306abf1a10a8fe5e07d67e40969db2439b746d091ffc` |

The sidecar `dist/qualified/8d63366-tcr/castui-arch-x86_64.pkg.tar.zst.sha256`
passes `sha256sum --check`. `makepkg --cleanbuild --noconfirm --nodeps` ran
under TCR's default cgroups v2 profile (`MemoryMax=3G`, `CPUQuota=400%`,
protected 1 GiB reserve; 1,771 MiB available at launch). `makepkg --packagelist`
showed the host's configured `PKGDEST` under the old d7 directory; only the
two newly generated, uniquely versioned `8d63366` files were moved to this
source-specific directory. The old d7 packages were not overwritten. The
build emitted a non-fatal `gdb-add-index` “No debugging symbols” warning.

`.PKGINFO` reports `castui` version
`0.0.0.r20261228.g8d63366353c8-1`, architecture `x86_64`, and no required
runtime dependency; listed integrations are optional. `.BUILDINFO` records Go
1.27.5 and the PKGBUILD checksum. The source checkout used by `makepkg` reports
the exact full candidate SHA. The extracted ELF is 64-bit x86_64 and
`--version` reports the short candidate SHA.

Installation was tested in a fresh temporary `pacman --root` under
`<temporary-directory>/` using `fakeroot`; the owner's system package database was
not changed. A temporary
root-only pacman config disabled signature enforcement because these local
packages are unsigned; this does not assert package signature verification.
The isolated install verified `/usr/bin/castui`, README, distribution docs,
LICENSE, `--version`, `--help`, `--terminal-info`, and `--init-config`; the
created config was mode `0600`. `pacman -Rns castui` removed the package and
left the test user's config intact. No interactive TUI was started, to avoid
any physical discovery or device contact. This is native-host package/runtime
evidence, not hosted CI or physical-device qualification.

Go 1.27.5 passed on the matching pre-commit code tree for candidate `8d63366`:
`tcr -v go test ./... -count=1`, `tcr -v go vet ./...`, `tcr -v go build ./...`,
and CI's selected six-package `go test -race` set (`internal/dlna`,
`internal/tui`, `internal/devicesvc`, `internal/remote/androidtvremote`,
`internal/cast`, `internal/roku`). TCR retained its 3 GiB cap and 1 GiB
reserve. Candidate Termux Runtime evidence remains absent.

## Phase VII Termux package and NDK evidence

All four candidate `.deb` packages are preserved outside Git history under
`dist/qualified/8d63366-ndk29-tcr/`. Their package version is
`0.0.0.r20261228.g8d63366353c8`; the version script reproduces it from the full
candidate SHA, and each binary embeds the matching 12-character source prefix.
The detached candidate worktree is clean at the full SHA and exact tag.

The packages were built with the owner-provided Android NDK
`29.0.14206865` (`r29`), not the `r27c` CI pin. Its Clang is 21.0.0; the four
API-24 wrappers are `aarch64-linux-android24-clang`,
`armv7a-linux-androideabi24-clang`, `i686-linux-android24-clang` and
`x86_64-linux-android24-clang`. Extracted ELF metadata reports Android API 24,
the expected architecture and `/system/bin/linker` or `linker64`; Go build
information reports Go 1.27.5, `GOOS=android`, `CGO_ENABLED=1`, and the
architecture-specific `GOARCH`. `packaging/termux/android-toolchain.sh`
already accepts an explicit `ANDROID_NDK_HOME`; no frozen-source or packaging
configuration change was needed. `scripts/ensure-android-ndk.sh` intentionally
validates the pinned `27.2.12479018` SDK package for hosted CI, but its source
contains no documented r29 incompatibility. No NDK was downloaded or modified.

For every `.deb`, the isolated `dpkg-deb 1.23.12` verified package name,
version, architecture, payload path/modes, optional `Suggests` and SHA-256
sidecar. Payload includes `castui`, `README.md`, and `LICENSE`; there is no
mandatory `Depends` field. `dpkg-deb` warns that Termux's `x86_64` label is not
a standard Debian architecture name; the historical Termux Runtime result
does not substitute for installing these candidate packages.

No candidate package was installed and no Termux Runtime job was re-dispatched.
The local `termux` command is an ADB/SSH bridge to the physical tablet and was
not invoked; this host has no PRoot executable or Android Bionic linker. QEMU
helpers are present but no local emulation was launched. Hosted package/Runtime
jobs remain blocked before runner assignment by the account spending gate.
Keep the five source-coherent packages distinct from Runtime qualification;
do not publish a stable release until the remaining evidence and privacy gate
are resolved. Existing `LICENSE` and `NOTICE` files remain unchanged.

## Historical source and run provenance

- Canonical repository: `Leonisaurov/castui` (private; no public download or
  release is authorized).
- Qualified Termux source commit: `1160974d53b3f542aae5bd19da6ca2a27f94c377`.
- Development branch at the prior distribution-recovery task start:
  `work/product-maturation-distribution`, HEAD
  `c40d429e3b245951f4bc6fea9f47a2756d14625a`. This is not the source for the
  recovered historical packages.
- Package workflow: run `52256051489`, whose `headSha` is the qualified source
  commit. Its four Termux jobs succeeded; its Arch job failed before package
  construction, so the overall workflow conclusion is failure.
- Artifact archives were retained by Actions when recovered. IDs below are the
  run's architecture-specific artifacts. Each `.deb` and its sidecar are
  preserved under `dist/qualified/1160974d/`.
- Verification: each sidecar SHA-256 matches the preserved `.deb`; package
  control metadata reports the expected `castui` version and architecture; the
  embedded build identifier contains `1160974d53b3`. The full source SHA is
  established by the workflow run metadata, not inferred from the 12-character
  binary identifier. CI also validated package payload and Android ELF
  properties.

## Available Termux artifacts

| Target | Preserved package | Size (bytes) | SHA-256 | Actions artifact ID |
|---|---|---:|---|---:|
| Termux aarch64 | `dist/qualified/1160974d/castui-termux-aarch64-0.0.0.r20261228.g1160974d53b3/castui_0.0.0.r20261228.g1160974d53b3_aarch64.deb` | 3,600,708 | `417c9e796271c0b59ec2618bcbe4910ceda836aa8a6c935262809e4403ceb6c6` | `18033334088` |
| Termux ARMv7 (`arm`) | `dist/qualified/1160974d/castui-termux-arm-0.0.0.r20261228.g1160974d53b3/castui_0.0.0.r20261228.g1160974d53b3_arm.deb` | 3,786,570 | `ea021c9f025fa3a606b5a07ae4fc5220e453c240ee0fb85cd125f74a62c0b495` | `18034320857` |
| Termux i686 | `dist/qualified/1160974d/castui-termux-i686-0.0.0.r20261228.g1160974d53b3/castui_0.0.0.r20261228.g1160974d53b3_i686.deb` | 4,130,340 | `a1055ecf730566c8039f2debbeeffd9ceba2edbb6d2e775e29a9a388e960f253` | `18033618405` |
| Termux x86_64 | `dist/qualified/1160974d/castui-termux-x86_64-0.0.0.r20261228.g1160974d53b3/castui_0.0.0.r20261228.g1160974d53b3_x86_64.deb` | 3,964,550 | `a5fb6152a0772b95b493c3f59733f2623ad66ea278b2fd8e05642f0db8219017` | `18033463863` |

The associated `.deb.sha256` sidecars are beside each package. These artifacts
are reproducible evidence of the qualified source, not a signature and not a
claim that the packages are byte-reproducible from a fresh build.

## Earlier Arch Linux x86_64 package (d7 checkpoint)

| Target | Status |
|---|---|
| Arch Linux x86_64 | **Built locally from** `d7c6a1ce3fcb0b1917d2906e23cc2241c9f8acb3` **(not from current HEAD).** |

The host-native Arch `makepkg` 7.1.0 build was executed from the current
`packaging/arch/PKGBUILD` with `CASTUI_SOURCE_COMMIT` set to the full d7 SHA and
`CASTUI_SOURCE_URL` set to the local repository's `file://` URL. The exact
command was `tcr -v makepkg --cleanbuild --clean --noconfirm`; TCR admitted it
under cgroups v2 with `MemoryMax=3G`, `CPUQuota=400%`, one build job and the
protected 1 GiB reserve (2,167 MiB available at launch). It exited 0 and
produced the following package archives in a separate destination, without
installing them:

| Fresh TCR-built artifact | Size (bytes) | SHA-256 |
|---|---:|---|
| `dist/qualified/d7c6a1ce-tcr/castui-0.0.0.r20261228.gd7c6a1ce3fcb-1-x86_64.pkg.tar.zst` | 4,576,709 | `38c30eae4293a6b68f1178200a08bcc25bdb553301111ccf3dcac2f3a393f059` |
| `dist/qualified/d7c6a1ce-tcr/castui-debug-0.0.0.r20261228.gd7c6a1ce3fcb-1-x86_64.pkg.tar.zst` | 13,937 | `1b7362bdb9d938b0b96e62caef78c6fdb21888fa84d451207bae5f494a7f7cc3` |

The sidecar `dist/qualified/d7c6a1ce-tcr/castui-arch-x86_64.pkg.tar.zst.sha256` verifies both fresh packages. `.PKGINFO` reports `castui` version `0.0.0.r20261228.gd7c6a1ce3fcb-1` for `x86_64`; `.BUILDINFO` records `makepkg` 7.1.0, installed Go 1.27.5 and the recipe hash, which matches `packaging/arch/PKGBUILD`. The packaged binary contains the d7 version identifier; the PKGBUILD's `-buildvcs=false` means the full SHA is not embedded as Go VCS metadata. `makepkg` emitted a non-fatal `gdb-add-index` “No debugging symbols” message, then completed both packages and cleaned the build directory.

The earlier local package outputs and their original sidecar remain untouched under `dist/qualified/d7c6a1ce`:

| Preserved earlier artifact | Size (bytes) | SHA-256 |
|---|---:|---|
| `dist/qualified/d7c6a1ce/castui-0.0.0.r20261228.gd7c6a1ce3fcb-1-x86_64.pkg.tar.zst` | 4,576,612 | `0affc8874cfbc8a1ecad6e597f2181b30838dcada2cc0febfd3f6ace0b026019` |
| `dist/qualified/d7c6a1ce/castui-debug-0.0.0.r20261228.gd7c6a1ce3fcb-1-x86_64.pkg.tar.zst` | 13,920 | `b80381bf07fa21af81f640f4591e522d21772aebcfffaf9896ea2386c3d09b08` |

The fresh d7 TCR build is local build/package evidence only: the hosted
workflow was blocked before runner assignment. At this earlier checkpoint the
d7 packages had not been installed or Runtime-qualified. Phase V later added
the separate `8d63366` Arch package and isolated install evidence recorded at
the top of this manifest; no matching Termux packages exist, so the overall
distribution remains mixed-source. Do not re-dispatch hosted workflows until
the owner resolves the existing runner billing restriction.

## Installation instructions

On Termux, check `dpkg --print-architecture`, then choose only the matching
package above. For example:

```sh
dpkg -i ./castui_0.0.0.r20261228.g1160974d53b3_aarch64.deb
castui --version
```

Use the `_arm.deb`, `_i686.deb`, or `_x86_64.deb` filename for those targets.
Remove it with `apt remove castui`; user configuration is not package-owned.
For the Phase V Arch candidate, install the preserved package with
`pacman -U` (the equivalent operation was tested only in an isolated root):

```sh
pacman -U ./castui-0.0.0.r20261228.g8d63366353c8-1-x86_64.pkg.tar.zst
```

## Runtime qualification evidence

- CI run `52256051483` passed the Linux build/smoke, `go vet`, full Go tests,
  protocol fixtures, and selected race tests at the qualified source SHA.
- Termux Runtime run `52256051485` passed package installation, CLI/config
  smoke, local Cast/Roku/DLNA and credential fixtures, package removal, and
  preservation of user configuration for all four architectures. Runtime
  backends were `proot+qemu` for aarch64 and ARMv7, and `proot` for i686 and
  x86_64.
- These results qualify the `1160974d` artifacts and source only. They do not
  qualify current development changes, an interactive Termux TUI, native
  Android application behavior, or physical television behavior.

## Known limitations and release gates

- The Phase V source candidate has full Go build/vet/test/selected-race
  evidence and an Arch package/install check as detailed above. It does not
  have four matching Termux packages or Termux Runtime qualification.
- Android/Termux pairing credential persistence fails closed with
  `ErrBackendUnavailable`. Termux Keystore's signing operation makes an opaque
  signer plausible, but the connector currently requires a PEM key/certificate.
  A future implementation must provide public-certificate provisioning,
  verified TLS RSA schemes, a Go 1.25+ signer abstraction, consent semantics,
  per-device revocation/deletion and four-ABI coverage. No plaintext fallback
  or physical pairing was used.
- The repository remains private while the prepared GitHub Support request
  addresses historical personal-email metadata. Preserve that request; do not
  create another repository or change visibility.
- Embedded media-metadata artwork extraction is not implemented. Terminal cell
  pixel geometry is approximate, and Kitty/SIXEL output is not physically
  qualified on terminal hardware.
- No physical television discovery, pairing, playback, or remote command was
  performed for this qualification. Do not contact devices without explicit
  owner authorization.
- Existing `LICENSE` and `NOTICE` files are preserved unchanged.