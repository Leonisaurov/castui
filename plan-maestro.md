# CastUI — Master Engineering Roadmap
## Universal Device Architecture, Remote Control, Streaming and Platform Readiness

- **Repository:** `Leonisaurov/castui`
- **Original branch:** `refine/remote-interaction`
- **Original baseline commit:** `d122521c4167f9c2474e130057504315f55bd741`

> **Historical roadmap.** This plan records the earlier phases and their
> original execution constraints; it is not the current repository status.
> The `b950f77` code checkpoint and original phase restrictions are historical.
> See `docs/PRODUCT_DEVELOPMENT_MATRIX.md`, `docs/DISTRIBUTION.md`,
> `docs/PROGRESS.md`, `docs/tui-audit.md`, and `docs/BLOCKERS.md` for current
> implementation, qualification evidence, and remaining work. Where this
> historical plan conflicts with a later issue, follow that issue's scope and
> validation instructions.

- **Mission type:** Comprehensive architecture consolidation and implementation
- **Expected working style:** Autonomous, multi-phase engineering
- **Primary objective:** Turn CastUI into a coherent, extensible multimedia and device-control platform rather than a collection of individually repaired features.

---

# 1. Mission and expectations

This is not another narrow remediation task.

You are responsible for conducting a comprehensive engineering assessment of the repository, identifying related architectural weaknesses, designing a coherent implementation strategy, and carrying out substantial groups of improvements.

Do not interpret this mission as permission to make one small edit, report completion, and stop.

You are expected to:

- Understand the entire relevant architecture before modifying it.
- Identify dependencies between components and problems that share a root cause.
- Group related improvements into cohesive implementation phases.
- Implement complete architectural improvements, not isolated cosmetic patches.
- Revisit earlier design decisions when the repository reveals that they are insufficient.
- Update all affected integrations, documentation, and internal contracts together.
- Maintain a clear distinction between implemented functionality, designed functionality, and unverified functionality.
- Continue through independent phases without requiring a new prompt after each one.
- Leave the repository in a substantially more mature state than the baseline.

Use your available context to maintain a global understanding of the project. Avoid repeatedly rediscovering the same information or treating every finding as an independent task.

A phase is not complete merely because its main source file was modified. It is complete when its relevant architectural contracts, callers, state transitions, error paths, documentation, and integration points have been reviewed together.

# 2. Baseline and execution restrictions

Start by confirming:

- Current branch.
- Current HEAD.
- Working-tree status.
- Relationship with the remote branch.
- Whether the baseline commit is still an ancestor of HEAD.

The expected baseline is `d122521c4167f9c2474e130057504315f55bd741`.

Do not overwrite, discard, reset, or silently incorporate unrelated user changes.

## Strict execution restrictions

This mission remains source-inspection and implementation-only.

Do not execute:

- Tests or test suites.
- Builds, compilations, or application launches.
- Benchmarks, profilers, race detectors, or performance experiments.
- Network discovery or network-dependent device operations.
- Hardware connections, pairing, or manufacturer protocol validation.
- Dependency installations or upgrades.
- Commands that replace installed binaries.

You may inspect existing tests and fixtures statically to understand coverage and assumptions. Do not execute them or introduce a testing campaign.

Do not claim runtime correctness based on source inspection.

You may add or improve documentation, architecture contracts, source code, and static analysis-oriented design artifacts.

Do not push, merge, tag, publish, or release anything.

Local commits are permitted. Preserve a coherent commit history and do not create unnecessary commits for individual trivial edits.

# 3. Product architecture vision

CastUI should evolve toward a universal multimedia platform with clearly separated subsystems.

The architecture must distinguish:

1. Physical devices.
2. Device discovery and identity.
3. Protocol-specific connectivity.
4. Remote-control capabilities and sessions.
5. Streaming capabilities and sessions.
6. Media playback state.
7. User-interface presentation and interaction.
8. Configuration and persistence.
9. Manufacturer-specific adapters.
10. Application lifecycle and resource ownership.

A physical television is not equivalent to a protocol connection.

