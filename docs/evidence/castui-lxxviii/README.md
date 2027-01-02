# Phase LXXVIII — exclusive workbench focus and Apps presentation

This evidence was captured from the current source using real controlling
PTYs. All receiver, app, artwork, file and playback data are synthetic or
loopback fixtures. No TV, LAN discovery, owner media, or physical terminal was
used. The PNGs are faithful replays of the captured ANSI streams, not photos
and not proof of physical terminal graphics support.

## Captures

| Artifact | Runtime fixture |
|---|---|
| `workbench-apps-120x45.png` | F1 modular workbench, synthetic FFmpeg landscape, two-file queue, loopback Roku app fixture, existing scoped cached icons in the Apps panel, independent playback and remote targets. |
| `f1-player-40x18.png` | F1 compact fallback with synthetic FFmpeg landscape and loopback Roku fixture. |
| `f2-apps-120x45.png` | F2 large app gallery, 20 synthetic apps with colored icon fixtures and a real loopback 404 for ID18. |
| `f2-apps-40x18.png` | F2 compact list fallback using the same fixture and real loopback 404 for ID18. |

For each capture, the `.ansi` file is the raw controlling-PTY output and the
`.ansi.log` file is the actual test output. The test log records PASS, PTY
dimensions, fixture identity and the synthetic app 404. App rendering reuses
the F2 device/protocol/endpoint/app-scoped cache; the renderer performs no
network request. In the workbench, a primary click selects and focuses an app;
Enter is the explicit launch action. A click does not launch.

The gallery currently uses Unicode/text cells in these PTY captures. Native
Kitty/SIXEL app-icon multi-placement remains NOT TESTED and is not claimed.
Physical Roku/Cast/DLNA behavior and hardware terminal behavior remain NOT
TESTED.

## Reproduction commands

The capture binary was built from this working tree with the repository Go
toolchain (Go 1.27.5, Linux amd64) and the fixture tests:

```bash
export PATH=/workspace/.tools/castui-go/go/bin:$PATH
export GOCACHE=/workspace/.tools/castui-cache
export GOPATH=/workspace/.tools/castui-gopath
export GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod
export GOMAXPROCS=1
export GOMEMLIMIT=1GiB
go test -p=1 ./internal/tui -c -o /tmp/castui-foc
CASTUI_PTY_TEST_BIN=/tmp/castui-foc python3 docs/evidence/capture_castui_pty.py 120 45 f1-workbench-apps docs/evidence/castui-lxxviii/workbench-apps-120x45.ansi
CASTUI_PTY_TEST_BIN=/tmp/castui-foc python3 docs/evidence/capture_castui_pty.py 40 18 f1 docs/evidence/castui-lxxviii/f1-player-40x18.ansi
CASTUI_PTY_TEST_BIN=/tmp/castui-foc python3 docs/evidence/capture_castui_pty.py 120 45 f2-apps docs/evidence/castui-lxxviii/f2-apps-120x45.ansi
CASTUI_PTY_TEST_BIN=/tmp/castui-foc python3 docs/evidence/capture_castui_pty.py 40 18 f2-apps docs/evidence/castui-lxxviii/f2-apps-40x18.ansi
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxxviii/workbench-apps-120x45.ansi docs/evidence/castui-lxxviii/workbench-apps-120x45.png 120 45
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxxviii/f1-player-40x18.ansi docs/evidence/castui-lxxviii/f1-player-40x18.png 40 18
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxxviii/f2-apps-120x45.ansi docs/evidence/castui-lxxviii/f2-apps-120x45.png 120 45
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxxviii/f2-apps-40x18.ansi docs/evidence/castui-lxxviii/f2-apps-40x18.png 40 18
```

The recorded PTY test logs end in `PASS: TestPTYF1SyntheticRokuPlayback` or
`PASS: TestPTYF2RemoteDesign`, with `exit=0`. F1 logs identify a generated
FFmpeg landscape and the synthetic fixture. F2 logs identify the 20-app
fixture and the observed HTTP 404 for the intentionally iconless ID18.

## Regression and local qualification

On the same source working tree, before documentation-only updates:

```text
go test -p=1 ./internal/tui -run '^(TestWorkbenchFocusTransferCannotLaunchOtherPanelApp|TestWorkbenchTabEscapeAndSpaceKeepPanelFocusExclusive|TestWorkbenchFocusClearsOnCompactResizeAndWorkspaceSwitch|TestWorkbenchAppsShowFriendlyTargetAndReuseScopedIconCache|TestWorkbenchAppsRangeMatchesThreeLineCardsAndSelectedScroll|TestWorkbenchAppsSchedulerUsesVisiblePanelWindow|TestWorkbenchAppsStableIdentityAndExplicitLaunch|TestWorkbenchAppsVisiblePrimaryClickSelectsThenEnterLaunchesExactIDOnce|TestWorkbenchFilesPanelSelectsThenExplicitlyPlays|TestWorkbenchAppsRejectStaleTargetAndOutsideClick|TestWorkbenchAppsRemainVisibleWhenFilesHiddenAndAfterResize|TestPTYF1SyntheticRokuPlayback|TestPTYF2RemoteDesign)$' -count=1 -timeout=90s
ok   github.com/leonisauro/castui/internal/tui  0.083s

go test -p=1 ./... -count=1 -timeout=360s
PASS (all packages; internal/tui 58.431s)

go test -race -p=1 ./internal/tui -run '^(TestWorkbench.*|TestModularWorkbench.*|TestPTYF1SyntheticRokuPlayback|TestPTYF2RemoteDesign)$' -count=1 -timeout=180s
ok   github.com/leonisauro/castui/internal/tui  3.711s

go vet -p=1 ./...
PASS

go build -p=1 ./...
PASS

git diff --check
PASS
```

SHA-256 checksums for every `.ansi`, `.ansi.log`, and `.png` in this directory
are in [`SHA256SUMS`](SHA256SUMS).
