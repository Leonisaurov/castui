# CastUI — Universal Device Control Architecture

The streaming architecture uses the neutral `internal/streaming`
contract/service; Cast and Roku retain their production sessions behind it,
and UPnP AVTransport is a third connector. SSDP discovery feeds the existing
physical-device fan-in and preserves service descriptors through the TUI
device row. Product implementation and qualification state are maintained in
`docs/PRODUCT_DEVELOPMENT_MATRIX.md`; historical test evidence and current
workflow results are distinguished in `docs/PROGRESS.md`.

Each TUI tab owns its playback session and one-file HTTP server. The remote
subsystem remains independent; DLNA is playback-only, reports sink MIME
capabilities, polls transport/position/media info, and does not infer a
natural end from `STOPPED` or auto-advance. Cast and Roku behavior remains
covered by their existing production tests. The prior Samsung report is
separate hardware evidence, not physical qualification of this implementation.
See `docs/PROGRESS.md`, `docs/ADAPTERS.md` and `docs/BLOCKERS.md`.

Cast connection now sends a read-only receiver status request and adopts the
Default Media Receiver only when it is already running. A new receiver app is
launched only by `Load`, after an explicit playback request. Switching views
does not stop playback; explicit tab close and process shutdown stop only
active media owned by that tab, then close the per-tab media server. Playback
served from the process-local HTTP server is therefore not promised to
continue after CastUI exits. Status from arbitrary external Cast apps is not
yet represented uniformly in the TUI.

## 1. Historical pre-change architecture snapshot

Source-level assessment of the pre-change codebase:

| Area | Finding |
|---|---|
| Entry point | `cmd/castui/main.go` owns discovery, session creation and the TUI; factory switches on `device.Kind` appear twice (TUI connect + headless). |
| Bubble Tea | **v1.3.10** (`github.com/charmbracelet/bubbletea`), lipgloss v1.1.0. See §8. |
| Device model | `internal/device.Device{Kind,Name,Host,Port,Model,ID,Hint}` conflates *protocol* with *physical device*; one TV = one row per protocol, matched by name. |
| Streaming | `internal/cast.Session` (mDNS + TLS `8009`) and `internal/roku.Session` (ECP playback disguised as Cast transport) both satisfy one TUI `Session` interface — Roku navigation keys (`Key`) and relative volume live on the *same* object as playback. |
| Remote | `internal/tui/remote.go` derives the provider from the session type (`RemoteController` ⇒ "roku"), buttons carry a `driver` field (`"roku"/"cast"/"both"`), and `dispatchRemote` mixes queue navigation, seek/volume synthesis and ECP keys. No remote exists without a streaming tab connection. |
| Capabilities | `internal/tui/caps.go` infers caps from Go type assertions (`VolumeController`, `RelativeVolume`, `RemoteController`) — provider-shaped, not capability-shaped. |
| Tabs | One tab = one session = one media server = one queue. Multiple TVs work, but only as multiple streaming tabs; a TV without playback cannot be controlled. |
| Config | `config.State` (state.json): last device/host/dir + alignment. No version field, no devices/keybindings/layouts. Settings overlay (`o`) only edits alignment; `C` is unbound (lowercase `c` = queue). |
| Media art | No terminal-image code; placeholder tiles are text. |
| Tests | Extensive (source-read only this phase; nothing executed). |

**Coupling problems to fix (architectural):**
1. Remote control is a side-effect of the streaming session object.
2. Manufacturer conditionals are scattered through rendering/input
   (`remoteProvider`, `driver`, `IsRoku()` checks in views).
3. Identity is (protocol, host) or the display name.
4. Config has no schema version or device registry.

## 2. New model

Two independent subsystems over one physical-device identity:

```
PhysicalDevice (stable ID, manufacturer/model/type, endpoints)
 ├─ Capability(cast_streaming)   ──▶ StreamingSession   (internal/cast, unchanged)
 └─ Capability(remote_control)   ──▶ RemoteSession      (internal/remote) ──▶ Adapter (ECP/ADB/SSAP/WS)
```

