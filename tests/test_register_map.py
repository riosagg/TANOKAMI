"""レジスタマップの回帰テスト（サーバ不要・使い捨て DB）."""

from __future__ import annotations

import os
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

# テスト用の DB をリポジトリ外に置く（不変条件）
_TMP = tempfile.mkdtemp(prefix="tanokami_rm_test_")
os.environ["TANOKAMI_DB"] = str(Path(_TMP) / "rm_test.db")

import backend.app.config as config  # noqa: E402
import backend.app.db as db  # noqa: E402
import backend.app.register_map as register_map  # noqa: E402


def setUpModule() -> None:  # noqa: N802
    db.init_db()


class RegisterMapTestCase(unittest.TestCase):
    def setUp(self):  # noqa: N802
        self.device_id = "rm-test-01"
        with db.connect() as conn:
            conn.execute(
                "INSERT OR REPLACE INTO devices "
                "(device_id, display_id, interval_minutes, registered_at, active) "
                "VALUES (?, ?, 5, 0, 1)",
                (self.device_id, "rm-01"),
            )

    def tearDown(self):  # noqa: N802
        with db.connect() as conn:
            conn.execute("DELETE FROM register_maps WHERE device_id = ?", (self.device_id,))
            conn.execute(
                "DELETE FROM register_map_config WHERE device_id = ?", (self.device_id,)
            )
            conn.execute(
                "DELETE FROM sensor_parts WHERE device_id = ?", (self.device_id,)
            )
            conn.execute("DELETE FROM devices WHERE device_id = ?", (self.device_id,))


class TestRegisterMapCrud(RegisterMapTestCase):
    def test_unregistered_returns_none(self):
        self.assertIsNone(register_map.get_register_map(self.device_id))

    def test_save_and_get(self):
        entries = [
            {
                "register": 0,
                "metric_key": "soil_temperature_c",
                "scale": 0.1,
                "signed": True,
                "decimals": 1,
                "min_value": -40.0,
                "max_value": 80.0,
            },
            {
                "register": 1,
                "metric_key": "soil_moisture_pct",
                "scale": 0.1,
                "decimals": 1,
            },
        ]
        register_map.save_register_map(
            self.device_id, start_register=0, register_count=8, entries=entries
        )
        data = register_map.get_register_map(self.device_id)
        self.assertIsNotNone(data)
        self.assertEqual(data["config"]["start_register"], 0)
        self.assertEqual(data["config"]["register_count"], 8)
        self.assertEqual(len(data["entries"]), 2)
        self.assertEqual(data["entries"][0]["metric_key"], "soil_temperature_c")
        self.assertTrue(data["entries"][0]["signed"])
        self.assertAlmostEqual(data["entries"][0]["scale"], 0.1)

    def test_save_replaces_all(self):
        """保存は全体置換（D-21）。古い行が残らない。"""
        register_map.save_register_map(
            self.device_id, start_register=0, register_count=8,
            entries=[{"register": 0, "metric_key": "soil_temperature_c"}],
        )
        register_map.save_register_map(
            self.device_id, start_register=0, register_count=8,
            entries=[{"register": 2, "metric_key": "soil_ph"}],
        )
        data = register_map.get_register_map(self.device_id)
        self.assertEqual(len(data["entries"]), 1)
        self.assertEqual(data["entries"][0]["register"], 2)

    def test_delete(self):
        register_map.save_register_map(
            self.device_id, start_register=0, register_count=8,
            entries=[{"register": 0, "metric_key": "soil_temperature_c"}],
        )
        self.assertTrue(register_map.delete_register_map(self.device_id))
        self.assertIsNone(register_map.get_register_map(self.device_id))

    def test_delete_missing_returns_false(self):
        self.assertFalse(register_map.delete_register_map(self.device_id))


class TestConvertRegisters(RegisterMapTestCase):
    def _map(self):
        return {
            "config": {"start_register": 0, "register_count": 8, "preset_id": None},
            "entries": [
                {"register": 0, "metric_key": "soil_temperature_c", "scale": 0.1,
                 "signed": True, "unit": "°C", "decimals": 1,
                 "min_value": -40.0, "max_value": 80.0,
                 "reference_only": False, "ec_derived": False},
                {"register": 1, "metric_key": "soil_moisture_pct", "scale": 0.1,
                 "signed": False, "unit": "%", "decimals": 1,
                 "min_value": 0.0, "max_value": 100.0,
                 "reference_only": False, "ec_derived": False},
                {"register": 3, "metric_key": "salt_est_raw", "scale": 1.0,
                 "signed": False, "unit": None, "decimals": 0,
                 "min_value": None, "max_value": None,
                 "reference_only": True, "ec_derived": True},
            ],
        }

    def test_scale_and_decimals(self):
        values, details, errors = register_map.convert_registers(
            self._map(), [0x0190, 0x0140, 0x0000, 0x0190]
        )
        self.assertEqual(values["soil_temperature_c"], 40.0)   # 400 / 10
        self.assertEqual(values["soil_moisture_pct"], 32.0)    # 320 / 10
        self.assertEqual(values["salt_est_raw"], 400)
        self.assertEqual(errors, [])

    def test_signed_conversion(self):
        """0xFFDD = -35 → ÷10 = -3.5（負の温度）。"""
        values, details, _ = register_map.convert_registers(self._map(), [0xFFDD])
        self.assertAlmostEqual(values["soil_temperature_c"], -3.5, places=1)
        self.assertNotIn("soil_moisture_pct", values)  # 送っていない

    def test_missing_register_is_null(self):
        """読めなかったレジスタは None（0 埋めしない）。"""
        values, details, _ = register_map.convert_registers(self._map(), [None, 320])
        self.assertIsNone(values["soil_temperature_c"])
        self.assertFalse(any(d["register"] == 0 and d["raw"] == 0 for d in details))
        self.assertEqual(details[0]["quality"], "missing")

    def test_out_of_range(self):
        values, details, errors = register_map.convert_registers(self._map(), [900])
        self.assertEqual(values["soil_temperature_c"], 90.0)  # 値は保持
        self.assertTrue(errors)
        self.assertEqual(details[0]["quality"], "out_of_range")

    def test_reference_quality(self):
        values, details, _ = register_map.convert_registers(
            self._map(), [0, 0, 0, 400]
        )
        salt = [d for d in details if d["register"] == 3][0]
        self.assertEqual(salt["quality"], "ec_derived_reference_only")

    def test_unmapped_register_is_skipped(self):
        """マップに無いレジスタは無視する（エラーにしない）。"""
        values, details, errors = register_map.convert_registers(self._map(), [0, 0, 0, 0, 0])
        self.assertEqual(errors, [])
        self.assertEqual(len(details), 3)  # 0, 1, 3 のみ


if __name__ == "__main__":
    unittest.main(verbosity=2)
