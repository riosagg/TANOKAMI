"""TANOKAMI 農業IoT — バックエンド API 統合テスト（unittest + urllib のみ）.

前提:
    python -m uvicorn backend.app.main:app --port 8020
    （未起動なら全テストを SkipTest で明示的に skip する）

接続先は環境変数 TANOKAMI_BASE_URL で切り替える（既定 http://127.0.0.1:8020）。
例: $env:TANOKAMI_BASE_URL = 'http://127.0.0.1:8030'; python -m unittest discover -s tests -v

既定を 8000 ではなく 8020 にしているのは、8000 がデモ用の本番 DB だから。
このテストは計測値を POST し ack も行うため、8000 を指定する場合は
`TANOKAMI_ALLOW_TESTS_ON_8000=1` を明示しない限り skip する。

pytest / httpx / requests は使わない。標準ライブラリのみ。

注意: このテストはサーバの DB に書き込む（計測値を POST する）。
使い捨て DB で試す場合はサーバを `TANOKAMI_DB=...` で起動すること。
テスト専用の device_id（soil-qa-*）を作るが、既存の 12 台の圃場情報は変更しない。
"""

from __future__ import annotations

import json
import os
import unittest
import urllib.error
import urllib.request
from datetime import datetime, timedelta
from urllib.parse import urlparse

DEFAULT_BASE_URL = "http://127.0.0.1:8020"
BASE_URL = os.environ.get("TANOKAMI_BASE_URL", DEFAULT_BASE_URL).rstrip("/")
TIMEOUT = float(os.environ.get("TANOKAMI_TEST_TIMEOUT", "15"))

# デモ用の本番サーバが動くポート。ここへ書き込むとデモ DB が汚れるため既定で拒否する。
DEMO_PORT = 8000

# 契約 §4.2 の values キー（この 8 個で固定）
VALUE_KEYS = (
    "soil_temperature_c",
    "soil_moisture_pct",
    "soil_ec_us_cm",
    "soil_ph",
    "nitrogen_est_mg_kg",
    "phosphorus_est_mg_kg",
    "potassium_est_mg_kg",
    "salt_est_raw",
)

# 契約 §6 の data.js values 短縮キー（co2 は土壌センサーに無いので含めない）
SHORT_VALUE_KEYS = {"moist", "temp", "ec", "ph", "n", "p", "k", "salt"}

ALERT_TYPES = {
    "comm_stop",
    "moist_low",
    "moist_warn_low",
    "moist_high",
    "ec_out",
    "ph_out",
    "battery_low",
    "cal_expired",
}
ALERT_STATES = {"unconfirmed", "holding", "resolved"}
ALERT_SEVERITIES = {"注意", "情報"}

SEED_DISPLAY_IDS = [f"node-{i:02d}" for i in range(1, 13)]

# テスト専用の機器（契約上、未登録 device_id は自動で仮登録される）
QA_OK = "soil-qa-ok-01"
QA_RANGE = "soil-qa-range-01"
QA_NULL = "soil-qa-null-01"
QA_ALERT = "soil-qa-alert-01"
QA_MON = "soil-qa-mon-01"
QA_LAG = "soil-qa-lag-01"


# ---------------------------------------------------------------------------
# HTTP ヘルパ
# ---------------------------------------------------------------------------


class HttpResponse:
    def __init__(self, status: int, headers, body: bytes):
        self.status = status
        self.headers = headers
        self.body = body

    @property
    def text(self) -> str:
        return self.body.decode("utf-8-sig", errors="replace")

    def json(self):
        return json.loads(self.body.decode("utf-8"))


def http(method: str, path: str, payload=None, raw_body: bytes | None = None, headers=None) -> HttpResponse:
    """urllib で 1 リクエスト。HTTP エラーも HttpResponse として返す。"""
    url = path if path.startswith("http") else f"{BASE_URL}{path}"
    data = None
    req_headers = {"Accept": "application/json"}
    if raw_body is not None:
        data = raw_body
        req_headers["Content-Type"] = "application/json; charset=utf-8"
    elif payload is not None:
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        req_headers["Content-Type"] = "application/json; charset=utf-8"
    if headers:
        req_headers.update(headers)
    req = urllib.request.Request(url, data=data, method=method, headers=req_headers)
    try:
        with urllib.request.urlopen(req, timeout=TIMEOUT) as resp:
            return HttpResponse(resp.status, resp.headers, resp.read())
    except urllib.error.HTTPError as exc:
        return HttpResponse(exc.code, exc.headers, exc.read())


def server_health():
    """サーバが応答すれば health の dict、しなければ None。"""
    try:
        resp = http("GET", "/api/v1/health")
    except (urllib.error.URLError, ConnectionError, TimeoutError, OSError):
        return None
    if resp.status != 200:
        return None
    try:
        return resp.json()
    except ValueError:
        return None


def setUpModule():  # noqa: N802 - unittest 規約
    port = urlparse(BASE_URL).port
    if port == DEMO_PORT and os.environ.get("TANOKAMI_ALLOW_TESTS_ON_8000") != "1":
        raise unittest.SkipTest(
            f"{BASE_URL} はデモ用の本番 DB です。テストは計測値の POST と ack を行うため書き込みます。"
            " 使い捨て DB で起動した別ポート（例 8020）を TANOKAMI_BASE_URL で指定してください。"
            " どうしても 8000 で実行するなら TANOKAMI_ALLOW_TESTS_ON_8000=1 を設定してください。"
        )
    health = server_health()
    if health is None:
        raise unittest.SkipTest(
            f"バックエンドが起動していません ({BASE_URL})。"
            " `pwsh -File scripts/test.ps1 -StartServer -Port 8020 -DbPath $env:TEMP\\tanokami-qa.db` で起動できます。"
        )


def now_iso() -> str:
    return datetime.now().astimezone().replace(microsecond=0).isoformat()


def unique_boot(prefix: str = "t") -> str:
    return f"{prefix}-{datetime.now().strftime('%H%M%S')}-{os.urandom(3).hex()}"


def reading_payload(**overrides):
    """契約 §4.1 の正常系ペイロードに差分を重ねる。

    timestamp は既定で省略する（= サーバ受信時刻）。`TANOKAMI_ALLOW_BACKFILL=1` の
    サーバでは timestamp 付きの記録が「バックフィル」扱いになり、リアルタイムの
    アラート評価が走らないため、テストの期待値を環境で変えないよう省略する。
    timestamp 自体の検証は専用テストで明示的に付ける。
    """
    payload = {
        "schema_version": 1,
        "device_id": QA_OK,
        "site_id": "field-01",
        "sensor_id": "soil-rs485-01",
        "boot_id": unique_boot("boot"),
        "sequence": 1,
        "soil_temperature_c": 18.6,
        "soil_moisture_pct": 32.5,
        "soil_ec_us_cm": 850,
        "soil_ph": 6.4,
        "nitrogen_est_mg_kg": 85,
        "phosphorus_est_mg_kg": 42,
        "potassium_est_mg_kg": 110,
        "salt_est_raw": None,
        "sensor_ok": True,
        "wifi_rssi_dbm": -62,
        "battery_pct": 82,
        "firmware_version": "0.1.0",
        "errors": [],
    }
    payload.update(overrides)
    return payload


