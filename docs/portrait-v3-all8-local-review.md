# Full original V3 portraits — proposed integration

Base main 3e7927ac3bc440f91e207f0b498719a6fde01de9 (includes #22).
The complete 8×3 art handoff is approved for this candidate; all 24 existing
keys and approved PNG bytes are preserved. See original_npc README and
manifest. This is a draft PR candidate, not an accepted production release:
native full-pack/125% DPI verification and CI/coordinator approval remain
required before merge or deployment.

Layout: portrait image size is explicit, independent of source dimensions.
Diary/avatar confirmation 128 logical px; story 192; notice 96; list 32.
Diary portrait y146 through274 and score bar y284 gives a 10 logical px
breathing gap (7.5 at 960×600) before source transparent margins; score text
y309, talk y337 unchanged, all controls/labels/focus/receipts/save unchanged.
Larger notice uses x362..972, y601..705, text width472, preserves all authored
words and score/story receipts while leaving existing HUD/fishing boxes intact.
Missing artwork leaves text and previous compact geometry.

Run `go test ./internal/desktop/art/original_npc ./internal/desktop -run 'TestApprovedPortraits|TestDecodePortraitFailsClosed|TestOriginalPortraitAllEightDrawOnly|TestAffinity'`.
Opt-in `COZY_PORTRAIT_ALL8_DIR=/absolute/disposable-empty-directory go test ./internal/desktop -run '^TestRecordOriginalPortraitAllEight$' -v`
uses real Ebitengine renderer, synthetic fresh no-save QA states, actual
authored notices and input-generated gift preview/receipt; story unlock is
test-only. Captures are not full-world footage or a physical input test.
No licensed pack pixels are used in the screenshots. Normal/reduced and
1280×720/960×600 GPU-scaled letterboxed frames are captured for all residents.
