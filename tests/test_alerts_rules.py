"""アラート判定・品質フラグのユニットテスト（サーバ不要）.

`backend.app.alerts.evaluate_rules` / `sync_alerts` と `backend.app.quality` を直接呼ぶ。
DB を使う検証（重複抑止・自動解決）は OS の一時ディレクトリに作った使い捨て SQLite で行い、
`backend/data/tanokami.db` には触れない（HTTP 経由の検証は tests/test_api.py が担当）。

pytest は未導入なので unittest のみ（標準ライブラリ）。
"""

from __future__ import annotations

import shutil
import sys
import tempfile
import unittest
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from backend.app import alerts, config, db, quality  # noqa: E402

# import 時点の DB パス（TANOKAMI_DB で上書きされていればその値）。
# テストが monkeypatch を戻せているかは「この値に戻っているか」で確認する。
BOOT_DB_PATH = str(config.DB_PATH)

MS_PER_DAY = 86_400_000
MS_PER_MIN = 60_000

# 基準時刻（タイムゾーン非依存にするため epoch ms で固定）
NOW_MS = 1_795_000_000_000

SPINACH = config.CROP_PROFILES["spinach"]["ranges"]  # moist 30-35 / temp 15-22 / ph 6.3-7.0 / ec 300-600


def spinach_device(**overrides) -> dict:
    """ほうれん草ノードの device dict（DB の 1 行に相当）。"""
    device = {
        "device_id": "soil-node-01",
        "display_id": "node-01",
        "crop": "spinach",
        "interval_minutes": 5,
        "calibrated_at": "2026-10-01",
        "ph_calibrated_at": "2026-10-01",
    }
    device.update(overrides)
    return device


def evaluate(values: dict, *, device: dict | None = None, last_seen_ms=NOW_MS, battery_pct=None) -> dict:
    return alerts.evaluate_rules(
        device=device or spinach_device(),
        values=values,
        last_seen_ms=last_seen_ms,
        now_ms_value=NOW_MS,
        battery_pct=battery_pct,
    )


# ---------------------------------------------------------------------------
# 水分のしきい値境界（§5.2: 下限-5 未満=moist_low、下限-5〜下限=warn、上限+5 超=high）
# ---------------------------------------------------------------------------


class TestMoistureBoundaries(unittest.TestCase):
    low, high = SPINACH["moist"]
    margin = config.MOIST_MARGIN_PCT

    def types_for(self, moisture: float) -> set[str]:
        return set(evaluate({"soil_moisture_pct": moisture}).keys())

    def test_below_low_minus_margin_is_low(self):
        self.assertIn("moist_low", self.types_for(self.low - self.margin - 0.1))
        self.assertNotIn("moist_warn_low", self.types_for(self.low - self.margin - 0.1))

    def test_at_low_minus_margin_is_warn_not_low(self):
        # 境界: 水分 == 下限-5 は「未満」ではないので moist_warn_low
        types = self.types_for(self.low - self.margin)
        self.assertIn("moist_warn_low", types)
        self.assertNotIn("moist_low", types)

    def test_just_below_low_is_warn(self):
        types = self.types_for(self.low - 0.01)
        self.assertIn("moist_warn_low", types)
        self.assertNotIn("moist_low", types)

    def test_at_low_is_normal(self):
        self.assertEqual(self.types_for(self.low), set(), "下限ちょうどでアラートが出ている")

    def test_at_high_is_normal(self):
        self.assertEqual(self.types_for(self.high), set(), "上限ちょうどでアラートが出ている")

    def test_at_high_plus_margin_is_normal(self):
        self.assertEqual(self.types_for(self.high + self.margin), set(), "上限+5 ちょうどで moist_high が出ている")

    def test_above_high_plus_margin_is_high(self):
        self.assertIn("moist_high", self.types_for(self.high + self.margin + 0.1))

    def test_missing_value_creates_no_moisture_alert(self):
        self.assertEqual(self.types_for(None), set(), "欠測(null)でアラートを作っている")  # type: ignore[arg-type]

    def test_zero_is_not_treated_as_missing(self):
        # 0 は「欠測」ではなく実測値 0%。下限-5 を下回るので moist_low になる
        self.assertIn("moist_low", self.types_for(0.0))


