#Requires -Version 7.6
<#
.SYNOPSIS
Windows PCでWi-Fi子機、またはE220の子機とUSB中継機をセットアップする。
.DESCRIPTION
既設のGo受信機の子機鍵を照合し、PCで通信設定を用意する。
BuildOnlyは同じビルドを行い、USBポートを開かずに終了する。
#>
[CmdletBinding()]
param(
    [ValidateSet('Menu','Setup','Listen','BuildOnly','Library')] [string]$Action = 'Menu',
    [ValidateSet('WiFi','LoRa')] [string]$Transport,
    [string]$ReceiverDirectory = (Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'TANOKAMI/Receiver'),
    [string]$StateDirectory,
    [ValidateSet('XIAO','S3')] [string]$NodeBoard,
    [ValidateSet('XIAO','S3')] [string]$GatewayBoard,
    [string]$ArduinoCli
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$interactive = $Action -eq 'Menu'
$repo = Split-Path -Parent $PSScriptRoot
$boards = @{
    XIAO = @{ Label = 'XIAO ESP32C3'; Fqbn = 'esp32:esp32:XIAO_ESP32C3:EraseFlash=none' }
    S3   = @{ Label = 'ESP32-S3 DevKitC-1'; Fqbn = 'esp32:esp32:esp32s3:CDCOnBoot=cdc,EraseFlash=none' }
}

function Read-Menu([string[]]$Choices) {
    for ($i = 0; $i -lt $Choices.Count; $i++) { Write-Host "[$($i + 1)] $($Choices[$i])" }
    while ($true) {
        $value = 0
        if ([int]::TryParse((Read-Host '番号を入力'), [ref]$value) -and
            $value -ge 1 -and $value -le $Choices.Count) { return $value }
        Write-Host '表示されている番号を入力してください。'
    }
}

function Select-Board([string]$Role) {
    Write-Host "$Role の基板を選んでください。"
    if ((Read-Menu @($boards.XIAO.Label, $boards.S3.Label)) -eq 1) { return 'XIAO' }
    return 'S3'
}

function Read-Receiver {
    try {
        $settings = Get-Content -Raw -LiteralPath (Join-Path $ReceiverDirectory 'receiver.json') | ConvertFrom-Json -AsHashtable
        $hashes = Get-Content -Raw -LiteralPath (Join-Path $ReceiverDirectory 'device-hashes.json') | ConvertFrom-Json -AsHashtable
        $id = [string]$settings.device_id
        $port = [int]$settings.port
        if ($id -cnotmatch '\A[a-z0-9][a-z0-9-]{1,62}\z' -or
            [Uri]::CheckHostName([string]$settings.address) -eq [UriHostNameType]::Unknown -or
            $port -lt 1 -or $port -gt 65535 -or $hashes[$id] -notmatch '\A[0-9a-f]{64}\z') {
            throw 'invalid receiver settings'
        }
        $origin = [UriBuilder]::new('https', [string]$settings.address, $port).Uri
    } catch {
        throw 'TANOKAMIの受信機設定を読めませんでした。Go受信機を準備し、子機IDと送信用キーを登録してください。'
    }
    if ($Action -ne 'BuildOnly') {
        $otherIds = @($hashes.Keys | Where-Object {
            $_ -cne $id -and $_ -cmatch '\A[a-z0-9][a-z0-9-]{1,62}\z' -and $hashes[$_] -match '\A[0-9a-f]{64}\z'
        } | Sort-Object)
        if ($otherIds.Count -gt 0) {
            $ids = @($id) + $otherIds
            Write-Host 'セットアップする子機を選んでください。'
            $id = $ids[(Read-Menu $ids) - 1]
        }
    }
    return @{ Origin = $origin; DeviceId = $id; Digest = $hashes[$id] }
}

function Test-KeyDigest([Security.SecureString]$Key, [string]$Digest) {
    $bytes = [Text.Encoding]::UTF8.GetBytes([Net.NetworkCredential]::new('', $Key).Password)
    try { return [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)) -eq $Digest }
    finally { [Array]::Clear($bytes, 0, $bytes.Length) }
}

