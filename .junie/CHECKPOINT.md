# CastUI engineering checkpoint

## Phase XXI follow-up — audit, qualification and deployment gate (2026-12-28)

- Local development tip is `835baa8fe035cd12cf305e68494183e467902379` on
  `work/product-maturation-distribution`, three commits ahead of the live
  `origin/work/product-maturation-distribution` tip `48e1be4d9e8892c2f366b3fd98f1293d473e1616`.
  Protected `main` (`b2075a96e17d83647fec10a192c5d280ad832f91`) and the frozen
  `rc/phase-v-8d633663` tag are unchanged. Existing untracked Arch outputs and
  the two other worktrees were not modified.
- Source review confirms ordinary interactive `main` skips synchronous
  discovery, renders the picker before starting `Model.Init`'s 10-second scan,
  and receives batches through a one-slot event channel. The six fixed sources
  run concurrently; scan generations reject stale events, and cancellation is
  issued on superseding scans and shutdown. Headless listing and explicit
  target paths remain synchronous. Source review is not proof of leak-free
  behavior for any provider that ignores its context.
- The pre-fix `internal/device` focused tests passed, then exposed missing TUI
  translation calls corrected in `50f3cd8`. Two later TCR invocations covering
  CLI/device/TUI discovery regressions were killed with exit 137 after system
  memory fell below the unchanged 1 GiB reserve. `gofmt` and `git diff --check`
  passed; no post-fix test, race test, build, real startup measurement, or
  install qualification completed. A later resource snapshot was 930 MiB, so
  no further compilation attempt was made.
- Strong ID/shared `HardwareID` reconciliation is implemented, not general
  physical identity resolution. Current producers include Android TV Remote v2
  `bt` MAC, DLNA UDN and LG SSAP UPnP UUID; Android TV ADB mDNS remains
  endpoint-derived and does not provide a cross-protocol ID. Names, model,
  manufacturer and IP alone remain insufficient. A persistent
  user-confirmed association/separation flow is not implemented. Proposed
  design: confirm links between protocol-scoped endpoint identities in the
  existing device-details/Settings flow, persist those identities (not names or
  addresses), provide explicit separation, and never merge credential accounts
  as a side effect. Address-only provisional links must be reconfirmed after an
  address change.
- The LG user service was rechecked as `active` (reported MainPID `2237660`),
  but its current DLNA playback state was not queried; service activity is not
  proof of current playback or ordinary discovery availability. No discovery,
  TV command, or playback operation was performed.
- `castui` still resolves through the intentional `~/.local/bin/castui` symlink
  to `bin/castui`; installed SHA-256 remains
  `1a63152b3fdfea60a52338b3f48b486a0ef79722f0dfc4db8fd0f714c201ffd8`, with
  `e09f480+dirty` Go metadata and CLI commit `unknown`. No replacement was
  built or installed. The local-only commits have author/committer metadata
  outside the account-verified GitHub no-reply policy; the established safe
  identity is available from `main`, but this branch was not pushed. Hosted
  CI remains blocked by the known billing gate; do not dispatch another
  identical run.
- Stabilization status: source implementation exists; post-correction
  qualification and global deployment remain blocked. When TCR admission is
  stably above its reserve, run the focused discovery/TUI/CLI tests once, then
  build with `packaging/version.sh` linker stamps and replace the installed
  binary atomically with rollback. Measure first-frame and discovery latency
  using that exact executable; do not infer them from the mock timing test.

## Phase XXI — non-blocking discovery and capability reconciliation (2026-12-28)

- Source commit `cdb5a1b78968a059cdd769b19f05633450247169` removes the
  synchronous initial `device.Discover` from the ordinary interactive picker.
  The TUI schedules a bounded 10-second scan after initialization; the six
  registered discovery sources run concurrently and publish completed source
  batches progressively. Headless `--list-devices` remains synchronous; an
  explicit `-d` target and diagnostic LG modes still resolve before TUI start.
- Discovery merges only equal physical IDs or shared advertised hardware IDs.
  Streaming/remote capabilities and endpoint metadata are retained, matching
  workspaces update without replacing their sessions, and tab/list deduplication
  uses the same evidence. Same-name/IP observations without shared identity
  remain separate and are marked as an unconfirmed relationship (`~`/`≈`); this
  is intentional because Android TV ADB discovery has display-only mDNS names
  and provisional endpoint IDs, while Remote v2 advertises a separate `bt` MAC.
- The picker shows streaming/remote capability icons and protocol details.
  Entries absent from the latest scan and saved devices in Settings are marked
  unknown rather than asserted offline. Normal discovery includes the existing
  DLNA MediaRenderer source with no LG-specific filter; targeted IP resolution
  remains available. The previously confirmed LG playback evidence is not
  repeated or extended here; no TV discovery or control was performed while
  its viewing service remains active.
- `internal/device` focused progress/identity tests passed in the first admitted
  TCR invocation. That run also found absent `m.tr` calls in TUI code; fixed in
  `50f3cd837a032228bfea8fb14ae6c44260f0481c`. `gofmt` and
  `git diff --check` pass. The post-fix rerun was denied when TCR measured
  767 MiB available against the fixed 1 GiB reserve; no post-fix test/build ran.
- Normal install inspection still resolves `~/.local/bin/castui` to `bin/castui`.
  Its SHA-256 is `1a63152b3fdfea60a52338b3f48b486a0ef79722f0dfc4db8fd0f714c201ffd8`;
  it reports `devel (commit unknown)` and Go module metadata `e09f480+dirty`.
  No replacement or rollback change was made; the active LG service remains
  active (PID `2237660`). Build/install awaits adequate TCR headroom.
- Local branch is at `50f3cd8`, two commits ahead of `origin` at `48e1be4`.
  `cdb5a1b` author metadata did not match the sanitized publication allowlist,
  so these changes and this checkpoint remain local; no history was rewritten.
  Protected `main` and `rc/phase-v-8d633663` are unchanged. Existing untracked
  Arch artifacts were left untouched.

## Phase XX — preview task context cleanup (2026-12-28)

- Commit `f451884c852e065d5a5685e5bd71409bf2c7459f` cancels the completed
  browser-preview generation context when its current result is accepted. This
  releases the parent context's child reference instead of retaining one
  context per completed preview for the life of the application. Added a
  regression for completion cleanup; stale-result rejection is unchanged.
- `gofmt` and `git diff --check` passed. The new TUI regression was not run:
  `MemAvailable` measured 448 MiB, below TCR's fixed 1 GiB reserve, so no test
  or build was attempted. The normal `castui` binary was not replaced; the
  version-stamped build/install remains pending admission. Active LG playback
  service `castui-sample.service` remains untouched.

## Phase XIX — local photo and video previews (2026-12-28)

- Product work is based on `e09f4807432bb5ba3d49aa154ce090754d2f5131` on
  `work/product-maturation-distribution`. Files/Library browser selection now
  loads supported local photos independently from player cover-art lookup; an
  optional local `ffmpeg` extracts one 640×360-bounded PNG frame from selected
  video using one thread, local `file,pipe` protocols, a four-second deadline
  and the existing 12 MiB image limit. It does not write or modify media.
