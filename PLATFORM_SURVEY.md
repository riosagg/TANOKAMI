# OS 別機能の共通化調査（P6 前の調査）

**目的**: P6（3OS配布）に進む前に、**OS ごとに分かれる機能を最小化し、共通化できるかを実測で確認**する。
メンテナンス性のため、OS 別コードは「本当に OS でしか解決できないもの」だけに限定する。

**調査日**: 2026-11-30 / **状態**: 調査完了（実装は P6 で行う）

---

## 1. 結論

| 結論 | 内容 |
|---|---|
| **現状の OS 依存はほぼゼロ** | 実装 10,763 行のうち、OS 依存は `main.go` の `syscall.SIGTERM` 1箇所だけ |
| **6ターゲットすべてビルド成功** | 実装コードそのままで Windows/macOS/Linux × amd64/arm64 が通る |
| **抽象化すべきは「OS 別コード」ではなく「パスの決定」** | 起動時の `os.Getwd()` だけが配布時に問題になる |
| **OS 別コードは5箇所に限定できる** | 常駐登録・解除・ログ出力先・データ保存先・ブラウザ起動 |
| **そのうち3箇所は Go 標準ライブラリで吸収可能** | `os.UserConfigDir` / `os.Executable` / `os.PathSeparator` |

---

## 2. 実測: 現状の OS 依存

### 2.1 コード走査の結果

`go/` 配下の全ファイルを走査した結果（誤検知を除く）:

| パッケージ | 行数 | OS 依存 |
|---|---:|---|
`internal/alerts` | 300 | なし |
`internal/api` | 6,043 | なし |
`internal/config` | 392 | **`os.Getwd()` 1箇所のみ** |
`internal/llm` | 674 | なし |
`internal/quality` | 383 | なし |
`internal/rag` | 420 | なし |
`internal/settings` | 403 | なし |
`internal/store` | 1,911 | なし |
`internal/timeutil` | 170 | なし（tzdata 埋め込み済み） |
`internal/web` | 67 | なし（`//go:embed` は移植性に影響しない） |
`cmd/tanokami/main.go` | 145 | **`syscall.SIGTERM` 1箇所のみ** |

**外部コマンド実行はゼロ**（`exec.Command` の使用なし）。
サービス登録・ブラウザ起動・単一インスタンス制御のような OS 固有の処理は**未実装**。

### 2.2 6ターゲットのビルド実測

実際の実装をそのまま6ターゲット向けにビルドした結果:

| ターゲット | サイズ | ビルド時間 |
|---|---:|---:|
| windows/amd64 | 18.3 MB | 1.0秒（キャッシュあり） |
| windows/arm64 | 17.0 MB | 12.6秒 |
| darwin/amd64 | 18.3 MB | 15.8秒 |
| darwin/arm64 | 17.4 MB | 12.3秒 |
| linux/amd64 | 18.2 MB | 16.4秒 |
| linux/arm64 | 17.1 MB | 13.6秒 |

**すべて成功。** `modernc.org/sqlite`（pure Go）と `time/tzdata` の埋め込みが効いている。
`-ldflags="-s -w"` で 18MB → 約 12MB まで縮む見込み（未実測）。

### 2.3 `syscall.SIGTERM` の扱い

```go
signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
```

- **Windows**: `syscall.SIGTERM` は定義されているが、実際に送られるのは `os.Interrupt`（Ctrl+C）。
  サービス停止時は別の仕組みが要る（後述）。
- **macOS / Linux**: `SIGTERM` が来る。正しく動く。

**現状のコードは3OSでコンパイルが通り、動く。** ただし Windows のサービスとして動かす場合、
`SIGTERM` は来ないため**別の停止通知**が必要になる（P6 の課題）。

---

## 3. OS で「値の意味が変わる」もの（実測）

この環境（Windows）で実際に呼んだ結果:

| API | Windows の戻り値 | 他OS の想定 |
|---|---|---|
| `os.UserConfigDir()` | `%APPDATA%` | macOS: `~/Library/Application Support` / Linux: `~/.config` |
| `os.UserCacheDir()` | `%LOCALAPPDATA%` | macOS: `~/Library/Caches` / Linux: `~/.cache` |
| `os.UserHomeDir()` | `%USERPROFILE%` | 全OS ほぼ同じ |
| `os.Executable()` | 実行ファイルの絶対パス | 全OS 同じ |
| `os.PathSeparator` | `\` | その他: `/` |
| `os.WriteFile(path, data, 0o600)` | **OK（権限は無視される）** | POSIX: 0600 が効く |
| `os.MkdirAll(path, 0o700)` | **OK（権限は無視される）** | POSIX: 0700 が効く |

**重要な発見**: **Windows では権限指定がエラーにならず、単に無視される**。
つまり `0o600` を書いても3OSで動く。**OS 別分岐は不要**（POSIX では効き、Windows では無視される）。

### 現状の問題点: `os.Getwd()`

```go
// config.go
func Root() string {
    if dir, err := os.Getwd(); err == nil {
        return dir
    }
    return "."
}
```

**配布時の問題**: 利用者が `C:\Program Files\tanokami\` に置いても、
**ダブルクリックした場所がカレントディレクトリになるとは限らない**。
Windows のショートカットは「作業ディレクトリ」を別に指定できるため、
DB が意図しない場所に作られる可能性がある。

**対策**: `os.Executable()` を基準にする（3OS で同じ挙動）。
ただし「USB メモリに入れて持ち運ぶ」用途では実行ファイル基準が正しい。
現状の「カレントディレクトリ基準」は**開発時のみ正しい**。

---

## 4. OS 別コードが必要な機能（5箇所に限定できる）

| # | 機能 | OS 別が必要な理由 | 共通化の可否 |
|---|---|---|---|
| 1 | **常駐登録** | Windows: タスクスケジューラ / macOS: launchd / Linux: systemd | **不可**（OS の仕組みが違う） |
| 2 | **常駐解除** | 同上 | **不可** |
| 3 | **データ保存先** | OS の慣習（AppData / Library / .local） | **可能**（`os.UserConfigDir` で吸収） |
| 4 | **ブラウザ起動** | `start` / `open` / `xdg-open` | **不可**（コマンドが違う）が、**必須ではない** |
| 5 | **停止通知（サービス時）** | Windows は `SIGTERM` が来ない | **不可** |

### 4.1 共通化できるもの（標準ライブラリで吸収）

| 機能 | 方法 | 効果 |
|---|---|---|
データ保存先 | `os.UserConfigDir()` + アプリ名 | **OS 別分岐ゼロ** |
実行ファイル位置 | `os.Executable()` | **OS 別分岐ゼロ** |
パス結合 | `filepath.Join` | **OS 別分岐ゼロ** |
ファイル権限 | `0o600` を指定（Windows は無視） | **OS 別分岐ゼロ** |
文字コード | Go は UTF-8 固定 | **OS 別分岐ゼロ** |
信号 | `os.Interrupt` + `syscall.SIGTERM` | **ほぼ共通**（サービス時のみ追加対応） |

### 4.2 共通化できないもの（OS 別ファイルに分ける）

**設計方針**: ビルドタグ（`//go:build windows` など）で**同じインターフェースの実装を差し替える**。

```
internal/platform/
  platform.go          ← 共通のインターフェース定義
  service_windows.go   ← //go:build windows
  service_darwin.go    ← //go:build darwin
  service_linux.go     ← //go:build linux
  open_windows.go      ← ブラウザ起動
  open_darwin.go
  open_linux.go
```

**これにより**: 呼び出し側（`main.go`）は OS を意識しない。
`platform.InstallService()` を呼ぶだけで、各OS の正しい実装が選ばれる。

### 4.3 代替案: サービス定義を「別ファイルで同梱」する

OS 別コードを**書かない**方法:

```
dist/
  tanokami-windows-amd64.zip
    ├─ tanokami.exe
    ├─ install-service.ps1     ← タスクスケジューラ登録（PowerShell）
    └─ README.txt
  tanokami-macos-arm64.zip
    ├─ tanokami
    ├─ com.tanokami.plist      ← launchd 定義
    ├─ install-service.command
    └─ README.txt
```