function Read-DeviceKey($Receiver) {
    $header = Join-Path $ReceiverDirectory 'firmware/soil_node/config_local.h'
    $key = $null
    $protectedKey = Join-Path $ReceiverDirectory ("paired-" + $Receiver.DeviceId + ".dpapi")
    if (Test-Path -LiteralPath $protectedKey -PathType Leaf) {
        $key = ConvertTo-SecureString ([IO.File]::ReadAllText($protectedKey))
    }
    if (!$key -and (Test-Path -LiteralPath $header -PathType Leaf)) {
        $source = [IO.File]::ReadAllText($header)
        $idLine = [regex]::Match($source, '(?m)^[ \t]*#define[ \t]+DEVICE_ID[ \t]+"([a-z0-9-]+)"')
        $keyLine = [regex]::Match($source, '(?m)^[ \t]*#define[ \t]+API_KEY[ \t]+"([\x21\x23-\x5b\x5d-\x7e]{1,256})"')
        if ($idLine.Groups[1].Value -ceq $Receiver.DeviceId -and $keyLine.Success) {
            $key = ConvertTo-SecureString $keyLine.Groups[1].Value -AsPlainText -Force
        }
        $source = $keyLine = $null
    }
    if (!$key -or !(Test-KeyDigest $key $Receiver.Digest)) {
        if ($key) { $key.Dispose() }
        $key = $null
        if ($Action -ne 'BuildOnly') {
            $key = Read-Host "$($Receiver.DeviceId) の登録済み送信用キー" -AsSecureString
            if (!(Test-KeyDigest $key $Receiver.Digest)) {
                $key.Dispose()
                $key = $null
            }
        }
    }
    if (!$key) { throw '送信用キーが受信機の登録内容と一致しません。子機IDと送信用キーを確認してください。' }
    return $key
}

function Get-RadioKey([string]$Directory, [string]$DeviceId) {
    $store = Join-Path $Directory "$DeviceId.dpapi"
    if (!(Test-Path -LiteralPath $store -PathType Leaf)) {
        $hex = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
        $new = ConvertTo-SecureString $hex -AsPlainText -Force
        $hex = $null
        $temp = Join-Path $Directory ([Guid]::NewGuid().ToString('N') + '.tmp')
        try {
            [IO.File]::WriteAllText($temp, (ConvertFrom-SecureString -SecureString $new))
            try { [IO.File]::Move($temp, $store) }
            catch [IO.IOException] {
                if (!(Test-Path -LiteralPath $store -PathType Leaf)) { throw }
            }
        } finally {
            $new.Dispose()
            [IO.File]::Delete($temp)
        }
    }
    try {
        $secret = ConvertTo-SecureString ([IO.File]::ReadAllText($store))
        try { $hex = [Net.NetworkCredential]::new('', $secret).Password }
        finally { $secret.Dispose() }
        if ($hex -cnotmatch '\A[0-9a-f]{64}\z' -or $hex -eq ('0' * 64)) { throw 'invalid key' }
        return $hex
    } catch {
        throw '保存したLoRaのペアリング鍵を読めません。初回に使ったWindowsアカウントで開いてください。'
    }
}

function Test-WifiSettings($Network) {
    if (!$Network -or $Network.Ssid -isnot [string] -or $Network.Password -isnot [string]) { return $false }
    $ssidLength = [Text.Encoding]::UTF8.GetByteCount($Network.Ssid)
    $passLength = [Text.Encoding]::UTF8.GetByteCount($Network.Password)
    return $ssidLength -ge 1 -and $ssidLength -le 32 -and $Network.Ssid -notmatch '[\r\n\x00]' -and
        $Network.Password -notmatch '[\r\n\x00]' -and
        ($passLength -eq 0 -or ($passLength -ge 8 -and $passLength -le 63) -or $Network.Password -match '\A[0-9a-f]{64}\z')
}

