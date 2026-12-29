#Requires -Version 7.6
# 配布用ビルド（6ターゲット・zip・SHA256）
#
# 使い方:
#   pwsh -File scripts/build_release.ps1
#   pwsh -File scripts/build_release.ps1 -Version 1.1.0 -SkipTests
#
# やること:
#   1) mockup/ を go/internal/web/static/ へコピー（//go:embed で埋め込むため）
#   2) 6ターゲットをビルド（-trimpath -ldflags="-s -w" でサイズ削減）
#   3) README.txt・サービス定義と Windows 用の USB セットアップを同梱して zip 化
#   4) SHA256 を記録
#
# **OS 別コードは書かない**（PLATFORM_SURVEY.md の方針）。
# サービス定義は配布物として同梱するだけ。

[CmdletBinding()]
param(
    [string]$Version = "",
    [string]$OutDir = "dist",
    [switch]$SkipTests
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# --- バージョンを config.go から読む ---
if (-not $Version) {
    $configGo = Get-Content "go/internal/config/config.go" -Raw
    if ($configGo -match 'AppVersion = "([^"]+)"') {
        $Version = $Matches[1]
    } else {
        $Version = "0.0.0"
    }
}
Write-Host "[build] バージョン: $Version"

# --- Go の場所を解決 ---
$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $go) {
    foreach ($candidate in @("C:\Program Files\Go\bin\go.exe", "$env:LOCALAPPDATA\Programs\Go\bin\go.exe")) {
        if (Test-Path $candidate) { $go = $candidate; break }
    }
}
if (-not $go) {
    Write-Error "go が見つかりません。Go をインストールするか PATH に追加してください。"
}
$goBin = Split-Path -Parent $go

# --- ビルドキャッシュをワークスペース内へ（権限エラー回避） ---
if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path $root "logs\gocache" }
if (-not $env:GOPATH) { $env:GOPATH = Join-Path $root "logs\gopath" }
$env:Path = "$goBin;$env:Path"

# --- 1) mockup を static へコピー ---
if (!(Test-Path -LiteralPath 'mockup/xiao-wifi.js') -or !(Test-Path -LiteralPath 'mockup/xiao-licenses.txt') -or
    !(Test-Path -LiteralPath 'mockup/firmware-source.zip') -or !(Test-Path -LiteralPath 'mockup/firmware-notices.txt')) {
    throw 'Node.js 24 LTSで npm.cmd ci --prefix webflash --ignore-scripts と pwsh -NoProfile -File scripts/build_webflash.ps1 を実行してください。'
}
$staticDir = "go/internal/web/static"
Write-Host "[build] mockup/ を $staticDir へコピーします"
. (Join-Path $PSScriptRoot 'receiver_assets.ps1')
$assets = Get-TanokamiReceiverAssets
New-Item -ItemType Directory -Force -Path $staticDir | Out-Null
$unexpected = Get-ChildItem -LiteralPath $staticDir -Force | Where-Object {
    ($_.Name -ne '.gitkeep' -and $_.Name -notin $assets) -or
    ($_.Attributes -band [IO.FileAttributes]::ReparsePoint)
}
if ($unexpected) { throw "埋め込み用ディレクトリに配布対象外の項目があります。場所: $staticDir" }
foreach ($name in $assets) {
    $asset = Get-Item -LiteralPath (Join-Path 'mockup' $name)
    if ($asset.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "配布用の画面にリンクは指定できません: $name" }
    Copy-Item -LiteralPath $asset.FullName -Destination $staticDir -Force
}
Write-Host "[build] 画面ファイル $($assets.Count) 本を用意しました"

# A mismatched OTA catalog must never be packaged, even for local smoke builds.
if ($SkipTests) {
    Push-Location go
    try {
        & $go test -tags tanokami_firmware ./internal/api -run '^TestOTACatalog$' -count=1
        if ($LASTEXITCODE -ne 0) { throw 'OTA署名の確認に失敗しました。' }
    } finally { Pop-Location }
}
# --- テスト（任意） ---
if (-not $SkipTests) {
    Write-Host "[build] Go テストを実行します"
    Push-Location go
    try {
        & $go test -tags tanokami_firmware ./... 2>&1 | Out-String | Write-Host
        if ($LASTEXITCODE -ne 0) { Write-Error "Go テストが失敗しました" }
    } finally {
        Pop-Location
    }
}

