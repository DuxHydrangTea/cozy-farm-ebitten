# Parity and release checks

Run from the root of **Cozy Farm Golang** on Windows. Nothing here requires opening or copying an actual player save.

## First-day oracle

`go test ./qa -run TestDayOneOdinReference -count=1 -v` compares the Go state with 16 rows from the actual Odin simulation: the starting budget and bag, denied early sleep, movement and farmhouse collision, a locked slot, six planted seeds, half-growth at 42 seconds, denied unripe harvest, ripeness at 84 seconds, bag-full protection, six harvests, the following morning, a step straddling dusk, the capped clock, fertilizer growth and the last playable night. Each row compares 11 projected fields. Counts/IDs/flags must match exactly; movement allows 0.001 world units and projected clock/growth allows 0.000001 for Odin's f32 boundary.

`qa/odinoracle/main.odin` imports the old game as a library and **constructs its own temporary farm**. It never reads a player file. The reference was captured from the current Windows source with the original local field-layout and collision changes, not just from published source alone. Existing tests are expected to fail if either implementation silently changes. Do not update goldens before investigating the behavioral difference.

To regenerate into a **temporary comparison folder**, not over the reference:

```powershell
$source = (Resolve-Path ..\cozy-farm).Path
$out = Join-Path $env:TEMP ("cozy-compare-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $out | Out-Null
$oracle = Join-Path $out "odin-reference.exe"
odin build ./qa/odinoracle "-collection:cozyref=$source\src" "-out:$oracle"
if ($LASTEXITCODE -ne 0) { throw "Odin compiler failed" }
Push-Location $out
try {
  $utf8 = [Text.UTF8Encoding]::new($false)
  [IO.File]::WriteAllLines((Join-Path $out "day_one_odin.tsv"), [string[]](& $oracle), $utf8)
  foreach ($v in 6,7) {
    $rows = & $oracle "--v$v"
    [IO.File]::WriteAllText((Join-Path $out "synthetic-odin-v$v.json"), ($rows -join [Environment]::NewLine), $utf8)
  }
} finally { Pop-Location }
```

V6 uses untouched default field positions. V7 uses a deliberately relocated wheat plot. Both JSON fixtures come from the original production serializer using a newly created farm with day 2, 37 coins, 3 harvested wheat, 4 fertilizer in the chest, and one half-grown plot.

## Test the actual Windows executable

```powershell
$env:COZY_GO_QA_EXE = (Resolve-Path .\cozy_farm.exe).Path
go test ./qa -run TestReleaseBinary -count=1 -v
```

This opt-in test uses an empty launch directory, isolated configuration directories, and a separate disposable Go profile. It verifies the executable identity before/after, deterministic self-test, explicit V6/V7 validation, conflict rejection, one-time import and refusal to replace it, and native English/Vietnamese PNG captures. It checks dimensions, sampled colors, pixel differences, and that an existing screenshot cannot be overwritten. Set `COZY_GO_QA_KEEP=1` to keep a new private TEMP folder for manual screenshot review; its path is printed. Do not set these options to any actual player profile.

The model oracle's plot calls exercise rules directly; they are not hand-play, a physical controller test, or a pixel-parity claim for the entire old game. The release captures exercise the actual Ebitengine graphics path. GPU performance, audio and physical input are separate checks.
## Farm–Town market route and economy

`go test ./qa -run 'TestWalkMarketAndHome|TestTradeOdinReference' -count=1 -v` adds a full collision-aware simulated walk: enter the farm from the open north side, sow and harvest six plots via the actual target resolver, travel to town, sell five at the Market, return and sleep at dusk. Timing is accelerated only for growth and waiting for night. No teleport is used; this is not a physical input test.

`qa/tradeoracle/main.odin` generates `qa/testdata/market_odin.tsv` with 28 rows of all 27 item prices from the actual Odin `market_quote` plus 420 purchase outcomes from `trade_seed_count` and `buy_seed` (4 seasons × 5 levels × 7 seed types × 3 stock/funds fixtures). Test the corresponding Go offers on-site and compare success, quantity, resulting bag and coins; refused transactions must leave game state unchanged. To reproduce the reference, compile the `qa/tradeoracle` folder instead of `qa/odinoracle` using the same collection mapping and a fresh TEMP output, run its executable once and compare stdout as TSV. These comparisons cover those market/seed actions; they do not establish every shop or full UI parity.

For the Town UI build, also set `COZY_GO_QA_TOWN=1` before running the executable test above. In addition to the farm renders it captures the actual seed counter (960×600), market (1280×720 window; 1067×600 logical) and Mira (840×600) panels, each in English and Vietnamese, via the production target/interaction and draw paths. These fixtures start near the named counter/person; the no-teleport journey is tested separately. The harness checks the center of the panels for real pixel differences between languages, rejects unknown scenes and incomplete viewport requests, and confirms no default profile appeared during native graphics tests.

## R25 farmhouse storage and partial animal collection

`go test ./qa -run TestR25ActivityOracle -count=1 -v` checks **290 independently generated Odin outcomes**: 260 chest projections/transactions (all 26 items, both directions, five stock/location fixtures), and 30 pen scenarios (every species; exact partial rewards, no room, every reward fits, stale inventory, stale animal and remote access). Pen checkpoints include immediate replay rejection and the bitmask of animals still ready, so unrelated slots cannot accidentally be consumed.

The fixture came from `qa/careoracle/main.odin` compiled against only the tracked `src/` tree of Odin R25 `d496b901e412a529a286a10bf687425c401c4342`, **not** local uncommitted changes. For reproduction in a fresh temporary folder, export `git -C <odin-project> archive -o <temp>/src.zip d496b901e412a529a286a10bf687425c401c4342 -- src`, expand there, compile `qa/careoracle` against `-collection:cozyref=<temp>/src` and compare its stdout with `qa/testdata/activities_odin.tsv`. No real player state or art is needed.

For native R25 panel checks use `COZY_GO_QA_CARE=1` in addition to the EXE and Town options above: it requests bilingual chest (840-pixel logical width), partial pen (1067-pixel) and quest (960-pixel) frames.

Set `COZY_GO_QA_ART=1` to generate three geometric player calibration sheets in a fresh TEMP directory, run the actual EXE with `--assets` pointing only to that synthetic directory and count each distinct color at the player anchor. With the required shirt absent the entire frame must be pixel-identical to procedural fallback. This test neither reads nor captures commercial art; NPC sheets and animation selection have separate package tests.

## R25 daily Courier and paired workshop

`go test ./qa -run TestR25MarketWorkshopOracle -count=1 -v` compares **2,004 synthetic outcomes** from the same pinned R25 Odin source: 28 days × 5 land levels × cash/mixed payout × 6 fixtures = 1,680 Courier transactions. Cases cover empty stock, exact 130-unit market reach vs 0.25 beyond, tight coin pouch, full fertilizer stack, prior claim and second claim. An additional 324 cases cover all 6×6 ordered standard recipe pairs across nine fixtures with stock/capacity/proximity/count/day/ingredient changes. Every paired case compares all item needs, outputs, shortages, overflow and final stock as well as review/press/release/duplicate outcomes. Generate the reference from `qa/workshoporacle` using the same isolated `d496b901` source archive recipe above; compare stdout with `qa/testdata/workshop_odin.tsv`.

With COZY_GO_QA_WORKSHOP=1 (plus EXE/Town/Care/Art as desired), the native harness captures Courier and paired Workshop interfaces and the herd and crop world fixtures in English and Vietnamese. For world-only fixtures it compares the central farm against the ordinary start rather than treating a translated HUD as evidence of a changed scene.
