# CastUI TUI / UX, responsive layout and configuration changes

Scope: TUI experience, responsive behaviour, settings and configuration UX.
Remote protocols, ADB, discovery internals and credentials are out of scope
(owned by the primary remote agent) and were not modified.

Branch: `refine/tui-ux` (isolated worktree `../castui-tui`, based on
`refine/remote-interaction` commit `8bb825a`). `main` and `plan-maestro.md`
were not touched.

## 1. Device selection and explicit actions

Selection and action are now separate. Selecting a device in the picker or
the add-tab selector (`t` / `+` / `d`) opens an explicit action list instead
of creating a streaming tab.

Flow after:

1. `enter` on a device opens the action step (`deviceActionOpen=true`).
   No tab is created and no connection starts.
2. The list is derived from the device's real physical capabilities
   (`deviceActionsFor`):
   - **Abrir mando** — enabled only when a remote endpoint exists.
   - **Reproducir en la TV** — enabled only when a streaming endpoint or
     `CapMediaPlayback` exists.
   - **Ver información** — always enabled; identity/endpoints page, no I/O.
   - **Ver capacidades** — always enabled; lists protocol, kind, endpoint and
     verification state from the device model.
   - Disabled actions stay visible with an inline reason (for example
     "no anuncia control remoto").
3. Default selection prefers remote control; for Cast (no remote) it is
   Reproducir. Nothing starts until `enter` is pressed on the action.
4. `esc` from the action list returns to the device list (the picker or the
   selector stays open). `esc` from Info/Capabilities returns to the action
   list.
5. Choosing Reproducir reproduces the old per-surface behaviour: picker opens
   a new tab (and applies `-d` autoplay file); the add-tab selector focuses an
   already open tab instead of duplicating it.
6. Choosing Abrir mando registers the physical device (when a device service
   exists) and opens the autonomous remote overlay without a streaming tab.

Before: picker `enter` connected immediately; selector `enter` created or
focused a tab immediately; remote was only reachable with the hidden `m`
shortcut.

New files: `device_actions.go` (pure capability/action rendering and helpers),
`device_actions_ui.go` (model wiring). Updated: `model.go` (`pickerKey`),
`modals.go` (`deviceKey`), `shell_view.go` (`pickerView2`), `view.go`
(`deviceViewNew`).

## 2. Responsive player and remote layout

`shell_view.go mainView2` was reworked around shared geometry helpers
(`recordFrameSeek`, `inlineRemoteBlock`, `writeInlineRemote`):

- **Wide (>=100 cols), inline remote open**: player panel on the left and the
  inline remote shell on the right (side by side). The remote layout records
  its real origin (`x = left panel width + 1`, `y = panel top line`), so mouse
  hit-testing uses the same geometry as the drawing.
- **Narrower terminals (stacked 52..99, narrow <52), inline remote open**: the
  remote stacks below the player in a compact vertical arrangement and
  replaces the device rail. The remote is centered when the terminal is wider
  than the shell.
- **Stacked player without remote**: the player card is centered horizontally
  (symmetric margins) instead of left-anchored; seek-bar geometry includes the
  centering offset.
- **Height awareness**: on short terminals (`height < 18`) the device rail is
  dropped so it cannot clip the player; on `height < 20` the footer collapses
  to one compact line. Wide mode with a short height renders the player at
  full width instead of clipping a tall rail.
- Mouse geometry for the main seek bar and for the inline remote stays shared
  between render and hit-testing, including alignment offsets (`placeInFrame`)
  and the centered offsets.

Tested terminal sizes (unit assertions on rendered frames and geometry):
120x36 side-by-side, 80x30 stacked vertical, 80x24/16 stacked, 100x14 wide
short, plus existing geometry suites at 52x20, 80x24, 100x30, 160x45 in both
Unicode and ASCII. These were automated layout/geometry tests; the UI was not
visited in a real terminal.

## 3. Settings UI

`C` (configurable `KeyOpenSettings`) now opens a full settings screen
(`settings_full.go`), separate from the `o` alignment overlay. `o`
(`KeyAlignment`) keeps the existing quick alignment overlay. Both work from the
main screen, the picker, and a no-tab state.

Exposed settings (all persisted immediately through the existing
`saveConfig`, with failures surfaced):

- **Apariencia** — image backend (`auto` / `none` / `unicode` / `sixel` /
  `kitty`). The detected terminal backend is shown read-only for context.
  Honest note: the value is stored in `state.json`; terminal image rendering
  itself is still future work.
- **Teclas** — every configurable action (`quit`, `open_remote`,
  `toggle_remote`, `queue`, `browser`, `url`, `device_picker`, `help`,
  `open_settings`, `alignment`). `enter` captures the next key, rejects keys
  already used by another action and the reserved `ctrl+c`, and persists the
  override. `backspace`/`delete` resets to the built-in default.
