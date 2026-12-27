# MMO V1 — town client presentation (M0 mock)

**Not live multiplayer:** this is presentation and mock QA only. The M3
transport will provide the actual channel list, room join/lease and snapshots;
the server retains authority over movement and all farm state. The default
offline game never initializes the presentation (nil pointer), and an offline
save contains no remote actor, channel, token, or account information.

## Adapter handoff

Use the existing `internal/mmo/protocol` DTOs, not another wire schema:
- `Selector.SetResponse(protocol.ChannelsResponse)` supplies the server's
  channel list and actual 50-seat occupancy.
- The desktop controller hooks `riverMMOTown.refresh` and `join(epoch, id)`
  only for authenticated MMO; list responses/errors call `channelsResponse` / `channelsError`; join completion calls `joined(epoch, channel,
  publicActorID, code)` on the game thread. Errors do not switch room;
  a successful join invalidates the previous WS generation and clears poses.
- Deliver `acceptSnapshot(epoch, protocol.TownSnapshot, monotonicReceiptTime)`
  on the game thread. Capture the epoch of the connection when it is created;
  do not tag old callbacks with the current epoch. Call `leave` on disconnect,
  logout, or exit to a private farm. No peer is rendered in the farm.
- Use the transport's authoritative local player position and motion/input
  contract for the player itself. Do not reuse offline `stepTown` as an online
  authoritative movement engine. No movement networking is added in this PR.
- The model stores at most eight full snapshots and up to 49 other peers.
  20 Hz server / 10 Hz snapshots / 150ms delayed interpolation. Stale,
  cross-channel, non-finite/out-of-map or over-capacity frames don't replace
  accepted state. New sequence at the same server tick replaces membership in
  place; a leave/rejoin never interpolates across a removed actor. The cursor never regresses; hold the newest received pose
  when packets stop; snap on discontinuities or uncovered gaps >300ms.
- Render using existing default player sprite and the actual town depth queue,
  cull to view, reserve HUD/chatter space for nameplates, deterministic nearest
  first overlap suppression, Vietnamese Noto font 17 logical px, ellipsis
  instead of shrinking. Reduced Motion disables remote gait animation without
  changing their authoritative position. No new sprites or paid assets added.

## QA

CPU-only:
```sh
go test ./internal/mmo/townclient ./internal/mmo/protocol
go test ./internal/desktop -run 'TestMMOTown|TestTownDrawDepthAndCamera'
go test ./internal/mmo/townclient -run '^$' -bench BenchmarkFullRoomPoses -benchmem
```

Desktop **mock** captures: build the native executable from this exact head and
launch with the project's normal private asset root. For example, use the
existing `--river-debug` command with `--scene mmo-town-players` and
`--capture <absolute fresh TEMP subdirectory/players.png>`. Use `--assets <private asset folder>` and `--size 960x600` or `--size 1280x720`. Scenes: `mmo-town-players`, `mmo-town-dense`, `mmo-town-channels`,
`mmo-town-full`, `mmo-town-disconnected`, `mmo-town-reduced`, `mmo-town-loading`, `mmo-town-pending`, and `mmo-town-night`. The debug entry owns an unsaved disposable farm, walks to
town via actual movement/collision; mock peer positions use the real map's
walkable cells. This does not prove networking.

Acceptance: Windows/native renderer with original assets; zero texture cuts
or UI overlap, correct 49-remote culling and stable depth, Vietnamese nameplates
readable at both viewports; no offline save mutations. M3 separately requires
real two-client and 50/51 capacity/reconnect tests and measured performance.
