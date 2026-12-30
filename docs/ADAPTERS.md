# CastUI — Manufacturer Adapter Author Guide (roadmap Phase IX/XI)

This guide is the contract a new manufacturer integration must satisfy.
It describes **implemented** architecture only; future protocols are
requirements, not capabilities. Evidence base: `docs/MANUFACTURER_RESEARCH.md`.

## 1. Universal contracts an adapter must honour

| Contract | Type | Obligations |
|---|---|---|
| Physical identity | `device.PhysicalDevice` | Stable ID from a protocol-exposed persistent identifier via `device.StableID(protocol, persistentID, host)`. No persistent ID ⇒ endpoint-derived (provisional) ID, kept distinguishable, never merged on host/name/model. Display name is presentational only. |
| Capabilities | `device.EndpointCapability` | One entry per protocol+kind. `Verified=true` only after runtime identification (device-info read, handshake). Endpoint changes downgrade `Verified` (MergeObserved follows the new observation exactly). |
| Discovery | `device.DiscoverySource` | Produce observations; registration/reconciliation is `devicesvc`'s job, not the source's. A source must never open sessions. Sources that cannot runtime-identify an endpoint leave `Verified=false` (e.g. Android TV ADB mDNS is provisional). |
| Remote session | `remote.Session` | `DeviceID()` immutable and equal to the registered ID; `Send` honours exactly the advertised `Caps.Commands` (or coarse flags when no enumeration exists — newer adapters enumerate); unsupported ⇒ `ErrUnsupported`, never a fallback to another protocol/session. |
| Connector | `remote.Connector` / `devicesvc.RemoteConnector` | Registered by endpoint protocol in the composition root only (`cmd/castui`). Missing protocol ⇒ explicit `ErrUnsupported`. Verify the endpoint answers as the registered device when a persistent ID exists (wrong-device guard, cf. Roku serial check). A connector whose discovery is unverified may also implement `remote.EndpointVerifier`: `devicesvc.VerifyRemote`/`OpenRemote` runs that explicit handshake (never discovery) and marks only the verified capability, releasing any temporary connection without disturbing an active session. |
| Pairing | `remote.Pairer` / `remote.InputPairer` (optional) | Explicit per-protocol contract. Never assume one flow fits all. `Pairer` covers no-input approval (LG); `InputPairer` declares adapter-specific fields (`PairField`) so the generic TUI form and `devicesvc.PairRemoteWithInput` collect inputs without manufacturer conditionals. Secret fields are transient/masked and never logged or persisted. Credentials (tokens/client-keys) live behind `remote.CredentialProvider` keyed by (physical ID, protocol) — **never** in `state.json` (opaque non-secret `adapter_settings` only). `internal/remote/credential` ships ephemeral `Memory` (tests only), the injectable `Persistent`/`Backend` boundary, a Linux desktop Secret Service backend (`secret_service_linux.go`) and an explicit Android-unavailable backend (`platform_android.go`); unsupported platforms fail closed. No plaintext file or memory fallback (docs/BLOCKERS.md §2). |
| Streaming | `streaming.Session` / `streaming.Service` | Playback is selected by an advertised streaming endpoint protocol; no fallback to another protocol. Sessions and media server remain tab-owned and independent of remote-control sessions. |

### 1.1 Playback transports

`internal/streaming` owns the protocol-neutral `Media`, `State`, `Event`,
capability and session contract. `cmd/castui` registers the production
connectors; `internal/tui` consumes that contract without importing a concrete
transport. Historical `cast.Media`, `cast.State` and `cast.Event` remain
aliases for source compatibility.

| Transport | Discovery / playback | Capability and lifecycle notes |
|---|---|---|
| Google Cast | Existing mDNS + Cast v2 session | Existing `cast.Session` remains the sender implementation; loading and status events preserve Cast semantics. |
| Roku | Existing Roku discovery + Media Assistant (`782875`), with PlayOnRoku fallback | Playback remains implemented in `roku.Session`; ECP remote control is a separate capability/session. The shared streaming interface does not replace Roku's media-delivery mechanism. |
| UPnP AV / DLNA | IPv4 SSDP `MediaRenderer:1`, description URLs, `ConnectionManager:GetProtocolInfo`, `AVTransport` SOAP | Sink MIME matching, DIDL-Lite, `SetAVTransportURI` → `Play`, controls and polling are implemented. `STOPPED` is not treated as natural completion; queue auto-advance is not advertised. Hardware qualification from CastUI is pending. |