### 2.1 Physical device (`internal/device/physical.go`)

- `PhysicalDevice{ID, DisplayName, Manufacturer, Model, Type, Capabilities[], Metadata, LastSeen}`.
- `Endpoint{Host, Port}` per capability; the host may change (DHCP).
  `MergeObserved` refreshes endpoints and keeps identity.
- `EndpointCapability{Protocol, Kind, Endpoint, Verified, Metadata}` with
  kinds `cast_streaming`, `remote_control`, `media_playback`, `device_info`.
- Identity: `StableID(protocol, persistentID, host)` is protocol-namespaced.
  Persistent inputs currently include Cast device ID, Roku serial, DLNA UDN,
  LG SSAP UPnP UUID, and Android TV Remote v2's advertised `bt` MAC when
  present. Android TV ADB mDNS exposes no established persistent identity and
  remains endpoint-derived; an IP change can create a new provisional ID.
  Display names, model, manufacturer and IP are **never** identity evidence.
  A shared `hardware_id` can correlate protocols only when both actually
  publish the same value; it is not authentication. Remote v2's Bluetooth MAC
  and a DLNA UDN are different identifier types and are not assumed equal.
- `devicesvc` reconciles same IDs and exact shared hardware IDs. The picker and
  workspace merger use the same conservative evidence; uncertain peers remain
  separate and are labeled as such. ADB endpoint-derived observations without
  cross-protocol evidence can therefore still appear separately from Cast or
  Remote v2 endpoints.
- No persistent user-confirmed association/separation flow exists yet. The
  proposed TUI path uses the existing device-details/Settings surfaces to
  confirm links between protocol-scoped endpoint identities, persist IDs rather
  than names/addresses, and expose explicit separation. It must preserve
  protocol-specific credential lookup and session routing; a provisional
  address-derived link must be reconfirmed after the address changes.
- Legacy `device.Device` (Kind-based) remains for discovery compatibility;
  `Device.Physical()`, `RemoteDeviceID()`, and `StreamingDeviceID()` bridge it.

A Google TV is one `PhysicalDevice` when current observations share the same
physical ID or advertised hardware ID. Android TV ADB mDNS alone cannot
correlate with a Cast ID; a Remote v2 `bt` identity is useful only to another
protocol that actually publishes the same hardware value. Nothing assumes a
remote endpoint implies a Cast receiver.

### 2.2 Remote contract (`internal/remote/remote.go`)

Capability-oriented, small interfaces instead of one fat interface:

- `Command` — manufacturer-independent verbs (navigation, home/back/info,
  volume, channel/digits, transport, power, input, text, app launch).
- `Caps` — advertised subset (`Navigation`, `HomeBackInfo`, `Volume`,
  `Channel`, `Transport`, `Power`, `Input`, `TextInput`, `AppLaunch`,
  `Apps[]`). `Caps.Supported(cmd)` gates dispatch.
- `Session` — `DeviceID()`, `Protocol()`, `State()`, `Caps()`,
  `Send(ctx, cmd, arg)`, `Close()`. Autonomous lifecycle.
- `Connector` / optional `Pairer` — adapter factories; pairing is opt-in
  per protocol (Samsung token, LG client-key, ADB authorization).
- Errors: `KindError{Kind, Protocol, Err}` over sentinels
  (`ErrUnsupported`, `ErrNotConnected`, `ErrAuthRequired`,
  `ErrUnverified`, `ErrUnreachable`, `ErrInvalid`). Unsupported commands
  return errors; they never fall back to another protocol/session.

### 2.3 Adapter binding today (`internal/remote/rokuadapter`)

