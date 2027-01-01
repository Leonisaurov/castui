# F2 controller visual review evidence

## Current implementation

The F2 remote is a dedicated control surface, separate from F1 playback. At
wide sizes it presents a D-pad with a visually central OK, a distinct
navigation row (Back, Home, Options), grouped playback/transport and volume
controls, progress, and a capability-gated applications panel. The 40x18 view
simplifies that layout by removing the side panel while keeping the main
controls in view. Button availability continues to come from the current
remote session capabilities.

The synthetic Roku ECP fixture reports the applications `Media Player`,
`YouTube`, and `Demo Channel`; these are fixture rows, not bundled shortcuts.
The app picker only handles a click when the latest rendered row is visible
and its captured app ID still matches. The wide apps panel and compact
app-only page both use that same rule.

## Saved reference images from the prior checkpoint

The repository PNGs below are real Bubble Tea/Xfce Terminal captures, but they
were produced for the earlier code checkpoint `29deb6ca8807c9074ff970b1aa2efdb30f0ecab4`.
They are retained as a visual reference and are not presented as screenshots
of the current gallery candidate. The current code's F2 app picker at 100x40
and 40x18, F1 playback at both sizes, and Settings at 100x40 were captured in
the checkpoint conversation from current-source controlling PTYs. The
receiver, apps, IP, queue and video in those runs are synthetic fixtures.

- [F2 wide controller, 100x40](castui-f2-controller-100x40.png)
- [F2 compact controller, 40x18](castui-f2-controller-40x18.png)
- [F2 wide app picker, 100x40](castui-f2-apps-100x40.png)
- [F2 compact app picker, 40x18](castui-f2-apps-40x18.png)
- [F1 wide playback, 100x40](castui-f1-100x40.png)
- [F1 compact playback, 40x18](castui-f1-40x18.png)
- [Settings, 100x40](castui-settings-100x40.png)

F1 uses an actual locally generated 100-second red MP4 from FFmpeg, with no
embedded or sidecar artwork. The production thumbnail path produced the red
frame shown in both images. The loopback Roku fixture begins at a receiver
sample of 10 seconds, shows the current and next queue item, and the `Right`
key produced one finite Fwd request. No network outside localhost was used.

## Reproduction and interaction

Compile the opt-in TUI test binary with the repository's verified Go toolchain:

```sh
env GOPATH=/tmp/castui-gopath GOCACHE=/tmp/castui-gocache GOMAXPROCS=1 GOMEMLIMIT=1GiB \
  /tmp/go1275/go/bin/go test -p=1 -c -o .castui-tui-pty.test ./internal/tui
```

For F2 screenshots, use a controlling terminal and set `stty cols 100 rows 40`
or `stty cols 40 rows 18`. Capture with `import -window "$WINDOWID" <png>` while
`CASTUI_PTY_REMOTE=1` runs `./.castui-tui-pty.test -test.v -test.count=1
-test.run '^TestPTYF2RemoteDesign$'`. Set
`CASTUI_PTY_EXPECT_SIZE=100x40` or `40x18`; add
`CASTUI_PTY_REMOTE_APPS=1` for the app list. `CASTUI_PTY_VISUAL_ONLY=1` keeps
that run a capture-only fixture. Each run passed and logged the requested PTY
size and synthetic fixture mode.

The earlier checkpoint's live keyboard/mouse test used a 100x40 controlling
PTY running production F2. This checkpoint also received keyboard focus and a
primary click on a visible app row in the current-source PTY. The row click
stayed within the synthetic session. Current F1 fixtures accepted one Right
seek at each viewport, and current Settings was opened through F3 in a 100x40
PTY. Exact current commands and output are in `docs/PROGRESS.md`.

```text
real F2 PTY 100x40; remote layout=physical; app_picker=false; keyboard/mouse fixture; commands=[left down home]
--- PASS: TestPTYF2RemoteDesign
PASS
```

F1 screenshots used `CASTUI_PTY_PLAYBACK=1` with
`TestPTYF1SyntheticRokuPlayback` in the same PTY and expected-size environment.
After the view appeared, `Right` was pressed once and `q` ended the run. Both
sizes logged:

```text
real F1 PTY 100x40 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame; queue=current "Synthetic red frame", next "Next synthetic clip"; auto-advance=true
--- PASS: TestPTYF1SyntheticRokuPlayback
PASS

real F1 PTY 40x18 loopback observed finite ECP commands: Fwd=1 Rev=0 Play=1; artwork=real synthetic ffmpeg frame; queue=current "Synthetic red frame", next "Next synthetic clip"; auto-advance=true
--- PASS: TestPTYF1SyntheticRokuPlayback
PASS
```

`TestPTYInteractiveResizeAndSettings` ran in a 100x40 PTY; F3 opened the
production Settings page and `q` exited cleanly. Focused tests also cover
app-row hit geometry at 40x18 and 100x40, including dispatch of only the
visible selected app, compact control visibility and out-of-viewport hits.
The complete test, vet, build and hosted workflow results are recorded in
`docs/PROGRESS.md` for the exact code commit.

## Reference and limits

Control grouping was informed by the [Roku Voice Remote Pro 2nd Edition](https://www.roku.com/en-us/products/accessories/roku-voice-remote-pro-2nd-edition)
and [Roku remote on your phone](https://support.roku.com/article/roku-remote-on-your-phone). The native
skill catalog did not offer a TUI/Bubble Tea/mouse design skill during this
run; no external skill was installed or claimed.

The renders and tests validate Bubble Tea layout, fixture input and local
ECP requests only. Physical Roku app behavior, hardware terminals, other
terminal graphics protocols and receiver-specific capabilities remain NOT
TESTED. No Cast, Roku or DLNA receiver was contacted.
