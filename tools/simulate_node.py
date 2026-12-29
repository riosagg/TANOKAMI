#!/usr/bin/env python3
"""tools/simulate_node.py — ESP32 土壌ノード模擬（TANOKAMI 農業IoT）

`API_CONTRACT.md` §4.1 の `POST /api/v1/readings` に、現実的な土壌値を送る。
標準ライブラリ（urllib / json / math）のみ使用。pip install は不要。

値の生成モデル:
  - 地温   : 日内サイクル（深さで振幅が減る）＋数日周期のゆるい変化＋微小ノイズ
  - 水分   : 灌水イベントで上昇し、指数減衰で乾く（深いほどタウが長い）
  - EC     : 水分による希釈（乾くと上がる）＋数日周期のドリフト
  - pH     : ゆるいドリフト＋微小ノイズ（参考値）
  - N/P/K  : EC 由来の参考値（測れるノードだけ）。塩分は契約例どおり null（欠測）
  - 電池   : 時間とともに微減。`low_battery` シナリオでは 10〜17% に固定
  - Wi-Fi  : ノードごとの基準 RSSI ＋ノイズ

使用例:
    python tools/simulate_node.py --count 3 --dry-run
    python tools/simulate_node.py --device soil-node-01 --count 100 --interval 300 --rate 20
    python tools/simulate_node.py --device soil-node-01,soil-node-02 --scenario dry --count 5
    python tools/simulate_node.py --scenario wet --count 10 --interval 60
    python tools/simulate_node.py --backfill-hours 24 --interval 600

シナリオ: normal / dry / wet / low_battery / sensor_fault / offline
  offline は「通信できない」状態の再現で、値は作りますが POST しません（スキップ）。
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import sys
import time
import urllib.error
import urllib.request
from urllib.parse import urlsplit
from dataclasses import dataclass, field
from datetime import datetime, timedelta, timezone
from typing import Any

__version__ = "1.0.0"

# ---------------------------------------------------------------------------
# 定数
# ---------------------------------------------------------------------------

# zoneinfo/tzdata が入っていない環境でも動くよう、固定オフセットで扱う（契約 §1）。
JST = timezone(timedelta(hours=9), "JST")
ISO_FMT = "%Y-%m-%dT%H:%M:%S+09:00"

MEASUREMENT_KEYS = (
    "soil_temperature_c",
    "soil_moisture_pct",
    "soil_ec_us_cm",
    "soil_ph",
    "nitrogen_est_mg_kg",
    "phosphorus_est_mg_kg",
    "potassium_est_mg_kg",
    "salt_est_raw",
)

# mockup/field-data.js と mockup/sensors-page.js の profiles を正とする。
CROP_PARAMS: dict[str, dict[str, Any]] = {
    "spinach": {
        "label": "ほうれん草",
        "ec": 430.0,
        "ph": 6.45,
        "moisture_floor": 28.9,
        "moisture_gain": 3.4,
        "tau_hours": 9.0,
        "moist_ref": 31.2,
        "irrigation_hours": (5.5, 17.2),
        "moist_range": (30.0, 35.0),
        "ec_range": (300.0, 600.0),
        "ph_range": (6.3, 7.0),
    },
    "komatsuna": {
        "label": "小松菜",
        "ec": 480.0,
        "ph": 6.50,
        "moisture_floor": 30.1,
        "moisture_gain": 3.2,
        "tau_hours": 10.0,
        "moist_ref": 33.2,
        "irrigation_hours": (6.0, 18.0),
        "moist_range": (30.0, 38.0),
        "ec_range": (300.0, 700.0),
        "ph_range": (6.0, 7.0),
    },
    "lettuce": {
        "label": "リーフレタス",
        "ec": 540.0,
        "ph": 6.15,
        "moisture_floor": 34.1,
        "moisture_gain": 3.6,
        "tau_hours": 11.0,
        "moist_ref": 36.4,
        "irrigation_hours": (6.5, 17.5),
        "moist_range": (35.0, 45.0),
        "ec_range": (400.0, 800.0),
        "ph_range": (6.0, 7.0),
    },
}

# 12 台の圃場情報（mockup/field-data.js の 12 台と同一。co2 はこのセンサーに無い）。
NODE_META: dict[str, dict[str, Any]] = {
    "soil-node-01": dict(crop="spinach", depth_cm=10.0, battery_pct=82, rssi_dbm=-61,
                         moist=32.5, temp=18.6, ph=6.4, ec=420),
    "soil-node-02": dict(crop="spinach", depth_cm=10.0, battery_pct=79, rssi_dbm=-64,
                         moist=35.2, temp=18.9, ph=6.4, ec=405),
    "soil-node-03": dict(crop="spinach", depth_cm=10.0, battery_pct=88, rssi_dbm=-58,
                         moist=33.8, temp=18.4, ph=6.3, ec=388),
    "soil-node-04": dict(crop="spinach", depth_cm=10.0, battery_pct=74, rssi_dbm=-78,
                         moist=29.4, temp=17.8, ph=6.5, ec=None),
    "soil-node-05": dict(crop="spinach", depth_cm=12.0, battery_pct=68, rssi_dbm=-71,
                         moist=34.7, temp=18.7, ph=6.6, ec=455),
    "soil-node-06": dict(crop="spinach", depth_cm=12.0, battery_pct=91, rssi_dbm=-60,
                         moist=33.9, temp=18.5, ph=None, ec=None),
    "soil-node-07": dict(crop="komatsuna", depth_cm=10.0, battery_pct=76, rssi_dbm=-66,
                         moist=31.2, temp=18.1, ph=6.5, ec=470),
    "soil-node-08": dict(crop="komatsuna", depth_cm=10.0, battery_pct=84, rssi_dbm=-63,
                         moist=32.8, temp=18.3, ph=6.6, ec=455),
    "soil-node-09": dict(crop="komatsuna", depth_cm=10.0, battery_pct=71, rssi_dbm=-74,
                         moist=30.4, temp=17.9, ph=6.4, ec=510),
    "soil-node-10": dict(crop="komatsuna", depth_cm=12.0, battery_pct=90, rssi_dbm=-57,
                         moist=33.1, temp=18.2, ph=None, ec=None),
    "soil-node-11": dict(crop="lettuce", depth_cm=18.0, battery_pct=66, rssi_dbm=-69,
                         moist=36.4, temp=17.6, ph=6.2, ec=520),
    "soil-node-12": dict(crop="lettuce", depth_cm=18.0, battery_pct=80, rssi_dbm=-62,
                         moist=35.8, temp=17.8, ph=6.1, ec=540),
}

# 搭載センサー（mockup/field-data.js の sensors。co2 は除外）。
NODE_SENSORS: dict[str, tuple[str, ...]] = {
    "soil-node-01": ("moist", "temp", "ph", "ec"),
    "soil-node-02": ("moist", "temp", "ph", "ec"),
    "soil-node-03": ("moist", "temp", "ph", "ec"),
    "soil-node-04": ("moist", "temp", "ph"),
    "soil-node-05": ("moist", "temp", "ph", "ec"),
    "soil-node-06": ("moist", "temp"),
    "soil-node-07": ("moist", "temp", "ph", "ec", "n", "p", "k"),
    "soil-node-08": ("moist", "temp", "ph", "ec"),
    "soil-node-09": ("moist", "temp", "ph", "ec"),
    "soil-node-10": ("moist", "temp"),
    "soil-node-11": ("moist", "temp", "ph", "ec"),
    "soil-node-12": ("moist", "temp", "ph", "ec", "n", "p", "k"),
}

DEFAULT_SENSORS: tuple[str, ...] = ("moist", "temp", "ph", "ec")

SCENARIOS = ("normal", "dry", "wet", "low_battery", "sensor_fault", "offline")

SCENARIO_INFO: dict[str, dict[str, str]] = {
    "normal": {"label": "平常", "desc": "作物の目安範囲内。アラートは出ないのが正常。"},
    "dry": {"label": "乾燥", "desc": "水分が下限-5%を下回る。moist_low（注意）の確認用。"},
    "wet": {"label": "過湿", "desc": "水分が上限+5%を超える。moist_high（注意）の確認用。"},
    "low_battery": {"label": "電池低下", "desc": "電池 10〜17%。battery_low と low_battery フラグの確認用。"},
    "sensor_fault": {"label": "センサー異常", "desc": "sensor_ok=false + CRC_ERROR。crc_error フラグ／要確認の確認用。"},
    "offline": {"label": "通信断", "desc": "値を生成するが POST しない（送信スキップ）。"},
}


@dataclass
class ScenarioTweak:
    """シナリオごとの上書き条件。

    水分は「作物の目安範囲に対する目標値」で決める（乾燥 = 下限-7%、過湿 = 上限+6%）。
    こうすると作物ごとに範囲が違ってもアラート閾値を確実にまたげる。
    """

    moisture_target: str = "anchor"  # anchor（モックアップ値） / dry（下限-7） / wet（上限+6）
    moisture_gain_factor: float = 1.0
    moisture_tau_factor: float = 1.0
    extra_irrigation: tuple[float, ...] = ()
    temperature_delta: float = 0.0
    ec_factor: float = 1.0
    ph_delta: float = 0.0
    battery_pct: float | None = None
    sensor_fault: bool = False
    skip_send: bool = False


SCENARIO_TWEAKS: dict[str, ScenarioTweak] = {
    "normal": ScenarioTweak(moisture_gain_factor=0.75),
    "dry": ScenarioTweak(
        moisture_target="dry",
        moisture_gain_factor=0.40,
        moisture_tau_factor=1.5,
        temperature_delta=0.6,
        ec_factor=1.10,
        ph_delta=-0.05,
    ),
    "wet": ScenarioTweak(
        moisture_target="wet",
        moisture_gain_factor=1.45,
        extra_irrigation=(10.8, 21.6),
        temperature_delta=-0.5,
        ec_factor=0.88,
        ph_delta=0.04,
    ),
    "low_battery": ScenarioTweak(battery_pct=14.0),
    "sensor_fault": ScenarioTweak(sensor_fault=True),
    "offline": ScenarioTweak(skip_send=True),
}


# ---------------------------------------------------------------------------
# 小さなユーティリティ
# ---------------------------------------------------------------------------

def setup_stdio() -> None:
    """Windows の cp932 コンソールでも落ちないよう UTF-8 出力に切り替える。"""
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace")  # type: ignore[attr-defined]
        except (AttributeError, ValueError):
            pass


def iso(dt: datetime) -> str:
    """'2026-11-24T19:20:00+09:00'（契約 §1: オフセットを付ける）"""
    return dt.astimezone(JST).strftime(ISO_FMT)


def parse_datetime(text: str | None) -> datetime | None:
    if not text:
        return None
    raw = text.strip()
    if raw.endswith("Z"):
        raw = raw[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(raw.replace(" ", "T", 1))
    except ValueError:
        raise SystemExit(f"--now の形式が不正です: {text!r}（例: 2026-11-24T19:20:00+09:00）")
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=JST)
    return dt.astimezone(JST)


def clamp(value: float, low: float, high: float) -> float:
    return max(low, min(high, value))


def device_key(text: str) -> str:
    """'node-01' も 'soil-node-01' も同じデバイスとして扱う。"""
    raw = str(text).strip().lower()
    if not raw:
        return raw
    if raw.startswith("node-"):
        return f"soil-{raw}"
    return raw


def display_of(device_id: str) -> str:
    return device_id[len("soil-"):] if device_id.startswith("soil-") else device_id


def hash_unit(*parts: Any) -> float:
    """同じ引数なら常に同じ [0,1) の値（乱数を使わず再現性を保つ）。"""
    digest = hashlib.blake2b("|".join(str(p) for p in parts).encode("utf-8"), digest_size=8).digest()
    return int.from_bytes(digest, "big") / float(2 ** 64)


# ---------------------------------------------------------------------------
# 値の生成
# ---------------------------------------------------------------------------

class SoilSimulator:
    """1 台の ESP32 土壌ノードを模擬する。"""

    def __init__(
        self,
        device_id: str,
        scenario: str = "normal",
        *,
        now: datetime | None = None,
        noise_salt: str = "",
    ) -> None:
        self.device_id = device_key(device_id)
        if scenario not in SCENARIO_TWEAKS:
            raise ValueError(f"未知のシナリオ: {scenario}")
        self.scenario = scenario
        self.tweak = SCENARIO_TWEAKS[scenario]
        self.now = (now or datetime.now(JST)).astimezone(JST)
        self.meta = NODE_META.get(self.device_id, {})
        self.crop = self.meta.get("crop", "spinach")
        self.params = CROP_PARAMS[self.crop]
        self.depth_cm = float(self.meta.get("depth_cm", 10.0))
        self.sensors = NODE_SENSORS.get(self.device_id, DEFAULT_SENSORS)
        self.noise_salt = noise_salt
        self.phase_a = hash_unit(self.device_id, "phase-a", noise_salt) * math.tau
        self.phase_b = hash_unit(self.device_id, "phase-b", noise_salt) * math.tau

        # 基準値（モックアップの最終値に寄せる。無い項目は作物の既定値）
        self.base_ec = float(self.meta["ec"] if self.meta.get("ec") is not None else self.params["ec"])
        self.base_ph = float(self.meta["ph"] if self.meta.get("ph") is not None else self.params["ph"])
        self.base_battery = float(self.meta.get("battery_pct", 85))
        self.base_rssi = float(self.meta.get("rssi_dbm", -63))
        self.target_moist = self.meta.get("moist")
        self.target_temp = self.meta.get("temp")

        # 基準時刻（= 生成開始時）の水分アンカーを決める。
        #   normal: モックアップの最終値。ただし作物の目安範囲から外れる値は範囲内へ寄せる
        #           （「平常なのに毎回 moist_warn_low が出る」を避けるため）。
        #   dry   : 下限 -7% / wet : 上限 +6%（作物ごとの範囲差を吸収し、必ずアラート閾値をまたぐ）
        self.moisture_bias = 0.0
        self.temp_bias = 0.0
        low, high = self.params["moist_range"]
        anchor = float(self.target_moist) if self.target_moist is not None else self.params["moist_ref"]
        if self.tweak.moisture_target == "dry":
            anchor = low - 7.0
        elif self.tweak.moisture_target == "wet":
            anchor = high + 6.0
        else:
            # 日変化ぶんの余白（範囲幅の 35%）を残して範囲内に収める
            margin = max(0.5, (high - low) * 0.35)
            anchor = clamp(anchor, low + margin, high - margin)
        self.moisture_anchor = anchor
        self.moisture_bias = anchor - self._moisture_raw(self.now)
        if self.tweak.moisture_target == "anchor":
            # 灌水・乾燥の日内振幅で目安範囲をはみ出さないよう、7日分を試算して寄せる。
            # ノイズ（±0.22）と時刻の丸めぶんの余白 safety を確保する。
            safety = 0.8
            for _ in range(6):
                values = [
                    self._moisture_raw(self.now - timedelta(hours=hour)) + self.moisture_bias
                    for hour in range(0, 168)
                ]
                low_value = min(values)
                high_value = max(values)
                if low_value < low + safety:
                    delta = (low + safety) - low_value
                elif high_value > high - safety:
                    delta = (high - safety) - high_value
                else:
                    break
                self.moisture_bias += delta
                self.moisture_anchor += delta
        if self.target_temp is not None:
            self.temp_bias = float(self.target_temp) - self._temperature_raw(self.now)

    # -- 決定論的ノイズ -----------------------------------------------------

    def _noise(self, at: datetime, channel: str, amplitude: float = 1.0) -> float:
        unit = hash_unit(self.device_id, int(at.timestamp() // 60), channel, self.noise_salt)
        return (unit * 2.0 - 1.0) * amplitude

    def _day_float(self, at: datetime) -> float:
        return at.timestamp() / 86400.0 + 9.0 / 24.0  # ざっくり JST の日番号

    # -- 物理値 -------------------------------------------------------------

    def _moisture_raw(self, at: datetime, tweak: ScenarioTweak | None = None) -> float:
        p = self.params
        tw = self.tweak if tweak is None else tweak
        floor = p["moisture_floor"]
        gain = p["moisture_gain"] * tw.moisture_gain_factor
        tau = p["tau_hours"] * tw.moisture_tau_factor
        events = tuple(p["irrigation_hours"]) + tuple(tw.extra_irrigation)
        total = 0.0
        local = at.astimezone(JST)
        midnight = local.replace(hour=0, minute=0, second=0, microsecond=0)
        for day_offset in (-1, 0):
            day_start = midnight + timedelta(days=day_offset)
            for hour in events:
                event_at = day_start + timedelta(hours=hour)
                dt_hours = (local - event_at).total_seconds() / 3600.0
                if 0.0 <= dt_hours <= 96.0:
                    total += gain * math.exp(-dt_hours / tau)
        return floor + total

    def moisture(self, at: datetime) -> float:
        value = self._moisture_raw(at) + self.moisture_bias + self._noise(at, "moist", 0.22)
        return clamp(value, 0.0, 100.0)

    def _temperature_raw(self, at: datetime) -> float:
        local = at.astimezone(JST)
        hour = local.hour + local.minute / 60.0 + local.second / 3600.0
        amplitude = max(1.0, 3.0 - (self.depth_cm - 10.0) * 0.055)
        peak_hour = 15.0 + (self.depth_cm - 10.0) * 0.06
        diurnal = amplitude * math.sin(math.tau * (hour - (peak_hour - 6.0)) / 24.0)
        slow = 0.45 * math.sin(math.tau * self._day_float(at) / 3.7 + self.phase_b)
        return 18.0 + diurnal + slow

    def temperature(self, at: datetime) -> float:
        # 蒸発・太陽熱の影響で水分が少ないほど地温がやや高い（最大 +0.8℃）
        dry_bonus = max(0.0, (self.params["moist_ref"] - self.moisture(at)) * 0.09)
        value = (
            self._temperature_raw(at)
            + self.temp_bias
            + self.tweak.temperature_delta
            + min(dry_bonus, 0.8)
            + self._noise(at, "temp", 0.12)
        )
        return clamp(round(value, 1), -40.0, 80.0)

    def ec(self, at: datetime, moisture: float) -> float:
        dilution = 1.0 - 0.0075 * (moisture - self.params["moist_ref"])
        drift = 4.5 * math.sin(math.tau * self._day_float(at) / 9.0 + self.phase_a)
        value = self.base_ec * dilution * self.tweak.ec_factor + drift + self._noise(at, "ec", 3.0)
        return clamp(round(value), 0.0, 20000.0)

    def ph(self, at: datetime) -> float:
        drift = 0.09 * math.sin(math.tau * self._day_float(at) / 11.0 + self.phase_b)
        value = self.base_ph + drift + self.tweak.ph_delta + self._noise(at, "ph", 0.018)
        return clamp(round(value, 1), 3.0, 9.0)

    def battery(self, at: datetime) -> tuple[float, int]:
        hours_back = (self.now - at).total_seconds() / 3600.0
        if self.tweak.battery_pct is not None:
            pct = self.tweak.battery_pct + self._noise(at, "battery", 1.1)
        else:
            pct = self.base_battery + hours_back * 0.02 + self._noise(at, "battery", 0.35)
        pct = clamp(round(pct, 1), 0.0, 100.0)
        mv = int(round(3300 + 9.0 * pct))
        return pct, mv

    def rssi(self, at: datetime) -> int:
        value = self.base_rssi + self._noise(at, "rssi", 2.5)
        if self.tweak.sensor_fault:
            value -= 8.0
        return int(round(clamp(value, -100.0, -30.0)))

    # -- 計測値・ペイロード ------------------------------------------------

    def sample(self, at: datetime) -> dict[str, float | None]:
        moist = self.moisture(at)
        temp = self.temperature(at)
        ec_value = self.ec(at, moist)
        ph_value = self.ph(at)
        has = set(self.sensors)
        fault = self.tweak.sensor_fault

        values: dict[str, float | None] = {key: None for key in MEASUREMENT_KEYS}
        values["soil_moisture_pct"] = round(moist, 1) if "moist" in has else None
        values["soil_temperature_c"] = temp if "temp" in has else None
        if "ec" in has and not fault:
            values["soil_ec_us_cm"] = ec_value
        if "ph" in has and not fault:
            values["soil_ph"] = ph_value
        if "n" in has and not fault:
            values["nitrogen_est_mg_kg"] = round(ec_value * 0.19 + self._noise(at, "n", 2.0))
        if "p" in has and not fault:
            values["phosphorus_est_mg_kg"] = round(ec_value * 0.095 + self._noise(at, "p", 1.2))
        if "k" in has and not fault:
            values["potassium_est_mg_kg"] = round(ec_value * 0.25 + self._noise(at, "k", 2.2))
        # 塩分は契約 §4.1 の例と同じく「取れなかった項目 = null」として送らない。
        values["salt_est_raw"] = None
        return values

    def payload(
        self,
        at: datetime,
        sequence: int,
        *,
        boot_id: str,
        site_id: str = "field-01",
        sensor_id: str = "soil-rs485-01",
        firmware_version: str = "0.1.0",
        include_data_quality: bool = False,
        report_interval_minutes: int | None = None,
    ) -> dict[str, Any]:
        at = at.astimezone(JST)
        values = self.sample(at)
        battery_pct, battery_mv = self.battery(at)
        fault = self.tweak.sensor_fault

        payload: dict[str, Any] = {
            "schema_version": 1,
            "device_id": self.device_id,
            "site_id": site_id,
            "sensor_id": sensor_id,
            "boot_id": boot_id,
            "sequence": int(sequence),
            "timestamp": iso(at),
            **values,
            "sensor_ok": not fault,
            "wifi_rssi_dbm": self.rssi(at),
            "battery_mv": battery_mv,
            "battery_pct": battery_pct,
            "firmware_version": firmware_version,
            "errors": ["CRC_ERROR"] if fault else [],
        }
        # 実機ファームと同じく、実際に動いている周期を申告する（契約 §4.1・案C）。
        # サーバはこの値で通信停止を判定するため、模擬でも実態に合わせておく。
        if report_interval_minutes is not None:
            payload["interval_minutes"] = int(report_interval_minutes)
        if include_data_quality:
            dq: dict[str, str] = {}
            if values["soil_ph"] is not None:
                dq["soil_ph"] = "reference_only"
            for key in ("nitrogen_est_mg_kg", "phosphorus_est_mg_kg", "potassium_est_mg_kg"):
                if values[key] is not None:
                    dq[key] = "ec_derived_reference_only"
            payload["data_quality"] = dq
        return payload

    def describe(self) -> str:
        p = self.params
        moist_lo, moist_hi = p["moist_range"]
        return (
            f"{self.device_id}: crop={p['label']} ({self.crop}), 深さ{self.depth_cm:g}cm, "
            f"センサー={'/'.join(self.sensors)}, 水分目安 {moist_lo:g}–{moist_hi:g}%"
        )

    def scenario_plan(self) -> str:
        """このノード・シナリオで期待される状態を 1 行で返す。"""
        info = SCENARIO_INFO[self.scenario]
        ranges = self.params
        if self.scenario == "normal":
            return f"{info['label']}: 目安範囲内（水分 {ranges['moist_range'][0]:g}–{ranges['moist_range'][1]:g}% 付近）"
        if self.scenario == "dry":
            low = ranges["moist_range"][0]
            return f"{info['label']}: 水分が約 {low - 7:.0f}% 前後 → moist_low（注意）"
        if self.scenario == "wet":
            high = ranges["moist_range"][1]
            return f"{info['label']}: 水分が約 {high + 5:.0f}% 前後 → moist_high（注意）"
        if self.scenario == "low_battery":
            return f"{info['label']}: 電池 14% 前後 → battery_low（注意）＋ low_battery フラグ"
        if self.scenario == "sensor_fault":
            return f"{info['label']}: sensor_ok=false / CRC_ERROR → crc_error フラグ・要確認"
        return f"{info['label']}: 生成のみ（POST しない）"


# ---------------------------------------------------------------------------
# HTTP（urllib のみ）
# ---------------------------------------------------------------------------

USER_AGENT = f"tanokami-simulator/{__version__}"


def _headers(api_key: str | None) -> dict[str, str]:
    headers = {
        "Content-Type": "application/json; charset=utf-8",
        "Accept": "application/json",
        "User-Agent": USER_AGENT,
    }
    if api_key:
        headers["X-Api-Key"] = api_key
    return headers


class _NoKeyRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


_key_opener = urllib.request.build_opener(_NoKeyRedirect())


def request_json(
    url: str,
    payload: Any | None = None,
    *,
    method: str | None = None,
    timeout: float = 10.0,
    api_key: str | None = None,
) -> tuple[int | None, Any, str | None]:
    """1 回だけ HTTP する。-> (status, parsed_json_or_None, error_message)"""
    body = None
    if payload is not None:
        try:
            body = json.dumps(
                payload, ensure_ascii=False, allow_nan=False, separators=(",", ":")
            ).encode("utf-8")
        except (TypeError, ValueError) as exc:  # NaN/Inf など
            return None, None, f"JSON 化に失敗: {exc}"
    http_method = method or ("POST" if body is not None else "GET")
    key = api_key if http_method.upper() not in ("GET", "HEAD") else None
    if key:
        target = urlsplit(url)
        if target.scheme != "https" and not (target.scheme == "http" and target.hostname in ("localhost", "127.0.0.1", "::1")):
            return None, None, "鍵を送るには HTTPS または localhost を指定してください。"
    request = urllib.request.Request(url, data=body, headers=_headers(key), method=http_method)
    try:
        send = _key_opener.open if key else urllib.request.urlopen
        with send(request, timeout=timeout) as response:
            status = int(response.status)
            raw = response.read()
    except urllib.error.HTTPError as exc:
        status = int(exc.code)
        raw = exc.read() or b""
    except urllib.error.URLError as exc:
        return None, None, f"接続失敗: {exc.reason}"
    except (TimeoutError, OSError) as exc:
        return None, None, f"通信エラー: {exc}"

    text = raw.decode("utf-8", errors="replace")
    parsed: Any = None
    if text:
        try:
            parsed = json.loads(text)
        except json.JSONDecodeError:
            parsed = None
    return status, parsed, None


def _error_detail(body: Any, fallback: str) -> str:
    if isinstance(body, dict):
        detail = body.get("detail")
        if isinstance(detail, list):
            return "; ".join(str(item) for item in detail[:3])
        if detail:
            return str(detail)
    return fallback


def post_json_retry(
    url: str,
    payload: Any,
    *,
    retries: int = 3,
    timeout: float = 10.0,
    api_key: str | None = None,
    backoff: float = 0.4,
    sleep: Any = time.sleep,
) -> dict[str, Any]:
    """POST を再試行つきで送る。

    戻り値: {"kind": ok|duplicate|invalid|auth|failed, "status", "body", "attempts", "error"}
    5xx・接続失敗・タイムアウト・408/429 は指数バックオフで再試行する。
    """
    wait = backoff
    attempts = 0
    last_error = ""
    while True:
        attempts += 1
        status, body, error = request_json(url, payload, timeout=timeout, api_key=api_key)
        if error is None and status is not None and 200 <= status < 300:
            duplicate = bool(isinstance(body, dict) and body.get("duplicate"))
            return {
                "kind": "duplicate" if duplicate else "ok",
                "status": status,
                "body": body,
                "attempts": attempts,
                "error": "",
            }
        last_error = error or _error_detail(body, f"HTTP {status}")
        retryable = error is not None or status is None or status >= 500 or status in (408, 429)
        if not retryable or attempts > retries:
            if status == 401:
                kind = "auth"
            elif status == 422:
                kind = "invalid"
            else:
                kind = "failed"
            return {
                "kind": kind,
                "status": status,
                "body": body,
                "attempts": attempts,
                "error": last_error,
            }
        sleep(wait)
        wait = min(wait * 2.0, 8.0)


# ---------------------------------------------------------------------------
# 実行レポート
# ---------------------------------------------------------------------------

@dataclass
class RunReport:
    devices: list[str] = field(default_factory=list)
    scenario: str = "normal"
    mode: str = "live"
    sent: int = 0
    ok: int = 0
    duplicate: int = 0
    skipped: int = 0
    failed: int = 0
    retried: int = 0
    http_errors: dict[str, int] = field(default_factory=dict)
    first_error: str = ""
    started: float = field(default_factory=time.monotonic)
    per_device: dict[str, dict[str, int]] = field(default_factory=dict)

    def touch(self, device_id: str, field_name: str) -> None:
        bucket = self.per_device.setdefault(device_id, {"ok": 0, "duplicate": 0, "failed": 0, "skipped": 0})
        bucket[field_name] = bucket.get(field_name, 0) + 1

    def note_error(self, key: str) -> None:
        self.http_errors[key] = self.http_errors.get(key, 0) + 1

    def render(self, *, endpoint: str, dry_run: bool) -> str:
        elapsed = max(time.monotonic() - self.started, 1e-9)
        rate = self.sent / elapsed if elapsed > 0 else 0.0
        lines = [
            "",
            "=== 実行レポート ===",
            f"モード     : {self.mode}{'（dry-run: 送信しません）' if dry_run else ''}",
            f"シナリオ   : {self.scenario} — {SCENARIO_INFO[self.scenario]['label']}",
            f"対象ノード : {', '.join(self.devices)}",
            f"送信先     : {endpoint}",
        ]
        if dry_run:
            lines.append(f"生成件数   : {self.sent}")
        else:
            lines.append(
                f"送信件数   : {self.sent}（成功 {self.ok} / 重複 {self.duplicate} / "
                f"スキップ {self.skipped} / 失敗 {self.failed}）"
            )
            lines.append(f"所要時間   : {elapsed:.1f}s（{rate:.1f} 件/秒）")
            if self.retried:
                lines.append(f"再試行     : {self.retried} 回")
            if self.http_errors:
                detail = ", ".join(f"{key} x{count}" for key, count in sorted(self.http_errors.items()))
                lines.append(f"HTTP エラー: {detail}")
            if self.first_error:
                lines.append(f"最初の失敗 : {self.first_error}")
        if len(self.per_device) > 1:
            lines.append("ノード別   :")
            for device_id, bucket in sorted(self.per_device.items()):
                lines.append(
                    f"  {device_id}: 成功 {bucket.get('ok', 0)} / 重複 {bucket.get('duplicate', 0)} / "
                    f"スキップ {bucket.get('skipped', 0)} / 失敗 {bucket.get('failed', 0)}"
                )
        return "\n".join(lines)


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------

def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="simulate_node.py",
        description="ESP32 土壌ノード模擬。POST /api/v1/readings に現実的な測定値を送ります。",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=(
            "例:\n"
            "  python tools/simulate_node.py --count 3 --dry-run\n"
            "  python tools/simulate_node.py --device soil-node-01 --count 100 --interval 300 --rate 20\n"
            "  python tools/simulate_node.py --device soil-node-01,soil-node-02 --scenario dry --count 5\n"
            "  python tools/simulate_node.py --scenario offline --count 3\n"
            "  python tools/simulate_node.py --backfill-hours 24 --interval 600\n"
        ),
    )
    parser.add_argument("--device", action="append", metavar="ID",
                        help="対象ノード（soil-node-01 / node-01）。複数回指定・カンマ区切り可。既定: soil-node-01")
    parser.add_argument("--base-url", default=os.environ.get("TANOKAMI_BASE_URL", "http://127.0.0.1:8000"),
                        help="API のベース URL（既定: http://127.0.0.1:8000）")
    parser.add_argument("--scenario", choices=SCENARIOS, default="normal",
                        help="値のシナリオ（既定: normal）")
    parser.add_argument("--count", type=int, default=None,
                        help="送る件数（1 ノードあたり）。既定: live=1 / backfill=interval で割った件数")
    parser.add_argument("--interval", type=float, default=None,
                        help="記録の間隔（秒）。既定: live=300 / backfill=300")
    parser.add_argument("--rate", type=float, default=0.0,
                        help="送信レート上限（件/秒）。0 で無制限（backfill は既定 20）")
    parser.add_argument("--realtime", action="store_true",
                        help="--interval 秒ごとに実際に待って送る（実機の周期を再現したいとき）")
    parser.add_argument("--dry-run", action="store_true",
                        help="送信せず、生成した JSON とレポートだけ表示")
    parser.add_argument("--backfill-hours", type=float, default=0.0,
                        help="過去 N 時間ぶんをまとめて送る（タイムスタンプを遡らせる）")
    parser.add_argument("--boot-id", default=None,
                        help="boot_id を固定（再現・冪等用）。既定は実行ごとにランダム")
    parser.add_argument("--seq-start", type=int, default=1, help="sequence の開始値（既定 1）")
    parser.add_argument("--site-id", default="field-01")
    parser.add_argument("--sensor-id", default="soil-rs485-01")
    parser.add_argument("--firmware-version", default="0.1.0")
    parser.add_argument("--api-key", default=os.environ.get("TANOKAMI_DEVICE_KEY") or os.environ.get("TANOKAMI_API_KEY", ""),
                        help="この子機の送信鍵（TANOKAMI_DEVICE_KEY）。")
    parser.add_argument("--timeout", type=float, default=10.0, help="1 リクエストのタイムアウト秒（既定 10）")
    parser.add_argument("--retries", type=int, default=3, help="再試行回数（既定 3）")
    parser.add_argument("--now", default=None,
                        help="基準時刻（ISO8601）。backfill/dry-run の再現用。例: 2026-11-24T19:20:00+09:00")
    parser.add_argument("--include-data-quality", action="store_true",
                        help="data_quality（pH=reference_only 等）を明示的に付ける。"
                             "既定では付けない（サーバ側の判定を優先し、要校正・範囲外を隠さないため）")
    parser.add_argument("--quiet", action="store_true", help="進捗行を出さない")
    parser.add_argument("--list-scenarios", action="store_true", help="シナリオ一覧を表示して終了")
    return parser


def resolve_devices(raw: list[str] | None) -> list[str]:
    items: list[str] = []
    for entry in raw or []:
        for chunk in str(entry).replace(";", ",").split(","):
            key = device_key(chunk)
            if key and key not in items:
                items.append(key)
    return items or ["soil-node-01"]


def plan_times(count: int, interval: float, end: datetime) -> list[datetime]:
    """end を最後尾に、interval 秒刻みで過去へ count 件つくる。"""
    count = max(1, count)
    return [end - timedelta(seconds=interval * (count - 1 - index)) for index in range(count)]


def print_scenarios() -> None:
    print("シナリオ一覧:")
    for name in SCENARIOS:
        info = SCENARIO_INFO[name]
        print(f"  {name:<12} {info['label']:<6} {info['desc']}")


def main(argv: list[str] | None = None) -> int:
    setup_stdio()
    parser = build_parser()
    args = parser.parse_args(argv)

    if args.list_scenarios:
        print_scenarios()
        return 0

    devices = resolve_devices(args.device)
    endpoint = args.base_url.rstrip("/") + "/api/v1/readings"
    now = parse_datetime(args.now) or datetime.now(JST)
    dry_run = bool(args.dry_run)
    scenario = args.scenario
    backfill = args.backfill_hours > 0

    # 件数・間隔の既定値を決める
    interval = args.interval
    count = args.count
    if backfill:
        span = float(args.backfill_hours) * 3600.0
        if interval is None:
            interval = 300.0
        if count is None:
            count = max(1, int(round(span / interval)) + 1)
        if interval <= 0:
            parser.error("--interval は正の値で指定してください。")
    else:
        if count is None:
            count = 1
        if interval is None:
            interval = 300.0
    if count <= 0:
        parser.error("--count は 1 以上で指定してください。")
    if interval <= 0:
        parser.error("--interval は正の値（秒）で指定してください。")
    if args.seq_start < 0:
        parser.error("--seq-start は 0 以上で指定してください。")

    rate = args.rate
    if dry_run:
        rate = 0.0
    elif rate <= 0 and backfill:
        rate = 20.0

    # シミュレータを作る（boot_id は実行単位で共通。firmware の再起動に相当）
    boot_id = args.boot_id or f"b-{os.urandom(2).hex()}"
    sims = [
        SoilSimulator(device_id, scenario, now=now, noise_salt="")
        for device_id in devices
    ]
    report = RunReport(
        devices=devices,
        scenario=scenario,
        mode="backfill" if backfill else "live",
    )

    if not args.quiet:
        print(f"モード: {report.mode} / シナリオ: {scenario} ({SCENARIO_INFO[scenario]['label']})")
        print(f"送信先: {endpoint}")
        for sim in sims:
            print(f"  {sim.describe()}")
            print(f"    期待状態: {sim.scenario_plan()}")
        print(f"boot_id: {boot_id} / sequence: {args.seq_start}..{args.seq_start + count - 1}")
        if dry_run:
            print("dry-run: HTTP 送信は行いません。")
        print("")

    times = plan_times(count, interval, now)
    start_clock = time.monotonic()
    sent_records = 0
    # 全ノードを同時に模擬するので、各ノードの sequence は「インデックス」で振る。
    # （firmware の boot_id + sequence と同じ意味になる）
    for index in range(count):
        for sim in sims:
            if dry_run or backfill:
                at = times[index]
            else:
                at = datetime.now(JST)
            sequence = args.seq_start + index
            payload = sim.payload(
                at,
                sequence,
                boot_id=boot_id,
                site_id=args.site_id,
                sensor_id=args.sensor_id,
                firmware_version=args.firmware_version,
                include_data_quality=args.include_data_quality,
                report_interval_minutes=max(1, int(round(interval / 60.0))),
            )
            if backfill:
                # 過去分の投入では「受信時刻」も測定の数秒後として送る。
                # サーバが TANOKAMI_ALLOW_BACKFILL=1 なら受理され、stale 扱いにならない。
                # 未設定のサーバはこの項目を無視する（契約 §4.1 の任意項目）。
                payload["received_at"] = iso(at + timedelta(seconds=3))
            if sim.tweak.skip_send:
                report.sent += 1
                report.skipped += 1
                report.touch(sim.device_id, "skipped")
                if dry_run:
                    print(json.dumps(payload, ensure_ascii=False, indent=2))
                elif not args.quiet:
                    print(f"[skip] {sim.device_id} seq={sequence} （offline シナリオ: 送信しません）")
                continue

            if dry_run:
                report.sent += 1
                report.touch(sim.device_id, "ok")
                print(json.dumps(payload, ensure_ascii=False, indent=2))
                continue

            result = post_json_retry(
                endpoint,
                payload,
                retries=args.retries,
                timeout=args.timeout,
                api_key=args.api_key or None,
            )
            report.sent += 1
            sent_records += 1
            report.retried += max(0, int(result["attempts"]) - 1)
            kind = result["kind"]
            if kind in ("ok", "duplicate"):
                if kind == "ok":
                    report.ok += 1
                else:
                    report.duplicate += 1
                report.touch(sim.device_id, "ok" if kind == "ok" else "duplicate")
                if not args.quiet and (count <= 5 or sent_records % 25 == 0):
                    body = result.get("body") or {}
                    saved = body.get("saved") or [{}]
                    first_saved = saved[0] if isinstance(saved[0], dict) else {}
                    flags = first_saved.get("flags") or []
                    print(
                        f"[{kind}] {sim.device_id} seq={sequence} "
                        f"accepted={body.get('accepted')} flags={','.join(flags) or '-'}"
                    )
            else:
                report.failed += 1
                report.touch(sim.device_id, "failed")
                key = f"HTTP {result['status']}" if result.get("status") else "接続失敗"
                report.note_error(key)
                if not report.first_error:
                    report.first_error = f"{sim.device_id} seq={sequence}: {result['error']}"
                print(f"[{kind}] {sim.device_id} seq={sequence}: {result['error']}", file=sys.stderr)

            # レート制限（全体で rate 件/秒）
            if rate > 0:
                target = start_clock + sent_records / rate
                delay = target - time.monotonic()
                if delay > 0:
                    time.sleep(delay)

        if not dry_run and not backfill and args.realtime and index + 1 < count:
            time.sleep(max(0.0, interval))

    print(report.render(endpoint=endpoint, dry_run=dry_run))
    if dry_run:
        print("\nヒント: --dry-run を外すと実際に POST します。")
        return 0
    if report.failed:
        print("\n失敗があります。サーバ起動（python -m uvicorn backend.app.main:app --port 8000）と URL を確認してください。")
        return 1
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        print("\n中断しました。", file=sys.stderr)
        sys.exit(130)
