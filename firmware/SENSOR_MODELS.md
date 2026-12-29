# 農業用センサーの型番と配線

［子機とセンサー］→［センサーを追加］で、型番を指定せずに測定項目を1つずつ登録できます。対応機器の読み取りを設定する場合は［型番から］を選びます。同じ型番の出力違いがある製品は、表の出力方式も照合してください。配線と必要な変換器は[基板別の接続表](README.md#型番から測定を始める)で確認できます。

ファーム0.3.0の実装対象です。メーカー仕様とソフトウェアによる検証を基にしています。各型番の実機での精度・動作確認は今後行います。

## 土壌・培地

| 型番・用途 | 接続 | 測れる項目 | 設置時に確認すること |
|---|---|---|---|
| [7-in-1土壌計（8レジスタ仕様）](README.md) | RS485 / MAX3485 | 土壌水分、地温、土壌EC、土壌pH、窒素 N、リン P、カリウム K、土壌塩分（EC由来・参考） | MAX3485のA/Bへ。製品の電源を別に用意し、製品の仕様書でアドレスとレジスタの順序を確認します。N／P／K・塩分はEC由来の参考値、pHも参考値です。 |
| [METER TEROS 21 Gen 1](https://library.metergroup.com/Integrator%20Guide/18204%20TEROS%2021%20Gen1%20Integrator%20Guide.pdf) | SDI-12 | 土壌水分張力 | SDI-12データ線とセンサー電源を接続。負の水ポテンシャルを正の吸引圧（kPa）で表示します。 |
| [Apogee SO-431](https://www.apogeeinstruments.com/content/SO-431-manual.pdf) | SDI-12 | 土壌酸素濃度 | SDI-12対応酸素計。出力単位を酸素の体積百分率（%）に設定します。 |
| [Atlas EZO-ORP（土壌用電極）](https://files.atlas-scientific.com/ORP_EZO_Datasheet.pdf) | I²C 0x62 | 土壌酸化還元電位 | 土壌用ORP電極をEZOの絶縁キャリアへ。I²Cモードで接続します。電位は使用した比較電極基準のmVです。 |
| [Hukseflux HFP01](https://s.campbellsci.com/documents/ca/manuals/hfp01_man.pdf) | ADS1115 A0–A1（差動） | 地中熱流量 | 受動熱流板の差動出力をADS1115のA0/A1へ。両端を入力範囲に収めるため基準側を1.65 Vにバイアスし、個体の校正票にある感度を入力します。 |

## 気象・ハウス環境

| 型番・用途 | 接続 | 測れる項目 | 設置時に確認すること |
|---|---|---|---|
| [Sensirion SHT30 / SHT31 / SHT35-DIS](https://sensirion.com/media/documents/213E6A3B/63A5A569/Datasheet_SHT3x_DIS.pdf) | I²C 0x44 | 気温、相対湿度、露点温度、飽差（VPD） | ADDRはLow。気温と相対湿度を同時に読み、露点と飽差を計算します。 |
| [Sensirion SCD41](https://sensirion.com/products/catalog/SCD41) | I²C 0x62 | 二酸化炭素（CO₂） | I²Cアドレス0x62。単発測定モードでCO₂をppm単位で読みます。 |
| [METER ATMOS 41 Gen 1](https://publications.metergroup.com/Integrator%20Guide/18171%20ATMOS%2041%20Integrator%20Guide.pdf) | SDI-12 | 日射強度、雨量（測定期間）、降雨強度、風速、風向、気温、気圧、相対湿度、飽差（VPD）、露点温度 | 水平に取り付け、方位マークを真北へ。連続給電します。雨量は前回読取以降の積算、降雨強度はその区間の平均です。 |

## 光・日射

| 型番・用途 | 接続 | 測れる項目 | 設置時に確認すること |
|---|---|---|---|
| [ROHM BH1750FVI](https://cdn.velleman.eu/downloads/29/infosheets/bh1750fvi-e_datasheet.pdf) | I²C 0x23 | 照度 | ADDRはLow。遮光窓のない状態の照度をlxで読みます。 |
| [Apogee SQ-110（Original）](https://www.apogeeinstruments.com/sq-110-ss-sun-calibration-original-quantum-sensor/) | ADS1115 A0〜A3 | 光合成光量子束密度（PPFD）、日積算光量（DLI） | センサーの正出力をADS1115の選択端子、負側をGNDへ。Originalの工場係数5 µmol/m²/s/mVを使用します。日積算は連続観測した日の経過分です。 |
| [Apogee SP-110](https://www.apogeeinstruments.com/content/SP-110-manual.pdf) | ADS1115 A0〜A3 | 日射強度 | センサーの正出力をADS1115の選択端子、負側をGNDへ。係数5 W/m²/mVの仕様を選びます。 |
| [Lite-On LTR-390UV-01](https://learn.adafruit.com/adafruit-ltr390-uv-sensor) | I²C 0x53 | 紫外線指数 | I²CのUVSモードで測ります。遮光窓を通さない条件の紫外線指数です。 |
| [Kipp & Zonen CSD3](https://s.campbellsci.com/documents/eu/manuals/csd3.pdf) | ADS1115 A0〜A3 | 日照時間 | Sunshine Indication出力（0/1 V）をADS1115へ。計器の電源と取付角は説明書に合わせます。 |

## 水・灌水・養液

| 型番・用途 | 接続 | 測れる項目 | 設置時に確認すること |
|---|---|---|---|
| [DS18B20（水温・防水プローブ）](https://www.analog.com/media/en/technical-documentation/data-sheets/ds18b20.pdf) | 1-Wire | 水温 | 外部給電3線式の防水プローブ1本。DQをAUX1へ、DQと3.3 Vの間に4.7 kΩを接続します。 |
| [MaxBotix MB7040（水位・タンク）](https://maxbotix.com/products/mb7040) | I²C 0x70 | 水位、タンク残量 | 下向きに固定し、取付高さと満水時の水深を入力します。水面まで21 cm以上の余裕を確保します。 |
| [DFRobot SEN0217](https://wiki.dfrobot.com/sen0217) | パルス | 流量、積算流量 | 指定電源で給電し、パルスを3.3 Vにレベル変換してAUX2へ。流向の矢印を合わせます。積算はこの子機の計測開始からです。 |
| [DFRobot SEN0257（1.6 MPa）](https://wiki.dfrobot.com/sen0257) | ADS1115 A0〜A3 | 灌水圧力 | 5 V給電。出力を等しい抵抗の1/2分圧器でADS1115へ。0.5–4.5 V仕様のゲージ圧です。 |
| [Atlas EZO-pH](https://files.atlas-scientific.com/pH_EZO_Datasheet.pdf) | I²C 0x63 | 水・養液pH | pH電極と絶縁キャリアを使い、標準液で校正した回路をI²Cモードで接続します。 |
| [Atlas EZO-EC](https://files.atlas-scientific.com/EC_EZO_Datasheet.pdf) | I²C 0x64 | 水・養液EC | ECプローブのセル定数と校正を確認。ECだけを出力する設定で接続します。µS/cmをmS/cmに換算します。 |
| [Atlas EZO-DO](https://files.atlas-scientific.com/DO_EZO_Datasheet.pdf) | I²C 0x61 | 溶存酸素 | 校正したDO電極と絶縁キャリアを接続。出力はmg/Lのみを選び、温度・塩分・気圧補正を使用条件に合わせます。 |
| [Atlas EZO-ORP（水用電極）](https://files.atlas-scientific.com/ORP_EZO_Datasheet.pdf) | I²C 0x62 | 水の酸化還元電位 | 水用ORP電極を絶縁キャリアへ。I²Cモードで比較電極に対するmVを読みます。 |
| [Endress+Hauser CUS52D + Liquiline CM442](https://www.endress.com/en/field-instruments-overview/liquid-analysis-product-overview/turbidity-sensor-turbimax-cus52d) | 4–20 mA → ADS1115 | 濁度 | CM442の電流出力を濁度・NTU・4–20 mAに設定。校正された計器の両端の設定値を入力します。 |
| [ELMETRON CC-421（NaCl塩分・電流出力版）](https://elmetron.com.pl/CC-421-eng.html) | 4–20 mA → ADS1115 | 水中塩分 | NaCl換算g/L表示の機種を使用し、4–20 mAの出力範囲を本体と揃えます。 |
| [Hach NITRATAX plus sc + sc200](https://my.hach.com/nitrate-and-nitrite-sensors/nitratax-sc-nitrate-sensors/family?productCategoryId=59429635922) | 4–20 mA → ADS1115 | 硝酸態窒素 | sc200の出力をNO₃-N・mg N/L・4–20 mAに設定します。硝酸イオンmg/Lとは換算が異なります。 |

## 作物・生育

| 型番・用途 | 接続 | 測れる項目 | 設置時に確認すること |
|---|---|---|---|
| [Melexis MLX90614（3 V・単視野）](https://www.melexis.com/en/product/mlx90614/digital-plug-play-infrared-thermometer-to-can) | I²C 0x5a | 葉温 | 3 V品のSDA/SCLを接続。葉が視野全体を占める位置で、物体温度レジスタを読みます。 |
| [Campbell Scientific LWS](https://s.campbellsci.com/documents/af/manuals/manuals/lws.pdf) | ADS1115 A0〜A3 | 葉面濡れ時間 | 規定の安定化励起電源とADS1115を使います。設置場所で確認した濡れ判定電圧を入力します。時間は連続観測した当日の合計です。 |
| [MaxBotix MB7040（草丈）](https://maxbotix.com/products/mb7040) | I²C 0x70 | 草丈 | 作物の真上に固定。地表までの高さを入力し、葉の上面までの距離を差し引きます。 |
| [Bio Instruments SD-5M（Series 3000・4–20 mA）](https://phyto-sensor.com/manuals/M-series/SD-xM-Stem-Microvariations-Sensors-Manual-series-3000.pdf) | 4–20 mA → ADS1115 | 茎径 | 取り付け時の茎径と、そのときの送信器電流を入力します。以降は変位を基準径に足します。 |
| [Bio Instruments FI-SM（Series 3000・4–20 mA）](https://phyto-sensor.com/manuals/M-series/FI-xM-Fruit-Growth-Sensors-Manual-series-3000.pdf) | 4–20 mA → ADS1115 | 果実径 | 4–20 mA・直径7–45 mm仕様のFI-SMを接続します。 |
| [Implexx IX-SF30-G2](https://www.implexx.io/wp-content/uploads/2025/07/IX-SF30-Manual-Implexx-Sap-Flow-Sensor-ver-July-2025.pdf) | SDI-12 | 樹液流量 | 樹種・木部寸法を計器側に設定。計器のSapFlowTotal（L/h）と入力した樹液密度から質量流量を求めます。 |
| [METER SRS-Ni + SRS-Nr（NDVIペア）](https://www.metergroup.co.jp/product/pdf/SRS-N%20Integrators%20Guide.pdf) | SDI-12 2台 | 植生指数（NDVI） | 入射用Niをアドレス0で上向き、反射用Nrをアドレス1で下向きに接続。赤・近赤外の上下4測定を使います。 |
| [LAUMAS TLB4（作物はかり・電流出力版）](https://www.laumas.com/en/product/tlb4-digital-analog-weight-transmitter-rs485/) | 4–20 mA → ADS1115 | 作物・培地の重量 | 校正済みロードセルをTLB4に接続し、重量kgの4–20 mA出力範囲を入力します。 |

## 畜舎・貯蔵・設備

| 型番・用途 | 接続 | 測れる項目 | 設置時に確認すること |
|---|---|---|---|
| [Dräger Polytron 8100 EC（NH₃）](https://www.draeger.com/en-us_us/Products/Polytron-8100) | 4–20 mA → ADS1115 | アンモニア濃度 | 対応するDrägerSensorを装着した校正済み計器の4–20 mA測定出力と、表示レンジを使います。 |
| [Dräger Polytron 8100 EC（H₂S）](https://www.draeger.com/en-us_us/Products/Polytron-8100) | 4–20 mA → ADS1115 | 硫化水素濃度 | 対応するDrägerSensorを装着した校正済み計器の4–20 mA測定出力と、表示レンジを使います。 |
| [Dräger Polytron 8100 EC（O₂）](https://www.draeger.com/en-us_us/Products/Polytron-8100) | 4–20 mA → ADS1115 | 酸素濃度 | 対応するDrägerSensorを装着した校正済み計器の4–20 mA測定出力と、表示レンジを使います。 |
| [Sensirion SPS30](https://sensirion.com/products/catalog/SPS30) | I²C 0x69 | 微小粒子（PM2.5） | 5 Vで給電。SELをGNDにしてI²Cを選択し、SDA/SCLは3.3 Vにプルアップします。 |
| [CWE TC-1000（動物用温度モニター出力）](https://cwe-inc.com/sites/default/files/2025-01/tc-1000_instruction_manual_2023.pdf) | ADS1115 A0〜A3 | 家畜体温 | 専用プローブを使う計器のTEMPERATURE MONITOR出力を、1/2分圧してADS1115へ。25〜45 °Cの測定範囲で計器の温度を読みます。 |
| [LAUMAS TLB4（家畜はかり・電流出力版）](https://www.laumas.com/en/product/tlb4-digital-analog-weight-transmitter-rs485/) | 4–20 mA → ADS1115 | 家畜体重 | 畜産はかりの校正済みTLB4を使用し、重量kgの4–20 mA範囲を入力します。 |
| [Hydronix Hydro-Mix XT](https://www.hydronix.com/products/hydro-mix-xt/) | 4–20 mA → ADS1115 | 穀物水分 | 対象の穀物で材料校正し、出力を水分%・4–20 mAに設定。本体の換算範囲を入力します。 |
| [DS18B20（穀温プローブ）](https://www.analog.com/media/en/technical-documentation/data-sheets/ds18b20.pdf) | 1-Wire | 穀温 | 穀物に適した保護管の外部給電3線式プローブを1本接続。DQと3.3 Vの間に4.7 kΩを入れます。 |
| [TI INA219（R100・直流電力）](https://www.ti.com/lit/ds/symlink/ina219.pdf) | I²C 0x40 | 消費電力 | 0.1 Ωシャント搭載基板。低電圧DC負荷側のバス電圧とシャント電圧から電力を求めます。 |
| [Adafruit 375（磁気開閉スイッチ）](https://www.adafruit.com/product/375) | 無電圧接点 | 開閉状態（開=1） | 無電圧接点の2本をAUX2とGNDへ。磁石が近いと閉、離れると開（1）です。 |
