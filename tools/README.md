# tools/ — ESP32 シミュレータとデモデータ投入

`API_CONTRACT.md`（v1）を正とする。このディレクトリのスクリプトは **標準ライブラリだけ**で動く（`urllib` / `json` / `math`）。`pip install` は不要。

| ファイル | 用途 |
|---|---|
| `simulate_node.py` | ESP32 土壌ノード 1 台以上を模擬し、`POST /api/v1/readings` に現実的な値を送る |
| `seed_demo.py` | 12 台 × 直近 7 日 × 10 分間隔のデモ履歴を API 経由で投入する（冪等） |
| `seed_calibrations.py` | 校正履歴 14 件を投入（`sensors.html` の校正欄用・冪等） |
| `seed_documents.py` | RAG の参照資料 3 件を投入（`llm.html` の引用用・冪等） |
| `validate_skills.py` | `.agents/skills/` の構成を検証する（DSH 用） |
| `check_docs.py` | Markdown のローカルリンク・見出しアンカー・コードフェンスをオフラインで検証する |
| `check_tables.py` | Markdown の GFM テーブルの列数を検証する（`\|` エスケープを考慮） |
| `verify_parity.py` | **Python 版と Go 版の全ルートを同一 DB で比較する統合差分検証**（下記 §7） |

前提: Python 3.11（PATH の `python`）／サーバ起動済み（既定 `http://127.0.0.1:8000`）。

このディレクトリのスクリプトは、実機ファームと同じく**実際に動いている周期を `interval_minutes` として申告**します
（`--interval` から算出。契約 §4.1・案C）。サーバはその値で通信停止を判定するため、模擬でも判定が実態に合います。

---

## 1. まずサーバを起動する

```powershell
cd D:\TANOKAMI-agriculture-sensor

# デモ履歴を入れるときは、この環境変数が必須（後述）
$env:TANOKAMI_ALLOW_BACKFILL='1'

python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000
```

`curl.exe -s http://127.0.0.1:8000/api/v1/health` が `{"ok":true,...}` を返せば起動済み。

### なぜ `TANOKAMI_ALLOW_BACKFILL=1` が要るのか

契約 §4.1 では、`timestamp` が受信時刻から ±24 時間を超えると「サーバ受信時刻」に丸められる（端末の時計ずれ対策）。そのままだと 7 日分の過去データがすべて「今」に集まり、履歴が作れない。

`TANOKAMI_ALLOW_BACKFILL=1` で起動したサーバだけが、次の 2 つを追加で受け付ける:

- `timestamp` が 31 日以内の過去なら、その時刻をそのまま測定時刻として保存する
- 任意項目 `received_at`（ISO 文字列）を送ると、その時刻をそのまま受信時刻として保存する

`/api/v1/meta` の `backfill_allowed` で可否を確認できる。`false` の環境では `seed_demo.py` はエラーで止まる（DB へ直接書き込むフォールバックは用意していない。WAL とスキーマの整合性を崩すため）。

---

## 2. `simulate_node.py` — ノード模擬

### 最小例

```powershell
python tools/simulate_node.py --count 3 --dry-run
```

`--dry-run` は送信せず、契約どおりの JSON を表示する。確認してから送る。

```powershell
python tools/simulate_node.py --device soil-node-01 --count 100 --interval 300 --rate 20
```

`--interval` は「記録の間隔（秒）」。`--interval 300` で 5 分ごと、`--count 100` で 100 件。`--rate 20` は送信レート上限（件/秒）。既定では `--interval` は値の刻みにだけ使い、送信は `--rate` で一気に行う（`--interval 300 --rate 20` = 「5 分刻みのデータを 20 件/秒で送る」）。実機のように 5 分待って 1 件ずつ送りたいときは `--realtime --interval 300 --count 100`。

### 主なオプション

