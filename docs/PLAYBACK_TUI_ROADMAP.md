# Owner priorities after Phase XXVII

This sequence supersedes earlier scheduling in PROGRESS, the matrix and
the historical master plan. Keep each checkpoint separate on
`work/product-maturation-distribution`. Record the exact tested SHA and
existing CI, distribution and Termux Runtime run links on the coordination
board. Use isolated fixtures, injected clocks and synthetic terminal input.
No discovery on a real LAN, physical receiver, Cast AVD, owner installation,
merge or release. Leave physical qualification explicitly NOT TESTED.

1. **Playback clock and seek.** Roku seek/progress is implemented in Phase
   XXVII with fixtures; continue with natural queue completion and exact
   `FINISHED` ownership across Cast, DLNA and Roku as part of item 2. Track authoritative
   samples per device and media session, reject stale observations, bound
   monotonic interpolation to PLAYING and freeze PAUSED/BUFFERING/IDLE.
   Show unknown or stale progress honestly. Fine/coarse seek shortcuts are
   editable in Settings; `ctrl+g` accepts a percentage or timestamp. Pointer
   press and drag preview, then release queues one debounced command. Preserve
   the latest intention and reconcile pending, failure and confirmation
   against actual backend status. Exercise unsupported transports and source
   changes. Keep terminal capture evidence explicit: fixture TUI assertions do
   not qualify an owner terminal or physical receiver.
2. **Queue.** Default automatic advance ON including legacy configurations.
   Persist a discoverable Settings toggle atomically. Keep manual n when off.
   Exactly one advance on confirmed owned natural completion. Exercise repeat,
   end of queue, external takeover, stop/error, IDLE and silent transports.
   Never infer completion from position alone or start on playlist restore.
3. **Isolated migration.** Verify latest stable charm.land/bubbletea/v2,
   lipgloss/v2 and optional Bubbles v2 releases, module Go floors, official
   upgrade guide and platform compatibility. Preserve keyboard, focus, mouse
   click/wheel/drag, Unicode/ASCII, Kitty/SIXEL, responsive layouts, tests,
   NDK and Termux gates. Verify minimum Go in hosted CI.
4. **TUI quality.** Check available design, Bubble Tea and mouse skills
   (including mousebot), owner repositories and official terminal references.
   Document actual sources used. Improve hierarchy, density, tabs, focus,
   visible shortcuts, Settings discoverability and scroll on every screen.
   Capture real fixture terminal frames or PTY transcripts at compact,
   medium and wide sizes with deterministic keyboard/mouse snapshots.

Android credential signer and certificate integration stays separate,
fail-closed and contingent on a supported provider and consent lifecycle.

## Investigation notes and reference candidates

Reproduce overlapping relative seeks in the old TUI, Roku's approximate
10-second Fwd/Rev keypresses and optimistic state, DLNA's zero-position
fallback and missing AutoAdvance, and ownership changes before FINISHED.
Never issue an unbounded Roku keypress sequence or present approximation
as confirmed absolute position. Keep DLNA natural-end criteria conservative.

