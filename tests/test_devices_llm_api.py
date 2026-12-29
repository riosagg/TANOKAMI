"""子機・センサー構成／校正／LLM 系 API の統合テスト（契約 §4.6 / §4.7）.

既存の ``tests/test_api.py`` は計測値・履歴・アラートを担当し、
このファイルは Lead が後から追加した次の API を担当する:

  - /api/v1/devices            子機の登録・更新・論理削除
  - /api/v1/devices/{id}/sensors  搭載センサーの追加・変更・取り外し
  - /api/v1/sensor-types       種別カタログ（既定の農業用測定項目と独自種別）
  - /api/v1/calibrations       校正の記録（追記のみ）と CSV
  - /api/v1/llm/*              LLM 設定・接続テスト・資料取り込み・RAG 回答

サーバは使い捨て DB で起動したもの（既定 8020）を対象にする。
LM Studio を使うテストは、接続できない環境では skip する。
"""

from __future__ import annotations

import json
import os
import unittest
import urllib.error
import urllib.request
from datetime import datetime
from urllib.parse import urlparse

DEFAULT_BASE_URL = "http://127.0.0.1:8020"
DEMO_PORT = 8000
BASE_URL = os.environ.get("TANOKAMI_BASE_URL", DEFAULT_BASE_URL).rstrip("/")
TIMEOUT = 30
# RAG（埋め込み＋生成）は 30 秒を超えることがある。実測 17 秒（LM Studio・27B・思考なし）。
RAG_TIMEOUT = 120

# テスト専用の device_id（圃場の 12 台とは別。未登録 ID は POST /devices で明示登録する）
DEV_A = "soil-qa-dev-01"
DEV_B = "soil-qa-dev-02"
DEV_TYPES = "soil-qa-dev-types"
QA_TYPE = "qa-custom-01"

SEED_DISPLAY_IDS = [f"node-{i:02d}" for i in range(1, 13)]
BUILTIN_TYPE_KEYS = {"moist", "temp", "ph", "ec", "n", "p", "k", "co2"}
CALIBRATION_CSV_HEADER = (
    "device_id,display_id,performed_at,types,performed_by,note,recorded_at"
)


def http(method: str, path: str, payload=None, timeout: int = TIMEOUT, extra_headers=None) -> "HttpResponse":
    url = path if path.startswith("http") else f"{BASE_URL}{path}"
    data = None
    headers = {"Accept": "application/json"}
    if payload is not None:
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json; charset=utf-8"
    headers.update(extra_headers or {})
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return HttpResponse(resp.status, resp.headers, resp.read())
    except urllib.error.HTTPError as exc:
        return HttpResponse(exc.code, exc.headers, exc.read())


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


def server_health():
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
            f"{BASE_URL} はデモ用の本番 DB です。テストは子機や設定を書き込みます。"
            " 使い捨て DB で起動した別ポート（例 8020）を TANOKAMI_BASE_URL で指定してください。"
        )
    if server_health() is None:
        raise unittest.SkipTest(
            f"バックエンドが起動していません ({BASE_URL})。"
            " `pwsh -File scripts/test.ps1 -StartServer -Port 8020 -Db <scratch>` で起動できます。"
        )


def lmstudio_available() -> bool:
    """LM Studio が見える環境か。見えない環境では LLM 疎通テストを skip する。"""
    try:
        with urllib.request.urlopen("http://127.0.0.1:1234/v1/models", timeout=3) as res:
            return res.status == 200
    except Exception:  # noqa: BLE001 - 接続不可は skip 対象
        return False


def unique_suffix() -> str:
    return datetime.now().strftime("%H%M%S") + "-" + os.urandom(2).hex()


def unique_boot_id(prefix: str = "t") -> str:
    """重複判定に使う boot_id。テストごとに一意にする。"""
    return f"{prefix}-{unique_suffix()}"


class ApiTestCase(unittest.TestCase):
    maxDiff = None

    def assert_status(self, resp: HttpResponse, expected: int, context: str = ""):
        self.assertEqual(
            resp.status,
            expected,
            f"{context} status={resp.status} 期待={expected} body={resp.text[:800]}",
        )

    def assert_error_detail(self, resp: HttpResponse, needle: str, context: str = ""):
        """422/409 の detail にキーワードが含まれること。

        実装は detail を「文字列」で返す場合と「文字列の配列」で返す場合があるため
        どちらも受け付ける（契約上 detail の形は固定していない）。
        """
        body = resp.text
        self.assertIn(needle, body, f"{context} detail に「{needle}」が無い: {body[:400]}")

    def get_json(self, path: str):
        resp = http("GET", path)
        self.assert_status(resp, 200, path)
        try:
            return resp.json()
        except ValueError as exc:
            self.fail(f"{path} が JSON を返していない: {exc} / body={resp.text[:400]}")

    def cleanup_device(self, display_id: str):
        """テストで作った子機を後始末する（失敗してもテスト結果を壊さない）。"""
        try:
            http("DELETE", f"/api/v1/devices/{display_id}")
        except Exception:  # noqa: BLE001
            pass


# ---------------------------------------------------------------------------
# 1) 子機の登録・更新・削除
# ---------------------------------------------------------------------------


