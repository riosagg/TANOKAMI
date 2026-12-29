# E220-900T22S(JP) の配線と書き込み

センサー子機とPC側のUSB中継機に、E220-900T22S(JP)を1個ずつ使います。無印と右上にⒶがあるR2を組み合わせる場合は、モジュールの表示と[メーカーの通信互換性の資料](https://support.dragon-torch.tech/docs/lora/E220_ver.2.0/E220_ver.2.0_13/)を照らし合わせてください。Wi-Fi子機とLoRa子機の測定値は同じダッシュボードに表示されます。

```mermaid
flowchart LR
    S[センサー] --> N[子機 ESP32]
    N -->|Wi-Fi / HTTPS| R[PCのGo受信機]
    N <-->|LoRa| G[中継機 ESP32]
    G <-->|USB| R
    R --> D[ダッシュボード]
```

## ダッシュボードからのUSBセットアップ

この方式ではPCのGo受信機がUSB中継を兼ねます。Windowsでは最初に［TANOKAMI 子機の接続設定］を済ませてください。Linux・macOSではLAN受信を有効にせずに使えます。複数子機の無線通信と中継機更新は実機未試験です。

1. 下の配線表で子機と中継機の違いを確認し、通電前に各E220にアンテナを取り付けます。XIAO ESP32C3（4 MB）かESP32-S3（DIO 4・8・16 MB）のUSB直結端子を使います。
2. Windowsでは受信機の接続設定を済ませ、ダッシュボードの［USBセットアップ］で通信方式をLoRaにします。Linux・macOSでは配布ZIPの展開先で `./install.sh --lora` を実行します。前のHTTPS版を導入済みなら先に `./install.sh --upgrade` を実行します。
3. ChromeかEdgeでセンサーを選び、画面に従って新しい子機を接続し、書き込みます。子機はそのままで、次に中継機を別のUSB端子につなぎ、書き込みます。書き込み済みを選べるのは対応する役割の未登録基板だけです。
4. 設置場所と作物を選んで設定を保存します。受信機がペアごとの鍵をUSBで設定します。途中で設定が止まったら2台を同じ端子に戻し、手順2の画面を開いて再試行します。
5. 初回測定を確認します。中継機は同じUSB端子につないだままにします。ログイン後は受信機が中継機を照合して再接続します。中継機1台に子機を最大8台まで登録できます。

### 中継機1台に子機を追加する

1. 中継機をPCの元のUSB端子に接続します。最初の子機の配線や電源はそのままにします。
2. Windowsではダッシュボードの［USBセットアップ］、Linux・macOSでは `./install.sh --lora` を開きます。［LoRa中継機］から最初の子機の設置場所・機種・ID末尾を確認して選びます。旧1対1版の場合は先に下記の更新を行います。
3. 追加するセンサーを選んでから、新しい子機だけをUSB接続します。新しい子機用のE220とアンテナが1組必要です。表示された中継機と設置場所を確認して保存し、初回受信を待ちます。

無線アドレスは中継機が1、子機が2～9です。子機ごとに専用鍵を使います。最初の子機との登録情報は中継機に残ります。追加分はログイン後にPCの登録情報から中継機のメモリーへ戻します。受信機の保存先には管理鍵・登録ファイルもあるため、DBだけを別PCに復元しても中継機の登録は移りません。8台は登録上限です。電波状況と送信の重なりによって再送が必要になります。

### 中継機のファームを更新する

1. 上記と同じ［LoRa中継機］から対象を選び、［中継機を更新］を押します。USBの選択では中継機を指定します。この中継機を経由する全子機の受信が一時停止します。
2. 版と登録台数を確認して［更新を開始］を押します。PCは基板情報と保存領域の配置を照合し、アプリだけを書き換えます。再起動と登録の復元が完了するまでUSBを抜かないでください。
3. 画面に表示された台数と、各子機からの次の測定を確認します。途中で画面を閉じた場合は数分待ってから再接続を確認します。

USB設定版が対象です。Linux・macOSの旧1対1版は中継機を更新すれば、最初の子機は従来のまま使えます。Windowsの従来の個別ビルド版はUSB照合に対応していません。既存の基板を新規登録で上書きしないでください。子機本体の更新は［子機とセンサー］から行います。Linux・macOSでは `./install.sh --update` で開きます。

## Windowsの従来の個別ビルド

従来の個別ビルドを使う場合は、PCで [Setup-LoRa.cmd](../Setup-LoRa.cmd) を開きます。実機を使う前に [配線表](#1-両方のe220を配線する) を見ながら2台にE220とアンテナを取り付け、Go受信機を起動してください。

1. ［子機と中継機を書き込む］を選び、使う2台の基板の型番を選びます。受信機の登録済みの子機IDと送信用キーを照合し、LoRa用のペアリング鍵を用意してから、両方のファームをビルドします。初回のビルドには数分かかります。
2. 案内に従って **中継機 → 子機** の順にUSBをつなぎ、各基板の書き込みをEnterで確定します。COM番号は接続したときに検出します。中継機は書き込み後も接続しておきます。
3. 中継が始まったら、子機IDの横に **受付完了（計測値あり）** が出るのを待ちます。**計測値は欠測** と出た場合、計測は受信できています。センサーの電源と配線を確認します。次回からは同じ画面で［書き込み済みの中継を始める］を選びます。中継中はウィンドウを開いておきます。

LoRa用の鍵は現在のWindowsユーザーで保護して保存し、やり直すときも再利用します。送信用キーを自動で取得できない場合は、このPCで登録済みのキーを非表示入力します。Arduino CLIは作業フォルダに準備済みのものを使えます。別のPCで使う場合は、以下の書き込み手順にあるボードパッケージとライブラリをArduino CLIに用意します。[Arduino CLIの導入](https://docs.arduino.cc/arduino-cli/installation)

## 1. 両方のE220を配線する

アンテナを2台とも取り付け、ESP32とセンサーの電源を切ってから配線します。E220は **VCCに5 V、信号線に3.3 V** を使います。机上ではUSBでESP32に給電し、その5 V出力からE220のVCCへ給電します。VDDは空け、GNDを共通にします。土壌計用の別電源はセンサーの定格に合わせます。[E220のメーカー配線資料](https://support.dragon-torch.tech/docs/lora/E220_ver.2.0/E220_ver.2.0_12/)・[土壌計とMAX3485の配線](README.md#12-esp32-と-max3485-の接続)

評価ボードは印字された端子名を見て配線します。表の括弧内はモジュール単体の端子番号です。単体の場合は対応する変換基板でGND（4・11・13・19）とAGND（1・2・3・20・22）をすべて接地します。指定アンテナを評価ボードのSMAまたはモジュール上の指定端子のどちらかに接続します。モジュールの電源端子近くに100 nFのコンデンサを配置します。[端子図](https://support.dragon-torch.tech/docs/lora/E220_ver.2.0/E220_ver.2.0_3/)・[指定アンテナ](https://support.dragon-torch.tech/docs/lora/E220_ver.2.0/E220_ver.2.0_14/)

### センサー子機

| E220の端子 | XIAO ESP32C3 | ESP32-S3 DevKitC-1 |
|---|---|---|
| VCC（10） | 5V | 5V |
| GND | GND | GND |
| RXD（7） | D8 / GPIO8（ESP32の送信） | GPIO15（ESP32の送信） |
| TXD（8） | D3 / GPIO5（ESP32の受信） | GPIO16（ESP32の受信） |
| M0（5）と M1（6） | 両方をD0 / GPIO2へ | 両方をGPIO10へ |
| AUX（9） | D10 / GPIO10 | GPIO11 |

XIAOの子機は、**D0とD8それぞれに10 kΩで3V3へのプルアップ**を付けて電源投入時のレベルを保ちます。外付け状態LEDをD3に付けている場合は外します。XIAOではこの配線のD10をLoRaが使うため、流量計や開閉センサーなどのパルス・接点を追加する場合はESP32-S3を使います。土壌計のRS485、I²C、D1の1-WireまたはSDI-12は使えます。[XIAOのピン表](https://wiki.seeedstudio.com/XIAO_ESP32C3_Getting_Started/#pin-map)・[ESP32-C3データシート](https://documentation.espressif.com/ESP32-C3_Datasheet_en.pdf)

### PC側のUSB中継機

| E220の端子 | XIAO ESP32C3 | ESP32-S3 DevKitC-1 |
|---|---|---|
| VCC（10） | 5V | 5V |
| GND | GND | GND |
| RXD（7） | D6 / GPIO21（ESP32の送信） | GPIO15（ESP32の送信） |
| TXD（8） | D7 / GPIO20（ESP32の受信） | GPIO16（ESP32の受信） |
| M0（5）と M1（6） | 両方をD2 / GPIO4へ | 両方をGPIO10へ |
| AUX（9） | D3 / GPIO5 | GPIO11 |

中継機のESP32をデータ通信対応USBケーブルでPCに接続します。ESP32-S3で後述の `USB CDC On Boot = Enabled` を選ぶ場合は、基板のネイティブUSB端子を使います。[ESP32-S3の基板図](https://docs.espressif.com/projects/esp-idf/en/v4.4.3/esp32s3/hw-reference/esp32s3/user-guide-devkitc-1.html)・[USB CDCの設定](https://docs.espressif.com/projects/arduino-esp32/en/latest/tutorials/cdc_dfu_flash.html)

## 2. 子機ごとに通信方式を選ぶ

子機の [soil_node.ino](soil_node/soil_node.ino) と同じフォルダに `config_local.h` を用意します。通信方式を変えるときは同じ `DEVICE_ID` を使って書き込み直します。

| 通信方式 | `config_local.h` の設定 | 用意する情報 |
|---|---|---|
| Wi-Fi | `#define TANOKAMI_TRANSPORT TANOKAMI_WIFI`（既定） | SSID、パスワード、Go受信機のアドレス・子機鍵・公開CA。[Wi-Fi版の書き込み](README.md#2-書込み手順arduino-ide-2x) |
| LoRa | `#define TANOKAMI_TRANSPORT TANOKAMI_LORA` | 子機ID、無線アドレス、無線ペアリング鍵。[子機設定のひな形](soil_node/config_lora.example.h) |

LoRaではPC側の [中継機設定のひな形](lora_gateway/config_local.example.h) を `firmware/lora_gateway/config_local.h` として用意します。最初のペアは中継機アドレス `1`、子機アドレス `2`、無線チャンネル `0` を使います。中継機には子機のアドレス・`DEVICE_ID`・無線ペアリング鍵を対応させて登録します。追加子機には別のアドレス・ID・鍵を割り当てます。

PowerShell 7.6 LTS以上で `[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))` を使うと64桁の16進文字列を作れます。その値を子機と中継機のローカル設定にだけ入れます。この無線ペアリング鍵と、PCがGoに使うHTTPS用の子機鍵は別々に管理します。鍵を入れたローカル設定と書き込み用バイナリは共有物から外します。

## 3. 両方のESP32に書き込む

1. Arduino IDEでEspressifのESP32ボードパッケージ3.xと、センサー子機用の `SDI-12 3.1.0`、`OneWire 2.3.8` を入れます。リポジトリの [TanokamiLoRaライブラリ](libraries/TanokamiLoRa/library.properties) のフォルダをArduinoのスケッチブックの `libraries` にコピーします。Arduino CLIでは `--libraries firmware/libraries` で指定できます。[Arduino CLIの導入](https://docs.arduino.cc/arduino-cli/installation)
2. USB中継機に [lora_gateway.ino](lora_gateway/lora_gateway.ino)、子機に [soil_node.ino](soil_node/soil_node.ino) を書き込みます。スケッチはそれぞれフォルダごと使い、実物に合わせて `XIAO_ESP32C3` または `ESP32S3 Dev Module` を選びます。XIAOは `USB CDC On Boot = Enabled` にします。ESP32-S3 DevKitC-1のネイティブUSBでも同じ設定を使います。
3. 中継機をPCのUSBにつないだまま、Arduinoのシリアルモニタを閉じます。Go受信機に子機IDとHTTPS用の子機鍵を登録し、PowerShell 7.6 LTS以上で [PC中継スクリプト](../tools/README.md#8-wi-fiとloraを同じpcで受ける) を起動します。

## 4. 初回受信を確認する

1. 子機を起動し、中継スクリプトの `受付完了` を待ちます。子機側のUSBログは115200 bpsで `[lora] modem ready` と `[send] ok` が目印です。
2. ダッシュボードで同じ子機IDの最新値と履歴を開きます。センサーをまだ接続していない場合、土壌値は欠測として表示されます。
3. ［子機とセンサー］で搭載型番を選びます。子機は次の受信成功時に設定を受け取り、その後の測定で適用済みの値を返します。
4. 中継スクリプトを一時停止し、再開後に子機の未送信分が履歴に入ることを確認します。Goは同じ起動IDと送信番号の組み合わせを二重登録しません。

## 無線と保存の挙動

- 無線は両端ともE220の宛先指定モード、SF7・帯域125 kHzです。既定のチャンネル0は920.6 MHzです。ファームはアドレスや通信設定を照合して、差がある場合にE220内の設定を更新します。以前使ったモジュールで設定が一致するのに届かない場合は、両方のローカル設定に一時的に `#define LORA_REWRITE_RADIO_CONFIG true` を指定して、通信設定を初期化します。[E220の設定レジスタ](https://support.dragon-torch.tech/docs/lora/E220_ver.2.0/E220_ver.2.0_9/)
- PCがGoの受付を確認してから中継機が子機へ返信します。返信時刻で子機の時計が合うまでは、計測に時刻が無ければGoが受信時刻を使います。返信が途切れた子機は同じ計測を保持して再送します。
- LoRaの計測本文は最大3,799バイトで、160バイトずつ分割して送ります。無線ペアリング鍵で各断片を認証します。無線で流れる計測値は平文なので、圃場の識別子には `field-01` のような短いIDを使います。
