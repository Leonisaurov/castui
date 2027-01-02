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
3. **Isolated migration — complete in Phase XXXI.** Bubble Tea v2.4.2 and
   Lip Gloss v2.1.2 are pinned with Go 1.26.0 as the declared floor; CI checks
   that exact minimum as well as Go 1.27.5. Bubbles v2 is not needed by the
   current UI. Keyboard, focus, typed mouse events, Unicode/ASCII and
   responsive layout fixtures remain covered. A deterministic fixture ran in
   a real 40x18 Linux PTY; owner terminal, Kitty/SIXEL and physical mouse
   behavior remain NOT TESTED.
4. **TUI quality and app gallery — complete in Phase LXIII.** F2 widens its controller
   and D-pad at wide sizes, translates core action labels, and retains a
   deliberate compact layout. Roku app icons come only from the official ECP
   `/query/icon/<APP_ID>` route on the open verified endpoint. Fetch only
   visible rows asynchronously; bind in-memory cache entries to device,
   protocol, endpoint, app ID and remote generation; reject redirects,
   unsupported content, oversized bodies/dimensions and stale replies. Other
   protocols keep text initials until an implemented local icon capability is
   verified. Kitty/SIXEL and Unicode output depend on the selected terminal
   backend; physical rendering is not inferred. Current-code PTY captures and
   fixture results are recorded in the Phase LXI evidence section of
   `docs/PROGRESS.md`. The gallery falls back to text/Unicode when Kitty/SIXEL
   is configured because per-row placements lack a portable selective cleanup
   contract. F1 keeps its selected backend. Eleanor explicitly authorized the
   first reusable-core extraction slice; owner terminal review is not a gate
   for this synthetic/headless API work.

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
ambiguous completion. Phase XXIX implemented the owned queue and Phase XXX
records adversarial corrections; current DLNA polling still cannot attribute
STOPPED to natural completion and therefore does not auto-advance.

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

DLNA's standard polled transport state exposes STOPPED but does not establish
whether a user, controller, or natural completion caused it. Do not emit a
natural FINISHED or sender-side next Load from STOPPED, even at the reported
track duration; `ERROR_OCCURRED` remains ERROR. DLNA auto-advance stays
unsupported until the adapter has an authoritative natural-end signal that
also proves the same owned URI/generation. This avoids treating a remote stop
near the end as permission to replace playback.

Fixture evidence includes a full Roku ECP `httptest` → real `roku.Session`
FINISHED → Bubble Tea TUI → next `Load` path, plus unknown-position bookmark
preservation, explicit zero, stale history, duplicate/stale finish, same-URL
reload, external same-duration Roku, manual stop, failure, queue end, repeat,
legacy config and persisted opt-out. Exact code SHA
`d359d6c39b488506d4125b91bac2a0c5f3d40036` passed CI 5/5 (`52927842148`),
Termux Runtime 4/4 (`52927842116`) and distribution 5/5 (`52927842143`).
Physical Roku, Cast and DLNA receivers and owner terminal interaction remain
NOT TESTED. See `docs/PROGRESS.md` for links and local commands.


## Phase XXX — adversarial natural-finish guards

The independent audit supplied four local tests. Before the correction, the
Cast adapter attached owned generation 23 to different content reusing media
session ID 7; DLNA rewrote `ERROR_OCCURRED` into FINISHED; and a Roku `close` at
11/100 seconds emitted FINISHED. The stale-generation TUI control already
passed and remains protected.

Cast now attaches a load generation only when both media session ID and
explicit `contentId` match. A sparse status for the same content keeps its
observed metadata; a replacement content ID keeps the replacement metadata and
never revives the prior generation through a sparse follow-up.

Roku close is eligible only with a fresh known ECP position within 2 seconds of
a known duration, prior observed PLAYING, the Media Assistant app and plugin
still matching, the same load epoch/generation, and no Stop in flight. Polls
carry an epoch from before the HTTP request; a result that returns after a new
Load or Stop is discarded. Early/unknown-position close, external same-duration
playback and a close lookup racing replacement are not FINISHED.

DLNA cannot distinguish natural completion from a controller STOPPED at or near
the end through its current polling contract. It now emits no natural FINISHED
from STOPPED, even for its owned URI at duration. `ERROR_OCCURRED` remains
ERROR. Sender-side DLNA auto-advance is unsupported until an authoritative
natural-end signal with current URI/generation identity is available.

The audit repro tests are retained alongside regressions. Full local tests, vet and build pass. Exact code SHA
`35f6ee8ae0b000337b3f6215076e2edfc04b303b` passed CI 5/5
(`52930278395`), Termux Runtime 4/4 (`52930278414`) and distribution 5/5
(`52930278559`). Physical protocol devices and real terminal interaction
remain NOT TESTED. See `docs/PROGRESS.md` for commands and links.

Phase XXXI completed the Bubble Tea v2 migration after the queue checkpoint
was qualified. Next: investigate cancelable, bounded Roku long-distance seek
with receiver re-observation, then continue TUI visual polish and PTY evidence
across compact, medium and wide sizes.

## Phase XXXII checkpoint — v2 key regressions and Roku trickplay recovery

Phase XXXI's migration is extended with real v2 Space-message regressions and
legacy space-binding normalization. Key release is not needed for safety.
Roku seek stays coalesced and capped at six 10-second ECP Fwd/Rev keypresses;
fresh status is delivered during seek, cancellation and replacement are checked
between steps, and a single state correction is permitted only after fresh
owned-session ECP verification. If state cannot be confirmed, progress becomes
unknown/stale. Fixtures cover delayed Fwd, repeats, release, pause observation,
interruption, stop, close, replacement and late replies.

Exact code SHA `f6178cc51e709d13bfc7a11febd90ec393f871ff`; hosted CI 6/6
(`52938631272`), Runtime 4/4 (`52938631356`), Distribution 5/5
(`52938631336`), all successful on this exact SHA.
The PTY capture is in `docs/evidence/bubbletea-v2-space-settings-resize-mouse-40x18-to-100x40.ansi`.
No Roku hardware or physical mouse was used. The next playback slice is
long-distance Roku seeking with bounded batches and receiver re-observation;
then responsive TUI polish. DLNA STOPPED remains ambiguous.


## Phase XXXIII checkpoint — finite long seek and final-key race

The prior six-key/60s gesture limit is replaced by bounded receiver-paced
batches. Each Roku batch contains at most three approximate 10s keys; after
100ms with no input, CastUI queries the same owned Media Assistant session and
requires known movement of at least 5s toward the target. The operation has a
120-key total budget and 45s total deadline. Unknown position, no progress,
Stop, close, plugin/Load replacement, or remote Play/Pause cancels it. A stale
refresh cannot overwrite a newer load or stop state. Mode correction is sent
at most once and only when fresh receiver state proves it differs from the
pre-seek mode. TUI outer context is 50s; pending rapid input remains coalesced.

The audit reproducer failed before the fix with one late Play after both Stop
and plugin replacement during the only/last Fwd; the retained tests pass now.
Full local Go suite, vet, build and Roku/TUI race suites pass at code SHA
`bd61b055213c693714e5af37ba3d4c12854e68db`. Hosted exact-SHA CI 6/6
(`52943056317`), Termux Runtime 4/4 (`52943056204`) and Distribution 5/5
(`52943056232`) also pass; exact links and command output are recorded in
`PROGRESS.md`.
Media Assistant ECP fixtures are not physical TV evidence, and 10s steps are
approximate rather than absolute seeking. Next: visual responsive polish across
compact, medium and wide terminal sizes.