class TestDevices(ApiTestCase):
    def test_list_devices_shape(self):
        data = self.get_json("/api/v1/devices")
        self.assertIn("devices", data, "/devices に devices が無い")
        devices = data["devices"]
        self.assertGreaterEqual(len(devices), 12, f"シード 12 台に満たない: {len(devices)}")
        first = devices[0]
        for key in (
            "device_id", "display_id", "bed", "crop", "crop_label", "status",
            "values", "sensors", "calibrations", "registered_at",
        ):
            self.assertIn(key, first, f"/devices の要素に {key} が無い: {sorted(first)}")
        display_ids = [d["display_id"] for d in devices]
        for seed in SEED_DISPLAY_IDS:
            self.assertIn(seed, display_ids, f"シード {seed} が /devices に無い")

    def test_create_device_with_initial_sensors(self):
        self.cleanup_device(DEV_A)
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": DEV_A,
            "bed": "QA-1",
            "crop": "spinach",
            "depth_cm": 10,
            "calibrated_at": "2026-01-15",
            "note": "統合テストで作成",
            "sensors": ["moist", "temp"],
        })
        self.assert_status(resp, 200, "子機の登録")
        body = resp.json()
        self.assertTrue(body.get("ok"), f"ok=true でない: {body}")
        node = body["node"]
        self.assertEqual(node["display_id"], DEV_A.replace("soil-", ""))
        self.assertEqual(node["bed"], "QA-1")
        self.assertEqual(node["crop"], "spinach")
        self.assertEqual(node["crop_label"], "ほうれん草")
        self.assertEqual([s["type"] for s in node["sensors"]], ["moist", "temp"], "初期搭載センサーが反映されていない")
        self.assertFalse(node["status"] == "online" and node["last_seen"], "未受信なのに online/受信時刻あり")

        detail = self.get_json(f"/api/v1/nodes/{DEV_A}")["node"]
        self.assertEqual(detail["bed"], "QA-1", "/nodes/{id} に登録内容が反映されていない")
        self.cleanup_device(DEV_A)

    def test_create_device_rejects_duplicate(self):
        resp = http("POST", "/api/v1/devices", payload={"display_id": "node-01", "bed": "X", "sensors": ["moist"]})
        self.assert_status(resp, 422, "重複 device_id")
        self.assert_error_detail(resp, "既に登録", "重複 device_id")

    def test_create_device_validation(self):
        # bed 必須
        resp = http("POST", "/api/v1/devices", payload={"display_id": "soil-qa-nobed-01", "sensors": ["moist"]})
        self.assert_status(resp, 422, "bed 未指定")
        self.assert_error_detail(resp, "bed", "bed 未指定")

        # sensors 必須（空配列）
        resp = http("POST", "/api/v1/devices", payload={"display_id": "soil-qa-nosensor-01", "bed": "QA-2", "sensors": []})
        self.assert_status(resp, 422, "sensors 空")
        self.assert_error_detail(resp, "sensors", "sensors 空")

        # 未登録の種別
        resp = http("POST", "/api/v1/devices", payload={"display_id": "soil-qa-badtype-01", "bed": "QA-2", "sensors": ["nosuch"]})
        self.assert_status(resp, 422, "未知の種別")
        self.assert_error_detail(resp, "未登録の種別", "未知の種別")

        # device_id の形式
        resp = http("POST", "/api/v1/devices", payload={"display_id": "BAD ID!", "bed": "QA-2", "sensors": ["moist"]})
        self.assert_status(resp, 422, "不正な device_id")
        self.assert_error_detail(resp, "device_id", "不正な device_id")

        # 未来の校正日
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": "soil-qa-future-01", "bed": "QA-2", "calibrated_at": "2099-12-31", "sensors": ["moist"],
        })
        self.assert_status(resp, 422, "未来の校正日")

    def test_patch_device(self):
        self.cleanup_device(DEV_A)
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": DEV_A, "bed": "QA-3", "crop": "spinach", "sensors": ["moist"],
        })
        self.assert_status(resp, 200, "PATCH 用の子機作成")

        resp = http("PATCH", f"/api/v1/devices/{DEV_A}", payload={
            "bed": "QA-4", "crop": "komatsuna", "depth_cm": 18, "note": "更新テスト", "interval_minutes": 10,
        })
        self.assert_status(resp, 200, "子機の更新")
        node = resp.json()["node"]
        self.assertEqual(node["bed"], "QA-4")
        self.assertEqual(node["crop"], "komatsuna")
        self.assertEqual(node["crop_label"], "小松菜")
        self.assertEqual(node["depth_cm"], 18)
        self.assertEqual(node["interval_minutes"], 10)
        self.assertEqual(node["note"], "更新テスト")

        # 不正値
        resp = http("PATCH", f"/api/v1/devices/{DEV_A}", payload={"crop": "nosuch-crop"})
        self.assert_status(resp, 422, "未知の作物")
        resp = http("PATCH", f"/api/v1/devices/{DEV_A}", payload={"interval_minutes": 0})
        self.assert_status(resp, 422, "更新間隔 0")
        resp = http("PATCH", f"/api/v1/devices/{DEV_A}", payload={"depth_cm": 999})
        self.assert_status(resp, 422, "深さ 999")
        self.cleanup_device(DEV_A)

    def test_patch_and_delete_unknown_device_404(self):
        resp = http("PATCH", "/api/v1/devices/soil-qa-nosuch-01", payload={"bed": "X"})
        self.assert_status(resp, 404, "存在しない子機の PATCH")
        resp = http("DELETE", "/api/v1/devices/soil-qa-nosuch-01")
        self.assert_status(resp, 404, "存在しない子機の DELETE")

    def test_delete_is_soft_and_keeps_calibration_history(self):
        self.cleanup_device(DEV_B)
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": DEV_B, "bed": "QA-5", "sensors": ["moist", "ph"],
        })
        self.assert_status(resp, 200, "削除テスト用の子機作成")

        resp = http("POST", f"/api/v1/devices/{DEV_B}/calibrations", payload={
            "performed_at": "2026-02-01", "types": ["ph"], "performed_by": "テスト",
        })
        self.assert_status(resp, 200, "校正の記録")

        resp = http("DELETE", f"/api/v1/devices/{DEV_B}")
        self.assert_status(resp, 200, "子機の論理削除")
        body = resp.json()
        self.assertTrue(body.get("ok"))
        self.assertFalse(body.get("active"), "論理削除なのに active=true")

        # 一覧・詳細から消える
        display_ids = [d["display_id"] for d in self.get_json("/api/v1/devices")["devices"]]
        self.assertNotIn(DEV_B.replace("soil-", ""), display_ids, "削除した子機が /devices に残っている")
        resp = http("GET", f"/api/v1/nodes/{DEV_B}")
        self.assert_status(resp, 404, "削除した子機の詳細")

        # 校正履歴は残る（追記のみ・履歴を失わない）
        cals = self.get_json(f"/api/v1/calibrations?device={DEV_B}")["calibrations"]
        self.assertTrue(cals, "論理削除で校正履歴まで消えている")

    def test_deleted_device_rejects_readings(self):
        """論理削除した子機からの計測値は 409 で拒否する（削除が意味を失わないように）。"""
        device_id = f"soil-qa-del-read-{unique_suffix()[-4:]}"
        self.cleanup_device(device_id)

        # 未登録なら自動仮登録されて保存される（従来どおり）
        resp = http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("del"), "sequence": 1,
            "soil_moisture_pct": 32.0, "soil_temperature_c": 18.0,
        })
        self.assert_status(resp, 200, "未登録子機の自動登録")

        resp = http("DELETE", f"/api/v1/devices/{device_id}")
        self.assert_status(resp, 200, "論理削除")

        resp = http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("del2"), "sequence": 2,
            "soil_moisture_pct": 32.0, "soil_temperature_c": 18.0,
        })
        self.assert_status(resp, 409, "削除済み子機からの計測値")
        self.assert_error_detail(resp, "削除済み", "削除済み子機からの計測値")

        # 解釈できるメッセージになっている（ファームのログで原因が分かる）
        self.assertIn("POST /api/v1/devices", resp.text, "復帰方法が書かれていない")

    def test_deleted_device_reading_does_not_partially_save_batch(self):
        """バッチに削除済み子機が混ざったら、正常な1件も保存しない（部分成功させない）。"""
        deleted = f"soil-qa-del-batch-{unique_suffix()[-4:]}"
        self.cleanup_device(deleted)
        http("POST", "/api/v1/readings", payload={
            "device_id": deleted, "boot_id": unique_boot_id("db1"), "sequence": 1,
            "soil_moisture_pct": 32.0,
        })
        http("DELETE", f"/api/v1/devices/{deleted}")

        marker = unique_boot_id("batch-marker")
        resp = http("POST", "/api/v1/readings", payload={
            "readings": [
                {"device_id": deleted, "boot_id": unique_boot_id("db2"), "sequence": 2,
                 "soil_moisture_pct": 32.0},
                {"device_id": "soil-node-01", "boot_id": marker, "sequence": 1,
                 "soil_moisture_pct": 30.0},
            ],
        })
        self.assert_status(resp, 409, "バッチ内の削除済み子機")

        rows = self.get_json("/api/v1/readings?device=soil-node-01&limit=5")["readings"]
        self.assertNotIn(
            marker, [row.get("boot_id") for row in rows],
            "409 なのに正常な1件が保存された（部分成功している）",
        )

    def test_reregistering_same_id_revives_device(self):
        """同じ device_id で再登録すると復帰し、計測値を受け付ける（圃場への戻し）。"""
        device_id = f"soil-qa-revive-{unique_suffix()[-4:]}"
        self.cleanup_device(device_id)
        http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("rv1"), "sequence": 1,
            "soil_moisture_pct": 32.0,
        })
        http("DELETE", f"/api/v1/devices/{device_id}")

        resp = http("POST", "/api/v1/devices", payload={
            "device_id": device_id, "bed": "復帰-01", "crop": "spinach", "sensors": ["moist"],
        })
        self.assert_status(resp, 200, "削除済み子機の再登録（復帰）")
        self.assertTrue(resp.json().get("active", True), "復帰したのに active でない")

        resp = http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("rv2"), "sequence": 2,
            "soil_moisture_pct": 32.0,
        })
        self.assert_status(resp, 200, "復帰後の計測値")

        self.cleanup_device(device_id)


# ---------------------------------------------------------------------------
# 2) 搭載センサー
# ---------------------------------------------------------------------------


class TestSensorParts(ApiTestCase):
    def setUp(self):  # noqa: N802 - unittest 規約
        self.cleanup_device(DEV_A)
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": DEV_A, "bed": "QA-6", "sensors": ["moist"],
        })
        self.assertEqual(resp.status, 200, f"前準備の子機作成に失敗: {resp.text[:300]}")

    def tearDown(self):  # noqa: N802 - unittest 規約
        self.cleanup_device(DEV_A)

    def sensor_types(self) -> list[str]:
        node = self.get_json(f"/api/v1/nodes/{DEV_A}")["node"]
        return [s["type"] for s in node["sensors"]]

    def test_add_sensor(self):
        resp = http("POST", f"/api/v1/devices/{DEV_A}/sensors", payload={
            "type": "ph", "depth": "15 cm", "cal": "2026-02-10", "note": "追加テスト",
        })
        self.assert_status(resp, 200, "センサー追加")
        sensors = resp.json()["sensors"]
        ph = [s for s in sensors if s["type"] == "ph"][0]
        self.assertEqual(ph["depth"], "15 cm")
        self.assertEqual(ph["cal"], "2026-02-10")
        self.assertEqual(ph["note"], "追加テスト")
        self.assertIn("ph", self.sensor_types(), "/nodes/{id} に追加したセンサーが反映されていない")

    def test_add_duplicate_sensor_422(self):
        resp = http("POST", f"/api/v1/devices/{DEV_A}/sensors", payload={"type": "moist"})
        self.assert_status(resp, 422, "搭載済みセンサーの重複追加")
        self.assert_error_detail(resp, "既に搭載", "重複追加")

    def test_add_unknown_sensor_type_422(self):
        resp = http("POST", f"/api/v1/devices/{DEV_A}/sensors", payload={"type": "nosuch"})
        self.assert_status(resp, 422, "未知の種別")
        self.assert_error_detail(resp, "未登録の種別", "未知の種別")

    def test_patch_sensor(self):
        resp = http("POST", f"/api/v1/devices/{DEV_A}/sensors", payload={"type": "temp"})
        self.assert_status(resp, 200, "更新用センサー追加")
        resp = http("PATCH", f"/api/v1/devices/{DEV_A}/sensors/temp", payload={
            "depth": "20 cm", "note": "深さ変更",
        })
        self.assert_status(resp, 200, "センサー更新")
        sensor = resp.json()["sensor"]
        self.assertEqual(sensor["depth"], "20 cm")
        self.assertEqual(sensor["note"], "深さ変更")
        resp = http("PATCH", f"/api/v1/devices/{DEV_A}/sensors/ph", payload={"depth": "10 cm"})
        self.assert_status(resp, 404, "未搭載センサーの PATCH")

    def test_delete_sensor(self):
        http("POST", f"/api/v1/devices/{DEV_A}/sensors", payload={"type": "ec"})
        resp = http("DELETE", f"/api/v1/devices/{DEV_A}/sensors/ec")
        self.assert_status(resp, 200, "センサー取り外し")
        remaining = [s["type"] for s in resp.json()["sensors"]]
        self.assertNotIn("ec", remaining, "取り外したセンサーが残っている")
        self.assertNotIn("ec", self.sensor_types(), "取り外したセンサーが /nodes に残っている")
        resp = http("DELETE", f"/api/v1/devices/{DEV_A}/sensors/ec")
        self.assert_status(resp, 404, "未搭載センサーの取り外し")


