#Requires -Version 7.6
# Disposable localhost receiver only. Simulate the board, not the pairing protocol.
$ErrorActionPreference='Stop'
$root=(Get-Location).Path
if($root -notmatch 'setup-test-[a-f0-9]{32}\\Receiver$'){throw 'not a fixture'}
$body=[Console]::ReadLine()|ConvertFrom-Json
if($body.Action -eq 'common'){
    @{Stage='detected';Board=@{Identity='sim';Common=$true;Chip='C3';Profile='C3-usb-4';Protocol='BOARD';Firmware='0.8.3';Fingerprint='B'*64}}|ConvertTo-Json -Compress
    exit
}
$stateFile=Join-Path $root 'simulated-node.dpapi'
if($body.Action -eq 'restart'){
    $node=ConvertFrom-SecureString (ConvertTo-SecureString ([IO.File]::ReadAllText($stateFile))) -AsPlainText | ConvertFrom-Json
    $node.Payload.soil_moisture_pct=24.7
}else{
    if($body.Action -ne 'write' -or !$body.Plan.Child.Common -or $body.Plan.Parts.PSObject.Properties.Name.Count -ne 7){throw 'unexpected plan'}
    [Console]::WriteLine('bind')
    if([Console]::ReadLine() -ne 'ok'){throw 'not bound'}
    $payload=@{device_id=$body.Plan.ID; model_config=$body.Plan.Manifest; firmware_version='0.8.3';sensor_ok=$true;
     soil_temperature_c=22.5; soil_moisture_pct=23.4; soil_ec_us_cm=550;soil_ph=6.1;
     nitrogen_est_mg_kg=0;phosphorus_est_mg_kg=53;potassium_est_mg_kg=133}
    $node=@{Payload=$payload;Key=$body.Key}
    $protected=($node | ConvertTo-Json -Compress) | ConvertTo-SecureString -AsPlainText -Force | ConvertFrom-SecureString
    [IO.File]::WriteAllText($stateFile,$protected)
    [Console]::WriteLine('connecting')
}
Add-Type -TypeDefinition @'
using System;
using System.Net.Http;
using System.Security.Cryptography.X509Certificates;
public static class FixtureTls {
 public static void Pin(HttpClientHandler handler, X509Certificate2 leaf) {
    handler.ServerCertificateCustomValidationCallback=(msg,cert,chain,err)=>cert!=null && leaf.Thumbprint==cert.Thumbprint;
 }
}
'@ -ReferencedAssemblies 'System.Net.Http','System.Security.Cryptography','System.Net.Security','System.Net.Primitives'
$client=$null
try{
    $handler=[Net.Http.HttpClientHandler]::new()
    $handler.UseProxy=$false
    $handler.AllowAutoRedirect=$false
    [FixtureTls]::Pin($handler,[Security.Cryptography.X509Certificates.X509Certificate2]::new((Join-Path $root 'tls/server.cer')))
    $client=[Net.Http.HttpClient]::new($handler)
    $client.DefaultRequestHeaders.Add('X-Api-Key',[string]$node.Key)
    $data=[Net.Http.StringContent]::new(($node.Payload|ConvertTo-Json -Compress),[Text.Encoding]::UTF8,'application/json')
    $result=$client.PostAsync('https://127.0.0.1:18169/api/v1/readings',$data).GetAwaiter().GetResult()
    if(!$result.IsSuccessStatusCode){[IO.File]::WriteAllText((Join-Path $root 'test-status.txt'),[string]$result.StatusCode);throw 'reading not accepted'}
    if($body.Action -eq 'restart'){
        # A reconnect can deliver current data before a queued batch. Simulate a lost acknowledgement too.
        $now=[datetimeoffset]::UtcNow
        $rows=foreach($i in 1,2){
            @{schema_version=2;device_id=$node.Payload.device_id;boot_id='offline';sequence=$i
              timestamp=$now.AddMinutes(-15+5*$i).ToString('o');soil_moisture_pct=21.1+$i;sensor_ok=$true}
        }
        $batch=@{readings=$rows}|ConvertTo-Json -Depth 5 -Compress
        foreach($attempt in 1,2){
            $data=[Net.Http.StringContent]::new($batch,[Text.Encoding]::UTF8,'application/json')
            $replay=$client.PostAsync('https://127.0.0.1:18169/api/v1/readings',$data).GetAwaiter().GetResult()
            if(!$replay.IsSuccessStatusCode -or $replay.Headers.GetValues('X-Tanokami-Replay') -notcontains 'stored'){throw 'replay not accepted'}
        }
    }
}finally{if($client){$client.Dispose()}}
[Console]::WriteLine('done')
