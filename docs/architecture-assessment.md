# CastUI — Architecture Assessment (master roadmap, Phase I)

Status: static source inspection of baseline
`d122521c4167f9c2474e130057504315f55bd741` on `refine/remote-interaction`.
No tests, builds, executions, network or hardware operations were performed
(roadmap §2 restrictions). Findings below describe the baseline as found;
remediation batches landed after this assessment are listed in
`docs/PROGRESS.md`.

## 1. Current architecture (as found)

```
cmd/castui/main.go            composition root: flags, discovery, TUI or headless
  ├─ internal/device          legacy Device{Kind,...} + PhysicalDevice model + Registry
  ├─ internal/devicesvc       physical devices + autonomous remote sessions (by ID)
  ├─ internal/remote          universal remote contract (Command, Caps, Session)
  │   └─ internal/remote/rokuadapter   Roku ECP binding (only adapter)
  ├─ internal/cast            Cast streaming (mDNS + TLS 8009), session + protocol
  ├─ internal/roku            Roku ECP: discovery (SSDP+sweep), client, playback session
  ├─ internal/media           local HTTP media server (per tab)
  ├─ internal/config          state.json: legacy fields + versioned v2 document
  ├─ internal/queue, probe, resolve   queue model, ffprobe, URL resolution
  └─ internal/tui             Bubble Tea model: tabs, picker, remote overlay, views
```

Ownership as found:

- **Physical identity**: `internal/device.PhysicalDevice` (persistent IDs from
  protocol identifiers; endpoint-derived IDs explicitly provisional) and
  `devicesvc.Service` (the only production registry; `device.Registry` is
  unused dead code — no production or test callers).
- **Discovery/registration**: `device.Discover` hard-codes Cast+Roku in
  parallel; `cmd/castui` and the TUI register each result with `devicesvc`.
  No expiry, no removal, no scan-reconciliation policy: a device that
  disappears stays registered forever with its last endpoint.
- **Protocol connections**: streaming sessions owned by TUI tabs
  (`cast.Session` / `roku.Session` behind `tui.Session`); remote sessions
  owned by `devicesvc`, keyed by stable ID and endpoint protocol.
- **Remote**: every entry point (`k`, `g`, picker `m`, selector `m`, no-tab
  paths) converges on `devicesvc.OpenRemote/SendRemote` by physical ID.
  No streaming tab is created or required. Late `remoteOpenedMsg` results
  are matched against the selected device — with one ordering defect
  (below).
- **Streaming**: genuinely independent of remote at the service boundary;
  Roku's streaming session still carries `Key/VolumeStep` methods used by
  main-screen volume/seek synthesis (streaming concern, acceptable).
- **Config**: v2 schema, fail-closed save (corrupt/for newer files are
  refused), in-memory-only migration. `Devices []RegisteredDevice` is
  loaded and round-tripped but **never populated** from runtime identity;
  "last device" recall is by display name (+host persisted but unused for
  matching). `LastDeviceID` does not exist.
- **Manufacturer assumptions**: `Device.Kind` (`cast|roku`) still drives
  display tags, tab deduplication (`Kind+Host`), picker preselection
  (name/host), and `CloneDeviceForRemote` assumes any remote endpoint is
  Roku. The dead `tui.RemoteController` interface (no users) remains as
  misleading documentation of the pre-universal model.

## 2. Target architecture

The roadmap's model is already the direction of the baseline; the target
keeps it and closes the gaps:

- `devicesvc` is the single owner of physical-device records and remote
  sessions: deterministic selection, explicit removal/expiry, no mutable
  state escaping locks (snapshots/copies only).
- Identity evidence stays conservative: same-ID merge, or shared
  `hardware_id` actually supplied by a protocol. No host/name/model merges.
- Discovery stays mechanism-separated behind `device.Discover` today; the
  contract for future sources (`DiscoverySource`) is documented, not
  implemented speculatively.
- TUI consumes stable IDs and `remote.Caps`; every state it shows
  (connected, play/pause direction) is derived from the *selected*
  device's session/tab, never another device's.
- Config pins identity (`LastDeviceID`, `RegisteredDevice`) separately
  from volatile endpoints.

## 3. Defects found (prioritized)