# ---------------------------------------------------------------------------
# 3) センサー種別カタログ
# ---------------------------------------------------------------------------


class TestAgriculturalSensors(ApiTestCase):
    def test_custom_metric_and_unit(self):
        suffix = unique_suffix()
        key = "qa-flow-" + suffix
        device = "soil-qa-" + suffix
        catalog = http("POST", "/api/v1/sensor-types", {
            "key": key, "name": "流量QA", "units": ["m³/h"], "unit": "m³/h", "cal_days": 120,
        })
        self.assert_status(catalog, 200)
        self.assertEqual(catalog.json()["sensor_type"]["unit"], "m³/h")
        self.addCleanup(http, "DELETE", "/api/v1/sensor-types/" + key)
        self.assert_status(http("POST", "/api/v1/devices", {"display_id": device, "bed": "QA", "sensors": [key]}), 200)
        self.addCleanup(self.cleanup_device, device)
        self.addCleanup(http, "DELETE", f"/api/v1/devices/{device}/sensors/{key}")
        self.assert_status(http("POST", "/api/v1/readings", {"device_id": device, "sensor_values": {key: 0.75}}), 200)
        self.assertEqual(self.get_json(f"/api/v1/devices/{device}/sensor-values/{key}")["readings"][0]["value"], 0.75)


    def test_selection_receipt_missing_and_history(self):
        device = "soil-catalog-" + unique_suffix()
        result = http("POST", "/api/v1/devices", {"display_id": device, "bed": "QA", "sensors": ["illuminance"]})
        self.assert_status(result, 200)
        self.addCleanup(self.cleanup_device, device)
        path = f"/api/v1/devices/{device}/sensor-values/illuminance"
        self.assertEqual(self.get_json(path)["readings"], [])
        sensor_header = "X-Tanokami-Sensor-Config"
        reading = {"device_id": device, "boot_id": "catalog", "sequence": 1, "sensor_values": {"illuminance": 0}}
        first = http("POST", "/api/v1/readings", reading, extra_headers={sensor_header: "1"})
        self.assert_status(first, 200)
        self.assertEqual(first.headers.get(sensor_header), "v1,illuminance,no-soil")
        self.assertTrue(http("POST", "/api/v1/readings", reading).json()["duplicate"])
        self.assert_status(http("POST", "/api/v1/readings", {"device_id": device}), 200)
        self.assertEqual([point["value"] for point in self.get_json(path)["readings"]], [0])
        def current():
            response = http("GET", "/api/v1/data.js")
            self.assert_status(response, 200)
            data = json.loads(response.text.split("window.TANOKAMI_DATA = ", 1)[1].split(";\nwindow.TANOKAMI_LIVE", 1)[0])
            return next(n for n in data["nodes"] if n["id"] == device.removeprefix("soil-"))
        self.assertEqual(current()["values"]["illuminance"], 0)
        bad = {"device_id": device, "sensor_values": {"not-in-catalog": 1}}
        missing = {"device_id": device, "sensor_values": {"illuminance": None}}
        self.assert_status(http("POST", "/api/v1/readings", {"readings": [missing, bad]}), 422)
        self.assertEqual(len(self.get_json(path)["readings"]), 1)
        for invalid in ({"illuminance": False}, {"illuminance": "12"}, {"n": 1}, None):
            self.assert_status(http("POST", "/api/v1/readings", {"device_id": device, "sensor_values": invalid}), 422)
        self.assert_status(http("POST", "/api/v1/readings", missing), 200)
        self.assertIsNone(current()["values"]["illuminance"])
        self.assertEqual([point["value"] for point in self.get_json(path)["readings"]], [None, 0])
        self.assert_status(http("DELETE", f"/api/v1/devices/{device}/sensors/illuminance"), 200)
        removed = http("POST", "/api/v1/readings", {"device_id": device}, extra_headers={sensor_header: "1"})
        self.assertEqual(removed.headers.get(sensor_header), "v1")
        self.assertNotIn("illuminance", current()["values"])
        self.assertEqual(len(self.get_json(path)["readings"]), 2)


class TestSensorTypes(ApiTestCase):
    def test_list_builtin_types(self):
        data = self.get_json("/api/v1/sensor-types")
        self.assertIn("sensor_types", data)
        types = data["sensor_types"]
        keys = {t["key"] for t in types}
        self.assertTrue(BUILTIN_TYPE_KEYS <= keys, f"組み込み種別が欠けている: {sorted(BUILTIN_TYPE_KEYS - keys)}")
        for item in types:
            for key in ("key", "name", "units", "unit", "calDays", "builtin"):
                self.assertIn(key, item, f"種別に {key} が無い: {sorted(item)}")
            self.assertIsInstance(item["units"], list, f"units が配列でない: {item}")
            self.assertIsInstance(item["calDays"], int, f"calDays が整数でない: {item}")

    def test_create_and_delete_custom_type(self):
        key = f"{QA_TYPE}-{unique_suffix()[:4]}"
        resp = http("POST", "/api/v1/sensor-types", payload={
            "key": key, "name": "テスト種別", "units": ["ppm"], "unit": "ppm", "cal_days": 180,
        })
        self.assert_status(resp, 200, "種別の追加")
        created = resp.json()["sensor_type"]
        self.assertEqual(created["key"], key)
        self.assertFalse(created["builtin"], "追加した種別が builtin=true")

        keys = {t["key"] for t in self.get_json("/api/v1/sensor-types")["sensor_types"]}
        self.assertIn(key, keys, "追加した種別が一覧に無い")

        resp = http("DELETE", f"/api/v1/sensor-types/{key}")
        self.assert_status(resp, 200, "種別の削除")
        keys = {t["key"] for t in self.get_json("/api/v1/sensor-types")["sensor_types"]}
        self.assertNotIn(key, keys, "削除した種別が一覧に残っている")

        resp = http("DELETE", f"/api/v1/sensor-types/{key}")
        self.assert_status(resp, 404, "存在しない種別の削除")

    def test_create_type_validation(self):
        resp = http("POST", "/api/v1/sensor-types", payload={
            "key": "BAD KEY", "name": "x", "units": ["pct"], "cal_days": 180,
        })
        self.assert_status(resp, 422, "不正な key")
        self.assert_error_detail(resp, "key", "不正な key")

        resp = http("POST", "/api/v1/sensor-types", payload={
            "key": f"qa-dup-{unique_suffix()[:4]}", "name": "x", "units": [], "cal_days": 180,
        })
        self.assert_status(resp, 422, "units 空")
        self.assert_error_detail(resp, "units", "units 空")

        resp = http("POST", "/api/v1/sensor-types", payload={
            "key": f"qa-range-{unique_suffix()[:4]}", "name": "x", "units": ["pct"], "cal_days": 5,
        })
        self.assert_status(resp, 422, "校正間隔が範囲外")
        self.assert_error_detail(resp, "cal_days", "校正間隔が範囲外")

        resp = http("POST", "/api/v1/sensor-types", payload={
            "key": "ph", "name": "重複", "units": ["none"], "cal_days": 60,
        })
        self.assert_status(resp, 422, "既存キーの重複")
        self.assert_error_detail(resp, "既に存在", "既存キーの重複")

    def test_builtin_type_cannot_be_deleted(self):
        resp = http("DELETE", "/api/v1/sensor-types/ph")
        self.assert_status(resp, 409, "組み込み種別の削除")
        self.assert_error_detail(resp, "組み込み", "組み込み種別の削除")

    def test_type_in_use_cannot_be_deleted(self):
        key = f"{QA_TYPE}-use-{unique_suffix()[:4]}"
        self.cleanup_device(DEV_TYPES)
        resp = http("POST", "/api/v1/sensor-types", payload={
            "key": key, "name": "搭載中テスト", "units": ["pct"], "cal_days": 180,
        })
        self.assert_status(resp, 200, "種別の追加")
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": DEV_TYPES, "bed": "QA-7", "sensors": ["moist"],
        })
        self.assert_status(resp, 200, "子機の作成")
        resp = http("POST", f"/api/v1/devices/{DEV_TYPES}/sensors", payload={"type": key})
        self.assert_status(resp, 200, "独自種別の搭載")

        resp = http("DELETE", f"/api/v1/sensor-types/{key}")
        self.assert_status(resp, 409, "搭載中の種別の削除")
        self.assert_error_detail(resp, "搭載", "搭載中の種別の削除")

        # 取り外せば削除できる
        http("DELETE", f"/api/v1/devices/{DEV_TYPES}/sensors/{key}")
        resp = http("DELETE", f"/api/v1/sensor-types/{key}")
        self.assert_status(resp, 200, "取り外し後の種別削除")
        self.cleanup_device(DEV_TYPES)


