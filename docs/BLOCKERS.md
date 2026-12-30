# CastUI — Remaining blockers reassessed

Classification of every open objective after the Roku text/app/digit
batch. Each item is one of:

- **Real product decision** — needs an owner choice; a concrete
  recommendation is given with consequences.
- **Session restriction** — this mission prohibits the operation
  (no tests/builds/execution/network/hardware/dependency changes);
  the work itself is already done or fully specified.
- **Completed independently** — no longer a blocker (listed so the
  history is auditable, not repeated as open work).

## 1. Discovery TTL policy — REAL PRODUCT DECISION

Mechanism is complete: `devicesvc.ExpireEndpointsOlderThan(cutoff)`
drops stale per-protocol endpoints (closing affected remote sessions)
and `ExpireOlderThan(cutoff)` removes stale device records. No
production caller imposes a cutoff, deliberately.

**Recommendation:** run endpoint expiry on every completed scan with a
cutoff of the scan's own start (i.e. "not seen in the last scan"), and
record expiry with full-record removal at 30 days. Consequences:
devices that disappear from the LAN stop advertising dead endpoints
immediately (honest UI, no phantom remote buttons), while identity
records survive a month of absence (pinned `LastDeviceID` and config
pins stay meaningful). The risk is a TV on a flaky subnet briefly
losing its endpoint — mitigated because identity persists and the next
scan re-registers. Alternative (no expiry ever) keeps stale endpoints
forever, which is the defect the mechanism was built to remove.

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

**Remaining:** macOS Keychain and Windows Credential Manager backends are
unimplemented (`platform_other.go` fails closed); KWallet is usable only if
it provides the freedesktop Secret Service API. On hosts without Secret
Service, pairing-capable transports report explicit unavailable/auth state.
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

## 7. Runtime validation — SESSION RESTRICTION

No tests, builds, executions, benchmarks, profiling or race detection
were run in this mission (unchanged restriction). All new code is
statically traced only; see `docs/PROGRESS.md` for the exact
verification status. The first authorized validation phase should run:
`go vet ./...`, `go test ./...` (new/updated: `internal/roku` literal test,
`internal/remote/rokuadapter`, `internal/devicesvc` apps gating + pairing
routing, `internal/tui` remote text/apps + pairing form, `internal/websocket`
protocol tests, `internal/remote/credential` persistent provider,
`internal/remote/androidtvadapter` InputPairer + VerifyEndpoint connection
sharing, `internal/device` Android TV discovery, `internal/devicesvc`
VerifyRemote routing, `internal/remote/lgadapter` key-invalidation), then
hardware checks per adapter.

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
