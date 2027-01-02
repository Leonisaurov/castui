# CastUI Phase LXXVII — editor and Apps module

These are current-source ANSI streams captured from a controlling PTY running the production Bubble Tea model. They use only synthetic FFmpeg media, a loopback Roku playback fixture, and an in-memory remote/app fixture. PNGs are faithful ANSI replays, not photos of a physical display.

## Frames

- `workbench-apps-120x45.png`: modular F1 workbench with synthetic player artwork, Files, the optional Apps panel, a synthetic remote, and three synthetic app IDs. The selected `Cine` row is visible. No app launch was performed by render/resize.
- `editor-120x45.png`: production layout editor after entering edit mode and moving focus. The Apps placement/width row is visible; all changes are local draft state.
- Matching `.ansi` files contain the captured PTY streams; `.ansi.log` files contain the exact test run output. `SHA256SUMS` covers the captures, logs, and PNGs.

## Reproduction

```bash
$ export GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB
$ /workspace/.tools/castui-go/go/bin/go test -p=1 -c ./internal/tui -o /tmp/castui-lxxvii-pty.test
$ CASTUI_PTY_TEST_BIN=/tmp/castui-lxxvii-pty.test python3 docs/evidence/capture_castui_pty.py 120 45 f1-workbench-apps docs/evidence/castui-lxxvii/workbench-apps-120x45.ansi
captured=docs/evidence/castui-lxxvii/workbench-apps-120x45.ansi bytes=9760 total=11347 size=120x45 mode=f1-workbench-apps alt_screen=True exit=0
real F1 modular workbench PTY 120x45; synthetic FFmpeg landscape; synthetic Roku playback and independent remote fixtures; queue=2; ECP input keys=[Home]; screenshot-only run
$ CASTUI_PTY_TEST_BIN=/tmp/castui-lxxvii-pty.test python3 docs/evidence/capture_castui_pty.py 120 45 f1-layout-editor docs/evidence/castui-lxxvii/editor-120x45.ansi
captured=docs/evidence/castui-lxxvii/editor-120x45.ansi bytes=24762 total=32895 size=120x45 mode=f1-layout-editor alt_screen=True exit=0
$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxxvii/workbench-apps-120x45.ansi docs/evidence/castui-lxxvii/workbench-apps-120x45.png 120 45
rendered real ANSI 120x45 => docs/evidence/castui-lxxvii/workbench-apps-120x45.png (1440x900); cells=1990
$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxxvii/editor-120x45.ansi docs/evidence/castui-lxxvii/editor-120x45.png 120 45
rendered real ANSI 120x45 => docs/evidence/castui-lxxvii/editor-120x45.png (1440x900); cells=1312
```

Production model tests cover both-side resize handles, compact fallback after resize, app-side/width persistence, exact target identity, duplicate names, stale identity, hit-test boundaries, primary-click and Enter launches, and no launch during focus/resize/layout editing. App artwork remains in the dedicated F2 gallery.

Physical TV, remote, terminal, LAN, and native Kitty/SIXEL behavior remain NOT TESTED.