A device may expose multiple endpoints and protocols. A protocol connection may disappear while the physical device remains known. Remote control may be available even when streaming is unavailable, and streaming may exist independently of remote-control sessions.

Do not allow manufacturer-specific implementation details to leak throughout the TUI or general device model.

The user interface should consume stable, protocol-independent abstractions.

# 4. Phase I — Whole-repository architecture reconstruction

Conduct a broad static examination of the repository.

Inspect all relevant packages, entry points, application lifecycle code, state models, configuration, event handling, adapters, documentation, and existing tests.

Build a dependency map showing:

- Which components own physical-device identity.
- Which components discover and register devices.
- Which components create and close protocol connections.
- Which components own remote sessions.
- Which components own streaming sessions.
- How asynchronous events reach the TUI.
- How device selection propagates through the application.
- How configuration is loaded, migrated, saved, and recovered.
- Where manufacturer-specific assumptions currently exist.
- Which components have duplicated or competing responsibilities.

Identify architectural inconsistencies, hidden coupling, duplicated state, ownership ambiguity, stale caches, incomplete abstractions, and error-handling gaps.

Do not stop at previously reported findings. Treat earlier audits as historical evidence, not as a complete description of the repository.

Produce a concise but substantive architecture assessment in:

`docs/architecture-assessment.md`

Include:

- Current architecture.
- Target architecture.
- Dependency and ownership map.
- Architectural strengths.
- Remaining defects.
- Structural risks.
- Prioritized implementation plan.
- Explicit unresolved decisions.

This phase should inform all subsequent implementation work.

# 5. Phase II — Universal physical-device and identity model

Consolidate the physical-device model into a durable abstraction.

Review and improve:

- Stable device identity.
- Provisional identity.
- Identity evidence.
- Protocol-specific identifiers.
- Endpoint identity.
- Hardware identity.
- Manufacturer and model metadata.
- Device capabilities.
- Device availability and lifecycle.
- Duplicate-device reconciliation.
- Persistence of discovered devices, if supported by the existing product design.

The model must not equate IP addresses, hostnames, display names, or model names with physical identity.

Design an explicit identity-evidence model rather than scattering reconciliation rules across discovery and service code.

Identity reconciliation must be deterministic, conservative, and explainable.

A device exposed through multiple protocols must not automatically become multiple physical devices forever, but it must also never be merged using weak evidence.

Where reliable hardware evidence is unavailable, preserve separate records and make the limitation explicit.

Review all identity consumers, including:

- Device registry.
- Device service.
- Remote sessions.
- Streaming sessions.
- Device picker.
- Configuration.
- UI selection.
- Endpoint replacement and expiration.

Ensure identity changes cannot silently invalidate active sessions or create references to obsolete device IDs.

Document the exact evidence required for future cross-protocol reconciliation.

Do not invent a hardware identifier producer merely to make the architecture appear complete.

# 6. Phase III — Discovery and endpoint lifecycle

Review the full device-discovery architecture.

Determine whether discovery, registration, endpoint updates, expiration, reconnection, and removal have clear ownership.

Design a consistent lifecycle for:

- Newly discovered devices.
- Provisional devices.
- Devices with multiple endpoints.
- Endpoint replacement.
- Temporary network disappearance.
- Reappearance.
- Protocol failure.
- Explicit removal.
- Application shutdown.

Separate discovery mechanisms from device identity and from protocol connection management.

Avoid unnecessary rescans, duplicated discovery state, stale endpoints, and implicit network assumptions.

Ensure one protocol's failure does not incorrectly invalidate unrelated capabilities exposed by another protocol.

Where the repository does not yet implement a discovery mechanism, define the contract without pretending it exists.

# 7. Phase IV — Remote-control subsystem consolidation

Treat remote control as a complete independent subsystem.

Review:

- Connector registration.
- Protocol selection.
- Pairing.
- Authentication.
- Connection lifecycle.
- Session ownership.
- Command dispatch.
- Capability negotiation.
- Player-state-dependent commands.
- Error reporting.
- Reconnection.
- Session invalidation.
- Shutdown.

