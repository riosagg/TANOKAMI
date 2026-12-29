"""Build an offline, private Windows test kit. Never write the public ZIP."""
import csv
import hashlib
import io
import sys
import zipfile
from pathlib import Path

if __package__:
    from . import check_release as audit, package_release as pkg
else:
    import check_release as audit
    import package_release as pkg


def windows_text(text):
    return text.replace("\r\n", "\n").replace("\n", "\r\n").encode("utf-8-sig")


def checklist(build):
    # The release worksheet remains the source of the acceptance criteria.
    source = pkg.checked_file(pkg.SOURCE_ROOT, "WINDOWS_BETA_TEST.md").read_text("utf-8")
    out = io.StringIO()
    writer = csv.writer(out)
    writer.writerow(["実機試験用 ビルド" + str(build), "合格の目安", "結果", "時刻", "測定件数", "最新の測定時刻", "メモ"])
    rows = []
    for line in source.splitlines():
        if not line.endswith("| 未実施 |"):
            continue
        name, criteria, status = (cell.strip() for cell in line.strip("|").split("|"))
        if name in ("3　更新前の記録", "4　上書き更新"):
            continue
        if name == "8　復元":
            criteria = "操作ガイドの復元試験で、バックアップ時と復元直前の両方の件数に戻せる"
        rows.append((name.split("　", 1)[-1], criteria, status))
    if not rows or rows[0][0] != "新規導入" or any("上書き更新" in row[0] for row in rows):
        raise ValueError("Review the Windows worksheet before packaging")
    # Leave uninstall and reinstall until after all optional UI checks.
    rows.sort(key=lambda row: row[0] in ("削除", "再導入"))
    for i, row in enumerate(rows, 1):
        writer.writerow([str(i) + "　" + row[0], *row[1:], "", "", "", ""])
    return windows_text(out.getvalue())


def guide():
    text = pkg.windows_guide().replace("\r\n", "\n")
    use = text[text.index("【コマンドで新規導入する場合】"):text.index("【すでに使っている場合】")]
    # A private test package cannot upgrade or recover another installation.
    use = (use[:use.index("■ コマンドで更新・削除する")] + "【コマンドで削除する】\n\n"
           + use[use.index("- 削除　"):])
    use = use.replace("TANOKAMI-Setup-x64.exe", "TANOKAMI-FieldTest-x64.exe")
    use = use.replace("下の手順で残した", "アンインストール時に残した")
    privacy = text[text.index("【保存場所とデータの扱い】"):text.index("【履歴を残す・利用を終了する】")]
    return windows_text("TANOKAMI　実機試験用の操作ガイド\n\n" + use + privacy + """
【復元試験】試験データだけを使用します
1. ［設定］→［データ管理］で件数と最新時刻を記録し、バックアップを作成してダウンロードします。
2. 次の測定を待ち、試験用子機の給電を止めます。増えた後の件数を記録します。
3. ［ファイルから復元…］で保存したファイルを選び、内容を確認して復元します。手順1の件数と比較します。
4. 一覧の［復元直前］から戻し、手順2の件数と比較します。試験用子機の給電を再開します。

【不具合の記録】
時刻、操作、期待した結果と実際の表示を残します。画像は設置場所や接続先を隠してください。
鍵、Wi-Fi情報、証明書、DB、バックアップ、保存フォルダーは共有しないでください。
""")


