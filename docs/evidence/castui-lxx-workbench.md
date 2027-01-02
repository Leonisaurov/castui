# Phase LXX — seek routing and navigable files panel

Source checkpoint: branch `work/product-maturation-distribution`, based on
`d452c9578d3eb297248256e352669006773b72bb`, committed as code SHA
[`725098674de3885666b6b16fd9a5ab57f29aeda5`](https://github.com/LeonisauroV/castui/commit/725098674de3885666b6b16fd9a5ab57f29aeda5).

## Changes and contracts

- F1 seek geometry is recorded from the rendered progress-bar row after all
  optional subtitle, receiver-detail, pending-seek and seek-entry lines. A
  click is dispatched to F2 only when the last rendered remote layout has an
  actual control hit; otherwise the visible F1 seek bar gets the click. Detail
  rows, remote whitespace, resize-stale geometry and non-primary buttons do
  not start a seek. Drag preview still sends through the existing coalesced
  seek flow on release.
- The modular files panel reads the existing browser cache. `l` loads the
  selected directory using the existing browser path and keeps the workbench
  open. `Ctrl+F` toggles keyboard focus; arrows/page keys navigate, Left goes
  to the parent, and Enter opens a directory or starts the selected file once.
  A primary click selects only the visible row; hover, resize and selection
  issue no playback or remote command. The remote session remains independent
  of the streaming tab.
- The narrow right-hand controller uses the full-height button arrangement
  when the wide workbench has room. Short volume labels stay inside their
  individual cells. Compact terminal fallback remains the prior player view.
- The next layout phase is an explicit reversible panel editor: preview,
  confirm, cancel, reset, show/hide/move/resize and keyboard access, with no
  device operations during editing. Free drag/drop and persisted per-panel
  sizing are not implemented here.

## Local verification

Environment: isolated Cloud Linux, Go 1.27.5, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`,
one job, existing cache. Commands below ran from the repository root.

```text
$ go test -p=1 ./internal/tui -run '^(TestWorkbenchSeekHitUsesVisibleBarWithInlineRemote|TestWorkbenchSeekGeometryTracksOptionalProgressRows|TestWorkbenchFilesPanelSelectsThenExplicitlyPlays|TestModularWorkbenchUsesOneFramePlanWithoutResizeActions)$' -count=1 -timeout=60s
ok   github.com/leonisauro/castui/internal/tui  0.049s

$ go test -p=1 ./internal/tui -count=1 -timeout=120s
ok   github.com/leonisauro/castui/internal/tui  58.878s

$ go test -p=1 ./... -count=1 -timeout=180s
ok   github.com/leonisauro/castui/cmd/castui
ok   github.com/leonisauro/castui/internal/adb
ok   github.com/leonisauro/castui/internal/cast
ok   github.com/leonisauro/castui/internal/config
ok   github.com/leonisauro/castui/internal/device
ok   github.com/leonisauro/castui/internal/devicesvc
ok   github.com/leonisauro/castui/internal/dlna
ok   github.com/leonisauro/castui/internal/media
?    github.com/leonisauro/castui/internal/playback [no test files]
ok   github.com/leonisauro/castui/internal/probe
ok   github.com/leonisauro/castui/internal/queue
ok   github.com/leonisauro/castui/internal/remote
ok   github.com/leonisauro/castui/internal/remote/androidtvadapter
ok   github.com/leonisauro/castui/internal/remote/androidtvremote
ok   github.com/leonisauro/castui/internal/remote/credential
ok   github.com/leonisauro/castui/internal/remote/lgadapter
ok   github.com/leonisauro/castui/internal/remote/rokuadapter
ok   github.com/leonisauro/castui/internal/resolve
ok   github.com/leonisauro/castui/internal/roku
ok   github.com/leonisauro/castui/internal/streaming
ok   github.com/leonisauro/castui/internal/termimage
ok   github.com/leonisauro/castui/internal/tui  56.793s
ok   github.com/leonisauro/castui/internal/websocket
ok   github.com/leonisauro/castui/pkg/core

$ go test -race -p=1 ./internal/tui -run '^(TestWorkbenchSeekHitUsesVisibleBarWithInlineRemote|TestWorkbenchSeekGeometryTracksOptionalProgressRows|TestWorkbenchFilesPanelSelectsThenExplicitlyPlays|TestModularWorkbenchUsesOneFramePlanWithoutResizeActions)$' -count=1 -timeout=60s
ok   github.com/leonisauro/castui/internal/tui  1.437s

$ go vet -p=1 ./...
exit 0

$ go build -p=1 ./...
exit 0

$ git diff --check
exit 0
```

The geometry regression first showed that a fixed row offset pointed at a
different painted line when projected progress added receiver detail. After
the dynamic line offset and render-driven routing, rendered-bar clicks begin a
drag in inline and modular views; time-detail clicks do not. Fixtures also
cover unknown/stale, seek-entry and pending-target lines. The files-panel
fixture checks measured row coordinates against the visible `Beta.mp4` text,
click-only selection, keyboard navigation, one explicit load intent and zero
remote calls.

## Current-source controlling PTY evidence

These are truecolor ANSI frames captured from the running Bubble Tea test
binary through a controlling PTY. The PNGs faithfully render the captured
terminal bytes; they are not photographs of hardware. The fixtures use a
synthetic FFmpeg landscape MP4, a local loopback Roku ECP fixture and an
in-memory independent remote. No physical device or LAN was contacted.

| View | Size | Capture |
|---|---:|---|
| Workbench after `Ctrl+F`, Down, Enter; selected synthetic file loaded once | 100x40 | [PNG](castui-lxx-workbench/workbench-files-100x40.png) · [ANSI](castui-lxx-workbench/workbench-files-100x40.ansi) |
| Workbench/player/controller | 120x45 | [PNG](castui-lxx-workbench/workbench-120x45.png) · [ANSI](castui-lxx-workbench/workbench-120x45.ansi) |
| Existing compact fallback | 60x24 | [PNG](castui-lxx-workbench/fallback-60x24.png) · [ANSI](castui-lxx-workbench/fallback-60x24.ansi) |
| Existing compact fallback | 40x18 | [PNG](castui-lxx-workbench/fallback-40x18.png) · [ANSI](castui-lxx-workbench/fallback-40x18.ansi) |

Exact PTY command for the interactive wide flow:

```text
$ CASTUI_PTY_TEST_BIN=./.castui-lxx-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1-workbench-files docs/evidence/castui-lxx-workbench/workbench-files-100x40.ansi
captured=docs/evidence/castui-lxx-workbench/workbench-files-100x40.ansi bytes=11867 total=12650 size=100x40 mode=f1-workbench-files alt_screen=True exit=0
real F1 workbench PTY file flow 100x40: Ctrl+F, Down, Enter selected and loaded "Siguiente muestra.mp4" exactly once; queue=1
PASS
```

The test binary was built from the same worktree with
`go test -p=1 -c -o .castui-lxx-tui-pty.test ./internal/tui`. The four `.ansi.log`
files are local capture output and are not part of the committed evidence;
the exact result line above is preserved here.

The PTY script injects keyboard events into the controlling terminal. Mouse
hit behavior is verified by the production `Model.Update` test using the
visible file row and real F1 seek-bar coordinates; a physical terminal mouse
and receiver remain NOT TESTED.

## Artifact checksums

SHA-256 (raw captures and rendered PNGs):

```text
54f90b925f860f744748b9693f73d058f5652be939f483ac86656920762fc35e  fallback-40x18.ansi
dc5e41df572eff125b0c327e169852cd58bad8ed8afef9238456257635cc1525  fallback-60x24.ansi
93cea933014842ca2b2782227d5aad0a009b030cccddd5103804b2fe2ccee82b  workbench-120x45.ansi
c101ca9f67ff0c2537a9b3db3b0794e82e8e23d0811aa6e3d4242847d77fc970  workbench-files-100x40.ansi
2d35cd4e44e40bcfd8400aa131d8ae6a32ccc9bd8590b5ce038de0209de44b31  fallback-40x18.png
05e7b7188cf4eae6423231e69d21cab73ba2d85ebbd0027ca0696e0f1aea85f3  fallback-60x24.png
9c5d664f874f816c847da6fba6ba2069df7d0517ba9a6c20d80d351ea18a97d6  workbench-120x45.png
d123d63a4279809da56fe570c61adf8972dedce25b67d33a7e46079e78ddde40  workbench-files-100x40.png
```

## Not qualified here

Physical Roku, Cast and DLNA behavior, real app catalog, LAN discovery,
mouse events from an owner terminal, terminal graphics protocols, Termux
runtime and release packaging are NOT TESTED by these local fixtures. Hosted
runs are attached to the exact pushed source SHA. All 15 jobs completed
successfully; earlier phase runs do not qualify this change:

- CI: 6/6 [run 53254295218](https://github.com/LeonisauroV/castui/actions/runs/53254295218)
- Termux Runtime: 4/4 [run 53254295219](https://github.com/LeonisauroV/castui/actions/runs/53254295219)
- Distribution: 5/5 [run 53254295228](https://github.com/LeonisauroV/castui/actions/runs/53254295228)
