# CastUI Phase LXVI — PTY evidence

These are current-worktree runs of the production Bubble Tea test model under
an allocated controlling PTY. Fixtures use synthetic devices/apps and local
media only. The PNGs are faithfully rendered from the saved ANSI bytes by
`render_ansi_capture.py`; they are not desktop photographs, and do not claim
physical-terminal or Kitty/SIXEL behavior. `NO_COLOR` is removed only from the
fixture child process so the captured terminal output contains its configured
ANSI colors.

| View | PTY | Evidence |
|---|---:|---|
| F2 launcher grid, 20 synthetic apps | 100x40 | [PNG](castui-lxvi-f2-grid-100x40.png) · [raw ANSI](castui-lxvi-f2-grid-100x40.ansi) |
| F2 compact launcher list, including “Sin icono” 404 fallback | 40x18 | [PNG](castui-lxvi-f2-list-40x18.png) · [raw ANSI](castui-lxvi-f2-list-40x18.ansi) |
| F2 remote controller | 100x40 | [PNG](castui-lxvi-f2-controller-100x40.png) · [raw ANSI](castui-lxvi-f2-controller-100x40.ansi) |
| F1 synthetic playback, FFmpeg-generated landscape poster | 100x40 | [PNG](castui-lxvi-f1-playback-100x40.png) · [raw ANSI](castui-lxvi-f1-playback-100x40.ansi) |
| F1 compact synthetic playback | 40x18 | [PNG](castui-lxvi-f1-playback-40x18.png) · [raw ANSI](castui-lxvi-f1-playback-40x18.ansi) |

The capture test logs recorded PASS for all five runs:

```text
$ go test -p=1 -c -o .castui-lxvi-tui-pty.test ./internal/tui
PASS — compiled controlling-PTY fixture binary

$ CASTUI_PTY_TEST_BIN=./.castui-lxvi-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f2 docs/evidence/castui-lxvi-f2-grid-100x40.ansi
--- PASS: TestPTYF2RemoteDesign (12.71s)
PASS

$ CASTUI_PTY_TEST_BIN=./.castui-lxvi-tui-pty.test python3 docs/evidence/capture_castui_pty.py 40 18 f2 docs/evidence/castui-lxvi-f2-list-40x18.ansi
--- PASS: TestPTYF2RemoteDesign (12.59s)
PASS

$ CASTUI_PTY_TEST_BIN=./.castui-lxvi-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f2-controller docs/evidence/castui-lxvi-f2-controller-100x40.ansi
--- PASS: TestPTYF2RemoteDesign (12.65s)
PASS

$ CASTUI_PTY_TEST_BIN=./.castui-lxvi-tui-pty.test python3 docs/evidence/capture_castui_pty.py 100 40 f1 docs/evidence/castui-lxvi-f1-playback-100x40.ansi
--- PASS: TestPTYF1SyntheticRokuPlayback (6.61s)
PASS

$ CASTUI_PTY_TEST_BIN=./.castui-lxvi-tui-pty.test python3 docs/evidence/capture_castui_pty.py 40 18 f1 docs/evidence/castui-lxvi-f1-playback-40x18.ansi
--- PASS: TestPTYF1SyntheticRokuPlayback (6.55s)
PASS

$ python3 docs/evidence/render_ansi_capture.py docs/evidence/castui-lxvi-f2-grid-100x40.ansi docs/evidence/castui-lxvi-f2-grid-100x40.png 100 40
PASS — PNG rendered from captured PTY ANSI
```

F2 and F1 captures are visual evidence. They do not, by themselves, prove
physical input. Duplicate-name routing, exact app ID, missing-icon fallback,
viewport/hit geometry, seek and receiver command counts are covered separately
by deterministic tests in the production TUI model and fake loopback ECP.
F1 artwork is from a generated synthetic MP4 with no embedded or sidecar cover.

SHA-256:

```text
10205ca4fcd60750f5a84ac402da981b9569e0b90c5fe73f52df6a46537edc2d  castui-lxvi-f1-playback-100x40.ansi
54f90b925f860f744748b9693f73d058f5652be939f483ac86656920762fc35e  castui-lxvi-f1-playback-40x18.ansi
356be08b919d6451c7495d2ffbde9b594df03991c0472e4ab4373734e95d97ca  castui-lxvi-f1-playback-100x40.png
2d35cd4e44e40bcfd8400aa131d8ae6a32ccc9bd8590b5ce038de0209de44b31  castui-lxvi-f1-playback-40x18.png
d5f5156cfcdf6003c2733370260a25c753cc51c4a8f060daef48dfed75a270c6  castui-lxvi-f2-controller-100x40.ansi
abc23677bb5e9266dc0aa465bf69864109131a2be87fba4f2ee6662cf50c1cd4  castui-lxvi-f2-grid-100x40.ansi
c381cb9a0aef6de15c70ea71eb598e463fd786e06ba997990448c6e9b96abda0  castui-lxvi-f2-list-40x18.ansi
244259d6bdf3bac714818a47a8caa9ed3b13b9a1cfc3777aa309d41767e9f7ae  castui-lxvi-f2-controller-100x40.png
1f8761c79281b8ea50a53629ff39da426ddf5a340a7557e0185e359524c637de  castui-lxvi-f2-grid-100x40.png
ad85a7f760f2e7f8b3afd2ce75ad9e5576c9a414efad82e6e8af274696f146f6  castui-lxvi-f2-list-40x18.png
```
