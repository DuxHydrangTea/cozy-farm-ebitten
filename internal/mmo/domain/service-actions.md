# M2 farm service commands

These commands extend the exact typed registry, authenticated farm owner,
server-observed time, expected revision and replay receipt. There is no
generic Interact or client authority over clocks, prices, capacity, stock,
object payloads, output quantities or transaction tickets.

| Command | Payload | Semantics |
|---|---|---|
| silo_deposit | target, quantity | Exact chosen ration amount into existing shared reserve through Begin/Commit |
| silo_withdraw | target, quantity | Exact chosen reserve amount into bag; never silently clamps |
| silo_toggle_auto | target | Toggle existing shared auto-delivery flag through Begin/Commit |
| greenhouse_seed | target, crop_id | One authoritative V12 crop lot into 2 same-crop seeds |
| station_start | target, recipe_kind, crop_id, batches | Start 1–10 batches of an existing timed recipe; server derives inputs, immutable pending outputs and ready time |
| station_collect | target, job_id | Collect the exact ready job through existing station ticket; requires entire output capacity |
| watering_upgrade | empty object | Existing outdoor farm U policy; server derives next tier, V12 coin price and refill |

`target` is the shared strict BuildingRef: exact object kind, foot,
quarter-offset and stable object/station ID where allocated. Uninitialized
timed station has empty StationID only until first successful start; after
allocation every subsequent target must match its actual StationID. Job IDs
are scoped to that exact station. Silo/greenhouse have no allocated numeric
ID; exact object identity plus expected revision prevents replacement
reuse. Service doors must be both within 25 native pixels and reachable by
the actual grounded collision sweep from the persisted player. A pair of
free endpoints does not imply reach. Watering upgrade retains existing
farm-zone policy and does not fabricate a new NPC or Well prerequisite.

The optional `service` result reports actual bag deltas, reserve/auto
state, station/job identity and pending output metadata, or coin delta
and new water level/capacity. Pending outputs are not inventory until
successful collect. Existing M1 result bytes remain unchanged when this
field is omitted. A failed command discards its entire transaction-private
candidate, including tentative time progression.