## Phase XXXIV checkpoint — seek identity and responsive terminal frames

The long-seek re-observation path now uses the same owned-session identity
comparison as the normal Roku poll path: Media Assistant plugin ID plus a
known duration within 2 seconds of the duration captured for CastUI's load.
A same-plugin observation with a different known duration immediately drops
ownership, invalidates the load epoch and cancels the seek. This is checked at
the first query and after every bounded batch; no more Fwd/Rev or recovery Play
is sent after contradiction. A missing duration is inconclusive: a seek stops
before sending keys and does not promote the observation to ownership. Roku
ECP does not report a content URL or unique item token, so an external item in
the same app with the same duration remains physically indistinguishable.

The main screen drops the optional device rail below 28 rows so compact player
and navigation remain visible. Queue rows truncate to terminal cell width.
Fixture-backed frame assertions cover main, queue, browser and Settings at
40x18, 60x20, 80x24, 100x40 and 120x30 in both Unicode and ASCII modes. A
real isolated PTY run traversed browser, queue and Settings with keyboard,
recorded an SGR mouse click/release, resized across the target sizes, and
captured terminal output in
`docs/evidence/castui-responsive-pty-synthetic-40x18-through-120x30.ansi`.
This is terminal output from a fixture run, not a mockup or receiver evidence.

Physical Roku remains NOT TESTED. The ECP fixture cannot resolve the same-app,
same-duration identity ambiguity and Roku Fwd/Rev remains approximate rather
than absolute. Next: determine whether ECP/Media Assistant exposes any stronger
per-item identity that can safely distinguish such a replacement; retain
fail-closed seek behavior while that evidence is absent.

Code checkpoint `113c377cadcc56083d62408717ab786155c00c29` passed exact-SHA
hosted [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/52945764151),
[Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/52945764137)
and [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/52945764156).
Local full tests, vet, build, Roku/TUI race and the isolated real-PTY capture
also passed; commands are in `docs/PROGRESS.md`.

## Phase XXXV checkpoint — pin selected media identity

The local media server now keeps an open descriptor for the exact regular
file selected by `SetFile`. Replacing or retargeting the original pathname
cannot cause a capability URL to serve different file bytes. Per-request
`SectionReader`s preserve independent concurrent ranges; reload retires the
old descriptor only after active requests finish, and Close releases it after
the same lease boundary. Header size/read and idle keep-alive are bounded
without a full-stream timeout. See `docs/PROGRESS.md` for local commands and
hosted exact-SHA run results.

Official Roku ECP `query/media-player` reports state, position and running
time but no stable current-item identity. Its `contentID` launch parameter is
sender-defined input, not a receiver-side identity. The same-plugin,
same-duration replacement case therefore remains ambiguous; physical Roku
remains NOT TESTED.

## Phase XXXVI — FIFO-safe file open and real PTY evidence

Do not open a special file with blocking `os.Open` before checking its type.
`SetFile` first rejects non-regular paths, uses Unix `O_NONBLOCK` for the open,
then rechecks the descriptor and verifies that it names the same file as the
preliminary stat. This closes the FIFO/symlink-to-FIFO hang without weakening
the pinned-descriptor defense for replacement. Same-inode in-place writes are
not snapshotted; the server does not duplicate media contents.

Actual PTY captures and keyboard/mouse flows now cover Settings, queue and
remote control at 40x18 and 100x40. The backend changed to `none` and was
reloaded from config; a click sent one Pause to a fake remote. Evidence:
`docs/evidence/castui-pty-settings-{40x18,100x40}.png`,
`docs/evidence/castui-pty-queue-{40x18,100x40}.png`, and
`docs/evidence/castui-pty-remote-{40x18,100x40}.png`. These are screenshots of
the running terminal, not composed UI images. Exact commands and two PTY PASS
results are in `docs/PROGRESS.md`. Hardware and receiver playback remain
NOT TESTED. Next is UX refinement against these captures, then exact-SHA
hosted qualification before the following roadmap increment. Source SHA
`735ec4f7be05ba51ea80f9617d051a33c54b09eb` passed CI 6/6
(`52951527236`), Termux Runtime 4/4 (`52951527241`) and distribution 5/5
(`52951527246`); links are in `docs/PROGRESS.md`.

## Phase XXXVII — compact controls and responsive evidence

The remote uses a compact nine-line body when the terminal is at most 20 rows
high. At 40x18, the LCD, D-pad, transport, Stop, volume, mute, sound, seek
progress and brief hint all fit. Compact labels resolve through the existing
configured/glyph-aware button definitions. Settings exposes its four tabs and
scrolls the selected binding into the visible window; the queue uses compact
two-line rows. Hit testing checks the viewport so clipped inline controls do
not activate outside the screen. Unicode/ASCII geometry tests cover visible
and off-viewport hit targets.

The exact 40x18 PTY flow passed with synthetic state: binding 24/24, queue item
two selected, all 18 remote controls reached by Tab, one visible Pause click,
and no command from a click in blank visible space. The fixture resize check
also proves that selected Vol+ remains visible and clickable after model
dimensions change from 100x40 to 40x18. Real terminal screenshots for Settings,
queue and remote are in `docs/evidence/castui-pty-*-after.png`.

Limit: the 40x18 remote PNG predates the final D-pad label-only correction;
the final label set is covered by the compact geometry fixture and was seen in
the live PTY. The Cloud terminal window later drifted from the requested
dimensions to 134x51 during window-manager resizing. The subsequent 100x40 PTY
assertion failed on the actual 134x51 report and is not counted as a pass. The
PNGs were captured before that resize. A clean interactive physical-window resize while
holding a bottom button is not qualified; the deterministic model resize and
the exact compact PTY flow are. Hardware, LAN and receiver behavior remain
NOT TESTED.

Next increment: bounded Roku long-distance seek batches, with receiver
re-observation after each batch, deadline/no-progress cancellation and an
explicit approximate 10-second Fwd/Rev contract. Do not promise absolute
position or mark physical Roku tested.

## Phase XXXVIII — F1 local video artwork and PTY playback proof (VERIFIED)

The F1 playback artwork lookup keeps media-specific and embedded artwork
precedence, with a media-specific sidecar checked before generic `cover` or
`folder` art. If no art is found, videos can use the existing bounded local
ffmpeg thumbnail generator. The `Settings > Appearance > fotograma de vídeo`
preference defaults to `auto` for old and new configs and can be set to `off`.
Missing ffmpeg or an unsupported video keeps the normal fallback tile. No
network access or video-file writes are involved. Artwork work is canceled and
generation/path checked when media changes or playback is cleared.

F1 was exercised in real Linux PTYs at 100x40 and 40x18 with a local loopback
ECP fixture and a synthetic red-frame MP4. The actual frame appeared, the
receiver-confirmed position advanced 10 seconds after a Right key press, and
both bounded fixture runs passed:

```text
CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_EXPECT_SIZE=100x40 ... -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.v
real F1 PTY 100x40 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame
--- PASS: TestPTYF1SyntheticRokuPlayback (16.30s)
PASS

CASTUI_PTY_PLAYBACK=1 CASTUI_PTY_EXPECT_SIZE=40x18 ... -test.run '^TestPTYF1SyntheticRokuPlayback$' -test.v
real F1 PTY 40x18 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame
--- PASS: TestPTYF1SyntheticRokuPlayback (13.15s)
PASS
```

A second F1 PTY flow at 100x40 pressed Right, then clicked the right edge of
the seek bar. The UI showed the pending target, then the loopback ECP status
confirmed `01:40 / 01:40`. Observed seek traffic was finite (`Fwd=9`, `Rev=0`,
`Play=2`, under the 24-key fixture cap). This was a click at the endpoint, not
a verified mouse drag; drag preview/release remains covered by deterministic
TUI tests.

The view visibly showed the 10-second receiver update in both terminal sizes.
The artifact is synthetic and the HTTP ECP fixture is loopback-only. PTY mouse
drag, physical Roku, real media artwork, Kitty/SIXEL and physical terminal
behavior are NOT TESTED in this slice; seek coalescing, preview/release and
fine/coarse limitations remain covered by existing deterministic TUI fixtures.
The selected skills catalog had no Bubble Tea/TUI design or mousebot skill.
This slice follows the official [Bubble Tea v2 migration guide](https://github.com/charmbracelet/bubbletea/blob/main/UPGRADE_GUIDE_V2.md)
and the official [Roku Voice Remote Pro support page](https://support.roku.com/article/learn-about-voice-remote-pro)
and [Roku remote app guide](https://support.roku.com/article/roku-remote-on-your-phone).

Next increment: improve the F2 remote view itself with a clearly separated
D-pad/OK, navigation, replay/transport and volume groups, while rendering only
the controls supported by the selected device. Add configurable layout and
shortcut defaults/settings without branded service shortcuts, then capture
and test actual keyboard and mouse navigation at compact and wide terminal
sizes. Physical Roku remains NOT TESTED.

## Phase XXXIX — F2 remote hierarchy and configurable layout (VERIFIED)

The dedicated F2 surface now expands to a capped 64-cell body on wide
terminals while the inline remote stays narrow. Group rules label navigation,
D-pad, playback, volume and progress so the physical button clusters read
separately. The D-pad/OK remains centered and hit geometry continues to be
computed from the same layout used for rendering. `Settings > Appearance >
diseño remoto` persists `physical` (default) or `compact`; compact keeps the
same capability-gated controls on a short surface. Remote shortcuts remain
editable in `Settings > Teclas` and per-device button labels remain supported
through the existing `remote_layouts` config map. No service shortcuts were
added.

The live F2 Bubble Tea screen was operated in controlling PTYs at both target
sizes with synthetic Roku remote state. At 100x40, the expanded card showed
all group names and Tab/Enter sent one `ok`; at 40x18 the compact card retained
Back/Home/Info, centered D-pad/OK, transport, volume, mute/unmute, status and
progress, and Tab/Enter also sent one `ok`:

```text
real F2 PTY 100x40; remote layout=physical; synthetic explicit commands=[ok]
--- PASS: TestPTYF2RemoteDesign (38.10s)
PASS

real F2 PTY 40x18; remote layout=physical; synthetic explicit commands=[ok]
--- PASS: TestPTYF2RemoteDesign (10.25s)
PASS
```

The 40x18 screen automatically uses the compact geometry even while the saved
preference is `physical`; explicitly choosing `compact` applies that same
surface on wide terminals. Fixture coverage checks resize/geometry, capability
gated controls, ASCII/Unicode, layout persistence and face/hit equivalence.
Mouse dispatch remains covered by the existing geometric/TUI tests and earlier
real PTY Pause click; the latest F2 screenshot flow used keyboard Tab/Enter.
No physical Roku, receiver, mouse, LAN, or streaming service was tested.
The final qualified source checkpoint is `e2b12ffccb75f97e4303a1547b448d73fdff2df7`:
CI 6/6 ([53033012144](https://github.com/Leonisaurov/castui/actions/runs/53033012144)),
Termux Runtime 4/4 ([53033011987](https://github.com/Leonisaurov/castui/actions/runs/53033011987)),
and distribution 5/5 ([53033011979](https://github.com/Leonisaurov/castui/actions/runs/53033011979)), all PASS.
The CI includes Go 1.26.0 minimum, tests, selected race, native build and protocol fixtures.

## Phase XL — Options and Replay command (VERIFIED)

The F2 Options control is displayed with the physical `*` convention and
`CmdReplay` maps to the official Roku ECP `/keypress/InstantReplay` key. The
Replay shortcut defaults to `e` and is editable in `Settings > Teclas`; existing
layout choice and per-device label overrides continue to apply. The playback
row substitutes Replay for Previous only when exact command-level capabilities
advertise Replay. Coarse legacy Transport capability deliberately does not
imply Replay. Loopback tests confirm ECP request routing and unsupported
receivers keep the Previous slot.

Roku ECP exposes no capability query for whether every model/channel implements
the user-visible ten-second replay effect. The fixture verifies only the
official keypress route, not that physical effect. Exact source checkpoint
`02518a6c39f87f6ff85beb8ce21edf1de3e52425` passed hosted CI 6/6
([53035833553](https://github.com/Leonisaurov/castui/actions/runs/53035833553)),
Termux Runtime 4/4
([53035833547](https://github.com/Leonisaurov/castui/actions/runs/53035833547)),
and distribution 5/5
([53035833564](https://github.com/Leonisaurov/castui/actions/runs/53035833564)).

## Phase XLI — short video artwork and bounded Roku F1 seek

FFmpeg thumbnail extraction now retries at the beginning of a clip when its
one-second preview point is beyond EOF. Both attempts share one four-second
deadline and the existing bounded PNG output; extraction remains local and
does not modify the media. Tests cover real synthetic 0.4-second and 2-second
videos and unchanged source bytes. Changing artwork Auto/off invalidates a
pending generated result before applying the new preference; explicit
sidecar/embedded covers remain visible when automatic extraction is disabled.

Roku F1 long drag uses finite batches of at most three approximate 10-second
ECP Fwd presses, reobserves owned receiver status between batches, and stops
on target, unknown position, no progress, timeout, cancellation, or ownership,
epoch, or duration contradiction. The TUI keeps target, estimate, observed
receiver position and sample age distinct. A long F1 drag fixture sought 400
seconds from 10 seconds using 39 Fwd commands, one Play and 17 status queries.
Real Bubble Tea PTY keyboard fixtures at 100x40 and 40x18 showed the generated
synthetic frame and confirmed the finite gesture (one Fwd and one Play each).
These are loopback ECP fixtures, not physical Roku precision evidence.

Local qualification: `bash /tmp/check test ./... -count=1`,
`bash /tmp/check vet ./...` and `bash /tmp/check build ./cmd/castui` passed.
The independent artwork audit archive was SHA-256 checked as
`255d9fbab4161bbd663efba2716540e960ce40709bc7f49be96c6ba65d21ee8d`; its
replacement/privacy test passed, and its 0.4-second thumbnail test changed
from no frame to 1411 PNG bytes. Corrected source SHA
`24c2928b9e74c712c7d1ba0e9777ad834971e612` passed CI 6/6
([53039730023](https://github.com/Leonisaurov/castui/actions/runs/53039730023)),
Termux Runtime 4/4
([53039730015](https://github.com/Leonisaurov/castui/actions/runs/53039730015)),
and distribution 5/5
([53039730067](https://github.com/Leonisaurov/castui/actions/runs/53039730067)).

Next: review this checkpoint, then continue visual F2 remote refinement and
artwork/backend options. Long-seek behavior remains approximate by receiver
key granularity; real Roku hardware, receiver app variants, physical terminal,
Kitty/SIXEL and local-network behavior remain NOT TESTED.

## Phase XLII — global artwork and Spanish F2 terminology

The independent archive `castui-24c292-multitab-artwork-independent.zip` was
materialized and SHA-256 verified (`b104bc0acf570cc4ee78e3724299c6cafb7ae6063f145f478abb71cfd27d28fa`).
Its reproducer showed global artwork `off` cleared active tab A but left the
generated thumbnail in background tab B. The settings reload now cancels and
invalidates pending work for every loaded local video tab, clears generated
frames globally when disabled, and reloads them when enabled. Explicit
sidecar/embedded artwork is preserved. A single model-wide slot limits decoder
concurrency across tabs. Tests cover the independent failure, off and back on
with pending results, late results after tab close, explicit covers, and
ffmpeg failure/fallback. No media file, playback, queue, or origin is changed
by applying the artwork preference.

F2 labels now use Spanish section names and labels for Stop and unmute. The
existing physical-style grouping, explicit command capabilities, per-device
configuration and focus/hit geometry remain intact. On the updated code, a
real 100x40 terminal run sent `ok` to a loopback fixture after both Tab/Enter
and a mouse click. A 40x18 F2 test passed just before this text-only change;
the desktop automation's clipboard paste timed out when attempting a fresh
compact relaunch. Do not treat that older compact capture as evidence of the
new strings. No physical Roku or terminal device was used.

Roku F1 tests now also check three separately completed seek gestures and the
absence of extra remote keypresses after release. Existing bounded gesture,
fresh-position, timeout and Stop-cancellation coverage remains. All Roku
behavior is loopback fixture evidence, not receiver hardware qualification.

Next: continue F2 interaction and capability review from PTY evidence, then
consider further artwork/backend preferences. The following policy remains:
no physical receiver/LAN tests, no claim of absolute precision for Roku's
approximate Fwd/Rev behavior, and no false natural-finish inference for DLNA.
Exact source SHA `8025b42f37d549020dbed125d1c334c0087f06cb` passed `bash
/tmp/check test ./... -count=1`, `bash /tmp/check vet ./...`, and
`bash /tmp/check build ./cmd/castui` under Go 1.27.5/TCR. Hosted results on
that exact push SHA: CI 6/6
([53042649129](https://github.com/Leonisaurov/castui/actions/runs/53042649129)),
Termux Runtime 4/4
([53042649092](https://github.com/Leonisaurov/castui/actions/runs/53042649092)),
distribution packages 5/5
([53042649104](https://github.com/Leonisaurov/castui/actions/runs/53042649104)).
The next increment is a fresh F2 review against capability-reporting
transports, especially visible-control focus and mouse behavior in a new
40x18 PTY run, followed by the per-tab artwork/backend preference review.
Physical Roku, LAN and physical terminal behavior remain NOT TESTED.

## Phase XLIII — F2 focus activates the control shown

The F2 contract is now consistent: Enter and Bubble Tea v2 Space activate the
focused, visible, capability-enabled control. Tab/Shift+Tab and Ctrl+arrows
move focus; plain arrows remain direct D-pad inputs. Focus is reconciled after
capability or viewport changes. Mouse clicks and keyboard activation use the
same visible hit target. The audit reproducer and real PTY flow passed at
40x18 and 100x40 with exact synthetic commands `[left down home]` from two
keyboard activations and a Home click. See `docs/PROGRESS.md` Phase XLIII for
commands and evidence. PNG export from the terminal shell was unavailable
because it cannot access the desktop X server; the live terminal frames were
observed directly and no durable screenshot artifact is claimed.

Next: review per-tab artwork/backend preferences against the already-fixed
global Auto/off behavior. Physical Roku and physical terminal behavior remain
NOT TESTED.

## Phase XLIV — F2 primary mouse semantics

Right/middle clicks no longer activate remote controls, and release/wheel remain
non-activating. Resize and target changes clear stale hit geometry. Focal and
full TUI package tests pass; 100x40 PTY is confirmed, while fresh 40x18 desktop
PTY interaction remains NOT TESTED because the automation bridge could not
focus the terminal input. Next planned increment: add explicit stable-device
artwork/backend overrides that inherit current global settings by default,
without recreating sessions or changing playback/queue.

## Phase XLV — explicit stable-device artwork overrides

Global artwork/backend settings remain the defaults. Settings can now override
video-frame extraction and image backend for the current stable physical
identity, with `global` returning a field to inheritance. Endpoint-derived
identity does not enable overrides. Existing config migration stays additive;
media/playback/queue state is untouched. The expanded Appearance group stays
within the 40x18 responsive frame. Config and full `./...` fixture tests pass.

Next: verify visible per-device artwork/backend behavior in compact and wide
real PTY sessions with actual synthetic video frames; then continue F2
capability-aware mouse/focus design. Physical Roku, LAN, and physical terminal
image protocol testing remain NOT TESTED.

## Phase XLVI — real PTY artwork overrides and discovery merge

Phase XLV now has real interactive F1 terminal evidence. In controlled PTYs at
40x18 and 100x40, two ffmpeg-generated clips with distinct red and blue frames
were presented by the production Bubble Tea view. Tab and Shift+Tab switched
the actual rendered frame and view; the test verified stable identity, media
URL, queue and playback state stayed unchanged. Global artwork/backend values
were `off/none`; each stable device explicitly overrode them as `auto/unicode`.
The same PTY sizes passed the F2 keyboard/click fixture with `[left down home]`
and right/middle click rejection. Full run details are in `docs/PROGRESS.md`.

The identity-merge regression proves an added Cast capability does not drop an
existing Android TV Remote device's stable-ID artwork overrides or replace its
active session/media. Provisional identities still cannot save an override.
Browser previews remain intentionally global because they precede device
selection and are not owned by a playback tab.

Next Cloud work should improve Roku seek uncertainty and recovery reporting
using bounded fixture-driven batches. Roku ECP has no current-item token, so
same-app, same-duration external replacement remains indistinguishable and
must stay fail-closed. Physical Roku, LAN, physical terminal image protocol,
and PNG export were NOT TESTED or claimed.

## Phase XLVII — require observed progress before seek recovery

The no-progress path no longer restores PLAYING after Fwd leaves the receiver
paused at the same position. An accepted Fwd followed by HTTP timeout or HTTP
502 may restore the prior Play/Pause mode only if fresh, still-owned ECP status
confirms movement of at least one approximate step toward the requested
target. Otherwise position is frozen as unknown and no Play is sent. Stop,
new media, remote Play/Pause, session replacement and cancellation continue to
invalidate the seek generation; existing ECP fixtures cover these boundaries.

The F1 failure notice directs the user to `r` for a read-only status query.
Real 80x24 PTY flow with a synthetic receiver pressed Right, showed PAUSED at
the confirmed 10s with one Fwd/no Play, refreshed with `r`, then quit. The
single Home belongs to explicit quit cleanup. PTY result and exact commands
are in `docs/PROGRESS.md`; no physical receiver was involved.

Local full-suite/race/vet/build and hosted qualification passed on code SHA
`bc175f48a96d2b9551ace2d8e98b53e7110cf7bb`: [CI 6/6](https://github.com/Leonisaurov/castui/actions/runs/53054967927), [Termux Runtime 4/4](https://github.com/Leonisaurov/castui/actions/runs/53054967971), [distribution 5/5](https://github.com/Leonisaurov/castui/actions/runs/53054967924). See `docs/PROGRESS.md` Phase XLVII for local commands and observed PTY sequence.

Next evidence gate is an owner-supplied Roku/Media Assistant version and
physical test only if an approved receiver is available. Same-plugin,
same-duration external replacement remains unidentifiable in ECP and must
stay fail-closed. Cloud tests cannot establish physical Fwd timing or accuracy.

## Phase XLVIII — plausible progress and visible recovery uncertainty

Fwd/Rev recovery now validates both displacement and distance-to-target. A
fresh sample that jumps too far, moves away from the target, or overshoots it
outside the approximate 5s tolerance cannot authorize automatic mode recovery
or a follow-up batch. Budget exhaustion leaves the receiver mode as observed.
HTTP 4xx is a definite refusal; HTTP 5xx and timeout are ambiguous until fresh
owned status is read.

The TUI retains a known receiver position/state while exposing a separate
recovery-uncertainty marker. A genuinely unknown sample stays labeled unknown.
Both uncertain states offer `r consultar TV`, which requests fresh status only
and sends no playback command.
Independent loopback tests preserve both archived forward/reverse counterexamples,
acknowledged overshoot, budget exhaustion, definite refusal and valid partial
recovery. See Phase XLVIII in `docs/PROGRESS.md` for exact reproducer identity
and qualification status. Cloud device behavior remains synthetic; hardware is
NOT TESTED.

Next viable Cloud slice: continue terminal-facing playback evidence around
the pending/confirmed/uncertain states using the production F1 fixture and
deterministic PTY dimensions, without interpreting fixture output as Roku
hardware accuracy. Any same-plugin/same-duration item identity claim remains
blocked by the ECP protocol's missing item token.

## Phase XLIX — explicit F1 status refresh and PTY proof

F1 `r` now performs a bounded fresh Roku media-player query through an
optional explicit-refresh interface. Background `Status` calls remain cached.
The response is generation-checked, old poll responses are discarded, and
duplicate manual refreshes are coalesced. Unknown receiver position does not
clear seek uncertainty. Compact 40-column text shows `r estado`; wide text
shows `r consultar TV`.

Production Bubble Tea PTY captures at 40x18 and 100x40 demonstrate uncertain
90s state, explicit refresh to confirmed 92s, and a subsequent visible pending
seek. Each recorded one ECP query; no Play, Pause, Stop, seek batch, or queue
mutation was sent by the refresh. `[Home]` occurs on user quit cleanup. Raw
captures are stored under `docs/evidence/roku-refresh/`; the receiver and
media are synthetic loopback fixtures.

Next Cloud slice: add an owner-safe opt-in policy for DLNA when the protocol
cannot distinguish a natural stop from an external/manual stop, with default
behavior remaining fail-closed and deterministic fixture coverage. Do not
infer that policy from a `STOPPED` state alone. ECP still cannot identify a
same-plugin/same-duration replacement, and no fixture establishes physical
Roku timing.

## Phase L — canceled seek query ownership

The query-ordering sequence and the in-flight ownership marker are independent:
an older seek query's defer clears only its own seek-query token, even when a
newer explicit refresh has advanced the response-order sequence. The retained
loopback regression covers delayed transport return after Pause and `r`; the
next scheduled poll must still read and apply the receiver's 93s PLAYING state.

Next implementation slice: DLNA natural-finish policy for ambiguous
`STOPPED`. Keep automatic advancement disabled for that evidence class by
default. If offering an explicit opt-in policy, require a previously owned
URI, known positive duration, fresh position near the end, and successful
transport status, then advance once only; an error, replacement, manual Stop,
or missing/contradictory evidence must never qualify. State clearly that this
opt-in accepts the remaining protocol ambiguity.

The DLNA policy is now implemented under `C` → `5 Avance`, persisted as
`dlna_near_end_stop_as_finish`, and false for absent/legacy settings. The
session emits one `FINISHED` generation only after fresh owner, time and
transport-status checks. The end window is min(max(5 s, 1% of duration),
15 s, 10% of duration); overshoot tolerance is min(max(100 ms, 1%), 2 s).
Zero position is not completion evidence. User Stop clears URI ownership,
pause revokes finish eligibility for that generation, and a later PLAYING poll
cannot restore it; an explicit Play is required. Malformed timestamps, ERROR
and foreign CurrentURI remain non-finishes. The enabled policy deliberately
accepts that DLNA cannot distinguish a foreign/manual STOPPED on the same URI
near its end. Auto-advance still depends on the user's separate queue setting.

Phase LII is implemented: independent repros for zero on a 2-second clip and
late reclassification after an early STOP now pass; duration contradiction,
unknown position, policy toggle and bounded overshoot also have coverage. A
real local HTTP DLNA session now emits its terminal event through the TUI's
production receive command and `Model.Update`; fixtures verify one next Load,
opt-out, repeat-one, queue end and duplicate old-generation event suppression.
Exact SHA `e8d84f20d28cd35ed5532923fbbaa8d64ce6460e` passed CI 6/6, distribution
5/5 and Termux Runtime 4/4. Keep same-URI ambiguity and physical renderer
NOT TESTED status visible.

## Phase LIII — contradictory terminal transition guard

The independent `NO_MEDIA_PRESENT` repro failed on Phase LII by finishing a
load after the renderer had already said there was no media. It now clears the
owned URI/generation finish proof even when stale CurrentURI still echoes the
last Load. Unknown/error state, a failed SOAP observation after PLAYING,
contradictory TrackURI/CurrentURI and contradictory duration during PLAYING
also revoke that proof. Startup TRANSITIONING remains BUFFERING while
`startPending`; a fresh new Load and PLAYING sample still qualify normally.

The production DLNA session → TUI receive pump → next Load, opt-out, repeat-one
and queue-end fixture remains part of the gate. Local full suite, selected
race packages and vet passed. Code SHA
`7442187bd6d50cf211cf22e8f98cd7b22a4d1a6b` passed hosted CI 6/6
([53073679038](https://github.com/Leonisaurov/castui/actions/runs/53073679038)),
Termux Runtime 4/4
([53073679061](https://github.com/Leonisaurov/castui/actions/runs/53073679061)),
and distribution 5/5
([53073679086](https://github.com/Leonisaurov/castui/actions/runs/53073679086));
each run's head SHA matches. No physical receiver or LAN was used. The next
acceptance gate is owner-authorized physical/app validation of DLNA's opt-in
policy. The transport cannot separate a same-URI external STOPPED from a
natural finish, so this limitation remains explicit.

## Phase LIV — require fresh playback proof after seek

An independent loopback test reproduced a false natural finish after
PLAYING at 1s, an explicit seek to 10s, and STOPPED at 10s. The session had
reused the old PLAYING observation. Starting a seek now invalidates that
observation; a fresh receiver-confirmed PLAYING sample is required before
near-end STOPPED can qualify. The test also verifies that a subsequent
explicit Play and fresh PLAYING sample can still qualify one natural finish.
Local full suite, selected race packages and vet pass. Exact code SHA
`083af81701ba4a3b48642ef001cfc3ce11f0097f` passed hosted CI 6/6
([53075079389](https://github.com/Leonisaurov/castui/actions/runs/53075079389)),
Termux Runtime 4/4
([53075079536](https://github.com/Leonisaurov/castui/actions/runs/53075079536)),
and distribution 5/5
([53075079442](https://github.com/Leonisaurov/castui/actions/runs/53075079442));
all run head SHAs match. Physical DLNA validation remains NOT TESTED.

## Phase LVIII — classify nested discovery coverage before endpoint expiry

Roku ECP sweep timeouts, failed Identify work for announced candidates, and
partial DLNA description batches now preserve useful listing observations but
report incomplete coverage to the endpoint lifecycle fan-in. Clean complete
empty scans remain authoritative; unknown coverage is fail-closed. Exact local
and hosted qualification is recorded in `docs/PROGRESS.md` and
`docs/PRODUCT_DEVELOPMENT_MATRIX.md`. This closes the final demonstrated
Cloud-verifiable master-plan gap. Remaining gates are physical/app/platform
checks listed in `docs/BLOCKERS.md`; no additional Cloud feature slice is
scheduled until owner review of that checklist.

## Phase LIX — bounded final playback stability audit

The final Cloud review found no new reproducible defect in DLNA-only fallback,
F1 playback controls, F2 remote separation, queue policy, or the existing
discovery/session lifecycle. Current behavior remains deliberately
conservative: DLNA rejects unadvertised MIME types; ambiguous `STOPPED` is not
a finish by default; the explicit near-end policy remains opt-in because an
external same-URI stop cannot be distinguished; ownership and contradictory
status invalidate completion evidence. The full `internal/dlna` and
`internal/tui` suites and their race-enabled suites passed on the unchanged
code SHA recorded in `docs/PROGRESS.md`. No physical receiver or terminal was
available or tested. The next work is owner-platform validation, not another
Cloud implementation phase.

## Phase LXII — close the reported app-gallery blockers

The 40x18 app page now plans rows after workspace chrome and renders one
footer. App names and launch commands are bound to the selected remote device;
changing or losing that target invalidates icon work. Only visible app rows
schedule icon GETs, with a global per-model concurrency bound, negative-cache
backoff and cancellation. The Roku adapter does not hold its session mutex
across the optional icon network request. These are proven with deterministic
TUI fixtures and a real loopback HTTP barrier.

Current-source F2 app-picker and F1 PTY captures are versioned under
`docs/evidence/castui-8cb1-pty-gallery.md`. F1 uses a generated local MP4 and
a finite ECP seek. Cloud's available Unicode fallback does not show a
recognizable color poster; Kitty/SIXEL and physical Roku remain NOT TESTED.
The next visual acceptance gate is an owner review on a terminal whose image
backend is verified. Do not start core extraction until that gate is reviewed.

## Phase LXIII — F2 app icon lifecycle and color PTY capture

The app gallery uses a safe text/Unicode fallback when Kitty/SIXEL is selected,
because per-row placements can scroll or share bytes and portable selective
cleanup is not established for both protocols. F1 playback remains unchanged
and keeps its configured backend. Multiple gallery rows with identical icon
bytes, compact/wide layout, protocol output suppression, and F1 backend
preservation are covered by regression tests. The optional icon HTTP barrier
teardown is idempotent, including failure unwind.

Current-source real controlling-PTY ANSI and faithful PNG evidence for F1/F2
at 40x18 and 100x40 is in `docs/evidence/castui-9b252-pty-gallery.md`.
F1's color landscape is generated by FFmpeg from a synthetic local MP4. The
fixture child alone unsets inherited `NO_COLOR`; no workspace environment was
changed. Captures are terminal output, not screenshots of a physical terminal.
Physical Roku and Kitty/SIXEL rendering remain NOT TESTED. The next approved
phase is reusable-core extraction, which starts in Phase LXIV below.

## Phase LXIV — first reusable Go core boundary

The first public slice is `github.com/leonisauro/castui/pkg/core`. It exposes
presentation-neutral device snapshots with opaque stable IDs and generic
capabilities; discovery completeness; explicit resolve/open; context-aware
playback session operations and value state/capability snapshots; categorized
safe errors; and idempotent core/session shutdown. It does not export endpoint
addresses, protocol names, raw adapter error text, credentials, playback URLs
in state, or terminal/UI dependencies. `New` is side-effect free with respect
to discovery, network connections and credential stores.

`internal/playback` now owns Cast/Roku/DLNA connector composition and target
mapping shared by this core and the existing CLI/TUI adapter. The CLI's
`--list-devices` path uses the public API. The external module under
`testdata/core-consumer` imports only `pkg/core` using a local `replace`, runs a
fake headless playback flow, and checks transitive dependencies do not contain
Bubble Tea, Lip Gloss or `internal/tui`.

This is the first increment, not a complete extraction. Remote credential
injection, media-server ownership, queue/history/event policy, and migration of
TUI state and presentation remain separately staged in
`docs/core-architecture.md`. F1/F2 behavior and layout are unchanged. No
physical receiver or LAN is used.
# Phase LXVI checkpoint — core shutdown and F2 gallery (2027-01-02)

The public core lifecycle fix and F2 launcher visual increment are recorded in
`docs/PROGRESS.md` and `docs/PRODUCT_DEVELOPMENT_MATRIX.md`. `Core.Close` now
serializes teardown and shares its final error with concurrent and later
callers. The app grid uses common geometry for painting, navigation, hits,
scroll window and visible icon work; the compact launcher remains a list.

Current-source controlling PTY captures and hashes are in
`docs/evidence/castui-lxvi-pty.md`. They are fixture-only; renderer output is
not a physical terminal screenshot. Roku, DLNA, TV and terminal graphics on
hardware remain NOT TESTED. The next phase is still owner review followed by
the staged public-core extraction and configurable panel layout; this phase
does not implement that layout.

## Phase LXVII checkpoint — gallery frame budget (2027-01-02)

The 100x40 F2 artwork overflow was reproduced from the production model and
fixed by accounting for Lip Gloss border and padding in the outer panel width.
The full size/mode sweep, commands, pre-fix failure, current PTY output and
hashes are in `docs/evidence/castui-lxvii-gallery-frame.md`. Both 100x40 and
120x45 captures show the second row and footer within their PTY frames.

The configurable wide workbench is implemented in Phase LXIX below: player
and artwork upper left, narrow controller right, and cached files below when
the height budget allows. It uses one geometry plan for panel placement, seek
and remote hit routing, with the existing player view as compact fallback.
Physical Roku, real app catalog, LAN and hardware graphics remain NOT TESTED.

## Phase LXVIII checkpoint — gallery click geometry (2027-01-02)

An independent production-model repro found that the compact apps panel at
60x24 was centered while its hit targets used a different origin. Clicking the
painted app name missed; clicking trailing blank space launched it. The panel
is now rendered at its effective planned origin, and list hit bounds cover
only displayed icon/name content. Tests derive click positions from the
rendered text/icon rows across compact and grid widths. A missing-icon tile
keeps its planned footprint and centers its initial.

Current-source controlling PTY captures and local commands are in
`docs/evidence/castui-lxviii-hit-test.md`. Code SHA
`a687cd99e0f9d761bd66bd057791781499d7e631` passed hosted CI 6/6
([53246922040](https://github.com/LeonisauroV/castui/actions/runs/53246922040)),
Termux Runtime 4/4
([53246922026](https://github.com/LeonisauroV/castui/actions/runs/53246922026))
and distribution 5/5
([53246921995](https://github.com/LeonisauroV/castui/actions/runs/53246921995));
all 15 jobs match the exact code SHA. Phase LXIX below implements the modular
wide player/artwork/files composition and narrow right-hand remote with a
shared geometry plan. F1/F2/F3 remain available, with the legacy player view
as compact fallback. No physical device, LAN or terminal graphics protocol
was tested.

## Phase LXIX checkpoint — first modular workbench preset (2027-01-02)

The owner-approved first preset is selectable in Appearance settings and can
be reset to Classic. On terminals at least 100x30 it places the expanded
player/artwork at upper left, the existing compact Roku controller in a
narrow right column, and a read-only preview of already cached files below
the player. It does not initialize a session, query the filesystem or send a
device command when selected or resized. One layout plan records the player,
controller and file rectangles; the child seek and remote hit geometry are
translated from that plan. Arbitrary panel drag/drop and panel-level persisted
size/position are intentionally later work.

The final F2 grid spacer row is outside app hit geometry. A production-model
test uses coordinates measured from the actual rendered BetaApp label and
following blank cell: label launches ID 13 once; separator launches nothing.

Current-source controlling PTY captures with FFmpeg-generated synthetic
landscape, loopback Roku and in-memory remote fixture are versioned in
`docs/evidence/castui-lxix/` (100x40, 120x45, 60x24 and 40x18; raw ANSI and
faithfully rendered PNG). These are local synthetic UI frames, not physical
receiver or terminal validation. Compact terminals preserve the legacy
player view. Exact code `f9243ed93a1fe5c44dfbd5b93229e4be89bd88ca` passed
hosted CI 6/6 ([53250709708](https://github.com/LeonisauroV/castui/actions/runs/53250709708)),
Termux Runtime 4/4 ([53250709650](https://github.com/LeonisauroV/castui/actions/runs/53250709650))
and distribution 5/5 ([53250709670](https://github.com/LeonisauroV/castui/actions/runs/53250709670));
all 15 jobs match that code SHA. Arbitrary panel drag/drop remains the next
separate layout-editing increment.

## Phase LXX checkpoint — F1 seek routing and interactive file panel

The F1 click geometry now tracks the actual row rendered by the player after
optional subtitle, projected/stale receiver detail, pending-target and
seek-entry rows. Inline F2 remotes claim only mouse coordinates accepted by
their current published controls; clicks elsewhere can reach the visible F1
bar, while detail lines and remote whitespace do not start seek. A drag still
coalesces through the existing seek path and completes on release.

The wide workbench file panel now uses the normal browser cache and activation
path. `l` loads the browser’s current directory without leaving the preset;
Ctrl+F toggles file focus, keyboard navigation and parent-directory traversal
reuse browser selection rules, a primary click selects one visible row, and
Enter explicitly opens or plays it once. The remote destination remains
independent from the playback tab. The right-hand controller uses the
available vertical height and non-overlapping labels; compact layouts retain
the existing view.

Evidence, exact commands and real PTY artifacts are in
`docs/evidence/castui-lxx-workbench.md`. The next owner-requested increment is
an explicit reversible panel-edit mode with preview/confirm/cancel/reset,
keyboard-first move/resize and show/hide. The edit model must remain local
until confirmation and must issue no TV/session operations. Free drag/drop is
deferred until the editor’s geometry and persistence have their own tests.

Exact code SHA `725098674de3885666b6b16fd9a5ab57f29aeda5` passed CI 6/6
([53254295218](https://github.com/LeonisauroV/castui/actions/runs/53254295218)),
Termux Runtime 4/4
([53254295219](https://github.com/LeonisauroV/castui/actions/runs/53254295219))
and distribution 5/5
([53254295228](https://github.com/LeonisauroV/castui/actions/runs/53254295228)).
All 15 jobs match the exact code SHA.

## Phase LXXI checkpoint — reversible panel editing

The first reversible layout editor is available from the modular workbench with `e`. It previews local draft geometry; keyboard controls change remote side, remote width and file-panel height, and toggle file/remote visibility. `c` saves, Esc cancels and `r` resets. No device commands are issued by editor input. Shared workbench geometry continues to drive player seek, visible remote controls and file hits. Files sit directly below the player; hidden or clipped file targets do not retain focus across resize and the file shortcut falls back to the full browser.

The seek press must begin within the rendered progress-bar x range. Only a valid drag is clamped afterward. Artwork, detail rows, gaps and remote area do not initiate seek. Regression tests use coordinates read from production-rendered lines and cover resize cancellation, projected progress, inline remote and hidden-file/modal routing.

Fresh controlling PTY ANSI/PNG captures for 100x30, 100x40, 120x45, 60x24 and 40x18, including an actual editor interaction, are documented in `docs/evidence/castui-lxxi-layout-editor.md`. Captures use synthetic media, a loopback Roku fixture and an in-memory remote. The old status overlap was an ANSI evidence-renderer CSI J handling issue; the converter fix and fresh clean frame are recorded. These are faithful PTY renderings, not photos of a hardware terminal.

Local verification: full Go suite, selected race, vet and build pass. Source SHA `153299160c3887bda157443badbec8520a7c4ec5` is pushed on the product branch. Hosted exact-SHA CI 6/6 (run 53258961891), Termux Runtime 4/4 (run 53258961935) and distribution 5/5 (run 53258961914) passed; all 15 jobs match the code SHA. No merge/release or physical validation.

Next: review the editor interaction and evidence, then add any further panel move/resize operations only through the same reversible draft and shared geometry. Free drag/drop remains deferred until keyboard and mouse geometry, persistence failure, cancellation and compact fallback are separately covered. GUI/APK/FFI are out of scope.

## Phase LXXII checkpoint — responsive editor and remote presentation

The editor detects a resize below 48x16 while active, suspends all edit
controls, renders a visible Escape cancellation instruction, ignores hidden
actions, and cancels the draft without touching a device. A 120x45 controlling
PTY was resized to 30x12 and 20x10 while edit mode was open.

The remote panel height is a persisted 14–28-cell preference, default 22.
F2 caps it to available height after heading and footer. Controller section
labels and gallery dividers default off and can be toggled in Appearance; the
remote layout and grid click geometry use the same render plan. Gallery focus
edges span the icon rows as well as the filled app-name row. F2 app tiles
continue to use Unicode/text fallback when Kitty or SIXEL is selected, because
multi-placement cleanup and native terminal behavior have not been qualified.

See [`docs/evidence/castui-lxxii-responsive-editor-and-remote.md`](evidence/castui-lxxii-responsive-editor-and-remote.md) and the versioned current-source ANSI/PNG set in `docs/evidence/castui-lxxii/`. F1/F2, launcher, and tiny editor real controlling-PTY captures use synthetic media, loopback Roku, and in-memory app fixtures. No physical terminal or device validation is claimed.

Next: protocol-gated keyboard text entry/deletion/submit for Roku and Android adapters only when their capabilities support it. Preserve local backspace, no synthetic LG/Samsung controls, and independent remote/playback identity.


## Phase LXXII qualification — exact-source checkpoint

Final source SHA `cf48552d9cffa5bc514ea6abd01490a7ee3fc2f7` is pushed to `work/product-maturation-distribution`. The additional test-fixture pictograms are original, generic category drawings only; the test suite and PTY gallery still exercise duplicate names by distinct app IDs and the actual synthetic 404 fallback. The 84 raw ANSI/log/PNG artifacts are verified by `docs/evidence/castui-lxxii/SHA256SUMS`.

The exact-source hosted runs are all green: CI 6/6 (`53264987019`), Termux Runtime 4/4 (`53264986910`), and distribution 5/5 (`53264986841`), 15/15 in total. Local full Go suite, selected TUI race, `go vet` and `go build` also passed. Native Kitty/SIXEL gallery placement and physical Roku/Cast/DLNA/terminal behavior remain NOT TESTED. The next requested slice is protocol-gated remote keyboard text entry/deletion/submit for Roku and Android only, retaining safe fallbacks where adapters do not advertise support.

## Phase LXXIII — text entry and suspended editor

F2 local text editing is the default. Roku ECP direct text actions are
capability-gated as separately advertised text, Backspace, and Submit commands;
ECP cannot report whether the receiver has a focused text field, so the UI
states that limitation. Android uses only the negotiated IME batch command and
does not claim remote deletion or Submit. Input rejects control/multiline paste,
limits payload size, avoids logging/persisting text, serializes explicit direct
commands, and does not retry failures. Escape/device change cancels and
invalidates queued or late results.

The reversible layout editor suspends below 48x16. Only visible Escape can act
while suspended; commit/reset/mouse and other edit keys are ignored, and a
subsequent resize restores the unchanged draft. F2 uses available height and
reserves a visible text-entry surface at compact sizes. Real controlling-PTY
ANSI and PNG fixtures are versioned in `docs/evidence/castui-lxxiii/`.
Physical devices and terminal graphics remain NOT TESTED. Next: qualify
explicit pointer-driven panel move/resize within the existing reversible editor
and shared hit geometry; do not begin free drag/drop, GUI/APK, or native image
placement until their own lifecycle gates are met.

## Phase LXXVI — visual reversible layout editor

The editor now includes a schematic of the actual normalized player, remote,
and files layout, using the live workbench's shared horizontal geometry plan.
Pointer handles `[M]`, `[W]`, `[R]`, and `[F]` operate on the local draft and
are hit-tested from the rendered preview. Keyboard adjustment and Save,
Reset, and Escape remain available. Draft motion is always calculated from
the pointer-down snapshot, so returning to origin restores its original value
and the move handle's neutral zone restores its starting side. Losing the
primary-button state cancels capture and restores the starting snapshot.

At 60x24 the active editor shows all three action controls; below 60 columns
or 24 rows it suspends all actions except Escape. Tests also cover 48x16 and
60x17. Controlling-PTY evidence in `docs/evidence/castui-lxxvi/` includes
before, preview, SGR mouse drag, keyboard save/reload, 60x24 active, 160x50
wide, and 48x16 suspended frames. All use synthetic fixtures; images replay
captured ANSI and are not physical terminal photos.

Next: expose Apps as an independently selectable/show-hide-able workbench
module while preserving app ID, scroll, selected app, remote identity, and no
launch during layout editing. Free drag/drop and native Kitty/SIXEL gallery
placement remain separate lifecycle work. Physical devices and terminals stay
NOT TESTED.

Exact source qualification: code SHA `0ba72f47a0c4d24e58cb41e2e4f8dea02cea3b57`
passed hosted CI 6/6 (`53282270209`), Termux Runtime 4/4 (`53282270240`),
and distribution 5/5 (`53282270227`).

## Phase LXXVII — compact-accurate editor and workbench Apps module

The responsive editor now uses the live layout eligibility rule. Its compact
preview names the real fallback, and the remote-width handle follows the
shared boundary in either orientation. Remote-height edits do not change the
player preview height. Apps adds a hidden/left/right persisted placement and
width alongside Files, or occupies the lower area when Files is hidden.
The module uses the existing explicit app enumeration and is bound to remote
device ID, protocol and endpoint. Visible rows launch by app ID only after
Enter or a primary click; focus, scroll, resize, and layout editing issue no
launch command. The text module reuses F2's existing app gallery for artwork.

Regression coverage includes resize fallback, both-side handle direction,
remote-height isolation, editor save, stable duplicate-name IDs, stale target
rejection, and explicit one-time launch. Current-source controlling-PTY
evidence is documented in `docs/evidence/castui-lxxvii/README.md`. Physical
terminal/device behavior and native Kitty/SIXEL app placement remain NOT
TESTED.

Next: keep native app-icon placement deferred until its cleanup contract is
qualified; free-form panel trees, GUI/APK/FFI and device validation remain
separate gates.

Exact qualification for Phase LXXVII: source SHA `f9e34b63566a8d880c1ee34afd038533d1f58014`
passed CI 6/6 (`53288530196`), Termux Runtime 4/4 (`53288530195`), and
distribution 5/5 (`53288530145`). Full Go tests, the selected TUI race suite,
vet and build passed locally under a one-worker/1-GiB cap. Physical device,
terminal and native Kitty/SIXEL app placement remain NOT TESTED.


## Phase LXXVIII — exclusive embedded focus and Apps presentation

A single setter owns embedded workbench focus and keeps Files and Apps
mutually exclusive. Mouse row/card selection and keyboard focus transfer
select only; Enter explicitly activates the selected item. Tab/Shift+Tab cycle
visible modules, Space cannot leak into playback while a module owns focus,
and Escape clears it. Resize, workspace changes, modal routing, and entering a
separate remote screen clear embedded focus.

The Apps panel resolves the friendly name of the actual remote target and
reuses F2's scoped icon cache. It does not fetch in render. Render, card hits,
selection scroll, and icon scheduling share one bounded visible-card range.
The layout switches between a modest grid and compact list based on available
space and configured gallery mode. Missing icons retain the text/initial
fallback. Primary click selects/focuses; Enter launches exactly the selected
app ID once. Native Kitty/SIXEL gallery placement remains unqualified.

Current-source controlling-PTY evidence and checksums are under
`docs/evidence/castui-lxxviii/`. Fixtures are synthetic/loopback only; they
show F1 modular Apps at 120x45, F1 compact fallback at 40x18, and F2 app gallery
at both sizes, including cached icon fixtures and a real loopback 404 for the
iconless item. Physical display and receiver behavior remain NOT TESTED.