- Browser previews use a separate display lifecycle and a 24 MiB LRU cache
  keyed by path, size and modification time. Selection changes cancel work and
  generation/device/path checks discard stale results; selection alone issues
  no playback command. Existing Kitty/Sixel/Unicode rendering and measured
  terminal cell geometry are reused.
- Source commit `c50f3dec471afc1d80c0323817c28ea561db792a` is published and
  local/remote development tips match. Focused `internal/termimage` and
  `internal/tui` preview tests pass under TCR (`go test -p=1` with a 1 GiB
  reserve); the first TUI run exposed a missing `Interactive` flag in the test
  fixture, which was corrected before the passing rerun. `gofmt` and
  `git diff --check` passed; the full suite was not run.
- Installation inspection confirms `~/.local/bin/castui` intentionally points
  to unowned `bin/castui` (SHA-256
  `1a63152b3fdfea60a52338b3f48b486a0ef79722f0dfc4db8fd0f714c201ffd8`), the
  existing rollback binary remains available, and the active LG viewing service
  is active (PID `2237660`). Build admission was not attempted after
  `MemAvailable` measured 1019 MiB, below the fixed 1 GiB reserve. Therefore
  this source has not been installed; the current binary still has the old
  `unknown` CLI label. Do not rebuild solely to fix that label. Next: when
  headroom is safely above reserve, build `c50f3de` once with version/commit
  linker stamps and replace atomically with a new rollback copy.
- The active owner-confirmed LG playback service was not touched. No video
  thumbnail was extracted from owner media and no device operation occurred.

## Phase XVIII — capability-aware controls and observed playback identity (2026-12-28)

- The player derives Play, Pause, Stop and Seek controls from each production
  streaming session's reported capabilities. Unsupported operations are omitted
  from the compact controls and keyboard hints; keyboard seek, pause, resume
  and stop reject unsupported commands with a visible notice, and mouse seek is
  disabled. Stop remains restricted to media CastUI still owns.
- DLNA reads a bounded (256 KiB) DIDL metadata title from status; Google Cast
  retains `metadata.title` and the current `contentId`/media-session identity.
  The player displays observed titles with an explicit external-playback label.
  Cast ownership is reported only when the successfully loaded content ID and,
  when reported, receiver media-session identity still match; a replacement
  relinquishes ownership so TUI cleanup does not issue Stop for the external
  session. Cast `StopIfOwned` also refreshes receiver status and scopes Stop to
  the originally accepted media-session ID; unknown or changed identity yields
  an error and no Stop request.
- Added regressions for limited transport capabilities, visible external media
  titles, bounded DIDL parsing, Cast ownership loss, and safe Stop revalidation.
  These tests have **not** run. The prior focused TCR test was killed with exit
  137 after memory fell below the unchanged 1 GiB reserve; a later snapshot was
  1.48 GiB, and the final snapshot was 470 MiB. No further compiled validation
  was attempted. `gofmt` and `git diff --check` passed for this increment.
- No physical-device operation was performed. The owner-confirmed
  `castui-sample.service` remains running and was not
  modified; the current playback qualification remains limited to its
  previously reported executable and media.

## Phase XVII — ordinary DLNA discovery and startup reconciliation (2026-12-28)

- The normal device picker and add-device selector now accept an explicit
  address/name (`i`). Resolution remains asynchronous and bounded to 18
  seconds, with up to 6 seconds for targeted discovery. For a literal IPv4
  address, CastUI checks existing multicast DLNA results first, then sends one
  unicast SSDP MediaRenderer request only to that entered host before
  considering Cast. Descriptions pass the existing source and URL validation;
  friendly names and AVTransport metadata are retained. The action step
  requires explicit playback; the resolver never opens SSAP or another
  remote-control session.
- Device labels prefer an advertised streaming endpoint, keeping streaming
  capability visible independently from remote-control endpoints. Verified
  DLNA capabilities flow through the normal streaming service connector, not
  the LG diagnostic option. A manual addition enters the same device action
  flow as a discovered entry and does not replace existing workspaces.
- DLNA playback now reconciles a renderer that accepted `SetAVTransportURI`
  but has a slow `Play` response/status. It reports `BUFFERING` during a
  bounded 30-second startup window; `START_TIMEOUT` explicitly means startup
  was not confirmed, not that the renderer conclusively rejected the request.
  A reported `CurrentTransportStatus=ERROR_OCCURRED` is a distinct definitive
  renderer error. Later `PLAYING` status clears either prior notice, and the
  accepted URI remains served while the renderer still owns it. A changed
  `CurrentURI` clears ownership without sending `Stop`; playback retry is not
  automatic or indefinite.
- Added protocol and TUI regression source for single-host SSDP, multicast-miss
  IP resolution, retained DLNA capabilities, picker/add-tab flows without
  implicit connection, timeout reconciliation, late start, external URI
  replacement and visible per-device error state. `gofmt` and
  `git diff --check` passed. A focused TCR run started at 1,161 MiB available;
  the selected `internal/device` regressions passed, then TCR terminated the
  run with exit 137 when free memory fell below its unchanged 1 GiB reserve.
  `internal/dlna` and `internal/tui` results are unavailable; do not retry until
  admission is available. No physical discovery or playback command was sent.
- The owner-confirmed service `castui-sample.service`
  remains active and untouched. Existing untracked Arch package/build outputs
  are also untouched. The full source change is not yet build- or
  protocol-qualified; the current LG hardware evidence applies only to the
  earlier executable and one faststart media session.

## Phase XVI — consolidate LG DLNA playback (2026-12-28)

- The active service `castui-sample.service` remains
  running. Its executable is
  `~/cache/castui-sample/castui-updated`, SHA-256
  `089fd3ce6927b5c84fdb6623db9c8d0c06f682f64b28bdb6efa1f85ec5fbf204`; its
  arguments target only `192.0.2.34` and
  `~/cache/castui-sample/sample-video-1x1-faststart.mp4`.
  Build metadata identifies base source `9191cf4c030e4e54b85da4b37cd53f6bf2d39c68`
  plus the local DLNA Play-timeout worktree change. The owner confirmed visible
  video and audible audio for this one LG session. This does not qualify the
  current interactive TUI, other DLNA receivers, or all media formats.
- The DLNA session correction preserves ownership and `BUFFERING` after a
  `Play` timeout when `SetAVTransportURI` had succeeded and the caller context
  remains active. It avoids cleanup that previously closed the media server
  while the LG could still be fetching. Explicit UPnP errors and caller
  cancellation retain cleanup behavior. `TestLoadPlayTimeoutKeepsAcceptedURIBuffering`
  covers the pending response and absence of cleanup; the headless status text
  now reports that playback was requested rather than claiming it is playing.
- The ordinary TUI and headless paths both use `newStreamingService`, which
  registers the native DLNA connector from discovered AVTransport capabilities.
  TUI local-file playback uses its per-device media server and the same
  `Session.Load` path; the server uses `http.ServeContent` for byte-range
  requests. Direct playback of the original file remains the preferred path.
- Faststart necessity is not established: the original MP4 attempt failed
  before the timeout correction, a faststart attempt also failed before that
  correction, and the successful attempt used both the correction and the
  faststart copy. Do not add automatic remuxing or assume every MP4 needs it.
  The original Downloads file was not modified. Reconsider preparation only
  after a safe original-file trial when the current viewing session is over.