For a selected LG target, `--list-lg-stream --lg-ipv4 <address>` checks the
existing UPnP MediaRenderer path and filters SSDP replies to that address before
fetching descriptions. If DLNA is absent, it checks Google Cast directly at the
same address. `--lg-stream --lg-ipv4 <address>` opens the normal Files/Cast TUI;
it defers the receiver connection until the user chooses Play Now. This
targeted source path is not itself physical playback qualification.

The Samsung N5200 report is earlier independent hardware evidence, not a
CastUI playback result. The implementation uses generic renderer descriptors;
it does not special-case Samsung, model names, or service URLs.

## 2. Capability semantics (Phase VI + Mission 3 Phase A)

Capability usability has three layers — conflating them produces lying UI:

| Layer | Meaning | Source |
|---|---|---|
| **Supported** | The protocol/session can ever honour the command. | `remote.Caps` (authoritative `Commands` set when non-empty, else coarse flags) |
| **Usable now** | A live session exists and is not closed/errored. Caps of a dead session describe nothing. | `remote.Session.State()`; enforced at dispatch by `devicesvc.SendRemote` and at render by the TUI's live-session revalidation |
| **Enabled now** | Usable **and** applicable state conditions hold (e.g. Play vs Pause). | Consumer (TUI) from the target device's own state, re-checked at dispatch |

- Unknown (no session / no caps known) renders **disabled**, never
  permissive. Authentication-required is distinct from unsupported: the
  remedy is `PairRemote` + retry, not a different protocol.
- `remote.Caps.Commands`, when non-empty, is authoritative; coarse group
  flags are a summary and `Supported()` ignores them in that case.
- An adapter must advertise **exactly** what `Send` honours. Deriving
  `Commands` from the adapter's own command-mapping table (as
  `rokuadapter` does) is the required pattern.
- Unknown/unavailable must surface as disabled UI, never a permissive
  default. Player-state-dependent commands (play vs pause) are resolved
  by the TUI from the **target device's own** tab state and then
  caps-checked before dispatch.
- Capabilities invalidate on endpoint change, session close/replacement,
  device removal/expiry (`devicesvc.Remove`/`ExpireOlderThan`, which also
  run credential cleanup), pairing changes, and player-state changes.
  The TUI's stored `remoteCaps` is a presentation cache, revalidated
  against the live session on every enablement decision.
- Endpoint verification is monotonic within an endpoint (a weaker
  re-observation never downgrades verified trust) but re-verifies on
  endpoint change. See `MergeObserved`.

## 3. Manufacturer support matrix

