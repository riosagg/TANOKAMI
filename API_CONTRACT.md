# TANOKAMI 農業IoT — バックエンドAPI契約（v1・実装基準）

最終更新: 2026-12-28 / 版: 1.1 / 対象: `Soil multi parameter sensor.pdf`（7-in-1 RS485）、XIAO ESP32C3・ESP32-S3 の Wi-Fi 子機、Go 受信機と SQLite。比較用実装は FastAPI。

この文書は「実装の唯一の正」である。実装・テスト・ファームウェア・シミュレータはこの契約に従う。
契約に無いフィールドを勝手に増やしてよいが、ここに書かれた名前・型・意味は変えない。

---

## 1. 実行環境と固定事項

| 項目 | 値 |
|---|---|
| 配布対象 | Windows・macOS・Linux の amd64 / arm64。Go 配布版は画面を実行ファイルに内蔵 |
| 開発・互換試験 | Windows 11 / PowerShell 7.6 LTS以上 / Node.js 24 LTS（画面のビルド・検証用） / Python 3.11（FastAPI・uvicorn・pydantic・pypdf）。Python の HTTP テストには `unittest` と `urllib.request` を使用 |
| 文字コード | すべて UTF-8（BOMなし）。CSV は BOM付き UTF-8 |
| タイムゾーン | `Asia/Tokyo`。API の ISO 文字列は `+09:00` を付ける |
| DB | SQLite（WAL）。Go は `-db`、`TANOKAMI_DB`、`TANOKAMI_DATA_DIR` 配下の `tanokami.db` の順に指定できる。既定は実行ファイル横の `data/tanokami.db`。そこに書けない場合は OS のユーザー設定ディレクトリを使用。Python の既定は `backend/data/tanokami.db` |
| 静的配信 | `GET /` に画面を配信（`/index.html`、`/history.html` など）。Go 配布版の画面は `mockup/` を埋め込んだもの |
| 認証 | GET は公開。認証を有効にした受信機では、書き込みに `X-Api-Key` が必要（下記のWindows管理認証・管理パスワードとLinux・macOSのUSB専用許可を除く）。管理鍵はWindows管理画面専用の操作を除く書き込み、子機鍵は自機の `POST /api/v1/readings` と `POST /api/v1/ota/poll` のみ（旧共通鍵は計測のみ） |
| 書き込み本文 | JSON は 16 MiB まで。上限超過は 413。 |
| ブラウザー | 受信機の画面とAPIは同一オリジンで利用する。API応答は `Cross-Origin-Resource-Policy: same-origin` と `Cache-Control: no-store` を返す。別サイトからのブラウザー書き込みは403。ブラウザー以外の計測送信には引き続き子機鍵を使う。 |
| 稼働確認 | `/health` と `/api/v1/health` の `db` はローカル試験用の文字列。ループバック接続ではDBパスを返し、LAN接続では空文字を返す。 |
| AIの応答 | チャットとモデル一覧は8 MiB、埋め込みは16 MiBを超える応答を採用しない。接続失敗時に接続先の詳細な通信エラーは画面に返さない。 |
| 拒否時の応答 | 未指定・不一致・期限切れは 401。管理権限または子機 ID が合わなければ 403。複数件の送信は全件を照合し、拒否時は子機も計測値も登録しない |
| 管理鍵 | `TANOKAMI_ADMIN_KEY` に旧共通鍵・子機鍵と異なるランダムな値を設定する。管理画面は HTTPS または localhost で入力を受け付け、ページを閉じると鍵を破棄する |
| Windows 管理認証 | Go 版 Windows x64・ARM64 で明示的に許可した場合のみ、同じ Windows ユーザー・同じログオンの管理画面で管理鍵の入力を省略できる。受信機の IPv4 アドレスへの直接 HTTPS 接続、同一オリジン、`X-Tanokami-UI: 1`、接続元プロセスの Windows トークンを照合する。指定済みの鍵の検証と計測送信は省略しない |
| 認証状態 | Go 版の `GET /api/v1/settings` は `X-Tanokami-Management` に今回の接続の判定結果（`windows` / `session` / `api-key` / `disabled` / `error`）を返す。応答は `no-store`。書き込みごとに再判定する |
| 子機鍵 | `TANOKAMI_DEVICE_KEY_HASHES` に子機 ID と各鍵の SHA-256（16進64桁）の対応を JSON で設定する。鍵の原文は各子機の `config_local.h` に置く |
| 旧共通鍵の移行 | 新しい管理鍵に加え、`TANOKAMI_API_KEY` と `TANOKAMI_LEGACY_INGEST_UNTIL`（RFC 3339）を指定した場合のみ、期限まで旧鍵を計測送信に許可する。旧鍵では子機 ID を区別できない |
| 待受 | Go の既定は `127.0.0.1:8000`。子機を受ける場合は証明書と秘密鍵を設定する。非ループバックの鍵なし起動には明示的な開発用オプションが必要 |
| Windowsの「このPCだけ」 | 新規導入時はHTTPSで `127.0.0.1:8443` だけに待ち受ける。`GET /api/v1/health`（別名 `/health`）と `GET /api/v1/data.js` は画面用に `X-Tanokami-Scope: pc` を追加し、本文は従来どおり。認証条件は共通で、管理認証後もUSB設定はLANを有効にするまで503。LAN設定後はこのヘッダーを返さない。 |

子機の送信形式とヘッダー名は引き続き使える。子機の鍵を失効させるには、受信機の対応表から削除して再起動する。[配布版の設定](P6_RELEASE.md)

Go 配布版を手元で使うときは実行ファイルを起動する。Python 比較用サーバーを手元で起動する場合は次を使う。

```powershell
python -m uvicorn backend.app.main:app --host 127.0.0.1 --port 8000
```

### Windows 受信PCの管理パスワード

Windows版で管理鍵を暗号化保存したGo受信機が対象。ブラウザーから受信PCのIPアドレスにHTTPSで直接接続し、同一オリジンで `X-Tanokami-UI: 1` を付ける。明示的な管理鍵・子機鍵とセッションは併用しない。GETによる閲覧は従来どおり公開する。

`GET /api/v1/settings` と `GET /api/v1/data.js` の画面用ヘッダー `X-Tanokami-Password` は `unset` / `set` / `error`。パスワードでログイン中は `X-Tanokami-Management: session`。Windows自動認証が優先される。

| POST先 | JSON本文と動作 |
|---|---|
| `/api/v1/management/setup` | 未設定時に `password` を設定。Windows本人の確認が必要。 |
| `/api/v1/management/reset` | Windows本人の確認で `password` を再設定。 |
| `/api/v1/auth/login` | `password` を検証し、Secure、HttpOnly、SameSite=StrictのCookieを発行。 |
| `/api/v1/auth/logout` | 空オブジェクトでこのセッションだけを破棄。 |
| `/api/v1/auth/change` | ログイン中またはWindows自動認証中に現在の `current` と新しい `password` を指定。 |

新しいパスワードは15〜128文字。本文は4 KiBまで。成功は200と `applied: true`、Windowsでのキャンセルは200と `applied: false`。不正な本文は400、照合失敗・ログイン失効は401、接続条件違反は403、状態の競合は409、入力条件違反は422、試行制限は429、保存失敗は500。照合情報は測定DBの外でWindowsのDPAPIにより保護する。パスワードと照合情報を応答に含めない。

セッションは最大64件、最長8時間。受信機の再起動、変更・再設定で全件失効する。通常の管理操作に使えるが、計測送信・子機の更新問い合わせ・Windows本人専用操作には使えない。失敗は1分間に送信元ごと5回、全体30回で制限する。

### Windows 受信PCのTailscale連携

任意の追加経路。既存のLAN受信、測定DB、子機の送信、Windows本人の確認条件は変えない。以下は本文なしのPOST。HTTPSで直接接続したWindows本人の管理画面だけが呼べる。操作は `X-Tanokami-UI: 1` と同一オリジンが必須。管理用APIキー、パスワードセッション、転送経由では操作できない。

| パス | 動作 |
|---|---|
| `/api/v1/management/remote-status` | 導入状態、端末名、HTTPS、Serveの割り当てを確認。有効化済みの場合は切断した経路の復旧も試みる。 |
| `/api/v1/management/remote-on` | Windows確認後、管理パスワード設定済みであれば専用ループバック待受とServeを起動。転送先を照合後にDNS名を保存する。 |
| `/api/v1/management/remote-off` | Windows確認後、再開設定を削除して専用待受とこの受信機のServeプロセスを止める。 |

成功時は200で `enabled`（再開設定の有無）と `state`（`password` / `missing` / `offline` / `https` / `off` / `conflict` / `changed` / `failed` / `connected`）。`connected` のみ `url` と `qr`（PNGのBase64）を返す。これは端末内のServe設定の照合結果で、スマホからの疎通は別途確かめる。キャンセルは200と `applied: false`、権限不足は403、競合・起動失敗は409。

外出先用URLは `https://端末名.ネットワーク名.ts.net:10443/`。ローカル専用の別ポートでServeからのHTTPS転送先名と送信元を検査し、Funnelを拒否する。通常の待受に転送ヘッダーを付けても権限は得られない。遠隔側のGETはログイン画面・必要な静的ファイルを除きログイン必須。認証は既存の `/api/v1/auth/login` を使い、セッションは接続経路とTailscale送信元IPごとに分離する。ログアウト、連携停止後の再接続、受信機再起動後は再ログインが必要。子機送信・USB・バックアップ・管理鍵操作は不可。専用経路の応答には `X-Tanokami-Remote: 1` を付ける。

### Windows 受信PCの管理用APIキー

Go 版の `GET /api/v1/settings` は、受信PCで登録した本人のブラウザーからアクセスし、Windows に暗号化保存した管理鍵を扱える場合だけ、`X-Tanokami-Controls` を返す。`active` は自動認証が有効、`paused` は設定画面で停止中を表す。ヘッダーがない場合はキーの操作を表示しない。

`POST /api/v1/management/{action}` のうち次の4操作は本文なし。HTTPS、同一オリジン、`X-Tanokami-UI: 1`、Windows のユーザーとログオン、接続元ブラウザーを照合し、受信PCの確認画面で本人が承認したときだけ実行する。管理鍵を含め、明示的な `X-Api-Key` は受け付けない。

| action | 動作 |
|---|---|
| `copy` | 受信PCのクリップボードにコピーする。Windows の履歴と同期から除外し、内容が変わっていなければ約1分後に消去を試みる。 |
| `rotate` | 管理鍵を再発行し、暗号化ファイルを置換する。以後の管理操作では旧鍵を受け付けない。子機の送信鍵は維持する。 |
| `disable` | 本人の登録を残して自動認証だけを停止する。 |
| `enable` | 停止中に許可する唯一のキー管理操作。受信PCで本人が確認すると自動認証を再開する。 |

承認時は 200 `{"applied":true}`、キャンセル時は 200 `{"applied":false}`。鍵は応答やログに含めない。エラーは `{"detail":"…"}` 形式で、対象外の端末は403、未知の操作は404、操作の競合や確認期限切れは409、保存・コピーの失敗は500、認証設定の異常は503。別端末から正しい管理鍵を付けてもキーの管理はできない。

---

## 2. ディレクトリ構成（書き込み範囲）

```text
go/cmd/tanokami/      # Go 受信機の起動・待受・TLS 設定
go/internal/          # Go の API・SQLite・組込み画面
backend/              # Python 比較用実装
  app/__init__.py
  app/config.py       # 定数・しきい値・作物プロファイル・レンジ
  app/db.py           # 接続・スキーマ作成・クエリ関数
  app/quality.py      # 品質フラグ算出
  app/alerts.py       # アラート判定・作成・ack
  app/main.py         # FastAPI アプリ・ルーティング・静的配信
  data/               # SQLite 実体（gitignore 対象）
firmware/             # 担当A
tools/                # 担当B（simulator 等）
tests/                # 担当C
scripts/              # 担当C（起動・動作確認）
README.md             # 担当C
```

---

## 3. センサー仕様（PDF根拠・実装で使う値）

Wi-Fi 子機は RS485 / Modbus RTU、9600 bps、8N1、FC03 で次の8レジスタを読みます。開始レジスタは `0x0000`、子機側の暫定アドレスは `0x02` です。現物に設定された個別アドレスに合わせてください。[基板別の配線・確認手順](firmware/README.md)

| レジスタ | 項目 | 換算 | APIフィールド | 単位 |
|---:|---|---|---|---|
| 0x0000 | 土壌温度（符号付き16bit） | ÷10 | `soil_temperature_c` | °C |
| 0x0001 | 土壌水分 | ÷10 | `soil_moisture_pct` | % |
| 0x0002 | 電気伝導率 | そのまま | `soil_ec_us_cm` | µS/cm |
| 0x0003 | 塩分（参考値） | そのまま | `salt_est_raw` | — |
| 0x0004 | 窒素（EC由来参考値） | そのまま | `nitrogen_est_mg_kg` | mg/kg |
| 0x0005 | リン（EC由来参考値） | そのまま | `phosphorus_est_mg_kg` | mg/kg |
| 0x0006 | カリウム（EC由来参考値） | そのまま | `potassium_est_mg_kg` | mg/kg |
| 0x0007 | pH | ÷10 | `soil_ph` | pH |

