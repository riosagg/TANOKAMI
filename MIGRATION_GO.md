# Go 移行計画

**目的**: 実機が届くまでの間に、**他の人に配れる形**へバックエンドを載せ替える。
3OS（Windows / macOS / Linux）で、利用者が Python を入れなくても動く状態にする。

**決定日**: 2026-11-28 / **状態**: 計画中（未着手）

---

## 1. 前提と制約

| 項目 | 内容 |
|---|---|
| 配布先 | **他の人**（農家・研究機関・共同研究者）。技術者とは限らない |
| 対象OS | Windows 10/11、macOS（Intel/Apple Silicon）、Linux（x86_64/ARM64） |
| 実機 | **まだ届いていない**。届くまでに移行を進める |
| データ規模 | 子機 12台・5分間隔 = **0.04 req/s**。性能は要件ではない |
| 既存資産（移行開始時） | Python 6,088行・テスト 228件・SQLite 14テーブル・モックアップ29ファイル（1.4MB） |

**この移行で得るもの / 失うもの**

- **得る**: 単一バイナリ配布、Python/venv/pip 不要、クロスコンパイル1コマンド、起動が速い
- **失う**: Python 実装に依存する**テスト160件**（実装の正しさの証明が一時的に弱くなる）

---

## 2. 技術選定（実測にもとづく）

### 2.1 依存を極小にする

Python 版は fastapi / uvicorn / pydantic / numpy / pypdf の5依存でした。
Go では**実質1依存**にできます。

| 役割 | Python 版 | Go 版 | 理由 |
|---|---|---|---|
| HTTP | FastAPI | **標準 `net/http` + `ServeMux`** | Go 1.22 以降、`"GET /api/v1/nodes/{id}"` のパターン対応。フレームワーク不要 |
| JSON | pydantic | **標準 `encoding/json`** | 検証は Python 版も**手書き**（`errors.append` 86箇所）。同じ方式で移植できる |
| DB | sqlite3（標準） | **`modernc.org/sqlite`** | **CGO 不要**の pure Go。クロスコンパイルが本当に一発になる |
| CSV | 標準 | 標準 `encoding/csv` | BOM 付き UTF-8 は手動で付ける |
| 静的配信 | StaticFiles | `//go:embed` | **モックアップ29ファイル（1.4MB）をバイナリに埋め込む**。配布物が1ファイルで済む |
| ベクトル演算 | numpy（任意） | 標準のみ | 4チャンク程度。内積とノルムは数行 |
| タイムゾーン | zoneinfo（**Windowsで失敗**） | `_ "time/tzdata"` | Go に tzdata を**埋め込める**（約450KB）。3OS で同じ挙動 |
| PDF抽出 | pypdf | **段階的に縮小**（下記） | Go の PDF 抽出は弱い。実利用が無いことを確認済み |

**`mattn/go-sqlite3` ではなく `modernc.org/sqlite` を選ぶ理由**: 前者は CGO が必要で、
Windows→Linux のクロスコンパイルに MinGW などが要ります。後者は pure Go なので
`GOOS=linux GOARCH=arm64 go build` だけで済みます。**配布の楽さがこの移行の主目的**なので、ここは譲れません。

### 2.1.1 クロスコンパイルは実測で確認済み（2026-11-28）

Go 1.27.4 を導入し、**6ターゲットすべてのビルドに成功**しました。
`modernc.org/sqlite` を含めた状態で、既存 DB を読む検証も通しています。

| ターゲット | バイナリ | サイズ | ビルド時間 |
|---|---|---:|---:|
| windows/amd64 | `tanokami.exe` | 9.8 MB | 1.4秒 |
| windows/arm64 | `tanokami.exe` | 9.7 MB | （同程度） |
| darwin/amd64（Intel Mac） | `tanokami` | 9.7 MB | 7.4秒 |
| darwin/arm64（Apple Silicon） | `tanokami` | 9.7 MB | 7.4秒 |
| linux/amd64 | `tanokami` | 9.7 MB | 7.5秒 |
| linux/arm64（Raspberry Pi等） | `tanokami` | 9.7 MB | 7.5秒 |

- **SQLite 動作確認**: 既存 `backend/data/tanokami.db` を pure Go ドライバで開き、`readings: 18264` を取得。
  **スキーマ変更なしで読める**ことを実証。
- **依存**: `go list -m all` で 26モジュール（`modernc.org/sqlite` の推移的依存を含む）。
  直接指定するのは実質1つ。他は自動的に付いてくる。
- **ビルド時間**: 初回 7.5秒、以降キャッシュで 1.4秒。**6ターゲットを1分以内で出せる**。

> **Windows での注意**: `GOCACHE` の既定（`%LOCALAPPDATA%\go-build`）がサンドボックスで
> 拒否される環境では、`GOCACHE` を作業ディレクトリ内へ向ける必要がある。
> CI では既定のままで問題ない。

### 2.2 PDF の扱い（実測: 現状使われていない）