The TUI must not know which manufacturer protocol implements a command.

The remote subsystem must expose stable operations with explicit capabilities and predictable failure behavior.

Review every entry point, including:

- Global keyboard shortcuts.
- Inline remote.
- Full remote.
- Device picker.
- Device selector.
- Device-specific actions.
- Headless application paths, where relevant.

Ensure all entry points converge on the same device-ID-based service path.

Do not allow UI state to claim that a device is connected when the session is merely opening or has failed.

Ensure stale asynchronous responses cannot overwrite newer device selections.

Review session cleanup and resource ownership carefully.

The protocol connector registry should support multiple manufacturers without introducing hardcoded assumptions into the general service.

Pairing must have an explicit contract. Do not assume that every protocol can use the same authentication flow.

# 8. Phase V — Independent streaming architecture

Perform a similarly comprehensive review of streaming.

Remote control and streaming must remain independent.

A device should not require a streaming session merely to receive remote commands.

Likewise, the existence of a remote session must not imply that media streaming is available.

Review:

- Streaming connectors.
- Streaming session lifecycle.
- Media source representation.
- Playback state.
- Seek and transport operations.
- Capability negotiation.
- Session errors.
- Device selection.
- Resource ownership.
- UI integration.
- Shutdown behavior.

Determine whether the existing streaming abstraction is sufficiently general for multiple manufacturers and media transports.

Identify any places where streaming and remote control still share state or assumptions that should be independent.

Do not invent streaming capabilities for manufacturers that have not been implemented.

Document which operations are genuinely supported, which are optional, and which are unavailable.

# 9. Phase VI — Capability model and command semantics

Consolidate capability negotiation across devices, streaming, and remote control.

The architecture must distinguish:

- Supported commands.
- Unsupported commands.
- Temporarily unavailable commands.
- Commands requiring pairing or authentication.
- Commands requiring a particular player state.
- Commands whose availability is unknown.

Avoid generic capability flags that overstate what an adapter can actually do.

The UI must derive enabled controls from the exact command that will be dispatched.

Review capability invalidation when devices, endpoints, sessions, or player states change.

Ensure unknown state does not silently become a permissive default.

Document the capability contract for future adapter authors.

# 10. Phase VII — TUI integration and state ownership

Review the TUI as a consumer of the architecture rather than as the owner of protocol logic.

Inspect:

- Global key handling.
- Modal navigation.
- Device picker.
- Remote overlays.
- Streaming views.
- Player controls.
- Focus and selection.
- Asynchronous messages.
- Error notifications.
- Settings.
- Shutdown.

Identify duplicated state and competing sources of truth.

Consolidate device selection and session state so different UI entry points cannot diverge.

Review behavior when:

- No streaming tab exists.
- A device changes during an asynchronous operation.
- A session opens after the user has selected another device.
- A device disappears.
- A remote session closes.
- The active streaming tab closes.
- A capability changes.
- Configuration persistence fails.

The UI should report real service state rather than optimistic assumptions.

Keep the existing product direction and visual design unless an actual architectural defect requires a focused change. This is not an invitation to redesign the interface.

# 11. Phase VIII — Configuration, persistence and recovery

Review the complete configuration lifecycle.

Inspect:

- Schema versioning.
- Migration.
- Defaults.
- Validation.
- Loading.
- Saving.
- Atomic replacement.
- File permissions.
- Corruption handling.
- Downgrade protection.
- Future-version handling.
- UI persistence feedback.
- Headless persistence behavior.

Determine whether configuration represents only preferences or also persistent device information. Keep those responsibilities separate if they have different lifecycle and compatibility requirements.

Ensure failed saves cannot be represented as successful saves.

Ensure malformed or incompatible existing configuration cannot be silently overwritten.

Review all callers, not only the configuration package.

Document recovery behavior and compatibility guarantees.

# 12. Phase IX — Manufacturer adapter readiness

Prepare the architecture for multiple manufacturer adapters without implementing unapproved hardware integrations.

## Android TV / Google TV

Establish the adapter contract needed for a future ADB-based implementation.

