"""ファームウェアの検算を Python で固定するテスト（サーバ不要）.

`firmware/test_vectors.md` に書かれた検算を実行可能なテストにする。
実機が届いたときに「換算・CRC が正しいか」を最初に確かめる土台。

対象:
  - CRC16-Modbus の計算（要求フレーム・PDF の検定値）
  - レジスタ → 物理値の換算（符号付き16bit・スケール）
  - 測定範囲チェック（OUT_OF_RANGE）
  - 送信 JSON のキーと最悪長が PENDING_PAYLOAD_MAX に収まること

`soil_node.ino` の実装と同じ計算を Python で写して照合する。
**実装を変えたらこのテストも落ちる**ようにしてある（片方だけ直せない）。
"""

from __future__ import annotations

import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
INO = ROOT / "firmware" / "soil_node" / "soil_node.ino"


# ---------------------------------------------------------------------------
# ファームウェア実装の写し（soil_node.ino と同じ計算）
# ---------------------------------------------------------------------------

def modbus_crc16(data: bytes) -> int:
    """CRC16-Modbus（soil_node.ino の modbusCrc16 と同じ）。"""
    crc = 0xFFFF
    for byte in data:
        crc ^= byte
        for _ in range(8):
            if crc & 0x0001:
                crc = (crc >> 1) ^ 0xA001
            else:
                crc >>= 1
    return crc


def crc_wire(data: bytes) -> tuple[int, int]:
    """wire 順（下位バイト, 上位バイト）。Modbus RTU の送信順。"""
    crc = modbus_crc16(data)
    return crc & 0xFF, (crc >> 8) & 0xFF


def raw_to_int16(raw: int) -> int:
    """符号付き16bit（soil_node.ino の rawToInt16 と同じ）。"""
    return raw - 0x10000 if raw & 0x8000 else raw


def apply_calibration(regs: list[int]) -> dict[str, float | int]:
    """レジスタ8個 → 物理値（soil_node.ino の applyCalibration と同じ）。"""
    return {
        "soil_temperature_c": raw_to_int16(regs[0]) / 10.0,
        "soil_moisture_pct": regs[1] / 10.0,
        "soil_ec_us_cm": regs[2],
        "salt_est_raw": regs[3],
        "nitrogen_est_mg_kg": regs[4],
        "phosphorus_est_mg_kg": regs[5],
        "potassium_est_mg_kg": regs[6],
        "soil_ph": regs[7] / 10.0,
    }


def in_range(value: float, low: float, high: float) -> bool:
    return low <= value <= high


# 測定範囲（API_CONTRACT.md §3）
RANGES = {
    "soil_temperature_c": (-40.0, 80.0),
    "soil_moisture_pct": (0.0, 100.0),
    "soil_ec_us_cm": (0.0, 20000.0),
    "soil_ph": (3.0, 9.0),
    "nitrogen_est_mg_kg": (0.0, 2000.0),
    "phosphorus_est_mg_kg": (0.0, 2000.0),
    "potassium_est_mg_kg": (0.0, 2000.0),
    "salt_est_raw": (0.0, 20000.0),
}


def out_of_range_keys(values: dict[str, float | int]) -> list[str]:
    return [
        key for key, value in values.items()
        if key in RANGES and not in_range(float(value), *RANGES[key])
    ]


# ---------------------------------------------------------------------------
# テスト
# ---------------------------------------------------------------------------