- The focused regression has not run: available memory measured 884 MiB and
  later 920 MiB, both below TCR's 1 GiB reserve. No test/build retry or
  additional TV operation was made; `gofmt` and `git diff --check` passed. The
  ordinary reserve and active playback service were left untouched.

## Phase XV — LG DLNA playback completed (2026-12-28)

- The owner confirmed the LG at `192.0.2.34` visibly plays the requested
  `sample video 1x1` video with audio. Read-only AVTransport status reported
  `PLAYING`, and `GetPositionInfo` reported `00:00:15` with the current URI
  pointing at the CastUI media server. No other receiver was targeted.
- The first `9191cf4` executable reached the LG over DLNA, but the original
  MP4 placed its `moov` atom at byte `1,318,063,371`, after the media data. The
  LG fetched only an initial range; its AVTransport `Play` SOAP response timed
  out after five seconds, and CastUI's failure cleanup closed the source.
- A no-reencode stream-copy was created at
  `~/cache/castui-sample/sample-video-1x1-faststart.mp4`.
  Its `moov` atom is at byte 40 before `mdat`; H.264 Main Level 4.0, AAC-LC,
  dimensions, duration, and original Downloads file were preserved.
- The local follow-up in `internal/dlna/session.go` keeps an accepted URI in
  `BUFFERING` on an HTTP timeout from initial `Play`, instead of stopping and
  closing media while the renderer may still be fetching. Explicit UPnP errors
  and caller cancellation still use the existing failure/cleanup behavior.
  A focused regression was added in `internal/dlna/session_test.go`; the
  headless message now says playback was requested rather than claiming a
  confirmed playing state.
- Updated native Linux/amd64 executable:
  `~/cache/castui-sample/castui-updated`, SHA-256
  `089fd3ce6927b5c84fdb6623db9c8d0c06f682f64b28bdb6efa1f85ec5fbf204`. It is
  based on `9191cf4` plus the uncommitted local timeout-handling change. The
  CastUI user service `castui-sample.service` is
  intentionally left running so playback continues.
- `gofmt`, `git diff --check`, and the native `go build -p=1 ./cmd/castui`
  succeeded. The focused Go test was not run, and no other targets were built.
  The executable build used the owner's command-local 512 MiB TCR reserve;
  no persistent TCR setting or `AGENTS.md` policy was changed, and the normal
  1 GiB reserve remains the default. No commit or push was made for the local
  follow-up.

## Phase XIV — updated native-build policy and LG DLNA playback (2026-12-28)

- The owner superseded the previous CI-only compilation policy: native host
  builds, lightweight targeted Go tests, and focused native functional
  debugging are authorized locally. Cross-architecture/NDK builds, package
  construction, QEMU/Android emulation, large matrices, and extended
  qualification remain hosted-CI-only. Root `AGENTS.md` now records the policy,
  the required low-concurrency build profile, and the unchanged 1 GiB TCR
  available-memory reserve.
- The DLNA-only LG streaming correction is in the current worktree:
  `--lg-stream --lg-ipv4` resolves only a validated DLNA/AVTransport renderer;
  it no longer falls back to Google Cast. The focused regression checks DLNA
  protocol selection and the no-renderer error. `gofmt` and `git diff --check`
  passed; the Go test has not run.
- The requested target and first media file are the already-confirmed LG at
  `192.0.2.34` and
  `~/Downloads/sample-video-1x1.mp4`.
  Immediately before this checkpoint update, `MemAvailable` was 381,673,472
  bytes (0.36 GiB), below the protected reserve. Therefore no new executable
  was built and no playback or new TV operation was attempted. Do not use an
  older executable as evidence for the current correction. Once memory admits
  one bounded native build, build with `GOMAXPROCS=1`, `GOMEMLIMIT=768MiB`,
  `go build -p=1`, and TCR's unchanged 1 GiB reserve, then execute only the
  authorized CastUI DLNA playback attempt for this LG and file.
- The owner explicitly authorized local native compilation and the targeted
  LG playback. Actual media delivery, transport status, and owner visual/audio
  confirmation remain pending; do not claim playback success until verified.

## Phase XI — LG physical integration attempt (2026-12-28)

- An earlier bounded `~/.local/bin/castui --list-devices` run used the old
  executable and returned only `[cast] SecondReceiver (Example Model)
  192.0.2.24:8009`; it identified no LG. No pairing, remote command,
  streaming session, or playback command was issued, and SecondReceiver was not
  selected or controlled.
- The new native Linux/amd64 executable was built under TCR with one job,
  `GOPROXY=off`, and `GOTOOLCHAIN=local`. SHA-256:
  `2809afcc0be24ef63350d7f6044a66d9c079cb2934d7962dc9f8517e36a46d01`.
  Build metadata identifies source commit
  `f4412e628136c0a8197da2df368783f389cebfac`, Go `1.27.5`, `GOOS=linux`,
  `GOARCH=amd64`, and `vcs.modified=true` (pre-existing untracked Arch build
  outputs remain in the checkout). It is not a CI qualification.
- Source implementation now includes bounded LG-specific SSDP discovery for
  `urn:lge-com:service:webos-second-screen:1`, plus `--list-lg` and an
  ambiguity-safe `--lg-remote` path. Remote-only startup does not connect Cast;
  a single SSAP candidate may attach DLNA metadata/playback only when the
  description's UPnP UUID matches the SSAP USN. Multiple candidates are listed
  without opening a session or fetching their descriptions.
- Using the executable above, one bounded `--list-lg` query found exactly one
  candidate: `[lg-ssap] LG webOS @ 192.0.2.34 192.0.2.34:3001`. The target
  advertises the SSAP discovery service. The output did not identify a model or
  DLNA renderer; because this command queried only SSAP, DLNA support remains
  unverified, not disproved. No SSAP connection, pairing, remote command,
  playback, or visible TV/audio confirmation occurred. The current shell has
  no interactive terminal for the owner to approve a TV pairing prompt.
- Source commit `2b687ed8f0318c65460a202a4bdcdeeda3aab20a` preserves the bounded
  discovery and remote-only entry. Focused regressions cover the exact SSDP
  target, response parsing, UUID-only merging, target filtering, and remote
  startup; none were executed. The first build attempt was terminated by TCR
  at 974 MiB available against the protected 1,024 MiB reserve (exit 137); a
  later one-job attempt succeeded when 1,248 MiB was available. The reserve
  was never lowered. Pairing, remote commands, model confirmation, and
  DLNA/playback qualification remain pending.

## Phase XII — target-only LG media streaming (2026-12-28)

- Source commit `7e14e5e12bf24ecc14373b659e47d24531260edd` adds
  `LGDLNADiscovery`, which sends the existing MediaRenderer SSDP query and
  discards all non-target responses before any description URL is fetched.
  `--list-lg-stream --lg-ipv4` reports only a MediaRenderer/DLNA endpoint;
  `--lg-stream --lg-ipv4` opens the normal Files/Cast TUI for that DLNA target,
  deferring receiver connection until explicit playback. The initial resolver
  still fell back to Google Cast after unsuccessful DLNA discovery; Phase XIII
  removes that fallback. SSAP pairing is not required for the DLNA path.