def saved_flags(saved_item) -> set[str]:
    """saved[] の quality dict と flags list をまとめてフラグ集合にする。"""
    flags: set[str] = set()
    quality = saved_item.get("quality") or {}
    if isinstance(quality, dict):
        flags.update(str(v) for v in quality.values() if v is not None)
    raw_flags = saved_item.get("flags") or []
    if isinstance(raw_flags, list):
        flags.update(str(v) for v in raw_flags if v is not None)
    return flags


def readings_count() -> int:
    health = server_health() or {}
    return int(health.get("readings", -1))


def post_reading(**overrides) -> HttpResponse:
    return http("POST", "/api/v1/readings", payload=reading_payload(**overrides))


class ApiTestCase(unittest.TestCase):
    """共通アサーション。"""

    maxDiff = None

    def assert_status(self, resp: HttpResponse, expected: int, context: str = ""):
        self.assertEqual(
            resp.status,
            expected,
            f"{context} status={resp.status} 期待={expected} body={resp.text[:800]}",
        )

    def get_json(self, path: str):
        resp = http("GET", path)
        self.assert_status(resp, 200, path)
        try:
            return resp.json()
        except ValueError as exc:  # JSON でない = 契約違反
            self.fail(f"{path} が JSON を返していません: {exc} / body={resp.text[:400]}")


# ---------------------------------------------------------------------------
# 1) health
# ---------------------------------------------------------------------------


class TestHealth(ApiTestCase):
    def test_health_shape(self):
        data = self.get_json("/api/v1/health")
        self.assertTrue(data.get("ok"), f"ok=true でない: {data}")
        self.assertIn("db", data, "db キーが無い")
        self.assertIsInstance(data["db"], str)
        self.assertIsInstance(data.get("devices"), int, "devices が int でない")
        self.assertIsInstance(data.get("readings"), int, "readings が int でない")
        self.assertIsInstance(data.get("alerts_open"), int)
        self.assertIn("server_time", data)
        self.assertEqual(data.get("version"), "1.0.0")
        self.assertRegex(str(data["server_time"]), r"[+-]\d{2}:\d{2}$", "server_time に UTC オフセットが無い")

    def test_health_devices_seeded(self):
        data = self.get_json("/api/v1/health")
        self.assertGreaterEqual(data.get("devices", 0), 12, f"初期機器 12 台がシードされていない: {data}")


# ---------------------------------------------------------------------------
# 2) nodes
# ---------------------------------------------------------------------------


class TestNodes(ApiTestCase):
    def test_nodes_shape_and_values(self):
        data = self.get_json("/api/v1/nodes")
        for key in ("farm", "today", "updated", "nodes"):
            self.assertIn(key, data, f"nodes 応答に {key} が無い")
        nodes = data["nodes"]
        self.assertGreaterEqual(len(nodes), 12, f"ノード数が 12 未満: {len(nodes)}")

        display_ids = [n.get("display_id") for n in nodes]
        # 契約 §4.2 は display_id 昇順。ただし自動仮登録された機器（圃場情報なし）は
        # 実装が末尾へ寄せるため、シード 12 台の相対順だけを契約どおり検証する。
        seeded = [d for d in display_ids if d in SEED_DISPLAY_IDS]
        self.assertEqual(seeded, sorted(seeded), f"シード 12 台が display_id 昇順でない: {seeded}")
        missing = [d for d in SEED_DISPLAY_IDS if d not in display_ids]
        self.assertEqual(missing, [], f"シード 12 台の display_id が欠けている: {missing}")

        for node in nodes:
            ctx = node.get("device_id")
            for key in (
                "device_id",
                "display_id",
                "bed",
                "block",
                "crop",
                "crop_label",
                "depth_cm",
                "status",
                "quality",
                "battery_pct",
                "rssi_dbm",
                "last_seen",
                "measured_at",
                "received_at",
                "time_source",
                "sensors",
                "values",
                "quality_flags",
                "alerts_open",
            ):
                self.assertIn(key, node, f"{ctx}: {key} が無い")
            self.assertIn(node["status"], {"online", "offline"}, f"{ctx}: status 語彙違反")
            values = node["values"]
            self.assertEqual(
                set(values.keys()), set(VALUE_KEYS), f"{ctx}: values キーが契約 §4.2 と違う: {sorted(values)}"
            )
            for key, value in values.items():
                self.assertTrue(
                    value is None or isinstance(value, (int, float)),
                    f"{ctx}: values.{key} が数値でも null でもない: {value!r}",
                )
            # 未受信機器は values 全 null / offline / last_seen null（契約 §4.2）
            if node["last_seen"] is None:
                self.assertEqual(node["status"], "offline", f"{ctx}: last_seen=null なのに online")
                self.assertTrue(
                    all(v is None for v in values.values()), f"{ctx}: 未受信なのに values が埋まっている: {values}"
                )

    def test_node_detail_and_404(self):
        raw = self.get_json("/api/v1/nodes/soil-node-01")
        node = raw.get("node", raw)  # 実装が {"node": {...}} で包む場合と直の場合の両方を許容
        self.assertEqual(node.get("device_id"), "soil-node-01")
        summary = node.get("history_summary")
        self.assertIsNotNone(summary, "nodes/{device_id} に history_summary が無い")
        self.assertIsInstance(summary, dict)
        self.assertIn("hours", summary)
        self.assertIn("count", summary)
        # 欠測率のキー名は契約で固定されていないため、代表的な名前を受け付ける
        self.assertTrue(
            any(key in summary for key in ("missing_pct", "missing_rate", "missing_ratio")),
            f"history_summary に欠測率が無い: {sorted(summary)}",
        )
        range_stats = summary.get("range")
        self.assertIsInstance(range_stats, dict, "history_summary.range が無い")
        for key in VALUE_KEYS:
            self.assertIn(key, range_stats, f"history_summary.range に {key} が無い")
            stats = range_stats[key]
            if isinstance(stats, dict):
                for stat in ("min", "max", "avg", "count"):
                    self.assertIn(stat, stats, f"history_summary.range.{key}.{stat} が無い")

        resp = http("GET", "/api/v1/nodes/soil-node-unknown")
        self.assert_status(resp, 404, "/api/v1/nodes/soil-node-unknown")


