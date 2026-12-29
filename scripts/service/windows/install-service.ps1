#Requires -Version 7.6
# TANOKAMI を Windows のスタートアップに登録する。
#
# 管理者権限は不要（現在のユーザーのタスクとして登録）。
# 実行するとログオン時に tanokami.exe が自動で起動します。
#
# 使い方（PowerShell で）:
#   pwsh -NoProfile -File install-service.ps1
#   pwsh -NoProfile -File install-service.ps1 -At "08:00"
#
# 解除:
#   pwsh -NoProfile -File uninstall-service.ps1

[CmdletBinding()]
param(
    # 毎日この時刻にも起動を試みる（省略時はログオン時のみ）
    [string]$At = "",
    [string]$TaskName = "TANOKAMI-SoilServer"
)

$ErrorActionPreference = "Stop"

$exe = Join-Path $PSScriptRoot "tanokami.exe"
if (-not (Test-Path $exe)) {
    Write-Error "tanokami.exe が見つかりません。このスクリプトと同じフォルダに置いてください。"
}

$action = New-ScheduledTaskAction -Execute $exe -WorkingDirectory $PSScriptRoot

if ($At) {
    # 毎日指定時刻に起動
    $trigger = New-ScheduledTaskTrigger -Daily -At $At
} else {
    # ログオン時に起動
    $trigger = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
}

$settings = New-ScheduledTaskSettingsSet `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -StartWhenAvailable `
    -RestartCount 3 `
    -RestartInterval (New-TimeSpan -Minutes 1) `
    -ExecutionTimeLimit ([TimeSpan]::Zero)

Register-ScheduledTask `
    -TaskName $TaskName `
    -Force `
    -RunLevel Limited `
    -Action $action `
    -Trigger $trigger `
    -Settings $settings `
    -Description "TANOKAMI 農業IoT 土壌センサー受信サーバ" | Out-Null

Write-Host "[service] 登録しました: $TaskName"
Write-Host "[service] 実行ファイル: $exe"
if ($At) { Write-Host "[service] 毎日 $At に起動します" } else { Write-Host "[service] ログオン時に起動します" }
Write-Host ""
Write-Host "[service] 今すぐ起動するには: Start-ScheduledTask -TaskName $TaskName"
Write-Host "[service] 状態を確認するには: Get-ScheduledTask -TaskName $TaskName"
