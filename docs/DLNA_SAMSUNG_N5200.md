# DLNA playback validation: Samsung UN40N5200

**Status:** manual playback was validated independently on one physical
television. CastUI now has a native, brand/model-agnostic DLNA implementation,
but it has not been physically qualified; this report is evidence for the
transport sequence, not proof of CastUI playback or a guarantee for other TVs.

## Test result

- Target: Samsung `UN40N5200`, Tizen, advertised as model `18_KANTS_FHD`.
- The user confirmed that the selected sample media video appeared on the TV.
- UPnP `AVTransport` changed from `TRANSITIONING` to `PLAYING`; `RelTime`
  advanced on repeated polls, and `GetMediaInfo` returned the exact media URL
  and a duration of `[approximate time]`.
- The TV requested the media with `HEAD`, `GET 200`, and `GET 206` (byte range).
  The server returned the declared content length and correct range metadata.
- A later TCP snapshot showed about 48.7 MB acknowledged and a delivery-rate
  estimate of 3.72 Mbit/s, versus about 2.86 Mbit/s average media bitrate.
  The renderer remained `PLAYING` through the sampled interval; this was not a
  full-length, one-hour soak test.
- The audio stream is AAC-LC stereo at 48 kHz. Read-only
  `RenderingControl` queries reported volume [not recorded] and mute [not recorded]; those values
  do not prove audible output. The user's confirmation covered the picture,
  not a separate audio check.
- No settings were changed, no pairing was initiated, and no unrelated media
  was sent.

## Media compatibility assessment

The selected MP4 was [approximate media size] bytes and contained H.264/AVC Main, Level
4.0 video at 1920×874 and about 23.976 fps, plus AAC-LC stereo audio at 48 kHz.
It had no subtitle track. Its overall average bitrate was about 2.86 Mbit/s.

Samsung's 2018 developer table lists the `18TV_STANDARD3 (FHD)` class with MP4
support, H.264/AVC profiles, AAC audio, up to 1920×1080 at 60 fps, and a 20
Mbit/s video bitrate limit. The table is grouped by an internal model class; it
does not explicitly map `UN40N5200` to that row, so treat that model-to-row
association as an inference, not a model-specific guarantee. The tested media
is within those listed FHD limits.

Independently, the TV's live `ConnectionManager:GetProtocolInfo` response
advertised 51 `video/mp4` sink entries, including `AVC_MP4_EU` and the generic
`http-get:*:video/mp4:*` entry. It did not advertise a specifically named
HD H.264/AAC MP4 profile for this file. The generic MP4 sink entry plus the
successful hardware session are the direct DLNA evidence; the Samsung codec
table is supporting decoder documentation.

The original file's `moov` atom was not at the beginning. A lossless fast-start
remux moved the index before `mdat` without changing the audio/video streams;
the resulting file differed in size by only 69 bytes. This was used to make
MP4 initialization and seeking available early, not to change codec or quality.
It does not establish that the TV could never play the original layout.

For inspection and an equivalent lossless remux:

```sh
ffprobe -v error -show_format -show_streams -of json "$FILE"
ffmpeg -i "$FILE" -map 0 -c copy -movflags +faststart "$OUTPUT"
```

Keep the original untouched, compare the probed streams before/after, and
verify that `moov` precedes `mdat`. Convert audio/video only if a measured
codec or profile incompatibility remains after direct play and remux testing.

## Working DLNA delivery sequence

1. Discover the renderer with SSDP (`M-SEARCH` for
   `urn:schemas-upnp-org:device:MediaRenderer:1`) and read its device
   description. Use the `AVTransport` service's advertised `controlURL`.
   For this TV, the SOAP control URL was `/upnp/control/AVTransport1`; the
   similarly named `/AVTransport_1.xml` is the service description, not the
   control endpoint. Posting SOAP to the wrong URL returned HTTP 400.
2. Call `ConnectionManager:GetProtocolInfo` and compare the TV's `Sink` list
   against the actual media type. Do not infer Google Cast support from DIAL
   or from a generic MP4 entry.
3. Bind the HTTP server to the LAN interface that can reach the TV. Serve only
   the selected regular file and provide `Content-Type: video/mp4`, exact
   `Content-Length`, `HEAD`, `Accept-Ranges: bytes`, correct `206`
   `Content-Range` responses, and HTTP/1.1 persistent connections. The
   successful test also returned `transferMode.dlna.org: Streaming` and
   `contentFeatures.dlna.org` with `DLNA.ORG_OP=01` and `DLNA.ORG_CI=0`.
   A fresh, unguessable, single-resource URL avoids stale-client caching and
   accidental directory exposure; do not expose the rest of the media tree.