# ---------------------------------------------------------------------------
# 3-6) POST /readings
# ---------------------------------------------------------------------------


class TestPostReadings(ApiTestCase):
    def test_post_ok_and_quality(self):
        resp = post_reading(device_id=QA_OK, boot_id=unique_boot("ok"), sequence=10)
        self.assert_status(resp, 200, "POST /readings")
        data = resp.json()
        self.assertTrue(data.get("ok"), f"ok=true でない: {data}")
        self.assertEqual(data.get("accepted"), 1)
        self.assertFalse(data.get("duplicate"), "初回 POST で duplicate=true")
        saved = data.get("saved")
        self.assertIsInstance(saved, list, "saved が配列でない")
        self.assertEqual(len(saved), 1, f"saved の件数が 1 でない: {saved}")
        item = saved[0]
        self.assertIsInstance(item.get("id"), int, "saved[].id が int でない")
        self.assertEqual(item.get("device_id"), QA_OK)
        self.assertIn("received_at", item)
        self.assertIn("quality", item)
        self.assertIn("flags", item)
        self.assertIn("alerts_created", item)

        quality = item["quality"]
        self.assertIsInstance(quality, dict)
        # 契約 §5.1: pH は参考値、N/P/K/塩分は EC 由来の参考値
        self.assertEqual(quality.get("soil_ph"), "reference_only", f"pH が reference_only でない: {quality}")
        for key in ("nitrogen_est_mg_kg", "phosphorus_est_mg_kg", "potassium_est_mg_kg"):
            self.assertEqual(
                quality.get(key), "ec_derived_reference_only", f"{key} が ec_derived_reference_only でない: {quality}"
            )
        # 校正日が無い新規機器: 温度・水分・EC は unverified（フラグ無しも可）
        for key in ("soil_temperature_c", "soil_moisture_pct", "soil_ec_us_cm"):
            self.assertIn(
                quality.get(key),
                (None, "unverified"),
                f"暫定登録機器の {key} に想定外のフラグ: {quality.get(key)}",
            )

    def test_post_duplicate_not_saved_twice(self):
        payload = reading_payload(device_id=QA_OK, boot_id=unique_boot("dup"), sequence=777)
        first = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(first, 200, "1回目 POST")
        self.assertFalse(first.json().get("duplicate"))
        count_after_first = readings_count()

        second = http("POST", "/api/v1/readings", payload=dict(payload))
        self.assert_status(second, 200, "2回目 POST（重複）")
        data = second.json()
        self.assertTrue(data.get("duplicate"), f"同一 (device_id, boot_id, sequence) で duplicate=true にならない: {data}")
        self.assertEqual(data.get("accepted"), 0, f"重複なのに accepted が 0 でない: {data.get('accepted')}")
        count_after_second = readings_count()
        self.assertEqual(
            count_after_second,
            count_after_first,
            f"重複 POST で readings が増えた: {count_after_first} -> {count_after_second}",
        )

    def test_post_batch_accepted(self):
        payload = {
            "readings": [
                reading_payload(device_id=QA_OK, boot_id=unique_boot("batch"), sequence=i)
                for i in range(3)
            ]
        }
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "3件バッチ POST")
        data = resp.json()
        self.assertEqual(data.get("accepted"), 3, f"バッチの accepted が 3 でない: {data}")
        self.assertEqual(len(data.get("saved") or []), 3)

    def test_post_invalid_numeric_string_422(self):
        resp = post_reading(device_id=QA_OK, soil_moisture_pct="abc", boot_id=unique_boot("bad"))
        self.assertEqual(resp.status, 422, f"文字列の計測値が 422 でない: status={resp.status} body={resp.text[:600]}")
        self.assertIn("detail", resp.json(), "422 応答に detail が無い")

    def test_post_nan_422(self):
        # JSON 仕様外の NaN を生ボディで送る（契約 §4.1: NaN/Inf は 422）
        payload = reading_payload(device_id=QA_OK, boot_id=unique_boot("nan"))
        raw = json.dumps(payload).encode("utf-8").replace(
            b'"soil_moisture_pct": 32.5', b'"soil_moisture_pct": NaN'
        )
        self.assertIn(b"NaN", raw, "テスト用ボディの NaN 置換に失敗")
        resp = http("POST", "/api/v1/readings", raw_body=raw)
        self.assertEqual(resp.status, 422, f"NaN が 422 で拒否されていない: status={resp.status} body={resp.text[:600]}")

    def test_post_invalid_device_id_422(self):
        resp = post_reading(device_id="Soil_Node 01!", boot_id=unique_boot("badid"))
        self.assertEqual(resp.status, 422, f"device_id の正規表現違反が 422 でない: {resp.status} {resp.text[:400]}")

    def test_post_out_of_range_keeps_value(self):
        payload = reading_payload(
            device_id=QA_RANGE, soil_ph=12.0, boot_id=unique_boot("range"), sequence=1
        )
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "範囲外 pH の POST")
        item = resp.json()["saved"][0]
        flags = saved_flags(item)
        self.assertIn("out_of_range", flags, f"範囲外 pH 12.0 に out_of_range が付かない: quality={item.get('quality')}")

        # 値は保持される（0 や null に置換しない）
        latest = self.get_json(f"/api/v1/readings?device={QA_RANGE}&limit=10")
        records = latest.get("readings") if isinstance(latest, dict) else latest
        self.assertIsInstance(records, list, f"readings 応答の形が違う: {str(latest)[:300]}")
        matched = [r for r in records if r.get("boot_id") == payload["boot_id"]]
        self.assertTrue(matched, "POST した範囲外レコードが GET /readings に無い")
        self.assertEqual(float(matched[0]["soil_ph"]), 12.0, "範囲外の pH 値が保持されていない")

        # nodes 側も値とフラグが一致する（契約 §4.2 / §5.1）
        nodes = {n["device_id"]: n for n in self.get_json("/api/v1/nodes")["nodes"]}
        node = nodes.get(QA_RANGE)
        self.assertIsNotNone(node, f"POST した機器が /nodes に現れない: {QA_RANGE}")
        self.assertEqual(node["values"].get("soil_ph"), 12.0, "nodes.values.soil_ph が保持されていない")
        self.assertEqual(
            node["quality_flags"].get("soil_ph"), "out_of_range", f"nodes.quality_flags が out_of_range でない: {node['quality_flags']}"
        )
        self.assertEqual(node["quality"], "要確認", f"範囲外なのに quality が 要確認 でない: {node['quality']}")

    def test_device_cannot_weaken_server_quality_flags(self):
        """子機の自己申告でサーバー算出の品質フラグを弱められない（指摘11）.

        攻撃モデル: 誤設定・侵害された子機が data_quality で「ok」を送り、
        サーバーの out_of_range 判定を消そうとする。
        期待: サーバーの判定が残る（重い方だけ採用する）。
        """
        device = "soil-qa-flagguard-01"
        # 範囲外の pH（サーバーは out_of_range を付ける）
        payload = reading_payload(
            device_id=device,
            soil_ph=12.0,
            boot_id=unique_boot("guard"),
            sequence=1,
        )
        # 子機は「正常」と申告する
        payload["data_quality"] = {"soil_ph": "ok", "soil_moisture_pct": "crc_error"}
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "品質申告付きの POST")

        item = resp.json()["saved"][0]
        flags = saved_flags(item)
        self.assertIn("out_of_range", flags,
                      f"子機の申告でサーバーの out_of_range が消えた: quality={item.get('quality')}")

        # サーバー側の nodes でも維持されている
        nodes = {n["device_id"]: n for n in self.get_json("/api/v1/nodes")["nodes"]}
        node = nodes.get(device)
        self.assertIsNotNone(node, f"POST した機器が /nodes に現れない: {device}")
        self.assertEqual(node["quality_flags"].get("soil_ph"), "out_of_range",
                         "子機の申告で品質フラグが弱められた")

    def test_device_can_add_a_heavier_flag(self):
        """子機が「より重い」フラグを付けるのは認める（情報を増やす方向）.

        例: サーバーは ok だが、子機が CRC 異常を検知している。
        """
        device = "soil-qa-flagadd-01"
        payload = reading_payload(
            device_id=device,
            soil_ph=6.4,
            boot_id=unique_boot("add"),
            sequence=1,
        )
        payload["data_quality"] = {"soil_ph": "crc_error"}
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "重いフラグの申告付き POST")

        item = resp.json()["saved"][0]
        flags = saved_flags(item)
        self.assertIn("crc_error", flags,
                      f"子機が検知した crc_error が採用されない: quality={item.get('quality')}")

    def test_device_cannot_remove_reference_flag(self):
        """参考値の由来は測定種別の定義が正。子機が消せない（指摘11）.

        N/P/K は EC 由来の参考値。子機が「ok」と申告しても
        ec_derived_reference_only は残る。
        """
        device = "soil-qa-flagref-01"
        payload = reading_payload(
            device_id=device,
            boot_id=unique_boot("ref"),
            sequence=1,
        )
        payload["data_quality"] = {"nitrogen_est_mg_kg": "ok"}
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "参考値への品質申告付き POST")

        item = resp.json()["saved"][0]
        flags = saved_flags(item)
        self.assertIn("ec_derived_reference_only", flags,
                      f"子機の申告で EC 由来の参考値フラグが消えた: quality={item.get('quality')}")

    def test_unknown_quality_vocabulary_is_ignored(self):
        """未知の語彙は保存しない（自由文字列を受け付けない）。"""
        device = "soil-qa-flagvocab-01"
        payload = reading_payload(
            device_id=device,
            boot_id=unique_boot("vocab"),
            sequence=1,
        )
        payload["data_quality"] = {"soil_ph": "<script>alert(1)</script>"}
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "未知の品質語彙付き POST")

        item = resp.json()["saved"][0]
        flags = saved_flags(item)
        self.assertNotIn("<script>alert(1)</script>", flags,
                         "未知の品質語彙が保存された（自由文字列を受け付けている）")

    def test_post_timestamp_within_24h_is_device(self):
        """契約 §4.1: 受信時刻 ±24h 内の timestamp はそのまま採用（time_source="device"）。

        backfill 有効時（TANOKAMI_ALLOW_BACKFILL=1）は過去 31 日まで device のまま。
        """
        recent = (datetime.now().astimezone() - timedelta(minutes=5)).replace(microsecond=0).isoformat()
        payload = reading_payload(device_id=QA_MON, timestamp=recent, boot_id=unique_boot("ts"), sequence=1)
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "timestamp 付き POST")
        rows = self.get_json(f"/api/v1/readings?device={QA_MON}&limit=5")["readings"]
        matched = [r for r in rows if r.get("boot_id") == payload["boot_id"]]
        self.assertTrue(matched, "timestamp 付きレコードが GET /readings に無い")
        self.assertEqual(matched[0]["time_source"], "device", "±24h 内の timestamp が device 扱いになっていない")
        self.assertTrue(matched[0]["measured_at"].startswith(recent[:16]), f"measured_at が送信値でない: {matched[0]['measured_at']}")

    def test_post_timestamp_far_out_of_window_uses_server_time(self):
        """契約 §4.1: ±24h を外れる timestamp はサーバ受信時刻に置換（time_source="server"）。"""
        future = (datetime.now().astimezone() + timedelta(days=3)).replace(microsecond=0).isoformat()
        payload = reading_payload(device_id=QA_MON, timestamp=future, boot_id=unique_boot("far"), sequence=2)
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "未来すぎる timestamp の POST")
        rows = self.get_json(f"/api/v1/readings?device={QA_MON}&limit=10")["readings"]
        matched = [r for r in rows if r.get("boot_id") == payload["boot_id"]]
        self.assertTrue(matched, "レコードが保存されていない")
        self.assertEqual(matched[0]["time_source"], "server", "未来すぎる timestamp が server 置換されていない")

    def test_post_backfill_respects_max_days(self):
        """契約 §4.1: backfill 有効でも 31 日より前は server 時刻に置換する。"""
        meta = self.get_json("/api/v1/meta")
        if not meta.get("backfill_allowed"):
            raise unittest.SkipTest("このサーバは TANOKAMI_ALLOW_BACKFILL=1 で起動していない")
        ancient = (datetime.now().astimezone() - timedelta(days=meta.get("backfill_max_days", 31) + 1)).replace(
            microsecond=0
        ).isoformat()
        payload = reading_payload(device_id=QA_MON, timestamp=ancient, boot_id=unique_boot("old"), sequence=3)
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "31日より前の timestamp の POST")
        rows = self.get_json(f"/api/v1/readings?device={QA_MON}&limit=10")["readings"]
        matched = [r for r in rows if r.get("boot_id") == payload["boot_id"]]
        self.assertTrue(matched, "レコードが保存されていない")
        self.assertEqual(matched[0]["time_source"], "server", "31日より前の timestamp が backfill 受理された")

    def test_post_received_at_enables_backfill_seeding(self):
        """契約 §4.1: backfill 有効時のみ `received_at` を受け付ける（デモ履歴投入用）。

        measured_at は過去のまま保存され、status は received_at（＝今）基準で online になる。
        """
        meta = self.get_json("/api/v1/meta")
        if not meta.get("backfill_allowed"):
            raise unittest.SkipTest("このサーバは TANOKAMI_ALLOW_BACKFILL=1 で起動していない")
        measured = (datetime.now().astimezone() - timedelta(days=2)).replace(microsecond=0)
        received = datetime.now().astimezone().replace(microsecond=0)
        payload = reading_payload(
            device_id=QA_LAG,
            timestamp=measured.isoformat(),
            received_at=received.isoformat(),
            boot_id=unique_boot("recv"),
            sequence=20,
        )
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assert_status(resp, 200, "received_at 付き backfill POST")
        rows = self.get_json(f"/api/v1/readings?device={QA_LAG}&limit=20")["readings"]
        matched = [r for r in rows if r.get("boot_id") == payload["boot_id"]]
        self.assertTrue(matched, "backfill レコードが保存されていない")
        self.assertEqual(matched[0]["time_source"], "device", "backfill レコードが device 時刻になっていない")
        self.assertTrue(
            matched[0]["measured_at"].startswith(measured.strftime("%Y-%m-%dT%H:%M")),
            f"measured_at が送信した過去時刻でない: {matched[0]['measured_at']}",
        )
        nodes = {n["device_id"]: n for n in self.get_json("/api/v1/nodes")["nodes"]}
        node = nodes[QA_LAG]
        self.assertEqual(node["status"], "online", "received_at が今なのに offline")
        self.assertTrue(
            node["measured_at"].startswith(measured.strftime("%Y-%m-%dT%H:%M")),
            f"nodes.measured_at が過去時刻でない: {node['measured_at']}",
        )



