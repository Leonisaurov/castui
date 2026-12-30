# CastUI — Master Roadmap Progress Record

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
  `docs/DLNA_SAMSUNG_N5200.md`.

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
| Physical validation | Controlled Google TV run (protocol path) | Temporary harness (removed afterwards) found mDNS `GoogleTV-Test-A`/`SecondReceiver`; targeted Google TV `192.0.2.22`: verify, pairing code, credential stored (in-memory harness), connect with model `SampleTVModel`/vendor ExampleVendor and all feature caps; mute changed TV-reported volume 21→0 muted=true; right/left/up/down/back/home accepted; text `castui` accepted; pause/play_pause accepted; close idempotent and send-after-close rejected; same-process reconnect + Home succeeded. No local `download*.mp4` existed, so playback/seek was not run and no unrelated media was played. No other device was controlled. |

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

### 2. Cross-process persistence evidence (real Secret Service + Google TV)

Temporary harness removed after execution; no credential material logged.

1. Process A (`pair`): `PlatformBackend()`/`Persistent` -> interactive
   `StartPair` against `192.0.2.22`, code supplied by user, `Finish` OK;
   provider read back `present=true len=2798`; authenticated connect
   negotiated model `SampleTVModel`, vendor `ExampleVendor`, all feature caps;
   session closed. Credential left in Secret Service.
2. Process B (`connect`, fresh OS process): no pairing; provider read
   `present=true len=2798`; `Connect` succeeded (`state=connected`, same
   model/vendor/caps). This proves cross-process persistence, not
   same-process reconnect.
3. Process C (`revoke`, fresh OS process): `DeleteAllForDevice` removed the
   entry; provider read `present=false`; `Connect` was rejected with
   `auth (androidtv-remote-v2): ... emparejamiento requerido`. Secret
   Service search confirmed zero `castui-credentials` items remained.

### 3. Identity reconciliation: GoogleTV-Test-A vs SampleTVModel

Live evidence at validation time:
- mDNS `_androidtvremote2._tcp`: instance `GoogleTV-Test-A`, endpoint
  `192.0.2.22:6466`, TXT `bt=02:00:00:00:00:01` (discovery ID
  `androidtv-remote-v2:0000000000000001`); the other device `SecondReceiver`
  was `192.0.2.24` and was not controlled.
- TLS certificate presented at the same IP `192.0.2.22:6467`:
  `subject=dnQualifier=example/example/SampleTVModel,
  CN=atvremote/00000000-0000-4000-8000-000000000001`, self-signed.
- Protocol `RemoteConfigure` on the authenticated session to
  `192.0.2.22:6466` reported model `SampleTVModel`, vendor `ExampleVendor`.
- The harness used endpoint `192.0.2.22` throughout (verify, pair,
  connect, fresh-process connect).

Conclusion: `GoogleTV-Test-A` is the mDNS/display service name and
`SampleTVModel` is the model reported by both the TV certificate's
`dnQualifier` and the Remote Protocol device info; they refer to the same
physical TV at `192.0.2.22`. They are not two devices. `SecondReceiver` at
`192.0.2.24` is a distinct device and was not targeted.

### 4. Final physical validation (authorized Google TV, protocol-level)

- Discovery + identity evidence as above; pairing with on-screen code;
  credential persisted in Secret Service; fresh-process reconnect without
  pairing succeeded; revocation prevented reuse.
- Volume safety: before any commands, TV reported `level=0 max=100
  muted=true`. Because it was already muted, the harness deliberately did
  not send mute (to avoid toggling/unmuting) and never sent volume-up/down.
  Volume remained muted and level 0 throughout; no media played.
- Commands accepted by the TV over a live authenticated session:
  right, left, up, down, OK, Back, Home, IME text `castui`, Pause,
  Play/Pause. "Accepted" means the protocol send returned no error; the
  host has no visual capture path, so actual visible UI changes (and
  text-field focus/result) were not independently observed and remain
  visual-unverified.
- Session close succeeded, second close idempotent, send-after-close
  rejected `not_connected`; fresh-process reconnect + close succeeded.
- Media playback/seek: inspected `$HOME/Downloads` and
  `$HOME/Download` (latter does not exist). No filename starting
  `download` and ending `.mp4` exists (only `download.png` plus unrelated
  MP4s). Per instructions, no unrelated file was played, moved, renamed or
  modified; playback/seek remain unverified.
- No other device was controlled and no Cast/Chromecast streaming session
  was started.

### 5. Automated validation

- `GOTMPDIR=$HOME/.cache/go-tmp go build ./...` — passed.
- `GOTMPDIR=$HOME/.cache/go-tmp go test ./internal/remote/credential -count=1`
  — passed, including a real Secret Service round-trip/isolation/cleanup
  test (skips only if Secret Service is unavailable).
- `GOTMPDIR=$HOME/.cache/go-tmp go test -race ./internal/remote/androidtvremote ./internal/devicesvc ./internal/remote/credential -count=1`
  — passed.
- `GOTMPDIR=$HOME/.cache/go-tmp go test ./... -count=1` — all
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
platform credential backend; other platforms fail closed. Hardware
qualification and the terminal UI in a real terminal were not part of that
recovery.
