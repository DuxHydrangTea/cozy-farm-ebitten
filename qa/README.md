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