# ---------------------------------------------------------------------------
# 4) 校正の記録
# ---------------------------------------------------------------------------


class TestCalibrations(ApiTestCase):
    def setUp(self):  # noqa: N802
        self.device_id = f"soil-qa-cal-{unique_suffix()}"
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": self.device_id, "bed": "QA-8", "calibrated_at": "2026-01-20", "sensors": ["moist", "temp", "ph", "ec"],
        })
        self.assertEqual(resp.status, 200, f"前準備に失敗: {resp.text[:300]}")

    def tearDown(self):  # noqa: N802
        self.cleanup_device(self.device_id)

    def node(self):
        return self.get_json(f"/api/v1/nodes/{self.device_id}")["node"]

    def test_record_calibration(self):
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2026-02-15", "types": ["ph", "ec"], "performed_by": "佐藤", "note": "標準液で再校正",
        })
        self.assert_status(resp, 200, "校正の記録")
        body = resp.json()
        self.assertTrue(body.get("ok"))
        cal = body["calibration"]
        self.assertEqual(cal["performed_at"], "2026-02-15")
        self.assertEqual(cal["types"], ["ph", "ec"])
        self.assertEqual(cal["performed_by"], "佐藤")

        node = self.node()
        self.assertEqual(node["ph_calibrated_at"], "2026-02-15", "pH の校正日が更新されていない")
        ph = [s for s in node["sensors"] if s["type"] == "ph"][0]
        self.assertEqual(ph["cal"], "2026-02-15", "センサーの校正日が更新されていない")
        self.assertIn("2026-02-15", [c["performed_at"] for c in node["calibrations"]], "履歴に残っていない")

    def test_old_calibration_does_not_rewind_latest_date(self):
        """同じ子機に過去日を追記しても、最終校正日と両方の履歴が残る。"""
        newer, older = "2026-03-01", "2025-06-01"
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": newer, "types": ["ph"], "performed_by": "先",
        })
        self.assert_status(resp, 200, "新しい校正の記録")
        newer_id = resp.json()["calibration"]["id"]
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": older, "types": ["ph"], "performed_by": "過去",
        })
        self.assert_status(resp, 200, "過去日の校正の記録")
        older_id = resp.json()["calibration"]["id"]

        node = self.node()
        self.assertEqual(node["ph_calibrated_at"], newer, "過去の記録で最終校正日が巻き戻った")
        ph = [s for s in node["sensors"] if s["type"] == "ph"][0]
        self.assertEqual(ph["cal"], newer, "センサーの校正日が巻き戻った")
        dates = {c["id"]: c["performed_at"] for c in node["calibrations"]}
        self.assertEqual(dates.get(newer_id), newer, "今回の新しい校正が履歴に無い")
        self.assertEqual(dates.get(older_id), older, "今回の過去の校正が履歴に無い")

    def test_calibration_validation(self):
        # 未搭載の種別
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2026-02-01", "types": ["nitrogen_x"], "performed_by": "x",
        })
        self.assert_status(resp, 422, "未搭載種別の校正")
        self.assert_error_detail(resp, "搭載されていません", "未搭載種別の校正")

        # 実施者なし
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2026-02-01", "types": ["ph"],
        })
        self.assert_status(resp, 422, "実施者なし")
        self.assert_error_detail(resp, "performed_by", "実施者なし")

        # 未来日
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2099-01-01", "types": ["ph"], "performed_by": "x",
        })
        self.assert_status(resp, 422, "未来日")
        self.assert_error_detail(resp, "未来", "未来日")

        # 日付形式
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2026/02/01", "types": ["ph"], "performed_by": "x",
        })
        self.assert_status(resp, 422, "日付形式が不正")

        # types 空
        resp = http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2026-02-01", "types": [], "performed_by": "x",
        })
        self.assert_status(resp, 422, "types 空")

    def test_list_and_csv(self):
        http("POST", f"/api/v1/devices/{self.device_id}/calibrations", payload={
            "performed_at": "2026-02-01", "types": ["moist"], "performed_by": "テスト", "note": "CSV 用",
        })
        data = self.get_json(f"/api/v1/calibrations?device={self.device_id}")
        self.assertIn("calibrations", data)
        rows = data["calibrations"]
        self.assertTrue(rows, "記録した校正が一覧に無い")
        self.assertTrue(all(r["device_id"] == self.device_id for r in rows), "device フィルタが効いていない")

        resp = http("GET", "/api/v1/calibrations.csv")
        self.assert_status(resp, 200, "校正履歴 CSV")
        self.assertTrue(resp.body.startswith(b"\xef\xbb\xbf"), "CSV に BOM が無い（契約 §1）")
        header = resp.text.splitlines()[0].strip()
        self.assertEqual(header, CALIBRATION_CSV_HEADER, "CSV のヘッダが契約と違う")

    def test_calibration_requires_existing_device(self):
        resp = http("POST", "/api/v1/calibrations-not-a-path/x", payload={})
        self.assertIn(resp.status, (404, 405), "存在しないパス")
        resp = http("POST", "/api/v1/devices/soil-qa-nosuch-01/calibrations", payload={
            "performed_at": "2026-02-01", "types": ["ph"], "performed_by": "x",
        })
        self.assert_status(resp, 404, "存在しない子機への校正")


# ---------------------------------------------------------------------------
# 5) LLM 設定・接続・資料（ネットワーク不要の範囲）
# ---------------------------------------------------------------------------


class TestLlmConfig(ApiTestCase):
    def test_config_shape(self):
        data = self.get_json("/api/v1/llm/config")
        self.assertTrue(data.get("ok"), f"ok=true でない: {sorted(data)}")
        for key in ("settings", "providers", "key_configured", "documents", "rag"):
            self.assertIn(key, data, f"/llm/config に {key} が無い")

        settings = data["settings"]
        for key in (
            "mode", "provider", "model", "endpoint", "timeout_sec", "max_tokens",
            "temperature", "reasoning_effort", "prompt", "language", "tone", "citations",
        ):
            self.assertIn(key, settings, f"settings に {key} が無い")

        providers = data["providers"]
        for key in ("openai", "anthropic", "google", "azure", "lmstudio", "ollama", "vllm", "custom"):
            self.assertIn(key, providers, f"providers に {key} が無い")
        for item in providers.values():
            for field in ("mode", "label", "endpoint", "models", "auth"):
                self.assertIn(field, item, f"provider 定義に {field} が無い")

        # APIキーは「設定済みか」だけを返し、値そのものは返さない
        for key, configured in data["key_configured"].items():
            self.assertIsInstance(configured, bool, f"key_configured[{key}] が真偽値でない")

    def test_save_and_reload_settings(self):
        original = self.get_json("/api/v1/llm/config")["settings"]
        payload = {
            "provider": "lmstudio",
            "model": "ternary-bonsai-2.5-27b",
            "endpoint": "http://127.0.0.1:1234/v1",
            "mode": "local",
            "timeout_sec": 90,
            "max_tokens": 4096,
            "temperature": 0.2,
            "reasoning_effort": "none",
            "prompt": "統合テスト用のプロンプト",
            "language": "日本語",
            "tone": "簡潔な箇条書き",
            "citations": True,
        }
        resp = http("POST", "/api/v1/llm/config", payload=payload)
        self.assert_status(resp, 200, "設定の保存")
        self.assertEqual(resp.json()["settings"]["model"], "ternary-bonsai-2.5-27b")

        reloaded = self.get_json("/api/v1/llm/config")["settings"]
        for key, value in payload.items():
            self.assertEqual(reloaded[key], value, f"保存した {key} が戻らない: {reloaded.get(key)!r}")
        # 後始末（元の設定に戻す）
        http("POST", "/api/v1/llm/config", payload=original)

    def test_config_validation(self):
        resp = http("POST", "/api/v1/llm/config", payload={"provider": "nosuch"})
        self.assert_status(resp, 422, "未知のプロバイダー")
        self.assert_error_detail(resp, "provider", "未知のプロバイダー")

        resp = http("POST", "/api/v1/llm/config", payload={"reasoning_effort": "bogus"})
        self.assert_status(resp, 422, "不正な reasoning_effort")
        self.assert_error_detail(resp, "reasoning_effort", "不正な reasoning_effort")

        resp = http("POST", "/api/v1/llm/config", payload={"max_tokens": 8})
        self.assert_status(resp, 422, "max_tokens 小さすぎ")
        resp = http("POST", "/api/v1/llm/config", payload={"max_tokens": 99999})
        self.assert_status(resp, 422, "max_tokens 大きすぎ")

        resp = http("POST", "/api/v1/llm/config", payload={"timeout_sec": 1})
        self.assert_status(resp, 422, "timeout 短すぎ")

        resp = http("POST", "/api/v1/llm/config", payload={"endpoint": "ftp://example"})
        self.assert_status(resp, 422, "http でない endpoint")

        resp = http("POST", "/api/v1/llm/config", payload={"model": ""})
        self.assert_status(resp, 422, "model 空")

    def test_test_without_api_key_reports_missing_key(self):
        """クラウドはキー未設定なら「未設定」を返す（勝手に通信しない）。"""
        resp = http("POST", "/api/v1/llm/test", payload={"provider": "openai", "model": "gpt-5.1"})
        self.assert_status(resp, 200, "接続テスト（キー未設定）")
        data = resp.json()
        self.assertIn("ok", data)
        if data.get("ok"):
            self.skipTest("サーバに TANOKAMI_LLM_KEY_OPENAI が設定されているため、未設定時の挙動は検証できない")
        self.assertIn("error", data, "失敗時に error が無い")
        self.assertIn("APIキー", data["error"], f"キー未設定の説明が無い: {data['error']}")
        self.assertIn("TANOKAMI_LLM_KEY_OPENAI", data["error"], "環境変数名の案内が無い")

    def test_chat_requires_api_key_for_cloud(self):
        """許可されたクラウド接続先でもキー未設定なら 503。"""
        resp = http("POST", "/api/v1/llm/chat", payload={
            "provider": "openai", "model": "x", "question": "テスト",
        })
        self.assert_status(resp, 503, "キー未設定のクラウド呼び出し")

    def test_chat_validation(self):
        resp = http("POST", "/api/v1/llm/chat", payload={"question": ""})
        self.assert_status(resp, 422, "question 空")
        resp = http("POST", "/api/v1/llm/chat", payload={})
        self.assert_status(resp, 422, "question 未指定")
        resp = http("POST", "/api/v1/llm/chat", payload={"question": "x" * 2001})
        self.assert_status(resp, 422, "question 長すぎ")
        resp = http("POST", "/api/v1/llm/chat", payload={"question": "テスト", "provider": "nosuch"})
        self.assert_status(resp, 422, "未知のプロバイダー")