# --- 2) 6ターゲットをビルド ---
$targets = @(
    @{ OS = "windows"; Arch = "amd64"; Ext = ".exe" },
    @{ OS = "windows"; Arch = "arm64"; Ext = ".exe" },
    @{ OS = "darwin";  Arch = "amd64"; Ext = "" },
    @{ OS = "darwin";  Arch = "arm64"; Ext = "" },
    @{ OS = "linux";   Arch = "amd64"; Ext = "" },
    @{ OS = "linux";   Arch = "arm64"; Ext = "" }
)

$distDir = [IO.Path]::GetFullPath($OutDir, $root)
New-Item -ItemType Directory -Force -Path $distDir | Out-Null

$built = @()
Push-Location go
try {
    foreach ($t in $targets) {
        $name = "tanokami-$($t.OS)-$($t.Arch)"
        $binary = "tanokami$($t.Ext)"
        $outPath = Join-Path $distDir "$name\$binary"
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $outPath) | Out-Null

        $env:GOOS = $t.OS
        $env:GOARCH = $t.Arch
        $env:CGO_ENABLED = "0"

        $sw = [Diagnostics.Stopwatch]::StartNew()
        & $go build -tags tanokami_firmware -trimpath -ldflags="-s -w" -o $outPath ./cmd/tanokami 2>&1 | Out-String | Write-Host
        $sw.Stop()
        if ($LASTEXITCODE -ne 0) { Write-Error "ビルド失敗: $name" }

        $size = [math]::Round((Get-Item $outPath).Length / 1MB, 1)
        Write-Host ("[build] {0,-18} {1,5} MB  {2:N1}秒" -f $name, $size, $sw.Elapsed.TotalSeconds)
        $built += @{ Name = $name; Path = $outPath; OS = $t.OS; Size = $size }
    }
} finally {
    Pop-Location
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
}

# --- 3) 同梱物（README・サービス定義） ---
$readmeText = @"
TANOKAMI 農業IoT — 受信機 $Version（Go 手動起動版）

Windowsのインストーラーで導入済みの方は、スタートメニューの［TANOKAMI］から開いてください。
以下の手動起動・常駐登録・USB連携登録は不要です。操作は同梱の「はじめに.txt」を参照してください。
手動起動版を使う方は、次の手順に進みます。
本体のライセンスは LICENSE、Go・PDF.js・USB書き込み用JavaScriptの表示は THIRD_PARTY_NOTICES.txt にあります。
共通Wi-FiファームにはArduino-ESP32（LGPL-2.1ほか）を使用しています。
利用条件は firmware-notices.txt、ソースと再リンク手順は firmware-source.zip、LoRa版は radio-source.zip にあります。

== Linux / macOS の新規インストール ==

展開したフォルダーで、一般ユーザーとして ./install.sh を実行します。
macOS は Install.command でも同じ操作ができます。sudo は使いません。
Linux は systemd --user、macOS はデスクトップへのサインイン、両方で curl が必要です。
子機0台から始まります。自動起動を登録し https://127.0.0.1:8443/ で起動を確認します。
このユーザーに専用CAを登録します。確認は内容に同意した場合だけ y を入力してください。
LinuxのChrome・EdgeにはNSSのcertutil（Ubuntuはlibnss3-tools）が必要です。
登録を保留したときは ./install.sh --trust を実行します。証明書の警告が出たら中止します。

次回からは「TANOKAMI ダッシュボード」を開きます。受信機が停止中なら自動で起動します。
Linuxはアプリ一覧、macOSはホームの「アプリケーション」にあります。デスクトップにも配置します。
Linuxで実行の許可が必要な場合はアプリ一覧を利用できます。
既存環境にアイコンを追加するには ./install.sh shortcut を実行します。
ターミナルから開くには ./install.sh open を使います。