Thin translation over the existing, working ECP client/session:
universal command → allowlisted ECP keypress (`internal/roku` keeps the
allowlist). Caps claim only navigation$HOME/volume/transport
(Play/Pause/Rev/Fwd) via `remote.Caps.Commands` — the authoritative
per-command set is derived from the adapter's command table, so coarse
group flags can never imply a command `Send` would reject (Menu,
PlayPause, Stop, Prev, Next are **not** claimed: ECP has no such
keypresses; the combined play/pause button maps onto the explicit
Play/Pause according to the tab's state snapshot). Raw ECP also offers
power/input/text/apps; exposing those through the universal contract is
deliberate future adapter work (not claimed now, so the UI cannot enable
dead buttons).
The adapter opens **no** Cast session and owns no playback state.

### 2.4 Device service (`internal/devicesvc`)

Process service (injected, no globals) keyed by stable device ID:

- `Register(PhysicalDevice)` — observation upsert, opens/closes nothing.
- `OpenRemote(ctx, deviceID)` — opens the device's remote session from
  its `remote_control` endpoint. Connector selection is **protocol-keyed**
  (`New(map[protocol]RemoteConnector)`, e.g. `"roku-ecp"`): a missing
  protocol or missing/unverified endpoint is an explicit error
  (`ErrUnsupported`/`ErrUnverified`), never guessed at another adapter.
  Idempotent; independent of streaming; refuses after `CloseAll`.
- `SendRemote(ctx, deviceID, cmd, arg)` — routes **only** to that
  device's `remote.Session`; verifies `Session.DeviceID() == deviceID`
  and `Caps().Supported(cmd)` before dispatch. There is no code path from
  a remote command to a Cast session object.
- `CloseRemote(deviceID)` / `CloseAll()` — close remote sessions only;
  `CloseAll` reports close failures (`LastCloseErr`), it does not drop them.
- Identity reconciliation (conservative §2.1): same-ID merge only, plus (when a protocol actually provides it)
  cross-protocol merge on a shared `hardware_id` the protocols actually
  provided (`HardwareIDMetadataKey`). There is **no provisional→persistent
  promotion on endpoint-host evidence**: two physical devices can share or
  reuse an IP, so a provisional (endpoint-derived) record is never merged
  into a persistent record for sharing a host, and no session is ever
  moved across an identity change. If shared hardware evidence ever
  reconciles a provisional record into a persistent ID, the persistent ID
  becomes the key and any session open under the old provisional ID is
  **closed**, never re-keyed. Name, model, manufacturer and IP never merge
  records. Endpoint changes downgrade `Verified` and evict stale remote
  sessions. Callers receive copies; cleanup decisions use immutable
  endpoint snapshots captured under the lock — no mutable device pointer
  escapes the service lock boundary.

Streaming remains owned by the TUI tabs as today (Cast session, media
server, queue). Closing a tab closes its streaming session and never the
remote session object; shutdown closes both independently. Wiring:
`cmd/castui` builds the service with the protocol-keyed Roku connector,
registers discovered devices, passes it via `tui.Options.DevicesSvc`; the
TUI registers rescans and surfaces registration failures.

Remote entry paths (all converging on the shared device-ID path
`openRemoteForDevice` in `internal/tui/remote.go`, which clears the
previous device's capabilities/state immediately and opens through
`OpenRemote` — no streaming tab is created or required by any of them):
`k` (dedicated remote, via `openRemote` → active-tab target or first
registered remote-capable device), `g` (inline remote — showing it now
also opens the session, via `openInlineRemote`, so first use works with
no prior `k`), `m` in the device picker and in the device selector
(register-on-demand, then open the highlighted device's remote), and the
no-tab key path (`k`/`g`/`t` work with no active streaming tab).
`remoteOpenedMsg` results are matched against the currently selected
`remoteDeviceID`, so late responses from a superseded device are dropped.
Closing a tab hides any remote still targeting that tab's device without
closing the autonomous session. The combined play/pause button is enabled
only when the exact command the press would dispatch (joint `play_pause`
if advertised, else Play when paused / Pause when playing or buffering)
is supported by the selected device; unknown player state disables it —
Pause is never defaulted to. With no service it renders informationally
with buttons disabled (nothing is sent anywhere, and no navigation
command is ever reinterpreted as seek/volume). `nil` service = no
autonomous remote.

### 2.5 Multiple devices

`devicesvc` owns the runtime physical-device map by stable ID — N TVs coexist,
each with its own remote session and (in tabs) its own streaming session. The
older `device.Registry` type was removed; it is not a second store. The TUI
retains per-device workspace tabs and reconciles new observations without
replacing their playback state. Tab switching does not touch streaming sessions.

## 3. How independence is enforced

1. Types: remote commands are `remote.Command` handled by
   `remote.Session`; Cast transport is `tui.Session`. No shared interface.
2. Routing: `SendRemote` looks up by device ID and checks the session's
   own ID/caps before sending. No fallback parameter exists.
3. Lifecycle: `Session.Close()` (remote) and streaming `Close()` are
   separate calls on separate objects; `OpenRemote` never calls the
   streaming `ConnectFunc`.
4. Discovery: capabilities are verified per endpoint
   (`Verified: true` only after protocol identification, e.g. ECP
   `device-info`); unverified capabilities must not enable UI controls.

## 4. Adding a manufacturer adapter (future phases)

1. Implement discovery producing `PhysicalDevice` observations (persistent
   ID, endpoints, capabilities with `Verified` honest).
2. Implement `remote.Connector` (+ `Pairer` if the protocol pairs).
3. Map universal commands → protocol keys; return `ErrUnsupported` for
   the rest; advertise honest `Caps`.
4. Register the connector in `cmd/castui` composition only.
The TUI, Cast engine and config need **no** manufacturer conditionals:
controls render from `Caps`.

## 5. Configuration (`internal/config`, schema v2)

`state.json` gains a versioned document; v1 fields are preserved verbatim.

- `Version` (written as `CurrentVersion = 2`).
- `Devices []RegisteredDevice{ID, DisplayName, Manufacturer, Model, Endpoints[]}` — pinned by stable ID.
- `Keybindings map[action]key` — actions: `open_settings` (default `C`),
  `open_remote` (`k`), `toggle_remote` (`g`), `queue` (`c`), `browser`
  (`l`), `url` (`u`), `device_picker` (`t`), `help` (`?`), `quit` (`q`),
  `alignment` (`o`). `DefaultKeybindings()` is the single table.
- `Appearance{ImageBackend, Theme}`.
- `RemoteLayouts map[deviceOrProtocol]map[buttonID]label`.
- `AdapterSettings map[protocol]map[key]value` — opaque settings only;
  **secrets (pairing tokens/client-keys) are never stored in this file**
  (`remote.CredentialProvider` is the separate per-device/protocol boundary;
  Linux Secret Service is implemented, while Android/Termux and other
  unsupported platforms fail closed).

Migration/versioning (single authority: `CurrentVersion = 2`): `Load`
migrates v1 files **in memory only** and never writes; `Migrate` is
deterministic and idempotent and never lowers a version. **Every** `Save`
stamps `CurrentVersion` (in-memory migration first), so no production path
can write a version-less (v1-shaped) document again. A state newer than
`CurrentVersion` is returned untouched by `Load`/`Migrate` and written
back as-is; if the on-disk file is newer than the state being saved,
`Save` refuses with `ErrVersionDowngrade` instead of downgrading it.
Missing file = zero state, nil error (fresh install). A corrupt file is
**distinguishable**: `Load` returns `ErrCorrupt` (wrapped, with path and
recovery hint) and `Save` refuses to overwrite it — the broken file is
preserved for deliberate user recovery. The overwrite guard decodes the
**full** existing document with the same `State` struct (`Save` →
`existingStateVersion`): a syntactically valid file with an invalid field
type is corruption just like a syntax error, and any uncertain validation
fails closed. Probing only the version field is not sufficient and is no
longer done. Save failures are surfaced (headless path logs them; the
settings UI shows them and never claims an unsaved change was saved).
Limitation: unknown future JSON fields are not preserved on round-trip
(Go struct decoding) — acceptable until a second writer exists.

TUI: `C` (Shift+C) opens the full settings screen from the main screen
(`c` still opens the queue; `o` still opens alignment). The implemented
screen edits device pins, keybindings, remote layouts, appearance choices
and alignment; it reports persistence errors instead of claiming an
unsaved change succeeded. Theme selection remains unavailable until a theme
engine exists.
The `Devices` pin is populated on every connect (TUI and headless `-d`):
stable ID + manufacturer/model/display-name labels + last known endpoint
hints, sanitized deterministically by `SanitizeDevices` inside `Migrate`
(and therefore every `Save`). `Save` calls are mutex-serialized so the
version guard, temp-file write and rename cannot interleave between
concurrent writers. A `LastDeviceID` whose record was explicitly removed
is cleared by the TUI (`forgetDevice`); a pin for a merely undiscovered
device is kept and matches only on rediscovery.

## 6. Terminal presentation (`internal/termimage`)

`Detect()` requires both stdin and stdout to be TTYs and reads environment
metadata only. Redirected/headless output and `TERM=dumb` select `none`; SSH
and terminal multiplexers conservatively select Unicode; Kitty is selected in
`auto` only from a Kitty-specific environment hint outside SSH/multiplexers;
SIXEL requires the explicit `CASTUI_SIXEL=1` hint. No startup query is sent and
stdin is never read for capability negotiation. These are hints, not proof that
a terminal or multiplexer passes the protocol. An explicit `kitty`/`sixel`
setting overrides an unknown terminal hint only while both streams are TTYs.
`--terminal-info` reports the effective mode, preference and non-sensitive
detection reason.

`internal/termimage` uses pure-Go PNG/JPEG/GIF decoders and provides Kitty
Graphics Protocol transmission/deletion, SIXEL DCS output, 24-bit or 256-color
Unicode half-block output, and a disabled mode. Artwork is the selected local
image itself or the first existing regular sidecar among `cover.*`,
`folder.*`, `<stem>.cover.*`, `<stem>.*` and `<filename>.*`; there is no remote
art lookup or embedded audio/video cover extractor. Files are limited to
12 MiB, 4096 pixels per dimension and 16 million pixels before full decode.
Resizing uses a letterboxed nominal 8×16-pixel terminal cell, and rendered
frames use an 8 MiB LRU cache. The player reserves an 8×4-cell art tile, loads
sidecars asynchronously, rejects stale tab generations, and clears/replaces its
single owned image when media, view or terminal size changes. Kitty images are
deleted by ID; SIXEL has no portable targeted-delete operation, so the TUI
repaints its reserved cells and exits the alternate screen on shutdown.
Settings changes only alter local rendering; this subsystem does not invoke
device, playback or remote-control operations. Embedded artwork extraction,
per-terminal pixel-cell measurement and real Kitty/SIXEL terminal qualification
remain open.

## 7. Bubble Tea v1 → v2 assessment (§8 of brief)

Current: **v1.3.10** (verified in `go.mod`). v2 (stable 2.0.x, module
`charm.land/bubbletea/v2`) changes: import paths; `View() string` →
`View() tea.View` (declarative alt-screen/mouse/cursor); `tea.KeyMsg`
interface with `KeyPressMsg`/`KeyReleaseMsg` (`Code`/`Text`/`Mod`,
space is `"space"`); mouse split into `MouseClickMsg`/Wheel/Motion/
Release; `WindowSize` command → `RequestWindowSize` message;
`Sequentially` → `Sequence`. Benefits for CastUI: key-release events
(hold/repeat for volume and scrolling), cleaner mouse typing for remote
hit-testing, faster renderer. Costs: touch every `Update`/`View`/key
switch (including stringly `" "` and model tests), lipgloss v2 bump.

**Recommendation: do not migrate in this phase.** The universal
architecture above is framework-agnostic and works on v1; the migration
is a separate, purely mechanical change best done against the frozen
new boundaries. Estimated scope: `internal/tui` + `cmd/castui` imports/
message/key handling + test updates. No architectural blocker either way.

## 8. Research

See `docs/MANUFACTURER_RESEARCH.md` (Roku ECP official; Android TV/Google
TV via ADB; LG webOS SSAP + pointer socket; Samsung Tizen: **no official
external WS remote API publicly documented — community implementations
only, unverified**). Bubble Tea section: `docs/BUBBLETEA_V2.md`.

## 9. Files changed in this phase

New: `internal/device/physical.go`, `internal/remote/remote.go`,
`internal/remote/rokuadapter/adapter.go`, `internal/devicesvc/service.go`,
`internal/termimage/termimage.go`, this doc,
`docs/MANUFACTURER_RESEARCH.md`, `docs/BUBBLETEA_V2.md`.
Edited (additive only): `internal/device/device.go` (bridge),
`internal/config/config.go` (v2 schema + migration),
`internal/tui/model.go` (config fields, `DevicesSvc` option, `C` key,
shutdown close), `internal/tui/persist.go` (round-trips v2 fields),
`cmd/castui/main.go` (composition). No existing behaviour removed;
existing Roku/Cast code paths untouched. No commands were run during this
original phase; later implementation and validation are recorded in §12 and
`docs/PROGRESS.md`.

## 10. Historical unresolved questions and current disposition

- Persistent IDs per protocol beyond Cast/Roku (mDNS instance names for
  Android TV/LG/Samsung?) — needed before claiming IP-change-proof IDs.
- Linux pairing credentials now use the Secret Service backend; macOS and
  Windows backends remain unavailable and fail closed (`docs/BLOCKERS.md` §2).
- Resolved: the remote UI drives ECP Play/Pause/Rev/Fwd directly via the
  autonomous remote session (queue prev/next stay a streaming concern;
  the combined play/pause button dispatches the exact supported command —
  joint play_pause if advertised, else Play when paused / Pause when
  playing or buffering — and stays disabled when the player state is
  unknown; `a` no longer remaps anything).
- Test coverage concerns in the original phase were later addressed by
  targeted suites and the integrated full-suite run recorded in §12 and
  `docs/tui-audit.md` §8; those results are historical, not rerun here.
- Kitty probing strategy (APC query vs env) — detection is env-based now.
- Full settings under `C` is implemented for appearance, keybindings,
  registered devices, remote layouts, and alignment; see `tui-audit.md`.

## 11. Verification status at the original design checkpoint

That checkpoint used source-level reasoning only; no tests, builds or
application runs were performed then. Later validation is recorded in §12 and
`docs/tui-audit.md` §8, and is not represented as a result of this earlier
phase.

## 12. Multi-transport remote continuation and hardware validation

Status update (branch `refine/remote-interaction`, post-`1f7b4d4`):
the generic remote service is now multi-transport (`remoteKey{deviceID,
protocol}`, per-protocol sessions and selection, `RemoteTransports`,
`OpenRemoteTransport`, `SendRemoteTransport`, `CloseRemoteTransport`,
`VerifyRemoteTransport`, `PairFieldsFor`, `StartPairSessionFor`),
preserving the single-device identity and streaming independence.
`androidtv-remote-v2` (`internal/remote/androidtvremote`) is the
conventional primary LAN remote; `androidtv-adb` remains an independent
optional transport; LG/Roku remain separate protocols. Capability
reporting adds `CapabilityStatus`/`CapabilityReporter`, `KeyEventSession`
(short/long press), and interactive `PairSessionStarter`; TUI exposes the
`v` transport/capability panel, explicit transport selection, interactive
pairing, manual app-link input, and preserves streaming vs remote
separation.

Secure credentials: `credential.PlatformBackend()` now returns the Linux
Secret Service backend (`secret_service_linux.go`, `secret-tool` for
stdin/stdout secret ops and `gdbus` for attribute-only enumeration); other
platforms remain `ErrBackendUnavailable`. `cmd/castui` wires `Persistent`
over it and never falls back to memory or plaintext. Pairing material
persists across processes on Linux; the authorized Google TV was validated
with pair -> fresh-process connect without pairing -> revocation rejected.
No secret is logged or placed in argv/state.json; backend failures are
generic and do not touch existing items.

Verification status: this continuation ran targeted builds/tests and an
owner-authorized physical validation of the Android TV Remote v2 protocol
path (discovery, pairing, credential persistence, reconnect, revocation,
capability negotiation and supported command acceptance). Exact device names,
network endpoints and hardware identifiers are held in private engineering
records and omitted from the publication candidate. Visual UI state,
local-media playback/seek, BT/CEC hardware, non-Linux credential backends, and
all non-v2 transports remain unverified. Bluetooth/CEC research/decisions are in
`docs/BLUETOOTH_CEC_RESEARCH.md`.

## 13. Native multi-protocol streaming (current implementation)

- `internal/streaming` owns generic `Media`, `State`, `Event`, playback
  `Capabilities`, and a registry that dispatches only through the advertised
  endpoint protocol. No unknown protocol defaults to Cast. Existing
  `cast.Media`/state/event names remain source-compatible aliases; the Cast
  and Roku protocol implementations remain in their original packages.
- `internal/playback` registers `cast`, `roku-ecp`, and `upnp-avtransport`
  connectors once and owns the translation from physical capability snapshots
  into streaming targets. The TUI's existing headless and interactive paths
  share that factory through a thin `cmd/castui` wrapper. `pkg/core` uses the
  same composition for public playback sessions. Roku streaming remains Media
  Assistant plus its existing PlayOnRoku fallback; ECP remote capabilities
  remain distinct from that playback capability.
- `internal/dlna` sends bounded IPv4 SSDP M-SEARCH, validates response/source
  host and same-host HTTP(S) description/control URLs, caps XML/HTTP size and
  description concurrency, disables redirects, and preserves UDN/service
  URLs. It queries sink `ProtocolInfo`, sends escaped DIDL-Lite metadata,
  issues `SetAVTransportURI` then `Play`, implements transport/seek/status
  SOAP actions, and polls with a cancelable session-owned goroutine.
- `internal/device` adds a DLNA source to the unified discovery fan-in; the
  original Cast and Roku capability-kind values are retained. The selected
  physical capability is carried through the legacy device row so URLs are
  not reconstructed from model/IP guesses.
- The common media server selects its LAN route from the chosen playback
  endpoint, rotates an unguessable per-file token, serves HTTP ranges, and
  emits the observed DLNA headers for DLNA sessions only. Token lifetime is
  limited to the currently selected file/server, not a per-session expiry.
- DLNA `Close` cancels local polling but never sends `Stop`. Explicit stop is
  routed through the existing TUI ownership policy; `STOPPED` maps to idle
  without `FINISHED`, so DLNA does not trigger queue auto-advance.
- The Samsung N5200 report documents prior independent playback. CastUI itself
  has not been tested against physical hardware; IPv6 SSDP, GENA subscriptions,
  codec/profile-level probing, remux/transcoding, and a model-specific
  compatibility guarantee remain out of scope.

## 14. First reusable core boundary

`pkg/core` is the first public, presentation-neutral API. It owns a
`devicesvc.Service` registry, explicit discovery/resolve calls and opened
streaming sessions. Public values expose generic device kind and capabilities,
opaque stable IDs, normalized playback state, typed safe errors and
context-aware operations. They do not expose endpoints, protocol names,
credential material, media source URLs in state, or TUI/terminal types.

Construction does not discover, connect, start listeners or access credential
storage. `Discover` distinguishes useful partial results from complete source
coverage. `OpenPlayback` routes through the stored native discovery record and
existing streaming service; `Close` cancels core-scoped scans/opens/operations
and releases owned sessions. Explicit injected discovery/opener functions
support hosts and tests without importing internal packages. The CLI's
`--list-devices` now uses this public package; the TUI still uses its existing
internal device/session model and is not yet fully migrated.

The external consumer under `testdata/core-consumer` is a separate Go module
using `replace github.com/leonisauro/castui => ../..`; its test exercises only
the public headless API. Its dependency list excludes Bubble Tea, Lip Gloss and
`internal/tui`. Detailed staged boundaries and limits are in
`docs/core-architecture.md`.
