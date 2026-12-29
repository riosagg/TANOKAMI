"""全ルート統合差分検証（Python版とGo版を同一DB複製で比較する）.

1つの台本で全 41 ルート（69 手順）を順に実行し、以下をまとめて比較する:
  1. 応答（status / JSON / エラー文言）
  2. CSV・data.js の内容
  3. 偽 LLM サーバが受け取ったリクエスト（プロンプト・認証ヘッダ）
  4. 操作後の DB 全 13 テーブル
  5. 画面 7 枚のレンダリング後 DOM（ヘッドレス Chrome。無ければ skip）

使い方:
    # 1) Go のバイナリをビルドしておく
    cd go && go build -o ../logs/tanokami-p5.exe ./cmd/tanokami

    # 2) 実行（Python 側に uvicorn が必要）
    python tools/verify_parity.py

**この検査が守るもの**:
  - API の応答だけでは見えない差分（DB の履歴テーブル・プロンプト・画面）を検出する
  - P2〜P5 で見つかった 20 種類以上の差分は、すべてこの方式で見つかった
  - 応答比較・DB 比較・画面比較を**1回の実行で**行う

注意:
  - テストは使い捨て DB（logs/p5/）を使い、backend/data/tanokami.db は触らない
  - ポート 8500（Python）/ 8501（Go）/ 8502（偽LLM）を使う
"""

import json
import os
import re
import tempfile
import sqlite3
import subprocess
import sys
import time
import urllib.error
import urllib.request
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
WORK_ROOT = os.path.join(ROOT, "logs", "p5")
os.makedirs(WORK_ROOT, exist_ok=True)
WORK = tempfile.mkdtemp(prefix="run-", dir=WORK_ROOT)
PY_PORT = 8500
GO_PORT = 8501
FAKE_PORT = 8502
PY = f"http://127.0.0.1:{PY_PORT}"
GO = f"http://127.0.0.1:{GO_PORT}"
FAKE = f"http://127.0.0.1:{FAKE_PORT}/v1"
CHROME = r"C:\Program Files\Google\Chrome\Application\chrome.exe"

API_KEY = "p5-api-key"
REQUEST_LOG = os.path.join(WORK, "llm_requests.jsonl")

TIME_KEYS = {
    "server_time", "updated", "today", "last_seen", "measured_at", "received_at",
    "detected_at", "acknowledged_at", "resolved_at", "recorded_at",
    "reported_interval_at", "ts", "start", "end", "registered_at",
    "added_at", "checked_at", "asked_at",
    # alert_events.at はイベント発生時刻
    "at",
    # db はサーバが開いているファイルのパス。両者で違って当然なので比較しない
    "db",
}
VOLATILE_KEYS = {"latency_ms", "usage"}

TABLES = (
    "devices", "readings", "alerts", "alert_events", "sensor_parts", "calibrations",
    "sensor_types", "llm_settings", "documents", "rag_chunks", "farm_settings",
    "crop_profiles", "alert_settings",
)

PAGES = ("index", "history", "sensors", "devices", "alerts", "settings", "llm")


# ---------------------------------------------------------------------------
# 偽 LLM サーバ
# ---------------------------------------------------------------------------

