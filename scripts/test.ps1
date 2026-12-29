#Requires -Version 7.6
# TANOKAMI 農業IoT — テスト実行スクリプト
#
# 使い方:
#   pwsh -File scripts/test.ps1
#   pwsh -File scripts/test.ps1 -Pattern test_alerts_rules
#   pwsh -File scripts/test.ps1 -StartServer -Port 8020 -Db "$env:TEMP\tanokami-qa.db"
#   $env:TANOKAMI_BASE_URL = 'http://127.0.0.1:8030'; pwsh -File scripts/test.ps1
#
# 既定の接続先は http://127.0.0.1:8020。8000 はデモ用の本番 DB なので使いません
# （-BaseUrl / -Port / TANOKAMI_BASE_URL で変更可）。
# -StartServer を付けると、テスト前にサーバが無ければ scripts/run_dev.ps1 で起動する。
# -Db / -DbPath を渡すと、その DB（使い捨て）でサーバを起動してテストし、終了時にサーバを止める。
# サーバ未起動時 test_api.py は SkipTest で「skip」になる（失敗にはしない）。
#
# 注意: [CmdletBinding()] は使わない（共通パラメータ -Debug の別名 db と -Db が衝突するため）。

param(
    [string]$Pattern = "test*.py",
    [string]$StartDir = "tests",
    [string]$BaseUrl = "",
    # 既定 8020: 8000 はデモ用の本番 DB なので、テスト（POST と ack）の既定にしない
    [int]$Port = 8020,
    [Alias("DbPath")]
    [string]$Db = "",
    [switch]$StartServer,
    [switch]$Verbose2
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
& (Join-Path $PSScriptRoot 'use_node24.ps1') -Optional

if ([string]::IsNullOrWhiteSpace($BaseUrl)) {
    if ($env:TANOKAMI_BASE_URL) { $BaseUrl = $env:TANOKAMI_BASE_URL } else { $BaseUrl = "http://127.0.0.1:$Port" }
}
$BaseUrl = $BaseUrl.TrimEnd("/")

# -Db を渡したら、その DB でサーバを起動する（既存サーバには相乗りしない）
if (-not [string]::IsNullOrWhiteSpace($Db)) {
    $StartServer = $true
} elseif ($StartServer) {
    $Db = Join-Path $root "logs\tmp\qa.db"
}

if (-not (Test-Path $StartDir)) {
    Write-Host "[test] $StartDir が見つかりません。" -ForegroundColor Red
    exit 1
}

function Get-Health {
    param([string]$Url)
    try {
        return Invoke-RestMethod -Uri "$Url/api/v1/health" -TimeoutSec 3
    } catch {
        return $null
    }
}

# -Db 指定時は、その DB を使うサーバで実行する（別 DB のサーバに相乗りしない）
$resolvedDb = ""
if (-not [string]::IsNullOrWhiteSpace($Db)) {
    $resolvedDb = $Db
    if (-not [System.IO.Path]::IsPathRooted($resolvedDb)) {
        $resolvedDb = Join-Path $root $resolvedDb
    }
}

$productionDb = [IO.Path]::GetFullPath((Join-Path $root "backend/data/tanokami.db"))
if ($resolvedDb) {
    $resolvedDb = [IO.Path]::GetFullPath($resolvedDb)
    if ($resolvedDb -eq $productionDb) { throw "テストには使い捨て DB を指定してください。" }
}

$health = Get-Health -Url $BaseUrl
$startedHere = $false

if ($null -ne $health) {
    if ($health.db -and [IO.Path]::GetFullPath([string]$health.db) -eq $productionDb) {
        throw "このサーバーは本番 DB を使用しています。テスト用サーバーを指定してください。"
    }
    if ($resolvedDb -ne "" -and ([string]$health.db) -ne $resolvedDb) {
        Write-Host "[test] $BaseUrl では別の DB が使われています: $($health.db)" -ForegroundColor Red
        Write-Host "[test] 指定した DB: $resolvedDb" -ForegroundColor Red
        Write-Host "[test] 別ポートで起動してください: pwsh -File scripts/test.ps1 -StartServer -Port 8020 -Db '$resolvedDb'" -ForegroundColor Yellow
        exit 1
    }
    Write-Host "[test] サーバ確認済み: $BaseUrl (db=$($health.db))" -ForegroundColor Green
} elseif ($StartServer) {
    Write-Host "[test] サーバ未起動。scripts/run_dev.ps1 で起動します..." -ForegroundColor Yellow
    if ($resolvedDb -ne "") {
        & (Join-Path $PSScriptRoot "run_dev.ps1") -Port $Port -Db $resolvedDb
    } else {
        & (Join-Path $PSScriptRoot "run_dev.ps1") -Port $Port
    }
    if ($LASTEXITCODE -ne 0) {
        Write-Host "[test] サーバ起動に失敗しました。" -ForegroundColor Red
        exit 1
    }
    $startedHere = $true
    $health = Get-Health -Url $BaseUrl
    if ($null -ne $health) {
        Write-Host "[test] 起動したサーバの DB: $($health.db)" -ForegroundColor Green
    }
} else {
    Write-Host "[test] サーバ未起動 ($BaseUrl)。test_api.py は skip になります。" -ForegroundColor Yellow
    Write-Host "[test] 起動する場合: pwsh -File scripts/test.ps1 -StartServer" -ForegroundColor Yellow
}

$env:TANOKAMI_BASE_URL = $BaseUrl

# テスト用の一時ディレクトリ。DSH のサンドボックスでは OS の TEMP 配下に
# SQLite を新規作成できない場合がある（"unable to open database file"）。
# リポジトリ内の使い捨てディレクトリへ逃がして、実行環境差で落ちないようにする。
$tmpRoot = Join-Path $root "logs\tmp"
if (-not (Test-Path $tmpRoot)) { New-Item -ItemType Directory -Path $tmpRoot -Force | Out-Null }
$savedTmp = $env:TMP
$savedTemp = $env:TEMP
$savedTestDb = $env:TANOKAMI_DB
$env:TANOKAMI_DB = if ($resolvedDb) { $resolvedDb } else { Join-Path $tmpRoot "qa.db" }
$env:TMP = $tmpRoot
$env:TEMP = $tmpRoot

# テストを走らせる python は、サーバを起動したのと同じ「uvicorn を import できる」ものにする。
$pythonExe = "python"
$candidates = @(Get-Command python -All -ErrorAction SilentlyContinue | ForEach-Object { $_.Source })
$candidates += @(
    (Join-Path $env:LOCALAPPDATA "Programs\Python\Python311\python.exe"),
    (Join-Path $env:LOCALAPPDATA "Programs\Python\Python312\python.exe")
)
foreach ($candidate in $candidates) {
    if (-not $candidate -or -not (Test-Path $candidate)) { continue }
    & $candidate -c "import uvicorn" 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) { $pythonExe = $candidate; break }
}
Write-Host "[test] python: $pythonExe"

