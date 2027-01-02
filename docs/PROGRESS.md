# CastUI — Master Roadmap Progress Record

## Phase XXVII — Roku progress and bounded seek (local PASS)

The partial Roku seek work was recovered intact on the authorized feature
branch at `9f9f98cf95251f77131fe97313e51f097852f591`; no adapter changes were
discarded. This phase replaces optimistic UI position writes with authoritative
receiver samples. Missing Roku time is distinct from reported zero. Progress
uses monotonic extrapolation only while PLAYING, capped at seven seconds, and
is marked stale after that. PAUSED/BUFFERING/IDLE do not interpolate.

Roku Media Assistant Fwd/Rev is approximate at ten seconds per key. Every UI
gesture is coalesced to its latest target and bounded to six steps (60 s),
then reconciled with a fresh receiver status. No target is represented as
confirmed position. Seek is rejected without current session ownership or
when status/capability is unknown; legacy PlayOnRoku is seek-incapable. TUI
supports pointer preview and release, timestamp/percentage entry (`ctrl+g`),
and configurable fine/coarse keybindings in Settings; sub-10-second Roku
input is explicitly unavailable instead of being advertised as precise.
New playback, stop,
disconnect, IDLE, or a media-session change cancels pending work. Cast and
DLNA also stopped reporting an accepted seek request as a confirmed position.

Cloud-local fixture evidence (Go 1.27.5, Linux amd64, TCR one job and 1 GiB
reserve):
- `bash /tmp/check test -p=1 ./... -count=1` PASS after all changes.
- `bash /tmp/check build -p=1 ./...` PASS.
- `bash /tmp/check vet -p=1 ./...` PASS.
- Fake ECP/session fixtures cover Media Assistant 10-second Fwd/Rev,
  authoritative 11-second position after a 31-second request, explicit zero
  after rewind, missing position, temporary seek state and PlayOnRoku ownership.
- Bubble Tea fixtures cover coalescing/latest-intent, receiver confirmation,
  ownership refusal, backend failure, timestamp/percent validation, and
  pointer preview/release. No physical Roku, LAN, AVD, Kitty/SIXEL terminal,
  or owner workstation was used. Physical seek precision and a real terminal
  PTY capture are NOT TESTED.