- **Dispositivos** — registered physical devices (`config.State.Devices`) with
  name/model; `x` or `backspace` removes the selected pin (existing
  `forgetDevice` + `saveConfig`).
- **Alineación** — global and per-screen alignment, using the same
  `settingsCurrent` / `settingsSet` / `settingsResetRow` logic as the `o`
  overlay.

Navigation: `up/down` (or `k/j`) move rows, `left/right/enter/space` change a
value or start key capture, `tab`/`shift+tab` switch group, `1..4` jump to a
group, `esc`/`C` close, `q` quits. No new persistence code was added:
validation, migration, atomic save, corrupt-file protection and
version-downgrade refusal in `internal/config` are unchanged.

Theme is not exposed as an editable setting because no theme engine exists;
only real, persisted values are shown. `persist.go` now also reports save
failures (and clears stale errors) for the full settings screen.

## 4. Smaller interaction fixes

- **Unsupported file mouse double-click** now shows the same explicit warning
  as the keyboard path (`formato no soportado: <name>`) instead of silently
  doing nothing. A missing active tab also explains itself.
- **Help text** no longer says the global settings screen is pending; it
  documents `C` (full settings) and `o` (quick alignment) and the explicit
  action step in selectors.
- **`C` and `o`** no longer open the same incomplete screen.
- Existing keyboard and mouse behaviour in player, browser, queue and remote
  was preserved; the picker and add-tab selector remain keyboard-driven as
  before (the new action step is keyboard-driven too).

## 5. Tests

Executed in the worktree:

- `go build ./...` — passed.
- `go vet ./internal/tui` — passed.
- `go test ./internal/tui` — passed (all tests, including existing and new).
- Focused: `go test ./internal/tui -run 'TestDeviceAction|TestFullSettings|TestInlineRemote|TestStacked|TestShortTerminal|TestBrowserUnsupported|TestPickerEnter|TestDeviceSelectorEnter' -v` — all matched tests passed.
- `go test ./internal/config` — passes, including `TestSaveLoadRoundtrip`.
  That test was fixed by commit `133f12d` (it now compares against
  `Migrate(want)`, because `Save`/`Load` legitimately migrate a v1-shaped
  state to v2). No config failure remains.

New tests:

- `device_actions_test.go` — capability derivation, default action, disabled
  skip, rendering.
- `device_actions_flow_test.go` — picker/selector action step, no automatic
  streaming, remote action opens remote without a tab, info/capabilities
  pages, esc back-navigation.
- `settings_full_test.go` — `C` vs `o`, appearance persistence, keybinding
  capture/conflict/reset persistence, device removal persistence, alignment in
  full settings, opening from picker.
- `layout_responsive_test.go` — side-by-side wide layout and mouse click,
  vertical stacked layout, centered stacked player, short-terminal rail/footer
  compaction, unsupported mouse feedback.

Existing tests updated to the new explicit-action flow:
`modals_test.go`, `tui_test.go`, `multitab_test.go`.

## 6. Files changed (all in `internal/tui` unless noted)

New:
- `internal/tui/device_actions.go`
- `internal/tui/device_actions_ui.go`
- `internal/tui/device_actions_test.go`
- `internal/tui/device_actions_flow_test.go`
- `internal/tui/settings_full.go`
- `internal/tui/settings_full_test.go`
- `internal/tui/layout_responsive_test.go`
- `docs/tui-audit.md`

Modified:
- `internal/tui/model.go`
- `internal/tui/modals.go`
- `internal/tui/shell_view.go`
- `internal/tui/view.go`
- `internal/tui/persist.go`
- `internal/tui/browser_view.go`
- `internal/tui/modals_test.go`
- `internal/tui/tui_test.go`
- `internal/tui/multitab_test.go`

Not modified: `internal/remote/**`, `internal/devicesvc/**`,
`internal/device/**`, `internal/config/**`, `plan-maestro.md`, `main`.

## 7. Remaining issues / limitations

- RESOLVED by the integration: the inline remote no longer has a fixed
  42-cell width. Geometry is derived from the available terminal width
  (`remoteInlineWidth` in `remote_view.go`): the full remote (inner 36,
  rendered 42) when it fits, otherwise a compact 24-cell inner layout that
  keeps every D-pad and transport cell. Narrow, medium and wide terminals
  were regression-tested for overflow, mouse hit-testing parity, D-pad
  usability and ASCII/Unicode fit. See §8.1.
- Remaining limitation: on a terminal narrower than the compact shell
  (roughly < 28 cells) the inline remote cannot be drawn without clipping;
  callers should not open the remote there. This is below the supported
  terminal range and is not silently clipped in practice (the render is
  measured and falls back to compact).
- `ImageBackend` is persisted and selectable, but no image renderer consumes it
  yet (the terminal image package is still a future boundary).
- Keybinding conflict checks cover the configurable actions only; hardcoded
  modal keys (`1..9`, `+`, `d`, modal-local keys) are not rejected.
- The picker and add-tab selector have no mouse navigation (as before); the new
  action step is keyboard-only.