class TestLlmDocuments(ApiTestCase):
    DOC_BODY = (
        "# 統合テスト用の資料\n\n"
        "ホウレンソウの土壌水分は 30〜35% を目安とする。\n"
        "25% を下回ると生育が停滞する。\n"
    )

    def test_ingest_and_list_document(self):
        name = f"qa-doc-{unique_suffix()}.md"
        resp = http("POST", "/api/v1/llm/documents", payload={
            "name": name, "text": self.DOC_BODY, "kind": "md",
        })
        self.assert_status(resp, 200, "資料の取り込み")
        body = resp.json()
        self.assertTrue(body.get("ok"))
        doc = body["document"]
        self.assertEqual(doc["name"], name)
        self.assertGreater(doc["chunks"], 0, "チャンクが 0")
        self.assertIn("embedded", doc, "埋め込み結果が無い")

        docs = self.get_json("/api/v1/llm/config")["documents"]
        matched = [d for d in docs if d["name"] == name]
        self.assertEqual(len(matched), 1, "取り込んだ資料が一覧に無い（または重複）")
        self.assertGreater(matched[0]["chunk_count"], 0, "chunk_count が 0")

        # 後始末
        http("DELETE", f"/api/v1/llm/documents/{matched[0]['id']}")

    def test_ingest_is_idempotent(self):
        name = f"qa-idem-{unique_suffix()}.md"
        resp = http("POST", "/api/v1/llm/documents", payload={"name": name, "text": self.DOC_BODY, "kind": "md"})
        self.assert_status(resp, 200, "1 回目の取り込み")
        first = resp.json()
        self.assertTrue(first.get("created"), "1 回目が created=false")

        resp = http("POST", "/api/v1/llm/documents", payload={"name": name, "text": self.DOC_BODY, "kind": "md"})
        self.assert_status(resp, 200, "2 回目の取り込み")
        second = resp.json()
        self.assertFalse(second.get("created"), "同じ資料の 2 回目が created=true（冪等でない）")
        self.assertEqual(second["document"]["id"], first["document"]["id"], "同じ資料で別 ID が振られた")

        docs = [d for d in self.get_json("/api/v1/llm/config")["documents"] if d["name"] == name]
        self.assertEqual(len(docs), 1, "同じ資料が重複登録されている")

        http("DELETE", f"/api/v1/llm/documents/{docs[0]['id']}")

    def test_toggle_and_delete_document(self):
        name = f"qa-toggle-{unique_suffix()}.md"
        resp = http("POST", "/api/v1/llm/documents", payload={"name": name, "text": self.DOC_BODY, "kind": "md"})
        self.assert_status(resp, 200, "資料の取り込み")
        doc_id = resp.json()["document"]["id"]

        resp = http("PATCH", f"/api/v1/llm/documents/{doc_id}", payload={"enabled": False})
        self.assert_status(resp, 200, "資料の無効化")
        self.assertFalse(resp.json()["document"]["enabled"])
        docs = {d["id"]: d for d in self.get_json("/api/v1/llm/config")["documents"]}
        self.assertFalse(docs[doc_id]["enabled"], "無効化が一覧に反映されていない")

        resp = http("PATCH", f"/api/v1/llm/documents/{doc_id}", payload={"enabled": True})
        self.assert_status(resp, 200, "資料の有効化")
        self.assertTrue(resp.json()["document"]["enabled"])

        resp = http("DELETE", f"/api/v1/llm/documents/{doc_id}")
        self.assert_status(resp, 200, "資料の削除")
        docs = self.get_json("/api/v1/llm/config")["documents"]
        self.assertNotIn(doc_id, [d["id"] for d in docs], "削除した資料が残っている")

        resp = http("DELETE", f"/api/v1/llm/documents/{doc_id}")
        self.assert_status(resp, 404, "存在しない資料の削除")
        resp = http("PATCH", f"/api/v1/llm/documents/{doc_id}", payload={"enabled": True})
        self.assert_status(resp, 404, "存在しない資料の更新")

    def test_document_validation(self):
        resp = http("POST", "/api/v1/llm/documents", payload={"name": "", "text": "本文"})
        self.assert_status(resp, 422, "name 空")
        resp = http("POST", "/api/v1/llm/documents", payload={"name": "x", "text": ""})
        self.assert_status(resp, 422, "本文空")
        resp = http("POST", "/api/v1/llm/documents", payload={"name": "x" * 200, "text": "本文"})
        self.assert_status(resp, 422, "name 長すぎ")
        resp = http("POST", "/api/v1/llm/documents", payload={"name": "x", "url": "ftp://example"})
        self.assert_status(resp, 422, "http でない URL")


# ---------------------------------------------------------------------------
# 6) LM Studio が使える環境だけ実行する疎通テスト
# ---------------------------------------------------------------------------


