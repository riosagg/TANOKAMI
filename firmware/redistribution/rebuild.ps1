#Requires -Version 7.6
# Compile only. No serial connection, firmware upload or network setup.
param(
    [ValidateSet('c3-usb','s3-usb','c3-uart','s3-uart')][string]$Target='c3-usb',
    [string]$ArduinoCli='arduino-cli'
)
$ErrorActionPreference='Stop'
$chip,$link=$Target.Split('-')
$cdc=if($link -eq 'usb'){'cdc'}else{'default'}
$opts="CDCOnBoot=$cdc,FlashMode=dio,FlashSize=4M,EraseFlash=none"
if($chip -eq 's3'){$opts+=',USBMode=hwcdc,PSRAM=disabled'}
$data=if($env:ARDUINO_DIRECTORIES_DATA){$env:ARDUINO_DIRECTORIES_DATA}else{Join-Path $env:LOCALAPPDATA 'Arduino15'}
$core=Join-Path $data 'packages/esp32/hardware/esp32/3.3.13'
if(!(Test-Path "$core/platform.txt")){throw 'Install esp32:esp32@3.3.13 in an isolated Arduino CLI setup first.'}
$build=Join-Path $PSScriptRoot "out/$Target"
$mapping="-ffile-prefix-map=$data=arduino -ffile-prefix-map=$PSScriptRoot=tanokami"
& $ArduinoCli compile --clean --jobs 3 --fqbn "esp32:esp32:esp32$($chip):$opts" --libraries "$PSScriptRoot/libraries" --libraries "$PSScriptRoot/platform/libraries" --build-property "compiler.c.extra_flags=$mapping" --build-property "compiler.cpp.extra_flags=$mapping" --build-path $build "$PSScriptRoot/soil_node"
if($LASTEXITCODE){throw 'Compilation failed'}
$cache=Get-Content -LiteralPath "$build/libraries.cache" -Raw|ConvertFrom-Json
if(!($cache -contains "$core\cores\esp32")){throw 'Check that the selected Arduino core is 3.3.13'}
"Application: $build/soil_node.ino.bin"