class TestFirmwareCrc(unittest.TestCase):
    """CRC16-Modbus の検算（test_vectors.md §1 と同じ値）。"""

    def test_request_frame(self):
        # 本実装の要求フレーム: slave 0x02・FC03・開始 0x0000・8レジスタ
        low, high = crc_wire(bytes.fromhex("020300000008"))
        self.assertEqual((low, high), (0x44, 0x3F), "要求フレームの CRC が違う")

    def test_pdf_example_frame(self):
        # PDF 6ページの要求例（アドレス 0x00）
        low, high = crc_wire(bytes.fromhex("000300000008"))
        self.assertEqual((low, high), (0x45, 0xDD), "PDF 要求例の CRC が違う")

    def test_standard_check_value(self):
        # CRC-16/MODBUS の標準検定値: "123456789" → 0x4B37（wire = 37 4B）
        low, high = crc_wire(b"123456789")
        self.assertEqual((low, high), (0x37, 0x4B), "標準検定値と一致しない")

    def test_pdf_response_example(self):
        # PDF 7ページの応答例（アドレス 0x01・先頭4レジスタのみ）
        low, high = crc_wire(bytes.fromhex("010308FFDD016403200190"))
        self.assertEqual((low, high), (0xA7, 0xB5), "PDF 応答例の CRC が違う")

    def test_pdf_response_discrepancy_is_documented(self):
        """PDF の応答例の CRC は「8レジスタのフレーム」と一致しない（記録済み）。

        test_vectors.md §1「PDF 7ページの応答例の CRC について」に書いた
        不整合が、今もそのままであることを確認する。PDF が正しいと判断し直す
        場合は、このテストと文書を同時に直すこと。
        """
        # 8レジスタ分のフレーム（アドレス 0x01・データ長 0x10）
        full_frame = bytes.fromhex(
            "010310FFDD0164032001900164016401640046")
        low, high = crc_wire(full_frame)
        self.assertNotEqual((low, high), (0xA7, 0xB5),
                            "8レジスタのフレームが PDF の CRC と一致してしまった（記録の前提が崩れた）")

    def test_expected_slave02_response(self):
        """slave 0x02・8レジスタ応答の期待 CRC（実機照合用・test_vectors.md §1）。"""
        response = bytes.fromhex(
            "020310FFDD0164032001900164016401640046")
        low, high = crc_wire(response)
        self.assertEqual((low, high), (0x34, 0xD4),
                         "実機照合用の期待 CRC が変わった（test_vectors.md と不一致）")


class TestFirmwareConversion(unittest.TestCase):
    """レジスタ → 物理値の換算（test_vectors.md §2 と同じ値）。"""

    def test_pdf_example_values(self):
        """PDF 7ページの応答例（8レジスタ）を換算した値。"""
        regs = [0xFFDD, 0x0164, 0x0320, 0x0190, 0x0164, 0x0164, 0x0164, 0x0046]
        values = apply_calibration(regs)
        self.assertAlmostEqual(values["soil_temperature_c"], -3.5, places=1, msg="温度")
        self.assertAlmostEqual(values["soil_moisture_pct"], 35.6, places=1, msg="水分")
        self.assertEqual(values["soil_ec_us_cm"], 800, "EC")
        self.assertEqual(values["salt_est_raw"], 400, "塩分")
        self.assertEqual(values["nitrogen_est_mg_kg"], 356, "N")
        self.assertEqual(values["phosphorus_est_mg_kg"], 356, "P")
        self.assertEqual(values["potassium_est_mg_kg"], 356, "K")
        self.assertAlmostEqual(values["soil_ph"], 7.0, places=1, msg="pH")

    def test_temperature_boundaries(self):
        """符号付き16bit の境界（test_vectors.md §2）。"""
        cases = [
            (0xFFDD, -35, -3.5),
            (0xFE70, -400, -40.0),  # 測定下限
            (0x0000, 0, 0.0),
            (0x0500, 1280, 128.0),  # 測定範囲外
            (0x0320, 800, 80.0),    # 測定上限
        ]
        for raw, expected_int, expected_float in cases:
            self.assertEqual(raw_to_int16(raw), expected_int, f"raw=0x{raw:04X} の符号付き変換")
            values = apply_calibration([raw, 0, 0, 0, 0, 0, 0, 0])
            self.assertAlmostEqual(float(values["soil_temperature_c"]), expected_float, places=1,
                                   msg=f"raw=0x{raw:04X} の換算")

    def test_moisture_and_ph_scale(self):
        """水分・pH は ÷10 のスケール。"""
        values = apply_calibration([0, 0x03E8, 0, 0, 0, 0, 0, 0x0032])
        self.assertAlmostEqual(values["soil_moisture_pct"], 100.0, places=1)
        self.assertAlmostEqual(values["soil_ph"], 5.0, places=1)

    def test_ec_npk_salt_are_raw(self):
        """EC・N/P/K・塩分はスケールしない（レジスタ値そのまま）。"""
        values = apply_calibration([0, 0, 20000, 20000, 2000, 2000, 2000, 0])
        self.assertEqual(values["soil_ec_us_cm"], 20000)
        self.assertEqual(values["salt_est_raw"], 20000)
        self.assertEqual(values["nitrogen_est_mg_kg"], 2000)
        self.assertEqual(values["phosphorus_est_mg_kg"], 2000)
        self.assertEqual(values["potassium_est_mg_kg"], 2000)


