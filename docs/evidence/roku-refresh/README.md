# Roku explicit refresh PTY captures

These are raw ANSI bytes captured from the production F1 Bubble Tea view in
separate controlling Linux PTYs at 40x18 and 100x40. The only receiver was the
local synthetic ECP fixture. The test rendered uncertain recovery at 90s,
accepted `r`, observed the fresh 92s receiver sample, and rendered a pending
seek after a Right key. The process then exited with `q`.

Both PTY runs reported `explicit_r=1`, `confirmed=92s`, `pending_seek_visible=true`,
and `ecp_queries=1`. No playback command was sent by the refresh or pending
seek. `[Home]` in `commands_after_refresh` is the existing shutdown action for
the explicit `q`; it is not part of status refresh. No physical Roku or LAN
was used.

- [40x18 capture](f1-refresh-40x18.ansi)
- [100x40 capture](f1-refresh-100x40.ansi)