- Regression source verifies target-host filtering, refusal of invalid target
  addresses, and deferred playback connection. `gofmt` and `git diff --check`
  passed; no tests were run. The initial local build attempt was blocked by the
  protected memory reserve. The later CI-only compilation policy in `AGENTS.md`
  supersedes any earlier local-build authorization. The SSAP remote task
  remains suspended by the newer priority instruction.

## Phase XIII — DLNA-only LG target routing (2026-12-28)

- The targeted LG resolver at `7e14e5e` attempted `device.Resolve(<host>:8009)`
  after DLNA discovery returned no renderer or an error. This explicit Cast
  probe explains the observed connection refusal on port 8009; it did not
  establish that the confirmed LG's DLNA service was unusable.
- `resolveLGStreamingTarget` now selects only a validated DLNA/AVTransport
  endpoint and returns a DLNA-specific error otherwise. Added a regression test
  asserting the resolved target exposes only the DLNA connector and that a
  missing renderer fails instead of falling back. CLI help now says this path
  never attempts Google Cast.
- The two local media matches are `~/Downloads/sample-video-1x1.mp4` and `~/Downloads/sample-video-1x2.mp4`. No playback was initiated. The preserved `8d633663`
  executable predates targeted LG mode; `./bin/castui` is a dirty `2206c502`
  build, and the generated `d7c6a1ce` executable has no embedded source
  revision. None contains this correction or is appropriate to run.
- `gofmt` and `git diff --check` passed. Tests, build, and physical playback
  remain unexecuted: the repository policy requires hosted CI for compiled
  execution, and the known billing gate remains unresolved. Do not retry the
  stale executable; obtain an authorized hosted build before resuming the
  owner's already-authorized LG playback with the first listed MP4.

## Phase X — device workspace navigation (2026-12-28)

- Product commit `e771976` (`feat: add per-device primary workspaces`) and
  follow-up `6c9763d` (`fix: register active device before opening remote`)
  extend the published Phase IX checkpoint
  `06d0e1753e64080fa5452187d67a1b4ec56c766d`.
  The frozen release candidate/tag and protected `main` are unchanged.
- Device tabs now render exactly three primary modes: `Cast`, `Remote Control`
  and `Settings`; `Files`/`Library` remains a separate Cast-only switch. F1/F2/F3
  selects primary modes, Alt+Left/Right switches device tabs from each mode,
  and the tab selector continues to add/focus physical-device workspaces.
- Workspace state preserves each device's primary mode, Files/Library snapshots,
  queue visibility/selection, Settings tab/row, and remote protocol/focus/layout.
  Remote-only workspaces do not connect Cast; explicit playback lazily connects
  Cast. Remote sessions remain device-service-owned and are addressed only by
  the active workspace's physical ID. Settings identifies application-wide
  preferences as shared. Navigation and mode changes issue no playback command.
- Regression source in `internal/tui/workspace_navigation_test.go`,
  `device_actions_flow_test.go` and `remote_target_test.go` covers mode rendering,
  playback continuity, per-device restoration, lazy connection and remote target
  isolation. `gofmt` and `git diff --check` passed. No Go tests/build/vet/race or
  Runtime checks ran locally; the permanent CI-only policy in `AGENTS.md` still
  applies, and the known hosted billing gate was not retried.
- Remaining product work: optional persistent playlists/history/resume and
  accurate terminal-cell artwork geometry. Android credential persistence
  remains fail-closed; no device discovery, pairing, playback or remote command
  was performed against physical hardware.

## Phase IX — device workspaces, optional queue and artwork (2026-12-28)

- Development is based on published `6fd989c35829910c255bb4a058c5a86ff96f63be`
  on `work/product-maturation-distribution`. Published source commits are
  `5fd3b3e493f65359861c6ed4ed584a699d192f33` (bounded FLAC PICTURE and
  MP4/M4A covr artwork extraction) and
  `196f8a0b4207a2ce155f53bfa55f202b23581d34` (Files/Library workspaces,
  Library registrations and queue controls). The development branch points to
  `196f8a0b4207a2ce155f53bfa55f202b23581d34`, matching its origin branch.
  Commits used `[skip ci]`; no test/build workflow was triggered.
- Each device tab now saves/restores its Files and Library mode, directory,
  query/filter/sort, selection, scroll and queue panel state. Files initializes
  from CWD or explicit `--dir`; Library is optional, globally shared, ordered,
  named and stores only directory references. Adding/renaming/reordering/
  removing a registration does not move, copy or delete files. Missing library
  folders remain visible as unavailable and can be removed.
- Optional per-device queue work adds selection reordering, play-next, shuffle
  of upcoming items, repeat off/all/one on clean owned completion, clear
  pending, and opens the queue after an add during active playback without
  issuing a transport command. New regression source covers ownership and
  ambiguous STOPPED safety. Embedded artwork now supports bounded local MP3
  APIC, FLAC PICTURE and MP4/M4A covr, with sidecar precedence.
- `gofmt` and `git diff --check` passed. No Go tests, builds, vet, races,
  package construction or Runtime qualification were run; they remain hosted-CI
  only under root `AGENTS.md`, with the existing GitHub billing gate unresolved.
  No workflows were re-dispatched, packages changed, physical devices touched,
  or Samsung playback disturbed.
- The frozen candidate/tag `8d63366353c880df841578a20cada861aac1654a` /
  `rc/phase-v-8d633663` and protected `main`
  `b2075a96e17d83647fec10a192c5d280ad832f91` remain unchanged. The primary
  Cast/Remote Control/Settings navigation, per-device remote/settings view
  state, persistent playlists/history/resume, precise terminal-cell geometry,
  and concrete secure Android credential backend remain open. After publication,
  next product slice: add explicit primary-mode navigation while preserving
  remote-session ownership and playback.

## Phase VIII — product development and CI-only compilation (2026-12-28)

- The owner has permanently restricted all compilation and compiled runtime
  qualification to authorized hosted CI. This includes Go build/test/race,
  cross-builds, NDK compilation, package construction, and runtime tests. Local
  work is source inspection/editing, formatting, lightweight static checks,
  documentation, Git, CI-result inspection, and read-only artifact review. No
  local NDK provisioning, Docker, QEMU, PRoot qualification, emulator, or
  physical Termux bridge is permitted. These rules are also in root `AGENTS.md`.
- The development branch is `work/product-maturation-distribution`; the
  product increment comprises commits `43b449a`, `84ab414`, and `be76a71`
  (embedded MP3 cover extraction, ID3v2 footer handling, and safe rejection of
  unsynchronized frames). The
  frozen source remains `8d63366353c880df841578a20cada861aac1654a` at
  `rc/phase-v-8d633663`; `main` remains
  `b2075a96e17d83647fec10a192c5d280ad832f91`. No release packages or source
  candidate were changed.
