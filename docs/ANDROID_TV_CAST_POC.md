# Android TV Cast integration PoC: investigation status

**Status: hosted-runner qualification pending.** The prior local-only attempt
could not run an AVD, but that does not establish a GitHub-hosted runner
limitation. The opt-in `.github/workflows/android-tv-cast-poc.yml` now carries
out the hosted-runner checks and uploads evidence, including failures. Its
Android TV and real Cast receiver results must be read from the Actions run.

## Starting point and scope

- Repository: `Leonisaurov/castui`
- Starting `main` commit: `b2075a96e17d83647fec10a192c5d280ad832f91`
- Local work branch: `codex/android-tv-cast-poc`
- GitHub open-PR search for this repository returned no results. No separate
  shared coordination board was exposed in the connected tools.
- The previous checkout had no `.github/workflows` files. This branch now has
  one opt-in workflow, triggered by `workflow_dispatch` or pushes to this
  feature branch only.
- The README describes CastUI as a Go sender for Cast v2, Roku, and DLNA. Its
  Cast sender targets the Default Media Receiver app ID `CC1AD845`.

## Evidence collected in this environment

| Check | Result |
| --- | --- |
| `command -v sdkmanager` | no executable found |
| `command -v avdmanager` | no executable found |
| `command -v emulator` | no executable found |
| `/dev/kvm` | absent |
| Go test invocation | `go test ./...` could not start: `/usr/bin/go` returned `Go: Unknown option: test` |
| Emulator boot, system-image inventory, TV profile inventory | not run |
| mDNS, TCP 8009, Cast v2 handshake, Default Media Receiver | not run |
| Host-to-guest HTTP media reachability and playback | not run |

The first four environment checks are direct observations. They establish that
this Cloud computer cannot run the requested KVM-backed AVD. They do **not**
establish whether GitHub-hosted Ubuntu currently offers a suitable TV image or
whether such an image contains a functional Cast receiver.

## Test coverage and hosted workflow

`internal/cast` has unit tests for matching/resolving devices, Cast message
framing, and synthetic `MEDIA_STATUS` state updates. Those unit tests are not
receiver evidence. The new opt-in `TestAndroidTVAVDReceiverPlayback` is a real
receiver test: it connects through a forwarded TCP 8009 endpoint, asks CastUI's
sender to launch `CC1AD845`, serves a generated WAV from the runner through the
emulator NAT alias, and checks LOAD/status/pause/resume/seek/stop. It skips in
ordinary test runs unless `CAST_AVD_ENDPOINT` is set.

The workflow uses `actions/setup-go` with `go.mod`, records `command -v go`,
`go version`, and `go env`, checks KVM permissions and acceleration, inventories
SDK packages and AVD profiles, then boots an Android TV x86_64 AVD headlessly.
It separately captures guest/host TCP 8009 and CastUI mDNS discovery; a booted
TV AVD does not count as Cast support. SDK/profile selection and exact run
evidence will be recorded below after the hosted run completes.

## Qualification handoff

Use a separately labeled simulated contract test in ordinary CI for deterministic
sender behavior. Keep its output explicit that its receiver is simulated. For
genuine qualification, use a physical Android TV or Chromecast on an isolated
LAN: verify mDNS and TCP 8009, establish Cast v2, launch `CC1AD845`, serve the
synthetic clip from a host address the receiver can reach, and verify playback,
status, pause/resume, seek, and stop. Capture CastUI debug logs and receiver
logs. Emulation or mocks alone cannot establish physical-device compatibility.

## Hosted-runner evidence

The branch-scoped workflow now has independent `android-tv` and `go-tests`
jobs. The Android gate requires a selected `android-tv` or `google-tv`
x86_64 SDK image, successful ADB boot, and the guest features
`android.hardware.type.television`, `android.software.leanback`, and
`android.software.leanback_only`. `ro.build.characteristics` is recorded as
diagnostic evidence and does not qualify or disqualify a TV image. The receiver
probes capture package/service inventories, guest TCP 8009, the ADB-forwarded
host port, and CastUI mDNS discovery. If TCP 8009 is open, the opt-in real test
is enabled with `CAST_AVD_ENDPOINT` and attempts Cast v2 session setup,
`CC1AD845` launch, synthetic WAV playback, pause/resume, seek, and stop. Receiver
probe failures fail the qualification job; the independent Go job still runs.

The existing `actions/checkout`, `actions/setup-go`, `actions/setup-java`, and
`actions/upload-artifact` references remain pinned to full commit SHAs.

### Run 52844673133

