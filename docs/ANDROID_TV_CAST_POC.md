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

The branch-scoped push at `ce477b6cee644e66730470db92b7a4ce05c66abf`
created run [52824668829](https://github.com/Leonisaurov/castui/actions/runs/52824668829),
which GitHub rejected before creating a job. Local `actionlint` identified and
fixed the invalid job-level `runner.temp` expression in the next commit.

The corrected workflow was tested at
`62f671a3fde19ffbe4ee8c0d3160a1a682cf454e` in run
[52824879684](https://github.com/Leonisaurov/castui/actions/runs/52824879684).
GitHub created job `android-tv` but did not start a runner. Its annotation was:
“The job was not started because recent account payments have failed or your
spending limit needs to be increased. Please check the 'Billing & plans'
section in your settings.” The job ended in 3 seconds; it has no job logs and
no uploaded artifact. This is an account billing/spending-limit blocker, not an
Android SDK, KVM, image, boot, or Cast receiver result.

After fixing AVD profile ID parsing, the current workflow revision
`98168f00dab6abfc8018cd135f36212d93401bb2` was also pushed and triggered run
[52825044284](https://github.com/Leonisaurov/castui/actions/runs/52825044284).
GitHub again did not start its runner for the same billing/spending-limit
reason; it ended in 3 seconds without logs or artifacts. The latest workflow
revision therefore has not yet executed on a runner.

Consequently there is no tested or pinned image/profile, KVM evidence, boot time,
receiver package/service inventory, discovery result, TCP 8009 result, Cast
session result, media result, or Go test result from GitHub Actions. The local
`actionlint` check passed after the workflow fix. The real hosted-runner
feasibility result remains pending a rerun after GitHub permits runner
allocation. The push trigger is limited to this feature branch and relevant
workflow/test files; no changes were made to `main` or repository settings.