| オプション | 既定 | 説明 |
|---|---|---|
| `--device ID[,ID...]` | `soil-node-01` | `soil-node-01` / `node-01` どちらでも可。複数回指定・カンマ区切り可 |
| `--base-url URL` | `http://127.0.0.1:8000` | 環境変数 `TANOKAMI_BASE_URL` でも可 |
| `--scenario NAME` | normal | 下の表を参照 |
| `--count N` | live 1 / backfill は自動 | 1 ノードあたりの送信件数 |
| `--interval SEC` | 300 | 記録の間隔（秒）。この値は `interval_minutes` としてサーバへ申告される |
| `--rate N` | backfill 20 / live 無制限 | 送信レート上限（件/秒）。0 で無制限 |
| `--realtime` | off | `--interval` 秒ごとに実際に待って送る（実機の周期を再現したいとき） |
| `--dry-run` | — | 送信せず JSON を表示 |
| `--backfill-hours H` | 0 | 過去 H 時間ぶんをまとめて送る（`--interval` 刻み） |
| `--boot-id ID` | ランダム | 再現・冪等用に固定 |
| `--seq-start N` | 1 | sequence の開始値 |
| `--now ISO8601` | 実行時刻 | 生成の基準時刻（再現用） |
| `--api-key KEY` | `TANOKAMI_DEVICE_KEY` | simulate_node は子機鍵。複数子機を準備する seed_demo は TANOKAMI_ADMIN_KEY |
| `--timeout SEC` / `--retries N` | 10 / 3 | 1 リクエストのタイムアウトと再試行回数 |
| `--include-data-quality` | off | `data_quality` を明示的に付ける（既定はサーバ判定に任せる） |
| `--list-scenarios` | — | シナリオ一覧を表示して終了 |
| `--quiet` | — | 進捗行を出さない |

### シナリオ一覧

`python tools/simulate_node.py --list-scenarios` でも表示できる。

| シナリオ | 生成される状態 | 確認できること |
|---|---|---|
| `normal` | 作物の目安範囲内（水分・地温・pH・EC）。**平常時にアラートが出ないこと**の基準 | — |
| `dry` | 水分が目安下限 −7%（例: ほうれん草で 23% 前後） | `moist_low`（注意）、水分の欠乏傾向 |
| `wet` | 水分が目安上限 +6%（例: ほうれん草 41% 前後） | `moist_high`（注意）、過湿 |
| `low_battery` | 電池 10〜17% | `battery_low`（注意）、品質フラグ `low_battery` |
| `sensor_fault` | `sensor_ok=false` + `errors:["CRC_ERROR"]`、EC/pH は null | 品質フラグ `crc_error`、ノード品質「要確認」 |
| `offline` | 値を生成するが **POST しない**（送信スキップをレポート） | 通信断の再現（レポートの `スキップ` 件数） |

値の作り方（モデル）:

- **地温**: 日内サイクル（15 時ごろ最高、深いほど振幅が小さい）＋数日周期のゆるい変化＋微小ノイズ。基準は 18±3℃
- **水分**: 1 日 2 回（朝・夕）の灌水イベントで上昇し、指数減衰で乾く。深いほど乾きが遅い。`dry`/`wet` は作物の目安範囲を基準に目標値を変える
- **EC**: 水分による希釈（乾くと上がる）＋9 日周期のドリフト
- **pH**: ゆるいドリフト＋微小ノイズ（常に `reference_only`）
- **N/P/K**: EC 由来の参考値（搭載ノードのみ。`node-07` / `node-12`）
- **塩分 (`salt_est_raw`)**: 契約 §4.1 の例と同じく常に `null`（EC 由来の参考値のため）
- **電池 / RSSI**: 時間とともに微減、ノードごとの基準値＋ノイズ

`node-06` / `node-10` は水分・地温のみ、`node-11` / `node-12` は深さ 18cm として生成する（`mockup/field-data.js` と同じ構成）。

### 実行例（Windows / PowerShell）

```powershell
# 1) 送信内容だけ確認
python tools/simulate_node.py --count 3 --dry-run

# 2) 平常値を 1 台から 10 件
python tools/simulate_node.py --device soil-node-01 --count 10

# 3) 乾燥シナリオを 2 台に 5 件ずつ
python tools/simulate_node.py --device soil-node-01,soil-node-07 --scenario dry --count 5

# 4) 過湿を 5 分刻みで 12 件（1 時間ぶん）
python tools/simulate_node.py --scenario wet --count 12 --interval 300 --rate 10

# 5) 電池低下・センサー異常を 1 台ずつ
python tools/simulate_node.py --device soil-node-05 --scenario low_battery --count 3
python tools/simulate_node.py --device soil-node-08 --scenario sensor_fault --count 3

# 6) 24 時間ぶんの過去データをまとめて（要 TANOKAMI_ALLOW_BACKFILL=1）
python tools/simulate_node.py --device soil-node-01 --backfill-hours 24 --interval 600

# 7) 通信断（POST しない）
python tools/simulate_node.py --scenario offline --count 3
```

