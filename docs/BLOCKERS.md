# CastUI — Remaining blockers reassessed

Classification of every open objective after the Roku text/app/digit
batch. Each item is one of:

- **Real product decision** — needs an owner choice; a concrete
  recommendation is given with consequences.
- **Historical/session-specific restriction** — the original source-only
  phase prohibited tests/builds/execution/network/hardware/dependency changes;
  later task-specific authorization and validation are recorded below.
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
