#Requires -Version 7.6
# 管理鍵の読み出しやブラウザーへの配布は行わない。
param(
    [ValidateSet('Enable', 'Disable', 'Settings')]
    [string]$Action = 'Settings',
    [string]$ReceiverDirectory = $PSScriptRoot
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Windows の受信PCで実行してください。' }
if (-not (Test-Path -LiteralPath (Join-Path $ReceiverDirectory 'tanokami.exe') -PathType Leaf)) {
    throw 'tanokami.exe と同じフォルダーに設定ツールを置いてください。'
}
$file = Join-Path $ReceiverDirectory 'windows-admin.sid'
$pause = Join-Path $ReceiverDirectory 'windows-auto-login.off'
$sid = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$entry = [IO.FileInfo]::new($file)
if ($entry.LinkTarget -or ($entry.Exists -and ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint))) {
    throw '認証設定にリンクは使用できません。'
}
$interactive = $Action -eq 'Settings'
if ($interactive) {
    Add-Type -AssemblyName System.Windows.Forms
    $state = if ($entry.Exists -and ![IO.File]::Exists($pause) -and [IO.File]::ReadAllText($file).Trim() -eq $sid) { '有効' } else { '無効' }
    $message = @"
このWindowsユーザーの管理認証は現在「$state」です。
受信機と同じユーザーでログオン中、このPCのブラウザーで管理用APIキーの入力を省略しますか？

「はい」で有効、「いいえ」で無効にします。
ほかの端末からの管理操作には引き続きキーが必要です。
"@
    $choice = [System.Windows.Forms.MessageBox]::Show($message, 'TANOKAMI 管理認証', 'YesNoCancel', 'Question', 'Button3')
    if ($choice -eq 'Cancel') { return }
    $Action = if ($choice -eq 'Yes') { 'Enable' } else { 'Disable' }
}
$value = if ($Action -eq 'Enable') { $sid } else { '' }
$temp = Join-Path $ReceiverDirectory ([IO.Path]::GetRandomFileName())
[IO.File]::WriteAllText($temp, $value)
[IO.File]::Move($temp, $file, $true)
if ($Action -eq 'Enable' -and [IO.File]::Exists($pause)) { [IO.File]::Delete($pause) }
if ($interactive) {
    [void][System.Windows.Forms.MessageBox]::Show('設定を保存しました。ダッシュボードを再読み込みしてください。', 'TANOKAMI 管理認証')
}
