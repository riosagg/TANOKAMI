"""デモ用の校正履歴を投入する（API 経由・冪等）。

`sensors.html` の「校正履歴」「校正期限」を実データで見たいときに使う。
各子機の `devices.calibrated_at` と同じ日付を最後の校正として記録するので、
品質フラグや校正期限アラートの判定は変わらない。

使い方:
    python tools/seed_calibrations.py
    python tools/seed_calibrations.py --base-url http://127.0.0.1:8000
"""

from __future__ import annotations

import argparse
import json
import sys
import urllib.error
import urllib.request

# display_id -> (実施日, 対象センサー種別, 実施者, メモ)
PLAN = {
    "node-01": [
        ("2026-10-30", ["moist", "temp", "ph", "ec"], "佐藤", "定期校正。ゼロ点とpH標準液を確認。"),
        ("2026-07-02", ["ph", "ec"], "鈴木", "pH・ECのみ再校正。"),
    ],
    "node-02": [
        ("2026-10-24", ["moist", "temp", "ph", "ec"], "佐藤", "定期校正。"),
        ("2026-06-15", ["moist", "temp"], "鈴木", "水分・地温を再校正。"),
    ],
    "node-03": [
        ("2026-11-02", ["moist", "temp", "ph", "ec"], "鈴木", "pH電極を清掃して再校正。"),
    ],
    "node-04": [
        ("2026-08-23", ["moist", "temp", "ph"], "佐藤", "通信途絶前の最終校正。"),
    ],
    "node-05": [
        ("2026-10-16", ["moist", "temp", "ph", "ec"], "佐藤", "電池交換後に再校正。"),
    ],
    "node-06": [
        ("2026-10-22", ["moist", "temp"], "鈴木", "水分・地温を校正。"),
    ],
    "node-07": [
        ("2026-11-07", ["moist", "temp", "ph", "ec", "n", "p", "k"], "佐藤", "養分センサーを含めて全種を校正。"),
    ],
    "node-08": [
        ("2026-10-29", ["moist", "temp", "ph", "ec"], "鈴木", "定期校正。"),
    ],
    "node-09": [
        ("2026-10-12", ["moist", "temp", "ph", "ec"], "佐藤", "電波の弱い区画。校正は正常。"),
    ],
    "node-10": [
        ("2026-11-12", ["moist", "temp"], "鈴木", "設置時チェック。"),
    ],
    "node-11": [
        ("2026-11-05", ["moist", "temp", "ph", "ec"], "佐藤", "深さ18cm。定期校正。"),
    ],
    "node-12": [
        ("2026-10-28", ["moist", "temp", "ph", "ec", "n", "p", "k"], "鈴木", "養分を含めて全種を校正。"),
    ],
}


def request(base_url: str, method: str, path: str, payload=None):
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    headers = {"Content-Type": "application/json"} if data else {}
    req = urllib.request.Request(base_url + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=20) as res:
            return res.status, res.read()
    except urllib.error.HTTPError as err:
        return err.code, err.read()


def main() -> int:
    parser = argparse.ArgumentParser(description="デモ用の校正履歴を API 経由で投入します（冪等）。")
    parser.add_argument("--base-url", default="http://127.0.0.1:8000")
    parser.add_argument("--reset", action="store_true", help="投入前に既存の校正履歴を確認して表示する")
    parser.add_argument("--dry-run", action="store_true", help="送信せず計画だけ表示する")
    args = parser.parse_args()
    base = args.base_url.rstrip("/")

    status, body = request(base, "GET", "/api/v1/calibrations?limit=1000")
    if status != 200:
        print(f"サーバに接続できません（{status}）: {body[:200]}")
        print("先にサーバを起動してください: python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000")
        return 1
    existing = json.loads(body).get("calibrations", [])
    existing_keys = {
        (row["device_id"], row["performed_at"], "|".join(row["types"])) for row in existing
    }
    if args.reset:
        print(f"既存の校正履歴: {len(existing)}件")

    planned = sum(len(rows) for rows in PLAN.values())
    print(f"投入計画: {len(PLAN)}台 / {planned}件（既存 {len(existing)}件）")
    if args.dry_run:
        for display, rows in PLAN.items():
            for row in rows:
                print(f"  {display} {row[0]} {row[1]} {row[2]}")
        return 0

    ok = skipped = failed = 0
    for display, rows in PLAN.items():
        device_id = display if display.startswith("soil-") else "soil-" + display
        for performed_at, types, by, note in rows:
            key = (device_id, performed_at, "|".join(types))
            if key in existing_keys:
                skipped += 1
                continue
            status, body = request(
                base,
                "POST",
                f"/api/v1/devices/{device_id}/calibrations",
                {"performed_at": performed_at, "types": types, "performed_by": by, "note": note},
            )
            if status == 200:
                ok += 1
                existing_keys.add(key)
            else:
                failed += 1
                print(f"  失敗 {display} {performed_at}: {status} {body.decode('utf-8', 'replace')[:160]}")

    print(f"新規 {ok} / 既存スキップ {skipped} / 失敗 {failed}")
    status, body = request(base, "GET", "/api/v1/calibrations?limit=1000")
    if status == 200:
        total = len(json.loads(body).get("calibrations", []))
        print(f"現在の校正履歴: {total}件")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
