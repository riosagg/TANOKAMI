"""TANOKAMI 農業IoT — 設定・定数・カタログ.

7-in-1 土壌センサー（RS485 / Modbus RTU）の仕様と、
モックアップ（mockup/）の表示定義を 1 か所に集約する。
数値の根拠は API_CONTRACT.md §3 / §5 を参照。
"""

from __future__ import annotations

import json
import os
from pathlib import Path

# ---------------------------------------------------------------------------
# パス・実行環境
# ---------------------------------------------------------------------------

ROOT = Path(__file__).resolve().parents[2]
MOCKUP_DIR = ROOT / "mockup"
DATA_DIR = Path(os.environ.get("TANOKAMI_DATA_DIR", ROOT / "backend" / "data"))
DB_PATH = Path(os.environ.get("TANOKAMI_DB", DATA_DIR / "tanokami.db"))

APP_VERSION = "1.0.0"
SCHEMA_VERSION = 1
FARM_NAME = "第一圃場"
TZ_NAME = "Asia/Tokyo"

# デモ用バックフィル（過去分の履歴投入）許可。
# 通常運用では timestamp を ±24h でクランプするが、
# TANOKAMI_ALLOW_BACKFILL=1 のときだけクランプせず、過去の測定時刻をそのまま保存する。
ALLOW_BACKFILL = os.environ.get("TANOKAMI_ALLOW_BACKFILL", "0").strip() in ("1", "true", "TRUE", "yes")
BACKFILL_MAX_DAYS = 31

# 監視系アラート（通信停止・電池・校正期限）の定期評価間隔（秒）
MONITOR_INTERVAL_SECONDS = 60

# ノードのオフライン判定: max(OFFLINE_INTERVAL_FACTOR * interval, OFFLINE_MIN_MINUTES)
OFFLINE_INTERVAL_FACTOR = 3
OFFLINE_MIN_MINUTES = 15
DEFAULT_INTERVAL_MINUTES = 5
MAX_BATCH_READINGS = 500
DUPLICATE_WINDOW_HOURS = 72

# ---------------------------------------------------------------------------
# 計測項目カタログ
# ---------------------------------------------------------------------------

# key -> 定義。order は API / UI の並び順。
MEASUREMENTS: dict[str, dict] = {
    "soil_temperature_c": {
        "label": "土壌温度", "unit": "°C", "decimals": 1, "order": 10,
        "register": 0x0000, "scale": 0.1, "signed": True,
        "min": -40.0, "max": 80.0, "reference_only": False,
        "short": "temp",
    },
    "soil_moisture_pct": {
        "label": "土壌水分", "unit": "%", "decimals": 1, "order": 20,
        "register": 0x0001, "scale": 0.1, "signed": False,
        "min": 0.0, "max": 100.0, "reference_only": False,
        "short": "moist",
    },
    "soil_ec_us_cm": {
        "label": "EC", "unit": "µS/cm", "decimals": 0, "order": 30,
        "register": 0x0002, "scale": 1.0, "signed": False,
        "min": 0.0, "max": 20000.0, "reference_only": False,
        "short": "ec",
    },
    "soil_ph": {
        "label": "pH", "unit": "pH", "decimals": 1, "order": 40,
        "register": 0x0007, "scale": 0.1, "signed": False,
        "min": 3.0, "max": 9.0, "reference_only": True,
        "short": "ph",
    },
    "nitrogen_est_mg_kg": {
        "label": "窒素 N", "unit": "mg/kg", "decimals": 0, "order": 50,
        "register": 0x0004, "scale": 1.0, "signed": False,
        "min": 0.0, "max": 2000.0, "reference_only": True, "ec_derived": True,
        "short": "n",
    },
    "phosphorus_est_mg_kg": {
        "label": "リン P", "unit": "mg/kg", "decimals": 0, "order": 60,
        "register": 0x0005, "scale": 1.0, "signed": False,
        "min": 0.0, "max": 2000.0, "reference_only": True, "ec_derived": True,
        "short": "p",
    },
    "potassium_est_mg_kg": {
        "label": "カリウム K", "unit": "mg/kg", "decimals": 0, "order": 70,
        "register": 0x0006, "scale": 1.0, "signed": False,
        "min": 0.0, "max": 2000.0, "reference_only": True, "ec_derived": True,
        "short": "k",
    },
    "salt_est_raw": {
        "label": "塩分", "unit": "", "decimals": 0, "order": 80,
        "register": 0x0003, "scale": 1.0, "signed": False,
        "min": 0.0, "max": 20000.0, "reference_only": True, "ec_derived": True,
        "short": "salt",
    },
}