[GitHub Actions run 52844673133](https://github.com/Leonisaurov/castui/actions/runs/52844673133)
used `system-images;android-36;google-tv;x86_64` and profile `tv_1080p`.
KVM version 12 was installed and usable. AVD creation succeeded, but ADB did
not attach within 90 seconds. Receiver tests were skipped and the workflow
uploaded diagnostics. The independent Go job executed and found the two known
TUI failures documented below.

### Run 52845533227

[GitHub Actions run 52845533227](https://github.com/Leonisaurov/castui/actions/runs/52845533227)
selected `system-images;android-36;android-tv;x86_64`. KVM version 12 was
usable, but ADB again did not attach within 90 seconds. Its Google TV image
comparison was initially not attempted because the inventory parser did not
extract that package ID. Receiver checks were skipped.

### Run 52846336037

[GitHub Actions run 52846336037](https://github.com/Leonisaurov/castui/actions/runs/52846336037)
selected `system-images;android-36;android-tv;x86_64`, profile `tv_1080p`, and
booted in 46 seconds with KVM version 12. The actual guest reported:

```bash
$ adb shell getprop ro.build.characteristics
emulator

$ adb shell pm list features
feature:android.hardware.type.television
feature:android.software.leanback
feature:android.software.leanback_only
```

The strict TV image and feature gate passed despite the diagnostic
`ro.build.characteristics` value `emulator`. The API 36 Google TV alternative
`system-images;android-36;google-tv;x86_64` also installed and booted in the
focused comparison. The receiver inspection reached the guest TCP probe, which
returned a nonzero status; the step then stopped because GitHub's Bash
implicitly enables `errexit`. Host forwarding, CastUI mDNS discovery, Cast v2,
and media playback were not reached in this attempt.

### Run 52847170365

[GitHub Actions run 52847170365](https://github.com/Leonisaurov/castui/actions/runs/52847170365)
again hit the intermittent 90-second ADB attach timeout on the Android TV
primary. Its Google TV API 36 comparison completed successfully: the image
installed, the AVD booted, and the actual guest TCP 8009 probe returned exit
status 1. The guest advertises the Cast receiver feature and contains both
Google Play services and Android Media Shell, but no process was listening on
TCP 8009. Because the primary AVD did not boot, mDNS discovery and the Cast
v2/playback test were not run in this attempt. The uploaded artifact includes
the Google TV screenshot and package/service inventories.

The relevant real guest output was:

```bash
$ adb -s emulator-5556 shell pm list features
feature:android.hardware.type.television
feature:android.software.leanback
feature:android.software.leanback_only
feature:com.google.android.software.cast_receiver

$ adb -s emulator-5556 shell pm list packages -f
package:/product/priv-app/PrebuiltGmsCorePano/PrebuiltGmsCorePano.apk=com.google.android.gms
package:/product/priv-app/AndroidMediaShell/AndroidMediaShell.apk=com.google.android.apps.mediashell

$ adb -s emulator-5556 shell toybox nc -z -w 3 127.0.0.1 8009
exit status: 1
```

The API 36 Android TV AVD is therefore proven bootable and TV-qualified, and
the API 36 Google TV AVD is also proven bootable and TV-qualified. The Google
TV image declares a Cast receiver feature and contains the Cast-related Google
packages, but the actual receiver endpoint is unavailable on TCP 8009. The
Android TV image's guest TCP probe also returned nonzero. No positive Cast
handshake, Default Media Receiver launch, or playback result has been observed.
The current workflow runs receiver probes independently of shell `errexit`,
captures receiver package/process diagnostics and emulator screenshots, and
allows 150 seconds for the intermittent primary ADB attach.

### Run 52848517273

[GitHub Actions run 52848517273](https://github.com/Leonisaurov/castui/actions/runs/52848517273)
used the Android TV API 36 x86_64 image with `tv_1080p`, KVM version 12,
and a 38-second boot. The Google TV API 36 comparison also booted. Both
images reported the TV, Leanback, Leanback-only, and Cast receiver features;
both included `com.google.android.gms` and `com.google.android.apps.mediashell`.
However, the Android TV guest TCP 8009 check returned exit 1. The local ADB
forward socket accepted a connection (exit 0), but that does not establish a
guest listener. CastUI mDNS discovery completed with exit 0 and found no `[cast]`
row. The real Cast session/playback test was skipped because there was no
qualified guest TCP 8009 endpoint.

```bash
$ adb shell getprop ro.build.characteristics
emulator

$ adb shell pm list features
feature:android.hardware.type.television
feature:android.software.leanback
feature:android.software.leanback_only
feature:com.google.android.software.cast_receiver

$ adb shell toybox nc -z -w 3 127.0.0.1 8009
exit status: 1

$ adb forward tcp:18009 tcp:8009
18009

$ timeout 5 bash -c '</dev/tcp/127.0.0.1/18009'
exit status: 0

$ timeout 25 go run ./cmd/castui --list-devices > "$RUNNER_TEMP/castui-evidence/castui-discovery.txt" 2>&1
exit status: 0; no [cast] discovery row

$ go test ./internal/cast -run '^TestAndroidTVAVDReceiverPlayback$' -count=1 -v
NOT TESTED: TCP 8009 guest endpoint was unavailable
```

The Android TV screenshot, Google TV screenshot, and full probe/package/service
artifacts are attached to the run. The API 36 TV image boot gate and Google TV
comparison both pass; receiver service availability/discovery does not.

### Run 52849482649 (final documented revision)

[GitHub Actions run 52849482649](https://github.com/Leonisaurov/castui/actions/runs/52849482649)
used the workflow and documentation at the current feature-branch revision.
KVM version 12 was usable; Android TV API 36 booted in 40 seconds and Google
TV API 36 also booted. The guest TCP 8009 probe again returned exit 1, while
the ADB-forward local listener test returned exit 0. CastUI mDNS discovery
reached its 25-second timeout (exit 124), and the real Cast v2/playback test
was `NOT TESTED` because no guest receiver endpoint was available. The
independent Go job again failed only on the two known TUI tests. Its emulator
artifact contains screenshots for both TV images.

```bash
$ adb shell getprop ro.build.characteristics
emulator

$ adb shell toybox nc -z -w 3 127.0.0.1 8009
exit status: 1

$ timeout 25 go run ./cmd/castui --list-devices > "$RUNNER_TEMP/castui-evidence/castui-discovery.txt" 2>&1
exit status: 124

$ go test ./...
--- FAIL: TestTabBarNeverOverflows
--- FAIL: TestMainSeekGeometryWithinFrame
FAIL	github.com/leonisauro/castui/internal/tui
```

### Go test results

The independent hosted command was `go test ./...`. Both the Cast unit package
and other listed packages passed; the full command failed only in `internal/tui`
with the previously known unrelated cases:

```bash
$ go test ./...
--- FAIL: TestTabBarNeverOverflows
    multitab_test.go:441: n=10 active=5 width=20: no truncation marker: "6 HabitaciónTest ●"
--- FAIL: TestMainSeekGeometryWithinFrame
    redesign_test.go:458: size 40x16 ascii=false: line too wide (45): "castui  Cast · CastTestReceiverA  ● conectado"
FAIL	github.com/leonisauro/castui/internal/tui
```

These two failures are recorded and were not modified. The receiver test is
opt-in in ordinary Go test runs; on hosted runs it is enabled only when the
receiver endpoint is qualified. In runs without an open TCP 8009 endpoint, the
Cast v2/launch/playback test is explicitly `NOT TESTED`.

### Gate summary at run 52849482649

| Gate | Result | Evidence |
| --- | --- | --- |
| Hosted KVM | PASS | KVM version 12 usable |
| API 36 Android TV image boot and TV features | PASS | 40-second boot; all required TV/Leanback features in run 52849482649 |
| API 36 Google TV image boot and TV features | PASS | Google TV comparison booted and reported required TV features in run 52849482649 |
| Cast receiver feature and packages | PASS (present) | Cast receiver feature, Google Play services, and Android Media Shell are present |
| Android TV guest TCP 8009 | FAIL | `adb shell toybox nc -z -w 3 127.0.0.1 8009` returned exit status 1 |
| Google TV guest TCP 8009 | FAIL | Comparison guest probe returned exit status 1 in run 52847170365 |
| Host-forwarded TCP 8009 | FAIL as receiver endpoint | Local ADB forward socket test exited 0, while the guest port exited 1; the forwarded socket alone is not receiver evidence |
| CastUI mDNS discovery | FAIL | No `[cast]` row in run 52848517273; command timed out with exit 124 in run 52849482649 |
| Cast v2 handshake and `CC1AD845` launch | NOT TESTED | No qualified guest TCP 8009 endpoint |
| Media load/playback/pause/resume/seek/stop | NOT TESTED | No qualified guest TCP 8009 endpoint |
| `go test ./...` | FAIL | Only `TestTabBarNeverOverflows` and `TestMainSeekGeometryWithinFrame` failed |

The evidence identifies the current blocker: these Google TV and Android TV API
36 images boot and include a Cast receiver feature, Google Play services, and
Android Media Shell, but they do not expose a receiver on TCP 8009 in this
hosted AVD setup. CastUI discovery found no receiver row once and timed out in
a later run. Because the actual endpoint never qualified, no handshake or media
playback result is claimed.

The branch remains isolated at `codex/android-tv-cast-poc`; no merge,
release, or unrelated product/TUI change was made. The actions run artifacts
retain SDK inventories, AVD and emulator logs, properties, features, package
and service inventories, probe outputs, Go output, and screenshots where boot
completed.