def instructions(build, exe):
    return windows_text(f"""TANOKAMI　Windows 11 x64　ビルド{build}　実機試験専用・未署名
個人の試験用です。公開・再配布はしないでください。

■ 最初に
作成元のPCから直接移したZIPを使い、作成時に示されたSHA-256と照合します。
値が違う、入手元が分からない、Windowsが実行を禁止した場合は中止してください。
セキュリティ設定は変更しません。初回は子機をUSBに挿さずに始めます。

■ まずPCだけで試す
画面とコマンドのどちらでも導入できます。CLIの手順は「操作ガイド.txt」を参照してください。
試験用ZIPのコマンドは check、install、resume、networks、lan、status、pc-only、uninstall です。
試験版の upgrade は使用できません。削除時も同じ試験用ZIPの展開先を使います。
1. TANOKAMIを導入していない試験用ユーザーでサインインします。既存環境は更新できません。
2. ZIPを［すべて展開］し、{exe} を通常の権限で開きます。
3. 必要なら画面の案内に従いPowerShell 7.6 LTS以上を用意します。取得にはネット接続が必要です。
4. 自動起動を選び［同意してインストール］を押します。受信機用の専用CAがこのユーザーに登録されます。
5. ［ダッシュボードを開く］で子機0台・履歴なしを確認します。EdgeまたはChromeを使います。
6. Windowsを再起動し、同じユーザーでサインインします。デスクトップを押す前にブラウザーで
   https://127.0.0.1:8443/ を開き、自動起動を確認します。デスクトップからも開いてみます。

■ 予備の子機がある場合
測定中の子機はそのままにします。書き換えてよい予備機、データ対応USBケーブル、
2.4 GHzのWi-Fiを用意します。測定には対応センサーと電源も必要です。
［スタート］→［TANOKAMI 子機の接続設定］から進みます。詳しくは「操作ガイド.txt」を開いてください。
LAN受信の許可には管理者権限が必要です。センサーがなければ測定や再送の試験は未実施にします。
再送を試すときは子機とセンサーを別電源で動かし、PCだけを測定間隔の2倍以上停止します。
起動後に停止中の測定時刻と件数を照合し、重複がないか確認してください。

■ 終了する
結果は「01_実機試験記録.csv」に記入します。AIと天気は任意です。Excelがない場合はメモ帳でも開けます。
結果欄には「合格」「不合格」「未実施」「対象外」を記入します。メモにパスワードや鍵を書かないでください。
子機の書き込みが終わったら、Windowsの［設定］→［アプリ］→［インストールされているアプリ］で
［TANOKAMI 受信機］→［アンインストール］を選びます。再導入を試した後も同じ手順で終了します。
測定履歴と鍵を含む Saved-... フォルダー、保存したWi-Fi情報、子機の設定、PowerShellは残ります。
試験版から公開版への上書き更新には対応していません。公開版での更新試験は別途行います。
""")


def package(executable, payload, build):
    if payload.name != "tanokami-windows-amd64.zip":
        raise ValueError("Windows x64 required")
    audit.check_release(payload.parent)
    exe = "TANOKAMI-FieldTest-x64.exe"
    with zipfile.ZipFile(payload) as z:
        files = {name: z.read(name) for name in ("LICENSE", pkg.NOTICES, pkg.package_radio.SOURCE, *pkg.FIRMWARE_DOCS)}
    files.update({exe: executable.read_bytes(), "00_最初に読む.txt": instructions(build, exe),
                  "01_実機試験記録.csv": checklist(build), "操作ガイド.txt": guide()})
    files[audit.SUMS] = "".join(hashlib.sha256(data).hexdigest() + "  " + name + "\n"
                                 for name, data in files.items()).encode()
    name = f"TANOKAMI-FieldTest-x64-build{build}.zip"
    tmp = executable.parent / name
    with zipfile.ZipFile(tmp, "x", zipfile.ZIP_DEFLATED) as archive:
        for filename, data in files.items():
            archive.writestr(filename, data)
    audit.check_archive(tmp, files, inner=True, copies=files)
    digest = hashlib.sha256(tmp.read_bytes()).hexdigest()
    out = pkg.SOURCE_ROOT / "dist" / "field-test" / digest[:12]
    out.mkdir(parents=True, exist_ok=False)
    tmp.rename(out / name)
    (out / (name + ".sha256")).write_text(digest + "  " + name + "\n", encoding="ascii")
    print(out / name)
    print(digest)


if __name__ == "__main__":
    package(Path(sys.argv[1]), Path(sys.argv[2]), int(sys.argv[3]))