- `internal/termimage` now extracts bounded ID3v2.3/v2.4 `APIC` artwork from
  local MP3 files when no sidecar exists, prefers front-cover frames, validates
  PNG/JPEG/GIF dimensions and bytes, and rejects malformed/oversized tags.
  Sidecar priority and the existing asynchronous TUI loader remain unchanged.
  ID3v2.4 footer sizing is honored; global/per-frame unsynchronized artwork and
  grouped/compressed/encrypted frames are skipped rather than parsed
  speculatively.
  Regression tests cover both ID3 versions, sidecar precedence, footer,
  unsupported tag/frame unsynchronization, truncation, and the tag-size limit.
  Only `gofmt` and `git diff --check` were run locally; Go tests/build/vet have
  not been run on this change. Commit `be76a71` intentionally used `[skip ci]`
  to avoid repeating the confirmed account billing gate; it remains pending
  hosted validation.
- The CastUI hosted Runtime workflow covers all four Termux targets
  (`aarch64`, `armv7`, `i686`, `x86_64`) using
  `.github/workflows/termux-runtime-smoke.yml` and
  `scripts/termux-runtime-smoke.sh`. The script checks out
  `Leonisaurov/proot-termux` at pinned commit
  `0317fa618432d7350f2f2d7a4bc941144cde5643`, builds each package and isolated
  Go test binary on hosted runners, then uses `termux-runtime/termux` to set
  up the matching guest, install/run/configure/test CastUI, and remove it. The
  workflow uses `ubuntu-24.04` and static QEMU user helpers for non-x86_64
  guests. The pinned Runtime supports Linux x86_64/aarch64 hosts and QEMU
  user-mode guests; its own QEMU workflow uses x86_64 runners for x86_64/i686
  and aarch64 runners for aarch64/armv7, with aarch64 native on the arm runner.
  The Proot package build itself targets aarch64; it is not the four-ABI
  qualification interface.
  No duplicate runtime infrastructure is needed. Push commit
  `e447467e95269e674ec7c1b2a157a5fac78a741d` triggered CI run `52375634528`,
  Termux Runtime run `52375634442`, and package run `52375634584`. GitHub
  rejected every job before runner start with the annotation that recent
  account payments failed or the spending limit needs to be increased; the
  runs ended in 3–5 seconds and have no job logs. No compilation, test,
  packaging, or runtime step ran. Do not retry until the account gate is
  resolved.
- Android `PlatformBackend` remains fail-closed. Termux:API exposes non-exportable
  Keystore key generation/signing/deletion and an unlock-validity window, but
  CastUI has no qualified signer/certificate adapter with the required consent
  and TLS signing lifecycle. No companion app or insecure fallback was added;
  investigate further only when a supported consent-capable integration path
  is available.
- Preserve the five candidate packages and their existing checksums/provenance;
  do not rebuild them for this product increment. The next product focus is
  accurate terminal-cell artwork geometry and responsive sizing, followed by
  richer queue/playlist/history browsing and remaining remote-mode interaction.

## Phase VII — Termux r29 packages and durable cleanup (2026-12-28)

- The frozen source remains `8d63366353c880df841578a20cada861aac1654a` at
  tag `rc/phase-v-8d633663`; protected `main` remains
  `b2075a96e17d83647fec10a192c5d280ad832f91`. No release-source files or tag
  were changed.
- Four source-matched Termux packages already present under
  `dist/qualified/8d63366-ndk29-tcr/` were verified, not overwritten. Their
  package metadata, payload/modes, SHA-256 sidecars, embedded source prefix,
  Go build info, ELF machine, Android API and Bionic interpreter are recorded
  in `docs/RELEASE_CANDIDATE.md`. Candidate Arch main/debug artifacts remain
  under `dist/qualified/8d63366-tcr/` with their prior isolated install and
  removal evidence. No Termux candidate install or Runtime execution exists.
- The owner-provided NDK `29.0.14206865` (`r29`, 2.4 GiB) supplies all four
  API-24 compiler wrappers; candidate ELF metadata reports r29 and Go 1.27.5.
  `android-toolchain.sh` accepts explicit `ANDROID_NDK_HOME`; hosted SDK setup
  remains pinned to r27c in `scripts/ensure-android-ndk.sh`. No NDK was
  downloaded, modified, or installed on the primary system, and no packaging
  source change was needed.
- The local `termux` command is an ADB/SSH bridge to the physical tablet and
  was not invoked. No host PRoot or Bionic linker is available; QEMU was not
  launched, and hosted workflows were not re-dispatched. Runtime/install
  qualification remains blocked without an authorized isolated environment.
- Development commit `5daa5f4c90e9b43ddd09e9ec4259565ee71b3c6c` adds a private,
  atomic, per-device cleanup journal containing only device IDs; it is synced
  before deletion, recovered before discovery registration, and removed only
  after cleanup succeeds. Marker failure preserves the saved device; corrupt
  state blocks registration; cleanup errors remain sanitized. The TUI reports
  pending cleanup without persisting keys or pairing secrets. Android
  `PlatformBackend` remains fail-closed; no concrete Android signer backend
  or consent bridge was added.
- Go 1.24.0 passed tests for `cmd/castui`, `internal/devicesvc`,
  `internal/remote/credential`, `internal/remote/androidtvremote`, and
  `internal/tui`; focused cleanup/race tests and `go vet` passed under TCR's
  3 GiB cap and protected 1 GiB reserve. No Android-target Go 1.24 package
  builds or physical-device checks were performed.
- No push was made: the existing unpublished ancestors contain restricted
  author/committer metadata, and the private-history blocker remains. No
  history rewrite, repository visibility change, physical discovery, pairing
  or playback occurred. The five packages share one source SHA, but this is
  not a fully runtime-qualified or stable release.
- Next release task: run the four candidate artifacts through Termux Runtime
  only when a non-physical authorized execution environment is available.
  Next product task: implement an Android signer/certificate backend only
  after a supported consent-capable bridge is identified; keep persistence
  fail-closed meanwhile.

## Phase VI historical checkpoint (superseded by Phase VII entry above)

- Repository: `$HOME/Develop/Go/castui`; branch
  `work/product-maturation-distribution`; product/source candidate
  `8d63366353c880df841578a20cada861aac1654a`. Protected `main` remains
  `b2075a96e17d83647fec10a192c5d280ad832f91`. This is a source candidate, not
  a unified five-target release candidate. Local tag
  `rc/phase-v-8d633663` freezes this exact source independently of development.
- Phase VI development commit:
  `a6bdc5595dfa6d74e3cf4c341d464b3083c7d9b6` on
  `work/product-maturation-distribution`; local only, not pushed. Protected
  `main` and the frozen source tag are unchanged.
- Product slice `8d63366` adds capability-gated LG SSAP unmute
  (`ssap://audio/setMute`, `mute:false`) in place of the nonfunctional replay
  placeholder. A local fixture verifies the request and a Roku regression
  verifies the control remains disabled where unsupported.
- Go qualification on the exact pre-commit code tree: `tcr -v go test ./...
  -count=1`, `tcr -v go vet ./...`, `tcr -v go build ./...` and selected race
  suites (`internal/dlna`, `internal/tui`, `internal/devicesvc`,
  `internal/remote/androidtvremote`, `internal/cast`, `internal/roku`) all
  passed with Go 1.27.5 and TCR's 3 GiB cap/1 GiB reserve.
- Arch x86_64 main/debug packages were built from the full candidate SHA under
  TCR and preserved under `dist/qualified/8d63366-tcr`; hashes, metadata and
  isolated installation/removal evidence are in `docs/RELEASE_CANDIDATE.md`.
  Installation used `pacman --root` and `fakeroot`, never the primary system.
