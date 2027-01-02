# Phase LXV F2 launcher evidence

The two images below are PNG renders of raw ANSI bytes captured from separate
controlling PTYs running the production `internal/tui` test binary. The
synthetic Roku session and seven app records are fixtures; one app intentionally
has no icon and two apps have the same name but different IDs. No physical
device or LAN was used.

| Terminal | Image | Raw PTY | Result |
|---|---|---|---|
| 100x40 | [PNG](castui-lxv-f2-apps-100x40.png) | [ANSI](castui-lxv-f2-apps-100x40.ansi) | grid, four columns, seven fixtures, highlighted selection |
| 40x18 | [PNG](castui-lxv-f2-apps-40x18.png) | [ANSI](castui-lxv-f2-apps-40x18.ansi) | compact list, selected fixture visible, viewport fits |

Capture command pattern (the test binary was compiled from the current
worktree with Go 1.27.5 and a 1 GiB memory limit):

```sh
python3 docs/evidence/capture_castui_pty.py 100 40 f2 docs/evidence/castui-lxv-f2-apps-100x40.ansi
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxv-f2-apps-100x40.ansi docs/evidence/castui-lxv-f2-apps-100x40.png 100 40
python3 docs/evidence/capture_castui_pty.py 40 18 f2 docs/evidence/castui-lxv-f2-apps-40x18.ansi
python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxv-f2-apps-40x18.ansi docs/evidence/castui-lxv-f2-apps-40x18.png 40 18
```

The capture test uses `CASTUI_PTY_VISUAL_ONLY=1`; the image itself therefore
does not claim keyboard or mouse interaction. Production handler tests exercise
spatial arrows, primary click, exact-ID dispatch with duplicate names, list/grid
selection, Settings persistence, resize, and the 40x18 viewport. As with all
other Cloud evidence, real Roku button behavior and physical terminal image
rendering remain NOT TESTED.
