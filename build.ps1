[CmdletBinding()]
param([switch]$SkipTests)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath $PSScriptRoot).Path
if (-not (Test-Path -LiteralPath (Join-Path $root 'go.mod')) -or
    -not (Test-Path -LiteralPath (Join-Path $root 'cmd/cozyfarm/main.go'))) { throw 'Run in the Go project.' }
Push-Location -LiteralPath $root
try {
    if (-not $SkipTests) {
        go test -p 2 ./... -count=1
        if ($LASTEXITCODE) { throw 'Tests failed; existing executable unchanged.' }
    }
    $revision = 'working-copy'
    $git = Get-Command git -ErrorAction SilentlyContinue
    if ($git) {
        $candidate = git rev-parse --verify --short=12 HEAD 2>$null
        if ($LASTEXITCODE -eq 0 -and $candidate -match '^[a-fA-F0-9]{12}$') {
            $revision = $candidate
            if (git --no-optional-locks status --porcelain --untracked-files=normal) { $revision += '-modified' }
        }
    }
    $out = Join-Path $root 'cozy_farm.exe'
    $tmpDir = Join-Path $root 'bin'
    [void][IO.Directory]::CreateDirectory($tmpDir)
    $stage = Join-Path $tmpDir ('stage-' + [guid]::NewGuid().ToString('N') + '.exe')
    go build -p 2 -trimpath -ldflags "-X main.buildRevision=$revision" -o $stage ./cmd/cozyfarm
    if ($LASTEXITCODE) { throw 'Build failed; existing executable unchanged.' }
    $riverContent = Join-Path $root 'content/river'
    & $stage --river-content-check --content $riverContent --assets (Join-Path $root 'assets')
    if ($LASTEXITCODE) { throw 'River content validation failed; existing executable unchanged.' }
    & $stage --river-check --assets (Join-Path $root 'assets') --content $riverContent
    if ($LASTEXITCODE) { throw 'Staged executable failed; existing executable unchanged.' }
    if ([IO.File]::Exists($out)) {
        $backup = Join-Path $tmpDir ('previous-' + [guid]::NewGuid().ToString('N') + '.exe')
        [IO.File]::Replace($stage,$out,$backup)
    } else {
        [IO.File]::Move($stage,$out)
    }
    Write-Output "Built $out ($revision)"
    Get-FileHash -LiteralPath $out -Algorithm SHA256
} finally { Pop-Location }