# ---------------------------------------------------------------------------
# EC / pH のしきい値境界（§5.2: EC<下限*0.8 or >上限*1.3、pH<下限-0.3 or >上限+0.3）
# ---------------------------------------------------------------------------


class TestEcBoundaries(unittest.TestCase):
    low, high = SPINACH["ec"]
    low_edge = low * config.EC_OUT_LOW_FACTOR
    high_edge = high * config.EC_OUT_HIGH_FACTOR

    def test_below_low_edge(self):
        self.assertIn("ec_out", evaluate({"soil_ec_us_cm": self.low_edge - 1}))

    def test_at_low_edge_is_normal(self):
        self.assertNotIn("ec_out", evaluate({"soil_ec_us_cm": self.low_edge}))

    def test_at_high_edge_is_normal(self):
        self.assertNotIn("ec_out", evaluate({"soil_ec_us_cm": self.high_edge}))

    def test_above_high_edge(self):
        self.assertIn("ec_out", evaluate({"soil_ec_us_cm": self.high_edge + 1}))

    def test_null_ec_no_alert(self):
        self.assertEqual(evaluate({"soil_ec_us_cm": None}), {})


class TestPhBoundaries(unittest.TestCase):
    low, high = SPINACH["ph"]
    margin = config.PH_OUT_MARGIN

    def test_below_low_edge(self):
        self.assertIn("ph_out", evaluate({"soil_ph": self.low - self.margin - 0.01}))

    def test_at_low_edge_is_normal(self):
        self.assertNotIn("ph_out", evaluate({"soil_ph": round(self.low - self.margin, 2)}))

    def test_at_high_edge_is_normal(self):
        self.assertNotIn("ph_out", evaluate({"soil_ph": round(self.high + self.margin, 2)}))

    def test_above_high_edge(self):
        self.assertIn("ph_out", evaluate({"soil_ph": self.high + self.margin + 0.01}))

    def test_out_of_range_ph_still_alerts(self):
        # 計測範囲外(pH 12)でも ph_out は出る（品質フラグ側で out_of_range を付ける）
        self.assertIn("ph_out", evaluate({"soil_ph": 12.0}))


# ---------------------------------------------------------------------------
# 電池・校正期限・通信停止
# ---------------------------------------------------------------------------