`--backfill-hours` は「過去の時刻を付けて送る」だけで、**送信自体は今すぐ**行う。サーバ側に `TANOKAMI_ALLOW_BACKFILL=1` が無いと、契約 §4.1 のクランプで「今」のデータになる点に注意。`TANOKAMI_ALLOW_BACKFILL=1` のサーバでは、あわせて `received_at`（測定の 3 秒後）も送るので `stale` 扱いにならない。

`--boot-id` を固定しない限り、実行のたびに別の `boot_id` になるため同じデータを何度でも追加できる（重複扱いにならない）。逆に「同じ内容を二重に入れたくない」ときは `--boot-id` と `--seq-start` を固定する:

```powershell
# 1 回目
python tools/simulate_node.py --device soil-node-01 --count 24 --interval 3600 --backfill-hours 24 --boot-id b-demo-01 --seq-start 1
# 2 回目: 同じ boot_id + sequence なので duplicate になり、履歴は増えない
python tools/simulate_node.py --device soil-node-01 --count 24 --interval 3600 --backfill-hours 24 --boot-id b-demo-01 --seq-start 1
```

`--backfill-hours` の時刻は実行時刻を基準に決まるため、2 回目の値は微妙に変わります（が重複として捨てられる）。完全に同じ内容を再現したいときは `--now 2026-11-24T19:20:00+09:00` のように基準時刻も固定してください。

### レポート

実行の最後に必ず次を出す:

```text
=== 実行レポート ===
モード     : live
シナリオ   : normal — 平常
対象ノード : soil-node-01
送信先     : http://127.0.0.1:8000/api/v1/readings
送信件数   : 100（成功 98 / 重複 0 / スキップ 0 / 失敗 2）
所要時間   : 5.1s（19.6 件/秒）
再試行     : 1 回
HTTP エラー: HTTP 503 x2
最初の失敗 : soil-node-01 seq=57: HTTP 503 保存に失敗しました
```

- **成功 / 重複 / スキップ / 失敗** を必ず分けて数える
- 5xx・接続失敗・タイムアウトは指数バックオフで `--retries` 回まで再試行
- 401（API キー不一致）と 422（スキーマ違反）は再試行しない（何度送っても同じなので）
- 1 件でも失敗が残ったら終了コード 1

---

## 3. `seed_demo.py` — デモ履歴の投入

```powershell
python tools/seed_demo.py
```

12 台 × 直近 7 日 × 10 分間隔 ≒ 12,000 件を、1 POST 最大 500 件に分割して送る（ノードごとに分割するので 35 POST 前後、実測 11,988 件 / 約 17 秒）。実行後に `/api/v1/nodes`・`/api/v1/history`・`/api/v1/alerts` を GET して結果を表示する。

### 意図的に「きれいすぎない」データにしてある

| ノード | 状態 | 見どころ |
|---|---|---|
| `node-04` | 20 時間前から通信停止（履歴が途切れる） | `status=offline`、`comm_stop` アラート、`cal_expired`（校正 2026-08-28） |
| `node-06` / `node-10` | 水分・地温のみ（pH / EC / N / P / K は `null`） | 欠測を 0 で埋めないことの確認 |
| `node-11` / `node-12` | 深さ 18cm | 地温振幅が小さく、乾きが遅い |
| `node-05` | 電池低下（14% 前後） | `battery_low` アラート、`low_battery` フラグ |
| `node-09` | 乾燥気味（水分 22% 前後） | `moist_low` アラート |
| 全ノード | `salt_est_raw` は `null` | 参考値の扱い |

### 冪等（2 回流しても重複しない）

- `boot_id` は `demo-b-node-XX` に固定
- `sequence` は「2026-01-01 からの秒数」で決める（`--node-interval` を変えても一意）
- サーバは `(device_id, boot_id, sequence)` の UNIQUE 制約で重複を弾き、HTTP 200 + `duplicate: true` を返す（契約 §4.1）
- 2 回目の実行は「新規保存 0 件 / 重複スキップ N 件」と表示され、履歴は増えない

### 計測値アラートを出すための工夫

