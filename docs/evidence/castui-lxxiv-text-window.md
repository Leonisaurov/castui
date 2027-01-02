# CastUI Phase LXXIV — atomic direct text and responsive entry

Branch: `work/product-maturation-distribution`. This evidence uses synthetic Roku fixtures and local terminal PTYs only.

## Changes

- In explicit Roku direct-text mode, a single terminal key event is accepted or rejected as a whole against the remaining 256-action queue budget. An oversized paste is rejected before any prefix is queued or sent; a rejected entry cannot be followed by an implicit Submit.
- The local text line shows a trailing viewport with the cursor. It measures grapheme clusters (including joined emoji, combining marks, and wide CJK) against available terminal cells. The unmodified local buffer remains intact for explicit batch submission.
- F2's dedicated controller body is capped at 32 rows on tall terminals. This reduces the prior long gaps while keeping the controller geometry shared by focus, mouse, and rendering.
- The ANSI evidence renderer now handles Backspace. The 40x18 text screenshot consequently renders `Prueb_`, consistent with the PTY interaction log.

## Regression coverage

`TestRemoteTextDirectPasteQueueCapacityIsAtomic` checks a 300-character paste is wholly rejected with zero actions; a 256-character Unicode entry is delivered exactly once per character; and an additional event when the queue is full is rejected. `TestRemoteTextEntryViewportKeepsCursorAndGraphemesVisible` and `TestRemoteTextProductionViewNeverOverflowsAcrossResize` exercise wide, compact, and tiny dimensions, Unicode graphemes, cursor visibility, local-state preservation, and no device commands from resize.

`TestPTYF1SyntheticRokuPlayback` now additionally checks the direct Bubble Tea model frame around the player title: all three rows have the expected panel-border prefix, with no stray leading `2`. The captured ANSI-to-PNG replay still displays a `2` at the artwork's left edge. No independent terminal emulator is installed in this Cloud environment, so this is not evidence of a physical terminal defect or of its absence. The PNG is an evidence renderer output; inspect the saved ANSI and model assertion before drawing conclusions.

## PTY artifacts

The `castui-lxxiv/` directory contains raw controlling-PTY captures and process logs for F1 100x40, the F1 explicit file selection, F2 160x50, and local text entry at 100x40 and 40x18. PNGs are rendered from those exact ANSI streams by the checked-in Python renderer; they are not physical terminal screenshots. Fixture names, synthetic media, command counts, and exit status are in each `.ansi.log`. The F1 session uses a generated synthetic MP4 artwork and loopback ECP fixture. The file interaction loaded exactly one explicitly selected synthetic file. Text editing sent no device commands.

## Limits

Physical Roku and Android text fields, actual direct-mode focus, physical terminal rendering/fonts/mouse, and hardware terminal image protocols remain NOT TESTED. Roku ECP cannot confirm that a text field is focused. Local mode remains the default. No hardware, LAN, or personal media was used.

## Verification commands

Environment: Go `go1.27.5 linux/amd64`, workspace-local cache/modules, `GOMAXPROCS=1`, `GOMEMLIMIT=1GiB`. From the repository root:

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -p=1 ./... -count=1 -timeout=180s
```

Result: exit 0; `internal/tui 57.833s`, `pkg/core 2.150s`, all packages passed.

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go test -race -p=1 ./internal/tui ./internal/remote/rokuadapter ./internal/remote/androidtvremote -run 'Test(RemoteText|FullRemoteUsesTallAvailableF2Height|RemoteHeightAndDecorativeSectionRowsShareRenderedGeometry|WorkbenchLayoutEditorSuspended)' -count=1 -timeout=120s
```

Result: exit 0; `internal/tui 1.230s`, Roku and Android adapter packages passed (no matching tests in those packages for this expression).

```sh
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go vet -p=1 ./...
GOCACHE=/workspace/.tools/castui-cache GOPATH=/workspace/.tools/castui-gopath GOMODCACHE=/workspace/.tools/castui-gopath/pkg/mod GOMAXPROCS=1 GOMEMLIMIT=1GiB /workspace/.tools/castui-go/go/bin/go build -p=1 ./...
```

Both exit 0. `SHA256SUMS` verifies all 15 PTY evidence artifacts in this directory.

## Exact-source hosted qualification

Source SHA `ee01443715212aa4b8717393816a1b1c2b0d895c` on
`work/product-maturation-distribution` passed all hosted gates. CI run
[53273352188](https://github.com/LeonisauroV/castui/actions/runs/53273352188)
passed 6/6; Termux Runtime
[53273352195](https://github.com/LeonisauroV/castui/actions/runs/53273352195)
passed 4/4 (i686, x86_64, aarch64, armv7); distribution
[53273352190](https://github.com/LeonisauroV/castui/actions/runs/53273352190)
passed 5/5. Every run's `headSha` equals the source SHA; 15/15 jobs total.
The follow-up docs-only commit records this qualification and does not change
the tested source tree.
