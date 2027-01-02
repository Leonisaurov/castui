# CastUI Phase LXXII — responsive layout editor and remote presentation

Source: `work/product-maturation-distribution` (source checkpoint began at
`f22eab6a0c3174b2ffd5631c9e9b091c862fde4e`; exact code commit
`cf48552d9cffa5bc514ea6abd01490a7ee3fc2f7`). Evidence below is from synthetic
fixtures and real controlling PTYs in the isolated Cloud workspace. PNGs are
faithful renderings of raw ANSI captured from the running test binary; they are
not photographs of a hardware terminal.

## Changes

- The reversible workbench editor now detects a terminal smaller than 48x16.
  It suspends editing, shows a clipped but visible Escape cancel instruction,
  ignores hidden edit controls, and lets Escape close the draft. Tests enter at
  120x45 and resize the active editor to 30x12 and 20x10.
- The default controller body is 22 rows and uses the available height in the
  wide workbench. Remote height is persisted and bounded 14–28 through the
  editor; side and width remain independently adjustable. F2 reserves its
  heading/footer and bounds the controller body to the terminal height.
- Decorative controller heading rows are off by default; Appearance can turn
  them on. Gallery vertical dividers are also off by default and can be enabled
  in Appearance. Both options persist. Tile focus now has visible vertical
  edges through the icon rows and a filled label, while clicks continue using
  the same complete tile hit geometry.
- The in-memory PTY gallery fixture now uses distinct original category pictograms (news, sports, film, music and a generic collection mark); duplicate “Canal” names still map to separate IDs, and the “Sin icono” tile remains a real synthetic 404 fallback. No logos or real app assets are used.
- The gallery stays on its safe Unicode/text backend when the per-device image
  preference resolves to Kitty or SIXEL. Kitty image deletion is ID-wide and
  the gallery can place identical bytes in several independent tiles; SIXEL
  has no portable selective erase. Activating either backend needs explicit
  placement ownership, cleanup and terminal-emulator validation beyond this
  slice. F1's configured image backend is unchanged.

## Local verification

Toolchain: workspace Go 1.27.5, serial `-p=1`, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`.
All Go commands below were run with the workspace-local cache/toolchain prefix
`GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB`.

```bash
$ GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -p=1 ./internal/config ./internal/tui -run '^(TestModularWorkbench.*|TestWorkbench.*|TestRemoteHeightAndDecorativeSectionRowsShareRenderedGeometry|TestGalleryDividersAreOptionalWithoutChangingVisibleHits|TestFullRemoteFitsHeightWithTallDefaultAndNoDecorativeRows|TestFullSettingsCanToggleRemoteSectionLabels|TestFullSettingsCanToggleGalleryDividers|TestRemote.*|TestFullSettings.*)$' -count=1 -timeout=120s
ok   github.com/leonisauro/castui/internal/config 0.002s
ok   github.com/leonisauro/castui/internal/tui 0.034s

$ GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -p=1 ./... -count=1 -timeout=180s
ok   github.com/leonisauro/castui/cmd/castui
ok   github.com/leonisauro/castui/internal/config
ok   github.com/leonisauro/castui/internal/device
ok   github.com/leonisauro/castui/internal/dlna
ok   github.com/leonisauro/castui/internal/roku
ok   github.com/leonisauro/castui/internal/tui
ok   github.com/leonisauro/castui/pkg/core
```

The complete serial suite finished successfully; the excerpt omits additional
packages that also returned `ok`.

```bash
$ GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -race -p=1 ./internal/tui -run '^(TestModularWorkbench.*|TestWorkbench.*|TestRemoteHeightAndDecorativeSectionRowsShareRenderedGeometry|TestGalleryDividersAreOptionalWithoutChangingVisibleHits)$' -count=1 -timeout=120s
ok   github.com/leonisauro/castui/internal/tui 2.238s

$ GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go vet -p=1 ./...
$ GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go build -p=1 ./...
```

`go vet` and `go build` both returned exit 0 without diagnostics.

PTY capture command shape (the helper allocates a controlling PTY, sets its
size, runs the production TUI test binary and synthetic adapters, sends input,
and stores the captured screen):

```bash
$ python3 docs/evidence/capture_castui_pty.py 100 40 f2-apps docs/evidence/castui-lxxii/f2-apps-100x40.ansi
captured=docs/evidence/castui-lxxii/f2-apps-100x40.ansi bytes=15902 total=16202 size=100x40 mode=f2-apps alt_screen=True exit=0
    pty_playback_test.go:273: real F2 PTY visual capture 100x40; synthetic Roku session; app picker fixture=true; apps=20; ID18 HTTP 404 observed=true; input confined to local fake session
PASS

$ python3 docs/evidence/capture_castui_pty.py 30 12 f1-layout-editor-tiny docs/evidence/castui-lxxii/f1-layout-editor-tiny-30x12.ansi
captured=docs/evidence/castui-lxxii/f1-layout-editor-tiny-30x12.ansi bytes=10756 total=11719 size=30x12 mode=f1-layout-editor-tiny alt_screen=True exit=0
    pty_playback_test.go:160: real PTY tiny layout editor 30x12: cancel instruction captured before Escape; Escape closed editor; remote commands=0
PASS
```

The checked-in capture set includes F1 at 100x30, 100x40, 120x45, 160x50,
200x60 and 40x18; F2 controller at 100x40, 120x45, 160x50, 200x60 and 40x18;
the 20-app F2 launcher at 100x40 and 40x18; and a resized active editor at
30x12 and 20x10. The F2 launcher includes duplicate app names with distinct
IDs and a synthetic 404 app named “Sin icono”. `*.ansi.log` retains PTY test
output, `*.ansi` the exact terminal stream, and `*.png` its faithful render.
`SHA256SUMS` records all 84 capture and log files.
The 100x40 app capture visibly frames the selected full tile and category pictograms; 40x18 retains a
compact list and the footer. The final 84-file SHA256 manifest verifies all raw streams, logs and PNGs. No device, network, or user media was accessed.

## Remaining limits

Physical Roku/Cast/DLNA, physical terminal fonts/mouse, and Kitty/SIXEL image
placement/cleanup remain NOT TESTED. No F2 screenshot is evidence of actual
device behavior; app calls route only to the local synthetic session. Next
owner-requested product slice: keyboard text entry/deletion/submit for Roku and
Android only where the adapter advertises support, preserving protocol gating
and local backspace behavior. Do not add unsupported LG/Samsung controls.

## Final exact-source qualification

Final source SHA: `cf48552d9cffa5bc514ea6abd01490a7ee3fc2f7` on
`work/product-maturation-distribution`; remote branch and local HEAD matched.
The final local run `go test -p=1 ./... -count=1 -timeout=180s` exited 0;
`go test -race -p=1 ./internal/tui -run '^(TestModularWorkbench.*|TestWorkbench.*|TestRemoteHeightAndDecorativeSectionRowsShareRenderedGeometry|TestGalleryDividersAreOptionalWithoutChangingVisibleHits|TestFullRemoteSuppressesOptionalRowsWhenViewportCannotFitThem|TestPTY.*Tiny.*)$' -count=1 -timeout=120s` exited 0; `go vet -p=1 ./...` and
`go build -p=1 -o /tmp/castui-lxxii-check ./cmd/castui` exited 0. The full
suite output included all packages returning `ok` or `[no test files]`; the TUI
package completed in 57.734s.

Hosted exact-source workflows all succeeded: CI 6/6 ([53264987019](https://github.com/LeonisauroV/castui/actions/runs/53264987019)), Termux Runtime 4/4 ([53264986910](https://github.com/LeonisauroV/castui/actions/runs/53264986910)), and distribution 5/5 ([53264986841](https://github.com/LeonisauroV/castui/actions/runs/53264986841)); all 15 job heads equal the exact source SHA above.
