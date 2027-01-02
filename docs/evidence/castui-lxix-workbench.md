# Phase LXIX — production PTY and regression evidence

Date: 2027-01-02. Branch: `work/product-maturation-distribution`.

## Reproduced gallery spacer

The grid test builds the production F2 view at 100x40, finds the actual
rendered `BetaApp` text and the blank grid row immediately below it, then
clicks both cells. Before the fix, the blank row belonged to the hit target
and launched app ID 13. The hit range now ends on the label row: the visible
label launches ID 13 exactly once, and the separator sends no command. The
full production-model test is `TestRemoteGalleryGridSeparatorIsNotClickable`.

## Modular workbench fixture

The controlling PTY runs the real Bubble Tea F1 model. Its media is a local
synthetic MP4 produced by FFmpeg with a colored landscape, no cover file, and
no embedded artwork. Playback status and finite seek input use the synthetic
Roku ECP HTTP server bound to loopback. The right controller uses a separate
in-memory remote-session fixture. The cached file preview contains only the
synthetic fixture filenames. No LAN, receiver, external media or credential
store is used.

The wide preset is selected only in the test process. It places the player
and enlarged artwork at upper left, the narrow remote controls at right and
the cached file preview below the player. For 60x24 and 40x18 the same saved
preference falls back to the existing compact F1 layout. The tests separately
verify layout selection, shared panel/seek/hit geometry, exact remote routing,
no playback mutation on remote clicks, and zero remote commands on resize.

## Current-source PTY capture commands

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -p=1 -c -o .castui-workbench-tui.test ./internal/tui
CASTUI_PTY_TEST_BIN=./.castui-workbench-tui.test python3 docs/evidence/capture_castui_pty.py 100 40 f1-workbench docs/evidence/castui-lxix/workbench-100x40.ansi
CASTUI_PTY_TEST_BIN=./.castui-workbench-tui.test python3 docs/evidence/capture_castui_pty.py 120 45 f1-workbench docs/evidence/castui-lxix/workbench-120x45.ansi
CASTUI_PTY_TEST_BIN=./.castui-workbench-tui.test python3 docs/evidence/capture_castui_pty.py 60 24 f1-workbench docs/evidence/castui-lxix/fallback-60x24.ansi
CASTUI_PTY_TEST_BIN=./.castui-workbench-tui.test python3 docs/evidence/capture_castui_pty.py 40 18 f1-workbench docs/evidence/castui-lxix/fallback-40x18.ansi
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxix/workbench-100x40.ansi docs/evidence/castui-lxix/workbench-100x40.png 100 40
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxix/workbench-120x45.ansi docs/evidence/castui-lxix/workbench-120x45.png 120 45
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxix/fallback-60x24.ansi docs/evidence/castui-lxix/fallback-60x24.png 60 24
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxix/fallback-40x18.ansi docs/evidence/castui-lxix/fallback-40x18.png 40 18
```

Observed harness results:

```text
captured=.../workbench-100x40.ansi ... size=100x40 mode=f1-workbench alt_screen=True exit=0
    pty_playback_test.go:132: real F1 modular workbench PTY 100x40; synthetic FFmpeg landscape; synthetic Roku playback and independent remote fixtures; queue=2; ECP input keys=[Fwd Play Home]; screenshot-only run
--- PASS: TestPTYF1SyntheticRokuPlayback

captured=.../workbench-120x45.ansi ... size=120x45 mode=f1-workbench alt_screen=True exit=0
    pty_playback_test.go:132: real F1 modular workbench PTY 120x45; synthetic FFmpeg landscape; synthetic Roku playback and independent remote fixtures; queue=2; ECP input keys=[Fwd Play Home]; screenshot-only run
--- PASS: TestPTYF1SyntheticRokuPlayback

