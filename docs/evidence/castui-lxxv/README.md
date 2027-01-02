# Phase LXXV — panel editor mouse and grapheme Backspace

These files record the current production TUI through a controlling Linux PTY
with synthetic media, loopback Roku ECP, and an in-memory remote. No physical
TV, LAN device, host terminal, or private media was used.

## Results

- Backspace removes one complete extended grapheme from local text: decomposed
  `e + U+0301`, a regional-indicator flag, and a joined emoji sequence. The
  operation remains local and produces zero remote calls.
- In the reversible layout editor, primary-button drag moves the remote left
  or right, adjusts its width and height, and adjusts files-panel height.
  Visible checkboxes toggle with a click. Reset, Save, and Cancel have mouse
  targets matching their rendered labels; keyboard controls remain available.
- The draft stays local until Save. Escape discards it; reset changes only the
  draft. Save persists the normalized configuration and the next live workbench
  uses the same effective geometry. Resizing or any key input ends pointer
  capture; a late release cannot apply an old drag. Right/middle/outside clicks
  do nothing. Editing and resize produce zero remote commands.
- The editor suspends below 48x16 with Escape as its only active control. A
  saved draft is not committed or reset while suspended.

## PTY images

- [100x40 before drag](editor-before-100x40.png): remote width 32.
- [100x40 after injected SGR mouse drag](editor-after-drag-100x40.png): draft
  width 40, saved width unchanged, remote commands 0.
- [40x18 compact fallback](editor-compact-40x18.png): suspended state with
  Escape cancellation visible.

The PNGs are faithful replays of captured ANSI, not desktop photos or physical
terminal screenshots. The wide frames come from a real controlling PTY. The
post-action snapshot is emitted from the production Model.View after the
injected mouse action, then captured on that PTY so the screenshot shows the
complete final frame instead of a partial redraw diff. The renderer implements
the CSI delete-character operation used by Bubble Tea's diff output.

## Reproduction

Go 1.27.5 linux/amd64. Commands use the repository workspace cap:

```bash
export GOCACHE=/workspace/.tools/castui-cache
export GOPATH=/workspace/.tools/castui-gopath
export GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod
export GOMAXPROCS=1 GOMEMLIMIT=1GiB

go test -p=1 ./internal/tui -run 'Test(RemoteTextLocalBackspaceRemovesWholeGrapheme|WorkbenchLayoutEditorMouseMovesAndResizesDraftOnly|WorkbenchLayoutEditorResizeCancelsPointerCaptureAndConfirmPersists|WorkbenchLayoutEditorSuspendedIgnoresCommitResetAndMouse)$' -count=1 -timeout=30s
# ok github.com/leonisauro/castui/internal/tui 0.037s

go test -p=1 ./... -count=1 -timeout=180s
# all packages PASS; internal/tui 56.854s; pkg/core 2.147s; exit 0

go test -race -p=1 ./internal/tui -run 'Test(RemoteTextLocalBackspaceRemovesWholeGrapheme|WorkbenchLayoutEditorMouseMovesAndResizesDraftOnly|WorkbenchLayoutEditorResizeCancelsPointerCaptureAndConfirmPersists|WorkbenchLayoutEditorSuspendedIgnoresCommitResetAndMouse)$' -count=1 -timeout=60s
# ok github.com/leonisauro/castui/internal/tui 1.232s
go vet -p=1 ./...
go build -p=1 ./...
git diff --check
# all exit 0
```

PTY commands (test binary built with `go test -p=1 -c ./internal/tui`):

```bash
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1-layout-editor docs/evidence/castui-lxxv/editor-before-100x40.ansi
# exit=0; test: width handle at 7,4; saved geometry unchanged; remote commands=0
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test CASTUI_PTY_MOUSE_X=8 CASTUI_PTY_MOUSE_Y=5 python3 docs/evidence/capture_castui_pty.py 100 40 f1-layout-editor-mouse docs/evidence/castui-lxxv/editor-after-drag-100x40.ansi
# exit=0; test: remote width preview=40; saved layout unchanged; remote commands=0
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test python3 docs/evidence/capture_castui_pty.py 40 18 f1-layout-editor-tiny docs/evidence/castui-lxxv/editor-compact-40x18.ansi
# exit=0; test: Escape closed suspended editor; remote commands=0
```

The current-source ANSI and test-log siblings are retained with the PNGs.
Local output is not hosted CI qualification. Exact-source CI, Termux Runtime,
and distribution results are recorded in `docs/PROGRESS.md` after the commit.
