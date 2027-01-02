# CastUI Phase LXXVI — visual reversible layout editor

These are actual ANSI streams captured from a controlling PTY running the production Bubble Tea model with synthetic media, a loopback Roku ECP fixture, and an in-memory remote fixture. PNGs are faithful replays of captured ANSI, not photographs of a physical terminal. No LAN or physical receiver was used.

Qualified code SHA: `0ba72f47a0c4d24e58cb41e2e4f8dea02cea3b57` on
`work/product-maturation-distribution`. Hosted exact-source results: CI
`53282270209` (6/6), Termux Runtime `53282270240` (4/4), distribution
`53282270227` (5/5), 15/15 jobs.

## Frames

- `workbench-before-100x40.png`: modular player, generated synthetic landscape, files panel, and remote before editing.
- `editor-preview-100x40.png` and `editor-preview-160x50.png`: schematic preview of player, remote, and files. `[M]`, `[W]`, `[R]`, and `[F]` are draggable move/resize handles.
- `editor-preview-60x24.png`: compact active editor with Save, Reset, and Cancel visible.
- `editor-suspended-48x16.png`: suspended editor; Escape remains the only active action.
- `editor-mouse-100x40.png`: PTY SGR drag on `[W]`; local width changes 32→40, saved width remains 32, remote commands=0.
- `editor-saved-100x40.png`: PTY keyboard draft changes width to 34, saves, and reloads config; remote commands=0.

Raw captured PTY streams are `.ansi`, process output is `.ansi.log`, and initial workbench frames are `.ansi.before.ansi`. SHA-256 digests are in `SHA256SUMS`.

## Reproduction

From the repository root using Go 1.27.5 and the workspace 1-worker/1-GiB cap:

```bash
$ export GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB
$ /workspace/.tools/castui-go/go/bin/go test -p=1 -c ./internal/tui -o /tmp/castui-layout-editor-pty.test
$ CASTUI_PTY_TEST_BIN=/tmp/castui-layout-editor-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1-layout-editor docs/evidence/castui-lxxvi/editor-preview-100x40.ansi
captured=docs/evidence/castui-lxxvi/editor-preview-100x40.ansi bytes=19753 total=26177 size=100x40 mode=f1-layout-editor alt_screen=True exit=0
$ CASTUI_PTY_TEST_BIN=/tmp/castui-layout-editor-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1-layout-editor-save docs/evidence/castui-lxxvi/editor-saved-100x40.ansi
real PTY layout editor 100x40: keyboard draft saved and reloaded ({RemoteSide:right RemoteWidth:34 RemoteHeight:22 FilesHeight:10 HideFiles:false HideRemote:false}); remote commands=0
$ CASTUI_PTY_TEST_BIN=/tmp/castui-layout-editor-pty.test CASTUI_PTY_MOUSE_X=51 CASTUI_PTY_MOUSE_Y=12 python3 docs/evidence/capture_castui_pty.py 100 40 f1-layout-editor-mouse docs/evidence/castui-lxxvi/editor-mouse-100x40.ansi
real PTY editor mouse drag at visible [W] handle 51x11: remote width preview=40; saved layout unchanged; remote commands=0
$ CASTUI_PTY_TEST_BIN=/tmp/castui-layout-editor-pty.test python3 docs/evidence/capture_castui_pty.py 60 24 f1-layout-editor docs/evidence/castui-lxxvi/editor-preview-60x24.ansi
captured=docs/evidence/castui-lxxvi/editor-preview-60x24.ansi bytes=15455 total=18706 size=60x24 mode=f1-layout-editor alt_screen=True exit=0
$ CASTUI_PTY_TEST_BIN=/tmp/castui-layout-editor-pty.test python3 docs/evidence/capture_castui_pty.py 160 50 f1-layout-editor docs/evidence/castui-lxxvi/editor-preview-160x50.ansi
captured=docs/evidence/castui-lxxvi/editor-preview-160x50.ansi bytes=21632 total=32358 size=160x50 mode=f1-layout-editor alt_screen=True exit=0
$ CASTUI_PTY_TEST_BIN=/tmp/castui-layout-editor-pty.test python3 docs/evidence/capture_castui_pty.py 48 16 f1-layout-editor-tiny docs/evidence/castui-lxxvi/editor-suspended-48x16.ansi
real PTY tiny layout editor 48x16: cancel instruction captured before Escape; Escape closed editor; remote commands=0
```

Production tests also cover 60x17 suspension, 60x24 active controls, 100x40 and 160x50. Pointer-down snapshots are restored when a drag returns to its origin, including the neutral zone when moving the remote. Losing left-button state cancels capture and restores the starting draft. Preview handles use the production hit test.

## Local qualification

```bash
$ /workspace/.tools/castui-go/go/bin/go test -p=1 ./... -count=1 -timeout=180s
# all packages passed; internal/tui 57.997s; exit 0
$ /workspace/.tools/castui-go/go/bin/go test -race -p=1 ./internal/tui -run '^(TestWorkbenchLayoutEditor.*|TestModularWorkbench.*)$' -count=1 -timeout=180s
ok  github.com/leonisauro/castui/internal/tui 2.122s
$ /workspace/.tools/castui-go/go/bin/go vet -p=1 ./...
# exit 0
$ /workspace/.tools/castui-go/go/bin/go build -p=1 ./...
# exit 0
$ git diff --check
# exit 0
```

Physical terminal rendering/input, Roku/Cast/DLNA hardware, LAN, and native Kitty/SIXEL remain NOT TESTED.
