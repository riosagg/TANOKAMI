"""アラート判定（API_CONTRACT.md §5.2）.

`evaluate_rules` は DB 非依存の純粋関数。テストから直接呼べる。
`sync_alerts` が DB 反映（重複抑止・自動解決）を担当する。
"""

from __future__ import annotations

from typing import Any, Mapping

from . import config, db
from .quality import offline_threshold_ms
from .timeutil import now_ms, short_ts

MS_PER_DAY = 86_400_000


def crop_ranges(crop: str | None, thresholds: Mapping[str, Any] | None = None) -> dict[str, tuple[float, float]]:
    """作物の目安帯（DB の設定を優先。無ければ config）。"""
    from . import settings as settings_mod

    return settings_mod.crop_ranges(crop)


def _limits(thresholds: Mapping[str, Any] | None = None) -> dict[str, float]:
    """アラートしきい値（引数優先。無ければ DB → config）。"""
    if thresholds:
        return dict(thresholds)
    from . import settings as settings_mod

    return settings_mod.thresholds()


def _num(value: Any) -> float | None:
    if value is None or isinstance(value, bool):
        return None
    try:
        number = float(value)
    except (TypeError, ValueError):
        return None
    if number != number or number in (float("inf"), float("-inf")):
        return None
    return number


def _fmt(value: float, decimals: int = 1) -> str:
    return f"{value:.{decimals}f}"


def evaluate_rules(
    *,
    device: Mapping[str, Any],
    values: Mapping[str, Any],
    last_seen_ms: int | None,
    now_ms_value: int | None = None,
    battery_pct: float | None = None,
) -> dict[str, str]:
    """計測値系＋監視系の両方を評価する（互換用のまとめ関数）。

    POST /readings は `evaluate_measurement_rules`、
    監視ループは `evaluate_health_rules` と、呼び出し元を分けること。
    """
    found = dict(
        evaluate_health_rules(
            device=device,
            last_seen_ms=last_seen_ms,
            battery_pct=battery_pct,
            now_ms_value=now_ms_value,
        )
    )
    found.update(evaluate_measurement_rules(device=device, values=values))
    return found


def evaluate_measurement_rules(
    *,
    device: Mapping[str, Any],
    values: Mapping[str, Any],
    thresholds: Mapping[str, Any] | None = None,
) -> dict[str, str]:
    """計測値系（水分 / EC / pH）だけを評価する。

    目安帯と余裕（margin）は DB の設定（画面で変更できる値）を優先する。
    """
    crop = device.get("crop")
    ranges = crop_ranges(crop)
    limits = _limits(thresholds)
    found: dict[str, str] = {}
    moist_margin = float(limits["moist_margin_pct"])
    ec_low = float(limits["ec_out_low_factor"])
    ec_high = float(limits["ec_out_high_factor"])
    ph_margin = float(limits["ph_out_margin"])

    # --- 土壌水分 ---
    moisture = _num(values.get("soil_moisture_pct"))
    if moisture is not None:
        low, high = ranges["moist"]
        if moisture < low - moist_margin:
            found["moist_low"] = (
                f"土壌水分 {_fmt(moisture)}% が目安下限 {_fmt(low)}% を下回っています"
                f"（差は{moist_margin:.0f}ポイント超）。"
            )
        elif moisture < low:
            found["moist_warn_low"] = (
                f"土壌水分 {_fmt(moisture)}% が目安下限 {_fmt(low)}% を下回っています。"
            )
        elif moisture > high + moist_margin:
            found["moist_high"] = (
                f"土壌水分 {_fmt(moisture)}% が目安上限 {_fmt(high)}% を上回っています"
                f"（差は{moist_margin:.0f}ポイント超）。"
            )

    # --- EC（参考値） ---
    ec = _num(values.get("soil_ec_us_cm"))
    if ec is not None:
        low, high = ranges["ec"]
        if ec < low * ec_low or ec > high * ec_high:
            found["ec_out"] = (
                f"EC {ec:.0f} µS/cm が目安 {low:.0f}〜{high:.0f} µS/cm の範囲外です。"
            )

    # --- pH（参考値） ---
    ph = _num(values.get("soil_ph"))
    if ph is not None:
        low, high = ranges["ph"]
        if ph < low - ph_margin or ph > high + ph_margin:
            found["ph_out"] = (
                f"pH {_fmt(ph)} が目安 {_fmt(low)}〜{_fmt(high)} の範囲外です。"
                "土壌pHは参考値です。"
            )

    # --- 電池・校正期限・通信停止は evaluate_health_rules で評価済み ---
    return found


def alert_severity(type_: str, values: Mapping[str, Any] | None = None) -> str:
    if type_ == "battery_low":
        battery = _num((values or {}).get("battery_pct"))
        if battery is not None and battery < _limits()["battery_low_crit_pct"]:
            return "注意"
    return config.ALERT_SEVERITY.get(type_, "情報")