class TestLlmLive(ApiTestCase):
    """LM Studio（127.0.0.1:1234）が見える環境でのみ実行する。"""

    def setUp(self):  # noqa: N802
        if not lmstudio_available():
            self.skipTest("LM Studio (127.0.0.1:1234) に接続できないため、実モデル呼び出しを skip")
        http("POST", "/api/v1/llm/config", payload={
            "provider": "lmstudio",
            "model": os.environ.get("TANOKAMI_TEST_LMSTUDIO_MODEL", "ternary-bonsai-2.5-27b"),
            "endpoint": "http://127.0.0.1:1234/v1",
            "mode": "local",
            "timeout_sec": 90,
            "max_tokens": 2048,
            "reasoning_effort": "none",
        })

    def test_connection_test_reports_models(self):
        resp = http("POST", "/api/v1/llm/test", payload={})
        self.assert_status(resp, 200, "LM Studio の接続テスト")
        data = resp.json()
        self.assertIn("ok", data)
        self.assertIn("provider", data)
        self.assertEqual(data["provider"], "lmstudio")
        if not data.get("ok"):
            self.skipTest(f"LM Studio は応答したが接続テストが失敗（モデル未ロード等）: {data.get('error')}")
        self.assertIsInstance(data.get("models"), list)
        self.assertGreater(len(data["models"]), 0, "モデル一覧が空")
        self.assertIn("latency_ms", data)

    def test_chat_returns_answer(self):
        # 実モデルの生成は 30 秒を超えることがある（実測 17〜40 秒）。
        resp = http("POST", "/api/v1/llm/chat", payload={
            "question": "土壌水分32%は、ほうれん草の目安30〜35%の範囲内ですか。1行で。",
            "use_sensors": False,
            "use_rag": False,
            "reasoning_effort": "none",
        }, timeout=RAG_TIMEOUT)
        if resp.status != 200:
            self.skipTest(f"実モデル呼び出しに失敗（環境依存）: {resp.status} {resp.text[:300]}")
        data = resp.json()
        self.assertTrue(data.get("ok"))
        self.assertIsInstance(data.get("answer"), str)
        self.assertGreater(len(data["answer"].strip()), 0, "回答が空")
        self.assertIn("latency_ms", data)

    def test_chat_with_rag_returns_citations(self):
        # 参照資料が無い環境でも検証できるよう、テスト専用の資料を 1 件だけ用意する
        name = f"qa-rag-{unique_suffix()}.md"
        created_id = None
        docs = self.get_json("/api/v1/llm/config")["documents"]
        if not any(d["chunk_count"] > 0 for d in docs):
            resp = http("POST", "/api/v1/llm/documents", payload={
                "name": name,
                "kind": "md",
                "text": "ほうれん草の土壌水分は 30〜35% を目安とする。25% を下回ると生育が停滞する。",
            })
            self.assert_status(resp, 200, "RAG 検証用の資料取り込み")
            created_id = resp.json()["document"]["id"]
            docs = self.get_json("/api/v1/llm/config")["documents"]
            if not any(d["chunk_count"] > 0 for d in docs):
                self.skipTest("資料のチャンク化に失敗したため RAG の検証を skip")

        try:
            # RAG は埋め込み（実測 5.7 秒）＋生成（10〜30 秒）で 30 秒を超えることがある。
            # 既定の TIMEOUT では環境依存で落ちるため、長めに待つ。
            resp = http("POST", "/api/v1/llm/chat", payload={
                "question": "ほうれん草の土壌水分の目安を教えてください。",
                "use_sensors": False,
                "use_rag": True,
                "top_k": 3,
                "reasoning_effort": "none",
            }, timeout=RAG_TIMEOUT)
            if resp.status != 200:
                self.skipTest(f"実モデル呼び出しに失敗（環境依存）: {resp.status} {resp.text[:300]}")
            data = resp.json()
            self.assertTrue(data.get("ok"))
            citations = data.get("citations")
            self.assertIsInstance(citations, list)
            self.assertTrue(citations, "参照資料があるのに citations が空")
            for cite in citations:
                for key in ("document_id", "document_name", "chunk"):
                    self.assertIn(key, cite, f"citation に {key} が無い: {cite}")
        finally:
            if created_id is not None:
                http("DELETE", f"/api/v1/llm/documents/{created_id}")


# ---------------------------------------------------------------------------
# 7) 圃場設定・作物プロファイル・しきい値（契約 §4.8）
# ---------------------------------------------------------------------------