| Manufacturer | Protocol | Transport | Pairing/auth | Remote | Streaming | Status |
|---|---|---|---|---|---|---|
| Roku | ECP | HTTP 8060 | none | **implemented** (`rokuadapter`): nav$HOME/info, volume/mute, Play/Pause/Rev/Fwd, PowerOn/PowerOff, digit (`Lit_<d>`), text (`Lit_*` per rune), app launch (`/launch/<id>`) with app enumeration (`/query/apps` via `remote.AppLister` + `devicesvc.RemoteApps`). Invalid digit/text/app arguments fail closed with `ErrInvalid` before any HTTP. Generic TUI surfaces: `t` text mode, `l` app picker, `0-9` digit dispatch (all caps-gated, none Roku-named in presentation code). | Media Assistant channel (`roku.Session`), with existing PlayOnRoku fallback | Existing user-confirmed multimedia playback is preserved; session tests pass. PowerOff may be ignored by some TV models. |
| Google / Android TV | Cast (streaming) + ADB (remote) | Cast 8009; ADB TCP 5555 or wireless debugging (`_adb-tls-connect._tcp` mDNS) | Cast: none. ADB: on-screen authorization of workstation key in the adb server's key store; wireless-debugging pairing via `remote.InputPairer` (transient code + optional pairing port; generic TUI form `b`/auto on auth error) | **implemented source (`androidtvadapter`)**: injectable ADB process boundary (`internal/adb`), `Connect` verifies shell/authorization, keyevent map (nav$HOME/menu/info/volume/channel/transport/power/power-off), `input text`, digit keys; caps derived from map. Pairing kept separate (`InputPairer`→`PairWithCode`, transient/masked code; validates before spawning adb; errors never echo input). `EndpointVerifier` + `devicesvc.VerifyRemote` explicitly verifies mDNS-discovered ADB endpoints on open; mDNS observation is provisional (`Verified=false`). Launch-app unsupported honestly. | Cast implemented via `cast.Session` | Cast: implemented. ADB remote: source implemented (including mDNS discovery), **unverified on hardware**; requires `adb` binary and TV debugging enabled. |
| Google / Android TV (native) | Android TV Remote Protocol v2 (implemented source, hardware-validated protocol path) | TLS remote port 6466; TLS pairing port 6467; mDNS `_androidtvremote2._tcp` (service name/TXT `bt=` MAC; discovery stays unverified) | Legacy path stores RSA-2048 PEM credentials through `remote.CredentialProvider`; optional `ClientIdentityProvider` stages a `crypto.Signer` identity until a verified matching `SecretAck` (not wired by the app); Android remains fail-closed | **implemented (`androidtvremote`)**: varint-framed protobuf v2 handshake/remote_configure/remote_start/ping, feature-derived `Caps.Commands`, navigation$HOME/menu/info, volume/mute, channel, playback, power/power-on/power-off, input, digits, IME text input, app-link launch; optional `SendKeyEvent` long-press semantics; explicit `CapabilityStatus`; `EndpointVerifier` extracts TV cert identity; interactive `PairSessionStarter` | Cast implemented via `cast.Session` | Source tests (mock TLS TV) pass; controlled physical Google TV validation passed pairing/auth/connect, real Secret Service persistence, fresh-process reconnect without pairing, revocation rejection, volume-safe behavior, nav/back/home, IME text and pause/play-pause protocol acceptance, session close/idempotency. Visual/media verification and app-link/long-press hardware checks remain open. |
| LG webOS | SSAP WebSocket (implemented source) | `ws://:3000`, `wss://:3001`; pointer socket isolated and not implemented | On-screen approval ⇒ `client-key` stored via `remote.CredentialProvider`; `Pair` writes key, `Connect` only reads stored key and returns `ErrAuthRequired` if absent; explicit rejection/key mismatch deletes stale material and requires re-pair | **implemented source (`lgadapter`)**: registration handshake, request/response correlation by id, event delivery (handler panic isolated), cancellation, volume up/down/mute/unmute (`setMute` true/false), power-off, launch app + list apps; caps derived from mapping. RFC 6455 client hardened (server-mask rejection, control-frame/UTF-8/close validation, cancellation, close echo). Pointer/navigation/text/digits isolated in `pointer.go`, not advertised. | none planned | Semi-official/community-documented SSAP. **Unverified on hardware**; credential persistence is wired through the shared Linux Secret Service backend (macOS/Windows unavailable; no memory/plaintext fallback). |
| Samsung Tizen remote | Community WebSocket (future) | ws 8001 / wss 8002, `/api/v2/channels/samsung.remote.control` | Pairing token after on-screen approval, resent as query param | **not implemented** | DLNA playback is a separate generic UPnP AVTransport connector, not this remote protocol | **UNVERIFIED** — no official external remote API documented; community implementations only. Any remote adapter ships marked unverified until hardware validation. |

### Command-level capability matrix

This matrix describes CastUI source mappings, not universal support across every
model. Adapter `Caps` remain the runtime authority; physical qualification is
separate from fixture tests.