function Read-WifiSettings([string]$Directory, [string]$DeviceId) {
    $store = Join-Path $Directory "wifi-$DeviceId.dpapi"
    $saved = $null
    if (Test-Path -LiteralPath $store -PathType Leaf) {
        try {
            $secret = ConvertTo-SecureString ([IO.File]::ReadAllText($store))
            try { $saved = [Net.NetworkCredential]::new('', $secret).Password | ConvertFrom-Json -AsHashtable }
            finally { $secret.Dispose() }
        } catch {
            Write-Warning '保存済みのWi-Fi設定を読めませんでした。もう一度入力してください。'
        }
    } else {
        $previous = Join-Path $ReceiverDirectory 'firmware/soil_node/wifi_local.h'
        if (Test-Path -LiteralPath $previous -PathType Leaf) {
            $text = [IO.File]::ReadAllText($previous)
            $name = [regex]::Match($text, '(?m)^[ \t]*#define[ \t]+WIFI_SSID[ \t]+"([^"\\\r\n]+)"')
            $key = [regex]::Match($text, '(?m)^[ \t]*#define[ \t]+WIFI_PASS[ \t]+"([^"\\\r\n]*)"')
            if ($name.Success -and $key.Success -and $name.Groups[1].Value -ne 'YOUR_WIFI_SSID' -and
                $key.Groups[1].Value -ne 'YOUR_WIFI_PASSWORD') {
                $saved = @{ Ssid = $name.Groups[1].Value; Password = $key.Groups[1].Value }
            }
        }
    }
    if (!(Test-WifiSettings $saved)) { $saved = $null }
    if ($saved) {
        Write-Host "保存済みのWi-Fi $($saved.Ssid)"
        if ((Read-Menu @('このWi-Fiを使う','Wi-Fiの設定を入力し直す')) -eq 1) { return $saved }
    }
    do {
        $ssid = Read-Host '子機をつなぐ2.4 GHzのWi-Fi名（SSID）'
        $securePass = Read-Host 'Wi-Fiのパスワード（パスワードのないネットワークは空欄）' -AsSecureString
        $network = @{ Ssid = $ssid; Password = '' }
        if ($securePass) {
            try { $network.Password = [Net.NetworkCredential]::new('', $securePass).Password }
            finally { $securePass.Dispose() }
        }
        if (Test-WifiSettings $network) { break }
        Write-Host 'Wi-Fi名またはパスワードの長さを確認してください。'
    } while ($true)

    $encrypted = ConvertTo-SecureString ($network | ConvertTo-Json -Compress) -AsPlainText -Force
    $temp = Join-Path $Directory ([Guid]::NewGuid().ToString('N') + '.tmp')
    try {
        [IO.File]::WriteAllText($temp, (ConvertFrom-SecureString -SecureString $encrypted))
        [IO.File]::Move($temp, $store, $true)
    } finally {
        $encrypted.Dispose()
        [IO.File]::Delete($temp)
    }
    return $network
}

