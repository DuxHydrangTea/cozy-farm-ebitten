#requires -Version 7.0
[CmdletBinding()]
param(
    [string]$OutputDirectory = 'dist/web',
    [string]$Revision
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$root = (Resolve-Path -LiteralPath $PSScriptRoot).Path
$staticFiles = @('index.html', 'styles.css', 'main.js', 'runtime.js')

function Invoke-Checked {
    param([string]$Command, [string[]]$Arguments)
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Command failed (exit $LASTEXITCODE)."
    }
}

function Get-TrackedFile([string]$RelativePath) {
    $entry = @(Invoke-Checked git @('ls-files', '--stage', '--', $RelativePath))
    if ($entry.Count -ne 1 -or $entry[0] -notmatch '^100(644|755) [0-9a-f]+ 0\t') {
        throw "Not a tracked regular file: $RelativePath"
    }
    $current = $root
    foreach ($component in ($RelativePath -split '/')) {
        if ($component -in @('', '.', '..') -or $component.Contains('\')) {
            throw "Invalid source component in $RelativePath"
        }
        $current = Join-Path $current $component
        $item = Get-Item -LiteralPath $current -Force
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) {
            throw "Symlinks or reparse points cannot be packaged: $RelativePath"
        }
    }
    if ($item.PSIsContainer) { throw "Not a regular file: $RelativePath" }
    return $current
}

