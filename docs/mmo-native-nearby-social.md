# Native MMO nearby residents and community garden

The existing F3 journal gains a fourth tab **Gần đây**. E opens this tab only
after the current portal and real shop E routes decline the input. At a
merchant counter use F3 → Gần đây for social actions; shopping keeps priority.
The town HUD advertises these choices. Farm/indoor/transition modes do not
permit any of the five new commands. No separate modal competes for movement.

The same journal open/read/confirmation path requires an owned GET after
opening, an exact current town lease, stopped pump and newer fresh self idle
frame. Read-only town projection uses the actual settled cursor's seconds,
matching the server's native NPC schedule; never advances time, calls a local
greet/gift/donation/claim mutator or manufactures proximity. The explicit
target is the native NearbyAffinityResidentAt result (including authored
merchant counter reach), not a guessed nearest public NPC. The server still
validates the actual live pose, time, CAS and receipt.

* Greet an actual nearby resident; first greeting and daily talk are
  authoritative. Hoa's real greeting unlocks the existing kitchen.
* Gift one actual eligible bag unit, show owned count and expected score
  change; only after meeting, once per care day, score below 100. Use original
  item icons and resident idle sprite. No automatic gift or favorite inference.
* At the actual garden board show four material contributions, donated/required
  and owned amounts. Select material and quantity (-1/+1/+10/max), then
  deliberate exact confirmation. V12 physical wheat units and coins are shown
  without converting back to legacy lots.
* Claim actual seed reward only when the native garden view says ready and
  bag has capacity. Ceremony button requires the native exact board approach.
  Construction, cooldown and unavailable conditions never fabricate rewards.

All five actions are ordinary typed mode-bound POSTs from the existing shared
sender, with exact generation, immutable UUID/payload on uncertainty,
receipt validation and an owned GET at or above the committed revision.
The journal freezes the exact read/target/label/payload; no optimistic update,
no local saves, no separate retries. Successful messages are displayed only
after the authoritative sender's receipt/read reconciliation. The same private
farm snapshot and town actor remain in place.

Loopback test-only navigator can spawn at a collision-valid real authored
stance; this accelerates QA of interaction without replacing the production
server's reach, mode, auth, command, receipt or snapshot logic. The fixture
uses synthetic accounts/data and no purchased art. It is not a GPU/human play
session or a PostgreSQL persistence proof.