class TestBatteryCalibrationComm(unittest.TestCase):
    def test_battery_warn_and_critical_threshold(self):
        warn = config.BATTERY_LOW_WARN_PCT
        crit = config.BATTERY_LOW_CRIT_PCT
        self.assertNotIn("battery_low", evaluate({}, battery_pct=warn))
        self.assertIn("battery_low", evaluate({}, battery_pct=warn - 0.1))
        self.assertEqual(alerts.alert_severity("battery_low", {"battery_pct": warn - 0.1}), "情報")
        self.assertEqual(alerts.alert_severity("battery_low", {"battery_pct": crit}), "情報")
        self.assertEqual(alerts.alert_severity("battery_low", {"battery_pct": crit - 0.1}), "注意")

    def test_calibration_expiry_boundary(self):
        limit = config.calibration_days("ph")
        fresh = datetime.fromtimestamp((NOW_MS - (limit - 1) * MS_PER_DAY) / 1000).astimezone()
        stale = datetime.fromtimestamp((NOW_MS - (limit + 1) * MS_PER_DAY) / 1000).astimezone()
        device_fresh = spinach_device(ph_calibrated_at=fresh.isoformat(), calibrated_at=fresh.isoformat())
        device_stale = spinach_device(ph_calibrated_at=stale.isoformat(), calibrated_at=stale.isoformat())
        self.assertNotIn("cal_expired", evaluate({}, device=device_fresh))
        self.assertIn("cal_expired", evaluate({}, device=device_stale))

    def test_no_calibration_date_no_cal_alert(self):
        device = spinach_device(ph_calibrated_at=None, calibrated_at=None)
        self.assertNotIn("cal_expired", evaluate({}, device=device))

    def test_comm_stop_boundary_default_interval(self):
        # interval 5分 -> しきい値 max(3*5, 15) = 15分
        threshold = quality.offline_threshold_ms(5)
        self.assertEqual(threshold, 15 * MS_PER_MIN)
        self.assertEqual(evaluate({}, last_seen_ms=NOW_MS - threshold), {})
        self.assertIn("comm_stop", evaluate({}, last_seen_ms=NOW_MS - threshold - 1))

    def test_comm_stop_uses_interval_when_larger(self):
        # interval 60分 -> しきい値 180分（15分固定ではない）
        threshold = quality.offline_threshold_ms(60)
        self.assertEqual(threshold, 180 * MS_PER_MIN)
        device = spinach_device(interval_minutes=60)
        self.assertEqual(evaluate({}, device=device, last_seen_ms=NOW_MS - threshold), {})
        self.assertIn("comm_stop", evaluate({}, device=device, last_seen_ms=NOW_MS - threshold - 1))

    def test_never_seen_device_has_no_comm_stop(self):
        # 未受信機器は comm_stop の対象外（§5.2）
        self.assertNotIn("comm_stop", evaluate({}, last_seen_ms=None))

    def test_crop_ranges_are_used(self):
        # リーフレタス（水分 35-45）では 32% が warn 対象になる（ほうれん草では正常）
        lettuce = spinach_device(crop="lettuce")
        self.assertIn("moist_warn_low", evaluate({"soil_moisture_pct": 32.0}, device=lettuce))
        self.assertEqual(evaluate({"soil_moisture_pct": 32.0}), {})

    def test_unknown_crop_falls_back_to_default(self):
        device = spinach_device(crop="unknown-crop")
        # 既定はほうれん草。32% は正常。
        self.assertEqual(evaluate({"soil_moisture_pct": 32.0}, device=device), {})

    def test_alert_type_titles_severity_match_contract(self):
        contract = {
            "comm_stop": "注意",
            "moist_low": "注意",
            "moist_warn_low": "情報",
            "moist_high": "注意",
            "ec_out": "情報",
            "ph_out": "情報",
            "cal_expired": "情報",
        }
        self.assertEqual(set(config.ALERT_TYPES), set(contract) | {"battery_low"})
        for type_, severity in contract.items():
            self.assertEqual(config.ALERT_SEVERITY[type_], severity, f"{type_} の severity が契約と違う")
            self.assertTrue(config.ALERT_TITLES.get(type_), f"{type_} の title が無い")


# ---------------------------------------------------------------------------
# 品質フラグ（§5.1）
# ---------------------------------------------------------------------------