class FakeLLM(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"

    def log_message(self, *_args):
        pass

    def _send(self, payload, status=200):
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _record(self, payload):
        entry = {
            "method": self.command,
            "path": self.path,
            "authorization": "Authorization" in self.headers,
            "api-key": "api-key" in self.headers,
            "body": payload,
        }
        with open(REQUEST_LOG, "a", encoding="utf-8") as handle:
            handle.write(json.dumps(entry, ensure_ascii=False) + "\n")

    def do_GET(self):
        self._record(None)
        if self.path.endswith("/models"):
            self._send({"data": [{"id": "fake-model"}, {"id": "fake-embed"}]})
            return
        self._send({"detail": "not found"}, status=404)

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b"{}"
        try:
            payload = json.loads(raw.decode("utf-8"))
        except json.JSONDecodeError:
            payload = {"raw": raw.decode("utf-8", "replace")}
        self._record(payload)

        if "/embeddings" in self.path:
            inputs = payload.get("input") or []
            if isinstance(inputs, str):
                inputs = [inputs]
            self._send({
                "data": [{"embedding": [0.5, 0.5, 0.5, 0.5], "index": i}
                         for i, _ in enumerate(inputs)],
                "model": payload.get("model"),
            })
            return
        if "/chat/completions" in self.path:
            self._send({
                "choices": [{
                    "message": {"content": "偽サーバの回答です。水分は目安内です。"},
                    "finish_reason": "stop",
                }],
                "usage": {"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120},
            })
            return
        self._send({"detail": "not found"}, status=404)


# ---------------------------------------------------------------------------
# HTTP
# ---------------------------------------------------------------------------

def call(base, method, path, body=None, key=None):
    data = json.dumps(body, ensure_ascii=False).encode("utf-8") if body is not None else None
    headers = {}
    if data is not None:
        headers["Content-Type"] = "application/json"
    if key:
        headers["X-Api-Key"] = key
    req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=90) as res:
            return res.status, res.read(), res.headers.get("content-type")
    except urllib.error.HTTPError as err:
        return err.code, err.read(), err.headers.get("content-type")


def normalize(obj):
    if isinstance(obj, dict):
        out = {}
        for name, value in obj.items():
            if name in TIME_KEYS or name in VOLATILE_KEYS:
                out[name] = "<volatile>"
            else:
                out[name] = normalize(value)
        return out
    if isinstance(obj, list):
        return [normalize(item) for item in obj]
    return obj


def first_diff(a, b, path=""):
    if type(a) is not type(b):
        return f"{path}: 型 {type(a).__name__} vs {type(b).__name__}"
    if isinstance(a, dict):
        for name in sorted(set(a) - set(b)):
            return f"{path}.{name}: Go 側に無い"
        for name in sorted(set(b) - set(a)):
            return f"{path}.{name}: Python 側に無い"
        for name in sorted(set(a) & set(b)):
            diff = first_diff(a[name], b[name], f"{path}.{name}")
            if diff:
                return diff
        return ""
    if isinstance(a, list):
        if len(a) != len(b):
            return f"{path}: 要素数 {len(a)} vs {len(b)}"
        for index, (left, right) in enumerate(zip(a, b)):
            diff = first_diff(left, right, f"{path}[{index}]")
            if diff:
                return diff
        return ""
    if a != b:
        return f"{path}: 値が一致しない"
    return ""


# ---------------------------------------------------------------------------
# 台本（全 41 ルート）
# ---------------------------------------------------------------------------

def script():
    """(note, method, path, body, auth) の並び。auth=True なら API キーを付ける。"""
    return [
        # --- 読み取り系（GET 17 + 静的2）---
        ("API ルート一覧", "GET", "/api/v1", None, False),
        ("API ルート一覧（末尾スラッシュ）", "GET", "/api/v1/", None, False),
        ("health", "GET", "/api/v1/health", None, False),
        ("meta", "GET", "/api/v1/meta", None, False),
        ("nodes", "GET", "/api/v1/nodes", None, False),
        ("node 詳細", "GET", "/api/v1/nodes/soil-node-01", None, False),
        ("node 詳細（display_id）", "GET", "/api/v1/nodes/node-02", None, False),
        ("node 詳細（存在しない）", "GET", "/api/v1/nodes/soil-nosuch", None, False),
        ("devices", "GET", "/api/v1/devices", None, False),
        ("alerts", "GET", "/api/v1/alerts", None, False),
        ("alerts open", "GET", "/api/v1/alerts?state=open", None, False),
        ("alerts 不正", "GET", "/api/v1/alerts?state=bogus", None, False),
        ("readings", "GET", "/api/v1/readings?limit=3", None, False),
        ("readings latest", "GET", "/api/v1/readings/latest", None, False),
        ("history 24h", "GET", "/api/v1/history?hours=24&interval=60", None, False),
        ("history 上限超過", "GET", "/api/v1/history?hours=8760&interval=1", None, False),
        ("history 検証エラー", "GET", "/api/v1/history?hours=0", None, False),
        ("history.csv", "GET", "/api/v1/history.csv?hours=2", None, False),
        ("calibrations", "GET", "/api/v1/calibrations?limit=5", None, False),
        ("calibrations.csv", "GET", "/api/v1/calibrations.csv?limit=5", None, False),
        ("sensor-types", "GET", "/api/v1/sensor-types", None, False),
        ("settings", "GET", "/api/v1/settings", None, False),
        ("data.js", "GET", "/api/v1/data.js", None, False),
        ("llm/config", "GET", "/api/v1/llm/config", None, False),

        # --- LLM 設定 ---
        ("LLM 設定の保存", "POST", "/api/v1/llm/config", {
            "mode": "local", "provider": "lmstudio", "model": "fake-model",
            "endpoint": FAKE, "reasoning_effort": "none",
            "timeout_sec": 30, "max_tokens": 1024, "temperature": 0.2,
            "node_scope": "online", "language": "日本語", "tone": "箇条書き",
            "citations": True, "metrics": ["moist", "temp"],
        }, True),
        ("LLM 設定の検証エラー", "POST", "/api/v1/llm/config", {"mode": "bogus"}, True),
        ("LLM 接続テスト", "POST", "/api/v1/llm/test", {}, True),

        # --- 認証（キー無しで 401）---
        ("認証: readings", "POST", "/api/v1/readings",
         {"device_id": "p5-auth", "soil_moisture_pct": 30.0}, False),
        ("認証: 正キー", "POST", "/api/v1/readings",
         {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 1,
          "timestamp": "2026-11-29T10:00:00+09:00",
          "soil_moisture_pct": 28.0, "soil_temperature_c": 18.0,
          "soil_ec_us_cm": 450, "soil_ph": 6.5, "battery_pct": 80,
          "wifi_rssi_dbm": -62}, True),

        # --- 計測値の受信 ---
        ("readings 重複", "POST", "/api/v1/readings",
         {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 1,
          "soil_moisture_pct": 28.0}, True),
        ("readings 範囲外", "POST", "/api/v1/readings",
         {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 2,
          "soil_moisture_pct": 150.0}, True),
        ("readings バッチ", "POST", "/api/v1/readings", {"readings": [
            {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 3,
             "soil_moisture_pct": 31.0},
            {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 4,
             "soil_moisture_pct": 32.0},
        ]}, True),
        ("readings 検証エラー", "POST", "/api/v1/readings",
         {"device_id": "p5-node-01", "soil_moisture_pct": "32"}, True),
        ("readings 周期申告", "POST", "/api/v1/readings",
         {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 5,
          "interval_minutes": 15, "soil_moisture_pct": 33.0}, True),
        ("readings 異常値（アラート生成）", "POST", "/api/v1/readings",
         {"device_id": "p5-node-01", "boot_id": "b1", "sequence": 6,
          "soil_moisture_pct": 5.0, "soil_ec_us_cm": 5000, "soil_ph": 8.5}, True),

        # --- 子機の登録・変更 ---
        ("devices 登録", "POST", "/api/v1/devices", {
            "device_id": "p5-new-01", "bed": "P5-1", "block": "P5",
            "crop": "spinach", "depth_cm": 12, "calibrated_at": "2026-11-20",
            "sensors": [{"type": "moist"}, {"type": "temp"}, {"type": "ph"}],
            "note": "P5 検証用",
        }, True),
        ("devices 重複登録", "POST", "/api/v1/devices",
         {"device_id": "p5-new-01", "bed": "P5-1",
          "sensors": [{"type": "moist"}]}, True),
        ("devices 検証エラー", "POST", "/api/v1/devices",
         {"device_id": "p5-new-02", "bed": "P5-2", "sensors": []}, True),
        ("devices 更新", "PATCH", "/api/v1/devices/p5-new-01",
         {"bed": "P5-2", "note": "更新", "interval_minutes": 10}, True),
        ("devices 空 bed", "PATCH", "/api/v1/devices/p5-new-01", {"bed": ""}, True),
        ("devices 不正作物", "PATCH", "/api/v1/devices/p5-new-01",
         {"crop": "unknown-crop"}, True),

        # --- センサー ---
        ("sensors 追加", "POST", "/api/v1/devices/p5-new-01/sensors",
         {"type": "ec"}, True),
        ("sensors 重複", "POST", "/api/v1/devices/p5-new-01/sensors",
         {"type": "ec"}, True),
        ("sensors 更新", "PATCH", "/api/v1/devices/p5-new-01/sensors/ec",
         {"depth": "15 cm", "note": "追加"}, True),
        ("sensors 削除", "DELETE", "/api/v1/devices/p5-new-01/sensors/ec", None, True),

        # --- 校正 ---
        ("calibrations 記録", "POST", "/api/v1/devices/p5-new-01/calibrations",
         {"performed_at": "2026-11-25", "types": ["moist", "temp"],
          "performed_by": "検証", "note": "P5"}, True),
        ("calibrations 未搭載", "POST", "/api/v1/devices/p5-new-01/calibrations",
         {"performed_at": "2026-11-25", "types": ["ec"], "performed_by": "検証"}, True),

        # --- アラート ---
        ("run-monitor", "POST", "/api/v1/admin/run-monitor", None, True),

        # --- 種別 ---
        ("sensor-types 追加", "POST", "/api/v1/sensor-types",
         {"key": "p5type", "name": "P5 種別", "units": ["u1", "u2"], "cal_days": 90}, True),
        ("sensor-types 重複", "POST", "/api/v1/sensor-types",
         {"key": "p5type", "name": "重複"}, True),
        ("sensor-types 削除", "DELETE", "/api/v1/sensor-types/p5type", None, True),
        ("sensor-types 組み込み削除", "DELETE", "/api/v1/sensor-types/moist", None, True),

        # --- 設定 ---
        ("settings 圃場", "PATCH", "/api/v1/settings/farm",
         {"farm_name": "P5 圃場", "interval_minutes": 7, "map_rows": 4}, True),
        ("settings 圃場 一括適用", "PATCH", "/api/v1/settings/farm",
         {"interval_minutes": 7, "apply_interval_to_devices": True}, True),
        ("settings 作物追加", "POST", "/api/v1/settings/crops",
         {"crop": "p5crop", "label": "P5 作物", "required": ["moist"],
          "ranges": {"moist": [25.0, 40.0]}}, True),
        ("settings 作物更新", "POST", "/api/v1/settings/crops",
         {"crop": "p5crop", "label": "P5 作物 改", "ranges": {"temp": [10.0, 25.0]}}, True),
        ("settings しきい値", "PATCH", "/api/v1/settings/thresholds",
         {"moist_margin_pct": 6.0, "offline_min_minutes": 20}, True),
        ("settings しきい値 検証エラー", "PATCH", "/api/v1/settings/thresholds",
         {"battery_low_crit_pct": 90.0}, True),
        ("settings 作物削除（使用中）", "DELETE", "/api/v1/settings/crops/p5crop", None, True),
        ("settings 組み込み作物削除", "DELETE", "/api/v1/settings/crops/spinach", None, True),

        # --- LLM 資料・チャット ---
        ("documents 取り込み", "POST", "/api/v1/llm/documents",
         {"name": "p5-doc.md", "kind": "md",
          "text": "土壌水分は 30〜35% が目安です。pH は 6.3〜7.0。\n\n"
                  "灌水は自動判断しません。手動で確認してください。"}, True),
        ("documents 幂等", "POST", "/api/v1/llm/documents",
         {"name": "p5-doc.md", "kind": "md",
          "text": "土壌水分は 30〜35% が目安です。pH は 6.3〜7.0。\n\n"
                  "灌水は自動判断しません。手動で確認してください。"}, True),
        ("documents 検証エラー", "POST", "/api/v1/llm/documents",
         {"name": "", "text": "x"}, True),
        ("llm/chat RAG あり", "POST", "/api/v1/llm/chat",
         {"question": "土壌水分の目安は？", "use_sensors": False,
          "use_rag": True, "top_k": 4}, True),
        ("llm/chat センサーあり", "POST", "/api/v1/llm/chat",
         {"question": "今の圃場の状態は？", "use_sensors": True, "use_rag": False}, True),
        ("llm/chat 検証エラー", "POST", "/api/v1/llm/chat", {"question": ""}, True),
        ("llm/reindex", "POST", "/api/v1/llm/reindex", None, True),

        # --- 削除系（最後）---
        ("devices 削除", "DELETE", "/api/v1/devices/p5-new-01", None, True),
        ("devices 再削除", "DELETE", "/api/v1/devices/p5-new-01", None, True),
    ]


# ---------------------------------------------------------------------------
# 実行
# ---------------------------------------------------------------------------

failures = []


def record(ok, label, detail=""):
    if not ok:
        failures.append((label, detail))
    mark = "OK  " if ok else "DIFF"
    print(f"{mark} {label}")
    if not ok and detail:
        print(f"     {detail[:240]}")


def compare_step(step):
    note, method, path, body, auth = step
    key = API_KEY if auth else None
    py_status, py_body, py_ct = call(PY, method, path, body, key)
    go_status, go_body, go_ct = call(GO, method, path, body, key)

    # data.js は JSON 構造で比較する（`window.X = {...};` の JSON 部分だけ取り出す）
    if path.endswith(".js"):
        def extract(payload):
            try:
                text = payload.decode("utf-8")
                start = text.index("= {")
                end = text.rindex("};")
                return json.loads(text[start + 2:end + 1])
            except (ValueError, json.JSONDecodeError):
                return None
        py_value = extract(py_body)
        go_value = extract(go_body)
        if py_value is None or go_value is None:
            record(False, f"{note}（{method} {path}）", "JSON を取り出せない")
            return
        diff = first_diff(normalize(py_value), normalize(go_value))
        record(not diff, f"{note}（{method} {path}）", diff)
        return

    # CSV は生で比較（時刻だけ正規化）
    if path.partition("?")[0].endswith(".csv"):
        pattern = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\+09:00|\d{2}:\d{2}:\d{2}")
        py_text = pattern.sub("<time>", py_body.decode("utf-8", "replace"))
        go_text = pattern.sub("<time>", go_body.decode("utf-8", "replace"))
        record(py_status == go_status and py_text == go_text, f"{note}（{method} {path}）",
               f"status {py_status}/{go_status}" if py_status != go_status else "本文が違う")
        return

    try:
        py_value = normalize(json.loads(py_body))
    except json.JSONDecodeError:
        py_value = py_body.decode("utf-8", "replace")
    try:
        go_value = normalize(json.loads(go_body))
    except json.JSONDecodeError:
        go_value = go_body.decode("utf-8", "replace")

    detail = ""
    if py_status != go_status:
        detail = f"status {py_status} vs {go_status}"
    elif py_ct != go_ct:
        detail = f"content-type {py_ct} vs {go_ct}"
    elif isinstance(py_value, (dict, list)):
        detail = first_diff(py_value, go_value)
    elif py_value != go_value:
        detail = "本文が違う"
    record(not detail, f"{note}（{method} {path}）", detail)


def compare_llm_requests():
    """偽サーバが受け取ったリクエストを「Python 分」と「Go 分」に分けて比較する。"""
    if not os.path.exists(REQUEST_LOG):
        record(False, "LLM リクエスト記録", "ログが無い")
        return
    entries = [json.loads(line) for line in open(REQUEST_LOG, encoding="utf-8") if line.strip()]
    chats = [e for e in entries if "/chat/completions" in e["path"]]
    embeds = [e for e in entries if "/embeddings" in e["path"]]

    # 台本は Python → Go の順に送るので、chat は 2件ずつペアになる
    record(len(chats) >= 4, "LLM チャット要求の記録", f"chat={len(chats)}")
    if len(chats) >= 4:
        # 1組目: RAG あり、2組目: センサーあり
        for index, label in ((0, "RAG あり"), (2, "センサーあり")):
            if index + 1 >= len(chats):
                continue
            py_req, go_req = chats[index], chats[index + 1]
            diff = first_diff(normalize(py_req["body"]), normalize(go_req["body"]), "body")
            record(not diff, f"LLM プロンプト一致（{label}）", diff)
            auth_ok = all(not msg["authorization"] and not msg["api-key"] for msg in (py_req, go_req))
            record(auth_ok, f"ローカル LLM に鍵を送らない（{label}）")

    # 埋め込み要求は個別の HTTP なので、Python と Go の要求が交互に届く。
    # スライスで分けると混ざるため、**全体の多重集合**で比較する。
    # 片方だけが送ったものがあれば、その本文の件数が奇数になる。
    def embed_key(entry):
        return json.dumps(normalize(entry["body"]), sort_keys=True, ensure_ascii=False)

    counts = Counter(embed_key(e) for e in embeds)
    odd = {key: count for key, count in counts.items() if count % 2 != 0}
    if not embeds or odd:
        detail = f"要求 {len(embeds)} 件、要求数が一致しない本文が {len(odd)} 種"
        record(False, f"LLM 埋め込み要求一致（{len(embeds)} 件）", detail)
    else:
        distinct = len(counts)
        record(True, f"LLM 埋め込み要求一致（{distinct} 種）", "")


def dump_db(path):
    conn = sqlite3.connect(path)
    conn.row_factory = sqlite3.Row
    out = {}
    for table in TABLES:
        try:
            rows = conn.execute(f"SELECT * FROM {table}").fetchall()
        except sqlite3.OperationalError:
            out[table] = None
            continue
        normalized = []
        for row in rows:
            item = {}
            for key in row.keys():
                value = row[key]
                if key in TIME_KEYS or key.endswith("_at") or key.endswith("_json"):
                    if key.endswith("_json") and value:
                        try:
                            parsed = json.loads(value)
                            if isinstance(parsed, dict):
                                item[key] = {k: parsed[k] for k in sorted(parsed)}
                                continue
                        except (json.JSONDecodeError, TypeError):
                            pass
                    item[key] = "<time>"
                elif isinstance(value, bytes):
                    # 埋め込みベクトルは長さだけで比較
                    item[key] = f"<blob {len(value)}>"
                else:
                    item[key] = value
            normalized.append(item)
        normalized.sort(key=lambda x: json.dumps(x, sort_keys=True, ensure_ascii=False, default=str))
        out[table] = normalized
    conn.close()
    return out


def compare_db():
    py_dump = dump_db(os.path.join(WORK, "py.db"))
    go_dump = dump_db(os.path.join(WORK, "go.db"))
    for table in TABLES:
        py_rows = py_dump.get(table)
        go_rows = go_dump.get(table)
        if py_rows is None and go_rows is None:
            continue
        diff = first_diff(py_rows, go_rows, table)
        record(not diff, f"DB {table}（{len(py_rows or [])} 行）", diff)


def dump_dom(port, page, out_path):
    result = subprocess.run(
        [CHROME, "--headless=new", "--disable-gpu", "--disable-background-networking",
         "--disable-sync", "--no-first-run", "--user-data-dir=" + os.path.join(WORK, "chrome"),
         "--virtual-time-budget=5000", "--dump-dom",
         f"http://127.0.0.1:{port}/{page}.html"],
        capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=120,
    )
    if result.returncode or "<html" not in result.stdout.lower():
        raise RuntimeError("Chrome が検証用ページをレンダリングできませんでした。")
    with open(out_path, "w", encoding="utf-8") as handle:
        handle.write(result.stdout or "")


def compare_pages():
    """7画面のレンダリング後 DOM を比較する（時刻部分は正規化）。"""
    if not os.path.exists(CHROME):
        print("SKIP 画面比較（Chrome が見つかりません）")
        return
    pattern = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\+09:00|\d{4}-\d{2}-\d{2} \d{2}:\d{2}|\d{2}:\d{2}:\d{2}")
    for page in PAGES:
        py_path = os.path.join(WORK, f"{page}_py.html")
        go_path = os.path.join(WORK, f"{page}_go.html")
        dump_dom(PY_PORT, page, py_path)
        dump_dom(GO_PORT, page, go_path)
        py_text = pattern.sub("<time>", open(py_path, encoding="utf-8", errors="replace").read())
        go_text = pattern.sub("<time>", open(go_path, encoding="utf-8", errors="replace").read())
        record(py_text == go_text, f"画面 {page}.html",
               "" if py_text == go_text else f"長さ {len(py_text)} vs {len(go_text)}")


def prepare():
    source = os.path.join(WORK, "fixture.db")
    subprocess.run(
        [sys.executable, "-c", "from backend.app import db; db.init_db()"],
        cwd=ROOT, env=dict(os.environ, TANOKAMI_DB=source), check=True,
    )
    now = int(time.time() * 1000)
    conn = sqlite3.connect(source)
    try:
        conn.executemany(
            "INSERT INTO readings(device_id,measured_at,received_at,soil_moisture_pct,soil_temperature_c) "
            "VALUES ('soil-node-01', ?, ?, ?, ?)",
            [(now - 60_000, now - 60_000, 30.0, None), (now - 60_000, now - 60_000, 32.0, -3.5)],
        )
        conn.commit()
        for name in ("py", "go"):
            copy = sqlite3.connect(os.path.join(WORK, f"{name}.db"))
            try:
                conn.backup(copy)
            finally:
                copy.close()
    finally:
        conn.close()


def wait_ready(base, expected_db, timeout=40):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            status, body, _ = call(base, "GET", "/api/v1/health")
            if status == 200 and json.loads(body)["db"] == expected_db:
                return True
        except Exception:
            pass
        time.sleep(0.5)
    return False


def main():
    prepare()

    fake = ThreadingHTTPServer(("127.0.0.1", FAKE_PORT), FakeLLM)
    Thread(target=fake.serve_forever, daemon=True).start()
    print(f"偽 LLM: http://127.0.0.1:{FAKE_PORT}")

    env = {k: v for k, v in os.environ.items() if not k.startswith("TANOKAMI_")}
    env["TANOKAMI_ADMIN_KEY"] = API_KEY
    env["TANOKAMI_ALLOW_BACKFILL"] = "1"

    py = subprocess.Popen(
        [sys.executable, "-m", "uvicorn", "backend.app.main:app",
         "--host", "127.0.0.1", "--port", str(PY_PORT)],
        cwd=ROOT, env=dict(env, TANOKAMI_DB=os.path.join(WORK, "py.db")),
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )
    go = subprocess.Popen(
        [os.environ.get("TANOKAMI_PARITY_BINARY", os.path.join(ROOT, "logs", "tanokami-p5.exe")),
         "-addr", f"127.0.0.1:{GO_PORT}",
         "-mockup", os.path.join(ROOT, "mockup"), "-log", "error"],
        cwd=ROOT, env=dict(env, TANOKAMI_DB=os.path.join(WORK, "go.db")),
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )

    try:
        if not wait_ready(PY, os.path.join(WORK,"py.db")) or not wait_ready(GO, os.path.join(WORK,"go.db")):
            print("サーバが起動しませんでした")
            return 1

        print()
        print(f"=== API 全ルート（{len(script())} 手順）===")
        for step in script():
            compare_step(step)

        print()
        print("=== LLM リクエスト（プロンプト・認証）===")
        compare_llm_requests()

        print()
        print("=== DB 全テーブル ===")
        compare_db()

        print()
        print("=== 画面 7 枚の DOM ===")
        compare_pages()

        print()
        if failures:
            print(f"失敗 {len(failures)} 件:")
            for label, detail in failures:
                print(f"  - {label}: {detail[:160]}")
        print()
        print("P5 統合ゲート:", "PASS" if not failures else "FAIL")
        return 0 if not failures else 1
    finally:
        py.terminate()
        go.terminate()
        fake.shutdown()


sys.exit(main())
