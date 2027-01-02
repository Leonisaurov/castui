# Phase LXVIII — F2 gallery hit geometry

Base: `e0dcb4681d2380f743a53d597482b3a8bf8c7b20` on
`work/product-maturation-distribution`. The code changes the production
`remoteAppsPage` composition and adds handler-level regression tests.

## Reproduction and correction

At 60x24 the app panel was centered by the terminal layout, but hit targets
were calculated from a different x origin. A click on the painted app label
missed and a click on blank trailing space could launch the selected app. The
rendered panel is now indented to the same effective origin used by its hit
geometry. Compact list hit targets stop at the visible icon/name rather than
covering unused row space. Missing grid artwork gets a same-footprint tile
with a centered initial and the full app name below it.

The regression derives coordinates from actual `Model.View()` lines. In list
and grid modes it clicks the painted target and expects exactly one
`CmdLaunchApp` for the target ID. It also checks panel exterior, navigation,
wheel and resize for zero launch commands. Widths are 40, 60, 70, 80, 91, 92,
100 and 120 columns; fixture heights cover compact and tall layouts. The
existing grid frame sweep checks 88 width/height/ASCII/Unicode cases with 20
cached PNG fixtures and last-page content.

## Local verification

Cloud Linux amd64, Go 1.27.5, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`, one Go job.

```bash
$ /workspace/.tools/castui-go/go/bin/go test -p=1 ./... -count=1 -timeout=180s
ok   github.com/leonisauro/castui/internal/tui 57.428s
ok   github.com/leonisauro/castui/pkg/core 2.156s
PASS (exit 0; all other packages passed)

$ /workspace/.tools/castui-go/go/bin/go test -race -p=1 ./internal/tui -run '^(TestRemoteGalleryClickUsesVisiblePanelCoordinates|TestRemoteGalleryClickCoordinatesAcrossCompactAndGridFrames|TestRemoteGalleryMissingIconUsesCenteredFullSizeFallback|TestRemoteGalleryLargeIconFrameStaysInsideTerminal|TestRemoteGalleryLargeTilesScrollFallbackAndFocusMarker|TestRemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages|TestRemoteAppLauncherGridUsesStableIDsAndCompactList|TestInlineRemoteAppsPageFitsAfterResizeWithWorkspaceChrome)$' -count=1 -timeout=180s
ok   github.com/leonisauro/castui/internal/tui 5.772s

$ /workspace/.tools/castui-go/go/bin/go vet -p=1 ./...
PASS (exit 0)

$ /workspace/.tools/castui-go/go/bin/go build -p=1 ./...
PASS (exit 0)

$ git diff --check
PASS (exit 0)
```

The test evidence is synthetic; it does not contact a TV or LAN. Physical
receiver behavior, real Roku app catalogs, and physical terminal graphics are
NOT TESTED. PTY captures below are real controlling-PTY output of the current
production TUI test binary with synthetic devices/apps/icons. PTY capture is
visual evidence; interaction and routing are asserted by the tests above.

## Current-source PTY captures

| Frame | PNG | Raw ANSI | SHA-256 (PNG) | SHA-256 (ANSI) |
|---|---|---|---|---|
| 100x40 F2 grid | [PNG](castui-lxviii-f2-grid-100x40.png) | [ANSI](castui-lxviii-f2-grid-100x40.ansi) | `c9668a6767fc4eb8fd30f37464d276fdc1e695a7da63f3200be707415dbf498e` | `e3e84579976951d6963edd73661bf3f9fb86756a8f13082a16a3d1ffea5c10f1` |
| 60x24 F2 compact list | [PNG](castui-lxviii-f2-list-60x24.png) | [ANSI](castui-lxviii-f2-list-60x24.ansi) | `8ad4541f610f2d23e5cd9cdcc25babec039b04139755c06c4b524e3a867912b5` | `43c7307c184c50ac51fc51174026034513e6eb27ad5d05c699eb19cc372c2a3e` |

Capture was run against the Go test binary for the current production TUI and
then rendered from its captured ANSI stream with the repository renderer:

```bash
$ go test -p=1 -c -o .castui-lxviii-tui-pty.test ./internal/tui
$ CASTUI_PTY_TEST_BIN=./.castui-lxviii-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f2 docs/evidence/castui-lxviii-f2-grid-100x40.ansi
PASS (exit 0; 13,804 ANSI bytes)
$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxviii-f2-grid-100x40.ansi docs/evidence/castui-lxviii-f2-grid-100x40.png 100 40
PASS (exit 0; 1200x800 PNG, 2,629 rendered cells)
$ CASTUI_PTY_TEST_BIN=./.castui-lxviii-tui-pty.test python3 docs/evidence/capture_castui_pty.py 60 24 f2 docs/evidence/castui-lxviii-f2-list-60x24.ansi
PASS (exit 0; 2,168 ANSI bytes)
$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxviii-f2-list-60x24.ansi docs/evidence/castui-lxviii-f2-list-60x24.png 60 24
PASS (exit 0; 720x480 PNG, 412 rendered cells)
```

Hosted qualification for code SHA `a687cd99e0f9d761bd66bd057791781499d7e631`:
CI 6/6 ([run 53246922040](https://github.com/LeonisauroV/castui/actions/runs/53246922040)),
Termux Runtime 4/4 ([run 53246922026](https://github.com/LeonisauroV/castui/actions/runs/53246922026)),
distribution 5/5 ([run 53246921995](https://github.com/LeonisauroV/castui/actions/runs/53246921995)). All 15 jobs completed successfully and each workflow run head is the exact code SHA.

Captures show the real current TUI render, not mockups. The synthetic 404 app
is named “Sin icono”; the compact list shows its small fallback marker, while
the grid uses the planned-size centered tile. The modular player/controller/
files preset is NOT STARTED in this checkpoint; the independent F1/F2/F3
views remain in place.