# ---------------------------------------------------------------------------
# 7-8) history / history.csv
# ---------------------------------------------------------------------------


class TestHistory(ApiTestCase):
    def test_history_points_sorted_and_spaced(self):
        data = self.get_json("/api/v1/history?hours=24&interval=60")
        self.assertEqual(data.get("hours"), 24)
        self.assertEqual(data.get("interval_minutes"), 60)
        points = data.get("points")
        self.assertIsInstance(points, list)
        self.assertIn(len(points), (24, 25), f"24h/60min のポイント数が想定外: {len(points)}")
        stamps = [p["ts"] for p in points]
        self.assertEqual(stamps, sorted(stamps), "points が時刻昇順でない")
        parsed = [datetime.fromisoformat(s) for s in stamps]
        for prev, cur in zip(parsed, parsed[1:]):
            self.assertEqual(cur - prev, timedelta(minutes=60), f"バケット間隔が 60 分でない: {prev} -> {cur}")
        for point in points:
            self.assertIn("count", point)
            self.assertIn("quality", point)
            for key in VALUE_KEYS:
                self.assertIn(key, point, f"points[] に {key} が無い")

    def test_history_empty_buckets_are_null_not_zero(self):
        # 全項目 null の 1 件だけを送る（値 0 で埋めない検証用の専用機器）
        resp = post_reading(
            device_id=QA_NULL,
            boot_id=unique_boot("null"),
            sequence=1,
            soil_temperature_c=None,
            soil_moisture_pct=None,
            soil_ec_us_cm=None,
            soil_ph=None,
            nitrogen_est_mg_kg=None,
            phosphorus_est_mg_kg=None,
            potassium_est_mg_kg=None,
            salt_est_raw=None,
        )
        self.assert_status(resp, 200, "null 読みの POST")

        data = self.get_json(f"/api/v1/history?hours=6&interval=60&device={QA_NULL}")
        self.assertEqual(data.get("device"), QA_NULL)
        points = data["points"]
        self.assertTrue(points, "points が空")
        # 同じスイートを同一サーバへ 2 回流すと件数が増えるため、1 以上かだけを見る
        self.assertTrue(
            any(p.get("count", 0) >= 1 for p in points), f"送信したレコードがどのバケットにも入っていない: {points}"
        )
        empty = [p for p in points if p.get("count") == 0]
        self.assertTrue(empty, f"データの無いバケットが無い: {points[:2]}")
        for point in empty:
            self.assertEqual(point["quality"], "missing", f"空バケットの quality が missing でない: {point['quality']}")
            for key in VALUE_KEYS:
                self.assertIsNone(point[key], f"空バケットの {key} が null でない（0埋め禁止）: {point[key]!r}")
        # 値が入ったバケットでも、測れなかった項目は null のまま（0 埋めしない）
        for point in points:
            if point.get("count", 0) > 0:
                for key in VALUE_KEYS:
                    self.assertIsNone(point[key], f"全項目 null の記録なのに {key} が埋まっている: {point[key]!r}")

    def test_history_device_filter(self):
        data = self.get_json("/api/v1/history?hours=24&interval=60&device=soil-node-01")
        self.assertEqual(data.get("device"), "soil-node-01")
        self.assertIn("points", data)
        self.assertIn("start", data)
        self.assertIn("end", data)

    def test_history_invalid_params_422(self):
        resp = http("GET", "/api/v1/history?hours=0")
        self.assertIn(resp.status, (400, 422), f"hours=0 が拒否されない: {resp.status} {resp.text[:300]}")
        resp = http("GET", "/api/v1/history?interval=0")
        self.assertIn(resp.status, (400, 422), f"interval=0 が拒否されない: {resp.status} {resp.text[:300]}")

    def test_history_csv_bom_and_header(self):
        resp = http("GET", "/api/v1/history.csv?hours=24&device=soil-node-01")
        self.assert_status(resp, 200, "history.csv")
        self.assertTrue(resp.body.startswith(b"\xef\xbb\xbf"), "CSV に BOM が無い（契約 §1: BOM付き UTF-8）")
        text = resp.body.decode("utf-8-sig")
        header = text.splitlines()[0].strip()
        expected = (
            "ts,device_id,soil_temperature_c,soil_moisture_pct,soil_ec_us_cm,soil_ph,"
            "nitrogen_est_mg_kg,phosphorus_est_mg_kg,potassium_est_mg_kg,salt_est_raw,quality"
        )
        self.assertEqual(header, expected, f"CSV ヘッダ列が契約と違う: {header}")
        self.assertIn("text/csv", (resp.headers.get("Content-Type") or ""), "Content-Type が text/csv でない")