captured=.../fallback-60x24.ansi ... size=60x24 mode=f1-workbench alt_screen=True exit=0
    pty_playback_test.go:132: real F1 modular workbench PTY 60x24; synthetic FFmpeg landscape; synthetic Roku playback and independent remote fixtures; queue=2; ECP input keys=[Fwd Play Home]; screenshot-only run
--- PASS: TestPTYF1SyntheticRokuPlayback

captured=.../fallback-40x18.ansi ... size=40x18 mode=f1-workbench alt_screen=True exit=0
    pty_playback_test.go:132: real F1 modular workbench PTY 40x18; synthetic FFmpeg landscape; synthetic Roku playback and independent remote fixtures; queue=2; ECP input keys=[Fwd Play Home]; screenshot-only run
--- PASS: TestPTYF1SyntheticRokuPlayback
```

Each PNG is rendered faithfully from the corresponding raw ANSI PTY bytes by
`render_ansi_capture.py`; it is not a desktop or hardware terminal photo.
Colors were enabled only inside the capture subprocess by the existing
capture script, which removes inherited `NO_COLOR` from that subprocess.

Raw ANSI SHA-256:

| File | SHA-256 |
|---|---|
| `workbench-100x40.ansi` | `4026891a0f0bb35cb858d1df5660e981319ea56df217a74425d5664b8e2b5b83` |
| `workbench-120x45.ansi` | `a1a037d5d97258c46d927a9b5385739e5b5a4a4f89633a2f275e90abe87c8864` |
| `fallback-60x24.ansi` | `071e02e7834fb737ec135ae37c34909ff9e74c7b8f69ef138368d1fa22b5e042` |
| `fallback-40x18.ansi` | `54f90b925f860f744748b9693f73d058f5652be939f483ac86656920762fc35e` |

PNG SHA-256:

| File | SHA-256 |
|---|---|
| `workbench-100x40.png` | `ac119aa3217fa07aecc39e84e867c532b46a5da6ec261efa80656ae50c3d6da2` |
| `workbench-120x45.png` | `f149d963bae18f9b88bb92117e5de1fd2b76902f7ef5093e6eb3f1974381c0ac` |
| `fallback-60x24.png` | `05e7b7188cf4eae6423231e69d21cab73ba2d85ebbd0027ca0696e0f1aea85f3` |
| `fallback-40x18.png` | `2d35cd4e44e40bcfd8400aa131d8ae6a32ccc9bd8590b5ce038de0209de44b31` |

## Local qualification

Environment: Linux amd64, repository Go 1.27.5 toolchain, `GOMAXPROCS=1`,
`GOMEMLIMIT=1GiB`, and `-p=1`.

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -p=1 ./... -count=1 -timeout=180s
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -race -p=1 ./internal/tui \
  -run '^(TestRemoteGalleryGridSeparatorIsNotClickable|TestModularWorkbenchUsesOneFramePlanWithoutResizeActions|TestModularWorkbenchFallsBackAtCompactSizesWithoutActions|TestModularPresetCanBeSelectedWithoutOpeningRemote)$' \
  -count=1 -timeout=180s
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go vet -p=1 ./...
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go build -p=1 ./...
git diff --check
```

Observed output (the commands were chained with `&&`; exit status 0):

```text
ok github.com/leonisauro/castui/internal/tui 57.230s
ok github.com/leonisauro/castui/pkg/core 2.139s
ok github.com/leonisauro/castui/internal/tui 1.172s
PASS — vet, build and diff check returned 0
```

Exact code SHA `f9243ed93a1fe5c44dfbd5b93229e4be89bd88ca` passed hosted CI 6/6
([53250709708](https://github.com/LeonisauroV/castui/actions/runs/53250709708)),
Termux Runtime 4/4
([53250709650](https://github.com/LeonisauroV/castui/actions/runs/53250709650)),
and distribution 5/5
([53250709670](https://github.com/LeonisauroV/castui/actions/runs/53250709670)).
The run heads match the code SHA. Physical Roku/DLNA playback and hardware
terminal behavior remain NOT TESTED.
