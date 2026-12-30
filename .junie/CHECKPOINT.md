# Interrupted integration recovery checkpoint

## Recovered repository state

- Repository: local `castui` clone (portable path omitted).
- Branch and initial `HEAD`: `integrate/remote-tui` at
  `b950f77003e8dbeb98f97fd51777bb6d5a5fe6a9` (parents `c9e0d93` and
  `ea14bc4`); `main` (`bc72cb0`) is an ancestor.
- The initial worktree had no staged changes and no pending merge/rebase. It
  contained a modified `README.md`, plus untracked `plan-maestro.md` and
  `docs/DLNA_SAMSUNG_N5200.md`. These artifacts were preserved.
- No surviving project build/test process was identified. No process or
  service was terminated or modified.

## Recovery result

- The application source already matched the qualified integration commit;
  there was no source diff after `b950f77` and no functional code change was
  necessary.
- Preserved the DLNA report as prior manual evidence only; it adds no CastUI
  DLNA implementation. No television, playback, discovery, pairing, or
  hardware command was run in this recovery.
- Corrected stale roadmap/architecture/TUI statements about test failures,
  outstanding branch integration, and the original source-only restriction.
- At the end of that recovery, hardware qualification remained incomplete,
  non-Linux secure credential backends were unavailable, discovery TTL was a
  product decision, and streaming still used a Cast-shaped interface. The
  later native streaming phase below supersedes that limitation and adds DLNA.

## Validation evidence and scope

- Historical integrated-branch evidence at `b950f77`: `go build ./...`,
  `go vet ./...`, `go test ./... -count=1`, and selected race tests for
  `internal/tui`, `internal/devicesvc`, and
  `internal/remote/androidtvremote` passed, as recorded in `docs/tui-audit.md`
  §8 and the integration commit.
- These commands were not rerun in this documentation-only recovery because
  no application source changed. Do not treat the historical evidence as a
  new execution in this session.
- Final documentation diff/check and repository status are recorded in the
  recovery completion summary; no push, main-branch merge, or release was
  performed.

## Native multi-protocol streaming phase (2026-12-27)

- Started from the clean `integrate/remote-tui` checkpoint
  `37ce2f89fa86bf5ff8fd3361a2dea78636434715`; `main` and the independent
  Samsung streaming service were not touched. The implementation and tests are
  finalized in a local commit on `integrate/remote-tui`; the branch was not
  pushed or merged into `main`.
- Added a protocol-neutral streaming session/capability/service layer;
  Cast and Roku production sessions remain intact and are registered by
  protocol. Roku protocol control and PlayOnRoku streaming behavior are preserved.
- Added generic IPv4 SSDP/UPnP AV discovery, UDN-backed identity and retained
  service URLs in the normal physical-device discovery fan-in; added DLNA
  `GetProtocolInfo`, DIDL-Lite, SOAP playback/control/status and bounded
  polling. DLNA `Close` cancels local polling but does not stop playback.
- The common one-file server now chooses the route for the selected playback
  endpoint, serves byte ranges, emits DLNA headers for DLNA tabs, rotates a
  random 128-bit file token and omits that token from logs.
- Focused final tests passed:
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -timeout 80s ./internal/dlna ./internal/tui ./internal/device ./cmd/castui`;
  race tests passed with `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s go test -race -timeout 80s ./internal/dlna ./internal/tui`.
- `timeout --signal=TERM --kill-after=5s 170s tcr -t 150s sh -c 'go build ./... && go vet ./...'` passed.
- The authorized full suite passed once:
  `timeout --signal=TERM --kill-after=5s 285s tcr -t 270s go test -timeout 240s ./... -count=1`.
  It includes `TestPlatformBackendSecretServiceRoundTrip`, which self-skips if
  the real backend is unavailable. No physical device, SSDP network search,
  television playback or pairing was run by this phase.
- Remaining limitations: IPv4 SSDP only; no GENA, transcoding/remux, or
  codec/profile-level probing; no CastUI physical qualification. The prior
  Samsung playback report is separate hardware evidence. The owner-authorized
  physical qualification checklist (DLNA discovery/TUI identification,
  playback/status/controls/cleanup, and Cast/Roku regressions) is recorded in
  `docs/DLNA_SAMSUNG_N5200.md`; do not execute it until the independent
  Samsung service has finished and the owner explicitly authorizes testing.

## Operational evidence reconciliation (2026-12-27)

- Starting state: `integrate/remote-tui` at `402c6910536f7f755e227406d8e4325ded4fbe3`,
  with only the new Samsung report modified; `main` and `origin/main` were both
  `bc72cb00c9c371438f886d5e095a6383c59a6478`. The origin advertised that same
  `main` SHA, and the integration branch contains main's history.
- Reviewed the authorized hardware-playback report as telemetry, not decoded-video/audio
  proof or a full-episode test. No evidence connected its TCP queue, resets, or
  zero-byte requests to a media-server defect.
- Confirmed `TRANSITIONING` maps to `BUFFERING`, `701` descriptions propagate
  through the best-effort transport operation to TUI errors, and action
  availability is not refreshed via `GetCurrentTransportActions`. The numeric
  UPnP error code is not retained separately. The byte/s metadata producer and
  DIDL writer are consistent; the observed bit/s value is from the independent
  producer.
- Reproduced a critical cleanup ownership defect with a local SOAP fixture:
  after `SetAVTransportURI`, another controller changes `CurrentURI` and
  `Play` returns `701`; old `Load` cleanup sent `Stop` without checking the
  current URI. The fix reuses the ownership recheck before Stop, declining if
  that query sees a different URI, and preserves ownership on verification or
  cleanup failure. UPnP has no atomic conditional Stop, so an independent
  controller can still change the URI between the query and Stop; this is a
  best-effort guard, not an absolute ownership guarantee.
- Validation: restoring the original unconditional cleanup temporarily made
  `TestLoadFailureCleanupRevalidatesOwnership` fail in all three scenarios.
  After restoring the fix, the exact bounded command
  `timeout --signal=TERM --kill-after=5s 110s tcr -t 90s sh -c 'go test -timeout 80s ./internal/dlna -run TestLoadFailureCleanupRevalidatesOwnership -count=1 && go vet ./internal/dlna'`
  passed (`ok`, 0.009 s; vet exited 0 with no output). This was focused
  regression coverage and package vet only; no package-wide test or full-suite
  rerun was performed.
- No device, LAN discovery, independent systemd service, or TV was contacted
  or modified. Physical Samsung qualification remains pending explicit owner
  authorization after that independent service has finished.
- Integration and publication: reconciliation commit
  `1d9c00d3f6bb21b2b241d7c533ad9bda039f5de2` was fast-forwarded to `main`
  from `bc72cb00c9c371438f886d5e095a6383c59a6478`, then published via normal
  `git push origin main`. GitHub advertised the same source commit afterward;
  no PR or force operation was needed. This final checkpoint-only follow-up
  is also being fast-forwarded and published. No CI configuration was found
  for GitHub Actions, GitLab CI, Jenkins, or CircleCI; `gh run list` returned
  no workflow runs.