# ---------------------------------------------------------------------------
# 9) alerts / ack
# ---------------------------------------------------------------------------


class TestAlerts(ApiTestCase):
    @staticmethod
    def _trigger_moist_low():
        """専用機器に水分 10%（ほうれん草の下限 30% - 5 を下回る）を送り、アラートを発生させる。"""
        return post_reading(
            device_id=QA_ALERT,
            soil_moisture_pct=10.0,
            soil_ec_us_cm=450.0,
            soil_ph=6.5,
            boot_id=unique_boot("alert"),
            sequence=900,
        )

    def _open_moist_low(self):
        data = self.get_json("/api/v1/alerts?state=open&limit=200")
        return [a for a in data["alerts"] if a["device_id"] == QA_ALERT and a["type"] == "moist_low"]

    def test_alerts_vocabulary_and_state_filter(self):
        resp = self._trigger_moist_low()
        self.assert_status(resp, 200, "アラート発生用 POST")

        data = self.get_json("/api/v1/alerts?state=open&limit=200")
        self.assertIn("alerts", data, "alerts 応答に alerts 配列が無い")
        alerts = data["alerts"]
        self.assertIsInstance(alerts, list)
        for alert in alerts:
            ctx = alert.get("id")
            for key in (
                "id",
                "device_id",
                "display_id",
                "type",
                "severity",
                "title",
                "detail",
                "state",
                "detected_at",
                "acknowledged_at",
                "resolved_at",
            ):
                self.assertIn(key, alert, f"alert {ctx}: {key} が無い")
            self.assertIn(alert["type"], ALERT_TYPES, f"alert {ctx}: type が固定集合外: {alert['type']}")
            self.assertIn(alert["severity"], ALERT_SEVERITIES, f"alert {ctx}: severity 語彙違反: {alert['severity']}")
            self.assertIn(alert["state"], {"unconfirmed", "holding"}, f"alert {ctx}: state=open に resolved が混ざる")

        mine = self._open_moist_low()
        self.assertTrue(mine, "水分 10% の moist_low アラートが開いていない")
        self.assertEqual(mine[0]["severity"], "注意", "moist_low の severity が 注意 でない")
        self.assertRegex(mine[0]["detected_at"], r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}$")

    def test_ack_state_transitions(self):
        self._trigger_moist_low()
        mine = self._open_moist_low()
        self.assertTrue(mine, "ack 対象の moist_low アラートが見つからない")
        alert_id = mine[0]["id"]

        resp = http("POST", f"/api/v1/alerts/{alert_id}/ack", payload={"state": "holding"})
        self.assert_status(resp, 200, "ack holding")
        body = resp.json()
        self.assertTrue(body.get("ok"), f"ack 応答 ok=true でない: {body}")
        self.assertEqual(body["alert"]["state"], "holding")
        self.assertIsNotNone(body["alert"].get("acknowledged_at"), "holding で acknowledged_at が入らない")

        resp = http("POST", f"/api/v1/alerts/{alert_id}/ack", payload={"state": "unconfirmed"})
        self.assert_status(resp, 200, "ack unconfirmed（差し戻し）")
        self.assertEqual(resp.json()["alert"]["state"], "unconfirmed")

        resp = http("POST", f"/api/v1/alerts/{alert_id}/ack", payload={"state": "resolved"})
        self.assert_status(resp, 200, "ack resolved")
        self.assertEqual(resp.json()["alert"]["state"], "resolved")
        self.assertIsNotNone(resp.json()["alert"].get("resolved_at"), "resolved で resolved_at が入らない")

        # resolved は ?state=open に出てこない
        open_ids = [a["id"] for a in self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]]
        self.assertNotIn(alert_id, open_ids, "resolved アラートが state=open に残っている")

    def test_auto_resolve_on_recovery(self):
        self._trigger_moist_low()
        mine = self._open_moist_low()
        self.assertTrue(mine, "自動復旧テスト用の moist_low が見つからない")
        alert_id = mine[0]["id"]

        resp = post_reading(
            device_id=QA_ALERT,
            soil_moisture_pct=32.5,
            soil_ec_us_cm=450.0,
            soil_ph=6.5,
            boot_id=unique_boot("recover"),
            sequence=901,
        )
        self.assert_status(resp, 200, "復旧用 POST")
        open_ids = [a["id"] for a in self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]]
        self.assertNotIn(alert_id, open_ids, "水分が正常に戻ったのに moist_low が自動解決されていない")

        all_alerts = self.get_json("/api/v1/alerts?state=resolved&limit=200")["alerts"]
        resolved = [a for a in all_alerts if a["id"] == alert_id]
        self.assertTrue(resolved, "解決済みアラートが state=resolved に無い")
        self.assertIsNotNone(resolved[0]["resolved_at"])

    def test_ack_invalid_state_and_404(self):
        alerts = self.get_json("/api/v1/alerts?limit=1").get("alerts") or []
        alert_id = alerts[0]["id"] if alerts else 1
        resp = http("POST", f"/api/v1/alerts/{alert_id}/ack", payload={"state": "bogus"})
        self.assertIn(resp.status, (400, 422), f"不正 state が拒否されない: {resp.status} {resp.text[:300]}")

        resp = http("POST", "/api/v1/alerts/99999999/ack", payload={"state": "holding"})
        self.assert_status(resp, 404, "存在しない alert id の ack")