function ConvertTo-CppString([string]$Value) {
    $bytes = [Text.Encoding]::UTF8.GetBytes($Value)
    $literal = [Text.StringBuilder]::new('"')
    try {
        foreach ($byte in $bytes) {
            if ($byte -ge 32 -and $byte -le 126 -and $byte -notin @(34,63,92)) {
                [void]$literal.Append([char]$byte)
            } else {
                [void]$literal.Append('\').Append([Convert]::ToString($byte, 8).PadLeft(3, '0'))
            }
        }
        return $literal.Append('"').ToString()
    } finally { [Array]::Clear($bytes, 0, $bytes.Length) }
}

function Get-WifiReceiverFields($Receiver) {
    try {
        $cert = [IO.File]::ReadAllText((Join-Path $ReceiverDirectory 'tls/receiver-ca.pem')).Trim()
        $parsed = [Security.Cryptography.X509Certificates.X509Certificate2]::CreateFromPem($cert)
        $parsed.Dispose()
        if ($cert -notmatch '\A-----BEGIN CERTIFICATE-----[\r\n]+[A-Za-z0-9+/=\r\n]+-----END CERTIFICATE-----\z') {
            throw 'invalid public certificate'
        }
    } catch {
        throw '受信機の公開CA証明書を読めません。受信機のHTTPS設定を確認してください。'
    }
    $address = $Receiver.Origin.IdnHost
    if ($Receiver.Origin.HostNameType -eq [UriHostNameType]::IPv6) { $address = "[$address]" }
    $settings = [ordered]@{
        DEVICE_ID = $Receiver.DeviceId
        SERVER_HOST = $address
        SERVER_CA_PEM = $cert + [char]10
    }
    return $settings
}

function Get-WifiBuildHeader($Receiver) {
    $settings = Get-WifiReceiverFields $Receiver
    $definitions = foreach ($entry in $settings.GetEnumerator()) {
        "#define $($entry.Key) $(ConvertTo-CppString $entry.Value)"
    }
    return (@('#pragma once','#define TANOKAMI_TRANSPORT TANOKAMI_WIFI','#define TANOKAMI_USB_WIFI_SETUP 1','#define TANOKAMI_WIFI_OTA 1','#define FIRMWARE_VERSION "0.5.7"',
                "#define SERVER_PORT $($Receiver.Origin.Port)") + $definitions) -join [Environment]::NewLine
}

function Get-Cli {
    if ($ArduinoCli) { return (Resolve-Path -LiteralPath $ArduinoCli).Path }
    $cached = Join-Path $repo 'logs/build/arduino-e220'
    $exe = Join-Path $cached 'arduino-cli.exe'
    if (Test-Path -LiteralPath $exe -PathType Leaf) {
        $data = Join-Path $cached 'data-3.3.13'
        if (!(Test-Path -LiteralPath "$data/packages/esp32/hardware/esp32/3.3.13/platform.txt")) {
            $data = Join-Path $cached 'data'
        }
        $env:ARDUINO_DIRECTORIES_DATA = $data
        $env:ARDUINO_DIRECTORIES_USER = Join-Path $cached 'user'
        $env:ARDUINO_DIRECTORIES_DOWNLOADS = Join-Path $cached 'downloads'
        return $exe
    }
    $command = Get-Command arduino-cli -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if (!$command) { throw 'Arduino CLIが見つかりません。ファームウェアの導入ガイドで、ボードパッケージとライブラリの準備を確認してください。' }
    return $command.Source
}

function Invoke-Arduino([string[]]$Arguments, [string]$Failure) {
    # esptool の自己展開とコンパイラーの作業ファイルも今回の実行領域に限定する。
    $previous = $env:TEMP, $env:TMP, $env:TMPDIR
    try {
        $env:TEMP = $env:TMP = $env:TMPDIR = $toolTemp
        & $cli @Arguments *> $null  # Compiler diagnostics may quote lines from the private local header.
        if ($LASTEXITCODE -eq 0) { return }
    } catch { }
    finally {
        $env:TEMP, $env:TMP, $env:TMPDIR = $previous
    }
    throw $Failure
}

function Build-Sketch([string]$Name, [string]$Board, [string]$Header) {
    $sketch = Join-Path $stage $Name
    $output = Join-Path $stage "$Name-bin"
    New-Item -ItemType Directory -Path $sketch, $output | Out-Null
    $source = Join-Path $repo "firmware/$Name"
    Get-ChildItem -File -LiteralPath $source |
        Where-Object { $_.Extension -in '.ino','.cpp','.h' -and $_.Name -notin 'config_local.h','wifi_local.h' } |
        Copy-Item -Destination $sketch
    [IO.File]::WriteAllText((Join-Path $sketch 'config_local.h'), $Header)
    $fqbn = $boards[$Board].Fqbn
    Invoke-Arduino @('compile','--fqbn',$fqbn,'--libraries',(Join-Path $repo 'firmware/libraries'),
        '--build-path',$output,'--jobs','3',$sketch) "ファームの準備に失敗しました（$($boards[$Board].Label)）。ESP32ボードパッケージとライブラリを確認してください。"
    $libraries = Get-Content -LiteralPath (Join-Path $output 'libraries.cache') -Raw | ConvertFrom-Json
    if ($libraries[0] -notmatch '[/\\]hardware[/\\]esp32[/\\]3\.3\.13[/\\]cores[/\\]esp32$') {
        throw 'Arduino-ESP32 3.3.13 をインストールしてから、もう一度実行してください。'
    }
    return @{ Sketch = $sketch; Path = $output; Fqbn = $fqbn; BoardLabel = $boards[$Board].Label }
}

function Get-ComPorts {
    return [IO.Ports.SerialPort]::GetPortNames() | Where-Object { $_ -match '\ACOM[1-9][0-9]*\z' } | Sort-Object -Unique
}

function Wait-NewComPort([string[]]$Before) {
    $previous = $null
    for ($attempt = 0; $attempt -lt 24; $attempt++) {
        $added = @(Get-ComPorts | Where-Object { $_ -notin $Before })
        if ($added.Count -eq 1) {
            if ($added[0] -eq $previous) { return $added[0] }
            $previous = $added[0]
        } else { $previous = $null }
        Start-Sleep -Milliseconds 250
    }
    return $null
}

function Select-ComPort([string]$Role, [switch]$AlreadyUnplugged) {
    while ($true) {
        if (!$AlreadyUnplugged) { [void](Read-Host "$Role のUSBを外して Enter") }
        $AlreadyUnplugged = $false
        $before = @(Get-ComPorts)
        [void](Read-Host "$Role を挿し、ほかの機器のUSBは触らずに Enter")
        $port = Wait-NewComPort $before
        if ($port) { return @{ Port = $port; Before = $before } }
        Write-Host '新しいCOMポートを1つに絞れませんでした。データ通信対応のUSBケーブルを確認して、差し直してください。'
    }
}

function Read-UsbReply([IO.Ports.SerialPort]$Port, [string[]]$Expected, [int]$Seconds) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        try { $line = $Port.ReadLine().TrimEnd([char]13) }
        catch [TimeoutException] { continue }
        if ($line -cin $Expected) { return $line }
    } while ($timer.Elapsed.TotalSeconds -lt $Seconds)
    return $null
}