class TestFirmwareOutOfRange(unittest.TestCase):
    """測定範囲チェック（test_vectors.md §2 の表）。"""

    def test_all_in_range(self):
        regs = [0x0164, 0x0164, 0x0320, 0x0190, 0x0164, 0x0164, 0x0164, 0x0046]
        self.assertEqual(out_of_range_keys(apply_calibration(regs)), [],
                         "正常値で範囲外と判定された")

    def test_temperature_above_range(self):
        # 0x0600 = 1536 → 153.6 ℃（範囲上限 80 を超える）
        values = apply_calibration([0x0600, 0, 0, 0, 0, 0, 0, 0])
        self.assertIn("soil_temperature_c", out_of_range_keys(values))
        # **値は保持したまま**エラーで知らせる（0 埋めしない）
        self.assertAlmostEqual(float(values["soil_temperature_c"]), 153.6, places=1)

    def test_moisture_above_range(self):
        # 0x03E9 = 1001 → 100.1 %
        values = apply_calibration([0, 0x03E9, 0, 0, 0, 0, 0, 0])
        self.assertIn("soil_moisture_pct", out_of_range_keys(values))
        self.assertAlmostEqual(float(values["soil_moisture_pct"]), 100.1, places=1)

    def test_ec_above_range(self):
        # 0x4E21 = 20001
        values = apply_calibration([0, 0, 0x4E21, 0x4E21, 0, 0, 0, 0])
        keys = out_of_range_keys(values)
        self.assertIn("soil_ec_us_cm", keys)
        self.assertIn("salt_est_raw", keys)

    def test_ph_above_range(self):
        # 0x0096 = 150 → 15.0 pH
        values = apply_calibration([0, 0, 0, 0, 0, 0, 0, 0x0096])
        self.assertIn("soil_ph", out_of_range_keys(values))

    def test_npk_above_range(self):
        # 0x07D1 = 2001
        values = apply_calibration([0, 0, 0, 0, 0x07D1, 0x07D1, 0x07D1, 0])
        keys = out_of_range_keys(values)
        self.assertIn("nitrogen_est_mg_kg", keys)
        self.assertIn("phosphorus_est_mg_kg", keys)
        self.assertIn("potassium_est_mg_kg", keys)