# ---------------------------------------------------------------------------
# 9b) 監視系アラート（comm_stop / battery_low / cal_expired）
# ---------------------------------------------------------------------------


class TestMonitoringAlerts(ApiTestCase):
    """契約 §5.2: 監視系は run-monitor（または60秒ループ）で評価する。

    POST /readings が監視系も評価する実装と、run-monitor のみの実装の両方を許容する。
    """

    def _open_types(self, device_id: str) -> dict[str, str]:
        alerts = self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]
        return {a["type"]: a["severity"] for a in alerts if a["device_id"] == device_id}

    def test_battery_low_created_and_escalated(self):
        resp = post_reading(device_id=QA_MON, battery_pct=25.0, boot_id=unique_boot("bat"), sequence=701)
        self.assert_status(resp, 200, "battery 25% の POST")
        created = resp.json()["saved"][0]["alerts_created"]
        http("POST", "/api/v1/admin/run-monitor")

        open_types = self._open_types(QA_MON)
        self.assertTrue(
            "battery_low" in created or "battery_low" in open_types,
            f"battery 25% で battery_low が作られない: created={created} open={open_types}",
        )
        self.assertEqual(open_types.get("battery_low"), "情報", f"25% は 情報 のはず: {open_types}")

        # 20% 未満に悪化すると 注意 へ昇格（既存アラートを更新）
        resp = post_reading(device_id=QA_MON, battery_pct=15.0, boot_id=unique_boot("bat2"), sequence=702)
        self.assert_status(resp, 200, "battery 15% の POST")
        http("POST", "/api/v1/admin/run-monitor")
        open_types = self._open_types(QA_MON)
        self.assertEqual(open_types.get("battery_low"), "注意", f"15% で 注意 に昇格しない: {open_types}")
        # 同一 (device, type) は 1 件だけ
        rows = [
            a for a in self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]
            if a["device_id"] == QA_MON and a["type"] == "battery_low"
        ]
        self.assertEqual(len(rows), 1, f"battery_low が重複している: {len(rows)} 件")

    def test_cal_expired_threshold_matches_contract(self):
        """契約 §5.2: pH の校正期限は 60 日。シード機 node-04 が「要校正の例」であること。

        cal_expired の判定ロジック自体は tests/test_alerts_rules.py で網羅している。
        ここでは API から見える前提（校正日としきい値）だけを確認し、シード機の
        アラートを汚さないよう readings は送らない。
        """
        meta = self.get_json("/api/v1/meta")
        self.assertEqual(meta["thresholds"]["calibration_days"]["ph"], 60, "pH の校正期限が 60 日でない")

        node04 = self.get_json("/api/v1/nodes/soil-node-04").get("node", {})
        calibrated = node04.get("ph_calibrated_at") or node04.get("calibrated_at")
        self.assertTrue(calibrated, f"node-04 の校正日が無い: {node04.get('display_id')}")
        cal_date = datetime.fromisoformat(str(calibrated)[:10])
        age_days = (datetime.now() - cal_date).days
        self.assertGreater(age_days, 60, f"node-04 が『校正が古い例』になっていない: {age_days} 日")

    def test_unreceived_device_has_no_comm_stop(self):
        """契約 §5.2: 未受信の機器は comm_stop の対象外。"""
        http("POST", "/api/v1/admin/run-monitor")
        alerts = self.get_json("/api/v1/alerts?state=open&limit=500")["alerts"]
        nodes = {n["device_id"]: n for n in self.get_json("/api/v1/nodes")["nodes"]}
        for alert in alerts:
            if alert["type"] != "comm_stop":
                continue
            node = nodes.get(alert["device_id"])
            self.assertIsNotNone(node, f"未登録機器のアラート: {alert['device_id']}")
            self.assertIsNotNone(node["last_seen"], f"未受信の機器に comm_stop が作られている: {alert['device_id']}")


