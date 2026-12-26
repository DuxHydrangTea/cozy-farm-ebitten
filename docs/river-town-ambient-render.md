# Bến Sậy V1: optional ambient renderer

Dependency: the town life contract in PR #31. This lane deliberately changes no
production animal entries, schedule, map, collision, economy, progress, save
version, asset file or web runtime. The old seven yard looks remain required.
Cloud and the art/map team own production configuration after crop/pivot and
terrain evidence is approved.

## Rendering and fallback

- Decode each unique exact-size rooted PNG only once. Validate every authored
  frame (non-empty alpha and full in-bounds crop) across all clip-specific
  sheets before allocating a look. An optional look with a missing/corrupt,
  wrong-size or empty frame is skipped in its original index; log once at
  load. No transparent fake, placeholder, partial look, shifted legacy index,
  or relaxed validation of any required look. Each GPU atlas has one disposal
  owner in the existing town texture cache.
- Existing native 16px tile coordinates, pivots, 2x nearest filtering and
  shared land y-sort are unchanged. A water-static pose is drawn in the
  ground pass after terrain/garden soil, before fishing stand, actors, props
  and line; never again in the land depth queue. The full-town F4 survey has
  the same water pass. Mirrored half-open native bounds cull off-camera poses.
- Authored water clips are not repainted or made transparent; opaque water
  colour/pivot and the full 32x32 plus 8px wet margin at the actual [29,117]
  candidate require the real pack and art review. If they fail, keep the
  production actor off. No collision or fishing target change.
- Reduced Motion, loss of focus, modal and F8 quiet only new optional fauna.
  Existing wind/leaf, brush and fixture loop (including journal butterfly)
  paths are unchanged from main. The optional water look uses the
  first authored idle frame; optional land actors retain true coordinates,
  visibility, facing and clip, with frame zero. Legacy yard and NPC
  movement/clock and actual gameplay cues are unchanged. The existing lamp
  time-of-day frame and scene tint remain in the same draw path; no new glow
  or replacement sprites. Returning to normal uses the current deterministic
  optional pose phase, not queued/catch-up effects. No animation state is serialized.

## Verification and remaining visual gates

The Go fixture creates disposable synthetic sheets matching the existing
seven look dimensions, never licensed pixels or a live save. It checks a
cached-old-pack equivalent (no new files), missing alternate clip, wrong-size
alternate clip, empty alpha, valid two-sheet look, and missing required sheet.
It verifies stable indices, one GPU owner per shared atlas, disposal, water
exclusion from y-sort, native mirrored culling and modal/focus/RM modes.
Five legacy-loop/yard mode regressions verify original frame selection and
visibility windows (including the journal butterfly), and all seven prior
look poses. Existing wind/brush/loop renderer code is unchanged from main.
Node checks that the existing import/mount allows older cached entries and
passes header-valid size mismatch to Go, yet rejects corrupt PNG headers on
a new import before Go is invoked. It does not weaken picker validation.

Production data is intentionally unchanged. For the integrated real pack
candidate, run the full native and Chromium game in disposable separate
profiles at 960x600 and 1280x720, with 3 views (market, residential, pond).
In the pond check day/dusk/rain, water background colour, sprite native
alignment, unchanged fishing line, casting/bite/reel/reward, F4 survey, F8,
camera edge, help overlay, focus loss and RM toggle. Reopen a returning
old-pack profile **without** the optional sheets and verify Play/resume and
seven legacy looks; use another profile with an optional header-valid
wrong-size sheet and verify only that look is omitted. A new folder containing
a corrupt header must still fail picker. Preserve save bytes and journal
anchor/visibility, compare route/collider tests, and capture before/after.
Do not publish synthetic images or owner art. Dot-On owns final full native
and browser integration/merge; a build or synthetic test is not a playtest.

References reviewed at project pin `47ad654288b1dfa9056d8109af64e0e337e9e4d9`:
Ebitengine loop/resource/rendering (decode once, nearest filters, transform order,
pure draw projection); game-feel accessibility (no gameplay delay or replay,
no loss of state cues). DESIGN_ENV.md: native coordinates and pivot, ground
water before shared y-sort, unchanged collision and terrain/autotile.

### Launch preflight regression (review A–E)

Native and WASM use the same launch preflight before opening a save. It
validates every required yard look with the renderer's bounded exact-size,
full PNG and per-frame alpha checks, including clip-specific overrides.
Optional looks are deliberately left to the renderer (atomic omission
without shifting legacy slots); the separate author content-check remains
strict for all declared looks. This does not change other art validation,
routing, data, saves, or the JS picker's corrupt-header rejection.
Regression fixtures cover missing and wrong-sized optional sheets, corrupt
headers, truncated payload with a valid header on an alternate clip,
required legacy truncated payload and required override failures. The
renderer tests additionally assert all seven old looks and no partial
optional GPU atlas on the truncated-override path. The live browser A–E
profile matrix must be repeated by the independent reviewer.
