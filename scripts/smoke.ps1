#Requires -Version 7.6
# TANOKAMI 農業IoT — 疎通確認（スモークテスト）
#
# 使い方:
#   pwsh -File scripts/smoke.ps1                       # 既定 http://127.0.0.1:8000
#   pwsh -File scripts/smoke.ps1 -BaseUrl http://127.0.0.1:8010
#   $env:TANOKAMI_BASE_URL = 'http://127.0.0.1:8010'; pwsh -File scripts/smoke.ps1
#
# 1行ずつ OK / NG を表示し、1つでも失敗したら exit 1。

[CmdletBinding()]
param(
    [string]$BaseUrl = "",
    [string]$DeviceId = "soil-node-01",
    [int]$TimeoutSec = 15
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($BaseUrl)) {
    if ($env:TANOKAMI_BASE_URL) { $BaseUrl = $env:TANOKAMI_BASE_URL } else { $BaseUrl = "http://127.0.0.1:8000" }
}
$BaseUrl = $BaseUrl.TrimEnd("/")

$script:failures = 0

function Report {
    param([string]$Name, [bool]$Ok, [string]$Detail)
    if ($Ok) {
        Write-Host ("  OK  {0,-22} {1}" -f $Name, $Detail) -ForegroundColor Green
    } else {
        Write-Host ("  NG  {0,-22} {1}" -f $Name, $Detail) -ForegroundColor Red
        $script:failures += 1
    }
}

function Invoke-Api {
    param(
        [string]$Method = "GET",
        [string]$Path,
        $Body = $null
    )
    $uri = "$BaseUrl$Path"
    $params = @{
        Uri                = $uri
        Method             = $Method
        TimeoutSec         = $TimeoutSec
        UseBasicParsing    = $true
        SkipHttpErrorCheck = $true
    }
    if ($null -ne $Body) {
        $params.ContentType = "application/json; charset=utf-8"
        $params.Body = ([System.Text.Encoding]::UTF8.GetBytes(($Body | ConvertTo-Json -Depth 8 -Compress)))
    }
    $resp = Invoke-WebRequest @params
    $text = ""
    if ($resp.Content -is [byte[]]) {
        $text = [System.Text.Encoding]::UTF8.GetString($resp.Content)
    } else {
        $text = [string]$resp.Content
    }
    return [pscustomobject]@{
        Status  = [int]$resp.StatusCode
        Text    = $text
        Headers = $resp.Headers
    }
}

Write-Host "[smoke] TANOKAMI 疎通確認: $BaseUrl"
Write-Host "[smoke] 注: このスクリプトは 1 件だけ計測値を POST します（書き込み先はサーバ側の DB）"
Write-Host ""

# 1. health ---------------------------------------------------------------
$health = $null
try {
    $r = Invoke-Api -Path "/api/v1/health"
    $health = $r.Text | ConvertFrom-Json
    Report "health" ($r.Status -eq 200 -and $health.ok -eq $true) "status=$($r.Status) devices=$($health.devices) readings=$($health.readings) v=$($health.version)"
    Write-Host "      db: $($health.db)" -ForegroundColor DarkGray
    if ($env:TANOKAMI_DB -and ([string]$health.db) -ne $env:TANOKAMI_DB) {
        Write-Host "      注意: TANOKAMI_DB=$env:TANOKAMI_DB とサーバの DB が違います（smoke はサーバ側 DB に書きます）" -ForegroundColor Yellow
    }
} catch {
    $msg = $_.Exception.Message
    Report "health" $false "接続失敗: $msg  (サーバ未起動なら scripts/run_dev.ps1)"
    Write-Host ""
    Write-Host "[smoke] サーバに到達できないため中断します。" -ForegroundColor Red
    exit 1
}

