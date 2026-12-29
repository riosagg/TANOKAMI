"""契約（API_CONTRACT.md）と実装の応答キーを機械照合するテスト（サーバ不要）.

LESSON 1「ドキュメントは実装より必ず遅れる」の再発防止。
実装が返すフィールドが契約に載っていなければ、このテストが落ちる。

方針:
  - 実装の応答キーを、サーバを起動せずに組み立てて確認する（`main` の関数を直接呼ぶ）
  - 契約にキー名が「文字列として」載っているかを確認する
  - 厳密すぎる一致は求めない（契約は例示であり、キーの説明文に名前が出ていれば十分）

実 DB は触らない（一時ディレクトリの使い捨て SQLite を使う）。
"""

from __future__ import annotations

import json
import os
import sqlite3
import sys
import tempfile
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from backend.app import config, db, main, settings  # noqa: E402

CONTRACT_PATH = ROOT / "API_CONTRACT.md"
JST = timezone(timedelta(hours=9))


class ContractTestCase(unittest.TestCase):
    """使い捨て DB で実装の応答を組み立て、契約の記載と突き合わせる。"""

    maxDiff = None

    @classmethod
    def setUpClass(cls):  # noqa: N802
        cls.contract = CONTRACT_PATH.read_text(encoding="utf-8")

    def setUp(self):  # noqa: N802
        self.tmp = Path(tempfile.mkdtemp(prefix="tanokami_contract_test_"))
        self.original_db = config.DB_PATH
        config.DB_PATH = self.tmp / "contract.db"
        db.init_db()

    def tearDown(self):  # noqa: N802
        config.DB_PATH = self.original_db
        import shutil

        shutil.rmtree(self.tmp, ignore_errors=True)

    def assertDocumented(self, keys, section_hint: str, label: str):
        """契約にキー名が載っていること。"""
        with settings.request_scope():
            for key in keys:
                self.assertIn(
                    str(key), self.contract,
                    f"{label} の応答キー '{key}' が API_CONTRACT.md に載っていない"
                    f"（{section_hint} を更新すること）",
                )

    def assertNodeKeysDocumented(self):
        """ノード応答の全キーが契約に載っていること。"""
        with settings.request_scope():
            device = db.get_device("soil-node-01")
            latest = db.latest_readings(["soil-node-01"]).get("soil-node-01")
            payload = main._node_payload(device, latest, 0, [])
        self.assertDocumented(payload.keys(), "§4.2", "ノード")


class TestNodePayloadContract(ContractTestCase):
    def test_all_node_keys_are_documented(self):
        self.assertNodeKeysDocumented()

    def test_interval_source_fields_are_documented(self):
        """案C で追加した周期の申告まわりが契約に載っていること。"""
        with settings.request_scope():
            device = db.get_device("soil-node-01")
            device = dict(device)
            device["reported_interval_minutes"] = 15
            device["reported_interval_at"] = int(datetime.now(JST).timestamp() * 1000)
            payload = main._node_payload(device, None, 0, [])
        for key in (
            "interval_minutes",
            "interval_source",
            "configured_interval_minutes",
            "reported_interval_minutes",
            "reported_interval_at",
        ):
            self.assertIn(key, payload, f"ノード応答に {key} が無い")
            self.assertIn(key, self.contract, f"契約 §4.2 に {key} が無い")


