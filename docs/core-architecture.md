# Incremental reusable Go core

## Scope of the first slice

Public import path: `github.com/leonisauro/castui/pkg/core`.

The package is a presentation-neutral boundary around the existing device
identity/discovery registry and playback service. It is intentionally a
vertical slice, not a claim that the whole TUI business model has moved.
`cmd/castui --list-devices` now uses this API; the TUI's scan and presentation
model remain unchanged. The existing TUI composition and public core share
`internal/playback`, which owns the built-in Cast, Roku ECP and DLNA streaming
connector registration and the conversion from discovered physical capability
to a streaming target.

## Public contract

- `core.New(Options)` only registers in-process services. It does not scan,
  connect, create a media server, initialize a credential provider or start a
goroutine.
- `Core.Discover(ctx)` performs one explicit scan and returns
  `DiscoverySnapshot{Devices, Complete}`. Useful partial observations remain
  available with `Complete=false`; source error strings are not exported.
- `Core.Resolve(ctx, selector)` explicitly resolves and retains a current
  native record for a later open. A caller-selected ID is an opaque stable
  SHA-256-derived handle, not a credential or an authorization token.
- `Core.OpenPlayback(ctx, id)` opens only the registered playback capability
  for that selected device. It does not return protocol names, endpoint
  addresses or media URLs. Session methods accept caller contexts and expose
  value capabilities/state; media URL is request input only.
- The caller context controls admission and the opening handshake. After a
  successful open, the adapter's session context is owned by the core and
  remains live until `PlaybackSession.Close` or `Core.Close`; canceling the
  short-lived request context does not stop an established poller. A canceled
  or failed open is still closed fail-closed. Public `Load` calls receive a
  per-session, nonzero monotonic generation for adapters that can use it to
  distinguish load-scoped terminal events.
- `Core.Close()` is idempotent, cancels core-scoped work, waits for discovery,
  resolution and opens to settle, then closes owned sessions and registry.
  Injected discovery/open functions must honor the supplied context.
- `core.Error` reports a stable operation and category. It deliberately drops
  underlying adapter text because it may contain URLs, endpoints or
  credentials. `errors.Is` works with the exported category sentinels.

The public `Device` and playback state types are owned by this package. They
contain no slices/maps, network addresses, protocol labels, credential data,
media token or Bubble Tea/Lip Gloss/terminal types. Capability snapshots are
value types derived from the current discovery/session observation; they do
not guarantee that an endpoint remains reachable or accepts a command. The
opened session is the authoritative source of operation capabilities.
`Media.URL` is an explicit load input and is never copied into a state
snapshot or generated error.

`Options.Discover` and `Options.OpenPlayback` are injection points for hosts
and deterministic tests. Nil uses CastUI's built-in discovery/playback. The
built-in registry is `internal/devicesvc.Service` with no remote connector or
credential provider in this slice. Remote control stays independent and is a
later API boundary; importing or constructing the core does not initiate
pairing or auth.

## Dependency and ownership map

```text
CLI --list-devices ──> pkg/core ──> internal/device discovery
                                      ├─> internal/devicesvc identity registry
                                      └─> internal/playback ──> internal/streaming
                                                                  ├─ Cast adapter
                                                                  ├─ Roku adapter
                                                                  └─ DLNA adapter

TUI (existing path) ──> internal/tui + cmd composition wrapper
                         └──────────────> internal/playback (shared factory)
```

No path from `pkg/core` reaches `internal/tui`, Bubble Tea, Lip Gloss, terminal
image rendering or command/UI code. Underlying protocol implementations stay
inside the module's `internal` tree; an external consumer can use only public
core types and calls.

## Next extraction stages

1. **Current:** discovery completeness, opaque identity snapshots, built-in
   streaming composition, bounded session operations and lifecycle. Validate
   with external consumer module, fake session isolation, cancellation, typed
   errors, shutdown and import-dependency checks.
2. **Remote capability service:** expose a separate protocol-neutral remote
   session contract over `devicesvc`; inject a credential provider and cleanup
   journal explicitly at host construction. Keep secure storage fail-closed,
   no secret in ordinary config, and no automatic pairing. Do not reuse
   playback session identity or lifecycle.
3. **Media source ownership:** add a core-owned local media source/server
   contract only after designing token lifetime, path identity, permissions and
   session cleanup. Do not return bearer URLs in device/state snapshots.
4. **Playback events and queue:** move finish ownership, explicit policy,
   history, bookmarks and queue decisions behind neutral events/state only
   after the current F1 adapter behavior has contract tests at the boundary.
5. **TUI adapter:** make TUI consume core device/session/state contracts while
   keeping Bubble Tea, mouse geometry, rendering and focus in the presentation
   layer. Migrate one operation/view at a time and delete old internal paths
   only when behavior-equivalent tests pass.
6. **Host frontends:** only after core/API stability review consider static
   facade, desktop UI, APK or FFI. None is part of this phase.

The future modular-panel layout (wide right-side remote, wide player/artwork
upper left, files below, independent queue/apps panels, compact fallback,
editing/reorder and drag/drop) belongs in the TUI stage. This core slice does
not alter F1/F2 layout or input behavior.

## Current limits

This is not yet a reusable UI-independent implementation of queue, media
server, settings, remote pairing, credential migration, app gallery, history
or visual state. The built-in `Resolve` still delegates to CastUI's current
explicit selector logic; it is not a general discovery broker. The opaque ID
is a stable pseudonymous lookup handle, not a security boundary. Physical
receivers and LAN remain NOT TESTED; integration tests use fake/loopback-only
contracts. See `docs/PROGRESS.md` for exact commands and output.