$savedPythonPath = $env:PYTHONPATH
$env:PYTHONPATH = if ($savedPythonPath) { "$root;$savedPythonPath" } else { $root }

$unittestArgs = @("-m", "unittest", "discover", "-s", $StartDir, "-p", $Pattern, "-v")
if ($Verbose2) { $unittestArgs = @("-m", "unittest", "discover", "-s", $StartDir, "-p", $Pattern, "-v", "-v") }

Write-Host "[test] python $($unittestArgs -join ' ')"
Write-Host ""
$sw = [System.Diagnostics.Stopwatch]::StartNew()
& $pythonExe @unittestArgs
$code = $LASTEXITCODE
$sw.Stop()
Write-Host ""
Write-Host ("[test] 終了コード {0} / {1:N2}s" -f $code, $sw.Elapsed.TotalSeconds) -ForegroundColor $(if ($code -eq 0) { "Green" } else { "Red" })

if ($startedHere) {
    Write-Host "[test] 起動したサーバを停止します..."
    & (Join-Path $PSScriptRoot "run_dev.ps1") -Port $Port -Stop
}

if ($savedPythonPath) { $env:PYTHONPATH = $savedPythonPath } else { Remove-Item Env:PYTHONPATH -ErrorAction SilentlyContinue }
if ($savedTestDb) { $env:TANOKAMI_DB = $savedTestDb } else { Remove-Item Env:TANOKAMI_DB -ErrorAction SilentlyContinue }
if ($savedTmp) { $env:TMP = $savedTmp } else { Remove-Item Env:TMP -ErrorAction SilentlyContinue }
if ($savedTemp) { $env:TEMP = $savedTemp } else { Remove-Item Env:TEMP -ErrorAction SilentlyContinue }
exit $code