MEASUREMENT_KEYS: tuple[str, ...] = tuple(
    k for k, _ in sorted(MEASUREMENTS.items(), key=lambda kv: kv[1]["order"])
)

# モックアップ（mockup/field-data.js）の sensorTypes 順に合わせたキー対応
SENSOR_TYPE_BY_KEY = {
    "soil_moisture_pct": "moist",
    "soil_temperature_c": "temp",
    "soil_ph": "ph",
    "soil_ec_us_cm": "ec",
    "nitrogen_est_mg_kg": "n",
    "phosphorus_est_mg_kg": "p",
    "potassium_est_mg_kg": "k",
    "salt_est_raw": "salt",
}
KEY_BY_SENSOR_TYPE = {v: k for k, v in SENSOR_TYPE_BY_KEY.items()}

# mockup の values で使う短縮キー ← 測定項目キー
SHORT_TO_LONG = {defn["short"]: key for key, defn in MEASUREMENTS.items()}
LONG_TO_SHORT = {key: defn["short"] for key, defn in MEASUREMENTS.items()}

# ---------------------------------------------------------------------------
# 品質フラグ語彙（重い順）
# ---------------------------------------------------------------------------

QUALITY_FLAGS = (
    "crc_error",
    "out_of_range",
    "stale",
    "calibration_expired",
    "low_battery",
    "ec_derived_reference_only",
    "reference_only",
    "unverified",
)

QUALITY_FLAG_LABELS = {
    "ok": "正常",
    "reference_only": "参考値",
    "ec_derived_reference_only": "EC由来の参考値",
    "out_of_range": "範囲外",
    "crc_error": "CRC異常",
    "stale": "古いデータ",
    "low_battery": "電池低下",
    "calibration_expired": "校正期限切れ",
    "unverified": "未検証",
}

# バケット品質の深刻度（数値が大きいほど悪い）
QUALITY_SEVERITY = {
    "ok": 0,
    "unverified": 1,
    "reference_only": 2,
    "ec_derived_reference_only": 2,
    "low_battery": 3,
    "calibration_expired": 3,
    "stale": 4,
    "out_of_range": 5,
    "crc_error": 6,
}

BAD_NODE_FLAGS = {"crc_error", "out_of_range", "stale", "low_battery"}

# ---------------------------------------------------------------------------
# 作物プロファイル（mockup/sensors.html の profiles と同一値）
# ---------------------------------------------------------------------------

CROP_PROFILES: dict[str, dict] = {
    "spinach": {
        "label": "ほうれん草",
        "required": ["moist", "temp", "ph"],
        "recommended": ["ec"],
        "ranges": {"moist": (30.0, 35.0), "temp": (15.0, 22.0), "ph": (6.3, 7.0), "ec": (300.0, 600.0)},
    },
    "komatsuna": {
        "label": "小松菜",
        "required": ["moist", "temp"],
        "recommended": ["ph", "ec"],
        "ranges": {"moist": (30.0, 38.0), "temp": (15.0, 22.0), "ph": (6.0, 7.0), "ec": (300.0, 700.0)},
    },
    "lettuce": {
        "label": "リーフレタス",
        "required": ["moist", "temp", "ec"],
        "recommended": ["ph"],
        "ranges": {"moist": (35.0, 45.0), "temp": (15.0, 22.0), "ph": (6.0, 7.0), "ec": (400.0, 800.0)},
    },
}

DEFAULT_CROP = "spinach"

# ---------------------------------------------------------------------------
# アラート判定のしきい値（API_CONTRACT.md §5.2）
# ---------------------------------------------------------------------------

ALERT_TYPES = (
    "comm_stop",
    "moist_low",
    "moist_warn_low",
    "moist_high",
    "ec_out",
    "ph_out",
    "battery_low",
    "cal_expired",
)

