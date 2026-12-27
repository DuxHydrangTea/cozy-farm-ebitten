# F2 online logistics prototype (dependent on M2)
This isolated integration client uses M2 protocol/server adapters and the
server-authoritative snapshot. It is not an offline UI change.

- F2 or header Túi opens the bag/shipping panel. Existing item icons and
  server-read counts, 12-item pages, exact qty controls, preview only.
- Send / withdraw each emit typed item_id + quantity and revision/UUID.
  No local inventory, shipping, clock, price or wallet mutation.
- Strict response DTO validates affected=1, item and exact quantity, a
  single matching bag delta, opposite exact shipping delta, no extra
  fields or coin mutation. Pending or malformed response cannot count
  as success. Same UUID survives retries.
- A new intentional quantity/item/direction selection is required after
  submitting an action. Estimate is informational: the server owns price
  and settlement at dawn.
- Verification: disposable PG real TCP vertical slice + parser and native
  renderer mock. No local personal save/asset/credential stored.
- Follow-on: warehouse deposit/withdraw using exact bound warehouse ID
  and foot from authoritative projection, near door, shared capacity;
  then farm processing and other service-specific panels. Do not invoke
  the original offline mutation hooks. Use movement/lease/cadence
  contract for tool actions; no legacy direct bypass.