- No Termux package for `8d63366` could be produced. A non-root isolated
  `dpkg-deb` 1.23.12 was obtained from the signed Arch `extra` package and
  successfully rebuilt/re-inspected a historical Termux-format test package;
  no host package was installed. The candidate packaging script then stopped
  before compilation because NDK `27.2.12479018` is absent at
  `$ANDROID_HOME/ndk/27.2.12479018`. The candidate package attempt exited 1;
  no artifact was emitted. Hosted package/Runtime workflows remain blocked by
  the spending gate. Historical Termux and d7 Arch artifacts remain separate.
- Phase VI development adds `credential.ClientIdentity` with separate DER
  certificate chains, opaque signer IDs and `crypto.Signer`; the optional
  Remote v2 connector path requires an authorizer, stages identities until
  `SecretAck`, aborts failed attempts, and constrains RSA TLS schemes. The
  legacy PEM path now persists only after `SecretAck`; cleanup can include
  signer providers. No Android provider or consent UI is wired: `cmd/castui`
  still passes the legacy credential interface and Android `PlatformBackend`
  still returns `ErrBackendUnavailable`.
- `devicesvc` now reserves interactive and synchronous pairing operations
  per device, cancels/drains them before removal/expiry cleanup, and blocks
  same-ID registration during cleanup. Cleanup failures retain a removal
  marker; another explicit `Remove` or later expiration sweep retries, but no
  retry state survives process restart. Streaming/playback and other devices
  remain independent.
- Go 1.27.5 passed `tcr -v go test ./internal/remote/credential
  ./internal/remote/androidtvremote ./internal/devicesvc -count=1` with TCR's
  3 GiB cap and protected 1 GiB reserve. Regressions verified altered
  `SecretAck` rejection, cancellation before and after acknowledgment,
  interactive and synchronous pairing removal/drain ordering, a late-returning
  StartPair, signer staging/commit/abort, no PEM fallback, and best-effort
  per-device deletion with sanitized service logging. The interactive-removal
  ordering test was run and failed before the service-owned pairing registry,
  then passed after. Altered-ack and partial-delete cases passed after their
  fixes; their pre-fix executions were not captured because the initial
  low-headroom attempt exited 137 before test execution.
  Targeted `tcr -v go vet ./internal/remote/credential
  ./internal/remote/androidtvremote ./internal/devicesvc` and focused race
  tests for `devicesvc` and Remote v2 pairing passed; `gofmt` and
  `git diff --check` passed. No reserve was lowered. Full repository
  tests/build/vet and Go 1.24 compilation remain unrun for this development
  slice.
- Existing target selection, configurable labels/shortcuts, capability-aware
  controls, session ownership and playback independence remain covered by
  regression tests. Adapter source matrix is in `docs/ADAPTERS.md`; artwork
  implementation is unchanged (embedded metadata extraction and terminal cell
  geometry remain open).
- The branch is not pushed: unpublished history contains personal-email
  author/committer metadata. Preserve the history and private repository; do
  not rewrite or publish until the established privacy blocker is resolved. No
  physical TV or Samsung playback was contacted.
- Next verification: run full `go test ./...`, build and vet, and verify Go
  1.24 compatibility under TCR when available resources admit them. Next
  backend task: identify a supported Termux signer/certificate bridge and
  consent mechanism; keep Android persistence fail-closed meanwhile.
- Next release task: provision the pinned NDK in an approved, resource-admitted
  environment, build the four Termux packages from this frozen SHA, then run
  Runtime qualification when hosted runners are available. Next product task:
  keep release qualification separate from this not-yet-fully-qualified signer
  development.

## Earlier recovery checkpoint (historical)

- Repository: local `castui` clone (portable path omitted).
- Branch and initial `HEAD`: `integrate/remote-tui` at
  `b950f77003e8dbeb98f97fd51777bb6d5a5fe6a9` (parents `c9e0d93` and
  `ea14bc4`); `main` (`bc72cb0`) is an ancestor.
- The initial worktree had no staged changes and no pending merge/rebase. It
  contained a modified `README.md`, plus untracked `plan-maestro.md` and
  `docs/DLNA_SAMSUNG_N5200.md`. These artifacts were preserved.
- No surviving project build/test process was identified. No process or
  service was terminated or modified.

## Recovery result

- The application source already matched the qualified integration commit;
  there was no source diff after `b950f77` and no functional code change was
  necessary.
- Preserved the DLNA report as prior manual evidence only; it adds no CastUI
  DLNA implementation. No television, playback, discovery, pairing, or
  hardware command was run in this recovery.
- Corrected stale roadmap/architecture/TUI statements about test failures,
  outstanding branch integration, and the original source-only restriction.
- At the end of that recovery, hardware qualification remained incomplete,
  non-Linux secure credential backends were unavailable, discovery TTL was a
  product decision, and streaming still used a Cast-shaped interface. The
  later native streaming phase below supersedes that limitation and adds DLNA.

## Validation evidence and scope

- Historical integrated-branch evidence at `b950f77`: `go build ./...`,
  `go vet ./...`, `go test ./... -count=1`, and selected race tests for
  `internal/tui`, `internal/devicesvc`, and
  `internal/remote/androidtvremote` passed, as recorded in `docs/tui-audit.md`
  §8 and the integration commit.
- These commands were not rerun in this documentation-only recovery because
  no application source changed. Do not treat the historical evidence as a
  new execution in this session.
- Final documentation diff/check and repository status are recorded in the
  recovery completion summary; no push, main-branch merge, or release was
  performed.

## Native multi-protocol streaming phase (2026-12-27)

- Started from the clean `integrate/remote-tui` checkpoint
  `37ce2f89fa86bf5ff8fd3361a2dea78636434715`; `main` and the independent
  Samsung streaming service were not touched. The implementation and tests are
  finalized in a local commit on `integrate/remote-tui`; the branch was not
  pushed or merged into `main`.
- Added a protocol-neutral streaming session/capability/service layer;
  Cast and Roku production sessions remain intact and are registered by
  protocol. Roku protocol control and PlayOnRoku streaming behavior are preserved.
- Added generic IPv4 SSDP/UPnP AV discovery, UDN-backed identity and retained
  service URLs in the normal physical-device discovery fan-in; added DLNA
  `GetProtocolInfo`, DIDL-Lite, SOAP playback/control/status and bounded
  polling. DLNA `Close` cancels local polling but does not stop playback.
- The common one-file server now chooses the route for the selected playback
  endpoint, serves byte ranges, emits DLNA headers for DLNA tabs, rotates a
  random 128-bit file token and omits that token from logs.