class TestAlertPayloadContract(ContractTestCase):
    def test_alert_keys_are_documented(self):
        """アラート応答の全キーが契約に載っていること（§4.4）。"""
        # アラートを 1 件作る
        with settings.request_scope():
            with db.connect() as conn:
                conn.execute(
                    """
                    INSERT INTO alerts (device_id, type, severity, title, detail, state,
                                        detected_at, updated_at, acknowledged_at, resolved_at,
                                        note, auto_resolved)
                    VALUES (?, 'comm_stop', '注意', 't', 'd', 'unconfirmed', ?, ?, NULL, NULL, NULL, 0)
                    """,
                    ("soil-node-01", main.now_ms(), main.now_ms()),
                )
            row = db.open_alert("soil-node-01", "comm_stop")
            device = db.get_device("soil-node-01")
            payload = main._alert_payload(row, device)
        self.assertEqual(
            set(payload.keys()),
            {
                "id", "device_id", "display_id", "type", "severity", "title", "detail",
                "state", "detected_at", "acknowledged_at", "resolved_at", "auto_resolved", "action",
            },
            f"アラート応答のキー集合が想定と違う: {sorted(payload.keys())}",
        )
        self.assertDocumented(payload.keys(), "§4.4", "アラート")


class TestSettingsPayloadContract(ContractTestCase):
    def test_settings_keys_are_documented(self):
        """`GET /settings` の応答キーが契約に載っていること（§4.8）。"""
        with settings.request_scope():
            payload = main._settings_payload()
        for key in ("farm", "thresholds", "crops", "meta"):
            self.assertIn(key, payload, f"/settings に {key} が無い")
            self.assertIn(key, self.contract, f"契約 §4.8 に {key} が無い")

    def test_threshold_keys_are_documented(self):
        """しきい値の変数名が契約に載っていること（固定値表記になっていないこと）。"""
        with settings.request_scope():
            limits = settings.thresholds()
        for key in limits:
            self.assertIn(
                key, self.contract,
                f"しきい値 '{key}' が契約に無い（§5.2 を変数名で書くこと）",
            )

    def test_farm_keys_are_documented(self):
        with settings.request_scope():
            farm = settings.farm_summary()
        for key in (
            "farm_name", "area_text", "planted_at", "farm_note",
            "default_crop", "interval_minutes", "units", "map_rows", "map_cols",
        ):
            self.assertIn(key, farm, f"farm に {key} が無い")
            self.assertIn(key, self.contract, f"契約 §4.8 に farm.{key} が無い")


class TestConstantsContract(ContractTestCase):
    def test_history_point_limit_is_documented(self):
        self.assertIn(
            str(main.MAX_HISTORY_POINTS), self.contract,
            "履歴の点数上限が契約に載っていない（§4.3）",
        )

    def test_text_field_limits_are_documented(self):
        for field, limit in main.TEXT_FIELD_LIMITS.items():
            self.assertIn(
                field, self.contract,
                f"テキスト項目 '{field}' の制限が契約に載っていない（§4.6）",
            )
            self.assertIn(
                str(limit), self.contract,
                f"'{field}' の上限 {limit} が契約に載っていない（§4.6）",
            )

    def test_max_batch_is_documented(self):
        self.assertIn(
            str(config.MAX_BATCH_READINGS), self.contract,
            "一括受信の上限が契約に載っていない（§4.1）",
        )

    def test_offline_interval_floor_is_documented(self):
        self.assertIn(
            str(config.OFFLINE_MIN_MINUTES), self.contract,
            "通信停止の下限分数が契約に載っていない（§5.2）",
        )


class TestWriteRoutesProtected(ContractTestCase):
    """書き込み系ルートに認証が付いていること（LESSON 3 の再発防止）。"""

    def test_every_write_route_requires_api_key(self):
        unprotected = []
        for route in main.app.routes:
            methods = getattr(route, "methods", None)
            if not methods or not (set(methods) & {"POST", "PATCH", "DELETE", "PUT"}):
                continue
            if not getattr(route, "path", "").startswith("/api"):
                continue
            names = []
            for dep in getattr(route, "dependencies", []):
                names.append(getattr(getattr(dep, "dependency", None), "__name__", str(dep)))
            if not any("require_api_key" in name for name in names):
                unprotected.append(f"{sorted(methods)} {route.path}")
        self.assertEqual(
            unprotected, [],
            f"認証が付いていない書き込みルート: {unprotected}",
        )


if __name__ == "__main__":
    unittest.main(verbosity=2)
