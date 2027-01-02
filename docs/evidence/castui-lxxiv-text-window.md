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