class TestFirmwarePayload(unittest.TestCase):
    """送信 JSON の検算（test_vectors.md §3）。"""

    # ファームが送るキー（20個）。増減したら test_vectors.md も直すこと。
    EXPECTED_KEYS = {
        "schema_version", "device_id", "site_id", "sensor_id", "boot_id",
        "sequence", "timestamp", "soil_temperature_c", "soil_moisture_pct",
        "soil_ec_us_cm", "soil_ph", "nitrogen_est_mg_kg",
        "phosphorus_est_mg_kg", "potassium_est_mg_kg", "salt_est_raw",
        "sensor_ok", "wifi_rssi_dbm", "firmware_version", "interval_minutes", "errors",
    }

    def build_payload(self, values: dict[str, float | int], **overrides) -> dict:
        payload = {
            "schema_version": 1,
            "device_id": "soil-node-01",
            "site_id": "field-01",
            "sensor_id": "soil-rs485-01",
            "boot_id": "b-1a2b",
            "sequence": 1,
            "timestamp": "2026-11-24T19:28:13+09:00",
            **values,
            "sensor_ok": True,
            "wifi_rssi_dbm": -60,
            "firmware_version": "0.1.0",
            "interval_minutes": 5,
            "errors": [],
        }
        payload.update(overrides)
        return payload

    def test_payload_has_expected_keys(self):
        regs = [0xFFDD, 0x0164, 0x0320, 0x0190, 0x0164, 0x0164, 0x0164, 0x0046]
        payload = self.build_payload(apply_calibration(regs))
        self.assertEqual(set(payload.keys()), self.EXPECTED_KEYS,
                         "送信 JSON のキーが test_vectors.md と違う")

    def test_payload_is_valid_json(self):
        regs = [0xFFDD, 0x0164, 0x0320, 0x0190, 0x0164, 0x0164, 0x0164, 0x0046]
        payload = self.build_payload(apply_calibration(regs))
        text = json.dumps(payload, ensure_ascii=False, separators=(",", ":"))
        self.assertEqual(json.loads(text), payload, "JSON として往復できない")

    def test_worst_case_fits_ring_buffer(self):
        """**真の最悪長**が PENDING_PAYLOAD_MAX に収まる（test_vectors.md §3）。

        boot_id はファームの `makeBootId()` が `b-%08x%08x` で作るため 18文字固定。
        sequence は ESP32 の `unsigned long`（32bit）で最大 4294967295（10桁）。

        **最悪条件は「測定範囲外の生値」**。RS485 のバスノイズやセンサー内部異常で
        レジスタが `0xFFFF` / `0x8000` を返すと、換算後の桁数が増える:

          - 温度 `0x8000` → int16 = -32768 → -3276.8 ℃（6文字 + 符号 + 小数点）
          - 水分 `0xFFFF` → 6553.5 %（範囲外だが**値は保持**する設計）
          - pH   `0xFFFF` → 6553.5
          - N/P/K `0xFFFF` → 65535（5桁）

        これらが同時に起きると 526 バイトになり、512 バイトを超える。
        """
        worst_regs = [0x8000] + [0xFFFF] * 7  # 温度は符号ビットのみ、他は全ビット
        worst = self.build_payload(
            apply_calibration(worst_regs),
            sequence=4294967295,
            boot_id="b-ffffffffffffffff",
            errors=["CRC_ERROR", "TIMEOUT", "OUT_OF_RANGE"],
            interval_minutes=1440,
            wifi_rssi_dbm=-120,
        )
        # Match the firmware's fixed two decimals (Python JSON would strip the zeros).
        soil = json.dumps(worst, ensure_ascii=False, separators=(",", ":"))
        text = soil[:-1] + ',"sensor_values":{"illuminance":54612.50,"air-temp":130.00,"air-rh":100.00}}'
        size = len(text.encode("utf-8"))

        # 実際の上限値をファームのソースから読む（値を二重管理しない）
        source = INO.read_text(encoding="utf-8")
        match = re.search(r"PENDING_PAYLOAD_MAX\s*=\s*(\d+)", source)
        self.assertIsNotNone(match, "PENDING_PAYLOAD_MAX が見つからない")
        limit = int(match.group(1))

        # strncpy(dst, src, limit - 1) なので、終端 '\0' を除いた limit-1 が実質上限
        self.assertLessEqual(
            size, limit - 1,
            f"最悪長 {size} バイトが PENDING_PAYLOAD_MAX-1（{limit - 1}）を超えた。"
            f"この JSON は pendingPush() で『payload too long, dropped』となり"
            f"**計測値が失われる**。PENDING_PAYLOAD_MAX を {size + 1} 以上に上げること",
        )

    def test_range_out_values_are_kept(self):
        """範囲外でも値は保持する（0 埋めしない）。不変条件の確認。"""
        # 0x8000 の温度は範囲外だが、値は -3276.8 のまま
        values = apply_calibration([0x8000] + [0xFFFF] * 7)
        self.assertAlmostEqual(float(values["soil_temperature_c"]), -3276.8, places=1)
        self.assertIn("soil_temperature_c", out_of_range_keys(values))
        # 欠測（null）とは区別される
        self.assertIsNotNone(values["soil_temperature_c"])

    def test_missing_values_are_null(self):
        """欠測は null（0 埋めしない）。不変条件の確認。"""
        values = {key: None for key in RANGES}
        payload = self.build_payload(values, sensor_ok=False, errors=["TIMEOUT"])
        for key in RANGES:
            self.assertIsNone(payload[key], f"{key} が null でない（0 埋めしている）")
        self.assertFalse(payload["sensor_ok"])


