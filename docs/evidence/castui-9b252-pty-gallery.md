# Phase LXIII — safe gallery graphics and current PTY evidence

Code under review: `9b25210dce68a61702a560d8deca0093377324f7` on
`work/product-maturation-distribution`.

The Roku app gallery now deliberately renders its app tiles as text/Unicode
when the configured image backend is Kitty or SIXEL. App rows can enter and
leave the viewport, share byte-identical icon data, and have no portable,
selective cleanup contract across both backends. The gallery therefore avoids
emitting untracked terminal image placements or clearing an unrelated image.
The UI labels this as text icons. This is gallery-only: F1 playback keeps its
configured image backend, and its Kitty placement cleanup remains covered.
Physical Kitty/SIXEL output is not claimed or tested.

The PTY capture helper removes inherited `NO_COLOR` only from the fixture
child process, leaving the workspace environment untouched. The terminal
stream is captured from a controlling PTY, then converted to PNG by the
repository's ANSI renderer. Its parser handles CSI `X`, `L`, and `M` in
addition to cursor movement and SGR, so redraws do not leave stale characters.
The PNGs are faithful renders of recorded ANSI, not desktop screenshots.

## Current-code artifacts

| View | PTY ANSI | PNG | Run log |
|---|---|---|---|
| F2 app gallery 100x40 | [ANSI](castui-9b252-f2-apps-100x40.ansi) | [PNG](castui-9b252-f2-apps-100x40.png) | [run](castui-9b252-f2-apps-100x40.run.txt) |
| F2 app gallery 40x18 | [ANSI](castui-9b252-f2-apps-40x18.ansi) | [PNG](castui-9b252-f2-apps-40x18.png) | [run](castui-9b252-f2-apps-40x18.run.txt) |
| F1 playback 100x40 | [ANSI](castui-9b252-f1-playback-100x40.ansi) | [PNG](castui-9b252-f1-playback-100x40.png) | [run](castui-9b252-f1-playback-100x40.run.txt) |
| F1 playback 40x18 | [ANSI](castui-9b252-f1-playback-40x18.ansi) | [PNG](castui-9b252-f1-playback-40x18.png) | [run](castui-9b252-f1-playback-40x18.run.txt) |

These runs use synthetic Roku apps, a loopback ECP session and a synthetic
local MP4 without an embedded or sidecar cover. FFmpeg generated the landscape
frame shown in F1. Both F1 sizes received one Right seek; the fixture reports
`Fwd=1 Rev=0 Play=1`. F2 captured the app picker with the synthetic icons and
text fallback, and a wide flow included keyboard/mouse interaction. Settings
was opened separately at 100x40. No physical device, LAN, real media, or
owner terminal was accessed.

## Regression and local qualification

The gallery regression uses multiple app rows with byte-identical icon data,
including wide and compact layouts. It verifies no Kitty APC or SIXEL image
placement/cleanup is emitted by the gallery, while F1 still uses the selected
backend. The existing `/query/icon/12` loopback barrier test now releases its
held response through an idempotent `sync.Once` cleanup before server teardown.
In a temporary worktree, an injected `t.Fatalf` while the response remained
held returned failure promptly rather than hanging teardown; the injected
failure was never pushed.

On Go 1.27.5, Linux amd64, serial execution, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`:

```text
$ go test -p=1 ./internal/tui ./internal/remote/rokuadapter -run 'Test(RemoteGalleryUsesSafeTextFallbackForKittyAndSixel|AppIconHTTPDoesNotBlockRemoteStateOrHome|RemoteIconFailuresBackOffAndStaleCompletionKeepsNewJob|RemoteAppPageIdentityAndLaunchUseRemoteTarget|InlineRemoteAppsPageFitsAfterResizeWithWorkspaceChrome|RemoteAppsVisibilityMatchesRenderedHitRowsAndDisabledImages|ArtworkDisplayCleansOnViewChangeAndResize|GraphicsCleanupOnExit)$' -count=1 -timeout=120s
ok   github.com/leonisauro/castui/internal/tui 0.073s
ok   github.com/leonisauro/castui/internal/remote/rokuadapter 0.010s

$ go test -p=1 -count=1 -timeout=10m ./...
# PASS; all packages

$ go test -race -p=1 -count=1 -timeout=8m ./internal/roku ./internal/devicesvc ./internal/remote/rokuadapter ./internal/tui
# PASS; all four packages

$ go vet -p=1 ./...
# exit 0, no diagnostics

$ go build -p=1 ./...
# exit 0
```

The exact code SHA's hosted CI, Termux Runtime and distribution outcomes are
recorded in `docs/PROGRESS.md` and the coordination board. Physical Roku,
physical terminal image protocols, and real app icon behavior remain NOT
TESTED. The next planned product slice, after this checkpoint is reviewed, is
extracting a reusable Go playback/device core from the TUI without changing
behavior. It has not started.