| # | Defect | Where | Severity |
|---|---|---|---|
| D1 | `remoteOpenedMsg` handling clears `remoteOpening` and sets `remoteErr`/clears caps **before** the stale-device check: a late failure for a superseded device corrupts the current device's overlay state. | `internal/tui/model.go` Update | High |
| D2 | `playPauseCommand` reads the active tab's `PlayerState` regardless of which physical device the remote targets: with two TVs, Play/Pause can be chosen from the wrong TV's state (the command is still caps-gated, but direction is wrong). | `internal/tui/remote.go` | High |
| D3 | `devicesvc.FirstRemoteDeviceID` and hardware-ID reconciliation iterate Go maps: which device is picked/merged is nondeterministic when several candidates exist. | `internal/devicesvc/service.go` | Medium |
| D4 | No device removal/expiry lifecycle in `devicesvc` (roadmap Phase III): disappeared devices and their sessions/endpoints persist for the process lifetime. | `internal/devicesvc` | Medium |
| D5 | `device.Registry` returns live `*PhysicalDevice` pointers (mutable state escapes its lock) and drops `Metadata/HardwareID/IdentityKind` on merge; also unused. | `internal/device/physical.go` | Medium |
| D6 | `devicesvc.OpenRemote` recurses unboundedly on endpoint change (a flapping endpoint can recurse without limit). | `internal/devicesvc` | Medium |
| D7 | Last-device recall is name-based; `RegisteredDevice` pinning never populated; host persisted but not matched. | `internal/tui`, `internal/config` | Medium |
| D8 | Tab deduplication and picker "already open" checks key on `Kind+Host` instead of physical ID; `CloneDeviceForRemote` assumes remote ⇒ Roku. | `internal/tui` | Low |
| D9 | Config `Save` renames atomically but never fsyncs the directory (rename durability). | `internal/config` | Low |
| D10 | Roku adapter honest-caps gap: official ECP `PowerOn/PowerOff` exist but are not mapped/claimed; `SupportedCommands()` order is nondeterministic (map iteration). | `internal/remote/rokuadapter` | Low |
| D11 | Dead `tui.RemoteController` interface documents the old streaming-coupled remote as if live. | `internal/tui/model.go` | Low |
| D12 | `remoteProvider()` falls back to tab `IsRoku()` and `providerLabel("")` guesses "Cast" — display-only, but a guess. | `internal/tui` | Low (deferred) |

Strengths to preserve: conservative identity model with explicit
provisional records; protocol-keyed connector registry with fail-closed
`ErrUnsupported`/`ErrUnverified`; caps derived from the adapter's command
table; fail-closed config corruption/version guards; TUI/device-service
lock discipline (snapshots under lock, no session calls under lock in
`devicesvc` except documented adapter session lock).

## 4. Implementation plan (batches)

1. **Identity/lifecycle** (Phases II, III, X): Registry returns copies and
   merges all identity fields; `devicesvc` gains deterministic selection,
   `List`, `Remove`, `ExpireOlderThan`; bounded `OpenRemote` retries.
2. **TUI state ownership** (Phases IV, VII): stale-first `remoteOpenedMsg`;
   play/pause only from the tab targeting the remote's device; physical-ID
   tab matching and preselection; remove dead `RemoteController`.
3. **Config pinning** (Phase VIII): `LastDeviceID` end-to-end (config,
   TUI persist, headless), directory fsync after rename.
4. **Adapter honesty** (Phases VI, IX): Roku `PowerOn/PowerOff` mapping
   and caps; deterministic `SupportedCommands()`.
5. **Docs/contracts** (Phases IX, XI, XII): adapter-author guide,
   manufacturer support matrix, this assessment's remediation record in
   `docs/PROGRESS.md`, architecture.md status correction.

## 5. Explicit unresolved decisions

- **Discovery sources**: implemented in the continuation (`DiscoverySource`,
  `CollectSources` fan-in in `device.Discover`, `RegisterObservation`).
  A third mechanism now exists: Android TV `_adb-tls-connect._tcp` mDNS
  produces provisional, unverified observations, with explicit
  `EndpointVerifier` handshake at OpenRemote time.
- **Expiry policy**: `ExpireOlderThan` is a mechanism, not a policy. No
  production caller sets a TTL yet; choosing one needs a product decision
  (LAN devices flap; expiry must never close sessions implicitly).
- **Cross-protocol `hardware_id` producers**: none exist today (Cast mDNS
  and Roku ECP expose no shared hardware ID through current code paths).
  Records stay separate, per roadmap conservatism. Do not invent producers.
- **Credential storage** for future pairing protocols (LG client-key,
  Samsung token, ADB key): separate 0600 store, designed in Phase IX docs,
  not implemented.
- **Roku text/app/power UI**: adapter gains power keys only where a
  mapping exists today; text input and app launch need TUI surfaces first.
- **Bubble Tea v2 migration**: unchanged recommendation (separate phase).

## Current identity status (2026-12-28)

The Phase I assessment and its unresolved-decision bullets above are historical
findings from their recorded source snapshot, not current capability claims.
Current production code publishes hardware identity from Android TV Remote v2
(`bt`), DLNA UDN and LG SSAP UPnP UUID, while Cast/Roku use protocol-scoped IDs
and Android TV ADB mDNS remains provisional. Current behavior and the remaining
confirmed-association limitation are described in `docs/architecture.md` and
the Phase XXI sections of the product matrix/checkpoint.