class TestFirmwareSourceConsistency(unittest.TestCase):
    """`soil_node.ino` の定数が期待値と一致することを確認する。

    ファームだけを書き換えて、このテストと test_vectors.md を直し忘れるのを防ぐ。
    """

    def setUp(self):  # noqa: N802
        self.source = INO.read_text(encoding="utf-8")
        self.config = (INO.parent / "config.h").read_text(encoding="utf-8")

    def test_firmware_exists(self):
        self.assertTrue(INO.exists(), f"ファームウェアが見つからない: {INO}")

    def test_pending_payload_limit(self):
        match = re.search(r"PENDING_PAYLOAD_MAX\s*=\s*(\d+)", self.source)
        self.assertIsNotNone(match, "PENDING_PAYLOAD_MAX が見つからない")
        limit = int(match.group(1))
        # 最悪 526 バイト + 終端 '\0' = 527 が最低線
        self.assertGreaterEqual(
            limit, 527,
            f"PENDING_PAYLOAD_MAX={limit} は最悪 526 バイトに足りない（計測値が失われる）",
        )
        # Each frame has its own NVS blob and the bank is committed last.
        self.assertLessEqual(limit, 3800)
        save = self.source.split("bool pendingPersist() {", 1)[1].split("void pendingRestore()", 1)[0]
        self.assertLess(save.index("putBytes"), save.index('putUChar("qstate"'))
    def test_register_count(self):
        # config.h で #define MODBUS_REG_COUNT 8 となっている
        match = re.search(r"#define\s+MODBUS_REG_COUNT\s+(\d+)", self.source + self.config)
        self.assertIsNotNone(match, "MODBUS_REG_COUNT が見つからない")
        self.assertEqual(int(match.group(1)), 8, "レジスタ数が 8 でない")

    def test_slave_address(self):
        # config.h で #define MODBUS_SLAVE_ADDR 0x02 となっている
        match = re.search(r"#define\s+MODBUS_SLAVE_ADDR\s+(0x[0-9A-Fa-f]+|\d+)",
                          self.source + self.config)
        self.assertIsNotNone(match, "スレーブアドレスが見つからない")
        raw = match.group(1)
        value = int(raw, 16) if raw.lower().startswith("0x") else int(raw)
        self.assertEqual(value, 2, "スレーブアドレスが 0x02 でない（要求フレームの CRC が変わる）")

    def test_crc_polynomial_matches_python(self):
        """実装の CRC 多項式が Python 側と一致する。"""
        self.assertIn("0xA001", self.source, "CRC 多項式 0xA001 が見つからない")
        self.assertIn("0xFFFF", self.source, "CRC 初期値 0xFFFF が見つからない")

    def test_conversion_uses_int16_cast(self):
        """温度の変換が int16_t キャストであること（符号なしで計算していない）。"""
        self.assertIn("(int16_t)raw", self.source,
                      "rawToInt16 が int16_t キャストを使っていない（負温度が壊れる）")

    def test_conversion_divisors(self):
        """温度・水分・pH が ÷10、EC/NPK/塩分がそのままであること。"""
        self.assertIn("rawToInt16(regs[0]) / 10.0f", self.source, "温度の換算が違う")
        self.assertIn("(float)regs[1] / 10.0f", self.source, "水分の換算が違う")
        self.assertIn("r->ecUsCm = regs[2]", self.source, "EC の換算が違う")
        self.assertIn("(float)regs[7] / 10.0f", self.source, "pH の換算が違う")


if __name__ == "__main__":
    unittest.main(verbosity=2)
