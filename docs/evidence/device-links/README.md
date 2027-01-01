# Device presentation link PTY evidence

This capture exercises the production Bubble Tea device selector with two
synthetic, stable protocol identities that intentionally share the same
display name and IP address. The PTY input performs Enter to open target
selection, Enter to move to confirmation, Enter to save, Esc to return, and
`q` to exit. Each capture is raw ANSI output read from the actual controlling
PTY and includes the application's final PASS line. These captures were
rerun after fail-closed membership validation and scan-level endpoint expiry
were added.

The test binary was built in the isolated Cloud checkout using Go 1.27.5 and
run directly under a controlling PTY so Bubble Tea received a terminal on
stdin and stdout. The 40x18 and 100x40 dimensions were set with `TIOCSWINSZ`.
Synthetic IDs/endpoints only; no discovery, hardware, LAN, or credentials were
used.

Build and test entry point:

```text
$ go test -c -o /tmp/castui-tui-pty.test ./internal/tui
$ CASTUI_PTY_DEVICE_LINK=1 CASTUI_PTY_EXPECT_SIZE=40x18 /tmp/castui-tui-pty.test -test.v -test.count=1 -test.run='^TestPTYDevicePresentationLinkFlow$'
PTY 40x18: exit=0 bytes=2546 input_steps=5
$ CASTUI_PTY_DEVICE_LINK=1 CASTUI_PTY_EXPECT_SIZE=100x40 /tmp/castui-tui-pty.test -test.v -test.count=1 -test.run='^TestPTYDevicePresentationLinkFlow$'
PTY 100x40: exit=0 bytes=3344 input_steps=5
```

The terminal sizes and actual key bytes were supplied by the controlling-PTY
driver; the environment variables above select and validate the gated test.

Files:

- `pty-40x18.ansi` — compact terminal, real selection/confirmation flow.
- `pty-100x40.ansi` — wide terminal, same interaction and persisted result.

The test asserts exactly one persisted presentation pair and two distinct
registered identities. Configuration reload, endpoint pinning, conflict and
unlink behavior are covered by deterministic Go tests in `internal/config`
and `internal/tui`.
