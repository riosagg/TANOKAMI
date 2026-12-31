# <img src="public-site/images/tanokami.png" alt="" width="42" height="42"> TANOKAMI｜農場の測定データを手元のPCで管理

TANOKAMIは無料のOSS（オープンソースソフトウェア）です。畑やハウスのセンサーから届く測定値をPCに記録します。ESP32にセンサーをつなぎ、土壌水分や気温、照度、水温などの変化をブラウザーで確認できます。

**測定履歴は手元のPCに保存します。** 回答と資料検索の両方を同じPCで行えば、測定値や栽培資料をクラウドに送らずに[ローカルAIに相談](WINDOWS_SETUP.md#測定値や資料をクラウドに送らずに相談する)できます。

**[公式サイト](https://tanokami.tooluu.co.uk/)**　·　[English](https://tanokami.tooluu.co.uk/en/)　·　[画面付き導入ガイド](GETTING_STARTED.md)　·　[対応センサーを検索](https://tanokami.tooluu.co.uk/sensors/)　·　[測定値の見方](https://tanokami.tooluu.co.uk/data/)　·　[ソースから試す](#ソースから試す)

**[ベータ3.1のソースと変更点](https://github.com/riosagg/TANOKAMI/releases/tag/v1.0.0-beta.3-source.1)**　記録のある独自項目は、子機から取り外しても残ります。過去の記録があるIDは、別の項目に使い回せません。[表示言語の切り替え方](#ダッシュボードを英語で使う)

**English**　[Get started](https://tanokami.tooluu.co.uk/en/guide/#source) · [Dashboard tour](https://tanokami.tooluu.co.uk/en/guide/#screens) · [English screenshot](public-site/images/en/dashboard.png)

Open **Settings → Sampling & display → Language** to choose English or Japanese. The dashboard asks the AI to reply in the same language. Custom measurements with records remain available after removal from a node. An ID referenced by older records cannot be reused for another measurement. Beta 3 databases and backups still work. To upgrade from Beta 2 or the older HTTP release, stop the receiver and migrate to a new file. Keep the original database. [Migration steps](#beta-31-upgrade). Beta 3.1 includes source code only. The Windows installer is still in preparation. [Preview Windows setup in English](https://tanokami.tooluu.co.uk/en/guide/#install).

![TANOKAMIの概要画面。1台の子機から届いた7項目、前日との比較、24時間の水分と地温の推移](public-site/images/dashboard.png)

*ほうれん草を例に、土壌計の7項目を表示した試験画面です。測定値は模擬データです。子機やセンサーがなくてもダッシュボードを開けます。*

## はじめる前に

**Windows 11 x64向けの署名済みインストーラーは公開準備中です。** GitHubの「Code → Download ZIP」と「Source code」は開発用です。Windows版の一般配布には署名と別PCでの実機確認が残っています。[ベータ版の案内と制約](WINDOWS_BETA_RELEASE.md)

| やりたいこと | 最初に開くページ |
|---|---|
| 公開中のソースから試す | [Go版を起動する](#ソースから試す) |
| Windows用の配布ファイルを持っている | [画面付き導入ガイド](GETTING_STARTED.md) · [コマンドで導入](WINDOWS_SETUP.md#コマンドで新規導入する場合) |
| Wi-Fiで最初の1台をつなぐ | [機材と接続手順](GETTING_STARTED.md#子機をつなぐ準備) · [対応基板と初期配線](firmware/README.md#対応範囲と初期配線) |
| Linux・macOSに導入する | [OS別の導入手順](P6_RELEASE.md#ユーザーごとのインストール) · [コマンド一覧](P6_RELEASE.md#ターミナルだけで管理する) |
| 使っている環境を管理する | [バックアップ・復元](WINDOWS_SETUP.md#データ管理) · [受信機と子機の更新](WINDOWS_SETUP.md#すでに使っている場合) · [削除](WINDOWS_SETUP.md#アンインストール) |

## センサーの選び方

[センサーカタログ](firmware/SENSOR_MODELS.md)には、土壌・気象・光・水・作物・畜舎や設備の6分野で、**42通りの機種・用途**に合わせた読み取り設定があります。

TANOKAMIは、露点などの計算値を含めて**59項目**を扱える設計です。多くの項目はまだ実機で確認していません。

Go版では、登録した独自項目も［時系列］でグラフにしたり、CSV・JSONに書き出したり、AIへの相談に使ったりできます。項目名を登録しただけでは測定は始まりません。子機がセンサーから値を読み取り、登録した単位で送信する必要があります。

塩分に対応しない7項目の土壌計では、受信機が塩分の欄に届いた「0」を集計から外します。履歴のCSVでは塩分の欄が空になり、AI相談にも使いません。塩分に対応する土壌計では、［子機とセンサー］で塩分も登録してください。対応する項目で測った「0」は記録に残ります。

［子機とセンサー］で子機を選び、［センサー構成の履歴］を開くと、項目の追加や取り外し、読み取り設定の変更を新しい順に確認できます。測定値が後から届いても、履歴やCSV、AI相談では測定時の構成を使います。例えば、塩分を測れる土壌計に交換しても、以前の土壌計が送った塩分欄の「0」は空欄のままです。

### Beta 3.1 upgrade

**受信機の更新と旧版からの移行**

ベータ3のDBはそのまま使えます。バックアップの形式は `TANOKAMI/2` のままです。旧形式の `TANOKAMI/1` も復元できます。子機のファームを更新する必要はありません。

ベータ2または旧HTTP版からの移行は、**センサーを交換する前**に行います。移行時の構成を過去の測定に適用します。以前の交換日時や削除済みの項目名は復元できません。

1. 旧受信機を停止し、DBと設定の控えを別に保管します。
2. ソースのルートで次のコマンドを実行します。パスは実際の絶対パスに置き換え、出力には新しいファイル名を指定します。
3. 成功したら、従来の起動設定の `-db` を新しいDBに変更して起動します。履歴、子機、設定を確認してから測定を続けます。失敗した場合は元のDBを旧受信機で開きます。

```sh
go -C go run ./cmd/tanokami -db "/path/to/old.db" -migrate-db-to "/path/to/new.db"
```

For Beta 2 and legacy HTTP receivers, stop the receiver and save the database and settings **before changing sensors**. Run the command above with absolute paths and a new output filename. Start the new receiver with the same settings and `-db` pointing at the verified copy. Check history and settings. If migration fails, restart the old receiver with the original DB. Older readings use the configuration at migration. Earlier change dates and deleted names cannot be reconstructed. Beta 3 needs no conversion.


受信機の[自動テスト](go/internal/api/measurement_catalog_test.go)では、組み込み59項目と独自1項目に別々のテスト値を送り、履歴、CSV、AI相談用の集計値が元の値と一致することを確認します。センサーの精度や実機との通信は、機種ごとに確認が必要です。

| 確かめたいこと | センサーの例 | 測定項目の例 |
|---|---|---|
| ハウス内の環境 | 温湿度計、照度計、CO₂センサー | 気温、相対湿度、照度、CO₂濃度 |
| 水耕栽培の養液の状態 | 水温計、pH計、EC計 | 水温、養液のpH、電気伝導度 |
| 作物の生育 | 葉温計、茎径計 | 葉の温度、茎の太さ |

同じ項目を測る製品でも、読み取り方が異なります。購入前に型番、出力方式、電源、必要な変換器を確認してください。カタログには実機での検証が済んでいない機種も含まれます。

一覧にない機器でも、対応するWi-Fi子機でModbusの1レジスタやADS1115のアナログ入力から値を読める場合は、[読み取り方法を手動で設定](firmware/README.md#試し読みの対応範囲)できます。独自の通信手順が必要な機器には、子機のプログラムに対応処理を追加する必要があります。

### 子機の読み取り設定と画面の表示数

対応する子機1台の[読み取り設定](firmware/README.md#読み取り設定の空き枠)は**最大16枠**です。登録方法によって使う枠数が変わります。

| 登録方法 | 使う枠数 | 土壌計の7項目を登録する例 |
|---|---|---|
| 型番から | 1型番で1枠 | 1枠 |
| 自動検出・試し読み | 選んだ1項目につき1枠 | 7枠 |
| 項目だけを追加 | 0枠 | 子機がすでに送っている値を表示 |

［センサーを追加］で空き枠を確認できます。旧版や版を確認できていない子機は8枠です。設定の合計が768バイトを超える場合や、接続先が重複する場合は、空き枠があっても登録できません。

概要画面の[お気に入り](WINDOWS_SETUP.md#概要で測定項目を選ぶ)には子機ごとに**最大8項目**を表示できます。表示から外した項目も測定と記録は続き、履歴をCSVに出力できます。

## 測定データの保存先とAIの選び方

Go版の受信機はPC内のSQLiteに測定履歴を保存します。測定とグラフ表示にAIやクラウドの契約は不要です。Windows版でLAN受信を有効にすると、同じLANの端末からログインせずに測定値を閲覧できます。自分で管理するネットワークで使い、端末に受信PCの証明書を設定してください。Linux・macOSのユーザー別インストールでは、LANは子機からの受信に使い、画面は受信PCで開きます。手動起動時の公開範囲は待受設定によります。

Windows版では、別の端末から設定を変更するときに[管理パスワード](WINDOWS_SETUP.md#管理パスワードを設定する)でログインします。[外出先からのアクセス](WINDOWS_SETUP.md#外出先からスマホで開く)に使うTailscale連携は試験機能です。初期状態ではオフで、スマホとの実機接続は未確認です。

- **ローカルAIで相談する**　受信PCでLM StudioやUnsloth Studioなどを使ってモデルを動かします。資料検索にはキーワード検索か、同じPCで動く埋め込み用モデルを選びます。[設定手順](WINDOWS_SETUP.md#測定値や資料をクラウドに送らずに相談する)
- **外部サービスを使う**　回答先と資料の検索先は別々に選べます。外部の検索サービスを使うと、資料の登録や再索引の際にも本文を送ります。[AI相談の送信範囲](WINDOWS_SETUP.md#回答用と資料検索用のモデルを分ける)と[天気の取得に使う地点情報](WINDOWS_SETUP.md#屋外の天気)を確認してください。

欠測はゼロと区別します。TANOKAMIでは、土壌計の窒素・リン・カリウムと塩分をEC由来の参考値として扱います。土壌pHも参考値です。プログラムが測定値を登録済みのしきい値と比べてアラートを表示します。水やりや施肥の要否は判定しません。

<details>
<summary>子機の追加、Wi-FiとLoRaの対応範囲</summary>

［子機とセンサー］で子機を選び、［センサーを追加］を押します。［測定項目から］では「成分量」で窒素・リン・カリウム、「明るさ」で照度を探せます。対応するWi-Fi子機では、[型番が分からない機器を試し読み](firmware/README.md#型番が分からない機器を試し読みする)して、必要な項目だけをまとめて登録できます。例えば、対応する温湿度計では気温と相対湿度を選べます。

一覧にない項目は［新しい測定項目を作成］で名前と単位を登録します。実際に測るには、子機がその機器の出力を読み取り、値を送信できる必要があります。

ダッシュボードの［導入ガイド］では、カタログから機種を選べます。新規登録でも後付けでも、［標準配線例を見る］から選択中の型番の例を別タブで開けます。複数の型番を登録する際は、測定項目や端子、アドレスの重複を確認します。電源容量や実際の配線は現物で確認してください。実機が手元にないときは受信の見本も使えます。[導入設計と実機での完成条件](SENSOR_SETUP_DESIGN.md)

標準のDIOで起動する **Wi-Fi子機（ESP32-C3 4・8 MB、ESP32-S3 4・8・16 MB）** が対象です。対応する基板では、ChromeまたはEdgeで受信機のダッシュボードを開き、USBポートを選ぶと、チップと容量に合わせて共通ファームを書き込めます。初回受信後に［子機とセンサー］→［センサーの接続ピン］でGPIOを変更できます。Arduino CLIは不要です。共通ファームを書き込み済みの場合は、USBをいったん外し、下記の手順で［書き込み済み］を選びます。[共通ファームの配布と確認](firmware/README.md#esp32-c3とs3の共通ファーム)

受信機のあるWindows PCで［子機とセンサー］→［＋ 子機を追加］を開きます。型番と配線を確認し、画面の案内が出てから新しい子機をUSBで接続してください。Wi-Fiは保存済みの設定を再利用できます。LoRaでは初回に続けて中継機を接続します。2台目以降は登録した中継機を選べます。実機が手元にない場合は、同じページの［Wi-Fiの操作見本］で試せます。[Windowsでの書き込み](firmware/README.md#windowsのusbセットアップ)

E220のUSB設定版は、受信機が子機と中継機に鍵を設定します。複数子機の無線通信と中継機の更新は実機未試験です。[LoRa実機の簡単セットアップ](firmware/E220_SETUP.md#ダッシュボードからのusbセットアップ)

</details>

### ダッシュボードを英語で使う

［設定］→［更新間隔と表示］→［表示言語 / Language］で［English］を選びます。選ぶと画面が再読み込みされ、次のAI相談から英語で回答するようモデルに伝えます。日本語に戻すには、［Settings］→［Sampling & display］→［Language］で［日本語］を選びます。

初期値は［自動］です。ブラウザーの優先言語が日本語なら日本語、それ以外なら英語で表示します。言語の選択は接続先ごとにブラウザーに保存されます。別の端末の設定や、登録した圃場名・作物名、過去の会話は変わりません。画面の翻訳には受信機に同梱した辞書を使います。

## 開発と配布

[API契約](API_CONTRACT.md) · [配布版の作成](P6_RELEASE.md) · [セキュリティと非公開の報告](SECURITY.md) · [MITライセンス](LICENSE) · [外部ライブラリ](THIRD_PARTY.md)

不具合や改善案を送る前に[報告の手順](CONTRIBUTING.md)をご覧ください。

### ソースから試す

Go版の開発には [go.mod](go/go.mod) に記載されたGoと、SQLiteのDBを作成できる作業フォルダーが必要です。リポジトリのルートから実行します。

```sh
cd go
go test ./...
go run ./cmd/tanokami -addr 127.0.0.1:8000 -mockup ../mockup -db ./dev.db
```

起動後は [このPCのダッシュボード](http://127.0.0.1:8000/) を開きます。開発用のDBと測定中のDBは分けてください。終了は Ctrl+C です。

通常のソースビルドは計測データの受信と画面の開発用です。生成済みファーム、秘密鍵、個人の設定は含みません。USB書き込みとOTA配信を含む配布版には専用の生成物が必要です。[配布手順](P6_RELEASE.md)のビルドスクリプトが `tanokami_firmware` タグを指定し、ファームの整合性を検査します。

<details>
<summary>技術資料を開く（構成・開発環境・テスト・API・手動バックアップ・トラブル対処）</summary>

以下には比較用のPython版や手動起動版の手順も含みます。インストーラーで導入した場合は[Windowsの操作手順](WINDOWS_SETUP.md)を参照してください。APIの正本は[API契約](API_CONTRACT.md)です。

## 1. 目的と前提

| 項目 | 内容 |
|---|---|
| 目的 | 選んだセンサーの値を標準で5分ごとに取得し、時刻とともに保存してグラフに表示する |
| 対象 | 子機1台から複数地点まで。センサー構成と作物は子機ごとに選択 |
| 配布版 | Go製受信機。初回セットアップ付きはWindows 11 x64用。手動起動版はWindows・macOS・Linux（amd64 / arm64）用 |
| 比較・開発環境 | Windows 11 / PowerShell 7.6 LTS以上 / Node.js 24 LTS（画面のビルド・検証用） / Python 3.11。FastAPI と uvicorn を使用。テストは標準ライブラリの `unittest` と `urllib.request` |
| 文字コード | ソースはUTF-8。CSVと配布用の「はじめに.txt」「THIRD_PARTY_NOTICES.txt」はBOM付きUTF-8 |
| DB | SQLite（WAL）。Go は通常、実行ファイル横の `data/tanokami.db`、Python は `backend/data/tanokami.db`。パスの指定は `TANOKAMI_DB` |

測定値の保存と品質の区別を優先します。灌水バルブなどの自動制御は行いません。

**実装と検証の範囲**

| 段階 | 状態 |
|---|---|
| PC 側（受信API・SQLite・画面・CSV・アラート・LLM/RAG） | **実装済み**（模擬ノードで検証） |
| ESP32 ファームウェア（センサー読取・Wi-Fi/LoRa送信） | XIAO ESP32C3 と ESP32-S3 のボード定義に対応。子機ごとの設定で通信方式を選ぶ |
| 実機の配線・レジスタ・屋外耐候性 | 機器ごとに確認が必要。屋外での耐候性は保証しない |
| LoRa | E220-900T22S(JP)用の子機・USB中継機ファームを用意。複数子機との無線通信と中継機の更新は実機未試験。[配線と書き込み](firmware/E220_SETUP.md) |
| **Go 版（配布用）** | 移行時にPython版との互換性を検証。以降の追加機能はGo版が対象です。手順は [`P6_RELEASE.md`](P6_RELEASE.md)、計画は [`MIGRATION_GO.md`](MIGRATION_GO.md) |

検討段階の記録は [`農業IoT_試作構成・センサー仕様_2026-11-20.md`](農業IoT_試作構成・センサー仕様_2026-11-20.md) に残しています。

---

## 2. 構成

以下は7項目の土壌計をWi-Fi子機につなぐ場合の構成例です。変換器や通信設定はセンサーに合わせて選びます。

```text
[圃場]
  7-in-1 土壌センサー（RS485 / Modbus RTU・暫定アドレス 0x02・9600 8N1）
        │  A / B（ツイストペア）、センサー用電源は銘板の定格に従う
        ▼
  MAX3485（3.3V RS485 ⇔ UART）
        │  TX / RX / DE
        ▼
  XIAO ESP32C3 または ESP32-S3（Arduino） ← firmware/soil_node/
        │  2.4 GHz Wi-Fi / HTTPS
        ▼
  家庭用ルーター
        │  家庭内 LAN
        ▼
[自宅 PC]
  Go 受信機（tanokami）
    ├─ POST /api/v1/readings   … 子機鍵の照合・計測値の受信・アラート判定
    ├─ SQLite（WAL）           … 実行ファイル横の data/tanokami.db が既定
    ├─ 埋め込み画面            … /index.html
    └─ /api/v1/data.js         … モックアップへ実データを差し込む互換 API
```

ディレクトリ:

```text
go/          現行受信機（cmd/tanokami、internal/ に API・SQLite・画面）
backend/     Python 比較用実装
  app/       config.py（定数・しきい値・作物プロファイル）
             db.py（SQLite スキーマ・クエリ）
             quality.py（品質フラグ算出・純粋関数）
             alerts.py（アラート判定・重複抑止・自動解決）
             main.py（FastAPI ルーティング・静的配信）
  data/      SQLite 実体（gitignore 対象）
firmware/
  soil_node/ XIAO ESP32C3・ESP32-S3 用スケッチ。個別設定は config_local.h
  test_vectors.md  CRC16 とレジスタ換算の検算メモ
mockup/      画面（index / history / alerts / sensors / devices / settings）
tools/       seed_demo.py（デモ履歴投入）、seed_calibrations.py（校正履歴投入）、
             seed_documents.py（RAG 参照資料投入）、simulate_node.py（擬似ノード）
tests/       test_api.py（旧API統合）、test_devices_llm_api.py（子機・校正・LLM・設定 API）、
             test_rag_auth.py（埋め込みの認証と RAG）、test_auth.py（APIキー認証）、
             test_backup.py（バックアップと世代管理）、test_settings_cache.py（設定キャッシュ）、
             test_doc_contract.py（契約と実装の機械照合）、test_alerts_rules.py（判定ロジック）
scripts/     run_dev.ps1 / smoke.ps1 / test.ps1 / backup_db.py /
             register_backup_task.ps1（日次バックアップのタスク登録）
.agents/     スキル（実装・検証・安全・docs・UI の作業手順）
AGENTS.md    AI agent 向けの常時ルール（必須チェック・不変条件・スキル索引）
LESSON.md    実際に起きた失敗から作った再発防止ルール
DECISIONS.md あとから覆すのが難しい判断と、その理由（D-01〜D-19）
MIGRATION_GO.md  Go 移行計画（配布のため。3OS対応・段階計画・検証ゲート）
PLATFORM_SURVEY.md OS 別機能の共通化調査（P6 前の調査・実測にもとづく）
P6_RELEASE.md  配布物の作り方と利用者向け手順（6ターゲット・サービス定義）
REGISTER_MAP_DESIGN.md レジスタマップ登録画面の設計（LoRa 対応・プラグアンドプレイ）
SECURITY_REVIEW_2026-12.md セキュリティレビュー16件の初回記録・追加修正・検証結果
```

---

## 3. クイックスタート

### 3.1 サーバを起動する

以下は手動起動するZIP版と開発用の手順です。Windowsのインストーラーを使った場合は、スタートメニューの［TANOKAMI］を開きます。二重に起動したり、追加でサービス登録したりする必要はありません。

各 OS 用の ZIP を書き込み可能なフォルダに展開します。Windows は展開先で次を実行します。macOS・Linux は `./tanokami` で起動します。

```powershell
.\tanokami.exe
```

同じ PC で `http://127.0.0.1:8000/` を開きます。Go版は手動で起動しても、新しいデータベースには子機や測定履歴が入っていません。実機をつなぐときは、子機鍵と HTTPS を設定して LAN で待ち受けます。[Go 配布版の設定](P6_RELEASE.md#43-子機を-https-で受ける)

Python 版で互換確認する場合は、セキュリティ更新済みの Python 3.11（確認版3.11.18）で仮想環境を作成し、有効化してから `python -m pip install --only-binary=:all: -r backend/requirements-dev.txt` で[比較用の依存パッケージ](backend/requirements-dev.txt)を導入します。Go版の利用者には不要です。リポジトリ直下で次のいずれかの方法で起動します。

```powershell
python -m uvicorn backend.app.main:app --host 127.0.0.1 --port 8000
# ログを残してバックグラウンドで起動する場合
pwsh -File scripts/run_dev.ps1 -Port 8010 -Db backend/data/dev.db
# この方法で起動したサーバを止める場合
pwsh -File scripts/run_dev.ps1 -Port 8010 -Stop
```

### 3.2 疎通を確認する

Go 配布版を既定設定で起動したら、同じ PC から次を実行します。`"ok":true` が返れば受信機と DB が動作しています。

```powershell
curl.exe --fail --silent --show-error http://127.0.0.1:8000/api/v1/health
```

開発時は、使い捨て DB のローカル検証用サーバに対して `pwsh -File scripts/smoke.ps1 -BaseUrl http://127.0.0.1:8020` を実行できます。この確認は模擬計測を1件書き込み、履歴・CSV・画面など計8項目を検査します。

### 3.3 開発用の DB にデモ履歴を投入する

```powershell
# 開発用の PowerShell で、使い捨て DB と過去データの許可を設定する（契約 §4.1）
$env:TANOKAMI_DB = Join-Path (Resolve-Path .) 'logs/tmp/demo.db'
$env:TANOKAMI_ALLOW_BACKFILL='1'
python -m uvicorn backend.app.main:app --host 127.0.0.1 --port 8011
```

別の PowerShell をリポジトリ直下で開き、同じポートにデモデータを送ります。

```powershell
$demoUrl = 'http://127.0.0.1:8011'
# 12 台 × 直近 7 日 × 10 分間隔。冪等（同じデータは duplicate で弾かれる）
python tools/seed_demo.py --base-url $demoUrl
python tools/seed_demo.py --base-url $demoUrl --days 3 --node-interval 600 --dry-run
```

デモ画面は `http://127.0.0.1:8011/` で開きます。`TANOKAMI_ALLOW_BACKFILL` が無いと、過去の `timestamp` はサーバ受信時刻に丸められます。
シーダは `/api/v1/meta` の `backfill_allowed` を見て、無効なら起動し直すよう案内します。

> **実装メモ（デモ投入の仕組み）**: シーダは各レコードに `timestamp`（測定時刻）と `received_at`（受信時刻）を入れます。
> `received_at` は **`TANOKAMI_ALLOW_BACKFILL=1` のときだけ**受理され、過去の受信時刻として保存されます。
> `received_at` を明示したレコードは「履歴の後流し込み（アーカイブ）」として扱い、リアルタイムのアラート判定は走らせません。
> シーダは各ノードの最後の 1 件だけ `received_at` を付けずに送り、いま届いた状態（`status` と計測値アラート）を作ります。
> 実機のファームウェアは `received_at` を送らないため、通常の受信はこの分岐に入りません。

画面の確認ポイント:

| 画面 | URL | 見るもの |
|---|---|---|
| ダッシュボード | `/index.html` | ヘッダのピルが「実データ」になっている（`TANOKAMI_LIVE`） |
| 時系列 | `/history.html` | 実データの波形、欠測バケットが線から抜けている |
| アラート | `/alerts.html` | `未確認 / 対応中 / 解決済み` の遷移、`対応中にする` で ack が飛ぶ |
| 子機とセンサー | `/sensors.html` | §3.4 で投入した校正履歴、子機・センサーの追加削除が DB に保存されること |
| LLM設定 | `/llm.html` | 既定はローカル（LM Studio）。接続テストは実API、プレビューは RAG 付きの実回答 |
| 設定 | `/settings.html` | 圃場名・目安帯・しきい値を編集。保存するとアラート判定に即反映される |

**「更新間隔」の扱い**: 圃場の設定値は**新しく登録される子機の初期値**です。稼働中の子機をまとめて変えるには、
「この間隔を稼働中の全子機に適用」ボタンを押します（`apply_interval_to_devices: true` を明示送信）。
この値は通信停止アラートの判定間隔（`max(3 × 間隔, 15分)`）に効きます。

### 3.4 校正履歴と参照資料を投入する（子機とセンサー／LLM設定画面用）

```powershell
$demoUrl = 'http://127.0.0.1:8011'
python tools/seed_calibrations.py --base-url $demoUrl            # 12台・14件のデモ校正履歴（冪等）
python tools/seed_calibrations.py --base-url $demoUrl --dry-run  # 計画だけ表示
python tools/seed_calibrations.py --base-url $demoUrl --reset    # 既存件数を表示してから投入

python tools/seed_documents.py --base-url $demoUrl               # RAG 用の参照資料3件（冪等）
python tools/seed_documents.py --base-url $demoUrl --dry-run
```

`sensors.html` の「校正を記録」で追加した履歴は DB（`calibrations` テーブル）に**追記のみ**で保存され、
`GET /api/v1/calibrations.csv` で書き出せます。記録すると `calibrated_at` が更新され、
品質フラグ（`calibration_expired`）と校正期限アラートも即時に見直されます。

### 3.5 ローカル LLM（LM Studio）で LLM設定画面を使う

Go版の[測定履歴](WINDOWS_SETUP.md#測定履歴のグラフを比べてaiに相談する)では、最大6項目を重ねたり、上下に並べたりして比べられます。重ね合わせで単位が3種類以上になると、項目ごとに縦軸を0〜100に正規化します。マウスを合わせると、選んだ単位で値を確認できます。［このグラフをAIに相談］で表示中の項目、対象、期間、集計間隔を引き継げます。概要のグラフは従来どおり2項目です。

Go版の[概要のAI相談](WINDOWS_SETUP.md#測定値を見ながらaiに相談する)では、質問に応じて測定履歴の期間を自動で選びます。手動では1〜90日を指定でき、グラフと送信する集計が連動します。2日以上では直近24時間の詳しい変化も渡します。[登録資料の自動・手動選択、ファイル添付と履歴の再開](WINDOWS_SETUP.md#資料を選ぶ相談を再開する)も同じ画面で行えます。文字を選択できるPDFはそのまま登録・添付でき、回答に使われた箇所は参照元のページ番号から確認できます。

測定履歴と概要のAI相談では、Go版の受信機が時間枠ごとの平均値から増減と主な転換点を計算します。土壌水分が20%から19%に下がった場合、差は1ポイントです。最初と最後の値が同じでも、途中で下がってから上がった場合は、その変化も伝えます。計算には選択した項目と期間の記録だけを使います。

測定履歴で［このグラフをAIに相談］を選ぶと、受信機が選択した全項目の測定結果を表示します。AIは変化の解釈を「AIの考察」にまとめます。AIが数値を書き足した場合は、その考察を表示しません。ローカルAIの場合に限り、受信機が変化の傾向だけを渡して、グラフ全体の読み方をもう一度尋ねます。

Go 版では **LLM設定 → センサーデータ → 期間 → 最新値＋過去の推移** を選んで保存すると、期間を個別指定しない従来のチャットAPIにも測定履歴を渡します。選択した子機・項目ごとに、最新値と現在の判定、直近24時間の時間別平均、直近7日の日付別集計、最大30日の実測分の平均・最低・最高を使います。対象の最初と最後の有効な測定日時と、その間の時間を伝えます。例えば記録が前夜から14時間分しかなければ、AIに渡す実測期間もその14時間です。履歴の送信をやめるには「最新値」「そのまま」に戻して保存します。接続先をクラウドに切り替える際は、期間と送信項目を確認してください。

Go版のAI相談では、測定記録と資料の記述、一般的な知識を分けて答えるようにAIに指示しています。実際の回答はモデルや設定によって変わります。数値や引用は測定記録や資料の原文と照らし合わせてください。［LLM設定］のプロンプトを編集すると、保存前でもプレビューで試せます。

**Go版でUnsloth Studioを使う場合**は、受信機と同じPCのUnsloth Studioでモデルを読み込みます。［LLM設定］→［ローカル］→［Unsloth Studio］を選び、エンドポイントを `http://127.0.0.1:8888/v1` にします。［モデルを取得］を押し、一覧から使うモデルを選んで［変更を保存］を押してください。読み込むモデルを変えたら、もう一度［モデルを取得］を押します。

この接続はAPIキー不要のローカルサーバー用です。推論設定はUnsloth Studio側で調整します。接続テストはモデル一覧を確認するので、実際の回答は保存後にチャットで確認してください。資料検索ではキーワード検索を使い、埋め込み用モデルを別に設定するとベクトル検索も併用できます。

既定は**ローカル接続（LM Studio + `ternary-bonsai-2.5-27b`）**です。インターネットもAPIキーも要りません。

```powershell
# 1) LM Studio でサーバを開始（OpenAI 互換: 既定 1234 番）
#    model: ternary-bonsai-2.5-27b をロードしておく

# 2) サーバから疎通確認
curl.exe -s -X POST http://127.0.0.1:8000/api/v1/llm/test -H "Content-Type: application/json" -d "{}"

# 3) 参照資料を入れて、画面の「プレビュー」で実回答を確認
python tools/seed_documents.py
```

クラウド（OpenAI / Anthropic / Google Gemini / Azure）を使う場合は、**APIキーをサーバの環境変数**に入れて起動します
（DB・画面には保存しません）。

```powershell
$env:TANOKAMI_LLM_KEY_OPENAI='sk-...'        # OpenAI
$env:TANOKAMI_LLM_KEY_ANTHROPIC='sk-...'     # Anthropic
$env:TANOKAMI_LLM_KEY_GOOGLE='AIza...'       # Google Gemini
python -m uvicorn backend.app.main:app --host 127.0.0.1 --port 8000
```

Go版は［LLM設定］の［追加資料］→［検索設定］で、[回答用と資料検索用のモデルを分けられます](WINDOWS_SETUP.md#回答用と資料検索用のモデルを分ける)。AI相談・天気相談・プレビューはキーワードとベクトルの順位を統合する共通処理を使います。回答用モデルを切り替えても資料の再登録や再索引は不要です。

**埋め込みの認証は回答用モデルと分けて設定します。** APIキーが必要なサービスでキーが未設定の場合は、キーワードで検索します。ローカルのLM StudioとOllamaにはAPIキーは不要です。

| プロバイダー | 埋め込みモデル（既定） | 備考 |
|---|---|---|
| LM Studio | `text-embedding-nomic-embed-text-v1.5` | LM Studio にこのモデルを入れておく |
| Ollama | `nomic-embed-text` | 同上 |
| OpenAI | `text-embedding-3-small` | `TANOKAMI_LLM_KEY_OPENAI` が必要 |
| Google | `gemini-embedding-001` | `TANOKAMI_LLM_KEY_GOOGLE` が必要 |
| Azure | `text-embedding-3-small` | デプロイ名に合わせて変更すること |
| **Anthropic** | **なし** | 埋め込みAPIを提供しないため、常にキーワード検索 |

> クラウドの埋め込みモデル名は各社の公開仕様にもとづく既定値で、**API キーが無いため実通信での検証は未実施**です。
> 埋め込みモデルや接続先を変更したときと、旧形式の索引を初めて使うときは `POST /llm/reindex` で再埋め込みしてください
> （次元の違うチャンクは検索対象から自動的に除外されます）。

> **推論型モデルの速度**: `ternary-bonsai-2.5-27b` は本文の前に思考でトークンを使いますが、
> `reasoning_effort` で思考を止められます。実測（同一プロンプト）: 思考あり 35秒 → `reasoning_effort="none"` 9秒。
> 既定は `"none"`（速さ優先）。丁寧さが必要なときだけ `low` / `medium` / `high` に上げてください。
>
> | 条件 | 所要時間 |
> |---|---|
> | 短文脈（約100字・思考なし） | 5.5〜7.3秒（中央値5.8秒） |
> | RAG文脈（約1,300字・出力1,000字・思考なし） | 24〜31秒 |
> | 同じ文脈で出力を300文字に制限 | **4.9秒** |
> | 思考あり（low） | 約130秒（本文が途中で切れることもある） |
>
> 時間の大半は**出力の長さ**で決まります（生成 45〜50 トークン/秒）。待ちが気になるときは
> プロンプトの「回答は300文字以内」のような長さ制限が最も効きます。

### 3.6 テストを実行する

テストは**起動済みサーバを HTTP 経由で叩く**方式です。計測値の POST とアラートの ack を行うため、
デモ用 DB（8000 番）を汚さないよう、使い捨て DB ＋ 別ポートで実行してください。

```powershell
# 使い捨て DB でサーバを立ててテストし、終了時に自動で停止する（推奨）
pwsh -File scripts/test.ps1 -StartServer -Port 8020 -Db "$env:TEMP\tanokami-qa.db"

# 判定ロジックのユニットテストだけ（サーバ不要・DB も作らない）
pwsh -File scripts/test.ps1 -Pattern test_alerts_rules.py

# 既に立ててある検証用サーバを使う場合
$env:TANOKAMI_BASE_URL='http://127.0.0.1:8020'
python -m unittest discover -s tests -v
```

| スクリプト | 主な引数 | 説明 |
|---|---|---|
| `scripts/run_dev.ps1` | `-Port` `-Db` `-Stop` `-NoWait` `-Py` | サーバ起動／既存プロセス検出／停止。ログは `logs/uvicorn_<port>.*.log` |
| `scripts/smoke.ps1` | `-BaseUrl`（または `TANOKAMI_BASE_URL`） | health→POST→nodes→history→csv→alerts→data.js→index の 8 項目。失敗時は非 0 |
| `scripts/test.ps1` | `-Pattern` `-Port` `-Db` `-StartServer` | unittest 実行。`-Db` を渡すとその DB でサーバを起動し、終了時に停止 |

> スクリプトは `uvicorn` を import できる Python を自動で選びます（複数の Python が入っている環境で
> 別ディストリビューションを掴んで `No module named uvicorn` になるのを防ぐため）。
> 明示したいときは `scripts/run_dev.ps1 -Py C:\path\to\python.exe`。

- `tests/test_api.py` は**サーバが無ければ `SkipTest`**（失敗にしない）。接続先は `TANOKAMI_BASE_URL`（既定 `http://127.0.0.1:8020`）。
- 8000 番（デモ用の本番 DB）を指した場合も既定で skip します。意図的に実行するときだけ `TANOKAMI_ALLOW_TESTS_ON_8000=1`。
- `tests/test_devices_llm_api.py` は子機・搭載センサー・種別カタログ・校正・LLM設定・参照資料・設定画面・周期申告・入力制限の API を検証します。
  LM Studio（`127.0.0.1:1234`）でモデルを呼び出せる場合は実際の回答も確認します。モデル未読み込みなどで呼び出せない場合は、該当するテストをスキップします。
- `tests/test_auth.py` は API キー認証を検証します。既存の検証用サーバの設定に依存せず、
  `TANOKAMI_ADMIN_KEY` を設定したサーバを**自前で起動**して 401/200 を確定的に確かめます
  （使い捨て DB・空きポート・ログはファイル出力）。
- `tests/test_backup.py` はバックアップの取得・検証・世代管理・**復旧ドリル**を検証します。サーバ不要で、
  OS の一時ディレクトリに作った小さな SQLite を使います（`backend/data/tanokami.db` は触りません）。
  復旧ドリルは README §6 の手順をそのまま実行し、**戻した DB の中身が一致すること・WAL が残らないこと・
  元の DB が退避されること**を確かめます。開いたままでは復旧できないことも固定しています（手順1の根拠）。
- `tests/test_firmware_vectors.py` はファームウェアの検算を固定します。サーバ不要で、
  `firmware/test_vectors.md` の CRC・換算・測定範囲・送信 JSON を実行可能なテストにしたものです。
  **`soil_node.ino` / `config.h` の定数や換算式が変わったら落ちる**ので、スケッチと文書の
  片方だけを直す事故を防げます。送信 JSON の最悪長が `PENDING_PAYLOAD_MAX` に収まることも検査します。
- `tests/test_rag_auth.py` は埋め込みAPIの認証を検証します。偽の `/embeddings` サーバを
  ローカルに立てて、実際に送られるヘッダを検査します（外部のクラウドへは通信しません）。
- `tests/test_settings_cache.py` はリクエスト単位の設定キャッシュを検証します。サーバ不要で、
  スコープ内で DB 接続が減ること・スコープ外ではキャッシュしないこと・書き込み後に
  `invalidate()` で新しい値が返ることを確かめます。
- `tests/test_doc_contract.py` は**契約と実装のズレ**を機械照合します。サーバ不要で、
  実装が返す応答キー・しきい値名・上限値が `API_CONTRACT.md` に載っているか、
  書き込み系ルートに認証が付いているかを確認します（`LESSON.md` 1 と 3 の再発防止）。
- `tests/test_alerts_rules.py` はサーバ不要で、`backend.app.alerts` / `backend.app.quality` を直接呼びます。
  DB を使う検証は OS の一時ディレクトリの使い捨て SQLite で行い、`backend/data/tanokami.db` は触りません。
- テストは `soil-qa-*` のような専用の `device_id` を作ります（未登録 ID は自動で仮登録される仕様）。

---

## 4. API 一覧（v1）

Go版で土壌8項目に加えて照度、気温、独自項目などを取得するときは、[共通測定項目の仕様](API_CONTRACT.md#go版の共通測定項目)に沿って `catalog=1` を付けます。例えば `/api/v1/history?catalog=1&hours=24&interval=15` は15分ごとの平均、`/api/v1/history.csv?catalog=1&hours=24` は集計前の測定記録です。

PC 内の既定 URL は `http://127.0.0.1:8000`、子機用には受信機に設定した HTTPS の URL を使います。フィールドの型と認証条件は [API 契約](API_CONTRACT.md) §1・§4 にまとめています。

| メソッド | パス | 用途 |
|---|---|---|
| POST | `/api/v1/readings` | 計測値の受信（単体 or `{"readings":[...]}`・最大 500 件） |
| GET | `/api/v1/readings?device=&limit=` | 生レコード（新しい順） |
| GET | `/api/v1/readings/latest` | 機器別の最終値 |
| GET | `/api/v1/nodes` | 登録した子機ごとの最新値一覧 |
| GET | `/api/v1/nodes/{device_id}` | 1 台の詳細＋24h の min/max/avg/欠測率 |
| GET | `/api/v1/history?hours=&interval=&device=` | 集計済みポイント（昇順・欠測は null 埋め・**最大5000点**） |
| GET | `/api/v1/history.csv?hours=&device=` | 集計前の生レコード（BOM 付き CSV） |
| GET | `/api/v1/alerts?state=open&limit=` | アラート一覧（`open` = unconfirmed + holding） |
| POST | `/api/v1/alerts/{id}/ack` | `{"state":"holding"}` / `{"state":"resolved"}` / `{"state":"unconfirmed"}` |
| POST | `/api/v1/admin/run-monitor` | 監視系アラート（通信停止・電池・校正期限）を即時評価 |
| GET | `/api/v1/health` | `ok / db / devices / readings / alerts_open / server_time / version` |
| GET | `/api/v1/meta` | `measurements`（項目カタログ）・`crops`・`thresholds`・`alert_types`・品質語彙・`sensor`・`backfill_allowed` |
| GET | `/api/v1/data.js` | モックアップ互換（`window.TANOKAMI_DATA` / `TANOKAMI_LIVE = true`） |
| GET/POST/PATCH/DELETE | `/api/v1/devices` 系 | 子機の登録・編集・論理削除（`/devices/{id}`）、センサー搭載（`/devices/{id}/sensors` と `/devices/{id}/sensors/{type}`）、校正の記録（`/devices/{id}/calibrations`） |
| GET | `/api/v1/sensor-types` | センサー種別カタログ（農業用59項目と独自項目） |
| GET | `/api/v1/calibrations` , `/calibrations.csv` | 校正履歴（追記のみ）と CSV 出力 |
| GET/POST | `/api/v1/llm/config` | LLM 設定（プロバイダー・モデル・プロンプト）の読み書き |
| POST | `/api/v1/llm/test` | 接続テスト（実際に接続先へ問い合わせる） |
| POST | `/api/v1/llm/chat` | センサー値＋参照資料（RAG）で回答 |
| GET/POST/PATCH/DELETE | `/api/v1/llm/documents` 系 | 参照資料の取り込み・有効化（`PATCH /llm/documents/{id}`）・削除（`DELETE /llm/documents/{id}`） |
| POST | `/api/v1/llm/reindex` | 全資料の再チャンク・再埋め込み（埋め込みモデルを変えたとき） |
| GET/PATCH | `/api/v1/settings` , `/settings/farm` , `/settings/thresholds` | 圃場設定・アラートしきい値 |
| POST/DELETE | `/api/v1/settings/crops` 系 | 作物プロファイル（目安帯）の追加・更新・削除（`DELETE /settings/crops/{crop}`） |
| GET | `/` , `/index.html` … | `mockup/` の静的配信 |

補足:

- Windows 版では、ダッシュボードの初回起動時に管理パスワードを決められます。別のPCやスマホで設定を保存したり、AIに相談したりするときに使います。LANでの測定値の閲覧にはログインは不要です。[パスワードの変更・再設定](WINDOWS_SETUP.md#管理パスワードを設定する)
- Windows版では、[外出先からスマホで開く](WINDOWS_SETUP.md#外出先からスマホで開く)ためにTailscaleを使えます。受信PCの **設定 → 管理認証 → 外出先からのアクセス** で有効にし、表示されたQRコードをスマホで読み取ります。外出先用のURLでは閲覧にも管理パスワードが必要です。
- 外部ツール向けの管理用APIキーは初回に自動で作られます。受信PCの **設定 → 管理認証 → 詳細設定** でコピー・再発行できます。[管理用APIキーの使い方](WINDOWS_SETUP.md#管理用apiキーを使う)
- 受信機と同じログオン中に Chrome・Edge・Firefox・Brave から受信PCの IPv4 アドレスで直接 HTTPS 接続してください。別端末やプロキシ経由などで照合できない場合は管理鍵が必要です。受信機フォルダーは本人だけが変更できる場所に置き、ユーザーごとの許可設定 `windows-admin.sid` は配布しないでください。
- 読み取りは公開。通常の管理操作には管理鍵、子機の送信には子機ごとの鍵を使います。認証エラーは 401、権限や子機 ID の不一致は 403 です。[認証の契約](API_CONTRACT.md)
- 計測値は float または `null`。文字列・NaN・Inf は 422 で全体を拒否します（部分成功させない）。
- 子機の `bed` / `block` / `note` は長さ（40 / 20 / 300文字）と文字種を制限します。`<` `>` と制御文字は 422。
- 履歴は**最大5000点**。`hours=8760&interval=1` のような要求は 422 で返します（画面の範囲は余裕内）。
- 重複は `(device_id, boot_id, sequence)` で判定。再送は `duplicate: true` を返し二重保存しません。
- `POST /readings` は計測値系（水分・EC・pH）を評価し、監視系（通信停止・電池・校正期限）は
  60 秒ごとのループと `POST /api/v1/admin/run-monitor` が担当します。
- **論理削除した子機からの計測値は 409 で拒否します**（削除したのにデータが増え続けるのを防ぐ）。
  圃場へ戻したときは、同じ `device_id` で `POST /api/v1/devices` すると復帰します。
- **子機が `interval_minutes` を申告すると、通信停止の判定はその値で行われます**（案C）。
  サーバ側の設定値は別に保持するので、設定と実態がずれていれば画面で両方見えます。
  申告しない子機（旧ファーム）は従来どおりサーバ設定値で判定します。

  ```
  判定に使う周期 = 子機の申告値 > サーバ設定値 > 既定値（5分）
  ```

  `interval_minutes=15` を申告した子機は「45分受信が無ければ通信停止」になります（`max(3 × 15, 15)`）。

例（PowerShell）:

```powershell
$body = @{
  device_id = 'soil-node-01'; boot_id = 'b-001'; sequence = 1
  soil_temperature_c = 18.6; soil_moisture_pct = 32.5; soil_ec_us_cm = 850
  soil_ph = 6.4; nitrogen_est_mg_kg = 85; phosphorus_est_mg_kg = 42
  potassium_est_mg_kg = 110; sensor_ok = $true; battery_pct = 82
} | ConvertTo-Json

Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8000/api/v1/readings `
  -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes($body))
```

---

## 5. ファームウェアの書込み

**登録済みのWi-Fi子機をUSBで更新する場合**は、受信機のWindows PCで［子機とセンサー］→ 対象の子機 →［USBでファームウェアを更新］を開きます。［USBで確認］で版を確かめ、［更新を開始］を押します。[対応版と保存範囲](firmware/README.md#登録済みwi-fi子機の更新)

### 新規の子機を手動で書き込む場合

ここでは、RS485土壌計を XIAO ESP32C3 または ESP32-S3 DevKitC-1 につなぐ例を示します。届いた基板とセンサーの型番を確認したら、次の順で机上試験を進めます。

1. センサーの定格に合う電源と 3.3 V の MAX3485 を用意し、使う基板の列に従って配線します。[基板別の配線表](firmware/README.md#12-esp32-と-max3485-の接続)
2. Go 受信機に子機 ID と鍵の SHA-256 を登録して HTTPS で起動します。子機には `config_local.h` で Wi-Fi、同じ子機 ID、子機鍵と公開 CA を設定して書き込みます。[受信機の設定](P6_RELEASE.md#43-子機を-https-で受ける)・[Arduino IDE の書込み手順](firmware/README.md#2-書込み手順arduino-ide-2x)
3. シリアルで `sensor_ok=true` と `[http] status=200` を確認し、PC で対象子機の受信時刻・温度・水分を照合します。[実測値の確認手順](firmware/README.md#3-go-受信機と実測値の確認)

この例では、ファームの初期設定（9600 8N1、FC03、個別アドレス `0x02`）で、`0x0000` から8レジスタを読み取ります。手元の土壌計の通信設定とレジスタ表を確認してください。[CRC と換算の検算](firmware/test_vectors.md)

---

## 6. データのバックアップと世代管理

Windows版のダッシュボードでは［設定］→［データ管理］から保存・ダウンロード・復元ができます。[保存内容、復元の確認と取り消し](WINDOWS_SETUP.md#データ管理)を参照してください。画面の `.tanokami` ファイルは測定や圃場・子機設定の持ち出し用です。以下はSQLiteファイル全体を扱う従来の運用手順です。

Windowsインストーラー版の保存先と退避方法は[履歴を残す・利用を終了する](WINDOWS_SETUP.md#履歴を残す利用を終了する)を参照してください。以下のPython版の既定DBはインストーラー版とは別です。

Go の DB は通常、実行ファイル横の `data/tanokami.db` にあります。`python scripts/backup_db.py --db <使用中のDBのパス>` でその DB のスナップショットを取得します。`--db` を省略した以下の例では、Python 版の既定 `backend/data/tanokami.db` を対象にします。取得には SQLite の `VACUUM INTO` を使うため、受信を続けられます。

```powershell
# 手動で 1 回取得（取得後に整合性と行数を検証し、古い世代を整理する）
python scripts/backup_db.py

# 計画だけ確認
python scripts/backup_db.py --dry-run

# 保存先と保持期間を変える
python scripts/backup_db.py --keep-daily 14 --keep-monthly 12 --out D:\backup\tanokami
```

| 項目 | 既定 |
|---|---|
| 保存先 | `backend/backups/`（`.gitignore` で追跡外） |
| ファイル名 | `tanokami-YYYYMMDD-HHMMSS.db` |
| 日次で残す | 30 日 |
| 月次で残す | 無期限（`--keep-monthly 12` で 12 か月に制限） |
| 検証 | `PRAGMA integrity_check` + 主要8テーブルの存在と行数。**壊れていたらそのファイルを削除して失敗扱い** |

### 毎日自動で取る（Windows タスクスケジューラ）

このタスクはSQLiteファイルを保存します。画面で復元する場合は、［設定］の［データ管理］で作成した `.tanokami` を使ってください。

手動で起動するGo版では、実際に使うDBを `-Db` で指定します。次は起動時に `-db D:\Farm\data\tanokami.db` を指定した場合の例です。表示されたパスを確認してから `-DryRun` を外して登録してください。別のDBとは保存先を分けます。

```powershell
pwsh -File scripts/register_backup_task.ps1 -Db "D:\Farm\data\tanokami.db" -Out "E:\Backups\Go" -DryRun
```

以下はPython版の例です。`-Db` を省略すると `backend/data/tanokami.db` が対象です。

```powershell
pwsh -File scripts/register_backup_task.ps1              # 毎日 03:00 に登録
pwsh -File scripts/register_backup_task.ps1 -At 02:30    # 時刻を変える
pwsh -File scripts/register_backup_task.ps1 -Unregister  # 解除
Start-ScheduledTask -TaskName TANOKAMI-DB-Backup         # 手動で 1 回走らせる
```

管理者権限は不要（現在のユーザーのタスクとして登録）。電源がバッテリー駆動でも実行し、
スリープ等で時刻を逃した場合は起動後に実行します（`-StartWhenAvailable`）。

### SQLiteファイルからの復旧手順

1. 復旧するDBのパスを確認し、受信機とDBを開いているアプリを停止します。
2. 現在のDBと、同名の `-wal`、`-shm` ファイルがあれば、まとめて別の場所に退避します。
3. 検証済みのバックアップを元のDBの場所へコピーし、元のファイル名に戻します。
4. 以前と同じ起動設定で受信機を起動し、接続先のDB、子機の数、直近の測定日時を確認します。

> **バックアップ先は別ドライブか NAS にしてください。** 同じ PC の同じディスクに置くと、
> ディスク障害やランサムウェアで両方失います。`--out` で外付けドライブを指定する運用が安全です。
> 世代管理は「PC の中の整理」であり、外部への退避は別途必要です。


---

## 7. トラブルシュート

| 症状 | 原因の候補 | 対処 |
|---|---|---|
| 8000 番が使用中 | ほかのプロセスが同じポートで待ち受けている | Go の PC 内確認は `.\tanokami.exe -addr 127.0.0.1:8010`、Python は `pwsh -File scripts/run_dev.ps1 -Port 8010` で別ポートを指定する |
| Python 比較版で画面が 404 | 作業ディレクトリ違い | リポジトリ直下で `python -m uvicorn backend.app.main:app` を実行する |
| ESP32 から届かない | LAN 到達性・TLS 検証・子機鍵 | 2.4 GHz Wi-Fi、同じ LAN からの HTTPS 疎通、証明書の名前・CA、シリアルの応答コードの順に確認する。[子機の確認手順](firmware/README.md#3-go-受信機と実測値の確認) |
| 履歴が全部「今」に寄る | `TANOKAMI_ALLOW_BACKFILL` 未設定で過去 `timestamp` を送った | `$env:TANOKAMI_ALLOW_BACKFILL='1'` で起動し直す（契約 §4.1） |
| `history.csv` が文字化けする | BOM 無し CSV を Excel で開いた | 出力は BOM 付き UTF-8。テキストエディタ／`Import-Csv -Encoding UTF8` でも確認可 |
| 土壌pHの表示が変わらない | 古い測定値を表示している、機器の起動直後など | 最終受信時刻と品質表示を確認。起動後の待ち時間や校正方法は機器の説明書を参照 |
| `POST /readings` が 422 で返る | 計測値に文字列・NaN・範囲外 device_id | `detail`（文字列配列）を確認。device_id は小文字英数とハイフンのみ |
| アラートが増えすぎる | 未登録の `device_id` を大量に送った／しきい値が現場に合わない | `GET /api/v1/alerts?state=open` と `/api/v1/meta` の `thresholds` を確認。作物プロファイルは `backend/app/config.py` |
| `scripts/run_dev.ps1` で「既に使用中」 | 別プロセスがポート占有 | そのまま既存サーバを使うか、`-Stop` で停止してから起動 |

ログ: `scripts/run_dev.ps1` は `logs/uvicorn_<port>.out.log` / `.err.log` に出力します。

---

## 8. 測定値の扱いと免責

- **土壌計の窒素・リン・カリウムと塩分**は、TANOKAMIではEC由来の参考値として区別します（`ec_derived_reference_only`）。この表示から土壌中の成分量を確定することはできません。
- **土壌pH**は参考値です（`reference_only`）。Go版では登録した校正日から60日を超えると、校正期限切れ（`calibration_expired`）の判定対象になります。60日は[ソフト内の設定値](go/internal/config/measurements.go)です。機器の保証期間や校正方法は、お使いの製品の資料で確認してください。
- **測定精度と応答時間**は機種や測定条件によって異なります。このソフトでの受信確認だけでは、センサーの精度は分かりません。
- **欠測は `null`** で保持し、0 で埋めたり補間したりしません。品質フラグより優先する不変条件です。
- **灌水・施肥の自動判断は行いません**。作物別の目安やアラートは、ソフトに登録した範囲と測定値を比較するためのものです。
- センサー単体の防水表示は、ESP32・変換基板・端子台を含む装置全体の防水性能を示すものではありません。接続部は別途防水してください。
- 本リポジトリは試作です。データの完全性・可用性・測定精度を保証するものではなく、営農判断は利用者の責任で行ってください。

---

## 9. ライセンス

TANOKAMIの独自部分には [MIT License](LICENSE) を適用します。再配布時は著作権表示と許諾文を残してください。外部ライブラリにはそれぞれの条件が適用されます。
ソフトウェアは無保証であり、測定値の正確性・営農判断の結果について責任を負いません（§8）。

Go版の直接依存は [go.mod](go/go.mod) に記載の `golang.org/x/sys` と `modernc.org/sqlite` です。配布物には本体の `LICENSE` と、GoおよびUSB書き込み用JavaScriptのライセンス文書 `THIRD_PARTY_NOTICES.txt` を同梱します。共通Wi-Fiファームの利用条件とソースは `firmware-notices.txt` と `firmware-source.zip` にまとめ、USBセットアップ画面からも開けます。[ファームの再配布条件](firmware/README.md#共通ファームの再配布条件)

</details>