`received_at` を付けて送ったレコードは、サーバ側で「アーカイブ投入」と判断され、リアルタイムのアラート判定が走らない。そこで各ノードの**最後の 1 件だけ** `received_at` を付けず（`boot_id` は `...-live`）、実機が今まさに送ってきた受信として送っている。これで `moist_low`（node-09）などの計測値アラートも自然に立ち、`last_seen` も「今」になる。`node-04` は通信停止中の設定なので live レコードは送らない（そのため offline のまま）。

### 主なオプション

| オプション | 既定 | 説明 |
|---|---|---|
| `--days N` | 7 | 何日ぶん作るか |
| `--node-interval SEC` | 600 | ノードあたりの記録間隔（秒） |
| `--batch-size N` | 500 | 1 POST の件数（上限 500・契約 §4.1） |
| `--node ID[,ID...]` | 全 12 台 | 対象を絞る |
| `--scenario NAME` | 演示用の混在 | 全ノード同じシナリオにする |
| `--plain` | off | 全ノード `normal`（電池低下・乾燥をやめる） |
| `--stop-hours H` | 20 | `node-04` が何時間前で途切れるか |
| `--dry-run` | — | 送信せず計画と先頭レコードを表示 |
| `--no-verify` | — | 投入後の確認 GET をしない |
| `--no-monitor` | — | 最後の監視アラート即時評価をしない |
| `--now ISO8601` | 実行時刻 | 基準時刻（再現用） |

### 実行例

```powershell
# 標準（7 日分・全 12 台）
python tools/seed_demo.py

# 3 日分だけ、1 POST 200 件で
python tools/seed_demo.py --days 3 --batch-size 200

# 計画だけ確認
python tools/seed_demo.py --dry-run

# 一部のノードだけ作り直す
python tools/seed_demo.py --node node-04,node-06 --days 2

# 全ノード平常（アラートを出したくないとき）
python tools/seed_demo.py --plain
```

### 投入後にやること

```powershell
# 監視系アラート（comm_stop / battery_low / cal_expired）を即時評価
curl.exe -s -X POST http://127.0.0.1:8000/api/v1/admin/run-monitor

# node-04 が offline か
curl.exe -s http://127.0.0.1:8000/api/v1/nodes

# 7 日分の履歴（240 分バケット）
curl.exe -s "http://127.0.0.1:8000/api/v1/history?hours=168&interval=240"

# ブラウザで確認
start http://127.0.0.1:8000/index.html
start http://127.0.0.1:8000/history.html
```

`seed_demo.py` は最後に `run-monitor` を自動で叩き、`nodes` / `history` / `alerts` を表示する（`--no-monitor` / `--no-verify` で無効化）。

---

## 4. サーバ IP の調べ方（実機 ESP32 から送るとき）

PC の IP を ESP32 側の `PC_IP` に書く必要がある。

```powershell
ipconfig
```

出力のうち、Wi-Fi 接続のアダプターの `IPv4 アドレス` を見る:

```text
Wireless LAN adapter Wi-Fi:
   IPv4 アドレス . . . . . . . . . . : 192.168.1.20
```

その IP を使って、サーバは `--host 0.0.0.0` で起動し、シミュレータは `--base-url` で指定する:

```powershell
python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000
python tools/simulate_node.py --base-url http://192.168.1.20:8000 --count 5
python tools/seed_demo.py --base-url http://192.168.1.20:8000
```

補足:

- スマホ・他 PC のブラウザからは `http://192.168.1.20:8000/index.html` で開ける
- Windows ファイアウォールで 8000 番の受信許可が必要（初回起動時に確認ダイアログが出たら「許可」）
- `ipconfig` の「IPv4 アドレス」が `169.254.x.x` のときは Wi-Fi が繋がっていない
- 同じ Wi-Fi に繋がっていることが前提（ゲスト用 SSID は端末間通信が切られていることがある）

---

## 5. トラブルシュート