# 2. 1件POST --------------------------------------------------------------
$now = (Get-Date).ToString("yyyy-MM-ddTHH:mm:sszzz")
$bootId = "smoke-" + (Get-Date).ToString("HHmmss")
$payload = [ordered]@{
    schema_version      = 1
    device_id           = $DeviceId
    site_id             = "field-01"
    sensor_id           = "soil-rs485-01"
    boot_id             = $bootId
    sequence            = 1
    timestamp           = $now
    soil_temperature_c  = 18.6
    soil_moisture_pct   = 32.5
    soil_ec_us_cm       = 850
    soil_ph             = 6.4
    nitrogen_est_mg_kg  = 85
    phosphorus_est_mg_kg = 42
    potassium_est_mg_kg = 110
    salt_est_raw        = $null
    sensor_ok           = $true
    wifi_rssi_dbm       = -62
    battery_pct         = 82
    firmware_version    = "0.1.0"
    errors              = @()
}
try {
    $r = Invoke-Api -Method "POST" -Path "/api/v1/readings" -Body $payload
    $posted = $r.Text | ConvertFrom-Json
    $savedId = $null
    $quality = $null
    if ($posted.saved -and $posted.saved.Count -gt 0) {
        $savedId = $posted.saved[0].id
        $quality = $posted.saved[0].quality
    }
    $ok = ($r.Status -eq 200) -and ($posted.ok -eq $true) -and ($posted.accepted -ge 1) -and ($null -ne $savedId)
    Report "POST /readings" $ok "status=$($r.Status) accepted=$($posted.accepted) duplicate=$($posted.duplicate) id=$savedId ph=$($quality.soil_ph)"
} catch {
    Report "POST /readings" $false $_.Exception.Message
}

# 3. nodes ----------------------------------------------------------------
try {
    $r = Invoke-Api -Path "/api/v1/nodes"
    $nodes = ($r.Text | ConvertFrom-Json)
    $count = @($nodes.nodes).Count
    $first = $null
    if ($count -gt 0) { $first = $nodes.nodes[0] }
    $hasValues = $null -ne $first -and $null -ne $first.values
    Report "GET /nodes" ($r.Status -eq 200 -and $count -ge 1 -and $hasValues) "status=$($r.Status) nodes=$count first=$($first.display_id) status=$($first.status)"
} catch {
    Report "GET /nodes" $false $_.Exception.Message
}

# 4. history --------------------------------------------------------------
try {
    $r = Invoke-Api -Path "/api/v1/history?hours=24&interval=60"
    $hist = $r.Text | ConvertFrom-Json
    $points = @($hist.points)
    $hasTs = $points.Count -gt 0 -and $null -ne $points[0].ts
    Report "GET /history" ($r.Status -eq 200 -and $points.Count -ge 1 -and $hasTs) "status=$($r.Status) points=$($points.Count) interval=$($hist.interval_minutes)min"
} catch {
    Report "GET /history" $false $_.Exception.Message
}

# 5. history.csv ----------------------------------------------------------
try {
    $r = Invoke-Api -Path "/api/v1/history.csv?hours=24"
    $isCsv = $r.Text.StartsWith("`u{FEFF}ts,device_id")
    $lineCount = ($r.Text -split "`n").Count
    Report "GET /history.csv" ($r.Status -eq 200 -and $isCsv) "status=$($r.Status) lines=$lineCount bom=$isCsv"
} catch {
    Report "GET /history.csv" $false $_.Exception.Message
}

# 6. alerts ---------------------------------------------------------------
try {
    $r = Invoke-Api -Path "/api/v1/alerts?state=open&limit=200"
    $alerts = $r.Text | ConvertFrom-Json
    $count = @($alerts.alerts).Count
    Report "GET /alerts" ($r.Status -eq 200 -and $null -ne $alerts.alerts) "status=$($r.Status) open=$count"
} catch {
    Report "GET /alerts" $false $_.Exception.Message
}

# 7. data.js --------------------------------------------------------------
try {
    $r = Invoke-Api -Path "/api/v1/data.js"
    $hasData = $r.Text.Contains("window.TANOKAMI_DATA")
    $hasLive = $r.Text.Contains("window.TANOKAMI_LIVE = true")
    $ctype = [string]$r.Headers["Content-Type"]
    Report "GET /data.js" ($r.Status -eq 200 -and $hasData -and $hasLive) "status=$($r.Status) type=$ctype live=$hasLive"
} catch {
    Report "GET /data.js" $false $_.Exception.Message
}

# 8. 静的配信 --------------------------------------------------------------
try {
    $r = Invoke-Api -Path "/index.html"
    $ctype = [string]$r.Headers["Content-Type"]
    $isHtml = $ctype -like "*text/html*"
    Report "GET /index.html" ($r.Status -eq 200 -and $isHtml) "status=$($r.Status) type=$ctype bytes=$($r.Text.Length)"
} catch {
    Report "GET /index.html" $false $_.Exception.Message
}

# --- 集計 ------------------------------------------------------------------
Write-Host ""
if ($script:failures -gt 0) {
    Write-Host "[smoke] 失敗 $($script:failures) 件。ログを確認してください。" -ForegroundColor Red
    exit 1
}
Write-Host "[smoke] すべて成功 (8/8)。" -ForegroundColor Green
exit 0
