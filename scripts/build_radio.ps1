#Requires -Version 7.6
param([string]$Stage = ('logs/build/radio-'+[guid]::NewGuid().ToString('N')), [string]$ArduinoCli, [switch]$CompileOnly)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'setup_esp32.ps1') -Action Library -ArduinoCli $ArduinoCli
$cli=Get-Cli
$work=[IO.Path]::GetFullPath($Stage,$repo)
$env:TEMP=$env:TMP=$env:TMPDIR=$work
$mapping="-ffile-prefix-map=$env:ARDUINO_DIRECTORIES_DATA=arduino -ffile-prefix-map=$repo=tanokami"
foreach($role in 'child','gateway'){
    $sketch=if($role -eq 'child'){'soil_node'}else{'lora_gateway'}
    $src=Join-Path $work "$role/radio"
    New-Item -ItemType Directory -Force $src | Out-Null
    foreach($name in 'radio.ino','radio_usb.h'){
        Copy-Item -LiteralPath "$repo/firmware/radio_usb/$name" $src
    }
    Copy-Item -LiteralPath "$repo/firmware/radio_usb/$role.h" "$src/config_local.h"
    Copy-Item -LiteralPath "$repo/firmware/$sketch/$sketch.ino" "$src/application.h"
    if($role -eq 'child'){
        foreach($name in 'config.h','model_catalog.h','model_reader.cpp','model_reader.h','model_signals.h','sensor_pins.h','measurement_log.h'){
            Copy-Item -LiteralPath "$repo/firmware/soil_node/$name" $src
        }
    }
}
$jobs='child-c3','child-s3','gateway-c3','gateway-s3'
$ok=$jobs | ForEach-Object -Parallel {
    $role,$chip=$_.Split('-')
    $opts='FlashMode=dio,FlashSize=4M,EraseFlash=none'
    $fqbn=if($chip -eq 'c3'){"esp32:esp32:XIAO_ESP32C3:CDCOnBoot=default,$opts"}else{"esp32:esp32:esp32s3:CDCOnBoot=cdc,USBMode=hwcdc,PSRAM=disabled,$opts"}
    $define=if($role -eq 'gateway'){' -DRADIO_GATEWAY=1'}else{''}
    & $using:cli compile --build-property "compiler.c.extra_flags=$using:mapping" --build-property "compiler.cpp.extra_flags=$using:mapping$define" --fqbn $fqbn --libraries "$using:repo/firmware/libraries" --build-path "$using:work/$_" --jobs 3 "$using:work/$role/radio" *> "$using:work/$_.log"
    if(!$LASTEXITCODE){$_}
} -ThrottleLimit 2
if ($ok.Count -ne 4){throw "Check firmware logs in $work. Completed: $ok"}
if ($CompileOnly) { Write-Host "Compiled: $work"; return }
python "$repo/scripts/package_radio.py" "$work"
if($LASTEXITCODE){throw 'Radio packaging failed'}