class TestQualityFlags(unittest.TestCase):
    RECENT = datetime.fromtimestamp((NOW_MS - 10 * MS_PER_DAY) / 1000).astimezone().isoformat()
    FRESH_VALUES = {
        "soil_temperature_c": 18.6,
        "soil_moisture_pct": 32.5,
        "soil_ec_us_cm": 850.0,
        "soil_ph": 6.4,
        "nitrogen_est_mg_kg": 85.0,
        "phosphorus_est_mg_kg": 42.0,
        "potassium_est_mg_kg": 110.0,
    }

    def flags(self, values=None, **kwargs):
        kwargs.setdefault("calibrated_at", self.RECENT)
        kwargs.setdefault("ph_calibrated_at", self.RECENT)
        kwargs.setdefault("now_ms", NOW_MS)
        return quality.quality_flags(self.FRESH_VALUES if values is None else values, **kwargs)

    def test_ph_is_reference_only(self):
        self.assertEqual(self.flags()["soil_ph"], "reference_only")

    def test_npk_salt_are_ec_derived(self):
        flags = self.flags()
        for key in ("nitrogen_est_mg_kg", "phosphorus_est_mg_kg", "potassium_est_mg_kg"):
            self.assertEqual(flags[key], "ec_derived_reference_only", f"{key} が EC 由来参考値になっていない")

    def test_normal_values_have_no_flag(self):
        flags = self.flags()
        for key in ("soil_temperature_c", "soil_moisture_pct", "soil_ec_us_cm"):
            self.assertNotIn(key, flags, f"正常値 {key} にフラグが付いている: {flags.get(key)}")

    def test_missing_values_are_not_flagged(self):
        flags = self.flags({"soil_ph": None, "soil_moisture_pct": None}, calibrated_at=None, ph_calibrated_at=None)
        self.assertNotIn("soil_ph", flags, "欠測(null)の pH にフラグを付けている")
        self.assertNotIn("soil_moisture_pct", flags, "欠測(null)の水分にフラグを付けている")

    def test_out_of_range_boundaries(self):
        self.assertFalse(quality.is_out_of_range("soil_ph", 3.0))
        self.assertFalse(quality.is_out_of_range("soil_ph", 9.0))
        self.assertTrue(quality.is_out_of_range("soil_ph", 2.99))
        self.assertTrue(quality.is_out_of_range("soil_ph", 9.01))
        self.assertTrue(quality.is_out_of_range("soil_moisture_pct", 100.5))
        self.assertTrue(quality.is_out_of_range("soil_moisture_pct", -0.1))
        self.assertFalse(quality.is_out_of_range("soil_moisture_pct", None))
        self.assertEqual(self.flags({"soil_ph": 12.0})["soil_ph"], "out_of_range")

    def test_crc_error_wins(self):
        self.assertEqual(self.flags(sensor_ok=False)["soil_moisture_pct"], "crc_error")
        self.assertEqual(self.flags(errors=["CRC_ERROR"])["soil_moisture_pct"], "crc_error")
        # 大文字小文字を問わない
        self.assertEqual(self.flags(errors=["crc_error"])["soil_moisture_pct"], "crc_error")

    def test_low_battery_boundaries(self):
        crit = config.BATTERY_LOW_CRIT_PCT
        # 境界: battery_pct == 20 は「20 未満」ではないので low_battery にしない
        self.assertNotIn("soil_moisture_pct", self.flags(battery_pct=crit))
        self.assertEqual(self.flags(battery_pct=crit - 0.1)["soil_moisture_pct"], "low_battery")
        self.assertEqual(self.flags(battery_mv=config.BATTERY_LOW_CRIT_MV - 1)["soil_moisture_pct"], "low_battery")
        self.assertNotIn("soil_moisture_pct", self.flags(battery_mv=config.BATTERY_LOW_CRIT_MV))

    def test_stale_flag(self):
        threshold = quality.offline_threshold_ms(5)
        received = NOW_MS
        flags = self.flags(measured_at=received - threshold - 1, received_at=received)
        self.assertEqual(flags["soil_moisture_pct"], "stale")
        flags_ok = self.flags(measured_at=received - threshold, received_at=received)
        self.assertNotIn("soil_moisture_pct", flags_ok)

    def test_calibration_expired_flag(self):
        old = datetime.fromtimestamp((NOW_MS - 200 * MS_PER_DAY) / 1000).astimezone().isoformat()
        flags = self.flags(calibrated_at=old, ph_calibrated_at=old)
        self.assertEqual(flags["soil_moisture_pct"], "calibration_expired")

    def test_unverified_without_calibration(self):
        flags = self.flags(calibrated_at=None, ph_calibrated_at=None)
        for key in ("soil_temperature_c", "soil_moisture_pct", "soil_ec_us_cm"):
            self.assertEqual(flags[key], "unverified", f"校正日なしの {key} が unverified でない")

    def test_node_quality_label(self):
        self.assertEqual(quality.node_quality_label({"soil_ph": "reference_only"}), "良好")
        self.assertEqual(quality.node_quality_label({"soil_ph": "calibration_expired"}), "要校正")
        self.assertEqual(quality.node_quality_label({"soil_ph": "out_of_range"}), "要確認")
        self.assertEqual(quality.node_quality_label({"soil_moisture_pct": "crc_error", "soil_ph": "calibration_expired"}), "要確認")
        self.assertEqual(quality.node_quality_label({}), "良好")

    def test_bucket_quality_ordering(self):
        self.assertEqual(quality.bucket_quality([]), "ok")
        self.assertEqual(quality.bucket_quality(["ok"]), "ok")
        self.assertEqual(quality.bucket_quality(["reference_only"]), "reference_only")
        # 契約 §4.3: ok < reference_only < out_of_range < crc_error
        self.assertEqual(quality.bucket_quality(["out_of_range", "reference_only"]), "out_of_range")
        self.assertEqual(quality.bucket_quality(["crc_error", "out_of_range"]), "crc_error")