Account for:

- ADB transport.
- Pairing and authentication.
- Device authorization.
- Remote commands.
- Capability reporting.
- Connection lifecycle.
- Endpoint changes.
- Error handling.
- Differences between remote control and media streaming.

Do not claim hardware validation.

## Roku

Review the existing Roku adapter against the consolidated connector contract.

Ensure its implementation remains isolated and that its capabilities are accurate.

Identify any remaining protocol-specific behavior leaking into shared code.

## LG webOS

Define the future SSAP adapter requirements, including pairing, registration, command capabilities, and connection lifecycle.

Do not claim that the adapter exists.

## Samsung Tizen

Keep all assumptions explicitly marked as unverified until community documentation and actual hardware validation support them.

Do not implement or claim a validated adapter.

The goal of this phase is a stable adapter contract and a realistic implementation roadmap, not a collection of speculative integrations.

# 13. Phase X — Resource management and concurrency

Conduct a cross-cutting ownership review.

Inspect:

- Mutex boundaries.
- Mutable pointers escaping locks.
- Concurrent session operations.
- Connector shutdown.
- Device removal.
- Asynchronous UI messages.
- Cancellation.
- Context propagation.
- Endpoint snapshots.
- Resource cleanup.
- Error preservation.

Prefer immutable snapshots at subsystem boundaries.

Make resource ownership explicit: every connection, session, goroutine, and asynchronous operation must have a clear lifecycle owner.

Avoid introducing elaborate abstractions without a concrete need.

Do not run race detectors or concurrency experiments under the current restrictions.

# 14. Phase XI — Documentation and architectural contracts

Update documentation after the implementation has converged.

Documentation must accurately describe:

- Actual implemented architecture.
- Component responsibilities.
- Identity guarantees.
- Discovery lifecycle.
- Remote-control lifecycle.
- Streaming lifecycle.
- Capability semantics.
- Configuration behavior.
- Connector registration.
- Error handling.
- Shutdown.
- Manufacturer support status.
- Known limitations.
- Unverified assumptions.

Remove stale claims and duplicated explanations.

Provide an adapter-author guide describing how a new manufacturer integration should interact with the universal device, remote, streaming, and capability abstractions.

Do not document future functionality as already implemented.

# 15. Phase XII — Final static architecture review

After implementation, perform a comprehensive static review of the resulting source.

Trace the major user journeys through actual callers and implementations.

At minimum, inspect:

1. Discover a device and register it.
2. Select a device without creating a streaming tab.
3. Open remote control for a device.
4. Send a remote command.
5. Change the selected device while a request is pending.
6. Replace or invalidate an endpoint.
7. Lose and regain device availability.
8. Use streaming without remote control.
9. Use remote control without streaming.
10. Close a tab while retaining an independent remote session.
11. Shut down the application.
12. Load, migrate, save, and recover configuration.
13. Register a future manufacturer connector.
14. Handle unsupported or unknown capabilities.

These are static source-tracing scenarios only. Do not execute them.

Look for incomplete call paths, dead abstractions, duplicated state, inconsistent errors, stale documentation, and assumptions that are not enforced by code.

# 16. Execution strategy and autonomy

Organize implementation into substantial, dependency-aware batches.

Do not make one tiny change per phase.

Where multiple findings share a root cause, fix them together.

Where a change spans several packages, update the complete call chain and all affected contracts in the same coherent implementation batch.

Before each batch:

- State the architectural objective.
- Identify affected packages and dependencies.
- Define the intended contract.
- Identify compatibility risks.

Then implement the entire batch.

After each batch, perform static source review of the affected call paths. Do not execute tests or builds.

You may split work into multiple local commits when a commit represents a coherent architectural milestone. Avoid meaningless micro-commits.

Do not stop after producing the assessment document. The assessment is the basis for implementation, not the final deliverable.

If a phase exposes a dependency that requires a prior phase to be revisited, do so.

If a feature cannot be implemented responsibly without runtime or hardware evidence, establish the correct abstraction, document the blocker, and continue with other independent work.

