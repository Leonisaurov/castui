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
- `go test ./internal/config` — fails in `TestSaveLoadRoundtrip`. This is a
  pre-existing failure (the test expects a raw v1 state round-trip while
  `Save`/`Load` migrate to v2); `internal/config` was not modified by this
  work.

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

- The inline remote shell has a fixed width (42 cells including border and
  padding); on terminals narrower than that it can exceed the width. Remote
  layout internals were left untouched (remote protocol area is owned by the
  primary agent).
- `ImageBackend` is persisted and selectable, but no image renderer consumes it
  yet (the terminal image package is still a future boundary).
- Keybinding conflict checks cover the configurable actions only; hardcoded
  modal keys (`1..9`, `+`, `d`, modal-local keys) are not rejected.
- The picker and add-tab selector have no mouse navigation (as before); the new
  action step is keyboard-only.
- The pre-existing `internal/config` `TestSaveLoadRoundtrip` failure remains
  (outside this work's scope).

## 8. Integration notes for the primary agent

This work lives on `refine/tui-ux` in `../castui-tui` and edits shared TUI
files (`model.go`, `modals.go`, `shell_view.go`, `view.go`, `persist.go`).
Merge or rebase that branch against the latest `refine/remote-interaction`
checkpoint, or port the focused changes listed in §6. Remote protocol and
service files were never touched. Exact entry points added:

- `Model` state fields: `deviceActionOpen/From/Dev/List/Idx/View`,
  `fullSettingsOpen/Tab/Idx/Err/Msg/Capture/Action`.
- `handleKey` routes `fullSettingsOpen` before `settingsOpen`; `pickerKey` and
  `deviceKey` route to `deviceActionKey` when `deviceActionOpen`.
- `frameAndScreen` renders `fullSettingsView()` for `fullSettingsOpen`.
- Helpers in `shell_view.go`: `recordFrameSeek`, `inlineRemoteBlock`,
  `writeInlineRemote`, `renderWidePanels`, `renderStacked`.