# 計測値から判定するアラート（readings 受信時に評価）
MEASUREMENT_TYPES = ("moist_low", "moist_warn_low", "moist_high", "ec_out", "ph_out")

# 計測値に依存しない監視系アラート（定期ループ / run-monitor で評価）
HEALTH_TYPES = ("comm_stop", "battery_low", "cal_expired")

ALERT_TITLES = {
    "comm_stop": "通信が停止",
    "moist_low": "土壌水分が下限を下回る",
    "moist_warn_low": "土壌水分が下限未満",
    "moist_high": "土壌水分が上限を上回る",
    "ec_out": "ECが目安範囲外",
    "ph_out": "pHが目安範囲外",
    "battery_low": "電池残量の低下",
    "cal_expired": "校正期限の超過",
}

ALERT_SEVERITY = {
    "comm_stop": "注意",
    "moist_low": "注意",
    "moist_warn_low": "情報",
    "moist_high": "注意",
    "ec_out": "情報",
    "ph_out": "情報",
    "battery_low": "情報",
    "cal_expired": "情報",
}

ALERT_ACTIONS = {
    "comm_stop": "子機の電源とアンテナを確認し、再同期を試してください。改善しない場合は設置位置の電波状況を確認します。",
    "moist_low": "測定位置の土の状態を確かめ、直近の水分の推移と見比べてください。",
    "moist_warn_low": "前後の測定値と比べて、下限を下回った状態が続いているか確認してください。",
    "moist_high": "測定位置の土の状態と、水分が上限を超えた時刻を確認してください。",
    "ec_out": "ECの推移と同じ時間帯の土壌水分を見比べてください。ECだけでは肥料の過不足は分かりません。",
    "ph_out": "土壌pHは参考値です。測定の推移と、最後に校正した日を確認してください。",
    "battery_low": "電池残量が低下しています。交換時期を計画してください。",
    "cal_expired": "画面の期限は登録した校正日から計算した目安です。機器の説明書で校正方法を確認してください。",
}

# 水分: 下限-5 未満で moist_low、下限-5〜下限で moist_warn_low、上限+5 超で moist_high
MOIST_MARGIN_PCT = 5.0
EC_OUT_LOW_FACTOR = 0.8
EC_OUT_HIGH_FACTOR = 1.3
PH_OUT_MARGIN = 0.3
BATTERY_LOW_WARN_PCT = 30.0
BATTERY_LOW_CRIT_PCT = 20.0
BATTERY_LOW_WARN_MV = 3500.0
BATTERY_LOW_CRIT_MV = 3300.0

CALIBRATION_DAYS = {"ph": 60, "default": 180}

# 作業モード（PDF p.8）と既定の測定周期
SENSOR_WORK_MODES = {
    0: "2秒ごとに自動収集。1台接続・低消費不要向け",
    1: "読取り時のみ収集。読取りタイムアウト 500ms 超。多層計測向け",
    2: "未読取り時は停止。1回目で起床、2回目で結果。超低消費向け",
}
SENSOR_BAUD = 9600
SENSOR_SLAVE_ADDR = 0x02
SENSOR_REGISTER_START = 0x0000
SENSOR_REGISTER_COUNT = 8

# ---------------------------------------------------------------------------
# 初期機器シード（mockup/field-data.js の 12 台と同一の圃場情報）
#
# 校正日は「投入時点から何日前か」で持つ。固定日付にすると時間が経つほど
# 全台が校正期限切れになり、UI の状態が現実を映さなくなるため。
# node-04 だけは意図的に古くして「要校正」の例を作る。
# ---------------------------------------------------------------------------