ブラウザーを開かないコマンド操作（必要な操作だけを実行）
  ./install.sh check
  ./install.sh install --accept-local-ca
  ./install.sh networks
  ./install.sh lan --accept-local-ca
  ./install.sh status
  ./install.sh pc-only
  ./install.sh upgrade
  ./install.sh uninstall
CAに同意する場合のみ --accept-local-ca を指定します。lan は自分で管理するLANに限ります。
複数の候補があるときは lan の直後に受信PCのIPv4を指定します。
pc-only はLANを停止します。upgrade は新版の展開先から実行してください。
uninstall は自動起動を解除し、データと鍵を表示されたフォルダーに退避します。

Wi-Fi子機をつなぐときは、自宅・農場のLANで ./install.sh --lan を実行します。
最初から子機をつなぐ場合はこのコマンドでインストールも行えます。複数の候補があれば
./install.sh --lan 192.168.1.10 のように、このPCの固定したプライベートIPv4を指定します。
受信は同一サブネットのTCP 8443に限定します。OSの通信許可が必要な場合があります。
Chrome・EdgeでUSB設定画面が開いたら、新しい子機の配線、接続、USB選択の案内に従います。
対象はESP32-C3とS3の共通Wi-Fi版です。USBの読み書きにはシリアルポートの利用権限が必要です。
30分を過ぎた場合や次の1台を追加するときは ./install.sh --usb を実行します。
./install.sh --pc-only でLAN受信を止めます。USBのLoRa中継機は引き続き使えます。

LoRa接続は ./install.sh --lora です。初回導入にも使えます。LAN受信は不要です。
E220-900T22S(JP)を2台用意します。radio-source.zip 内の firmware/E220_SETUP.md の配線表を
確認し、両方にアンテナを付けます。画面の案内に沿って子機、次に中継機を接続します。
XIAO ESP32C3（4 MB）またはESP32-S3（DIO 4/8/16 MB）のUSB直結端子を使います。
初回受信後も中継機は同じUSB端子に接続しておきます。
2台目以降は ./install.sh --lora で登録済みの中継機を選びます（合計8台まで）。
中継機もこの画面の［中継機を更新］からUSBで更新できます。

既存のHTTPS受信機は新しいZIPの展開先で ./install.sh --upgrade で更新します。
登録済みの共通Wi-Fi子機・この方式のLoRa子機は ./install.sh --update で画面を開き、
対象の子機を選んでファームウェア更新へ進みます。個別ビルドは対象外です。
更新中は子機の電源とUSBを抜かないでください。画面の許可は30分間有効です。
管理鍵は表示された保存先の admin.key にあります。ほかの人に渡さないでください。
事前確認は ./install.sh --check、解除と保存先の退避は ./install.sh --uninstall です。
この方法では以下の手動起動・常駐登録を重ねて行わないでください。

== 手動で起動する場合 ==

1. このフォルダを任意の場所に展開する（USB メモリでも可）
2. tanokami を実行する
     Windows : tanokami.exe をダブルクリック
     macOS   : tanokami をダブルクリック（初回は右クリック→開く）
     Linux   : ./tanokami
3. ブラウザで http://localhost:8000/ を開く
4. ［子機とセンサー］の［導入ガイド］で、型番・Wi-Fi／LoRa・基板を選ぶ

※ 新規インストール時は子機が0台です。画面の案内に沿って子機を追加してください。
   何も設定せずに起動すると、127.0.0.1（この PC だけ）で待ち受けます。
   他の PC や子機から接続するには下の「ネットワークに公開する」を読んでください。

データはこのフォルダの data/tanokami.db に保存されます。
別の場所に保存したいときは環境変数 TANOKAMI_DATA_DIR を設定してください。

== 常駐させる（任意） ==

再起動後も自動で動かしたい場合のみ実行してください。
Linux ではインストール時に sudo を使います。

  Windows : 使用するユーザーで PowerShell 7.6 LTS以上を開き、pwsh -NoProfile -File ./install-service.ps1 を実行
  macOS   : install-service.command をダブルクリック
  Linux   : sudo ./install-service.sh

