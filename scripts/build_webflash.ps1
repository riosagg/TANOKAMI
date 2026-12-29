#Requires -Version 7.6
# Production input is a fresh public sketch, never an existing upload or private header.
param([string]$ArduinoCli, [switch]$CompileOnly, [switch]$SignOTA)
$ErrorActionPreference = 'Stop'
& (Join-Path $PSScriptRoot 'use_node24.ps1')
. (Join-Path $PSScriptRoot 'setup_esp32.ps1') -Action Library -ArduinoCli $ArduinoCli
$cli = Get-Cli
$stage = (New-Item -ItemType Directory -Path (Join-Path $repo "logs/build/webflash-$([guid]::NewGuid().ToString('N'))")).FullName
$src = (New-Item -ItemType Directory -Path "$stage/soil_node").FullName
foreach ($name in 'soil_node.ino','config.h','model_catalog.h','model_reader.cpp','model_reader.h','model_signals.h','measurement_log.h','usb_wifi_setup.h','sensor_pins.h','wifi_ota.h','ota_public_key.h') {
    $file=Get-Item -LiteralPath "$repo/firmware/soil_node/$name"
    if ($file.Attributes -band [IO.FileAttributes]::ReparsePoint) {throw 'Unexpected source link'}
    Copy-Item -LiteralPath $file.FullName -Destination $src
}
@"
#define TANOKAMI_TRANSPORT TANOKAMI_WIFI
#define TANOKAMI_USB_WIFI_SETUP 1
#define TANOKAMI_COMMON_WIFI 1
#define LED_PIN -1
#define TANOKAMI_WIFI_OTA 1
#define FIRMWARE_VERSION "0.8.4"
"@ | Set-Content "$src/config_local.h" -Encoding ascii
$portable=(New-Item -ItemType Directory -Path "$stage/portable/soil_node").FullName
Copy-Item "$src/*" -Destination $portable
@"
#define TANOKAMI_TRANSPORT TANOKAMI_WIFI
#define TANOKAMI_USB_WIFI_SETUP 1
#define TANOKAMI_WIFI_OTA 1
#define TANOKAMI_OTA_PORTABLE 1
#define FIRMWARE_VERSION "0.5.7"
"@ | Set-Content "$portable/config_local.h" -Encoding ascii
$prior = $env:TEMP,$env:TMP,$env:TMPDIR
try {
    $env:TEMP=$env:TMP=$env:TMPDIR=$stage
    $data=if($env:ARDUINO_DIRECTORIES_DATA){$env:ARDUINO_DIRECTORIES_DATA}else{Join-Path $env:LOCALAPPDATA 'Arduino15'}
    $mapping="-ffile-prefix-map=$data=arduino -ffile-prefix-map=$repo=tanokami"
    # DIO, no PSRAM. Use UART0 only on a board with an external USB bridge.
    $targets='c3-usb','s3-usb','c3-uart','s3-uart','c3-legacy','s3-legacy'
    $results=$targets | ForEach-Object -ThrottleLimit 2 -Parallel {
        $name=$_
        $chip,$link=$name.Split('-')
        $cdc=if ($link -eq 'usb') {'cdc'} else {'default'}
        $opts="CDCOnBoot=$cdc,FlashMode=dio,FlashSize=4M,EraseFlash=none"
        if ($chip -eq 's3') { $opts+=',USBMode=hwcdc,PSRAM=disabled' }
        $fqbn="esp32:esp32:esp32$($chip):$opts"
        $source=$using:src
        if($link -eq 'legacy'){
            $source=$using:portable
            $fqbn=if($chip -eq 'c3'){'esp32:esp32:XIAO_ESP32C3:EraseFlash=none'}else{'esp32:esp32:esp32s3:CDCOnBoot=cdc,EraseFlash=none'}
        }
        $path=Join-Path $using:stage $name
        & $using:cli compile --build-property "compiler.c.extra_flags=$using:mapping" --build-property "compiler.cpp.extra_flags=$using:mapping" --fqbn $fqbn --libraries "$using:repo/firmware/libraries" --build-path $path --jobs 3 $source | Out-Host
        if (!$LASTEXITCODE) { $name }
    }
    if ($results.Count -ne $targets.Count) {throw "Common firmware failed. Completed: $results"}
    $tool=(Get-ChildItem "$data/packages/esp32/tools/esptool_py/*/esptool.exe" -File | Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName
    $gen=(Get-ChildItem "$data/packages/esp32/hardware/esp32/*/tools/gen_esp32part.exe" -File | Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName
    foreach ($mb in 8,16) {
        $end=$mb*1MB-0x10000
        $csv=(Get-Content "$stage/c3-usb/partitions.csv" -Raw).Replace('0x160000',('0x{0:X}' -f ($end-0x290000))).Replace('0x3F0000',('0x{0:X}' -f $end))
        Set-Content "$stage/$mb.csv" $csv -Encoding ascii
        & $gen -q "$stage/$mb.csv" "$stage/$mb.partitions.bin"
        if ($LASTEXITCODE) {throw 'partition table'}
        foreach ($chip in 'c3','s3') {
            if ($chip -eq 'c3' -and $mb -eq 16) {continue}
            & $tool --chip "esp32$chip" merge-bin -o "$stage/$chip-$mb.boot.bin" --flash-size "$($mb)MB" 0x0 "$stage/$chip-usb/soil_node.ino.bootloader.bin"
            if ($LASTEXITCODE) {throw 'bootloader'}
        }
    }
} finally { $env:TEMP,$env:TMP,$env:TMPDIR=$prior }
if ($CompileOnly) { Write-Host "Compiled: $stage"; return }
node "$repo/webflash/build.mjs" $stage
if ($LASTEXITCODE) {throw 'Web installer build failed'}

if ($SignOTA) {
    python "$repo/scripts/package_ota.py" $stage
    if ($LASTEXITCODE) {throw 'OTA signing failed'}
}

# Only these public files belong at the site root.
$pages=Join-Path $repo 'dist/xiao-pages'
$archive=Join-Path $repo 'dist/xiao-pages.zip'
$publicFiles=foreach ($name in '_headers','index.html','install.css','install.js','usb-ports.js','xiao-wifi.js','xiao-licenses.txt','firmware-notices.txt','firmware-source.zip') {
    $asset=Get-Item -LiteralPath (Join-Path $pages $name)
    if ($asset.Attributes -band [IO.FileAttributes]::ReparsePoint) {throw 'Unexpected Pages link'}
    $asset.FullName
}
Compress-Archive -LiteralPath $publicFiles -DestinationPath $archive -Force
$hash=(Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
Set-Content -LiteralPath (Join-Path $repo 'dist/xiao-pages.sha256') -Value "$hash  xiao-pages.zip" -Encoding ascii