class TestSettings(ApiTestCase):
    """設定画面が編集する値を検証する。

    目安帯・しきい値の変更はアラート判定に影響するため、
    各テストの最後で元の値に戻す（後続テストへの波及を避ける）。
    """

    def tearDown(self):  # noqa: N802
        # 圃場設定と、子機の更新間隔を元に戻す
        # （変更したテストがあってもなくても安全に呼べる・後続テストへ波及させない）
        try:
            http("PATCH", "/api/v1/settings/farm", payload={
                "farm_name": "第一圃場", "interval_minutes": 5, "map_rows": 3, "map_cols": 4,
                "apply_interval_to_devices": True,
            })
        except Exception:  # noqa: BLE001
            pass

    def settings(self):
        return self.get_json("/api/v1/settings")

    def ranges_of(self, crop: str) -> dict:
        for item in self.settings()["crops"]:
            if item["crop"] == crop:
                return item["ranges"]
        return {}

    def test_settings_shape(self):
        data = self.settings()
        self.assertTrue(data.get("ok"), f"ok=true でない: {sorted(data)}")
        for key in ("farm", "thresholds", "crops", "meta"):
            self.assertIn(key, data, f"/settings に {key} が無い")

        farm = data["farm"]
        for key in (
            "farm_name", "area_text", "planted_at", "farm_note", "default_crop",
            "interval_minutes", "units", "map_rows", "map_cols",
        ):
            self.assertIn(key, farm, f"farm に {key} が無い")

        thresholds = data["thresholds"]
        for key in (
            "moist_margin_pct", "ec_out_low_factor", "ec_out_high_factor", "ph_out_margin",
            "battery_low_warn_pct", "battery_low_crit_pct",
            "offline_interval_factor", "offline_min_minutes",
        ):
            self.assertIn(key, thresholds, f"thresholds に {key} が無い")

        crops = {c["crop"] for c in data["crops"]}
        for key in ("spinach", "komatsuna", "lettuce"):
            self.assertIn(key, crops, f"作物 {key} が無い")
        for item in data["crops"]:
            self.assertIn("builtin", item)
            self.assertIsInstance(item["ranges"], dict)

    def test_update_farm_settings(self):
        resp = http("PATCH", "/api/v1/settings/farm", payload={
            "farm_name": "更新後圃場", "area_text": "800 m²", "interval_minutes": 10,
            "farm_note": "テスト更新", "map_rows": 2, "map_cols": 5, "units": "°C / %",
        })
        self.assert_status(resp, 200, "圃場設定の更新")
        data = resp.json()
        self.assertEqual(data["farm"]["farm_name"], "更新後圃場")
        self.assertEqual(data["farm"]["interval_minutes"], 10)
        self.assertEqual(data["farm"]["map_rows"], 2)

        # GET でも保持される
        reloaded = self.settings()["farm"]
        self.assertEqual(reloaded["farm_name"], "更新後圃場")
        # /nodes の farm 名も追従する
        self.assertEqual(self.get_json("/api/v1/nodes")["farm"], "更新後圃場")

    def test_farm_interval_is_default_for_new_devices(self):
        """圃場の「更新間隔」は、新しく登録される子機の初期値として機能する。"""
        resp = http("PATCH", "/api/v1/settings/farm", payload={"interval_minutes": 30})
        self.assert_status(resp, 200, "圃場の更新間隔")

        device_id = f"soil-qa-interval-{unique_suffix()[-4:]}"
        # 未登録 ID の計測値は自動仮登録される（そのとき既定値が入る）
        resp = http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("iv"), "sequence": 1,
            "soil_moisture_pct": 32.0,
        })
        self.assert_status(resp, 200, "自動仮登録")
        node = self.get_json(f"/api/v1/nodes/{device_id}")["node"]
        self.assertEqual(
            node["interval_minutes"], 30,
            f"新規子機に圃場の既定値が入っていない: {node['interval_minutes']}",
        )
        # 後始末は tearDown で圃場設定を戻し、子機はここで削除する
        http("DELETE", f"/api/v1/devices/{device_id}")

    def test_apply_interval_to_devices_requires_explicit_flag(self):
        """稼働中の子機を書き換えるのは明示フラグがある時だけ。"""
        before = {
            n["display_id"]: n["interval_minutes"]
            for n in self.get_json("/api/v1/nodes")["nodes"]
        }
        # フラグ無しでは子機を書き換えない
        resp = http("PATCH", "/api/v1/settings/farm", payload={"interval_minutes": 10})
        self.assert_status(resp, 200, "既定値のみの更新")
        self.assertNotIn("applied", resp.json(), "明示していないのに一括適用された")
        after = {
            n["display_id"]: n["interval_minutes"]
            for n in self.get_json("/api/v1/nodes")["nodes"]
        }
        self.assertEqual(before, after, "既定値の変更だけで既存子機が書き換わった")

        # 明示フラグを付けると全子機（active=1）に反映される
        resp = http("PATCH", "/api/v1/settings/farm", payload={
            "interval_minutes": 10, "apply_interval_to_devices": True,
        })
        self.assert_status(resp, 200, "全子機への一括適用")
        applied = resp.json().get("applied") or {}
        self.assertEqual(applied.get("interval_minutes"), 10)
        self.assertGreater(applied.get("updated", 0), 0, "1台も更新されていない")
        self.assertIn("device_ids", applied)

        # 実際にノードへ反映されている
        nodes = self.get_json("/api/v1/nodes")["nodes"]
        self.assertEqual(
            {n["interval_minutes"] for n in nodes}, {10},
            f"一括適用が反映されていない: {[n['interval_minutes'] for n in nodes]}",
        )
        # tearDown が 5 分（apply あり）に戻す

    def test_farm_settings_validation(self):
        resp = http("PATCH", "/api/v1/settings/farm", payload={"farm_name": ""})
        self.assert_status(resp, 422, "圃場名が空")
        self.assert_error_detail(resp, "farm_name", "圃場名が空")

        resp = http("PATCH", "/api/v1/settings/farm", payload={"interval_minutes": 0})
        self.assert_status(resp, 422, "更新間隔 0")
        resp = http("PATCH", "/api/v1/settings/farm", payload={"interval_minutes": 2000})
        self.assert_status(resp, 422, "更新間隔が範囲外")

        resp = http("PATCH", "/api/v1/settings/farm", payload={"units": "kg"})
        self.assert_status(resp, 422, "不正な表示単位")
        self.assert_error_detail(resp, "units", "不正な表示単位")

        resp = http("PATCH", "/api/v1/settings/farm", payload={"map_rows": 0})
        self.assert_status(resp, 422, "区画数 0")

        resp = http("PATCH", "/api/v1/settings/farm", payload={"default_crop": "nosuch"})
        self.assert_status(resp, 422, "未知の作物")

        resp = http("PATCH", "/api/v1/settings/farm", payload={"planted_at": "2099-01-01"})
        self.assert_status(resp, 422, "未来の定植日")

    def test_update_crop_ranges_changes_alert_judgement(self):
        """目安帯を変えるとアラート判定が変わること（設定画面の中心機能）。"""
        original = self.ranges_of("spinach")["moist"]
        # 下限を 40% に上げる（32% のデータが moist_low 側に寄る）
        resp = http("POST", "/api/v1/settings/crops", payload={
            "crop": "spinach", "label": "ほうれん草", "ranges": {"moist": [40.0, 45.0]},
        })
        self.assert_status(resp, 200, "目安帯の変更")
        self.assertEqual(self.ranges_of("spinach")["moist"], [40.0, 45.0], "目安帯が保持されない")

        device_id = f"soil-qa-range-{unique_suffix()[-4:]}"
        resp = http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("range"), "sequence": 1,
            "soil_moisture_pct": 32.0, "soil_temperature_c": 18.0,
            "soil_ph": 6.5, "soil_ec_us_cm": 450,
        })
        self.assert_status(resp, 200, "計測値の送信")
        created = resp.json()["saved"][0]["alerts_created"]
        self.assertIn("moist_low", created, f"目安帯変更後に moist_low が出ない: {created}")

        # 元に戻すと、次の測定でアラートが自動解決する
        resp = http("POST", "/api/v1/settings/crops", payload={
            "crop": "spinach", "label": "ほうれん草", "ranges": {"moist": original},
        })
        self.assert_status(resp, 200, "目安帯の復元")
        resp = http("POST", "/api/v1/readings", payload={
            "device_id": device_id, "boot_id": unique_boot_id("range2"), "sequence": 2,
            "soil_moisture_pct": 32.0, "soil_temperature_c": 18.0,
            "soil_ph": 6.5, "soil_ec_us_cm": 450,
        })
        self.assert_status(resp, 200, "復元後の計測値")
        open_alerts = self.get_json(f"/api/v1/alerts?state=open&device={device_id}")["alerts"]
        self.assertFalse(
            any(a["type"] == "moist_low" for a in open_alerts),
            f"目安帯を戻したのに moist_low が残っている: {open_alerts}",
        )

    def test_crop_validation(self):
        resp = http("POST", "/api/v1/settings/crops", payload={
            "crop": "spinach", "label": "x", "ranges": {"moist": [50.0, 40.0]},
        })
        self.assert_status(resp, 422, "下限 >= 上限")
        self.assert_error_detail(resp, "ranges", "下限 >= 上限")

        resp = http("POST", "/api/v1/settings/crops", payload={
            "crop": "spinach", "label": "x", "ranges": {"unknown": [1, 2]},
        })
        self.assert_status(resp, 422, "未知の目安帯キー")

        resp = http("POST", "/api/v1/settings/crops", payload={"crop": "spinach", "label": ""})
        self.assert_status(resp, 422, "作物名が空")

        resp = http("POST", "/api/v1/settings/crops", payload={
            "crop": "new-crop-01", "label": "新作物",
        })
        self.assert_status(resp, 422, "新作物に目安帯が無い")

    def test_add_and_delete_custom_crop(self):
        crop = f"qa-crop-{unique_suffix()[-4:]}"
        resp = http("POST", "/api/v1/settings/crops", payload={
            "crop": crop, "label": "検証作物",
            "required": ["moist", "temp"], "recommended": ["ph"],
            "ranges": {"moist": [20.0, 30.0], "temp": [10.0, 20.0]},
        })
        self.assert_status(resp, 200, "独自作物の追加")
        crops = {c["crop"] for c in self.settings()["crops"]}
        self.assertIn(crop, crops, "追加した作物が一覧に無い")
        self.assertEqual(self.ranges_of(crop)["moist"], [20.0, 30.0])

        # 子機に割り当てると削除できない
        device_id = f"soil-qa-crop-{unique_suffix()[-4:]}"
        resp = http("POST", "/api/v1/devices", payload={
            "display_id": device_id, "bed": "QA-9", "crop": crop, "sensors": ["moist"],
        })
        self.assert_status(resp, 200, "独自作物を割り当てた子機")
        resp = http("DELETE", f"/api/v1/settings/crops/{crop}")
        self.assert_status(resp, 409, "使用中の作物の削除")
        self.assert_error_detail(resp, "割り当て", "使用中の作物の削除")

        # 子機を消せば作物も削除できる
        http("DELETE", f"/api/v1/devices/{device_id}")
        resp = http("DELETE", f"/api/v1/settings/crops/{crop}")
        self.assert_status(resp, 200, "未使用の作物の削除")

    def test_builtin_crop_cannot_be_deleted(self):
        resp = http("DELETE", "/api/v1/settings/crops/spinach")
        self.assert_status(resp, 409, "組み込み作物の削除")
        self.assert_error_detail(resp, "組み込み", "組み込み作物の削除")

    def test_update_thresholds(self):
        original = self.settings()["thresholds"]["moist_margin_pct"]
        resp = http("PATCH", "/api/v1/settings/thresholds", payload={"moist_margin_pct": 8.0})
        self.assert_status(resp, 200, "しきい値の更新")
        self.assertEqual(self.settings()["thresholds"]["moist_margin_pct"], 8.0)
        # 元に戻す
        http("PATCH", "/api/v1/settings/thresholds", payload={"moist_margin_pct": original})

    def test_threshold_validation(self):
        resp = http("PATCH", "/api/v1/settings/thresholds", payload={"moist_margin_pct": -1})
        self.assert_status(resp, 422, "負の余裕幅")
        resp = http("PATCH", "/api/v1/settings/thresholds", payload={"ec_out_low_factor": 0})
        self.assert_status(resp, 422, "EC 下限係数 0")
        # 電池の危険値が警告値を上回るのは矛盾
        resp = http("PATCH", "/api/v1/settings/thresholds", payload={"battery_low_crit_pct": 50})
        self.assert_status(resp, 422, "危険値 > 警告値")
        self.assert_error_detail(resp, "battery_low_crit_pct", "危険値 > 警告値")

    def test_meta_uses_settings(self):
        """meta の thresholds / crops が設定の値と一致すること。"""
        data = self.get_json("/api/v1/meta")
        settings = self.settings()
        self.assertEqual(
            data["thresholds"]["moist_margin_pct"], settings["thresholds"]["moist_margin_pct"],
            "meta のしきい値が設定と一致しない",
        )
        for crop in settings["crops"]:
            self.assertIn(crop["crop"], data["crops"], f"meta に作物 {crop['crop']} が無い")
            self.assertEqual(
                data["crops"][crop["crop"]]["ranges"]["moist"],
                crop["ranges"]["moist"],
                f"meta の目安帯が設定と一致しない（{crop['crop']}）",
            )


# ---------------------------------------------------------------------------
# 8) 子機が周期を申告する（案C）
# ---------------------------------------------------------------------------