| 症状 | 原因 | 対処 |
|---|---|---|
| `接続失敗: [WinError 10061]` | サーバが起動していない / ポート違い | `python -m uvicorn backend.app.main:app --port 8000` を起動。`curl.exe -s http://127.0.0.1:8000/api/v1/health` で確認 |
| `seed_demo.py` が「backfill_allowed=false」で止まる | サーバが `TANOKAMI_ALLOW_BACKFILL=1` で起動していない | サーバを止め、`$env:TANOKAMI_ALLOW_BACKFILL='1'` を設定して起動し直す（`/api/v1/meta` で確認できる） |
| 履歴が「今」に集まって 7 日分にならない | 同上（timestamp がサーバ受信時刻に丸められた） | 同上。`GET /api/v1/history?hours=168&interval=240` で `points` の `ts` が過去に散っているか確認 |
| 履歴のバケットが `stale` だらけになる | `received_at` 非対応のサーバで投入した古いデータが残っている | サーバを止めて `backend/data/tanokami.db*` を削除 → `TANOKAMI_ALLOW_BACKFILL=1` で再起動 → `python tools/seed_demo.py` |
| `422` が返る | JSON の型違反（NaN・文字列・範囲外の `battery_pct` など） | `python tools/simulate_node.py --count 3 --dry-run` で送信内容を確認。`422` は 1 件でも不正なら全体拒否（契約 §4.1） |
| `401` が返る | 送信鍵が未設定・不一致・期限切れ | `--api-key` か環境変数 `TANOKAMI_DEVICE_KEY` を渡す |
| `503` が返る | サーバ側の DB 保存失敗 | サーバのログを確認。ディスク容量・`backend/data/tanokami.db` の権限を疑う |
| node-04 が offline にならない | `run-monitor` 未実行、または `--stop-hours` が小さすぎる | `curl.exe -s -X POST http://127.0.0.1:8000/api/v1/admin/run-monitor` を実行。`--stop-hours 20` が既定 |
| 2 回目の seed で「新規 0 件」になる | 仕様どおり（冪等） | 問題ではない。作り直すときは DB を削除してから |
| 文字化けする | コンソールが cp932 | スクリプトが stdout を UTF-8 に切り替える。PowerShell で `$env:PYTHONIOENCODING='utf-8'` を設定すると確実 |
| `--interval` を指定しても一気に送られる | `--interval` は記録の刻み、送信ペースは `--rate` | `--rate 1` のように指定すると 1 件/秒で送る |
| 実行が遅い | `--rate` が低い / 再試行が発生 | `--rate 0`（無制限）にする。レポートの「再試行」回数を見る |

### 終了コード

| コード | 意味 |
|---|---|
| 0 | 成功（重複スキップのみも成功） |
| 1 | 送信失敗が残った（`simulate_node.py`）、または投入を中断した（`seed_demo.py`） |
| 2 | 引数エラー（`argparse`） |
| 130 | Ctrl+C で中断 |

---

## 6. 注意

- **`mockup/` は書き換えない**。互換はサーバ側の `GET /api/v1/data.js` で取る（契約 §6）
- **`pip install` をしない**。標準ライブラリだけで動くように書いてある
- 計測値を 0 で埋めない・補間しない。取れない項目は `null` で送る（契約 §3）
- `salt_est_raw`（塩分）と N/P/K は EC 由来の参考値。実測値として扱わない
- API キー・Wi-Fi パスワードをコードやログに書かない（`--api-key` か環境変数で渡す）
- デモ履歴の投入は `TANOKAMI_ALLOW_BACKFILL=1` で起動したサーバが前提（§1 参照）。
  バックアップの取得・世代管理は `scripts/backup_db.py`（`/tools` ではなく `/scripts`。README §6）

---

## 7. `verify_parity.py` — Python版とGo版の統合差分検証

Go 版（`go/`）が Python 版（`backend/`）と同じ応答を返すことを、**1回の実行で全体を通して**確かめます。

### なぜ必要か

応答の比較だけでは足りません。**P2〜P5 で見つかった差分のうち、応答比較で見つかったのは半分**でした。

| 見つかった差分 | 検出できた方法 |
|---|---|
| `40` vs `40.0`、偶数丸め、CSV 引用、pydantic 形式 | 応答比較 |
| 品質フラグの同点先勝ち | 応答比較（同じデータで実行しないと出ない） |
| **校正時の sensor_parts 更新漏れ** | **DB 比較**（応答は一致していた） |
| **埋め込みが文字列になり参照資料が 0 件** | 応答比較（citations 空） |
| **プロンプトが 1 文字違う**（`420` vs `420.0`） | **偽 LLM サーバのリクエスト記録** |
| **alert_events の履歴欠落** | **DB 比較**（応答は一致していた） |

### 何を比較するか

1. **API 全 41 ルート（69 手順）** — status・JSON・エラー文言
2. **CSV・data.js** — 時刻を正規化して内容比較
3. **偽 LLM サーバが受け取ったリクエスト** — プロンプト（system/user）・認証ヘッダ・埋め込み要求
4. **DB 全 13 テーブル** — 行数と全列（時刻・BLOB 長・JSON の中身まで）
5. **画面 7 枚のレンダリング後 DOM** — ヘッドレス Chrome（無ければ skip）

