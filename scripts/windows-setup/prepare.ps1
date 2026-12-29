#Requires -Version 7.6
# Run once as the installing user in a new, access-restricted staging directory.
[CmdletBinding()]
param([Parameter(Mandatory)][ipaddress]$Address)
$ErrorActionPreference='Stop'
if ($Address.AddressFamily -ne 'InterNetwork') { throw 'IPv4 required' }
$tls=Join-Path $PSScriptRoot 'tls'
[void](New-Item -Path $tls -ItemType Directory)
$start=[DateTimeOffset]::UtcNow.AddMinutes(-15)
$authority=[Security.Cryptography.RSA]::Create(2048)
$leaf=[Security.Cryptography.RSA]::Create(2048)
function New-Request([string]$Name,[Security.Cryptography.RSA]$Key,[bool]$Issuer) {
    $request=[Security.Cryptography.X509Certificates.CertificateRequest]::new(
        "CN=$Name",$Key,[Security.Cryptography.HashAlgorithmName]::SHA256,
        [Security.Cryptography.RSASignaturePadding]::Pkcs1)
    $ext=$request.CertificateExtensions
    $ext.Add([Security.Cryptography.X509Certificates.X509BasicConstraintsExtension]::new($Issuer,$Issuer,0,$true))
    $usage=if($Issuer){'KeyCertSign, CrlSign'}else{'DigitalSignature, KeyEncipherment'}
    $ext.Add([Security.Cryptography.X509Certificates.X509KeyUsageExtension]::new($usage,$true))
    $ext.Add([Security.Cryptography.X509Certificates.X509SubjectKeyIdentifierExtension]::new($request.PublicKey,$false))
    return $request
}
function Write-Certificate([string]$Name,$Certificate) {
    $pem=[Security.Cryptography.PemEncoding]::WriteString('CERTIFICATE',$Certificate.RawData)
    [IO.File]::WriteAllText((Join-Path $tls $Name),$pem+[char]10)
}
try {
    $uid=[guid]::NewGuid().ToString('N').Substring(0,12)
    $ca=(New-Request "TANOKAMI Local $uid" $authority $true).CreateSelfSigned($start,$start.AddYears(6))
    $req=New-Request "TANOKAMI Receiver" $leaf $false
    $names=[Security.Cryptography.X509Certificates.SubjectAlternativeNameBuilder]::new()
    $names.AddIpAddress($Address)
    $req.CertificateExtensions.Add($names.Build())
    $eku=[Security.Cryptography.OidCollection]::new()
    [void]$eku.Add([Security.Cryptography.Oid]::new('1.3.6.1.5.5.7.3.1'))
    $req.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509EnhancedKeyUsageExtension]::new($eku,$false))
    $cert=$req.Create($ca,$start,$start.AddYears(5),[guid]::NewGuid().ToByteArray())
    Write-Certificate 'receiver-ca.pem' $ca
    Write-Certificate 'receiver.pem' $cert
    [IO.File]::WriteAllText((Join-Path $tls 'receiver.key'),$leaf.ExportPkcs8PrivateKeyPem())
    [IO.File]::WriteAllBytes((Join-Path $tls 'authority.cer'),$ca.RawData)
    [IO.File]::WriteAllBytes((Join-Path $tls 'server.cer'),$cert.RawData)
    # Never persist the signing key. Only the public CA is shared with the node.
} finally {
    if($cert){$cert.Dispose()}
    if($ca){$ca.Dispose()}
    $authority.Dispose()
    $leaf.Dispose()
}
