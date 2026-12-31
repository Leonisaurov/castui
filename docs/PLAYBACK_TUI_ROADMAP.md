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