HEALTH_TYPES = config.HEALTH_TYPES
MEASUREMENT_TYPES = config.MEASUREMENT_TYPES


def _device_interval(device: Mapping[str, Any]) -> float:
    """判定に使う周期。**子機の申告値があれば優先する**（案C）。

    サーバ側の設定値は「そう動くはず」の値で、申告値は「実際にそう動いている」値。
    通信停止の判定は実態で行う必要があるため、申告があればそちらを使う。
    """
    reported = device.get("reported_interval_minutes")
    if reported:
        try:
            return max(1, min(int(reported), 1440))
        except (TypeError, ValueError):
            pass
    try:
        configured = device.get("interval_minutes")
    except AttributeError:
        configured = None
    if configured:
        try:
            return max(1, min(int(configured), 1440))
        except (TypeError, ValueError):
            pass
    return config.DEFAULT_INTERVAL_MINUTES


def evaluate_health_rules(
    *,
    device: Mapping[str, Any],
    last_seen_ms: int | None,
    battery_pct: float | None,
    now_ms_value: int | None = None,
    thresholds: Mapping[str, Any] | None = None,
) -> dict[str, str]:
    """計測値に依存しない監視系ルール（通信停止・電池・校正期限）のみを判定する。

    定期監視ループから呼ぶ。計測値系（水分/EC/pH）は送信時に評価する。
    しきい値は DB の設定（画面で変更できる値）を優先する。
    """
    found: dict[str, str] = {}
    limits = _limits(thresholds)
    now = int(now_ms_value if now_ms_value is not None else now_ms())
    interval = _device_interval(device)

    if last_seen_ms is not None:
        gap = now - int(last_seen_ms)
        if gap > offline_threshold_ms(interval, limits):
            hours = gap / 3_600_000
            waited = f"{hours:.1f}時間" if hours >= 1 else f"{int(gap / 60_000)}分"
            found["comm_stop"] = (
                f"最終受信 {short_ts(int(last_seen_ms))}。{waited}受信がありません。"
                "電池と設置状態を確認してください。"
            )

    battery = _num(battery_pct)
    warn_pct = float(limits["battery_low_warn_pct"])
    crit_pct = float(limits["battery_low_crit_pct"])
    if battery is not None and battery < warn_pct:
        note = "直ちに交換してください。" if battery < crit_pct else "交換時期を計画してください。"
        found["battery_low"] = f"電池残量 {battery:.0f}%。{note}"

    cal = device.get("ph_calibrated_at") or device.get("calibrated_at")
    if cal:
        from .timeutil import parse_ts

        cal_ms = parse_ts(cal)
        if cal_ms is not None:
            days = (now - cal_ms) / MS_PER_DAY
            limit = config.calibration_days("ph")
            if days > limit:
                found["cal_expired"] = (
                    f"pH の校正から {int(days)}日経過しています（目安 {limit}日）。"
                )
    return found


def sync_alerts(
    *,
    device: Mapping[str, Any],
    evaluations: Mapping[str, str],
    values: Mapping[str, Any] | None = None,
    now_ms_value: int | None = None,
    types: tuple[str, ...] | None = None,
) -> dict[str, list[str]]:
    """判定結果を DB に反映する。

    `types` を渡すと、その種別だけを対象に作成/更新/自動解決する
    （計測値系と監視系を別ループから更新するため）。

    返り値: {"created": [...], "updated": [...], "resolved": [...]}
    """
    now = int(now_ms_value if now_ms_value is not None else now_ms())
    device_id = str(device.get("device_id"))
    created: list[str] = []
    updated: list[str] = []
    resolved: list[str] = []
    targets = types or config.ALERT_TYPES

    for type_ in targets:
        detail = evaluations.get(type_)
        existing = db.open_alert(device_id, type_)
        if detail is not None:
            severity = alert_severity(type_, values)
            if existing is None:
                db.create_alert(
                    {
                        "device_id": device_id,
                        "type": type_,
                        "severity": severity,
                        "title": config.ALERT_TITLES[type_],
                        "detail": detail,
                        "state": "unconfirmed",
                        "detected_at": now,
                        "updated_at": now,
                        "acknowledged_at": None,
                        "resolved_at": None,
                        "note": None,
                        "auto_resolved": 0,
                    }
                )
                created.append(type_)
            else:
                if existing["severity"] != severity or existing["detail"] != detail:
                    db.refresh_alert(int(existing["id"]), severity=severity, detail=detail)
                updated.append(type_)
        elif existing is not None:
            db.resolve_alert(int(existing["id"]), detail=_auto_detail(existing, detail), auto=True)
            resolved.append(type_)
    return {"created": created, "updated": updated, "resolved": resolved}


def _auto_detail(existing: Mapping[str, Any], _detail: str | None) -> str:
    return str(existing.get("detail") or "") + " → 条件解消のため自動復旧。"