解除するときは uninstall-service を使ってください。

== ネットワークに公開する（子機を受ける場合） ==

管理用に TANOKAMI_ADMIN_KEY を新規に発行し、子機ごとに別のランダムな鍵を発行します。
TANOKAMI_DEVICE_KEY_HASHES に子機 ID と鍵の SHA-256（16進64文字）の JSON 対応表を設定します。
手動でファームを作る場合、子機の config_local.h に自機の API_KEY、証明書に合う SERVER_HOST、発行元の公開 CA 証明書 SERVER_CA_PEM を設定します。
サーバー用の証明書と秘密鍵を準備し、次の設定で起動してください。

  tanokami -addr :8000 -tls-cert server.crt -tls-key server.key

常駐用には TANOKAMI_ADDR、TANOKAMI_TLS_CERT、TANOKAMI_TLS_KEY を設定できます。
Windows は登録ユーザーの環境変数、macOS はユーザー用 plist の EnvironmentVariables、
Linux は /opt/tanokami/tanokami.env に設定し、サービスを再起動してください。
Linux の初回インストールでは管理鍵が自動生成されます。
ブラウザーの管理操作は HTTPS で開き、求められたときに管理鍵を入力します。
旧共通鍵を移行中に使う場合は、新しい管理鍵を設定し、旧鍵 TANOKAMI_API_KEY と
TANOKAMI_LEGACY_INGEST_UNTIL（タイムゾーンを含む期限）を指定します。旧鍵の権限は計測送信のみです。

LLM を使う場合は TANOKAMI_LLM_KEY_OPENAI などを設定してください。
Azure / custom は TANOKAMI_LLM_ORIGIN_AZURE / TANOKAMI_LLM_ORIGIN_CUSTOM に信頼する HTTPS オリジンも登録します。

== 注意 ==

- 測定値の正確性は保証しません。営農判断はご自身の責任で行ってください。
- N/P/K・塩分は EC 由来の参考値、pH は参考値です。
- 灌水・施肥の自動判断はしません。
- バックアップは別のドライブか NAS に保存してください。

== 動作確認 ==

curl http://localhost:8000/api/v1/health

ok が true なら起動しています。devices は登録台数、readings は保存件数です。
"@

$windowsUsbReadme = @'

== Windowsの管理認証 ==
管理鍵とHTTPSを設定した受信PCで Windows-Admin.cmd を開きます（PowerShell 7.6 LTS以上）。
「はい」で現在のWindowsユーザーのブラウザーでの管理操作を許可し、「いいえ」で解除します。
受信機と同じログオン中に、受信PCのIPv4アドレスでHTTPS画面を開いてください。

== WindowsでUSBセットアップ ==

［子機とセンサー］→［＋ 子機を追加］で配線を確認し、案内が出てからUSBで接続します。
Windows管理を有効にした受信機PCで、受信機の設定後に展開したフォルダから一度だけ実行します。

  pwsh -NoProfile -File .\scripts\register_esp32_links.ps1

Setup-ESP32.cmd を直接開いて Wi-Fi／LoRa を選ぶ方法もあります。
新規のWi-Fi子機（ESP32-C3 4/8 MB・ESP32-S3 4/8/16 MB）は、ChromeまたはEdgeから書き込めます。設定の転送にはPowerShell 7.6 LTS以上を使います。
登録済みのWi-Fi子機は［子機とセンサー］から［Wi-Fiで更新］を開きます。共通版0.8.4・個別版0.5.6より前は、先に［USBでファームウェアを更新］を使います。
共通版0.6.0・0.7.0・0.7.1・0.8.0・0.8.1・0.8.2・0.8.3・0.8.4、USB設定の個別版0.5.0・0.5.1・0.5.2・0.5.3・0.5.4・0.5.5・0.5.6・0.5.7に対応。設定と履歴を残します。再起動の確認までUSBを抜かないでください。
共通ファーム0.7.0以降で初回受信後、［子機とセンサー］の［センサーの接続ピン］からGPIOを変更できます。
従来の書き込み（LoRa・個別ビルド済み子機など）には Arduino CLI、Espressif ESP32 3.3.13、SDI-12 3.1.0、OneWire 2.3.8 が必要です。
Arduino CLI は PATH に追加してください。
Go受信機は子機鍵を登録してHTTPSで起動してください。