Exact-SHA hosted CI, Termux Runtime and distribution results are linked in the
[coordination board](https://chatgpt.com/space/page_e8fd1a546150819199f4de5dca96dcfd).
Next product increment: default-on, configurable
automatic queue advance, exactly once on confirmed natural completion of
CastUI-owned playback, including conservative DLNA URI evidence. Do not repeat
playlist, history, remote lifecycle, or stabilization work.

## Phase XXVIII — receiver-faithful seek confirmation

Closed the adversarial projection/confirmation gap. Adapter snapshots from
Cast, Roku and DLNA still project playback progress for the screen, but the
TUI now preserves the last receiver observation separately with its media
session identity and update time. Seek reconciliation and bookmarks consume
that observed sample, never the extrapolated display position. Older samples
are rejected; missing position stays unknown and a fresh explicit zero remains
valid. Cancelling a command does not release its single-flight slot until the
result settles, so a replacement intent cannot overlap a transport request.

Cloud Linux amd64, Go 1.27.5 under TCR (`-j 1`, 1024 MiB reserve):
- PASS adversarial audit `TestAuditSeekCannotBeConfirmedByExtrapolatedPosition`
  (receiver 24s, projected 28s, target 30s remains pending).
- PASS focused seek/history/projection tests, including out-of-order samples,
  unknown versus explicit zero, cancelled in-flight serialization, and history
  storing the observed 24s rather than a projected 29s.
- PASS full `go test -p=1 ./... -count=1 -timeout=180s` and
  `go vet -p=1 ./...`.
- PASS exact-SHA hosted CI 5/5 jobs
  ([52924514744](https://github.com/Leonisaurov/castui/actions/runs/52924514744)),
  distribution 5/5
  ([52924514655](https://github.com/Leonisaurov/castui/actions/runs/52924514655)),
  and Termux Runtime 4/4 architectures
  ([52924514758](https://github.com/Leonisaurov/castui/actions/runs/52924514758))
  on code SHA `dc10b54b07c7ef3c709c519b2b43d8400a418a07`.
- Adapter `Status`/`Snapshot` paths continue to return `ProgressAt` values for
  display; the TUI unwraps the captured sample and uses monotonic, bounded
  interpolation only in PLAYING. No seek projection is used for finish
  inference. Natural queue completion is not implemented in this slice.
- Roku absolute seek remains unsupported by documented ECP: Media Assistant
  fixtures model approximate 10s Fwd/Rev and per-gesture adjustment stays
  capped at 60s. Long-distance seeking to a midpoint is NOT TESTED and remains
  a separate bounded, cancelable batching investigation. Physical Roku,
  installed receiver app, LAN and owner terminal are NOT TESTED.

Next: default-on configurable queue auto-advance. Capture owner session/media
generation before terminal FINISHED releases ownership; deduplicate once, and
exclude stop, error, takeover, replacement and ambiguous IDLE. Roku currently
clears ownership before its finish event and `syncOwnership` can clear the TUI
URL first; fix those lifecycle boundaries with fixtures before enabling
auto-advance. For DLNA, only sender-side advance after robust completion of
CastUI's own URI is eligible.

## Phase XXVI — independent remote lifecycle

The first hosted checkpoint `5a0c814` failed CI. The expanded host TUI
suite reproduced a non-ASCII status separator in TestASCIIFallbackRendering.
The follow-up uses plain hyphens and keeps the regression test unchanged.

Remote requests now have a cancellable scope and generation. Ctrl+D
detaches the exact transport before asynchronous close. Ctrl+R retries.
An auth failure displays a hint. Only b requests pairing against the
verified device/protocol/endpoint. Expiry and cancellation discard secrets
and late results. Android credential support remains fail-closed.

Cloud Linux amd64, Go 1.27.5, TCR -j 1 -m 3072 -r 1024. PASS:
- `go test -p=1 ./internal/tui -run 'TestRemote|TestWorkspaceRemote|TestSwitchingRemote|TestInlineRemote' -count=1 -v` including lifecycle, timeout, stale connector and pairing cancellation.
- Focused devicesvc, Android TV mock TLS pairing/reconnect/cancellation
  and LG pairing/connect separation/cancellation fixtures passed.
- Physical remotes, LAN and real receiver playback NOT TESTED.

Next: [owner playback and TUI priorities](PLAYBACK_TUI_ROADMAP.md).
Start with the playback clock and seek, then default-on queue advancement,
isolated Bubble Tea v2 migration and responsive UX evidence.

## Phase XXV — optional history and explicit playback

From `debdeb4`, queue → h adds per-device opt-in, removal, clear and
disable-with-erasure. The atomic settings writer persists 20 distinct local
paths per persistent identity plus timing only. A failed save restores the
prior in-memory history. Opening history issues no transport action.

Cloud Linux amd64, Go 1.27.5 under TCR with 1024 MiB reserve, one job:
- PASS `go test -p=1 ./internal/config ./internal/tui ./internal/cast ./internal/dlna -run 'TestHistory|TestStopIfOwned|TestSave' -count=1 -v`.
  Bubble Tea covers opt-in/off, retention, isolation, restore, explicit
  restart/resume, invalid time, missing file, busy receiver/tab, unsupported
  seek, lost ownership and write failure. Local TLS and SOAP fixtures verify
  media replacement guards.
- PASS `go build -p=1 -o /tmp/castui-history ./cmd/castui` and isolated
  `--init-config` retained a 15 s local bookmark, excluded a URL and wrote 0600.
- Physical receivers NOT TESTED. Hosted evidence belongs to the exact
  push SHA on the coordination board. Next: remote connection, pairing
  lifecycle and isolated per-device state independent of streaming.

## Phase XXIV — optional local playlists

Queue → p now saves named, ordered local references on request. Snapshot
edits use the existing atomic settings writer and roll back on failure.
Reopen skips missing files, refuses busy tabs and blocks automatic advance.
URL entries are excluded. The live queue stays session-only.

Cloud Linux amd64, Go 1.27.5, TCR -j 1 -m 3072 -r 1024, GOMAXPROCS=1,
GOMEMLIMIT=768MiB. Focused checks passed:
- `go test -p=1 ./internal/config ./internal/queue ./internal/tui -run 'TestPlaylist|TestQueue|TestSave|TestLoad' -count=1`
- `go test -p=1 ./internal/queue -count=1`
- `go build -p=1 -o /tmp/castui ./cmd/castui` and isolated
  `--init-config` preserved the fixture playlist at mode 0600.

TUI keyboard tests use a fake session. Physical receivers NOT TESTED.
Next: opt-in device history and explicit resume/restart gated by seek support.

## Phase XXIII — product stabilization and Termux Runtime (2026-12-30)

- Verified start ref `work/product-maturation-distribution` at
  `6cfaff7024de972b262e0771b380e8231a570eb3`; implementation checkpoint
  `7396979028ce78559d9603ac7b5ef7afe530092e` is pushed to that branch.
  `main`, `refine/tui-ux` and `codex/android-tv-cast-poc` were not changed.
- The nine reported TUI regressions now pass, including the device-selector
  test panic. The panic was a nil command invocation in a test fixture while
  the new Cast workspace's browser modal owned input; the test now closes that
  modal before reopening the selector. No matching end-user crash was inferred.
  The library rename now replaces the selected name on first text input;
  preview/browser chrome, remote workspace and capability, Spanish text,
  responsive layout and mouse fixtures now match the current UI. The two
  geometry tests `TestTabBarNeverOverflows` and
  `TestMainSeekGeometryWithinFrame` pass.
- Full suite findings also fixed: initial file playback was added twice when
  explicitly choosing Cast streaming; backend `IDLE` clears media ownership
  unless a session still confirms ownership (preserving inconclusive DLNA
  startup); remote-target refresh errors are retained; tab indicators honor
  ASCII mode. Test assertions were updated only where the underlying UI
  contract had changed.
- Termux Runtime previously ran credential tests from a guest directory that
  did not contain the package-relative PEM. The tracked public synthetic
  certificate is now embedded by the test file only. The existing script
  checks its source SHA-256
  `9c423be4e3c580f2adaaadcc5b01f751c469691a02b6d9cc1fae2eb831a9e3f3` before
  cross-compiling. The package payloads contain `castui`, README and LICENSE;
  no testdata or certificate is shipped.
- Toolchains: `go.mod` declares Go `1.24.0`; local full tests pass on Go
  1.24.0 and `1.27.5`. GitHub Actions uses Go `1.27.5`. On `7396979`, CI
  [52858870316](https://github.com/Leonisaurov/castui/actions/runs/52858870316)
  passed full tests, selected race tests, local protocol fixtures, formatting,
  vet, Linux build and smoke. Distribution
  [52858870500](https://github.com/Leonisaurov/castui/actions/runs/52858870500)
  passed Arch x86_64 plus all four Termux package jobs. Runtime
  [52858870328](https://github.com/Leonisaurov/castui/actions/runs/52858870328)
  passed aarch64, armv7, i686 and x86_64; all four logs show the fixture SHA
  check and successful package/protocol smoke. [Package artifacts](https://github.com/Leonisaurov/castui/actions/runs/52858870500#artifacts)
  are CI outputs, not release or physical-compatibility evidence.
- No physical device, Chromecast, Android emulator, Kitty/SIXEL terminal or
  actual media receiver was used. Cast discovery/session/playback and physical
  Remote v2, DLNA and Roku interactions remain NOT TESTED. The previously
  recorded Android TV/Google TV AVD boundary remains unchanged.
- Roadmap order is preserved: optional persistent playlists, history and
  explicit resume/restart are the next block. They were not started in this
  stabilization checkpoint.

## Phase XXI qualification and deployment follow-up (2026-12-28)

- Confirmed local source state: `835baa8fe035cd12cf305e68494183e467902379`,
  three commits ahead of live feature ref `48e1be4d9e8892c2f366b3fd98f1293d473e1616`.
  Protected `main` and `rc/phase-v-8d633663` remain unchanged; pre-existing
  untracked Arch outputs and alternate worktrees were preserved.
- Static flow review: the normal interactive path bypasses `device.Discover`,
  creates the picker, and schedules the 10-second cancellable progressive scan
  from `Model.Init`. Six source workers share the context; generation checks
  drop stale messages. Headless listing and explicit target resolution retain
  synchronous behavior. No actual first-frame, input-ready or discovery-latency
  measurements are available.
- The focused `internal/device` tests passed before the TUI label correction.
  Two later targeted CLI/device/TUI test commands were terminated with exit 137
  after TCR observed memory below its fixed 1 GiB reserve. `gofmt` and
  `git diff --check` passed, but the corrected TUI/CLI source has no completed
  test/build qualification. The most recent resource snapshot was 930 MiB; no
  retry was made. Hosted CI was not dispatched because its known billing gate
  remains unresolved.
- Automatic unification is deliberately restricted to exact shared physical
  or hardware identities. Current `hardware_id` producers include Android TV
  Remote v2's advertised `bt` value, DLNA UDN, and LG SSAP UPnP UUID; ADB mDNS
  still publishes only provisional endpoint identity. No confirmed
  link/separate UI or persistent association record exists. Do not equate
  different protocol IDs, names, models or IP addresses; a future association
  must preserve each protocol's credential identity and require reconfirmation
  when a provisional endpoint address changes.
- The LG systemd user unit reported active, but its current AVTransport state
  was not queried. No LAN discovery or TV operation was sent; active service
  state does not establish active playback or discovery availability.
- The normal `castui` command still points through the intentional symlink to
  the prior `e09f480+dirty` executable (SHA-256
  `1a63152b3fdfea60a52338b3f48b486a0ef79722f0dfc4db8fd0f714c201ffd8`), which
  reports `commit unknown`. No build/install was performed. Before publication,
  local-only commit metadata must be corrected using the verified identity from
  `main`; no push was made.
- Next qualification gate: after a stable TCR preflight above the reserve, run
  the focused discovery/TUI/CLI tests once, then a version-stamped native build
  and safe atomic installation with rollback. Measure startup using that exact
  executable. The current mock test is not a real startup benchmark.

## Phase XXI — responsive discovery and unified capability presentation (2026-12-28)

- Normal interactive startup no longer waits for `device.Discover`. The picker
  renders with a subtle status and schedules a cancellable 10-second scan; six
  sources report incrementally. Headless listing and explicit target/diagnostic
  startup behavior are preserved. Scanning only registers observations and
  does not connect or pair.
- `device.MergeDiscoveredDevices` and workspace reconciliation use matching
  physical IDs or shared hardware IDs only. Capability updates retain protocol
  metadata and existing playback/remote sessions. Name/IP-only peers remain
  unmerged, with an explicit uncertain-identity marker and selected-device
  detail. Capability icons, per-protocol details, and unknown saved-device
  status are exposed in the picker/settings.
- LG absence is not attributed to a specific cause: ordinary discovery includes
  DLNA MediaRenderer without an LG filter, while power state, multicast and
  description timeout remain possible. No new physical query occurred; prior
  owner-confirmed playback remains separate evidence.
- `internal/device` focused tests passed on the first admitted attempt. That
  attempt found a TUI compile error (`m.tr` absent); commit `50f3cd8` fixes it.
  Formatting and diff checks pass, but post-fix TUI/CLI tests and build were not
  admitted at 767 MiB versus the 1 GiB TCR reserve. The normal `castui` command
  remains the old `e09f480+dirty` executable; no install or TV interaction was
  performed. Local publication awaits review of the unallowlisted author
  metadata on `cdb5a1b`.

## Phase XX — browser preview context cleanup (2026-12-28)

- A current preview result now cancels its completed generation context before
  clearing the cancel function, avoiding retention of completed child contexts
  by the long-running TUI. A focused regression was added; stale results remain
  rejected as before.
- `gofmt` and `git diff --check` passed. No test/build or local installation
  update was performed: the latest available-memory reading was 448 MiB, below
  TCR's unchanged 1 GiB reserve. The active LG session was not touched.

## Phase XIX — browser photo and video previews (2026-12-28)

- Browser selection now has a distinct preview path: local photos use the
  bounded image loader, while videos use optional local `ffmpeg` to emit one
  frame to memory. Extraction is limited to one thread, local `file,pipe`
  protocols, a four-second timeout, 640×360 output and the existing 12 MiB
  image limit; original media is never modified.
- The TUI source adds async selection-bound previews, cancellation and stale
  result rejection, a 24 MiB LRU cache keyed by file identity metadata, and a
  separate graphics display cleaned on resize/view transitions. It reuses the
  existing Kitty/Sixel/Unicode renderers and terminal-cell geometry; choosing a
  preview does not initiate playback.
- Source commit `c50f3dec471afc1d80c0323817c28ea561db792a` is published.
  Focused `internal/termimage` and `internal/tui` preview tests passed under
  TCR with a 1 GiB reserve after correcting the renderer fixture's missing
  interactive-terminal flag. Formatting and `git diff --check` passed; the full
  suite was not run. The normal executable was inspected but not replaced when
  available memory measured 1019 MiB, below the fixed reserve. No TV/device
  action occurred, and the active LG viewing service was preserved.
- Before any subsequent install, derive the deterministic version from
  `packaging/version.sh` and stamp both `main.version` and `main.commit` via
  linker flags; do not rely on the current binary's `commit unknown` default.
  Next: one stamped native build/install with rollback when TCR admission is
  stable, followed by optional playlists/history/resume.

## Phase X — per-device primary workspaces (2026-12-28)

- Development commits `e771976` and `6c9763d` add the integrated `Cast`,
  `Remote Control` and `Settings` navigation to each physical-device tab, while
  keeping `Files` and `Library` as a separate Cast-only switch. Alt+Left/Right
  switches devices from all three modes; the top tab interface still provides
  device addition.
- Remote-only selection creates/focuses the correct workspace without a Cast
  connection. The explicit playback path lazily connects Cast; mode/device
  navigation itself does not play, stop or replace media. Remote target browsing
  is constrained to the active workspace's physical identity; existing remote
  service sessions and per-tab playback/queue state are retained across views.
- Each tab restores its primary mode, Files/Library state, queue view, Settings
  section/row, and remote protocol/focus/layout. Global Settings explicitly
  describes application preferences as shared. Browser/queue/remote mouse
  coordinates and responsive view sizing account for the added navigation rows.
- Added regressions for mode labels and non-disruptive navigation, per-device
  workspace restoration, lazy playback connection, Remote-only tab creation,
  and active-device target isolation. `gofmt` and `git diff --check` passed; no
  Go tests/build/vet/race or Runtime checks ran locally under the CI-only rule.
  Hosted workflows were not retried against the known billing gate; no physical
  device was contacted.
- Next product work: named persistent playlists and device-associated playback
  history/resume, then terminal-cell artwork geometry. The Android credential
  backend remains fail-closed; physical qualification remains unauthorized.

## Phase VII — Termux r29 packages and durable cleanup (2026-12-28)

- Frozen source remains `8d63366353c880df841578a20cada861aac1654a` at
  `rc/phase-v-8d633663`; protected `main` is unchanged. The four Termux
  artifacts and the Arch main package now share this source. Paths and SHA-256
  values are in `docs/RELEASE_CANDIDATE.md`; historical `1160974d` Termux
  packages/runtime evidence remain separate.
- The four existing candidate `.deb` files under
  `dist/qualified/8d63366-ndk29-tcr/` were inspected and their checksum
  sidecars pass. ELF and Go build info identify NDK `29.0.14206865`, Android
  API 24, Go 1.27.5, expected target architecture and Bionic interpreter. The
  r27c pin remains in hosted SDK provisioning; the existing local wrapper
  supports explicit `ANDROID_NDK_HOME`, so no candidate source change or NDK
  download was needed.
- Candidate Termux package installation and Runtime qualification are
  outstanding. The `termux` command is an ADB/SSH bridge to the physical
  tablet; it was not invoked. The host has no PRoot or Bionic linker, QEMU was
  not run, and hosted workflows were not re-dispatched due the billing gate.
- Development commit `5daa5f4c90e9b43ddd09e9ec4259565ee71b3c6c` adds an
  atomic per-device cleanup journal containing only device IDs, startup
  recovery before registration, explicit forget lifecycle, fail-closed marker
  handling and sanitized pending status. It does not persist pairing secrets
  or private keys. Android `PlatformBackend` remains fail-closed; no concrete
  Android signer/consent bridge was added.
- Go 1.24.0 tests passed for `cmd/castui`, `internal/devicesvc`,
  `internal/remote/credential`, `internal/remote/androidtvremote`, and
  `internal/tui`; cleanup lifecycle race tests, `go vet`, and formatting checks
  also passed under TCR's 3 GiB cap and protected 1 GiB reserve. No Go 1.24
  Android cross-package build or candidate Runtime test was performed.
- No push or history rewrite: the unpublished ancestors contain restricted
  author/committer metadata. The frozen tag and protected `main` were not
  changed. The package set is source-coherent but is not a fully qualified or
  stable release.
- Next release task: Runtime-qualify these candidate packages in an authorized
  isolated Termux Runtime environment. Next product task: advance the Android
  signer only after a supported consent-capable bridge is identified.

## Phase VI historical snapshot (superseded by Phase VII)

- Product/source checkpoint: `8d63366353c880df841578a20cada861aac1654a` on
  `work/product-maturation-distribution`; protected `main` is unchanged at
  `b2075a96e17d83647fec10a192c5d280ad832f91`. Local tag
  `rc/phase-v-8d633663` preserves this frozen candidate independently of later
  development.
- Phase VI source/test commit
  `a6bdc5595dfa6d74e3cf4c341d464b3083c7d9b6` is local on the same development
  branch; no push was made, and the candidate tag and protected `main` remain
  unchanged.
- The source candidate preserves Google Cast, Roku multimedia streaming,
  native DLNA, independent remote targets/sessions, configurable capability-
  aware controls, playback ownership, terminal artwork renderers and
  multi-architecture packaging. This slice adds LG SSAP unmute using the
  existing `setMute` URI with a false payload; the fixture passes, but LG
  remains physically unqualified.
- On the candidate's exact code tree, Go 1.27.5 passed full
  `tcr -v go test ./... -count=1`, `tcr -v go vet ./...`, `tcr -v go build
  ./...`, and CI's selected six-package `go test -race` set. TCR retained its
  3 GiB `MemoryMax` and 1 GiB free-RAM guard.
- Arch x86_64 main/debug packages from this SHA are stored outside Git history
  under `dist/qualified/8d63366-tcr`. Checksums, package metadata and an
  isolated `pacman --root` install/CLI/config/removal test are recorded in
  `docs/RELEASE_CANDIDATE.md`; the test config remained mode `0600` after
  removal. No interactive TUI was started.
- No Termux packages were built from this candidate. An official Arch `dpkg`
  package (`1.23.12-1`) was verified against the trusted Arch keyring and
  repository SHA-256, extracted in a private temporary directory, and its
  `dpkg-deb` rebuilt/re-inspected a test-only historical Termux x86_64 package.
  The candidate build script then stopped before compilation with exit 1: the
  pinned NDK `27.2.12479018` compiler is absent from the configured SDK path.
  The four old Termux artifacts remain from `1160974d`; the old Arch artifacts
  from d7; there is no same-source five-target release. Hosted package/Runtime
  jobs remain billing-blocked and were not retried.
- Phase VI development adds an optional `ClientIdentityProvider` boundary:
  separate certificate chains, opaque signer IDs, `crypto.Signer`, constrained
  TLS RSA schemes, explicit `PairingAuthorizer`, pending commit after
  `SecretAck`, abort on failure/cancellation, and per-device local cleanup.
  The legacy PEM flow also delays storage until `SecretAck`. `cmd/castui` does
  not wire a signer provider or consent UI, and Android `PlatformBackend`
  remains fail-closed; no Termux KeyStore integration, plaintext fallback or
  remote-TV revocation claim was added.
- `devicesvc` now tracks synchronous and interactive pairing operations by
  device, cancels/drains them before removal/expiry credential cleanup, and
  rejects same-ID registration until cleanup succeeds. Failed cleanup is
  retried by a repeated `Remove` or later expiration sweep, but retry state is
  in-memory only and does not survive process restart. Playback and unrelated
  devices are unaffected.
- Go 1.27.5 passed `tcr -v go test ./internal/remote/credential
  ./internal/remote/androidtvremote ./internal/devicesvc -count=1` under TCR's
  3 GiB cap and 1 GiB reserve. Tests cover signer lifecycle, TLS 1.2/1.3 scheme
  selection, no legacy fallback, altered `SecretAck` rejection, cancellation
  before and after ack, removal/drain of interactive and synchronous pairing,
  late PairSession creation, and best-effort per-device deletion with generic
  cleanup logging. The altered-ack and partial-delete regressions passed after
  their fixes; the interactive-removal ordering test also failed before the
  service-owned pairing registry and passed afterward. Targeted `go vet` for
  those
  three packages, `gofmt` and `git diff --check` passed. The initial
  low-headroom attempt exited 137 before
  test execution; no limits were lowered. Full repository tests/build/vet and
  Go 1.24 compatibility remain unverified for this development slice.
- No branch push: unpublished history includes personal-email metadata; keep
  the repository private and preserve the prepared Support request. No
  physical TVs were contacted. Embedded artwork metadata extraction and exact
  terminal cell geometry remain open.
- Next release action: provision the pinned NDK in an approved, resource-
  admitted environment and build all four packages from this frozen SHA;
  Runtime qualification still requires the hosted gate to clear. Next product
  validation action: run the focused credential and Remote v2 suites under TCR
  when the protected reserve admits them; then continue only against a
  supported Android bridge while keeping persistence fail-closed.

## Earlier repository and remote-target checkpoint (before artifact recovery)

- The canonical repository is `Leonisaurov/castui`, with `main` at
  `b2075a96e17d83647fec10a192c5d280ad832f91`; the development branch preserves
  the application qualification baseline `1160974d`, package correction
  `d7c6a1ce` and subsequent documentation-only checkpoints. Its default branch
  is `main`; only these two branches exist on GitHub. The local 43-commit
  `refine/remote-interaction` continuation is already an ancestor of both
  selected histories, not a separately unpublished line.
- The remote target chooser is implemented in the TUI: `d` opens the
  independent list, `r` requests explicit discovery, `enter` opens the chosen
  remote session, and navigation/closing sends no commands. It displays
  verified, provisional, missing-adapter and unverifiable endpoints, does not
  pick the first device when no media tab exists, and preserves an explicitly
  selected remote target across media-tab changes. Go CI passed the regression
  tests; interactive TUI behavior is not executed by Termux Runtime.
- Hosted validation on source SHA `1160974d` passed CI run `52256051483` and
  Termux Runtime run `52256051485`. Package run `52256051489` built all four
  Termux `.deb` files and checksums; package contents and Android ELF targets
  were verified. Its Arch job failed before package construction because it
  fetched the private source via HTTPS. The correction is committed as
  `d7c6a1ce` and pushed to the feature branch using the exact local checkout.
- The d7 runs `52258648359` (CI), `52258648431` (packages) and `52258648343`
  (Runtime) failed before any job step. GitHub's check annotation states that
  jobs were not started because recent account payments failed or the spending
  limit needs to be increased. No retry, billing change, artifact or d7 test
  result is claimed. Resume only after the owner resolves the billing gate.
- Termux Runtime completed install, CLI/config smoke, local Cast/Roku/DLNA and
  credential fixture tests, removal and user-config preservation on all four
  targets. The selected backends were `proot+qemu` for aarch64 and ARMv7, and
  `proot` for i686 and x86_64. This is Termux Runtime evidence, not native
  Android-device or interactive-TUI qualification. The x86_64 doctor reported
  unavailable user namespaces; its PRoot execution still passed.
- The repository was made private again before publishing the artifacts. Two
  detached intermediate commit objects remain authenticated-API-retrievable
  with three personal author/committer email fields and five queued, zero-run
  check suites each. Neither object is reachable from any branch; both have
  the same source tree as the current sanitized feature tip. There are no
  Actions runs, check runs, pull requests or artifacts associated with them.
  The anonymous repository request returns 404 while private. A focused
  GitHub Support request is prepared; do not make the repository public until
  Support confirms the objects/suites are no longer retrievable.
- A mode-0600 bundle at
  `<private-backup>/castui-sanitized-refs.bundle`
  verifies the 12 local/tracking refs as of d7. The later documentation-only
  `c07e699` is separately committed and pushed on the private feature branch.
  No branch rewrite is needed: all current feature-branch commits use GitHub
  noreply author and committer fields.
- Next: after the owner resolves the hosted-runner spending gate, dispatch the
  existing workflows once at d7 and verify the Arch artifact/checksum. Keep the
  repository private until GitHub Support clears the detached historical
  metadata. Preserve the existing license files; physical qualification
  remains pending explicit owner authorization.

## Product maturation Phase III — terminal graphics and artwork (2026-12-27)

- Source checkpoint before publication remediation: local
  `work/product-maturation-distribution` at `af4ab00e`, based on published
  feature SHA `0cac5b9f`; original `main` was `cd4ea16f`. After the final
  sanitized ref update, remote heads were `main` `b2075a96`, feature
  `184feb41`, and remote-interaction `b2a6e63d`. The remote-interaction tip
  was already clean and was left unchanged. Main still does not include the
  feature's artwork/distribution slice.
- `internal/termimage` now implements metadata-only TTY selection, explicit
  preference resolution, pure-Go PNG/JPEG/GIF loading with byte/dimension
  limits, aspect-preserving cell resizing, an 8 MiB rendered-frame cache,
  Kitty APC transmission and deletion, SIXEL DCS output, Unicode half-block
  truecolor/256-color fallback and disabled mode. Artwork sources are local
  image files or adjacent `cover`, `folder`, `<stem>.cover`, `<stem>` and
  full-filename sidecars; embedded media-cover extraction and network lookup
  are not implemented.
- The TUI resolves the existing `Appearance.ImageBackend` setting, loads a
  local sidecar asynchronously for each successful local media load, rejects
  stale tab generations, shows the artwork in the player tile, and clears or
  redraws on media replacement, stop, external ownership, resize, view change
  and normal exit. Graphics initialization and rendering do not issue device
  or playback commands. `--terminal-info` reports configured/effective mode
  without sending queries or reading input.
- Deterministic regression tests were added for detection/overrides, headless
  fallback, local sidecars and malformed images, limits, aspect ratio, caching
  and eviction, Kitty chunking/IDs/cleanup, SIXEL output, disabled mode, stale
  async results, resize, view transitions and exit cleanup. They have not been
  executed in this session.
- Static validation performed: `gofmt -w` on changed Go files and
  `git diff --check` passed. No Go build, test, vet, race, package or runtime
  command was run because local Go qualification remains deferred by the
  protected TCR memory reserve; hosted runners have not been dispatched during
  this phase. Do not lower the reserve or repeat a resource-heavy attempt.
- Physical TVs, LAN discovery, pairing, playback and remote-control commands
  were not used. Real terminal output remains unqualified; cell pixel geometry
  is nominal, and SIXEL has no portable targeted-delete command.
- Next product increment after graphics qualification: an independent remote
  target panel and autonomous remote-control UX. The panel must select physical
  device/protocol sessions without requiring a playback tab, preserve per-ID
  session ownership, expose only supported controls, and avoid sending commands
  during selection, navigation or settings changes. Multi-device target
  selection and physical qualification remain unverified.

## Product maturation and distribution work (2026-12-27)

- Working branch: `work/product-maturation-distribution`, based on published
  source checkpoint `cd4ea16fdb089ebbad03c6251f56255410fdedc1` (`main` remains
  at that commit). The feature branch is published; `7bfdcb8` records the
  implementation and `0c439bf` fixes the hosted workflow context scope.
- Added `docs/PRODUCT_DEVELOPMENT_MATRIX.md` to separate source implementation,
  build, package, target-runtime, protocol-simulation and physical-hardware
  evidence. Existing Cast, Roku, DLNA, remote and settings implementations are
  preserved; artwork rendering and an independent remote-target panel remain
  incomplete.
- Reproduced a Cast startup takeover locally: before the fix,
  `TestConnectionDoesNotLaunchReceiverUntilExplicitLoad` observed one
  `LAUNCH` during `NewSessionAddr` while a different receiver app was active.
  Connection now reads receiver status and adopts only an already-running
  Default Media Receiver; a new app is launched by explicit `Load`. The local
  TLS fixture covers unrelated-app preservation, adoption, explicit launch and
  `LOAD` transport/session routing. An independent review found a destination
  publication race; `Load` now holds the session-operation lock across app
  attachment and its complete request/response. Additional fixture cases check
  that observing/closing does not `LOAD` or `STOP` external media and that the
  lock stays held until the `LOAD` reply.
- Added non-network CLI actions `--version`, `--init-config` and
  `--terminal-info`. Configuration initialization is idempotent and preserves
  corrupt input; Android/Termux now selects an explicit fail-closed credential
  backend rather than the desktop Linux Secret Service build-tag file. The
  Secret Service implementation-specific test now uses the matching
  `linux && !android` constraint, so Android credential test binaries do not
  reference desktop-only symbols.
- Added Termux `.deb` and Arch x86_64 package sources, deterministic
  commit-derived package versions, pinned hosted CI/package workflows, and a
  four-architecture Termux Runtime qualification workflow triggered on
  feature-branch pushes (with manual dispatch retained). Initial workflows on
  `7bfdcb8` failed before job creation because `runner.temp` was used in
  job-level `env`; `0c439bf` moves those values to step-level `env`.
- Hosted qualification was attempted on source SHA
  `0c439bfcc4105c1a7a17fe2be764529dfb2b6573`; the CI, package and Runtime jobs
  did not receive runners or execute steps. The external runner-eligibility
  restriction prevented tests, builds, package generation and Runtime checks;
  no artifacts or release exist. Account settings were not inspected or
  changed.
- The Go toolchain reports `go1.27.5-X:nodwarf5`; its `dist list` includes
  `android/arm64`, `android/arm`, `android/386` and `android/amd64`. This
  confirms target availability only, not a successful cross-build.
- The hosted unit-test job sets an unavailable runner-local D-Bus session
  address. The real Secret Service round-trip therefore self-skips in CI rather
  than writing secrets to a host keyring; fake-backend and fail-closed tests
  remain in the suite.
- Lightweight local checks passed for the published commits:
  `gofmt -d` on changed Go files (no output), `bash -n packaging/version.sh
  packaging/termux/build.sh scripts/termux-runtime-smoke.sh
  packaging/arch/PKGBUILD`, PyYAML parsing and action-SHA pin checks for all
  three workflows, and `git diff --check`. The new Cast regression
  failed before the fix as expected. The first post-fix Go test attempt was
  terminated by TCR with exit 137 after free RAM fell below its protected 1 GiB
  reserve; no Go test/build/package command completed after the latest race and
  fixture corrections. Do not lower the reserve to force validation. Hosted
  runner allocation remains blocked by an account-level eligibility restriction.
- No physical television, LAN discovery, pairing, playback or remote command
  was performed; the independent Samsung service was not contacted or changed.
  Hosted package artifacts/runtime qualification remain blocked until standard
  runners can be assigned; physical qualification remains pending.

## Operational evidence reconciliation (2026-12-27)

- Reviewed the new Samsung `1x2` telemetry as one operational observation,
  not independent proof of decoded picture/audio or full-episode playback.
  The systemd snapshot, TCP queue, resets, and zero-byte requests do not by
  themselves establish a server or buffering failure.
- Source inspection confirmed `TRANSITIONING` maps to `BUFFERING`; `701`'s
  `errorDescription` propagates through the session to the TUI. Dynamic
  `GetCurrentTransportActions` is not queried; the advertised controls remain
  best-effort capabilities and the adapter does not retry `701`.
- Fixed a confirmed failed-`Load` ownership defect: cleanup now rechecks
  `CurrentURI` before `Stop`, declines to stop when that recheck sees a URI
  taken over by another controller, and retains ownership when the
  verification/cleanup request fails. Added a fixture regression that
  reproduced the prior unconditional `Stop` after a simulated UPnP `701`.
- Residual protocol limit: `GetMediaInfo` and `Stop` are separate UPnP actions;
  a different controller can change the URI in the gap. No atomic conditional
  `Stop` exists in this path, so the revalidation is best-effort, not an
  absolute cross-controller lock.
- CastUI's local-file bitrate is calculated in bytes/second and serialized as
  such; the reported bit/s value came from the independent producer. No
  bitrate code change or Samsung-specific workaround was justified.
- Regression verification: with the original unconditional cleanup restored
  temporarily, `TestLoadFailureCleanupRevalidatesOwnership` failed in all
  three cases, including `Stop` after takeover and no revalidation. After
  restoring the ownership-checked implementation, this exact bounded command
  passed (`ok`, 0.009 s; `go vet` exited 0 with no output):
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s sh -c 'go test -timeout 80s ./internal/dlna -run TestLoadFailureCleanupRevalidatesOwnership -count=1 && go vet ./internal/dlna'`.
  This was a targeted regression plus package vet, not a package-wide test or
  full-suite rerun. Physical qualification and all hardware/network
  interactions remain deferred.
- Main integration: `main`/`origin/main` started at
  `bc72cb00c9c371438f886d5e095a6383c59a6478`. The reconciliation commit
  `1d9c00d3f6bb21b2b241d7c533ad9bda039f5de2` was fast-forwarded to local
  `main` and published with normal `git push origin main`; the advertised
  remote SHA matched. No PR was required. The repository has no detected
  GitHub Actions, GitLab CI, Jenkins, or CircleCI configuration, and
  `gh run list` returned no runs. The final checkpoint update is included in
  the follow-up fast-forward on `main`.

## Native multi-protocol streaming (2026-12-27)

- Started on `integrate/remote-tui` at `37ce2f89fa86bf5ff8fd3361a2dea78636434715`,
  with a clean worktree; `main` remains untouched. The completed implementation,
  regression tests, and documentation are committed locally; nothing was pushed.
- Added `internal/streaming` as the protocol-neutral playback contract and
  capability-aware connector service. The composition root registers the
  existing Cast and Roku sessions plus DLNA; no unknown protocol defaults to
  Cast. Historical Cast/Roku capability-kind values and Cast type aliases are
  preserved.
- Added generic IPv4 SSDP/UPnP AV discovery, renderer description validation,
  UDN identity and retained service URLs; discovery joins the normal device
  fan-in and survives conversion to the TUI row. DLNA sessions query sink MIME
  support, send DIDL-Lite and SOAP actions, poll status, and conservatively
  avoid auto-advance on `STOPPED`.
- The TUI continues to own each playback session and one-file media server;
  Roku Media Assistant plus PlayOnRoku fallback and autonomous ECP remote
  behavior remain unchanged. The shared server serves byte ranges and rotates
  a random 128-bit file token, without logging its value.
- Passed focused tests:
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -timeout 80s ./internal/streaming ./internal/dlna ./internal/device ./internal/media ./internal/tui ./internal/cast ./internal/roku ./cmd/castui`.
- After the final code changes, passed:
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -timeout 80s ./internal/dlna ./internal/tui ./internal/device ./cmd/castui`,
  and race tests `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -race -timeout 80s ./internal/dlna ./internal/tui`.
- Passed build and vet with
  `timeout --signal=TERM --kill-after=5s 170s tcr -t 150s sh -c 'go build ./... && go vet ./...'`.
- The authorized single full-suite run passed:
  `timeout --signal=TERM --kill-after=5s 285s tcr -t 270s go test -timeout 240s ./... -count=1`.
  It includes `internal/remote/credential`'s Secret Service round-trip test;
  the test self-skips if the real backend is unavailable. No physical DLNA
  discovery, playback, pairing, or TV control was attempted. The earlier
  Samsung report remains independent evidence, not CastUI qualification.
- Current limits: IPv4-only SSDP, no GENA subscriptions, no remux/transcode,
  no codec/profile-level probing beyond the renderer's sink MIME list, and no
  physical compatibility guarantee. Discovery TTL and non-Linux secure
  credential backends remain separate existing decisions. The future
  owner-authorized physical qualification checklist is in
  `docs/ADAPTERS.md`.

## Pre-DLNA recovery baseline (historical)

- The documentation recovery began at `b950f77003e8dbeb98f97fd51777bb6d5a5fe6a9`
  (TUI merge parents `c9e0d93` and `ea14bc4`) and completed at `37ce2f8`.
  The original Samsung report and `plan-maestro.md` were preserved.
- Historical validation at `b950f77` included `go build ./...`, `go vet ./...`,
  `go test ./... -count=1`, and selected race tests. Those results are separate
  from the current targeted validation above.
- At that time, streaming remained Cast-shaped and the DLNA phase had not yet
  started; see the historical consolidation note below.

## Historical roadmap baseline

The original roadmap began at `d122521c4167f9c2474e130057504315f55bd741`
on `refine/remote-interaction`; see `plan-maestro.md` for that phase's scope.
Its source-inspection-only restrictions and initial status are historical;
later authorized implementation and validation results are recorded below.

## Initial phase status (historical snapshot; subsequent entries supersede it)

| Phase | Status | Outcome |
|---|---|---|
| I Architecture reconstruction | Done | `docs/architecture-assessment.md` — dependency/ownership map, defects D1–D12, prioritized batches. |
| II Physical identity | Done (this mission) | Registry copies + full identity-field merge; deterministic hardware-ID candidate order; `List`/`Remove`/`ExpireOlderThan`. |
| III Discovery/endpoint lifecycle | Done (continuation) | `ObservedAt` endpoint-freshness + `ExpireEndpointsOlderThan` (per-endpoint; device valid via any fresh protocol), no TTL product policy imposed. Discovery fan-in implemented: `DiscoverySource` (+`Name()`), `Observation`, `CollectSources`; `device.Discover` rebuilt on it with legacy hints in metadata; `devicesvc.RegisterObservation` is the single registration path (TUI scans use it). Duplicate observations merge deterministically; partial source failure tolerated with combined errors. |
| IV Remote consolidation | Done + continued | Stale-first `remoteOpenedMsg` (D1); play/pause from target device's own tab (D2); dead streaming-remote interface removed (D11); bounded OpenRemote retries (D6). Continuation: object-based connector registry (`RegisterConnector`/`ConnectorFuncFor`, duplicate-safe), `PairRemote` pass-through to `remote.Pairer` (no implicit pairing, auth failure ≠ connected). |
| V Streaming independence | Verified, unchanged | Streaming untouched; independence already enforced at the `devicesvc` boundary (assessment §1). Roku `Key` remains a streaming-synthesis method, documented as such. |
| VI Capability model | Done + continued | Roku PowerOn/PowerOff mapped+claimed honestly (D10); deterministic `SupportedCommands()`; semantics in `docs/ADAPTERS.md` §2. Continuation: `MergeObserved` verification is monotonic **within the same endpoint** (a weak re-observation no longer downgrades a verified capability) but still re-verifies on endpoint change — verified trust is never silently lost or silently kept. |
| VII TUI state ownership | Done + continued | Tab matching/preselection by physical ID (D8); name recall now fallback only; `CloneDeviceForRemote` no longer assumes remote⇒Roku. Continuation: a stale pinned `LastDeviceID` preselects **nothing** (no name guessing); remote provider label says "sin mando" instead of guessing Cast (D12); scan results register via `RegisterObservation`. |
| VIII Config/persistence | Done + continued | `LastDeviceID` pinned end-to-end (D7); directory fsync after rename (D9); fail-closed guards pre-existed. Continuation: stale pinned ID falls back to *nothing* rather than a name guess; `AdapterSettings` contract hardened (non-secret paths only — secrets never in state.json; see `remote.CredentialProvider`). |
| IX Adapter readiness | Contracts done; adapters not implemented (by design) | `docs/ADAPTERS.md`: contracts, checklist, support matrix. Android TV ADB / LG SSAP / Samsung WS requirements recorded; none claimed implemented. Continuation: `remote.CredentialProvider` contract defined (keyed by physical ID + protocol, delete-on-removal; **no implementation shipped** — plaintext is not secure storage); `PairRemote` entry point; Android TV requirements refined (see ADAPTERS §5). |
| X Concurrency/ownership | Done + continued | Lock-boundary discipline preserved; snapshots/copies at boundaries; bounded retries. Continuation: `CollectSources` writes distinct result slots (no shared mutable state); connector registry is copy-on-write under lock; pairing snapshots device/connectors before calling adapter code (never under lock). No race-detector runs (prohibited). |
| XI Documentation | Done (this mission) | `docs/ADAPTERS.md`, this file, assessment, `architecture.md` status correction. |
| XII Final static review | Done (this mission) | 14 roadmap journeys traced statically against the final source; see commit message of the final batch. |

## Commits (local only)

- `mission: architecture assessment (Phase I)` — assessment doc.
- `mission: identity/lifecycle hardening (Phases II/III/X)` — Registry
  copies+merge, deterministic selection, Remove/Expire, bounded OpenRemote.
- `mission: TUI state ownership (Phases IV/VII)` — stale-first open
  handling, target-device play/pause, ID-based tab matching, dead
  interface removal.
- `mission: config identity pinning (Phase VIII)` — LastDeviceID,
  dir fsync.
- `mission: Roku adapter honesty + docs (Phases VI/IX/XI/XII)` — power
  keys, deterministic caps, adapter guide/matrix, progress record.
- `continuation: discovery fan-in + endpoint lifecycle (Phases II/III)` —
  `DiscoverySource`/`Observation`/`CollectSources`, `device.Discover`
  rebuilt on fan-in, `RegisterObservation`, per-endpoint
  `ExpireEndpointsOlderThan`, monotonic same-endpoint verification.
- `continuation: connector registry, pairing, credentials (Phases IV/VI/IX)` —
  object-based `RegisterConnector`, `PairRemote`, `CredentialProvider`
  contract (no implementation), honest config preselection, provider
  label, scan observations.

## Initial deferred items (status at original roadmap close; not current)

1. **Discovery TTL policy** (Phase III): mechanism complete
   (`ExpireEndpointsOlderThan` + `ExpireOlderThan`); the cutoff value and
   whether expiry runs from scans is a **product decision** — not imposed.
2. **Credential store implementation** (Phase IX): contract defined
   (`remote.CredentialProvider`); an implementation needs a platform
   secure-storage decision (keyring/DPAPI/Keychain) — do not ship a
   plaintext file and call it secure. Prerequisite for pairing adapters.
3. **Android TV ADB adapter** (Phase IX): needs on-TV debugging enablement
   + hardware validation. Contract ready in `docs/ADAPTERS.md` §5.
4. **LG SSAP / Samsung WS adapters** (Phase IX): Samsung stays UNVERIFIED
   until hardware evidence; LG needs credential store + pointer socket.
5. **Roku text/app/channel UI** (Phase VI): adapter-side ECP support
   exists upstream; needs TUI dispatch surfaces (digit/text/app inputs).
6. **Bubble Tea v2 migration**: separate mechanical phase (see
   `docs/architecture.md` §7).
7. **Runtime validation**: entire mission is source-inspection only;
   an authorized validation phase must still run tests/builds/hardware.

## Mission 3 continuation (from `20f509f0c4f551352949235012589c2dd0df4b3f`)

| Phase (Mission 3) | Status | Evidence |
|---|---|---|
| A Capability consolidation | Implemented | Three-layer semantics (Supported/Usable/Enabled) in `internal/remote`; `SendRemote` refuses disconnected/error/unknown sessions; TUI enablement revalidates against the live session (`liveRemoteCaps`) — stored `remoteCaps` is now a cache only. Contract: `docs/ADAPTERS.md` §2. |
| B TUI state ownership | Implemented (stale surface closed) | Scan generation guard (`devicesMsg.gen`): superseded scans cannot overwrite lists/flags/errors; picker position re-derived by identity after rescan. Remote overlay + streaming tabs already id/tab-keyed (verified). |
| C Remote/streaming lifecycle | Implemented + verified sound | Credential cleanup hook on `Remove`/`ExpireOlderThan` (`SetCredentialCleanup`, ID only, never material). Streaming independence re-verified: session creation/destruction in TUI tabs, no cross-calls to devicesvc remote paths; shutdown closes both explicitly. |
| D Config/device persistence | Verified + hardened | `LastDeviceID` recall honest (stale ID → nothing); no secrets in state.json by contract (`AdapterSettings` non-secret only). |
| E Roku conformance | Verified conformant | Connector object registration compatible (`rokuadapter.NewConnector` is a `remote.Connector`); wrong-device serial guard fail-closed; caps derived from mapping table incl. PowerOn/PowerOff; hint provenance clarified (session hint outranks discovery metadata). No hardware claims. |
| F Android TV readiness | Designed, not implemented (by instruction) | `docs/ADAPTERS.md` §5: registration, discovery (pairing vs connection ports), pairing, credential keying, connect/auth semantics, caps derivation, endpoint-change and independence requirements. Core APIs needing **no** change listed there; embedded-vs-subprocess ADB client remains an explicit deployment decision. |
| G Discovery/endpoint consistency | Implemented | Initial registrations in `cmd/castui` now go through `RegisterObservation` (provenance+freshness from t=0), matching TUI scans. Per-protocol freshness via `ObservedAt`. TTL policy still a product decision. |
| H Resource ownership/shutdown | Verified + tightened | Removal paths close sessions and run credential cleanup outside locks; connector registry snapshot discipline preserved. |
| I Maintainability | Verified | No dead capability truth remains on touched paths; `StateError`/`StatePaired` are contract states for future adapters (documented, unused paths intentional). |

New commits: `mission3: capability liveness + TUI stale-scan guard`,
`mission3: credential cleanup, observation registration, docs`.

## Clean-context continuation (from `40bd5203ae5bde73e04e552dc2c2941867057d5d`)

| Area | Status | Evidence |
|---|---|---|
| Config/persistence integration | Implemented | `Devices` pin is now populated on connect (TUI `pinDevice` + headless `-d`): identity+labels+endpoint hints, sanitized by the single `SanitizeDevices`/`UpsertDevice` rule in `Migrate`/`Save`. `Save` is mutex-serialized (guard+write+rename cannot interleave between peers). `Migrate` normalizes alignment/per-screen alignments and drops invalid/duplicate device rows deterministically. `forgetDevice` clears a stale `LastDeviceID` pin on explicit removal. |
| Structural simplification | Implemented | `PhysicalDevice.Clone()` single deep-copy rule; dead `device.Registry` and `HasConnector` removed; `RemoteDeviceID`/`StreamingDeviceID` → `PhysicalID()`; single `preselectIndex` for picker+selector; single streaming-session factory + observation registration in `cmd/castui`; single `refreshRemoteCaps` writer. |
| Integration review | Fixed | `OpenRemote` connector lookup was an unlocked map read racing `RegisterConnector` — now under lock. `CloseAll` error order deterministic. Selector tab dedup keyed by physical ID (`tabForDevice`), not Kind+Host. Remote session-death now clears focus via tick refresh. Redundant browser config saves removed. `remote.SessionState.Usable()` single dispatchability rule. |

Commits: `config+persistence pinning, selection dedup, svc/TUI integration hardening`,
`integration: single session-usability rule, focus invalidation, redundant saves removed`.
Execution restrictions honoured: no tests/builds/executions/network/hardware/deps; nothing pushed. Runtime validation remains deferred (blocker 7 above).

## Continued engineering (from `a9773c3`)

| Area | Status | Evidence |
|---|---|---|
| Canonical legacy endpoint | Implemented | `PhysicalDevice.PrimaryEndpoint()` (streaming > remote > playback > info) + `KindForProtocol` (zero Kind for unknown future protocols) are the single Host/Port/Kind rule; `physicalToLegacy`, `cloneDeviceForRemote`, headless hints and observation source naming use them. `Discover` orders by `ProtocolLabel` then name. |
| Dead duplicate views & shims | Removed | `mainViewLegacy`/`pickerViewLegacy`/`headerView`/`mediaView` (unreachable; `frameAndScreen` routes to the `*2` views), `var _ = fmt.Sprint`/`time.Second` shims in rokuadapter/player_view. |
| Visible close failures | Implemented | Orphaned connect targets, headless media/stop, connect media-failure session close, Cast CLOSE sends and media `Serve` failures are logged instead of discarded. |
| devicesvc merge/observation correctness | Fixed | `mergeInto` now folds observation `Metadata` (hardware evidence + `discovery_source` were lost on every merge after first insert). `RegisterObservation` clones before stamping (no caller aliasing). `openRemote` closes an orphaned session when the remote capability disappears. |
| Terminal event delivery | Fixed | Roku `Session.emit` dropped `Finished`/`Failed` when the event buffer filled; now mirrors Cast (status coalesced, terminal evicts oldest). |
| Config hardening | Implemented | Pre-existing config dir tightened to 0700 on save (best-effort); corrupt `state.json` surfaces a UI warning notice at startup, not only in the debug log. |
| Formatting/invariants | Done | `internal/termimage` gofmt-clean (was the only dirty file); browser dir-count cache threading invariant documented. |

Commits: `2ef9ae7`, `b8e6604`, `2a20cad`, `36e611f`, `3041390`, `546c3c7`.
No further implementable items found in the reviewed surfaces; blockers 1–7 above remain the only open objectives.

## Final remaining-work batch (from `f5ed382`)

| Area | Status | Evidence |
|---|---|---|
| Roku text input | Implemented | `roku.Client.KeypressLiteral` (`Lit_<char>` per rune, ctx-checked); adapter validates `CmdText` (printable, non-empty) fail-closed before HTTP; TUI `t` mode accumulates runes, `enter` sends one `CmdText`, `esc` closes mode only, `ctrl+u` clears. |
| Roku digit/channel | Implemented | `CmdDigit` (single ASCII digit validated) via `Lit_<d>`; TUI `0-9` dispatch in overlay + inline remote, caps-gated with honest notices. |
| Roku app discovery/selection/launch | Implemented | Adapter implements `remote.AppLister` (`/query/apps`); `devicesvc.RemoteApps` (live-session + caps + lister gating, defensive copy); TUI `l` picker with generation-guarded `remoteAppsMsg`, `↑↓/enter/esc`; launch via `CmdLaunchApp` with validated app id. |
| Capability reporting | Implemented | `rokuadapter` caps derive from keypress table + digit/text/launch branches; coarse flags (Channel/TextInput/AppLaunch) now accurate summaries; unsupported commands remain `ErrUnsupported`. |
| Session lifecycle/cancellation | Implemented | Text typing stops on ctx cancel between runes; closed sessions refuse `Send`/`Apps` before HTTP (mutex-atomic check preserved); TUI text/app results matched by device + generation; open/close resets modes. |
| Android TV / LG readiness | Reassessed, still not implemented | Contracts complete; ADB client choice, credential store and hardware are the blockers — see `docs/BLOCKERS.md` §§2–4. Interfaces alone are not claimed as adapters. |
| Samsung | Unchanged UNVERIFIED | No code added; no evidence beyond community docs in repo. |
| Bubble Tea v2 | Reassessed: desirable, not required | Full incompatibility inventory + authorization requirements in `docs/BUBBLETEA_V2.md`; v1.3.10 blocks nothing shipped in this batch. |
| Blocker classification | Documented | `docs/BLOCKERS.md`: TTL (product decision + recommendation), credentials (product decision + recommendation), adapters/hardware (session restriction + hardware), runtime validation (session restriction). |

Commits: see the batch commit(s) following `f5ed382` in `git log`.
No tests, builds, executions, network or hardware operations were run;
all verification is static source tracing plus gofmt.

## Manufacturer adapter implementation milestone (from `eb8bd40`)

| Area | Status | Evidence |
|---|---|---|
| Credential infrastructure | Implemented (ephemeral) | `internal/remote/credential`: `Memory` provider keyed by (deviceID, protocol), absent vs stored-empty, `DeleteAllForDevice`, `CleanupHook`; no plaintext file; wired to LG connector and `devicesvc` cleanup. Persistent secure backend remains product decision. |
| ADB process boundary | Implemented | `internal/adb`: `Runner` seam, `ExecRunner` (`os/exec` + context), connect/disconnect/shell/keyevent/text/getprop/pair, output classification (`ErrUnauthorized`/`ErrOffline`/`ErrNotFound`/`ErrUnavailable`/`ErrConnect`), shell quoting and space encoding. |
| Android TV adapter | Implemented source, unverified hardware | `internal/remote/androidtvadapter`: `"androidtv-adb"` connector; connect + `getprop ro.serialno` authorization/shell verification + wrong-device guard; keyevent/text/digit mapping; caps derived; `PairWithCode` separate from Connect; close disconnects; unsupported (`cmdLaunchApp`, `CmdPowerOn`, etc.) fail honestly. |
| LG webOS transport | Implemented | `internal/websocket`: stdlib RFC 6455 client (handshake accept verification, masked frames, fragmentation, ping/pong/close, explicit TLS config, verified default). |
| LG webOS adapter | Implemented source, unverified hardware | `internal/remote/lgadapter`: `"lg-ssap"` connector implements `Connector`+`Pairer`+`AppLister`; Pair prompts/stores client-key, Connect reads stored key only; JSON registration; id-correlated request/response with cancellation; read-loop events; volume/mute/power-off/launch/listApps mapping; caps derived; pointer isolated in `pointer.go` (`UnimplementedPointer`); Close cancels/closes/joins loop. |
| Generic integration | Implemented | Connectors registered in `cmd/castui` only (LG as object so `PairRemote` reaches `Pairer`; ADB via object), service credential cleanup wired; no manufacturer logic in TUI; no streaming coupling. |
| Samsung | Unchanged UNVERIFIED | No adapter code added. |
| Tests/fixtures | Added as unexecuted source | `internal/remote/credential`, `internal/adb`, `internal/remote/androidtvadapter`, `internal/remote/lgadapter` test files; not executed (restriction). |
| Docs | Updated | `docs/ADAPTERS.md` matrix/§5/§7/§8, `docs/BLOCKERS.md`, this record. |

Execution restrictions honoured: no tests, builds, application runs,
benchmarks, profiling, race detectors, network discovery, hardware
interaction, dependency changes, binary replacement, push/merge/tag/release.
All verification is static source review plus gofmt formatting checks.

## Remote interaction refinement (from `4228120`)

| Area | Status | Evidence |
|---|---|---|
| Generic pairing contract | Implemented | `remote.PairField`/`PairRequest`/`InputPairer`; `devicesvc.PairFields` returns defensive copies, `PairRemoteWithInput` routes adapter-declared inputs and rejects input for Pairer-only adapters; successful pairing evicts only unusable remote sessions; `OpenRemote` replaces errored/disconnected sessions instead of returning them. |
| Android TV pairing UI/flow | Implemented source | Adapter declares secret `code` (6-12 digits validated before any adb call) and optional `pairing_port`; errors never echo input. TUI pairing sub-mode: `b` or automatic on `ErrAuthRequired`, masked transient secret fields cleared on submit/cancel/reset, 30s context, device+generation guard on late results, success reopens via OpenRemote; Esc/device switch/inline hide cancel and clear. |
| LG client-key invalidation | Implemented source | Explicit SSAP rejection or a different non-empty returned key deletes stale material and returns `ErrAuthRequired` (never silently rotates); remote error text is not echoed; panicking event handlers are isolated so correlation survives. |
| WebSocket RFC 6455 audit | Fixed | Reject masked server frames and non-minimal/64-bit-invalid lengths; control-frame FIN/<=125 enforcement; complete text UTF-8 validation; close payload validation + echo; protocol-error close frames; unoffered extension/subprotocol rejection; ctx-bounded reads/writes with cancellation and corrupted-stream close. |
| Persistent credential boundary | Implemented boundary, backend open | `credential.Persistent` + `Backend` interface: opaque encoded account keys, serialized ops, per-device deletion, generic `ErrBackendFailed`/`ErrBackendUnavailable` (no secret/platform-text echo), explicit failure on nil backend and no plaintext/Memory fallback. `cmd/castui` remains on ephemeral `Memory` pending the platform backend product decision. |
| Static test sources | Added (unexecuted) | `internal/devicesvc/pair_test.go`, `internal/websocket/websocket_test.go`, Android `InputPairer` validation, LG rejected/mismatched key invalidation, `credential.Persistent` lifecycle + generic-error tests. |
| Remaining blockers | Open | Persistent secure backend selection/wiring; LG pointer/networkinput lacks protocol evidence in repo; Android discovery source and app-launch mapping; no hardware validation. |

No tests, builds, compilation, executions, network discovery or hardware
interaction were run; verification is static source tracing plus gofmt/diff checks.

## Remote refinement continuation (from `ce5da3d`)

| Area | Status | Evidence |
|---|---|---|
| Android TV mDNS discovery | Implemented source (unverified hardware) | `internal/device/discover_androidtv.go`: `AndroidTVDiscovery` browses only `_adb-tls-connect._tcp` via the existing zeroconf dependency, never `_adb-tls-pairing._tcp`; emits provisional endpoint-derived remote-only observations (`FromAndroidTVDevice`) with no invented TXT identity; source registered in `device.discoverySources()` and real provenance (`Device.Source`/`discovery_source`) carried through TUI scans and `cmd/castui` registration. |
| Explicit endpoint verification | Implemented source, fail-closed | New optional `remote.EndpointVerifier` (`VerifyEndpoint`) + `devicesvc.VerifyRemote`: `OpenRemote` runs it only for unverified remote endpoints (never discovery), requires the endpoint unchanged before marking only the matching protocol+kind+endpoint verified, stores returned serial metadata, checks persistent-ID mismatch, and treats `ErrAuthRequired` as positive identification (marked verified, auth error propagates to generic pairing). Connectors without it still return `ErrUnverified`. `FirstRemoteDeviceID` includes unverified endpoints only when a verifier exists. |
| Android TV connector hardening | Fixed | `VerifyEndpoint` implements connect+getprop and releases only unused temporary connections; ADB connection lifecycle (`Connect`, `VerifyEndpoint`, session `Close`) is serialized and refcounted so verification cannot disconnect an active session; `Connect` rejects invalid port. `newStreamingSession` returns an explicit remote-only error for ADB rows instead of misrouting them to Cast. |
| LG / service review fixes | Fixed | SSAP request error text is never echoed (untrusted remote input); `ExpireEndpointsOlderThan` evicts only when no remote-control capability remains; `openRemote` closes an orphaned session if the device/capability disappeared while connecting. |
| Static test sources | Added (unexecuted) | `internal/device/discover_androidtv_test.go` (provisional identity, TXT ignored, connection service only), Android `VerifyEndpoint` release/active-session tests, `internal/devicesvc/verify_test.go` (verify marks capability/serial, auth-required still verifies, unsupported stays ErrUnverified). |
| Docs | Updated | `docs/ADAPTERS.md` §1/§3/§5, `docs/BLOCKERS.md` §3, `docs/MANUFACTURER_RESEARCH.md` §2, `docs/architecture.md` §2.1, `docs/architecture-assessment.md` §5, this record. |
| Remaining blockers | Open | Persistent secure credential backend selection/wiring (§2); Android app-launch mapping, classic-RSA-auth vs code-pairing UX distinction, provisional→persistent identity promotion on serial verification; LG pointer/networkinput evidence + discovery; Samsung unverified; no runtime/hardware validation. |

No tests, builds, compilation, executions, benchmarks, race detection,
network discovery, hardware interaction or dependency changes were run;
verification is static source tracing plus gofmt/diff checks.


## Multi-transport remote + Android TV Remote v2 (post-`1f7b4d4`, branch `refine/remote-interaction`)

| Area | Status | Evidence |
|---|---|---|
| Android TV Remote Protocol v2 | Implemented source + hardware protocol validation | `internal/remote/androidtvremote`: hand-written protobuf framing/codec, TLS RSA-2048 client cert, TV cert subject/MAC parsing, `VerifyEndpoint`, `StartPair`/`Finish` SHA-256 pairing secret, varint framing (partial/coalesced/malformed fail-closed), `remote_configure`/`remote_set_active`/`remote_start`/ping, feature-derived `Caps.Commands`, IME batch text, app-link launch, digits, key SHORT/LONG_START/LONG_END (`KeyEventSession`), `CapabilityStatus`, mutexed session, idempotent close and reconnect. |
| Multi-transport service | Implemented | `internal/devicesvc`: per-`(deviceID, protocol)` sessions/endpoints, deterministic preference (`androidtv-remote-v2` > Roku > ADB > LG), explicit coexistence/routing/verification/pairing/close, streaming independence preserved. Tests `multitransport_test.go`. |
| Discovery separation/provenance | Implemented | `device.AndroidTVRemoteDiscovery` browses `_androidtvremote2._tcp` separately from ADB `_adb-tls-connect._tcp`; TXT `bt=` advertised MAC used only as hardware evidence, observations remain unverified; tests in `discover_androidtv_remote_test.go`. |
| Secure credentials | Linux Secret Service backend implemented (historical note: earlier phase had no backend) | `credential.PlatformBackend()` now returns the Linux Secret Service backend (`secret_service_linux.go`); `cmd/castui` wires `Persistent` over it and no longer wires `Memory`; unsupported platforms / unavailable service still fail closed with `ErrBackendUnavailable`/`ErrBackendFailed`; no plaintext/memory fallback. |
| TUI | Implemented | `v` transport/capability panel with verification/session state and explicit unavailable groups; explicit protocol open without fallback; async interactive pairing with fallback to static fields; manual app-link input when enumeration is unsupported; reconnect explicit protocol. New focused tests in `remote_transport_test.go`; existing TUI test fixture mismatches updated. |
| Bluetooth | Researched; decision architecture-prepare-and-defer | `docs/BLUETOOTH_CEC_RESEARCH.md`: Classic HID and HOGP role/OS/API/blocker analysis; no implementation/dependency added. |
| HDMI-CEC | Researched; future deferred plan | Same doc: physical HDMI bus/CEC framework/libCEC evidence, provisional discovery/command/capability plan, blockers; no hardware dependency. |
| Tests executed | Passing | `go test ./internal/remote/androidtvremote` (protocol + mock TLS TV integration), `go test ./internal/devicesvc`, `go test ./internal/device`, `go test ./internal/remote/credential`, `go test ./internal/tui`, `go test ./internal/remote/lgadapter`; `go build ./...` (using `GOTMPDIR` due `/tmp` quota). |
| Physical validation | Owner-authorized Android TV Remote v2 protocol session | Discovery, pairing, credential persistence, reconnect, revocation, capability negotiation and supported command paths were exercised. Visual state and local-media playback/seek remain unverified. Device identifiers, network endpoints and detailed telemetry are intentionally omitted from the publication candidate. |

### Exact validation limits

- "Accepted" commands returned no protocol error from the TV over a live
  authenticated session; only mute had an independent TV-reported state
  change (volume level/muted flag). Visual UI state after navigation,
  Back/Home, text entry or pause was not captured, so those remain
  command-level (not visual) verified.
- The hardware run did not start Chromecast streaming; Cast and Remote
  remain separate operations.
- This first run predates the Secret Service backend; cross-process
  persistence was validated in the continuation below.


## Credential persistence, identity reconciliation and final validation (post-`f1d9c30`)

### 1. Secure persistent credential backend (Linux Secret Service)

- `internal/remote/credential/secret_service_linux.go` implements
  `credential.Backend` over the freedesktop.org Secret Service (gnome-keyring
  / KWallet Secret Service provider) using the system `secret-tool` helper
  for item lookup/store/clear and `gdbus` for attribute-only enumeration and
  reachability probing. `platform_other.go` keeps non-Linux platforms
  explicitly `ErrBackendUnavailable` (macOS Keychain / Windows Credential
  Manager remain unimplemented).
- Security properties: secrets go to `secret-tool store` on stdin (never
  argv or environment); `secret-tool lookup` returns raw stdout only to the
  provider; no secret value is logged or included in errors, state.json or
  device metadata. Enumeration uses D-Bus `SearchItems` + item `Attributes`
  and never fetches secrets. Backend/helper failures map to generic
  `ErrBackendFailed` / `ErrBackendUnavailable`; helper stderr is discarded.
  Account names remain opaque base64url length-prefixed `(deviceID, protocol)`
  keys, preserving per-device and per-transport isolation. `Put` replaces an
  existing item; `Delete` removes one; `DeleteAllForDevice` lists attributes
  and removes only matching device entries; deleting absent is a no-op.
  `PlatformBackend()` probes `SearchItems` (attributes only) at startup and
  returns `ErrBackendUnavailable` when no helper or Secret Service answers;
  subprocess calls have a 10s timeout. Missing service during later
  `Get`/`Delete` is disambiguated from "absent" via the same probe and
  returns `ErrBackendFailed` without touching existing items.
- `cmd/castui` already wires `credential.PlatformBackend()` ->
  `credential.NewPersistent`; no adapter changes were needed.

### 2. Cross-process persistence and identity reconciliation (public summary)

- The private validation record documents successful pairing, Linux Secret
  Service persistence, reconnect from a fresh process, revocation, and
  cleanup verification. This demonstrates cross-process persistence; it is
  not a same-process reconnect claim.
- Advertised service identity, certificate identity, and protocol-reported
  model were reconciled for the authorized device. Device names, IP/MAC
  addresses, certificate identifiers, and detailed endpoint telemetry are
  retained only in private engineering records.
- Supported navigation/text/playback commands were accepted at the protocol
  level, and session close/reconnect behavior was exercised. The terminal
  host did not verify visible UI state. Volume was left unchanged; local-media
  playback/seek and physical Cast/Roku/DLNA streaming remain unverified.

### 5. Automated validation

- `go build ./...` with `GOTMPDIR` set to a local temporary directory — passed.
- `go test ./internal/remote/credential -count=1` with `GOTMPDIR` set to a local temporary directory
  — passed, including a real Secret Service round-trip/isolation/cleanup
  test (skips only if Secret Service is unavailable).
- `go test -race ./internal/remote/androidtvremote ./internal/devicesvc ./internal/remote/credential -count=1` with `GOTMPDIR` set to a local temporary directory
  — passed.
- `go test ./... -count=1` with `GOTMPDIR` set to a local temporary directory — all
  packages passed except pre-existing failures in untouched packages:
  `internal/config` (`TestSaveLoadRoundtrip`), `internal/remote/rokuadapter`
  (serial mismatch fixtures), and `internal/roku` (`TestKeypressLiteralTypesEachRune`).
  `git diff f1d9c30` shows no changes in those packages.
- Focused suites `androidtvremote`, `devicesvc`, `device`, `credential`,
  `lgadapter`, `androidtvadapter`, `tui` passed earlier in this branch and
  after the credential changes where relevant.

## Pre-DLNA integration consolidation (historical, 2026-12-27)

Recovery confirmed `HEAD` was exactly `b950f77` on `integrate/remote-tui`,
with no merge/rebase/cherry-pick in progress and no source diff after the
qualified code checkpoint. The TUI workstream merge was already complete; no
functional correction was warranted by this recovery. The concrete defects
closed here were documentation conflicts: the stale TUI note claiming
`TestSaveLoadRoundtrip` still failed, outdated instructions to merge the TUI
branch, and roadmap statements that no runtime validation had ever occurred.

That checkpoint preserved the legacy Google Cast and Roku streaming paths and
kept remote-control sessions separate. At the time, the streaming interface
was still Cast-shaped; the current native multi-protocol phase above closes
that architectural gap. Linux Secret Service remains the only persistent
platform credential backend; Android/Termux now has an explicit fail-closed
build backend, as do other unsupported platforms. Hardware
qualification and the terminal UI in a real terminal were not part of that
recovery.

## Phase XXII — browser preview qualification (2026-12-30)

- Continued on `work/product-maturation-distribution` from the verified remote
  checkpoint `fffab21d0a9bc2c6d1e3cbbbbf52b7ec531ade4e`. The next queued matrix
  item was preview qualification; no feature or merge was taken from another
  workstream.
- Added deterministic TUI regressions for the optional-`ffmpeg`-absent video
  fallback (including no playback-queue mutation) and preview rendering across
  60, 99 and 120 terminal columns. The existing `termimage` fixture verifies
  that video extraction invokes only local `file,pipe` input and emits one
  bounded frame. Preview selection remains independent from playback.
- Reproduced and fixed two unrelated test-fixture blockers discovered by the
  full suite: LG/DLNA description fixtures now advertise the required
  ConnectionManager service; the DLNA Play-timeout fixture has an explicit
  cleanup release so `httptest.Server.Close` cannot wait forever. No
  production behavior changed for either correction.
- Environment: the PATH `go` executable was a desktop Go board game. Go
  1.24.0 was downloaded into `/tmp`, verified against the published SHA-256,
  and used without changing system files. Focused preview tests, `go vet
  ./...`, `go build ./...`, and the complete `internal/device` and
  `internal/dlna` package tests passed. The full `go test ./...` remains FAIL
  on nine reproducible TUI tests that also fail at the starting checkpoint:
  `TestFilesAndLibraryModesRegisterFoldersWithoutChangingFilesOrPlayback`,
  `TestBrowserKeepsCurrentPlaybackVisibleInHeader`,
  `TestPickerSelectionDoesNotStreamOrOpenRemote`,
  `TestUnifiedDeviceShowsStreamingAndRemoteCapabilities`,
  `TestInlineRemoteStacksVerticallyOnNarrowerTerminal`,
  `TestShortTerminalDropsRailAndCompactsFooter`,
  `TestStackedShortTerminalDropsRail`,
  `TestBrowserUnsupportedMouseClickExplains`, and
  `TestDeviceSelectorOpensAndFocusesTabs` (nil-pointer panic). These are
  outside this preview slice. The two specifically tracked baseline tests,
  `TestTabBarNeverOverflows` and `TestMainSeekGeometryWithinFrame`, PASS when
  run directly.
- No terminal emulator, ffmpeg installation, TV, Cast receiver, or physical
  device was used. Real-terminal graphics and all device interoperability
  remain pending; see the reproducible physical checklist in `docs/BLOCKERS.md`.
- A version-stamped native binary was built into `/tmp` from this source
  checkpoint with the repository's `packaging/version.sh`; running its
  `--version` returned `CastUI 0.0.0.r20261230.g6b39b988ea73 (commit
  6b39b988ea736e2551e73d5be6d2ed27971b3117)`. No system install was changed.

## Phase XXIX — history observation and queue completion (refined in Phase XXX)

Fixed the adversarial resume-point regression: history now records only fresh
receiver observations with an explicit known position, so an unknown sample at
zero cannot erase a confirmed 24-second bookmark; a fresh explicit zero remains
valid. New loads, explicit stop, and ownership loss clear old observed state.

Automatic queue advance defaults ON for configurations without the new field.
The Settings screen exposes the toggle, persists opt-out, and leaves manual `n`
available. Cast, Roku, DLNA, and TUI now carry/validate a per-load generation.
Roku copies that immutable identity into its natural-end event before clearing
`ownLoaded`; it will not infer owned completion from an external same-duration
playback. DLNA `GetTransportInfo` STOPPED is ambiguous even with a matching URI and
near-end position, so it no longer emits FINISHED or advances; `ERROR_OCCURRED`
remains ERROR. Roku close completion requires a fresh known ECP position within
two seconds of known duration, prior PLAYING, active Media Assistant and the
same live load epoch/generation. A close lookup racing Stop or replacement Load
is discarded. Cast reuses a load generation only when both media session ID
and explicit content ID still match; a sparse status can retain metadata from
the replacement without reviving old owned content. Duplicate/stale events,
manual stop, error and external replacement remain non-advancing.

Verification so far: the exact reported history regression failed before the
fix (`previous bookmark=24s receiver position unknown, saved=0s`) and passes
with unknown/stale preservation plus explicit-zero coverage. The end-to-end
local Roku ECP HTTP fixture exercises the actual adapter/session event into the
TUI and verifies exactly two loads `[A B]`. Local commands:
`bash /tmp/check test -p=1 ./... -count=1 -timeout=180s` and `bash /tmp/check vet ./...` — passed. This is protocol-fixture evidence, not physical receiver qualification. Exact SHA `d359d6c39b488506d4125b91bac2a0c5f3d40036` passed hosted [CI 5/5](https://github.com/Leonisaurov/castui/actions/runs/52927842148), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52927842116) and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52927842143). Physical Roku/Cast/DLNA and visible owner-terminal input are NOT TESTED.

Next: Bubble Tea v2 stable migration as an isolated checkpoint, after verifying
current official module releases, Go minimums and platform support. Then TUI
interaction/layout polish and real fixture-terminal/PTY captures across sizes.


## Phase XXX — adversarial natural-finish guards (VERIFIED)

Independent audit ZIP `castui-d359-audit.zip` matched SHA-256
`65c9dd1798df6417a000137bea3483ecc5b820fc74385454279a0cbc3220a263`.
All three reported failures reproduced on the previous checkpoint: Cast
reported external content with reused mediaSessionId as generation 23; DLNA
reported `ERROR_OCCURRED` with `IdleReason=FINISHED`; Roku emitted FINISHED for
`close` at 11/100 seconds. The audit's stale-generation TUI test passed before
and after the fixes.

Corrections: Cast requires matching session ID and explicit content ID before
stamping the load generation, while sparse statuses preserve only the latest
content's metadata. DLNA no longer treats any polled STOPPED as natural finish;
ERROR_OCCURRED remains ERROR. Roku requires a fresh known ECP position within
2 seconds of duration, observed prior PLAYING, current Media Assistant/plugin,
no Stop in flight, and unchanged load epoch/generation after ActiveApp lookup.
Polls started before/during a replacement Load are invalidated and discarded.

After fixes, the retained adversarial tests pass, including early/unknown Roku
close, Stop racing close lookup, replacement Load racing close lookup, DLNA
transport error, ambiguous STOPPED-at-duration, Cast sparse same-content and
content replacement with reused ID, plus prior seek/history and actual Roku
ECP→Session→TUI→Load-B checks. Commands:
`bash /tmp/check test -p=1 ./... -count=1 -timeout=180s`,
`bash /tmp/check vet ./...`, and `bash /tmp/check build -p=1 ./...` — all passed.
Exact code SHA `35f6ee8ae0b000337b3f6215076e2edfc04b303b` passed hosted
[CI 5/5](https://github.com/Leonisaurov/castui/actions/runs/52930278395),
[Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52930278414)
and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52930278559).
No physical device, LAN, AVD, or owner terminal was used; these remain NOT
TESTED. Next increment remains isolated Bubble Tea v2 stable/module Go-floor/
platform verification, then responsive TUI interaction and PTY evidence.

## Phase XXXI — Bubble Tea v2 migration (VERIFIED)

Official module metadata was checked on 2026-12-31. `charm.land/bubbletea/v2`
v2.4.2 and `charm.land/lipgloss/v2` v2.1.2 are current stable releases and
both declare Go 1.26.0. `charm.land/bubbles/v2` v2.2.2 also declares Go 1.26.0;
it was not added because CastUI currently uses no Bubbles components. The
official Bubble Tea and Lip Gloss upgrade guides informed the API changes.

Migrated all source and tests to the v2 module paths. `Model.View` returns
`tea.View` and declares alternate-screen plus cell-motion mouse modes;
program construction no longer passes removed v1 options. Keyboard input now
comes through `KeyPressMsg`, mouse input through typed click/motion/release/
wheel events, with text, Unicode, space and modifiers retained for TUI
navigation and editing. Lip Gloss v2 adaptive colors use its compat types.
The v2 width/padding change is covered by the 40-column compact remote
breakpoint test. Settings, seek coalescing, default-on configurable queue
advance, focus, ASCII fallback, and previous input flows remain covered.

A dedicated CI job runs full tests, vet and build under Go 1.26.0. Existing
jobs remain on Go 1.27.5. On the first run, a TUI test falsely found `10` in
Lip Gloss's ANSI RGB sequence; stripping ANSI before checking visible control
text fixed that test. At the exact final code SHA
`f0e81b634a0fe66ffcf3445599e4b6c21e0d2173` the hosted gates passed:

- [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/52933621041),
  including the full suite, protocol fixtures, selected race tests, native
  smoke and the Go 1.26.0 minimum job.
- [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52933621034):
  aarch64, ARMv7, i686 and x86_64 package/runtime smoke.
- [Distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52933621062).

Cloud local environment: Linux amd64, Go 1.27.5, TCR one job with 1024 MiB
reserve. Commands passed at the final code SHA:

```bash
bash /tmp/check test -p=1 ./... -count=1 -timeout=180s
bash /tmp/check vet ./...
bash /tmp/check build -p=1 ./...
GITHUB_ACTIONS=true bash /tmp/check test -p=1 ./internal/tui -run '^TestPlayerControlsRespectReportedCapabilities$' -count=1 -v
```

Real PTY evidence used a deterministic in-process receiver fixture and a
Linux `xterm-256color` PTY sized 40x18. Keyboard `C` opened Settings and `q`
exited the program; the test process returned 0. The raw ANSI capture is
[`docs/evidence/bubbletea-v2-settings-40x18.ansi`](evidence/bubbletea-v2-settings-40x18.ansi),
SHA-256 `738b837bda2357e7b6da967532c8387d156d42b7dc75c624c8bcccdd1c12071d`.
This qualifies a fixture TUI in a Linux PTY only. Physical receiver/terminal,
Kitty/SIXEL, physical mouse/wheel behavior and the owner's machine remain NOT
TESTED.

The selected Cloud skill catalog had no Bubble Tea, TUI design or `mousebot`
skill. Microsoft's `tui-test` skill was read at commit
`7da315a6fe85fe0f583ad5ec3259e2d14d78f878`, verified as MIT licensed, and used
as terminal-test guidance only; no external program or script was installed
or executed. See [`BUBBLETEA_V2.md`](BUBBLETEA_V2.md) for migration details.

Next increment: investigate bounded, cancelable Roku long-distance seeking
with fresh receiver re-observation and visible correction/error states; then
continue visual TUI refinement at compact, medium and wide terminal sizes.
DLNA STOPPED remains ambiguous and does not authorize automatic queue advance.

## Phase XXXII — v2 Space input and bounded Roku seek recovery

A post-migration audit used actual Bubble Tea v2 `tea.KeyPressMsg` values and
reproduced three Space regressions: browser text lost spaces, device Info did
not open, and Full Settings did not adjust its selected preference. Text is now
preserved for `KeySpace`; action/settings handlers accept v2's `space` name;
legacy persisted `" "` bindings normalize to `space`. Key release is explicitly
ignored, since terminal repeat/hold behavior must not depend on a release being
reported. Real v2 message tests cover all three controls and legacy binding
behavior.

Roku ECP uses finite `/keypress/Fwd` and `/keypress/Rev` requests (the official
ECP contract defines keypress as press and release; CastUI does not use
`keydown`). Media Assistant may nevertheless remain in trickplay if an
interrupted request never returns it to playback. Seek work remains coalesced
and bounded to at most six 10-second steps. The session checks cancellation,
stop and load epoch between steps. Fresh receiver status continues to reach the
TUI while a seek is in flight. An interrupted seek may send at most one
explicit correction, only for the still-owned load and after fresh ECP state:
resume PLAYING if that was the known pre-seek state, or preserve PAUSED. An
unverifiable recovery freezes display progress as unknown/stale instead of
projecting false motion. Escape, tab switch and close cancel pending/in-flight
seek and discard late replies. This fixture demonstrates bounded requests and
state recovery; it does not establish the cause of behavior on Eleanor's
physical Roku.

Qualification at code SHA `f6178cc51e709d13bfc7a11febd90ec393f871ff`:

```text
bash /tmp/check test -p=1 ./... -count=1 -timeout=180s  PASS
bash /tmp/check vet ./...                                  PASS
bash /tmp/check build -p=1 ./...                           PASS
bash /tmp/check test -race -p=1 ./internal/roku ./internal/tui ... PASS
```

The hosted Linux/Go-floor/race/protocol/native CI run is
[52938631272](https://github.com/Leonisaurov/castui/actions/runs/52938631272);
Termux Runtime is
[52938631356](https://github.com/Leonisaurov/castui/actions/runs/52938631356);
distribution is
[52938631336](https://github.com/Leonisaurov/castui/actions/runs/52938631336).
All three exact-SHA workflows completed successfully: CI 6/6, Termux Runtime
4/4 (aarch64, x86_64, armv7, i686), and distribution 5/5 (Arch plus four
Termux packages).

A Linux PTY exercised resize 40x18 → 100x40, keyboard `C` to open Settings,
SGR mouse input and `q` to exit. See
[`evidence/bubbletea-v2-space-settings-resize-mouse-40x18-to-100x40.ansi`](evidence/bubbletea-v2-space-settings-resize-mouse-40x18-to-100x40.ansi),
SHA-256 `2a5c3f49cd5dbfeefe0bce1ca487830ecbfccc4f5ba989f529c09908a8fdba05`.
The mouse bytes were injected through a PTY, not a physical mouse. Physical
Roku/receiver behavior, owner terminal, and actual remote input remain NOT
TESTED. No LAN, hardware or Android TV AVD was used.

Next: bounded Roku long-distance seek batches with real re-observation,
progress/no-progress deadlines and cancellation; then visual refinement across
compact, medium and wide layouts. Do not claim absolute Roku seek precision.


## Phase XXXIII — last-key cancellation and Roku long seek (VERIFIED)

The independent fixture audit reproduced a last-Fwd race: for a single 10→20s
adjustment, Stop or a plugin replacement could arrive while the final ECP POST
was in flight, and the returning seek then sent Play. The original multi-step
Stop test did not expose it. The added regression failed before the fix with
`late Play requests=1` for both Stop and plugin replacement. A delayed
`GetMediaPlayer` refresh also used to overwrite a replacement Load after its
HTTP response returned.

The session now gives each seek/load an epoch and cancellation context. A
context-aware command gate orders seek keypresses, Stop, Load, and explicit
remote Play/Pause/Home. Stop, close, replacement Load, ownership loss, and a
remote mode command invalidate the old token before any recovery can be sent.
Seek validates again after every ECP request, after each receiver refresh, and
before any mode correction. Stale `GetMediaPlayer` results are discarded on
Load, Stop, ownership or generation changes. A mode key is sent at most once
and only when fresh, exact-plugin receiver state proves a change is needed;
unknown state is marked stale/unknown.

Roku long seeks now use batches of at most three approximate 10s Fwd/Rev
keypresses, wait 100ms after input stops, then require a fresh known position
and at least 5s of progress in the intended direction before sending another
batch. The finite ceiling is 120 keypresses (about 20 minutes nominal) and 45s
total. Unknown position, no progress, cancellation, replacement, Stop, remote
Pause, or exhausted budget terminates the operation. The TUI passes long
Roku seeks through as one coalesced intent and allows 50s for the adapter's
45s deadline; the last pending intent remains the one to run next. These
Media Assistant/ECP fixtures do not establish physical Roku timing or absolute
seek precision.

Tests added: delayed final Fwd then Stop; plugin replacement during final Fwd;
explicit remote Pause; replacement Load; close; stale refresh after Load and
Stop; finite long seek batches with real settle interval; unknown post-batch
position; and budget rejection. The existing TUI real-v2 input, pending seek,
tab-close/switch, playback, history, and queue suites remain covered.

At code SHA `bd61b055213c693714e5af37ba3d4c12854e68db`, local commands passed:

```text
bash /tmp/check test -p=1 ./... -count=1 -timeout=240s  PASS
bash /tmp/check vet ./...                                  PASS
bash /tmp/check build -p=1 ./...                           PASS
bash /tmp/check test -race -p=1 ./internal/roku ./internal/tui -count=1 -timeout=180s PASS
```

The race command completed with `ok github.com/leonisauro/castui/internal/roku 11.528s`
and `ok github.com/leonisauro/castui/internal/tui 13.084s`. TCR used one job
and its 1 GiB reserve. Its attempts to write `/proc/<pid>/oom_score_adj` were
read-only warnings; commands exited 0. Hosted exact-code-SHA qualification
passed: CI 6/6 including Go 1.26.0
([52943056317](https://github.com/Leonisaurov/castui/actions/runs/52943056317)),
Termux Runtime 4/4 aarch64/x86_64/armv7/i686
([52943056204](https://github.com/Leonisaurov/castui/actions/runs/52943056204)),
and distribution 5/5 Arch plus four Termux packages
([52943056232](https://github.com/Leonisaurov/castui/actions/runs/52943056232)).

No LAN, physical TV, physical keyboard, or AVD was used. A real Roku and its
Media Assistant behavior remain NOT TESTED. The adapter's approximate key
step and the 120-key/45s safety ceiling are software bounds, not hardware
acceptance. Next: responsive TUI visual polish at compact, medium and wide
sizes while preserving the new bounded seek behavior.


## Phase XXXIV — same-plugin duration guard and responsive TUI (hosted qualification pending)

An adversarial receiver can replace the owned video with another item in the
same Media Assistant plugin. The new seek-path regression reported 100s for
CastUI's load and 300s on the first fresh re-observation; before the change,
the adapter sent six Fwd keys and Play and retained ownership. The same
contradiction was also tested between batches.

Roku now shares one identity comparison between regular polls and seek
re-observations: exact Media Assistant plugin ID and, when known, duration
within 2s of the owned load. A contradictory known duration invalidates the
load epoch, clears generation, cancels the seek, and prevents further Fwd/Rev
or recovery Play. Unknown duration is inconclusive, not a reason to drop
existing ownership or renew it: the seek aborts before any keypress. Tests also
cover the ±2s accepted tolerance and matching-duration long-seek path. Roku
ECP exposes no content URL/token here, so a same-plugin, same-duration external
replacement remains ambiguous and cannot be rejected from these observations
alone. Physical Roku remains NOT TESTED.

Responsive corrections are small and fixture-driven: the stacked main view
drops its optional device rail below 28 terminal rows, and queue rows truncate
to cell width. `TestPrimaryScreensStayWithinRequestedResponsiveFrames` renders
main, queue, browser and Settings at 40x18, 60x20, 80x24, 100x40 and 120x30 in
ASCII and Unicode modes and checks row/column bounds and screen landmarks.
The isolated real PTY test navigated Files → queue → Settings, recorded an
SGR mouse press/release, resized through the requested dimensions, and quit.
The captured output and instructions are in
[`docs/evidence/castui-responsive-pty-synthetic-40x18-through-120x30.ansi`](evidence/castui-responsive-pty-synthetic-40x18-through-120x30.ansi)
and its companion Markdown; the capture SHA-256 is
`5275ee008fb83381e29a741d44706bb1116a9659541f0269f48463af713aa55b`.
Fixtures use synthetic titles and temporary empty files, not user media or a
receiver.

At code SHA `113c377cadcc56083d62408717ab786155c00c29`, local Linux amd64
Go 1.27.5 commands passed under TCR (one job, 1 GiB reserve):

```text
bash /tmp/check test -p=1 ./... -count=1 -timeout=240s PASS
bash /tmp/check vet ./... PASS
bash /tmp/check build -p=1 ./... PASS
bash /tmp/check test -race -p=1 ./internal/roku ./internal/tui -count=1 -timeout=180s PASS
```

The frame-matrix test and audit-specific Roku tests passed in the full suite.
The PTY capture was produced from a compiled test binary after
`bash /tmp/check test -c -p=1 -o /tmp/castui-tui-pty.test ./internal/tui`;
the isolated controlling-PTY driver completed with `pty_rc=0 bytes=8490`.
The exact-SHA hosted qualification passed: CI 6/6, including Go 1.26.0
([run 52945764151](https://github.com/Leonisaurov/castui/actions/runs/52945764151));
Termux Runtime 4/4 for aarch64, armv7, i686 and x86_64
([run 52945764137](https://github.com/Leonisaurov/castui/actions/runs/52945764137));
and distribution 5/5 ([run 52945764156](https://github.com/Leonisaurov/castui/actions/runs/52945764156)).
No release, merge, hardware, AVD, or LAN action was performed.

## Phase XXXV — pin selected media identity (VERIFIED)

Independent audit found that `/media` capabilities retained only a pathname;
after selection, replacing that path could make the same capability serve
different bytes. `SetFile` now opens the chosen file once, validates regularity
and nonzero size with `f.Stat`, and pins that descriptor. Each GET/HEAD request
leases the selected descriptor and gets its own `io.SectionReader`, so
concurrent byte ranges do not share offsets. Reload rotates the token and
retires the old descriptor after in-flight requests finish; `Close` uses the
same lease cleanup. Failed reloads leave the previous selection intact.

The HTTP server now bounds request headers to 16 KiB, header reads to 5s, and
idle keep-alive to 90s. No write or full-body read timeout is set, so a long
media stream is not cut off by those limits. Server logs continue to omit the
capability query token and source path; file-open errors returned by
`SetFile` are now path-free.

Tests reproduce path rename/replacement and symlink retargeting; both GET and
HEAD keep the original selected file identity. Additional fixtures check four
simultaneous byte ranges, token rotation on reload, active-request completion
across reload, and descriptor close after reload/Close. Existing DLNA headers,
Cast CORS, range behavior, and token checks remain covered. Local Go 1.27.5
Linux/amd64 results under TCR (one job, 1 GiB reserve):

```text
bash /tmp/check test -p=1 ./internal/media -count=1 -timeout=60s PASS
bash /tmp/check test -race -p=1 ./internal/media -count=1 -timeout=90s PASS
bash /tmp/check test -p=1 ./... -count=1 -timeout=120s PASS
bash /tmp/check vet ./... PASS
bash /tmp/check build -p=1 ./... PASS
```

Exact code checkpoint `bb7f6f82bf1133331051ef730bc27c6acb58d632` is pushed to
`work/product-maturation-distribution`. Hosted exact-SHA qualification passed:
[CI 6/6, including Go 1.26.0](https://github.com/Leonisaurov/castui/actions/runs/52948213435),
[Termux Runtime 4/4 across aarch64, armv7, i686 and x86_64](https://github.com/Leonisaurov/castui/actions/runs/52948213461),
and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52948213506).
The Roku official ECP `query/media-player` contract exposes
player state, position and running time, but not a stable item identity for
current playback. Its `contentID` launch parameter is sender-defined input,
not a receiver-side identity observation. Therefore same-plugin/same-duration
replacement remains ambiguous; seek and finish ownership stay fail-closed.
Physical Roku, receiver, terminal and network playback remain NOT TESTED.
Phase XXXVI adds those PTY captures and guards FIFO opens; see below.

## Phase XXXVI — nonblocking media selection and interactive terminal proof

The FIFO audit found that `SetFile` could block while opening an unconnected
FIFO. It now performs a preliminary `Stat` rejection, opens Unix candidates
with `O_NONBLOCK`, then validates the opened descriptor as a nonempty regular
file and checks `os.SameFile` against the preliminary path identity. This
retains the descriptor-pinned selection from Phase XXXV while rejecting a FIFO
or symlink-to-FIFO without waiting for a writer. The non-Unix helper keeps the
portable open path and applies the same descriptor validation. New regression
`TestAuditSetFileRejectsFIFOWithoutWaitingForWriter` verifies both FIFO cases
return within 250ms; prior rename/replacement, symlink retarget, range,
concurrency, reload and close tests remain in place.

Real isolated controlling-PTY interactions now cover Settings, queue and
remote control at 40x18 and 100x40. Keyboard opened Settings and queue; Right
changed the image backend to `none`, and the PTY test reloaded config to check
that the preference persisted. A real mouse click on the synthetic remote's
Pause control produced exactly one Pause command. Each run checked Bubble Tea's
reported rows and columns and captured the terminal renderer through the
window screenshot path. Six PNGs are checked in under `docs/evidence/`:

* `castui-pty-settings-40x18.png` — backend `none` visible after changing it.
* `castui-pty-queue-40x18.png` and `castui-pty-remote-40x18.png`.
* `castui-pty-settings-100x40.png`, `castui-pty-queue-100x40.png` and
  `castui-pty-remote-100x40.png`.

The PTY test uses temporary/synthetic queue titles and a fake remote session;
it never contacts a receiver. Exact terminal commands and results:

```text
stty cols 40 rows 18
CASTUI_PTY_INTERACTION=1 CASTUI_PTY_EXPECT_SIZE=40x18 TERM=xterm-256color ../.castui-tui-pty.test -test.run '^TestPTYVisualProofSettingsQueueRemote$' -test.v
--- PASS: TestPTYVisualProofSettingsQueueRemote (14.90s)
PASS

stty cols 100 rows 40
CASTUI_PTY_INTERACTION=1 CASTUI_PTY_EXPECT_SIZE=100x40 TERM=xterm-256color ../.castui-tui-pty.test -test.run '^TestPTYVisualProofSettingsQueueRemote$' -test.v
--- PASS: TestPTYVisualProofSettingsQueueRemote (41.24s)
PASS
```

The later compact run retaking the Settings image with the changed value also
passed (`--- PASS: TestPTYVisualProofSettingsQueueRemote (14.90s)`). Local
Go 1.27.5 full suite, media race, vet and build passed before the PTY captures;
the new real-PTY test is intentionally gated and is also skipped in ordinary
CI unless `CASTUI_PTY_INTERACTION=1` is set. PNGs are real terminal screenshots,
not mockups. A native TUI design/PTY skill was not present in the selected
skills catalog. Physical terminal behavior, receiver playback and Roku remain
NOT TESTED.

## Phase XLVI — per-device artwork in real PTY and identity merge

The independent archive `castui-d124-artwork-override-independent.zip` was
materialized and its SHA-256 checked as
`fb59978a1ffff0ef80d454948602ae08aeebb36eecd8b8344672bba4b228b95d`. Its
two-video frame test passed with global `off/none`, device A `auto/unicode`
and a decoded/drawn 1412-byte frame, and device B inheriting `off/none` with
zero frame bytes. Synthetic clips were generated locally by ffmpeg.

The production Bubble Tea F1 view was driven in a real controlling PTY at
40x18 and 100x40. Each run displayed a decoded red Alpha frame, Tab switched
to a decoded blue Beta frame, and Shift+Tab returned to Alpha; the test then
asserted the two stable physical IDs, media URLs, queue contents and playback
states were unchanged. Both runs passed and logged `alpha=1412B red frame,
beta=1412B blue frame`. Separate real F2 PTY runs at both sizes drove Tab and
Enter to Left, Ctrl+Down and Enter to Down, ignored right and middle clicks,
and accepted one left click on Home. They passed with the exact fixture
command list `[left down home]`.

Added `TestDeviceAppearanceOverrideSurvivesCapabilityMerge`: merging a newly
discovered Cast capability into an existing Android TV Remote workspace keeps
the stable physical identity and both per-device appearance overrides, while
preserving its active session and media URL/title. It passes alongside
`TestUnifiedDeviceShowsStreamingAndRemoteCapabilities` and the stable-identity
refusal test. Independent real-frame output was
`global=off/none A=auto/unicode A_frame_bytes=1412 A_drawn=true B=off/none
B_frame_bytes=0 B_drawn=false`.

Browser previews intentionally remain global: they preview a selected local
file before it belongs to a playback device, so there is no stable device
identity to select an override. F1 playback artwork resolves the current
device override. No browser setting was changed. The desktop PTY was observed
live; PNG export is not claimed. Physical Roku, LAN, physical terminals and
Kitty/SIXEL remain NOT TESTED.

Focused tests passed with
`GOMAXPROCS=1 GOMEMLIMIT=768MiB bash /tmp/check test ./internal/tui -run
'^(TestIndependentDeviceOverridesActualFrames|TestPTYDeviceArtworkOverrideFrames|TestDeviceArtworkPreferencesInheritAndPersistByStableID|TestDeviceAppearanceSettingsRequireStableIdentity|TestUnifiedDeviceShowsStreamingAndRemoteCapabilities)$'
-count=1 -v` (the environment-gated PTY test skips without an allocated PTY;
its two interactive PTY runs passed separately). The new merge test passed
with `GOMAXPROCS=1 GOMEMLIMIT=768MiB bash /tmp/check test ./internal/tui -run
'^TestDeviceAppearanceOverrideSurvivesCapabilityMerge$' -count=1 -v`.

Next viable Cloud slice: improve user-visible Roku seek uncertainty and
recovery status using existing fresh-observation and bounded-batch states,
with deterministic loopback ECP fixtures. Official ECP status has no stable
per-item identity, so Cloud cannot establish the physical item or test a real
receiver. Keep same-app/same-duration replacement fail-closed; do not claim
absolute seek or hardware behavior. Browser per-device appearance remains out
of scope because previews do not have a device owner.

## Phase XLVII — Roku seek recovery requires confirmed movement

Adversarial reproduction found a specific false-recovery path. With a fresh,
owned PLAYING observation, the loopback Media Assistant fixture accepted three
Fwd requests but held position at 10s and changed to PAUSED. Before the fix,
the no-progress branch sent `Play` and reported
`keys=[Fwd Fwd Fwd Play]`. A pause without movement can be user initiated or an
unexpected trickplay state; the adapter now freezes the position as unknown
and does not resume. The regression
`TestRokuSeekDoesNotResumeAfterPauseWithoutConfirmedProgress` passes after
failing on that exact pre-fix result.

Recovery after a partial acknowledgement or timed-out HTTP response is allowed
only after a fresh, owned observation confirms at least one approximate step
of movement toward the requested target. Tests cover a receiver-accepted Fwd
whose 3s HTTP response times out, and an accepted Fwd returning HTTP 502; both
show only one Fwd and one Play after the receiver reports the new position at
20s. An accepted-but-no-progress pause shows no Play. Existing adapter tests
cover Stop, remote Pause, replacement, close, unknown position, contradictory
plugin/duration, stale response and bounded re-observation; cancellation
invalidates the generation before another Fwd, recovery Play or Home can be
issued.

F1 errors now show the compact action `Roku: búsqueda incierta; pulsa r`.
Pressing `r` performs an explicit status query and does not send Play, Pause,
Stop or seek. In a real controlling PTY at 80x24, I pressed Right, observed
PAUSED at the still-confirmed 10s with `Fwd=1 Rev=0 Play=0`, pressed `r`, then
quit. The PTY test logged `statusQueries=12; confirmed paused at 10s`; its one
Home was sent only by the user-requested `q` shutdown. Synthetic ECP fixture,
not Roku hardware. The PTY output was observed live; no PNG artifact is
claimed.

`GOMAXPROCS=1 GOMEMLIMIT=768MiB bash /tmp/check test ./internal/tui -run
'^(TestRokuSeekFailureOffersStatusRefreshWithoutPlaybackCommand|TestRokuPartialAckRecoveryUsesObservedPosition|TestRokuDeliveredTimedOutFwdRecoversOnlyAfterFreshProgress|TestRokuSeekDoesNotResumeAfterPauseWithoutConfirmedProgress)$'
-count=1 -v` passed. The PTY flow used
`CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_SEEK_RECOVERY=1 CASTUI_PTY_EXPECT_SIZE=80x24
./castui_tui.test -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.v` with
actual Right, `r`, and `q` input. Local qualification passed on code checkpoint `bc175f48a96d2b9551ace2d8e98b53e7110cf7bb`: `GOMAXPROCS=1 GOMEMLIMIT=768MiB bash /tmp/check test ./... -count=1`, `... test -race ./internal/roku ./internal/tui -count=1`, `... vet ./...`, and `... build ./cmd/castui` (all exit 0). Hosted workflows on that exact code SHA passed: [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/53054967927), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/53054967971), and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/53054967924). The source SHA reported by all three runs was `bc175f48a96d2b9551ace2d8e98b53e7110cf7bb`.

ECP cannot prove item identity when an external replacement uses the same
Media Assistant plugin and duration. No recovery path can resolve that
ambiguity. Absolute 10s seek accuracy, physical timeout semantics, physical
Roku, LAN, and hardware terminal behavior remain NOT TESTED.

The descriptor pins file identity but does not freeze bytes if another process
modifies the same inode in place; CastUI does not copy entire media files.
Physical hardware, LAN and release actions were not used. Exact source SHA
`735ec4f7be05ba51ea80f9617d051a33c54b09eb` passed hosted [CI 6/6, including
Go 1.26.0](https://github.com/Leonisaurov/castui/actions/runs/52951527236),
[Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52951527241),
and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52951527246).
All run records were queried by this exact commit SHA and completed successfully.
Next: continue UX refinement against these actual captures and identify the
next responsive improvements before another hosted checkpoint.

## Phase XXXVII — compact remote and viewport-safe controls

Compact remote mode now uses a nine-line body in terminals up to 20 rows.
It keeps the LCD, D-pad, transport, Stop, volume/mute/sound controls, seek
progress and a short keyboard hint visible at 40x18. Compact button labels now
reuse the configured/glyph-aware button definition, so the D-pad does not
disappear when the narrow layout is active. Dedicated Settings shows its four
tabs with numeric access, shorter labels and a scroll window that follows the
selected binding; compact queue rows use two lines and keep the selected item
in view. Main and inline remote hit testing rejects clicks beyond the current
viewport, including controls that are clipped by the main screen.

Fixture tests cover 40x18 compact button and seek visibility, focus retained
on Vol+ across a 100x40 to 40x18 model resize, Settings selection/scroll, and
rendered geometry in Unicode and ASCII. Off-screen inline buttons must reject
hits. A real controlling PTY run at 40x18 navigated Settings to binding 24/24,
changed and reloaded the image backend as `none`, selected the second queue
item, traversed all 18 enabled remote controls, clicked Pause once, and clicked
an empty visible area without sending another command. Observed output:

```text
real PTY verified 40x18; last Settings binding=24/24; remote focus visited=18/18; visible click commands=[pause]
--- PASS: TestPTYVisualProofSettingsQueueRemote (50.68s)
PASS
```

The PTY produced live terminal screenshots at 40x18 and 100x40. The 40x18
remote PNG predates the final D-pad label-only fix; the final label is checked
by `TestCompactRemoteShowsEveryPrimaryButtonAndProgress` and was visibly
observed in the live PTY before its dimensions drifted. At 100x40 the frames
were captured before a later window-manager resize changed the PTY to 134x51.
An attempted test with the stale 100x40 expectation correctly failed
with `PTY reported 134x51, expected 100x40`; it is not counted as a 100x40
interactive PASS. The model-level bottom-focus resize test and exact 40x18 PTY
flow pass. The final D-pad label fix is covered by the Go suite and current
rendered-geometry fixtures; the selected desktop could not provide a stable
18-row terminal viewport for a second clean mouse replay after its window
geometry drifted. See `docs/evidence/castui-pty-*-after.png` for the real
40x18/100x40 frames captured during this work; these are terminal screenshots,
not mockups. No physical terminal, receiver or LAN was used.

Final local checks on the source changes:

```text
bash /tmp/check test -p=1 ./internal/tui -run 'TestGeometryMatchesRendering|TestResizeInvalidatesLayout|TestCompactRemote|TestCompactSettingsViewport' -count=1 -timeout=90s
ok github.com/leonisauro/castui/internal/tui 0.060s

bash /tmp/check test -p=1 ./... -count=1 -timeout=180s
ok github.com/leonisauro/castui/internal/tui 8.270s
PASS (all packages)
bash /tmp/check vet ./... PASS
bash /tmp/check build -p=1 ./... PASS
```

Next increment: Roku long-distance seek batches with bounded commands,
receiver re-observation and no-progress/cancel coverage. Keep 10-second ECP
Fwd/Rev granularity explicit; do not claim absolute seek or physical Roku
qualification.

Hosted qualification for code SHA `a9ed5ce88a8928c9333b30a8c5e586c46a3ab3ca`:
CI [52957531229](https://github.com/Leonisaurov/castui/actions/runs/52957531229)
PASS, distribution [52957531155](https://github.com/Leonisaurov/castui/actions/runs/52957531155)
PASS, and Termux Runtime [52957531209](https://github.com/Leonisaurov/castui/actions/runs/52957531209)
PASS (four architecture jobs). All three records report that exact code SHA.
Termux emitted the existing Node 20 deprecation annotation; all architecture
jobs completed successfully.

## Phase XXXVIII — F1 artwork and playback PTY checkpoint (local)

F1 now falls back to a real local ffmpeg frame for video that has no
media-specific sidecar or embedded artwork. A media-specific sidecar has
precedence over generic cover/folder images. The new Appearance setting
`fotograma de vídeo` is `auto` by default, including migrated configs, and can
be disabled (`off`). The existing ffmpeg helper is bounded and local-only;
missing/unsupported extraction keeps the ordinary fallback tile. Playback
replacement/stop cancels thumbnail work, and result identity still checks tab,
generation and path.

A new opt-in test runs the production Bubble Tea F1 against a loopback-only
Roku ECP fixture and generated synthetic MP4 through a real PTY. The terminal
was set to the exact requested dimensions, the synthetic thumbnail was visibly
rendered, Right produced a 10s seek confirmed by the fixture status, and the
released gesture remained finite. Observed output:

```text
real F1 PTY 100x40 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame
--- PASS: TestPTYF1SyntheticRokuPlayback (16.30s)
PASS

real F1 PTY 40x18 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame
--- PASS: TestPTYF1SyntheticRokuPlayback (13.15s)
PASS
```

Commands (run from `/workspace/castui` in the Cloud terminal after compiling
the test binary through the local TCR guard):

```text
stty cols 100 rows 40
CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_EXPECT_SIZE=100x40 TERM=xterm-256color ./.castui-pty-playback.test -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.v -test.timeout=120s
stty cols 40 rows 18
CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_EXPECT_SIZE=40x18 TERM=xterm-256color ./.castui-pty-playback.test -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.v -test.timeout=120s
```

The actual desktop terminal screenshots showed the red synthetic thumbnail and
updated 00:20 progress at 100x40 and 40x18. The PTY gesture check exercised a
Right press; drag was not counted as PTY-verified here. Existing deterministic
fixtures cover preview/release, coalescing, fine/coarse behavior, cancellation,
late status and receiver-confirmed progress. No physical Roku, LAN, owner
media, Kitty/SIXEL output or real-world artwork was tested. The selected skill
catalog had no TUI/Bubble Tea/mousebot skill. Guidance checked against the
official Bubble Tea v2 migration guide and official Roku remote references.

Next increment: F2 remote visual/interaction redesign informed by the owner's
remote screenshot and official Roku remote conventions: visible D-pad/OK,
Back/Home/Options, replay/transport and volume groups, capability-specific
controls only, configurable layout/shortcuts, then actual keyboard and mouse
PTY coverage at compact and wide sizes.

## Phase XXXIX — F2 remote controls and configurable layout (local)

The standalone F2 remote now uses a wider but capped body on wide terminals and
labels the navigation, D-pad, playback, volume and progress groups. Compact
40x18 geometry keeps the same useful controls visible. `Settings > Appearance`
can persist physical or compact layout; existing `Settings > Teclas` continues
to configure shortcuts and per-device labels remain in `remote_layouts`.
Controls remain capability-gated; no streaming-service shortcuts or pretend
capabilities were added.

Real controlling PTYs showed the F2 view at both dimensions. At 100x40 the
expanded layout displayed its group hierarchy; 40x18 displayed the compact
control surface. Tab/Enter sent a single `ok` to the synthetic Roku remote in
each run:

```text
real F2 PTY 100x40; remote layout=physical; synthetic explicit commands=[ok]
--- PASS: TestPTYF2RemoteDesign (38.10s)
PASS

real F2 PTY 40x18; remote layout=physical; synthetic explicit commands=[ok]
--- PASS: TestPTYF2RemoteDesign (10.25s)
PASS
```

The earlier PTY remote flow exercised a real visible mouse click and the
current geometry suite verifies click hit-target equivalence; this new pair
used keyboard input. The 40x18 PTY automatically selected compact geometry
because of its height. Physical Roku, physical mouse behavior for this exact
layout, and any streaming service remain NOT TESTED.

The combined local qualification after Phase XXXIX was run through TCR with
one Go job and a 1 GiB reserve (Go 1.27.5):

```text
bash /tmp/check test -p=1 ./... -count=1 -timeout=240s
ok github.com/leonisauro/castui/internal/tui 38.321s
ok (all packages)

bash /tmp/check vet ./... PASS
bash /tmp/check build -p=1 ./... PASS
```

TCR printed its environment warning that `/proc/<pid>/oom_score_adj` is
read-only; its 1 GiB free-memory guard remained active. The exact hosted
qualification below will be recorded after the F2 checkpoint is pushed.

The first hosted race run on code SHA `47dcbd49a77f8fd0ab617676bdcd4edb1b789bbf`
exposed a timing flaw in `TestRemoveCancelsPairSessionBeforeCredentialCleanup`:
the cleanup callback sampled a channel the test goroutine closed only after the
tracked wrapper returned. `pairingOperation.done` already followed the
transport `PairSession.Finish` and close. The fixture now signals at the end of
the blocking transport `Finish` method itself, which is the lifetime boundary
that removal must await. This retains the ordering assertion and removes the
extra scheduler-dependent wrapper gap. Local `go test -race` passed the case
10/10 and the full `internal/devicesvc` race package. A fresh hosted run on the
next checkpoint is required to qualify this correction.

Final hosted qualification for source checkpoint
`e2b12ffccb75f97e4303a1547b448d73fdff2df7` is exact-SHA PASS:

```text
CI 53033012144: 6/6 success
  Native Linux build and non-network smoke: success
  Local protocol fixture tests: success
  Minimum supported Go 1.26.0: success
  Go test suite: success
  Selected race tests: success
  Formatting and static validation: success
Termux Runtime 53033011987: 4/4 success
  aarch64, armv7, i686, x86_64: success
Distribution packages 53033011979: 5/5 success
  Arch Linux x86_64, Termux .deb arm/aarch64/i686/x86_64: success
```

The earlier race failure was confined to the test's completion signal and was
resolved in the retained fixture before these runs. No workflow was rerun
manually and no other branch or release target was changed.

## Phase XL — Roku Options and Instant Replay controls (local)

F2 now names the Roku `Info`/star control as `Options`, gives the physical
Replay slot to an explicit `CmdReplay`, and maps that command to Roku ECP's
`InstantReplay` keypress. The old `Previous` control remains in the slot for
receivers that do not advertise Replay. Replay is not inferred from coarse
legacy Transport capability; this requires exact command-level advertisement.
The `e` shortcut is configurable in `Settings > Teclas`, and the existing
per-device label and physical/compact layout settings remain in effect.

This change adds no branded service shortcut. Roku's ECP endpoint accepted the
official key path in a loopback fixture. Whether a specific Roku model or active
channel performs a ten-second replay is hardware/app-dependent and NOT TESTED.

Local validation via TCR, Go 1.27.5, one job and a 1 GiB reserve:

```text
bash /tmp/check test ./... -count=1
ok github.com/leonisauro/castui/internal/tui 39.834s
ok github.com/leonisauro/castui/internal/websocket 0.004s
PASS (all packages)
bash /tmp/check vet ./... PASS
bash /tmp/check build ./cmd/castui PASS
```

Focused checks passed for official ECP mapping, capability-specific slot
selection, non-invention under coarse caps, and compact/expanded remote layouts.
The recorded F2 real PTY runs at 100x40 and 40x18 are from the immediately prior
layout checkpoint; they have synthetic remote state and do not verify the
newly added Replay key on hardware. The exact source SHA
`02518a6c39f87f6ff85beb8ce21edf1de3e52425` passed hosted CI 6/6 (run
`53035833553`), Termux Runtime 4/4 (`53035833547`) and distribution 5/5
(`53035833564`). The workflow includes Go 1.26.0, selected race tests,
protocol fixtures, all four Termux Runtime architectures and all five package
targets. Physical Roku Replay behavior remains NOT TESTED.

## Phase XLI — short video frame and Roku F1 long seek

The independent audit archive `castui-02518-f1-independent.zip` was fetched
from the private Library and checked against SHA-256
`255d9fbab4161bbd663efba2716540e960ce40709bc7f49be96c6ba65d21ee8d` before
reading its source. Its real-ffmpeg 0.4-second synthetic-video test reproduced
`frame_bytes=0` / no decodable preview frame. `GenerateVideoThumbnail` now
retries at timestamp zero only when the one-second attempt yields no frame;
both attempts share the same four-second context deadline. The independent
replacement test confirms rejected B preserves A, late A cannot replace B,
and actual generated images remain distinct. A follow-up native test covers
0.4s and 2s synthetic video and confirms source bytes are unchanged.

Auto/off changes on active video artwork now invalidate and cancel pending
generated results, reload under the new setting, clear generated frames when
auto is turned off, and preserve explicit sidecar/embedded art. TUI tests cover
both pending-result invalidation and explicit cover preservation.

Roku F1 long-drag uses finite ECP batches, owned session reobservation,
per-operation deadlines, cancellation and no-progress/unknown-position stops.
A deterministic loopback ECP/TUI drag toward 400s from 10s reports:

```text
F1 drag target=400s confirmed=6m40s Fwd=39 Play=1 statusQueries=17
```

The UI identifies target/pending, estimated and observed TV position plus
observation age separately. Real Bubble Tea program PTY checks ran against
synthetic local video and loopback ECP at both requested terminal geometries:

```text
real F1 PTY 100x40 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame
--- PASS: TestPTYF1SyntheticRokuPlayback (65.96s)
PASS
real F1 PTY 40x18 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame
--- PASS: TestPTYF1SyntheticRokuPlayback (9.48s)
PASS
```

Local gates on source passed: `bash /tmp/check test ./... -count=1` (all Go
packages; TUI 44.241s), `bash /tmp/check vet ./...`, and
`bash /tmp/check build ./cmd/castui`. TCR used Go 1.27.5, one job, and its
1 GiB free-memory guard; it warned that `oom_score_adj` is read-only in this
container, but did not disable the guard. The hosted CI, Termux Runtime and
distribution runs for the pushed exact code commit are appended below after
qualification. Real Roku, receiver-app behavior, owner terminal, physical
mouse, Kitty/SIXEL and LAN remain NOT TESTED.

### Phase XLI hosted-runner adjustment

The first CI run for `b450e9c89aa2de00dfbc38b6404e2f46533865fd`
found that four artwork tests assumed optional `ffmpeg` existed on the hosted
Linux runner. Production ffmpeg remains optional. Settings invalidation and
explicit-sidecar tests now use synthetic message/path fixtures and do not need
ffmpeg; tests whose assertions require real encoded video call `t.Skip` when
ffmpeg is absent. Local real-ffmpeg qualification still passes. Corrected
source SHA `24c2928b9e74c712c7d1ba0e9777ad834971e612` passed the complete
hosted qualification: CI 6/6
([53039730023](https://github.com/Leonisaurov/castui/actions/runs/53039730023)),
Termux Runtime 4/4
([53039730015](https://github.com/Leonisaurov/castui/actions/runs/53039730015)),
and distribution 5/5
([53039730067](https://github.com/Leonisaurov/castui/actions/runs/53039730067)).
This exact source SHA is the qualified checkpoint; `b450e9c` is superseded
because of the optional-ffmpeg test assumption above.

## Phase XLII — global artwork settings and F2 labels (in qualification)

An independent two-tab test reproduced global artwork `off` clearing the
active video's generated frame while leaving a background tab's generated
frame cached and visible. The preference reload now invalidates/reloads every
loaded local video tab; explicit sidecar/embedded artwork is preserved. One
shared artwork slot bounds extraction across tabs, including a burst of
commands from a setting change. Tests cover Auto→off→Auto with delayed results,
background-tab clearing, tab closure before a result returns, explicit art,
and ffmpeg failure/fallback. The provided audit archive was SHA-256 checked as
`b104bc0acf570cc4ee78e3724299c6cafb7ae6063f145f478abb71cfd27d28fa`.

F2 group headings and the Stop/unmute labels now use consistent Spanish
terminology while retaining the existing capability-gated remote actions and
physical-style grouping. A real 100x40 Bubble Tea PTY on the updated binary
showed two fixture `ok` commands, one after Tab/Enter and one after a mouse
click. A 40x18 run had passed for this layout before this label-only change;
the current desktop automation could not relaunch the compact test because its
clipboard paste timed out. Earlier real 40x18 captures and tests therefore
remain the compact-layout evidence; they are not a fresh capture of these
translated labels.

Roku F1 session tests now exercise three distinct seek gestures and confirm no
additional Fwd/Rev commands after each gesture is released. This complements
existing tests for repeated key input, delayed observations, timeout, and Stop
cancellation. These are loopback ECP fixtures and make no physical-remote
claim. Roku, LAN, physical terminal input and Kitty/SIXEL remain NOT TESTED.

At this checkpoint, `bash /tmp/check test ./... -count=1`,
`bash /tmp/check vet ./...`, and `bash /tmp/check build ./cmd/castui` passed
under Go 1.27.5/TCR with one build job and the 1 GiB reserve. Exact source
SHA `8025b42f37d549020dbed125d1c334c0087f06cb` passed hosted CI 6/6
([53042649129](https://github.com/Leonisaurov/castui/actions/runs/53042649129)),
Termux Runtime 4/4
([53042649092](https://github.com/Leonisaurov/castui/actions/runs/53042649092)),
and distribution packages 5/5
([53042649104](https://github.com/Leonisaurov/castui/actions/runs/53042649104)).
All workflow runs were triggered by push and their head SHA equals the source
SHA above. The warning that `oom_score_adj` is read-only did not disable TCR's
resource guard. This qualifies the synthetic, cross-tab setting behavior and
hosted packaging gates, not physical receiver or terminal behavior.

## Phase XLIII — focused F2 remote activation

The independent audit bundle `castui-8025-focus-independent.zip` was
materialized and its SHA-256 verified as
`edd939cf3e838bc29f53906f6d93caac48d61c9aff48115676ffb24cf4f7a624`.
Its reproducer showed that Enter on visibly focused Home sent D-pad OK. Enter
and Space now activate the enabled, visible focused control; plain arrows
remain direct D-pad commands, while Tab/Shift+Tab and Ctrl+arrows move focus.
Unsupported capabilities and viewport changes normalize or clear focus, and
mouse hit testing remains limited to rendered controls. Clicking a visible
control and keyboard-activating the same control dispatch the same command.

Tests include the original independent reproduction, a real Bubble Tea v2
`KeySpace` message, focus on Home/OK/Play, Ctrl+Down followed by Enter, plain
Right, capability removal, undersized resize, off-viewport clicks, and matched
keyboard/click activation at 40x18 and 100x40. Real desktop PTY runs used the
production Bubble Tea view with a synthetic Roku session. At both sizes the
user sent Tab/Enter (Left), Tab/Ctrl+Down/Enter (Down), and clicked Inicio
(Home); the test asserted exactly `[left down home]` and passed. Actual
terminal frames were displayed in the session. Saving a PNG from the shell
was unavailable because the shell cannot access the desktop X server; no
image file is claimed as a repository artifact.

An explicit Alpha→Beta target-switch fixture also passes. Opening another
device clears prior focus, and Enter after the switch dispatches only the new
device's compatible focused control; both remote sessions remain independent
and the playback tab is unchanged.

`bash /tmp/check test ./... -count=1`, `bash /tmp/check vet ./...`, and
`bash /tmp/check build ./cmd/castui` passed under Cloud/TCR. Physical Roku,
LAN, and physical terminal behavior remain NOT TESTED. This increment changes
remote focus activation and evidence only; it does not change playback or
claim physical receiver behavior.

Exact pushed source SHA `a13b3015941992681824eb573487e05c2cc7e7a8` passed
hosted CI 6/6 ([53046792887](https://github.com/Leonisaurov/castui/actions/runs/53046792887)),
Termux Runtime 4/4 ([53046792814](https://github.com/Leonisaurov/castui/actions/runs/53046792814)),
and distribution 5/5 ([53046792874](https://github.com/Leonisaurov/castui/actions/runs/53046792874)).
The three push-triggered run records were read after completion; each job
conclusion was `success` and each run head SHA matched the source SHA.

## Phase XLIV — F2 accepts primary clicks only

The independent audit bundle `castui-a13b-mouse-button-independent.zip` was
verified at SHA-256
`bfd995dafb91a1d5cbf12dffb8dac4bafef505375388ab8252869d78a4983c3e`.
Before the change, right and middle clicks on Home each dispatched `[home]` at
40x18 and 100x40. F2 remote buttons and its seek surface now accept only a
left-button press; release, wheel, right and middle events are ignored. Opening
a different remote target and resizing also invalidate the prior hit geometry
before a new frame is rendered.

`bash /tmp/check test ./internal/tui -run '^(TestIndependentF2OnlyPrimaryMouseActivates|TestRemoteMouseRejectsOldLayoutAfterResizeAndDeviceSwitch|TestRemoteVisibleClickAndKeyboardActivationMatchAtBothSizes|TestMainSeek.*|Test.*Seek.*Mouse.*)$' -count=1 -v` passed. At both sizes the independent test observed no command for right/middle/release/wheel and exactly `[home]` for left. The resize/device-switch fixture verifies old coordinates dispatch nowhere and fresh Beta geometry sends only `[up]` to Beta. `bash /tmp/check test ./internal/tui -count=1` passed in 44.132s.

The wide 100x40 real desktop PTY flow passed with `[left down home]`. A fresh compact relaunch was blocked by the desktop automation bridge's inability to focus the terminal text field after duplicate terminal windows; no fresh 40x18 PTY result is claimed for this increment. Compact and wide model tests passed. No physical remote, LAN or receiver was used; these are synthetic sessions.

## Phase XLV — per-device artwork preferences

Settings now has two additional controls for the current stable physical
device: video-frame extraction and image backend. `global` removes that field's
override and inherits the existing global value. Preferences are keyed by
stable physical ID only; endpoint-derived/provisional identities cannot create
or apply an override. Config remains additive and compatible with existing
files, and the device map contains no endpoint URL, host, or credential data.

Artwork extraction resolves the effective setting per playback tab. Turning
off a device clears its generated frame and cancels pending work for that
identity; explicit sidecar/embedded covers remain available. Other tabs retain
their own setting. Backend rendering uses the same effective per-device value.
No session, media URL, playback state, or queue is recreated or changed. The
five settings rows are kept within the existing 40x18 frame by removing a
redundant renderer note; `global` is visible as the inheritance state.

Tests cover legacy/global defaults, config sanitization, two stable device IDs,
per-device opt-out and inheritance, Settings persistence/removal, provisional
identity refusal, and the existing global multi-tab artwork tests. A first
full `./...` run exposed a one-row compact Settings overflow; after removing
that redundant note, `GOMAXPROCS=1 GOMEMLIMIT=768MiB bash /tmp/check test ./... -count=1`
passed across all packages. This slice has synthetic file and device fixtures;
real terminal image protocol rendering and physical Roku behavior remain
NOT TESTED.

## Phase XLVIII — bound Roku recovery to plausible progress

The independent overshoot archive was materialized from Library ID
`libfile_85a0e93678688191a7baa12be46f620f`; verified SHA-256
`5c2142b6241e62105d4059b64cbb1ae8782adb535ff1ce253beea313cf4ffef1`.
Its two HTTP-loopback reproductions failed before this correction: Fwd from
10s toward 40s observed 90s and Rev from 90s toward 60s observed 10s, yet each
sent `Play`. The independent test is retained in
`internal/tui/independent_seek_overshoot_test.go`.

Recovery now requires a fresh sample from the still-owned generation, at least
5s of movement toward the target, a displacement bounded by the number of
possibly delivered ECP keys, and no overshoot beyond Roku's approximate 5s
tolerance. The same predicate gates acknowledged batches and partial-ack
recovery. An invalid sample cannot trigger another correction batch or
automatic Play/Pause. Reaching the finite key budget without reaching the
target returns an error and does not resume playback. A definite 4xx response
is treated as refusal; 5xx and transport timeout remain ambiguous and require
fresh status before any mode recovery.

Fresh but implausible receiver position/state remains visible and is tagged
`SeekRecoveryUncertain`; it is distinct from a genuinely unknown position.
F1 progress text shows the TV sample plus `recuperación incierta`, or the
unknown sample plus the same recovery marker, and offers `r consultar TV` as a
read-only status refresh. No ECP ownership identity is
inferred from the position. Same-plugin/same-duration replacement remains
unidentifiable. The added tests cover both archived overshoots, a normally
acknowledged overshoot, budget exhaustion, 403 refusal, no-progress pause,
valid partial acknowledgement/timeout recovery, and the F1 label distinction.

Local Go qualification was not run: TCR failed admission after five attempts
to acquire its CPU group (`no se pudo adquirir un grupo de CPUs`); per
`AGENTS.md`, no retry was made. Formatting and `git diff --check` completed.
The first hosted run on `4820668eeb9da4da9ab9ebe23c57e654ce72a99e` passed
distribution 5/5 ([53056709320](https://github.com/Leonisaurov/castui/actions/runs/53056709320)) but CI, race, and Termux fixtures exposed three legacy tests still expecting the old unknown-position behavior or error text. Those test expectations now match the known-sample/uncertain contract. Follow-up SHA `3607039222a777957301081cf8c54e11d4427a0a` passed hosted CI 6/6 ([53057866511](https://github.com/Leonisaurov/castui/actions/runs/53057866511)), Termux Runtime 4/4 ([53057866619](https://github.com/Leonisaurov/castui/actions/runs/53057866619)), and distribution 5/5 ([53057866498](https://github.com/Leonisaurov/castui/actions/runs/53057866498)). The final safe-recheck UX refinement is SHA `71d147254835824ee74954dfcf61a4659005a263`; it passed CI 6/6 ([53058796730](https://github.com/Leonisaurov/castui/actions/runs/53058796730)), Termux Runtime 4/4 ([53058796709](https://github.com/Leonisaurov/castui/actions/runs/53058796709)), and distribution 5/5 ([53058796692](https://github.com/Leonisaurov/castui/actions/runs/53058796692)). Go 1.26.0 minimum, full suite, native smoke, protocol fixtures, static checks, and selected race tests all passed on the final SHA. TCR local Go admission remains unavailable as described above. Physical Roku, LAN, and hardware accuracy remain NOT TESTED.

## Phase XLIX — make the F1 `r` action a real safe refresh

The independent archive `castui-71d147-r-status-independent.zip` was
materialized from Library ID `libfile_a3151942c32c8191a8779a064f0bba47` and
verified at SHA-256
`fee3c9e350d21ac9896865cd4854159b10b83d3a9d11da1f28e0a8f79e22abbe`.
Its 40x18 and 100x40 reproductions proved `r` returned a cached 90s state
instead of querying the fixture at 92s.

F1 now calls Roku's bounded ECP `/query/media-player` path for an explicit
refresh. Routine `Status` calls remain cached. The response is accepted only
for the load epoch and generation that issued it; query sequencing drops older
poll results. Duplicate `r` requests coalesce while one is pending. Stop,
replacement, disconnect, timeout, missing receiver identity, or an unknown
position cannot fabricate a confirmation or send playback commands. The
background poll preserves the recovery-uncertain marker until a known fresh
receiver sample arrives. The compact label keeps the action visible as
`r estado`; wide layouts show `r consultar TV`.

Focused tests passed with Go 1.27.5 and single-worker/1 GiB heap settings:

```text
go test -p=1 -count=1 -timeout=180s ./internal/roku ./internal/tui \
  -run 'TestExplicitStatusRefresh|TestRokuPollRetainsSeekRecoveryUncertaintyUntilExplicitRefresh|TestIndependentRokuRConsultsReceiverNotCachedStatus|TestExplicitRokuStatusRefreshCoalescesDuplicateRequests|TestSeekRecoveryActionHintFitsCompactAndWideLayouts' -v
ok github.com/leonisauro/castui/internal/roku
ok github.com/leonisauro/castui/internal/tui
```

The complete local suite also passed after the poll/seek query arbitration and
unknown-position regression were included:

```text
GOCACHE=/tmp/castui-go-build-cache GOMODCACHE=/tmp/castui-go-mod-cache \
GOMAXPROCS=1 GOMEMLIMIT=1GiB go test -p=1 -count=1 -timeout=20m ./...
ok github.com/leonisauro/castui/internal/roku 10.982s
ok github.com/leonisauro/castui/internal/tui 59.005s
ok github.com/leonisauro/castui/internal/websocket 0.012s
```

The focused refresh, duplicate-coalescing, uncertainty, and finite long-seek
tests passed again afterward. Static `go vet ./...` was run separately. Hosted
CI, Termux Runtime, and distribution qualification for this code SHA remains
pending until the checkpoint push completes.

The production F1 PTY flow passed at 40x18 and 100x40. Each capture shows the
uncertain sample, explicit `r`, confirmed 92s sample, and pending seek. The
fixture recorded one ECP query and no command from refresh or seek preview;
`Home` occurred only when the PTY user quit with `q`. Raw ANSI captures and
counter output are in `docs/evidence/roku-refresh/`. The test used a synthetic
loopback receiver; hardware remains NOT TESTED.

The first hosted attempt, code SHA `1fd231d8e91c9d139bb7f3f2328eb88844cf7972`,
passed CI 6/6 and distribution 5/5, but Termux aarch64 exposed a cancellation
test-fixture race: its blocked HTTP handler ignored request cancellation while
the test released the response concurrently. The fixture now exits on
`Request.Context().Done()` and the test waits for cancellation before release;
the focused cancellation test passed 20/20 and the complete local suite and
`go vet ./...` passed again. Corrected code SHA
`acb29be103055a30e91b24ef75991dff6b9cac94` passed CI 6/6
([53064621608](https://github.com/Leonisaurov/castui/actions/runs/53064621608)),
distribution 5/5
([53064621558](https://github.com/Leonisaurov/castui/actions/runs/53064621558)),
and Termux Runtime 4/4
([53064621580](https://github.com/Leonisaurov/castui/actions/runs/53064621580)).
The first-attempt Termux run was 3/4 and is superseded by the successful
corrected SHA. The later documentation-only checkpoint records these exact
results; no merge or release was made.

## Phase L — release seek-query ownership after a late cancelled response

The independent Library reproducer
`castui-acb29-cancelled-seek-independent.zip` was verified at SHA-256
`17f35cb05bb716a520634305b2024b628a37b992dabc9235c6acf6eca62edd09` and
identifies base code SHA `acb29be103055a30e91b24ef75991dff6b9cac94`. It
reproduced a cancelled seek response returning after an explicit `r` refresh;
the global ordering sequence then prevented the old seek defer from clearing
its in-flight flag, freezing all later polls.

Seek-status and explicit-refresh queries now have separate ownership tokens.
Their defers clear only the matching query-class token, while the global
sequence still rejects stale response application. The added real loopback
regression first failed with reads 2→2 and PAUSED 92s; after the correction it
passes with reads 2→3 and PLAYING 93s. The same test passed 10/10 repetitions.
Full native Go tests and selected race tests passed; hosted exact-SHA
qualification for the fixed query-ownership SHA `999ddb0ce00fdec8482acf975fc850d7c24bd3be` passed CI 6/6
([53065977172](https://github.com/Leonisaurov/castui/actions/runs/53065977172)),
distribution 5/5
([53065977205](https://github.com/Leonisaurov/castui/actions/runs/53065977205)),
and Termux Runtime 4/4
([53065977187](https://github.com/Leonisaurov/castui/actions/runs/53065977187)).
This fixture sends only the explicit Pause and does not contact hardware.

## Phase LI — explicit DLNA near-end STOPPED policy

DLNA continues to fail closed by default: `STOPPED` alone never emits
`FINISHED`. The new persisted Settings option is under `C` → `5 Avance` and
defaults off. Turning it on explicitly accepts the renderer's remaining
ambiguity. A candidate must retain the exact CastUI-owned URI and load
generation, have a receiver-observed PLAYING sample for that generation,
fresh valid positive position and duration, a fresh `CurrentTransportStatus`
of `OK`, and be within min(max(5 seconds, 1% of duration), 15 seconds,
10% of duration) from the end. Position overshoot tolerance is min(max(100 ms,
1% of duration), 2 seconds). Missing or
malformed timing, PAUSED-before-stop, explicit CastUI Stop, error status,
foreign URI/replacement, or a new generation cannot qualify. The session
confirms one terminal event per generation; the TUI's existing auto-advance
setting and queue/repeat rules remain authoritative.

The first hosted race run exposed one stale PLAYING edge after an accepted
Pause: polling could observe PLAYING again before STOPPED and restore the
finish proof. Pause now revokes finish eligibility for that load generation;
only an explicit Play restores it. A regression injects the delayed PLAYING
sample after Pause and proves STOPPED does not emit FINISHED. The focused
DLNA race tests and the full native suite pass after this correction.

Loopback tests cover opt-in success, fail-closed default, duplicate event
suppression, opt-out invalidation, early stop, malformed position/duration,
error, external replacement, explicit Stop, delayed PLAYING after Pause, and
replacement Load.
Settings persistence and propagation to current and newly opened sessions are
tested at 40 and 100 columns. Full Go suite, selected race packages, and
`go vet` passed locally. Corrected code SHA
`0b27df12b9b15eb5e6a476697100ee89c9c8b603` passed hosted CI 6/6
([53069473562](https://github.com/Leonisaurov/castui/actions/runs/53069473562)),
distribution 5/5
([53069473506](https://github.com/Leonisaurov/castui/actions/runs/53069473506)),
and Termux Runtime 4/4
([53069473481](https://github.com/Leonisaurov/castui/actions/runs/53069473481)).
DLNA physical renderers remain NOT TESTED. The opt-in cannot distinguish an
external/manual STOPPED at the exact same URI near the end, which is why the
setting names and confirms the accepted ambiguity.

## Phase LII — DLNA terminal evidence and TUI event integration

Independent loopback tests against corrected code `0b27df12` found two
failures: a 2-second clip stopped at position zero became FINISHED because the
5-second floor covered the whole clip, and an early STOPPED followed by a
terminal position was reclassified without a new Play. The end window is now
also capped at 10% of duration, zero position is rejected, contradictory
TrackDuration/MediaDuration is exposed as unknown duration and cannot qualify,
and the first nonqualifying STOPPED consumes the generation's playback proof.
Unknown position, implausible overshoot, policy off/on, and microclip cases are
covered by regressions.

`TestDLNASessionEventPumpAutoAdvancePolicies` uses the real DLNA HTTP session
and its production `waitCastEvent` receive command through `Model.Update`.
It verifies exactly one next `SetAVTransportURI`, auto-advance opt-out,
repeat-one, queue end, and a duplicate old-generation FINISHED causing no
extra Load. Full suite `go test -p=1 -count=1 -timeout=20m ./...`, selected
race packages, and `go vet -p=1 ./...` passed locally. DLNA hardware remains
NOT TESTED, and same-URI external STOPPED near the end remains ambiguous when
the opt-in is enabled.

Corrected code SHA `e8d84f20d28cd35ed5532923fbbaa8d64ce6460e` also passed
hosted CI 6/6 ([53071528549](https://github.com/Leonisaurov/castui/actions/runs/53071528549)),
Termux Runtime 4/4
([53071528659](https://github.com/Leonisaurov/castui/actions/runs/53071528659)),
and distribution 5/5
([53071528448](https://github.com/Leonisaurov/castui/actions/runs/53071528448)).

## Phase LIII — invalidate DLNA finish proof on contradictory transitions

The next independent audit found a third case: after a valid owned PLAYING
sample, `NO_MEDIA_PRESENT` followed by a terminal-position STOPPED sample was
reclassified as FINISHED. On `e8d84f20`, the exact loopback test failed with
`idle_reason=FINISHED finish_events=1 confirms_generation=true` because the
prior proof survived the renderer's no-media state.

`NO_MEDIA_PRESENT` now clears URI ownership and finish evidence even when
stale `GetMediaInfo.CurrentURI` echoes the owned URI. Unknown/error transport
states, a failed SOAP status query after observed playback, contradictory
`TrackURI`/`CurrentURI`, and duration disagreement during PLAYING also consume
the proof. Default remains off; a new Load with fresh PLAYING evidence can
qualify. Startup `TRANSITIONING` while `startPending` remains BUFFERING and
does not consume valid start evidence.

The retained no-media test now passes with `idle_reason=CANCELLED
finish_events=0 confirms_generation=false`, then verifies a fresh generation
can finish. The finite matrix also covers SOAP query failure, TrackURI
mismatch, duration conflict while playing, UNKNOWN/ERROR, and startup
buffering. DLNA→TUI integration still verifies one next Load, opt-out,
repeat-one, queue end and duplicate terminal suppression.

Local `go test -p=1 -count=1 -timeout=20m ./...`, selected race packages, and
`go vet -p=1 ./...` passed. Exact code SHA
`7442187bd6d50cf211cf22e8f98cd7b22a4d1a6b` passed hosted CI 6/6
([53073679038](https://github.com/Leonisaurov/castui/actions/runs/53073679038)),
Termux Runtime 4/4
([53073679061](https://github.com/Leonisaurov/castui/actions/runs/53073679061)),
and distribution 5/5
([53073679086](https://github.com/Leonisaurov/castui/actions/runs/53073679086)).
All three run head SHAs match the code SHA. Physical DLNA renderer remains
NOT TESTED; the opt-in's same-URI external STOPPED ambiguity cannot be
resolved by this protocol fixture.

The physical/app validation gate for the DLNA opt-in policy remains open. The
next independent Cloud slice is persistent presentation-only association for
explicitly selected stable protocol identities; it does not merge identities
or change endpoint routing.

## Phase LV — explicit persistent presentation links

Added optional local links between exactly two protocol-scoped persistent
device IDs. The selector exposes link and unlink as explicit actions, shows a
confirmation page, and displays the active or pending link in device details
and the picker row. Existing single-device action lists are unchanged.

The persisted pair stores stable protocol IDs and a SHA-256 fingerprint of
each verified endpoint, not names or raw addresses. On rediscovery, a link is
presented as active only when both IDs are unique and the verified protocol,
endpoint, and stable ID match. Changed or unverified endpoints remain pending;
provisional IDs, duplicate runtime IDs, same-protocol same-endpoint pairs,
and conflicting shared hardware IDs are rejected. Unlink removes only the
presentation pair. Registry identities, credentials, sessions, queue, and
settings are not reassigned or copied.

Local qualification (Go 1.27.5, Linux amd64, one worker, 1 GiB memory limit):

```text
$ go test -p=1 -count=1 -timeout=90s -v ./internal/config ./internal/device ./internal/tui -run 'TestDevicePresentation|TestUnlinkPresentationPairOnlyChangesLinkPreference|TestPresentationLinkRejectsWeakDuplicateAndConflictingMembers|TestSanitizePresentationLinksDropsCorruptAndOverlappingPairs|TestSameNameAndAddressDoNotMergeDifferentProtocolIdentities'
PASS github.com/leonisauro/castui/internal/config (4 tests)
PASS github.com/leonisauro/castui/internal/device (1 test)
PASS github.com/leonisauro/castui/internal/tui (4 tests)
$ go test -p=1 -count=1 -timeout=20m ./...
ok   github.com/leonisauro/castui/cmd/castui 0.043s
ok   github.com/leonisauro/castui/internal/config 0.039s
ok   github.com/leonisauro/castui/internal/device 0.009s
ok   github.com/leonisauro/castui/internal/devicesvc 0.121s
ok   github.com/leonisauro/castui/internal/dlna 0.758s
ok   github.com/leonisauro/castui/internal/roku 11.055s
ok   github.com/leonisauro/castui/internal/tui 60.661s
ok   github.com/leonisauro/castui/internal/websocket 0.008s
$ go vet -p=1 ./...
$ go build -p=1 ./...
```

The two production PTY flows each exited 0: 40x18 (2,465 captured ANSI
bytes) and 100x40 (3,407 bytes), each with five real key events and one
persisted pair. Raw captures and reproduction notes are in
[`docs/evidence/device-links/`](evidence/device-links/README.md).

Exact code SHA `9539e14cfd110b1f66326a8ec79269140aada3ba` passed hosted CI 6/6
([53078750523](https://github.com/Leonisaurov/castui/actions/runs/53078750523)),
Termux Runtime 4/4
([53078750546](https://github.com/Leonisaurov/castui/actions/runs/53078750546)),
and distribution 5/5
([53078750490](https://github.com/Leonisaurov/castui/actions/runs/53078750490)).
All three run records report the exact same `head_sha`.

Device hardware and LAN behavior remain NOT TESTED; this slice is a local
presentation preference only.

## Phase LIV — invalidate pre-seek DLNA completion proof

While reviewing the current coordination board, an independent loopback
counterexample showed that a PLAYING sample at 1s, explicit `Seek(10s)`, and
STOPPED at 10s could reuse the pre-seek PLAYING proof and emit FINISHED. The
new regression failed on the prior code with `IdleReason=FINISHED` and is
retained in `internal/dlna/independent_seek_finish_evidence_test.go`.

Starting any seek now consumes the prior observed PLAYING proof. A fresh
owned PLAYING receiver observation after the seek is required before an
opt-in near-end STOPPED can qualify. The same loopback regression verifies
that seek-to-end followed directly by STOPPED emits no finish, then explicit
Play plus a fresh PLAYING observation still permits one natural finish.

The focused DLNA matrix passed three runs; the full Go suite, selected race
packages and vet passed locally under the bounded single-worker/1 GiB setup.
Exact code SHA `083af81701ba4a3b48642ef001cfc3ce11f0097f` passed hosted CI 6/6
([53075079389](https://github.com/Leonisaurov/castui/actions/runs/53075079389)),
Termux Runtime 4/4
([53075079536](https://github.com/Leonisaurov/castui/actions/runs/53075079536)),
and distribution 5/5
([53075079442](https://github.com/Leonisaurov/castui/actions/runs/53075079442));
all run head SHAs match. Physical renderer behavior remains NOT TESTED;
same-URI external STOPPED ambiguity remains when the owner enables the DLNA
near-end policy.

## Phase LVI — link revalidation and safe endpoint freshness

Independent review found two presentation-link gaps: a changed anchor could
appear active from its own side while the counterpart was pending, and two
different identities from one protocol could be linked. Both are now
fail-closed. A link summary checks both stored members against unique current
scan observations and their exact verified endpoint fingerprints. Candidate
creation, persisted-state sanitization, and matching all reject same-protocol
pairs. Missing or duplicated current observations show a pending link.

The discovery TTL recommendation was also applied only to per-endpoint
capabilities. A successful complete TUI scan expires capabilities not
observed since that scan began. Failed, partial, or superseded scans do not
expire anything. Active remote sessions and active streaming tabs pin the
exact capabilities they use until session close; expiry never closes a
session. Picker snapshots are refreshed from the registry, while streaming
tab snapshots are left alone. Stable device
records, configuration, settings, credential identities, and full-record
expiry remain unchanged. The scan boundary and capability expiry tests use
fixed timestamps; no network receiver was contacted.

An adversarial fan-in review then found that the compatibility scan API could
return useful partial observations with a nil error when one discovery source
failed. The TUI had treated that nil error as a complete scan and could expire
an endpoint belonging to the failed source. `DiscoverProgressWithCompleteness`
now returns source completeness separately while preserving the existing
partial-result/error behavior. The production TUI expires endpoints only when
all sources report completion, the scan context remains live, and no source
failed. A successful empty source remains authoritative; partial results,
deadlines, source errors, superseded scans, and legacy scan callbacks without
an explicit completeness signal do not expire anything. Active pairing
operations now pin capabilities for their protocol until completion, alongside
the existing active remote and streaming pins. Tests drive injected sources
through fan-in and the production TUI update path, including partial success,
partial deadline, successful empty-source expiry, rediscovery, and superseded
completion. No discovery contacted a network.

Focused local qualification (Go 1.27.5, Linux amd64, one worker, 1 GiB limit):

```text
$ go test -p=1 -count=1 -timeout=120s ./internal/config ./internal/devicesvc ./internal/tui -run 'TestPresentationLink|TestDevicePresentation|TestExpireEndpoints|TestCleanScan|TestFailedScan'
=== RUN   TestPresentationLinkRequiresDifferentProtocolsEverywhere
--- PASS: TestPresentationLinkRequiresDifferentProtocolsEverywhere (0.00s)
PASS
ok  github.com/leonisauro/castui/internal/config 0.047s
=== RUN   TestExpireEndpointsDefersActiveTransportAndThenDropsStaleCapability
--- PASS: TestExpireEndpointsDefersActiveTransportAndThenDropsStaleCapability (0.00s)
=== RUN   TestExpireEndpointsPinsActiveStreamingCapability
--- PASS: TestExpireEndpointsPinsActiveStreamingCapability (0.00s)
PASS
ok  github.com/leonisauro/castui/internal/devicesvc 0.017s
=== RUN   TestDevicePresentationSummaryFailsClosedForEitherStaleMember
--- PASS: TestDevicePresentationSummaryFailsClosedForEitherStaleMember (0.00s)
=== RUN   TestDevicePresentationRejectsSameProtocolDifferentEndpoints
--- PASS: TestDevicePresentationRejectsSameProtocolDifferentEndpoints (0.00s)
=== RUN   TestCleanScanExpiresOnlyStaleCapabilityAndKeepsStableRecord
--- PASS: TestCleanScanExpiresOnlyStaleCapabilityAndKeepsStableRecord (0.00s)
=== RUN   TestFailedScanDoesNotExpireCapabilities
--- PASS: TestFailedScanDoesNotExpireCapabilities (0.00s)
PASS
ok  github.com/leonisauro/castui/internal/tui 0.066s
```

Full local qualification:

```text
$ go test -p=1 -count=1 -timeout=20m ./...
ok github.com/leonisauro/castui/cmd/castui
ok github.com/leonisauro/castui/internal/adb
ok github.com/leonisauro/castui/internal/cast
ok github.com/leonisauro/castui/internal/config
ok github.com/leonisauro/castui/internal/device
ok github.com/leonisauro/castui/internal/devicesvc
ok github.com/leonisauro/castui/internal/dlna
ok github.com/leonisauro/castui/internal/media
ok github.com/leonisauro/castui/internal/probe
ok github.com/leonisauro/castui/internal/queue
ok github.com/leonisauro/castui/internal/remote
ok github.com/leonisauro/castui/internal/remote/androidtvadapter
ok github.com/leonisauro/castui/internal/remote/androidtvremote
ok github.com/leonisauro/castui/internal/remote/credential
ok github.com/leonisauro/castui/internal/remote/lgadapter
ok github.com/leonisauro/castui/internal/remote/rokuadapter
ok github.com/leonisauro/castui/internal/resolve
ok github.com/leonisauro/castui/internal/roku
ok github.com/leonisauro/castui/internal/streaming
ok github.com/leonisauro/castui/internal/termimage
ok github.com/leonisauro/castui/internal/tui
ok github.com/leonisauro/castui/internal/websocket
$ go build -p=1 ./...  # exit 0
$ go vet -p=1 ./...    # exit 0
```

Follow-up completeness qualification (Go 1.27.5, Linux amd64, one worker,
1 GiB memory limit):

```text
$ go test -race -p=1 -count=3 -timeout=180s ./internal/device ./internal/devicesvc ./internal/tui -run 'TestDiscoverSourcesProgress|TestPartialDiscoveryFanIn|TestCompleteEmptySourceAllowsEndpointExpiry|TestDeadlinePartialFanIn|TestCleanScanExpires|TestFailedScanDoesNotExpire|TestLegacyProgressScanWithoutCompleteness|TestSupersededCompleteScan|TestExpireEndpoints'
ok   github.com/leonisauro/castui/internal/device 1.151s
ok   github.com/leonisauro/castui/internal/devicesvc 1.258s
ok   github.com/leonisauro/castui/internal/tui 1.550s
$ go test -p=1 -count=1 -timeout=20m ./...
ok   github.com/leonisauro/castui/internal/tui 60.258s
$ go build -p=1 ./...
$ go vet -p=1 ./...
```

The terminal Go path in this environment is `/tmp/go1275/go/bin/go`; commands
used `GOCACHE=/tmp/castui-go-build-cache`,
`GOMODCACHE=/tmp/castui-go-mod-cache`, `GOMAXPROCS=1`, and
`GOMEMLIMIT=1GiB`. Build and vet exited 0. Exact code SHA
`0fb5317b6731d27f058f40f99e21214eaf5816df` passed CI 6/6
([53084949257](https://github.com/Leonisaurov/castui/actions/runs/53084949257)),
Termux Runtime 4/4
([53084949296](https://github.com/Leonisaurov/castui/actions/runs/53084949296)),
and distribution 5/5
([53084949291](https://github.com/Leonisaurov/castui/actions/runs/53084949291)).
Each workflow run was fetched by this exact SHA and completed successfully.

Production PTY evidence was rerun at 40x18 (exit 0, 2,546 bytes) and 100x40
(exit 0, 3,344 bytes), with five real key events and one persisted pair at
each size. Raw ANSI captures and reproduction notes are in
[`docs/evidence/device-links/`](evidence/device-links/README.md). The exact
code SHA and hosted workflow results are recorded in the final checkpoint
below. Physical devices and LAN behavior remain NOT TESTED. This follow-up
closes the source-completeness Cloud gate; stable-record expiry remains a
separate owner/product decision.

Current Cloud-gate audit: the master plan's implementation-level Cloud paths
and deterministic fixture gates are complete for this follow-up. No further
code-only Cloud change was justified by the current matrix after the source-
completeness fix. Remaining work requires owner-platform evidence: actual Roku
F1 seek/progress, F2 controls and owned natural-finish auto-advance; playback
artwork/terminal image backends; Cast discovery/v2 receiver launch/playback;
DLNA renderer behavior (including its documented same-URI STOPPED ambiguity);
and platform credential-store verification. Those exact scenarios are listed
in `docs/BLOCKERS.md`; physical receiver, LAN, owner terminal, and non-Linux
credential-store behavior remain NOT TESTED. Android/Termux, macOS, and Windows
credential backends remain fail-closed/unimplemented until an OS-specific
secure-provider implementation and its target-platform validation are in
scope. No AVD or physical receiver was contacted here.

## Phase LVII — close a seek-to-end race found by hosted race CI

The Phase LIV seek-to-end fixture passed repeatedly in ordinary local runs,
but exact-SHA hosted race job 164371618241 exposed a real interleaving. A
5 ms DLNA poll could read PLAYING after the SOAP Seek returned but before the
renderer applied the target, restoring pre-seek finish evidence; an immediate
STOPPED-at-end sample then appeared FINISHED. The race job log showed
`IdleReason=FINISHED` and `ConfirmsFinish=false` on the seek-to-end negative.

After Seek, the session now requires a raw position within one second of the
requested target, records that observed baseline, then requires a later
authoritative position increase while PLAYING before allowing a near-end
STOPPED to qualify. Projection is not used. Explicit Play resets the barrier
and the positive natural-finish path remains covered. The targeted reproducer
passed ten runs under `-race`; the complete DLNA package passed three runs
under `-race`. The full local Go suite, build and vet also passed on Go 1.27.5.

The correction is qualified at exact code SHA
`74aa9c810d593c0d4bd45aa8d0861511a16620d6`: CI 6/6
([53082861189](https://github.com/Leonisaurov/castui/actions/runs/53082861189)),
Termux Runtime 4/4
([53082861199](https://github.com/Leonisaurov/castui/actions/runs/53082861199)),
and distribution 5/5
([53082861180](https://github.com/Leonisaurov/castui/actions/runs/53082861180));
all three run lookups were requested for that exact SHA. The earlier run
53081360085 on SHA `58f5430ac4e69ec2250f16a15bf4cbc0cc110333` remains a recorded
failure and is not counted as a pass. No physical DLNA renderer or network was
used; same-URI external STOPPED remains ambiguous when the opt-in finish policy
is enabled.

## Phase LVIII — nested discovery coverage stays conservative

The source-level audit found two coverage gaps beneath the scan fan-in. Roku's
legacy discovery kept returning useful partial observations with nil error
when the bounded ECP sweep ended early or an SSDP-announced candidate could
not be identified. DLNA similarly kept successful descriptions and suppressed
another advertised description's timeout/error. Both cases could otherwise
certify a clean scan and expire an endpoint that was never conclusively
checked.

The compatibility listing APIs still return their useful partial results.
A separate `DiscoveryCoverageSource` contract now carries an explicit
complete/partial signal through the fan-in. Unclassified injected sources are
conservative and cannot authorize expiry. Roku classifies SSDP failure,
partial local-interface enumeration, the two-second ECP sweep boundary,
Identify failures, and unknown app enumeration as incomplete. DLNA separates
its normal full SSDP response window from caller deadlines/response-cap
truncation and marks any failed/truncated renderer description as incomplete.
LG SSAP uses the classified SSDP response window as well. Other mDNS sources
surface browse errors and caller cancellation; their successful full dwell
remains the coverage boundary. The TUI still expires only on explicit
all-source completeness. Stable records, sessions, settings, credentials and
routing are unchanged.

Adversarial tests use injected Roku sources and loopback HTTP DLNA descriptions
(one delayed/timed-out, one valid), plus fan-in and TUI endpoint-retention
fixtures. A clean successful empty source still permits inactive endpoint
expiry. No LAN or physical device was accessed.

Local qualification for Phase LVIII (Go 1.27.5, Linux amd64; `GOMAXPROCS=1`,
`GOMEMLIMIT=1GiB`, `-p=1`):

```text
$ /tmp/go1275/go/bin/go test -p=1 -count=1 -timeout=20m ./...
ok   github.com/leonisauro/castui/internal/device       0.134s
ok   github.com/leonisauro/castui/internal/dlna         0.928s
ok   github.com/leonisauro/castui/internal/roku        10.893s
ok   github.com/leonisauro/castui/internal/tui         60.341s
$ /tmp/go1275/go/bin/go test -race -p=1 -count=1 -timeout=20m ./internal/roku ./internal/dlna ./internal/device ./internal/tui
ok   github.com/leonisauro/castui/internal/roku        12.059s
ok   github.com/leonisauro/castui/internal/dlna         2.199s
ok   github.com/leonisauro/castui/internal/device       1.190s
ok   github.com/leonisauro/castui/internal/tui         65.832s
$ /tmp/go1275/go/bin/go vet ./...     # exit 0, no diagnostics
$ /tmp/go1275/go/bin/go build -p=1 ./... # exit 0, no diagnostics
```

The focused regression command passed the Roku source-completeness test, DLNA
loopback timeout test, actual DLNA parser→source→fan-in test, LG SSAP
truncation classification, and TUI complete/partial expiry tests. The full suite, race suite and initial implementation were run on code commit
`acf9ee4f55857a91baaf8784eedce610e0547b69`. A final source review then found
that Roku SSDP also suppressed unexpected socket-read errors (while preserving
normal timeout completion); the compatibility path now returns that partial
result with an error so classified scans cannot certify coverage. The final
code SHA `5a0f206c98b8d0071589aee39f40b3fc3640c8b0` passed focused Roku/device/TUI
tests, `go vet ./...`, and `go build -p=1 ./...` locally. Exact-SHA hosted
qualification: CI 6/6 ([53088454557](https://github.com/Leonisaurov/castui/actions/runs/53088454557)),
Termux Runtime 4/4 ([53088454545](https://github.com/Leonisaurov/castui/actions/runs/53088454545)),
and distribution 5/5 ([53088454561](https://github.com/Leonisaurov/castui/actions/runs/53088454561));
all run lookups were made for the final code SHA. No physical receiver, LAN,
AVD, owner-local installation, release, or merge was performed.

Focused regression output (same Go/resource settings):

```text
$ /tmp/go1275/go/bin/go test -p=1 -count=1 ./internal/roku ./internal/dlna ./internal/device -run 'TestDiscoverWithCompleteness|TestDiscoverWithResponsesKeepsUsefulResultButMarksTimedOutDescriptionIncomplete|TestDiscoverSourcesProgressKeepsPartialDLNAObservationButBlocksExpiry|TestLGSSAPDiscoveryCoveragePreservesObservedDeviceButReportsTruncatedSearch'
ok   github.com/leonisauro/castui/internal/roku    0.018s
ok   github.com/leonisauro/castui/internal/dlna    0.126s
ok   github.com/leonisauro/castui/internal/device  0.137s
$ /tmp/go1275/go/bin/go test -p=1 -count=1 ./internal/tui -run 'TestIncompleteSuccessfulSourceDoesNotExpireEndpoint|TestCompleteEmptySourceAllowsEndpointExpiry|TestPartialDiscoveryFanInDoesNotExpireFailedSourceEndpoint'
ok   github.com/leonisauro/castui/internal/tui     0.033s
```

## Phase LIX — final bounded playback stability audit

On 2027-01-01, reviewed the DLNA-only path from sink negotiation through
`Session` status/event ownership and the TUI capability, seek, transport,
disconnect, and auto-advance paths. MIME support is gated by the renderer's
advertised `Sink`; `STOPPED` remains ambiguous and cannot advance the queue by
default. The near-end policy is an explicit opt-in, and its same-URI external
STOPPED ambiguity remains documented. Roku F1 seek/progress and F2 remote are
separate paths with independent capability checks; queue restoration does not
load media. Existing tests cover finish/error/ownership, seek confirmation,
timeouts, stale events, remote focus/click semantics, and compact/wide TUI
flows. This pass did not produce a new counterexample, so no functional code
was changed.

Local qualification was run against unchanged code SHA
`5a0f206c98b8d0071589aee39f40b3fc3640c8b0` on Linux amd64 with Go 1.27.5,
`GOMAXPROCS=1`, serial package execution, and caches isolated under `/tmp`:

```text
$ env GOPATH=/tmp/castui-gopath GOCACHE=/tmp/castui-gocache GOMAXPROCS=1 /tmp/go1275/go/bin/go test -p=1 -count=1 -timeout=8m ./internal/dlna ./internal/tui
ok   github.com/leonisauro/castui/internal/dlna 0.830s
ok   github.com/leonisauro/castui/internal/tui 60.812s
$ env GOPATH=/tmp/castui-gopath GOCACHE=/tmp/castui-gocache GOMAXPROCS=1 /tmp/go1275/go/bin/go test -race -p=1 -count=1 -timeout=8m ./internal/dlna ./internal/tui
ok   github.com/leonisauro/castui/internal/dlna 2.401s
ok   github.com/leonisauro/castui/internal/tui 69.883s
```

The initial `go` on PATH is not the Go compiler (`go version` returned
`Go: Unknown option: version`); the tests above use the existing verified
Go 1.27.5 toolchain. Hosted qualification remains attached to the unchanged
code SHA: CI 6/6 ([53088454557](https://github.com/Leonisaurov/castui/actions/runs/53088454557)),
Termux Runtime 4/4 ([53088454545](https://github.com/Leonisaurov/castui/actions/runs/53088454545)),
and distribution 5/5 ([53088454561](https://github.com/Leonisaurov/castui/actions/runs/53088454561)).
This is a docs-only audit checkpoint; those runs are not represented as runs
for the new documentation tip. No LAN, physical receiver, AVD, or owner-local
terminal was used. Cast/Roku/DLNA physical behavior, terminal graphics and
non-Linux secure-store backends remain NOT TESTED per `docs/BLOCKERS.md`.

No additional Cloud implementation gate was found in this bounded review.
Reusable-core extraction and a static facade remain future owner-approved
work; this checkpoint does not begin either refactor.

## Phase LX — owner review of the F2 remote design

The bounded visual polish pass addresses the owner feedback that the previous
F2 screenshots did not read as a better remote. The wide view now centers the
D-pad/OK inside a controller-shaped surface, separates navigation,
playback/transport and volume groups, and gives reported apps their own panel.
The compact view drops the panel and preserves the primary controls. The app
panel has visible-row mouse geometry tied to both the current app ID and row;
clicking outside those rows or while the app page is active cannot fall
through to a remote control. The physical `Options` action is labeled
`Opciones` in Spanish. The duplicate group legend above the controls was
removed, and the wide controller reserves a readable app column.

Design reference used: [Roku Voice Remote Pro 2nd Edition](https://www.roku.com/en-us/products/accessories/roku-voice-remote-pro-2nd-edition)
and [Roku remote on your phone](https://support.roku.com/article/roku-remote-on-your-phone).
No TUI, Bubble Tea, mouse or design skill was available in the native skill
catalog for this run; none is claimed or installed. These references informed
control grouping only. Protocol support and enabled state still gate buttons.

Real current-code PTY images and reproducibility details are listed in
`docs/evidence/f2-controller-design.md`. They show F2 wide and compact,
synthetic app lists, F1 wide and compact with a frame generated from a local
synthetic MP4, and Settings. A controlling wide F2 PTY received Tab/Enter,
Ctrl+Down/Enter and a primary mouse click; the session recorder reported
`commands=[left down home]`. Both F1 PTY sizes accepted an actual Right seek
input; the loopback ECP fixture reported `Fwd=1 Rev=0 Play=1`, with current and
next queue entries and auto-advance enabled. These are actual PTY renders and
synthetic receiver fixtures, not screenshots from a physical Roku or owner
terminal.

Focused tests passed after changing the stale geometry/label expectations:

```text
$ env GOPATH=/tmp/castui-gopath GOCACHE=/tmp/castui-gocache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go test -p=1 -count=1 -timeout=3m ./internal/tui -run 'TestDedicatedRemoteUsesSpaceAndNamesControlGroups|TestCompactRemoteShowsEveryPrimaryButtonAndProgress|TestRemoteAppPickerResponsiveAndMouseSelectsOnlyVisibleRows|TestPTYF2RemoteDesign|TestPTYInteractiveResizeAndSettings'
ok   github.com/leonisauro/castui/internal/tui 0.039s
```

Full local qualification on Go 1.27.5, Linux amd64, serial execution and a
1 GiB Go memory limit:

```text
$ env GOPATH=/tmp/castui-gopath GOCACHE=/tmp/castui-gocache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go test -p=1 -count=1 -timeout=20m ./...
ok   github.com/leonisauro/castui/internal/tui 61.161s
ok   github.com/leonisauro/castui/internal/websocket 0.006s
```

All packages passed; the output also listed successful `ok` results for
`cmd/castui`, adb, cast, config, device, devicesvc, dlna, media, probe, queue,
remote, the Android TV and LG adapters, resolve, Roku, streaming, and
termimage. `go vet ./...` and `go build -p=1 ./...` both exited 0 with no
diagnostics. Code SHA `29deb6ca8807c9074ff970b1aa2efdb30f0ecab4` passed all
hosted workflows, each queried by that exact commit: CI 6/6
([53208454925](https://github.com/Leonisaurov/castui/actions/runs/53208454925)),
Termux Runtime 4/4
([53208454944](https://github.com/Leonisaurov/castui/actions/runs/53208454944)),
and distribution packages 5/5
([53208454942](https://github.com/Leonisaurov/castui/actions/runs/53208454942)).
All 15 jobs succeeded, including the declared Go 1.26.0 minimum and all four
Termux Runtime architectures. Main was not touched; no merge or release was
made.

Physical Roku, actual receiver apps, physical terminal sizing/mouse behavior,
and Kitty/SIXEL remain NOT TESTED. This phase changes no transport behavior.
Next step is Eleanor's review of these screenshots; only after that gate,
continue to the separately authorized reusable-core extraction.

## Phase LXI — responsive F2 polish and verified Roku app icons (in progress)

This slice starts from code `29deb6ca8807c9074ff970b1aa2efdb30f0ecab4` on
`work/product-maturation-distribution`. The reported 19-row app-picker view
did not reproduce in the exact candidate: direct `View().Content` splitting
returned 16 rows at 40x18, and the last row was visible help text, not an empty
separator. A regression checks 40x18, 60x20 and 100x40 and keeps the selected
app visible. Wide F2 allocates more of the 100-column
viewport to the controller and app column, and D-pad slots expand with
available width while remaining centered. Compact action labels are short
Spanish text; focus, capability checks and mouse geometry remain based on
rendered cells. Full playback had a real overflow at 100x14 because its panel
kept artwork, seek instructions and next-up detail. It now drops those optional
rows below 18 terminal rows; the focused regression and full suite pass.

Roku app art is requested only through the official ECP icon route described
in [Roku External Control API](https://developer.roku.com/dev/docs/external-control-api):
`GET /query/icon/<APP_ID>`. The app ID is validated as a bounded decimal ID,
the URL is derived from the connected client's fixed origin, redirects are
rejected, and response type, bytes and decoded dimensions are capped. The
devicesvc call requires the exact verified remote endpoint matching the open
session and checks it again when the response returns. TUI results are also
discarded if device, protocol, endpoint, app-list generation or remote-session
generation changed. A small in-memory cache expires after ten minutes and is
bounded to 48 entries; only visible rows are scheduled. Render failure falls
back to the app's text initial. No app names or IDs are added to debug logs,
config or persistent storage. No local icon capability was found for the other
implemented adapters in this slice, so they remain text-only.

New loopback tests cover the official route, malicious app IDs, redirect,
corrupt bytes, wrong MIME, oversized body and dimensions. TUI fixtures cover
visible-row-only work, de-duplication, stale generation/endpoint rejection,
TTL refresh, text fallback and that icon retrieval does not emit playback or
remote control commands.

The focused row-count proof was run verbose so the count and final row were
visible:

```text
$ env GOCACHE=/tmp/castui-gocache GOMODCACHE=/tmp/castui-gomodcache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go test -p=1 ./internal/tui -run '^TestRemoteAppsViewFitsActualTerminalRows$' -count=1 -timeout=30s -v
40x18 View.Content has 16 rows; last="↑/↓ mover · Enter abrir · Esc mando"
60x20 View.Content has 16 rows; last="↑/↓ mover · Enter abrir · Esc mando"
100x40 View.Content has 23 rows; last="Tab foco · Enter activar · Flechas navegar · l apps · Esc cerrar"
--- PASS: TestRemoteAppsViewFitsActualTerminalRows
PASS
```

Current-source controlling PTYs were run from the shared Xfce Terminal against
the locally built test binary. The actual PTY screenshots are attached in the
checkpoint conversation; they show synthetic fixtures only. Commands and
returned output:

```text
$ stty cols 100 rows 40; CASTUI_PTY_REMOTE=1 CASTUI_PTY_REMOTE_APPS=1 CASTUI_PTY_VISUAL_ONLY=1 CASTUI_PTY_EXPECT_SIZE=100x40 ./.pty-testbin -test.run '^TestPTYF2RemoteDesign$' -test.count=1 -test.v
real F2 PTY visual capture 100x40; synthetic Roku session; app picker fixture=true
--- PASS: TestPTYF2RemoteDesign
PASS

$ stty cols 40 rows 18; CASTUI_PTY_REMOTE=1 CASTUI_PTY_REMOTE_APPS=1 CASTUI_PTY_VISUAL_ONLY=1 CASTUI_PTY_EXPECT_SIZE=40x18 ./.pty-testbin -test.run '^TestPTYF2RemoteDesign$' -test.count=1 -test.v
real F2 PTY visual capture 40x18; synthetic Roku session; app picker fixture=true
--- PASS: TestPTYF2RemoteDesign
PASS

$ stty cols 100 rows 40; CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_EXPECT_SIZE=100x40 ./.pty-testbin -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.count=1 -test.v
real F1 PTY 100x40 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic landscape FFmpeg frame; queue=current "Paisaje de prueba", next "Siguiente muestra"; auto-advance=true
--- PASS: TestPTYF1SyntheticRokuPlayback
PASS

$ stty cols 40 rows 18; CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_EXPECT_SIZE=40x18 ./.pty-testbin -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.count=1 -test.v
real F1 PTY 40x18 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic landscape FFmpeg frame; queue=current "Paisaje de prueba", next "Siguiente muestra"; auto-advance=true
--- PASS: TestPTYF1SyntheticRokuPlayback
PASS

$ stty cols 100 rows 40; CASTUI_PTY_INTERACTION=1 CASTUI_PTY_EXPECT_SIZE=100x40 ./.pty-testbin -test.run '^TestPTYInteractiveResizeAndSettings$' -test.count=1 -test.v
--- PASS: TestPTYInteractiveResizeAndSettings (11.10s)
PASS
```

Wide F2 also received real Tab and primary mouse input; an app-row click was
confined to the fake session. Settings opened with F3 in a separate current
100x40 PTY. F1 received one Right seek in each size. The
poster comes from FFmpeg decoding a synthetic MP4 with no cover. No app or
receiver network beyond loopback was used. These runs validate the app PTY and
fixture input only; owner terminal, physical Roku/app, real receiver behavior
and Kitty/SIXEL rendering remain NOT TESTED. Hosted workflow links for the
exact code SHA follow below.

After the short-height correction, local qualification ran on Go 1.27.5,
Linux amd64, serially with a 1 GiB memory cap:

```text
$ env GOCACHE=/tmp/castui-gocache GOMODCACHE=/tmp/castui-gomodcache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go test -p=1 -count=1 -timeout=20m ./...
ok   github.com/leonisauro/castui/internal/tui 58.893s
ok   github.com/leonisauro/castui/internal/websocket 0.005s

$ env GOCACHE=/tmp/castui-gocache GOMODCACHE=/tmp/castui-gomodcache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go vet -p=1 ./...
# exit 0, no diagnostics

$ env GOCACHE=/tmp/castui-gocache GOMODCACHE=/tmp/castui-gomodcache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go build -p=1 ./...
# exit 0

$ env GOCACHE=/tmp/castui-gocache GOMODCACHE=/tmp/castui-gomodcache GOMAXPROCS=1 GOMEMLIMIT=1GiB /tmp/go1275/go/bin/go test -race -p=1 -count=1 -timeout=8m ./internal/roku ./internal/devicesvc ./internal/remote/rokuadapter ./internal/tui
ok   github.com/leonisauro/castui/internal/roku 12.492s
ok   github.com/leonisauro/castui/internal/devicesvc 1.086s
ok   github.com/leonisauro/castui/internal/remote/rokuadapter 1.064s
ok   github.com/leonisauro/castui/internal/tui 66.481s
```

Exact code SHA `e35825c241c8cb7625e8aa5f1067660031b90c73` was pushed normally
to `work/product-maturation-distribution`; all 15 hosted jobs passed on that
exact SHA: CI 6/6 ([53214269452](https://github.com/Leonisaurov/castui/actions/runs/53214269452)),
Termux Runtime 4/4
([53214269509](https://github.com/Leonisaurov/castui/actions/runs/53214269509)),
and distribution 5/5
([53214269434](https://github.com/Leonisaurov/castui/actions/runs/53214269434)).
The requested Engineering Exchange record was added and read back. Owner
visual review remains the gate before reusable-core extraction.

## Phase LXII — responsive Roku app gallery and non-blocking icon fetch

On `work/product-maturation-distribution`, code checkpoint
`8cb1c748e712f5120c90c7dca6595c543eb4647f` fixes the reported compact
19-row app page, uses the actual F2 remote target name and routing when the
stream belongs to another device, and makes app visibility, hit geometry and
icon planning share one viewport calculation. App icon work is visible-row
only, capped at four concurrent requests, bounded by positive/negative cache
limits and canceled on remote scope changes. Roku ECP icon GET now runs
outside the session mutex; a barrier-controlled loopback test shows `State()`
and `Home` complete before the delayed icon response. The new regression tests
cover short viewports, disabled images, long names, stale results and fallback.

The current-source ANSI/PNG artifact set is in
[`docs/evidence/castui-8cb1-pty-gallery.md`](evidence/castui-8cb1-pty-gallery.md).
F2 app views passed in controlling PTYs at 100x40 and 40x18 with an actual Tab
and synthetic app fixture; F1 passed with one real loopback seek and FFmpeg
frame generated from a synthetic local MP4 at both sizes. PNGs render the raw
ANSI faithfully; Unicode fallback is what this Cloud terminal advertised, so
the frame is not a recognizable color poster here. Physical Roku, real app
icons, Kitty/SIXEL and an owner terminal remain NOT TESTED.

Local focused app/adapter regressions passed, as did the full Go suite, the
selected race suites (`internal/roku`, `internal/devicesvc`,
`internal/remote/rokuadapter`, `internal/tui`), `go vet ./...` and `go build
./...` on Go 1.27.5. Exact hosted qualification on the code SHA is CI 6/6
([53219692432](https://github.com/Leonisaurov/castui/actions/runs/53219692432)),
Termux Runtime 4/4
([53219692406](https://github.com/Leonisaurov/castui/actions/runs/53219692406)),
and distribution 5/5
([53219692448](https://github.com/Leonisaurov/castui/actions/runs/53219692448)).

## Phase LXIII — safe gallery image lifecycle and color PTY evidence

At code SHA `9b25210dce68a61702a560d8deca0093377324f7`, F2's per-row Roku
icon gallery now chooses a text/Unicode rendering path when Kitty or SIXEL is
configured. A row can move, disappear or share bytes with another row; Kitty
cleanup is image-ID-wide and SIXEL has no portable selective deletion. Avoiding
placements is safer than emitting an untracked row image. The gallery visibly
labels this fallback. F1 playback retains the configured backend and its
existing Kitty cleanup. No physical graphics protocol is claimed.

The icon HTTP barrier test now releases its held response idempotently before
server teardown. A temporary-worktree injected fatal with the response held
failed promptly (about 0.01 seconds for the test; six seconds including command
startup) and did not hang. The regression injection was not pushed.

Current code's controlling-PTY captures, raw ANSI and faithful PNGs are
versioned in [`docs/evidence/castui-9b252-pty-gallery.md`](evidence/castui-9b252-pty-gallery.md).
F1's recognizable color landscape came from FFmpeg decoding a synthetic MP4
without a cover; the capture helper unsets inherited `NO_COLOR` only in the
child fixture process. CSI X/L/M redraw handling is included in the ANSI
renderer. F2 and F1 were captured at 100x40 and 40x18. The F1 loopback fixture
observed a finite `Fwd=1 Rev=0 Play=1` in each size. No physical Roku, LAN or
owner terminal was used.

Local Go 1.27.5 Linux/amd64 qualification: targeted gallery/HTTP tests passed;
full `go test -p=1 -count=1 -timeout=10m ./...`, selected race packages,
`go vet -p=1 ./...`, and `go build -p=1 ./...` passed under the one-job/1-GiB
resource cap. Exact code-SHA hosted qualification passed: CI 6/6
([53223504977](https://github.com/Leonisaurov/castui/actions/runs/53223504977)),
Termux Runtime 4/4
([53223504925](https://github.com/Leonisaurov/castui/actions/runs/53223504925)),
and distribution 5/5
([53223504987](https://github.com/Leonisaurov/castui/actions/runs/53223504987)).
Each run belongs to code SHA `9b25210dce68a61702a560d8deca0093377324f7`.
Next: owner review, then the planned reusable Go core extraction; extraction
has not started.

## Phase LXIV — first public Go core slice

Checkpoint base: `4741b3fe90e802b80bad8bad2fd131b381c08896`; implementation
code `021c120aed9a0effb38e644360ae9ce6bbbe39f3`; final code checkpoint
`9fd389a1e3f9ba82ec37b40f4168d8d4369ca21a` on
`work/product-maturation-distribution`. The public package
`github.com/leonisauro/castui/pkg/core` now owns an explicit, headless
composition boundary for discovery, opaque device identities, built-in
streaming sessions and lifecycle. Its public values omit endpoint and
protocol details, credentials, media URLs in state, and UI/terminal types.
Construction only registers in-process factories; discovery, resolution and
playback are explicit context-bearing calls. Partial scans preserve useful
observations with `Complete=false`. Errors have stable categories and discard
adapter strings. Core shutdown cancels in-flight scans, opens and session
operations, then closes sessions once.

`internal/playback` now owns Cast/Roku/DLNA connector registration and
physical-capability to streaming-target mapping. The current CLI/TUI path uses
that same composition through small `cmd/castui` wrappers; `--list-devices`
uses the public core API. This is not a full TUI migration. Remote service and
credential-provider injection, media server/token lifecycle, queue/history
policy, event adaptation and TUI state remain staged boundaries in
[`docs/core-architecture.md`](core-architecture.md). F1/F2 rendering and
input were not changed.

Local Go 1.27.5 Linux/amd64, one job, 1 GiB memory cap:

```text
$ go test -race -p=1 ./pkg/core -count=1 -timeout=2m
ok   github.com/leonisauro/castui/pkg/core 1.027s

$ go test -p=1 -count=1 -timeout=10m ./...
ok   github.com/leonisauro/castui/internal/roku 10.965s
ok   github.com/leonisauro/castui/internal/streaming 0.007s
ok   github.com/leonisauro/castui/internal/termimage 0.756s
ok   github.com/leonisauro/castui/internal/tui 60.536s
ok   github.com/leonisauro/castui/internal/websocket 0.018s
ok   github.com/leonisauro/castui/pkg/core 0.017s
# exit 0; cmd/castui and preceding internal packages also passed

$ (cd testdata/core-consumer && go test -p=1 -count=1 -timeout=3m ./...)
ok   example.invalid/castui-core-consumer 0.011s

$ (cd testdata/core-consumer && go list -deps -f '{{.ImportPath}}' . | rg 'bubbletea|lipgloss|internal/tui')
# no matches
$ wc -l /tmp/castui-core-consumer-deps.txt
231 /tmp/castui-core-consumer-deps.txt

$ go vet -p=1 ./...
# exit 0

$ go build -p=1 ./...
# exit 0

$ go test -race -p=1 ./internal/dlna -run '^TestDLNAPausedAndReplacedLoadsCannotQualifyAsNaturalFinish/replacement' -count=5 -timeout=2m
ok   github.com/leonisauro/castui/internal/dlna 1.081s

$ go test -race -p=1 ./internal/dlna -count=1 -timeout=5m
ok   github.com/leonisauro/castui/internal/dlna 2.076s
```

No physical receiver, LAN, credential backend, listener or real media was
used by the consumer example. The synthetic consumer injects discovery and a
fake playback session; it exercises load/play/status/shutdown and separate
session state. `go vet` and `go build` exited 0. Hosted qualification is
PASS on final code SHA `9fd389a1e3f9ba82ec37b40f4168d8d4369ca21a`: CI 6/6
([53230191835](https://github.com/Leonisaurov/castui/actions/runs/53230191835)),
Termux Runtime 4/4
([53230191838](https://github.com/Leonisaurov/castui/actions/runs/53230191838)),
and distribution 5/5
([53230191831](https://github.com/Leonisaurov/castui/actions/runs/53230191831)).
The first CI attempt on `021c120` exposed scheduler-dependent timing in the
existing DLNA replacement test. The same job retry passed; the fixture now
uses a one-hour poll interval for the assertion explicitly requiring no
post-load PLAYING observation. The final SHA's entire selected race suite
passed. No production DLNA behavior changed in that follow-up. Next: audit the
API surface and continue the staged core boundary with an explicit
remote-session provider and lifecycle in a separate increment.

## Phase LXV — core session lifetime, DLNA finish proof and F2 app launcher

This checkpoint fixes two verified playback defects before widening F2. The
core's successful built-in DLNA open now outlives its short request context:
the open handshake remains cancellable, but session polling is owned by the
core/session until `Close`. Public loads on the built-in adapter receive
nonzero monotonic load generations. A real `httptest` SOAP renderer proves
polling continues after `OpenPlayback` returns and after the request context
is canceled, then stops after session close; it also observes generations 1
and 2 on successive public loads.

DLNA's opt-in ambiguous `STOPPED` completion policy no longer trusts a single
inherited `PLAYING` sample after a replacement URI. It requires authoritative
position movement within the current load generation; equal repeated samples
preserve that proof, backwards movement resets it. STOP/PAUSE, seek, no-media,
query error, identity contradiction, unknown state and invalid timing still
clear or consume the proof. The default remains fail-closed. The production
Session-to-TUI event-pump fixture now advances its synthetic receiver clock so
the real poller may interleave without manufacturing progress.

F2 app mode is a dedicated launcher view with auto/grid/list preference in
Settings. Wide screens use a multi-column tile grid with visibly larger local
Roku fixture icons and app names; compact screens use a one-column list. Arrow
navigation is spatial in grid mode, launch and click route by the app's exact
ID, and the same rendered rectangles drive hit testing and visible-icon
scheduling. The normal controller view drops the redundant navigation and
D-pad headings. The compact Settings viewport scrolls the six appearance rows
without overflowing 40x18.

Local Linux amd64, Go 1.27.5, one job, memory constrained:

```text
$ go test -p=1 ./... -count=1 -timeout=180s
PASS — every package, including internal/tui and pkg/core

$ go vet -p=1 ./... && go build -p=1 ./...
PASS — both commands exit 0

$ go test -race -p=1 ./pkg/core ./internal/dlna -count=1 -timeout=120s
PASS — pkg/core and internal/dlna

$ go test -race -p=1 ./internal/tui -run '^TestDLNASessionEventPumpAutoAdvancePolicies$' -count=5
PASS — production DLNA loopback event pump, 5 runs

$ go test -p=1 ./internal/tui -run '^TestRemoteAppLauncherGridUsesStableIDsAndCompactList$' -count=1
PASS — duplicate names, exact app ID, grid/list, compact resize

$ (cd testdata/core-consumer && go test -p=1 -count=1 ./...)
ok example.invalid/castui-core-consumer 0.010s
```

Final-source additional evidence:

```text
$ go test -race -p=1 ./pkg/core ./internal/dlna -count=1 -timeout=180s
ok github.com/leonisauro/castui/pkg/core 3.207s
ok github.com/leonisauro/castui/internal/dlna 3.038s

$ go test -race -p=1 ./internal/tui -run '^(TestDLNASessionEventPumpAutoAdvancePolicies|TestRemoteGallery|TestRemoteApps|TestPTYF2RemoteDesign)$' -count=1 -timeout=180s
ok github.com/leonisauro/castui/internal/tui 1.596s

$ (cd testdata/core-consumer && go test -p=1 -count=1 -timeout=3m ./...)
ok example.invalid/castui-core-consumer 0.012s

$ (cd testdata/core-consumer && go list -deps ./... | rg 'bubbletea|lipgloss|internal/tui')
# no matches; command printed: dependency-boundary: no Bubble Tea/Lip Gloss/internal/tui
```

Current-source PTY fixture evidence is stored in
[`docs/evidence/castui-lxv-f2-apps-100x40.png`](evidence/castui-lxv-f2-apps-100x40.png),
[`docs/evidence/castui-lxv-f2-apps-40x18.png`](evidence/castui-lxv-f2-apps-40x18.png)
and matching `.ansi` captures. They are real controlling-PTY output rendered
faithfully to PNG with synthetic apps and a local fake Roku session, not a
photo of a terminal or a physical Roku. The PTY screenshot run is visual-only;
key/click/ID routing is covered by deterministic production-handler tests.
Actual Roku, DLNA renderer, TV network, and physical terminal behavior remain
NOT TESTED. Exact code SHA `2a67c46ccff877940e4eb8262c2015bb127f7211`
passed hosted CI 6/6 ([53236586082](https://github.com/Leonisaurov/castui/actions/runs/53236586082)),
Termux Runtime 4/4 ([53236586001](https://github.com/Leonisaurov/castui/actions/runs/53236586001)),
and distribution 5/5 ([53236585995](https://github.com/Leonisaurov/castui/actions/runs/53236585995)).
All 15 exact-SHA jobs completed successfully. The docs follow-up is a separate
docs-only commit; code qualification remains pinned to the SHA above.

## Phase LXVI — concurrent shutdown result and larger F2 launcher tiles

`pkg/core.Core.Close` now has one teardown owner and a completion barrier.
Concurrent and later callers wait until playback sessions, in-flight discovery
and registry shutdown have drained, then receive the same categorized result.
A barrier-backed session reproduces the former defect (the second Close
returned nil while the first teardown was still blocked); the regression now
checks one teardown call and the shared error. Successful idempotence,
discovery cancellation and late-open shutdown remain covered.

The F2 app launcher now uses one geometry plan for tile dimensions, visible
range, hit rectangles, spatial navigation and visible-icon scheduling. Wide
layouts use taller local icon tiles based on available viewport height; compact
layouts remain a list. A textual focus marker remains visible without relying
on color. The launcher presents one header and one app/range count, and its
navigation hint matches the grid or list mode. Synthetic fixtures include 20
apps, duplicate display names with distinct IDs, and an actual loopback fake
404 for the app named “Sin icono”.

Local Linux amd64, Go 1.27.5, serial resource cap:

```text
$ go test -p=1 ./pkg/core -run '^(TestConcurrentCoreCloseWaitsForSharedTeardownResult|TestCoreCloseCancelsAndWaitsForDiscovery|TestShutdownRacingOpenClosesLateSession)$' -count=10 -timeout=60s
ok github.com/leonisauro/castui/pkg/core 0.36s

$ go test -race -p=1 ./pkg/core -run '^(TestConcurrentCoreCloseWaitsForSharedTeardownResult|TestCoreCloseCancelsAndWaitsForDiscovery|TestShutdownRacingOpenClosesLateSession)$' -count=3 -timeout=120s
ok github.com/leonisauro/castui/pkg/core 1.196s

$ go test -race -p=1 ./internal/tui -run '^(TestRemoteGalleryLargeTilesScrollFallbackAndFocusMarker|TestRemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages|TestRemoteGalleryUsesSafeTextFallbackForKittyAndSixel|TestDLNASessionEventPumpAutoAdvancePolicies)$' -count=1 -timeout=180s
ok github.com/leonisauro/castui/internal/tui 2.652s

$ go test -p=1 ./... -count=1 -timeout=180s
PASS — every package

$ go vet -p=1 ./... && go build -p=1 ./...
PASS — both commands exit 0
```

Current-source controlling PTY output and faithfully rendered PNGs are versioned
under `docs/evidence/castui-lxvi-*`. F2 gallery grid is 100x40, compact list is
40x18, and a distinct controller frame is 100x40. F1 playback is 100x40 and
40x18; its recognizable landscape frame is FFmpeg output from a synthetic local
MP4 without sidecar/embedded cover. The PTY capture itself is visual-only; app
ID routing, 404 fallback, seek and playback commands are asserted separately by
production-handler/fixture tests. No physical terminal, Roku, DLNA renderer or
LAN was used. See the evidence manifest for exact commands, output and hashes.

Exact code SHA `9de4e4559c91af53f05f5dd7012763c03fd1086a` passed hosted CI 6/6
([53240646561](https://github.com/Leonisaurov/castui/actions/runs/53240646561)),
Termux Runtime 4/4 ([53240646545](https://github.com/Leonisaurov/castui/actions/runs/53240646545)),
and distribution 5/5 ([53240646555](https://github.com/Leonisaurov/castui/actions/runs/53240646555));
all 15 job conclusions are success and each run head equals the code SHA.
Main remains unchanged; no merge or release was made.

## Phase LXVII — bounded F2 gallery width and height

An independent review found a cached-artwork rendering case that the previous
gallery tests missed. With 20 PNG icons and a four-column grid at 100x40, the
production `View` returned 64 rows. Lip Gloss `Width` includes border and
padding, but tile rows were laid out as if the argument were content width; a
93-cell image row wrapped in the 90-cell inner area. The panel now budgets its
two-cell border and two-cell horizontal padding in the rendered width. The
same frame is 40 rows and 98 columns, within a 100x40 terminal.

The regression sweeps 11 widths from 40 through 140 by 10, four heights
(18, 24, 40, 50), Unicode and ASCII, 20 cached synthetic icons with three
aspect ratios, and the last scroll window. It checks that text/footer/hits
stay within the terminal, visible hit IDs equal the icon scheduler range, and
render/resize sends no device command. Existing grid selection and app-ID
launch tests continue to cover mouse routing.

The current-source F2 captures at 100x40 and 120x45 both show the second row
and footer inside the captured terminal; ID 18 is named “Sin icono” and its
synthetic loopback HTTP 404 is observed. Raw ANSI and faithful PNGs are stored
in `docs/evidence/castui-lxvii-gallery-frame.md`. The captures are visual-only;
real Roku app icons and physical graphics behavior are NOT TESTED.

At Phase LXVII, the wide modular workbench preset was NOT STARTED; it is
implemented in Phase LXIX below. This gallery-frame fix kept F1/F2/F3 paths
independent and changed no protocol behavior, session routing or receiver
state.

Exact code SHA `624f6d6cbcdbe556da3d1e9e5a86dc8f87e11e67` passed the hosted CI
workflow 6/6 ([53243766672](https://github.com/LeonisauroV/castui/actions/runs/53243766672)),
Termux Runtime 4/4 ([53243766671](https://github.com/LeonisauroV/castui/actions/runs/53243766671)),
and distribution 5/5 ([53243766673](https://github.com/LeonisauroV/castui/actions/runs/53243766673)).
Local Go 1.27.5 `go test -p=1 ./... -count=1 -timeout=180s`,
`go vet -p=1 ./...`, and `go build -p=1 ./...` exited successfully. The
focused 88-layout/routing regression suite also passed under `-race`.

## Phase LXVIII — F2 gallery click geometry

The compact F2 gallery at 60x24 had a real mismatch: the panel was drawn
centered while its app hit targets used a different horizontal origin. A click
on the visible app name missed, while a click in trailing blank space launched
the app. The renderer and hit geometry now share the effective panel origin;
list hits cover only the visible icon/name. Grid placeholders retain their
planned tile size and center their initial, with the full name below.

Local Linux amd64, Go 1.27.5, serial one-job and 1 GiB cap:
- PASS full `go test -p=1 ./... -count=1 -timeout=180s`.
- PASS targeted gallery routing/geometry race suite, `go vet -p=1 ./...`,
  `go build -p=1 ./...`, and `git diff --check`.
- Widths 40, 60, 70, 80, 91, 92, 100 and 120 cover compact list and wide
  grid. Click positions come from actual rendered text and icon rows; exact
  app ID dispatches once, outside clicks are inert, and navigation, wheel and
  resize do not launch an app.
- Current-source controlling PTY output is in
  `docs/evidence/castui-lxviii-hit-test.md` (100x40 grid and 60x24 compact
  list, synthetic catalog/icons). It is visual evidence; interaction is
  separately covered by model tests.
- Physical Roku, real catalog, LAN and owner terminal remain NOT TESTED.
- Exact code SHA `a687cd99e0f9d761bd66bd057791781499d7e631` passed hosted CI 6/6
  ([53246922040](https://github.com/LeonisauroV/castui/actions/runs/53246922040)),
  Termux Runtime 4/4 ([53246922026](https://github.com/LeonisauroV/castui/actions/runs/53246922026)),
  and distribution 5/5 ([53246921995](https://github.com/LeonisauroV/castui/actions/runs/53246921995)).
  All 15 jobs completed successfully with the exact code SHA.

The modular player/controller/files workbench is implemented in Phase LXIX
below. This checkpoint closes the reproduced accidental-launch defect first.

## Phase LXIX — modular player, remote and files preset

The F2 gallery grid had one remaining hit-bound defect: each tile's target
included the blank separator row after its app label. A production-model test
measured the visible BetaApp label and the next empty cell at 100x40. Before
the correction, both clicks dispatched Beta's launch (ID 13); now only the
visible label/icon rows are interactive, and the separator does nothing.

The first selectable modular preset is now available in Appearance settings.
It places a larger player/artwork panel at upper left, a narrow controller at
right, and a read-only preview of the already cached file list below the
player when height permits. The shared workbench frame plan supplies the
player seek frame, remote controller origin and file preview bounds. Choosing
or resizing the preset performs no playback, filesystem or remote operation;
the compact 60x24 and 40x18 terminals retain the existing player layout.
Appearance settings can restore the classic layout. Free panel dragging and
per-panel persistence remain future work.

Current-source controlling-PTY output from the production TUI, with a
synthetic FFmpeg landscape and loopback Roku plus in-memory remote fixture, is
stored in [`docs/evidence/castui-lxix-workbench.md`](evidence/castui-lxix-workbench.md).
The 100x40 and 120x45 captures show the enlarged artwork/player, remote and
file preview. 60x24 and 40x18 captures show the compact fallback. They are
faithful PNG renderings of captured ANSI, not photos of a physical terminal.

The gallery separator regression and modular layout/configuration cases pass
in focused repeated tests. On the exact code SHA `f9243ed93a1fe5c44dfbd5b93229e4be89bd88ca`,
local full suite, selected race, vet/build and `gofmt -d` pass. Hosted CI 6/6
([53250709708](https://github.com/LeonisauroV/castui/actions/runs/53250709708)),
Termux Runtime 4/4
([53250709650](https://github.com/LeonisauroV/castui/actions/runs/53250709650)),
and distribution 5/5
([53250709670](https://github.com/LeonisauroV/castui/actions/runs/53250709670))
also pass with matching run head SHA. No merge or release. Roku/DLNA/TV, LAN,
real app catalog and physical terminal graphics remain NOT TESTED.

## Phase LXX — inline seek and interactive workbench files

The first seek regression came from fixed row offsets: projected receiver
progress inserts an extra detail line, so the hit target moved off the drawn
bar. The player now publishes the bar row it actually rendered. Inline remote
input is routed through the last published remote hit geometry; a click on
the player bar reaches F1 and a click on time/detail or remote whitespace
does nothing. Geometry tests cover projected/confirmed, stale/unknown,
pending and seek-entry rows, with a PAUSED Cast fixture.

The modular files area is now an interactive view of the existing browser
cache, rather than only a preview. `l` loads the current directory into that
cache while keeping the workbench open, `Ctrl+F` toggles files focus, arrows
and page keys navigate, Left moves to the parent, primary click selects a
visible row, and Enter opens a directory or explicitly loads the selected
file once. Hit rows are checked against the actual rendered label. Focus,
selection, resize and hover do not send remote or playback commands. The
narrow controller uses the full vertical arrangement in the wide preset, with
short non-overlapping Spanish volume labels. F1/F2/F3 and the 60x24 / 40x18
classic fallback remain.

Local Go suite, vet, build, focused race and current-source controlling-PTY
evidence are recorded in
[`docs/evidence/castui-lxx-workbench.md`](evidence/castui-lxx-workbench.md).
At 100x40, a real controlling PTY sent Ctrl+F, Down and Enter into the
synthetic fixture and confirmed exactly one selected file load. 120x45,
60x24 and 40x18 frames were also captured and reviewed. The renderer-generated
PNGs are faithful renderings of captured ANSI bytes, not hardware-terminal
photos. Mouse routing is verified by production-model input tests, not a
physical mouse.

Source checkpoint began at `d452c9578d3eb297248256e352669006773b72bb` and
code `725098674de3885666b6b16fd9a5ab57f29aeda5` passed CI 6/6
([53254295218](https://github.com/LeonisauroV/castui/actions/runs/53254295218)),
Termux Runtime 4/4
([53254295219](https://github.com/LeonisauroV/castui/actions/runs/53254295219)),
and distribution 5/5
([53254295228](https://github.com/LeonisauroV/castui/actions/runs/53254295228));
all 15 jobs match the code SHA. Physical Roku, Cast and DLNA playback, device mouse,
hardware terminal graphics, and LAN remain NOT TESTED. The next requested
slice is a separate, reversible panel editor with preview/confirm/cancel/reset
and no device commands during edit mode; free drag/drop is not part of this
phase.

## Phase LXXI — reversible modular layout editor

The requested fixes are complete on code SHA `153299160c3887bda157443badbec8520a7c4ec5`. A seek drag now starts only inside the visible progress bar; artwork and the neighboring gutter/time row are inert. The workbench places files immediately below the player. Resize clears file focus and stale geometry, hidden/clipped files fall back to the full browser, and modal routing takes precedence over panel hits.

From the modular preset, `e` opens an edit-only preview. The keyboard editor moves the remote between sides, adjusts remote width and file-panel height, toggles panel visibility, and supports reset, confirm/save and cancel. Changes remain a local draft until confirm; tests assert no device command during editing and that cancel leaves saved config untouched. Free drag/drop remains a later step.

The stale status pixels in the prior editor PNG came from the evidence ANSI renderer not honoring CSI erase-display. The actual PTY emitted the clear sequence; the evidence converter now implements it and the fresh editor capture is clean. This was not a reproduced production TUI overlay.

Evidence and exact commands are in [`docs/evidence/castui-lxxi-layout-editor.md`](evidence/castui-lxxi-layout-editor.md), with ANSI and PNG captures under `docs/evidence/castui-lxxi-workbench/`. Full Go suite, focused race, vet and build passed locally under the 1 GiB/one-job cap. Exact-SHA hosted qualification passed: CI 6/6 ([53258961891](https://github.com/LeonisauroV/castui/actions/runs/53258961891)), Termux Runtime 4/4 ([53258961935](https://github.com/LeonisauroV/castui/actions/runs/53258961935)) and distribution 5/5 ([53258961914](https://github.com/LeonisauroV/castui/actions/runs/53258961914)); all 15 jobs passed. Physical devices, LAN and hardware terminal graphics remain NOT TESTED.

## Phase LXXII — small-terminal editor and remote/gallery presentation

The workbench editor remains recoverable when resized below 48x16 while open:
it suspends draft controls, shows a visible Escape cancellation instruction,
ignores hidden controls and cancels without device calls. Regression and PTY
flows enter at 120x45 and resize the active editor to 30x12 and 20x10.

The wide workbench remote height is persisted and adjustable from 14 through
28 cells, defaulting to 22. Full-screen F2 reserves its chrome and caps body
height to the terminal. Decorative controller section rows and gallery
separators default off and can be enabled in Appearance; they are actually
omitted from the render when off. Gallery focus now marks both sides of the
icon rows and fills the selected label while retaining the same tile hit box.

Current-source PTYs cover F1 at 100x30, 100x40, 120x45, 160x50, 200x60 and
40x18; F2 at 100x40, 120x45, 160x50, 200x60 and 40x18; a 20-app launcher at
100x40 and 40x18; and the active editor after resize to 30x12 and 20x10. They
use a synthetic FFmpeg MP4, loopback Roku fixture and in-memory remote/app
fixtures. Raw ANSI, PTY output and faithful PNG renderings are versioned under
`docs/evidence/castui-lxxii/`; these are not hardware-terminal photos.

The launcher continues to fall back to Unicode/text when a preference asks for
Kitty or SIXEL. Multi-placement ownership/cleanup is not implemented: Kitty
cleanup is image-ID-wide and SIXEL lacks portable selective deletion. F1's
image backend is unchanged. Physical Roku/Cast/DLNA, LAN, physical mouse/font
behavior and native terminal image protocols remain NOT TESTED. Next requested
slice: protocol-gated keyboard text entry, deletion and submit for Roku and
Android only; do not add unsupported LG/Samsung controls.


## Phase LXXII qualification — exact-source checkpoint

Final source SHA `cf48552d9cffa5bc514ea6abd01490a7ee3fc2f7` is pushed to `work/product-maturation-distribution`. The additional test-fixture pictograms are original, generic category drawings only; the test suite and PTY gallery still exercise duplicate names by distinct app IDs and the actual synthetic 404 fallback. The 84 raw ANSI/log/PNG artifacts are verified by `docs/evidence/castui-lxxii/SHA256SUMS`.

The exact-source hosted runs are all green: CI 6/6 (`53264987019`), Termux Runtime 4/4 (`53264986910`), and distribution 5/5 (`53264986841`), 15/15 in total. Local full Go suite, selected TUI race, `go vet` and `go build` also passed. Native Kitty/SIXEL gallery placement and physical Roku/Cast/DLNA/terminal behavior remain NOT TESTED. The next requested slice is protocol-gated remote keyboard text entry/deletion/submit for Roku and Android only, retaining safe fallbacks where adapters do not advertise support.

## Phase LXXIII — remote text and suspended editor safety

The reversible panel editor now treats a viewport below 48x16 as suspended:
Escape cancels, while commit, reset, navigation, and clicks leave the draft and
persisted layout unchanged. Enlarging the terminal resumes the exact draft.
The 40x18, 30x12, and 20x10 regression fixtures cover those actions.

F2 uses the available terminal height for its controller groups and reserves
space when text entry is open. Remote text starts in local-edit mode. Printable
Unicode is retained in the local buffer; control and multiline paste is rejected
atomically and the bounded line is sent once on Enter. Roku advertises its ECP
Backspace and Enter keypresses separately for an explicit direct mode, while
reporting that it cannot know whether the TV has a focused text field. Android
text uses its negotiated IME batch capability; its coarse text capability does
not imply remote Backspace or Submit. Escape cancels queued direct work, device
changes invalidate late results, and failed sends are not retried. Text contents
are not logged or persisted.

Current-source controlling PTY captures and raw ANSI/log output are in
`docs/evidence/castui-lxxiii/`. F1 frames use an FFmpeg-generated synthetic
landscape MP4, loopback Roku playback, an in-memory remote and synthetic files;
the 100x40 file flow loads one selected sample once. F2 has a 160x50 controller
frame and 100x40/40x18 local text editing flows (`Ctrl+U`, type `Prueba`,
Backspace leaves `Prueb`, zero remote commands). PNGs are faithfully rendered
from the captured ANSI using the checked-in renderer; they are not photos of a
physical terminal. Full Go tests, focused race tests, vet and build passed with
the workspace's one-worker/1GiB cap. See the accompanying evidence report for
exact commands and fixture scope. Physical Roku/Android text input, physical
terminal font/mouse/graphics behavior, and all LAN/device behavior remain NOT
TESTED.

The next UI slice remains explicit mouse-based panel move/resize editing, with
preview/confirm/cancel and shared render/hit geometry. Native F2 Kitty/SIXEL
multi-placement and physical text-field focus are still unqualified; the
existing Unicode/text fallback and local-edit default remain in place.

## Phase LXXIV — atomic direct-text input and responsive cursor

Explicit Roku direct-text input now rejects an oversized terminal event as a
whole before queuing any prefix. The bounded queue accepts the exact remaining
capacity, rejects a subsequent event without sending it, and retains local text
until an explicit submit. The local line is rendered as a width-bounded trailing
grapheme viewport, so the cursor and end of long text remain visible at narrow
sizes and after resize; the full buffer is unchanged. F2's dedicated controller
is capped at 32 body rows on tall terminals to reduce the large gaps between
control groups.

Added production-model regressions for 300-character atomic paste rejection,
256-character Unicode delivery, remaining-capacity rejection, emoji/combining/CJK
grapheme visibility, resizing across 30x12, 40x18, 100x40 and 160x50, and no
commands from resize. The full suite and focused race pass under the one-worker,
1 GiB workspace cap. F1 PTY tests assert the direct rendered model rows around
the synthetic landscape title have the expected panel border; raw ANSI/PNG still
shows a leading `2` in the evidence renderer, so no separate terminal-emulator
verification is claimed. The evidence renderer now interprets Backspace, and
the compact text raster agrees with the logged `Prueb` buffer.

Current source PTY artifacts are versioned in `docs/evidence/castui-lxxiv/`;
details and commands are in `docs/evidence/castui-lxxiv-text-window.md`. These
are real controlling-PTY captures with synthetic fixtures, and the PNGs are
renderer outputs. Physical Roku/Android text fields, device behavior, physical
terminal rendering/mouse, and native Kitty/SIXEL behavior remain NOT TESTED.

Next requested increment: explicit pointer-driven panel move and resize within
the reversible edit session, with a visible preview, shared render/hit/focus
geometry, keyboard equivalent, confirm/cancel/reset, compact suspension, and no
TV/session actions during editing. Free drag/drop and native gallery placement
remain separate work.

Exact source qualification: code SHA `ee01443715212aa4b8717393816a1b1c2b0d895c`.
Hosted CI 6/6 ([53273352188](https://github.com/LeonisauroV/castui/actions/runs/53273352188)),
Termux Runtime 4/4 ([53273352195](https://github.com/LeonisauroV/castui/actions/runs/53273352195)),
and distribution 5/5 ([53273352190](https://github.com/LeonisauroV/castui/actions/runs/53273352190));
15/15 jobs, each run head matches the code SHA. The subsequent docs-only commit
adds these run links without changing the qualified source.

## Phase LXXV — pointer-driven reversible layout editing

The local layout editor now supports primary-button drag handles for moving
the remote controller left/right, changing its width and height, and changing
the file panel height. Checkbox, reset, save, and cancel controls are clickable
only on their rendered labels. Keyboard editing remains available. Draft changes
stay local until Save; Cancel discards them and Reset only changes the draft.
The persisted result is normalized, and the next live workbench uses the same
remote geometry. Any key input or terminal resize clears pointer capture, so a
late mouse release cannot finish a stale gesture. The editor captures pointer
input before normal playback/remote routing. Suspended small-terminal editor
behavior remains unchanged: Escape is the only active action below 48x16.

Local text Backspace now deletes one extended grapheme with `uniseg`; a
decomposed accent, paired flag, and joined emoji are each removed atomically.
This path is local-only and does not send remote commands.

Production-model tests cover drag left/right, width/height/files-height,
checkbox, save/reload, cancel, reset, outside and non-primary buttons, resize
and late release, compact suspension, and zero remote calls. The same folder
contains controlling-PTY ANSI/log captures and PNG replays: [Phase LXXV
evidence](evidence/castui-lxxv/README.md). At 100x40 the mouse fixture changes
the draft remote width from 32 to 40; the saved width stays 32 and remote
command count is zero. At 40x18 the suspended view shows Escape.

Exact code checkpoint: `e07207dcd97ace81eca19281256d810dcfedbe39`, pushed to
`work/product-maturation-distribution`. Local Go 1.27.5 full suite, focused TUI
race, vet and build passed under the one-worker/1GiB cap. Hosted exact-SHA CI,
Termux Runtime and distribution passed 15/15: CI 6/6
([53277697415](https://github.com/Leonisaurov/castui/actions/runs/53277697415)),
Termux Runtime 4/4
([53277697318](https://github.com/Leonisaurov/castui/actions/runs/53277697318)),
and distribution 5/5
([53277697362](https://github.com/Leonisaurov/castui/actions/runs/53277697362));
each run is tied to the exact code SHA above. `main` stayed at
`6ca3f74b9a851ec70ed5ebc0144330a1532fbec0`.
Physical mouse behavior, physical terminal rendering, Roku/Cast/DLNA hardware,
LAN and native Kitty/SIXEL remain NOT TESTED. Next: extend the editor to
adding/reordering independently rendered modules using the same geometry and
input ownership model; free-form drag/drop remains outside this slice.

## Phase LXXVI — visual layout preview and drag recovery

The reversible editor now renders a miniature player/controller/files plan,
not only parameter text. It uses the same `workbenchColumnPlan` as the live
modular frame. Visible `[M]`, `[W]`, `[R]`, and `[F]` handles move the remote
side or resize remote width, remote height, and files height. Keyboard
selection/adjustment and explicit Save/Reset/Escape remain available. At
60x24 the active editor keeps all actions visible; below 60 columns or 24 rows
it suspends edits and leaves Escape visible, including 48x16 and 60x17.

Mouse edits derive from the pointer-down snapshot on every motion. Returning
to the initial point restores the draft; the remote-side neutral zone restores
its initial side. Losing left-button state cancels capture and restores the
starting draft. A drag returned to origin remains a drag, not a click. Preview,
drag and reset do not persist before explicit confirmation or issue device
commands. Production tests cover all four drag values, return-to-origin,
neutral crossing, lost-button/late-release, compact suspension, visible
handles, save/reload and shared frame bounds.

Real controlling-PTY streams use synthetic FFmpeg media, a loopback Roku
fixture and in-memory remote state. Raw ANSI/log and PNG evidence is in
[`docs/evidence/castui-lxxvi/README.md`](evidence/castui-lxxvi/README.md). At
100x40 an actual SGR drag on `[W]` changes draft width 32→40 while saved width
remains 32 and remote commands remain zero. A keyboard PTY changes width to
34, saves it, reloads config and observes zero remote commands. A 60x24 PTY
shows the active editor; a 48x16 PTY confirms the suspended Escape-only path.

Local Go suite, selected race, vet/build and diff checks passed under Go
1.27.5 with the 1-worker/1-GiB cap. Exact code SHA
`0ba72f47a0c4d24e58cb41e2e4f8dea02cea3b57` is pushed to
`work/product-maturation-distribution`; hosted CI run `53282270209` passed
6/6, Termux Runtime run `53282270240` passed 4/4, and distribution run
`53282270227` passed 5/5 (15/15). Physical terminal, physical mouse,
Roku/Cast/DLNA, LAN, Kitty and SIXEL remain NOT TESTED.

Next: add an Apps panel as a separately selectable, show/hide-able module in
the same normalized draft and geometry plan. Preserve app identity, selected
ID, scroll and remote target; layout editing must not launch apps. Free
drag/drop, arbitrary panel trees, native Kitty/SIXEL placement, GUI/APK/FFI
remain separate work.

## Phase LXXVII — compact-accurate preview and Apps workbench module

The editor uses the same modular-layout eligibility predicate as the live
workbench. After resizing to 60x24 or 80x28, it labels the actual classic
fallback instead of calling the modular arrangement effective. The remote
width handle is placed on the real shared edge, and pointer movement maps to
width changes consistently for either remote side. Remote-height editing
remains independent of the player preview height.

Apps is an optional, persisted lower-workbench module with hidden/left/right
placement and a bounded width. It can sit beside Files or use the lower area
when Files is hidden. Its list is populated only by the existing explicit
remote app enumeration path. The panel binds its cached list to the remote
device ID, protocol, and verified endpoint; rows launch only on Enter or a
primary click on a visible row, using app ID rather than display name.
Navigation, resize, and layout editing do not launch apps. The editor's Apps
row and `[A]` width handle only change the local draft until Save. Compact
terminals keep the existing fallback behavior.

Focused model regressions cover compact resize preview, both remote sides,
remote-height isolation, placement/width persistence, duplicate app names,
stale target rejection, non-primary/outside clicks, and exact one-time launch
on explicit Enter; a primary click only selects and focuses. The lower-panel
plan is shared by preview, render, hit geometry, and icon scheduling. This is a text launcher; artwork remains in the
existing F2 app gallery. Physical terminals/devices and Kitty/SIXEL behavior
remain NOT TESTED.

Fresh controlling-PTY ANSI/log and PNG evidence is in
[`docs/evidence/castui-lxxvii/README.md`](evidence/castui-lxxvii/README.md); it
shows the 120x45 modular Apps panel and editor using synthetic fixtures. The
reproducible local checks completed under Go 1.27.5 with one worker and a
1-GiB memory cap:

```text
go test -p=1 ./... -count=1 -timeout=360s       PASS
go test -race -p=1 ./internal/tui -run '^(TestWorkbench.*|TestModularWorkbench.*)$' -count=1 -timeout=180s  PASS
go vet -p=1 ./...                              PASS
go build -p=1 ./...                            PASS
git diff --check                               PASS
```

Exact source SHA `f9e34b63566a8d880c1ee34afd038533d1f58014` is pushed to
`work/product-maturation-distribution`. Hosted CI run `53288530196` passed
6/6, Termux Runtime run `53288530195` passed 4/4, and distribution run
`53288530145` passed 5/5 (15/15). The matrix records those exact runs.


## Phase LXXVIII — exclusive workbench focus and cached Apps presentation

The embedded Files and Apps panels now use one focus setter, so their input
state cannot be active at the same time. A File row click transfers focus to
Files; Ctrl+F does the same. A click on an Apps card selects its stable app ID
and focuses Apps but does not launch it. Enter is the explicit launch action.
Tab/Shift+Tab transfer focus, Escape clears panel focus, and Space is consumed
while either embedded panel owns focus. Focus is cleared on resize, workspace
switch, modal routing, and remote-screen entry.

Apps shows the friendly remote target name. It reuses the existing F2
device/protocol/endpoint/app-scoped icon cache; rendering does no I/O, and
only the shared visible-card range is scheduled. Wider/taller areas use a
small grid and short areas use a compact icon/list view. Cached-icon misses
keep the bounded text/initial fallback. Kitty/SIXEL multi-placement is not
claimed.

The independent focus counterexample was covered in production Model.Update:
select an Apps entry, transfer focus to Files by row-click or Ctrl+F, press
Enter; both routes remain remote-launch count 0. The reciprocal Tab/Shift+Tab,
Space, Escape, resize and workspace-switch regressions also pass. Visible app
click selects exactly the clicked ID; Enter launches that ID exactly once.
Fresh controlling-PTY streams for the modular F1 workbench and F2 gallery at
120x45 and 40x18 are versioned in
[`docs/evidence/castui-lxxviii/README.md`](evidence/castui-lxxviii/README.md). They
use synthetic media/apps, a loopback Roku fixture and an intentional HTTP 404;
PNG files are faithful ANSI replays.

Local Go 1.27.5 checks passed under a single worker and 1-GiB memory cap: the
full suite, focused workbench/PTy suite, focused race suite, `go vet`, `go
build`, and `git diff --check`. Physical receivers, LAN, terminal graphics,
Kitty and SIXEL remain NOT TESTED.
