# Native online farmhouse (private, authoritative)

Scope: the authored `river.main-house` only. No invented town interiors,
local save, free teleport, speculative movement, or offline simulation.
The committed V12 farm always keeps the exact exterior checkpoint and
`Interior.Visit == nil`; the native renderer uses a temporary projection
of the verified room pose and committed furniture.

- Stand stopped at the actual farmhouse doorstep; E / controller X requests
  one entry from the current farm socket. A successful response supplies a
  revision floor, not a live session. The client must establish the room
  socket and match its revision to an owned committed GET.
- WASD / arrows / left stick send cardinal direction only. Focus loss,
  modal interactions, busy frames and terminal streams stop input.
  Physical neutral while focused and enabled is required before resuming.
  Movement animation is cosmetic; positions are the latest server feet.
- E / controller X at the actual indoor exit requests one leave; verify a
  current farm socket and owned GET before returning to the exterior.
  On ambiguous entry, leave, or stream loss, R explicitly verifies mode.
  Only a recognized indoor 403 permits a farm probe. No transition POST
  retry or offline fallback. Esc signs out outside the build panel.
- B / Y opens the native furniture panel. Select a decor with Z/X or mouse;
  move the cursor with WASD / stick or mouse. P buys; Space reviews place;
  M captures the authored placement reference then Space reviews move;
  R reviews reclaim. Same native mouse buttons work. Review defaults to
  cancel; focus loss discards it. Confirm creates one typed request using
  live stopped room evidence, exact native quote and revision. The owned
  capability GET can briefly freeze the room: wait at most 550ms for the
  same position/revision/generation to thaw and acknowledge Stop, else
  no command POST. Only server receipt and owned GET update displayed stock,
  coin and geometry. An uncertain UUID is retained per owner even across
  logout. R first queries exactly its headerless receipt, then explicit
  mode recovery if needed. No newly leased command is synthesized.
- The native projection has no save button; persistence is server-owned.

QA (synthetic accounts, no production/private saves):
`go test -race ./internal/mmo/client ./internal/desktop -run 'TestIndoor|TestMMOIndoor'`.
The native witness uses production HTTP routes, real loopback WebSocket,
native collision geometry, synthetic in-memory persistence and programmatic
shell controls. It exercises entry, all four furniture commands, deliberate
corruption of the actually committed reclaim receipt, identical UUID replay
without another revision, room movement, held-input focus stop, terminal
reconnect, exact private exterior return and unchanged second owner.
This is not physical-keyboard/GPU or PostgreSQL evidence. Real renderer
visual acceptance requires the licensed asset library and a display.

Fresh furniture intents retain only their original opaque local room
connection epoch and wire generation (not the socket or bearer). The same
owner and revision on a replacement socket cannot reuse that intent as a
fresh action, even if its wire generation repeats. Historical replay
remains headerless and independent of a live room.
