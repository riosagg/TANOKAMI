# ファームウェア検算メモ（CRC16-Modbus と換算）

`firmware/soil_node/soil_node.ino` の CRC 計算とレジスタ→物理値換算が正しいことを、
PDF（`Soil multi parameter sensor.pdf` 5〜8ページ）の例と突き合わせた記録。

- CRC 実装: CRC16-Modbus（多項式 `0xA001` の反転表現、初期値 `0xFFFF`、ビット反転なし）
- 送信順: **CRC の下位バイト → 上位バイト**（Modbus RTU の標準）
- 換算式の正: `API_CONTRACT.md` §3、`農業IoT_試作構成・センサー仕様_2026-11-20.md` §4

検算は Python（`crc16_modbus()` を自前実装）と、スケッチの C++ 実装を PC 向けスタブでビルドした
ハーネスの両方で行い、全項目一致した。

---

## 1. CRC16-Modbus の検算

| フレーム（16進） | 内容 | CRC（wire 順 = lo, hi） |
|---|---|---|
| `02 03 00 00 00 08` | **本実装の要求フレーム**（slave 0x02・FC03・開始 0x0000・8レジスタ） | `44 3F` |
| `00 03 00 00 00 08` | PDF 6ページの要求例（アドレス 0x00） | `45 DD` |
| `02 10 00 80 00 01 02 00 01` | PDF 5ページ・アドレス変更要求（0x02→0x01） | `6C A0` |
| `00 10 00 87 00 01 02 00 02` | PDF 8ページ・動作モード変更（モード2） | `34 76` |
| `31 32 33 34 35 36 37 38 39` | 文字列 `123456789` の CRC 検定値 | `37 4B` |
| `01 03 08 FF DD 01 64 03 20 01 90` | 後述（PDF 7ページの CRC 検定） | `A7 B5` |

`02 03 00 00 00 08` の計算過程（参考）:

```text
crc = 0xFFFF
各バイトについて crc ^= byte; 8回 { if (crc & 1) crc = (crc>>1) ^ 0xA001; else crc >>= 1; }
→ crc = 0x3F44  → wire = 44 3F
```

したがって本実装が送る要求フレームは次の 8 バイト:

```text
02 03 00 00 00 08 44 3F
```

### PDF 7ページの応答例の CRC について（重要）

PDF 7ページの応答例は「アドレス 0x01・データ長 `0x10`（16バイト）・8レジスタ」と書きながら、
末尾の CRC を `A7 B5`（+ 誤記と思われる `CC check B5`）としている。この 2 値は
**8レジスタ分のフレームとは一致しない**。総当たりで確認したところ `A7 B5` は

```text
01 03 08 FF DD 01 64 03 20 01 90   → CRC = A7 B5
```

つまり「アドレス 0x01・データ長 0x08・先頭4レジスタだけ」のフレームと一致した。
説明書の応答例はフレーム（バイト数）と CRC が食い違っているので、**CRC の計算方法そのものは
標準の CRC16-Modbus で正しく、応答例の見た目だけが不整合**と判断した。

本実装の slave 0x02・8レジスタ応答なら次になる（実機で照合するときの期待値）:

```text
02 03 10 FF DD 01 64 03 20 01 90 01 64 01 64 01 64 00 46 34 D4
                                                    ~~~~~~~~~~~ CRC
```

実機の応答が上と違う場合は、レジスタ数・バイト数・CRC のどれが違うかをシリアルログ
（`config.h` の `DEBUG_MODBUS 1`）で切り分ける。

---

## 2. レジスタ→物理値の換算

PDF 7ページの応答例（8レジスタ）をそのまま入力したときの期待値。

