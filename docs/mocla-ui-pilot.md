# Mộc & Lá — desktop UI pilot
Scope: source-only visual pilot on #90 677108b. Login/register/loading/reconnect, town channel selector/HUD and F2 online inventory/shipping. No gameplay, transport/auth/sync, save, item art, hitbox, control or database changes; not a full UI overhaul. Keep the existing Noto text, platform layout, semantics and prices. Primary, secondary, hover, focus, disabled slots and current-channel selection are visually distinct; no baked text. The shared 9-slice painter uses pixel nearest-neighbor and cached immutable subimages; logical hitboxes are unchanged. It uses 2px native corners where they fit and 1px for narrow controls, with no new GPU texture allocation per frame.

## Art source
Original, code-drawn atlas `internal/desktop/mocla/atlas.png` (360 x 252, RGBA), only the UI frames are consumed in the pilot; original item examples are unused. No purchased assets included. To regenerate from Python/Pillow:
```
python tools/art/mocla_atlas.py /tmp/mocla-rebuild
cmp /tmp/mocla-rebuild/ui_atlas.png internal/desktop/mocla/atlas.png
```
The manifest in temporary output provides original sprite coordinates/slices; renderer maps only named geometric components. All text remains dynamic; actual items continue to use the existing game art.

## Pilot acceptance
- Original #90 and this exact renderer built from isolated local checkouts. Native Linux Ebitengine/Xvfb with owner's authorized local asset root, no real save: 960×600 and 1280×720, login/register/loading/reconnect/logout and shipping command witness (sow/water/harvest/shipping receipt + withdraw). Existing town channel mock DTO scene rendered with actual town art at both sizes; this isn't a physical two-client playtest or a production server. Before/after captures delivered in project Slack, not committed here.
- Original atlas rebuild byte-identical, 32 mapped 9-slice components tested for binary alpha, bounds, coverage, no overlap and fixed corners; focused channel/ship/auth hitbox tests pass. Windows amd64 cross-build and desktop vet pass (not a Windows runtime or FPS claim).
- The current #90 manual sync button's behavior is intentionally unchanged. On owns that subsequent gameplay change.

### Phase 2 (isolated, recovered V1 base bfdce48)

F1 Help uses the same original atlas and cached 9-slice renderer in farm,
town and indoor modes. Only presentation changes: paper frame, green header,
keycap rows, alternating row backgrounds, compact footer and separate pressed
appearance. Existing text, control hitboxes, recovery behavior, preference
persistence and command gates are unchanged. The original V1 theme pilot is
unchanged. Native F1 captures use a fixed presentation fixture (no live server);
transport/input tests remain independent. No new artwork or dependencies.