Do not spend excessive time polishing documentation while substantive architecture work remains incomplete.

# 17. Scope boundaries

Do not:

- Implement Android TV, LG, or Samsung adapters prematurely.
- Claim unverified manufacturer compatibility.
- Add speculative identity merging.
- Couple streaming to remote control.
- Couple the TUI to manufacturer protocols.
- Introduce unnecessary frameworks or dependencies.
- Perform unrelated visual redesign.
- Rewrite working subsystems without architectural justification.
- Hide incomplete functionality behind optimistic UI state.
- Expand scope into unrelated features.

# 18. Deliverables

At completion, provide:

1. Initial repository state and baseline.
2. Architecture assessment.
3. Implemented phases.
4. Major architectural changes.
5. Packages and files affected.
6. Important contracts introduced or consolidated.
7. Problems discovered and resolved.
8. Problems intentionally deferred.
9. Manufacturer support matrix.
10. Documentation updated.
11. Remaining blockers and their impact.
12. Explicit statement that no prohibited execution occurred.
13. Starting and ending commit hashes.
14. Local commit history.
15. Working-tree status.
16. Remote synchronization status.

Update the project status documentation so another agent can continue without repeating the entire investigation.

# 19. Definition of success

This mission is successful when CastUI has a coherent, understandable, extensible architecture in which:

- Physical-device identity is independent of protocol connections.
- Device discovery and endpoint lifecycle have clear ownership.
- Remote control is genuinely independent of streaming.
- Streaming is genuinely independent of remote control.
- The TUI consumes stable services instead of owning protocol behavior.
- Capabilities represent actual supported operations.
- Sessions and resources have explicit lifecycle ownership.
- Configuration persistence fails safely.
- Manufacturer integrations can be added without restructuring the core.
- Documentation accurately represents the implementation.
- Remaining limitations are explicit and actionable.

A large number of changed files is not itself success. Architectural completeness, coherent contracts, and removal of systemic weaknesses are the success criteria.

**Do not stop at the first successful patch. Complete the mission in dependency order and leave a meaningful engineering handoff.**

## Phase LXX — workbench interaction checkpoint

The workbench frame now maps F1 seek hit geometry to the actual rendered bar
row and routes inline mouse events by published remote control geometry. Its
files panel is keyboard/mouse selectable and uses the existing browser and
playback flow: selection is inert, Enter performs one explicit load. A
controlling PTY exercised the wide file flow with synthetic video and the
compact/wide layouts have versioned ANSI/PNG evidence in
`docs/evidence/castui-lxx-workbench.md`.

