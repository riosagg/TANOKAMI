#Requires -Version 7.6
# Private pipe protocol for the signed-in desktop. Only fixed status words go to stdout.
$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$InformationPreference = 'SilentlyContinue'
$WarningPreference = 'SilentlyContinue'
. (Join-Path $PSScriptRoot 'setup_esp32.ps1') -Action Library
$ReceiverDirectory = (Get-Location).Path
$homeDir = Split-Path -Parent $ReceiverDirectory
$wifiDir = Join-Path $homeDir 'WiFiSetup'
$radioDir = Join-Path $homeDir 'LoRaSetup'

function Write-Stage([string]$Stage) {
    [Console]::WriteLine($Stage)
    [Console]::Out.Flush()
}
function Send-Result($Message) {
    Write-Stage (ConvertTo-Json -InputObject $Message -Compress -Depth 5)
}
function Get-Boards {
    foreach ($item in (Get-CimInstance -ClassName Win32_PnPEntity -Filter "PNPClass='Ports' AND Present=TRUE")) {
        $native=$item.DeviceID -like 'USB\VID_303A&PID_1001*'
        $bridge=$item.DeviceID -match '^USB\\VID_(10C4&PID_EA60|1A86&PID_(7523|55D4|55D3))(&|\\)'
        if (!$native -and (!$bridge -or $op -eq 'detect')) {continue}
        if ($item.Name -notmatch '\((COM[1-9][0-9]*)\)$') { continue }
        @{Port=$Matches[1];Identity=$item.DeviceID}
    }
}
function Read-Network([string]$Id) {
    if ($Id -cnotmatch '\A[a-z0-9][a-z0-9-]{1,62}\z') { throw 'profile' }
    $secure = ConvertTo-SecureString ([IO.File]::ReadAllText((Join-Path $wifiDir "wifi-$Id.dpapi")))
    try {
        $network = [Net.NetworkCredential]::new('', $secure).Password | ConvertFrom-Json -AsHashtable
        if (!(Test-WifiSettings $network)) { throw 'network' }
        return $network
    } finally { $secure.Dispose() }
}
function Write-ProtectedFile([string]$Path,[Security.SecureString]$Value,[switch]$Replace) {
    $temp = "$Path.$([Guid]::NewGuid().ToString('N')).tmp"
    try {
        [IO.File]::WriteAllText($temp, (ConvertFrom-SecureString -SecureString $Value))
        [IO.File]::Move($temp,$Path,$Replace.IsPresent)
    } finally { [IO.File]::Delete($temp) }
}
function Test-ExistingNode([string]$Port) {
    $serial = [IO.Ports.SerialPort]::new($Port,115200)
    $serial.DtrEnable=$true
    $serial.ReadTimeout=200
    $serial.WriteTimeout=500
    try {
        $serial.Open()
        for ($i=0; $i -lt 4; $i++) {
            $serial.WriteLine('TANOKAMI_BOARD_HELLO')
            $serial.WriteLine('TANOKAMI_C3_HELLO')
            $serial.WriteLine('TANOKAMI_WIFI_HELLO')
            Start-Sleep -Milliseconds 350
            if ($serial.ReadExisting() -match 'TANOKAMI_WIFI_READY |TANOKAMI|\[sample\]|\[history\]') { return $true }
        }
        return $false
    } finally { $serial.Dispose() }
}
function Read-Board($Board) {
    $prior = $env:TEMP,$env:TMP,$env:TMPDIR
    try {
        $env:TEMP=$env:TMP=$env:TMPDIR=$toolTemp
        $info = & $esp --chip auto --port $Board.Port --no-stub --after hard-reset read-mac 2>&1 | Out-String
        if ($LASTEXITCODE -ne 0 -or $info -notmatch 'ESP32-(C3|S3)\b') { throw 'chip' }
        $Board.Chip=$Matches[1]
        if ($info -notmatch '(?i)\b([0-9a-f]{2}(:[0-9a-f]{2}){5})\b') { throw 'identity' }
        $Board.Fingerprint=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::ASCII.GetBytes($Matches[1].ToLowerInvariant())))
    } finally { $env:TEMP,$env:TMP,$env:TMPDIR=$prior }
}
function Wait-Board($Board) {
    for ($i=0;$i -lt 20;$i++) {
        $present = @(Get-Boards | Where-Object { $_.Identity -ceq $Board.Identity -and $_.Port -eq $Board.Port })
        if ($present.Count -eq 1) { return $present[0] }
        Start-Sleep -Milliseconds 350
    }
    throw 'disconnected'
}
function Write-Board($Board,$Build) {
    $script:failure='changed'
    $now=Wait-Board $Board
    Read-Board $now
    if ($now.Fingerprint -cne $Board.Fingerprint -or $now.Chip -cne $Board.Chip) { throw 'switched' }
    Start-Sleep -Milliseconds 950
    [void](Wait-Board $Board)
    $script:failure='flash_error'
    Invoke-Arduino @('upload','--fqbn',$Build.Fqbn,'--port',$Board.Port,'--verify','--input-dir',$Build.Path,$Build.Sketch) 'upload'
    Start-Sleep -Milliseconds 950
    [void](Wait-Board $Board)
}
function Board-Name($Board) {
    if ($Board.Chip -ceq 'C3') {return 'XIAO'}
    if ($Board.Chip -ceq 'S3') {return 'S3'}
    throw 'chip'
}
# USB v2 never passes secrets, a COM port or a command line through the browser.
function New-CommonRecord($Receiver,$Network,$Key,[string]$Manifest) {
    $fields=Get-WifiReceiverFields $Receiver
    $record=[byte[]]::new(3456)
    $wifi=New-WifiSettingsRecord $Network $Key
    try { $wifi.CopyTo($record,0) }
    finally { [Array]::Clear($wifi,0,$wifi.Length) }
    $offset=355
    foreach ($field in @(
        @($fields.DEVICE_ID,21),@($fields.SERVER_HOST,256),@([string]$Receiver.Origin.Port,6),
        @($fields.SERVER_CA_PEM,2049),@($Manifest,769))) {
        $value=[string]$field[0]
        $width=[int]$field[1]
        if (!$value -or $value.Contains([char]0) -or [Text.Encoding]::UTF8.GetByteCount($value) -ge $width) {throw 'field'}
        [void][Text.Encoding]::UTF8.GetBytes($value,0,$value.Length,$record,$offset)
        $offset+=$width
    }
    return ,$record
}
function Invoke-CommonBoard($Board,[byte[]]$Record) {
    $serial=[IO.Ports.SerialPort]::new($Board.Port,115200)
    $serial.DtrEnable=$true
    $serial.ReadTimeout=400
    $serial.WriteTimeout=1500
    try {
        $serial.Open()
        $timer=[Diagnostics.Stopwatch]::StartNew()
        # Keep the existing HELLO protocol. Older images may not report a version.
        if (!$Record) { $serial.WriteLine('TANOKAMI_HISTORY_STATUS') }
        do {
            $serial.WriteLine('TANOKAMI_BOARD_HELLO')
            $serial.WriteLine('TANOKAMI_C3_HELLO')
            try { $reply=$serial.ReadLine().TrimEnd([char]13) }
            catch [TimeoutException] {continue}
            if (!$Record -and $reply -cmatch '^\[history\] version=([0-9]+\.[0-9]+\.[0-9]+) ') {
                $Board.Firmware=$Matches[1]
                continue
            }
            if ($reply -cnotmatch '\ATANOKAMI_(BOARD|C3)_READY ([0-9a-f]{2}(?::[0-9a-f]{2}){5}) (new|soil-node-[0-9a-f]{10})(?: ((?:C3|S3)-(?:usb|uart)-(?:4|8|16)))?\z') {continue}
            $kind=$Matches[1]
            $mac=$Matches[2]
            $owner=$Matches[3]
            $profile=$Matches[4]
            if (($kind -eq 'BOARD') -ne [bool]$profile) {throw 'invalid board'}
            if ($kind -eq 'C3') {$profile='C3-usb-4'}
            $chip,$link,$size=$profile.Split('-')
            if (($link -eq 'usb') -ne ($Board.Identity -like 'USB\VID_303A&PID_1001*') -or
                ($Board.Profile -and $Board.Profile -cne $profile) -or
                ($Board.Protocol -and $Board.Protocol -cne $kind)) {throw 'changed'}
            $hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::ASCII.GetBytes($mac)))
            if ($Board.Fingerprint -and $Board.Fingerprint -cne $hash) {throw 'changed'}
            if (!$Record) {
                if ($owner -cne 'new' -or (Test-Path -LiteralPath (Join-Path $ReceiverDirectory "board-$hash.id"))) {throw 'paired'}
                $Board.Fingerprint=$hash
                $Board.Chip=$chip
                $Board.Protocol=$kind
                $Board.Profile=$profile
                $Board.Common=$true
                return
            }
            if ($Board.Fingerprint -cne $hash -or ($owner -cne 'new' -and ($op -ne 'reconnect' -or $owner -cne $id))) {throw 'changed'}
            $line="TANOKAMI_$($kind)_SET $mac "+[Convert]::ToBase64String($Record)+"`n"
            for ($i=0;$i -lt $line.Length;$i+=48) {
                $serial.Write($line.Substring($i,[Math]::Min(48,$line.Length-$i)))
                Start-Sleep -Milliseconds 25
            }
            if ((Read-UsbReply $serial @('TANOKAMI_WIFI_SAVED','TANOKAMI_WIFI_FAILED') 6) -cne 'TANOKAMI_WIFI_SAVED') { throw 'save' }
            return
        } while ($timer.Elapsed.TotalSeconds -lt 25)
        throw 'timeout'
    } finally { $serial.Dispose() }
}
function Send-Network($Network) {
    $script:failure='wifi_error'
    Write-Stage 'connecting'
    if (!(Test-WifiSettings $Network)) {throw 'settings'}
    [void](Wait-Board $plan.Child)
    if ($plan.Child.Common) {
        $record=New-CommonRecord $receiver $Network $apiKey $plan.Manifest
        try { Invoke-CommonBoard $plan.Child $record }
        finally { [Array]::Clear($record,0,$record.Length) }
    } else { Set-WifiOnBoard $plan.Child.Port $id $Network $apiKey *> $null }
    [void](New-Item -ItemType Directory -Path $wifiDir -Force)
    $secret=ConvertTo-SecureString (@{Ssid=$Network.Ssid;Password=$Network.Password}|ConvertTo-Json -Compress) -AsPlainText -Force
    try { Write-ProtectedFile (Join-Path $wifiDir "wifi-$id.dpapi") $secret -Replace }
    finally { $secret.Dispose() }
}
$succeeded=$false
$failure='tool_error'
$stage=$null
try {
    $message=ConvertFrom-Json -InputObject ([Console]::ReadLine()) -AsHashtable -Depth 12
    $op=$message.Action
    $plan=$message.Plan
    if ($op -eq 'inventory') {
        $profiles=@{}
        if (Test-Path -LiteralPath $wifiDir) {
            foreach ($file in (Get-ChildItem -LiteralPath $wifiDir -File -Filter 'wifi-*.dpapi')) {
                $name=$file.BaseName.Substring(5)
                try { $profiles[$name]=(Read-Network $name).Ssid } catch { continue }
            }
        }
        $existing=@(Get-Boards | ForEach-Object {$_.Identity})
        Send-Result @{Stage='inventory';Occupied=$existing;Profiles=$profiles;CommonC3=$true;Universal=$true}
        return
    }
    $cfg=Get-Content -LiteralPath (Join-Path $ReceiverDirectory 'receiver.json') -Raw | ConvertFrom-Json -AsHashtable
    $origin=[UriBuilder]::new('https',[string]$cfg.address,[int]$cfg.port).Uri
    if ($op -notin @('detect','common')) {
        if ($op -eq 'legacyImage') {
            if ($plan.ID -cnotmatch '\Asoil-[a-z0-9][a-z0-9-]{0,57}\z' -or $plan.Chip -cnotin @('C3','S3')) {throw 'target'}
        } elseif ($plan.ID -cnotmatch '\Asoil-node-[0-9a-f]{10}\z') {throw 'id'}
        $id=$plan.ID
        $keyFile=Join-Path $ReceiverDirectory "paired-$id.dpapi"
        $receiver=@{DeviceId=$id;Origin=$origin}
    }
    if ($op -eq 'reconnect') {
        $failure='wifi_error'
        $apiKey=ConvertTo-SecureString ([IO.File]::ReadAllText($keyFile))
        $registry=Get-Content -LiteralPath (Join-Path $ReceiverDirectory 'device-hashes.json') -Raw | ConvertFrom-Json -AsHashtable
        if (!(Test-KeyDigest $apiKey $registry[$id])) { throw 'device' }
        Send-Network $message.Network
        Write-Stage 'done'
        return
    }
    if ($op -eq 'bridge') {
        $key=ConvertTo-SecureString ([IO.File]::ReadAllText($keyFile))
        try {
            [void](Wait-Board $plan.Gateway)
            & (Join-Path $PSScriptRoot 'receive_lora.ps1') -Receiver $origin -DeviceId $id -Port $plan.Gateway.Port -DeviceKey $key -ParentProcessId $message.Parent
        } finally { $key.Dispose() }
        return
    }
    if ($op -in @('detect','common')) {
        $new=@(Get-Boards | Where-Object { $_.Identity -notin $message.Occupied })
        if (!$new.Count) { Send-Result @{Stage='none'};return }
        if ($new.Count -gt 1) { Send-Result @{Stage='many'};return }
        $board=$new[0]
        if ($op -eq 'common') {
            Invoke-CommonBoard $board
            Send-Result @{Stage='detected';Board=$board}
            return
        }
    }
    if (!$plan.Child.Common) {
        $cli=Get-Cli
        $arduinoData=if($env:ARDUINO_DIRECTORIES_DATA){$env:ARDUINO_DIRECTORIES_DATA}else{Join-Path $env:LOCALAPPDATA 'Arduino15'}
        $esp=(Get-ChildItem -Path (Join-Path $arduinoData 'packages/esp32/tools/esptool_py/*/esptool.exe') -File |
            Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName
        if (!$esp) { throw 'tool' }
        $workRoot=if ($cli -eq (Join-Path $repo 'logs/build/arduino-e220/arduino-cli.exe')) { Join-Path $repo 'logs/tmp' } else { $env:TEMP }
        $run=Join-Path $workRoot ('usb-'+[Guid]::NewGuid().ToString('N'))
        $stage=(New-Item -ItemType Directory -Path $run).FullName
        $toolTemp=(New-Item -ItemType Directory -Path (Join-Path $stage 'temp')).FullName
    }
    if ($op -eq 'detect') {
        if (Test-ExistingNode $board.Port) { Send-Result @{Stage='paired'};return }
        Read-Board $board
        if (Test-Path -LiteralPath (Join-Path $ReceiverDirectory "board-$($board.Fingerprint).id")) {
            Send-Result @{Stage='paired'};return
        }
        Send-Result @{Stage='detected';Board=$board}
        return
    }
    if ($op -eq 'legacyImage') {
        # Rebuild the old USB-provisioned family with the receiver's public
        # fields only. Never read credentials or generate an initial manifest.
        $header=Get-WifiBuildHeader $receiver
        $target=if ($plan.Chip -ceq 'C3') {'XIAO'} else {'S3'}
        $node=Build-Sketch 'soil_node' $target $header
        $app=[IO.File]::ReadAllBytes((Join-Path $node.Path 'soil_node.ino.bin'))
        $table=[IO.File]::ReadAllBytes((Join-Path $node.Path 'soil_node.ino.partitions.bin'))
        if ($app.Length -gt 0x140000 -or $app[0] -ne 0xe9 -or $table.Length -ne 3072) {throw 'image'}
        Send-Result @{Stage='image'; App=[Convert]::ToBase64String($app); Table=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($table))}
        return
    }
    if ($op -notin @('write','compile')) {throw 'operation'}
    $wifi=$plan.Transport -eq 'wifi'
    if ($wifi) {
        $network=$message.Network
        if ($network.Profile) {
            $network=Read-Network $network.Profile
            if ($network.Ssid -cne $message.Network.Expected) {throw 'profile'}
        }
        if (!(Test-WifiSettings $network)) {throw 'settings'}
    }
    if (!$plan.Child.Common) {
        if ($wifi) {
            $nodeHeader=Get-WifiBuildHeader $receiver
        } else {
            if ($op -eq 'compile') { $radio='a'*64 } else {
                [void](New-Item -ItemType Directory -Path $radioDir -Force)
                $radio=Get-RadioKey $radioDir $id
            }
            $nodeHeader=(Get-Content -LiteralPath (Join-Path $repo 'firmware/soil_node/config_lora.example.h') -Raw).Replace('soil-node-01',$id).Replace('REPLACE_WITH_64_RANDOM_HEX_DIGITS',$radio)
            $gatewayHeader=(Get-Content -LiteralPath (Join-Path $repo 'firmware/lora_gateway/config_local.example.h') -Raw).Replace('soil-node-01',$id).Replace('REPLACE_WITH_THE_CHILDS_64_HEX_DIGITS',$radio)
        }
        $nodeHeader += [Environment]::NewLine + '#define TANOKAMI_INITIAL_MANIFEST ' + (ConvertTo-CppString $plan.Manifest)
        Write-Stage 'building'
        $node=Build-Sketch 'soil_node' (Board-Name $plan.Child) $nodeHeader
        if (!$wifi) { $gateway=Build-Sketch 'lora_gateway' (Board-Name $plan.Gateway) $gatewayHeader }
        if ($op -eq 'compile') {Write-Stage 'compiled';return}
    } elseif (!$wifi -or $plan.Child.Chip -cnotin @('C3','S3') -or $op -ne 'write') { throw 'board' }
    if ($message.Key -cnotmatch '\A[a-f0-9]{64}\z') {throw 'key'}
    $apiKey=ConvertTo-SecureString $message.Key -AsPlainText -Force
    if ($plan.Child.Common) {
        $failure='changed'
        [void](Wait-Board $plan.Child)
        Invoke-CommonBoard $plan.Child
        $check=New-CommonRecord $receiver $network $apiKey $plan.Manifest
        [Array]::Clear($check,0,$check.Length)
    } else {
        if (!$wifi) {Write-Stage 'gateway';Write-Board $plan.Gateway $gateway}
        Write-Stage 'writing'
        Write-Board $plan.Child $node
    }
    Write-ProtectedFile $keyFile $apiKey
    Write-Stage 'bind'
    if ([Console]::ReadLine() -cne 'ok') {throw 'bind'}
    foreach ($item in @($plan.Child,$plan.Gateway)) {
        if ($item.Fingerprint) {[IO.File]::WriteAllText((Join-Path $ReceiverDirectory "board-$($item.Fingerprint).id"),$id)}
    }
    if ($wifi) { Send-Network $network }
    $succeeded=$true
} catch {
    # The receiver can close the pipe immediately after a terminal status.
    # Always finish cleaning the temporary build (including radio keys) first.
    if ($op -in @('detect','common')) {
        if ($_.Exception.Message -ceq 'paired') {Send-Result @{Stage='paired'}}
        else {Send-Result @{Stage='unknown'}}
        return
    }
} finally {
    if ($apiKey) {$apiKey.Dispose()}
    if ($stage -and (Test-Path -LiteralPath $stage -PathType Container)) {
        $item=Get-Item -LiteralPath $stage -Force
        if ($item.FullName -eq $run -and !$item.Attributes.HasFlag([IO.FileAttributes]::ReparsePoint)) {
            Remove-Item -LiteralPath $item.FullName -Recurse -Force
        }
    }
}
if (!$succeeded) {Write-Stage $failure;exit 1}
Write-Stage 'done'