# display_id -> (bed, block, crop, depth_cm, cal_days_ago, note)
FIELD_NOTE = {
    "node-01": ("A-1", "A", "spinach", 10, 25, "北区画。日当たり良好。"),
    "node-02": ("A-2", "A", "spinach", 10, 31, "北区画。"),
    "node-03": ("B-1", "B", "spinach", 10, 22, "中央区画。"),
    "node-04": ("B-2", "B", "spinach", 10, 95, "通信途絶。最終受信値を保持。"),
    "node-05": ("C-1", "C", "spinach", 12, 40, "南区画。電池交換を計画。"),
    "node-06": ("C-2", "C", "spinach", 12, 34, "pH・ECは未搭載。"),
    "node-07": ("A-3", "A", "komatsuna", 10, 18, "北区画。養分センサー搭載。"),
    "node-08": ("A-4", "A", "komatsuna", 10, 27, "北区画。"),
    "node-09": ("B-3", "B", "komatsuna", 10, 45, "中央区画。電波やや弱。"),
    "node-10": ("B-4", "B", "komatsuna", 12, 14, "pH・ECは未搭載。"),
    "node-11": ("C-3", "C", "lettuce", 18, 21, "南区画。深さ18cm。"),
    "node-12": ("C-4", "C", "lettuce", 18, 29, "南区画。養分センサー搭載。"),
}

# そのノードが搭載しているセンサー種別（mockup/field-data.js の sensors と一致）
NODE_SENSORS = {
    "node-01": ["moist", "temp", "ph", "ec", "co2"],
    "node-02": ["moist", "temp", "ph", "ec"],
    "node-03": ["moist", "temp", "ph", "ec"],
    "node-04": ["moist", "temp", "ph"],
    "node-05": ["moist", "temp", "ph", "ec", "co2"],
    "node-06": ["moist", "temp"],
    "node-07": ["moist", "temp", "ph", "ec", "n", "p", "k"],
    "node-08": ["moist", "temp", "ph", "ec"],
    "node-09": ["moist", "temp", "ph", "ec", "co2"],
    "node-10": ["moist", "temp"],
    "node-11": ["moist", "temp", "ph", "ec", "co2"],
    "node-12": ["moist", "temp", "ph", "ec", "n", "p", "k"],
}

# モックアップ mockup/field-data.js の sensorTypes（形を変えない）
SENSOR_TYPES = [
    {"key": "moist", "name": "土壌水分", "units": ["pct"], "unit": "pct", "calDays": 180},
    {"key": "temp", "name": "地温", "units": ["c", "f"], "unit": "c", "calDays": 180},
    {"key": "ph", "name": "pH", "units": ["none"], "unit": "none", "calDays": 60},
    {"key": "ec", "name": "EC", "units": ["us", "ms"], "unit": "us", "calDays": 180},
    {"key": "n", "name": "窒素 N", "units": ["mgkg"], "unit": "mgkg", "calDays": 180},
    {"key": "p", "name": "リン P", "units": ["mgkg"], "unit": "mgkg", "calDays": 180},
    {"key": "k", "name": "カリウム K", "units": ["mgkg"], "unit": "mgkg", "calDays": 180},
    {"key": "co2", "name": "CO2", "units": ["ppm"], "unit": "ppm", "calDays": 180},
]

_legacy_type_keys = {item["key"] for item in SENSOR_TYPES}
_agriculture = json.loads((ROOT / "go/internal/config/agriculture.json").read_text(encoding="utf-8"))
CATALOG_SENSOR_TYPES = SENSOR_TYPES + [
    {"key": key, "name": name, "unit": unit, "units": [unit], "calDays": 0}
    for group in _agriculture for key, name, unit in group["types"] if key not in _legacy_type_keys
]

# センサー種別 → 土壌センサーの専用測定項目キー
SENSOR_TYPE_TO_MEASUREMENT = {
    "moist": "soil_moisture_pct",
    "temp": "soil_temperature_c",
    "ph": "soil_ph",
    "ec": "soil_ec_us_cm",
    "n": "nitrogen_est_mg_kg",
    "p": "phosphorus_est_mg_kg",
    "k": "potassium_est_mg_kg",
    "co2": None,
}


def crop_label(crop: str) -> str:
    return CROP_PROFILES.get(crop, {}).get("label", crop or "")


def display_id(device_id: str) -> str:
    """soil-node-01 -> node-01"""
    text = str(device_id or "").strip()
    if text.startswith("soil-"):
        return text[len("soil-"):]
    return text


def device_id_from_display(display: str) -> str:
    text = str(display or "").strip()
    return text if text.startswith("soil-") else f"soil-{text}"


def calibration_days(sensor_type: str) -> int:
    return CALIBRATION_DAYS.get(sensor_type, CALIBRATION_DAYS["default"])
