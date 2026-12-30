#Requires -Version 7.6
[CmdletBinding()]
param(
    [string]$Package='dist/installer-payload/tanokami-windows-amd64.zip',
    [string]$SigningThumbprint,
    [string]$PreviousSetup,
    [string]$TimestampServer,
    [ValidateRange(2,2147483647)][int]$BuildNumber=2,
    [switch]$SimulateNext,
    [switch]$FieldTest,
    [switch]$Smoke
)
$ErrorActionPreference='Stop'
if($FieldTest -and ($Smoke -or $PreviousSetup -or $SimulateNext -or $SigningThumbprint -or $TimestampServer)){
    throw 'FieldTest is for a private fresh install only. Do not mix with release or smoke options.'
}
if($SimulateNext -and (!$Smoke -or $PreviousSetup)){throw 'Use -SimulateNext only with -Smoke and no -PreviousSetup.'}
if(!$Smoke -and !$FieldTest){
    if($SigningThumbprint -notmatch '^[a-fA-F0-9]{40}$' -or $TimestampServer -notmatch '^https?://'){
        throw '配布には -SigningThumbprint と -TimestampServer が必要です。動作確認には -Smoke を使用してください。'
    }
    $cert=Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Where-Object {$_.Thumbprint -eq $SigningThumbprint -and $_.HasPrivateKey}
    if(!$cert){throw 'コード署名証明書が見つかりません。'}
}
function Set-ReleaseSignature([string]$Path){
    if($Smoke -or $FieldTest){return}
    $sig=Set-AuthenticodeSignature -LiteralPath $Path -Certificate $cert -HashAlgorithm SHA256 -TimestampServer $TimestampServer
    $checked=Get-AuthenticodeSignature -LiteralPath $Path
    if($sig.Status -ne 'Valid' -or $checked.Status -ne 'Valid' -or !$checked.TimeStamperCertificate -or $checked.SignerCertificate.Thumbprint -ne $SigningThumbprint){
        throw 'コード署名を確認できません。'
    }
}
if ($Smoke) { & (Join-Path $PSScriptRoot 'use_node24.ps1') }
Set-Location (Split-Path -Parent $PSScriptRoot)
$zip=(Get-Item -LiteralPath $Package).FullName
$sumPath=Join-Path (Split-Path -Parent $zip) 'SHA256SUMS.txt'
$hash=(Get-FileHash -LiteralPath $zip).Hash
if ([IO.Path]::GetFileName($zip) -cne 'tanokami-windows-amd64.zip' -or
    !(Select-String -LiteralPath $sumPath -Pattern "^$hash\s+tanokami-windows-amd64\.zip$" -Quiet)) { throw 'Windows package mismatch' }
$framework=Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319'
. (Join-Path $PSScriptRoot 'receiver_assets.ps1')
$usbInputs = & python -B scripts/package_release.py --windows-usb-inputs
if ($LASTEXITCODE -ne 0 -or !$usbInputs) { throw 'Cannot read Windows USB package inputs.' }
$inputs = @(
    Get-Item -LiteralPath $usbInputs
    Get-Item -LiteralPath 'go/internal/config/agriculture.json','go/internal/config/sensor_models.json'

    foreach ($asset in Get-TanokamiReceiverAssets) {
        Get-Item -LiteralPath (Join-Path 'mockup' $asset)
    }
    Get-ChildItem -LiteralPath 'go/cmd','go/internal' -File -Recurse -Filter '*.go' |
        Where-Object { $_.Name -notlike '*_test.go' }
    Get-Item -LiteralPath 'go/go.mod','go/go.sum','scripts/receiver_assets.ps1',
        'scripts/Windows-Admin.cmd','scripts/Windows-Admin.ps1',
        'scripts/service/windows/install-service.ps1','scripts/service/windows/uninstall-service.ps1',
        'WINDOWS_SETUP.md','LICENSE','scripts/package_release.py','scripts/build_release.ps1'
)
$modified = $inputs | Sort-Object LastWriteTimeUtc -Descending | Select-Object -First 1
if((Get-Item $zip).LastWriteTimeUtc -lt $modified.LastWriteTimeUtc){
    throw 'Rebuild the receiver with scripts/build_release.ps1 -OutDir dist/installer-payload first.'
}
$src=Join-Path $PSScriptRoot 'windows-setup'
$priorNumber=[int](((Get-Content -LiteralPath "$src\previous.txt" -First 1) -split '\|')[0])
if($BuildNumber -le $priorNumber){throw 'BuildNumber must be greater than the previous build.'}
$out=if($Smoke){'logs/tmp/setup-test-'+[guid]::NewGuid().ToString('N')}
    elseif($FieldTest){'logs/tmp/field-build-'+[guid]::NewGuid().ToString('N')}
    else{'dist/windows-setup'}