| Adapter / production source | Implemented in CastUI | Protocol-defined but not mapped | Device-dependent behavior | Physical qualification |
|---|---|---|---|---|
| Roku ECP (`internal/remote/rokuadapter/adapter.go`) | Navigation, home/back/info, volume/mute, play/pause/rewind/fast-forward, power on/off, digits, text and app launch/list | Menu, channel controls, input, stop, previous/next and generic power are not mapped | `PowerOff` may be ignored by some TV models; available apps vary | Fixture coverage; no new device contact in Phase V |
| Android TV ADB (`internal/remote/androidtvadapter/adapter.go`) | Mapped key events, digits and text; caps come from implemented branches | App launch/list and `PowerOn` are not mapped | Requires ADB and user-authorized debugging; endpoint and supported key behavior vary | Source/tests only for this adapter; hardware qualification remains open |
| Android TV Remote v2 (`internal/remote/androidtvremote/session.go`, `proto.go`) | Negotiated navigation, home/back/menu/info, volume/mute, channels, transport, power, input, digits, IME text and app-link | Protocol `VOICE` feature has no CastUI command mapping | Text, app-link and other features are enabled only when the TV negotiates them | Prior controlled protocol validation is documented above; no new pairing or commands in Phase V |
| LG webOS SSAP (`internal/remote/lgadapter/adapter.go`) | Volume up/down, mute/unmute, power-off and app launch/list | Pointer/navigation, text, digits, transport and channel commands are not mapped | Power-off and app availability depend on webOS/model/app state | Fixture coverage only; LG remains unverified on hardware |