Exact code checkpoint `725098674de3885666b6b16fd9a5ab57f29aeda5` passed CI
6/6 ([53254295218](https://github.com/LeonisauroV/castui/actions/runs/53254295218)),
Termux Runtime 4/4
([53254295219](https://github.com/LeonisauroV/castui/actions/runs/53254295219)),
and distribution 5/5
([53254295228](https://github.com/LeonisauroV/castui/actions/runs/53254295228));
all 15 jobs matched that source SHA.

Continue the already requested next TUI slice: a reversible panel editor
(preview, confirm, cancel, reset, show/hide,
move/resize) whose edit interactions do not call devices. No free drag/drop,
GUI, APK or FFI is included yet. Physical device and owner-terminal behavior
remain NOT TESTED.

## Phase LXXI — reversible workbench layout editor

Code checkpoint: `153299160c3887bda157443badbec8520a7c4ec5`, branch `work/product-maturation-distribution`.

The editor is launched with `e` from the modular workbench. Its local draft previews remote side, remote width, file-panel height and show/hide state. Enter toggles visibility, `r` resets, `c` persists, Esc cancels. This does not issue device commands. The files panel now sits under the player rather than below the remote's taller column. Hidden/clipped file focus is invalidated on resize and the full browser is the fallback. Seek drag begins only inside the rendered progress bar; subsequent drag movement remains clamped.

Production-model regressions, full Go suite, selected race, vet/build and current-source controlling PTY evidence are recorded in `docs/evidence/castui-lxxi-layout-editor.md`. The old PNG status overlap was caused by the evidence converter omitting CSI J erase-display semantics; a fresh raw PTY capture and corrected PNG show a clean editor frame.

Hosted qualification of exact source SHA passed: CI run 53258961891 (6/6), Termux Runtime run 53258961935 (4/4), distribution run 53258961914 (5/5); all 15 jobs passed. Physical TV, Roku/DLNA/Cast, LAN and hardware terminal graphics remain NOT TESTED. The exact-SHA workflows were read back green; next product phase may extend the reversible editor using the same shared geometry, then separately qualify free drag/drop. No GUI/APK/FFI in this phase.

## Phase LXXII — responsive edit viewport and remote hierarchy

Tiny live resize does not leave the layout editor trapped: below 48x16, the
draft controls suspend, Escape stays visible and cancels without device
commands. Remote height is adjustable/persisted within 14–28 cells, default
22; F2 bounds its available body to terminal geometry. Decorative remote rows
and gallery separators are optional and off by default. The grid selection
frame surrounds icon rows as well as the filled label, with hit/focus/scheduler
geometry shared. Evidence is in
`docs/evidence/castui-lxxii-responsive-editor-and-remote.md` and the attached
current-source raw ANSI/PNG captures. The app gallery remains Unicode/text
under Kitty/SIXEL preferences pending safe multi-placement cleanup; physical
graphics and hardware remain NOT TESTED. Next: protocol-gated keyboard text
entry/delete/submit for Roku and Android only, followed by further panel
editing only through the reversible local draft model.


## Phase LXXII qualification — exact-source checkpoint

Final source SHA `cf48552d9cffa5bc514ea6abd01490a7ee3fc2f7` is pushed to `work/product-maturation-distribution`. The additional test-fixture pictograms are original, generic category drawings only; the test suite and PTY gallery still exercise duplicate names by distinct app IDs and the actual synthetic 404 fallback. The 84 raw ANSI/log/PNG artifacts are verified by `docs/evidence/castui-lxxii/SHA256SUMS`.

The exact-source hosted runs are all green: CI 6/6 (`53264987019`), Termux Runtime 4/4 (`53264986910`), and distribution 5/5 (`53264986841`), 15/15 in total. Local full Go suite, selected TUI race, `go vet` and `go build` also passed. Native Kitty/SIXEL gallery placement and physical Roku/Cast/DLNA/terminal behavior remain NOT TESTED. The next requested slice is protocol-gated remote keyboard text entry/deletion/submit for Roku and Android only, retaining safe fallbacks where adapters do not advertise support.

## Phase LXXVI — visual layout editor checkpoint

Continue the reversible panel editor with a real schematic preview and
pointer-based handles. `[M]` moves the remote; `[W]` adjusts remote width;
`[R]` adjusts remote height; `[F]` adjusts files height. The schematic uses
the same normalized horizontal column plan as the live workbench. Pointer
motion recalculates from the drag's initial snapshot, so returning to origin
restores the starting value; losing primary-button state cancels the gesture.
All edits remain draft-only until Save. At 60x24 all actions remain visible;
below width 60 or height 24 the editor suspends with Escape as its only active
action.

Local suite, selected editor/workbench race, vet and build passed on Go 1.27.5
under the 1-worker/1-GiB cap. Real controlling PTYs with synthetic media and
local fixtures are documented in `docs/evidence/castui-lxxvi/README.md`.
Physical devices, physical terminal mouse/rendering and native Kitty/SIXEL
remain NOT TESTED.

Exact source qualification: code SHA `0ba72f47a0c4d24e58cb41e2e4f8dea02cea3b57`
passed hosted CI 6/6 (`53282270209`), Termux Runtime 4/4 (`53282270240`),
and distribution 5/5 (`53282270227`).

Next requested stage: add Apps as an independently selectable/show-hide-able
module in the reversible panel editor, preserving app identity/selection,
scroll, remote destination, and no launch side effect during editing. Keep
free drag/drop, GUI/APK/FFI and native Kitty/SIXEL placement separate.