$dest=(New-Item -ItemType Directory -Path $out -Force).FullName
$exe=Join-Path $dest 'TANOKAMI-Setup-x64.exe'
$remove=Join-Path $dest $(if($Smoke){'fixture-uninstall.exe'}else{'TANOKAMI-Uninstall-x64.exe'})
$rootIcon=(Get-Item -LiteralPath 'mockup/favicon.ico').FullName
$opts=@('/nologo','/platform:x64','/optimize+','/codepage:65001',
    "/win32icon:$rootIcon","/resource:$rootIcon,brand.ico",
    "/resource:$src\Setup.xaml,Setup.xaml","/resource:$src\prepare.ps1,prepare.ps1","/win32manifest:$src\app.manifest",
    '/r:System.IO.Compression.dll','/r:System.Web.Extensions.dll','/r:System.Security.dll','/r:System.Xaml.dll',
    "/r:$framework\WPF\WindowsBase.dll","/r:$framework\WPF\PresentationCore.dll","/r:$framework\WPF\PresentationFramework.dll")
$sources=@("$src\Copy.cs","$src\Setup.cs","$src\Install.cs","$src\Receiver.cs","$src\Uninstall.cs","$src\Update.cs")
$work=(New-Item -ItemType Directory -Path ("logs/tmp/sign-"+[guid]::NewGuid().ToString('N'))).FullName
if(!$Smoke -and !$FieldTest){
    # Sign the actual receiver before hashing and embedding it. Keep the input ZIP immutable.
    $signed=Join-Path $work 'receiver.zip'
    Copy-Item -LiteralPath $zip -Destination $signed
    $archive=[IO.Compression.ZipFile]::Open($signed,'Update')
    try{
        $entry=$archive.GetEntry('tanokami.exe')
        $binary=Join-Path $work 'tanokami.exe'
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry,$binary)
        Set-ReleaseSignature $binary
        $entry.Delete()
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive,$binary,'tanokami.exe')
    }finally{$archive.Dispose()}
    $zip=$signed
}
$identity=Join-Path $work 'build.txt'
[IO.File]::WriteAllText($identity,"$BuildNumber|$SigningThumbprint")
$opts+="/resource:$identity,build.txt","/resource:$src\previous.txt,previous.txt"
# Keep the removal tool independent of the receiver ZIP. Only matching package files are disposable.
$manifest=Join-Path (New-Item -ItemType Directory -Path logs/tmp -Force).FullName ("payload-"+[guid]::NewGuid().ToString('N')+".txt")
$payload=[IO.Compression.ZipFile]::OpenRead($zip)
try{
    $files=foreach($entry in $payload.Entries){
        if ($entry.FullName -match '(^/|\\|:|\||[\r\n]|(^|/)\.\.?(/|$))') {throw 'Unexpected package path'}
        $stream=$entry.Open()
        try{(Get-FileHash -InputStream $stream -Algorithm SHA256).Hash+'|'+$entry.FullName}
        finally{$stream.Dispose()}
    }
    [IO.File]::WriteAllLines($manifest,[string[]]$files)
}finally{$payload.Dispose()}
$opts+="/resource:$manifest,payload.txt"
& "$framework\csc.exe" @opts /target:winexe /define:UNINSTALL "/out:$remove" @sources
if($LASTEXITCODE){throw 'Uninstaller compilation failed'}
Set-ReleaseSignature $remove
$opts+="/out:$exe","/resource:$zip,receiver.zip","/resource:$remove,uninstall.exe"
if($Smoke) {
    $opts+='/target:exe','/define:SETUP_TEST',"$PWD\tests\windows_setup\Smoke.cs"
} elseif($FieldTest) {
    $opts+='/target:winexe','/define:FIELD_TEST'
} else { $opts+='/target:winexe' }
& "$framework\csc.exe" @opts @sources
if($LASTEXITCODE){throw 'C# compilation failed'}
Set-ReleaseSignature $exe
if($FieldTest){
    # Never create a release ZIP, a standalone remover or a new update baseline in dist.
    & python -B scripts/package_field_test.py $exe $zip $BuildNumber
    if($LASTEXITCODE){throw 'Private test kit verification failed'}
    return
}
if($Smoke){
    if($SimulateNext){
        # Test a second upgrade without changing the pinned source or the release bundle.
        $PreviousSetup=Join-Path $work 'fixture-previous.exe'
        Copy-Item -LiteralPath $exe -Destination $PreviousSetup
        $previous=Join-Path $work 'fixture-previous.txt'
        $rows=@("$BuildNumber|$((Get-FileHash $PreviousSetup).Hash)|$((Get-FileHash $remove).Hash)")+$files
        [IO.File]::WriteAllLines($previous,[string[]]$rows)
        [IO.File]::WriteAllText($identity,"$($BuildNumber+1)|")
        $opts=@($opts | Where-Object {$_ -ne "/resource:$src\previous.txt,previous.txt"}) + "/resource:$previous,previous.txt"
        & "$framework\csc.exe" @opts @sources
        if($LASTEXITCODE){throw 'Next-build fixture compilation failed'}
    }
    if($PreviousSetup){ & $exe $dest (Get-Item -LiteralPath $PreviousSetup).FullName }
    else{ & $exe $dest }
    if($LASTEXITCODE){throw 'Installer smoke failed'}
}else{
    # Use the exact copies included in the installer. Never archive the whole output directory.
    $documents='はじめに.txt','LICENSE','THIRD_PARTY_NOTICES.txt','firmware-notices.txt','firmware-source.zip','radio-source.zip'
    $payload=[IO.Compression.ZipFile]::OpenRead($zip)
    try{
        foreach($name in $documents){
            $entry=$payload.GetEntry($name)
            if(!$entry -or !$entry.Length){throw "Missing installer documentation: $name"}
            [IO.Compression.ZipFileExtensions]::ExtractToFile($entry,(Join-Path $dest $name),$true)
        }
    }finally{$payload.Dispose()}
    function Get-DistributionChecksum([string]$FilePath){
        (Get-FileHash -LiteralPath $FilePath).Hash.ToLowerInvariant()+'  '+[IO.Path]::GetFileName($FilePath)
    }
    $names=@([IO.Path]::GetFileName($exe),[IO.Path]::GetFileName($remove))+$documents
    $lines=foreach($name in $names){Get-DistributionChecksum (Join-Path $dest $name)}
    [IO.File]::WriteAllLines((Join-Path $dest 'SHA256SUMS.txt'),[string[]]$lines)
    $bundle=Join-Path (Split-Path -Parent $dest) 'TANOKAMI-Setup-x64-beta.zip'
    $temp=$bundle+'.'+[guid]::NewGuid().ToString('N')
    $archive=[IO.Compression.ZipFile]::Open($temp,'Create',[Text.Encoding]::UTF8)
    try{
        foreach($name in $names+'SHA256SUMS.txt'){
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive,(Join-Path $dest $name),$name)
        }
    }finally{$archive.Dispose()}
    [IO.File]::Move($temp,$bundle,$true)
    $line=Get-DistributionChecksum $bundle
    $previous=@("$BuildNumber|$((Get-FileHash $exe).Hash)|$((Get-FileHash $remove).Hash)")+$files
    [IO.File]::WriteAllLines((Join-Path $dest 'candidate-previous.txt'),[string[]]$previous)
    [IO.File]::WriteAllText($bundle+'.sha256',$line+[Environment]::NewLine)
    $line
}
"Output: $dest"
