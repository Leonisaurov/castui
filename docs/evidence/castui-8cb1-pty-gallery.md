# CastUI current-source PTY gallery

Code under test: [`8cb1c748e712f5120c90c7dca6595c543eb4647f`](https://github.com/Leonisaurov/castui/commit/8cb1c748e712f5120c90c7dca6595c543eb4647f), branch `work/product-maturation-distribution`.

These ANSI streams were emitted by the production Bubble Tea views in controlling Linux PTYs with explicit 100×40 and 40×18 winsizes. The F2 fixture uses synthetic ECP session data, three synthetic app rows and a deliberately unavailable icon for one row; one Tab was sent before capture. F1 uses a generated local 100-second MP4 (FFmpeg, no cover), a loopback Roku ECP fixture and one Right seek before capture. After capture, `q` ended the test. The `.run.txt` files contain the full actual test output and `PASS` lines. No physical receiver, LAN or owner media was used.

The PNGs are faithful renders of the captured ANSI streams using `render_ansi_capture.py`; they are not desktop screenshots and do not imply Kitty/SIXEL support. The Cloud renderer reports the Unicode fallback. In the F1 PNG, the decoded video is represented by the fallback/block display rather than a recognizable color poster; that visual requirement remains open for a terminal with a verified image backend. The test does verify that FFmpeg generated and attached a frame from the synthetic MP4.

| View | PNG | Raw controlling-PTY ANSI | Run output |
|---|---|---|---|
| F2 app gallery 100×40 | [PNG](castui-8cb1-f2-apps-100x40.png) | [ANSI](castui-8cb1-f2-apps-100x40.ansi) | [log](castui-8cb1-f2-apps-100x40.run.txt) |
| F2 app gallery 40×18 | [PNG](castui-8cb1-f2-apps-40x18.png) | [ANSI](castui-8cb1-f2-apps-40x18.ansi) | [log](castui-8cb1-f2-apps-40x18.run.txt) |
| F1 playback 100×40 | [PNG](castui-8cb1-f1-playback-100x40.png) | [ANSI](castui-8cb1-f1-playback-100x40.ansi) | [log](castui-8cb1-f1-playback-100x40.run.txt) |
| F1 playback 40×18 | [PNG](castui-8cb1-f1-playback-40x18.png) | [ANSI](castui-8cb1-f1-playback-40x18.ansi) | [log](castui-8cb1-f1-playback-40x18.run.txt) |

The actual command shape used (Go 1.27.5, with local cache paths) was:

```sh
go test -p=1 -c -o .castui-tui-pty.test ./internal/tui
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f2 docs/evidence/castui-8cb1-f2-apps-100x40.ansi
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test python3 docs/evidence/capture_castui_pty.py 40 18 f2 docs/evidence/castui-8cb1-f2-apps-40x18.ansi
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1 docs/evidence/castui-8cb1-f1-playback-100x40.ansi
CASTUI_PTY_TEST_BIN=./.castui-tui-pty.test python3 docs/evidence/capture_castui_pty.py 40 18 f1 docs/evidence/castui-8cb1-f1-playback-40x18.ansi
python3 docs/evidence/render_ansi_capture.py <ansi-file> <png-file> <columns> <rows>
```

## Focused gallery regressions

The production fixtures cover compact app viewport after workspace chrome, remote-device label and launch routing when the stream tab differs, app visibility/hit geometry at short and wide sizes, image-disabled rows, stale icon completion after re-entry, bounded concurrent work/backoff, and a real loopback HTTP barrier proving `State()` plus `Home` finish while `/query/icon/12` remains blocked. The 404 fallback then leaves app list/launch usable. All are synthetic local fixtures.


> **Superseded visual note:** this earlier PNG set inherited `NO_COLOR=1`, so it showed the Unicode/block fallback. The same capture helper now removes `NO_COLOR` only from the synthetic PTY child; current color evidence is versioned under the code SHA `9b25210dce68a61702a560d8deca0093377324f7` in `castui-9b252-pty-gallery.md`.