4. Supply a DIDL-Lite item in `CurrentURIMetaData`, including a title, video
   class, resource URL, size, duration, bitrate, resolution, and a
   `protocolInfo` compatible with the sink (the tested resource used
   `http-get:*:video/mp4:*`). XML-escape the DIDL-Lite document as the SOAP
   `CurrentURIMetaData` string.
5. POST `SetAVTransportURI` with `InstanceID=0`, then `Play` with `Speed=1`.
   For reliable reporting, poll `GetTransportInfo` and `GetPositionInfo`; use
   `GetMediaInfo` to verify the current URI/duration. HTTP 200 from SOAP alone
   is not playback evidence.
6. Keep the one-file HTTP server alive for the viewing session. Treat a client
   closing a completed buffer/range request as normal when the TV continues
   requesting data and its transport position advances; report genuine server
   errors separately. Stop the server only after the user ends playback.

The observed session first spent several polls in `TRANSITIONING`, then
reported `PLAYING` with an advancing timeline. The TV closed one full GET after
5 MiB and a later range GET after 1 MiB; these client-side closes were logged
as broken-pipe/reset events, while subsequent transport polls continued to
advance. Do not classify such a close as a failed stream without correlating
it with transport state and later requests.

## Subsequent operational observation: second episode

This is later remote telemetry for `sample item`, not a second
independent confirmation of decoded picture or audible sound on the panel.

- The media resource was served from Linux host `192.0.2.55` to the renderer
  at `192.0.2.21`. The resource URL used an ephemeral port and opaque token;
  neither is a stable endpoint to persist. The DIDL-Lite sent for this MP4
  declared size `[approximate media size]`, duration `[approximate time]`, resolution
  `1920x874`, and `bitrate="[approximate bit/s]"`. These are the supplied resource
  metadata, not a fresh independent codec inspection in this handoff.
- During repeated status queries the renderer reported `TRANSITIONING`, status
  `OK`, speed `1`, and a position stuck at `[approximate time]` of `[approximate time]`.
  `GetCurrentTransportActions` reported only `Stop`. A `Seek` using
  `REL_TIME=00:00:00` failed with HTTP 500 / UPnP error `701` (`Transition not
  available`); `Stop` succeeded and the renderer then reported `STOPPED`, with
  only `Play` available.
- After a new `SetAVTransportURI`, the renderer reported `PLAYING` at
  `[approximate time]` after five seconds, with `Pause` and `Stop` available. The
  operator script did not send `Play` because it was not in the advertised
  action list. A later ten-second sample advanced from `[approximate time]` to
  `[approximate time]`. This supports that the renderer recovered into an advancing
  state in this sequence; it does not prove that `SetAVTransportURI` generally
  auto-starts media or that the panel decoded it correctly.
- At the recorded systemd snapshot,
  `independent-streaming.service` was active/running with zero restarts.
  This confirms the separate user service was alive at that point, not that it
  had completed a full-episode soak test or survives logout/suspend. The host
  log also contained client resets and zero-byte `HEAD`/`GET` requests; one TCP
  snapshot showed about 3.94 MB queued to the peer while the UPnP position was
  advancing. These observations alone do not prove buffering or a server
  failure.
- The DIDL `bitrate` value is a metadata caveat: `3,413,546` matches a bit/s
  scale derived from the declared file size and duration, while CastUI's
  `streaming.Media.Bitrate` contract describes bytes per second for DIDL-Lite.
  Playback continued, but the TV may ignore that attribute; acceptance does
  not validate its units. Before relying on it, ensure the producer converts
  bit/s to bytes/s (or omits the optional attribute when unknown).

### Implications for CastUI's current DLNA adapter

The Samsung reports transport actions dynamically: during `TRANSITIONING` it
allowed only `Stop`, while in the subsequent states it exposed different
actions. The adapter advertises `Play`, `Pause`, `Stop`, and `Seek` as general
capabilities, does not query `GetCurrentTransportActions`, and treats action
requests as best-effort: SOAP faults are returned to the TUI rather than
silently treated as success. Error `701` means this seek was unavailable
during that transition, not that the renderer never supports seeking. CastUI
does not retry or infer permanent lack of support from that fault. The numeric
UPnP fault code is not retained in the current error value; its description is.