Verify publisher, revision, license and actual content before using external
guidance. Review [Microsoft tui-test](https://github.com/microsoft/tui-test/blob/main/SKILL.md),
[Bubble Tea releases](https://github.com/charmbracelet/bubbletea/releases),
[upgrade guide](https://github.com/charmbracelet/bubbletea/blob/main/UPGRADE_GUIDE_V2.md)
and [Bubbles](https://github.com/charmbracelet/bubbles). No automatic external
script execution or unreviewed installation.

**Confirmed affected receiver: Roku.** Reproduce all three reports (coarse
seeks, frozen elapsed display during video and missing next-item load)
first with Media Assistant and legacy PlayOnRoku/ECP fixtures. Check the
official ECP contract, distinguish missing samples from reported zero,
and trace temporary pause, ownership loss and duplicate finish handling.
DLNA queue progression is a separate sender-side decision based on strong
evidence that the owned URI ended naturally.

Phase XXVII seek evidence: ECP's `/query/media-player` millisecond position
is authoritative when present, including zero. Media Assistant Fwd/Rev fixture
behavior is approximately ten seconds per key; ECP does not document an
absolute-seek command. The TUI sends a single debounced latest intent, caps a
gesture at 60 seconds, requires session ownership and reports pending/error or
stale/unknown state. Legacy PlayOnRoku is marked seek-incapable. The real Roku,
actual installed receiver app, real seek precision, and physical terminal are
NOT TESTED. See `docs/PROGRESS.md` for the exact local and hosted evidence.

Phase XXVIII closes an adversarial confirmation bug: `ProgressAt` intentionally
retains the raw observation alongside its display projection, and TUI seek
confirmation/history read the observed sample only. Tests cover the reported
24s → projected 28s → target 30s false positive, out-of-order samples, missing
versus explicit-zero position, and cancellation while the transport command is
still in flight. Exact-SHA hosted gates pass for
`dc10b54b07c7ef3c709c519b2b43d8400a418a07`: CI 5/5
([52924514744](https://github.com/Leonisaurov/castui/actions/runs/52924514744)),
distribution 5/5
([52924514655](https://github.com/Leonisaurov/castui/actions/runs/52924514655)),
and Termux Runtime 4/4
([52924514758](https://github.com/Leonisaurov/castui/actions/runs/52924514758)).
Do not begin automatic queue advance until this slice is green. The queue slice
must first retain owned playback generation/media identity across Roku's
`ownLoaded` cleanup and the TUI's ownership/URL synchronization, then deduplicate
one natural `FINISHED` while excluding stop, failure, takeover, replacement and
ambiguous completion. DLNA can advance from strong, session-owned URI-end
evidence even though the receiver has no native AutoAdvance capability.

## Phase XXIX — owned completion and default queue advance

Queue completion now uses a monotonically increasing CastUI load generation.
Adapters carry that generation only while the observed playback matches the
owned session: Cast requires the owned content and media session, Roku captures
the generation before `ownLoaded` is cleared on terminal ECP state, and DLNA
requires the owned current URI. The TUI accepts a finish only for its current
generation and deduplicates by that generation, so a repeated URL or receiver
media-session ID cannot make a stale finish advance a replacement load.

The preference defaults ON when absent (including old config files), is saved
atomically, and is available as the first row in Settings. Turning it off
leaves manual `n` available. Queue restore does not start media. Repeat-one,
repeat-all, end-of-queue, manual stop, errors, load failure, external takeover,
stale events, and duplicate events remain guarded by existing queue/ownership
rules.

Roku Media Assistant ECP now emits a natural finish only for a still-owned
Media Assistant plugin, after two end-position polls; the immutable load token
is copied into the terminal event before ownership cleanup. An external
same-duration playback is not enough to claim completion. The ECP protocol
fixture cannot prove content URI identity when an external sender replaces
content inside the same app/plugin, so this exact case remains ambiguous and
must not be promoted to hardware certainty.

DLNA performs sender-side queue loading only when the exact owned URI remains
current, transport reports STOPPED after a previously confirmed PLAYING state,
position is fresh and within two seconds of a known duration, startup is not
pending, and the owned generation has not finished already. Explicit Stop
clears ownership first. Generic STOPPED, unknown time, replacement URI, errors,
and ambiguous transitions do not advance.

Fixture evidence includes a full Roku ECP `httptest` → real `roku.Session`
FINISHED → Bubble Tea TUI → next `Load` path, plus unknown-position bookmark
preservation, explicit zero, stale history, duplicate/stale finish, same-URL
reload, external same-duration Roku, manual stop, failure, queue end, repeat,
legacy config and persisted opt-out. Exact code SHA
`d359d6c39b488506d4125b91bac2a0c5f3d40036` passed CI 5/5 (`52927842148`),
Termux Runtime 4/4 (`52927842116`) and distribution 5/5 (`52927842143`).
Physical Roku, Cast and DLNA receivers and owner terminal interaction remain
NOT TESTED. See `docs/PROGRESS.md` for links and local commands.

Next isolated increment: verify current official Bubble Tea v2 / Lip Gloss v2
and optional Bubbles v2 releases, Go floors and supported platforms; migrate
only after the queue checkpoint is qualified. Follow with interactive TUI
quality and real fixture-terminal/PTY evidence at compact, medium and wide
sizes.
