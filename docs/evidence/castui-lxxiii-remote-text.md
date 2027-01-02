# CastUI Phase LXXIII — remote text and editor suspension

This checkpoint adds protocol-gated remote text entry and hardens the existing
reversible layout editor when the terminal shrinks. Source branch:
`work/product-maturation-distribution`. The final source SHA is recorded in the
commit and shared project checkpoint after qualification.

## Behavior

- A text surface starts in local-edit mode. Printable Unicode is kept in the
  local buffer; control characters and multiline paste are rejected as one
  input; the payload is bounded to 4096 bytes. Enter sends the batch once.
- `Ctrl+D` is an explicit direct mode only when the live remote advertises
  `CmdText`, `CmdTextBackspace`, and `CmdTextSubmit`. Roku ECP maps these to
  `Lit_*`, `/keypress/Backspace`, and `/keypress/Enter`. ECP has no query for
  whether an on-screen text box is focused, so the UI reports `CmdText` as
  partial and tells the user this limitation. Back remains a separate command.
- Android uses its negotiated IME batch `CmdText`. A coarse IME/text capability
  does not infer remote Backspace or Submit, so direct mode is unavailable
  unless the adapter explicitly advertises all three commands.
- Direct key actions are serialized and bounded. Escape or target change
  cancels queued actions and invalidates late results. Failed sends are not
  retried. The UI does not log or persist text payloads. Text mode captures
  pointer input, so clicks cannot fall through to remote buttons.
- The layout editor suspends below 48x16. Escape is the only active key while
  suspended; commit, reset, other keys, and mouse do not change either the
  saved config or draft. Enlarging the terminal resumes the unchanged draft.
- F2 uses available height after chrome and reserves a visible text-entry area.
  At 40x18 the text surface replaces the cramped controller temporarily.

## Commands and results

Environment: Go `go1.27.5 linux/amd64`, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`,
workspace-local GOCACHE/GOPATH/GOMODCACHE. Commands below ran from the repo
root and returned exit status 0:

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -p=1 ./... -count=1 -timeout=180s
```

Output included `ok .../internal/tui 57.859s`, `ok .../internal/remote/rokuadapter`,
`ok .../internal/remote/androidtvremote`, and `ok .../pkg/core 2.141s`; all
packages passed.

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -race -p=1 ./internal/tui ./internal/remote/rokuadapter ./internal/remote/androidtvremote -run 'Test(WorkbenchLayoutEditorSuspendedIgnoresCommitResetAndMouse|FullRemoteTextModalReservesVisibleRow|RemoteTextDirect|RemoteTextBatch|TextBackspaceAndSubmit)' -count=1 -timeout=90s
```

Output: `internal/tui 1.160s`, `internal/remote/rokuadapter 1.022s`, and
`internal/remote/androidtvremote 1.026s [no tests to run]` (that package's IME
coverage is in the ordinary integration suite).

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go vet -p=1 ./...
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go build -p=1 ./...
```

Both commands completed successfully.

Controlling PTY capture command (the test binary was built from this source
with `go test -c -o .castui-tui-pty.test ./internal/tui`):

```sh
python3 docs/evidence/capture_castui_pty.py 100 40 f1-workbench-files /tmp/f1-files.ansi
python3 docs/evidence/capture_castui_pty.py 160 50 f2 /tmp/f2.ansi
python3 docs/evidence/capture_castui_pty.py 100 40 f2-text /tmp/text-wide.ansi
python3 docs/evidence/capture_castui_pty.py 40 18 f2-text /tmp/text-compact.ansi
```

Each capture reported `exit=0`. The F1 file interaction log reports: “Ctrl+F,
Down, Enter selected and loaded `Siguiente muestra.mp4` exactly once; queue=1.”
Text PTY logs report `Ctrl+U + Prueba + Backspace` left local buffer `Prueb`
with `remote commands=0` at both 100x40 and 40x18. The text UI showed exact
Unicode `Consulta: café 日本語` before the interaction. The F2 160x50 capture
shows the tall controller surface. F1 frames include the synthetic MP4's
FFmpeg-extracted landscape artwork, current receiver progress, independent
remote fixture and file panel.

PNG screenshots in this directory are rendered from the saved raw ANSI using
`python3 docs/evidence/render_ansi_capture.py INPUT.ansi OUTPUT.png COLS ROWS`.
They are faithful cell/color renderings of a real controlling PTY capture,
not screenshots of a physical terminal. Logs preserve the complete process
output; SHA-256 entries cover every artifact in `SHA256SUMS`.

## Limits

No TV, Roku, Android receiver, LAN, or physical terminal was accessed. Roku's
focus-on-text-field state cannot be queried by ECP. Android direct Backspace and
Submit remain unadvertised. Native Kitty/SIXEL gallery placement is not added;
text fallback behavior remains. These fixtures do not qualify terminal font
rendering, pointer hardware, or physical receiver behavior.