- Focused final tests passed:
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -timeout 80s ./internal/dlna ./internal/tui ./internal/device ./cmd/castui`;
  race tests passed with `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -race -timeout 80s ./internal/dlna ./internal/tui`.
- `timeout --signal=TERM --kill-after=5s 170s tcr -t 150s sh -c 'go build ./... && go vet ./...'` passed.
- The authorized full suite passed once:
  `timeout --signal=TERM --kill-after=5s 285s tcr -t 270s go test -timeout 240s ./... -count=1`.
  It includes `TestPlatformBackendSecretServiceRoundTrip`, which self-skips if
  the real backend is unavailable. No physical device, SSDP network search,
  television playback or pairing was run by this phase.
- Remaining limitations: IPv4 SSDP only; no GENA, transcoding/remux, or
  codec/profile-level probing; no CastUI physical qualification. The prior
  Samsung playback report is separate hardware evidence. The owner-authorized
  physical qualification checklist (DLNA discovery/TUI identification,
  playback/status/controls/cleanup, and Cast/Roku regressions) is recorded in
  `docs/DLNA_SAMSUNG_N5200.md`; do not execute it until the independent
  Samsung service has finished and the owner explicitly authorizes testing.

## Operational evidence reconciliation (2026-12-27)

- Starting state: `integrate/remote-tui` at `402c6910536f7f755e227406d8e4325ded4fbe3`,
  with only the new Samsung report modified; `main` and `origin/main` were both
  `bc72cb00c9c371438f886d5e095a6383c59a6478`. The origin advertised that same
  `main` SHA, and the integration branch contains main's history.
- Reviewed the authorized hardware-playback report as telemetry, not decoded-video/audio
  proof or a full-episode test. No evidence connected its TCP queue, resets, or
  zero-byte requests to a media-server defect.
- Confirmed `TRANSITIONING` maps to `BUFFERING`, `701` descriptions propagate
  through the best-effort transport operation to TUI errors, and action
  availability is not refreshed via `GetCurrentTransportActions`. The numeric
  UPnP error code is not retained separately. The byte/s metadata producer and
  DIDL writer are consistent; the observed bit/s value is from the independent
  producer.
- Reproduced a critical cleanup ownership defect with a local SOAP fixture:
  after `SetAVTransportURI`, another controller changes `CurrentURI` and
  `Play` returns `701`; old `Load` cleanup sent `Stop` without checking the
  current URI. The fix reuses the ownership recheck before Stop, declining if
  that query sees a different URI, and preserves ownership on verification or
  cleanup failure. UPnP has no atomic conditional Stop, so an independent
  controller can still change the URI between the query and Stop; this is a
  best-effort guard, not an absolute ownership guarantee.
- Validation: restoring the original unconditional cleanup temporarily made
  `TestLoadFailureCleanupRevalidatesOwnership` fail in all three scenarios.
  After restoring the fix, the exact bounded command
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s sh -c 'go test -timeout 80s ./internal/dlna -run TestLoadFailureCleanupRevalidatesOwnership -count=1 && go vet ./internal/dlna'`
  passed (`ok`, 0.009 s; vet exited 0 with no output). This was focused
  regression coverage and package vet only; no package-wide test or full-suite
  rerun was performed.
- No device, LAN discovery, independent systemd service, or TV was contacted
  or modified. Physical Samsung qualification remains pending explicit owner
  authorization after that independent service has finished.
- Integration and publication: reconciliation commit
  `1d9c00d3f6bb21b2b241d7c533ad9bda039f5de2` was fast-forwarded to `main`
  from `bc72cb00c9c371438f886d5e095a6383c59a6478`, then published via normal
  `git push origin main`. GitHub advertised the same source commit afterward;
  no PR or force operation was needed. This final checkpoint-only follow-up
  is also being fast-forwarded and published. No CI configuration was found
  for GitHub Actions, GitLab CI, Jenkins, or CircleCI; `gh run list` returned
  no workflow runs.

## Product maturation and distribution checkpoint (2026-12-27)

- Hosted workflow jobs were rejected before runner assignment; no steps or artifacts were produced.

## Product maturation Phase III — terminal graphics (2026-12-27)

- Working tree is on `work/product-maturation-distribution`, starting from
  `0cac5b9f68b2d9ea83d710f575f80af70ac59705`; `main` remains at
  `cd4ea16fdb089ebbad03c6251f56255410fdedc1`. Phase III implementation stays
  local and unqualified on this feature branch; see `docs/PROGRESS.md` and the
  product matrix.
- `internal/termimage` now resolves explicit/automatic modes using TTY status
  and conservative environment hints without sending terminal queries. It
  implements bounded local PNG/JPEG/GIF decoding, sidecar lookup, resizing,
  an 8 MiB rendered-frame cache, Kitty transmit/delete, SIXEL output and
  Unicode half-block fallback. Embedded media cover extraction is not present.
- TUI settings, asynchronous local-art loading with stale-generation checks,
  player-tile rendering and view/resize/stop/exit cleanup are wired. Kitty IDs
  are namespaced by process; SIXEL cleanup relies on repainting the reserved
  rectangle because the protocol has no portable targeted-delete operation.
  Terminal cell pixel dimensions are approximated, not queried.
- Deterministic regression tests were added for selection, bounds, formats,
  sidecars, caching, encoder framing, stale results and TUI lifecycle. Current
  session verification is limited to `gofmt -w` on changed Go files and
  `git diff --check`; both passed. No Go build, tests, vet, race run, package
  build or runtime check was executed due the existing TCR memory constraint.
- The repository publication-safety review found records needing
  owner-directed remediation. Visibility was not changed; no history, hosted
  logs or artifacts were edited or removed. Sensitive values are deliberately
  omitted from this checkpoint. Public transition and any hosted qualification
  remain blocked; no billing setting was changed and no workflow was dispatched.
- The next product slice after graphics qualification is the independent
  remote-target panel and autonomous remote-control UX: device/protocol target
  selection without playback, per-device session ownership, capability-gated
  controls, accessible input and no command on selection/navigation. No part of
  that panel was implemented in this graphics slice.

## Publication safety disposition (2026-12-27)

- Starting state: `work/product-maturation-distribution` at local `af4ab00e`.
  The tree already had a one-line link adjustment in
  `docs/PRODUCT_DEVELOPMENT_MATRIX.md`; it was preserved. Publication-safety
  remediations below are uncommitted;
  `origin/work/product-maturation-distribution` remains `0cac5b9f` and
  `main`/`origin/main` remain `cd4ea16f`. No commit, push, history rewrite,
  branch deletion or repository visibility change was made.
- The original GitHub repository remains private. The previous scan's four key
  markers were confined to test/fixture sources; the former fabricated
  credential placeholder is now a synthetic payload. The current candidate
  has one test-only PEM wrapper/template whose key material is generated at
  runtime; no private-key bytes are committed. No recognized access-token
  pattern, credential-assignment candidate, RFC1918 address or absolute
  home-path match exists in the rewritten reachable history. Portable `$HOME`
  examples remain. Test certificates use generated in-memory keys.
- Machine-specific documentation paths were converted to `$HOME` or portable
  paths; current device fixtures that overlapped physical identities use
  synthetic labels and documentation-only ranges. The detailed physical
  validation report is now a protocol-only summary; its raw original is
  protected in the private backup. The local author-email normalization is
  complete; commit names, timestamps and messages remain.
- Earlier history-free review snapshot (not the publication target):
  `local sanitized source snapshot`
  (176 files, 1,932,467 bytes), assembled from the current working tree based
  on `af4ab00e`; it is not a commit or Git repository. It includes the current
  implementation, tests, workflows, package sources, screenshots, selected
  product docs, and unchanged `LICENSE`/`NOTICE`. It excludes `.git`, `.junie`,
  `plan-maestro.md`, the physical-device operational report, and `bin/`.
