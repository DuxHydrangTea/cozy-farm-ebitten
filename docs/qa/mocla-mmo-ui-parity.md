# Mộc & Lá MMO farm UI parity

Base: recovered V1 bfdce48e2dfc398d255b0a9ad351fa17e00cce91, tree 6138d35e555f42a4dad88171419bbe43d38ddf57. Includes the separately tested F1 theme checkpoint cc5a889.

- F1: matching Mộc & Lá panel, keycaps and controls in farm/town/interior. Actual help input and reduced-motion persistence remain unchanged; farm copy now describes I and F2 separately.
- I on the farm: personal build/material stock, farm produce/seed inventory and shared warehouse read model; pages and item selection, no snapshot mutation. A warehouse transfer opens the existing server-authoritative service only with the live stopped witness and near-door identity check. Existing warehouse quantity/review/confirmation/request logic is retained; no legacy wood transfer, quickbar editing, local save, or town/interior I implementation is implied.
- F2: existing shipping/work flow, immutable quote, quantity, request and receipt unchanged. I/F2 switch discards old consent; reused modal exclusion stops movement and recovery clears both.
- Warehouse presentation: original icons fit 40px cells; same Draw/input geometry. No purchase, balance adjustment, storage schema, save, server logic or asset pack changes. Atlas allowlist adds only the original `internal/desktop/mocla/atlas.png`.

Validation on isolated Linux desktop (Xvfb + llvmpipe; not physical Windows/FPS):
- 37 focused top-level tests + 27 subtests (64 PASS): I read-only/F2 isolation, live real WS door admission and far rejection, geometry, existing F1/F2, warehouse/silo, cadence, recovery, farm view, refill and neutral latch.
- Native at 960x600 and 1280x720: 5 inventory/warehouse/shipping Draw fixture screens + 4 F1 screens, with real local icon assets where applicable; separate existing 10-frame actual HTTP command GPU witness at both sizes covers sow/water/early reject/harvest lost ACK/retry/ship 40/withdraw 10/logout, five committed receipt IDs.
- Windows amd64 crossbuild and go vet PASS; actual 33 browser-target local embeds match exact allowlist. Full CI/physical Windows and integration with On's LF candidate remain separate release gates.

No screenshots, purchased assets, raw saves, database credentials, or test output are in this change.