class TestReportedInterval(ApiTestCase):
    """`POST /readings` の `interval_minutes`（子機の申告）を検証する。

    サーバ側の設定値ではなく**実際に動いている周期**で通信停止を判定するため、
    申告値は判定に使うが、設定値（devices.interval_minutes）は書き換えない。
    """

    def setUp(self):  # noqa: N802
        self.device_id = f"soil-qa-report-{unique_suffix()}"
        self.cleanup_device(self.device_id)

    def tearDown(self):  # noqa: N802
        self.cleanup_device(self.device_id)

    def post(self, **extra):
        payload = {
            "device_id": self.device_id,
            "boot_id": unique_boot_id("rep"),
            "sequence": 1,
            "soil_moisture_pct": 32.0,
            "soil_temperature_c": 18.0,
        }
        payload.update(extra)
        return http("POST", "/api/v1/readings", payload=payload)

    def node(self) -> dict:
        return self.get_json(f"/api/v1/nodes/{self.device_id}")["node"]

    def test_no_report_uses_server_setting(self):
        """申告が無い（旧ファーム）場合はサーバ設定値で判定する。"""
        self.assert_status(self.post(), 200, "申告なしの受信")
        node = self.node()
        self.assertEqual(node["interval_source"], "server", f"出所が server でない: {node['interval_source']}")
        self.assertIsNone(node["reported_interval_minutes"], "申告していないのに値が入っている")
        self.assertEqual(
            node["interval_minutes"], node["configured_interval_minutes"],
            "申告なしなのに判定値と設定値が違う",
        )

    def test_report_overrides_judgement_but_not_setting(self):
        """申告値は判定に使うが、サーバ側の設定値は書き換えない。"""
        self.assert_status(self.post(), 200, "初回受信（自動仮登録）")
        before = self.node()
        configured = before["configured_interval_minutes"]

        self.assert_status(self.post(interval_minutes=15, boot_id=unique_boot_id("rep2")), 200, "申告ありの受信")
        node = self.node()
        self.assertEqual(node["interval_minutes"], 15, f"申告値が判定に使われていない: {node['interval_minutes']}")
        self.assertEqual(node["interval_source"], "device", "出所が device でない")
        self.assertEqual(node["reported_interval_minutes"], 15)
        self.assertEqual(
            node["configured_interval_minutes"], configured,
            "申告でサーバ側の設定値を書き換えてしまった（設定は設定で残すべき）",
        )
        self.assertIsNotNone(node["reported_interval_at"], "申告時刻が記録されていない")

    def test_report_persists_across_later_readings(self):
        """次の送信で申告が無くても、最後に申告された値を使い続ける（実態を保つ）。"""
        self.assert_status(self.post(interval_minutes=15), 200, "申告ありの受信")
        self.assert_status(self.post(boot_id=unique_boot_id("rep2")), 200, "申告なしの受信")
        node = self.node()
        self.assertEqual(node["reported_interval_minutes"], 15, "申告値が消えた")
        self.assertEqual(node["interval_source"], "device")

    def test_report_range_is_validated(self):
        """申告値は 1〜1440 分。範囲外は 422（全体を拒否）。"""
        for bad in (0, -5, 1441, 5000):
            resp = self.post(interval_minutes=bad, boot_id=unique_boot_id(f"bad{bad}"))
            self.assert_status(resp, 422, f"申告値 {bad}")
            self.assert_error_detail(resp, "interval_minutes", f"申告値 {bad}")

    def test_report_as_string_is_422(self):
        """数値でない申告は拒否する（黙って捨てない）。"""
        resp = self.post(interval_minutes="15分")
        self.assert_status(resp, 422, "文字列の申告値")

    def test_comm_stop_threshold_uses_reported_value(self):
        """通信停止の判定間隔が申告値で変わること（判定ロジックの確認）。"""
        import sys
        from pathlib import Path

        root = Path(__file__).resolve().parents[1]
        if str(root) not in sys.path:
            sys.path.insert(0, str(root))
        from backend.app import quality
        from backend.app.alerts import _device_interval

        self.assertEqual(quality.offline_threshold_minutes(15), 45, "15分周期の停止判定が45分でない")
        self.assertEqual(quality.offline_threshold_minutes(5), 15, "5分周期の停止判定が15分でない")
        # alerts 側も申告値を優先する
        self.assertEqual(
            _device_interval({"interval_minutes": 5, "reported_interval_minutes": 15}), 15,
            "alerts が申告値を見ていない",
        )
        self.assertEqual(
            _device_interval({"interval_minutes": 5, "reported_interval_minutes": None}), 5,
            "申告が無いときにサーバ設定値を使っていない",
        )

    def test_archive_reading_does_not_overwrite_report(self):
        """アーカイブ投入（received_at 明示）では申告値を上書きしない。

        過去データの流し込みで「今の稼働状態」を壊さないため。
        """
        self.assert_status(self.post(interval_minutes=15), 200, "現行の申告")
        # received_at を明示した過去データ（アーカイブ扱い）
        self.assert_status(
            self.post(
                interval_minutes=120,
                boot_id=unique_boot_id("arch"),
                received_at="2026-11-01T09:00:00+09:00",
            ),
            200,
            "アーカイブ投入",
        )
        node = self.node()
        self.assertEqual(
            node["reported_interval_minutes"], 15,
            "アーカイブ投入の申告値で現在の稼働状態を上書きした",
        )


# ---------------------------------------------------------------------------
# 9) 入力の長さ・文字種の制限（画面の表示崩れとXSSの入口を塞ぐ）
# ---------------------------------------------------------------------------


class TestTextFieldLimits(ApiTestCase):
    """`bed` / `block` / `note` の長さと文字種。

    画面は `esc()` でエスケープしているが、将来 innerHTML へ流す改修での事故を
    防ぐためサーバ側でも抑える（多層防御）。
    """

    def setUp(self):  # noqa: N802
        self.device_id = f"soil-qa-text-{unique_suffix()[-4:]}"
        self.cleanup_device(self.device_id)

    def tearDown(self):  # noqa: N802
        self.cleanup_device(self.device_id)

    def create(self, **fields):
        payload = {"display_id": self.device_id, "bed": "A-1", "sensors": ["moist"]}
        payload.update(fields)
        return http("POST", "/api/v1/devices", payload=payload)

    def patch(self, **fields):
        return http("PATCH", f"/api/v1/devices/{self.device_id}", payload=fields)

    def test_bed_length(self):
        resp = self.create(bed="A" * 41)
        self.assert_status(resp, 422, "bed 41文字")
        self.assert_error_detail(resp, "bed", "bed 41文字")

        resp = self.create(bed="A" * 40)
        self.assert_status(resp, 200, "bed 40文字（上限ちょうど）")

    def test_note_length(self):
        self.assert_status(self.create(), 200, "子機の作成")
        resp = self.patch(note="あ" * 301)
        self.assert_status(resp, 422, "note 301文字")
        self.assert_error_detail(resp, "note", "note 301文字")
        resp = self.patch(note="あ" * 300)
        self.assert_status(resp, 200, "note 300文字（上限ちょうど）")

    def test_tags_are_rejected(self):
        self.assert_status(self.create(), 200, "子機の作成")
        for field in ("bed", "block", "note"):
            resp = self.patch(**{field: "<script>alert(1)</script>"})
            self.assert_status(resp, 422, f"{field} にタグ")
            self.assert_error_detail(resp, field, f"{field} にタグ")

    def test_control_chars_are_rejected(self):
        self.assert_status(self.create(), 200, "子機の作成")
        resp = self.patch(note="メモ\x00です")
        self.assert_status(resp, 422, "NUL 文字")
        resp = self.patch(note="メモ\x07です")
        self.assert_status(resp, 422, "BEL 文字")

    def test_normal_japanese_text_is_allowed(self):
        """過剰制限になっていないこと（日本語・記号・括弧は通る）。"""
        self.assert_status(self.create(), 200, "子機の作成")
        resp = self.patch(
            bed="A-1 南側（日当たり良好）",
            note="北区画は排水良好。南側は午後に強い日差しが入る。10cm 深度。pH 6.4 / EC 850µS/cm 程度。",
        )
        self.assert_status(resp, 200, "通常の日本語テキスト")
        node = self.get_json(f"/api/v1/nodes/{self.device_id}")["node"]
        self.assertIn("南側", node["bed"], "保存された bed が読めない")
        self.assertIn("排水良好", node["note"], "保存された note が読めない")

    def test_patch_rejects_empty_bed(self):
        self.assert_status(self.create(), 200, "子機の作成")
        resp = self.patch(bed="")
        self.assert_status(resp, 422, "bed を空に")


class TestHistoryPointLimit(ApiTestCase):
    """履歴の点数上限（極端な interval で巨大応答を作らせない）。"""

    def test_extreme_interval_is_rejected(self):
        """1年×1分刻みは 525,601 点。実測で 127MB の応答になったため 422 にする。"""
        resp = http("GET", "/api/v1/history?hours=8760&interval=1")
        self.assert_status(resp, 422, "1年×1分刻み")
        body = resp.json()
        detail = body.get("detail")
        text = detail if isinstance(detail, str) else json.dumps(detail, ensure_ascii=False)
        self.assertIn("5000", text, f"上限値が示されていない: {text[:200]}")
        self.assertIn("interval", text, f"対処方法が示されていない: {text[:200]}")

    def test_boundary_is_accepted(self):
        # 5000点以下なら通る（8760h を 106 分刻み = 4959 点）
        resp = http("GET", "/api/v1/history?hours=8760&interval=106")
        self.assert_status(resp, 200, "上限内の点数")
        self.assertLessEqual(len(resp.json()["points"]), 5000)

    def test_screen_ranges_still_work(self):
        """画面（history.html）が実際に使う範囲はすべて通ること。"""
        for hours, interval, label in (
            (24, 60, "24h/1時間"),
            (168, 240, "7日/4時間"),
            (720, 720, "30日/12時間"),
            (2160, 1440, "3か月/1日"),
            (4320, 2880, "6か月/2日"),
            (24, 5, "エクスポート24h/5分"),
        ):
            resp = http("GET", f"/api/v1/history?hours={hours}&interval={interval}")
            self.assert_status(resp, 200, f"画面の範囲 {label}")


if __name__ == "__main__":
    unittest.main(verbosity=2)
