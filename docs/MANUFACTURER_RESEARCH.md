# Manufacturer remote-control API research (preparation for future adapter phases)

Evidence-based summary gathered for this architecture phase. Hardware
qualification is reported separately in the engineering checkpoint.
"Official" = manufacturer developer documentation; "community" =
third-party libraries/projects.

## 1. Roku — ECP (official, implemented today)

- **Source:** Roku Developer, *External Control Protocol (ECP)* —
  https://developer.roku.com/dev/docs/external-control-api
- **Transport:** HTTP on port 8060, LAN only. No pairing/authentication.
- **Key endpoints:** `GET /query/device-info` (UDN, serial, model),
  `/query/apps`, `/query/active-app`, `/query/media-player`;
  `POST /keypress/<Key>` (+ `keydown`/`keyup`), `/launch/<id>`,
  `/input/<id>`. Key names: Home, Back, Up/Down/Left/Right, Select,
  Play, Rev, Fwd, InstantReplay, Info, Search, Enter, Backspace,
  VolumeUp/Down/Mute, PowerOn/Off, InputHDMI1–4, InputAV1, InputTuner;
  `Lit_<char>` for on-screen keyboard text (`keypress`/`keysequence`).
- **Status in CastUI:** official + implemented (`internal/roku`,
  `internal/remote/rokuadapter`): navigation, home/back/info, volume,
  Play/Pause/Rev/Fwd, PowerOn/PowerOff, digits, text, app launch and app
  enumeration. Runtime-verified only in a future authorized validation phase.
- **Limitations:** same subnet expectations; `PowerOff` may be ignored
  by some TV models; standby devices may stop answering SSDP (CastUI
  already sweeps ECP as fallback).

## 2. Android TV / Google TV — ADB (official debugging surface)

- **Sources:** Android Developers, *Android Debug Bridge* —
  https://developer.android.com/tools/adb ; Google Cast docs,
  *Android TV with Google Cast* —
  https://developers.google.com/cast/docs/android_tv_receiver/debugging
- **Transport:** ADB over TCP/IP. Retail TVs do **not** listen by
  default: USB debugging must be enabled in Developer options (often
  also a separate "Network debugging" switch); newer Android 11+
  devices use *Wireless debugging* with QR/pairing-code (pairing and
  connection ports differ and are temporary). Classic path: enable USB
  debugging, authorize the workstation's RSA key on the TV screen
  ("Always allow from this computer"), then `adb tcpip 5555` or direct
  network debugging on TVs that expose it. Port 5555 is common.
- **Commands:** `adb shell input keyevent <code>` (DPAD_UP=19,
  DPAD_DOWN=20, DPAD_LEFT=21, DPAD_RIGHT=22, DPAD_CENTER=23, BACK=4,
  HOME=3, VOLUME_UP=24, VOLUME_DOWN=25, VOLUME_MUTE=164,
  CHANNEL_UP=166, CHANNEL_DOWN=167, KEYCODE_0..9=7..16, MEDIA_PLAY=126,
  MEDIA_PAUSE=127, MEDIA_PLAY_PAUSE=85, MEDIA_STOP=86,
  SLEEP/WAKEUP…); `am start`/launch intents for apps; `input text` for
  text fields. An embedded ADB client in Go (rather than shelling out)
  is a design decision for that phase.
- **Authentication/pairing:** on-screen authorization of the workstation
  key; wireless-debugging pairing code on newer models. Authorization
  persists until revoked on the TV.
- **Limitations:** manufacturer variance (switches hidden/renamed,
  Fire TV uses "ADB debugging"); port changes across reboots when
  toggled; requires user action on the TV itself. This is a *developer*
  surface, not a consumer remote API — acceptable, but must be
  documented as such.
- **Status in CastUI:** source implemented in `internal/adb` +
  `internal/remote/androidtvadapter` (ADB CLI subprocess boundary; keyevent/
  text/digit mapping, generic `InputPairer`/`PairWithCode` separate,
  `_adb-tls-connect._tcp` mDNS discovery as provisional remote-only
  observations, explicit `EndpointVerifier` handshake on OpenRemote/VerifyRemote;
  no app launch). **Unverified on hardware**; requires `adb` binary and TV
  debugging enabled.