- The pre-existing `internal/config` `TestSaveLoadRoundtrip` fixture failure
  was fixed before this integration (`133f12d`); it passes in the full suite
  recorded below.

## 8. Integration and verification (integrate/remote-tui)

Both workstreams were consolidated on `integrate/remote-tui`, based on
`c9e0d93` (Workstream A final) with `refine/tui-ux` (`ea14bc4`) merged with a
normal merge commit. Overlap resolution:

- `internal/tui/device_actions.go`, `device_actions_test.go`: A and B were
  identical apart from one whitespace nit; B was kept (same behaviour).
- `internal/tui/modals_test.go`, `tui_test.go`, `multitab_test.go`: B is the
  final version (it encodes the new explicit-action expectations and the
  `chooseStreamAction` helper that A still referenced was removed); B was kept.
- `internal/tui/model.go`, `modals.go`: semantic-only conflicts; both sides
  kept. The merged model opens the full settings screen from `C`
  (`openFullSettings`) while retaining the explicit device-action step.
- `docs/tui-audit.md`: B's report was kept as the base and this section was
  added; A's stale "blocked, nothing ran" narrative was superseded by the
  real results below.

Verification actually run on the integrated branch:

- `gofmt` on modified files — clean.
- `go build ./...` — passed.
- `go vet ./...` — passed.
- `go test ./... -count=1` — all packages pass, no failures. In particular
  `TestSaveLoadRoundtrip` passes (the `133f12d` fix is in ancestry).
- `go test -race ./internal/tui ./internal/devicesvc
  ./internal/remote/androidtvremote` — passed.

### 8.1 Responsive inline remote (new defect fixed)

Workstream B documented a fixed-width inline remote (42 cells including
border and padding) that could overflow narrow terminals. Reproduced before
the fix and fixed after:

- `remoteInlineWidth` (remote_view.go) and `remoteInlineBlock`
  (shell_view.go) derive the inner body width from the real terminal width by
  measuring the rendered shell, falling back to the compact width (24) when
  the full remote (36 inner / 42 rendered) does not fit.
- `computeRemoteLayoutForWidth` (remote_layout.go) derives every button slot
  and the seek span from the chosen width, so drawing and hit-testing share
  one geometry (the same invariant as before, now width-parameterised).
- The full-screen remote is untouched and keeps the full width when the
  terminal is wide enough.

Measured result (inline remote open, Unicode):

| width | mode | remote inner | rendered | fits |
|-------|------|--------------|----------|------|
| 30 | narrow | 24 (compact) | 30 | yes |
| 40 | narrow | 24 (compact) | 35 | yes |
| 60 | stacked | 36 (full) | 51 | yes |
| 100 | wide | 36 (full) | 51 | yes (side by side) |

Before, at width 30/40 the inline remote was still drawn at the fixed 36-cell
inner width and its rows overflowed the terminal. After, no drawn row exceeds
the terminal width at any tested size, and the remote is centered/compact as
appropriate. Keyboard navigation, disabled-action reasons and mouse
hit-testing are preserved (hit-testing uses the same derived layout).

New tests in `internal/tui/remote_responsive_test.go`:

- `TestRemoteGeometryNeverOverflows` — narrow (30, 32), medium (40 compact,
  50 full) and wide (80, 120): no overflow, correct full/compact choice,
  click outside the box does not hit, seek row resolves.
- `TestRemoteGeometryMouseHitMatchesDraw` — clicking the drawn play/pause
  cell sends pause; clicking just outside the box does not, at 30/40/80.
- `TestRemoteLayoutWidthKeepsDpadsUsable` — every button stays inside the
  body and the D-pad is centred at compact and full widths.
- `TestRemoteAsciiAndUnicodeFit` — compact layout fits at 30/40/60 in both
  glyph modes.
- `TestRemoteFullScreenKeepsFullWidth` — full-screen remote keeps the full
  width at 80/120.

These are automated layout/geometry tests. The UI was not visited in a real
terminal.

## 9. Original workstream notes (integration complete)

This work originated on `refine/tui-ux` in `../castui-tui` and was merged into
`integrate/remote-tui` by `b950f77`. No merge, rebase, or port remains
outstanding. Remote protocol and service files were not changed by the TUI
workstream. The following entry points are part of the integrated tree:

- `Model` state fields: `deviceActionOpen/From/Dev/List/Idx/View`,
  `fullSettingsOpen/Tab/Idx/Err/Msg/Capture/Action`.
- `handleKey` routes `fullSettingsOpen` before `settingsOpen`; `pickerKey` and
  `deviceKey` route to `deviceActionKey` when `deviceActionOpen`.
- `frameAndScreen` renders `fullSettingsView()` for `fullSettingsOpen`.
- Helpers in `shell_view.go`: `recordFrameSeek`, `inlineRemoteBlock`,
  `writeInlineRemote`, `renderWidePanels`, `renderStacked`.