LG unmute uses the existing `ssap://audio/setMute` URI with `{"mute":false}`;
the corresponding `true` payload was already implemented for mute. The boolean
contract is also used by
[ConnectSDK `WebOSTVService.setMute(boolean)`](https://github.com/ConnectSDK/Connect-SDK-Android-Core/blob/master/src/com/connectsdk/service/WebOSTVService.java).
Phase V adds a capability-gated UI control and a local protocol fixture, not a
claim of physical-device support.

## 4. Registration checklist for a new adapter

1. Discovery producing `PhysicalDevice` observations (persistent ID,
   endpoints, honest `Verified`), exposed as a `device.DiscoverySource`
   and fed through `devicesvc.RegisterObservation` (provenance +
   freshness stamped centrally). The fan-in (`device.CollectSources`)
   tolerates partial failure; a source that fails must not invalidate
   devices seen by others.
2. `remote.Connector` (+ `Pairer` if the protocol pairs; credential
   store first if it keeps secrets), registered via
   `devicesvc.RegisterConnector(protocol, connector)` — object-based,
   so `PairRemote` can reach pairing-capable connectors. Plain funcs
   register through `New`'s map / `ConnectorFuncFor` (no pairing).
3. Command mapping table; `ErrUnsupported` for the rest; caps derived
   from the table.
4. Register the connector under its endpoint protocol in `cmd/castui`
   only. No TUI, engine or config conditionals on manufacturer names.
5. Document support honestly in the matrix above; unverified stays
   unverified until hardware evidence exists.

## 5. Android TV / Google TV — ADB adapter (implemented source, unverified hardware)

What exists: Cast streaming (`internal/cast`) plus the new
`internal/remote/androidtvadapter` (`"androidtv-adb"`) registered in the
composition root. The adapter is built on the generic contracts without
touching the TUI or streaming:

- **Process boundary**: `internal/adb.Runner` is the narrow injectable
  process seam; production uses `os/exec` against the `adb` binary (explicit
  deployment dependency, documented in the package header). No embedded ADB
  auth/sync protocol was invented.
- **Connection**: `Connect` runs `adb connect host:port` (port 5555 default),
  then probes `getprop ro.serialno` to verify an authorized shell. An
  unauthorized/offline response returns `ErrAuthRequired`/`ErrNotConnected`
  wrapped in the proper `KindError`, never a connected-looking session. When
  a persistent ID exists in the `androidtv-adb` namespace, the serial must
  match (wrong-device guard).
- **Commands**: official Android KeyEvent map (navigation/OK, home/back/menu/
  info, volume/mute, channel up/down, play/pause/play-pause/stop/rewind/fast-
  forward/prev/next, power, power-off=KEYCODE_SLEEP), `CmdDigit` via digit
  keycodes 7..16, `CmdText` via shell-quoted `input text` with spaces encoded
  as `%s`. `Caps.Commands` is derived from the exact mapping + digit/text
  branches; unsupported commands (including `CmdLaunchApp`, `CmdInput`,
  `CmdPowerOn`) return `ErrUnsupported`. Arguments are validated fail-closed
  before any process call.
- **Pairing/credentials**: kept separate from `Connect`. The connector
  implements `remote.InputPairer`: `PairFields` declares the secret pairing
  code and optional pairing port; `PairWithInput` validates both and the URL
  host fail-closed before invoking `PairWithCode` (transient code, masked in
  the TUI, never logged/stored/echoed in errors). `devicesvc.PairRemoteWithInput`
  routes generic inputs; the TUI opens the form via `b` or automatically when
  `OpenRemote` returns `ErrAuthRequired` (Esc cancels; device switch/shutdown
  clears values and cancels the attempt; success reconnects via OpenRemote).
  ADB key material stays in the adb server's own key store, not in CastUI's
  credential provider.
- **Discovery**: `device.AndroidTVDiscovery` (`"androidtv-adb-mdns"`) browses
  only `_adb-tls-connect._tcp` (connection endpoint, not the temporary
  `_adb-tls-pairing._tcp` pairing service) via the existing zeroconf
  dependency. It emits a provisional, unverified remote-only observation
  (`FromAndroidTVDevice`, no invented TXT identity fields; instance name is
  display-only). It never opens a session, and `KindAndroidTV` entries do not
  masquerade as Cast in the legacy streaming path (`newStreamingSession`
  returns an explicit remote-only error). Provenance (`discovery_source` /
  `Device.Source`) follows the real mechanism through registration.
- **Endpoint verification**: because mDNS carries no runtime identity,
  `OpenRemote` (explicit user action) and `devicesvc.VerifyRemote` call the
  connector's `remote.EndpointVerifier` (`adb connect` + `getprop ro.serialno`).
  Only the matching protocol+kind+endpoint capability is marked verified,
  after re-checking the endpoint did not change; the returned serial is stored
  as metadata and checked against a persistent device ID. An
  `ErrAuthRequired` result is still positive protocol identification (marked
  verified, propagates the auth error so generic pairing opens); all other
  errors leave the endpoint unverified. The temporary connection is released
  only if no active session owns that endpoint; ADB connection lifecycle
  operations are serialized and refcounted so verification cannot disconnect
  a live session. Verification does **not** re-key a provisional record to a
  persistent ID yet (identity reconciliation remains open).
- **Lifecycle**: `Close` marks the session disconnected, refuses further
  commands, and releases the adb TCP connection (`adb disconnect`) by default
  once the last session on that endpoint closes (configurable); it never
  touches Cast streaming. Context cancellation propagates through
  `exec.CommandContext`.
- **Remaining**: no app launch/enumeration mapping (no evidence-backed
  package/intent table), classic ADB on-screen RSA authorization versus
  wireless-debugging code pairing is not distinguished by the generic auth
  error (the pairing form currently requires a code), provisional Android TV
  identity is not promoted on serial verification, and **no hardware
  validation**.

## 6. Roku text / digit / app launch (implemented this batch)

- Transport is documented ECP (`docs/MANUFACTURER_RESEARCH.md` §1):
  `Lit_<char>` keypresses for on-screen-keyboard text, `/launch/<id>`
  for apps, `/query/apps` for enumeration. Nothing beyond that was
  invented: `keydown`/`keyup`/`keysequence` are not used.
- `roku.Client.KeypressLiteral` types one `Lit_` keypress per rune and
  checks the context between runes. It is the raw primitive (no
  allowlist); the adapter owns validation: exactly-one-digit for
  `CmdDigit`, non-empty printable text for `CmdText`, bounded
  separator-free app ids for `CmdLaunchApp` — all fail closed with
  `remote.ErrInvalid` before HTTP.
- The universal layer gained `remote.App` + `remote.AppLister`;
  `devicesvc.RemoteApps` gates on live session + `CmdLaunchApp` +
  `AppLister` and copies results. `rokuadapter` derives `Caps` from the
  keypress table plus these three argument commands, so advertised ==
  honoured.
- TUI surfaces are generic (`t`/`l`/`0-9` in the remote overlay and
  inline remote, caps-gated, device/generation-matched results); no
  Roku name appears in presentation logic. Sessions without these
  commands explain themselves (notice) and send nothing.
- Samsung external remote control remains UNVERIFIED; no Samsung-specific
  remote adapter was added. The generic DLNA playback connector is independent
  of manufacturer and does not claim model-specific support.

## 7. LG webOS SSAP adapter (implemented source, unverified hardware)

`internal/remote/lgadapter` (`"lg-ssap"`) implements the SSAP foundation on
the generic contracts, registered in `cmd/castui` as a connector object
(so `devicesvc.PairRemote` reaches its `remote.Pairer`):

- **Transport**: `internal/websocket` is a standard-library RFC 6455 client
  (masked text frames, fragmentation, ping/pong/close, TLS verify by default;
  explicit `TLSConfig` for a different trust model). Audit fixes: reject
  masked server frames and non-minimal/64-bit-invalid lengths, enforce
  control-frame FIN/<=125 rules, validate complete text UTF-8, validate/echo
  close frames, reset/close on protocol errors, reject unoffered
  extension/subprotocol headers, and bound reads/writes by ctx deadline or
  cancellation (unblocking stalled reads; failed writes close the stream).
  `lgadapter.Dialer` is injectable for tests/future transports; the default
  dials `ws://host:3000`/`wss://host:3001`.
- **Pairing vs auth**: `Pair` dials, sends the `register` manifest with
  `pairingType: PROMPT` and no key, waits for on-screen approval, extracts
  `client-key`, stores it via `remote.CredentialProvider`, and closes. If no
  provider is wired it fails with `ErrAuthRequired` without dialing (no
  plaintext substitute, no invented key). `Connect` reads stored material
  only, registers with the stored `client-key`, and maps rejection/timeout to
  `ErrAuthRequired`; on an explicit SSAP rejection or a different non-empty
  key returned by the TV it deletes the stale material and returns
  `ErrAuthRequired` without writing/rotating credentials. It never prompts.
  Remote error text is not echoed (untrusted; no material into errors/logs).
  Sessions hold no credential material.
- **Correlation/events/cancellation**: requests carry unique `id`s; one read
  loop dispatches responses/errors to pending waiters (buffered channels)
  and unsolicited non-response messages to the optional `EventHandler`
  without blocking dispatch; a panicking handler is recovered so correlation
  survives. Responses for completed/cancelled IDs are dropped rather than
  treated as events; late subscription/event messages still reach the
  handler. A cancelled/timed-out request removes its pending entry. `Close`
  cancels the loop context, closes the transport (unblocking reads), fails
  pending waiters, and waits for the read goroutine, idempotently.
- **Commands**: only evidence-backed SSAP URIs are mapped: `audio/volumeUp`,
  `audio/volumeDown`, `audio/setMute` (`{"mute":true}` for mute and
  `{"mute":false}` for unmute), `system/turnOff`,
  `system/launcher/launch` (`{"id": arg}`).
  `Apps` implements `remote.AppLister` via `listApps` (community-documented;
  id/title tolerant parse). `Caps.Commands` derives from the map; every
  pointer/navigation/text/digit/transport/channel command returns
  `ErrUnsupported`.
- **Pointer isolation**: `pointer.go` defines `PointerControl` and an explicit
  `UnimplementedPointer` (`ErrPointerUnavailable`). The separate
  networkinput/pointer socket, its permission grant and version-varying
  sendRemoteKey details are NOT implemented and never advertised.
- **Remaining**: macOS/Windows credential backends (Linux Secret Service
  wired), pointer-socket transport, discovery source, hardware validation. LG stays
  marked unverified in the matrix.

## 8. Credential infrastructure (implemented source)

`internal/remote/credential` ships the protocol-agnostic boundary:
`Memory` implements `remote.CredentialProvider` keyed by `(deviceID,
protocol)` (concurrency-safe; absent vs stored-empty distinguished;
`DeleteAllForDevice` for device removal; empty keys rejected;
`CleanupHook` adapts providers to `devicesvc.SetCredentialCleanup`, returns
a generic error if deletion fails, and lets the service log that credentials
may remain without exposing backend details. `Persistent.DeleteAllForDevice`
attempts every matching account before returning a generic failure. In the
Phase VII development track, `devicesvc` persists only the affected device ID
in a private journal directory under `config.Dir()/credential-cleanup`; marker
filenames are SHA-256 digests, files are mode `0600`, and directories are
`0700`. Writes use a synced temporary file plus atomic rename and directory
syncs. Startup recovery runs before discovery registration; the marker remains
until cleanup succeeds, and same-ID registration stays blocked meanwhile.
Explicit TUI forget preserves configuration if it cannot commit the marker
and reports pending cleanup without backend details. The journal stores no
credential bytes, private keys or pairing secrets and is not an Android secure
storage backend. `cmd/castui` still wires `Persistent` over
`credential.PlatformBackend()` (Linux Secret Service on Linux;
`ErrBackendUnavailable` elsewhere), never `Memory` and never a plaintext
fallback.
Pairing writes/rotates, connection authentication reads, live sessions never
own the provider.

`Persistent` (same package) adds the persistent-provider integration boundary:
an injectable `Backend` (`Get/Put/Delete/List`) represents OS-protected
storage (Secret Service/KWallet, macOS Keychain, Windows Credential Manager,
or an explicitly chosen encrypted store). Account keys are reversible opaque
base64 length-prefixed `(deviceID, protocol)` names; operations are
serialized; `DeleteAllForDevice` enumerates only decodable matching accounts;
backend errors map to generic `ErrBackendFailed`/`ErrBackendUnavailable`
without echoing platform text or secrets. `NewPersistent(nil)` fails
explicitly and there is **no fallback to Memory or plaintext disk**. Wiring
the Linux backend is wired in `cmd/castui` via `PlatformBackend()`; macOS and
Windows remain unimplemented (docs/BLOCKERS.md §2). Existing token adapters
continue to use `remote.CredentialProvider`; Android TV Remote v2 has an
optional signer-provider path, but the composition root does not wire it.

**Android/Termux assessment:** the upstream `termux-keystore` wrapper delegates
to the separate Termux:API app and exposes `list`, `delete`, `generate`,
`sign` and `verify`; it is not an arbitrary-data encryption API and does not
export a private key or ready-made client certificate. Phase VI adds an
optional `ClientIdentityProvider` contract that keeps the certificate chain
separate from a `crypto.Signer`, restricts RSA TLS schemes, and exposes staged
commit/abort plus per-device deletion. It is compatible with the module's Go
1.24 minimum; it is an abstraction, not a Termux backend. A real integration
still needs public-certificate provisioning, tested signer/TLS behavior,
four-ABI qualification and a supported consent bridge. Termux's standard
signer authorization window is not a per-signature `BiometricPrompt` tied to a
`CryptoObject`. No Android provider or consent UI is wired, so
`PlatformBackend()` continues to fail closed and pairing is not persisted as
plaintext. Local deletion does not claim remote TV revocation. No physical
pairing was performed.

References: [Termux Keystore command](https://github.com/termux/termux-api-package/blob/master/scripts/termux-keystore.in),
[Go `crypto.Signer`](https://pkg.go.dev/crypto#Signer),
[Android Keystore](https://developer.android.com/privacy-and-security/keystore),
and [BiometricPrompt/CryptoObject](https://developer.android.com/identity/sign-in/biometric-auth).


## 9. Android TV Remote Protocol v2 adapter (`internal/remote/androidtvremote`)

Implemented on the generic contracts and registered in `cmd/castui`
alongside ADB/LG. Evidence base: `tronikos/androidtvremote2` and Home
Assistant `androidtv_remote` (mDNS `_androidtvremote2._tcp`, ports
6466/6467, protobuf message field numbers, TV certificate subject
parsing, pairing secret hash, feature bits).

- **Discovery**: `device.AndroidTVRemoteDiscovery` browses
  `_androidtvremote2._tcp` (separate from ADB's `_adb-tls-connect._tcp`)
  with provenance `androidtv-remote-v2-mdns`. TXT `bt=` is advertised
  hardware evidence only; observation stays `Verified=false` until the
  TLS pairing/remote identity is confirmed. No trust is implied by
  discovery.
- **Transport**: TLS on remote port 6466 and pairing port 6467; the legacy
  client path generates/loads an RSA-2048 PEM certificate (`CN` = client name,
  DNS SAN, CA basic constraints), while the optional path accepts a validated
  RSA certificate chain plus `crypto.Signer`; the TV's self-signed certificate
  is accepted without PKI trust, and identity is checked through pairing hash/cert
  subject parsing (`parseTVSubject`, MAC/UUID handled as advertised).
  Framing is varint length + protobuf message with partial/coalesced read
  handling, size bounds and fail-closed corrupt lengths.
- **Pairing**: `StartPair` opens the pairing handshake and returns the
  secret `code` field; `Finish` sends SHA-256 over big-endian client
  modulus/exponent, server modulus/exponent and last two code bytes,
  validates the first hash byte, then `Secret`/`SecretAck`. The legacy
  `remote.CredentialProvider` path stores its PEM material only after
  `SecretAck`; a new signer-based path can be injected through
  `ClientIdentityProvider` and commits its pending identity only after that
  acknowledgement, after verifying the ack payload matches the submitted
  secret. It requires a separate `PairingAuthorizer`, aborts pending identities
  on failure/close, closes the TLS socket promptly on context cancellation and
  keeps pending identities out of normal loads. `devicesvc` tracks both
  interactive and synchronous pairing per device and cancels/drains them before
  removal or expiry cleanup; same-ID registration waits until cleanup succeeds.
  Without a
  configured provider pairing returns an explicit auth/unavailable error (no
  memory/plaintext fallback). Wrong code rejects; stale/corrupt stored
  material is deleted rather than silently reused.
- **Session**: `remote_configure` feature negotiation → client
  `remote_configure` → `remote_set_active` → TV `remote_start` ready.
  Ping requests are answered; remote errors/close are classified.
  `Caps.Commands` is derived exactly from negotiated features:
  navigation/OK, home/back/menu/info, volume/mute, channel up/down,
  transport commands, power/power-on/power-off, input, digits, IME text
  (`RemoteImeBatchEdit`) and app-link launch (`RemoteAppLinkLaunchRequest`).
  Unnegotiated commands return `ErrUnsupported`; `CapabilityStatus`
  explains requires-auth/unsupported. `Send` is a SHORT key event;
  `KeyEventSession` exposes SHORT/LONG_START/LONG_END. Text accepts
  printable text and rejects control characters; app links accept bare
  package ids or URI schemes with normalization. Every operation is
  mutex-serialized; `Close` is idempotent and refuses later sends.
- **TUI**: `v` transport panel lists each transport with verification and
  session state plus per-transport capability summary and explicitly
  unavailable groups; selecting opens only that protocol's session.
  Interactive pairing (`b` or auth error) starts the TV handshake and
  shows the generic masked code form; reconnect after pairing is explicit
  for the same protocol. Manual app-link input is offered when
  `CmdLaunchApp` is advertised but app enumeration is unsupported.
- **Hardware validation (public summary)**: an owner-authorized Google TV
  protocol session exercised discovery, pairing, credential persistence,
  reconnect, revocation, capability negotiation and supported command paths.
  The test did not establish visual UI state or local-media playback/seek.
  Device names, network endpoints, hardware identifiers and detailed
  operational telemetry remain in private engineering records and are not
  included in the publication candidate. ADB remains an independent transport.
- **Credential backend status**: `credential.PlatformBackend()` returns the
  Linux Secret Service backend (via `secret-tool`/`gdbus`) and fails closed
  with `ErrBackendUnavailable` on unsupported platforms or when the service
  is unreachable; `cmd/castui` wires `Persistent` over it. No `Memory` or
  plaintext fallback is wired. Secrets go over stdin/stdout only, are never
  logged, and errors are generic.
