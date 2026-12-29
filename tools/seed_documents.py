"""デモ用の参照資料（RAG の根拠文書）を投入する（API 経由・冪等）。

`sensors.html` / `llm.html` の RAG を実データで見たいときに使う。
内容は検索と引用の動作確認に使う架空の記録です。

使い方:
    python tools/seed_documents.py
    python tools/seed_documents.py --dry-run
"""

from __future__ import annotations

import argparse
import json
import sys
import urllib.error
import urllib.request

DOCUMENTS = [
    {
        "name": "デモ_ほうれん草の測定記録.md",
        "kind": "md",
        "text": """# デモ用の架空の記録（ほうれん草）

## 土壌水分と地温
A-2の土壌水分は朝6時に32.5%、正午に31.8%。同じ時刻の地温は18.4°Cと20.1°C。
水やりの時刻と量は未記録。数値は画面の表示例です。

## pHとEC
朝6時の土壌pHは6.4（参考値）、ECは420 µS/cm。
窒素・リン・カリウムの欄はEC由来の参考値。土壌分析の記録はありません。
""",
    },
    {
        "name": "デモ_小松菜とリーフレタスの記録.txt",
        "kind": "txt",
        "text": """デモ用の架空の記録（小松菜とリーフレタス）

B-1の小松菜は午前9時に土壌水分33%、地温18°Cを記録。
B-2のリーフレタスは同じ時刻に通信が途切れ、測定値は未取得。
この時刻の土壌水分と地温は、区画間で比較できません。
""",
    },
    {
        "name": "デモ_圃場メモ_11月.txt",
        "kind": "txt",
        "text": """デモ用の架空の圃場メモ（11月）

11月18日、A-1の土壌センサーの設置深さを10cmから18cmに変更。
11月19日、A-2の土壌pHの校正を記録。
11月20日、北区画で水やりを記録。時刻と量は記載なし。
南区画の作業記録は空欄で、水やりの有無は不明。
""",
    },
]


def request(base_url: str, method: str, path: str, payload=None):
    data = json.dumps(payload, ensure_ascii=False).encode("utf-8") if payload is not None else None
    headers = {"Content-Type": "application/json"} if data else {}
    req = urllib.request.Request(base_url + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=60) as res:
            return res.status, res.read()
    except urllib.error.HTTPError as err:
        return err.code, err.read()


def main() -> int:
    parser = argparse.ArgumentParser(description="デモ用の参照資料を API 経由で投入します（冪等）。")
    parser.add_argument("--base-url", default="http://127.0.0.1:8000")
    parser.add_argument("--dry-run", action="store_true", help="送信せず内容だけ表示する")
    args = parser.parse_args()
    base = args.base_url.rstrip("/")

    status, body = request(base, "GET", "/api/v1/llm/config")
    if status != 200:
        print(f"サーバに接続できません（{status}）: {body[:200]}")
        print("先にサーバを起動してください: python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000")
        return 1
    config = json.loads(body)
    existing = {d["name"] for d in config.get("documents", [])}
    print(f"既存の資料: {len(existing)}件 / 投入予定: {len(DOCUMENTS)}件")
    if args.dry_run:
        for doc in DOCUMENTS:
            print(f"  {doc['name']}（{len(doc['text'])}文字）")
        return 0

    ok = skipped = failed = 0
    for doc in DOCUMENTS:
        status, body = request(base, "POST", "/api/v1/llm/documents", doc)
        if status != 200:
            failed += 1
            print(f"  失敗 {doc['name']}: {status} {body.decode('utf-8', 'replace')[:160]}")
            continue
        result = json.loads(body)
        if result.get("created"):
            ok += 1
            info = result.get("document", {})
            note = "埋め込み済み" if info.get("embedded") else "キーワード検索のみ"
            print(f"  取り込み {doc['name']}（{info.get('chunks')}チャンク / {note}）")
        else:
            skipped += 1
            print(f"  既存 {doc['name']}（スキップ）")

    print(f"新規 {ok} / 既存 {skipped} / 失敗 {failed}")
    status, body = request(base, "GET", "/api/v1/llm/config")
    if status == 200:
        docs = json.loads(body).get("documents", [])
        print(f"現在の資料: {len(docs)}件")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
