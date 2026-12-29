# Native MMO production — exact farm service doors

C2 extends the existing E service modal with warehouse, silo, greenhouse,
mill, windmill and material stall. The exact placed footprint and stable
warehouse or station identity comes from the validated server snapshot.
The real native door checks use confirmed live feet, not a checkpoint or
camera. The shared atomic stopped witness is still the only fresh command
authority. Every operation is separate preview/confirmation and receipt.

- Warehouse: select actual item from bag/shared storage, direction, exact
  amount (1/10/100/max and step). Native maximums and quote enforce V12
  item-stack capacities. Warehouse ID 0 is exact legacy starter only; the
  first allocation changes identity and requires reopening at the door.
  Legacy wood stock and warehouse upgrades have **no** typed registry
  command; the panel explains the missing legacy wood route and does not
  simulate an upgrade or expose direct State mutation.
- Silo: actual shared ration deposit/withdraw quantities and explicit
  auto-feed toggle, with shared reserve/capacity/covered-pen status.
- Greenhouse: exact crop selection and native whole-lot seed extraction
  preview. Old wood batch start/sale remains independent.
- Mill/windmill: actual six timed crop recipes and batches, two-slot
  queue, immutable selected job ID and exact ready timer/outputs. The
  existing native preview helper yields only a local value projection;
  any transient ticket is immediately discarded, never committed.
  Old wood-batch start/sale remains an explicit separate action.
- Material stall: exact chosen wood quantity and server-authored quote,
  no generic bag or produce sale fallback.

These routes preserve current V12/M2 domain behavior rather than invent
NPCs or fake commands. Synthetic domain tests prove exact transfers,
identity allocation and stale rejection, whole-lot seed conversion,
server-owned elapsed time, timed escrow/collection and old batch payouts
for the existing catalog. The first service test used too narrow a farm
fixture for a large mill; the final fixture uses a real legal placement
selected in a wider synthetic region. No private saves or GPU/PG claims.
