# CastUI product development and qualification matrix

## Phase XXXV — selected media identity pinning (VERIFIED)

| Gate | Status | Evidence / limit |
|---|---|---|
| Selected file identity | PASS | `SetFile` opens and validates one descriptor; later pathname replacement or symlink retarget cannot swap the bytes served by that capability. |
| GET/HEAD and concurrent byte ranges | PASS | Pinned descriptor with independent `io.SectionReader`s; deterministic tests verify selected bytes, HEAD length, and four simultaneous ranges. |
| Reload, Close and descriptor lifetime | PASS | Reload rotates capability and retires the old descriptor after its active request lease ends; Close follows the same lifecycle. Tests cover active response through reload and Close. |
| HTTP bounds and privacy | PASS | 16 KiB headers, 5s header-read and 90s idle-keepalive limits; no stream read/write timeout. Logs omit path and token; SetFile open errors omit paths. |
| Local Go 1.27.5 | PASS | Media focused tests, media race tests, full `./...`, vet and build all passed under one-job TCR with 1 GiB reserve. |
| Exact-SHA hosted qualification | PASS | Code SHA `bb7f6f82bf1133331051ef730bc27c6acb58d632`: [CI 6/6, including Go 1.26.0](https://github.com/Leonisaurov/castui/actions/runs/52948213435), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52948213461), and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52948213506). |
| Roku item identity | LIMITED / NOT TESTED | Official ECP `query/media-player` has no stable current-item identifier; same-plugin/same-duration replacement remains ambiguous. No physical Roku or LAN tested. |

Historical next step completed in Phases XXXIII and XLI: bounded Roku F1
seek batches with fresh re-observation and cancel limits. Physical Roku/app
behavior and same-plugin/same-duration item identity remain NOT TESTED.

## Phase XXXVII — responsive compact TUI (LOCAL VERIFIED)

| Gate | Status | Evidence / limit |
|---|---|---|
| Compact remote at 40x18 | PASS | Nine-line control body shows LCD, D-pad, all transport/utility buttons, progress and a short hint; Unicode/ASCII fixtures verify labels and geometry. |
| Settings and queue viewport | PASS | Four Settings tabs remain discoverable, last binding scrolls into view, and queue selection stays visible in compact rows. |
| Off-viewport mouse hit testing | PASS | Inline controls beyond the terminal dimensions reject clicks; geometry fixtures cover visible/offscreen cases. |
| Model resize with bottom focus | PASS | `volplus` remains visible and clickable across 100x40 → 40x18 `WindowSizeMsg`. |
| Real PTY keyboard/mouse flow | PASS at 40x18 | Synthetic 40x18 PTY traversed all 18 enabled controls, reached Settings binding 24/24, selected queue item 2, produced one Pause click, and no command on blank-space click. |
| Real PTY screenshots | PASS as captures | Live terminal PNGs at 40x18 and 100x40 are in `docs/evidence/castui-pty-*-after.png`; the 40x18 remote PNG predates the last D-pad label-only fix, and 100x40 was captured before a later resize. Final labels are covered by fixtures/live PTY observation. |
| Interactive terminal resize | PASS — isolated Linux PTY | `docs/evidence/bubbletea-v2-space-settings-resize-mouse-40x18-to-100x40.ansi` records a real 40x18→100x40 PTY resize, Settings keyboard navigation, and injected SGR mouse input. Physical terminal/window-manager resize remains NOT TESTED. |
| Full local Go suite, vet and build | PASS | `bash /tmp/check test -p=1 ./... -count=1 -timeout=180s`, `bash /tmp/check vet ./...`, `bash /tmp/check build -p=1 ./...`. |
| Hosted exact-SHA qualification (`a9ed5ce88a8928c9333b30a8c5e586c46a3ab3ca`) | PASS | [CI](https://github.com/Leonisaurov/castui/actions/runs/52957531229), [distribution](https://github.com/Leonisaurov/castui/actions/runs/52957531155), [Termux Runtime](https://github.com/Leonisaurov/castui/actions/runs/52957531209), all successful; Termux 4/4 architectures. |

No receiver, LAN, physical terminal, merge or release was used. The hosted
records above qualify source SHA `a9ed5ce88a8928c9333b30a8c5e586c46a3ab3ca`;
they do not qualify a later documentation-only tip.


## Phase XXXIII — Roku cancellation and bounded long seek (VERIFIED)

Code checkpoint `bd61b055213c693714e5af37ba3d4c12854e68db` adds a context-aware
serialized ECP command gate plus load/seek epoch checks. It fixes final-Fwd
races with Stop/plugin replacement, rejects delayed status responses from an
old load or before Stop, and lets explicit remote Pause cancel seek recovery.
Long seek sends at most three Fwd/Rev keys per batch, waits 100ms, then requires
fresh known receiver position and at least 5s progress. The hard budget is 120
keypresses and 45s. Full local test/vet/build and race suites passed. Hosted exact-SHA CI 6/6
([52943056317](https://github.com/Leonisaurov/castui/actions/runs/52943056317)),
Runtime 4/4
([52943056204](https://github.com/Leonisaurov/castui/actions/runs/52943056204)),
and distribution 5/5
([52943056232](https://github.com/Leonisaurov/castui/actions/runs/52943056232))
passed. Hardware behavior and absolute Roku seek precision are NOT TESTED. See
Phase XXXIII in `PROGRESS.md` and `PLAYBACK_TUI_ROADMAP.md`.


## Phase XXXII — v2 Space input and Roku seek recovery (VERIFIED)

At code SHA `f6178cc51e709d13bfc7a11febd90ec393f871ff`, tests using real v2
Space key messages cover browser input, device Info, Settings and legacy
persisted bindings. Roku seek requests remain bounded to six 10-second ECP
Fwd/Rev operations, cancel on Escape/device/tab changes, and continue passing
fresh status observations during seek. A single correction is allowed only
after fresh confirmation of the same owned session; otherwise position becomes
unknown/stale. Local full tests, vet, build and focused race tests passed; a
Linux PTY capture exercised 40x18 → 100x40 resize, Settings keyboard input and
SGR mouse input. Hosted exact-SHA evidence: CI 6/6
([52938631272](https://github.com/Leonisaurov/castui/actions/runs/52938631272)),
Termux Runtime 4/4
([52938631356](https://github.com/Leonisaurov/castui/actions/runs/52938631356)),
distribution 5/5
([52938631336](https://github.com/Leonisaurov/castui/actions/runs/52938631336)).
This does not qualify physical Roku/receiver behavior, physical mouse, or the
owner terminal. Next: investigate bounded long-distance Roku seek batches and
receiver re-observation, then responsive visual polish. See Phase XXXII in
`PROGRESS.md` and `PLAYBACK_TUI_ROADMAP.md`.

This matrix is the current status view; `plan-maestro.md` remains a historical
roadmap. “Implemented” describes source, not a build, install, runtime, protocol
or hardware qualification.

## Phase XXXI — Bubble Tea v2 migration

| Gate | Status | Evidence / limit |
|---|---|---|
| Current stable modules and Go floor | PASS | Official module proxy metadata: Bubble Tea v2.4.2, Lip Gloss v2.1.2, Bubbles v2.2.2; all declare Go 1.26.0. Bubbles is unused and was not added. |
| TUI API migration | PASS | v2 typed `KeyPressMsg` and mouse events, declarative `tea.View` alt-screen/mouse modes, Lip Gloss v2 colors and width semantics. Existing responsive breakpoint regression covered. |
| Existing keyboard, settings, seek, queue and fallback fixtures | PASS | Full TUI suite covers focus/navigation, configurable queue default, coalesced seek, Unicode, ASCII and narrow terminals. |
| PTY terminal interaction | PASS | Real isolated Linux PTY, 40x18, deterministic receiver fixture; sent `C` to open Settings then `q` to exit. Raw capture is in `docs/evidence/bubbletea-v2-settings-40x18.ansi`. This is not physical-terminal evidence. |
| Go 1.26.0 minimum | PASS | Dedicated hosted CI job runs full tests, vet and build at the exact declared module floor. |
| Go 1.27.5 CI / Termux / distribution | PASS | Exact-SHA results are linked in `docs/PROGRESS.md`; Termux Runtime covers aarch64, ARMv7, i686 and x86_64. |
| Physical terminal, Kitty/SIXEL and devices | NOT TESTED | No owner machine, LAN, receiver or physical mouse was used. Kitty/SIXEL and hardware terminal behavior remain pending. |

Historical next steps were completed in Phases XXXIII, XXXVII, and XLI–XLIX.
The DLNA STOPPED policy and seek evidence are covered in Phases LI–LVII.
Physical device, receiver, and terminal validation remains open.

## Phase XXVIII — receiver-faithful seek confirmation

| Gate | Status | Evidence / limit |
|---|---|---|
| Receiver observation vs display projection | PASS | Cast, Roku and DLNA snapshots preserve raw observed position, session identity and timestamp separately from bounded display interpolation. TUI seek reconciliation and history use only the observed sample. |
| Adversarial projected-position confirmation | PASS | `TestAuditSeekCannotBeConfirmedByExtrapolatedPosition`: 24s observed projects to 28s while a 30s target remains pending; projection cannot falsely confirm it. |
| Reorder, unknown/zero, cancellation | PASS | TUI fixtures reject older samples, distinguish missing position from explicit zero, and hold the seek single-flight slot until a canceled transport request settles. |
| History and full host checks | PASS | History fixture persists 24s observed rather than 29s projected; full Go suite and vet pass under Go 1.27.5/TCR -j1. |
| Roku farther seek and device behavior | PASS — loopback / PTY; physical NOT TESTED | Finite long-distance batches, receiver re-observation, progress/cancel boundaries, and F1 PTY are covered in Phases XXXIII and XLI. ECP Fwd/Rev remains approximate 10s; real Roku/app and LAN are not tested. |
| Hosted exact-SHA gates | PASS | Code SHA `dc10b54b07c7ef3c709c519b2b43d8400a418a07`: [CI 5/5](https://github.com/Leonisaurov/castui/actions/runs/52924514744), [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52924514655), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52924514758). |

Historical next step completed in Phase XXIX and DLNA Phases LI–LVII. Current
limits: physical Roku and DLNA renderer confirmation remains NOT TESTED; the
DLNA opt-in cannot distinguish same-URI external STOPPED near the end.

## Phase XXVII — playback clock and seek

Implemented and locally verified against synthetic Roku ECP, Cast, DLNA and
Bubble Tea fixtures. The TUI keeps receiver position authoritative, marks
unknown/stale samples, caps extrapolation to seven seconds in PLAYING only,
coalesces seek intent and waits for receiver confirmation. Roku Media
Assistant is approximate at 10-second steps, capped at 60 seconds per gesture;
legacy PlayOnRoku is seek-incapable. Fine/coarse shortcuts are configurable
in Settings and `ctrl+g` takes time or percent. Local Go test/build/vet PASS;
exact-SHA hosted CI, Termux Runtime and distribution results are recorded on
the [coordination board](https://chatgpt.com/space/page_e8fd1a546150819199f4de5dca96dcfd).
Physical Roku and real terminal PTY capture NOT TESTED.

Historical next increment completed in Phase XXIX and DLNA Phases LI–LVII;
physical receiver behavior remains NOT TESTED.

## Phase XXVI — independent remote lifecycle

Cloud fixtures passed for cancellation, timeout, explicit retry, pairing
consent and late results. Disconnect targets one remote transport. No
Android credential provider added. Physical pairing and playback NOT TESTED.

[Owner priorities](PLAYBACK_TUI_ROADMAP.md) supersede earlier next-step
notes. All earlier phase reports are historical. The nine TUI failures
were resolved in Phase XXIII. [CI at 0c16a3d](https://github.com/Leonisaurov/castui/actions/runs/52880735974)
also passed the Go suite, selected races, protocol fixtures, static checks
and Linux build. This does not qualify physical terminals or owner installs.

## Phase XXV — optional history and explicit playback

Host fixture PASS (commands in PROGRESS). Explicit playback requires an
idle receiver check. Cast resume checks the loaded content, session ID
and seek command bit. DLNA checks current actions and URI. Roku offers
restart only. An independent controller can race between network requests,
especially UPnP URI verification and seek. A failed post-load check issues
no fallback load. Physical playback and device pairing NOT TESTED.

Historical next step completed by the remote lifecycle, F2, and presentation-
link phases. Physical pairing and remote behavior remain NOT TESTED.

## Phase XXIV — optional local playlists

Named local playlists implemented and verified with Cloud TUI fixtures
and isolated config migration (see PROGRESS). No physical receiver tested.
Historical next step completed in Phase XXV. Earlier qualification tables
below refer to their original checkpoints.

## Qualification categories

| Category | Evidence required |
|---|---|
| **Source implemented** | Production implementation and its error/lifecycle paths exist in this repository. |
| **Build verified** | The named source revision successfully builds for the named OS/architecture. Cross-compilation alone does not establish runtime support. |
| **Package verified** | The native package is built and its metadata, payload paths, install and removal behavior are checked. |
| **Runtime verified** | That package/binary is executed in the target OS/architecture environment; report the actual backend (native, namespace, PRoot/QEMU). |
| **Protocol simulation verified** | Local deterministic fixtures exercise meaningful protocol requests and state, without contacting physical devices. |
| **Physical hardware verified** | The owner supplies evidence naming product version, protocol, device and confirmed operations. Never infer this from mocks or independent players. |

## Phase XXIII — stabilization checkpoint (`7396979028ce78559d9603ac7b5ef7afe530092e`)

| Gate | Status | Evidence / limit |
|---|---|---|
| Nine reported TUI regressions and two geometry tests | PASS | Explicit focused run on Go 1.27.5; UI changes preserve playback ownership, preview non-mutation, browser/remote modes, and narrow layouts. The device-selector panic was a test calling a nil command while the browser modal owned input; no user crash was established. |
| Full Go suite | PASS | Go 1.27.5 and Go 1.24.0, `go test -p=1 ./... -count=1`. Go 1.24.0 is the module minimum; Actions selects 1.27.5. |
| Selected race suites | PASS | CI-selected packages: DLNA, TUI, device service, Android TV Remote, Cast, Roku. |
| Local protocol fixtures | PASS | Existing workflow package set passed on Go 1.27.5. These are deterministic local fixtures, not physical-device tests. |
| Static, vet and native build | PASS | CI formatting/vet and Linux version/help/terminal/config smoke passed; local `go vet -p=1 ./...` and `go build -p=1 ./...` passed. |
| Arch and Termux packages | PASS | Five jobs in [distribution run 52858870500](https://github.com/Leonisaurov/castui/actions/runs/52858870500); package contents list binary, README and LICENSE, with no test certificate/testdata. [Artifacts](https://github.com/Leonisaurov/castui/actions/runs/52858870500#artifacts). |
| Termux Runtime | PASS | [run 52858870328](https://github.com/Leonisaurov/castui/actions/runs/52858870328): aarch64, armv7, i686 and x86_64; fixture hash preflight plus package and local protocol smoke. The test PEM is embedded in test binaries only. |
| Physical devices, Cast receiver, terminal graphics | NOT TESTED | No owner device or emulator was used. Cast discovery, v2 handshake, Default Media Receiver launch/playback, physical remote protocols, and Kitty/SIXEL remain pending the reproducible checklist in `docs/BLOCKERS.md`. |

Code checkpoint is pushed to `work/product-maturation-distribution`; the
evidence-document follow-up may have a later branch SHA. The next queued plan
slice remains optional persistent playlists, history and explicit
resume/restart. It is not part of this stabilization change.

## Phase XXI stabilization follow-up (2026-12-28)

| Objective | Status | Evidence / remaining limit |
|---|---|---|
| Immediate interactive picker | Implemented; tests PASS | Interactive startup skips synchronous discovery and schedules a bounded scan from TUI initialization. The later full hosted suite covers startup, cancellation, stale generations, and partial-source expiry. First-frame/input-ready latency has not been benchmarked. |
| Progressive six-source discovery | PASS — exact hosted SHA | Concurrent workers publish per-source batches; shutdown/superseding scans cancel the shared context and stale generations are ignored. Phase LVI follow-up classifies completeness separately and prevents endpoint expiry after partial failure/deadline. Current exact-SHA CI is linked in Phase LVI below. |
| One entry where identity is strong | Partially implemented | Equal physical IDs or exact shared advertised hardware IDs merge while name/IP-only peers remain separate. ADB mDNS has no stable cross-protocol identity; Remote v2 `bt`, DLNA UDN and LG SSAP UUID evidence exists only when protocol values actually match. |
| User-confirmed association and separation | Implemented; hosted PASS | Explicitly link/unlink exactly two distinct persistent identities from different protocols in the device selector. Persist stable IDs plus endpoint fingerprints, expose active/pending status, and reject provisional, unverified, duplicate, same-protocol, shared-hardware-conflict, changed, duplicated, or undiscovered members. No identity merge, credential migration, or session routing change. Phase LV exact-SHA evidence: CI 6/6 (`53078750523`), Termux 4/4 (`53078750546`), distribution 5/5 (`53078750490`). |
| LG ordinary discovery cause | Unknown | Normal discovery includes DLNA MediaRenderer and has no LG filter. The service process is active, but current playback state and current discovery availability were not queried. No physical network operation occurred. |
| Corrected-source qualification | Historical TCR block, superseded by Phase XXIII | Pre-fix `internal/device` tests passed; the first attempt found a TUI translation compile issue fixed by `50f3cd8`. Two later targeted test attempts were killed by TCR after memory fell below the unchanged 1 GiB reserve. No post-fix test/build or startup measurement is claimed. |
| Owner-local installation | NOT TESTED / out of scope | This Cloud work did not inspect or modify an owner machine or installed binary. |
| Feature-branch publication | PASS — current branch | Authorized checkpoints use the verified noreply identity and normal pushes to `work/product-maturation-distribution`. `main` and release tags remain untouched; no owner-local install was performed. |

At that historical checkpoint the local source tip was
`835baa8fe035cd12cf305e68494183e467902379`; live feature ref was
`48e1be4d9e8892c2f366b3fd98f1293d473e1616`. `main` and
`rc/phase-v-8d633663` were unchanged. The earlier queued preview, playlists,
history, and resume work has since been completed or qualified in later
phases; current status appears in the latest Phase LV–LVIII records.

## Phase XXI — non-blocking device discovery (2026-12-28)

The normal interactive picker now appears before network discovery. Six fixed
protocol sources run concurrently with a 10-second parent deadline and publish
results as each source completes; the list remains navigable during discovery.
Headless listing remains synchronous, and explicit-target/diagnostic startup
semantics are unchanged. Discovery does not open streaming or remote sessions.

Physical entries merge only on shared physical IDs or advertised hardware IDs.
Picker/workspace capability refresh retains transport metadata and active
sessions. Same-address endpoints without such evidence remain separate, are
marked as an uncertain relationship, and are not represented as a proven
single device. Streaming/remote icons and protocol details are shown; missed
saved devices are labeled unknown, not offline. The ordinary scan already
includes DLNA MediaRenderer; no new LG network check was performed.

Focused `internal/device` progress/identity tests passed before a TUI compile
issue was corrected. `gofmt` and `git diff --check` pass; no TUI/CLI tests or
build ran after that fix because TCR measured 767 MiB, below the fixed 1 GiB
reserve. The installed binary remains the older `e09f480+dirty` build and was
not replaced. Publication is deferred because the local source commit's author
metadata needs sanitization review; no physical operation occurred.

## Phase XX — preview task context cleanup (2026-12-28)

Browser preview completion now explicitly cancels the generation context after
accepting a current result, releasing it from the long-lived model context.
Regression coverage was added. Formatting and `git diff --check` passed, but
the new TUI test and native build were not run because available memory measured
448 MiB against TCR's fixed 1 GiB reserve. The local executable was not updated;
the active LG playback service was left untouched.

## Phase XIX — browser photos and video thumbnails (2026-12-28)

Source now distinguishes browser photo previews from player cover-art lookup.
Selected local photos use the bounded image loader; selected videos can use an
optional local `ffmpeg` process to extract one frame through `file,pipe` only,
with one thread, a four-second deadline, 640×360 output bounds and the existing
12 MiB output limit. The source media is never rewritten. Previews render in a
separate browser display using existing terminal backends and measured cell
geometry, with a 24 MiB LRU cache keyed by file path/size/mtime and cancellation
plus generation checks for stale selections.

Published source commit `c50f3dec471afc1d80c0323817c28ea561db792a` passed the
focused `internal/termimage` and `internal/tui` preview tests under TCR with a
1 GiB reserve. The first TUI run exposed a missing `Interactive` flag in the
test fixture; after correction, the focused rerun passed. Full tests/build were
not run. The user's installed binary was inspected but not replaced: available
memory measured 1019 MiB, below the unchanged reserve. No device was contacted;
the active LG viewing service was left untouched. Native build/install remains
pending.

## Phase XVIII — capability-aware player and non-destructive observation (2026-12-28)

Source now filters Cast / DLNA player controls and key hints from the active
transport's reported `Play`, `Pause`, `Stop` and `Seek` capabilities. Unsupported
keyboard actions are rejected with an explanatory notice; mouse seeking is
disabled when unsupported, and Stop still requires CastUI ownership. Current
receiver media titles are retained from DLNA DIDL metadata and Google Cast
status; active media not loaded by CastUI is visibly labeled as external.
Google Cast ownership compares the last accepted content ID and, when
reported, the media-session identity with the receiver's current status, so an
external replacement is not stopped during TUI cleanup. `StopIfOwned` refreshes
the receiver state and sends Stop only to the originally accepted session ID;
unknown or changed identity is surfaced as an error without sending Stop.

Focused source regressions cover restricted controls, external media title
presentation, bounded DLNA metadata parsing, and Cast ownership/Stop
revalidation. They have not run: an earlier focused TCR invocation was killed
with exit 137 after available memory crossed the fixed 1 GiB reserve; later
snapshots were 1.48 GiB and 470 MiB, not enough headroom to justify another
compilation attempt.
`gofmt` and `git diff --check` passed; no build, tests, physical discovery,
playback, or remote command was performed for this increment. The existing
owner-confirmed LG playback service was preserved.

## Phase XVII — ordinary DLNA discovery and startup reconciliation (2026-12-28)

The normal initial picker and add-device selector accept an explicit IP/name
without connecting automatically. Literal IPv4 resolution now checks existing
multicast DLNA results, then performs one unicast SSDP request to only that
address before Cast fallback; validated UPnP descriptions retain the friendly
name and AVTransport metadata. Streaming labels prioritize streaming
capabilities while remote endpoints remain independent. Manual additions use
the same action flow as discovered devices and do not require remote pairing.

The DLNA session reconciles delayed startup for a bounded 30-second window,
keeps an accepted media URI and its server alive while the renderer still owns
it, presents a session-scoped timeout message, accepts a later `PLAYING` state,
and drops ownership when `CurrentURI` changes without sending `Stop`.
`START_TIMEOUT` remains inconclusive; UPnP `ERROR_OCCURRED` is reported as a
separate renderer failure. There is no automatic or indefinite playback retry.
Focused regression source covers single-host SSDP, multicast-miss IP
resolution, explicit picker flows, startup timeout/recovery, external URI
replacement, and the per-device error display. `gofmt` and `git diff --check`
passed. A focused TCR run passed the selected `internal/device` regressions,
then exited 137 after system memory fell below the unchanged 1 GiB reserve;
DLNA and TUI results are unavailable and were not retried. No TV discovery or
playback was performed for this source change; the LG's earlier physical
confirmation belongs to its documented prior executable/session only.

## Phase X — per-device primary workspaces (2026-12-28)

Source commits `e771976` (`feat: add per-device primary workspaces`) and
`6c9763d` (`fix: register active device before opening remote`) add
per-physical-device workspace tabs with exactly `Cast`, `Remote Control` and
`Settings` as primary modes; `Files`/`Library` remains secondary and Cast-only.
Device tabs restore their own primary mode and existing Files/Library and queue
state, plus Settings navigation and remote protocol/focus/layout. Alt+Left/Right
switches device tabs from every primary mode. Device selection for Remote creates
or focuses a workspace without connecting Cast; Cast connects lazily only after
explicit playback. Remote target options are restricted to the active physical
device, and switching modes/tabs preserves playback and independent remote
sessions. Application preferences remain shared and are identified as such.

Regression source covers primary-mode rendering and playback continuity,
independent workspace restoration, session-free Remote entry, lazy explicit
Cast connection, and active-device remote isolation. Formatting and
`git diff --check` passed; no compilation, Go tests, vet, race tests, packaging
or Runtime checks were run locally under `AGENTS.md`. Hosted qualification stays
pending the existing billing gate; no workflow was dispatched or physical device
contacted. Persistent playlists/history/resume and accurate terminal-cell image
geometry remain incomplete; Android credential storage remains fail-closed.

## Phase IX — device workspaces and optional Library (2026-12-28)

Source work is based on published development checkpoint
`6fd989c35829910c255bb4a058c5a86ff96f63be` and is published as
`5fd3b3e493f65359861c6ed4ed584a699d192f33` (embedded FLAC/MP4 artwork) and
`196f8a0b4207a2ce155f53bfa55f202b23581d34` (workspaces and optional queue).
The frozen release candidate and its artifacts are unchanged. Device tabs
snapshot independent Files and Library browser mode, directory, query/filter/
sort, selection, scroll and queue panel state. Files starts from the process
working directory, accepts `--dir`,
and remains usable without a Library registration. Library stores ordered,
named references to existing directories; add, rename, reorder and remove
operate on registrations only. Library roots do not appear in Files, and
unavailable paths are surfaced without stale cached entries.

The queue remains per device and optional. It supports non-disruptive reorder,
play-next selection, upcoming-only shuffle, repeat off/all/one on clean owned
completion, and clear-pending without stopping current owned playback. Adding
to an active session opens the queue without a transport command. Artwork
fallback now covers bounded local MP3 APIC, FLAC PICTURE and MP4/M4A covr
containers after sidecar lookup.

Focused regression source covers workspace restoration, Files/Library
separation, registration persistence/removal, queue invariants, clean repeat
semantics, and container fixtures. Only `gofmt` and `git diff --check` have
been run locally; compilation and tests were not run under the CI-only policy.
No package, Runtime, protocol-hardware or physical-device qualification was
performed. The primary Cast/Remote Control/Settings navigation, persistent
playlists/history/resume, precise terminal-cell geometry, and a concrete
Android credential backend remain incomplete.

## Frozen Phase V source candidate and Phase VII package status (2026-12-28)

Candidate source is `8d63366353c880df841578a20cada861aac1654a` on
`work/product-maturation-distribution`; protected `main` remains unchanged.
On the matching pre-commit code tree, Go 1.27.5 passed full `go test ./...`,
`go vet ./...`, `go build ./...` and CI's selected six-package race suite, all
under TCR's default 3 GiB cap and 1 GiB reserve. The exact commands and outputs
are summarized in `docs/RELEASE_CANDIDATE.md`.

| Target | Candidate package | Install/runtime evidence | Status |
|---|---|---|---|
| Termux aarch64 | Built from candidate SHA with NDK r29/API 24; checksummed | No candidate install or Runtime result | Package artifact is in `dist/qualified/8d63366-ndk29-tcr/` |
| Termux ARMv7 (`arm`) | Built from candidate SHA with NDK r29/API 24; checksummed | No candidate install or Runtime result | Package artifact is in `dist/qualified/8d63366-ndk29-tcr/` |
| Termux i686 | Built from candidate SHA with NDK r29/API 24; checksummed | No candidate install or Runtime result | Package artifact is in `dist/qualified/8d63366-ndk29-tcr/` |
| Termux x86_64 | Built from candidate SHA with NDK r29/API 24; checksummed | No candidate install or Runtime result | Package artifact is in `dist/qualified/8d63366-ndk29-tcr/` |
| Arch Linux x86_64 | Built from candidate SHA; main/debug checksummed | Installed/removed with isolated `pacman --root`; CLI/config smoke passed | Qualified locally; not a hosted-runner result |

The five package artifacts now share the candidate source SHA, but the set is
not fully Runtime-qualified or publishable. The r27c hosted SDK pin remains;
the existing local wrapper supports the owner-provided r29 through an explicit
`ANDROID_NDK_HOME`. Termux Runtime rows below refer to historical
`1160974d` evidence unless explicitly noted; candidate packages have only
metadata, payload, checksum and ELF/API inspection.

## Phase VI/VII development track (2026-12-28)

The release candidate remains frozen at tag `rc/phase-v-8d633663`; the
development track remains on `work/product-maturation-distribution`. Phase VI
signer work is committed as `a6bdc5595dfa6d74e3cf4c341d464b3083c7d9b6`; the
Phase VII durable cleanup implementation is local commit
`5daa5f4c90e9b43ddd09e9ec4259565ee71b3c6c`. No push was made. The journal
stores only per-device cleanup identities in private atomic markers, syncs
before deletion and replays before discovery registration. UI configuration is
preserved if a marker cannot be committed; failed cleanup remains blocked and
is reported without backend details. Android credentials remain fail-closed
because no concrete signer/certificate provider or consent bridge is wired.
Go 1.24.0 tests for `cmd/castui`, `devicesvc`, credential, Android TV Remote v2
and TUI packages, focused lifecycle race tests and `go vet` passed under TCR's
3 GiB cap and 1 GiB reserve. No Android-target Go 1.24 build or Termux Runtime
qualification was performed.

## Phase VIII product development (2026-12-28)

Development commits `43b449a`, `84ab414`, and `be76a71` add local MP3 ID3v2.3/
v2.4 `APIC` cover extraction as a bounded fallback when no sidecar artwork
exists. ID3v2.4 footer sizing is honored; unsynchronized, grouped, compressed,
and encrypted artwork frames are skipped. The test source covers both tag
versions, sidecar precedence, footer, unsupported tag/frame unsynchronization,
truncated tags, and the metadata size limit. Commit `be76a71` used `[skip ci]`
to avoid repeating the confirmed account billing gate; it remains pending
hosted validation. Only formatting and `git diff --check` ran locally;
compilation and tests remain pending authorized hosted CI under the permanent
CI-only policy recorded in `AGENTS.md` and `.junie/CHECKPOINT.md`.

CastUI's four-target hosted Runtime workflow checks out
`Leonisaurov/proot-termux` at `0317fa618432d7350f2f2d7a4bc941144cde5643` and
calls `scripts/termux-runtime-smoke.sh` to build the package and isolated test
binaries, set up the guest, install/run/configure/test CastUI, and remove it.
All four CastUI jobs use `ubuntu-24.04`; static QEMU user helpers are used for
non-x86_64 guests. The Runtime supports Linux x86_64/aarch64 hosts and QEMU
user-mode guests. Its own `termux-runtime-qemu.yml` matrix runs x86_64/i686 on
`ubuntu-24.04` and aarch64/armv7 on `ubuntu-24.04-arm` (aarch64 native there);
the Proot package build itself targets aarch64 and is not the four-ABI
qualification interface. No duplicate Runtime infrastructure was added.

Push commit `e447467e95269e674ec7c1b2a157a5fac78a741d` triggered CI
`52375634528`, Runtime `52375634442`, and package `52375634584`; every job was
rejected before runner start because recent account payments failed or the
spending limit needs to be increased. No compile, test, package, or Runtime
step executed. Do not retry until the billing gate is resolved. The Android
credential provider remains fail-closed pending a supported consent-capable
signer and certificate integration.

## Current feature matrix

The feature rows retain historical per-feature Termux evidence: an artifact
from `1160974d` identifies the package used for that Runtime result, not the
absence of the separate Phase VII candidate packages from `8d63366`. The
candidate packages have no install or Runtime qualification.

| Feature | Source | Build | Package | Runtime | Protocol simulation | Physical hardware |
|---|---|---|---|---|---|---|
| Google Cast multimedia streaming | Implemented (`internal/cast`, `internal/streaming`); new connections do not launch a receiver before explicit `Load` | Linux build passed at `1160974d`; full candidate Go build also passed at `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d` | Historical Termux Runtime CLI/package lifecycle passed; no receiver hardware test | TLS receiver and full Go regression suites passed | No CastUI physical streaming evidence |
| Roku multimedia streaming | Implemented; Media Assistant and PlayOnRoku fallback retained | Linux build passed at `1160974d`; full candidate Go build also passed at `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d` | Historical Termux Runtime package and isolated Roku fixtures passed | Fake ECP/session and full Go suites passed | Owner-confirmed Roku playback; exact model/format/operations were not recorded here |
| DLNA / UPnP AV streaming | Implemented as a first-class transport | Linux build passed at `1160974d`; full candidate Go build also passed at `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d` | Historical Termux Runtime package and isolated DLNA fixtures passed | SOAP, discovery, media fixtures and full Go suites passed | CastUI physical qualification remains pending authorization and idle Samsung service |
| Unified discovery, identity and per-device sessions | Implemented; protocol identities remain separate absent reliable correlation | Linux build passed at `1160974d`; full candidate Go build also passed at `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d` | Historical Termux Runtime CLI/package lifecycle passed | Registry and multi-transport tests passed | No cross-protocol physical correlation claim |
| Independent TUI streaming and remote-control sessions | Independent target/session ownership is implemented. Configurable labels/shortcuts and capability-aware controls remain independent of playback; Phase V adds LG unmute and preserves other sessions while switching targets. | Full candidate build and Go suites passed | Candidate Arch and Termux artifacts from `8d63366`; historical Termux Runtime package from `1160974d` | Isolated Arch CLI/config lifecycle passed; candidate interactive TUI is not Runtime-qualified | Full candidate suite and selected race tests passed locally; no physical action | No new physical remote commands |
| External playback ownership display | Partial: owned playback is tracked, but arbitrary Cast apps and ownership labels are not represented uniformly | Linux build and Go suites passed at `1160974d` and candidate `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d` | Headless CLI only | Ownership tests passed; cross-transport labels remain incomplete | No claim beyond transport-specific owner evidence |
| Roku ECP remote | Implemented with capability-gated controls; explicit map includes D-pad, select, home/back/info, volume/mute, play/pause, rewind/fast-forward, power, digits, text and app launch | Linux build and Go suites passed at `1160974d` and candidate `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d` | Roku fixture tests passed in historical Termux Runtime | Fake ECP tests passed | Multimedia playback was confirmed; separate remote operations are not enumerated here |
| Android TV Remote Protocol v2 | Legacy PEM provider plus optional staged `crypto.Signer` identity path; feature-derived command capabilities | Candidate build passed at `8d63366`; development signer/lifecycle packages passed Go 1.24.0 tests | Candidate Arch package from `8d63366`; candidate Termux r29 packages do not contain development changes | Interactive adapter not exercised by candidate Termux Runtime | Historical mock TLS tests passed at `8d63366`; staged signer/ack/cancellation cases passed under TCR | Earlier controlled physical Google TV validation is documented in `docs/ADAPTERS.md`; no new physical qualification |
| Android TV ADB remote | Source implemented; requires external `adb`; mapped KeyEvents, digits and text, no app launch | Linux build and Go suites passed at `1160974d` and candidate `8d63366` | Candidate Arch package from `8d63366`; Termux artifact from `1160974d`; optional `android-tools` | Interactive adapter not exercised by Termux Runtime smoke | Injectable process/adapter tests passed | Unverified on hardware |
| LG webOS SSAP remote | Source implemented; volume/mute/unmute, power-off and app launch/list only; pointer/navigation/text/digits are not advertised | Full Go build and suite passed for candidate `8d63366` | Candidate Arch package; Termux artifact remains from `1160974d` | Interactive adapter not exercised by candidate Runtime | Local WebSocket fixture verifies `setMute` with `mute:false` | Unverified on hardware |
| Configuration and settings screen | Implemented; remote action shortcuts are editable and label overrides can be configured by protocol or physical device ID without adding commands | Exact SHA `735ec4f7be05ba51ea80f9617d051a33c54b09eb`: hosted CI 6/6 | Candidate Arch and Termux artifacts not changed by this slice | Isolated PTY opened Settings at 40x18 and 100x40 and verified the saved image-backend preference | Full Go suite plus PTY Settings persistence test passed | Not applicable |
| Responsive TUI and interactive Settings/queue/remote | Source includes compact and wide layout behavior; real controlling-PTY navigation at 40x18 and 100x40 verified with synthetic fixtures, Settings persistence and one mouse Pause action | Exact SHA `735ec4f7be05ba51ea80f9617d051a33c54b09eb`: hosted CI 6/6, Termux Runtime 4/4, distribution 5/5 | No package changed | Bubble Tea reports requested PTY dimensions; two interactive flows passed | Six real terminal PNG captures under `docs/evidence/castui-pty-*.png`; no mockups | Physical terminal and receiver behavior NOT TESTED |
| Artwork and terminal graphics | Sidecars and bounded embedded MP3/FLAC/MP4 covers; measured terminal cell geometry; local photo previews and optional bounded `ffmpeg` video thumbnails with separate preview cache | Go 1.24.0 full source build and version-stamped `cmd/castui` build passed at Phase XXII; no system install | No new runtime qualification | No interactive TUI Runtime qualification | Focused preview suites pass, including missing-`ffmpeg`, no-queue-mutation and 60/99/120-column fixtures; nine historical TUI failures resolved in XXIII, full Go suite passed at 0c16a3d | Kitty/SIXEL/Unicode output and cell geometry not physically qualified on real terminals |
| Per-device workspace navigation | Implemented in source: each physical-device tab has Cast/Remote Control/Settings; Cast-only Files/Library snapshots; per-tab queue, Settings navigation and remote protocol/focus state; remote target bound to the workspace identity | Hosted Linux build passed at 0c16a3d | Not rebuilt; frozen packages remain unchanged | No new Runtime qualification | Focused mode, continuity, lazy-connect, restoration and endpoint-isolation regressions added; hosted Go suite passed at 0c16a3d | No new physical qualification |
| Optional per-device queue controls | Implemented in source: reorder, play-next, upcoming shuffle, repeat off/all/one on clean owned completion, clear pending, and reveal queue after add during active playback | Hosted Linux build passed at 0c16a3d | Not rebuilt; frozen packages remain unchanged | No new Runtime qualification | Focused queue and playback-ownership regressions added; hosted Go suite passed at 0c16a3d | No physical playback or remote commands |
| Explicit Android/Termux pairing credential persistence | Optional `ClientIdentityProvider`/`crypto.Signer` contract and connector path; durable device-ID cleanup journal is development-only. No concrete Android provider or consent UI; `PlatformBackend` remains fail-closed. | Development signer/lifecycle packages passed Go 1.24.0 tests; no Android-target Go 1.24 build | Frozen candidate r29 packages do not contain the Phase VII development changes | No candidate Termux Runtime | Static certificate/mock-signer, TLS scheme, staged lifecycle, cleanup recovery and cancellation cases passed; no Android backend simulation | Not qualified |
| Termux native `.deb` distribution | Candidate source `8d63366`; local NDK r29/API 24 selected by explicit `ANDROID_NDK_HOME`; hosted SDK setup remains pinned to r27c | Four candidate packages' metadata, payload, checksums and ELF targets verified | Candidate artifacts under `dist/qualified/8d63366-ndk29-tcr/`; historical artifacts under `dist/qualified/1160974d/` | Historical four-target Termux Runtime passed; candidate install/Runtime pending | Historical Cast/Roku/DLNA/credential fixtures passed in Runtime | Not applicable |
| Arch Linux x86_64 distribution | `PKGBUILD` consumes an exact full source commit; optional integrations are not required dependencies | Local `makepkg` from `8d63366` passed under default TCR limits | Main/debug metadata, ELF, version and checksums verified | Isolated `pacman --root` install/removal, CLI and mode-0600 config passed; no hosted runner | Not separately protocol-qualified | Not applicable |

Termux Runtime evidence in the feature rows refers to source SHA
`1160974d53b3f542aae5bd19da6ca2a27f94c377`; the candidate r29 package
artifacts from `8d63366353c880df841578a20cada861aac1654a` have no Runtime
qualification. The earlier local Arch pair refers to
`d7c6a1ce3fcb0b1917d2906e23cc2241c9f8acb3`, and the current Arch candidate
uses the `8d63366` source. Preserve these checkpoints separately. No new
physical qualification is implied.

At `1160974d`, CI run `52256051483` passed, Termux Runtime run `52256051485` passed, and the four Termux jobs in package run `52256051489` produced validated artifacts. The Arch job in that run failed before package construction while fetching the private source. A local native Arch build from `d7c6a1ce` later produced and validated the main/debug packages listed above. The d7 CI, package and Runtime runs (`52258648359`, `52258648431`, `52258648343`) were rejected before any job step by the account payment/spending-limit gate; no hosted d7 qualification is claimed and no workflow was re-dispatched. The repository remains private while GitHub Support reviews detached attribution objects; recovered Actions packages remain private.

## Historical product sequence before the playback and TUI reprioritization

1. Finish reliable remote connection/pairing and device-specific state without
   coupling it to independent streaming.
2. Implement a supported Android signer/certificate bridge only after its
   consent and TLS signing lifecycle can be safely integrated; preserve the
   fail-closed backend in the meantime.
3. Run focused host-native tests/builds under TCR when the ordinary 1 GiB
   reserve admits them; keep NDK, cross-architecture packages and extended
   qualification in hosted CI. Execute frozen-candidate Termux Runtime checks
   through the existing workflow when its billing gate allows it. Physical
   device checks still require explicit authorization.

DLNA limits (IPv4 SSDP, no GENA, no transcode/remux or detailed codec profile
probing), adapter details and physical qualification evidence remain recorded
in `docs/ADAPTERS.md`, `docs/BLOCKERS.md` and
`docs/DLNA_SAMSUNG_N5200.md`.

## Current playback and queue checkpoint — Phase XXX

Cast requires exact content/session identity; Roku close requires confirmed
near-end ECP position and rejects races; DLNA polling does not expose a
natural-stop cause, so its auto-advance remains unsupported. History writes require a fresh, explicit receiver position. Automatic queue
advance defaults on for legacy config, has a persisted Settings opt-out, and
requires current owned-load generation through Cast, Roku or DLNA. Roku ECP
fixture→Session→TUI verifies one next `Load`; external same-duration Roku media,
stop, errors, stale/duplicate completion and unowned playback are rejected.
DLNA standard STOPPED remains ambiguous even for the owned URI at duration, so
it does not emit FINISHED or advance; ERROR_OCCURRED remains ERROR. Full local
Go tests and vet passed. Exact SHA `35f6ee8ae0b000337b3f6215076e2edfc04b303b` passed CI 5/5 (run `52930278395`), Termux Runtime 4/4 (`52930278414`) and distribution 5/5 (`52930278559`). Physical receiver and real terminal qualification are NOT TESTED. See Phase XXX in `docs/PROGRESS.md` and
`docs/PLAYBACK_TUI_ROADMAP.md`.

## Phase XXXVIII — F1 artwork and real PTY playback (VERIFIED)

| Gate | Status | Evidence / limit |
|---|---|---|
| Automatic local video thumbnail | PASS | Missing sidecar/embedded art falls back to the existing bounded ffmpeg extractor; `auto` is legacy-safe default and `off` is in Appearance Settings. |
| Artwork identity and fallback | PASS | Media-specific sidecars precede generic covers; generation/path guards and cancellation reject stale media results; unsupported/missing ffmpeg retains the fallback tile. |
| F1 PTY, 100x40 and 40x18 | PASS | Real Bubble Tea program and real terminal, loopback ECP fixture, synthetic MP4/frame; receiver observation moved 10s on Right and both runs logged finite Fwd/Rev/Play counts. |
| Seek mouse input in PTY | PARTIAL | A real 100x40 click at the seek bar end showed pending then receiver-confirmed 01:40/01:40; drag coalescing remains fixture-only. |
| Physical Roku | NOT TESTED | No physical receiver, real media or LAN used. |
| TUI design skill | NOT AVAILABLE | No Bubble Tea/TUI design or mousebot skill appeared in the selected catalog; official Bubble Tea v2 and Roku support references were used. |

Historical next step completed in Phase XXXIX and later focused input audits.
Physical Roku and terminal hardware remain NOT TESTED.

## Phase XXXIX — F2 remote UX (VERIFIED)

| Gate | Status | Evidence / limit |
|---|---|---|
| Wide dedicated F2 layout | PASS | 64-cell capped body at 100x40 with labelled navigation, D-pad, playback, volume and progress groups. |
| Compact F2 layout | PASS | 40x18 real PTY keeps Back/Home/Info, D-pad/OK, transport, stop, volume/mute/unmute and progress visible. |
| Configuration | PASS | Settings persists physical/compact layout. Existing Teclas settings configure commands; `remote_layouts` can override per-device labels. |
| Capability honesty and hit geometry | PASS | Existing live capability checks gate controls; Unicode/ASCII tests require rendered button faces and hit cells to agree. |
| Real PTY input | PASS | 100x40 and 40x18 synthetic remote PTYs used Tab/Enter and sent one `ok` to the fixture. Prior PTY and deterministic tests cover clicks; no new physical mouse claim. |
| Roku hardware | NOT TESTED | Synthetic remote only; no physical device or LAN. |
| Exact-SHA hosted qualification | PASS | SHA `e2b12ffccb75f97e4303a1547b448d73fdff2df7`: [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/53033012144), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/53033011987), [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/53033011979). |

## Phase XL — Roku Options and Replay (VERIFIED)

| Gate | Status | Evidence / limit |
|---|---|---|
| Options label and Replay slot | PASS | F2 uses the physical `*`/Options convention; Roku ECP's `InstantReplay` occupies the Replay slot only with exact command-level capability. Unsupported legacy coarse Transport does not imply Replay. |
| Shortcut/configuration | PASS | `e` sends Replay and is editable in `Settings > Teclas`; existing remote layout and per-device button labels remain available. |
| Roku ECP fixture | PASS | Adapter test asserts the exact `/keypress/InstantReplay` request. |
| Specific model/channel effect | NOT TESTED | Roku ECP has no capability query for channel behavior; a successful fixture request cannot prove the physical receiver replays ten seconds. |
| Local Go tests, vet, build | PASS | `bash /tmp/check test ./... -count=1`, `bash /tmp/check vet ./...`, and `bash /tmp/check build ./cmd/castui`; see Phase XL in `docs/PROGRESS.md`. |
| Exact-SHA hosted qualification | PASS | SHA `02518a6c39f87f6ff85beb8ce21edf1de3e52425`: [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/53035833553), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/53035833547), [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/53035833564). |
| Physical Roku / mouse | NOT TESTED | No physical hardware or LAN used. |

## Phase XLI — short video artwork and Roku F1 long seek

| Gate | Status | Evidence / limit |
|---|---|---|
| Short local video thumbnail | PASS | If the one-second ffmpeg preview has no frame, retry at zero under the same four-second deadline; real synthetic 0.4s and 2s clips, unchanged source bytes. |
| Artwork Auto/off races | PASS | Pending generated frame is invalidated on setting change; visible explicit sidecar/embedded covers are preserved when Auto turns off. |
| Roku F1 long drag | PASS | Loopback ECP reobserved between finite batches; 400s target from 10s confirmed using 39 Fwd, one Play, 17 status queries. |
| Target vs actual progress | PASS | TUI reports target/pending, estimate, receiver-observed value and observation age separately. |
| Real PTY F1 playback | PASS | Bubble Tea program with synthetic media and ECP fixture at 100x40 and 40x18; both reported one Fwd and one Play and real generated artwork. |
| Physical Roku and terminal graphics | NOT TESTED | No physical receiver, LAN, owner terminal, Kitty/SIXEL, or physical input was used. |
| Local Go validation | PASS | Full `go test ./...`, `go vet ./...` and `go build ./cmd/castui` under TCR. |
| Exact-SHA hosted qualification | PASS | SHA `24c2928b9e74c712c7d1ba0e9777ad834971e612`: CI 6/6 (`53039730023`), Termux Runtime 4/4 (`53039730015`), distribution 5/5 (`53039730067`). |

## Phase XLII — global artwork and F2 labels (VERIFIED)

| Gate | Status | Evidence / limit |
|---|---|---|
| Global video artwork Auto/off | PASS | Cross-tab background generated frame is cleared when disabled; pending work is invalidated across tabs and reloads when reenabled. |
| Explicit cover and failure fallback | PASS | Explicit sidecar/embedded art remains; failed/missing ffmpeg keeps the fallback tile. |
| Extraction concurrency | PASS | A shared one-slot gate bounds video/artwork decoding across tabs. |
| F2 terminology | PASS | Spanish group labels and Stop/unmute labels; existing capability gates, settings, shortcuts and geometry are retained. |
| Roku F1 separate gestures | PASS | Three independently completed seek gestures; no extra Fwd/Rev after each release in loopback ECP fixture. |
| PTY interaction | PARTIAL | Updated 100x40 test sends `ok` via Tab/Enter and mouse click; 40x18 real PTY passed before label-only change, but current compact relaunch timed out in desktop clipboard automation. |
| Physical Roku / LAN | NOT TESTED | No physical receiver or network used. |

## Phase LV — persistent presentation links

| Gate | Status | Evidence / limit |
|---|---|---|
| Stable protocol identities | Implemented | Link members require a persistent protocol-scoped ID and a verified capability whose persistent metadata derives that exact ID. |
| Explicit user action | Implemented | Device action menu provides link, target selection, confirmation, and confirmed unlink. Existing single-device action list is unchanged. |
| Persistence and rediscovery | PASS — local | `TestDevicePresentationLinkPersistsAndRevalidatesRediscovery`, config load, and TUI link/unlink reload tests pass. Names and raw addresses are not stored in the link. |
| Conflict and stale endpoint refusal | PASS — local | Provisional/unverified, duplicate IDs, same-protocol identities at distinct endpoints, shared hardware evidence, changed anchor/counterpart endpoints, duplicate current observations, and missing current observations are covered. Both link-member summaries fail closed. |
| Isolation | PASS — local | Active playback/media URL, queue, registered identities and adapter settings remain intact when linking/unlinking. No session or routing code is changed. |
| Production PTY | PASS — local | 40x18 and 100x40 real controlling PTYs: explicit target selection, confirmation, persisted link, return to picker, clean quit. Raw ANSI evidence in `docs/evidence/device-links/`. |
| Full Go, vet, build | PASS — local | Go 1.27.5; `go test -p=1 -count=1 -timeout=20m ./...`, `go vet -p=1 ./...`, and `go build -p=1 ./...`. |
| Hosted exact-SHA workflows | PASS | Code SHA `9539e14cfd110b1f66326a8ec79269140aada3ba`: CI 6/6 ([53078750523](https://github.com/Leonisaurov/castui/actions/runs/53078750523)), Termux Runtime 4/4 ([53078750546](https://github.com/Leonisaurov/castui/actions/runs/53078750546)), and distribution 5/5 ([53078750490](https://github.com/Leonisaurov/castui/actions/runs/53078750490)); all three exact `head_sha`. |

## Phase LVI — link revalidation and endpoint freshness

| Gate | Status | Evidence / limit |
|---|---|---|
| Link scope and revalidation | PASS — local | Only different protocols can be linked. Each side is checked against a unique current scan identity and the stored verified endpoint fingerprint; changed, duplicate, or absent members show pending on both sides. Same-protocol persisted links are rejected by create, sanitize, and match paths. |
| Isolation | PASS — local | Tests retain the stable device record and do not alter playback/session routing, queue, adapter settings, config identities, or credentials. Link writes remain presentation-only. |
| Endpoint expiry | PASS — local | Only a scan carrying an explicit all-sources-complete result expires stale inactive endpoint capabilities from registry/picker snapshots. Successful empty sources count as complete; a successful source plus failed/cancelled source, deadline with partial observations, superseded completion, or legacy callback with no completeness signal cannot expire anything. Active remote, streaming, and pairing operations pin relevant capabilities. Device records are never expired by this path. Injected-source tests exercise production fan-in→TUI behavior. |
| Full-record TTL | Deferred decision | `ExpireOlderThan` remains unused. No age-based deletion of identities, config, settings, or credentials is enabled. |
| Hosted exact-SHA workflows | PASS | Code SHA `0fb5317b6731d27f058f40f99e21214eaf5816df`: CI 6/6 ([53084949257](https://github.com/Leonisaurov/castui/actions/runs/53084949257)), Termux Runtime 4/4 ([53084949296](https://github.com/Leonisaurov/castui/actions/runs/53084949296)), distribution 5/5 ([53084949291](https://github.com/Leonisaurov/castui/actions/runs/53084949291)); all run records were fetched for this commit SHA. |
| Device / LAN behavior | NOT TESTED | Synthetic identities only; no physical receiver or LAN was accessed. |

## Phase L — canceled seek query ownership

| Gate | Status | Evidence / limit |
|---|---|---|
| Independent canceled-seek/refresh regression | PASS — loopback | Before fix: status reads 2→2 and PAUSED 92s. After: reads 2→3 and PLAYING 93s. Test passed 10/10. |
| Full native suite | PASS | Go 1.27.5, single worker, 1 GiB memory limit; `go test -p=1 -count=1 -timeout=20m ./...`. |
| Selected race tests | PASS | `go test -race -p=1` on canceled-seek refresh, explicit refresh, and unknown-position polling regressions. |
| `go vet ./...` | PASS | Go 1.27.5. |
| Hosted exact-SHA workflows | PASS | SHA `999ddb0ce00fdec8482acf975fc850d7c24bd3be`: CI 6/6 ([53065977172](https://github.com/Leonisaurov/castui/actions/runs/53065977172)), distribution 5/5 ([53065977205](https://github.com/Leonisaurov/castui/actions/runs/53065977205)), Termux Runtime 4/4 ([53065977187](https://github.com/Leonisaurov/castui/actions/runs/53065977187)). |
| Physical Roku / LAN | NOT TESTED | Synthetic loopback ECP fixture only. |

## Phase LI — DLNA ambiguous near-end stop policy

| Gate | Status | Evidence / limit |
|---|---|---|
| Fail-closed default | PASS | Absent config and legacy configs leave ambiguous STOPPED ineligible for FINISHED. |
| Opt-in natural-finish candidate | PASS — loopback | Exact owned URI/generation, prior PLAYING, fresh valid positive timing, transport status OK; end window is min(max(5 s, 1%), 15 s, 10% of duration), with bounded overshoot. |
| Negative receiver cases | PASS — loopback | Early stop, malformed position/duration, ERROR_OCCURRED, external URI, explicit Stop, delayed PLAYING after Pause and replacement Load do not emit FINISHED. |
| Exactly-once terminal event | PASS — loopback | Session emits one FINISHED generation; terminal confirmation is invalidated by opt-out or replacement. |
| Settings persistence and propagation | PASS | `C` → `5 Avance`, default off; writes config and updates active and future DLNA sessions; 40/100-column Settings tests pass. |
| Full native Go suite / vet | PASS | Go 1.27.5, single worker, 1 GiB memory limit; full suite and `go vet -p=1 ./...`. |
| Focused race tests | PASS | DLNA policy, delayed PLAYING after Pause, and Settings persistence cases pass under `go test -race -p=1`. |
| Initial hosted race attempt | FAIL — corrected | SHA `fc81dcc1dcd665b3223f3917c57113a6e80946d8` exposed delayed PLAYING after Pause; the generation eligibility guard and regression are in the next checkpoint. |
| Hosted exact-SHA workflows | PASS | Corrected SHA `0b27df12b9b15eb5e6a476697100ee89c9c8b603`: CI 6/6 ([53069473562](https://github.com/Leonisaurov/castui/actions/runs/53069473562)), distribution 5/5 ([53069473506](https://github.com/Leonisaurov/castui/actions/runs/53069473506)), Termux Runtime 4/4 ([53069473481](https://github.com/Leonisaurov/castui/actions/runs/53069473481)). |
| Physical DLNA renderer | NOT TESTED | Loopback UPnP only; an external STOPPED at same URI near end remains indistinguishable when opt-in is enabled. |

## Phase LII — DLNA terminal evidence and TUI integration

| Gate | Status | Evidence / limit |
|---|---|---|
| Independent microclip / stop replay repros | PASS — loopback | Both tests failed at `0b27df12`; now zero at start of a 2-second clip does not finish, and an early STOPPED cannot reclassify later without Play. |
| Duration and position validity | PASS — loopback | Contradictory TrackDuration/MediaDuration yields unknown duration; malformed/unknown position and implausible overshoot cannot qualify. |
| Policy toggle and terminal dedupe | PASS — loopback | Off/on requires fresh PLAYING evidence; repeated old FINISHED does not produce another Load. |
| Session → event pump → queue Load | PASS — loopback HTTP | Production DLNA `Session`, `waitCastEvent` and `Model.Update`: exactly one next URI, opt-out, repeat-one and queue-end scenarios covered. |
| Full Go suite | PASS | Go 1.27.5, single worker, 1 GiB reserve; `go test -p=1 -count=1 -timeout=20m ./...`. |
| Selected race tests and vet | PASS | DLNA/TUI/device/remote/Cast/Roku race package set; `go vet -p=1 ./...`. |
| Hosted exact-SHA workflows | PASS | SHA `e8d84f20d28cd35ed5532923fbbaa8d64ce6460e`: CI 6/6 ([53071528549](https://github.com/Leonisaurov/castui/actions/runs/53071528549)), Termux Runtime 4/4 ([53071528659](https://github.com/Leonisaurov/castui/actions/runs/53071528659)), distribution 5/5 ([53071528448](https://github.com/Leonisaurov/castui/actions/runs/53071528448)). |
| Physical DLNA renderer | NOT TESTED | Synthetic local HTTP UPnP renderer only; same-URI external STOPPED ambiguity remains for opt-in. |

## Phase LIII — DLNA no-media and contradictory-transition invalidation

| Gate | Status | Evidence / limit |
|---|---|---|
| `NO_MEDIA_PRESENT` after owned PLAYING | PASS — loopback | Exact repro failed on `e8d84f20` (`FINISHED`, one event); now reports CANCELLED, emits none, and a fresh generation can qualify after observed PLAYING. |
| Unknown/error/query failure | PASS — loopback | UNKNOWN, `ERROR_OCCURRED`, and SOAP query failure after a PLAYING sample consume finish proof. |
| Track URI / duration contradiction | PASS — loopback | Mismatched TrackURI vs CurrentURI and contradictory durations, including while PLAYING, cannot qualify later without a new Play. Conflicting duration is shown unknown. |
| Startup transition | PASS — loopback | `TRANSITIONING` with `startPending` remains BUFFERING; a subsequent valid PLAYING and near-end STOPPED can finish. |
| TUI queue integration | PASS — local HTTP | Production session event pump through Model.Update: one next Load, opt-out, repeat-one, queue end and duplicate suppression. |
| Full Go suite / race / vet | PASS | Go 1.27.5, single worker, 1 GiB reserve; full suite, selected race package set and `go vet -p=1 ./...`. |
| Hosted exact-SHA workflows | PASS | Code SHA `7442187bd6d50cf211cf22e8f98cd7b22a4d1a6b`: CI 6/6 ([53073679038](https://github.com/Leonisaurov/castui/actions/runs/53073679038)), Termux Runtime 4/4 ([53073679061](https://github.com/Leonisaurov/castui/actions/runs/53073679061)), distribution 5/5 ([53073679086](https://github.com/Leonisaurov/castui/actions/runs/53073679086)); all exact head SHA. |
| Physical DLNA renderer | NOT TESTED | No physical receiver or LAN. Same-URI external STOPPED remains ambiguous when opt-in is on. |

## Phase LIV — DLNA seek and finish evidence

| Gate | Status | Evidence / limit |
|---|---|---|
| Seek to end invalidates earlier playback proof | PASS — loopback | Prior 1s PLAYING + `Seek(10s)` + STOPPED 10s reproduced FINISHED before fix. A race run later showed the 5 ms poll could re-authorize on a PLAYING sample before the receiver applied the seek. Now a target-near baseline and later raw authoritative position increase after seek are required; the loopback test passes ten targeted race runs and the DLNA race suite passes 3×. |
| Explicit post-seek Play can finish naturally | PASS — loopback | Explicit Play resets the seek barrier; fresh 9s PLAYING then 10s STOPPED emits one confirmed event. |
| Focused/full Go, race and vet | PASS | DLNA repro matrix repeated 3×; full suite, selected race packages and `go vet -p=1 ./...` pass locally. |
| Hosted exact-SHA workflows | PASS | Code SHA `083af81701ba4a3b48642ef001cfc3ce11f0097f`: CI 6/6 ([53075079389](https://github.com/Leonisaurov/castui/actions/runs/53075079389)), Termux Runtime 4/4 ([53075079536](https://github.com/Leonisaurov/castui/actions/runs/53075079536)), distribution 5/5 ([53075079442](https://github.com/Leonisaurov/castui/actions/runs/53075079442)); all exact head SHA. |
| Physical DLNA renderer | NOT TESTED | Synthetic HTTP UPnP only; same-URI external STOPPED ambiguity remains with opt-in enabled. |

## Phase LVII — DLNA seek-to-end poll race

| Gate | Status | Evidence / limit |
|---|---|---|
| Post-seek completion evidence | PASS — loopback | After Seek, require a target-near raw sample (±1s) and later observed forward position progress while PLAYING. A racing pre-application poll cannot restore finish eligibility. Projection is excluded. |
| Targeted race regression | PASS | `go test -race -p=1 -count=10 -timeout=180s ./internal/dlna -run '^TestIndependentDLNASeekToEndRequiresFreshPlaybackEvidence$'`; `go test -race -p=1 -count=3 -timeout=180s ./internal/dlna`. |
| Local full suite/build/vet | PASS | Go 1.27.5 bounded environment; `go test -p=1 -count=1 -timeout=20m ./...`, `go build -p=1 ./...`, and `go vet -p=1 ./...`. |
| Hosted exact-SHA workflows | PASS | Code SHA `74aa9c810d593c0d4bd45aa8d0861511a16620d6`: CI 6/6 ([53082861189](https://github.com/Leonisaurov/castui/actions/runs/53082861189)), Termux Runtime 4/4 ([53082861199](https://github.com/Leonisaurov/castui/actions/runs/53082861199)), distribution 5/5 ([53082861180](https://github.com/Leonisaurov/castui/actions/runs/53082861180)); all run lookups used this SHA. |
| Physical DLNA renderer | NOT TESTED | Synthetic loopback UPnP only; ambiguous same-URI external STOPPED still requires opt-in policy. |

## Phase XLIII — focused F2 remote activation

| Gate | Status | Evidence / limit |
|---|---|---|
| Enter/Space semantics | PASS | Focused visible control activates; real Bubble Tea v2 Space input covered. Plain arrows remain direct D-pad. |
| Focus navigation and validity | PASS | Tab/Shift+Tab, Ctrl+arrows, disabled capability removal, compact resize, too-short viewport, and Alpha→Beta target change are tested. |
| Click/keyboard parity | PASS | Both activate the same visible command at 40x18 and 100x40; off-viewport click dispatches nothing. |
| Real desktop PTY | PASS | 40x18 and 100x40 production view; actual keyboard and mouse commands exactly `[left down home]` against synthetic Roku session. Terminal frames observed, PNG file export unavailable from shell because no X-server access. |
| Roku hardware / LAN | NOT TESTED | No physical receiver or network used. |
| Local Go tests, vet, build | PASS | Full suite, vet, and `cmd/castui` build passed under TCR. |
| Exact-SHA hosted qualification | PASS | Source SHA `a13b3015941992681824eb573487e05c2cc7e7a8`: CI 6/6 (`53046792887`), Termux Runtime 4/4 (`53046792814`), distribution 5/5 (`53046792874`); each run's head SHA matched. |

## Phase XLVI — per-device artwork in PTY and identity merge

| Gate | Status | Evidence / limit |
|---|---|---|
| Distinct device artwork | PASS | Real ffmpeg frames: global `off/none`; Alpha and Beta `auto/unicode`; 1412-byte red and blue frames drawn. Independent archive SHA-256 `fb59978a1ffff0ef80d454948602ae08aeebb36eecd8b8344672bba4b228b95d`. |
| Interactive F1 PTY 40x18 and 100x40 | PASS | Production Bubble Tea view; Tab showed Beta blue and Shift+Tab Alpha red. Stable IDs, media URLs, queue and playback states remained unchanged. |
| F2 PTY 40x18 and 100x40 | PASS | Tab/Enter Left, Ctrl+Down/Enter Down, ignored right/middle click and accepted left-click Home; exact fixture commands `[left down home]`. |
| Stable identity merge | PASS | Newly discovered Cast capability merged into the existing Remote workspace; appearance overrides and live session/media were preserved. Provisional identity refusal also passes. |
| Browser preview policy | PASS | Remains global because file previews precede device ownership; F1 playback uses stable-device overrides. No browser behavior changed. |
| Physical terminal/Roku, Kitty/SIXEL | NOT TESTED | PTYs and generated media are synthetic/local; no physical device, LAN or terminal image protocol was used. PNG export is not claimed. |

Historical next step completed in Phase XLVII and the explicit-refresh follow-
up. Same-app/same-duration replacement remains unidentifiable through ECP;
physical Roku behavior remains NOT TESTED.

## Phase XLVII — safe Roku seek recovery

| Gate | Status | Evidence / limit |
|---|---|---|
| No-progress pause | PASS | Reproducer failed before fix with `Fwd Fwd Fwd Play`; now marks position unknown and sends no Play. |
| Partial acknowledgement / timed-out response | PASS | Accepted Fwd with HTTP 502, and accepted Fwd with HTTP response timeout: recovery occurs only after fresh owned position moves toward target; one Fwd and at most one Play. |
| Stop, remote Pause, replacement and stale generation | PASS | Existing session fixtures cover cancellation while final Fwd is in flight; no late recovery Play after Stop, Pause or plugin/Load replacement. Duration contradiction and unknown positions stop further batches. |
| F1 failure and explicit status action | PASS | `Roku: búsqueda incierta; pulsa r`; `r` sends a status query only, never a playback command. Unit and loopback tests pass. |
| Real controlling PTY | PASS | 80x24 production F1: Right produced Fwd=1, no movement kept confirmed 10s/PAUSED, no Play; `r` refreshed state. Home=1 only on user `q` shutdown. Synthetic ECP and video fixture; no PNG export. |
| Physical Roku, LAN and hardware terminal | NOT TESTED | No receiver or network was contacted; same-app/same-duration external media remains unidentifiable with ECP. |
| Local qualification | PASS | Full suite, race (`internal/roku`, `internal/tui`), vet and build passed; exact commands are in `docs/PROGRESS.md`. |
| Hosted exact-SHA workflows | PASS | Code SHA `bc175f48a96d2b9551ace2d8e98b53e7110cf7bb`: [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/53054967927), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/53054967971), [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/53054967924). |

Next evidence gate: owner-supplied physical receiver/app-version validation if
available; do not infer ECP timing or same-item identity from fixtures.

## Phase XLVIII — plausible Roku recovery

| Gate | Status | Evidence / limit |
|---|---|---|
| Independent Fwd/Rev overshoots | PASS — hosted | Exact Library archive SHA-256 `5c2142b6241e62105d4059b64cbb1ae8782adb535ff1ce253beea313cf4ffef1`; both counterexamples retained as loopback regression. |
| Acknowledged batch overshoot | PASS — hosted | Stop after the finite batch, retain the receiver sample, and send no correction or Play. |
| Budget exhaustion | PASS — hosted | Receiver mode and position remain observed; no false target success or recovery Play. |
| Definite HTTP refusal | PASS — hosted | 403 sends no recovery command and preserves the last confirmed position/state. |
| Recovery uncertainty UX | PASS — hosted | Known sample and truly unknown position get distinct F1 progress labels. |
| Local Go suite | NOT RUN | TCR failed CPU-group admission after five attempts; no local compile retry. |
| Follow-up hosted qualification | PASS | SHA `3607039222a777957301081cf8c54e11d4427a0a`: CI 6/6 ([53057866511](https://github.com/Leonisaurov/castui/actions/runs/53057866511)), Termux Runtime 4/4 ([53057866619](https://github.com/Leonisaurov/castui/actions/runs/53057866619)), distribution 5/5 ([53057866498](https://github.com/Leonisaurov/castui/actions/runs/53057866498)). |
| Final safe recheck affordance | PASS | SHA `71d147254835824ee74954dfcf61a4659005a263`: CI 6/6 ([53058796730](https://github.com/Leonisaurov/castui/actions/runs/53058796730)), Termux Runtime 4/4 ([53058796709](https://github.com/Leonisaurov/castui/actions/runs/53058796709)), distribution 5/5 ([53058796692](https://github.com/Leonisaurov/castui/actions/runs/53058796692)); uncertainty text offers `r consultar TV` as read-only refresh. |
| First hosted attempt | PARTIAL — superseded | SHA `4820668eeb9da4da9ab9ebe23c57e654ce72a99e`: distribution 5/5 passed ([53056709320](https://github.com/Leonisaurov/castui/actions/runs/53056709320)); CI/Termux exposed three stale test expectations, corrected and qualified by the follow-up above. |
| Physical Roku / LAN | NOT TESTED | No hardware or receiver network was contacted. Same-plugin/same-duration replacement remains unidentifiable through ECP. |

## Phase XLIX — explicit Roku refresh and terminal evidence

| Gate | Status | Evidence / limit |
|---|---|---|
| `r` does a fresh ECP query | PASS — local loopback | Independent repro verified: before 4 queries, after 5, displayed 92s, uncertainty cleared only on known owned sample, zero playback commands. |
| Duplicate `r` coalescing | PASS | Second keypress while the explicit request is pending returns no second status command. |
| Refresh race with Stop/replacement | PASS | Delayed ECP responses are discarded after Stop or a new Load generation. |
| Failure, timeout, unknown position | PASS | HTTP status failure and caller cancellation retain the uncertain sample; unknown position does not clear uncertainty. |
| Older poll versus fresh explicit query | PASS | Older blocked poll cannot overwrite the newer 92s sample. |
| Compact/wide production F1 PTY | PASS | Real PTYs 40x18 and 100x40; both show uncertain 90s, `r`, confirmed 92s, and pending Right seek. Raw ANSI outputs: `docs/evidence/roku-refresh/`. Synthetic loopback receiver only. |
| Local full Go suite | PASS | Go 1.27.5, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`, `go test -p=1 -count=1 -timeout=20m ./...`; Roku 10.982s, TUI 59.005s. |
| Hosted exact-SHA workflows | PASS | Code SHA `acb29be103055a30e91b24ef75991dff6b9cac94`: CI 6/6 ([53064621608](https://github.com/Leonisaurov/castui/actions/runs/53064621608)), distribution 5/5 ([53064621558](https://github.com/Leonisaurov/castui/actions/runs/53064621558)), Termux Runtime 4/4 ([53064621580](https://github.com/Leonisaurov/castui/actions/runs/53064621580)). |
| Physical Roku / LAN | NOT TESTED | No physical receiver or network used. |

## Phase LVIII — nested discovery coverage and final Cloud matrix

| Gate | Status | Evidence / limit |
|---|---|---|
| Roku composed SSDP + bounded ECP sweep | PASS — local fixtures | Partial sweep, announced candidate Identify failure, and incomplete app enumeration all prevent scan completeness; the legacy result shape remains useful. |
| DLNA advertised renderer descriptions | PASS — loopback HTTP | One delayed/timed-out description plus a valid peer publishes the valid renderer and marks coverage incomplete; response cap and caller deadline are incomplete. |
| Fan-in and endpoint lifecycle | PASS — local/TUI fixtures | An incomplete source alongside a successful source cannot expire a stale inactive endpoint; a fully completed empty source still can. Stable records/settings/credentials and active pins remain unchanged. |
| Other source review | PASS — source review | Cast/Android mDNS startup errors remain errors, browse cancellation is incomplete, and successful bounded browse dwell is the completion boundary. LG SSAP now uses classified SSDP response-window results; its best-effort DLNA metadata enrichment does not remove its independently observed remote endpoint. |
| Physical devices, LAN and terminal backends | NOT TESTED | No receiver, LAN or physical terminal was contacted. See the reproducible owner-platform checklist in `docs/BLOCKERS.md`. |
| Remaining Cloud-verifiable master-plan work | COMPLETE | No additional independent Cloud gate was found after nested-source coverage; retain physical, app, OS credential-provider and unsupported-terminal validations as explicit open gates. |
| Hosted exact-SHA workflows | PASS | Final code SHA `5a0f206c98b8d0071589aee39f40b3fc3640c8b0`: CI 6/6 ([53088454557](https://github.com/Leonisaurov/castui/actions/runs/53088454557)), Termux Runtime 4/4 ([53088454545](https://github.com/Leonisaurov/castui/actions/runs/53088454545)), distribution 5/5 ([53088454561](https://github.com/Leonisaurov/castui/actions/runs/53088454561)); each query used the final commit SHA. Main remains `6ca3f74b9a851ec70ed5ebc0144330a1532fbec0`. |

## Phase LX — F2 remote visual review gate

| Gate | Status | Evidence / limit |
|---|---|---|
| Wide/compact F2 visual hierarchy | PASS — real PTY | Current-code captures at 100x40 and 40x18; D-pad/OK center, navigation/transport/volume groups and compact simplification. See `docs/evidence/f2-controller-design.md`. |
| Apps panel and selection | PASS — synthetic fixture | Wide panel and compact page show three receiver-reported fixture apps. Visible-row mouse hit geometry checks both row index and app ID. |
| F2 keyboard and primary mouse | PASS — real PTY | Tab/Enter, Ctrl+Down/Enter, primary Home click; exact fixture commands `[left down home]`. |
| F1 art/progress/queue context | PASS — real PTY + synthetic MP4/ECP | Current generated FFmpeg frame, 10s receiver sample, 100s duration, current/next queue and finite `Fwd=1` input at both sizes. No physical playback claim. |
| Settings discoverability | PASS — real PTY | F3 opened production Settings at 100x40; opt-in test exited cleanly. |
| Local Go suite, vet and build | PASS | Full `go test -p=1 ./...`, `go vet ./...`, and `go build -p=1 ./...`; exact command output is in `docs/PROGRESS.md`. |
| Physical Roku, apps and terminal behavior | NOT TESTED | Synthetic PTY and loopback only; no receiver, LAN or physical terminal used. |
| Owner visual review | PENDING | Eleanor to review current screenshots before reusable-core extraction. |
| Hosted exact-SHA workflows | PASS | Code SHA `29deb6ca8807c9074ff970b1aa2efdb30f0ecab4`: CI 6/6 ([53208454925](https://github.com/Leonisaurov/castui/actions/runs/53208454925)), Termux Runtime 4/4 ([53208454944](https://github.com/Leonisaurov/castui/actions/runs/53208454944)), and distribution 5/5 ([53208454942](https://github.com/Leonisaurov/castui/actions/runs/53208454942)); each queried by exact code SHA. |

## Phase LXI — responsive F2 and verified app icon gallery

| Gate | Status | Evidence / limit |
|---|---|---|
| Compact app-list viewport | PASS — local fixture | `View().Content` is checked against 40x18, 60x20 and 100x40 row budgets; scroll-selected entries and hit geometry remain visible. |
| F2 hierarchy and labels | PASS — current-source PTY | Wide and compact PTYs show distinct navigation, D-pad/OK, transport, volume and app groups; compact labels are Spanish. |
| Roku ECP app icon route | PASS — loopback fixture | Official `/query/icon/<APP_ID>` only, verified session endpoint, no redirects, allowlisted image types, 512 KiB/512x512 bounds. |
| Gallery async/cache/staleness | PASS — local fixtures | Only visible rows schedule work; endpoint and both view generations gate cache acceptance; 10-minute TTL and 48-entry cap. Failed icon falls back to a text initial; icon reads send no playback/control command. |
| Other protocol icons | NOT IMPLEMENTED / HONEST FALLBACK | No verified local icon source identified for LG/Android TV/Samsung. Apps stay text-only; no external lookup. |
| Full suite, vet, build and race qualification | PASS — Go 1.27.5 | Full suite plus focused race suites passed serially under a 1 GiB memory limit; commands are in `docs/PROGRESS.md`. |
| Real PTY screenshots | PASS — current source | F2 apps and F1 playback captured at 40x18 and 100x40 with synthetic session/media fixtures; images are attached in the checkpoint conversation. |
| Hosted exact-SHA workflows | PASS | Code SHA `e35825c241c8cb7625e8aa5f1067660031b90c73`: CI 6/6 ([53214269452](https://github.com/Leonisaurov/castui/actions/runs/53214269452)), Termux Runtime 4/4 ([53214269509](https://github.com/Leonisaurov/castui/actions/runs/53214269509)), and distribution 5/5 ([53214269434](https://github.com/Leonisaurov/castui/actions/runs/53214269434)). |
| Physical Roku/app, LAN and Kitty/SIXEL | NOT TESTED | No physical receiver or network is used; terminal graphics depend on real terminal support. |

## Phase LXII — app gallery viewport and asynchronous icon fetch

| Gate | Status | Evidence / limit |
|---|---|---|
| 40x18 / 60x21 / wide app page geometry | PASS — deterministic TUI fixtures | Workspace chrome included; footer fits once; visible app indexes and hit targets match the rendered viewport. |
| Cross-device app target | PASS — fixture | F2 title/routing follows the explicit remote target, not the active stream tab; long names remain accessible. |
| Roku icon request responsiveness | PASS — loopback HTTP barrier | `State()` and `Home` complete while icon response is held; a later 404 leaves app listing/launch usable. |
| Icon concurrency, cache and stale results | PASS — local fixtures | Four-request cap, positive/negative bounded cache/backoff, visible rows only, cancellations and generation-safe completion. |
| Current-source PTY evidence | PASS — raw PTY ANSI + faithful PNG | F2 app gallery and F1 at 40x18 / 100x40; see `docs/evidence/castui-8cb1-pty-gallery.md`. F1 frame is generated from a synthetic MP4, but Unicode fallback is not a recognizable color poster. |
| Physical Roku, actual app list/icons, terminal image backends | NOT TESTED | No LAN/device; Cloud ANSI/PTy renderer reported Unicode fallback. |
| Hosted exact-SHA gates | PASS | Code SHA `8cb1c748e712f5120c90c7dca6595c543eb4647f`: CI 6/6 ([53219692432](https://github.com/Leonisaurov/castui/actions/runs/53219692432)), Runtime 4/4 ([53219692406](https://github.com/Leonisaurov/castui/actions/runs/53219692406)), distribution 5/5 ([53219692448](https://github.com/Leonisaurov/castui/actions/runs/53219692448)). |

## Phase LXIII — safe gallery graphics and current color PTY evidence

| Gate | Status | Evidence / limit |
|---|---|---|
| Gallery Kitty/SIXEL lifecycle | PASS — deterministic TUI fixture | Gallery falls back to text/Unicode rather than emitting per-row image placements with ambiguous cleanup. Identical icon bytes across multiple rows and resize/layout paths are covered. F1 remains on its configured backend and Kitty cleanup remains tested. |
| Icon request failure teardown | PASS — loopback HTTP | Held icon response released idempotently before server close; temporary injected fatal while held failed promptly instead of hanging. No injected regression was pushed. |
| Current-code F2/F1 terminal evidence | PASS — controlling PTY | Raw ANSI plus faithfully rendered PNG at 40x18 and 100x40 in `docs/evidence/castui-9b252-pty-gallery.md`; synthetic apps, loopback ECP and local generated MP4 only. F1 fixture reports Fwd=1, Rev=0, Play=1. |
| Color/artifact handling | PASS — local renderer | Fixture child alone unsets inherited `NO_COLOR`; ANSI renderer handles CSI X/L/M. F1 landscape is an FFmpeg frame from a synthetic MP4 without a cover. |
| Full Go suite, race, vet, build | PASS — Go 1.27.5 | Serial under one-job/1-GiB cap; exact commands and summary in `docs/evidence/castui-9b252-pty-gallery.md`. |
| Physical Roku, actual app icons, physical terminal graphics | NOT TESTED | No LAN or receiver used. Gallery intentionally uses text fallback for Kitty/SIXEL; physical terminal behavior remains unknown. |
| Hosted exact-SHA workflows | PASS | Code SHA `9b25210dce68a61702a560d8deca0093377324f7`: CI 6/6 ([53223504977](https://github.com/Leonisaurov/castui/actions/runs/53223504977)), Termux Runtime 4/4 ([53223504925](https://github.com/Leonisaurov/castui/actions/runs/53223504925)), distribution 5/5 ([53223504987](https://github.com/Leonisaurov/castui/actions/runs/53223504987)). |
| Next slice | NOT STARTED | Reusable Go playback/device core extraction after owner review; no extraction in this phase. |

## Phase LXIV — first public Go core slice

| Gate | Status | Evidence / limit |
|---|---|---|
| Presentation-neutral public package | PASS — source/API | `pkg/core`: value device/capability/state types; opaque stable IDs; categorized errors without raw adapter text; no endpoint/protocol/credential/TUI fields. |
| Core lifecycle and partial discovery | PASS — deterministic tests | Constructor performs no injected work; partial results remain `Complete=false`; close is idempotent and cancels discovery, opens and in-flight operations; concurrent sessions close independently. |
| Real shared composition | PASS — source + CLI test | `internal/playback` owns Cast/Roku/DLNA connector registration and target mapping, shared by public core and current TUI composition. CLI `--list-devices` uses public core. TUI itself is not migrated. |
| External headless consumer | PASS — separate Go module | `testdata/core-consumer` uses `replace ../..`, imports `pkg/core`, and exercises synthetic discover/load/play/status/shutdown. `go list -deps` returned 231 entries with no Bubble Tea, Lip Gloss or `internal/tui`. No LAN/socket is used. |
| Local full suite/race/vet/build | PASS — Go 1.27.5 | Full `go test -p=1 ./...`; race for `pkg/core`; `go vet -p=1 ./...`; `go build -p=1 ./...`; one job and 1 GiB memory cap. |
| Credentials/remote, media server, UI extraction | NOT IN THIS SLICE | Credential provider is not initialized or exported. Remote lifecycle, path/token ownership, queue/events and TUI state remain documented next stages. |
| Hosted CI, Termux Runtime, distribution | PASS — exact SHA | `9fd389a1e3f9ba82ec37b40f4168d8d4369ca21a`: CI 6/6 ([53230191835](https://github.com/Leonisaurov/castui/actions/runs/53230191835)), Termux Runtime 4/4 ([53230191838](https://github.com/Leonisaurov/castui/actions/runs/53230191838)), distribution 5/5 ([53230191831](https://github.com/Leonisaurov/castui/actions/runs/53230191831)). The final attempt-1 CI run passed. |
| Physical Roku/TV and LAN | NOT TESTED | No real receiver or discovery operation was run. |

## Phase LXV — session lifetime, DLNA finish proof and F2 launcher

| Gate | Status | Evidence / limit |
|---|---|---|
| Core-owned playback lifetime | PASS — real DLNA SOAP loopback | Established built-in adapter keeps polling beyond `OpenPlayback` and caller-context cancellation; polling stops on session close. Public loads carry generations 1, 2, … |
| DLNA replacement finish proof | PASS — production session fixture | A stale `PLAYING`/position inherited by new URI cannot authorize `FINISHED`; current-generation advancing receiver samples are required. Default ambiguous `STOPPED` policy remains off. |
| DLNA event pump | PASS — real loopback→TUI | Auto-advance-on, opt-out, repeat and end-of-queue fixtures traverse production Session events into the TUI; monotonic fixture time prevents scheduling races. |
| F2 application launcher | PASS — TUI fixture + real PTY render | Auto/grid/list preference persists through Settings; wide grid and compact list share ID-based hit geometry, duplicate names launch by exact ID, icons load only for visible cells. |
| F2 controller labels and Settings viewport | PASS — regression tests | Redundant “NAVEGACIÓN”/“CRUCETA” headings removed from normal controller; 40x18 Settings stays within frame with explicit row scrolling. |
| PTY app gallery images | PASS — current-source controlling PTY | [`castui-lxv-f2-apps-100x40.png`](evidence/castui-lxv-f2-apps-100x40.png) and [`castui-lxv-f2-apps-40x18.png`](evidence/castui-lxv-f2-apps-40x18.png), with raw ANSI. Synthetic ECP/apps/icons only; visual capture did not exercise live key/mouse input. |
| External public-core consumer | PASS — separate module | `testdata/core-consumer` discovers/loads/status/closes without TUI dependencies; no network or credentials. |
| Full suite, vet/build, race | PASS — exact source | Go 1.27.5 `go test -p=1 ./... -count=1 -timeout=180s`, `go vet -p=1 ./...`, `go build -p=1 ./...`; race: `pkg/core`, `internal/dlna`, and selected TUI cases passed. |
| Physical Roku/DLNA, network and terminal graphics | NOT TESTED | No device, LAN or actual receiver used. |
| Hosted exact-SHA CI/Termux/distribution | PASS — `2a67c46ccff877940e4eb8262c2015bb127f7211` | CI 6/6 ([53236586082](https://github.com/Leonisaurov/castui/actions/runs/53236586082)), Termux Runtime 4/4 ([53236586001](https://github.com/Leonisaurov/castui/actions/runs/53236586001)), distribution 5/5 ([53236585995](https://github.com/Leonisaurov/castui/actions/runs/53236585995)). Feature branch only; no merge/release. |

## Phase LXVI — shared concurrent Close result and F2 app grid

| Gate | Status | Evidence / limit |
|---|---|---|
| Core concurrent shutdown | PASS — barrier-backed session fixture | Concurrent/later `Close` waits for teardown and returns the same categorized failure; session `Close` runs exactly once. Successful idempotence, discovery cancellation and shutdown racing late Open are covered. |
| F2 gallery geometry and focus | PASS — TUI fixture | Shared plan drives grid/list viewport, visible range, cell/icon sizes, hit targets, spatial navigation and icon scheduler. Wide posters scale with height; compact remains list; text focus marker is visible without color. |
| F2 synthetic app catalog | PASS — 20-app fixture | Duplicate names retain distinct IDs; “Sin icono” makes an actual synthetic 404 and leaves the name/launch fallback. No hover/resize action launches an app. |
| Current-source PTY output | PASS — real controlling PTY, fixture-only | F2 grid 100x40, compact list 40x18 and controller 100x40; F1 playback 100x40 and 40x18. Raw ANSI and rendered PNGs are in `docs/evidence/castui-lxvi-*`; PTY capture is visual-only. Input and routing are covered separately by deterministic tests. |
| Local full Go suite / vet / build | PASS — Go 1.27.5 | Serial one-job run; full `go test -p=1 ./...`, `go vet -p=1 ./...`, and `go build -p=1 ./...`. Focused core and TUI race runs PASS. |
| Physical Roku/DLNA/TV, owner terminal graphics | NOT TESTED | Synthetic fake sessions and local FFmpeg media only. No physical receiver, LAN, real app catalog or terminal graphics backend was used. Kitty/SIXEL app gallery still uses safe text fallback. |
| Hosted exact-SHA CI/Termux/distribution | PASS — code SHA `9de4e4559c91af53f05f5dd7012763c03fd1086a` | CI 6/6 ([53240646561](https://github.com/Leonisaurov/castui/actions/runs/53240646561)), Termux Runtime 4/4 ([53240646545](https://github.com/Leonisaurov/castui/actions/runs/53240646545)), distribution 5/5 ([53240646555](https://github.com/Leonisaurov/castui/actions/runs/53240646555)); all exact run heads match code SHA. |
| Next slice | NOT STARTED | Owner review of the F2 design checkpoint; only then continue the already planned staged reusable-core extraction and configurable panel layout. |

## Phase LXVII — F2 gallery width budget correction

| Gate | Status | Evidence / limit |
|---|---|---|
| Reproduced cached-artwork overflow | PASS — production model regression | Before fix, 100x40 with 20 cached PNG icons emitted 64 rows; panel width 94/height 58. Root cause: Lip Gloss `Width` includes border/padding but planner used content width, wrapping four-column rows. |
| Shared gallery geometry over size/mode sweep | PASS — 88 deterministic cases | Width 40..140 step 10 × heights 18, 24, 40, 50 × ASCII/Unicode. Twenty cached PNG fixtures use 3 source aspect ratios; last scroll window, visible labels/footer, hit bounds/identity, scheduler equivalence and zero render/resize commands checked. |
| Current-source F2 PTY | PASS — visual capture only | Real controlling PTY output and faithful PNG at 100x40 and 120x45; second row/footer visible and synthetic ID18 “Sin icono” 404 observed. Raw ANSI, render commands and hashes in `docs/evidence/castui-lxvii-gallery-frame.md`. |
| Targeted gallery/grid/launch tests | PASS — Go 1.27.5 | Five focused tests include spatial selection and exact-ID primary click routing. |
| Modular player/remote/files workbench preset | PASS — current increment | Phase LXIX adds a persisted classic/modular selector and one frame plan for player seek, narrow right remote and cached files preview; compact fallback remains classic. |
| Physical Roku/app catalog, LAN, terminal image protocol | NOT TESTED | Synthetic cached artwork and fake ECP only; no device or LAN access. |
| Hosted CI/Termux Runtime/distribution | PASS — exact code SHA `624f6d6cbcdbe556da3d1e9e5a86dc8f87e11e67` | CI 6/6 ([53243766672](https://github.com/LeonisauroV/castui/actions/runs/53243766672)), Termux Runtime 4/4 ([53243766671](https://github.com/LeonisauroV/castui/actions/runs/53243766671)), distribution 5/5 ([53243766673](https://github.com/LeonisauroV/castui/actions/runs/53243766673)); all run heads match code SHA. |

## Phase LXVIII — F2 gallery click coordinates

| Gate | Status | Evidence / limit |
|---|---|---|
| Visible compact/grid app hit targets | PASS — production-model regression | Shared centered panel origin aligns painted apps and hit targets. Clicking visible name/icon routes the exact ID once; blank trailing space and outside clicks do nothing. |
| Width/mode sweep | PASS — deterministic fixtures | 40, 60, 70, 80, 91, 92, 100 and 120 columns; compact list and grid. Coordinates come from rendered lines. Navigation, wheel, resize and outside-click checks pass. |
| Missing-icon fallback | PASS — deterministic fixture | Full-size tile matches its planned footprint, centers the initial, and keeps the full app label visible. |
| Current-source PTY | PASS — visual only | 100x40 grid and centered 60x24 compact list PNG/raw ANSI in `docs/evidence/castui-lxviii-*`. Synthetic catalog/icons only. |
| Full Go suite / race / vet / build | PASS — local Go 1.27.5 | Full suite, targeted TUI race, vet and build under one-job/1-GiB cap. Exact commands are in `docs/evidence/castui-lxviii-hit-test.md`. |
| Physical receiver, LAN, real catalog and hardware terminal graphics | NOT TESTED | No receiver, LAN or physical terminal was used. |
| Hosted exact-SHA CI/Termux/distribution | PASS — code SHA `a687cd99e0f9d761bd66bd057791781499d7e631` | CI 6/6 ([53246922040](https://github.com/LeonisauroV/castui/actions/runs/53246922040)), Termux Runtime 4/4 ([53246922026](https://github.com/LeonisauroV/castui/actions/runs/53246922026)), distribution 5/5 ([53246921995](https://github.com/LeonisauroV/castui/actions/runs/53246921995)); all 15 jobs completed successfully at the exact code SHA. |
| Modular player/controller/files workbench | PASS — Phase LXIX | Shared frame plan positions player seek, narrow remote hit layout and cached files preview; compact fallback stays in the existing player. |

## Phase LXIX — modular playback workbench

| Gate | Status | Evidence / limit |
|---|---|---|
| Grid spacer activation | PASS — production-model regression | Before correction, the blank row after BetaApp launched ID 13. A click on its measured visible label still launches once; the immediately following separator row is inert. |
| Persisted workbench choice | PASS — config/settings test | Classic is the backward-compatible default; Appearance can select modular or restore classic; invalid values normalize to classic. Selection performs no remote/session action. |
| Wide shared composition | PASS — deterministic TUI fixture | 100x40 and 120x45 share a player/seek, remote and file-region plan. A remote click routes to the remote adapter and leaves playback position/seek untouched; resize issues no remote command. |
| Compact fallback | PASS — deterministic TUI fixture | 60x24 and 40x18 do not activate the modular frame and retain the existing F1 view; resize issues no remote command. |
| Real-source PTY frames | PASS — visual only | Current F1 production view with generated FFmpeg landscape, local loopback Roku fixture and in-memory remote fixture at 100x40, 120x45, 60x24 and 40x18. ANSI + faithful PNGs are in `docs/evidence/castui-lxix/`; input behavior is covered separately. |
| Free drag/drop and panel-specific persistence | NOT IN THIS SLICE | Preset is selectable/resettable; arbitrary movement/resizing is a later, separately qualified edit mode. |
| Physical Roku, DLNA/TV, LAN, device artwork and hardware terminal graphics | NOT TESTED | Only synthetic media, fixtures and a controlling PTY were used. |
| Hosted CI / Termux Runtime / distribution | PASS — exact code SHA `f9243ed93a1fe5c44dfbd5b93229e4be89bd88ca` | CI 6/6 ([53250709708](https://github.com/LeonisauroV/castui/actions/runs/53250709708)), Termux Runtime 4/4 ([53250709650](https://github.com/LeonisauroV/castui/actions/runs/53250709650)), distribution 5/5 ([53250709670](https://github.com/LeonisauroV/castui/actions/runs/53250709670)); every run head equals the tested code SHA. |

## Phase LXX — F1 seek and workbench interaction

| Gate | Status | Evidence / limit |
|---|---|---|
| Seek bar hit row | PASS — production Model/View/Update tests | Geometry is derived from the assembled player text after optional lines. Confirmed and projected progress, unknown/stale state, seek-entry and pending-target rows are covered with an inline remote. Clicking the visible bar begins a drag; the neighboring time/detail row does not. |
| Mouse routing with inline F2 | PASS — deterministic TUI input fixture | F2 only claims actual current remote hits; the F1 bar remains reachable beside it. Existing release/coalescing behavior is unchanged. Mouse is model-tested, not physically tested. |
| Modular files panel | PASS — TUI fixture and controlling PTY | Existing browser cache/navigation; click selects only, Ctrl+F focuses, arrows move, Enter loads the selected synthetic file once. Rendered row is checked against the visible label and no remote calls occur. PTY flow at 100x40; raw ANSI + PNG evidence at 100x40, 120x45, 60x24 and 40x18. |
| Inline controller height and labels | PASS — production frame fixture | Tall workbench uses the full button layout; short Spanish labels remain separated in their cells. Compact fallback remains unchanged. |
| Go suite, race, vet and build | PASS — local Go 1.27.5 | Full `go test -p=1 ./...`, selected TUI race suite, `go vet -p=1 ./...`, `go build -p=1 ./...`, focused regressions and PTY checks. Exact commands are in `docs/evidence/castui-lxx-workbench.md`. |
| Physical devices, terminal mouse/graphics, LAN | NOT TESTED | Only synthetic playback, loopback ECP, in-memory remote and controlling PTY fixtures were used. |
| Hosted exact-SHA CI/Termux/distribution | PASS — code SHA `725098674de3885666b6b16fd9a5ab57f29aeda5` | CI 6/6 ([53254295218](https://github.com/LeonisauroV/castui/actions/runs/53254295218)), Termux Runtime 4/4 ([53254295219](https://github.com/LeonisauroV/castui/actions/runs/53254295219)), distribution 5/5 ([53254295228](https://github.com/LeonisauroV/castui/actions/runs/53254295228)); all 15 jobs completed successfully for the exact code SHA. |
| Next slice | NOT STARTED | Reversible local panel editor: show/hide, move/resize, preview/confirm/cancel/reset, with no device commands during editing; free drag/drop remains later. |

## Phase LXXI — reversible layout editor and interaction boundary

| Gate | Status | Evidence / limit |
|---|---|---|
| Initial seek press geometry | PASS — production model tests | Requires the initial primary press inside the visible progress bar. Cover/gutter, details, remote and neighboring x positions do not start a drag; valid release uses the existing coalesced seek path. |
| Files panel geometry/focus | PASS — production model tests | Files are immediately below the player. Resize invalidates focus and stale hits; hidden/clipped panel uses the full browser fallback. Modal mouse routing precedes panel hits. |
| Reversible editor | PASS — focused config/TUI + PTY | Side, remote width and files height preview; show/hide, confirm/save, cancel and reset. No remote command is emitted while editing. Persisted config is bounded and backward compatible. |
| Current-source PTY | PASS — visual + one interactive flow | Real controlling PTY captures at 100x30,100x40,120x45,60x24,40x18. 100x40 file keyboard flow explicitly loads one synthetic file once; 100x40 editor previews draft with saved geometry unchanged and zero remote commands. Raw ANSI + faithful PNGs in `docs/evidence/castui-lxxi-workbench/`. |
| Local suite, race, vet, build | PASS — Go 1.27.5, workspace cap | `go test -p=1 ./... -count=1 -timeout=180s`, selected TUI race, `go vet -p=1 ./...`, and `go build -p=1 ./...` pass. Detailed output in the evidence report. |
| Hosted exact-SHA CI / Termux / distribution | PASS — exact SHA `153299160c3887bda157443badbec8520a7c4ec5` | CI 6/6 ([53258961891](https://github.com/LeonisauroV/castui/actions/runs/53258961891)), Termux Runtime 4/4 ([53258961935](https://github.com/LeonisauroV/castui/actions/runs/53258961935)), distribution 5/5 ([53258961914](https://github.com/LeonisauroV/castui/actions/runs/53258961914)); all 15 jobs passed with matching exact run head. |
| Physical Roku/Cast/DLNA, LAN, hardware terminal graphics | NOT TESTED | Synthetic fixtures and controlling PTY only. |
| Free drag/drop | NOT STARTED | The keyboard-first editor is reversible; arbitrary drag/drop and further per-panel geometry remain future work. |

## Phase LXXII — responsive editor and remote presentation

| Gate | Status | Evidence / limit |
|---|---|---|
| Editor resized to tiny terminal | PASS — TUI + controlling PTY | At 30x12 and 20x10, the active draft suspends its unavailable controls, visibly shows Escape cancellation, ignores arrow edits and cancels with zero remote commands. |
| Remote height | PASS — config/settings/TUI | Persisted 14–28 cells, default 22; F2 reserves chrome and bounds height to viewport. Home, D-pad, transport, stop/volume, seek and footer stay within computed geometry. |
| Decorative section rows | PASS — setting + rendered geometry | Controller grouping labels default off and Appearance can enable them; optional rows render only when enabled. |
| Gallery spacing and focus | PASS — production view/input test | Dividers default off and are optional. Selected tile has visible side frame on icon lines and a filled label; click targets stay on shared tile geometry. |
| F1/F2/launcher PTY | PASS — visual and fixture interaction | Current-source ANSI/PNG at F1 100x30,100x40,120x45,160x50,200x60,40x18; F2 controller 100x40,120x45,160x50,200x60,40x18; launcher 100x40 and 40x18 with 20 synthetic apps including duplicate names and a called 404 fallback. Tiny editor resize captures 30x12 and 20x10. Artifacts: `docs/evidence/castui-lxxii/`. |
| Kitty/SIXEL gallery placements | NOT TESTED / fallback retained | F2 uses Unicode/text to avoid shared Kitty ID deletion or nonselective SIXEL cleanup. F1 backend is unchanged. No physical graphics protocol claim. |
| Physical device/terminal, LAN | NOT TESTED | Only synthetic FFmpeg, loopback Roku, in-memory remote and controlling PTY. |
| Next slice | NOT STARTED | Protocol-gated remote text entry, deletion and submit for Roku/Android where advertised; no unsupported LG/Samsung controls. |


## Phase LXXII qualification — exact-source checkpoint

Final source SHA `cf48552d9cffa5bc514ea6abd01490a7ee3fc2f7` is pushed to `work/product-maturation-distribution`. The additional test-fixture pictograms are original, generic category drawings only; the test suite and PTY gallery still exercise duplicate names by distinct app IDs and the actual synthetic 404 fallback. The 84 raw ANSI/log/PNG artifacts are verified by `docs/evidence/castui-lxxii/SHA256SUMS`.

The exact-source hosted runs are all green: CI 6/6 (`53264987019`), Termux Runtime 4/4 (`53264986910`), and distribution 5/5 (`53264986841`), 15/15 in total. Local full Go suite, selected TUI race, `go vet` and `go build` also passed. Native Kitty/SIXEL gallery placement and physical Roku/Cast/DLNA/terminal behavior remain NOT TESTED. The next requested slice is protocol-gated remote keyboard text entry/deletion/submit for Roku and Android only, retaining safe fallbacks where adapters do not advertise support.

## Phase LXXIII — protocol-gated remote text and compact editor

| Gate | Status | Evidence / limit |
|---|---|---|
| Suspended editor | PASS — TUI fixture | At 40x18, 30x12 and 20x10, Escape remains active; commit/reset, navigation and mouse cannot mutate/save the draft. Widening resumes the exact draft. No remote commands. |
| F2 height and compact text surface | PASS — TUI + controlling PTY | F2 allocates available height after chrome and reserves a text row/surface. Captures at 160x50 controller and 100x40/40x18 text. |
| Local text editing | PASS — TUI + PTY | Unicode printable text remains local; Ctrl+U, Backspace, bounded byte length, and atomic control/multiline rejection. PTY `Prueba` then Backspace leaves `Prueb`, remote commands=0. |
| Roku ECP direct actions | PASS — loopback adapter/TUI fixtures | Distinct Backspace and Enter endpoints; direct mode requires all exact commands and is opt-in. ECP cannot reveal focused-TV text field, so text capability is PARTIAL and an inline caveat remains. No physical Roku validation. |
| Android IME | PASS — capability fixture | Uses batch CmdText only when IME is negotiated. No inferred remote Backspace/Submit and no claimed direct mode. |
| Failure, cancel and privacy | PASS — TUI fixtures | No automatic retry, direct actions serialized, cancellation/device switch clears queued work and ignores stale results; payload is not logged or persisted. |
| Current-source PTY artifacts | PASS — synthetic | `docs/evidence/castui-lxxiii/`: raw ANSI/log and PNG for F1 modular player/controller/files, F2 controller, and F2 text wide/compact. FFmpeg synthetic MP4 and loopback/in-memory devices only. |
| Full Go suite / race / vet / build | PASS — workspace cap | `go test -p=1 ./... -count=1 -timeout=180s`, selected race, `go vet -p=1 ./...`, and `go build -p=1 ./...`. Detailed command output recorded in the evidence report. |
| Physical devices, TV text focus, LAN and physical terminal graphics | NOT TESTED | No physical device, LAN, or terminal image protocol was used. |
| Next slice | NOT STARTED | Explicit pointer-driven panel move/resize inside reversible editor; keep preview/confirm/cancel and shared hit geometry. |

## Phase LXXIV — remote text queue and viewport

| Gate | Status | Evidence / limit |
|---|---|---|
| Oversized direct paste | PASS — production TUI model | A 300-rune terminal event is rejected atomically before enqueue or ECP send; the notice says no text was sent. Exact 256-rune capacity is accepted once, and a later event is rejected without truncation or duplicate actions. |
| Local text viewport | PASS — TUI layout tests | Trailing view keeps cursor/end of text visible within cell width, on grapheme boundaries for emoji, combining marks and CJK; buffer itself remains intact. Production views stay within 30x12, 40x18, 100x40 and 160x50 after resize. |
| Controller spacing | PASS — production frame regression | Dedicated F2 caps body at 32 rows; control hit geometry remains shared and ordered with rendering. |
| PTY evidence | PASS — synthetic, visual evidence only | `docs/evidence/castui-lxxiv/` contains current PTY ANSI/log/PNG captures; direct model frame assertion shows no stray `2` adjacent to the player title, while raster output still shows it. No independent terminal emulator was available, so physical rendering is unqualified. |
| Full Go suite, focused race, vet/build | PASS — local capped environment | `go test -p=1 ./... -count=1 -timeout=180s`, focused `-race`, `go vet -p=1 ./...`, `go build -p=1 ./...`; command details in the evidence report. |
| Physical Roku/Android, terminal mouse/font/graphics, LAN | NOT TESTED | Synthetic sessions and local controlling PTYs only. |
| Next slice | NOT STARTED | Pointer-driven move/resize in the existing reversible editor; keep preview/confirm/cancel/reset, shared geometry and no device actions. |

Phase LXXIV exact source `ee01443715212aa4b8717393816a1b1c2b0d895c` passed hosted CI
6/6 ([53273352188](https://github.com/LeonisauroV/castui/actions/runs/53273352188)),
Termux Runtime 4/4 ([53273352195](https://github.com/LeonisauroV/castui/actions/runs/53273352195)),
and distribution 5/5 ([53273352190](https://github.com/LeonisauroV/castui/actions/runs/53273352190));
all 15 jobs have that exact head SHA. A docs-only follow-up records this result.

## Phase LXXV — pointer-driven reversible layout editing

| Gate | Status | Evidence / limit |
|---|---|---|
| Local Unicode Backspace | PASS — production TUI test | One Backspace removes the complete grapheme for decomposed acute accent, a flag, and a joined emoji. Local buffer only; zero remote actions. |
| Mouse layout editor | PASS — production Model.Update/View | Primary drag moves remote left/right, adjusts controller width/height and file-panel height. Shared rendered-row hit detection; checkbox/reset/save/cancel actions only inside their visible labels. |
| Reversible persistence | PASS — config/TUI fixture | Draft changes do not save until Save. Cancel discards, reset is draft-only, Save/reload persists normalized settings and live workbench geometry matches. |
| Input safety | PASS — production model tests | Right/middle/outside clicks are inert. Key input and resize clear capture; late releases cannot apply changes. Compact suspended editor permits Escape only. Zero remote commands during pointer edits, resizing, cancellation and stale release. |
| Controlling PTY | PASS — synthetic fixtures | Before/after 100x40 ANSI+PNG show width 32→40 from injected SGR mouse drag; saved width remains unchanged and remote commands=0. 40x18 screenshot shows suspended editor and visible Escape. Raster is from captured ANSI, not a physical terminal photograph. |
| Local Go test/race/vet/build | PASS — Go 1.27.5 Linux amd64, 1 worker / 1 GiB | Full suite; focused TUI race; `go vet -p=1 ./...`; `go build -p=1 ./...`. Exact command/output: [`docs/evidence/castui-lxxv/README.md`](evidence/castui-lxxv/README.md). |
| Physical mouse/terminal, receiver, LAN, Kitty/SIXEL | NOT TESTED | PTY and synthetic/local fixtures only. |
| Hosted exact-source CI / Termux Runtime / distribution | PASS — 15/15 jobs | Code SHA `e07207dcd97ace81eca19281256d810dcfedbe39`: CI 6/6 ([53277697415](https://github.com/LeonisauroV/castui/actions/runs/53277697415)), Termux Runtime 4/4 ([53277697318](https://github.com/LeonisauroV/castui/actions/runs/53277697318)), distribution 5/5 ([53277697362](https://github.com/LeonisauroV/castui/actions/runs/53277697362)); exact run heads match. |
| Next slice | NOT STARTED | Add/reorder independent modules within the same reversible editor and shared geometry/input ownership. Free-form drag/drop remains separate. |

## Phase LXXVI — visual layout preview and drag recovery

| Gate | Status | Evidence / limit |
|---|---|---|
| Schematic editor | PASS — production model | Actual panel order/relative widths derive from the same horizontal workbench plan as the live frame. `[M]`, `[W]`, `[R]`, `[F]` preview handles route to side/width/remote-height/files-height draft changes. |
| Drag reversal/capture loss | PASS — deterministic model tests | Return-to-origin and neutral-side zone restore pointer-down snapshot; lost primary-button motion cancels and restores. No click action is triggered by a completed drag. |
| Compact controls | PASS — production view + PTY | 60x24 keeps Save/Reset/Cancel visible. Below width 60 or height 24, editing suspends with visible Escape; 48x16 PTY exercises cancel. Tests include 60x17. |
| Persistence and no device side effects | PASS — production model/config/PTY | Draft and preview remain local; keyboard confirmation saves/reloads width 34; PTY mouse preview changes 32→40 but persisted width remains 32; device commands=0. |
| PTY evidence | PASS — synthetic | Before, preview, SGR mouse, save/reload, 60x24 and 160x50 raw ANSI/log and PNG replays are versioned in `docs/evidence/castui-lxxvi/`. Not a physical terminal photo. |
| Go suite/race/vet/build | PASS — workspace cap | Full suite and focused editor/workbench race; exact commands/output in evidence README. |
| Exact-SHA hosted qualification | PASS — 15/15 | Code SHA `0ba72f47a0c4d24e58cb41e2e4f8dea02cea3b57`: [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/53282270209), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/53282270240), and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/53282270227). |
| Physical devices and terminal graphics | NOT TESTED | No physical Roku/Cast/DLNA, LAN, Kitty/SIXEL, or owner terminal used. |
| Next slice | NOT STARTED | Add an Apps workbench module with independent visibility/selection; preserve app identity, scroll, selection, and remote target; no launch while editing. Free drag/drop remains separate. |

## Phase LXXVII — compact-accurate editor and Apps module

| Gate | Status | Evidence / limit |
|---|---|---|
| Compact preview / shared geometry | PASS — production editor model | Resize to 60x24 and 80x28 labels the actual fallback. Width handle follows the real shared edge on either side. Remote height remains independent of player height. |
| Apps module | PASS — config/TUI model | Optional hidden/left/right module, persisted width, side-by-side with Files or full lower area when Files is hidden; target is bound to device ID, protocol and endpoint. |
| Stable app selection / launch | PASS — production Model.Update/View | Duplicate display names remain distinct by app ID. Scroll/focus/resize do not launch; stale targets, non-primary and chrome clicks are inert. A primary click selects/focuses a visible app; Enter launches the selected ID exactly once. |
| Editor safety | PASS — production editor tests | App placement/width remain draft until explicit save; resize return-to-origin restores snapshot; editing sends no remote commands. |
| PTY evidence | PASS — synthetic current-source | 120x45 modular Apps and editor ANSI/log plus PNG replay under `docs/evidence/castui-lxxvii/`; no physical display claim. |
| Physical device / terminal / native graphics | NOT TESTED | Roku, Cast, DLNA, LAN, physical mouse, Kitty/SIXEL gallery placements. |
| Exact-SHA hosted qualification | PASS — 15/15 | Code SHA `f9e34b63566a8d880c1ee34afd038533d1f58014`: CI 6/6 [53288530196](https://github.com/LeonisauroV/castui/actions/runs/53288530196), Termux Runtime 4/4 [53288530195](https://github.com/LeonisauroV/castui/actions/runs/53288530195), distribution 5/5 [53288530145](https://github.com/LeonisauroV/castui/actions/runs/53288530145). |
| Next slice | DONE | Phase LXXVIII: exclusive embedded focus, click-select/Enter-launch, friendly remote target, and visible cached Apps presentation. Native Kitty/SIXEL multi-placement remains deferred. |


## Phase LXXVIII — embedded focus and Apps presentation

| Gate | Status | Evidence / limit |
|---|---|---|
| Exclusive Files/Apps focus | PASS — production Model.Update | Reproduced file-click and Ctrl+F focus transfer from Apps then Enter; stale app is not launched. Tab/Shift+Tab, Space, Escape, resize and workspace-switch regressions pass. |
| App activation | PASS — production Model.Update | Primary click selects/focuses only. Enter launches the selected stable app ID exactly once. Duplicate names are not used as identity. |
| Apps destination and cache | PASS — TUI fixture | Friendly remote name shown; existing device/protocol/endpoint/app-scoped F2 cache reused. No network I/O in render; scheduler sees only the same bounded card range as the view/hits. |
| Layout and fallback | PASS — production frame | 120x45 shows the wide icon gallery; 40x18 uses compact list. Missing icon stays a bounded text/initial fallback. |
| PTY evidence | PASS — synthetic/loopback | Raw ANSI, test logs, PNG replay, and SHA-256 manifest under `docs/evidence/castui-lxxviii/`. F1 modular/compact and F2 wide/compact; F2 fixture includes 20 apps and loopback HTTP 404 for ID18. PNGs are not physical photos. |
| Full Go, race, vet, build | PASS — local Go 1.27.5, Linux amd64 | Serial full suite, selected workbench/PTy race suite, vet and build passed under 1 worker / 1 GiB. Exact commands/output in the evidence README. |
| Hosted CI / Termux Runtime / distribution | PENDING | Qualify the exact pushed source SHA; record all run IDs and results after completion. |
| Physical receiver, LAN, terminal graphics, Kitty/SIXEL | NOT TESTED | Synthetic/loopback fixtures and controlling PTYs only. |
| Next slice | READY | Add/reorder independent workbench modules in the reversible editor, retaining shared geometry and exclusive input ownership; native Kitty/SIXEL placement remains a separate cleanup/lifecycle gate. |
