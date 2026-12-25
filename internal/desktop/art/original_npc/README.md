# Original NPC portraits — approved 64×64 V3 art candidate

24 original PNGs, exact eight existing IDs × neutral/smile/thoughtful.
No licensed pack pixels. The complete art set has been reviewed and approved
for this proposed integration. The draft PR still requires full native pack,
CI and coordinator acceptance before merge or deployment. The pinned
manifest's historical draft field records the original art handoff, not
current publication approval; it remains byte-identical for provenance.
The matching source generator files and art review notes are tracked here.
Reproduce in an empty scratch folder (see SOURCE.md).
Exact manifest SHA256 8716ca5f7122c707b6cbf16c4896e88687565b14cc2d0b77d351022a509dd372.
The review-delta.json pins 15 changed expressions for Thảo/Nam/Bình/Sơn/Tư;
the accepted nine Liên/Hải/Hoa PNGs are byte-identical to the previous candidate.

All 24 filenames and keys are unchanged. PNGs are the only embeds; source
manifest and checksums are tracked but not embedded. The cached loader
validates exact 64×64 8-bit RGBA, manifest hash, binary alpha, one transparent
border pixel and nonempty silhouette for all 24; any invalid frame fails
the full set closed. Old 32×32 V2 data is rejected, not scaled as 64×64.
Renderer remains text-readable without art; no external fallback is loaded.
