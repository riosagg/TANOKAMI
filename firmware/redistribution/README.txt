TANOKAMI 共通Wi-Fiファーム 0.8.4 のソースと再リンク手順

対象は ESP32-C3、ESP32-S3 の USB直結版と USB-UART版です。
同梱の firmware-notices.txt に第三者の権利表示、免責、利用条件を記載しています。
このアーカイブには利用者固有のWi-Fi設定や子機の登録鍵は含まれていません。

内容
  archives.json        チップ別にリンクマップに現れたアーカイブ名
  soil_node/           共通スケッチと公開ビルド用の設定
  libraries/           OneWire 2.3.8、SDI-12 3.1.0
  platform/            Arduino-ESP32 3.3.13 の対象コア、ライブラリ、設定
  build_webflash.ps1   配布時に使うビルド手順の参照用コピー（単体実行用ではありません）
  rebuild.ps1          1種類ずつ再コンパイル・再リンクするWindows用スクリプト
  manifest.json        対象アプリと配布セグメントのSHA-256、SDK情報
  upstream.json        参照した上流ファイルと取得時のSHA-256

再ビルド手順（Windows、PowerShell 7.6 LTS以上）
1. 新しい空のフォルダーに展開します。パスには空白を含めないでください。
   既存のArduino環境と分けて作業します。Arduino CLI（確認版1.6.0）をPATHに置きます。
   https://github.com/arduino/arduino-cli/releases
2. 展開先でPowerShellを起動し、このウィンドウだけで使う環境を用意します。
   初回のパッケージ取得にはネットワーク接続が必要です。

   $env:ARDUINO_DIRECTORIES_DATA="$PWD\toolchain\data"
   $env:ARDUINO_DIRECTORIES_DOWNLOADS="$PWD\toolchain\downloads"
   $env:ARDUINO_DIRECTORIES_USER="$PWD\toolchain\user"
   $index='https://espressif.github.io/arduino-esp32/package_esp32_index.json'
   arduino-cli core update-index --additional-urls $index
   arduino-cli core install esp32:esp32@3.3.13 --additional-urls $index

   このパッケージにEspressifツールチェーン、ESP-IDF v5.5.6+ベースの
   リンク用ライブラリ、ブートローダー素材などが含まれます。
   https://github.com/espressif/arduino-esp32/releases/tag/3.3.13
   コア配布ZIPのSHA-256
   291aad293e0b3e94a02de0df17f0fbd8c37e79d6c1312c8b33873155f279ba5c
   ボードパッケージが取得するリンク用ライブラリとSHA-256
   https://github.com/espressif/arduino-esp32/releases/download/3.3.13/esp32c3-libs-3.3.13.zip
   77171dcbf0b1999f5d429a040f72a6c9f34e819d890c3236e2035fdfd2fd0973
   https://github.com/espressif/arduino-esp32/releases/download/3.3.13/esp32s3-libs-3.3.13.zip
   d9f1073a391806f6e08f2cde761d9725d6feb50b75b5bddbd4141ff2b9a6d39b

3. Arduinoのコアを変更する場合は、展開した platform\cores\esp32 の
   対象ソースを編集してから、上の専用環境だけに反映します。

   $core="$env:ARDUINO_DIRECTORIES_DATA\packages\esp32\hardware\esp32\3.3.13"
   Copy-Item -Path .\platform\cores\esp32\* -Destination "$core\cores\esp32" -Recurse -Force

   必要に応じて variants などの変更も同じ相対位置に反映します。
   platform\libraries と libraries 内の変更は次のコマンドで直接読み込みます。
   SDI-12のEnableInterrupt依存はAVR用で、このESP32ビルドでは不要です。

4. 対象を選び、変更したソースを再ビルドします。

   pwsh -NoProfile -File .\rebuild.ps1 -Target c3-usb

   指定できる値は c3-usb、c3-uart、s3-usb、s3-uart です。
   out\対象名\soil_node.ino.bin が再リンクしたアプリです。
   このコマンドで実機への書き込みは行いません。ビルド時刻やパスが変わるため
   生成物のハッシュが配布版と一致するとは限りません。
   同じチップとUSB方式では容量ごとに同じアプリを使います。
   配布時のパーティションとブート領域の作り分けは build_webflash.ps1、
   各領域のアドレスと対応は manifest.json を参照してください。
   アプリ単体は全領域を書き込めるイメージではありません。

個別版のWi-Fi更新用アプリ 0.5.7
  受信機が配信する個別版用アプリは、同じスケッチで soil_node/config_local.h を
  portable-config.h の内容に置き換えます。既存の接続情報をNVSから読みます。
  新規セットアップにこのイメージを使わないでください。
  上記と同じ Arduino-ESP32 3.3.13 とライブラリを準備して次を実行します。
  C3 はコアの XIAO_ESP32C3 バリアントを使用します。
  arduino-cli compile --fqbn esp32:esp32:XIAO_ESP32C3:EraseFlash=none --libraries libraries soil_node
  arduino-cli compile --fqbn esp32:esp32:esp32s3:CDCOnBoot=cdc,EraseFlash=none --libraries libraries soil_node
  独自ビルドの無線配信には独自の公開鍵を組み込んでUSBから導入してください。