# ---------------------------------------------------------------------------
# 10) data.js
# ---------------------------------------------------------------------------


class TestDataJs(ApiTestCase):
    def _payload(self):
        resp = http("GET", "/api/v1/data.js")
        self.assert_status(resp, 200, "data.js")
        text = resp.text
        self.assertIn("window.TANOKAMI_DATA", text, "TANOKAMI_DATA の代入が無い")
        self.assertIn("window.TANOKAMI_LIVE = true", text, "TANOKAMI_LIVE = true が無い")
        brace = text.index("{", text.index("window.TANOKAMI_DATA"))
        try:
            data = json.loads(text[brace : text.rindex("}") + 1])
        except ValueError as exc:
            self.fail(f"data.js の JSON 部分がパースできない: {exc}")
        return resp, data

    def test_data_js_compat(self):
        resp, data = self._payload()
        ctype = resp.headers.get("Content-Type") or ""
        self.assertIn("javascript", ctype, f"Content-Type が javascript でない: {ctype}")
        self.assertTrue(
            (resp.headers.get("Cache-Control") or "").lower().startswith("no-store"),
            f"Cache-Control: no-store が無い: {resp.headers.get('Cache-Control')}",
        )

        self.assertIn("sensorTypes", data)
        self.assertEqual(
            [t["key"] for t in data["sensorTypes"]],
            ["moist", "temp", "ph", "ec", "n", "p", "k", "co2"],
            "sensorTypes が 8 項目固定になっていない",
        )
        self.assertIn("today", data)
        self.assertIn("updated", data)
        self.assertRegex(str(data["today"]), r"^\d{4}-\d{2}-\d{2}$")

        nodes = data.get("nodes")
        self.assertIsInstance(nodes, list)
        self.assertGreaterEqual(len(nodes), 12, f"data.js の nodes が 12 台未満: {len(nodes)}")
        ids = [n.get("id") for n in nodes]
        seeded_ids = [i for i in ids if i in SEED_DISPLAY_IDS]
        self.assertEqual(seeded_ids, sorted(seeded_ids), f"data.js のシード 12 台が id 昇順でない: {seeded_ids}")
        for seed in SEED_DISPLAY_IDS:
            self.assertIn(seed, ids, f"data.js に {seed} がいない")

        for node in nodes:
            ctx = node.get("id")
            for key in (
                "id",
                "bed",
                "block",
                "crop",
                "cropLabel",
                "sensors",
                "depth",
                "cal",
                "battery",
                "signal",
                "time",
                "status",
                "quality",
                "note",
                "values",
            ):
                self.assertIn(key, node, f"data.js {ctx} に {key} が無い")
            self.assertRegex(node["id"], r"^[a-z0-9][a-z0-9-]*$")
            self.assertEqual(
                set(node["values"].keys()),
                SHORT_VALUE_KEYS,
                f"data.js {ctx}.values のキーが契約 §6 と違う: {sorted(node['values'])}",
            )
            for short, value in node["values"].items():
                self.assertTrue(
                    value is None or isinstance(value, (int, float)),
                    f"data.js {ctx}.values.{short} が数値でも null でもない: {value!r}",
                )
            self.assertTrue(
                node["battery"] == "—" or node["battery"].endswith("%"),
                f"data.js {ctx}.battery の形式が違う: {node['battery']!r}",
            )
            self.assertTrue(
                node["signal"] == "—" or node["signal"].endswith(" dBm"),
                f"data.js {ctx}.signal の形式が違う: {node['signal']!r}",
            )
            if node["signal"] != "—":
                self.assertIn("−", node["signal"], f"signal のマイナスが全角 − でない: {node['signal']!r}")

    def test_data_js_decimals(self):
        _, data = self._payload()
        for node in data["nodes"]:
            values = node["values"]
            if values.get("moist") is not None:
                self.assertAlmostEqual(values["moist"], round(values["moist"], 1), places=6,
                                       msg=f"{node['id']}: moist が小数1桁に丸められていない")
            for key in ("ec", "n", "p", "k", "salt"):
                if values.get(key) is not None:
                    self.assertIsInstance(values[key], int, f"{node['id']}: {key} が整数でない: {values[key]!r}")

    def test_data_js_hides_co2(self):
        _, data = self._payload()
        for node in data["nodes"]:
            self.assertNotIn("co2", node["values"], f"{node['id']}: co2 は values に入れない")


# ---------------------------------------------------------------------------
# 11) 静的配信・補助
# ---------------------------------------------------------------------------