> 以下は移行当初の方針です。現在のGo版はブラウザー内でPDFの本文を抽出し、登録・添付とページ別検索に対応しています。[操作手順](WINDOWS_SETUP.md#資料を選ぶ相談を再開する)を参照してください。

DB を調べた結果、**登録済みの参照資料3件はすべて `.md` / `.txt`** でした。

```
ほうれん草_栽培メモ.md      kind=md
こまつな_リーフレタス_目安.txt  kind=txt
圃場メモ_11月.txt          kind=txt
```

つまり PDF 取り込みは**実装されているが実利用が無い**機能です。ここに大きな移植コストを払う価値はありません。

**方針（3段階）**

1. **v1**: `.md` / `.txt` / `.csv` を第一級で対応。PDF は「未対応」と明示し、
   画面に「PDFはテキストに変換して貼り付けてください」と案内する
2. **v1.1**: 環境に `pdftotext`（Poppler）があれば**外部コマンドで呼ぶ**。無ければ案内
3. **v2**: 必要なら pure Go の PDF ライブラリを評価（`github.com/dslipak/pdf` 等）

> **重要**: 「PDF が読めない」は機能後退です。契約と README に明記して、
> 「読めないのに黙って失敗する」状態にはしないこと。

---

## 3. アーキテクチャ

```text
tanokami(.exe)  ← 単一バイナリ（3OS × 2アーキ = 6ビルド）
├─ HTTP サーバ（net/http + ServeMux）
│   ├─ /api/v1/**   API 41ルート
│   └─ /            mockup を //go:embed から配信
├─ SQLite（modernc.org/sqlite・WAL）
│   └─ 既定: ./tanokami.db（TANOKAMI_DB で上書き）
├─ 監視ループ（60秒ごと。goroutine + time.Ticker）
├─ LLM クライアント（net/http。OpenAI互換）
└─ RAG（embedding BLOB + 余弦類似度）
```

**Python 版との構造対応**

| Python | Go |
|---|---|
| `config.py` | `internal/config`（定数・作物プロファイル） |
| `db.py`（68関数・149 SQL） | `internal/store`（同じ関数名で移植） |
| `quality.py` / `alerts.py` | `internal/quality` / `internal/alerts`（純粋関数） |
| `settings.py`（リクエスト内キャッシュ） | `internal/settings`（`context.Context` にキャッシュを載せる） |
| `llm.py` / `rag.py` | `internal/llm` / `internal/rag` |
| `main.py`（43ルート・36ヘルパ） | `internal/api`（ルートごとに1ファイル） |
| `timeutil.py` | `internal/timeutil`（`_ "time/tzdata"`） |

---

## 4. 移植の作業量（実測）

### 4.1 全体

| 対象 | Python 行数 | Go 推定 | 難易度 |
|---|---|---:|---|
`db.py` | 1,516 | 1,800 | 中（149 SQL・68関数。機械的だが量） |
`main.py` | 2,687 | 2,600 | **高**（43ルート・検証86箇所） |
`llm.py` | 495 | 550 | 低（HTTP クライアント） |
`config.py` | 350 | 400 | 低（定数） |
`alerts.py` | 280 | 330 | 低（純粋ロジック） |
`rag.py` | 258 | 300 | 中（PDF を除けば低） |
`quality.py` | 214 | 250 | 低 |
`settings.py` | 181 | 200 | 中（キャッシュ設計） |
`timeutil.py` | 104 | 120 | 低 |
**合計** | **6,088** | **約 6,550** | |

### 4.2 大きい関数（移植の山・実測）

| 行数 | 関数 | 注意点 |
|---:|---|---|
141 | `post_device` | 検証が多い。`None` 参照の罠（LESSON 2）を Go では型で防げる |
116 | `_parse_payload` | 計測値の検証。**部分成功させない**設計を維持 |
103 | `post_llm_chat` | `reasoning_effort` の再試行ロジックを正確に |
93 | `post_settings_crop` | 作物プロファイルのマージ |
85 | `_node_payload` | 全27キーの応答。**契約との一致が必須** |
84 | `patch_settings_farm` | `apply_interval_to_devices` の分岐 |
75 | `_sensor_context` | LLM へ渡す文脈（**判定はプログラム側**を維持） |

### 4.3 ルート内訳（41本 + 静的2本）

| 分類 | 本数 | 内容 |
|---|---:|---|
読み取り | 17 | health / meta / nodes / node / history / csv / alerts / devices / readings / settings / llm config / data.js |
書き込み | 23 | readings / devices CRUD / sensors / calibrations / sensor-types / settings / llm / admin |
静的 | 2 | `/` と `/api/v1`（ルート確認用） |

---

## 5. 段階計画と検証ゲート

**各段階は「前の段階の検証が通ったら次へ」**。飛ばさない。

### P0: 骨組み（0.5日）— **完了 2026-11-28**

- `go mod init`、`modernc.org/sqlite` 導入
- `//go:embed` で静的配信（`go/internal/web`）
- `ServeMux` でルーティング、`/health` と `/api/v1`
- SQLite を開く（既存 `backend/data/tanokami.db` を**そのまま読む**。スキーマ変更なし）

**ゲート**: Python 版と同じ DB を開き、`GET /health` が同じ形の JSON を返す。

**実測結果（PASS）**

Python 版（:8000）と Go 版（:8100）を同じ DB で同時起動し、応答を比較した。

| パス | status | content-type | body |
|---|---|---|---|
| `/api/v1/health` | 200/200 一致 | 一致 | 一致（時刻正規化後） |
| `/api/v1` | 200/200 一致 | 一致 | 一致 |
| `/api/v1/` | 200/200 一致 | 一致 | 一致 |
| `/api/v1/nosuch` | 404/404 一致 | 一致 | 一致（`{"detail":"Not Found"}`） |
| `/nosuch.html` | 404/404 一致 | 一致 | 一致 |
| `/index.html` | 200/200 一致 | 一致 | 一致（183,954 バイト同一） |
| `/history.html` | 200/200 一致 | 一致 | 一致（94,951 バイト同一） |

- `GET /health` の実応答（両者同一、時刻を除く）:
  `{"ok":true,"db":"...tanokami.db","devices":12,"readings":18264,"alerts_open":15,"version":"1.0.0"}`
- **Go テスト 18件**（timeutil 9 / store 4 / api 5）が通過。`go vet` 0件、`gofmt` 差分なし。
- バイナリサイズ **16.5 MB**（debug 情報込み。`-ldflags="-s -w"` で約 11MB まで縮む見込み）。
- **Python 版の 261件のテストは引き続き全通過**（Go 追加による影響なし）。

**P0 で見つかった差分と修正（重要）**

1. **`ServeMux` の 404 が text/plain になる**
   Go の既定は `404 page not found`（text/plain）。Python（FastAPI）は
   `{"detail":"Not Found"}`（application/json）。**そのままだと P5 で必ず落ちる**ので、
   404 を JSON に揃える `api.NotFound` / `api.WrapNotFound` を実装した。

2. **`GET /api/v1/` がサブツリー全体にマッチする**
   `"/api/v1/"` を登録すると `/api/v1/nosuch` まで処理してしまい、404 にならなかった。
   Go 1.22 以降の `{$}`（パターン終端）を使い `"GET /api/v1/{$}"` に修正。

3. **`gofmt` の整形漏れ2ファイル**
   `timeutil_test.go` / `web.go`。CI で `gofmt -l` を回す前提なので整形した。

**作ったもの（1,257行＝実装 838行＋テスト 419行）**

| ファイル | 行 | 内容 |
|---|---:|---|
| `go/cmd/tanokami/main.go` | 206 | エントリ・404 の JSON 化・アクセスログ・graceful shutdown |
| `go/internal/api/api.go` | 180 | ルーティング・`/health`・`/api/v1`・JSON 404 |
| `go/internal/timeutil/timeutil.go` | 170 | `+09:00` ISO・tzdata 埋め込み・パース |
| `go/internal/store/store.go` | 128 | pure Go SQLite・Stats・スキーマ検証 |
| `go/internal/config/config.go` | 87 | パス・定数・環境変数 |
| `go/internal/web/web.go` | 67 | `//go:embed` とディスク配信の両立 |
| `api_test.go` | 174 | `/health` の形・404 の JSON・503 の挙動 |
| `store_test.go` | 123 | 件数集計・スキーマ検証・実 DB の読み取り |
| `timeutil_test.go` | 122 | ISO 書式・パース・夏時間なし・tzdata |

**次の段階への申し送り**

- P1（読み取り系17ルート）は、この 404 の JSON 化と `{$}` の扱いを**そのまま流用**する
- `store` は P1 で `list_devices` / `latest_readings` 等を足していく。今は `Stats` と `TableNames` のみ
- `web` の `//go:embed` は `go/internal/web/static/` にコピーが必要（P6 のビルドスクリプトで行う）


### P1: 読み取り系（1.5日）— **完了 2026-11-28**

- `GET /nodes`, `/nodes/{id}`, `/history`, `/history.csv`, `/readings`, `/readings/latest`
- `GET /alerts`, `/devices`, `/calibrations`, `/calibrations.csv`, `/sensor-types`, `/settings`, `/meta`, `/data.js`

**ゲート**: 同じ DB で Python 版と Go 版の応答を**キー単位で比較**（時刻は正規化）。

**実測結果（PASS）**

Python 版（:8000）と Go 版（:8100）を**同じ DB**で同時起動し、27パスを比較した。

- **JSON 応答 23パス: 完全一致**（時刻・DBパスのみ正規化）
- **CSV 2パス: バイト一致**（111,360 バイトの history.csv を含む）
- **data.js: 構造一致**
- **エラー応答 7パス: バイト一致**（422 の pydantic 形式・404 の文言まで）

**P1 で見つかった差分と修正（P5 の価値がここに出た）**

Python と Go で「動くが1バイト違う」点が **8種類** あった。すべて修正済み。

| # | 差分 | 原因 | 修正 |
|---|---|---|---|
| 1 | `40` vs `40.0` | Go の `encoding/json` は float の `.0` を落とす。Python は残す | `pyjson.go` の `pyFloat`（Python の repr 互換）を全応答に通す |
| 2 | 丸めが 1 違う（47.562 vs 47.563） | Python の `round()` は**偶数丸め**。`+0.5` して切り捨てる実装では合わない | `roundDecimal` を `strconv.FormatFloat('f', digits)` 経由に変更 |
| 3 | CSV の `types` が `"moist,temp"`（引用符付き） | `encoding/csv` はカンマを含めば引用する。Python は**含むときだけ**引用 | CSV を自作（`csvCell` / `numCSV` / `csvLines`） |
| 4 | CSV の `types` 区切りが `,` vs `\|` | Python は `"\|".join(types)` | `\|` 区切りに修正 |
| 5 | 品質バケットが `ec_derived_reference_only` vs `reference_only` | Python の `worst_flag` は**同点先勝ち**（dict 挿入順）。Go の map は順序不定 | `quality.FlagsOrdered` で JSON の並び順を保持 |
| 6 | 422 の `ctx` が `{"ge":1.0}` vs `{"ge":1}` | Python は int で出す | int で渡すよう修正 |
| 7 | 422 の pydantic エラーの**キー順**が違う | `map` に変換すると順序がランダム | 構造体のまま返す（フィールド宣言順） |
| 8 | `alerts?state=bogus` の `detail` が配列 vs 文字列 | Python は `HTTPException(detail="...")` で文字列 | `detailStringError` を導入 |

さらに `/nodes/{id}` の 404 文言（`"指定された子機は登録されていません。"`）と、
`/history` の上限超過 422（`detail` が文字列）も合わせた。

**設計上の発見（重要）**

1. **Diff 比較の自動化が不可欠**
   8種類の差分のうち **6種類は目視では気づけない**（`40`/`40.0`、同点先勝ちの品質フラグ、
   pydantic エラーのキー順）。差分検証スクリプトを先に作ってから実装する順序が正しかった。

2. **Go の `ServeMux` では「404 を返した」と「ルートが無い」を区別できない**
   `ServeMux.Handler(r)` の pattern が空かどうかで判定する方式に変更した
   （`cmd/tanokami/main.go`）。`apiProbe` 方式（レスポンスを横取りする）は
   ハンドラが返す正当な 404（子機が存在しない）まで握りつぶしてしまった。

3. **Python の `dict` 挿入順に依存するロジックがある**
   品質フラグの同点比較がそれ。Go の map は順序を保証しないので、
   JSON を `json.Decoder` で**順に読む**実装が必要になった。

**作ったもの（P1 分: 実装 2,897 行＋テスト 578 行）**

| ファイル | 行 | 内容 |
|---|---:|---|
| `internal/api/read.go` | 870 | 14ルートのハンドラ・履歴バケット・404文言 |
| `internal/api/payload.go` | 387 | node/alert/calibration/sensor-type の応答組み立て |
| `internal/api/meta.go` | 265 | `/meta` と `/data.js`（画面互換） |
| `internal/settings/settings.go` | 297 | 圃場設定・作物・しきい値の DB 読み取り |
| `internal/quality/quality.go` | 383 | 品質フラグ（判定順序・同点先勝ち） |
| `internal/store/queries.go` | 381 | 一覧・最新値・履歴・統計（17クエリ） |
| `internal/api/csv.go` | 143 | Python 互換の CSV 生成 |
| `internal/api/pyjson.go` | 112 | Python 互換の JSON（float の `.0`） |
| `internal/config/{alerts,crops,measurements}.go` | 277 | 定数・作物・計測項目・アラート語彙 |
| `parity_test.go` | 364 | **Python 版との差分検証を Go のテストとして固定** |
| `quality_test.go` | 214 | 判定順序・境界・同点先勝ち |

**累計（P0+P1）: Go 実装 3,975 行 / テスト 997 行**

**UI スモークテスト（画面が壊れていないことの確認）**

同じ DB に対して Python 版（:8000）と Go 版（:8100）を同時起動し、
**ヘッドレス Chrome で7画面のレンダリング後 DOM を比較**した。

| 画面 | 結果 |
|---|---|
| `index.html` | **DOM 完全一致**（741,694 文字） |
| `sensors.html` | 一致 |
| `devices.html` | 一致 |
| `history.html` | 一致 |
| `alerts.html` | 一致 |
| `settings.html` | 一致 |
| `llm.html` | **DIFF（想定内）** |

`llm.html` だけ差が出る理由: `GET /api/v1/llm/config` は **P4 の範囲**で、P1 では未実装（404）。
画面は 404 を受けてデモモードに戻る（設計どおりのフォールバック）。
差分行は「実データ」→「デモデータ」の表示だけだった。**P4 で解消する**。

さらに、画面が実際に**ライブ値**を表示していることも確認した
（`/api/v1/data.js` の水分 32.0 / 温度 18.6 が DOM に出ている）。

**Go テスト 29件が通過**（timeutil 9 / store 4 / api 5+2 / quality 8。parity は Python 版起動時のみ実行）。
`go vet` 0件、`gofmt` 差分なし。**Python 版の 261件も引き続き全通過**。

**次の段階への申し送り**

- P2（書き込み系23ルート）では **`pyjson` の float 扱いを最初から通す**こと
  （後から足すと全ルートを再検証することになる）
- `settings` のリクエスト内キャッシュ（Python の `ContextVar`）は P3 で入れる。
  P1 では毎回 DB を読む（正しさ優先）
- `cropLabel` は現在 config 固定。P3 で DB 優先にする


### P2: 書き込み系（2日）— **完了 2026-11-28**

- `POST /readings`（品質フラグ・アラート同期・重複判定・バックフィル・周期申告）
- `POST/PATCH/DELETE /devices`、`/sensors` 系、`/calibrations`
- `POST /alerts/{id}/ack`、`POST /admin/run-monitor`
- `/settings` 系 4本（farm / crops / thresholds）、`/sensor-types` 2本

**ゲート**: `test_api.py` + `test_auth.py`（52件）が通る。
**契約の23本すべてに認証**が付いていること。

**実測結果（PASS）**

同じ DB の複製を2つ用意し、**同じ34手順**（39リクエスト）を Python 版と Go 版に順に投げた。
応答（status・JSON・エラー文言）と、**操作後の DB 9テーブルの全行**を比較した。

| 比較対象 | 結果 |
|---|---|
| **34手順の応答** | **全一致**（時刻のみ正規化） |
| **DB 9テーブル**（19,084 readings / 322 alerts / 14 devices 他） | **全一致** |
| **認証: キー無し 16本・誤キー 5本** | **401/401 一致** |
| **認証: 正キー 16本** | **200/200 一致** |
| **読み取り系 7本（キー不要）** | **200/200 一致** |
| **キーの漏洩** | **なし**（health / meta / settings / nodes を検査） |

**P2 で見つかった差分と修正（10種類）**

| # | 差分 | 原因 | 修正 |
|---|---|---|---|
| 1 | `.accepted` が無い | Python の `/readings` 応答は `{ok, accepted, duplicate, saved[]}` | 応答の形を作り直した |
| 2 | sensors の `cal` が 11-20 vs 11-25 | **校正登録時に sensor_parts の calibrated_at を更新していない**（devices だけ更新していた） | `AddCalibration` で sensor_parts と ph_calibrated_at も更新 |
| 3 | `cal_days` 未指定で 422 にならない | Python は `int(None)` で TypeError → エラー | 未指定も「整数で指定してください」にする |
| 4 | `alerts/1/ack` が 404 | パスパラメータが**文字列**で来るのに `toInt64` が数値しか受けなかった | `toInt64` に文字列パースを追加 |
| 5 | `types_json` が `["a","b"]` vs `["a", "b"]` | Python の `json.dumps` は既定で `", "` 区切り | DB 保存用の `pyJSON` を実装（区切りまで一致） |
| 6 | 409 が 422 で返る | `detailStringError` に status が無く常に 422 | status フィールドを追加 |
| 7 | `/settings/farm` の `thresholds` が古い | 書き込み後のキャッシュ破棄が無い | P3 で対応（下記） |
| 8 | `applied.device_ids` の件数が違う | #7 と同じ原因（設定の読み直し） | P3 で対応 |
| 9 | 校正履歴の件数が違う | #2 の副作用 | #2 の修正で解消 |
| 10 | `units` の検証メッセージが vet 警告 | `%` を含む文字列を書式として解釈 | 直接 append に変更 |

**P2 で分かったこと（重要）**

1. **DB 複製は WAL を畳んでから行う**
   素朴にファイルコピーすると `-wal` の内容が欠け、両者の初期状態がずれる。
   最初これで 12 件の偽の差分が出た。`PRAGMA wal_checkpoint(TRUNCATE)` が必須。

2. **「応答が同じ」だけでは不十分**
   応答が一致していても DB が違うケース（#2 の校正日）があった。
   **DB 全テーブルの比較まで行って初めて正しさが言える。**

3. **Python の `json.dumps` の区切りまで合わせる必要がある**
   API 応答だけでなく、**DB に保存する JSON 文字列**も差分の対象になる。

**作ったもの（P2 分: 実装 3,967 行＋テスト 367 行）**

| ファイル | 行 | 内容 |
|---|---:|---|
| `internal/api/write.go` | 1,251 | 16ルートの書き込みハンドラ |
| `internal/store/writes.go` | 709 | 書き込みクエリ 20関数 |
| `internal/api/settings_write.go` | 572 | 設定4ルート |
| `internal/api/readings.go` | 528 | 計測値の検証・品質・アラート同期 |
| `internal/alerts/alerts.go` | 311 | 判定と DB 反映 |
| `internal/api/validate.go` | 223 | 入力検証（Python と同じ文言） |
| `internal/store/pyjson.go` | 137 | Python 互換 JSON（DB 保存用） |
| `internal/api/pyjson.go` | 112 | Python 互換 JSON（応答用） |
| `internal/api/jsonbody.go` | 86 | リクエスト本文の解析 |
| `internal/api/auth.go` | 76 | 認証ミドルウェア（23本を一括保護） |
| `write_test.go` | 367 | 不変条件11件（原子性・null・409・案C 等） |

**累計（P0+P1+P2）: Go 実装 7,942 行 / テスト 1,364 行**

**Go テスト 39件が通過**（P0/P1 の 29件 + 書き込み系 10件）。
`go vet` 0件、`gofmt` 差分なし。**Python 版の 261件も引き続き全通過**。

**次の段階への申し送り**

- P3 では **設定のリクエスト内キャッシュ**を入れる（#7/#8 はこれで解消する）
- `cropLabel` を DB 優先にする（現在 config 固定）

### P3: 設定・しきい値（1日）— **完了 2026-11-28**

- `/settings` 系 5本、`/thresholds`
- リクエスト内キャッシュ（`context.Context`）
- 作物ラベルの DB 優先化

**ゲート**: 設定を変えるとアラート判定が即座に変わること（Python 版の `TestSettings` 10件相当）。

**実測結果（PASS）**

| 比較対象 | 結果 |
|---|---|
| **設定書き込み14手順の応答** | **全一致** |
| **DB 9テーブル全行** | **全一致** |
| **書き込み直後の応答が新値を返すか** | **一致**（`moist_margin_pct=7.5`） |

`/nodes` の応答時間: **Python 23.5ms / Go 21.8ms**（12台・キャッシュあり）。

**P2 から持ち越した #7/#8 は解消**

P2 で残した「書き込み後の応答が古い値を返す」問題は、**リクエスト内キャッシュと
`Invalidate`** の実装で解消した。設定を保存 → 同じレスポンスに新値が入ることを確認済み。

**P3 で見つかった差分と修正（2種類）**

| # | 差分 | 原因 | 修正 |
|---|---|---|---|
| 1 | `ranges_json` が `{"moist": [20.0, 46.0]}` vs `{"moist":[20,46]}` | **具名型（`map[string][]float64`）の JSON 化が `encoding/json` に落ちていた**。区切りが詰まり、float の `.0` も消えた | `pyJSON` にリフレクション経由の汎用展開を追加（map / slice / float を自前で書く） |
| 2 | `cropLabel` が config 固定 | P1 で DB 読み取りを後回しにしていた | `settings.CropRanges` と `CropLabel` を通すようにした |

**設計上の発見**

**`encoding/json` へのフォールバックは危険**。Python 互換の表記を作るとき、
「扱えない型は encoding/json に任せる」と書くと、**具名型（named type）だけが
静かに別の表記で出力される**。今回の `map[string][]float64` がまさにそれ。
リフレクションで map / slice / float / int / string / bool を明示的に扱うようにした。

**作ったもの（P3 分: 実装 400 行＋テスト 340 行）**

| ファイル | 行 | 内容 |
|---|---:|---|
| `internal/settings/settings.go` | 400（再構成） | リクエスト内キャッシュ・CropRanges・CropLabel |
| `settings_test.go` | 210 | キャッシュ7件（スコープ・invalidate・入れ子・フォールバック） |
| `store/pyjson.go` | +110 | リフレクション経由の汎用展開 |
| `pyjson_test.go` | 130 | Python 表記との一致14件 |

**累計（P0+P1+P2+P3）: Go 実装 8,342 行 / テスト 1,704 行**

**Go テスト 52件が通過**（P0/P1 29 + P2 10 + P3 13）。
`go vet` 0件、`gofmt` 差分なし。**Python 版の 261件も引き続き全通過**。

**次の段階への申し送り**

- P4（LLM/RAG）は**外部への HTTP 呼び出し**があるため、差分検証は
  「偽の LLM サーバを立てて応答を固定する」方式にする
- `RAG` の埋め込みは `float32` の BLOB を扱う。`pyJSON` とは別経路なので注意

### P4: LLM / RAG（2日）— **完了 2026-11-29**

- `/llm/config`, `/test`, `/chat`, `/documents`, `/reindex`（8ルート）
- RAG: チャンク化・埋め込み（OpenAI互換）・コサイン類似度・次元不一致の除外
- **PDF は未対応**として明示（黙って失敗させない）

**ゲート**: 実モデルで回答が返り、参照資料の引用が付くこと。

**実測結果（PASS）**

LLM は外部通信なので、**偽の OpenAI 互換サーバ**を立てて応答を固定し、
両方が送ったリクエスト（プロンプト・認証ヘッダ）まで比較した。

| 比較対象 | 結果 |
|---|---|
| **LLM 設定 5手順** | **全一致** |
| **接続テスト 1手順** | **一致** |
| **資料の取り込み 4手順**（冪等・検証エラー含む） | **全一致** |
| **チャット 3手順** | **全一致** |
| **偽サーバが受け取ったプロンプト** | **完全一致**（システム＋ユーザー両方） |
| **認証ヘッダ** | **一致**（Bearer） |
| **埋め込み要求** | **一致** |
| **資料の操作 3手順** | **全一致** |
| **DB 3テーブル**（documents / rag_chunks / llm_settings） | **全一致** |

**P4 で見つかった差分と修正（5種類）**

| # | 差分 | 原因 | 修正 |
|---|---|---|---|
| 1 | **参照資料が 0 件**（citations 空） | `normalizeValue` が `[]byte` を `string` に変換していた。埋め込みベクトル（float32の生バイト）が文字列になり、型アサーションに失敗して全チャンクが除外された | `[]byte` をそのまま返すように変更 |
| 2 | プロンプトが1文字違う（`420` vs `420.0`） | センサー文脈の整形で `%.0f` を使っていた。**Python は `round()` が float を返すので `.0` が付く** | `formatDecimals` を Python の repr 互換に |
| 3 | `PATCH /documents` の `added_at` が epoch ms | ISO 文字列に変換していなかった（一覧は ISO、PATCH は生値） | ISO に統一 |
| 4 | `latency_ms` が違う | 実測値なので当然違う | 比較対象から除外（テスト側の修正） |
| 5 | `citations` の要素数が違う | #1 の副作用 | #1 の修正で解消 |

**P4 で分かったこと（重要）**

1. **`[]byte` を `string` に変換する一般化は危険**
   SQLite の BLOB を「文字列として扱えば便利」と考えて `normalizeValue` で
   `string(value)` にしていた。**埋め込みベクトルが文字列になり、以降の
   型アサーションが全部失敗**して「参照資料なし」になった。
   応答の JSON 化には都合が良いが、内部処理には有害。**BLOB は BLOB のまま**扱う。

2. **プロンプトの一致は「LLM への指示の一致」**
   `420` と `420.0` の違いは些細に見えるが、LLM に渡る文字列が変わる。
   差分検証でプロンプトまで比較したから見つかった。

3. **外部依存は偽サーバで固定する**
   実モデル（LM Studio）は応答が毎回変わるので比較できない。
   偽サーバで**プロトコル層**を固定し、プロンプトは記録して比較する方式が有効だった。

**Python 版からの改善点（同じ結果にしていない部分）**

| 項目 | Python 版 | Go 版 |
|---|---|---|
| HTTP 接続 | `urllib` で毎回接続 | `http.Client` を使い回す（接続プール） |
| 中断 | 検知できない（画面を閉じても走る） | `context.Context` で**画面を閉じたら止まる** |
| 類似度 | numpy 有無で2経路 | 1経路（標準のみ）。`top_k` 選択で O(n log k) |
| 次元不一致 | `None` を返す（呼び出し側が忘れると事故） | **明示的なエラー**（LESSON 2 の再発防止） |
| 埋め込みの型 | list[float] | 最初から float32 |
| PDF | pypdf で対応 | **v1 では未対応と明示**（方針どおり） |

**作ったもの（P4 分: 実装 2,340 行＋テスト 700 行）**

| ファイル | 行 | 内容 |
|---|---:|---|
| `internal/api/llm.go` | 1,050 | 8ルート・設定検証・RAG 組み立て |
| `internal/llm/llm.go` | 700 | プロバイダー定義・チャット・接続テスト |
| `internal/rag/rag.go` | 480 | チャンク化・埋め込み・類似度 |
| `internal/store/llm.go` | 380 | llm_settings / documents / rag_chunks |
| `internal/api/sensor_context.go` | 190 | 判定済み事実をLLMに渡す文脈 |
| `llm_test.go` | 330 | 認証・タイムアウト・空応答・接続テスト 13件 |
| `rag_test.go` | 370 | チャンク化・Pack/Unpack・次元不一致・認証 16件 |

**累計（P0〜P4）: Go 実装 10,838 行 / テスト 2,151 行**

**Go テスト 75件が通過**（P0/P1 29 + P2 10 + P3 13 + P4 23）。
`go vet` 0件、`gofmt` 差分なし。**Python 版の 261件も引き続き全通過**。

**次の段階への申し送り**

- P5（全体差分検証）は P1〜P4 で個別に実施済み。**残りは「全ルートを一度に回す」統合版**
- P6（3OSビルド・サービス化）で `//go:embed` に mockup をコピーする必要がある
- LLM の**実モデル**での確認は Python 版で実施済み（Go 版は偽サーバで検証）

### P5: 差分検証（1.5日）— **完了 2026-11-30**

Python 版と Go 版を**同時に起動**し、同じ操作を両方に送って応答を比較する。
**最重要の段階**（P1〜P4 で個別にやっていたことを1回で全体に回す）。

**実装**: `tools/verify_parity.py`（再実行可能な形で固定）

**実測結果（PASS・95項目）**

| 比較対象 | 項目数 | 結果 |
|---|---:|---|
| **API 全 41 ルート（69 手順）** | 69 | **全一致** |
| **LLM リクエスト**（プロンプト・認証ヘッダ・埋め込み） | 5 | **全一致** |
| **DB 全 13 テーブル**（21,133 readings / 675 alert_events 他） | 13 | **全一致** |
| **画面 7 枚のレンダリング後 DOM** | 7 | **全一致** |
| 合計 | **95** | **PASS** |

**P5 で見つかった差分と修正（4種類）**

| # | 差分 | 原因 | 修正 |
|---|---|---|---|
| 1 | **`alert_events` が 7 行足りない** | Go 版がアラートの作成・解決・手動更新のとき `alert_events` に履歴を書いていなかった。**応答（`/alerts`）は完全に一致していた**ので、DB 比較でしか見つからない | `CreateAlert` / `ResolveAlert` / `SetAlertState` で履歴を1行書く（トランザクション内） |
| 2 | `SetAlertState` の状態遷移が違う | `resolved` 以外に戻したときに `resolved_at` を消していなかった。`holding` 以外でも `acknowledged_at` の扱いが違った | Python 版と同じ規則に |
| 3 | `health` の `db` が違う | **比較対象の誤り**（各サーバが開いているファイルのパスなので違って当然） | 比較から除外 |
| 4 | 埋め込み要求の対応付けが違う | 個別の HTTP なので到着順が混ざる | **多重集合**として比較（片方だけ送ったものは件数が奇数になる） |

**P5 で分かったこと（最重要）**

1. **応答比較だけでは半分しか見つからない**
   `alert_events` の欠落は、API の応答が完全に一致していました。**DB を比較して初めて分かる**
   種類の差分です。「動いているように見える」状態を通過させないためには、
   **DB 全テーブルの比較が必須**。

2. **偽サーバのリクエスト記録は「プロンプトの差分」を捕まえる**
   `420` と `420.0` の違いは API の応答には現れません。LLM に渡る文字列が変わるだけです。
   プロンプトを記録して比較しなければ検出できませんでした。

3. **比較の設計そのものが間違うことがある**
   `health` の `db`、埋め込み要求の到着順は「実装の違いではない」のに差分として出ました。
   **何を比較すべきでないか**を決めるのも検証設計の一部です。

**作ったもの**

| ファイル | 行 | 内容 |
|---|---:|---|
| `tools/verify_parity.py` | 644 | 統合差分検証（台本・偽LLM・DB比較・DOM比較） |
| `tools/README.md` §7 | +70 | 検査の目的・実行方法・既知の限界 |
| `internal/store/alerts_test.go` | 190 | alert_events の再発防止テスト 5件 |

**累計（P0〜P5）: Go 実装 10,911 行 / テスト 2,370 行**

**Go テスト 80件が通過**（P0/P1 29 + P2 10 + P3 13 + P4 23 + P5 5）。
Python 版の 261件も引き続き全通過。

**次の段階への申し送り**

- P6 は `tools/verify_parity.py` が**そのまま回帰テストとして使える**
  （ビルド後に一度通せば、配布物が Python 版と同じ挙動だと確認できる）
- `alert_events` のような「応答に出ない履歴テーブル」は、
  新機能を足すときに**書き忘れやすい**。DB 比較の対象に必ず入れること

### P6: 配布と3OSサービス化（1日）— **完了 2026-11-30**

**詳細**: [`P6_RELEASE.md`](P6_RELEASE.md) / **着手前調査**: [`PLATFORM_SURVEY.md`](PLATFORM_SURVEY.md)

**実装したもの**

| ファイル | 行 | 内容 |
|---|---:|---|
| `go/internal/platform/platform.go` | 124 | データ保存先の決定（**OS 分岐ゼロ**） |
| `go/internal/store/schema.go` | 556 | 初回起動時のスキーマ生成・初期データ投入 |
| `go/internal/config/field_notes.go` | 35 | 初期投入する子機12台の圃場情報 |
| `scripts/build_release.ps1` | 207 | 6ターゲットビルド・zip・SHA256 |
| `scripts/service/windows/*` | 2ファイル | タスクスケジューラ登録・解除 |
| `scripts/service/macos/*` | 3ファイル | launchd 定義・登録・解除 |
| `scripts/service/linux/*` | 3ファイル | systemd unit・登録・解除 |
| `schema_test.go` (289行) / `platform_test.go` (119行) | 16件 | 初回生成・冪等性・保存先の決定 |

**累計**: Go 実装 11,664 行 / テスト 2,781 行

**実測結果（PASS）**

| 検証 | 結果 |
|---|---|
| **スキーマの一致**（`sqlite_master` 20オブジェクト比較） | **SQL 定義の差分 0件** |
| **初期データ**（devices 12 / sensor_parts 49 / sensor_types 8 / crops 3 他） | **全一致** |
| **6ターゲットのビルド** | **全部成功**（13.0〜13.8 MB） |
| **zip 化** | 5.3〜5.8 MB × 6 |
| **配布物の実起動**（空フォルダから展開） | **初回起動〜health 0.9秒** |
| 埋め込みからの画面配信 | index/sensors/history すべて 200 |
| Go テスト | **96件** 全通過（P6 で16件追加） |

**P6 で見つかった問題と修正**

| # | 問題 | 原因 | 修正 |
|---|---|---|---|
| 1 | **初回起動が 11.8 秒かかった** | 初期データ 61行の INSERT を**個別にコミット**していた（SQLite の fsync が61回） | **1トランザクション**にまとめた → **0.18 秒**（65倍高速） |
| 2 | スキーマの SQL 定義が Python 版と違う | Go 側に SQL コメントを写していなかった（動作は同じだが定義文字列が違う） | コメントを移植して**完全一致**させた |
| 3 | `TestAgainstPython` が環境変数依存で失敗 | `TANOKAMI_ALLOW_BACKFILL` を実行者の環境に頼っていた | **テスト自身で `t.Setenv` する**ようにした |
| 4 | NVS blob の計算が誤っていた | `PENDING_PAYLOAD_MAX * 2`（4件入らない） | `* PENDING_NVS_KEEP + 8` に修正 |

**P6 で分かったこと（重要）**

1. **配布物は「空の状態から起動できるか」で初めて検証できる**
   既存 DB を読む P0〜P5 の検証では、初回起動の不具合（遅延・スキーマ差異）は
   一切見つからない。**空のフォルダから展開して起動する**検証が必須。

2. **SQLite のコミット回数が起動時間を支配する**
   61行の INSERT でも、個別コミットだと 11.8 秒（1行あたり約 0.2 秒）。
   Windows の fsync は高コスト。**初期化は必ず1トランザクション**。

3. **OS 別コードは書かずに済んだ**
   実装 11,000 行に対して OS 分岐は `syscall.SIGTERM` の1箇所のみ。
   データ保存先は `os.UserConfigDir` / `os.Executable` が吸収し、
   サービス登録は**配布物のスクリプト**に逃がした。

**未検証（実機・他OS が必要）**

- **macOS / Linux での実起動**（ビルドは成功。この環境は Windows のみ）
- Windows のタスクスケジューラ登録の実動作
- macOS の Gatekeeper（未署名のため右クリック→開くが必要）

### P7: 実機検証後の調整（0.5日）

- 実機から届く値で回帰確認
- 必要なら PDF 対応（外部コマンド）

**合計: 約10日**（差分検証を除くと 8.5日）

---

## 6. リスクと対策

| リスク | 影響 | 対策 |
|---|---|---|
| **160件のテストが失われる** | 実装の正しさの証明が弱くなる | P1〜P4 で**HTTP越しのテストを先に書く**。差分検証（P5）を厚くする |
| **挙動の細部がズレる** | 画面が壊れる・アラートが変わる | P5 の差分検証を**全ルート**で行う。時刻正規化のルールを先に決める |
| **PDF が読めない** | 機能後退 | 契約・README・画面に「未対応」と明示。案内文を出す |
| **SQLite の互換** | 既存 DB が読めない | `modernc.org/sqlite` は SQLite 3 互換。**スキーマ変更をしない**ので安全 |
| **Windows tzdata** | 時刻が9時間ずれる | `_ "time/tzdata"` を必ず import。3OS で同じ結果をテスト |
| **配布物が大きい** | 利用者が困惑 | Go バイナリ 10〜25MB（tzdata 込み）。許容範囲 |
| **移行中に実機が届く** | 切り分け不能 | 実機が届いたら**Python 版で検証を優先**し、移行を一時停止 |

---

## 7. やらないこと（スコープ外）

- **スキーマ変更**（既存 DB をそのまま読む。移行と同時に DB を変えない）
- **API の変更**（契約 `API_CONTRACT.md` は不変。応答を1バイトも変えない）
- **モックアップの変更**（`mockup/` は静的配信のみ。`//go:embed` で埋め込む）
- **新機能**（移行中は機能追加しない。純粋な載せ替え）
- **性能最適化**（0.04 req/s なので不要）

---

## 8. 配布物の形（利用者視点）

```text
tanokami-windows-amd64.zip
├─ tanokami.exe          ← 実行（ダブルクリック可）
├─ README.txt            ← 「実行してブラウザで http://localhost:8000」だけ
└─ （初回起動で tanokami.db を自動生成）

tanokami-macos-arm64.zip
├─ tanokami
├─ README.txt
└─ install-service.command  ← launchd 登録（任意）

tanokami-linux-amd64.tar.gz
├─ tanokami
├─ README.txt
└─ tanokami.service      ← systemd unit（任意）
```

**利用者がすること**: 解凍 → 実行 → ブラウザを開く。これだけ。

---

## 9. 移行中のリポジトリ構成

Python 版を**消さない**。並行して置く。

```text
backend/           ← Python 版（実機検証の正・参照実装として維持）
go/
  cmd/tanokami/    ← エントリポイント
  internal/
    config/ store/ quality/ alerts/ settings/ llm/ rag/ api/ timeutil/
  go.mod
  go.sum
mockup/            ← 共通（//go:embed で Go が読む）
```

**Python 版を残す理由**: 差分検証の参照実装、実機検証の正、
そして PDF 対応などを Go で実装しきれない場合のフォールバック。

---

## 10. 次の一手（今日やること）

1. **Go ツールチェーンの導入**（未導入。`winget install GoLang.Go` 等）
2. `go/` ディレクトリの骨組みと `P0` の実装
3. **差分検証スクリプトの設計**（P5 の準備。後回しにすると検証が雑になる）

---

## 11. 決定済み事項と残る判断

### 11.1 決定済み（2026-11-28）

| # | 内容 | 決定 |
|---|---|---|
1 | 言語 | **Go**（想定利用者は技術に疎いユーザー。Python/venv/pip を要求しない） |
2 | クロスコンパイル | **開発PC（この環境）で実施**。6ターゲットすべて検証済み（§2.1.1） |
3 | PDF 対応 | **V2 以降**。v1 は `.md` / `.txt` / `.csv` のみ。未対応を明示 |
4 | 配布チャネル | **GitHub Releases**（チェックサム・変更履歴・更新通知が付く） |
5 | Python 版 | **移行完了まで残す**（以降も参照実装として保持） |

### 11.2 「サービス化を同梱」とは何か

**意味**: 配布物に「OS の常駐登録ファイル」を入れておくこと。利用者が**手動で設定しなくても**、
再起動後に自動で立ち上がる状態にできる。

| OS | 常駐の仕組み | 同梱するファイル | 利用者の操作 |
|---|---|---|---|
| Windows | タスクスケジューラ | `install-service.ps1` / `uninstall-service.ps1` | 管理者として1回実行するだけ |
| macOS | launchd | `com.tanokami.agent.plist` + `install-service.command` | ダブルクリック1回 |
| Linux | systemd | `tanokami.service` + `install-service.sh` | `sudo ./install-service.sh` 1回 |

**同梱しない場合**: 利用者は「PCを再起動したら動かなくなった」と感じます。
技術に疎いユーザーほど、**再起動で止まったことに気づかない**まま「データが来ない」と問い合わせます。

**だから同梱を推奨**します。`README.txt` に「これは任意。やらなくても手動起動で動く」と書けば、
押し付けにはなりません。

> **注意**: サービス化には**管理者権限が必要**な OS がある（Windows / Linux）。
> 権限が無い環境（共用PC・会社のPC）では手動起動のまま使える必要がある。
> **両方の道を必ず用意する**（サービス化を必須にしない）。

### 11.3 残る判断

| # | 内容 | 選択肢 | 私の推奨 |
|---|---|---|---|
1 | サービス化を同梱するか | (a) 同梱（任意で使う） (b) 手動起動のみ | **(a)** 再起動で止まる問題を防げる |
2 | GitHub Actions で自動ビルドするか | (a) 手動で6ビルド (b) Actions で自動 | **(b)** リリースのたびに手で6回ビルドすると事故る |
3 | リポジトリを公開するか | (a) public（誰でも取得） (b) private（リンク共有） | 配布先次第。private なら Releases も限定 |
4 | ライセンス | (a) MIT (b) 独自 (c) 未設定 | 他の人に配るなら**明示が必要**（無いと「自由に使ってよい」と解釈が割れる） |
5 | 署名・公証 | (a) なし (b) macOS 公証あり | なしで開始。macOS は初回に右クリック開封の案内を README に書く |

### 11.4 GitHub Actions でビルドする場合の形

```yaml
# .github/workflows/release.yml（P6 で作成）
name: release
on: { push: { tags: ["v*"] } }
jobs:
  build:
    runs-on: ubuntu-latest
    strategy:
      matrix:
        include:
          - { goos: windows, goarch: amd64 }
          - { goos: windows, goarch: arm64 }
          - { goos: darwin,  goarch: amd64 }
          - { goos: darwin,  goarch: arm64 }
          - { goos: linux,   goarch: amd64 }
          - { goos: linux,   goarch: arm64 }
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: "1.27" }
      - run: |
          cd go
          GOOS=${{ matrix.goos }} GOARCH=${{ matrix.goarch }} go build -trimpath -ldflags="-s -w" -o ../dist/tanokami-${{ matrix.goos }}-${{ matrix.goarch }}
      - uses: actions/upload-artifact@v4
        with: { name: tanokami-${{ matrix.goos }}-${{ matrix.goarch }}, path: dist/ }
```

`-trimpath -ldflags="-s -w"` で **9.8MB → 約 6.5MB** まで縮む見込み（未実測）。
リリース時に zip へまとめて `gh release create` で公開する。

---

## 付録: 参照実装としての Python 版の価値

移行中、Python 版は**「仕様の生きた文書」**として機能します。

- `API_CONTRACT.md` は仕様を書いているが、細部（検証の順序・エラー文言・丸め）はコードにしか無い
- 差分検証（P5）で Python 版が**正解データの生成器**になる
- 実機検証は Python 版で行える（Go 移行を待たない）

したがって「Python 版を消してから Go を書く」は**最も危険な順序**です。