測定範囲（これ外は `OUT_OF_RANGE`）: 温度 -40〜80、水分 0〜100、EC 0〜20000、pH 3〜9、N/P/K 0〜2000、塩分 0〜20000。
**N/P/K/塩分は独立測定ではない（EC由来の計算値）。DB・API・UI で参考値として区別する。** pH は初期安定化に5分超かかる。pH保証は6か月。

物理値は「欠測 = `null`」。0 で埋めない。これは品質フラグより優先する不変条件。

---

## 4. エンドポイント

### 屋外の天気（Windows・Go版）

`POST /api/v1/weather/{action}` は受信PCの同じWindowsユーザー・ログオンのHTTPS管理画面に限る。同一オリジンと `X-Tanokami-UI: 1` が必要で、管理鍵だけでは利用不可。要求はJSON、応答は `no-store`。公開GET、設定DB、バックアップ、通常のLLM相談には含めない。[提供元・正規化・更新条件](WEATHER_DESIGN.md)も参照。

初期状態はオフ。変更には直近の `version` を使う。利用目的は `noncommercial` または `commercial`。提供元は `open-meteo`（非商用のみ）と `weatherapi`（キー必須）。商用への切り替えで検索・保存のために通信するときは、先に非商用提供元を停止する。

| action | JSON要求 | 成功時 |
|---|---|---|
| `status` | `{}` | 200。設定版、利用目的、提供元ID、地点の選択方法と表示名、鍵の設定有無、提供元一覧と対応機能。外部通信なし |
| `search` | `{"version":0,"usage":"commercial","provider":"weatherapi","name":"松本市","consent":true}` と必要な鍵 | 200。都道府県・地名と5分間有効な候補ID。提供元と設定版に紐付ける。候補なしは空配列 |
| `save` | `{"version":0,"usage":"noncommercial","provider":"open-meteo","source":"browser","lat":36.24,"lon":137.97,"consent":true}` | 200。検証後のstatusと現在値。座標の代わりに `source="city"` と `candidate_id`、または `source="saved"` で保存地点を再利用可能 |
| `current` | `{}` | 200。下記の状態と値。未設定なら外部通信なし |
| `disable` | `{"version":1}` | 200。地点、鍵、候補とキャッシュを消去し、オフのstatusを返す |

`search` と `save` は提供元・用途・同意と鍵の要否を送信前に検証する。鍵が必要なら書き込み専用の `api_key` または同一提供元の `reuse_key=true` の一方を指定する。緯度±90、経度±180の範囲と丸めを受信機で検査する。候補IDが別の提供元のものか期限切れの場合は409。不要な鍵、無効な組み合わせは422。未登録の提供元には送信しない。

以下は架空の表示例。時刻はUTCのRFC 3339。状態は `off`（未設定）、`fresh`（有効）、`stale`（前回値）、`unavailable`（表示可能な値なし）。未設定・取得不能なら `values` は `null`。個別の欠測も `null`。商用への移行中に旧提供元を停止した場合は `state="off", paused=true` を返す。認証・利用枠の再確認が必要なら `needs_attention=true` が付く。

```json
{
  "version": 1, "label": "登録した現在地", "paused": false, "state": "fresh", "provider": "open-meteo", "kind": "model", "time_kind": "valid",
  "valid_at": "2026-12-23T01:15:00Z", "fetched_at": "2026-12-23T01:17:00Z",
  "next_attempt_at": "2026-12-23T01:32:00Z",
  "values": {
    "condition": "partly_cloudy", "is_day": true, "temperature_c": 8.4,
    "humidity_pct": 67, "wind_ms": 1.8,
    "precipitation_mm": 0, "interval_seconds": 900
  }
}
```

`valid_at` は共通の基準時刻とし、`time_kind` を `valid`（モデルの対象時刻）または `updated`（提供元の更新時刻）にする。WeatherAPI.com は `kind="regional"`、`time_kind="updated"` を使い、期間不明の降水量と積算秒数はともに `null` とする。

要求が不正な場合は400、未認証401、権限不足403、未知の操作404、古い設定版・候補期限切れ409、本文4 KiB超413、値の誤り422、要求過多429、検索・保存時の提供元障害や機能の利用不可503。エラーは既存形式の `{"detail":"地点を選び直してください。"}`。天気提供元の障害だけなら `current` は200で状態を返し、画面全体のエラーを避ける。

#### 時間別予報・気象履歴・一時相談

同じ認証と4 KiB上限を適用する。既存の `status` は `capabilities`（提供元ID別の `forecast_hours`、`history_days`、`hourly_rain`、`local_ai`、`cloud_ai`）、`forecast_enabled`、`history_enabled`、`place_since` と、利用可能な場合に `target`（LLMの提供元、接続先、モデル、ローカル判定）を返す。

| action | 要求 | 成功時 |
|---|---|---|
| `save` の追加項目 | 任意の `forecast_enabled`、`history_enabled` と、履歴の初回設定時または地点変更時の `place_since`（日本時間の設置日、YYYY-MM-DD） | 機能は既定オフ。同じ登録地点・用途・提供元を再利用する場合は省略した設定を維持。設置日を指定しなければ履歴を有効にした時点から開始 |
| `forecast` | `{"version":1,"hours":24,"consent":true}` | 次の正時からの予報。全時間の降水量が揃う場合だけ合計を返す |
| `history` | `{"version":1,"period":"24h","consent":true}`。期間は `24h` または `7d` | 直前の正時までの地域の気象。設置前や取得範囲外は欠測 |
| `preview` | 下の例。外部モデルには `cloud_consent:true` も必要 | `preview_id`、`version`、`source`、`periods`、`target`、`system`、`content`、`expires_at`、`retain_until`。新規の気象取得・LLM呼び出しは行わない |
| `discard` | `{"preview_id":"確認時のID"}` | 確認用データを破棄し `{"ok":true}` を返す |