| レジスタ | 生値（16進） | 換算 | 物理値 | API フィールド |
|---:|---|---|---:|---|
| 0x0000 | `FF DD` | 符号付き16bit ÷10 | **-3.5 ℃** | `soil_temperature_c` |
| 0x0001 | `01 64` | ÷10 | **35.6 %** | `soil_moisture_pct` |
| 0x0002 | `03 20` | そのまま | **800 µS/cm** | `soil_ec_us_cm` |
| 0x0003 | `01 90` | そのまま | **400**（塩分・参考値） | `salt_est_raw` |
| 0x0004 | `01 64` | そのまま | **356 mg/kg**（N・EC由来参考値） | `nitrogen_est_mg_kg` |
| 0x0005 | `01 64` | そのまま | **356 mg/kg**（P・同上） | `phosphorus_est_mg_kg` |
| 0x0006 | `01 64` | そのまま | **356 mg/kg**（K・同上） | `potassium_est_mg_kg` |
| 0x0007 | `00 46` | ÷10 | **7.0 pH** | `soil_ph` |

### 符号付き16bit（温度）の境界

| 生値 | 符号付き10進 | ÷10 |
|---|---:|---:|
| `FF DD` | -35 | -3.5 |
| `FE 70` | -400 | -40.0（測定下限） |
| `00 00` | 0 | 0.0 |
| `05 00` | 1280 | 128.0（測定範囲外 → `OUT_OF_RANGE`） |
| `03 20` | 800 | 80.0（測定上限） |

2の補数の扱いは「`int16_t` にキャストしてから 10 で割る」で足りる
（PDF の「0xFFFF から引いて 1 を足す」は同じことを回りくどく書いたもの）。

### 測定範囲チェック（`OUT_OF_RANGE`）

`API_CONTRACT.md` §3 の範囲を外れたら、**値は保持したまま** `errors` に `OUT_OF_RANGE` を入れる。

| 項目 | 範囲 | 範囲外の例 |
|---|---|---|
| 温度 | -40〜80 ℃ | `06 00`（153.6 ℃） |
| 水分 | 0〜100 % | `03 E9`（100.1 %） |
| EC | 0〜20000 µS/cm | `4E 21`（20001） |
| pH | 3〜9 | `00 96`（15.0） |
| N/P/K | 0〜2000 mg/kg | `07 D1`（2001） |
| 塩分 | 0〜20000 | `4E 21`（20001） |

---

## 3. 送信 JSON の検算

上の換算結果（温度 -3.5 ℃ 等）を入れたときにスケッチが作る JSON（実際に生成して確認）:

```json
{"schema_version":1,"device_id":"soil-node-01","site_id":"field-01","sensor_id":"soil-rs485-01","boot_id":"b-1a2b","sequence":1,"timestamp":"2026-11-24T19:28:13+09:00","soil_temperature_c":-3.5,"soil_moisture_pct":35.6,"soil_ec_us_cm":800,"soil_ph":7.0,"nitrogen_est_mg_kg":356,"phosphorus_est_mg_kg":356,"potassium_est_mg_kg":356,"salt_est_raw":400,"sensor_ok":true,"wifi_rssi_dbm":-60,"firmware_version":"0.1.0","interval_minutes":5,"errors":[]}
```

- 20 キー。Python の `json.loads` で妥当、`backend/app/main.py` の `_parse_payload()` も 422 にせず受理した。
- `interval_minutes` は**実際に動いている周期**（`SAMPLE_INTERVAL_MS` から算出）を申告する。
  サーバはこの値で通信停止を判定するため、`config.h` の周期を変えて書き込み直すと、
  再起動後の最初の送信からアラート判定が追従する（案C）。
- 欠測（Modbus 応答なし）のときは計測値が `null` になり、`sensor_ok=false`、`errors=["TIMEOUT"]` になる。
  0 埋めはしない（`API_CONTRACT.md` §3 の不変条件）。

```json
{"schema_version":1,"device_id":"soil-node-01","site_id":"field-01","sensor_id":"soil-rs485-01","boot_id":"b-1a2b","sequence":1,"timestamp":"...","soil_temperature_c":null,"soil_moisture_pct":null,"soil_ec_us_cm":null,"soil_ph":null,"nitrogen_est_mg_kg":null,"phosphorus_est_mg_kg":null,"potassium_est_mg_kg":null,"salt_est_raw":null,"sensor_ok":false,"wifi_rssi_dbm":-60,"firmware_version":"0.1.0","interval_minutes":5,"errors":["TIMEOUT"]}
```

