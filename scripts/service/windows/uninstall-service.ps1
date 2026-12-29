#Requires -Version 7.6
# TANOKAMI の自動起動を解除する。
#
# 使い方（PowerShell で）:
#   pwsh -NoProfile -File uninstall-service.ps1

[CmdletBinding()]
param(
    [string]$TaskName = "TANOKAMI-SoilServer"
)

$ErrorActionPreference = "Stop"

$task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
if (-not $task) {
    Write-Host "[service] タスク '$TaskName' は登録されていません"
    exit 0
}

# 実行中なら止める
if ($task.State -eq "Running") {
    Stop-ScheduledTask -TaskName $TaskName
    Write-Host "[service] 実行中のタスクを停止しました"
}

Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
Write-Host "[service] 解除しました: $TaskName"
Write-Host "[service] データ（data\tanokami.db）は残っています。不要なら手動で削除してください。"
