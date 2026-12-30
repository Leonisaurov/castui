# CastUI engineering instructions

## Compilation and qualification

- The owner authorizes local compilation and execution for the host operating
  system and architecture, including native Go builds, lightweight targeted Go
  tests, and focused functional debugging. Use `go build -p=1`,
  `GOMAXPROCS=1`, an appropriate `GOMEMLIMIT` when beneficial, explicit command
  timeouts, existing caches, and TCR resource enforcement. Preserve TCR's fixed
  1 GiB available-memory reserve; check actual memory before compiling and do
  not retry if admission fails.
- Resource-intensive work remains hosted-CI-only: Android NDK builds,
  multi-architecture cross-compilation, Termux distribution package
  construction, large build matrices, QEMU, Android emulation, and extended
  qualification campaigns. Use Termux Runtime and ProTermux for hosted
  architecture-specific qualification.
- Local work may also include source inspection/editing, formatting,
  documentation, lightweight static checks, Git operations, CI-result
  inspection, and read-only review of existing artifacts.
- After a coherent native product improvement is validated, keep the owner's
  normal `castui` command pointed at the updated native executable. First
  inspect `command -v`, `type -a`, symlinks/wrappers, `GOBIN`, `GOPATH/bin`,
  and package ownership; preserve intentional symlinks and wrappers. Never
  overwrite a system package-managed executable directly. Before replacement,
  preserve the previous working binary for rollback, stage the new binary, and
  replace the executable atomically without root privileges. Verify the
  command's resolved path, embedded source revision/version, and a
  non-disruptive startup check. Do not alter configuration or pairing
  credentials, or restart active streaming services as part of installation.
- Before any subsequent native installation build, commit the source being
  installed and derive its version with `bash packaging/version.sh <commit>`.
  Pass `-X main.version=<version> -X main.commit=<12-character-commit>` in Go
  linker flags; do not install a binary that relies on the default `unknown`
  commit label or claim a clean source revision for a dirty build.
- Do not download or provision local Android NDKs. Do not launch local Docker,
  QEMU, PRoot-based qualification, or Android emulators. Never invoke a local
  Termux bridge that could operate the owner's physical device.
- Reuse `.github/workflows/termux-runtime-smoke.yml` and the owner's pinned
  `proot-termux` runtime for hosted Termux checks. Its target matrix is
  aarch64, ARMv7, i686, and x86_64. Do not create duplicate emulation
  infrastructure or repeatedly trigger workflows while the known billing gate
  remains unresolved; keep validation explicitly pending instead.

## Product and device safety

- Keep `rc/phase-v-8d633663` frozen; ordinary product changes belong on
  `work/product-maturation-distribution` and do not require new distribution
  packages.
- Preserve secure credential fail-closed behavior. Never persist pairing
  secrets or private keys in ordinary configuration, and do not claim an
  Android backend is qualified without authorized hosted or owner-approved
  hardware evidence.
- Do not perform active LAN discovery, pair with or control physical TVs, or
  interfere with independent playback unless the owner explicitly authorizes
  the exact operation.
- Keep tests and protocol simulations isolated from physical devices. Report
  source implementation, hosted build/test, package, runtime, and physical
  qualification as separate evidence levels.