Source reconciliation on 2026-12-27 found a concrete ownership defect in the
failed-`Load` cleanup: it sent `Stop` without rechecking the renderer's current
URI. The cleanup now revalidates `CurrentURI` before `Stop` and declines to
stop if the recheck already sees a different URI. It retains its ownership
claim if the recheck or cleanup `Stop` fails rather than issuing an
unverifiable command. This is a best-effort guard, not an atomic ownership
guarantee: UPnP exposes the query and `Stop` as separate SOAP actions, so an
independent controller can still change the URI in between. This local
correction is not physical qualification; the Samsung-specific timing and
action availability still require the authorized procedure below.

The observed bitrate discrepancy belongs to the independent producer, not
CastUI's local-file metadata path. `streaming.Media.Bitrate` is bytes per
second; the TUI derives it from file size divided by duration, and the DIDL-Lite
writer serializes that value without changing units. The reported
`3,413,546` therefore remains unverified producer metadata and must not be
treated as proof that the TV validates or uses the attribute.

The external systemd user unit was an operational recovery mechanism for that
independent session. CastUI manages its own server and renderer session and
does not depend on that unit being installed.

## CastUI integration notes

- `internal/media.Server` remains the shared file server. It validates one
  regular file, serves `GET`/`HEAD`, delegates byte ranges to `http.ServeContent`,
  and adds the observed DLNA response headers only for a DLNA session.
- The media URL now carries a random 128-bit bearer token, rotated on every
  `SetFile`; the server exposes only the currently selected file and never
  logs the token. This token is not session-scoped and remains valid until the
  selected file changes or the server closes.
- `internal/device` adds a distinct bounded SSDP discovery source and retains
  validated `LOCATION`, UDN, `AVTransport` and `ConnectionManager` control URLs
  in the playback capability. `internal/dlna` performs SOAP control and
  `GetProtocolInfo` validation; `internal/streaming` provides the neutral
  session contract and protocol connector service.
- Cast, Roku Media Assistant and DLNA remain separate registered transports.
  DLNA polling maps `STOPPED` to idle, not natural completion; it does not
  advertise queue auto-advance. The TUI owns each session and explicitly
  applies its existing stop-if-owned policy before closing it.
- Prefer original direct play, then lossless remux, then only the necessary
  audio/video conversion. Keep `ffprobe` preflight and the TV's live
  `SinkProtocolInfo` as separate evidence; do not promise a specific DLNA
  profile from a wildcard MIME entry.
- UPnP state and HTTP delivery can show that the renderer accepted and
  advanced a stream, but cannot prove that the panel displayed decoded frames
  or that audio was audible. Keep that distinction in the UI and test reports.

## Future CastUI physical qualification

Run this checklist only after the independent Samsung streaming service has
finished and the project owner explicitly authorizes physical-device testing.
Do not run it as part of local implementation or automated validation.

1. Start CastUI's normal discovery and confirm the Samsung renderer appears in
   the TUI device list with protocol `upnp-avtransport` (DLNA / UPnP AV).
2. Select a known-compatible local media file and start playback. Confirm the
   renderer reports `PLAYING`, its reported position advances, and the TV
   displays the expected content.
3. Exercise pause, resume, seek, and stop; record which operations the device
   supports and any SOAP errors rather than assuming support from HTTP success.
4. Close the playback tab and confirm CastUI releases its session/server; make
   sure teardown does not stop playback that no longer belongs to CastUI.
5. Run one Google Cast playback regression and one Roku playback regression,
   including Roku's existing Media Assistant / PlayOnRoku behavior where
   available. Record each device model, transport, media format, status, and
   outcome without treating another protocol's success as DLNA evidence.

## References

- [Samsung UN40N5200 support](https://www.samsung.com/ca/support/model/UN40N5200AFXZC/)
- [Samsung 2018 TV video specifications](https://developer.samsung.com/smarttv/develop/specifications/media-specifications/2018-tv-video-specifications.html)
- [UPnP AV: the technology basis of DLNA](https://upnp.org/resources/documents/UPnP_AV_tutorial_July2014.pdf)
- [OCF UPnP MediaServer / MediaRenderer resources](https://openconnectivity.org/developer/specifications/upnp-resources/upnp/mediaserver1-and-mediarenderer1)
- [DLNA guidelines](https://spirespark.com/dlna/guidelines)