$oldEnv = @{}
foreach ($key in @('GOOS', 'GOARCH', 'CGO_ENABLED', 'GOFLAGS', 'GOWORK')) {
    $oldEnv[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
}

Push-Location -LiteralPath $root
try {
    $head = [string](Invoke-Checked git @('rev-parse', '--verify', 'HEAD'))
    if (-not $Revision) { $Revision = $head }
    if ($Revision -notmatch '^[a-f0-9]{40}$' -or $Revision -cne $head) {
        throw 'Build revision must match the exact checked-out commit.'
    }
    $changes = @(Invoke-Checked git @('--no-optional-locks', 'status', '--porcelain', '--untracked-files=no'))
    if ($changes.Count) {
        throw 'Commit reviewed source before building a verifiable bundle.'
    }
    if (@(Invoke-Checked git @('ls-files', '--', 'assets/')).Count) {
        throw 'The separately licensed local asset pack must never be tracked or published.'
    }
    $target = [IO.Path]::GetFullPath($OutputDirectory, $root)
    if (Test-Path -LiteralPath $target) { throw "Output already exists: $target" }
    $parent = [IO.Path]::GetDirectoryName($target)
    if (-not $parent) { throw 'Choose a new output directory, not a filesystem root.' }

    $env:GOOS = 'js'
    $env:GOARCH = 'wasm'
    $env:CGO_ENABLED = '0'
    $env:GOFLAGS = ''
    $env:GOWORK = 'off'

    # Inspect Go's actual embed expansion, not just source directives. Reject
    # every unreviewed local embed, including untracked files selected by globs.
    $allowFile = Get-TrackedFile 'web/embed-allowlist.txt'
    $allow = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    foreach ($line in Get-Content -LiteralPath $allowFile) {
        if (-not $line -or $line.StartsWith('#')) { continue }
        if (($line -cne 'internal/desktop/webfont/NotoSans.ttf' -and
             $line -notmatch '^(content/river/|internal/)[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*\.(json|png)$') -or
            $line -match '(^|/)\.\.?(/|$)') { throw "Invalid embed allowlist entry: $line" }
        if (-not $allow.Add($line)) { throw "Duplicate embed allowlist entry: $line" }
    }
    $actual = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    $format = '{{if and .Module .EmbedFiles}}{{if .Module.Main}}{{range .EmbedFiles}}{{$.Dir}}|{{println .}}{{end}}{{end}}{{end}}'
    $listed = @(Invoke-Checked go @('list', '-mod=readonly', '-deps', '-f', $format, './cmd/cozyfarm'))
    foreach ($line in $listed) {
        if (-not $line.Trim()) { continue }
        $parts = $line.Split('|', 2)
        if ($parts.Count -ne 2) { throw "Unexpected embed audit output: $line" }
        $absolute = [IO.Path]::GetFullPath((Join-Path $parts[0] $parts[1]))
        $relative = [IO.Path]::GetRelativePath($root, $absolute).Replace('\', '/')
        if (-not $allow.Contains($relative)) { throw "Unapproved local Go embed: $relative" }
        $null = Get-TrackedFile $relative
        $null = $actual.Add($relative)
    }
    if (-not $actual.SetEquals($allow)) { throw 'Actual WebAssembly embeds do not match the checked-in allowlist.' }

    # The browser font is an independently approved OFL Noto Sans release. Fail
    # closed on replacement or missing notice, rather than embedding OS fonts.
    $font = Get-TrackedFile 'internal/desktop/webfont/NotoSans.ttf'
    if ((Get-FileHash -LiteralPath $font -Algorithm SHA256).Hash -cne 'BFB7BB691513F12E734DC346C03A03F784912432D7E3FA8E56EFCF906FE86B3D') {
        throw 'Browser font differs from the reviewed OFL Noto Sans file.'
    }
    $null = Get-TrackedFile 'third_party_licenses/noto-sans-OFL.txt'

    # No recursive project copy or asset inputs: all published files come from
    # this exact list or the project's tracked notices. Generate in private
    # staging, verify, then rename the complete directory into place.
    $sources = @{}
    foreach ($name in $staticFiles) { $sources[$name] = Get-TrackedFile "web/$name" }
    $notices = @(Invoke-Checked git @('ls-files', '--', 'third_party_licenses/'))
    if ('third_party_licenses/README.md' -cnotin $notices) { throw 'Third-party license notices are missing.' }
    foreach ($path in $notices) {
        if ($path -cnotmatch '^third_party_licenses/(README\.md|[A-Za-z0-9_.-]+\.txt)$') {
            throw "Unexpected third-party notice file: $path"
        }
        $sources[$path] = Get-TrackedFile $path
    }
    $goRoot = [string](Invoke-Checked go @('env', 'GOROOT'))
    $goVersion = [string](Invoke-Checked go @('env', 'GOVERSION'))
    if ($goVersion -notmatch '^go[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:[A-Za-z0-9.]+)?$') {
        throw "Unexpected Go toolchain version: $goVersion"
    }
    $glue = Join-Path $goRoot 'lib/wasm/wasm_exec.js'
    if (-not (Test-Path -LiteralPath $glue -PathType Leaf)) { throw 'Matching Go toolchain wasm_exec.js not found.' }
    $sources['wasm_exec.js'] = $glue

    $null = [IO.Directory]::CreateDirectory($parent)
    $stage = Join-Path $parent ('.cozy-farm-web-' + [guid]::NewGuid().ToString('N'))
    $null = [IO.Directory]::CreateDirectory($stage)

    foreach ($name in $sources.Keys) {
        $dest = Join-Path $stage $name
        $null = [IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dest))
        [IO.File]::Copy($sources[$name], $dest)
    }
    $wasm = Join-Path $stage 'cozyfarm.wasm'
    Invoke-Checked go @('build', '-mod=readonly', '-trimpath', '-buildvcs=false', '-ldflags', "-X main.buildRevision=$Revision", '-o', $wasm, './cmd/cozyfarm')
    $stream = [IO.File]::OpenRead($wasm)
    try {
        $header = [byte[]]::new(8)
        if ($stream.Read($header, 0, 8) -ne 8 -or [Convert]::ToHexString($header) -cne '0061736D01000000') {
            throw 'Generated output is not WebAssembly v1.'
        }
    } finally { $stream.Dispose() }
    if ((Get-FileHash -LiteralPath $glue -Algorithm SHA256).Hash -cne
        (Get-FileHash -LiteralPath (Join-Path $stage 'wasm_exec.js') -Algorithm SHA256).Hash) {
        throw 'Generated WebAssembly runtime glue does not match the selected Go toolchain.'
    }
    $expected = @($sources.Keys) + @('cozyfarm.wasm')
    $files = [ordered]@{}
    foreach ($name in ($expected | Sort-Object -CaseSensitive)) {
        $path = Join-Path $stage $name
        $item = Get-Item -LiteralPath $path
        if ($item.Length -eq 0) { throw "Empty bundle file: $name" }
        $files[$name] = [ordered]@{
            bytes = $item.Length
            sha256 = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
        }
    }
    $actualFiles = @(Get-ChildItem -LiteralPath $stage -Recurse -File -Force | ForEach-Object {
        [IO.Path]::GetRelativePath($stage, $_.FullName).Replace('\', '/')
    })
    if (@(Compare-Object ($expected | Sort-Object) ($actualFiles | Sort-Object) -CaseSensitive).Count) {
        throw 'Static bundle contains an unexpected file.'
    }
    $metadata = [ordered]@{
        revision = $Revision
        go = $goVersion
        format = 'cozy-farm-web-code-only-v1'
        files = $files
    }
    $metadata | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $stage 'build.json') -Encoding utf8NoBOM
    [IO.Directory]::Move($stage, $target)
    Write-Output "Built code-only web bundle $Revision ($goVersion): $target"
} finally {
    Pop-Location
    foreach ($key in $oldEnv.Keys) {
        [Environment]::SetEnvironmentVariable($key, $oldEnv[$key], 'Process')
    }
}
