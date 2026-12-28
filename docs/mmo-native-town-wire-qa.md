# Two-client native town wire witness

This test exercises the actual native shell against the real local combined
MMO server, with **only test-owned in-memory persistence**. No personal save,
external listener, database, account, or gameplay source is changed.

## Running

Headless shell, programmatic actions (Linux or Windows):

```sh
go test -race ./internal/desktop -run '^TestMMOTownNativeShellRealTCP$' -count=1 -v
```

Windows crosscompile (does not run the test):

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c ./internal/desktop
```

Optional genuine Ebitengine renderer capture on an authorized native machine:
set `COZY_MMO_TOWN_GPU=1`, `COZY_QA_ASSETS` to the owner-authorized local
asset root and `COZY_QA_PRIVATE_OUTPUT` to an existing private output
directory. Optionally set `COZY_MMO_WIDTH=960` (otherwise 1280×720). Run only
`TestMMOTownNativeGPU` in a fresh test process (one native RunGame session).
No public upload, raw asset export, fake image or screenshot composition.
Without these settings the GPU test explicitly skips.

## Actual runtime path

- Fixed server clock and test-only in-memory auth/account/session/farm CAS
  repository. Real production `server.NewCadenceTownHTTP`, actual auth
  Register/Me/Farm, actual client HTTP/WSS transport over loopback TCP,
  actual room allocator/swept movement, and actual native `mmoShell` lifecycle.
  No PostgreSQL claim. Only two synthetic authenticated accounts participate
  in wire activity. Before listener startup, a second real room is
  materialized through 50 temporary allocator reservations plus the second
  room reservation, then all are removed. This just supplies two empty
  channels for the witness; no fake occupancy/room IDs/peer frames.
- Each synthetic farm begins at a trusted collision-valid fractional
  private gate through one explicit test-owned CAS, revision 1. No
  client coordinate API. Both real farm sockets must be ready before
  the native F6 chooser callback; selection goes through the real
  channel selector and callback. Physical keyboard/mouse input is not
  claimed; the witness calls the same shell actions programmatically.
- Both authoritative self IDs are distinct in one channel; each native
  presentation buffer renders the other peer and excludes self. B moves
  through real cardinal input to native swept server feet; A observes
  that movement in actual socket frames and presentation interpolation.
- B switches channel using server occupancy. A single deliberate
  below-floor response is injected **after real accepted join**, only
  for B's owned GET, leaving persistence untouched. The shell must
  retain revision floor, drop old socket/peers, remain blocked in
  recover_join, and explicitly retry the same channel. Then both
  authoritative single-room snapshots/presentation buffers must isolate
  actors across channels.
- Close B's actual town socket with a real buffered frame and terminal
  notification both present. The next shell poll prioritizes terminal,
  clears old peer/self state and keeps farm input blocked. Retry exact
  channel; old local connection generation cannot reapply its snapshot.
- Send real directional input to reach the native town portal, stop
  at actual confirmed reach, invoke the ordinary leave callback
  (same as E). Require owned GET and real farm socket, exact fractional
  private exterior/revision, no TownVisit, no other account disturbance.
  Compare test-owned durable bytes, revisions and cursor with baseline;
  compare private shell snapshots with freshly decoded committed
  bytes. Only two explicit trusted fixture CAS writes, no gameplay or
  tool-impact writes, no local offline save path, no simulation advance.
- Headless witness uses a minimal presentation holder solely to avoid
  GPU texture creation and never calls Draw or fabricates images.
  Optional GPU witness allocates the normal native renderer with the
  provided real assets, invokes actual `mmoShell.Draw` for both clients,
  checks durable state byte identity before/after draws and writes
  separate private PNGs for chooser/shared room/isolated rooms/private
  return through the existing native capture helper. Filenames use
  exclusive creation, so existing captures are never overwritten.

Scope note: this validates real native shell actions and transport, not
physical focus/key injection, native GPU execution without an authorized
machine, production database durability, unrelated farm cadence/fishing
UI, or public deployment. Renderer captures must be reported only when
the optional native test actually ran successfully.
