# Native MMO journal presentation lane

This is a read-only native layout and typed intent builder, not a connected
shell feature yet. Proposed F3 (F2 remains shipping, B construction); visible
button and shell routing are integrated with the common mode-aware sender.

## Integration contract

* Open with a valid owned private snapshot and current farm/town mode.
  `ReadSerial` is a shell-owned monotonically increasing counter advanced ONLY
  on validated owned GET installation. Opening records a floor and requires a
  subsequent validated GET; coalesce `needRead` with the shared pending owner
  rather than posting reads every frame. Set Fresh false on stale cursor,
  unknown receipt/read, token/mode change, or until authoritative catch-up is
  coherent. Do not locally advance a clock or refresh resident orders.
* Pass identity (account/farm, auth/mode epoch), loaded revision, current mode,
  settled private State, server NatureReady metadata and actual native
  complete pixel readiness. `Idle` is a shell admission witness for neutral
  input and authoritative stopped actor. For town use current exact
  FishingModeLease plus fresh self idle TownFrame, never local stream generation.
  Context must be rebuilt on each input from current trusted shell state.
* While modal open, shell sends Stop to actor and suppresses other modal,
  movement, build, portal and command inputs. Focus loss/held keys, pending
  shared operations, mode/auth switches invalidate confirmation and pressed
  targets; no key/button-repeat confirmation. Input Neutral means all relevant
  buttons/keys released. Keyboard/D-pad focus and pointer press/release both
  use exact enabled stable row identity. Escape/B closes or cancels.
* `Update` returns a typed immutable intent only after a separate default-Hủy
  confirmation. The preview freezes the exact revision, lease, target, label and payload bytes against the applied read serial and State identity. Any replacement view invalidates press/confirm even at the same revision; accept rechecks exact typed equality and emits the captured immutable intent. Emission raises the local read floor; a second action needs a separately installed validated GET. No UUID here. Shared sender must create UUID once, preserve
  exact request/revision/payload on uncertain retries, use exact server town
  generation header for applicable command, validate receipt and owned GET
  at/above receipt revision before installing/displaying success. Observation
  intent carries a lease witness to compare against the still-current socket
  before fresh submission; never use it to infer authorization. The sender
  owns pending, replay, acknowledged floor, reconnect and error UI. Do not
  silently re-quote or mutate with a new UUID on failure.
* Draw last using the private snapshot renderer's original collection icons
  and original NPC idle sprites, not offline journal activation or writer.
  Local UI state (tab, group, filter, selection, page and confirm) is disposable.
  No direct local State/store/claim/pin/story mutation. All 3 journal commands
  and 1 observation command are server POSTs, never offline save calls.
* All Nature controls require server capability AND local assets. Nature
  group never uses a partial denominator. Preview uses the existing native
  CollectionObservations on detached read-only town pose, including swept
  reach, exact fixture IDs, visibility hours and care-day budget. No coordinates,
  readiness, reward, or time travel in payload. Shared purple flower/butterfly
  tile has separate choices, no inferred nearest fixture. Nature reward
  requires denominator four and corresponding unique threshold/earned marker.
* Scope excludes greet/gift/shop, delivery, fishing, indoor and offline.
  Story shows only unlocked content (read marker must come from server);
  pin is explicit desired boolean, not implicit toggle on replay.
