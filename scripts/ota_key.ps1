#Requires -Version 7.6
# Development only. Never include the signing key in a receiver, build directory or source kit.
param([switch]$Initialize,[switch]$ExportPublic,[string]$Directory=(Join-Path $env:LOCALAPPDATA 'TANOKAMI-ReleaseKeys'))
$ErrorActionPreference='Stop'
$path=Join-Path $Directory 'esp32-p256.dpapi'
$header=Join-Path $PSScriptRoot '../firmware/soil_node/ota_public_key.h'
$key=[Security.Cryptography.ECDsa]::Create([Security.Cryptography.ECCurve+NamedCurves]::nistP256)
try {
    if ($Initialize) {
        if ((Test-Path $path) -or (Test-Path $header)) { throw 'Existing OTA identity. Do not replace it.' }
        [void][IO.Directory]::CreateDirectory($Directory)
        $raw=$key.ExportPkcs8PrivateKey()
        $protected=[Security.Cryptography.ProtectedData]::Protect($raw,$null,'CurrentUser')
        $file=[IO.File]::Open($path,'CreateNew','Write','None')
        try {$file.Write($protected)} finally {$file.Dispose()}
        $pem=$key.ExportSubjectPublicKeyInfoPem().Replace([string][char]13,'')
        [IO.File]::WriteAllText($header,"#pragma once"+[char]10+'static const char otaPublicKey[] = R"OTA('+$pem+[char]10+')OTA";'+[char]10)
        return
    }
    $raw=[Security.Cryptography.ProtectedData]::Unprotect([IO.File]::ReadAllBytes($path),$null,'CurrentUser')
    $used=0
    $key.ImportPkcs8PrivateKey($raw,[ref]$used)
    if($ExportPublic) {
        if(Test-Path $header){throw 'Existing public key'}
        $pem=$key.ExportSubjectPublicKeyInfoPem().Replace([string][char]13,'')
        [IO.File]::WriteAllText($header,"#pragma once"+[char]10+'static const char otaPublicKey[] = R"OTA('+$pem+[char]10+')OTA";'+[char]10)
        return
    }
    if(![IO.File]::ReadAllText($header).Contains($key.ExportSubjectPublicKeyInfoPem().Replace([string][char]13,''))) {throw 'Wrong OTA identity'}
    # Only the release builder supplies digests over the canonical header and checked application.
    while ($null -ne ($digest=[Console]::ReadLine())) {
        if($digest -cnotmatch '^[a-f0-9]{64}$'){throw 'Invalid SHA256'}
        [Convert]::ToHexString($key.SignHash([Convert]::FromHexString($digest),[Security.Cryptography.DSASignatureFormat]::Rfc3279DerSequence)).ToLowerInvariant()
    }
} finally {
    if($raw){[Array]::Clear($raw)}
    $key.Dispose()
}