function New-WifiSettingsRecord($Network, [Security.SecureString]$Key) {
    $utf8 = [Text.UTF8Encoding]::new($false, $true)
    $plainKey = [Net.NetworkCredential]::new('', $Key).Password
    if (!$plainKey -or $plainKey -match '[\r\n\x00]' -or $utf8.GetByteCount($plainKey) -gt 256) {
        throw '登録済み子機の送信用キーの長さまたは形式を確認してください。'
    }
    # Keep field widths in sync with UsbWifiSettings in the firmware.
    $bytes = [byte[]]::new(355)
    [void]$utf8.GetBytes($Network.Ssid, 0, $Network.Ssid.Length, $bytes, 0)
    [void]$utf8.GetBytes($Network.Password, 0, $Network.Password.Length, $bytes, 33)
    [void]$utf8.GetBytes($plainKey, 0, $plainKey.Length, $bytes, 98)
    return ,$bytes
}

function Set-WifiOnBoard([string]$Port, [string]$DeviceId, $Network, [Security.SecureString]$Key) {
    $settings = New-WifiSettingsRecord $Network $Key
    $serial = [IO.Ports.SerialPort]::new($Port, 115200, 'None', 8, 'One')
    $serial.NewLine = "`n"
    $serial.ReadTimeout = 400
    $serial.WriteTimeout = 1500
    $serial.DtrEnable = $true
    try {
        $serial.Open()
        Write-Host 'USBで子機にWi-Fiの設定を渡しています。'
        $timer = [Diagnostics.Stopwatch]::StartNew()
        do {
            $serial.WriteLine('TANOKAMI_WIFI_HELLO')
            $ready = Read-UsbReply $serial "TANOKAMI_WIFI_READY $DeviceId" 2
        } until ($ready -or $timer.Elapsed.TotalSeconds -ge 40)
        if (!$ready) { throw 'board did not identify itself' }

        $line = 'TANOKAMI_WIFI_SET ' + [Convert]::ToBase64String($settings) + "`n"
        for ($position = 0; $position -lt $line.Length; $position += 48) {
            $serial.Write($line.Substring($position, [Math]::Min(48, $line.Length - $position)))
            Start-Sleep -Milliseconds 25
        }
        if ((Read-UsbReply $serial @('TANOKAMI_WIFI_SAVED', 'TANOKAMI_WIFI_FAILED') 6) -cne 'TANOKAMI_WIFI_SAVED') {
            throw 'settings were not confirmed'
        }
        Write-Host '子機にWi-Fiの設定を保存しました。'
    } catch {
        throw 'USBでWi-Fi設定の保存を確認できません。USBを差し直し、シリアルモニターを閉じてセットアップをやり直してください。'
    } finally {
        $serial.Dispose()
        [Array]::Clear($settings, 0, $settings.Length)
    }
}

