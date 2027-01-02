# CastUI Phase LXVII — F2 gallery frame correction

Qualified code: [`624f6d6cbcdbe556da3d1e9e5a86dc8f87e11e67`](https://github.com/LeonisauroV/castui/commit/624f6d6cbcdbe556da3d1e9e5a86dc8f87e11e67), branch `work/product-maturation-distribution`.

The previous checkpoint had a reproducible production `View` overflow with
cached Unicode artwork: 100x40 emitted 64 rows (and a panel 94x58). Lip Gloss
`Width` included border and padding, while the app tile planner treated its
argument as drawable content width. A four-column image row wrapped, and the
wrapped rows pushed the second tile row and footer below the terminal.

The panel now adds its four horizontal border/padding cells to the requested
content width. The same geometry plan still supplies tile columns, row window,
focus navigation, hit targets and image scheduling. It does not distort source
art: `termimage.Fit` letterboxes while preserving aspect ratio. The regression
uses 20 cached synthetic PNG icons in three aspect ratios, Unicode and ASCII,
the final scrolling window, and asserts frame bounds, footer visibility,
visible labels, hit/scheduler identity and zero commands on resize/render.

The deterministic sweep is 11 widths (40 through 140 by 10) × 4 heights
(18, 24, 40, 50) × 2 character modes = 88 cases:

```text
$ go test -p=1 ./internal/tui -run '^TestRemoteGalleryLargeIconFrameStaysInsideTerminal$' -count=1 -timeout=180s
ok github.com/leonisauro/castui/internal/tui 0.759s

$ go test -p=1 ./internal/tui -run '^(TestRemoteGalleryLargeIconFrameStaysInsideTerminal|TestRemoteGalleryLargeTilesScrollFallbackAndFocusMarker|TestRemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages|TestRemoteAppLauncherGridUsesStableIDsAndCompactList|TestInlineRemoteAppsPageFitsAfterResizeWithWorkspaceChrome)$' -count=1 -timeout=180s
ok github.com/leonisauro/castui/internal/tui 0.777s

$ go test -p=1 ./... -count=1 -timeout=180s
PASS — all packages; internal/tui 58.207s; pkg/core 2.142s; exit 0

$ go vet -p=1 ./... && go build -p=1 ./...
PASS — both commands exit 0

$ go test -race -p=1 ./internal/tui -run '^(TestRemoteGalleryLargeIconFrameStaysInsideTerminal|TestRemoteGalleryLargeTilesScrollFallbackAndFocusMarker|TestRemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages|TestRemoteAppLauncherGridUsesStableIDsAndCompactList|TestInlineRemoteAppsPageFitsAfterResizeWithWorkspaceChrome)$' -count=1 -timeout=180s
ok github.com/leonisauro/castui/internal/tui 6.274s
```

Hosted exact-code-SHA results: CI 6/6 ([53243766672](https://github.com/LeonisauroV/castui/actions/runs/53243766672)), Termux Runtime 4/4 ([53243766671](https://github.com/LeonisauroV/castui/actions/runs/53243766671)), and distribution 5/5 ([53243766673](https://github.com/LeonisauroV/castui/actions/runs/53243766673)). All 15 jobs passed on the code SHA above.

Before fix, the new test reproduced the reported failure 3/3:

```text
100x40 rendered rows=64 width=94 chrome=2 panel-content=32
plan={grid:true columns:4 cellWidth:21 iconWidth:19 iconHeight:12 rowsPerPage:2 startIndex:0 endIndex:8}
iconRows=12 panel=94x58
FAIL — gallery exceeds PTY height with cached artwork
```

After fix, the focused case passed 3/3:

```text
100x40 rendered rows=40 width=98 chrome=2 panel-content=32
plan={grid:true columns:4 cellWidth:21 iconWidth:19 iconHeight:12 rowsPerPage:2 startIndex:0 endIndex:8}
iconRows=12 panel=98x34
PASS
```

Current-code PTY captures use the production Bubble Tea model with 20 synthetic
apps. The actual fake session returned the HTTP 404 for ID 18 (“Sin icono”);
the fixture reported `ID18 HTTP 404 observed=true`, exit 0. These captures are
visual-only, not physical input or receiver proof. PNGs are faithful renders
of the raw controlling-PTY ANSI:

| PTY | PNG | Raw ANSI |
|---|---|---|
| F2 gallery 100x40 | [PNG](castui-lxvii-f2-grid-100x40.png) | [ANSI](castui-lxvii-f2-grid-100x40.ansi) |
| F2 gallery 120x45 | [PNG](castui-lxvii-f2-grid-120x45.png) | [ANSI](castui-lxvii-f2-grid-120x45.ansi) |

Capture commands and actual result excerpts:

```text
$ CASTUI_PTY_TEST_BIN=./.castui-lxvii-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f2 docs/evidence/castui-lxvii-f2-grid-100x40.ansi
captured=docs/evidence/castui-lxvii-f2-grid-100x40.ansi bytes=13717 total=14012 size=100x40 mode=f2 alt_screen=True exit=0
real F2 PTY visual capture 100x40; synthetic Roku session; app picker fixture=true; apps=20; ID18 HTTP 404 observed=true; input confined to local fake session
--- PASS: TestPTYF2RemoteDesign (12.64s)
PASS

$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxvii-f2-grid-100x40.ansi docs/evidence/castui-lxvii-f2-grid-100x40.png 100 40
rendered real ANSI 100x40 => docs/evidence/castui-lxvii-f2-grid-100x40.png (1200x800); cells=2463

$ CASTUI_PTY_TEST_BIN=./.castui-lxvii-tui-pty.test python3 docs/evidence/capture_castui_pty.py 120 45 f2 docs/evidence/castui-lxvii-f2-grid-120x45.ansi
captured=docs/evidence/castui-lxvii-f2-grid-120x45.ansi bytes=14935 total=15234 size=120x45 mode=f2 alt_screen=True exit=0
real F2 PTY visual capture 120x45; synthetic Roku session; app picker fixture=true; apps=20; ID18 HTTP 404 observed=true; input confined to local fake session
--- PASS: TestPTYF2RemoteDesign (12.56s)
PASS

$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxvii-f2-grid-120x45.ansi docs/evidence/castui-lxvii-f2-grid-120x45.png 120 45
rendered real ANSI 120x45 => docs/evidence/castui-lxvii-f2-grid-120x45.png (1440x900); cells=3002
```

The modular wide workbench (player/artwork upper left, narrow controller right,
files below) remains NOT STARTED. Existing F1/F2/F3 navigation is unchanged.
It is kept as the next bounded UI slice because its file-browser hit geometry,
seek coordinates and focus policy need one shared panel budget before the
screens can be composed safely. No device/LAN was used.

SHA-256:

```text
45b1718e4e4d345287eb38fce4ccc4098fb00f8170496824d6b00e5e6cbaf1e4  castui-lxvii-f2-grid-100x40.ansi
1e2b152029bf99ba604f826823b8c20fed226845894f71e27dc481b45d10a5ec  castui-lxvii-f2-grid-100x40.png
bafd563928100a047dc2d5309e8bf8f3dbfffbae45ac992c11388835798dd6ed  castui-lxvii-f2-grid-120x45.ansi
b977aa3e1a7761f0d1de07cc081580d0ad36ab1cc40623992bdefbe5d4d82e73  castui-lxvii-f2-grid-120x45.png
```
