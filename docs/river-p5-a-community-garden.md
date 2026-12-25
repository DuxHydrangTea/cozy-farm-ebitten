# P5.1-A Community garden domain (backup, isolated)

Source: Dũng-approved P5.1 spec in #cozyfarm 25 Dec 13:31 (message
1798180296.120499) and typed contract lock 13:36–13:37. P5-A owns
only persistent domain, economy and clock hooks; it does not add or
modify authored town maps, assets, UI, or a playable board. A shipped
registry lacking `community_garden_board` fails closed; B/C supplies
that existing-contract ID, service `talk`, and approach [4,43]. Tests
rename an unrelated booth only in a temporary synthetic registry, not
in the actual bundled map. No real user save or licensed PNG is used.

- Stable project `community_garden`, schema 1. Typed immutable v1
  catalog 20 Wood (canonical `State.Wood`), 8 Stone (70), 6 wheat produce
  (`ProduceItem(CropWheat)`), 120 xu (`State.Coins`). The first confirmed
  donation snapshots cost. Changing later defaults cannot retroactively
  rewrite the saved cost. All quantities exact, no clamp or refund.
- `CommunityGardenView()` returns a detached value. Line Max is
  `min(Owned, Required-Donated)`, disabled reason typed. `ClaimReady`
  indicates completed/care-day eligibility; `CanCarry` is capacity,
  `ClaimDisabled` includes location and phase. `NearBoard` requires
  actual `NearbyVenue()==GardenBoardID` and active town.
- `PreviewGardenDonate(material,n)` and `PreviewGardenClaim()` return
  transient owner/one-shot B0-bound tickets. `Quote()` detaches transaction
  slices. `Cancel()` is irreversible for the ticket, not the farm.
  `CommitGardenDonate/Claim` revalidate location, exact time/progress,
  B0 bag/wallet/wood/sequence before atomic debit/grant. Any failed commit
  retires the ticket and preserves the whole persistent snapshot. Both use
  `EventTransaction`; source IDs `project:community_garden:donate:<material>`
  and `project:community_garden:claim`, no nature collection event.
- Final donation records fundedMinute and strictly next 06:00 readyMinute
  even when funding at 06:00. One hook after `Advance` covers dense and
  ordinary loops. Completion records exact readyMinute regardless of
  skipped days. No transaction, receipt, auto-save or reward on dawn.
- Reward 3 `SeedItem(CropWheat)` when completed immediately, subsequent
  claim eligibility zero-based `EconomyClock().DawnDay+3` after successful
  claim. No accumulating reward or consuming cooldown when bag is full.
  `MarkGardenInaugurationSeen` requires completed + InTown + unseen;
  call only from live Update after actual visible garden, never Draw,
  panorama/F4, load or clock settlement. No event for the marker.
- Additive `State.CommunityGarden *GardenProgress` JSON
  `communityGarden,omitempty`; nil old save stays nil and funding 0.
  The first successful donation selects top-level save version 5. No
  preview/open/marker creates progress or upgrades a save. All zone changes
  retain V5 while durable garden state exists, including indoor visits.
  Without garden, old v1 farm/v2 town/v3 interior semantics are unchanged.
  P4.2 can add its separately validated durable affinity V4 case below V5
  in `requiredZoneVersion`; no bare unknown version is accepted. This
  prevents a pre-garden writer from silently deleting contributed items
  and project progress. Browser CAS also rejects an already-open old tab.
  `ValidateLoaded` checks the complete snapshot and whole farm before
  reconciling an overdue valid construction, without writing or emitting.
  Reject wrong project/schema/phase/timestamp/cooldown, negative or over
  cost, bounds/overflow, impossible ceremony state. Browser save uses the
  existing strict CAS path, with no new backing record or licensed art.

Tests are domain and save only: actual New/Travel and synthetic board,
all material paths and B0 stale/duplicate/ownership/cancel, normal and dense
05:59/06:00 and skipped days, completion + ceremony/claim no replay,
seed stack boundary, old and v1/v2/v3 save, stale browser tab, full bag,
actual kitchen escrow/journal/shipping preservation and strict V5 downgrade gate. P5-D should re-run
with authored P5-C content and P5-B input actions. Native visuals, maps,
and F4/F8 remain separate acceptance gates.


## A+C integration note

The separate A checkpoint's synthetic board marker has been replaced in the
combined candidate by the actual authored C board [3,43], approach [4,43].
The same A tests now walk via the real town approach; a truly old missing-board
registry is reconstructed in test only. A's domain implementation, typed
contracts, persisted economics and settlement remain unchanged. B UI and
native acceptance are still separate gates.
