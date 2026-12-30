# Bluetooth HID and HDMI-CEC — transport research and decisions

Scope: research-only assessment for future transports. **No Bluetooth or
HDMI-CEC implementation, discovery source, dependency or hardware
dependency was added.** Both paths remain unvalidated on hardware.

## 1. Bluetooth Classic HID (BR/EDR)

### Evidence

- Bluetooth SIG *HID Over GATT Profile (HOGP)* explicitly separates the
  two transports: HOGP adapts USB HID to Bluetooth LE/GATT; for BR/EDR the
  Bluetooth *Human Interface Device Profile* is used
  (https://www.bluetooth.com/specifications/specs/hid-over-gatt-profile-hogp/).
- Classic HID uses L2CAP control + interrupt channels, SDP service
  discovery, USB HID report descriptors, and Bluetooth bonding/SSP. The
  device being controlled (Android TV/Google TV) is the **HID Host**; a
  controller must act as an **HID Device** (peripheral), not as a host.
- Android TV exposes Bluetooth input at the OS level — the platform
  accepts generic Bluetooth HID keyboards/remotes and apps consume D-pad
  key events (https://developer.android.com/training/tv/get-started/controllers).
  Android also exposes HID Device profile APIs for paired hosts
  (`android.bluetooth.BluetoothHidDevice`), confirming the peripheral role
  is an OS-blessed model, but that API is Android-side, not a desktop
  Linux/macOS/Windows API.
- On the CastUI host side, Classic HID Device role is not a portable
  application-level API: Linux/BlueZ is primarily a HID Host through the
  kernel `hidp`/input stack; acting as an HID Device requires a custom
  peripheral stack or kernel/controller support, and macOS/Windows have
  their own incompatible Bluetooth peripheral APIs. Open-source projects
  that emulate Android-TV remotes (e.g. `android-bt-remote`-style apps)
  use the Android HID Device API on an Android phone, not a desktop Go
  process.

### Capability shape

- Inputs are expressed by a USB HID report descriptor (keyboard,
  consumer-control and/or vendor-defined reports), so navigation, media
  keys and volume map reasonably; text entry is keyboard reports; power
  toggles depend on the TV's HID/consumer-control handling.
- App launch, installed-app enumeration and structured device identity
  are **not** part of HID. Bluetooth address/name is low-trust discovery
  evidence; bonding is the authentication step, and bond keys are owned by
  the OS Bluetooth stack.
- Discovery is nearby Bluetooth advertising/bonded-device state, not LAN
  mDNS; "discovered" must stay untrusted and unverified until an explicit
  HID connection + report exchange succeeds. There is no common
  cross-platform pairing API to show the TV code flow inside CastUI.

## 2. Bluetooth LE HID (HOGP)

### Evidence

- Bluetooth SIG HOGP defines HID over GATT for Bluetooth LE: HID Device
  and HID Host roles over GATT (HID service UUID `0x1812`, HID
  information/control/report characteristics; Default operation mode
  mandatory, Hybrid optional). See
  https://www.bluetooth.com/specifications/specs/hid-over-gatt-profile-hogp/.
- Android 4.4+ added HOGP support for low-power peripherals (keyboards,
  mice, joysticks): https://developer.android.com/about/versions/kitkat
  ("New Bluetooth profiles"). Android TV/Google TV therefore can act as a
  HOGP host, subject to TV firmware and its input-device filters.
- A controller must advertise/implement a GATT **peripheral** (HID Device)
  with report characteristics and notifications. Desktop operating
  systems generally do not expose a generic GATT peripheral HID Device API
  to normal applications; BlueZ and platform Bluetooth APIs require
  privileged/D-Bus handling or platform-specific code, and remote
  commissioning still happens in the TV's Bluetooth settings.
- Community reports (e.g. Google TV Bluetooth mouse/HID notes) show
  host-side filtering requires appropriate advertising appearance/device
  class bits in addition to service UUID `0x1812`, so a correct HOGP
  advertisement is more than a service UUID.

### Findings

HOGP offers lower power and is the modern LE path, but the architectural
blockers match Classic HID: needing a Bluetooth adapter in peripheral
role, OS-specific HID/GATT device APIs, TV-side out-of-band bonding UI,
and no portable Go implementation. Report descriptors and TV filtering
vary by model/firmware.

## 3. Decision

**Architecture-prepare-and-defer (optional future backend).**

- No Bluetooth transport is implemented now. CastUI must not claim
  Bluetooth capability or add a Bluetooth dependency.
- The generic contracts can host it later without core/TUI changes:
  a future `bluetooth-hid` connector can implement `remote.Connector`
  and `remote.Session`, map HID usages to the existing `remote.Command`
  set, derive `Caps.Commands` strictly from its report descriptor, and be
  registered like any other protocol. Because HID has no scalable IP
  discovery/pairing model, the user explicitly selects/commissions the
  paired Bluetooth device in OS settings; a future discovery source would
  enumerate already-bonded HID hosts as **provisional** observations and
  only mark verified after a successful HID connection.
- Transport isolation stays intact: Bluetooth is another remote transport
  for the same logical device when hardware identity evidence exists;
  it is never required for streaming or for LAN transports.
- Blockers before implementation: OS-specific HID peripheral/GATT
  backend(s), Bluetooth adapter hardware, TV pairing/report-descriptor
  matrix, a policy for OS bond-key storage (outside CastUI's credential
  store), and physical validation on target TVs. None of these are
  satisfied in this repository.

## 4. HDMI-CEC

### Evidence

- HDMI-CEC is a control bus carried on the HDMI connection, with logical
  addresses and CEC 2.0 (HDMI 1.4/2.0) messages; see Linux kernel CEC
  documentation: https://docs.kernel.org/driver-api/media/cec-core.html
  and https://docs.kernel.org/admin-guide/media/cec.html
- Linux exposes CEC adapters through `/dev/cecN` (SoC-native HDMI CEC
  drivers such as Raspberry Pi, Exynos, amlogic, dw-hdmi, plus USB
  Pulse-Eight adapters). Userspace libraries/tools include `libcec` and
  the kernel `cec-ctl`/`cec-follower` utilities:
  https://github.com/Pulse-Eight/libcec
  https://docs.kernel.org/admin-guide/media/cec.html
- `libcec` controls power/active-source/remote keys/device state on a
  CEC-capable HDMI hardware path (Pulse-Eight USB-CEC adapter or
  SoC-native Linux/Raspberry Pi backend). **The host must be physically
  wired to the same HDMI/CEC bus as the TV**; a desktop with no CEC
  adapter and no HDMI-CEC controller cannot use it.
- CEC supports consumer-facing commands such as standby/power status,
  active source, volume/mute (system audio mode), and user-control
  pressed/released keys; vendor-specific opcodes and behavior vary.
  There is no LAN discovery of TVs over CEC, and physical/logical
  addresses are bus-local, not a network identity.

### Deferred future transport plan

1. **Optional backend, off by default**: an eventual `cec` connector
   wraps `libcec`/Linux CEC adapters (or an injected adapter seam). No
   cgo or hardware dependency enters the core until a user enables it.
2. **Discovery**: a local adapter source enumerates CEC adapters
   (`/dev/cec*` / Pulse-Eight) and CEC logical devices observed on that
   bus; observations are **provisional**, with provenance naming the
   adapter/bus, and are never merged with LAN devices by host/name.
   Identity needs an explicit CEC device/OSD/PAV physical-address mapping
   and user confirmation; CEC alone cannot establish a TV's LAN identity.
3. **Pairing/auth**: no pairing code flow; the explicit user action is
   choosing the CEC adapter/bus and accepting TV input control (some TVs
   require enabling CEC/Anynet+/Simplink/Bravia Sync). OS/device
   permissions replace credential material; nothing secret is stored by
   CastUI.
4. **Capabilities**: map only evidence-backed CEC messages to
   `remote.Command`; derive `Caps.Commands` from the backend's actual
   supported feature set/HDMI vendor matrix and mark the rest
   `ErrUnsupported`. Remote keys (`User Control Pressed`), power
   on/standby, volume/mute, active source and input selection are
   candidate mappings; app launch/text are not CEC capabilities.
5. **Lifecycle/safety**: one CEC session owns the adapter/bus; closing it
   releases the adapter and never touches LAN remote or streaming
   sessions. Power commands are especially hardware-sensitive and must
   be capability-gated and user-initiated.
6. **Blockers**: no CEC adapter/hardware on the development host, no
   cgo/libcec dependency policy, TV vendor matrix, and no physical
   validation. Deferred until those exist; research-only today.