function Get-ReceiverNode($Receiver) {
    $url = [Uri]::new($Receiver.Origin, "/api/v1/nodes/$($Receiver.DeviceId)")
    try {
        return (Invoke-RestMethod -Uri $url -NoProxy -MaximumRedirection 0 -TimeoutSec 4).node
    } catch {
        if ($_.Exception.Response.StatusCode -eq 404) { return $null }
        throw
    }
}

function Wait-WifiReceipt($Receiver, [string]$Previous) {
    Write-Host 'Wi-Fiからの初回受信を待っています。'
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        try { $node = Get-ReceiverNode $Receiver }
        catch { $node = $null }
        if ($node.received_at -and $node.received_at -ne $Previous -and $null -ne $node.rssi_dbm) {
            Write-Host 'Wi-Fiで初回受信を確認しました。ダッシュボードで計測値を確認してください。'
            return
        }
        Start-Sleep -Seconds 2
    } while ($timer.Elapsed.TotalSeconds -lt 90)
    Write-Warning '初回受信をまだ確認できません。子機の電源と2.4 GHzのWi-Fi設定を確認し、ダッシュボードを開いてください。'
}

function Install-Sketch([string]$Role, $Build, $Receiver) {
    if ($Build.BoardLabel -eq $boards.S3.Label) {
        Write-Host 'ESP32-S3 DevKitC-1は、基板の「USB」と書かれた端子につないでください。'
    }
    $selected = Select-ComPort "$Role（$($Build.BoardLabel)）" -AlreadyUnplugged
    if ((Read-Host "$Role のファームを書き換えます（$($selected.Port)）。Enter で書き込み、ほかの入力で中止") -ne '') {
        throw '書き込みを中止しました。'
    }
    $added = @(Get-ComPorts | Where-Object { $_ -notin $selected.Before })
    if ($added.Count -ne 1 -or $added[0] -ne $selected.Port) {
        throw "$Role の接続が切れました。つなぎ直してセットアップを開き直してください。"
    }
    if ($Receiver) {
        try { $selected.PreviousReceipt = (Get-ReceiverNode $Receiver).received_at }
        catch { throw '受信機の最新状態を確認できません。ダッシュボードを開けることを確認して、もう一度お試しください。' }
    }
    $upload = @('upload','--fqbn',$Build.Fqbn,'--port',$selected.Port,'--verify','--input-dir',$Build.Path,$Build.Sketch)
    Invoke-Arduino $upload "書き込みを確認できませんでした（$Role）。シリアルモニターを閉じ、基板とケーブルを確認してやり直してください。"
    Write-Host "$Role の書き込みが完了しました。"
    return $selected
}

