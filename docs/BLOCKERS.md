# CastUI — Remaining blockers reassessed

## Current Phase LVIII status (2027-01-01)

Persistent user-confirmed device association remains presentation-only.
Endpoint expiry now requires nested source coverage, not merely a successful
outer fan-in. Roku bounded-sweep/Identify gaps and DLNA partial description
failures preserve useful observations while leaving coverage incomplete. A
fully completed empty source can still expire an inactive endpoint. The
compatibility discovery APIs, stable records, sessions, settings, credentials
and routing remain intact. The final Cloud-verifiable master-plan matrix is
complete after this correction at code SHA
`5a0f206c98b8d0071589aee39f40b3fc3640c8b0` (CI 6/6, Termux Runtime 4/4,
distribution 5/5). Physical receiver/app and terminal validation, non-Linux
secure credential providers and documented unsupported protocol capabilities
remain NOT TESTED or fail-closed. Exact qualification is in
Phase LVIII of `docs/PROGRESS.md` and `docs/PRODUCT_DEVELOPMENT_MATRIX.md`;
the owner-platform checklist remains below.

## Phase XXIII — stabilization results (2026-12-30)

- **Branch/checkpoint:** the remote
  `work/product-maturation-distribution` started at
  `6cfaff7024de972b262e0771b380e8231a570eb3` and now contains code checkpoint
  `7396979028ce78559d9603ac7b5ef7afe530092e`. Protected `main`,
  `refine/tui-ux`, and the Android TV PoC branch remain unchanged.
- **TUI:** PASS for the nine reported cases and both geometry tests. Full
  `go test ./...` passes. The observed nil-pointer panic occurred in a test
  because the test called a nil command with the newly opened browser modal
  still active; it did not establish a user-facing crash. Additional
  reproducible defects fixed in this checkpoint: duplicate first-file queue
  insertion, ownership handling on backend IDLE, lost remote refresh errors,
  and Unicode tab glyphs in ASCII mode.
