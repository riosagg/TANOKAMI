#Requires -Version 7.6
# TANOKAMI 農業IoT — 開発サーバ起動スクリプト
#
# 使い方:
#   pwsh -File scripts/run_dev.ps1
#   pwsh -File scripts/run_dev.ps1 -Port 8010 -Db backend/data/dev_8010.db
#   $env:TANOKAMI_DB = 'C:\Temp\qa.db'; pwsh -File scripts/run_dev.ps1 -Port 8020
#   pwsh -File scripts/run_dev.ps1 -Port 8000 -Stop          # 待ち受けプロセスを停止
#
# DB パスの優先順位: -Db / -DbPath > 環境変数 TANOKAMI_DB > backend/data/tanokami.db
# 既に同じポートで待ち受けている場合は起動せず、その URL を表示して終了する。
# ログは logs/uvicorn_<port>.out.log / .err.log に出す。
#
# 注意: ここで [CmdletBinding()] を使わないのは、共通パラメータ -Debug が別名 db を持つため
#       -Db という名前のパラメータを定義できなくなるから（-Db を素直に受けられるようにする）。

param(
    [int]$Port = 8000,
    [Alias("DbPath")]
    [string]$Db = "",
    [string]$BindAddress = "127.0.0.1",
    [string]$App = "backend.app.main:app",
    [string]$LogDir = "logs",
    [int]$TimeoutSec = 40,
    [string]$Py = "",
    [switch]$Stop,
    [switch]$NoWait
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$baseUrl = "http://127.0.0.1:$Port"

function Get-ListenerPid {
    param([int]$LocalPort)

    # 1) Get-NetTCPConnection が使える環境なら最優先（戻り値が空の環境もあるため次へ）
    try {
        $conn = Get-NetTCPConnection -LocalPort $LocalPort -State Listen -ErrorAction Stop
        if ($null -ne $conn) {
            $owner = $conn | Select-Object -First 1 -ExpandProperty OwningProcess
            if ($owner) { return [int]$owner }
        }
    } catch {
        # 権限・Cmdlet 非対応など。netstat へフォールバックする。
    }

    # 2) netstat -ano（Get-NetTCPConnection が空を返す環境向け）
    $pattern = "^\s*TCP\s+\S+:$LocalPort\s+\S+\s+LISTENING\s+(\d+)\s*$"
    foreach ($line in (netstat -ano -p TCP 2>$null)) {
        $m = [regex]::Match($line, $pattern)
        if ($m.Success) { return [int]$m.Groups[1].Value }
    }
    return $null
}

function Test-PortInUse {
    param([int]$LocalPort)
    if ($null -ne (Get-ListenerPid -LocalPort $LocalPort)) { return $true }
    # PID が取れない（LISTENING 行が読めない）場合の保険: TCP 接続を試す
    $client = $null
    try {
        $client = [System.Net.Sockets.TcpClient]::new()
        $client.Connect('127.0.0.1', $LocalPort)
        return $true
    } catch {
        return $false
    } finally {
        if ($null -ne $client) { $client.Dispose() }
    }
}

# --- 停止モード ------------------------------------------------------------
if ($Stop) {
    $pidOnPort = Get-ListenerPid -LocalPort $Port
    if ($null -eq $pidOnPort) {
        Write-Host "[run_dev] port $Port に待ち受けプロセスはありません。" -ForegroundColor Yellow
        exit 0
    }
    $proc = Get-Process -Id $pidOnPort -ErrorAction SilentlyContinue
    if ($null -eq $proc) {
        Write-Host "[run_dev] PID $pidOnPort は既に終了しています。" -ForegroundColor Yellow
        exit 0
    }
    Write-Host "[run_dev] 停止: PID $pidOnPort ($($proc.ProcessName)) port=$Port"
    Stop-Process -Id $pidOnPort -Force
    Start-Sleep -Milliseconds 500
    if ($null -ne (Get-ListenerPid -LocalPort $Port)) {
        Write-Host "[run_dev] 停止できませんでした。手動で確認してください。" -ForegroundColor Red
        exit 1
    }
    Write-Host "[run_dev] 停止しました。" -ForegroundColor Green
    exit 0
}

# --- 既存プロセス検出 --------------------------------------------------------
$existingPid = Get-ListenerPid -LocalPort $Port
if ($null -ne $existingPid) {
    $name = (Get-Process -Id $existingPid -ErrorAction SilentlyContinue).ProcessName
    Write-Host "[run_dev] port $Port は既に使用中です (PID $existingPid / $name)。起動をスキップします。" -ForegroundColor Yellow
    Write-Host "[run_dev] 既存サーバ: $baseUrl"
    try {
        $health = Invoke-RestMethod -Uri "$baseUrl/api/v1/health" -TimeoutSec 5
        Write-Host "[run_dev] health: ok=$($health.ok) devices=$($health.devices) readings=$($health.readings)"
    } catch {
        Write-Host "[run_dev] health 応答なし（別プロセスがポートを掴んでいる可能性）。-Port 8010 などを使ってください。" -ForegroundColor Yellow
    }
    Write-Host "[run_dev] 停止する場合: pwsh -File scripts/run_dev.ps1 -Port $Port -Stop"
    exit 0
}

# --- 前提確認 ----------------------------------------------------------------
if (-not (Test-Path (Join-Path $root "backend\app\main.py"))) {
    Write-Host "[run_dev] backend\app\main.py が見つかりません。実装が揃ってから実行してください。" -ForegroundColor Red
    exit 1
}

if (-not (Test-Path $LogDir)) {
    New-Item -ItemType Directory -Path $LogDir -Force | Out-Null
}

$outLog = Join-Path $LogDir "uvicorn_$Port.out.log"
$errLog = Join-Path $LogDir "uvicorn_$Port.err.log"
Remove-Item $outLog, $errLog -ErrorAction SilentlyContinue

# --- 環境変数 ----------------------------------------------------------------
# 優先順位: -Db / -DbPath > 既存の $env:TANOKAMI_DB > backend/data/tanokami.db
$previousDb = $env:TANOKAMI_DB
if ($Db -ne "") {
    if (-not [System.IO.Path]::IsPathRooted($Db)) {
        $Db = Join-Path $root $Db
    }
    $env:TANOKAMI_DB = $Db
}
$effectiveDb = $env:TANOKAMI_DB

Write-Host "[run_dev] 起動: python -m uvicorn $App --host $BindAddress --port $Port"
if ($effectiveDb) { Write-Host "[run_dev] DB: $effectiveDb" }
Write-Host "[run_dev] ログ: $outLog / $errLog"

# python の解決: Start-Process に "python" を渡すと PATH 上の別ディストリビューション
# （miniforge 等、uvicorn 未導入）を掴むことがある。uvicorn を import できる
# インタプリタを順に探し、絶対パスを渡す。見つからなければ PATH 先頭にフォールバック。
function Resolve-PythonWithUvicorn {
    param([string[]]$Candidates)

    foreach ($candidate in $Candidates) {
        if (-not $candidate) { continue }
        if (-not (Test-Path $candidate)) { continue }
        try {
            & $candidate -c "import uvicorn" 2>$null | Out-Null
            if ($LASTEXITCODE -eq 0) { return $candidate }
        } catch {
            continue
        }
    }
    return $null
}

$candidates = @()
if ($Py) { $candidates += $Py }
$candidates += (Get-Command python -All -ErrorAction SilentlyContinue | ForEach-Object { $_.Source })
$candidates += @(
    (Join-Path $env:LOCALAPPDATA "Programs\Python\Python311\python.exe"),
    (Join-Path $env:LOCALAPPDATA "Programs\Python\Python312\python.exe")
)
$pythonExe = Resolve-PythonWithUvicorn -Candidates $candidates
if (-not $pythonExe) {
    Write-Host "[run_dev] uvicorn を import できる python が見つかりません。uvicorn を入れた python を -Py で指定してください。" -ForegroundColor Red
    exit 1
}
Write-Host "[run_dev] python: $pythonExe"

$arguments = @("-m", "uvicorn", $App, "--host", $BindAddress, "--port", "$Port")
$proc = Start-Process -FilePath $pythonExe -ArgumentList $arguments -WorkingDirectory $root `
    -RedirectStandardOutput $outLog -RedirectStandardError $errLog `
    -PassThru -WindowStyle Hidden

Write-Host "[run_dev] PID $($proc.Id)"

# --- 起動待ち ----------------------------------------------------------------
if (-not $NoWait) {
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    $healthy = $false
    while ((Get-Date) -lt $deadline) {
        Start-Sleep -Milliseconds 500
        if ($proc.HasExited) { break }
        try {
            $health = Invoke-RestMethod -Uri "$baseUrl/api/v1/health" -TimeoutSec 3
            if ($null -ne $health) { $healthy = $true; break }
        } catch {
            # 起動途中は接続拒否になる。待ち続ける。
        }
    }

    if ($proc.HasExited) {
        Write-Host "[run_dev] サーバが終了しました (exit $($proc.ExitCode))。ログを確認してください:" -ForegroundColor Red
        if (Test-Path $errLog) { Get-Content $errLog -Tail 40 | ForEach-Object { Write-Host "  $_" } }
        if ($previousDb) { $env:TANOKAMI_DB = $previousDb } else { Remove-Item Env:TANOKAMI_DB -ErrorAction SilentlyContinue }
        exit 1
    }
    if (-not $healthy) {
        Write-Host "[run_dev] ${TimeoutSec}s 以内に health が応答しませんでした。ログを確認してください: $errLog" -ForegroundColor Red
        exit 1
    }
    Write-Host "[run_dev] 起動完了: $baseUrl  (health ok=$($health.ok))" -ForegroundColor Green
    Write-Host "[run_dev] UI: $baseUrl/index.html"
    Write-Host "[run_dev] 停止: pwsh -File scripts/run_dev.ps1 -Port $Port -Stop"
}

if ($previousDb) { $env:TANOKAMI_DB = $previousDb } else { Remove-Item Env:TANOKAMI_DB -ErrorAction SilentlyContinue }
exit 0