- At that earlier snapshot point, `gofmt -d` on changed Go files and
  `git diff --check` passed.
  The snapshot inventory confirmed required source files, unchanged license
  files and exclusions; the safety scan found only one test-only marker, with
  zero static PEM blocks, token patterns, absolute home paths or RFC1918
  addresses. Go build/tests, package builds and hosted qualification were not
  run: local Go admission remains constrained by TCR's protected memory
  reserve, and previous hosted jobs did not obtain runners. No workflow was
  redispatched and no account settings were inspected or changed.
- The canonical existing repository is the authorized publication target, but
  visibility remains private until its history and hosted records pass the
  safety checks. No replacement repository is authorized. No physical device,
  LAN discovery or independent streaming service was contacted. Physical
  qualification remains pending.
- The pre-existing one-line link adjustment in
  `docs/PRODUCT_DEVELOPMENT_MATRIX.md` was preserved. The prior GitHub scan
  recorded nine failed, zero-step Actions runs with runner-eligibility
  annotations and no logs/artifacts. The current API returns zero workflow
  runs, jobs, check runs, annotations, artifacts and PRs, but 70 queued
  summaries for 14 SHAs expose old attribution in 20 of 28 author/committer
  email fields. The local ref rewrite is complete and verified, but no remote
  refs have been pushed; recheck suite reachability after the atomic update.
  A targeted DELETE returned 404; full response data is protected in the
  mode-0600 backup. Recheck after the history rewrite; no visibility change
  until the stale suite records are no longer retrievable.
- Audit-output incident: one local diagnostic accidentally printed literal
  historical identity values. No usable credential, token or private-key
  material was included; the values were not copied into repository content
  or sent to GitHub. Subsequent audit output is limited to categories/counts.

## Canonical history rewrite and hosted-record blocker (2026-12-27)

- A mode-0600 original-history bundle plus a mode-0700 full-worktree mirror
  preserve the pre-rewrite repository and raw operational report. A separate
  mode-0600 supplemental bundle includes the clean current remote-interaction
  ref absent from the stale local tracking pointer. `LICENSE` and `NOTICE`
  hashes match the protected original. The temporary review snapshot is not a
  replacement repository.
- The history rewrite preserved the 63-commit ancestry and existing branch
  relationships, replacing identified personal author/committer fields,
  operational endpoints/identities and associated report details. One
  remediation commit and seven feature-branch blocker-documentation commits
  were added (71 total). No tag existed. The published heads were `main` at
  `b2075a96`, feature at `184feb41` before this final documentation-only follow-up, and
  remote-interaction at `b2a6e63d`. Only `main` and feature
  were rewritten/pushed; remote-interaction was scanned and left unchanged
  because it was clean. A later ancestry check corrected the earlier claim
  that the 43-commit local continuation was absent from publication: the local
  `refine/remote-interaction` tip is an ancestor of both sanitized `main` and
  the product-maturation branch. It contributes zero commits unique to either
  branch; it was not pushed as a separate branch ref.
- Post-push GitHub verification is a hard visibility blocker: all 70 commits
  from the captured old published refs still resolve through the authenticated
  API. Sixty-two expose old attribution in 116 author/committer fields; the
  eight remote-interaction commits were clean. Seventy-five check-suite records
  expose 100 old-attribution matches in each list/detail response; five
  additional summaries are attached to the latest feature tip without check
  runs or annotations. The Checks API deletion endpoint returned 404.
- No workflow runs, check runs, annotations, artifacts, pull requests or PR
  refs are present. The repository remains private. Do not change visibility
  until GitHub removes the retained check suites/commit objects or the owner
  authorizes and completes a different remediation. No CI was dispatched,
  account settings were changed, or physical device/service contacted.
- The root working copy is still on the pre-rewrite feature checkout with
  uncommitted remediation edits; the sanitized stage is published. Sync the
  root's branch refs and index to the sanitized remote only after confirming the
  tracked tree matches the staged commit, and keep the original private backup.

## Final local synchronization (2026-12-27)

- The root's product/source branch at `1b4d291e` was synchronized to the
  sanitized stage after `git write-tree` matched the staged commit tree. The
  local worktree is clean; five local branches remain, with `main` and the
  feature branch matching `origin`. Subsequent ancestry verification showed
  that the local `refine/remote-interaction` tip is already included in both
  selected publication histories; the 43 commits ahead of the stale tracking
  ref were not a separate unpublished line of development.
- `git diff --check` and `gofmt -d` on the 23 changed Go files passed. No Go
  build, tests, package build, hosted workflow or physical qualification was
  run in this publication review.
- Visibility remains private because GitHub still serves the old commit and
  check-suite attribution described above. No account settings, television or
  independent streaming service were changed or contacted.

## Canonical recreation and hosted qualification (2026-12-28)

- The recreated canonical repository is `Leonisaurov/castui`; `main` remains
  `b2075a96e17d83647fec10a192c5d280ad832f91`; the development branch preserves
  qualification baseline `1160974d` and package correction `d7c6a1ce`, followed
  by documentation-only checkpoint commits. The default branch is `main`;
  GitHub currently exposes only these two branches. The local
  `refine/remote-interaction` continuation is already an ancestor of both
  selected histories, so its 43 commits are not a separate unpublished line.
- After creation, two detached intermediate commits were found via the
  authenticated GitHub API: `3c989bfcfefe6b5c65495f8649ca77ec496aa769` and
  `4297b31952dbdd0c715e494eb741e8dbea2c373c`. They are not reachable from any
  ref and have the same tree as the current clean feature tip. Across them are
  three personal author/committer email fields. Each has five queued check
  suites and zero check runs; neither has an Actions run, PR or associated
  artifact. Current reachable branch commits use GitHub noreply metadata.
- The repository was returned to private. Anonymous access is HTTP 404. Do not
  change visibility until GitHub Support verifies removal/non-retrievability
  of these two commit objects and all ten suites. A focused request is prepared
  but not submitted. No branch rewrite is needed; no email values are recorded
  here.
- A mode-0600 bundle at
  `<private-backup>/castui-sanitized-refs.bundle`
  verifies and preserves the 12 local/tracking refs as of d7. The later
  documentation-only checkpoints are separately committed and pushed on the
  private feature branch. Existing `LICENSE` and `NOTICE` remain unchanged.
- At source SHA `1160974d`, CI run `52256051483` passed native build, vet, full
  Go tests, protocol fixtures and selected race tests. Package run
  `52256051489` produced four verified Termux `.deb` files and checksums; the
  Arch job failed at private HTTPS source retrieval. Runtime run `52256051485`
  passed all four rootfs package smokes: aarch64/ARMv7 `proot+qemu`, i686/
  x86_64 `proot`. The Runtime workflow runs headless CLI/config and Cast/Roku/
  DLNA/credential fixtures, not the interactive TUI; the TUI selector tests
  passed in CI. Physical qualification remains pending.
- The Arch local-source correction is committed and pushed in `d7c6a1ce`; the
  public GitHub URL remains the standalone default. d7 CI/package/Runtime jobs
  were blocked before steps by the account spending gate (no d7 artifact or
  test result). Do not retry until the owner resolves that gate; then dispatch
  the existing workflows once. Keep artifacts private and do not create a
  release.