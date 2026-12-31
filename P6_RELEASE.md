# P6 配布と 3OS サービス化

各OS共通のGo受信機をZIPで配布する手順です（[`PLATFORM_SURVEY.md`](PLATFORM_SURVEY.md)）。
Windows 11 x64 の新規導入には、このZIPを内蔵した [初回セットアップ付きインストーラー](WINDOWS_SETUP.md) も作成できます。Windows固有の処理は受信機の外に置いています。

**決定日**: 2026-11-30 / **状態**: 実装済み（実機未検証の部分あり）

## Windowsベータ版の配布前確認

初回セットアップ付きの版は、確認済みの旧版からの上書き更新に対応します。公開にはコード署名と別PCでの実機試験が必要です。[Windows版アプリの更新設計](APP_UPDATE_DESIGN.md)も確認してください。

最初の配布対象はWindows 11 x64の新規導入と、ESP32-C3・S3のWi-Fi接続です。手動起動版の各OS用ZIPと、初回セットアップ付きのWindows用ZIPを区別してください。インストーラーはユーザーのサインイン時にスタートアップから起動し、デモ子機を登録しません。手動版のタスク登録や子機鍵の手入力は不要です。

### 配布候補を作る

WindowsでPowerShell 7.6 LTS以上、Go、Python、Node.js 24 LTS、Chromeを用意します。子機ファームを作り直すときは[共通ファームのビルド](firmware/README.md#esp32-c3とs3の共通ファーム)も確認します。リポジトリのルートで実行します。

Node.jsはビルドとテストで使います。受信機を使うPCへの導入は不要です。
更新試験には[更新元一覧](scripts/windows-setup/previous.txt)と一致する旧セットアップEXEを用意します。以下では旧版を `dist/windows-setup/` に置いています。別の場所にある場合は `$previousSetup` をそのパスに変更してください。

Windows x64では、[Node.js公式配布元](https://nodejs.org/dist/)で [`.nvmrc`](.nvmrc) と同じ版のZIPを選び、SHA-256を確認して `logs/build/` にフォルダーごと展開できます。
次の最初のコマンドは、そのフォルダーを現在のPowerShellだけで優先します。展開していない場合はPATH上のNode.js 24 LTSを使います。

```powershell
& ./scripts/use_node24.ps1
npm.cmd ci --prefix webflash --ignore-scripts
pwsh -NoProfile -File scripts/build_webflash.ps1 -SignOTA
pwsh -NoProfile -File scripts/build_radio.ps1
pwsh -NoProfile -File scripts/build_release.ps1 -OutDir dist/installer-payload
python scripts/check_release.py dist/installer-payload --pages dist
$buildNumber = 2
$previousSetup = (Get-Item -LiteralPath dist/windows-setup/TANOKAMI-Setup-x64.exe -ErrorAction Stop).FullName
pwsh -NoProfile -File scripts/build_windows_setup.ps1 -BuildNumber $buildNumber -Smoke -PreviousSetup $previousSetup
pwsh -NoProfile -File scripts/build_windows_setup.ps1 -BuildNumber $buildNumber -Smoke -SimulateNext
```

LoRa用のファームはWi-Fi版と起動領域を共有するため、この順で作成します。受信機ZIPの検査では、同梱ソース内の鍵のパターン、子機用と中継機用の区別、機種・容量ごとの書き込み位置、受信機に埋め込んだファームと配布元の一致を確認します。

ここまでの試験はコード署名証明書なしで実行できます。USB書き込みの単体検証用ZIPを作っていないときは `--pages dist` を省きます。試験用のEXEは配布できません。

### 署名前に別のPCで新規導入を試す場合

自分で管理する試験用PCに限り、上で作成した受信機ZIPから実機試験用のセットアップを作れます。

```powershell
pwsh -NoProfile -File scripts/build_windows_setup.ps1 -BuildNumber 2 -FieldTest
```

`dist/field-test/` の下に、未署名の専用ZIPとSHA-256を出力します。作成元で控えた照合値を移動先で確認し、展開後に「00_最初に読む.txt」を開きます。公開・再配布はしません。実行がブロックされた場合は中止します。

自動試験の `-Smoke` と異なり、実際にWindowsへインストールし、このユーザーに受信機用の専用CAを登録します。試験専用ユーザーと予備の子機を使います。既存環境の更新には使えません。試験後はWindowsの［インストールされているアプリ］から削除します。測定履歴や鍵が保存先に残ります。

### 公開用の作成

公開用の設定がそろったら、同じPowerShellで次を実行します。署名済みの完成品で新規導入と旧版からの更新を改めて確認します。

```powershell
pwsh -NoProfile -File scripts/build_windows_setup.ps1 -BuildNumber $buildNumber -SigningThumbprint $publisher -TimestampServer $tsa
python scripts/check_release.py dist/installer-payload --pages dist --installer dist
```

試験と署名には同じ `$buildNumber` を使います。更新元のビルド番号を超える値にしてください。各コマンドが成功してから次に進みます。共通ファームと依存パッケージが用意済みなら、`npm.cmd ci` と `build_webflash.ps1` は省略できます。

- `$previousSetup` には保管した前回の配布ZIPを今回の出力先とは別の場所に展開し、セットアップEXEのパスを指定します。
- `$publisher` には現在のユーザーのコード署名証明書の拇印を指定します。候補は `Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Where-Object HasPrivateKey | Select-Object Subject,Thumbprint,NotAfter` で確認できます。
- `$tsa` には契約先のタイムスタンプURLを指定します。

両ビルドは [画面ファイルの一覧](scripts/receiver_assets.ps1) を共有します。セットアップ作成時に、一覧にあるファイル、Goのソース、設定カタログ、USB同梱物、導入手順などの更新日時を受信機ZIPと比較します。`Rebuild the receiver` と表示されたら、`build_release.ps1` からやり直してください。更新日時だけでは内容の一致を保証できないため、公開時は同じ作業ツリーから作り直します。

受信機のビルド時に[配布ZIPの点検](scripts/check_release.py)が自動で走ります。再点検には、6種類のZIPと照合値、各OSのビルド先フォルダーを残しておきます。ファイルの過不足や重複、リンク、照合値の不一致、代表的な秘密鍵やトークンの形式を検出すると停止します。点検できるのは既知の形式と、作成時に参照できるファイルの範囲です。

`--pages` はページのファイルをソースと照合し、`--installer` は完成したWindows用ZIPの内外の照合値を検査します。共通ファームの権利表示とソースは受信機に組み込む版にそろえます。発行元の確認と実機試験は別に行います。

配布用ファイルは次の2点です。作業用の `dist/` 全体、テスト環境やインストール先を共有しないでください。

- `dist/TANOKAMI-Setup-x64-beta.zip` に `TANOKAMI-Setup-x64.exe` と `TANOKAMI-Uninstall-x64.exe`、[Windows導入手順](WINDOWS_SETUP.md)から生成した「はじめに.txt」、本体の `LICENSE`、`THIRD_PARTY_NOTICES.txt`、`firmware-notices.txt`、`firmware-source.zip`、`radio-source.zip`、内容照合用の `SHA256SUMS.txt` を収めます。
- `dist/TANOKAMI-Setup-x64-beta.zip.sha256` はZIPの照合値です。公開時には配布ページにも同じ値を掲載します。ダウンロード先で `Get-FileHash .\TANOKAMI-Setup-x64-beta.zip -Algorithm SHA256` を実行し、掲載値と比較します。

### 自動試験で確認すること

`-Smoke` は `logs/tmp` の一時領域に試験版を展開し、専用のループバックHTTPSと模擬子機を使います。Windowsの信頼設定、受信規則、実際のスタートアップフォルダーは変更しません。

`-PreviousSetup` は[更新元一覧](scripts/windows-setup/previous.txt)に一致する前回の配布版を使います。`-SimulateNext` は今回のソースから連続する2つの試験版を作って次回の更新を模擬します。どちらも試験用のポート18169を使うため、1つ目が終わってから2つ目を実行します。試験版では署名検証を省くため、公開前に署名済みの完成品で別PCの試験も行います。

- ビルド1からの更新では、追加する `radio-source.zip` と同名のファイルを保護します。更新を中断して元に戻した後に、追加分だけが残らないことも確認します。
- ビルド1が稼働中なら受信を継続して更新を拒否します。ビルド2以降からは操作が進行中なら拒否し、競合が解消したら受信機を自動停止して更新します。
- 子機なしと模擬計測ありの両方で、変更されたファイルの拒否、差し替え中の中断、復旧後のDB一致、再試行と同一版の再実行を確認します。後片付けでは使用中のファイルを次回に回し、無関係なファイルを残します。

1. 子機とプライベートLANがない状態でダッシュボードを開きます。通信許可がなく、子機0台であることを確認します。後からLANを有効にし、ブラウザーで子機を登録します。初回受信を待つ間に画面を更新し、土壌計の7項目が表示されることを確認します。
2. ［データ管理］で測定値を保存し、ダウンロードしたファイルから復元します。「復元直前」が残ることを確認します。Go受信機を停止し、一時フォルダーのショートカットからネットワークが遅れて接続される条件で起動します。再度開いても同じ受信機が動き続けることを確認します。
3. デスクトップのショートカットを使い、停止中と起動済みの両方からダッシュボードを開きます。同じ模擬子機から最新値と停止中の履歴2件を送り、同じ履歴を再送します。子機1台、測定4件で、最新値が過去の値に戻らなければ合格です。
4. アンインストールで受信機が正常終了し、測定DBと設定が残ることを確認します。手動設置、証明書の不一致、別アプリのショートカットも検査します。

2026-12-22 に、前回配布したビルド1から試験版2への更新と、同じソースから作った試験版2から3への模擬更新を確認しました。子機なしでは差し替え途中でプロセスを強制終了し、模擬子機ありでは起動確認直前に例外を発生させました。いずれも復旧したDBは元のDBとバイト単位で一致し、再試行で更新できました。ビルド2からの模擬更新では、競合中の拒否と解消後の自動停止も確認しました。署名、実機での計測、Windowsの再起動を伴う更新試験は別途必要です。

### 新しいWindows環境での実機確認

[実機試験記録](WINDOWS_BETA_TEST.md)を新規導入用と更新用に分けて記入します。PCに別の受信機がないことを確認し、試験専用の子機と測定データを使います。

上書き更新の試験では旧版と署名済み更新版のZIPを両方用意します。旧版で以下の手順2まで進め、記録した件数と時刻、接続先、証明書を控えます。[初回更新](WINDOWS_SETUP.md#すでに使っている場合)の後、同じ子機からの新着と停止中の再送を確認して手順3へ進みます。新規導入の試験も別に実施してください。

1. 未導入のWindows 11 x64で配布用ZIPを展開し、`TANOKAMI-Setup-x64.exe` を開きます。プライベートLANと子機がなくても証明書の登録後に子機0台のダッシュボードが開き、LANへの受信許可を求められないことを確認します。自動起動を有効にします。
2. スタートメニューの［TANOKAMI 子機の接続設定］からプライベートLANを選び、証明書と通信許可を確認します。実際の子機にUSBで書き込み、初回の測定値と時刻を記録します。子機の給電を維持し、試験用PCを再起動します。
3. 同じユーザーでサインインし、最初は受信機を手動起動せずに再起動前のURLを開き、自動起動を確認します。次にデスクトップの［TANOKAMI ダッシュボード］を開きます。初回設定に戻らず、停止中の測定と新しい値が順に反映されることを確認します。

4. 試験用PCで［インストールされているアプリ］からアンインストールします。キャンセル時は受信が続くこと、完了時は本人の登録、ショートカット、対象の受信規則と証明書が外れ、保存先に履歴が残ることを確認します。再導入後も以前の保存先が残ることを確認します。

### 公開時に確認すること

GitHubには[公開用ソースの切り出し手順](SECURITY.md#ソース公開の手順)で用意したファイルだけを登録します。[README](README.md)から[画面付き導入ガイド](GETTING_STARTED.md)を開き、画像が表示されることを確認します。リポジトリの「Website」とREADMEの公式サイトへのリンクは、どちらも [tanokami.tooluu.co.uk](https://tanokami.tooluu.co.uk/) にそろえます。

GitHub Releasesの本文へ原稿を移す場合は、相対リンクと画像を公開先の該当タグのURLに変更し、ログアウト状態で確認します。公開条件を満たしたら下書きの注意書きを外し、READMEと画面付き導入ガイドの「準備中」を配布ページへのリンクに置き換えます。[公式サイトの更新](#公式サイトの更新)に従い、日本語版と英語版にも同じ配布先を掲載します。

[配布ページの下書き](WINDOWS_BETA_RELEASE.md)に公開日、ダウンロード先、完成品の照合値、発行元、連絡先を入れます。実機試験で確認したビルドと公開するファイルが同じことを確認します。

- 配布ページには版・公開日・主な変更・対象OSと基板・既知の制約・導入手順・問い合わせ先を記載します。手動構成からの移行や削除には対応していません。[アンインストール](WINDOWS_SETUP.md#アンインストール)と[不具合の報告方法](WINDOWS_SETUP.md#不具合を報告するとき)を案内します。連絡先は公開前に確定します。
- 公開用ビルドは[Authenticode署名](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.security/set-authenticodesignature)を受信機、アンインストーラー、セットアップの順に行います。署名とタイムスタンプの検証に失敗した場合は公開できません。
- 公開したZIPと照合値、同じビルドの `dist/windows-setup/candidate-previous.txt` を一緒に保管します。次の版を作るときに、配布ZIPの照合値と展開した両EXEの `Get-FileHash` を確認します。一覧の先頭行は「ビルド番号｜セットアップのSHA-256｜アンインストーラーのSHA-256」（半角区切り）、以降は受信機の各ファイルの「SHA-256｜相対パス」です。確認した一覧を `scripts/windows-setup/previous.txt` に採用し、ビルド番号を増やして上記の試験を行います。更新元は直前の1版に限り、配布ファイルの構成が同じ場合に対応します。
- [共通ファームの再配布条件](firmware/README.md#共通ファームの再配布条件)を確認します。受信機のダッシュボードのUSB画面から同じ版の権利表示とソースを取得し、S3用の `xtensa-s3-libhal.txt` の項が権利表示にあることを確認します。旧版を配布し続ける場合はその版のソースも残します。
- リポジトリの必須チェック、上の自動試験と実機確認の結果を区別して記録します。最終ZIPを開いて配布対象以外のファイルがないことを確認します。
- [依存関係の点検記録](SECURITY_REVIEW_2026-12.md)を更新します。配布前に `npm.cmd audit --prefix webflash`、`go/` で `go mod verify` と `govulncheck ./...`、各OSの実行ファイルで `govulncheck -mode binary <実行ファイル>` を実行します。ESP32はSDKの告知、ビルド設定と実際のリンク内容を照合します。

---

### 公式サイトの更新

[公式サイト](https://tanokami.tooluu.co.uk/)の日本語版と英語版は、Cloudflare Pagesの `tanokami` プロジェクトだけで配信します。GitHubに変更を反映しても、公式サイトは自動で更新されません。

リポジトリのルートで次のコマンドを実行し、両言語をまとめた公開用ZIPを作ります。既存のZIPを上書きしないよう、出力先には新しいファイル名を指定してください。

```sh
python -m unittest discover -s tests -p test_site_package.py
python scripts/package_site.py --output TANOKAMI-site.zip
```

このZIPだけをCloudflare Pagesの[ダイレクトアップロード](https://developers.cloudflare.com/pages/get-started/direct-upload/)で本番に反映します。作業フォルダーや `public-site/` をそのままアップロードしないでください。受信機、書き込みツール、ファームウェア、実測データは含めません。

公開後は[日本語版](https://tanokami.tooluu.co.uk/)と[英語版](https://tanokami.tooluu.co.uk/en/)で、導入ガイド、対応センサー、測定値の見方を開きます。スマホ幅で画像を拡大し、各言語でセンサーを項目名と型番から検索します。画面別ガイドで言語を切り替えたときに、同じ画面の説明が開くことも確認します。`/writer/` は404です。

`public-site/index.html` の手順とセンサー一覧を各ページで再利用します。編集箇所は [サイトの構成と本文](scripts/site_pages.py) と [ZIP生成処理](scripts/package_site.py) です。日本語の本文やセンサー名を変えたら、[英訳の対照表](scripts/site_en.json)の日本語と英語も更新します。[英語版の生成処理](scripts/site_english.py)で対訳が見つからないと、ZIPの作成が止まります。

「よくある質問」はトップページの `#help` にまとめます。質問ごとに `details` に固有の `id` を付け、質問を `summary`、回答を一つ以上の `p` に書きます。公開済みの質問の `id` は、リンクと言語切り替えに使うため維持します。[構造化データの生成処理](scripts/site_metadata.py)が日英それぞれの本文からJSON-LDを作ります。対象OS、料金、ライセンスを変えるときは、本文と生成処理の両方を更新してください。

公開後は [サイトマップ](https://tanokami.tooluu.co.uk/sitemap.xml)に日英各4ページがあることを確認します。検索への登録状況は、対象のサイトを管理しているアカウントで [Google Search Console](https://search.google.com/search-console) と [Bing Webmaster Tools](https://www.bing.com/webmasters/) のURL検査を使って調べます。Cloudflareでクローラーへの応答が成功していても、検索への登録やAIの回答への掲載は確認できません。

ダッシュボードとUSB設定は試験データを使って両言語で撮影します。日本語版は `public-site/images/`、英語版はその下の `en/` に同じファイル名で保存し、[公開前の確認](SECURITY.md#ソース公開の手順)に従って画像を登録します。拡大した画像の言語も確認します。

Windowsのセットアップは `scripts/build_windows_setup.ps1 -Smoke` の出力先から次の4枚を使います。試験用のネットワーク名とアドレスだけが写っていること、ガイドのボタン名が画像と一致することを確認します。

| 画面 | 日本語の出力 | 英語の出力 | 各言語の保存名 |
|---|---|---|---|
| 初回インストール | `screen-0.png` | `screen-en-0.png` | `install.png` |
| LAN設定 | `screen-7.png` | `screen-en-7.png` | `lan.png` |

生成時に `robots.txt`、両言語の8ページを含む `sitemap.xml`、言語別の `llms.txt` と `index.md` も更新します。公開資料は検索、AIによる参照と学習を許可しています。

## 1. 配布物の構成

ここから先は手動起動版の説明と過去の検証記録です。Windowsインストーラー版では、ランチャーが起動時に `TANOKAMI_` で始まる環境変数を引き継がず、保存先・認証などを設定します。以下の環境変数による設定例は手動起動版に適用してください。

`scripts/build_release.ps1` を実行すると `dist/` に6つの zip ができる。

```text
dist/
├─ tanokami-windows-amd64.zip
├─ tanokami-windows-arm64.zip
├─ tanokami-darwin-amd64.zip    ← Intel Mac
├─ tanokami-darwin-arm64.zip    ← Apple Silicon
├─ tanokami-linux-amd64.zip
├─ tanokami-linux-arm64.zip     ← Raspberry Pi 等
└─ SHA256SUMS.txt
```

各 zip の中身（例: Windows）:

```text
tanokami.exe          Go受信機（画面埋め込み済み）
README.txt            利用者向け（実行→ブラウザで開く）
はじめに.txt           Windowsインストーラー利用者向け
LICENSE               TANOKAMI本体の使用許諾
THIRD_PARTY_NOTICES.txt  GoとUSB書き込み用JavaScriptのライセンス文書
firmware-notices.txt  共通Wi-Fiファームの権利表示と利用条件
firmware-source.zip   Wi-Fi版のソースと再リンク手順
radio-source.zip      LoRa版のソースと再リンク手順
install-service.ps1   常駐登録（任意）
uninstall-service.ps1 常駐解除
Setup-ESP32.cmd       WindowsでWi-Fi／LoRaを選ぶ
Setup-LoRa.cmd       LoRaの書き込みと中継を開く
scripts/             USBセットアップ、起動リンク登録、LoRa中継
firmware/            子機・中継機のファームとE220用ライブラリ
```

**データベースは初回起動時に自動で作られる**（`data/tanokami.db`）。

---

## 2. ビルドのしかた

```powershell
pwsh -File scripts/build_release.ps1
```

やること:

1. `mockup/` を `go/internal/web/static/` へコピー（`//go:embed` で埋め込むため）
2. Go テストを実行（`-SkipTests` で省略可）
3. 6ターゲットをビルド（`-trimpath -ldflags="-s -w"`）
4. 各ターゲットに README とサービス定義を同梱。Windows 版には USB セットアップとファームも同梱
5. zip 化して SHA256 を記録

ビルドには Go 1.27.5 以降と Python 3 が必要。`go` が PATH に無くても `C:\Program Files\Go\bin\go.exe` を探す。

配布前に `SHA256SUMS.txt` で全 ZIP を照合し、展開した受信機を使い捨ての DB で起動する。`/api/v1/health` が応答し、導入ガイドから USB セットアップへ進めることを確認する。Windows 版では `Setup-ESP32.cmd` と `Setup-LoRa.cmd` のメニューも開く。

### 実測値

| 項目 | 値 |
|---|---|
| バイナリサイズ | 13.4〜14.4 MB（2026-12-12 ビルド） |
| zip サイズ | 5.3〜5.9 MB（2026-12-12 ビルド） |
| 6ターゲットのビルド時間 | 合計 約40秒（キャッシュあり） |
| **初回起動〜health 応答** | **0.9 秒**（新規 DB の作成込み） |
| 2回目以降の起動 | 0.1 秒未満 |

---

## 3. 初回起動時の DB 自動生成

`go/internal/store/schema.go` の `InitSchema`。以下のテーブル数や作成時間はP6の検証時点の記録です。

| 項目 | 内容 |
|---|---|
スキーマ | 13テーブル・7インデックス。**Python 版と SQL 定義が完全一致**（実測で比較） |
初期データ（P6検証時のデモ環境） | センサー種別8・作物3・圃場設定1・しきい値1・子機12・搭載センサー49 |
実行単位 | **1トランザクション**（途中失敗で半端な状態を作らない） |
実測時間 | 0.18 秒（まとめる前は 11.8 秒だった） |
冪等性 | 何度呼んでも安全。既存の変更は上書きしない |

### `TANOKAMI_SEED_DEMO=0`

現行のGo版は、`TANOKAMI_SEED_DEMO` が未設定または `0` のとき、デモ用の子機を登録しません。センサー種別、作物、しきい値の初期設定は利用できます。圃場の面積、定植日、メモは空欄です。

デモ用の子機12台を試す場合は、実運用と分けた空のデータベースを指定して `TANOKAMI_SEED_DEMO=1` で起動します。後から `0` に戻しても登録済みの子機は消えません。

### `-init-db`

スキーマ作成と初期データ投入だけを行って終了する。
配布前の動作確認や、DB を作り直したいときに使う。

```powershell
.\tanokami.exe -init-db
```

---

## 4. 利用者がやること

### ユーザーごとのインストール

Windows 11 x64では[セットアップEXEのCLI](WINDOWS_SETUP.md#コマンドで新規導入する場合)とGUIが同じ導入処理を使います。署名前の実機試験版ではEXE名を `TANOKAMI-FieldTest-x64.exe` に読み替えます。公開用の署名チェックと既存環境の保護は維持します。

LinuxとmacOSでは、OSとCPUに合うZIPを実行権限を保持して展開します。x86_64はamd64、Apple Siliconと64ビットArmはarm64です。展開先でターミナルを開き、一般ユーザーで実行してください。

| 環境 | 必要なもの | 保存先 |
|---|---|---|
| Linux | ユーザー用systemd、Bash、curl、NSSのcertutil（Ubuntuはlibnss3-tools） | `~/.local/share/TANOKAMI/Receiver` |
| macOS | デスクトップへのサインイン、標準のBash、curl、security、plutil | `~/Library/Application Support/TANOKAMI/Receiver` |

**子機なしで始める場合**は `./install.sh` を実行します。macOSでは `Install.command` も同じ動作です。初回は子機0台で [このPCの画面](https://127.0.0.1:8443/) を開きます。管理操作で求められた場合は、保存先の `admin.key` をこのPCで開いて入力します。自動起動はサインイン時です。

**次回からの開き方**　デスクトップの「TANOKAMI ダッシュボード」をダブルクリックします。受信機が停止中なら起動し、HTTPS接続を確認してからブラウザーを開きます。展開したフォルダーを移動しても使えます。

- Linuxではアプリ一覧にも登録します。デスクトップに表示されない場合や実行許可を求められた場合は、アプリ一覧から開けます。
- macOSではFinderのホームにある「アプリケーション」に本体を置きます。デスクトップへのアクセスを許可しなかった場合も、こちらから開けます。
- 既存のユーザー用HTTPS受信機には、新しいZIPの展開先で `./install.sh shortcut` を実行するとアイコンだけを追加できます。更新時も自動で追加されます。同名の別ファイルを上書きしません。アンインストールでは作成したショートカットを取り除き、変更されたものは残します。

**子機も一緒に設定する場合**は、PCを自分で管理するLANにつなぎ、新しい子機をUSBから外したまま次を実行します。初回はインストールも行います。

```bash
./install.sh --lan
```

1. このユーザーに専用のルート証明書（CA）を登録する確認が出ます。ほかの対応アプリにも適用されます。内容を確認し、同意する場合だけ `y` を入力します。証明書の警告が残る場合は、ブラウザーを終了して開き直し、警告を無視せず登録状態を確認してください。
2. プライベートIPv4が複数ある場合は、例の `./install.sh --lan 192.168.1.10` のアドレスを受信PCのものに置き換えます。ルーターでこのアドレスを予約してください。以前の登録とIP・ネットマスクが違うと受信を停止し、設定は上書きしません。
3. ChromeまたはEdgeでUSB設定が開きます。測定項目を選び、画面の指示に従って新しいESP32-C3またはS3を1台だけつなぎます。USBポートと書き込みの確認は本人が行います。共通版が入っている場合は［書き込み済み］を選べます。
4. 2.4 GHzのWi-Fi、設置場所、作物を入力し、子機に設定を保存します。接続先、専用CA、子機ごとの鍵は自動で転送されます。初回受信と実際の測定値を画面で確認します。

| コマンド | 用途 |
|---|---|
| `./install.sh --check` | 新規導入前の確認 |
| `./install.sh --trust` | 保留したCAの登録 |
| `./install.sh --upgrade` | 旧HTTP版またはHTTPS受信機を新しいZIPで更新。DBはコピーで移行し、起動確認が通るまで受信を止める。確定前の失敗時は旧本体と元のDBで再開 |
| `./install.sh --lora` | [E220子機と中継機](firmware/E220_SETUP.md)をUSBで登録。初回導入も可能。LAN受信は不要 |
| `./install.sh --update` | 登録済みの子機を選択し、USBでファームを更新。画面を開いただけでは書き込まない |
| `./install.sh --usb` | LAN受信中にUSB画面を開き直す。前回の許可は失効。30分以内に操作する |
| `./install.sh --pc-only` | LAN受信を止め、USB設定の許可を取り消す。USB中継によるLoRa受信は継続。登録済みの鍵と証明書は保持 |
| `./install.sh --uninstall` | この導入で追加したCAの信頼設定と自動起動を解除し、DB・鍵・本体を同じ親フォルダーの `Saved-...` に退避。再導入では自動復元しない |

自動実行ではCA登録に同意した場合だけ `--accept-local-ca` を追加します。`--no-open` はブラウザーを起動しません。`--silent` は画面を開かずPC専用に導入し、同意指定がない場合はCA登録を保留します。OSが求める許可は省略しません。

- LAN側は同じサブネットからの測定送信専用です。ダッシュボードはこのPCだけで開きます。OSのファイアウォールが遮断する場合は、家庭・農場のサブネットから受信PCのIPv4へのTCP 8443だけを許可します。ルーターのポート開放は不要です。
- USBを開けない場合は、データ通信対応のケーブルとシリアルポートの利用権限、ほかのアプリがポートを使用していないかを確認します。ブラウザーをrootで起動しないでください。USB画面が開かない場合は保存先の `usb-launch.html` をChromeかEdgeで開きます。ファイルを共有しないでください。
- USB操作の許可は30分間です。期限が切れたら同じコマンドを実行します。PCにWi-Fiパスワードを保存しません。
- 更新対象はこの受信機で登録した共通Wi-Fi子機とUSB設定版のLoRa子機です。［子機とセンサー］で対象の子機を選び、ファームウェア更新から［USBで確認］を押します。表示された版を確認してから開始します。測定は一時停止します。再起動と履歴の確認が済むまでUSBを抜かないでください。個別ビルドは更新対象外です。
- USB設定版の中継機は `./install.sh --lora` で選択し、［中継機を更新］を押します。1台の中継機に最大8台まで登録できます。追加のたびに同じ中継機を選び、新しい子機だけを書き込みます。
- 旧HTTP版からは、新しい展開先で `./install.sh --upgrade` を実行してHTTPSへ移行します。退避先は更新ごとに異なる `receiver-backup.XXXXXXXX` です。元のDBや設定を含むため他人に渡さないでください。既存の `before-https` は上書きしません。LAN受信には別途、専用CAの登録と `./install.sh --lan` が必要です。新規登録失敗時は `Incomplete-...`、Linuxでは `journalctl --user -u tanokami-local.service`、macOSでは保存先の `logs` を確認します。以下の手動常駐設定とは併用しません。

### ターミナルだけで管理する

LinuxとmacOSでは、ユーザー用配布ZIPを展開し、ログイン中の一般ユーザーで実行します。Linuxはユーザー用のsystemdとNSSの `certutil`（Ubuntuでは `libnss3-tools`）、macOSはログインキーチェーンとデスクトップへのサインインが必要です。どちらも `curl` を使います。サーバー全体に入れる管理者用スクリプトとは併用しません。Windowsでは[セットアップEXEに同じ操作名を指定します](WINDOWS_SETUP.md#コマンドで新規導入する場合)。

```bash
./install.sh check
./install.sh install --accept-local-ca
./install.sh status
```

`--accept-local-ca` は専用CAを現在のユーザーに登録することへの同意です。OSの確認は省略しません。登録を保留した場合は `./install.sh --trust --accept-local-ca --no-open` で再試行します。ダッシュボードは `https://127.0.0.1:8443/` で開けます。

```bash
./install.sh networks
./install.sh lan --accept-local-ca
./install.sh status
```

自分で管理するLANだけで実行します。候補が複数なら `./install.sh lan 192.168.1.10 --accept-local-ca` のように受信PCのIPv4を指定します。Linux・macOSのLAN側は同じサブネットからの測定送信のみ受け付けます。ブラウザーの起動やUSB用の一時許可は行いません。従来の `--lan` はUSB設定画面も開きます。

| 必要な操作 | コマンド |
|---|---|
| ダッシュボードを開く | `./install.sh open` |
| 起動アイコンを追加・再作成 | `./install.sh shortcut` |
| 接続先と受信状態の確認 | `./install.sh status` |
| LAN停止・USB許可の取り消し | `./install.sh pc-only` |
| 受信機の更新 | 新しいZIPを別の場所に展開し、そこで `./install.sh upgrade` |
| 削除とデータの退避 | `./install.sh uninstall` |

ソースから構築する場合のDB移行は [README](README.md#beta-31-upgrade) を参照してください。

更新後は `status` でHTTPSとLAN受信を確認します。`update` も受信機の更新に使えますが、従来の `--update` は**子機ファーム用の画面**を開く別の操作です。削除では自動起動と専用CAの登録を解除し、鍵と履歴を含む保存先を `Saved-...` に退避します。再導入では自動復元しません。終了コードは成功が0、処理失敗が非0、コマンドの指定ミスが2です。

#### Windowsのビルド1から初めて更新する場合

旧版にはUSB書き込み中の停止を防ぐ仕組みがありません。「旧版が動いています」と表示された場合だけ、以下の順に操作します。通常の更新では不要です。

1. USB書き込みや復元が終わったら、同じWindowsユーザーのPowerShellで自動起動のショートカットを一時退避します。

```powershell
$link = Join-Path ([Environment]::GetFolderPath('Startup')) 'TANOKAMI 受信機.lnk'
$hold = Join-Path $env:LOCALAPPDATA 'TANOKAMI\startup-hold.lnk'
if (Test-Path -LiteralPath $link) {
    $shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($link)
    if ($shortcut.TargetPath -ne "$env:LOCALAPPDATA\TANOKAMI\Receiver\TANOKAMI-Desktop.exe" -or
        $shortcut.Arguments -ne '--auto' -or (Test-Path -LiteralPath $hold)) {
        throw 'ショートカットまたは退避先を確認してください。'
    }
    Move-Item -LiteralPath $link -Destination $hold -ErrorAction Stop
}
```

2. 他の作業も保存してから `shutdown.exe /l` でサインアウトします。サインインし直し、ダッシュボードを開かずに新しい署名済みZIPの展開先で `& .\TANOKAMI-Setup-x64.exe upgrade | Out-Host` を実行します。
3. 更新後、退避した場合だけ次のコマンドで自動起動を戻します。更新を取りやめた場合も戻してください。

```powershell
$link = Join-Path ([Environment]::GetFolderPath('Startup')) 'TANOKAMI 受信機.lnk'
$hold = Join-Path $env:LOCALAPPDATA 'TANOKAMI\startup-hold.lnk'
Move-Item -LiteralPath $hold -Destination $link -ErrorAction Stop
```

### 4.1 手動起動（3手順）

1. **展開する**（任意のフォルダ。USB メモリでも可）
2. **tanokami を実行する**
   - Windows: `tanokami.exe` をダブルクリック
   - macOS: `tanokami` をダブルクリック（初回は右クリック→開く）
   - Linux: `./tanokami`
3. **ブラウザで `http://localhost:8000/` を開く**

**Python も venv も pip も要らない。** 追加ファイルも要らない（画面はバイナリに埋め込み済み）。

Windows で実機へ書き込む場合は、［子機とセンサー］の［導入ガイド］から ［USBセットアップへ］を開きます。ZIP 内の `README.txt` に、起動リンクの登録、個別ビルドに必要な Arduino CLI・Arduino-ESP32 3.3.13 とライブラリ、受信機の設定ファイルを記載しています。`Setup-ESP32.cmd` からも直接開けます。

### 4.2 常駐させる（任意）

| OS | ファイル | 必要な権限 |
|---|---|---|
Windows | 展開先で `pwsh -NoProfile -File ./install-service.ps1` を実行 | 不要（ユーザーのタスクとして登録） |
macOS | `install-service.command` をダブルクリック | 不要 |
Linux | `sudo ./install-service.sh` | **必要** |

Windows と macOS はログインする標準ユーザーで登録する。Linux はインストールに root を使い、登録後は専用ユーザー `tanokami` で動く。

### 4.3 子機を HTTPS で受ける

1. パスワードマネージャーで管理用と子機ごとに異なるランダムな鍵（各32バイト相当以上）を作る。新しい管理鍵を `TANOKAMI_ADMIN_KEY` に設定する。Linux のインストーラーは管理鍵を自動生成する。
2. 子機鍵の SHA-256 を計算して、`TANOKAMI_DEVICE_KEY_HASHES` に子機 ID との対応を JSON で登録する。以下のコマンドは鍵を非表示で入力し、ダイジェストだけを出力する。
3. 受信機にサーバー証明書と秘密鍵を用意し、`TANOKAMI_TLS_CERT` と `TANOKAMI_TLS_KEY` に絶対パス、`TANOKAMI_ADDR` に `:8000` を設定する。証明書の SAN には ESP32 から接続するホスト名または IP アドレスを含める。机上試験用に発行する手順は下に示す。
4. 子機の `config_local.h` に自機の鍵と発行元 CA の公開証明書を設定し、受信機と子機を起動する。ブラウザーの管理操作は HTTPS で開き、求められたときに管理鍵を入力する。[子機の設定例](firmware/README.md#2-書込み手順arduino-ide-2x)

Windows で手動起動する場合は、配布 ZIP の展開先で PowerShell 7.6 LTS以上を開き、次を実行する。管理鍵と子機鍵は入力時に伏せ字になる。`soil-node-01` は書き込む `DEVICE_ID` に合わせる。

```powershell
$deviceId = 'soil-node-01'
$certDir = Read-Host '受信機の証明書を置いたフォルダの絶対パス'
$env:TANOKAMI_ADMIN_KEY = Read-Host '管理鍵' -MaskInput
$deviceKey = Read-Host 'この子機の鍵' -MaskInput
$digest = [Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($deviceKey))
$env:TANOKAMI_DEVICE_KEY_HASHES = @{ $deviceId = [Convert]::ToHexString($digest) } | ConvertTo-Json -Compress
Remove-Variable deviceKey
$env:TANOKAMI_TLS_CERT = (Resolve-Path -LiteralPath (Join-Path $certDir 'receiver.pem')).Path
$env:TANOKAMI_TLS_KEY = (Resolve-Path -LiteralPath (Join-Path $certDir 'receiver.key')).Path
$env:TANOKAMI_ADDR = ':8000'
.\tanokami.exe
```

複数台の場合は同じ JSON に各子機の ID と SHA-256（16進64桁）を1組ずつ入れる。ダイジェストのみを計算する場合は、Python でも伏せ字で入力できる。

```console
python -c "import getpass, hashlib; print(hashlib.sha256(getpass.getpass('Device key: ').encode()).hexdigest())"
```

Windows はタスクを登録したユーザーの環境変数を更新し、再ログインする。macOS はユーザーの HOME 配下の `Library/LaunchAgents/com.tanokami.agent.plist` の `EnvironmentVariables` を編集し、権限 0600 で保持して再読み込みする。Linux は `/opt/tanokami/tanokami.env`（root 所有、0600）に設定し、`systemctl restart tanokami` で反映する。systemd の環境ファイルでは JSON 全体を単一引用符で囲み、JSON 内の二重引用符を保持する。

HTTP 専用の旧ファームは、受信機を HTTPS に切り替えるタイミングで更新する。HTTPS に対応した子機の鍵は、次の手順で順次切り替えられる。

既存の共通鍵は新しい管理鍵に使えない。子機を順に更新するときは、`TANOKAMI_API_KEY` に旧鍵、`TANOKAMI_LEGACY_INGEST_UNTIL` にタイムゾーン付きの期限を設定する。期限までは旧鍵で任意の子機 ID の計測を送信できる。各子機の移行後は旧鍵と期限を削除して再起動する。

#### 机上試験用の証明書を作る場合

PowerShell と OpenSSL 3 を使う例。リポジトリや共有フォルダの外に、自分だけが読める空のフォルダを用意してそこで実行する。`$receiverIp` は PC の LAN 側 IPv4 に置き換える。ローカル DNS を使う場合は `receiver.home.arpa` も登録済みの名前に合わせる。

```powershell
$receiverIp = '192.168.1.23'
@('[req]', 'distinguished_name=dn', '[dn]', '[server_cert]',
  'basicConstraints=critical,CA:FALSE', 'keyUsage=critical,digitalSignature,keyEncipherment',
  'extendedKeyUsage=serverAuth', "subjectAltName=DNS:receiver.home.arpa,IP:$receiverIp") |
  Set-Content -LiteralPath receiver.cnf -Encoding ascii

openssl req -config receiver.cnf -x509 -newkey rsa:2048 -sha256 -days 365 -subj '/CN=TANOKAMI bench CA' -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' -addext 'keyUsage=critical,keyCertSign,cRLSign' -keyout farm-ca.key -out farm-ca.pem
openssl req -config receiver.cnf -new -newkey rsa:2048 -noenc -subj '/CN=receiver.home.arpa' -keyout receiver.key -out receiver.csr
openssl x509 -req -in receiver.csr -CA farm-ca.pem -CAkey farm-ca.key -CAcreateserial -days 90 -sha256 -extfile receiver.cnf -extensions server_cert -out receiver.pem
openssl verify -CAfile farm-ca.pem -verify_ip $receiverIp receiver.pem
```

CA の秘密鍵 `farm-ca.key` には求められたパスフレーズを設定し、発行後は保管する。最後に `receiver.pem: OK` が出れば、Go 受信機には `receiver.pem`・`receiver.key` を指定し、子機には `farm-ca.pem` の公開証明書を設定する。IP を使う場合は `SERVER_HOST` に同じ `$receiverIp` の値を書く。[OpenSSL の証明書拡張](https://docs.openssl.org/3.0/man5/x509v3_config/)

### 4.4 その他の設定

| 環境変数 | 用途 |
|---|---|
| `TANOKAMI_DATA_DIR` / `TANOKAMI_DB` | データディレクトリまたは DB のフルパス |
| `TANOKAMI_SEED_DEMO` | `1` のときだけ、子機が未登録のDBにデモ用の12台を登録 |
| `TANOKAMI_LLM_KEY_OPENAI` など | クラウドのプロバイダー別 API キー |
| `TANOKAMI_LLM_ORIGIN_AZURE` / `TANOKAMI_LLM_ORIGIN_CUSTOM` | 利用者の Azure / 独自ゲートウェイの HTTPS オリジン。画面の endpoint を登録先に合わせる |

---

## 5. データの置き場所

```text
<実行ファイルと同じ場所>/data/tanokami.db
```

**実行ファイル基準にした理由**（Python 版からの変更）:

- Windows のショートカットは「作業ディレクトリ」を別に指定できる。
  カレント基準だと、ダブルクリックした場所によって DB の位置が変わる。
- USB メモリに入れて持ち運んだとき、実行ファイルの隣にデータができるのが自然。

**書き込めない場所**（`C:\Program Files\` 等）に置かれた場合は、
`os.UserConfigDir()` 配下（`%APPDATA%\tanokami` / `~/Library/Application Support/tanokami` /
`~/.config/tanokami`）にフォールバックする。

---

## 6. 検証結果

### 6.1 スキーマの一致

Go が作った DB と Python 版が作った DB の `sqlite_master` を比較した。

| 項目 | 結果 |
|---|---|
オブジェクト数 | 20 / 20（テーブル13 + インデックス7） |
Python のみ | なし |
Go のみ | なし |
SQL 定義の差分 | **0件** |
初期データの行数 | 全テーブル一致（devices 12 / sensor_parts 49 / sensor_types 8 / crop_profiles 3 / その他1） |

### 6.2 配布物の動作（Windows amd64 で実測）

zip を展開し、**空のフォルダから起動**して確認した。

| 確認項目 | 結果 |
|---|---|
初回起動〜health 応答 | **0.9 秒** |
`GET /api/v1/health` | `{"ok":true,"devices":12,"readings":0,...}` |
`GET /api/v1/nodes` | 12台 |
`GET /index.html` | 200・183,954 バイト（**埋め込みから配信**） |
`sensors.html` / `history.html` | 200（埋め込みから配信） |
データの保存先 | `data/tanokami.db`（実行ファイルと同じ場所） |

### 6.3 Go テスト

**96件が通過**。P6 で追加したのは16件:

| テスト | 内容 |
|---|---|
`TestInitSchemaFromEmpty` | 空の DB から13テーブルが作られる |
`TestInitSchemaSeedsData` | 初期データ（種別・作物・圃場・しきい値）が入る |
`TestInitSchemaIsIdempotent` | 2回目以降で重複投入しない |
`TestInitSchemaPreservesUserEdits` | **再起動で利用者の変更が戻らない** |
`TestInitSchemaAddsDevicesAndParts` | 子機12台と搭載センサー49件 |
`TestInitSchemaDisablesDemoSeed` | `TANOKAMI_SEED_DEMO=0` で子機0台 |
`TestInitSchemaExistingDBWithMissingColumn` | 古い DB に列を追加できる |
`platform` の9件 | データ保存先の決定（環境変数・実行ファイル基準・フォールバック） |

---

## 7. 未検証・既知の制限

| 項目 | 状態 |
|---|---|
**macOS / Linux での実起動** | Linux x64はWSLの隔離LANでHTTPS・USB認証・受信機再起動後の測定保存を確認。macOSの起動・証明書登録は模擬試験。物理USB、Mac・Arm実機は未確認 |
**サービス登録の実動作** | 各OSの実機でログイン後の起動と解除、Windows手動版のタスクスケジューラを確認する |
macOS の Gatekeeper | 未署名。実行が禁止された場合は中止する |
Linux の `ProtectSystem=strict` | 一部のディストリビューションで権限エラーになる可能性 |
Windows の arm64 | ビルドは成功。実機未検証 |
LoRaの複数子機・中継機更新 | 模擬通信で確認。E220での同時送信・再送や実際のUSB書き込みは未試験 |

### Linux実機で確認すること

新しいユーザーでは、まず `./install.sh` の初回起動、サインインし直した後の起動、`./install.sh --uninstall` での退避を確認します。開発時の回帰試験はLinuxで `python3 tests/cli_unix_smoke.py 展開先` を使います。サービス管理とmacOSのキーチェーン・plist編集を模擬し、Linux版の受信機を一時ホームで起動します。LAN試験は外部経路のない専用のネットワーク名前空間にダミーインターフェース `lan0`（192.168.88.10/24）を用意し、`TEST_LAN=192.168.88.10` を指定します。実機ではChromeで `./install.sh --lan` からC3とS3をそれぞれ登録し、初回受信、Wi-Fi再送、`--pc-only` の停止、サインイン後の再開を確認します。以下は従来の手動構成の試験です。

1. Linux（Raspberry Pi）で `./tanokami` が動くか
2. `sudo ./install-service.sh` で systemd に登録できるか
3. 再起動後も自動で起動するか
4. `journalctl -u tanokami` でログが見えるか

---

## 8. 設計方針の再掲

| 機能 | 方式 | 理由 |
|---|---|---|
データ保存先 | **共通コード**（`platform`） | 標準ライブラリが OS 差を吸収 |
初回 DB 生成 | **共通コード**（`store.InitSchema`） | 同じスキーマを全 OS で使う |
6ターゲットビルド | **共通スクリプト1本** | `GOOS`/`GOARCH` を変えるだけ |
サービス定義 | **配布物として同梱** | Go コードに OS 分岐を入れない |
ブラウザ起動 | **やらない** | README に URL を書けば足りる |

**Go コードに OS 別分岐（ビルドタグ）は1つも入れていない。**
`syscall.SIGTERM` は Windows でも定義されているため、コンパイルは3OSで通る。

## Wi-Fi子機のリリース署名

Windowsアプリのコード署名とは別の鍵を使用する。配布済みの子機はファームに組み込んだ公開鍵を信頼する。更新では同じ鍵を使うこと。リリース用のWindowsユーザーだけが `%LOCALAPPDATA%\TANOKAMI-ReleaseKeys\esp32-p256.dpapi` を保持し、秘密鍵は受信機、リポジトリ、配布物に含めない。DPAPI保護ファイルだけを別のユーザーにコピーしても使えない。この鍵を失った場合、現在の実装では新しい公開鍵をUSBで入れ直す必要がある。

1. 既存のリリースは鍵を作り直さない。独自配布を始める場合だけ、別の作業コピーで既存の公開鍵ヘッダーを退避し、`pwsh -File scripts/ota_key.ps1 -Initialize` で独自の鍵を生成する。公開鍵PEMを `go/internal/api/ota/public.txt` にも反映する。
2. 版を上げて、`scripts/build_webflash.ps1 -SignOTA` を実行する。共通4本・個別版用2本を作り、容量と端子を含む12構成の署名を用意する。個別版はUSB設定時に書き込まれた接続情報を最初のOTA適用時にNVSへ引き継ぐ。LoRaは別にビルドする。
3. `node webflash/ota-smoke.mjs`、`node webflash/update-smoke.mjs`、Goの全テスト、配布物検査を実行する。Go版に含めるカタログは公開鍵と全署名が一致する必要がある。署名済み配布版の利用者は署名環境不要。
4. 実機確認では旧版のUSB導入、測定受信、新しい版の予約、転送後の再起動、測定再開、履歴とWi-Fi設定の保持を順に確認する。電源断や通信断、旧版への自動復帰は予備機で試す。

### 2026-12-28 実機確認（XIAO ESP32C3、4 MB）

WindowsのGo受信機から、登録済みの個別版0.5.6に署名済み0.5.7をWi-Fiで配信した。USBでの再書き込みやWi-Fi設定の再入力は行っていない。

- 11時19分47秒に1台を予約し、11時20分46秒に配信開始。起動IDが変わり、11時21分11秒に0.5.7で7項目を受信した。
- 11時26分11秒に同じ起動IDで7項目を再受信した。測定間隔は300秒。画面で「最新版」と16枠の上限を確認した。
- 受信機の既存履歴と設定は維持された。子機内の全履歴の照合、転送中の電源断・通信断、旧版への自動復帰、S3への無線配信はこの実機試験の対象外。
