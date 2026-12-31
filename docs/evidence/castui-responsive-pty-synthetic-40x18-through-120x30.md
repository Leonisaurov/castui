# Responsive TUI PTY capture

- Capture: `castui-responsive-pty-synthetic-40x18-through-120x30.ansi`
- SHA-256: `5275ee008fb83381e29a741d44706bb1116a9659541f0269f48463af713aa55b`
- Environment: isolated Linux PTY, Bubble Tea v2, `TERM=xterm-256color`
- Fixture data: temporary files and synthetic queue titles created by
  `TestPTYInteractiveResizeAndSettings`; no receiver, user media, LAN, or
  network access.
- Input: `l` opens Files, SGR mouse press/release is sent, Escape closes the
  browser, `c` opens the queue, Escape returns, `C` opens Settings, and `q`
  exits. Resizes cover 40x18, 60x20, 80x24, 120x30, and 100x40.
- Test result: `PASS TestPTYInteractiveResizeAndSettings`; it checks the final
  Settings mode and clean quit. Mouse behavior is also covered by TUI mouse
  fixture tests; the capture records the actual PTY mouse bytes.

The `.ansi` file stores terminal output from the running app. It can be opened
in a terminal-aware ANSI viewer; it is not a static mockup.