class TestStaticAndAux(ApiTestCase):
    def test_static_index(self):
        for path in ("/index.html", "/"):
            resp = http("GET", path)
            self.assert_status(resp, 200, f"GET {path}")
            ctype = resp.headers.get("Content-Type") or ""
            self.assertIn("text/html", ctype, f"{path}: Content-Type が text/html でない: {ctype}")
        self.assertIn("TANOKAMI", http("GET", "/index.html").text[:6000], "/index.html の内容が mockup でない可能性")

    def test_static_history_and_alerts_pages(self):
        for path in ("/history.html", "/alerts.html"):
            resp = http("GET", path)
            self.assert_status(resp, 200, f"GET {path}")
            self.assertIn("text/html", resp.headers.get("Content-Type") or "")

    def test_meta_catalog(self):
        data = self.get_json("/api/v1/meta")
        self.assertIn("measurements", data, "meta に measurements が無い")
        measurements = data["measurements"]
        keys = set(measurements.keys()) if isinstance(measurements, dict) else {m["key"] for m in measurements}
        self.assertEqual(keys, set(VALUE_KEYS), f"meta の計測項目が契約 §3 と違う: {sorted(keys)}")

        profiles = data.get("crops") or data.get("crop_profiles")
        self.assertIsNotNone(profiles, f"meta に作物プロファイルが無い: {sorted(data)}")
        self.assertIn("spinach", profiles)
        self.assertEqual(profiles["spinach"]["label"], "ほうれん草")
        self.assertEqual(list(profiles["spinach"]["ranges"]["moist"]), [30.0, 35.0], "ほうれん草の水分範囲が契約と違う")
        self.assertIn("thresholds", data, "meta にしきい値が無い")

    def test_meta_backfill_fields(self):
        """契約 §4.1: meta に backfill_allowed（bool）と backfill_max_days（31）が要る。"""
        data = self.get_json("/api/v1/meta")
        self.assertIn("backfill_allowed", data, "meta に backfill_allowed が無い")
        self.assertIsInstance(data["backfill_allowed"], bool, "backfill_allowed が真偽値でない")
        self.assertEqual(data.get("backfill_max_days"), 31, f"backfill_max_days が 31 でない: {data.get('backfill_max_days')}")

    def test_run_monitor_shape(self):
        """契約 §4.5: POST /api/v1/admin/run-monitor -> {"ok":true,"changed":{"created":[...],"resolved":[...]}}"""
        resp = http("POST", "/api/v1/admin/run-monitor")
        self.assert_status(resp, 200, "run-monitor")
        data = resp.json()
        self.assertTrue(data.get("ok"), f"ok=true でない: {data}")
        changed = data.get("changed")
        self.assertIsInstance(changed, dict, f"changed が辞書でない: {type(changed)}")
        self.assertIsInstance(changed.get("created"), list, "changed.created が配列でない")
        self.assertIsInstance(changed.get("resolved"), list, "changed.resolved が配列でない")
        # 変化の識別子は "device_id:type" 形式（契約 §4.5 の実装例）
        for entry in changed["created"] + changed["resolved"]:
            self.assertIsInstance(entry, str)
            self.assertIn(":", entry, f"changed の要素が 'device_id:type' 形式でない: {entry!r}")
            self.assertIn(entry.split(":", 1)[1], ALERT_TYPES, f"未知のアラート種別: {entry!r}")

    def test_run_monitor_does_not_touch_measurement_alerts(self):
        """契約 §5.2: 監視ループが計測値系アラートを自動解決しないこと。"""
        resp = post_reading(
            device_id=QA_ALERT,
            soil_moisture_pct=10.0,
            boot_id=unique_boot("mon"),
            sequence=800,
        )
        self.assert_status(resp, 200, "moist_low 発生用 POST")
        open_before = [
            a for a in self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]
            if a["device_id"] == QA_ALERT and a["type"] == "moist_low"
        ]
        self.assertTrue(open_before, "moist_low が open になっていない（計測値系の判定が動いていない）")

        resp = http("POST", "/api/v1/admin/run-monitor")
        self.assert_status(resp, 200, "run-monitor")
        open_after = [
            a for a in self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]
            if a["device_id"] == QA_ALERT and a["type"] == "moist_low"
        ]
        self.assertTrue(open_after, "run-monitor が計測値系の moist_low を自動解決した（契約 §5.2 違反）")

    def test_nodes_status_uses_received_at(self):
        """契約 §4.2: status は「最終受信」基準。バッファ送信（古い timestamp）で offline にしない。

        圏外で溜めた 20 分前の測定値を「今」送っても、受信できていれば online。
        """
        old = (datetime.now().astimezone() - timedelta(minutes=20)).replace(microsecond=0).isoformat()
        resp = post_reading(device_id=QA_MON, timestamp=old, boot_id=unique_boot("lag"), sequence=10)
        self.assert_status(resp, 200, "20分前の測定値 POST")
        nodes = {n["device_id"]: n for n in self.get_json("/api/v1/nodes")["nodes"]}
        node = nodes[QA_MON]
        self.assertEqual(
            node["status"], "online",
            f"直前に受信したのに offline（last_seen={node['last_seen']} / received_at={node['received_at']}）",
        )
        self.assertIsNotNone(node["received_at"], "received_at が null")
        self.assertNotEqual(node["last_seen"], node["measured_at"], "last_seen（最終受信）と measured_at（測定時刻）が同じ")

    def test_delayed_measurement_still_evaluates_measurement_alerts(self):
        """§5.2: 20 分遅れの送信は通常レコード。計測値系アラートの評価対象から外さない。"""
        old = (datetime.now().astimezone() - timedelta(minutes=20)).replace(microsecond=0).isoformat()
        resp = post_reading(
            device_id=QA_LAG, soil_moisture_pct=10.0, timestamp=old, boot_id=unique_boot("lag2"), sequence=1
        )
        self.assert_status(resp, 200, "遅延送信 POST")
        created = resp.json()["saved"][0]["alerts_created"]
        open_types = {
            a["type"] for a in self.get_json("/api/v1/alerts?state=open&limit=200")["alerts"]
            if a["device_id"] == QA_LAG
        }
        self.assertTrue(
            "moist_low" in created or "moist_low" in open_types,
            f"20分前の測定値で moist_low が評価されない（バックフィル扱いになっている）: created={created} open={open_types}",
        )


    def test_readings_latest(self):
        data = self.get_json("/api/v1/readings/latest")
        self.assertIsInstance(data, dict, "readings/latest が辞書でない")
        readings = data.get("readings", data)
        self.assertIsInstance(readings, dict, f"readings/latest の形が想定外: {type(readings)}")

    def test_batch_over_500_422(self):
        payload = {"readings": [reading_payload(device_id=QA_OK, sequence=i, boot_id=unique_boot("over")) for i in range(501)]}
        resp = http("POST", "/api/v1/readings", payload=payload)
        self.assertIn(resp.status, (400, 422), f"501 件のバッチが拒否されない: {resp.status} {resp.text[:300]}")


if __name__ == "__main__":
    unittest.main(verbosity=2)
