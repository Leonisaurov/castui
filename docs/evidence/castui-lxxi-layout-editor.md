# CastUI Phase LXXI — reversible workbench layout editing

- Branch: `work/product-maturation-distribution`
- Base: `1621345e25f928210bb5bfa8af8e7067ecd14252`
- Code checkpoint: `153299160c3887bda157443badbec8520a7c4ec5`
- Physical TV/Roku/DLNA, LAN, and hardware terminal graphics: **NOT TESTED**.

## What changed

The F1 player accepts a seek drag only when the initial primary press is inside the painted progress bar. Once a valid drag begins, motion is clamped to the bar and the existing coalesced seek path remains responsible for the final request. Artwork, panel gutters and time-detail text no longer begin a seek merely because they share a row with the bar.

The modular workbench places its files panel immediately under the player on the left. Its row hits are derived from the rendered label rows. A hidden or clipped files panel cannot retain keyboard ownership through a resize: focus is cleared, stale hits are invalidated, and the configured file shortcut opens the full browser when the panel is not visible. Modal input is processed before workbench hits. The inline remote owns only visible remote geometry.

Press `e` from the modular workbench to open a reversible local editor. Arrow keys choose and adjust remote side, remote width, and file-panel height; Enter toggles file/remote visibility; `r` restores defaults; `c` persists the draft; Esc cancels. Saving uses the existing config persistence path. The preview only changes local presentation and sends no playback/remote commands. Free drag/drop is not included.

The apparent old status/artwork overlap was traced to the ANSI-to-PNG evidence renderer, which did not implement terminal erase-display (`CSI J`) correctly. The captured production PTY stream contains the clear. The renderer now honors that sequence; fresh converted frames no longer retain the previous screen under the editor. This was an evidence-rendering defect, not a confirmed TUI rendering defect.

## Local verification

Toolchain is the repository's Go 1.27.5 toolchain under the workspace resource cap. Commands were run from the repository root with `GOCACHE=/workspace/.tools/castui-cache`, `GOPATH=/workspace/.tools/castui-gopath`, `GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod`, `GOMAXPROCS=1`, and `GOMEMLIMIT=1GiB`.

```bash
$ go test -p=1 ./... -count=1 -timeout=180s
ok  github.com/leonisauro/castui/internal/tui 57.311s
ok  github.com/leonisauro/castui/pkg/core 2.153s
# all other packages passed; command exit 0

$ go test -race -p=1 ./internal/tui -run '^(TestWorkbench.*|TestModularWorkbench.*)$' -count=1 -timeout=120s
ok  github.com/leonisauro/castui/internal/tui 1.949s

$ go vet -p=1 ./...
# exit 0
$ go build -p=1 ./...
# exit 0
$ git diff --check
# exit 0
```

Regression tests use the rendered frame coordinates. They cover bar press limits and artwork/gutter misses, projected and inline states, drag cancellation on resize, file-label selection, hidden-file fallback, modal/resize focus invalidation, editor preview/save/cancel/reset and no remote command in editor mode.

## Controlling PTY captures

The PTY test runs production Bubble Tea views with a synthetic FFmpeg landscape, loopback Roku fixture and in-memory remote. Captures are actual ANSI bytes from a controlling PTY. PNGs are faithful renderings of those bytes using `render_ansi_capture.py`; they are not terminal photographs. The 100x40 editor capture was taken after entering `e` and adjusting the draft once. The PTY test confirmed saved width unchanged and remote-command count zero.

Example capture command:

```bash
$ CASTUI_PTY_TEST_BIN=./.castui-lxxi-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1-layout-editor docs/evidence/castui-lxxi-workbench/layout-editor-100x40.ansi
captured=docs/evidence/castui-lxxi-workbench/layout-editor-100x40.ansi bytes=9720 total=9975 size=100x40 mode=f1-layout-editor alt_screen=True exit=0
```

Fresh frames include wide workbench 100x30 and 120x45, interactive files flow 100x40, compact fallback 60x24 and 40x18, and layout editor 100x40. The wide frames show player/artwork with the files panel directly below it and a vertical remote on the right. The 100x40 PTY flow sent Ctrl+F, Down, Enter and loaded the selected synthetic file exactly once. The 40x18 capture exercises F1, not the editor (the editor has a wide-layout entry point).

| Artifact | SHA-256 |
|---|---|
| `fallback-40x18.ansi` | `54f90b925f860f744748b9693f73d058f5652be939f483ac86656920762fc35e` |
| `fallback-40x18.png` | `2d35cd4e44e40bcfd8400aa131d8ae6a32ccc9bd8590b5ce038de0209de44b31` |
| `fallback-60x24.ansi` | `071e02e7834fb737ec135ae37c34909ff9e74c7b8f69ef138368d1fa22b5e042` |
| `fallback-60x24.png` | `05e7b7188cf4eae6423231e69d21cab73ba2d85ebbd0027ca0696e0f1aea85f3` |
| `layout-editor-100x40.ansi` | `d96d8cad13ab34b6a826ecd2548b60f9e1a76791a9950f1048419ebf296c2d21` |
| `layout-editor-100x40.png` | `e3116506210b8f2574fa72026d9b0b8cd558b7ced7f93f594157aca39add15e0` |
| `workbench-100x30.ansi` | `7cfc73988203eec34bc9215a5a7eb55dee56162ddfe0597022b3aab43aa57c77` |
| `workbench-100x30.png` | `460d931f7c5488c224da0829accb3fb91bc4b97a3a1940e6c48363fb2c778d91` |
| `workbench-120x45.ansi` | `48f9be4296b6933159ef80f3a1f741117ac5720ebff300bbc9b2f54455a0e388` |
| `workbench-120x45.png` | `98003144373bb78c6300975c7380dc987f19f78e48d605672c07753ed5bd4ebf` |
| `workbench-files-100x40.ansi` | `ad1d2091f38308d2668db071259650ce2ae74c255290f371522919a00d09468c` |
| `workbench-files-100x40.png` | `0b522aba3467e1be25aace4c89eac24a96b62f28003aeb0caebdcca4bb725b79` |

The `.ansi.log` siblings preserve the test process output and terminal stream. All fixtures and media names are synthetic.

## Hosted qualification

Push `153299160c3887bda157443badbec8520a7c4ec5` started these exact-head runs:

- CI: run `53258961891`
- Termux Runtime qualification: run `53258961935`
- Distribution packages: run `53258961914`

All three completed successfully on the exact source SHA: CI 6/6, Termux Runtime 4/4 and Distribution packages 5/5 (15/15 total). No merge, release, physical installation, or hardware run was done.