# ---------------------------------------------------------------------------
# 重複抑止・自動解決（DB を使う。tests/.tmp の使い捨て DB）
# ---------------------------------------------------------------------------


class TestSyncAlertsDedupe(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls._orig_db = config.DB_PATH
        # 使い捨て DB は OS の一時ディレクトリに作り、リポジトリ内（tests/ や backend/data/）を汚さない
        cls._tmpdir = Path(tempfile.mkdtemp(prefix="tanokami_test_"))
        config.DB_PATH = cls._tmpdir / "alerts_test.db"
        db.init_db()

    @classmethod
    def tearDownClass(cls):
        config.DB_PATH = cls._orig_db
        shutil.rmtree(cls._tmpdir, ignore_errors=True)

    def setUp(self):
        with db.connect() as conn:
            conn.execute("DELETE FROM alert_events")
            conn.execute("DELETE FROM alerts")

    def sync(self, values: dict):
        device = db.ensure_device("soil-node-01")
        evaluations = evaluate(values)
        return alerts.sync_alerts(device=device, evaluations=evaluations, values=values, now_ms_value=NOW_MS)

    def open_alerts(self):
        return db.list_alerts(state="open", limit=50)

    def test_duplicate_suppressed(self):
        first = self.sync({"soil_moisture_pct": 20.0})
        self.assertIn("moist_low", first["created"])
        rows = [a for a in self.open_alerts() if a["type"] == "moist_low"]
        self.assertEqual(len(rows), 1, "1 回目の同期でアラートが 1 件でない")
        detected_at = rows[0]["detected_at"]

        second = self.sync({"soil_moisture_pct": 18.0})
        self.assertIn("moist_low", second["updated"])
        self.assertNotIn("moist_low", second["created"], "同一 (device, type) で二重作成された")
        rows2 = [a for a in self.open_alerts() if a["type"] == "moist_low"]
        self.assertEqual(len(rows2), 1, f"重複アラートが増えた: {len(rows2)} 件")
        self.assertEqual(rows2[0]["detected_at"], detected_at, "再同期で detected_at が変わった（初回を保持すべき）")
        self.assertIn("18.0", rows2[0]["detail"], "再同期で detail が最新化されていない")

    def test_auto_resolve_when_condition_clears(self):
        self.sync({"soil_moisture_pct": 20.0})
        alert_id = [a for a in self.open_alerts() if a["type"] == "moist_low"][0]["id"]

        result = self.sync({"soil_moisture_pct": 32.5})
        self.assertIn("moist_low", result["resolved"], f"条件解消で自動解決されない: {result}")
        self.assertNotIn("moist_low", result["created"], "条件解消時に新規作成している")
        row = db.get_alert(alert_id)
        self.assertEqual(row["state"], "resolved")
        self.assertIsNotNone(row["resolved_at"], "resolved_at が記録されていない")
        self.assertEqual(row["auto_resolved"], 1, "自動復旧フラグが立っていない")
        self.assertIn("自動復旧", str(row["detail"]), f"detail に自動復旧の記載が無い: {row['detail']}")

    def test_normal_values_create_no_alert(self):
        result = self.sync(
            {"soil_moisture_pct": 32.5, "soil_ec_us_cm": 450.0, "soil_ph": 6.5}
        )
        self.assertEqual(result["created"], [], f"正常値でアラートが作られた: {result}")
        self.assertEqual(self.open_alerts(), [])

    def test_holding_state_preserved_on_resync(self):
        self.sync({"soil_moisture_pct": 20.0})
        alert = [a for a in self.open_alerts() if a["type"] == "moist_low"][0]
        db.set_alert_state(int(alert["id"]), "holding")

        result = self.sync({"soil_moisture_pct": 17.0})
        self.assertNotIn("moist_low", result["created"], "ack 済みアラートがあるのに新規作成した")
        row = db.get_alert(int(alert["id"]))
        self.assertEqual(row["state"], "holding", "人の ack（holding）が上書きされた")
        self.assertIsNotNone(row["acknowledged_at"])

    def test_resolved_alert_can_be_reopened(self):
        # 条件が再発したら resolved 済みとは別に新しいアラートを作る（履歴を残す）
        self.sync({"soil_moisture_pct": 20.0})
        first = [a for a in self.open_alerts() if a["type"] == "moist_low"][0]
        self.sync({"soil_moisture_pct": 32.5})
        self.assertEqual(db.get_alert(int(first["id"]))["state"], "resolved")

        result = self.sync({"soil_moisture_pct": 19.0})
        self.assertIn("moist_low", result["created"], "再発時に新しいアラートが作られない")
        rows = [a for a in self.open_alerts() if a["type"] == "moist_low"]
        self.assertEqual(len(rows), 1)
        self.assertNotEqual(rows[0]["id"], first["id"], "再発が同一アラート id になっている（履歴が消える）")

    def test_comm_stop_alert(self):
        device = db.ensure_device("soil-node-01")
        evaluations = alerts.evaluate_rules(
            device=device,
            values={},
            last_seen_ms=NOW_MS - quality.offline_threshold_ms(5) - 1,
            now_ms_value=NOW_MS,
        )
        self.assertIn("comm_stop", evaluations)
        result = alerts.sync_alerts(device=device, evaluations=evaluations, values={}, now_ms_value=NOW_MS)
        self.assertIn("comm_stop", result["created"])
        row = [a for a in self.open_alerts() if a["type"] == "comm_stop"][0]
        self.assertEqual(row["severity"], "注意")
        self.assertEqual(row["state"], "unconfirmed")

    def test_alert_severity_escalation_on_refresh(self):
        # battery 25% (情報) -> 15% (注意) に悪化したら severity が更新される
        device = db.ensure_device("soil-node-01")
        first = alerts.evaluate_rules(
            device=device, values={}, last_seen_ms=NOW_MS, now_ms_value=NOW_MS, battery_pct=25.0
        )
        alerts.sync_alerts(device=device, evaluations=first, values={"battery_pct": 25.0}, now_ms_value=NOW_MS)
        alert = [a for a in self.open_alerts() if a["type"] == "battery_low"][0]
        self.assertEqual(alert["severity"], "情報")

        second = alerts.evaluate_rules(
            device=device, values={}, last_seen_ms=NOW_MS, now_ms_value=NOW_MS, battery_pct=15.0
        )
        alerts.sync_alerts(
            device=device, evaluations=second, values={"battery_pct": 15.0}, now_ms_value=NOW_MS
        )
        alert2 = db.get_alert(int(alert["id"]))
        self.assertEqual(alert2["severity"], "注意", "battery 15% で severity が 注意 に上がっていない")


class TestHealthRulesSplit(unittest.TestCase):
    """契約 §5.2: 監視系（comm_stop/battery_low/cal_expired）と計測値系の評価を分ける。"""

    def test_health_rules_only_returns_health_types(self):
        device = spinach_device()
        health = alerts.evaluate_health_rules(
            device=device, last_seen_ms=None, battery_pct=10.0, now_ms_value=NOW_MS
        )
        self.assertIn("battery_low", health)
        for type_ in health:
            self.assertIn(type_, alerts.HEALTH_TYPES, f"監視系ルールが計測値系 {type_} を返した")

    def test_health_rules_ignore_measurement_values(self):
        # 監視系ルールは values を受け取らない = 水分/EC/pH では発火しない
        device = spinach_device()
        health = alerts.evaluate_health_rules(
            device=device, last_seen_ms=NOW_MS, battery_pct=None, now_ms_value=NOW_MS
        )
        self.assertEqual(health, {}, f"正常状態で監視系アラートが出た: {health}")

    def test_health_types_constant_matches_contract(self):
        self.assertEqual(set(alerts.HEALTH_TYPES), {"comm_stop", "battery_low", "cal_expired"})


class TestSyncAlertsScoping(unittest.TestCase):
    """`sync_alerts(types=...)` が対象外の種別を自動解決しないこと（契約 §5.2）。"""

    @classmethod
    def setUpClass(cls):
        cls._orig_db = config.DB_PATH
        cls._tmpdir = Path(tempfile.mkdtemp(prefix="tanokami_scope_"))
        config.DB_PATH = cls._tmpdir / "alerts_scope.db"
        db.init_db()

    @classmethod
    def tearDownClass(cls):
        config.DB_PATH = cls._orig_db
        shutil.rmtree(cls._tmpdir, ignore_errors=True)

    def setUp(self):
        with db.connect() as conn:
            conn.execute("DELETE FROM alert_events")
            conn.execute("DELETE FROM alerts")

    def open_types(self) -> set[str]:
        return {a["type"] for a in db.list_alerts(state="open", limit=50)}

    def test_measurement_sync_does_not_resolve_health_alerts(self):
        device = db.ensure_device("soil-node-01")
        # 監視系のアラートを 2 件作る
        health = alerts.evaluate_health_rules(
            device=device, last_seen_ms=NOW_MS - quality.offline_threshold_ms(5) - 1, battery_pct=10.0,
            now_ms_value=NOW_MS,
        )
        alerts.sync_alerts(
            device=device, evaluations=health, values={"battery_pct": 10.0},
            now_ms_value=NOW_MS, types=alerts.HEALTH_TYPES,
        )
        self.assertTrue({"comm_stop", "battery_low"} <= self.open_types(), f"前提のアラートが作られていない: {self.open_types()}")

        # 計測値系だけを同期（値は正常）-> 監視系は残るべき
        result = alerts.sync_alerts(
            device=device, evaluations={}, values={}, now_ms_value=NOW_MS,
            types=("moist_low", "moist_warn_low", "moist_high", "ec_out", "ph_out"),
        )
        self.assertEqual(result["resolved"], [], f"計測値系の同期が監視系を解決した: {result}")
        self.assertTrue({"comm_stop", "battery_low"} <= self.open_types(), f"監視系が消えた: {self.open_types()}")

    def test_health_sync_does_not_resolve_measurement_alerts(self):
        device = db.ensure_device("soil-node-01")
        alerts.sync_alerts(
            device=device,
            evaluations=alerts.evaluate_rules(
                device=device, values={"soil_moisture_pct": 10.0}, last_seen_ms=NOW_MS, now_ms_value=NOW_MS
            ),
            values={"soil_moisture_pct": 10.0},
            now_ms_value=NOW_MS,
        )
        self.assertIn("moist_low", self.open_types())

        result = alerts.sync_alerts(
            device=device, evaluations={}, values={}, now_ms_value=NOW_MS, types=alerts.HEALTH_TYPES
        )
        self.assertEqual(result["resolved"], [], f"監視系の同期が計測値系を解決した: {result}")
        self.assertIn("moist_low", self.open_types(), f"moist_low が消えた: {self.open_types()}")


class TestImportSafety(unittest.TestCase):
    """テストが本番 DB を汚さないための前提確認。"""

    def test_db_path_restored_after_monkeypatch(self):
        # TestSyncAlertsDedupe / TestSyncAlertsScoping が config.DB_PATH を戻していること
        self.assertEqual(str(config.DB_PATH), BOOT_DB_PATH, "テスト後に DB パスが復元されていない")

    def test_test_db_lives_outside_repo(self):
        # 使い捨て DB がリポジトリ内（tests/ や backend/data/）に作られていないこと
        repo = Path(__file__).resolve().parents[1]
        for base in (repo / "tests", repo / "backend" / "data"):
            if not base.is_dir():
                continue
            leftovers = sorted([p.name for p in base.glob("alerts_test.db*")] + [p.name for p in base.glob("alerts_scope.db*")])
            self.assertEqual(leftovers, [], f"{base} にテスト用 DB が残っている: {leftovers}")


if __name__ == "__main__":
    unittest.main(verbosity=2)