if ($Action -eq "Library") { return }
$apiKey = $null
$stage = $null
$gatewayPort = $null
$nodePort = $null
$exitCode = 0
try {
    if (!$IsWindows) { throw 'このセットアップはWindows用です。' }
    if (!$Transport) {
        if ($Action -ne 'Menu') { throw '通信方式 WiFi または LoRa を指定してください。' }
        Write-Host 'TANOKAMI   ESP32セットアップ'
        switch (Read-Menu @('Wi-Fi','LoRa','終了')) {
            1 { $Transport = 'WiFi' }
            2 { $Transport = 'LoRa' }
            3 { exit 0 }
        }
    }
    if ($Action -eq 'Menu') {
        if ($Transport -eq 'WiFi') {
            Write-Host 'TANOKAMI   Wi-Fiセットアップ'
            if ((Read-Menu @('Wi-Fi子機を書き込む','終了')) -ne 1) { exit 0 }
            $Action = 'Setup'
        } else {
            Write-Host 'TANOKAMI   LoRaセットアップ'
            switch (Read-Menu @('子機と中継機を書き込む','書き込み済みの中継を始める','終了')) {
                1 { $Action = 'Setup' }
                2 { $Action = 'Listen' }
                3 { exit 0 }
            }
        }
    }
    if ($Action -eq 'Listen' -and $Transport -ne 'LoRa') { throw 'USB中継はLoRaで使います。' }
    if (!$StateDirectory) {
        $name = if ($Transport -eq 'WiFi') { 'WiFiSetup' } else { 'LoRaSetup' }
        $StateDirectory = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) "TANOKAMI/$name"
    }

    $receiver = Read-Receiver
    $apiKey = Read-DeviceKey $receiver
    if ($Action -ne 'BuildOnly') {
        try {
            $health = Invoke-RestMethod -Uri ([Uri]::new($receiver.Origin, '/api/v1/health')) -NoProxy -MaximumRedirection 0 -TimeoutSec 5
            if ($health.ok -ne $true) { throw 'receiver not healthy' }
        } catch { throw 'Go受信機をHTTPSで確認できません。受信機を起動し、証明書とLAN接続を確認してください。' }
    }
    Write-Host "受信機の子機ID $($receiver.DeviceId) を使用します。"

    if ($Action -eq 'Listen') {
        $gatewayPort = (Select-ComPort 'PC側の中継機').Port
    } else {
        $cli = Get-Cli
        if (!$NodeBoard) {
            if ($Action -eq 'BuildOnly') { throw 'BuildOnlyには子機の基板を指定してください。' }
            $NodeBoard = Select-Board '子機'
        }
        if ($Transport -eq 'LoRa' -and !$GatewayBoard) {
            if ($Action -eq 'BuildOnly') { throw 'BuildOnlyには中継機の基板を指定してください。' }
            $GatewayBoard = Select-Board 'PC側の中継機'
        }

        $state = (New-Item -ItemType Directory -Path $StateDirectory -Force).FullName
        # ローカル版 CLI がユーザー設定フォルダーへ書き込めない環境でも、
        # ビルドと書き込みはツールと同じ作業領域で実行する。保存設定は移さない。
        $workRoot = if ($cli -eq (Join-Path $repo 'logs/build/arduino-e220/arduino-cli.exe')) {
            Join-Path $repo 'logs/tmp'
        } else { $state }
        $run = Join-Path $workRoot ("run-" + [Guid]::NewGuid().ToString('N'))
        $stage = (New-Item -ItemType Directory -Path $run).FullName
        try {
            $toolTemp = (New-Item -ItemType Directory -Path (Join-Path $stage 'temp')).FullName
            if ($Transport -eq 'WiFi') {
                $nodeHeader = Get-WifiBuildHeader $receiver
                if ($Action -ne 'BuildOnly') { $network = Read-WifiSettings $state $receiver.DeviceId }
            } else {
                $radio = Get-RadioKey $state $receiver.DeviceId
                $nodeTemplate = Get-Content -Raw -LiteralPath (Join-Path $repo 'firmware/soil_node/config_lora.example.h')
                $gatewayTemplate = Get-Content -Raw -LiteralPath (Join-Path $repo 'firmware/lora_gateway/config_local.example.h')
                $nodeHeader = $nodeTemplate.Replace('soil-node-01', $receiver.DeviceId).Replace('REPLACE_WITH_64_RANDOM_HEX_DIGITS', $radio)
                $gatewayHeader = $gatewayTemplate.Replace('soil-node-01', $receiver.DeviceId).Replace('REPLACE_WITH_THE_CHILDS_64_HEX_DIGITS', $radio)
                $radio = $null
            }
            Write-Host '子機のファームを準備しています。初回は数分かかります。'
            $node = Build-Sketch 'soil_node' $NodeBoard $nodeHeader
            $nodeHeader = $null
            if ($Transport -eq 'LoRa') {
                Write-Host 'PC側の中継機のファームを準備しています。'
                $gateway = Build-Sketch 'lora_gateway' $GatewayBoard $gatewayHeader
                $gatewayHeader = $null
            }
            if ($Action -eq 'BuildOnly') {
                if ($Transport -eq 'WiFi') { Write-Host '子機用のファームをビルドしました。' }
                else { Write-Host '2台分のファームをビルドしました。' }
                exit 0
            }

            if ($Transport -eq 'WiFi') {
                [void](Read-Host 'センサーの配線を確認し、子機をUSBから外して Enter')
                $nodePort = Install-Sketch '子機' $node $receiver
                $port = Wait-NewComPort $nodePort.Before
                if (!$port) { $port = (Select-ComPort '子機').Port }
                Set-WifiOnBoard $port $receiver.DeviceId $network $apiKey
                $network = $null
            } else {
                [void](Read-Host '配線とアンテナを確認し、両方のESP32をUSBから外して Enter')
                $attached = Install-Sketch 'PC側の中継機' $gateway
                $gatewayPort = Wait-NewComPort $attached.Before
                if (!$gatewayPort) { $gatewayPort = (Select-ComPort 'PC側の中継機').Port }
                Write-Host '中継機は接続したままにしてください。'
                [void](Install-Sketch '子機' $node)
            }
        } finally {
            if ($stage -and (Test-Path -LiteralPath $stage -PathType Container)) {
                $item = Get-Item -LiteralPath $stage -Force
                if ($item.FullName -eq $run -and !$item.Attributes.HasFlag([IO.FileAttributes]::ReparsePoint)) {
                    Remove-Item -LiteralPath $item.FullName -Recurse -Force
                }
            }
        }
    }

    Write-Host "ダッシュボード $($receiver.Origin.AbsoluteUri)"
    if ($Transport -eq 'WiFi') {
        Wait-WifiReceipt $receiver $nodePort.PreviousReceipt
        [void](Read-Host 'Enter でセットアップを閉じる')
    } else {
        if ($gatewayPort -notin @(Get-ComPorts)) { $gatewayPort = (Select-ComPort 'PC側の中継機').Port }
        Write-Host '受信が始まったら画面に子機IDと計測の状態が出ます。中継を続ける間はこのウィンドウを開いたままにします。'
        & (Join-Path $PSScriptRoot 'receive_lora.ps1') -Receiver $receiver.Origin -DeviceId $receiver.DeviceId -Port $gatewayPort -DeviceKey $apiKey -ShowMeasurementStatus
    }
} catch {
    Write-Warning $_.Exception.Message
    $exitCode = 1
} finally {
    if ($apiKey) { $apiKey.Dispose() }
}
if ($exitCode -ne 0 -and $interactive) { [void](Read-Host 'Enter でセットアップを閉じる') }
exit $exitCode
