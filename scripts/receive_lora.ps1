#Requires -Version 7.6
<#
.SYNOPSIS
中継機のUSBシリアルに届いた計測JSONをTANOKAMIの受信APIへ送る。
.DESCRIPTION
USB中継機が子機認証を済ませた計測を受信し、保存結果とセンサー設定を返す。
InputFileは同じ入力を実機なしで検証するための入口。USBへの応答は標準出力に出す。
#>
[CmdletBinding(DefaultParameterSetName = 'Serial')]
param(
    [Parameter(Mandatory)] [Uri]$Receiver,
    [Parameter(Mandatory)] [string[]]$DeviceId,
    [Parameter(Mandatory, ParameterSetName = 'Serial')] [string]$Port,
    [Parameter(ParameterSetName = 'Serial')] [ValidateRange(1200, 115200)] [int]$BaudRate = 115200,
    [Parameter(Mandatory, ParameterSetName = 'File')] [string]$InputFile,
    [Security.SecureString]$DeviceKey,
    [int]$ParentProcessId,
    [switch]$ShowMeasurementStatus
)

$ErrorActionPreference = 'Stop'
$fromFile = $PSCmdlet.ParameterSetName -eq 'File'
$localTest = $fromFile -and $Receiver.Scheme -eq 'http' -and $Receiver.Host -in @('127.0.0.1', '[::1]')
if (!$Receiver.IsAbsoluteUri -or ($Receiver.Scheme -ne 'https' -and !$localTest) -or
    $Receiver.UserInfo -or $Receiver.Query -or $Receiver.Fragment -or $Receiver.AbsolutePath -ne '/') {
    throw '受信機のHTTPSアドレスを指定してください。例 https://192.168.1.10:8443'
}
$endpoint = [Uri]::new($Receiver, '/api/v1/readings')
$configHeader = 'X-Tanokami-Sensor-Config'
$serial = $null
if ($DeviceKey -and $DeviceId.Count -ne 1) { throw '送信用キーを渡すときは子機IDを1つ指定してください。' }
$soilFields = @('soil_temperature_c','soil_moisture_pct','soil_ec_us_cm','soil_ph',
    'nitrogen_est_mg_kg','phosphorus_est_mg_kg','potassium_est_mg_kg','salt_est_raw')