### 実行方法

```powershell
# 1) Go のバイナリをビルド
cd go
go build -o ../logs/tanokami-p5.exe ./cmd/tanokami
cd ..

# 2) 実行（ポート 8500/8501/8502 を使う。使い捨て DB は logs/p5/）
python tools/verify_parity.py
```

出力の最後に `P5 統合ゲート: PASS` が出れば、**全 95 項目が一致**しています。

### 前提と注意

- **使い捨て DB を使う**（`logs/p5/py.db` / `go.db`）。`backend/data/tanokami.db` は触らない
- 偽 LLM サーバはスクリプトが自分で起動する（外部プロセス不要）
- Chrome が無い環境では画面比較だけ skip して続行する
- 実行には Python 側の `uvicorn` が必要

### 既知の限界

- **実モデル（LM Studio）での確認はしない**。応答が毎回変わるため比較できない
  （実モデルでの確認は Python 版で実施済み。Go 版は偽サーバでプロトコル層を検証）
- 画面比較は**レンダリング後の DOM** のみ。見た目（スクリーンショット）は比較しない
- 並行リクエストの競合は検証しない（順次実行のみ）

---

## 8. Wi-FiとLoRaを同じPCで受ける

Wi-Fiの子機は従来どおり、HTTPSでGo受信機へ送ります。LoRaの子機は電波でPC側の中継機へ送り、[receive_lora.ps1](../scripts/receive_lora.ps1) が中継機のUSBシリアルを読んで同じ計測APIへ渡します。子機IDを維持して経路を切り替えると、最新値と履歴は同じ子機にまとまります。

初めてWindowsで配線・書き込み・中継を行う場合は、[E220の簡単セットアップ](../firmware/E220_SETUP.md#ダッシュボードからのusbセットアップ) から進めます。

PC側では中継機をUSBにつなぎ、Windowsで割り当てられたCOMポートを確認します。PowerShell 7.6 LTS以上を開き、受信機のHTTPSアドレス、COMポート、子機IDを実際の設定に置き換えて実行します。子機鍵を入力すると計測の受信待ちになります。[受信機への子機鍵登録](../P6_RELEASE.md#43-子機を-https-で受ける)

```powershell
& .\scripts\receive_lora.ps1 -Receiver 'https://receiver.home.arpa:8443' -Port COM6 -DeviceId 'soil-node-01'
```

- USBの既定は115200 bps、8N1です。中継機に合わせて `-BaudRate` を設定します。
- 複数のLoRa子機を受ける場合は `-DeviceId 'soil-node-02','soil-node-03'` のように指定し、各子機の送信用鍵を入力します。受信機の公開CAはWindowsで信頼できるようにします。
- 一時的な通信失敗は中継スクリプトで1回再試行します。計測の重複はGo受信機が `device_id`、`boot_id`、`sequence` で判定します。

### 中継機からPCへの入力

中継機は認証した計測を `DATA<TAB>アドレス<TAB>受付番号<TAB>子機ID<TAB>JSON` の1行として出力します。アドレスは4桁、受付番号は16桁の小文字16進数です。スクリプトはUSBの子機IDとJSONのIDが一致することを確認し、[計測API](../API_CONTRACT.md#41-計測値の受信esp32--pc)にPC側の子機鍵を付けて送ります。保存済みの応答には `ACK<TAB>アドレス<TAB>受付番号<TAB>A<TAB>Unix秒<TAB>センサー設定` を返します。計測が409または422で拒否された応答は、末尾を `R` とします。その他の失敗時は子機が再送します。

```powershell
$sample = '{"device_id":"soil-node-01","boot_id":"b-demo","sequence":42,"soil_temperature_c":18.6,"soil_ph":null,"sensor_ok":true}'
"DATA`t0002`t0123456789abcdef`tsoil-node-01`t$sample" | Set-Content -Encoding utf8 .\sample.ndjson
```

`-Port` の代わりに `-InputFile .\sample.ndjson` を指定すると、使い捨てDBの受信機に送れます。このとき返信行はPowerShell上に表示されます。従来のJSONのみの入力も受け付けます。実機なしの回帰テストは `python -m unittest discover -s tests -p test_lora_bridge.py` です。

