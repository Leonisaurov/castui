# Bubble Tea v2 migration

## Official versions and Go floor

Checked 2026-12-31 against the module proxy records (including their upstream
Git tags):

| Module | Stable version | Minimum Go | CastUI use |
|---|---:|---:|---|
| `charm.land/bubbletea/v2` | `v2.4.2` | `1.26.0` | Direct dependency |
| `charm.land/lipgloss/v2` | `v2.1.2` | `1.26.0` | Direct dependency |
| `charm.land/bubbles/v2` | `v2.2.2` | `1.26.0` | Not added; CastUI does not use its widgets |

The source of migration details is the upstream [Bubble Tea v2 upgrade
guide](https://github.com/charmbracelet/bubbletea/blob/main/UPGRADE_GUIDE_V2.md)
and the [Lip Gloss v2 upgrade guide](https://github.com/charmbracelet/lipgloss/blob/main/UPGRADE_GUIDE_V2.md).
The module versions and Go directives were read from `proxy.golang.org` at the
exact versions above. CastUI's Actions workflows used Go 1.27.5; `go.mod` now
declares the actual dependency floor, Go 1.26.0, and CI has a dedicated job at
that exact version.

## Migration completed

- Replaced the v1 import paths with `charm.land/bubbletea/v2` and
  `charm.land/lipgloss/v2`; updated the minimum Go directive to `1.26.0`.
- `Model.View` now returns `tea.View`, declaring alternate-screen and
  cell-motion mouse modes there. Program startup no longer relies on removed
  v1 options.
- The application receives v2 `KeyPressMsg` and typed mouse messages. Input
  normalization preserves text, Unicode, modifiers, space, click, drag,
  release and wheel identity for the existing interaction handlers. Existing
  mouse press/drag seek remains coalesced and sends on release/debounce.
- Updated the light/dark color compatibility types to Lip Gloss's v2
  `compat` package. Adjusted remote shell width for v2's padding/width
  behavior; the 40-column compact breakpoint and hit-test geometry are covered
  by the responsive suite.
- Existing settings, configured queue auto-advance, keyboard/focus flows,
  ASCII fallback, and playback semantics stay covered by the TUI tests.
- No Bubbles dependency was added because there are no current Bubbles widgets
  to migrate.

## Qualification

The full test suite, race-tested TUI packages, vet, native build, and hosted
Go 1.26.0 minimum job are part of this phase's evidence. A Linux pseudo-terminal
run used a deterministic in-process receiver fixture at 40x18, opened Settings
with keyboard input, captured the rendered view, and exited with `q`. This is a
real PTY capture in [raw ANSI form](evidence/bubbletea-v2-settings-40x18.ansi),
not an owner terminal or a hardware session. Roku devices,
Cast receivers, Kitty/SIXEL terminals and physical mouse behavior remain
NOT TESTED.

TUI design guidance was checked against Microsoft's
[`tui-test` SKILL.md](https://github.com/microsoft/tui-test/blob/7da315a6fe85fe0f583ad5ec3259e2d14d78f878/SKILL.md),
commit `7da315a6fe85fe0f583ad5ec3259e2d14d78f878`, under its MIT license. Its
guidance was read only; no external CLI, script or package was installed or
executed. The selected Cloud skill catalog contained no Bubble Tea, TUI design
or `mousebot` skill.

Exact source SHA, commands and hosted run IDs are recorded in
[`PROGRESS.md`](PROGRESS.md) and the [coordination board](https://chatgpt.com/space/page_e8fd1a546150819199f4de5dca96dcfd).

## Follow-up: actual Space messages and resize/mouse PTY evidence

An audit after the initial migration found that v2 `KeySpace` carries text in
`Key.Text` but was excluded by the conversion helper; two action handlers also
still compared against v1's literal space. The v2 converter now preserves the
space rune, action/settings handling accepts `space`, and persisted v1-style
`" "` shortcuts normalize when resolved. Tests send actual v2 key messages for
browser input (`a b`), device Info, Settings adjustment, and shortcut capture;
no v1 helper is used to conceal conversion behavior. `KeyReleaseMsg` is
explicitly harmless and not required to stop repeat handling.

The new Linux PTY capture exercised resize from 40x18 to 100x40, `C` to open
Settings, SGR mouse input, and `q` to exit. Artifact:
[`bubbletea-v2-space-settings-resize-mouse-40x18-to-100x40.ansi`](evidence/bubbletea-v2-space-settings-resize-mouse-40x18-to-100x40.ansi),
SHA-256 `2a5c3f49cd5dbfeefe0bce1ca487830ecbfccc4f5ba989f529c09908a8fdba05`.
This is simulated PTY input, not physical mouse or terminal qualification.
Exact source SHA is `f6178cc51e709d13bfc7a11febd90ec393f871ff`; hosted CI
6/6 (`52938631272`), Termux Runtime 4/4 (`52938631356`) and Distribution 5/5
(`52938631336`) passed.