セットアップは %LOCALAPPDATA%\TANOKAMI\Receiver の次のファイルを読みます。
既にこのフォルダでセットアップ済みのPCでは、その設定を使えます。

  receiver.json         address（証明書に合うホスト名またはIP）、port、device_id
  device-hashes.json    Go受信機の TANOKAMI_DEVICE_KEY_HASHES と同じ JSON 対応表
  tls\receiver-ca.pem   受信機証明書を発行したCAの公開証明書（Wi-Fi用）

別のフォルダを使う場合は、PowerShell 7.6 LTS以上で次のように開きます。

  pwsh -NoProfile -File .\scripts\setup_esp32.ps1 -ReceiverDirectory "C:\path\to\receiver"

送信用キーとWi-FiのパスワードはWindowsの画面で必要になったときに入力します。
'@

foreach ($item in $built) {
    $dir = Split-Path -Parent $item.Path
    Set-Content -Path (Join-Path $dir "README.txt") -Value $readmeText -Encoding utf8

    if ($item.OS -in "linux","darwin") {
        & python (Join-Path $PSScriptRoot "package_release.py") --dashboard-icon $item.OS $dir
        if ($LASTEXITCODE) { throw "起動アイコンを準備できませんでした。" }
    }
    switch ($item.OS) {
        "windows" {
            Add-Content -LiteralPath (Join-Path $dir "README.txt") -Value $windowsUsbReadme -Encoding utf8
            Copy-Item "scripts/Windows-Admin.ps1", "scripts/Windows-Admin.cmd" $dir -Force
            Copy-Item "scripts/service/windows/install-service.ps1" $dir -Force
            Copy-Item "scripts/service/windows/uninstall-service.ps1" $dir -Force
        }
        "darwin" {
            Copy-Item "scripts/service/user/install.sh" $dir -Force
            Copy-Item "scripts/service/user/install.sh" (Join-Path $dir "Install.command") -Force
            Copy-Item "scripts/service/macos/com.tanokami.agent.plist" $dir -Force
            Copy-Item "scripts/service/macos/install-service.command" $dir -Force
            Copy-Item "scripts/service/macos/uninstall-service.command" $dir -Force
        }
        "linux" {
            Copy-Item "scripts/service/user/install.sh" $dir -Force
            Copy-Item "scripts/service/linux/tanokami.service" $dir -Force
            Copy-Item "scripts/service/linux/install-service.sh" $dir -Force
            Copy-Item "scripts/service/linux/uninstall-service.sh" $dir -Force
        }
    }
}

# --- 4) zip 化と SHA256 ---
$hashes = @()
foreach ($item in $built) {
    $dir = Split-Path -Parent $item.Path
    $zip = Join-Path $distDir "$($item.Name).zip"
    & python (Join-Path $PSScriptRoot "package_release.py") $dir $item.OS $zip
    if ($LASTEXITCODE -ne 0) { throw "ZIP 作成に失敗しました: $zip" }
    $hash = (Get-FileHash $zip -Algorithm SHA256).Hash
    $size = [math]::Round((Get-Item $zip).Length / 1MB, 1)
    $hashes += "$($hash.ToLowerInvariant())  $($item.Name).zip"
    Write-Host ("[build] {0,-24} {1,5} MB" -f "$($item.Name).zip", $size)
}

Set-Content -Path (Join-Path $distDir "SHA256SUMS.txt") -Value $hashes -Encoding utf8
& python (Join-Path $PSScriptRoot "check_release.py") $distDir
if ($LASTEXITCODE -ne 0) { throw "配布ZIPの照合に失敗しました。公開しないでください。" }
Write-Host ""
Write-Host "[build] 完了: $distDir"
Get-Content (Join-Path $distDir "SHA256SUMS.txt") | ForEach-Object { Write-Host "  $_" }