- **Cast coexistence:** Android TV is also a Cast receiver — the
  canonical two-capability physical device in the new model.

## 3. LG webOS — SSAP + pointer socket (semi-official; pairing)

- **Sources:** LG webOS TV Developer (webOSTV.js/Luna are *on-TV app*
  APIs, not a remote-control consumer API) —
  https://webostv.developer.lge.com/ ; the external-control surface is
  the **SSAP (Second Screen) WebSocket**: plain `ws://<tv>:3000`,
  TLS `wss://<tv>:3001` (community-documented; LG's own remote apps use
  it), plus targeted SSDP discovery for
  `urn:lge-com:service:webos-second-screen:1`; the device description is a
  separate metadata source and does not by itself establish an SSAP endpoint.
- **Pairing:** first registration shows an on-screen approval prompt;
  the TV returns a `client-key` to persist and resend. Navigation keys
  go over a separate **pointer input socket**
  (`networkinput`/pointer WebSocket) granted by the
  `CONTROL_MOUSE_AND_KEYBOARD` permission in the registration manifest;
  direct SSAP `sendRemoteKey` URIs vary by webOS version. Volume,
  power-off (power-on needs Wake-on-LAN + stored MAC), app launch via
  SSAP URIs (`audio/volumeUp`, `system/turnOff`, `system/launcher/
  launch`, …).
- **Capability shape:** Navigation (pointer socket), Volume, Power-off,
  App launch; info via `system.deviceInfo`-style calls (version-varying).
- **Limitations:** TLS certificate pinning expectations vary; client-key
  storage is mandatory (never in the main config file — future
  credential store); protocol details are community-reverse-engineered,
  not in LG's public developer docs. **Requires hardware verification
  before any "supported" claim.**
- **Status in CastUI:** foundation implemented in `internal/websocket` +
  `internal/remote/lgadapter` (Pair writes client-key to credential provider,
  Connect reads stored key only and invalidates rejected/mismatched keys,
  id-correlated requests, events, volume/mute/power-off/app launch/list apps;
  pointer socket isolated in `pointer.go`, not advertised), with bounded
  SSAP-specific SSDP discovery in `internal/device/discover_lg.go`. Discovery
  creates an unverified remote-only capability and does not infer a model or
  prove connectivity. Persistent credential backend and hardware validation
  remain open. Keep marked unverified.

## 4. Samsung Tizen — no official external remote API documented