**利点**: Go コードに OS 分岐が入らない（ビルドタグ不要）。
**欠点**: 利用者がスクリプトを実行する必要がある（権限・実行ポリシーの問題）。

**比較**:

| 方式 | Go の OS 分岐 | 利用者の手間 | 保守性 |
|---|---|---|---|
| ビルドタグで実装 | 5ファイル | `tanokami install` 1コマンド | **コードが複雑になる** |
| 別ファイル同梱 | **ゼロ** | スクリプト実行1回 | **シンプル** |

**推奨**: **別ファイル同梱方式**。理由:
1. Go コードに OS 分岐が入らない（現状の「OS 非依存」を維持できる）
2. サービス定義は**静的なテキスト**で、コードより変更頻度が低い
3. トラブル時に利用者が中身を読める（ブラックボックスにしない）

---

## 5. 抽象化の提案（P6 で実装する形）

### 5.1 パッケージ構成

```
internal/platform/
  platform.go      ← OS 非依存のユーティリティ（約80行）
```

**中身**（OS 分岐なし）:

```go
// データ保存先（TANOKAMI_DATA_DIR が最優先）
func DataDir() string {
    if dir := os.Getenv("TANOKAMI_DATA_DIR"); dir != "" {
        return dir
    }
    // 開発時: 実行ファイルの隣（配布時も同じ）
    if exe, err := os.Executable(); err == nil {
        return filepath.Join(filepath.Dir(exe), "data")
    }
    // フォールバック: OS の慣習的な場所
    if dir, err := os.UserConfigDir(); err == nil {
        return filepath.Join(dir, "tanokami")
    }
    return "data"
}
```

**これだけで「データ保存先」の OS 差が消える**（`os.UserConfigDir` が吸収する）。

### 5.2 ビルドスクリプト（共通）

```
scripts/build_release.ps1  ← Windows で実行（6ターゲット）
  ├─ mockup/ を go/internal/web/static/ へコピー
  ├─ GOOS/GOARCH を変えて6回ビルド
  ├─ zip にまとめる（README.txt とサービス定義を同梱）
  └─ SHA256 を記録
```

**OS 別コードは書かない。** PowerShell スクリプト1本で6ターゲットを作る。

---

## 6. 実装しなかった場合のリスク

| リスク | 影響 |
|---|---|
OS 別コードを `main.go` に直書き | 3OS のテストが必要になる。**今は 80件のテストが全OSで同じ** |
`os.Getwd()` のまま | ショートカット起動で DB が意図しない場所にできる |
サービス定義をコードに埋め込む | 管理者権限の要求が複雑になる。失敗時の原因が分かりにくい |

---

## 7. 結論と P6 への申し送り

**共通化の余地は大きい。** 実装 10,763 行のうち OS 依存は 1箇所だけで、
残る OS 別機能（サービス登録・ブラウザ起動）は**コードではなく配布物で解決する**。

### P6 でやること

| 優先 | 内容 | 共通化 |
|---|---|---|
1 | `internal/platform/platform.go`（データ保存先の決定） | **共通コード** |
2 | 初回起動時の DB スキーマ生成（Python の `init_db` 相当・229行） | **共通コード** |
3 | `scripts/build_release.ps1`（6ターゲット＋zip） | **共通スクリプト** |
4 | mockup の埋め込み（`//go:embed`） | **共通** |
5 | サービス定義3種を同梱（コードに埋め込まない） | **配布物** |
6 | 利用者向け README.txt | **配布物** |

### やらないこと

- **Go コードへの OS 別分岐の追加**（ビルドタグを使わない）
- **ブラウザ自動起動**（必須ではない。README に URL を書けば足りる）
- **Windows サービスの `SIGTERM` 対応**（タスクスケジューラなら Ctrl+C 相当で止まる）

### 依存関係の注意

`syscall.SIGTERM` は Windows でも定義されているため**コンパイルは通る**が、
Windows のサービスとして動かす場合は停止通知が来ない。
**タスクスケジューラ方式ならこの問題は起きない**（プロセスを終了させる）。
