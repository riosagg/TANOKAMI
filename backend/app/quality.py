"""品質フラグの算出（API_CONTRACT.md §5.1）.

このモジュールは DB に依存しない純粋関数だけを置く。テストから直接 import できる。
しきい値を画面から変えられるようになったため、呼び出し側が `thresholds` を
渡せるようにしてある（未指定なら config の既定値）。
"""

from __future__ import annotations

import json
from typing import Any, Iterable, Mapping, Sequence

from . import config
from .timeutil import now_ms as _now_ms

MS_PER_DAY = 86_400_000


def offline_threshold_minutes(
    interval_minutes: int | float | None, thresholds: Mapping[str, Any] | None = None
) -> int:
    """オフライン判定の分数: max(factor x interval, min_minutes)."""
    factor = int((thresholds or {}).get("offline_interval_factor") or config.OFFLINE_INTERVAL_FACTOR)
    floor = int((thresholds or {}).get("offline_min_minutes") or config.OFFLINE_MIN_MINUTES)
    try:
        interval = int(interval_minutes or config.DEFAULT_INTERVAL_MINUTES)
    except (TypeError, ValueError):
        interval = config.DEFAULT_INTERVAL_MINUTES
    interval = max(1, interval)
    return max(factor * interval, floor)


def offline_threshold_ms(
    interval_minutes: int | float | None, thresholds: Mapping[str, Any] | None = None
) -> int:
    return offline_threshold_minutes(interval_minutes, thresholds) * 60_000


def is_out_of_range(key: str, value: float | int | None) -> bool:
    if value is None:
        return False
    defn = config.MEASUREMENTS.get(key)
    if not defn:
        return False
    try:
        number = float(value)
    except (TypeError, ValueError):
        return False
    if number != number or number in (float("inf"), float("-inf")):
        return False
    return number < defn["min"] or number > defn["max"]


def _has_error(errors: Sequence[str] | None, code: str) -> bool:
    for item in errors or ():
        if str(item).upper() == code:
            return True
    return False


def _parse_date_ms(value: Any) -> int | None:
    if not value:
        return None
    text = str(value).strip()
    if len(text) == 10 and text[4] == "-" and text[7] == "-":
        text = text + "T00:00:00+09:00"
    from .timeutil import parse_ts

    return parse_ts(text)


def quality_flags(
    values: Mapping[str, Any],
    *,
    sensor_ok: bool = True,
    errors: Sequence[str] | None = None,
    calibrated_at: Any = None,
    ph_calibrated_at: Any = None,
    battery_pct: float | None = None,
    battery_mv: float | None = None,
    measured_at: int | None = None,
    received_at: int | None = None,
    interval_minutes: int | float | None = None,
    now_ms: int | None = None,
    backfill: bool = False,
    thresholds: Mapping[str, Any] | None = None,
) -> dict[str, str]:
    """計測値 dict -> 品質フラグ dict（項目キー -> フラグ）.

    値が無い項目にはフラグを付けない（欠測は null のまま）。
    `backfill=True`（デモ履歴の過去分投入）では stale 判定をしない。
    `thresholds` を渡すとオフライン判定・電池しきい値を画面設定から読む。
    """
    now = int(now_ms if now_ms is not None else _now_ms())
    flags: dict[str, str] = {}
    present = {
        key: value
        for key, value in values.items()
        if key in config.MEASUREMENTS and value is not None
    }
    limits = thresholds or {}

    # 機器全体に効くフラグ
    comm_bad = (not sensor_ok) or _has_error(errors, "CRC_ERROR")
    stale = False
    if not backfill and measured_at and received_at:
        stale = (received_at - measured_at) > offline_threshold_ms(interval_minutes, limits)

    calibration_expired = False
    cal_other = _parse_date_ms(calibrated_at)
    cal_ph = _parse_date_ms(ph_calibrated_at) or cal_other
    if cal_other is not None:
        days = (now - cal_other) / MS_PER_DAY
        if days > config.calibration_days("default"):
            calibration_expired = True
    ph_calibration_expired = False
    if cal_ph is not None:
        days = (now - cal_ph) / MS_PER_DAY
        ph_calibration_expired = days > config.calibration_days("ph")

    low_battery = False
    crit_pct = float(limits.get("battery_low_crit_pct") or config.BATTERY_LOW_CRIT_PCT)
    if battery_pct is not None:
        try:
            low_battery = float(battery_pct) < crit_pct
        except (TypeError, ValueError):
            low_battery = False
    if not low_battery and battery_mv is not None:
        try:
            low_battery = float(battery_mv) < config.BATTERY_LOW_CRIT_MV
        except (TypeError, ValueError):
            low_battery = False

    for key, value in present.items():
        defn = config.MEASUREMENTS[key]
        if comm_bad:
            flags[key] = "crc_error"
            continue
        if is_out_of_range(key, value):
            flags[key] = "out_of_range"
            continue
        if stale:
            flags[key] = "stale"
            continue
        if low_battery:
            flags[key] = "low_battery"
            continue
        if defn.get("ec_derived"):
            flags[key] = "ec_derived_reference_only"
            continue
        if key == "soil_ph":
            if ph_calibration_expired:
                flags[key] = "calibration_expired"
            else:
                flags[key] = "reference_only"
            continue
        if calibration_expired:
            flags[key] = "calibration_expired"
            continue
        if cal_other is None and key in ("soil_temperature_c", "soil_moisture_pct", "soil_ec_us_cm"):
            flags[key] = "unverified"
            continue
    return flags


def flags_from_json(raw: Any) -> dict[str, str]:
    """DB の quality_json（JSON 文字列 or dict）を dict に戻す。"""
    if raw is None:
        return {}
    if isinstance(raw, str):
        text = raw.strip()
        if not text:
            return {}
        try:
            raw = json.loads(text)
        except (ValueError, TypeError):
            return {}
    if isinstance(raw, dict):
        return {str(k): str(v) for k, v in raw.items()}
    return {}


def worst_flag(flags: Iterable[str]) -> str:
    worst = "ok"
    worst_score = -1
    for flag in flags:
        score = config.QUALITY_SEVERITY.get(flag, 0)
        if score > worst_score:
            worst = flag
            worst_score = score
    return worst


def node_quality_label(flags: Mapping[str, str] | Iterable[str]) -> str:
    """ノード単位の日本語品質ラベル。"""
    items = flags.values() if isinstance(flags, Mapping) else flags
    values = [str(item) for item in items]
    if any(flag in config.BAD_NODE_FLAGS for flag in values):
        return "要確認"
    if "calibration_expired" in values:
        return "要校正"
    return "良好"


def bucket_quality(flags: Iterable[str]) -> str:
    """バケット内の最悪フラグを返す（ok < reference_only < out_of_range < crc_error の順）。"""
    values = [str(item) for item in flags if item]
    if not values:
        return "ok"
    worst = worst_flag(values)
    # バケットでは参考値系を ok に丸めて、UI の3段階（ok/reference_only/...）に収める
    if worst in ("low_battery", "calibration_expired", "unverified", "stale"):
        return "reference_only" if worst == "unverified" else worst
    return worst