- **Official sources checked:** Samsung Developer Tizen TV docs —
  `TVInputDevice` API and *Remote Control* guide
  (https://developer.samsung.com/smarttv/develop/guides/user-interaction/remote-control.html).
  These describe how an **app running on the TV** receives physical
  remote keys (`tizen.tvinputdevice`, privilege
  `http://tizen.org/privilege/tv.inputdevice`; mandatory keys
  ArrowLeft/Up/Right/Down, Enter, Back; registerable extras such as
  VolumeUp/Down, ChannelUp/Down, MediaPlayPause, ColorF0Red…). They are
  **not** an external-control API and cannot drive a TV from a PC.
- **Community implementations (de facto standard, unofficial):**
  WebSocket remote on ports **8001 (ws)** / **8002 (wss)**
  (`/api/v2/channels/samsung.remote.control`), JSON messages
  `ms.channel.connect` → pairing token issued after on-screen approval
  (persist and resend as `?name=…&token=…`); key events
  `ms.remote.control` with `KEY_POWER`, `KEY_VOLUP`, `KEY_VOLDOWN`,
  `KEY_MUTE`, `KEY_UP/DOWN/LEFT/RIGHT`, `KEY_ENTER`, `KEY_RETURN`,
  `KEY_HOME`, `KEY_MENU`, digits `KEY_0..9`, channel/media keys.
  REST `/api/v2/` for device info and installed apps. Reference
  implementations: `samsungtvws` (Python, xchwarze), `samsung-tv-api`
  (Go/C# ports). Older/v1 encrypted API and pre-2014 legacy port 55000
  exist for ancient models.
- **Restrictions (community-reported):** same subnet/VLAN only —
  cross-subnet WebSocket connections are refused; newer TVs require
  *Device Connection Manager → Access Notification Settings →
  "First Time Only"* to avoid repeated prompts; token handling is
  mandatory (plaintext 8001 sends no token in some clients — LAN trust
  assumed); behaviour varies by model/year/firmware.
- **Status for CastUI:** **UNVERIFIED — community protocol, no hardware
  available to the project owner.** No Samsung adapter code exists; this
  remains unchanged in the manufacturer-adapter milestone. Any future
  Samsung adapter must ship marked unverified, document the pairing/token
  flow, and be validated by community hardware reports before caps are
  advertised as reliable. Do not claim support from documentation alone.

## 4b. Bluetooth HID (Classic BR/EDR and LE HOGP) — research/decision

- Bluetooth SIG HOGP defines LE HID (GATT service `0x1812`); BR/EDR uses
  the HID Profile. Android TV/Google TV act as HID Host; a controller must
  be HID Device (peripheral), which is an OS-specific privileged role on
  desktop hosts (BlueZ/macOS/Windows differ). Android's own HID Device API
  is Android-side, not a desktop Go API.
- Capabilities are USB HID report descriptors (nav/consumer/media keys);
  app launch, app enumeration and structured LAN identity are absent.
  Bonding is OS-owned; discovery is nearby/bonded state, not trusted LAN
  identity.
- **Decision: architecture-prepare-and-defer, optional backend.** No
  Bluetooth code/dependency now. Future connector would implement
  `remote.Connector`/`remote.Session`; blockers: peripheral-role OS
  backend, adapter hardware, TV report-descriptor matrix, bond-key policy,
  physical validation.

## 4c. HDMI-CEC — deferred future transport

- CEC runs on the physical HDMI bus (logical addresses, CEC 2.0/HDMI
  1.4/2.0); Linux kernel CEC `/dev/cecN` and `libcec`/Pulse-Eight adapters
  are the known userspace paths. The host must be HDMI-connected to the
  TV's CEC bus (or use a USB-CEC adapter); no LAN discovery/identity.
- Candidate commands: CEC user-control keys, power/standby/status,
  volume/mute, active source/input; app launch/text are not CEC. Vendor
  behavior varies.
- **Decision: research only / deferred.** Future optional `cec` connector
  and local-adapter discovery (provisional, adapter-scoped); no cgo or
  hardware dependency now. Blockers: no CEC adapter on dev host, vendor
  matrix, dependency policy, physical validation. See
  `docs/BLUETOOTH_CEC_RESEARCH.md`.

## 5. Cross-cutting notes

- **Pairing/credentials:** LG (client-key), Samsung (token) and Android
  TV (ADB authorization) all need a per-device credential store kept
  separate from `state.json` (0600 file/dir patterns already used there
  are the model). Roku ECP and Cast need none.
- **Power-on:** universally unreliable over IP alone; Wake-on-LAN
  (MAC required) works only when the NIC/firmware allows it. Power-off
  is widely available (Roku ECP, LG SSAP, Samsung WS, ADB `KEYCODE_SLEEP`).
- **Discovery:** mDNS `_googlecast._tcp` (Cast), SSDP (Roku, LG),
  ADB/mDNS `_adb-tls-connect._tcp` (Android TV wireless debugging),
  Samsung via `/api/v2/` probing or mDNS (community). Persistent IDs:
  Roku serial/UDN (have), Cast device ID (have); Android TV/LG/Samsung
  stable-ID strategy is an open question (see architecture.md §10).

## 6. Media-art rendering (Kitty terminal)

- Detection boundary is implemented (`internal/termimage`), env-based.
- Future backends: Kitty Graphics Protocol (APC `G…` escape, needs
  query-based capability confirmation), Sixel (DCS), true-color block
  fallback (implementable unconditionally), Unicode fallback (current
  default behaviour). Artwork extraction (e.g. yt-dlp thumbnails) is a
  playback/media concern to design separately; the renderer must stay
  device-agnostic.

## 7. Bubble Tea v2

See `docs/BUBBLETEA_V2.md` (current: v1.3.10; migration deliberately
deferred — see architecture.md §7).
