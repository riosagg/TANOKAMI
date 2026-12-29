#Requires -Version 7.6
<#
.SYNOPSIS
現在のWindowsユーザーに、USBセットアップ画面から起動するリンクを登録する。
#>
$ErrorActionPreference = 'Stop'
if (!$IsWindows) { throw 'このセットアップはWindows用です。' }

$pwsh = Join-Path $PSHOME 'pwsh.exe'
$setup = (Get-Item -LiteralPath (Join-Path $PSScriptRoot 'setup_esp32.ps1')).FullName
$links = [ordered]@{
    'tanokami-esp32-wifi' = 'WiFi'
    'tanokami-esp32-lora' = 'LoRa'
}

foreach ($scheme in $links.Keys) {
    $path = "Software\Classes\$scheme"
    # Deliberately omit %1. The link can select a menu, but cannot pass arguments or secrets.
    $command = '"{0}" -NoProfile -File "{1}" -Transport {2}' -f $pwsh, $setup, $links[$scheme]
    $existing = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey("$path\shell\open\command")
    if ($existing) {
        try {
            $value = $existing.GetValue('')
            if ($value -and $value -ne $command) { throw "$scheme は別の場所のセットアップに登録済みです。" }
        } finally { $existing.Dispose() }
    }
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($path)
    try {
        $key.SetValue('', 'URL:TANOKAMI ESP32')
        $key.SetValue('URL Protocol', '')
        $open = $key.CreateSubKey('shell\open\command')
        try {
            $open.SetValue('', $command)
            if ($open.GetValue('') -ne $command) { throw "$scheme の起動設定を確認できませんでした。" }
        } finally { $open.Dispose() }
    } finally { $key.Dispose() }
    Write-Host "$scheme を登録しました。"
}

# Local desktop helper binding. Never resolve executables from an HTTP request.
$root=Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'TANOKAMI/Receiver'
if (Test-Path -LiteralPath (Join-Path $root 'receiver.json')) {
    $helper=(Get-Item -LiteralPath (Join-Path $PSScriptRoot 'usb_dashboard.ps1')).FullName
    $binding=@{Shell=$pwsh;Script=$helper}|ConvertTo-Json -Compress
    [IO.File]::WriteAllText((Join-Path $root 'usb-tools.json'),$binding)
}