予報と履歴は `version`、`provider`、`kind`、`state`（fresh / partial / stale / unavailable）、`start_at`、`end_at`、`issued_at`、`fetched_at`、`expires_at`、`probability_kind`、`count`、`points`、`total_mm`、必要時の `reason` を返す。各点は現況の値に `valid_at`、`start_at`、`end_at`、`available`、`probability_pct` を追加する。[時刻と値の共通形式](WEATHER_DESIGN.md#時刻と値の共通形式)を参照。対象が無効なら403、同意不足は422、取得失敗で再利用可能な値がなければ503や429を返す。

一時相談の確認要求の例

```json
{"version":1,"node":"node-01","metrics":["moist","temp"],"environment":"field","periods":["current","24h","forecast"],"weather_metrics":["temperature_c","humidity_pct"],"question":"見回りで何を確認したらいいですか","consent":true}
```

`node` は子機の表示IDを1つ、`environment` は field / house / indoor / unknown を指定する。`periods` では過去の24hと7dを同時に選べない。気象項目は上の例に加えて `wind_ms`、`precipitation_mm`、`probability_pct`。未取得・古い期間、値のない項目は422。

確認後は同じWindows管理画面から `POST /api/v1/llm/chat` に `{"weather_preview_id":"確認時のID","weather_consent":true}` の2項目だけを送る。受信機は確認した内容を1回だけ送信し、通常のチャットの再試行や資料の再検索は行わない。確認要求の `consultation` は下記のAI相談と同じ形式で、確認時に会話と資料の抜粋を確定する。確認要求だけは上限2 MiB、ほかの天気操作は4 KiB。同意不足は422、設定変更・期限切れ・再利用は409。成功時は `ok`、`answer`、`provider`、`model`、`used_weather:true`、`weather_provider`、`weather_periods`、`retain_until`、`used_sensors:true`、`used_rag`（資料の抜粋があれば真）を返す。両指定がなければ従来の相談処理を使う。

### データ管理（Windows・Go版）

`POST /api/v1/backups/{action}` はすべて受信PCの同一ユーザー・同一ログオンのHTTPS管理画面専用です。ダウンロードにもWindows管理認証と `X-Tanokami-UI: 1` が必要です。APIキーのみの呼び出しは不可。GETでバックアップを公開しません。

| action | 要求 | 成功時 |
|---|---|---|
| list | 空 | 200、現在の概要 `current` と保存日時の降順の `items` |
| create | 空 | 201、保存後に読み戻して検証したバックアップの概要 |
| download | `X-Tanokami-Backup` に一覧のID | 200、検証済みの `.tanokami` バイナリ |
| preview | 同じID、またはIDなしでファイルを本文に送信 | 200、`current`、`backup`、10分有効の確認用 `token` |
| cancel | `X-Tanokami-Confirm` に確認用トークン | 204、該当する確認を取り消し |
| restore | 同じ確認用ヘッダー | 200、自動退避した `safety` の概要。確認したデータだけを復元 |

概要は `format`、`created`（UTC）、`farm`、`devices`（有効台数）、`readings`、`latest`（ミリ秒、未受信はnull）。保存済みの項目は `id`、`size`（バイト）、`safety` を含みます。確認は受信機ごとに直近1つです。競合、確認期限切れは409、アップロード超過は413、破損・互換性エラーは422、退避失敗は500です。

ベータ3のバックアップは `TANOKAMI/2` のgzip圧縮した行単位JSONです。構成履歴を `sensor_configs` に含めます。旧形式 `TANOKAMI/1` の復元時はバックアップ内の登録内容を初期構成とし、復元先の構成履歴は引き継ぎません。旧版では新形式を復元できません。圧縮後256 MiBまで、展開後1 GiB未満、1行8 MiB未満。対象は[Windows導入手順](WINDOWS_SETUP.md#データ管理)に記載。外部ファイルのSQLを実行せず、受信機側で列と型を照合します。復元は書き込みを確保して退避した後、同一のSQLiteトランザクションで全件置換します。退避失敗、参照整合性違反、確認内容の変更があった場合は確定しません。

### Windowsでの新規子機セットアップ（Go版）

`POST /api/v1/usb/{action}` は、受信機と同じPCでWindowsの本人確認と同一オリジン検査を通過したHTTPS画面専用。管理鍵だけでは利用できない。応答はキャッシュしない。

| action | 入力と応答 |
|---|---|
| `begin` | 空オブジェクト。現在接続中の基板を除外し、30分有効なセッションと保存済みWi-Fi名の一覧を返す。universal が true の場合はC3・S3の共通ファームに対応。commonC3 は旧画面用 |
| `detect` | session と role（child / gateway）。新しく接続した1台のチップ種別を返す。従来方式は確認時にリセットする。child で common=true の場合は共通ファームの未登録応答を確認し、chip と profile（例 S3-uart-16）を返す。同じ画面で書き込んだ場合は fingerprint（小文字コロン区切りの工場出荷MACのSHA-256、16進64文字）を渡し、受信機が照合する |
| `start` | session、transport（wifi / lora）、bed、crop、models（ID・Slot・Paramsの配列）、salt、Wi-Fiでは profile または ssid と password。202で非同期開始しセッションを消費する |
| `status` | 空オブジェクト。現在の処理段階、子機、受信後は時刻と設定版が一致する実測値を返す。欠測があれば sensor、全項目受信済みでセンサー正常なら complete |
| `reconnect` | 今回登録した未受信のWi-Fi子機の device、ssid、password。USBで同じ子機と確認した後に設定だけ再送。202で非同期開始 |
| `update-info` | 登録済み子機の device（表示IDも可）。登録済みの専用鍵とピン変更の有無を検査し、正式な device と更新先の版 common、legacy を返す |
| `update-image` | 正式な device、common（真偽値）、firmware（現在の版）、boardProfile、fingerprint（detectと同形式）。登録と対応版を検査し、device と target を返す。個別版のみローカルビルドした app（Base64）、sha256、table（パーティション表のSHA-256）を追加する |

更新操作はWindows管理認証を必須とし、未登録の子機は404、登録情報や基板の不一致とピン変更中は409、ビルド失敗は503。更新APIは鍵を発行せず、子機やDBへの書き込みも行わない。共通版は登録した基板の照合が必須。初期の個別版には基板の登録がないため、ブラウザーが同じUSB接続のまま子機IDの確認からROM識別に進む。書き込み対象と検証手順は[登録済みWi-Fi子機の更新](firmware/README.md#登録済みwi-fi子機の更新)を参照。

認証不可は401または403、競合・期限切れは409、入力不備は422、連携ツールを使えない場合は503。ブラウザーからの書き込みでは、利用者がWeb Serialの選択画面でUSBポートを指定する。受信機が設定を送るポートと実行コマンドはPC側で決める。共通ファームでは start はWi-Fi専用で、ビルドを省き、受信機がUSBに設定を転送する。公開ページはこのAPIを呼ばない。秘密情報は画面への応答、ログ、DB、プロセス引数に含めない。送信用の鍵は子機ごとに新規発行し、Windowsで暗号化して保存する。受信機はダイジェストだけを登録し、既存子機の鍵は変更しない。

### Linux・macOSでの子機セットアップと更新（Go版）

ユーザー向けインストーラーのHTTPS環境に限り、PC内の `GET /api/v1/health` と `GET /api/v1/data.js` に `X-Tanokami-Setup: unix` を付ける。LAN未開通時は `X-Tanokami-Scope: pc` も返す。管理画面は `https://127.0.0.1:8443` に限定する。別のLAN用証明書を使う受信口では、登録したIPv4と同じサブネットからの `POST /api/v1/readings` のみ通す。例外は受信機自身からの起動確認用 `GET /health`（本文 `ready`）。従来の手動構成には適用しない。

`POST /api/v1/usb/{action}` のうち `begin`、`detect`、`start`、`status`、`reconnect` の要求・応答は上記の共通Wi-Fi版と同じ。受信機がUSBを列挙し、追加された1台の識別情報を設定転送前に再照合する。管理鍵単独、転送接続、他オリジン、LANからのUSB操作は拒否する。USB操作にはこのPCからの直接HTTPS、同一オリジン、`X-Tanokami-UI: 1` と `X-Tanokami-USB` が必要。CLIは有効期間30分のUSB専用許可を本人用のローカルファイルで渡す。ブラウザーはフラグメントを直ちに取り除き、USB要求に限りメモリから使用する。ほかの書き込みには使えない。再発行とLAN停止で旧許可を無効化する。

LoRaは `transport:"lora"` で、LAN受信を有効にせずに利用できる。`radio-images` は `role`（`child` または `gateway`）ごとの公開ファームを `profiles` と `parts` で返す。`detect` は `common:true` と同じ役割を指定し、子機、中継機の順で実行する。`start` にWi-Fi情報を渡さない。設定が中断した場合の `status` は `stage:"radio_retry"` を返す。`radio-retry` には対象の `device` を指定する（受付202）。無線鍵と内部受信用の鍵は管理鍵と子機IDから用途別に導出し、ペアの保存ファイルには書かない。

`update-info` は登録済み子機の `transport`（`wifi` または `lora`）も返す。`update-image` は共通版のみで、同じ `transport` を必須とする。更新はUSBによる子機アプリ領域だけに限定する。LoRa中継機の更新には次の専用操作を使う。

### USB設定版のLoRa中継機（Windows・Linux・macOS）

同じ `POST /api/v1/usb/{action}` と各OSのローカルUSB認証を使う。Windowsの従来の個別ビルドは対象外。`begin` の `radioUSB:true` が対応を示す。新規は `common:true` と `transport:"lora"` で子機・中継機の順に確認する。追加時は子機だけを `detect` し、`start` に `gatewayID` を渡す。最初の子機のIDを中継機の登録識別子とし、子機の無線アドレスは2〜9を自動割当する。9台目や未登録の中継機は409。登録ファイルが壊れていて使用中のアドレスを特定できないときも、既存の正常な経路を維持し、登録済み中継機への子機追加を409で止める。

USB設定版のLoRa子機に対する `update-image` では、登録内容と `transport:"lora"`、`common:true` を照合する。個別ビルドの更新には切り替えない。Windowsでは `radio-retry` も設定完了までアプリ更新と同時に実行しない。更新ロックを取得できない場合は503を返す。

| 操作 | 入出力 |
|---|---|
| `gateway-list` | `gateways` に `id,name,chip,version,online,count,limit` を返す。旧版・初回接続前の版は空文字 |
| `gateway-pause` | `gatewayID` を照合し、対象のUSB受信を一時停止。`device,profile,target,gateway,lease` を返す |
| `gateway-image` | `gatewayID,lease,device,boardProfile,firmware,common,fingerprint` を照合し `device,target` を返す。旧1対1版は `single`、複数対応は `0.9.0` と `0.9.1`。本体は `radio-images` の `role:"gateway"` |
| `gateway-resume` | `gatewayID,lease` を照合し受信再開を要求。再接続後に各子機の登録を確認し `gateway-list` で状態を取得 |

正常時は200。`status` と `gateway-list` は、USB設定の保存中にも同じ認証で読み取れる。ほかの排他操作中に `gateway-pause` を要求すると409。更新の一時停止は3分、書き込み許可後は5分で自動解除。照合不一致・期限切れ・二重取得は409。アドレスと子機IDの組を照合し、測定を保存または重複確認してから同じアドレスと交換番号に応答する。追加分の無線鍵をDB・ブラウザーに渡さない。

未認証・期限切れは401または403、識別不一致やポート競合は409、個別版や保存済みWi-Fiの指定は422。受付成功時の `start` と `reconnect` は202。受信機には子機鍵のダイジェストだけを永続化する。Wi-Fiの設定再送に使う鍵は現在の登録処理中のメモリだけで保持する。管理用・子機用ともCAの発行秘密鍵は永続化しない。

### 4.1 計測値の受信（ESP32 → PC）

`POST /api/v1/readings`

単体オブジェクト、または `{"readings": [ ... ]}` の一括（最大 500 件）を受け付ける。

```json
{
  "schema_version": 1,
  "device_id": "soil-node-01",
  "site_id": "field-01",
  "sensor_id": "soil-rs485-01",
  "boot_id": "b-7f3a",
  "sequence": 1024,
  "timestamp": "2026-11-24T19:20:00+09:00",
  "soil_temperature_c": 18.6,
  "soil_moisture_pct": 32.5,
  "soil_ec_us_cm": 850,
  "soil_ph": 6.4,
  "nitrogen_est_mg_kg": 85,
  "phosphorus_est_mg_kg": 42,
  "potassium_est_mg_kg": 110,
  "salt_est_raw": null,
  "sensor_ok": true,
  "wifi_rssi_dbm": -62,
  "battery_mv": 3980,
  "battery_pct": 82,
  "firmware_version": "0.1.0",
  "data_quality": { "soil_ph": "reference_only", "nitrogen_est_mg_kg": "ec_derived_reference_only" },
  "errors": []
}
```

- `device_id`: 必須。`^[a-z0-9][a-z0-9-]{1,62}$`。未登録なら自動で devices に仮登録（`display_id` は `soil-node-01`→`node-01`）。
  **論理削除済み（`active=0`）の `device_id` は自動復帰させず 409 で拒否する**（下記）。
- `timestamp`: 省略可。無効・古すぎる・未来すぎる場合（±24時間超）はサーバ受信時刻を採用し `time_source="server"` を記録。
- `received_at`: 省略可。**`TANOKAMI_ALLOW_BACKFILL=1` のときだけ**、`now+60秒` 以下の過去時刻を受理して受信時刻として保存する（デモ履歴の投入用）。通常運用では無視する。
  `received_at` を明示したレコードは「履歴の後流し込み（アーカイブ）」として扱い、`POST /readings` のアラート判定を走らせない。
  実機ファームウェアはこの項目を送らないため、通常の受信はこの分岐に入らない。
  **バックフィルの上限と確認手段**: 過去に受け入れるのは既定で 31 日分まで（`config.BACKFILL_MAX_DAYS`）。
  有効かどうかは `GET /api/v1/meta` の `backfill_allowed`（真偽値）と `backfill_max_days`（31）で確認する。
  シーダはこの値を見て、無効なら「サーバを `TANOKAMI_ALLOW_BACKFILL=1` で起動し直す」よう案内すること（DB 直書きはしない）。
- 計測値は float/null。NaN/Inf/文字列は 422 で拒否（1件でも不正なら全体 422、部分成功させない）。
- `interval_minutes`: 省略可。**子機が実際に動いている周期（分）を申告する**（1〜1440）。省略時は「申告なし」。
  - サーバはこの値を**アラート判定（通信停止）に使う**。サーバ側の設定値（`devices.interval_minutes`）は
    **書き換えない**（設定は設定、実態は実態として別に保持する）。
  - 申告が無い子機（旧ファーム）は、従来どおりサーバ設定値で判定する。
  - 一度申告された値は、その後の送信で申告が無くても保持する（最後に確認できた実態として扱う）。
  - **アーカイブ投入（`received_at` 明示）では申告値を更新しない**（過去データで現在の稼働状態を上書きしない）。
  - 判定に使う周期の優先順位は **申告値 > サーバ設定値 > 既定値（5分）**。
- 重複: `(device_id, boot_id, sequence)` が揃っていて既存と同一なら `duplicate: true` を返し、二重保存しない（HTTP 200）。

**Go版の履歴再送（ファーム0.5.0以降）**

通常の送信は `schema_version: 1`（省略可）。履歴専用の送信は各測定に `schema_version: 2` を指定する。認証と子機の送信範囲は通常と共通。登録済みで有効な子機に限る（未登録・削除済みは409）。

- 必須項目は `device_id`、空でない `boot_id`（最大64バイト）、`sequence`（0〜4294967295の整数）、`timestamp`（受信時刻から過去14日以内、未来は60秒まで）。`received_at` の指定は不可。違反するバッチは全件422。
- `TANOKAMI_ALLOW_BACKFILL` は不要。24時間を超えても測定時刻を維持し、受信日時は実際に届いた時刻とする。履歴・集計では測定時刻を使用する。最新値、通信状態、地点、申告周期、アラートを変更しない。
- 対応する受信処理は `X-Tanokami-Replay: supported` を返す。履歴だけを送信し、全件保存済み（重複を含む）の場合はHTTP 200と `X-Tanokami-Replay: stored` を返す。応答が失われたら同じ識別子で再送できる。

応答 `200`:

```json
{
  "ok": true,
  "accepted": 1,
  "duplicate": false,
  "saved": [{ "id": 1234, "device_id": "soil-node-01", "received_at": "2026-11-24T19:20:03+09:00",
              "quality": { "soil_ph": "reference_only", "nitrogen_est_mg_kg": "ec_derived_reference_only", "soil_moisture_pct": "ok" },
              "flags": [], "alerts_created": ["moist_low"] }]
}
```

`401` は API キー不一致。`422` はスキーマ違反（FastAPI 標準の `detail`）。PC 側の保存に失敗したら `503`。

**`409` は「削除済みの子機からの受信」**。論理削除（`active=0`）された `device_id` の計測値は受け付けない
（受け付けると「削除したのにデータが増え続ける」状態になり、削除が意味を失う）。
子機を圃場へ戻したときは、同じ `device_id` で `POST /api/v1/devices` を送ると復帰する（§4.6）。
409では通常送信の即時再試行を止める。保存済みの履歴は子機に残る。

#### 型番の登録と子機への配信

- `GET /api/v1/sensor-models` は `{config_version:2, max_models_per_device:16, models:[...]}` を返す。各項目に型番ID、名称、配線、測定項目、設定値の範囲、仕様書URLがある。
- 管理者が `PUT /api/v1/devices/{device_id}/models/{model_id}` に `{"slot":0,"params":[]}` を送ると、全測定項目を一括登録し、適用する `config` を返す。同じ設定の再送では設定版と設置時刻を維持する。端子または測定項目の競合、枠数や送信サイズの超過は409、未定義の型番は404、端子番号・設定値の不備は422。DELETEは同じパスで全項目を外す。
- `GET /api/v1/nodes/{device_id}` の `node.model_limit`、`GET /api/v1/data.js` の各子機の `modelLimit` は最後の通常測定で申告された `firmware_version` で決まる。共通版0.8.2・0.8.3・0.8.4と個別版0.5.4・0.5.5・0.5.6・0.5.7は16枠、旧版・版未確認は8枠。履歴再送は変更に使わない。上限を超えた構成を受け取れない子機には構成ヘッダーを付けず、保存済みの設定は保持する。USBで共通版を初期登録する場合は基板の版を照合する。
- 子機は1件の計測POSTで `X-Tanokami-Sensor-Config: 2` を指定する。成功応答の同名ヘッダーは `v2|8|sht3x,0@0123456789abcdef` の形式。2番目の数値は従来の項目別設定のビット（1 照度、2 気温、4 湿度、8 土壌計を読まない）。以降は型番ID、端子、個別パラメーターをカンマで並べ、末尾に `@` と16桁の設定版を付ける。
- 子機は適用済みのヘッダー全文を計測JSONの `model_config` に付ける。受信機は該当する設定版の観測を設置時刻以降の最新値に使う。取り外し後の再登録は別の設定版になる。未同期の古い再送が届いても新しい設置の値に混入しない。旧ファームのヘッダー値1と項目別送信も受け付ける。未登録の測定項目は下記の契約に従う。

### 土壌以外の測定項目

親機はカタログまたは利用者が登録した識別子を、任意の `sensor_values` オブジェクトで受け取る。1記録につき64項目まで。値はその項目の保存単位で表した有限の数値または `null`。省略した項目には観測記録を作らない。土壌8項目は従来の専用フィールドを使用する。未登録の識別子や文字列を含むバッチは全件を `422` で拒否する。測定記録と追加項目は同じトランザクションで保存し、再送の重複判定も共有する。

```json
{"device_id":"soil-node-01","sensor_values":{"illuminance":0,"air-temp":22.5,"air-rh":null}}
```

子機が1件送信する際にヘッダー `X-Tanokami-Sensor-Config: 1` を付けると、成功応答の同名ヘッダーに `v1` と有効な項目がカンマ区切りで入る。この旧形式で指定できる追加項目は `illuminance`、`air-temp`、`air-rh`。I²Cの項目だけを搭載し土壌センサーがない構成では `no-soil` も返す。未設定は `v1`。設定は次の測定から有効で、ヘッダーのない旧受信機に接続した場合は直前の設定を維持する。

`GET /api/v1/devices/{device_id}/sensor-values/{sensor_type}?limit=50` は追加項目の実測履歴を測定時刻の新しい順で返す。上限は1000件。応答は `{"readings":[{"measured_at":"2026-12-05T10:00:00+09:00","value":0}]}`。まだ測定がない場合は空配列。取り外した項目の履歴も参照できる。`/api/v1/data.js` は搭載後に測った最新の追加項目を `nodes[].values` に、その測定時刻を `sensorTimes` に含める。欠測は `null`、未受信はキーを省略する。追加項目もGo版の履歴・書き出し・AI相談で扱う。独自項目を登録しても、読み取り方法や作物別のしきい値は自動で決まらない。

### 4.2 最新値（ダッシュボード用）

`GET /api/v1/nodes`

```json
{
  "farm": "第一圃場",
  "today": "2026-11-24",
  "updated": "2026-11-24 19:20",
  "nodes": [
    {
      "device_id": "soil-node-01",
      "display_id": "node-01",
      "bed": "A-1",
      "block": "A",
      "crop": "spinach",
      "crop_label": "ほうれん草",
      "depth_cm": 10,
      "status": "online",
      "quality": "良好",
      "note": "北区画。日当たり良好。",
      "battery_pct": 82,
      "rssi_dbm": -62,
      "last_seen": "2026-11-24T19:20:00+09:00",
      "measured_at": "2026-11-24T19:20:00+09:00",
      "received_at": "2026-11-24T19:20:03+09:00",
      "time_source": "device",
      "calibrated_at": "2026-09-12",
      "ph_calibrated_at": "2026-09-12",
      "interval_minutes": 15,
      "interval_source": "device",
      "configured_interval_minutes": 5,
      "reported_interval_minutes": 15,
      "reported_interval_at": "2026-11-24T19:20:03+09:00",
      "sensors": [{ "type": "moist", "depth": "10 cm", "cal": "2026-09-12", "note": "" }],
      "values": {
        "soil_temperature_c": 18.6, "soil_moisture_pct": 32.5, "soil_ec_us_cm": 850,
        "soil_ph": 6.4, "nitrogen_est_mg_kg": 85, "phosphorus_est_mg_kg": 42,
        "potassium_est_mg_kg": 110, "salt_est_raw": null
      },
      "quality_flags": { "soil_ph": "reference_only", "nitrogen_est_mg_kg": "ec_derived_reference_only" },
      "alerts_open": 1
    }
  ]
}
```

- `status`: `online` / `offline`。**最終受信（`received_at`）** が `max(3 × interval_minutes, 15分)` より古ければ `offline`（値は最終値のまま返す）。
  `measured_at` 基準にしないこと（圏外でバッファした子機を後から送った場合に誤判定するため）。`last_seen` = 最終 `received_at`。
- `interval_minutes` は**判定に使う周期**（`interval_source` が `device` なら子機の申告値、`server` ならサーバ設定値）。
  `configured_interval_minutes` はサーバ側の設定値で、申告があっても書き換えない。UI は両方を出して食い違いを見せる。
- 機器一覧は `display_id` 昇順。未登録で自動仮登録された機器も同じ並びに入る（`data.js` だけは圃場割当済みを先頭にする）。

> **2026-11-24 追記（qa-dev 指摘の反映）**
> - `last_seen` と `comm_stop` は `received_at` 基準。`measured_at` は `measured_at` フィールドで別途返す。
> - バックフィルの判定は「`received_at - measured_at > 24時間`」。`time_source` では判定しない（実機の通常レコードが全部バックフィル扱いになる不具合の修正）。
> - `POST /api/v1/readings` が評価するのは **計測値系（`MEASUREMENT_TYPES`）のみ**。監視系（`HEALTH_TYPES`）は定期ループと `run-monitor` だけが評価する。片方がもう片方を自動解決しない。
- 未受信の機器は `values` 全 null、`status="offline"`、`last_seen=null`。
- 機器一覧は登録順（`display_id` 昇順）。

`GET /api/v1/nodes/{device_id}` → 上記1件＋`history_summary`（24h の min/max/avg/count, 欠測率）。404 は未登録。

### 4.3 履歴（集計済みポイント）

`GET /api/v1/history?hours=24&interval=60&device=soil-node-01`

#### Go版の共通測定項目

従来の応答形式を保つため、追加項目を含めるときは `catalog=1` を指定する。対象は組み込み59項目（土壌8項目を含む）と受信機に登録されている独自項目。実機での動作は未確認の項目が多い。Python比較版はこの拡張の対象外。

| GET | 結果 |
|---|---|
| `/api/v1/nodes?catalog=1` | `measurements` に項目定義を追加。搭載中の追加項目の最新値は `nodes[].values` に列名で、測定時刻は `sensor_times` に項目IDで返す。設置前の値や履歴再送は最新値に使わない |
| `/api/v1/data.js?catalog=1` | 項目定義を追加。`values` は表示用の丸めを行う前の値。`values` と `sensorTimes` は項目IDを使用。範囲外・通信異常などがあれば `qualityWarnings` に項目ごとの表示名を返す |
| `/api/v1/history?catalog=1&hours=24&interval=15` | `measurements` と、時間枠ごとの平均・品質を返す。再送分も含む |
| `/api/v1/history.csv?catalog=1` | 集計前の受信記録。先頭は `ts,device_id,quality`。続いて各項目の値（列名・表示名・単位）と `quality:項目ID` の組を定義順に並べる。欠測値は空欄 |

項目定義は `id`（相談・センサー種別のキー）、`key`（履歴の列名）、`name`、`unit`、`decimals`、`reference`、`derived`。土壌用の列名は従来どおり。追加項目の列名は `sensor:` にIDを続ける。例えば照度の送信は `sensor_values.illuminance`、履歴は `points[i]["sensor:illuminance"]`、品質は `points[i].quality_flags.illuminance`。独自項目のIDが `count` でも、枠の受信件数 `count` と混ざらない。

#### 土壌計の非対応項目（Go版）

- `sensor_parts` に土壌水分、地温、EC、pH、N、P、K の7項目があり、塩分の登録がない子機では、塩分欄の値を除外する。`soil8` の読み取り設定または `soil-kit` の型番設定がある子機では、土壌8項目のうち登録した項目だけを使う。登録情報がない場合や、旧形式で一部の項目しか登録されていない場合には、値が0という理由で非対応と判定しない。
- 新規受信時は品質判定と保存の前に非対応の値を `null` にする。既存の記録は書き換えない。受信時と読み出し時に、子機ごとに `measured_at` 以下で直近の構成を使う。再送時も同じ。測定時刻を採用できず受信時刻を使った場合はその時点の構成を使う。移行前の記録には移行時の構成を使い、それ以前の変更は推定しない。
- 通常の履歴と `catalog=1` のどちらでも、平均や品質を計算する前に子機ごとに除外する。受信件数は変わらない。対応する子機の測定値が1つもなければ、履歴・JSONの値は `null`、履歴CSVの値は空欄、項目別の品質は `missing`。AI相談の集計にも含めない。単一子機の相談で対象期間に非対応の項目だけを指定すると422。変更前のグラフと再集計結果が異なる場合は409。
- [回帰テスト](go/internal/api/soil_support_test.go)で、7項目の子機と塩分対応の子機を混ぜた集計、正当な0、過去の記録、新規受信、CSV、AI相談を確認する。

#### 子機ごとの構成履歴（Go版）

`GET /api/v1/devices/{device_id}/sensor-history` は200で `{"changes":[...]}` を返す。子機の表示IDも指定できる。不明な子機は404、履歴がない場合は空配列。認証は他の子機情報の取得と同じ。各要素は新しい順で、構成の適用開始時刻 `effective_at`（Unixミリ秒、移行前からの初期構成は0）、適用後の項目ID一覧 `sensors`、追加・取り外し・読み取り設定変更の項目ID一覧 `added`、`removed`、`changed` を含む。読み取り設定のトークンは返さない。

登録の変更と履歴の保存は同じトランザクションで行う。一括登録は1回と数え、校正やメモだけの更新は含めない。同じミリ秒の変更は登録順で後の構成を使う。物理的に交換した日時は検出できない。交換に合わせて登録を変更すること。時系列の集計とグラフからの相談では、現在取り外されていても、測定当時の有効な値を使う。

#### 集計の規則

- 各項目を独立に集計する。有効な数値がなければ `null` と `missing`。0は有効。受信件数は項目数によって増えない。各項目と時間枠の品質は、それぞれ値がある記録の中で最も重いフラグ。追加項目は原則 `unverified`。`sensor_ok=false` または `CRC_ERROR` が記録された場合は `crc_error` とする。pHの参考値とN・P・K・塩分のEC由来の区分は項目定義にも残す。
- 時間枠数と定義数の積が50万を超える集計は422。通常の履歴にも適用する点数制限は下記のとおり。
- 画面の［時系列］→［書き出し］は、子機ごとに集計した時間枠をCSV・JSONに保存する。土壌8項目のほか、搭載中または対象期間に値がある登録項目を含む。グラフの選択数による制限はない。JSONの `records[].values` と `qualityFlags` は項目IDで参照する。［概要］のCSVは最新値と前日比較。

#### 通常の履歴とグラフ

Go版で `chart=1` を指定すると、通常の履歴に集計終了時刻 `end_ms`（Unixミリ秒）が加わる。測定履歴からAIに相談するときの再集計に使う。

Go版で `device` と `dashboard=1` を指定すると、通常の履歴に `comparison` が加わる。基準は最新の通常測定の `measured_at`。その24時間前から測定間隔の半分以内（片側最大30分）で最も近い値を `previous` に短縮キーで返す。再送分も比較に使う。基準がないときは `comparison: null`、比較できない項目はキーなしまたは `null` とし、0で補わない。

- `hours`: 1〜8760（既定 24）。`interval`: 分（1〜4320、既定 60）。`device`: 任意。省略時は全機器の**時刻バケット横断平均**。
  `interval` の上限 4320 は履歴画面の「6ヶ月」レンジ（`hours=4320&interval=2880`）を満たすため。
- **点数上限 5000**。`hours × 60 ÷ interval + 1` が 5000 を超える要求は **422**。
  （`hours=8760&interval=1` は 525,601 点・実測 127MB になったため）
  422 の `detail` には実際の点数と、必要な `interval` の下限を示す。
- 応答の `points[]` は**時刻昇順**。データが無いバケットは `null` 埋め（0埋めしない）。
- 本数は `hours × 60 ÷ interval + 1`（現在時刻を含むバケットを末尾に含めるため）。例: `hours=24&interval=60` → 25 点。
- ダッシュボードと履歴画面は、初期表示で過去24時間を15分ごとに集計する（97点）。
  「自動」では、1時間・6時間は5分、24時間は15分、3日は30分、7日は1時間、30日は6時間、3か月・半年・1年は1日ごとに表示する。
  手動で指定した間隔は、期間を変更しても選択できる範囲で維持する。選択範囲を外れると自動に戻る。
  表示間隔を変えても子機の測定間隔は変わらない。同じ時間帯に複数の測定値があれば、項目ごとに欠測を除いて平均する。

```json
{
  "device": "soil-node-01",
  "hours": 24,
  "interval_minutes": 60,
  "start": "2026-11-23T19:20:00+09:00",
  "end": "2026-11-24T19:20:00+09:00",
  "points": [
    { "ts": "2026-11-23T20:00:00+09:00",
      "soil_temperature_c": 17.9, "soil_moisture_pct": 33.1, "soil_ec_us_cm": 810,
      "soil_ph": 6.4, "nitrogen_est_mg_kg": 84, "phosphorus_est_mg_kg": 41,
      "potassium_est_mg_kg": 108, "salt_est_raw": null,
      "count": 12, "quality": "ok" }
  ]
}
```

- 空のバケットは `{"ts": ..., "soil_temperature_c": null, ..., "count": 0, "quality": "missing"}`。
- `quality`: バケット内で最悪のフラグ（`ok` < `reference_only` < `out_of_range` < `crc_error`）。

`GET /api/v1/history.csv?hours=168&device=soil-node-01` → BOM付きUTF-8 CSV（列: `ts,device_id,soil_temperature_c,soil_moisture_pct,soil_ec_us_cm,soil_ph,nitrogen_est_mg_kg,phosphorus_est_mg_kg,potassium_est_mg_kg,salt_est_raw,quality`）。集計せず生レコード。

### 4.4 アラート

`GET /api/v1/alerts?state=open&limit=200`

```json
{
  "alerts": [
    {
      "id": 12,
      "device_id": "soil-node-04",
      "display_id": "node-04",
      "type": "comm_stop",
      "severity": "注意",
      "title": "通信が停止",
      "detail": "最終受信 11/24 17:30。電池と設置状態を確認してください。",
      "state": "unconfirmed",
      "detected_at": "2026-11-24T18:00:00+09:00",
      "acknowledged_at": null,
      "resolved_at": null,
      "auto_resolved": 0,
      "action": "現場の子機と電池を確認"
    }
  ],
  "open": 1
}
```

- `state`: `unconfirmed` / `holding` / `resolved`。`?state=open` は `unconfirmed`＋`holding`。
- `severity`: `注意`（要対応）/ `情報`。
- `type` は §5.2 の固定集合のみ。
- `open` は件数（応答全体のメタ）。`auto_resolved` は自動復旧で閉じたか（1/0）、`action` は次に取る行動の短文。
- `POST /api/v1/alerts/{id}/ack` body `{"state":"holding"}` または `{"state":"resolved"}`。`{"state":"unconfirmed"}` で差し戻し可。応答 `{"ok":true,"alert":{...}}`。404 は無い id。

### 4.5 補助

| メソッド | パス | 内容 |
|---|---|---|
| GET | `/api/v1/health` | `{"ok":true,"db":"...","devices":12,"readings":1234,"alerts_open":2,"server_time":"...","version":"1.0.0"}` |
| GET | `/api/v1/meta` | `measurements`（項目カタログ）、`crops`、`thresholds`、`alert_types`、`quality_flags`、`quality_flag_labels`、`sensor`、`schema_version`、`backfill_allowed` |
| POST | `/api/v1/admin/run-monitor` | 監視系アラート（comm_stop/battery_low/cal_expired）を即時評価。`{"ok":true,"changed":{...}}` |
| GET | `/api/v1/data.js` | **モックアップ互換**。`window.TANOKAMI_DATA = {...}; window.TANOKAMI_LIVE = true;`（§6） |
| GET | `/api/v1/readings?device=&limit=100` | 生レコード（新しい順）。`/api/v1/readings/latest` は機器別最終値 |
| GET | `/api/v1/readings/latest` | `{"readings": {device_id: {measured_at, received_at, 計測値...}}}` の辞書（未受信の機器は含まない） |

### 4.6 子機・センサー構成と校正（`sensors.html` の実データ化）

`mockup/sensors.html` の校正履歴・子機の追加削除を実データにするための API。書き込み系は `require_api_key`（未設定なら開放）。

| メソッド | パス | 内容 |
|---|---|---|
| GET | `/api/v1/devices` | 子機一覧＋搭載センサー＋校正履歴（`nodes` と同じ形＋`calibrations`） |
| POST | `/api/v1/devices` | 子機を登録。`{display_id, bed, crop, depth_cm, calibrated_at, note, sensors:[種別キー...]}` |
| PATCH | `/api/v1/devices/{device_id}` | 圃場情報の更新（`bed` / `block` / `crop` / `depth_cm` / `note` / `interval_minutes` / `active`） |
| DELETE | `/api/v1/devices/{device_id}` | **論理削除**（`active=0`）。計測値・アラート・校正履歴は残す |
| POST | `/api/v1/devices/{device_id}/sensors` | センサー搭載を追加。`{type, depth, cal, note}`。重複は 422 |
| PATCH | `/api/v1/devices/{device_id}/sensors/{type}` | 深さ・メモ・校正日の更新 |
| DELETE | `/api/v1/devices/{device_id}/sensors/{type}` | 搭載を外す。404 は未搭載 |
| GET | `/api/v1/sensor-types` | 種別カタログ（農業用59項目＋独自項目。`key`/`name`/`units`/`unit`/`calDays`/`builtin`） |
| POST | `/api/v1/sensor-types` | 種別の追加。`key` は `^[a-z0-9][a-z0-9-]{0,46}$`、`cal_days` は 7〜730。旧版で削除済みでも記録が参照するIDの再使用は 409 |
| DELETE | `/api/v1/sensor-types/{key}` | 未使用の独自種別だけ削除可。組み込み、搭載中、過去の記録や読み取り設定で参照中は 409 |
| GET | `/api/v1/calibrations?device=&limit=` | 校正履歴（新しい順） |
| GET | `/api/v1/calibrations.csv` | 校正履歴の CSV（BOM付き） |
| POST | `/api/v1/devices/{device_id}/calibrations` | 校正を記録。`{performed_at, types[], performed_by, note}`。**追記のみ** |

- 校正を記録すると、対象センサーの `calibrated_at` と `devices.calibrated_at`（pH は `ph_calibrated_at`）が更新され、
  品質フラグ（`calibration_expired`）と `cal_expired` アラートの前提が即時に見直される。
- 搭載センサーの正は `sensor_parts` テーブル。`GET /nodes` の `sensors[]` はそこから作る。
- `POST /devices` の `sensors` は**種別キー配列 or `[{type, depth, cal, note}]`**。CO₂計を明示的に搭載した子機は `co2` を選んで送信できる。既定の土壌計には含めない。
- 過去の校正履歴は消さない（追記のみ）。子機を論理削除しても履歴は残る。
- **論理削除（`active=0`）された子機は、同じ `device_id` で `POST /devices` すると復帰する**（圃場での機器入れ替え用）。
  一覧・詳細・操作系は 404 になるが、`GET /calibrations?device=` と `/calibrations.csv` では履歴を参照できる。
- **短いテキスト項目（`bed` / `block` / `note`）は長さと文字種を制限する**（画面の表示崩れと、
  将来 innerHTML へ流す改修での事故を防ぐ多層防御）。
  `bed` 40文字・`block` 20文字・`note` 300文字まで。**制御文字**と **`<` `>`** は 422。
  日本語・記号（ハイフン/スラッシュ/括弧/空白）は通常どおり使える。

#### 測定項目の試し読み（Go版・Wi-Fi）

`GET /api/v1/sensor-models` の `probe_version: 1` が画面の対応目印。管理側は `POST /api/v1/devices/{device_id}/probe` を使う。通常の管理認証を要求し、子機鍵での操作は403。すべてJSONで、要求の上限は2 KiB。

| 操作 | 要求の例 | 動作 |
|---|---|---|
| 自動検出 | `{"action":"start","metric":"air-temp"}` | 測定項目に対応する候補を作成。通常通信を最大15分待つ |
| 機器単位の自動検出 | `{"action":"start","metric":"moist","group":true}` | `GET /api/v1/sensor-models` の `probe_groups: true` が対応目印。土壌計または温湿度計を対象とし、手動指定との併用は422 |
| 手動指定 | `{"action":"start","metric":"water-level","manual":{"metric":"water-level","method":"s16","address":7,"register":12,"gain":0.1,"offset":0}}` | [対応範囲](firmware/README.md#型番が分からない機器を試し読みする)内の読み取り条件を検証 |
| 経過確認 | `{"action":"status","id":"0123456789abcdef"}` | id省略時はその子機の進行中の試行か idle / unsupported |
| 登録 | `{"action":"confirm","id":"0123456789abcdef","choice":0}` | 受信済みの候補から0始まりの番号を指定。登録する値や設定の差し替えは受け付けない |
| 一括登録 | `{"action":"confirm","id":"0123456789abcdef","choices":[0,2]}` | 同じ接続先の未登録かつ値のある候補を配列の位置で指定。1回のトランザクションで選択分だけを追加し、`{"ok":true,"parts":[…]}` の各要素に metric、reader、source、config を返す |
| 中止 | `{"action":"cancel","id":"0123456789abcdef"}` | その試行を破棄 |

試行は子機ごとに1件、受信機のメモリだけに置く。200応答の `state` は waiting、reading、ready、empty、changed、unsupported。候補 `choices` は測定項目（metric）、機器の接続先（source）、読み取り方法とその条件、値（value）の組。測定値0は選択可、nullは不可。応答待ちは90秒、結果の有効期間は受信から10分。received と expires はUnixミリ秒。機器構成やピンの変更、同時実行、期限切れ、競合は409、非対応の条件は422。登録時はトランザクション内で構成を再検査する。

専用鍵で認証した単一の新規計測（schema 1）で、子機は `X-Tanokami-Sensor-Config: 2` と `X-Tanokami-Probe: 1` を送る。受信機は保留中の要求を応答の同名ヘッダーに `試行ID|候補1|候補2` の形式で一度だけ載せる。子機は同じ `POST /api/v1/readings` に `X-Tanokami-Probe: result` と `{"probe_id":"0123456789abcdef","values":[0,null]}` を返す。子機の認証範囲と試行IDが一致した結果だけを採用し、通常の計測・履歴・再送・アラート・LLMには渡さない。

機器単位の試行では `group: true`、子機の上限 `limit`、空き枠 `free`、処理済み件数 `completed`（0なら省略）を返す。候補ごとの `source` で表示をまとめ、`installed: true` は登録済み、`received` はその回の受信時刻。土壌計は7項目、塩分を明示または登録済みの場合のみ8項目。温湿度計は気温と相対湿度。単一試行との混在、重複、空配列、欠測、別の接続先、既存項目や上限を超える選択は409で全件拒否する。選択外の登録・校正・履歴は変更しない。

子機が `X-Tanokami-Probe-Limit: 16` を併記した場合は、最大2接続先の計16項目を一度で送る。従来版には3項目ずつ要求し、応答のない接続先の残りは省く。最終回の空き枠では、値を取得できた接続先に限り、以前の回で欠測した項目を再度要求する。再取得した項目の `received` は再取得時刻とし、通常測定の値は転用しない。続きは次の通常通信を最大15分待ち、各回に別の試行IDを払い出す。画面で使うIDは固定し、全件が確定するまで登録不可。古い応答や中止した試行への応答は409、応答の要素数が異なると422。単一試行は従来どおり。

候補は `r~metric~method~address~register~gain~offset`。方式は soil8、sht、lux、ds、u16、s16、adc。登録後だけ末尾に `@設定版` を付け、既存の v2 設定に混在させる。型番は1型番1枠、試し読みから登録する設定は1項目1枠で合計最大16枠、全体768バイトまで。子機情報の各センサーには読み取り条件 `reader` と接続先 `source` を返す。項目単位での解除には通常のセンサー削除を使う。型番による一括設定は従来どおり。

新規USB設定ではWi-Fiのみ `probeMetric` に測定項目を指定して `models: []` で開始できる。子機はセンサー未登録の `v2|8` で接続する。接続確認後、`probe_metric` を使って測定項目を引き継ぐ。

#### センサーの接続ピン（Go版・共通Wi-Fiファーム 0.7.0 以降）

- `GET /api/v1/devices/{device_id}/pins` は未報告の場合 `{"supported":false}`。報告済みの場合は supported=true、profile、revision、allowed（GPIO候補）、defaults（初期値）、applied（現在使用中）、staged（次回起動用に保存済み）、desired（管理者の指定）を返す。profile は [対応範囲](firmware/README.md#対応範囲と初期配線) のチップ・接続・容量をハイフンで連結した識別子。
- `PUT /api/v1/devices/{device_id}/pins` は管理認証必須。例 `{"profile":"C3-usb-4","revision":1,"pins":[21,20,5,6,7,3,10]}`。200 で希望値を保存し revision を進める。未報告・基板や世代の不一致は409、候補外・重複・個数不正は422。
- 配列は順に RS485 TX、RX、方向、I²C SDA、SCL、1-Wire/SDI-12、パルス/接点。すべてGPIO番号の整数。各配列をカンマ区切りにし、専用鍵で認証した本人の通常送信（schema 1、単一、新規）に `X-Tanokami-Pins: profile;applied;staged` を付ける。受信機は staged と desired が異なる間だけ応答に `X-Tanokami-Pins: profile;desired` を付ける。子機は検証してNVSに保存し、次回起動時に反映する。不正な拡張ヘッダーは無視し、測定値の受信は継続する。

### 4.7 LLM 接続・設定・RAG（`llm.html` の実データ化）

クラウドは **OpenAI 互換 API** を共通の入口にする（OpenAI はそのまま、Anthropic と Google Gemini は
それぞれ OpenAI 互換エンドポイントを持つ）。ローカル（LM Studio / Ollama / vLLM）も同じ形で呼ぶ。

| プロバイダー | 接続タイプ | 既定エンドポイント |
|---|---|---|
| `openai` | cloud | `https://api.openai.com/v1` |
| `anthropic` | cloud | `https://api.anthropic.com/v1` |
| `google` | cloud | `https://generativelanguage.googleapis.com/v1beta/openai` |
| `azure` | cloud | `https://<resource>.openai.azure.com/openai/deployments/<deployment>`（`api-key` ヘッダ） |
| `lmstudio` | local | `http://127.0.0.1:1234/v1`（既定。検証済みモデル `ternary-bonsai-2.5-27b`） |
| `ollama` | local | `http://localhost:11434/v1` |
| `vllm` | local | `http://localhost:8000/v1` |
| `custom` | custom | 任意の OpenAI 互換 |

**APIキーはサーバの環境変数から読む**（`TANOKAMI_LLM_KEY_OPENAI` / `..._ANTHROPIC` / `..._GOOGLE` など）。
DB・レスポンス・画面には保存しない。ローカルはキー不要。

| メソッド | パス | 内容 |
|---|---|---|
| GET | `/api/v1/llm/config` | 設定・プロバイダー一覧・キー設定状況・資料一覧 |
| POST | `/api/v1/llm/config` | 設定の保存（`provider`/`model`/`endpoint`/`timeout_sec`/`max_tokens`/`temperature`/`reasoning_effort`/`prompt` ほか） |
| POST | `/api/v1/llm/test` | **実際に接続先へ問い合わせる**接続テスト（`/models`→だめなら最小チャット） |
| POST | `/api/v1/llm/chat` | Go 版は資料検索・再試行を含め最長5分。LM Studio はリクエストで `timeout_sec` を省略すると、接続確認の設定とは別に回答を最長5分待つ。時間切れは 502 で理由を返す。 センサー値＋参照資料（RAG）を渡して回答。`use_sensors` / `use_rag` / `top_k` で切替 |
| POST | `/api/v1/llm/documents` | 資料の取り込み（`text` / `url` / `content_base64`）。PDFはブラウザーで抽出した `text` と `pages` を使う |
| PATCH | `/api/v1/llm/documents/{id}` | 有効・無効の切替（RAG 対象から外す） |
| DELETE | `/api/v1/llm/documents/{id}` | 資料の削除 |
| POST | `/api/v1/llm/reindex` | Go版では有効な登録資料を再索引 |

**AI相談の回答言語**　ダッシュボードは `POST /api/v1/llm/chat` に任意のヘッダー `X-Tanokami-Language` を付ける。`ja` は日本語、`en` は英語で、そのリクエストに限って保存済みの `language` より優先する。ヘッダーの省略時や対象外の値では保存済みの設定を使う。受信機の共有設定は変更しない。Go版ではグラフの測定結果と考察の再依頼にも同じ言語を使う。

天気を含める場合は `POST /api/v1/weather/preview` で同じヘッダーを受け取り、回答言語を送信確認時の指示に含める。確認後の `POST /api/v1/llm/chat` は `weather_preview_id` と `weather_consent` だけを本文に入れ、プレビューで確定した指示を使う。

Go版の `POST /api/v1/llm/test` は本文なし、またはJSONオブジェクトを受け付ける。本文なしと `{}` では保存済みの設定を使う。空白だけの本文、壊れたJSON、複数のJSON、配列、`null` は422、16 MiB超は413を返す。いずれも接続先に問い合わせない。モデル一覧取得とチャットで接続先が返したHTTPエラーの本文は画面に渡さない。

Go版で `models_only: true` を指定すると、設定を保存せずにモデル一覧だけを取得する。最小チャットへの切り替えは行わない。取得成功時は `ok: true` と `models`（候補がない場合は空配列）、失敗時は `ok: false` と `error` を返す。真偽値以外は422。省略時と `false` の場合は通常の接続テストを行う。

Go 版はローカル接続に `provider: "unsloth"` を追加する。既定の接続先は `http://127.0.0.1:8888/v1` で、ループバックに限定し、認証ヘッダーを送信しない。`POST /api/v1/llm/test` は `/models` のうち `loaded: false` を除いた候補を返す。通常の接続テストでモデル名を空文字で渡すと、先頭の候補を応答の `model` に入れる。候補がない場合は `ok: false` とし、推論や設定保存は行わない。チャットではUnsloth Studioへの要求から `reasoning_effort` を省き、保存済みの思考設定は他の接続先用に保持する。チャットの送信前にもモデル一覧を確認する。選択したモデルが候補にない場合や一覧を取得できない場合は、質問や測定値を送信しない。

**資料検索の設定（Go版）**

- `GET /api/v1/llm/config` は `settings.embedding` に `provider`、`endpoint`、`model` を返す。回答用の同名設定とは独立している。`rag.external` は埋め込みが受信PC以外の場合に真。`documents[].vector_count` は現在の設定に一致するベクトルの件数。
- `POST /api/v1/llm/config` には `{"embedding":{"provider":"lmstudio","endpoint":"http://127.0.0.1:1234/v1","model":"埋め込みモデルのID"}}` を指定できる。省略時は変更しない。`{"embedding":{"provider":"off"}}` はキーワード検索のみ。受信PC以外はHTTPSを必須とし、外部接続先への設定変更には `embedding_consent:true` が必要。設定不備は422。既存DBでは、初回に従来のプロバイダーと既定の埋め込みモデルを引き継ぎ、未対応なら `off` とする。
- `POST /api/v1/llm/test` の本文に同じ `embedding` を指定すると、保存せずに定型文を埋め込み、`ok`、`method:"embedding"`、`model`、`dimension`、`error` を返す。モデル一覧は通常の `models_only:true` を使う。
- 統合画面の外部埋め込みは `consultation.embedding_consent:true` と、保存済みの設定に一致する `consultation.embedding_target` があるときだけ使う。同意がなければキーワードで検索し、同意済みの外部送信先が異なる場合は422。天気の相談では確認要求時に検索する。登録資料の索引作成と従来のチャットAPIは保存済みの検索設定を使う。
- 通常のチャット応答に `search_method`（`hybrid`、`keyword`、検索対象がない場合は空文字）、`search_note` を含める。`citations[].method` は `keyword`、`vector`、`hybrid`、明示選択で一致がなかった場合は `selected`。`score` は検索順位を統合した値で、確率ではない。

**AI相談（Go版・全画面共通）**

- `GET /api/v1/llm/config?dashboard=1` は確認用の `dashboard_target` を追加する。値は `provider`、`model`、公開用の `endpoint`、受信PC内を表す `local`。有効な相談先がなければ `null`。
- `POST /api/v1/llm/chat` で `dashboard_node` に1台の表示IDを指定する場合、取得した `dashboard_target`、空でない `metrics`、`question`、`use_sensors: true`、`use_rag` が必要。従来の `consultation` なしの要求では `use_rag: false` に限る。外部モデルでは `cloud_consent: true` も必要。設定の不一致は409、子機・項目・同意の不備は422。接続先はサーバーの保存設定から決める。
- Go版の `metrics` は共通定義の `id` を使用する。例は `["moist","illuminance","my-meter"]`。最新値・期間集計・グラフ照合・天気を含む相談で同じ定義を使う。項目名・単位も送信されるため秘密情報を含めない。共通定義では名前・単位の改行や制御文字を空白に置き換え、各64文字まで使用する。受信機は画面の選択に合わせて記録を引き直す。未選択の測定値を送らず、名前や単位を指示として扱わない。
- 相談画面のグラフは `GET /api/v1/history?device=node-01&analysis_days=7&catalog=1&metric=illuminance&metric=air-temp` のように `metric` を繰り返して指定できる。省略時は全定義。未知・重複は422。`dashboard_sample.sensor_times` を含めた場合は選択した項目の測定時刻も照合し、不一致は409。
- Go版のグラフからの相談は `POST /api/v1/llm/chat` に `history_chart` を追加する。`dashboard_node` は子機の表示IDまたは空文字（圃場全体）、`metrics` は重複しない短縮キー1〜6個、`use_sensors: true`、`consultation` は必須。相談先と外部送信の同意は概要と同じ。`analysis_days`、`dashboard_sample`、天気の確認とは併用しない。
- `history_chart` の `hours`、`interval_minutes`、`end_ms` は履歴応答と同じ整数。`series` は短縮キー別に表示した集計値の配列（単位変換前、欠測は `null`）、`units` は同じキー別に表示単位を指定する。標準単位のほか地温は °F、ECは mS/cm、pHは空文字を使用できる。5分刻みの先頭の記録なしの枠は最初の記録まで省略し、最低13枠は残す。全欠測なら省略しない。
- 受信機は同じ終了時刻まで再集計し、画面の値と一致した項目だけを表示単位で最大48区間に要約する。終了時刻が未来または15分より前、照合不一致、全欠測は409、項目・単位・期間の不備は422。通常の履歴と同じ点数制限を適用する。
- グラフからの相談に成功した場合、`answer` は「測定結果」と「AIの考察」を含む文字列。受信機が選択順に全項目の品質区分と推移を出力する。考察に数字や内部用の記号が残る場合は採用しない。受信機がローカルと判定した接続先に限り、同じモデルに項目名・数値を除いた増減や反転、欠測の情報だけを渡してグラフ全体の考察を1回再要求する。全体の期限内で最長60秒とし、質問・資料・会話は再送しない。採用できる考察がなければ測定結果とその旨を表示する。モデルの思考欄は返さず `reasoning` は `null` とする。資料情報は従来どおり `citations` で返す。モデルの呼び出しに失敗した場合は従来どおり502。
- 統合画面の `consultation` は `mode`、`document_ids`、`attachments`、`turns` のオブジェクト。測定なしの相談は `dashboard_node:""`、`metrics:[]`、`use_sensors:false` とする。相談先と外部送信の同意は測定ありと同じ。
- `mode` は `auto`（有効な候補のうち質問に関連する箇所）、`manual`（選択した1〜4件）、`off`（登録資料なし）。`document_ids` は重複のない正整数の配列で最大500件。無効・削除済み・未索引のIDは422。資料候補の絞り込みと順位付けは受信機内で行い、資料庫の設定は変更しない。
- `attachments` は最大3件、抽出本文の合計は1 MiB以内。UTF-8の .txt、.md、.csv は `{name,text}` で合計256 KiB以内。拡張子 .pdf は `{name,text,pages}` を使う。添付は登録資料とは独立して扱う。`document_ids` か `attachments` が1件以上なら `use_rag:true`、それ以外は偽。通常回答の `citations` に渡した抜粋の資料名と1始まりの番号を返す。PDFの抜粋には物理ページ番号 `page`（1始まり）も返す。添付の `document_id` はその要求内だけで有効な負数。
- Go版のPDF登録は `POST /api/v1/llm/documents` に `{"name":"手順.pdf","kind":"pdf","pages":2,"text":"表紙\f本文"}` を送る。添付・登録ともブラウザー内で原本（最大10 MiB）を抽出し、各ページの本文を改ページ文字（JSONの `\f`）でつなぐ。空ページも位置を保つ。`pages` は1〜300で区切り数＋1に一致させ、本文はUTF-8で1 MiB以内。本文が空、ページ情報が不正、URL取得や `content_base64` によるPDF原本の取り込みは422。登録した本文はページ単位で分割し、再索引時もページ番号を維持する。
- 登録時に資料名・種類・整形済み本文が一致すれば既存のIDを返す（`created:false`）。同名でも本文が異なれば別資料になる。再登録では無効な資料を有効に戻さない。有効な資料に索引がなければ再作成する。`document.embedded` は現在の埋め込み設定で全抜粋のベクトルがそろった場合に真。
- `turns` は直近3往復までの `{question,answer}` の配列（各1000文字・2000文字以内）。会話と添付は受信機のDBに保存しない。履歴の保存・再開・削除はブラウザー内で行う。
- 概要画面は `dashboard_sample` に確認した `time`（時分秒）、`crop`（表示名）、`values`（選択した短縮キーと数値のみ）を含める。受信機は最新の測定と照合し、違っていれば409を返してモデルへの送信を止める。相談には受信機の値を使用する。旧クライアントが省略した場合は従来どおり最新値を使用する。
- Go版の概要画面では `analysis_days`（整数1〜90、範囲外・型違いは422）を指定できる。自動選択時も画面で確定した日数を送る。応答の `sensor_period` は1日なら `24h`、それ以外は `7d` など。省略時は従来の直近の正時までの24時間を使用する。新しい画面はグラフの `end_ms` を `analysis_end_ms` に指定する。未来・15分より古い値・日数なしでの指定は409。再取得してから送信する。
- `GET /api/v1/history?device=node-01&analysis_days=7` は通常の履歴と同じ閲覧権限で、指定した1台の相談用グラフを返す。子機の省略・不正な日数は422、未知の子機は404。応答は `analysis_days`、`start`、`end`、`end_ms`、`step_hours` と、測定項目の短縮キー別の `series`。各項目に平均値の配列 `values`（欠測は `null`）、有効件数 `count`、1件以上ある時間枠数 `hours`、最初と最後の有効時刻 `first`・`last`（未観測は `null`）を含む。日数を指定しない通常の履歴応答は変更しない。
- 集計は測定時刻を基準に、終了時点から指定日数をさかのぼる。1日は1時間、2〜3日は3時間、4〜7日は6時間、8〜14日は12時間、15〜90日は24時間ごと。AIには選択した項目だけを使い、2日以上では直近24時間の時間別内訳も含める。記録がある時間枠でも一部の測定が欠ける場合がある。
- 天気を含める場合は `POST /api/v1/weather/preview` の `analysis_days` で測定履歴だけを指定できる。天気の `periods` と独立し、確認時点で再集計する。省略時の挙動と、確認用ID・同意を使う送信手順は従来どおり。

Go 版の `GET /api/v1/llm/config` は `supports_sensor_trends: true` を返す。`POST /api/v1/llm/config` で `{"period":"trend"}` を保存すると `aggregate` は `auto` になる。`POST /api/v1/llm/chat` のリクエストで期間を指定した場合はその値が優先される。従来の `latest`・`24h`・`7d` は引き続き選択できる。

- `trend` は対象の子機・項目だけを使い、最新値と品質・作物・逸脱・未解消アラートに、最大24時間の時間別平均、最大7日の日付別集計および最大30日の全体集計（平均・最低・最高と有効件数）を追加する。区間は計測時刻を日本時間で区切る。欠測は補完しない。比較に使える値が2時点に満たない子機は比較不可とする。
- Go版は履歴を送る際、選択した項目の最初と最後の有効な測定日時と時間差を子機ごとに示す。範囲が異なる項目は個別に示す。時間差は連続測定を保証しない。集計期間の上限を蓄積期間として扱わず、1日未満の記録から日ごとの変化や灌水周期を推定しないよう指示する。
- Go版では、旧初期プロンプトと完全に一致する設定だけを読み込み時に新しい初期文に読み替える。独自のプロンプトとDBの内容は維持する。参照資料のない栽培相談では実測と区別して一般知識に基づく対処を案内する。資料を使い、出典表示が有効な場合だけ、根拠にした箇所の出典を回答に示すよう指示する。閾値判定・異常検知はプログラムが行い、灌水・施肥を自動決定しない。
- 成功応答の `sensor_period` は適用期間（`use_sensors:false` では空文字）。`used_trends` は `trend` で実際に比較できる履歴を添付した場合のみ真。アシスタントとプレビューで同じ処理を使う。

クラウドのチャット、接続テスト、資料の埋め込みは、プロバイダーごとに許可した HTTPS オリジンを使う。OpenAI・Anthropic・Google は組み込みの公式接続先を持つ。Azure・custom は `TANOKAMI_LLM_ORIGIN_AZURE` または `TANOKAMI_LLM_ORIGIN_CUSTOM` をサーバーで指定する。`TANOKAMI_LLM_ORIGIN_OPENAI` などを設定すると既定の許可先を置き換える。ホストと実効ポートを照合し、リダイレクトは追跡しない。

チャットの `metrics` と `node_scope` は、計測値、品質、逸脱、アラートに共通して適用する。`metrics` の空配列は計測項目を送信しない。`period` は latest / 24h / 7d、`aggregate` は raw / hourly / daily。履歴の生データが256行を超える指定は 422 になる。

実装上の要点:

- **判定はプログラム、文章化は LLM**（仕様書 v0.9 §9.2）。`_sensor_context` は目安帯との逸脱と
  オープンアラートを**計算済みで**プロンプトに渡す。LLM に閾値判定をさせない。
- Go版はキーワード一致とコサイン類似度の順位を統合し、同じ抜粋の重複を除く。該当資料がない場合は `citations` を空配列で返す。埋め込みに失敗した場合はキーワードで検索する。
- 埋め込みの認証は、埋め込み用に選んだプロバイダーの設定を使う。
  クラウドは API キーを認証ヘッダに載せる（`Authorization: Bearer ...`、Azure は `api-key`）。
  認証が必要な埋め込み先のキーがない場合は問い合わせず、キーワード検索に切り替える。回答用にAnthropicを選んだ場合も、埋め込みには別の対応プロバイダーを設定できる。
- 埋め込みのプロバイダー・接続先・モデル名・次元が異なる場合や、旧形式の索引はベクトル比較から外す。`POST /api/v1/llm/reindex` で作り直せる。回答用モデルだけを変えた場合は不要。
- **推論型モデル（`reasoning_content` を返すモデル）は `reasoning_effort` で思考を制御できる**（LM Studio / llama.cpp 系）。
  実測（`ternary-bonsai-2.5-27b`・同一プロンプト）: `reasoning_effort="none"` で 35秒 → 9秒、思考トークン 1245 → 0。
  既定は `"none"`（速さ優先）。品質優先なら `"low"` / `"medium"` / `"high"`。値は `none|low|medium|high` のみ受理。
- `reasoning_effort="none"` でも `max_tokens` は 512 以上を確保する（本文の長さに応じて不足しうる）。
  `finish_reason=length` かつ思考トークン消費ありなら自動で予算を倍にして最大3回まで再試行する。
- 実測の所要時間（このPC: AMD RX 7900 XT / 20コア、Q2_0量子化 27B）:
  - 短文脈（約100字・思考なし）: 5.5〜7.3秒（中央値5.8秒）
  - RAG文脈（約1,300字・思考なし・出力1,000字）: 24〜31秒
  - 出力を300文字に制限すると **4.9秒**（出力長が支配的。プロンプト長ではない）
  - 思考あり（low）は 130秒かかり、`max_tokens` を使い切って本文が切れることがある
- 資料の取り込みは**冪等**（同名・同種・同本文は再利用し、`created=false` を返す）。

### 4.8 圃場設定・作物プロファイル・しきい値（`settings.html` の実データ化）

設定画面が編集する値は DB に保存し、**アラート判定はこの値を優先して読む**
（`config.py` の定数は初期値・フォールバックとして残す）。

| メソッド | パス | 内容 |
|---|---|---|
| GET | `/api/v1/settings` | `{ok, farm, thresholds, crops, meta}` をまとめて返す |
| PATCH | `/api/v1/settings/farm` | 圃場名・面積・定植日・メモ・既定作物・更新間隔・表示単位・区画数/ベッド数 |
| POST | `/api/v1/settings/crops` | 作物プロファイルの追加・更新（`required` / `recommended` / `ranges`） |
| DELETE | `/api/v1/settings/crops/{crop}` | 独自作物の削除。組み込み（`builtin=1`）は 409、子機に割当中も 409 |
| PATCH | `/api/v1/settings/thresholds` | アラートしきい値（余裕幅・EC係数・pH余裕・電池・オフライン判定） |

`GET /settings` の `farm`（圃場設定）のフィールド:

| フィールド | 型 | 意味 |
|---|---|---|
| `farm_name` | str | 圃場名。`GET /nodes` の `farm` に反映される |
| `area_text` | str | 面積の表示文字列（`"1,250 m²"` など。数値計算には使わない） |
| `planted_at` | str \| null | 定植日（`YYYY-MM-DD`） |
| `farm_note` | str | 圃場メモ（300文字まで） |
| `default_crop` | str | 既定の作物キー（新規子機に割り当てる初期値） |
| `interval_minutes` | int | 更新間隔の既定値（新規子機の初期値。§下記） |
| `units` | str | `"°C / %"` または `"°F / %"`（表示のみ） |
| `map_rows` | int | 区画数（1〜10） |
| `map_cols` | int | ベッド数（1〜10） |

`thresholds` のフィールドは §5.2 の判定式に出る変数名と同じ:
`moist_margin_pct` / `ec_out_low_factor` / `ec_out_high_factor` / `ph_out_margin` /
`battery_low_warn_pct` / `battery_low_crit_pct` / `offline_interval_factor` / `offline_min_minutes`。

`crops[]` の要素は `crop` / `label` / `required[]` / `recommended[]` / `ranges{}` / `builtin`。
`meta` は `range_keys`（目安帯として編集できるキー）と `threshold_keys`（しきい値のキー一覧）を返す。

**`interval_minutes`（更新間隔）の扱い**:

- 圃場設定の `interval_minutes` は**新しく登録される子機の初期値**。稼働中に自動仮登録される子機にも適用される。
- 稼働中の子機を書き換えるのは、`PATCH /settings/farm` に **`apply_interval_to_devices: true`** を明示したときだけ。
  応答に `applied: {"updated": n, "device_ids": [...], "interval_minutes": m, "note": "..."}` が付く。
- フラグを付けない限り、既存子機の `interval_minutes` は変更しない（子機ごとの設定を尊重する）。
- この値は通信停止（`comm_stop`）の判定間隔に効く（`max(offline_interval_factor × interval, offline_min_minutes)`）。

**`ranges`（目安帯）と `thresholds`（判定の余裕）の関係**:

| アラート | 判定式（`low`/`high` は crop の `ranges`） |
|---|---|
| `moist_low` | `土壌水分 < low - moist_margin_pct` |
| `moist_warn_low` | `low - moist_margin_pct ≦ 土壌水分 < low` |
| `moist_high` | `土壌水分 > high + moist_margin_pct` |
| `ec_out` | `EC < low × ec_out_low_factor` または `EC > high × ec_out_high_factor` |
| `ph_out` | `pH < low - ph_out_margin` または `pH > high + ph_out_margin` |
| `battery_low` | `battery_pct < battery_low_warn_pct`（`< crit_pct` なら 注意に昇格） |
| `comm_stop` | 最終受信 > `max(offline_interval_factor × interval, offline_min_minutes)` |

- **目安帯を変えるとアラート判定が即座に変わる**（保存時に監視を 1 回まわして自動解決も反映）。
  設定画面の「この設定の影響」は、この値をそのまま使う。
- しきい値の変更では `battery_low_crit_pct ≦ battery_low_warn_pct` を検証（矛盾は 422）。
- 圃場名を変えると `GET /nodes` の `farm` も追従する。`GET /meta` の `crops` / `thresholds` も設定値を返す。

### 4.9 レジスタマップ（`DECISIONS.md` D-20 / D-21）

現行の土壌子機はレジスタ値を自分で換算し、地温・水分などを `POST /api/v1/readings` に送る。
この節のAPIは、親機で読み取り設定を保存し、入力した生値の換算結果を試すために使う。
型番を選んで子機に設定を反映し、新しい測定項目を記録する流れは[センサーの導入設計](SENSOR_SETUP_DESIGN.md)にまとめた。

| メソッド | パス | 内容 |
|---|---|---|
| GET | `/api/v1/devices/{device_id}/register-map` | マップを取得（未登録でも 200・`registered=false`） |
| POST | `/api/v1/devices/{device_id}/register-map` | マップを**全体置換**で保存 |
| DELETE | `/api/v1/devices/{device_id}/register-map` | マップを削除（未登録は 404） |
| POST | `/api/v1/devices/{device_id}/register-map/verify` | 生値を換算して返す（**保存しない**） |
| GET | `/api/v1/register-map/presets` | プリセット一覧 |

`GET` の応答:

```json
{
  "ok": true,
  "device_id": "soil-node-01",
  "display_id": "node-01",
  "registered": true,
  "config": {"start_register": 0, "register_count": 8, "preset_id": null},
  "entries": [
    {"register": 0, "metric_key": "soil_temperature_c", "scale": 0.1,
     "signed": true, "unit": "°C", "decimals": 1,
     "min_value": -40.0, "max_value": 80.0,
     "reference_only": false, "ec_derived": false}
  ],
  "warnings": []
}
```

`entries[]` のフィールド:

| フィールド | 型 | 意味 |
|---|---|---|
| `register` | int | レジスタ番号（0〜124）。`start_register` からの絶対番号 |
| `metric_key` | str | 計測項目のキー（`soil_moisture_pct` など）。120文字まで |
| `scale` | float | 生値に掛ける係数（÷10 なら `0.1`）。**0 は 422** |
| `signed` | bool | 16bit を符号付きとして読むか（温度は `true`） |
| `unit` | str \| null | 表示単位（省略可） |
| `decimals` | int | 丸めの小数桁（0〜4） |
| `min_value` / `max_value` | float \| null | 範囲外検知に使う。両方指定時は `min < max` |
| `reference_only` | bool | 参考値として扱う（pH・N/P/K・塩分） |
| `ec_derived` | bool | EC 由来の推定値（N/P/K・塩分） |

**保存は全体置換**（部分更新はしない）。画面で並べ替え・削除を自由にでき、
「何を保存したか」が明確になる。

**`warnings`（保存は止めない）**:

- `metric_key` が `GET /meta` の計測項目に無い → 「既知の計測項目ではありません」
- 登録した `metric_key` が `sensor_parts`（搭載センサー）に無い → 「搭載されていないセンサーに割り当てています」

未搭載のレジスタを**あらかじめ登録しておく**（センサーは注文中で、届いたら挿すだけ）運用を
許すため、警告に留める。

`POST .../verify` の要求と応答:

```json
// 要求（null は「読めなかった」）
{"registers": [655, 320, 800, 400, null, null, null, 70]}
```

```json
// 応答
{
  "ok": true,
  "values": {"soil_temperature_c": 18.7, "soil_moisture_pct": 32.0, "soil_ec_us_cm": 800},
  "readings": [
    {"register": 0, "raw": 655, "signed": 655, "scaled": 18.7, "quality": "ok"},
    {"register": 3, "raw": 400, "signed": 400, "scaled": 400,
     "quality": "ec_derived_reference_only"},
    {"register": 4, "raw": null, "signed": null, "scaled": null, "quality": "missing"}
  ],
  "errors": []
}
```

- **保存しない**ので何度でも試せる。画面のプレビューはこれを使う（画面で独自計算しない）
- `quality` は `ok` / `reference_only` / `ec_derived_reference_only` / `out_of_range` / `missing`
- **`null` のレジスタは `null` のまま返す**（0 埋めしない。§9 の不変条件）
- マップ未登録なら **409**（黙って捨てない）

**バリデーション（422 の `detail` は文字列配列）**:

| 項目 | 規則 |
|---|---|
| `register` | 0〜124。同一子機内で重複不可 |
| `register_count` | 1〜125 |
| `entries` | 1件以上 |
| `metric_key` | 必須・120文字以内 |
| `scale` | 0 以外 |
| `decimals` | 0〜4 |
| `min_value` / `max_value` | 両方指定時は `min < max` |

`registers` の各要素は 0〜65535 の整数または `null`。

---

## 5. 品質フラグとアラート判定

### 5.1 品質フラグ（`quality_flags`: 項目キー → フラグ。値が無い項目は出さない）

| フラグ | 条件 |
|---|---|
| `ok` | 正常（明示的に付けない。フラグ無し = ok） |
| `reference_only` | `soil_ph` は常にこれ（電極消耗・要校正、保証6か月） |
| `ec_derived_reference_only` | N/P/K/塩分は常にこれ（ECからの計算値） |
| `out_of_range` | §3 の測定範囲外（値を保持したままフラグ） |
| `crc_error` | 受信側が `errors` に `CRC_ERROR` を含む、または `sensor_ok=false` |
| `stale` | `timestamp` が受信時刻より 3×interval 以上古い |
| `low_battery` | `battery_pct < 20`（`battery_mv < 3300` も同様） |
| `calibration_expired` | pH 校正から60日超、その他は180日超（devices の校正日基準） |
| `unverified` | 温度・水分・EC（現物校正前の初期状態。校正日が無い場合に付ける） |

`quality`（ノード単位の日本語ラベル）: フラグに `crc_error`/`out_of_range`/`stale` があれば `要確認`、`calibration_expired` があれば `要校正`、それ以外 `良好`。

### 5.2 アラート種別としきい値

作物プロファイル（**DB `crop_profiles` が正**。初期値は `config.py`・§4.8 で変更できる）:

| crop | label | 水分 % | 地温 °C | pH | EC µS/cm |
|---|---|---|---|---|---|
| `spinach` | ほうれん草 | 30–35 | 15–22 | 6.3–7.0 | 300–600 |
| `komatsuna` | 小松菜 | 30–38 | 15–22 | 6.0–7.0 | 300–700 |
| `lettuce` | リーフレタス | 35–45 | 15–22 | 6.0–7.0 | 400–800 |

| type | severity | 条件 |
|---|---|---|
| `comm_stop` | 注意 | 最終受信 > `max(offline_interval_factor×interval, offline_min_minutes)`（既定 3×/15分。未受信機器は対象外） |
| `moist_low` | 注意 | 水分 < 下限 − `moist_margin_pct`（既定 5） |
| `moist_warn_low` | 情報 | 下限 − `moist_margin_pct` ≦ 水分 < 下限 |
| `moist_high` | 注意 | 水分 > 上限 + `moist_margin_pct` |
| `ec_out` | 情報 | EC < 下限×`ec_out_low_factor`（既定 0.8）または EC > 上限×`ec_out_high_factor`（既定 1.3） |
| `ph_out` | 情報 | pH < 下限 − `ph_out_margin`（既定 0.3）または pH > 上限 + `ph_out_margin` |
| `battery_low` | 情報 | `battery_pct < battery_low_warn_pct`（既定 30。`< crit_pct` 既定20 なら 注意） |
| `cal_expired` | 情報 | pH 校正から60日超（その他は180日超） |

括弧内の既定値は `alert_settings` テーブル（§4.8 の `PATCH /settings/thresholds`）で変更できる。

- 同一 `(device_id, type)` で `state != resolved` のアラートが既にあれば新規作成しない（`detected_at` は初回のまま、`detail` を最新化）。
- 条件が解消したら自動で `resolved`（`resolved_at` を記録、`detail` に「自動復旧」）。人の ack 済み（holding/resolved）は上書きしない。
- 閾値未満の「正常」データでアラートを作らない。`sensor_ok=false` だけではアラートを作らない（品質フラグで扱う）。
- 計測値系（moist_*/ec_out/ph_out）は **POST /readings のたびに**評価する。
- 監視系（comm_stop / battery_low / cal_expired）は計測値が来なくても検出する必要があるため、
  サーバ内で **60秒ごと**の定期評価ループ（`run_health_monitor`）と `POST /api/v1/admin/run-monitor` の即時実行の両方から評価する。
  未受信の機器（readings が 1 件も無い）は `comm_stop` の対象外（設置前と区別できないため）。
- 評価対象は `sync_alerts(types=...)` で分ける。片方のループがもう片方のアラートを自動解決しないこと。

---

## 6. モックアップ互換 `GET /api/v1/data.js`

`mockup/live-data.js` は `window.TANOKAMI_DATA` があり `TANOKAMI_DATA` 文字列を含む JS を読むと `window.TANOKAMI_LIVE = true` にする。
`mockup/field-data.js` と**同じ形**で返すこと（キー名を変えない。`id` と `values.moist` 等が必要）。

```js
window.TANOKAMI_DATA = {
  sensorTypes: [ { key: 'moist', name: '土壌水分', units: ['pct'], unit: 'pct', calDays: 180 }, ... ],
  nodes: [ {
    id: 'node-01', bed: 'A-1', block: 'A', crop: 'spinach', cropLabel: 'ほうれん草',
    sensors: [ { type: 'moist', depth: '10 cm', cal: '2026-09-12', note: '' }, ... ],
    depth: '10 cm', cal: '2026-09-12', battery: '82%', signal: '−62 dBm',
    time: '19:20:00', status: 'online', quality: '良好', note: '北区画。日当たり良好。',
    values: { moist: 32.5, temp: 18.6, ph: 6.4, ec: 420, n: 85, p: 42, k: 110, salt: null }
  } ],
  today: '2026-11-24',
  updated: '2026-11-24 19:20'
};
window.TANOKAMI_LIVE = true;
```

- 互換用の `sensorTypes` は従来の8項目（`moist,temp,ph,ec,n,p,k,co2`）。センサー追加画面は `GET /api/v1/sensor-types` から全カタログを読む。CO₂計などを明示的に搭載した場合は `nodes[].sensors` に含み、実測値は届いた後に `values` に追加する。
- `values` は「取れなかった項目 = `null`」。`temp`/`moist`/`ph` は小数1桁、`ec`/`n`/`p`/`k` は整数（モックアップ側の表示桁に合わせる）。
- `signal`: 全角マイナス `−` を使う（`−62 dBm`）。無ければ `—`。`battery`: `82%`、無ければ `—`。
- `Content-Type: application/javascript; charset=utf-8`、`Cache-Control: no-store`。
- `time` は `HH:MM:SS`。`status` は §4.2 と同じ判定。

---

## 7. 初期機器（devices のシード）

Go版は既定で子機0台。新しい検証用DBで `TANOKAMI_SEED_DEMO=1` を明示した場合だけ、次のデモ用の12台を投入する（`display_id` 昇順＝受信一覧と同じ並び）。作物・区画・深さ・校正日・メモは `mockup/field-data.js` を正とする。

| display_id | bed | block | crop | depth | 備考 |
|---|---|---|---|---|---|
| node-01 | A-1 | A | spinach | 10 cm | 全7項目 |
| node-02 | A-2 | A | spinach | 10 cm | pH/EC あり |
| node-03 | B-1 | B | spinach | 10 cm | |
| node-04 | B-2 | B | spinach | 10 cm | 校正が古い（要校正の例） |
| node-05 | C-1 | C | spinach | 12 cm | |
| node-06 | C-2 | C | spinach | 12 cm | 水分・地温のみ |
| node-07 | A-3 | A | komatsuna | 10 cm | 全7項目 |
| node-08 | A-4 | A | komatsuna | 10 cm | |
| node-09 | B-3 | B | komatsuna | 10 cm | |
| node-10 | B-4 | B | komatsuna | 12 cm | 水分・地温のみ |
| node-11 | C-3 | C | lettuce | 18 cm | |
| node-12 | C-4 | C | lettuce | 18 cm | 全7項目 |

比較用Python版は初期化時に子機が未登録なら12台を投入する。どちらもこの初期登録では測定値を作らない。Go版でデモ設定を解除しても、すでに登録された子機は消えない。

---

## 8. 検証コマンド（全員が最後に通す）

```powershell
# 起動（バックグラウンド）
cd D:\TANOKAMI-agriculture-sensor
Start-Process python -ArgumentList '-m','uvicorn','backend.app.main:app','--port','8000' -WindowStyle Hidden

# 疎通
curl.exe -s http://127.0.0.1:8000/api/v1/health
curl.exe -s http://127.0.0.1:8000/api/v1/nodes | ConvertFrom-Json | Select-Object -ExpandProperty nodes | Select-Object -First 2
curl.exe -s http://127.0.0.1:8000/api/v1/data.js | Select-Object -First 1

# 1件POST
curl.exe -s -X POST http://127.0.0.1:8000/api/v1/readings -H "Content-Type: application/json" -d '{\"device_id\":\"soil-node-01\",\"soil_moisture_pct\":32.5,\"soil_temperature_c\":18.6,\"soil_ec_us_cm\":850,\"soil_ph\":6.4,\"nitrogen_est_mg_kg\":85,\"phosphorus_est_mg_kg\":42,\"potassium_est_mg_kg\":110,\"sensor_ok\":true,\"wifi_rssi_dbm\":-62,\"battery_pct\":82}'
```

ブラウザ確認: `http://127.0.0.1:8000/index.html` で `実データ` ピル表示、`history.html` で実データ波形。

---

## 9. 実装上の禁止・注意

- `mockup/` 配下の既存ファイルを**書き換えない**（互換は `data.js` 側で取る）。
- 未導入パッケージの pip install をしない。標準ライブラリ＋導入済みのみ。
- 例外を握りつぶして 200 を返さない。失敗は 5xx と `{"detail": ...}`。
- 計測値を 0 で埋めない、勝手に補間しない。`null` を保持する。
- 秘密情報（APIキー、Wi-Fiパスワード）をコード・ログ・テストに書かない。
- 各担当は自分のディレクトリだけを書く（Lead は `backend/`）。

## Go版のWi-Fiファーム更新

全操作はHTTPSのPOSTに限定する。管理操作は管理用APIキー、パスワードによる管理セッション、または受信機が確認したWindowsの管理ユーザーで認証する。無認証モード・USB専用チケットからの更新は不可。子機の問い合わせには自機専用鍵を使う。旧共通鍵は使えない。

| パス | 入力と応答 |
|---|---|
| `/api/v1/ota/status` | 管理用。空のJSONオブジェクトを送る。200で `nodes` を返す。各要素は `device, profile, family, version, target, state, eligible, seen`。seenは受信機の最終問い合わせ時刻（Unixミリ秒）。未対応・再起動後未接続の子機は掲載しない。 |
| `/api/v1/ota/start` | 管理用。`{"devices":["soil-node-01"]}` のように完全なIDを1〜64台指定する。重複・対象外・3分を超えて未接続の子機があれば全件保留し409。成功時は200で予約後の一覧を返す。 |
| `/api/v1/ota/cancel` | 管理用。startと同じ形式。全台が予約中に限り取り消す。200で一覧を返す。配信開始後は409。 |
| `/api/v1/ota/poll` | 子機専用。本文なし。`X-Api-Key` と `X-Tanokami-` に続く `Device, Family, Profile, Version, State` の各ヘッダーを送る。専用鍵のIDとDeviceの一致が必須。応答は配信なし204、または200で署名対象アプリ本体。 |

子機は `ready / waiting / failed` を通知する。管理画面では `queued` が配信待ち、`installing` が配信開始後、`current` が受信機にある版以上を示す。旧版での再接続は `rollback`、確認時間超過は `timeout`、未接続は `offline`。予約は15分、配信後の確認は6分で期限切れになり、暗黙の再配信はしない。受信機の再起動で予約と状態を破棄する。入力不備422、認証エラー401または403、配信カタログ検証失敗503。履歴再送ではOTAの操作や完了判定をしない。

配信時は `Content-Length`、`X-Tanokami-Version`、`X-Tanokami-Signature` を返す。署名対象は `TANOKAMI-OTA-1`、family（commonまたはlegacy）、profile（例 C3-usb-4）、更新先の版をそれぞれLFで終えたASCII列にアプリ本体を連結したもの。ECDSA P-256 / SHA-256、署名はASN.1 DERを小文字16進にして送る。子機は固定公開鍵で検証し、同一系列で現在より新しい版だけを起動候補にする。ブラウザーからのファイル、URL、任意の版指定は受け付けない。