- 土壌項目だけの最悪長は **526 バイト**（`sequence` 10桁・`errors` 3件・負値・`interval_minutes` 4桁・
  `boot_id` 18文字固定・**測定範囲外の生値**）。
  追加3項目を小数2桁で同時に送る場合は最大75バイト増え、このベクトルでは601バイトになります。リングバッファ1件の有効長3,799バイト（終端を除く）に収まります。

  > **以前は 512 で「最悪 505B・余裕 7B」としていたが、これは誤りだった。**
  > 測定範囲外の値（温度レジスタ `0x8000` → -3276.8℃、他が `0xFFFF` → 6553.5 / 65535）を
  > 見落としていた。範囲外でも値を保持する設計（0 埋めしない）なので桁数が増え、
  > 実際の最悪は 526 バイトになる。512 では `pendingPush()` が
  > 「payload too long, dropped」で**計測値を黙って捨てていた**。
  > `tests/test_firmware_vectors.py` の `test_worst_case_fits_ring_buffer` で固定した。

  フィールドを増やすときは、この値（`soil_node.ino` の定数）を先に上げること。
  通常の記録はLittleFSに保存する（[保存方法](README.md#停電と受信機の停止に備える)）。予備キューのNVSには直近の最大4件（終端を含め合計8,192バイトまで）を個別のblobに書き、保存した全件がそろってから有効な組を切り替える。1件あたりの計測本文は3,799バイトまで保持できる。

---

## 4. 再検算のしかた

**この検算はテストとして固定してある。** 手で計算するより、テストを流すほうが確実。

```powershell
# CRC・換算・範囲チェック・JSON 最悪長・ファーム定数との一致をまとめて検証
python -m unittest discover -s tests -p test_firmware_vectors.py -v
```

**何を見ているか**（`tests/test_firmware_vectors.py`）:

| クラス | 内容 |
|---|---|
`TestFirmwareCrc` | CRC16-Modbus の計算（要求フレーム・標準検定値・PDF の検証） |
`TestFirmwareConversion` | レジスタ → 物理値の換算（符号付き16bit・スケール） |
`TestFirmwareOutOfRange` | 測定範囲チェック（値は保持、0 埋めしない） |
`TestFirmwarePayload` | 送信 JSON のキー・**最悪長**・欠測 null |
`TestFirmwareSourceConsistency` | `soil_node.ino` / `config.h` の定数・換算式が期待どおりか |

**ファームを書き換えたら必ず流すこと。** 特に `TestFirmwareSourceConsistency` は
「スケッチだけ直して test_vectors.md を直し忘れる」のを防ぐ。

CRC だけ手で確認したい場合:

```powershell
@'
def crc16(d):
    c = 0xFFFF
    for b in d:
        c ^= b
        for _ in range(8):
            c = (c >> 1) ^ 0xA001 if c & 1 else c >> 1
    return c
for h in ("020300000008", "000300000008", "010308FFDD016403200190"):
    c = crc16(bytes.fromhex(h))
    print(h, "-> %02X %02X" % (c & 0xFF, c >> 8))
'@ | python -
```

期待出力:

```text
020300000008 -> 44 3F
000300000008 -> 45 DD
010308FFDD016403200190 -> A7 B5
```

### 基板別のビルドと初回の受信確認

Arduino CLI とボードパッケージ `esp32:esp32` がある環境では、リポジトリ直下から両基板をコンパイルできます。ボードを接続するのは書き込みの段階です。

```powershell
arduino-cli compile --fqbn esp32:esp32:XIAO_ESP32C3 firmware/soil_node
arduino-cli compile --fqbn esp32:esp32:esp32s3:CDCOnBoot=cdc firmware/soil_node
```

2026-12-04 に Arduino-ESP32 3.3.10 で両方がビルドでき、各ボードの UART・方向制御・LED の既定ピンが配線表と一致することを確認しました。PC 上ではスケッチの読取・送信を模擬して、受信拒否時と再送失敗時の LED が通信待ちになり、正常受信後に戻ることを確認しています。実機ではシリアルの読取結果と Go 側に保存された同じ子機の温度・水分を照合します。[実機での確認手順](README.md#3-go-受信機と実測値の確認)

## 型番別の読取テスト

`tests/firmware_host/model_vectors.cpp` では8枠の旧設定、16型番、8型番と8項目の混在、16項目の設定を順に適用します。いずれの16枠構成でも、17枠目は拒否され直前の設定が残ります。16項目の試験では仮想レジスタから0〜15を読み、各値が該当する項目に出力されることも確認します。

Go版では `go test ./internal/api -run "TestGroupedProbe|Test.*USB"` で旧版の8枠、通常受信による16枠への切り替え、USBの初期登録、上限での取り外しと再追加を確認します。

複数項目の試し読みでは、アドレス2の土壌計に地温 −1.2 ℃、水分 23.9 %、EC 632 µS/cm、pH 6.0、N/P/K 45/61/153 mg/kg、塩分レジスタ 0 を与え、アドレス1は無応答とします。16候補に対して通信は各アドレス1回です。無応答側は全項目が `null`、温湿度計は1回の受信で2項目を取り出します。上限を超える17候補は通信前に拒否します。

受信機側では `go` で `go test ./internal/api -run TestGroupedProbe` を実行します。通常の7項目に塩分が混ざらず、0を選べること、欠測・重複・異なる接続先の混在・上限超過・配線変更時には部分登録されないことを確認します。旧版では初回のECを欠測にして、3回目にカリウムと一緒にECを再取得し、古い応答が流用されないことも確認します。画面の確認はリポジトリのルートで `node --test tests/sensor_management_browser.cjs` を実行します。

ESP32と同じ `model_reader.cpp` をPCでビルドし、I²C・SDI-12・1-Wire・ADC・パルスの応答を模擬して換算と欠測を検査します。たとえば、150 Ωで1.2 Vを読んだ電流ループは8 mAです。0〜100の出力範囲では25になります。また、水面から60 cm、底から100 cmに取り付けたMB7040は水深40 cmです。満水時の水深が50 cmなら貯水率80%になります。[読取テスト](../tests/firmware_host/model_vectors.cpp)

C++17のコンパイラがある環境では、リポジトリのルートから次のように実行できます。WindowsではVisual Studioの開発者用コマンドプロンプトで、同じ2ファイルに両方のインクルードディレクトリを指定してビルドします。

```sh
c++ -std=c++17 -Itests/firmware_host -Ifirmware/soil_node tests/firmware_host/model_vectors.cpp firmware/soil_node/model_reader.cpp -o /tmp/tanokami-model-vectors
/tmp/tanokami-model-vectors
```

## LoRaの分割・受付応答の検算

[LoRaの検算コード](../tests/firmware_host/lora_vectors.cpp) は、ESP32と同じパケット処理を使い、認証違いの拒否、分割の再組立て、受付応答、途中で切れたUART入力からの復帰を調べます。Windowsの開発者用PowerShellでリポジトリのルートから実行できます。

```powershell
$root = (Get-Location).Path
$src = Join-Path $root 'firmware/libraries/TanokamiLoRa/src'
$fixtures = Join-Path $root 'tests/firmware_host'
New-Item -ItemType Directory -Force 'logs/tmp/lora-vectors' | Out-Null
Push-Location 'logs/tmp/lora-vectors'
try {
    cl.exe /nologo /std:c++17 /EHsc "/I$src" "/I$fixtures" "$fixtures/lora_vectors.cpp" "$src/LoRaPacket.cpp" bcrypt.lib /Fe:lora_vectors.exe
    if ($LASTEXITCODE -eq 0) { .\lora_vectors.exe }
} finally { Pop-Location }
```

中継スクリプトから受信機への送信と設定の返信は `python -m unittest discover -s tests -p test_lora_bridge.py` で確認できます。両方のESP32への書き込みと無線の確認は [E220の初回受信手順](E220_SETUP.md#4-初回受信を確認する) に沿って行います。
