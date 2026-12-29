#Requires -Version 7.6
param([switch]$Optional)
# Select a project-local Windows ZIP if present. Never change the user or machine PATH.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$version = (Get-Content -LiteralPath "$root/.nvmrc" -Raw).Trim()
if ($version -notmatch '^24\.\d+\.\d+$') { throw 'Invalid Node.js version in .nvmrc' }
$portable = Join-Path $root "logs/build/node-v$version-win-x64"
if ($IsWindows -and (Test-Path -LiteralPath "$portable/node.exe" -PathType Leaf)) {
    if (($env:Path -split ';',2)[0] -ne $portable) { $env:Path = "$portable;$env:Path" }
}
$node = Get-Command node -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if (!$node -and $Optional) { return }
if (!$node) { throw "Node.js 24 LTS が必要です。推奨版は $version です。" }
& $node.Source "$root/webflash/check-node.mjs"
if ($LASTEXITCODE) { throw "Node.js 24 LTS に切り替えてください。推奨版は $version です。" }
