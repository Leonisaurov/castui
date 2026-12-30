# Bubble Tea v1 → v2 assessment

## Current state (verified from go.mod)

- `github.com/charmbracelet/bubbletea v1.3.10`, `lipgloss v1.1.0`.
- Code uses the classic v1 surface throughout `internal/tui` and
  `cmd/castui`: `View() string`, `tea.KeyMsg` with stringly keys
  (`k.String()`, including `" "` for space), `tea.MouseMsg` with
  `MouseActionPress` and button constants, `tea.WithAltScreen()` /
  `tea.WithMouseCellMotion()` program options, `tea.Tick`,
  `tea.Batch`, `p.Send(tea.Quit())`.

## What v2 changes (from the official upgrade guide / release notes)

- Module path: `charm.land/bubbletea/v2` (and `charm.land/lipgloss/v2`).
- `View() tea.View` — declarative view struct (alt-screen, mouse mode,
  cursor) replaces program options.
- Key messages split: `tea.KeyMsg` interface → `tea.KeyPressMsg` /
  `tea.KeyReleaseMsg`; fields `Type`/`Runes`/`Alt` → `Code`/`Text`/`Mod`;
  space reports as `"space"` instead of `" "`. `msg.String()` remains for
  matching.
- Mouse messages split: `MouseClickMsg`, `MouseReleaseMsg`,
  `MouseWheelMsg`, `MouseMotionMsg` with renamed button constants.
- Misc renames: `tea.WindowSize()` → `tea.RequestWindowSize` (now a
  `Msg`, not a `Cmd`); `tea.Sequentially` → `tea.Sequence`; several
  message types became structs.
- Benefits: key release/repeat events, cleaner mouse typing, faster
  renderer, declarative options. Correction: auto-repeat and mouse
  release/motion already exist in v1 (`WithMouseCellMotion`); the real v1
  gap is terminal-dependent `KeyReleaseMsg` (release detection is not
  programmable portably in v1), which is not required here.

## Recommendation

**Defer migration; it is not required for this architecture.**
The universal device model (`internal/device` physical model,
`internal/remote`, `internal/devicesvc`) is framework-agnostic. The
migration is mechanical but touches every key/mouse switch in
`internal/tui` (space handling, focus navigation, remote geometry
hit-tests) plus `cmd/castui` program setup and many tests referencing
v1 message types. Doing it as its own change, after the new boundaries
are frozen, keeps both diffs reviewable.

When migrated: expect import-path changes, `View()` signature changes,
`KeyPressMsg`/`MouseClickMsg` typing, `" "` → `"space"`, removal of
`WithAltScreen`/`WithMouseCellMotion` in favour of View fields, and a
lipgloss v2 bump. Verify on a real Kitty terminal (key release and
mouse behaviour are the points most likely to differ in practice).

No code was executed or migrated in this phase.

## Reassessment (Roku text/app batch)

Question: does v1.3.10 prevent any required functionality?
**No.** The newest surfaces — remote text entry (typed runes via
`k.Runes`), digit dispatch, app enumeration/selection, generation-
guarded async results — all shipped on v1 with no framework gap.
Mouse press/release/motion already exist in v1
(`WithMouseCellMotion`); the only real v1 gap remains public
`KeyReleaseMsg`, which nothing in the product needs.

Actual incompatibilities (verified statically in the current tree):
every `tea.KeyMsg`/`msg.String()` switch in `internal/tui`
(`model.go` handleKey/globalKey, `remote.go` remoteKey,
`browser.go`, `modals.go`, `settings.go`), `View() string` in
`view.go`/`remote_view.go`/`browser_view.go`/`player_view.go`,
`tea.MouseMsg` hit-testing in `remote.go`/`model.go`,
`tea.WithAltScreen`/`WithMouseCellMotion` and `p.Send(tea.Quit())`
in `cmd/castui`, plus all tests constructing v1 message types
(`KeyRunes`, `KeyUp`, `MouseActionPress`, ...). The text-mode code
reads `k.Runes` directly, which under v2 becomes `KeyPressMsg.Text` —
the one place in the new batch that would need a mechanical rename.

**Authorization needed to migrate:** (1) lift the no-dependency-change
restriction for this session; (2) approve the module-path move to
`charm.land/bubbletea/v2` + `lipgloss/v2`; (3) schedule hardware/Kitty
verification for key-release and mouse behaviour differences. Until
then v1 stays pinned; nothing else blocks on it.
