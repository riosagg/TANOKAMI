#Requires -Version 7.6
# 日次バックアップを Windows タスクスケジューラに登録する（登録だけ。実行はしない）
#
# 使い方:
#   pwsh -File scripts/register_backup_task.ps1                    # 既定（毎日 03:00）
#   pwsh -File scripts/register_backup_task.ps1 -Db "D:\Farm\data\tanokami.db" -Out "E:\Backups\Go" -DryRun
#   pwsh -File scripts/register_backup_task.ps1 -At 02:30
#   pwsh -File scripts/register_backup_task.ps1 -Unregister
#
# 管理者権限は不要（現在のユーザーのタスクとして登録する）。

param(
    [string]$At = "03:00",
    [string]$TaskName = "TANOKAMI-DB-Backup",
    [string]$Out = "",
    [int]$KeepDaily = 30,
    [int]$KeepMonthly = 0,
    [string]$Py = "",
    [switch]$Unregister,
    [switch]$DryRun,
    [string]$Db = ""
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot

if ([string]::IsNullOrWhiteSpace($Out)) {
    $Out = Join-Path $root "backend\backups"
}

# python の解決: タスク実行時は PATH 上の別ディストリビューションを掴むことがあるため、
# 実在と動作を確認したうえで絶対パスを渡す。
# backup_db.py は標準ライブラリのみなので、uvicorn の有無は必須ではないが、
# 開発サーバ（run_dev.ps1）と同じ python を使う方が運用が揃うため、優先して選ぶ。
function Test-PythonModule {
    param([string]$Exe, [string]$Module)

    try {
        & $Exe -c "import $Module" 2>$null | Out-Null
        return ($LASTEXITCODE -eq 0)
    } catch {
        return $false
    }
}

function Resolve-Python {
    param([string[]]$Candidates)

    # 1) uvicorn が入っている python（開発サーバと同じ）
    foreach ($candidate in $Candidates) {
        if (-not $candidate -or -not (Test-Path $candidate)) { continue }
        if (Test-PythonModule -Exe $candidate -Module "uvicorn") { return $candidate }
    }
    # 2) 標準ライブラリだけで動く python にフォールバック
    foreach ($candidate in $Candidates) {
        if (-not $candidate -or -not (Test-Path $candidate)) { continue }
        if (Test-PythonModule -Exe $candidate -Module "sqlite3") { return $candidate }
    }
    return $null
}

if ([string]::IsNullOrWhiteSpace($Py)) {
    $candidates = @()
    $candidates += (Get-Command python -All -ErrorAction SilentlyContinue | ForEach-Object { $_.Source })
    $candidates += @(
        (Join-Path $env:LOCALAPPDATA "Programs\Python\Python311\python.exe"),
        (Join-Path $env:LOCALAPPDATA "Programs\Python\Python312\python.exe")
    )
    $Py = Resolve-Python -Candidates $candidates
}
if ([string]::IsNullOrWhiteSpace($Py) -or -not (Test-Path $Py)) {
    Write-Host "[backup-task] python が見つかりません。-Py で指定してください。" -ForegroundColor Red
    exit 1
}

if ($Unregister) {
    if ($DryRun) { Write-Host "[backup-task] 登録解除の対象は $TaskName です。変更はありません。"; exit 0 }
    $existing = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    if (-not $existing) {
        Write-Host "[backup-task] タスク '$TaskName' は登録されていません。"
        exit 0
    }
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
    Write-Host "[backup-task] タスク '$TaskName' を削除しました。" -ForegroundColor Green
    exit 0
}

$script = Join-Path $root "scripts\backup_db.py"
if (-not (Test-Path $script)) {
    Write-Host "[backup-task] scripts\backup_db.py が見つかりません。" -ForegroundColor Red
    exit 1
}

if ([string]::IsNullOrWhiteSpace($Db)) {
    $Db = Join-Path $root "backend\data\tanokami.db"
    Write-Host "[backup-task] -Db 未指定のため Python 版の既定 DB を対象にします。"
}
$Db = [IO.Path]::GetFullPath($Db, $PWD.Path)
$Out = [IO.Path]::GetFullPath($Out, $PWD.Path)
if ($Db -match '["\r\n]' -or $Out -match '["\r\n]') { throw "DB または保存先のパスを確認してください。" }
if (-not (Test-Path -LiteralPath $Db -PathType Leaf)) {
    if (-not $DryRun) { throw "対象 DB が見つかりません。-Db で既存のファイルを指定してください。" }
    Write-Warning "対象 DB がまだありません。登録前にパスを確認してください。"
}
$arguments = "`"$script`" --db `"$Db`" --out `"$Out`" --keep-daily $KeepDaily --keep-monthly $KeepMonthly --quiet"

Write-Host "[backup-task] タスク名 : $TaskName"
Write-Host "[backup-task] 実行     : `"$Py`" $arguments"
Write-Host "[backup-task] 保存先   : $Out"
Write-Host "[backup-task] スケジュール: 毎日 $At"

if ($DryRun) {
    Write-Host "[backup-task] -DryRun のため登録しません。"
    exit 0
}

$action = New-ScheduledTaskAction -Execute $Py -Argument $arguments -WorkingDirectory $root
$trigger = New-ScheduledTaskTrigger -Daily -At $At

# ネットワーク不要・AC 電源でもバッテリーでも実行。画面ロック中も動かす。
$settings = New-ScheduledTaskSettingsSet `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -StartWhenAvailable `
    -MultipleInstances IgnoreNew `
    -ExecutionTimeLimit (New-TimeSpan -Hours 1)

Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Settings $settings `
    -Description "TANOKAMI 農業IoT: SQLite の日次バックアップ（VACUUM INTO + 検証 + 世代管理）" | Out-Null

$info = Get-ScheduledTask -TaskName $TaskName
$runner = Get-ScheduledTaskInfo -TaskName $TaskName
Write-Host "[backup-task] 登録しました: $($info.State) / 次回 $($runner.NextRunTime)" -ForegroundColor Green
Write-Host "[backup-task] 手動実行: Start-ScheduledTask -TaskName $TaskName"
Write-Host "[backup-task] 解除    : pwsh -File scripts/register_backup_task.ps1 -Unregister"
