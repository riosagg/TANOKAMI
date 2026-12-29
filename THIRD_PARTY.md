# 外部ソフトウェアと同梱資料

[MIT License](LICENSE) の対象はTANOKAMIの独自部分です。外部のコード・データにはそれぞれの権利表示と配布条件があります。

| 対象 | 確認先と扱い |
|---|---|
| PDF.jsとAdobe CMaps | PDFの抽出に使用します。ソースに同梱するコードと文字マップのライセンス、変更内容は [pdf-licenses.txt](mockup/pdf-licenses.txt) にあります。[取り込み処理](tools/vendor_pdfjs.py)で再生成します。 |
| Go受信機 | [go.mod](go/go.mod) と [go.sum](go/go.sum) で依存を管理します。配布時はリンクしたモジュールのライセンスを [配布スクリプト](scripts/package_release.py) が収集し、実行ファイルとともに THIRD_PARTY_NOTICES.txt に同梱します。 |
| USB書き込み | [package-lock.json](webflash/package-lock.json) に固定した依存を使用します。生成したブラウザー用コードには対応する権利表示を添えます。 |
| ESP32・LoRa | [再配布手順](firmware/redistribution/README.txt)と[権利表示](firmware/redistribution/notice-header.txt)を確認します。配布版には firmware-notices.txt、firmware-source.zip、radio-source.zip を添付します。 |
| Python比較環境 | [開発用依存一覧](backend/requirements-dev.txt) から別途インストールします。Go受信機にPython環境は同梱しません。 |

依存、SDK、ファームの版や配布形式を変更した場合は、ビルド前に権利表示・対応ソース・再リンク手順を再確認します。天気やAIなどの外部サービスの利用条件はソフトウェアのライセンスとは別に確認してください。