$keys = [Collections.Generic.Dictionary[string, string]]::new([StringComparer]::Ordinal)
try {
    $provided = $null
    if (!$DeviceKey -and $env:TANOKAMI_LORA_DEVICE_KEYS) {
        try {
            $provided = ConvertFrom-Json -InputObject $env:TANOKAMI_LORA_DEVICE_KEYS -AsHashtable -NoEnumerate
        } catch {
            throw '中継用の子機鍵の設定を確認してください。'
        }
        if ($provided -isnot [Collections.IDictionary]) { throw '子機鍵は子機IDごとに指定してください。' }
    }
    foreach ($id in $DeviceId) {
        if (![regex]::IsMatch($id, '^[a-z0-9][a-z0-9-]{1,62}$') -or $keys.ContainsKey($id)) {
            throw '子機IDは2〜63文字の小文字英数字・ハイフンで、重複なく指定してください。'
        }
        if ($DeviceKey) {
            $key = [Net.NetworkCredential]::new('', $DeviceKey).Password
        } elseif ($null -ne $provided) {
            $key = $provided[$id]
        } else {
            $secure = Read-Host "子機 $id の送信用APIキー" -AsSecureString
            try { $key = [Net.NetworkCredential]::new('', $secure).Password }
            finally { $secure.Dispose() }
        }
        if ($key -isnot [string] -or [string]::IsNullOrWhiteSpace($key) -or $key -match '[\r\n]') {
            throw "子機 $id の送信用APIキーを確認してください。"
        }
        $keys.Add($id, $key)
    }
    $key = $provided = $null

    function Send-Reply([string]$reply) {
        if ($fromFile) {
            Write-Host $reply
            return
        }
        try { $serial.WriteLine($reply) }
        catch { Write-Warning 'USB中継機に受付結果を返せませんでした。' }
    }

    function Get-MeasurementStatus([Collections.IDictionary]$Reading) {
        foreach ($field in $soilFields) { if ($null -ne $Reading[$field]) { return '（計測値あり）' } }
        if ($Reading.sensor_values -is [Collections.IDictionary]) {
            foreach ($value in $Reading.sensor_values.Values) {
                if ($null -ne $value) { return '（計測値あり）' }
            }
        }
        return '（計測値は欠測）'
    }

    function Send-Reading([string]$line) {
        if ($line.Length -gt 16384) {
            Write-Warning '中継機からの1行が長すぎます。'
            return $false
        }
        $replyPrefix = $pairedId = $null
        if ($line.StartsWith("DATA`t", [StringComparison]::Ordinal)) {
            $parts = $line.Split([char]9, 5)
            if ($parts.Count -ne 5 -or $parts[1] -cnotmatch '\A[0-9a-f]{4}\z' -or
                $parts[1] -in @('0000', 'ffff') -or $parts[2] -cnotmatch '\A[0-9a-f]{16}\z' -or
                $parts[2] -eq '0000000000000000' -or !$keys.ContainsKey($parts[3])) {
                Write-Warning 'USB中継機のアドレス、受付番号、子機IDを確認してください。'
                return $false
            }
            $replyPrefix = "ACK`t$($parts[1])`t$($parts[2])`t"
            $pairedId = $parts[3]
            $line = $parts[4]
        }
        try {
            $reading = ConvertFrom-Json -InputObject $line -AsHashtable -NoEnumerate -Depth 16
        } catch {
            Write-Warning '中継機から計測JSONを読み取れませんでした。'
            return $false
        }
        if ($reading -isnot [Collections.IDictionary] -or $reading.Contains('readings') -or
            $reading.Contains('received_at') -or $reading.device_id -isnot [string] -or
            !$keys.ContainsKey($reading.device_id) -or $reading.boot_id -isnot [string] -or
            ($pairedId -and $reading.device_id -cne $pairedId) -or
            [string]::IsNullOrWhiteSpace($reading.boot_id) -or $reading.boot_id.Length -gt 64 -or
            ($reading.sequence -isnot [int] -and $reading.sequence -isnot [long]) -or $reading.sequence -lt 0) {
            Write-Warning '計測を中継できません。登録した子機ID、起動ID、送信番号を確認してください。'
            return $false
        }

        $argsForRequest = @{
            Uri = $endpoint
            Method = 'Post'
            ContentType = 'application/json; charset=utf-8'
            Headers = @{ 'X-Api-Key' = $keys[$reading.device_id] }
            Body = [Text.Encoding]::UTF8.GetBytes($line)
            MaximumRedirection = 0
            NoProxy = $true
            TimeoutSec = 8
            SkipHttpErrorCheck = $true
        }
        if ($replyPrefix) { $argsForRequest.Headers[$configHeader] = '2' }
        for ($attempt = 1; $attempt -le 2; $attempt++) {
            $status = 0
            try {
                $response = Invoke-WebRequest @argsForRequest
                $status = [int]$response.StatusCode
                if ($reading['schema_version'] -eq 2) {
                    $replay = [string]($response.Headers['X-Tanokami-Replay'] -join '')
                    if ($status -eq 200 -and $replay -cne 'stored') { return $false }
                    if ($status -eq 409 -or ($status -eq 422 -and $replay -cne 'supported')) {
                        return $false
                    }
                }
                if ($status -eq 200) {
                    $receipt = ConvertFrom-Json -InputObject $response.Content
                    if ($receipt.ok -eq $true -and ($receipt.accepted -eq 1 -or $receipt.duplicate -eq $true)) {
                        if ($replyPrefix) {
                            $config = ''
                            $headers = @($response.Headers[$configHeader])
                            if ($headers.Count -eq 1 -and $headers[0].Length -le 768 -and
                                $headers[0] -cmatch '\Av2\|[0-9a-z.|,@+-]+\z') {
                                $config = $headers[0]
                            }
                            $epoch = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
                            Send-Reply "${replyPrefix}A`t$epoch`t$config"
                        }
                        $result = if ($receipt.duplicate) { '受信済み' } else { '受付完了' }
                        if ($ShowMeasurementStatus) { $result += Get-MeasurementStatus $reading }
                        Write-Host "$($reading.device_id) $result"
                        return $true
                    }
                }
            } catch {
                # 接続例外や応答本文をそのまま記録せず、鍵と計測内容を出力しない。
            }
            if ($status -ne 0 -and $status -lt 500 -and $status -notin @(408, 429)) { break }
            if ($attempt -lt 2) { Start-Sleep -Milliseconds 400 }
        }
        if ($replyPrefix -and $status -in @(409, 422)) { Send-Reply "${replyPrefix}R" }
        if ($status) { Write-Warning "受信機で計測を確認できませんでした（HTTP $status）。" }
        else { Write-Warning '受信機に接続できません。アドレス、HTTPSの証明書、起動状態を確認してください。' }
        return $false
    }

    if ($fromFile) {
        $failed = $false
        $count = 0
        foreach ($line in [IO.File]::ReadLines((Get-Item -LiteralPath $InputFile).FullName, [Text.Encoding]::UTF8)) {
            if ([string]::IsNullOrWhiteSpace($line)) { continue }
            $count++
            if (!(Send-Reading $line)) { $failed = $true }
        }
        if (!$count) { throw '試験ファイルに計測行がありません。' }
        if ($failed) { exit 1 }
        exit 0
    }

    $serial = [IO.Ports.SerialPort]::new($Port, $BaudRate, 'None', 8, 'One')
    $serial.Encoding = [Text.Encoding]::UTF8
    $serial.NewLine = [string][char]10
    $serial.ReadTimeout = 1500
    $serial.WriteTimeout = 1500
    $serial.DtrEnable = $true
    try {
        $serial.Open()
        Write-Host "$Port でLoRa中継機の計測を待っています。"
        $parent = if ($ParentProcessId) { Get-Process -Id $ParentProcessId -ErrorAction Stop }
        while (!$parent -or !$parent.HasExited) {
            try { $line = $serial.ReadLine() }
            catch [TimeoutException] { continue }
            $line = $line.TrimEnd([char]13)
            if (!$line.StartsWith('# ', [StringComparison]::Ordinal) -and ![string]::IsNullOrWhiteSpace($line)) {
                [void](Send-Reading $line)
            }
        }
    } finally {
        $serial.Dispose()
    }
} finally {
    $keys.Clear()
}