- **Go / CI:** PASS on local Go 1.24.0 and 1.27.5. CI run
  [52858870316](https://github.com/Leonisaurov/castui/actions/runs/52858870316)
  completed successfully for full tests, selected race tests, local protocol
  fixtures, formatting, vet and Linux build/smoke.
- **Distribution:** PASS on all five jobs in
  [52858870500](https://github.com/Leonisaurov/castui/actions/runs/52858870500):
  Arch x86_64 and Termux aarch64, x86_64, i686 and arm. Package inspection
  found only the application binary, README and LICENSE; the synthetic
  credential fixture is excluded.
- **Termux Runtime:** the root cause was a package-relative PEM read when the
  host-built test binary ran from the Runtime guest's `/host` working tree.
  The tests now embed the tracked synthetic public certificate; the script
  validates its expected SHA-256 before compiling. Runtime run
  [52858870328](https://github.com/Leonisaurov/castui/actions/runs/52858870328)
  passed all four architectures, with each job logging the fixture hash check
  and the final package/protocol smoke success.
- **Still NOT TESTED:** actual Cast discovery, TLS/protobuf Cast v2 handshake,
  Default Media Receiver launch and playback; physical Android TV Remote v2,
  DLNA or Roku operations; and Kitty/SIXEL behavior in real terminals. No
  physical device or Android emulator was used for stabilization. The earlier
  Android TV/Google TV AVD boundary remains documented in the separate PoC
  report and is not requalified here.
- **Next block:** optional persistent playlists, history and explicit
  resume/restart remain the roadmap's next product work. This block is ready
  for owner review and has not been started.

## Phase XXI stabilization follow-up (2026-12-28)

- **Source:** local tip `835baa8fe035cd12cf305e68494183e467902379` contains
  the progressive picker and capability indicators. The live feature ref is
  still `48e1be4d9e8892c2f366b3fd98f1293d473e1616`; protected main and the
  frozen candidate remain unchanged.
- **Qualification:** initial focused `internal/device` tests passed before the
  TUI translation fix. Two later targeted post-fix test attempts were killed
  with exit 137 after the fixed TCR 1 GiB reserve was crossed; current measured
  available memory was 930 MiB. No corrected-source test/build, race check,
  startup measurement or global install is qualified. Do not retry until
  admission is stable.
- **Identity:** same physical IDs and exact shared hardware IDs are merged;
  same-name/IP endpoints remain separate. Android TV Remote v2 `bt`, DLNA UDN
  and LG SSAP UPnP UUID are current hardware-ID producers; Android TV ADB mDNS
  remains provisional. Persistent user-confirmed association/separation is a
  remaining feature. Its design must keep endpoint credentials isolated and
  avoid treating a changed provisional IP as proof of the same device.
- **LG:** ordinary discovery already includes DLNA MediaRenderer and no LG
  exclusion was found. The user service reports active, but current playback
  and current discovery availability are unknown. No TV query, discovery or
  command was issued.
- **Installation/publication:** the old `e09f480+dirty` binary (SHA-256
  `1a63152b3fdfea60a52338b3f48b486a0ef79722f0dfc4db8fd0f714c201ffd8`)
  remains installed. Local-only commits require the verified `main` no-reply
  identity before publication. No push or duplicate CI workflow dispatch was
  made; hosted runners remain behind the known account billing gate.
- **Next step:** once TCR admission is stable, run the focused post-fix tests,
  then build with deterministic version/commit linker stamps and atomically
  install with rollback. Only then measure normal TUI startup and report
  deployment as complete.

## Phase XXI current status (2026-12-28)

- **Startup/device presentation:** source `cdb5a1b` defers normal picker
  discovery and progressively merges source batches; confirmed physical IDs or
  shared hardware IDs are required for unification. Android ADB mDNS does not
  publish a project-validated cross-protocol identity, so same-host Android TV
  observations may remain separate and are labeled uncertain rather than
  falsely combined.
- **LG visibility:** ordinary discovery includes DLNA MediaRenderer and has no
  LG exclusion. No new physical scan was run while the owner-confirmed LG
  playback service remains active; current power/multicast/description-fetch
  cause remains unknown. Existing targeted-IP resolution remains available.
- **Qualification/install:** `internal/device` focused tests passed before the
  TUI compile issue was fixed in `50f3cd8`; `gofmt` and diff checks pass. The
  post-fix TCR attempt was rejected at 767 MiB against the fixed 1 GiB reserve,
  so updated TUI/CLI tests and build remain unexecuted. Installed `bin/castui`
  remains the `e09f480+dirty` binary; active service PID `2237660` was not
  touched.
- **Publication:** local branch `50f3cd8` is two commits ahead of origin
  `48e1be4`; `cdb5a1b` has author metadata outside the sanitized allowlist, so no
  push or history rewrite was performed. Protected `main`, the frozen RC, and
  untracked Arch artifacts are unchanged.

## Phase VII current status (2026-12-28)

- **Frozen source and packages:** source/tag remain
  `8d63366353c880df841578a20cada861aac1654a` / `rc/phase-v-8d633663`;
  protected `main` is unchanged. Four candidate Termux `.deb` files and the
  Arch x86_64 main package now share this source. Their hashes, metadata and
  provenance are in `docs/RELEASE_CANDIDATE.md`. Termux installation and
  Runtime qualification remain pending; do not call this a fully qualified or
  stable release.
- **NDK/toolchain:** the owner-provided `29.0.14206865` (r29) installation
  provides all four NDK API-24 wrappers and is unchanged. Candidate ELF build
  info reports r29, Go 1.27.5, Android ABI and Bionic interpreter. The hosted
  SDK provisioner remains pinned to r27c, but the existing local wrapper
  supports explicit `ANDROID_NDK_HOME`; no documented compatibility constraint
  justified downloading r27c or changing the frozen source.
- **Runtime gate:** the local `termux` executable is an ADB/SSH bridge to the
  physical tablet and was not run. The host lacks PRoot and Android Bionic
  linkers; QEMU was not launched. Hosted package/Runtime workflows remain
  billing-blocked and were not re-dispatched. No candidate package was
  installed; candidate Runtime qualification is still open.
- **Durable cleanup:** development commit
  `5daa5f4c90e9b43ddd09e9ec4259565ee71b3c6c` adds private per-device journal
  markers containing only device IDs, startup recovery before registration,
  marker-before-delete ordering, idempotent retry and sanitized UI/log status.
  Mark failure preserves the device/config; corrupt journal state blocks
  registration. The journal stores no credentials or private keys.
- **Secure Android credentials:** `PlatformBackend` remains fail-closed; there
  is no supported concrete Termux signer/certificate provider or consent
  bridge, and no physical pairing was initiated.
- **Go compatibility:** Go 1.24.0 tests for `cmd/castui`, `internal/devicesvc`,
  `internal/remote/credential`, `internal/remote/androidtvremote`, and
  `internal/tui`, focused cleanup race tests and `go vet` passed under TCR's
  default 3 GiB cap/1 GiB reserve. No Android-target Go 1.24 package build was
  performed.
- **Publication:** no push or history rewrite. The current branch's unpublished
  ancestors contain restricted author/committer metadata; the private-repo
  blocker remains. `main` and the candidate tag were preserved.

## Phase VI historical status (superseded by Phase VII)

- **Source candidate:** product implementation is frozen at
  `8d63366353c880df841578a20cada861aac1654a` on
  `work/product-maturation-distribution`; protected `main` remains unchanged.
  Full Go tests, vet, build and the six CI-selected race suites passed on the
  matching code tree under default TCR limits.
- **Arch x86_64:** candidate main/debug packages were built under TCR and
  preserved under `dist/qualified/8d63366-tcr`. Package metadata, ELF machine,
  embedded version, checksums and isolated install/removal were verified. The
  isolated pacman test ran with `SigLevel = Never` only for this unsigned local
  package; no package was installed on the primary system. This is native
  Arch package/runtime evidence, not a hosted runner result.
- **Termux candidate packages remain blocked:** all four preserved `.deb`
  files are from `1160974d`, not the source candidate. A signature-verified
  Arch `dpkg-deb 1.23.12` works from an isolated extraction and rebuilt a
  historical test package; it was not installed on the host. The frozen
  candidate build stopped before compilation because pinned NDK
  `27.2.12479018` is absent. Hosted jobs remain blocked before runner
  assignment by the account spending gate; do not dispatch again until that
  gate is resolved. There is no unified five-target candidate or candidate
  Termux Runtime evidence.
- **Android credentials remain fail-closed:** Android `PlatformBackend()`
  still returns `ErrBackendUnavailable`. Phase VI adds an optional, Go 1.24-
  compatible `crypto.Signer`/certificate-chain contract and stages identities
  until `SecretAck`; the composition root still wires only the legacy string
  provider. No concrete `ClientIdentityProvider`, public-certificate
  provisioning, Android consent bridge or four-ABI test exists. Termux
  Keystore's current signer operation is not yet a complete certificate/TLS
  provider, and its validity-window authorization is not an operation-bound
  `BiometricPrompt/CryptoObject`. Local deletion is not TV-side revocation;
  no protocol-backed remote revocation was established. Go 1.27.5 passed the
  full `internal/remote/credential`, `internal/remote/androidtvremote` and
  `internal/devicesvc` package tests under TCR. The interactive-removal test
  failed before the pairing registry change and passed afterward. Altered-ack,
  cancellation, late-start and partial-delete cases passed after their fixes;
  no pre-fix run was captured for them. `devicesvc` now drains pairing
  operations before
  cleanup and retries failed cleanup on repeated removal or a later expiration
  sweep, but that retry state is not durable across restart.
  Persistent cleanup attempts all matching accounts and returns a generic
  error if any deletion fails; `devicesvc` logs that credentials may remain,
  and blocks same-ID registration until a retry succeeds. No full repository
  build/vet/test, Go 1.24 compile,
  Android package or four-ABI qualification was performed. No physical pairing
  was initiated.
- **Remote adapter capability boundary:** LG unmute is now implemented and
  fixture-tested via `setMute` with `mute:false`; no other adapter command map
  was expanded. Roku/ADB/Remote v2/LG source limitations are listed in
  `docs/ADAPTERS.md`. No physical television was contacted.
- **Privacy and hardware:** public visibility remains blocked by the historical
  personal-email metadata issue; preserve the Support request and do not rewrite
  history or change repository visibility. Normal reviewed commits to the
  existing private development branch are authorized. No hardware discovery,
  pairing, playback or remote command occurred. Embedded artwork extraction is
  now source-implemented for bounded MP3, FLAC, and MP4/M4A metadata; compiled
  qualification remains pending. Precise terminal-cell geometry and terminal/multiplexer qualification
  remain open.

## Previous publication and qualification snapshot (before local Arch build)

- **Canonical repository remains private:** the public recreation was returned
  to private after a focused audit found two detached intermediate commit
  objects still retrievable by the authenticated API:
  `3c989bfcfefe6b5c65495f8649ca77ec496aa769` and
  `4297b31952dbdd0c715e494eb741e8dbea2c373c`. They contain three personal
  author/committer email fields in total, but are unreachable from every
  branch and have the same tree as the sanitized feature tip. No branch rewrite
  is needed. Each object has five queued check suites with zero check runs;
  there are no associated Actions runs, PRs or PR refs. Keep the repository
  private until GitHub Support confirms removal or non-retrievability.
- **Go and Termux qualification passed at `1160974d`:** CI run `52256051483`
  passed the native build, vet, full Go tests, protocol fixtures and selected
  race tests. Runtime run `52256051485` passed all four package lifecycle
  smokes. aarch64 and ARMv7 used `proot+qemu`; i686 and x86_64 used `proot`.
  These results do not qualify physical Android or television behavior.
- **Termux packages built; Arch package pending:** package run `52256051489`
  produced four validated Termux `.deb` files and checksums. The Arch job failed
  during unauthenticated HTTPS source retrieval. `PKGBUILD` now accepts an
  exact local Git source URL and the workflow passes that URL. This fix is at
  `d7c6a1ce`, but its hosted package run was blocked before execution. No Arch
  artifact, stable release or public download is claimed.
- **Hosted runner gate:** CI `52258648359`, packages `52258648431` and Runtime
  `52258648343` all failed before any job step. The check annotation says jobs
  were not started because recent account payments failed or the spending limit
  must be increased. No retry or billing change was made; wait for owner
  resolution, then dispatch the existing workflows once at `d7c6a1ce`.
- **Local qualification remains resource-constrained:** recent local test
  admission was blocked by the protected 1 GiB TCR reserve. Use hosted CI for
  the Arch correction; do not lower the reserve or repeat unchanged local
  tests.
- **Physical qualification remains pending:** no TV, physical LAN discovery,
  pairing, playback or remote command was performed. The independent Samsung
  service was not contacted or modified.

Classification of every open objective after the Roku text/app/digit
batch. Each item is one of:

- **Real product decision** — needs an owner choice; a concrete
  recommendation is given with consequences.
- **Historical/session-specific restriction** — the original source-only
  phase prohibited tests/builds/execution/network/hardware/dependency changes;
  later task-specific authorization and validation are recorded below.
- **Completed independently** — no longer a blocker (listed so the
  history is auditable, not repeated as open work).

## Historical product-maturation blockers (2026-12-27)

- **Go qualification blocked:** the local Go toolchain lists all four Android
  targets, but no current source build or package build completed. The focused
  Cast regression reproduced the old `LAUNCH`-on-connect defect; its first
  post-fix test attempt was terminated by TCR below the protected 1 GiB reserve.
  The hosted CI jobs for `0c439bf` were not started because the account could
  not receive standard hosted runners. Do not lower the local reserve or
  change account settings without owner authorization.
- **Artifacts pending:** Termux `.deb` and Arch x86_64 package sources and
  hosted workflows are committed and published on the development branch, but
  the jobs were blocked before runner assignment and no artifact is available.
  No GitHub release or repository package publication is configured. The
  evaluated source SHA and qualification limits are summarized in
  `docs/PROGRESS.md`.
- **Termux runtime not qualified:** the feature-push/manual workflow uses the
  owner's pinned Termux Runtime commit; its four architecture jobs were not
  started because standard hosted runners were not assigned.
  Each architecture must pass installation, CLI/config smoke, local
  Cast/Roku/DLNA fixture execution and removal before being called
  runtime-verified.
- **Termux pairing credentials unavailable:** Android now has an explicit
  fail-closed platform backend; a secure Android credential store remains
  unimplemented. Do not substitute `state.json`, a plaintext file or an
  implicit memory backend.
- **Product/UI work remains:** terminal-art source is implemented but not
  compiled or qualified; a dedicated remote-target panel remains incomplete.
  External playback ownership is not represented uniformly across transports.
  The full status and evidence categories are in
  `docs/PRODUCT_DEVELOPMENT_MATRIX.md`.
- No physical television, LAN discovery, pairing, playback or remote command
  was performed; the independent Samsung streaming service was not contacted or
  modified. DLNA physical qualification remains owner-authorized and pending.

## Terminal graphics Phase III — source present; qualification deferred

- Native Kitty, SIXEL, Unicode half-block and disabled output, local image and
  sidecar loading, preference resolution, bounded resizing/cache, and player
  lifecycle wiring are implemented on the development worktree. Source tests
  cover the intended behavior but have not run.
- Host/Android builds, tests, vet, race checks, package construction and
  Termux Runtime execution remain hosted-CI-only under `AGENTS.md`; local
  compilation is prohibited. The existing GitHub account-level runner gate
  still blocks hosted execution. No billing setting was changed and no
  workflow was dispatched for this phase.
- Actual Kitty/SIXEL terminal output, multiplexer passthrough, SSH behavior and
  physical cell geometry are not qualified. Auto-selection is intentionally
  conservative and sends no terminal query. Bounded embedded cover extraction
  is implemented for MP3 ID3 APIC, FLAC PICTURE and MP4/M4A covr; the new source
  tests remain unexecuted pending hosted CI.
- The targeted history rewrite was atomically force-pushed to `main` and the
  development branch. The existing remote-interaction branch was scanned and
  left unchanged because its published history had no identified privacy
  findings. Subsequent ancestry checks confirmed the local
  `refine/remote-interaction` tip is already an ancestor of both sanitized
  `main` and the product-maturation branch. The 43 commits ahead of its stale
  tracking ref are included in those histories, not a separate unpublished
  continuation; that local branch ref was not pushed separately.
  The original private backup preserves every pre-rewrite record; tracked code
  and engineering documents remain with identified personal/network fields
  replaced and the physical report reduced to verified protocol findings.
- **Hosted metadata blocker:** all 70 commits from the captured old published
  refs remain API-retrievable; 62 expose the personal attribution in 116
  author/committer fields, while the eight remote-interaction commits were
  already clean. Seventy-five old check-suite records expose 100 old-attribution
  matches in each list/detail response; five additional summaries are attached
  to the latest feature tip without check runs or annotations. No workflow runs,
  check runs, artifacts, PRs or PR refs remain. The Checks API does not support
  deleting the retained suites; keep visibility private until GitHub removes
  the old records or an owner-approved alternative is available.
- Next product slice is the independent remote-target panel and autonomous
  remote-control experience, with per-device session ownership and capability
  gating; this is not implemented by the graphics phase.

## 1. Discovery TTL policy — REAL PRODUCT DECISION

`devicesvc.ExpireEndpointsOlderThan(cutoff)` drops stale per-protocol
capabilities only after the production TUI receives an explicit all-sources-
complete scan result, using the scan start as the cutoff. The compatibility
discovery API still returns useful partial observations as before, so its
nil-error result alone is not proof of completeness. Failed, partial,
cancelled/deadline, superseded, and legacy scans without a completeness signal
do not expire anything. Successful empty sources are authoritative for that
source. Active remote and streaming sessions pin their exact capabilities;
in-flight pairing pins the relevant protocol capabilities until completion.
Expiry never closes user-owned sessions. Stable device records,
configuration pins, settings, and credential identities are not deleted.

The scan-level endpoint behavior is locally tested with injected clocks,
classified sources, nested Roku results, loopback DLNA descriptions and the
production fan-in/TUI path. Incomplete or unclassified nested coverage never
expires endpoints; a complete empty scan still can. Full-record expiry after
30 days remains a separate product decision and is not enabled. A complete
scan that misses a device can withdraw its inactive endpoint from current picker capability
views; a later clean scan can register it again. If an endpoint backs an
active operation, its capability is retained until that operation closes,
then a later complete scan may expire it. No physical-network behavior is
claimed by synthetic tests.

## 2. Secure credential store — Linux implemented; other platforms unavailable

`internal/remote/credential` ships:
- `Memory` (**ephemeral**, tests/harness only; not wired in `cmd/castui`);
- `Persistent` over injectable `Backend` (serialized, opaque account keys,
  per-device cleanup, generic errors, **no memory/plaintext fallback**);
- the Linux platform backend in `secret_service_linux.go` using the
  freedesktop.org Secret Service (`secret-tool` for stdin/stdout
  store-lookup-clear; `gdbus` for attribute-only enumeration/reachability).
  It is wired in `cmd/castui` automatically via `credential.PlatformBackend()`.

Resolved: Android TV v2 and LG pairing material now persists across
processes on Linux when the Secret Service is available. It was validated
with the authorized Google TV (pair in process A, fresh-process reconnect
without pairing, then revocation rejected). Missing `secret-tool`/`gdbus`
or unreachable service returns `ErrBackendUnavailable` at startup; runtime
backend failures map to `ErrBackendFailed` without touching existing
credentials or echoing secrets/platform error text. No plaintext file is
ever used.

Operations review (2026-12-26): `secret-tool` passes the secret on
stdin for store and stdout for lookup; argv carries only service/account
labels, stderr is discarded, and every failure maps to the generic
`ErrBackendFailed`. The `gdbus` probe/search reads attributes only, never
secret values (`secret-tool search` is deliberately not used — its output
can include secrets). Limitations: requires both `secret-tool` (libsecret)
and `gdbus` (GLib) in `PATH`; a locked keyring surfaces as helper failure,
i.e. `ErrBackendFailed` (fail closed, no prompt/retry loop, existing items
untouched); no cross-process lock, so concurrent external writers are
last-writer-wins per item (in-process `Persistent` serializes its own
calls); a process killed mid-`store`/`clear` can leave the previous item
or none — never a plaintext copy. `List` parses gdbus GVariant text
(`'account': '…'`), which is version-sensitive
(`TestParseGDBusSecretListOutput` pins the expected shape).

**Remaining:** Android/Termux has a dedicated `platform_android.go` backend
that returns `ErrBackendUnavailable`; pairing persistence is intentionally
unavailable there until a secure Android credential store exists. macOS
Keychain and Windows Credential Manager are also unimplemented
(`platform_other.go` fails closed); KWallet is usable only if it provides the
freedesktop Secret Service API. Pairing-capable transports report explicit
unavailable/auth state on every unsupported host.
Roku/Cast need no credentials; ADB key material remains in the adb server's
own store.

## 3. Android TV / Google TV ADB remote — discovery/verification/pairing done; app-launch/hardware open

`internal/adb` (injectable process boundary, `adb` subprocess explicitly
chosen as the deployment decision) and `internal/remote/androidtvadapter`
are implemented (`docs/ADAPTERS.md` §5): connect/shell verification with
`ErrAuthRequired` distinction, keyevent/text/digit map, caps derived from
map, unsupported fail-closed, cancellation, explicit close releasing the
adb connection. Pairing is separated from Connect and now reachable
generically: `remote.InputPairer` + `devicesvc.PairFields/PairRemoteWithInput`
carry adapter-declared inputs; the adapter declares the secret 6-12 digit
code and optional pairing port, validates fail-closed before invoking adb,
and never echoes input in errors; the TUI `b` opens the form (also auto-opens
on `ErrAuthRequired`), masks/clears transient code state, cancels on Esc/
device switch/shutdown, and reconnects via OpenRemote on success.

Discovery is now integrated: `device.AndroidTVDiscovery` browses only
`_adb-tls-connect._tcp` (never the transient pairing service) through the
existing zeroconf dependency and emits provisional, unverified, remote-only
observations with real discovery provenance. Because mDNS gives no identity
handshake, `remote.EndpointVerifier` + `devicesvc.VerifyRemote` perform an
explicit adb connect/getprop verification on user-initiated OpenRemote (not
from discovery), mark only the matching capability verified, and keep ADB
connection refcounts so verification cannot disconnect an active session.
Android TV legacy rows no longer fall through to Cast streaming; they return
an explicit remote-only error.

**Remaining:** app launch/enumeration mapping (no sufficiently established
package/intent mapping in the evidence base), distinguishing classic
on-screen RSA authorization from wireless-debugging code pairing in the
generic `ErrAuthRequired` flow, promoting a provisional Android TV record
when serial verification succeeds (identity reconciliation), and hardware
validation on a TV with debugging enabled.

## 4. LG webOS SSAP — foundation + hardening done; pointer/persistence/hardware open

`internal/remote/lgadapter` + `internal/websocket` implement the SSAP
foundation (`docs/ADAPTERS.md` §7): registration/pairing separated from
connection auth, client-key via CredentialProvider, request/response
correlation, event delivery, cancellation, volume/power-off/app launch/list
apps mapping, caps derived from map. Explicit rejection or a mismatched
returned key invalidates stale stored material and returns `ErrAuthRequired`
so the next step is an explicit re-pair (never silent key adoption).
The RFC 6455 client was audited/fixed (server-mask rejection, control-frame
and UTF-8 rules, close validation/echo, protocol-error close, handshake
header validation, cancellation/deadline handling, corrupted-stream close).
Pointer/navigation/text/digits remain isolated in `pointer.go`
(`UnimplementedPointer`) and not advertised because the separate
networkinput/pointer socket URI and frame details are not established in the
project evidence base.

**Remaining:** macOS/Windows credential backends (Linux Secret Service is
wired; see §2), networkinput/pointer socket transport and its permission/URI verification
(requires protocol evidence + hardware), discovery source, and hardware
validation. LG remains marked unverified.

## 5. Samsung Tizen — EXPLICITLY UNVERIFIED (unchanged)

No official external remote API exists in the evidence base; the
community WebSocket protocol is real but unverified for this project.
**Recommendation:** keep the matrix row UNVERIFIED; do not implement
until hardware evidence exists. No code in this batch touches Samsung.

## 6. Bubble Tea v2 — SESSION RESTRICTION (dependency upgrade prohibited); migration is desirable, not required

See `docs/BUBBLETEA_V2.md` (updated with the full incompatibility
inventory). Current v1.3.10 blocks no required functionality: the
Roku text/app/digit surfaces shipped on v1 without any framework gap.

## 7. Runtime validation — integration code checkpoint qualified; hardware remains open

The original source-inspection-only phase did not run tests or builds. A later
authorized validation of the integrated code at `b950f77` is recorded in
`docs/tui-audit.md` §8: `go build ./...`, `go vet ./...`,
`go test ./... -count=1`, and selected race tests passed. This recovery made no
source changes and did not rerun those commands. The integrated TUI was not
validated in a real terminal, and physical adapter qualification remains
incomplete; see the adapter-specific blockers and `docs/PROGRESS.md`.

No hardware, discovery, pairing, playback, or television commands were run
during the prior documentation-only consolidation. The separate Samsung DLNA
report documents an earlier manual result; CastUI's subsequent DLNA
implementation and its validation scope are recorded in `docs/PROGRESS.md`.

## Completed in this batch (no longer blockers)

- Roku text input: `Client.KeypressLiteral` (ECP `Lit_<char>`),
  adapter `CmdText`/`CmdDigit`/`CmdLaunchApp` with fail-closed argument
  validation, caps derived from the extended mapping, generic TUI
  text/digit modes.
- Roku app discovery/launch/selection: adapter implements
  `remote.AppLister` over `/query/apps`, `devicesvc.RemoteApps`
  capability-gated, TUI app picker with generation-guarded results.
- Capability reporting/unsupported handling: caps now advertise exactly
  text/digit/launch in addition to keypress commands; everything else
  surfaces `ErrUnsupported`; closed sessions refuse before HTTP.
- Session lifecycle/cancellation: text typing checks context between
  characters; close races follow the existing mutex-atomic dispatch
  rule; TUI results are device/generation matched.


## 8. Bluetooth HID / HDMI-CEC — deferred transports (research done)

Research and decisions are in `docs/BLUETOOTH_CEC_RESEARCH.md`. No
implementation or dependency was added.

- **Bluetooth Classic HID / LE HOGP**: decision is
  **architecture-prepare-and-defer (optional backend)**. Blockers:
  desktop hosts need an OS-specific HID Device/GATT peripheral stack
  (BlueZ/macOS/Windows APIs differ), Bluetooth adapter hardware, TV
  report-descriptor/filter matrix, TV-side out-of-band bonding UX, bond
  keys owned by the OS rather than CastUI credentials, and physical
  validation. Generic `remote.Connector`/`Session` can host a future
  backend without core/TUI changes; discovery would enumerate bonded HID
  hosts as provisional observations and verify only after a live HID
  report exchange.
- **HDMI-CEC**: research only / future optional transport plan. Blockers:
  no CEC adapter or HDMI-CEC controller on the dev host, cgo/libCEC
  dependency policy, vendor command matrix, adapter-scoped provisional
  discovery/identity and physical validation. CEC is a local HDMI-bus
  transport, not LAN discovery; future connector stays off by default and
  capability-gated.

## 9. Android TV Remote v2 hardware validation limits

### Hardening review (2026-12-26, source-level; no new hardware run)

Reviewed for TLS identity, framing robustness, session lifecycle,
keepalive/reconnect, capability negotiation, key lifecycle, IME text,
app-link launch and error propagation. Demonstrable fixes landed:

- `connector.go`: `tlsClientConfig(nil)` dereferenced the certificate
  before its nil check (panic path); now nil-safe.
- `session.go` `readLoop`: a repeated `RemoteStart` after connection
  was silently dropped (the `connected` flag made the branch a no-op);
  it is now consumed explicitly without re-signalling readiness.
- `proto.go` `encodeBatchEdit`: IME offsets used byte length; they are
  now UTF-16 code-unit counts (`utf16Len`), matching
  `RemoteImeObject` semantics for non-ASCII text.

Verified already-correct (tests): varint framing rejects zero/overflow/
oversize/truncated frames and handles partial/coalesced reads
(`TestFrameRoundTripPartialAndCoalesced`,
`TestFrameRejectsCorruptInput`); TLS identity is the pairing SHA-256
secret over client/server RSA numbers plus cert-subject MAC parsing
(`TestPairingSecretKnownVector`, `TestParseTVSubjectFormats` —
including the `dnQualifier` form this TV presents); feature negotiation
is intersection-only with explicit unsupported status
(`TestRemoteFeatureNegotiationExplicitUnsupported`); short/long key
directions, IME text, app-link prefixing, concurrent sends, idempotent
close and send-after-close refusal are covered by the mock-TV
integration test. No other demonstrable protocol defect was found;
nothing was invented to fill unverified areas (keepalive is the TV's
ping-request/response, already handled; reconnect is a fresh
`Connect` with stored material, already validated cross-process).

**Hardware status unchanged:** no physical run was performed in this
review (the authorized Google TV was left untouched; see the mission's
device-safety restrictions). Visual nav/text response, app-link launch
and long-press remain protocol-accepted only, playback/seek unverified.

Controlled Google TV validation (2026-12-26, including the follow-up)
exercised discovery/identity correlation, pairing, real Secret Service
credential storage, authenticated connect/capability negotiation,
volume-safe behavior (TV already muted at level 0; no mute toggle and no
volume-up), navigation/OK/Back/Home/IME text/pause/play-pause protocol
acceptance, close/idempotency/send-after-close rejection, cross-process
reconnect without re-pairing, and revocation preventing reuse. Not verified:
visual UI effect of nav/Back/Home/text/pause (no host display capture),
local-media playback/seek (no filename `download*.mp4` in Downloads; no
other media played), microphone/voice, app-link launch on hardware, long
press, other TV models/devices/transports, and non-Linux credential
backends. Bluetooth/CEC remain hardware-unverified.

## 10. Pre-existing full-suite failures — resolved

The three failures bisected at `f1d9c30` (universal-device/config-v2 work,
not the credential milestone) were fixed on `refine/remote-interaction`
with fixture-level changes only — no production behavior changed:

- `internal/config` `TestSaveLoadRoundtrip` — stale exact-equality
  fixture: `Save`/`Load` migrate v1-shaped state to v2 (`Migrate`:
  `Version`, default `Keybindings`, `Appearance.ImageBackend "auto"`,
  `Alignment "top-left"`). Fixture now compares against `Migrate(want)`;
  migration guarantees (`TestSaveStampsCurrentVersion`) unchanged.
- `internal/roku` `TestKeypressLiteralTypesEachRune` + adapter
  `TestSendTextTyping` — production `Keypress` already escapes the whole
  key segment (`url.PathEscape`), so a space rune goes on the wire as
  `Lit_%20`; the fakes were recording the server-decoded `r.URL.Path`
  (`Lit_ `). Fakes now record `r.URL.EscapedPath()`, asserting the real
  wire encoding. Hardware acceptance of `Lit_%20` space remains
  unverified (no physical testing authorized).
- `internal/remote/rokuadapter` (6 tests) — stale fixture:
  `connectFake` connected as `"roku-ecp:test"`, which the serial guard
  treats as a persistent serial ID requiring `RokuSerialMatches`.
  Fixture now derives the honest ID via
  `device.PersistentID("roku-ecp", "TESTSERIAL0001")`; production
  wrong-device validation unchanged.

## 11. Native DLNA playback — implemented; hardware qualification open

- Protocol-independent streaming and built-in connectors now include Google
  Cast, the existing Roku Media Assistant/PlayOnRoku path, and generic UPnP AV
  `AVTransport`. DLNA discovery is IPv4 SSDP and preserves validated service
  URLs/UDN through the unified device registry.
- Local-fixture tests cover description/source validation, bounded discovery,
  MIME sink matching, DIDL-Lite, SOAP playback/control/status, error
  propagation, ownership release, one-file HTTP tokens and byte ranges.
- Operational-evidence reconciliation found and corrected a failed-`Load`
  cleanup path that could issue `Stop` after another controller had changed
  `CurrentURI`; cleanup now declines `Stop` when the immediate recheck sees a
  different URI. Because UPnP has no atomic conditional Stop, an independent
  controller can still race between the query and Stop; the guard is
  best-effort, not an absolute cross-controller lock. The new regression
  failed in all three cases when the original unconditional cleanup was
  temporarily restored. The focused post-fix regression and package `go vet`
  passed; no package-wide test was run for this correction.
- Before this reconciliation's source correction, targeted package tests,
  DLNA/TUI race tests, `go build ./...`, and
  `go vet ./...` passed. The single authorized full-suite invocation
  `go test ./... -count=1` also passed; no TV/hardware/network discovery test
  was run.
- Limits: no IPv6 SSDP, GENA subscriptions, transcoding/remux, or codec
  profile-level verification. The Samsung N5200 report records independent
  playback evidence only; CastUI has not yet been physically tested.
- Main integration is published: `1d9c00d3f6bb21b2b241d7c533ad9bda039f5de2`
  was fast-forwarded from `bc72cb00c9c371438f886d5e095a6383c59a6478` and
  pushed normally to `origin/main`; final checkpoint-only changes follow in a
  fast-forward. No CI workflows/runs were found. Physical qualification
  remains open and is not implied by the merge or local fixture results.

## 12. Reproducible physical validation checklist — pending

The owner-platform items below remain **NOT TESTED** after the Phase LVIII
Cloud checkpoint. Synthetic and loopback fixtures establish deterministic
software behavior only; they do not establish receiver, LAN, physical terminal,
Android secure-store, or other platform behavior.

| Scenario | Reproducible method | Evidence required for PASS |
| --- | --- | --- |
| Photo/video preview in Files | Open an owner-approved local photo and local video. Repeat at 60, 99 and 120 columns and after terminal resize. With `ffmpeg` absent, select the video; then use the supported optional `ffmpeg` path and repeat. Record media SHA-256 before and after. | Preview/fallback is visible and bounded, resize clears old graphics, playback does not start, and source hashes are unchanged. Test Kitty, SIXEL or Unicode only where the terminal advertises/supports that backend. |
| Artwork during F1 playback | Load synthetic or owner-approved local video on a real Roku; verify sidecar/embedded precedence, generated-thumbnail fallback, terminal resize, stop/replacement and Auto/off behavior. Test Kitty, SIXEL or Unicode only where advertised. Record source hash before/after. | F1 shows the correct current medium's artwork or honest fallback; late frames do not replace newer media, artwork does not modify source media, and rendering/geometry are legible. |
| Cast discovery | Put CastUI and a receiver on the same LAN; run the existing device discovery and capture `_googlecast._tcp` PTR/SRV/TXT plus the resolved receiver endpoint. Do not use ADB port forwarding. | An actual Cast service resolves to its receiver endpoint; TV/Google TV features or an open local forwarded port do not count. |
| Cast v2 receiver session | Against the discovered physical endpoint, run a real Cast v2 TLS connection and `CONNECT`; record receiver status and app session. Then launch Default Media Receiver app ID `CC1AD845`. | TLS/protobuf handshake succeeds, receiver session is reported by the device, and the app launch returns a receiver status. Report each gate separately. |
| Cast media playback | Serve a small known local MP4 over the LAN, load it into the launched receiver, then query status while checking the TV display. Pause, resume and stop. | The device reports the expected content/state and the display shows the media. An HTTP 200, open port, launch ACK or CastUI mock alone is insufficient. |
| Android TV Remote v2 | Discover a physical Google/Android TV; verify identity, complete on-screen code pairing, reconnect from a fresh CastUI process, then revoke. Capture visible outcomes for navigation, Back/Home, text, app link and long press where advertised. | Discovery/identity, pairing, persistence, reconnect, revocation and each visible command outcome are independently recorded. Keep Cast streaming separate. |
| DLNA / UPnP AV | Discover a physical MediaRenderer over IPv4 SSDP, inspect its advertised AVTransport and ConnectionManager URLs, load a known LAN-hosted MP4, then test pause/resume/seek/stop and an external-controller URI change during cleanup. | Renderer advertises compatible sink MIME; playback/status are visible; cleanup does not stop a URI owned by another controller. Record any race limits. |
| Roku F1 seek/progress | With the actual Roku model and Media Assistant/PlayOnRoku version recorded, load a known local video. Test short seek, large drag, repeated/held input, opposite direction, pause/resume, timeout, Stop, replacement and disconnect. Record each visible receiver position/state and command timing. | UI separates target, pending, confirmed and uncertain positions; after release no extra Fwd/Rev continues; progress follows fresh receiver state; no blind Play resumes after Stop/pause/replacement. Record the authentic roughly 10-second ECP granularity and any app-specific limit. |
| Roku F2 remote | On the same physical model/app, use visible D-pad, Back, Home, Options, Replay, transport and volume/mute controls with keyboard and mouse at compact and wide terminal sizes. Test only controls actually advertised for that model/app. | Each visible enabled control produces the matching single device action; unsupported controls are absent/disabled, focus and clicks match, and no stale action fires after resize or destination change. |
| Roku queue auto-advance | Run a two-item local queue with default auto-advance, then opt out; separately exercise manual Stop, playback error, external app/content replacement, queue end and repeat mode. | Only a confirmed natural finish of CastUI-owned playback loads exactly one next item; Stop/error/external replacement do not advance. Record app/version and any unobservable finish ambiguity. |
| Non-Linux credential backend | On each supported target OS, pair once, restart CastUI, verify reconnect, revoke and verify the secret is removed from the OS credential store. | Secret persists only through the OS backend, is not written to config/logs, and removal prevents reconnect. Unsupported platforms must remain fail-closed. |

The Android TV/Google TV API 36 AVD results remain documented on the separate
`codex/android-tv-cast-poc` branch in `docs/ANDROID_TV_CAST_POC.md` at
`cbe2e5d65c7051580fc213e126afd85663873ac5`. Both guests booted with KVM but had
no reachable Cast receiver on TCP 8009 and no mDNS Cast discovery. Handshake,
Default Media Receiver launch and playback are NOT TESTED; the AVD result is
not upgraded by this physical checklist.
