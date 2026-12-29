"""圃場設定・作物プロファイル・アラートしきい値の読み取り（画面で変更できる値）.

`config.py` の定数は「初期値・フォールバック」として残し、
DB（farm_settings / crop_profiles / alert_settings）に値があればそれを優先する。
これで、設定画面で目安帯やしきい値を変えると、アラート判定に即反映される。

DB を読めない状況（テストで DB を差し替えていない等）でも落ちないよう、
例外時は config の値に戻す。

**リクエスト内キャッシュ**:
判定に使うしきい値・作物カタログは、1 リクエストの中で何度も参照される
（子機 1 台ごとに crop_label / thresholds を引くため、/nodes で 12 台なら 24 回）。
同じリクエスト中に設定が変わることはないので、リクエスト単位でキャッシュする。
書き込み系は `invalidate()` を呼んで、保存直後の応答には新しい値を返す。
"""

from __future__ import annotations

import json
from contextvars import ContextVar
from typing import Any, Iterator
from contextlib import contextmanager

from . import config, db

# リクエストごとのキャッシュ。ミドルウェアが開始時に空にする。
_CACHE: ContextVar[dict[str, Any] | None] = ContextVar("tanokami_settings_cache", default=None)


@contextmanager
def request_scope() -> Iterator[None]:
    """1 リクエスト分のキャッシュを用意し、終了時に破棄する。"""
    token = _CACHE.set({})
    try:
        yield
    finally:
        _CACHE.reset(token)


def invalidate() -> None:
    """設定を書き換えた直後に呼ぶ（同一リクエスト内のキャッシュを捨てる）。"""
    cache = _CACHE.get()
    if cache is not None:
        cache.clear()


def _cached(key: str, factory) -> Any:
    """キャッシュがあればそれを使い、無ければ factory() の結果を保持する。"""
    cache = _CACHE.get()
    if cache is None:
        # リクエスト外（バックグラウンド処理・テスト）はキャッシュしない
        return factory()
    if key not in cache:
        cache[key] = factory()
    return cache[key]


def farm_name() -> str:
    return str(farm_summary()["farm_name"])


def farm_summary() -> dict[str, Any]:
    def load() -> dict[str, Any]:
        row = db.get_farm_settings() or {}
        return {
            "farm_name": row.get("farm_name") or config.FARM_NAME,
            "area_text": row.get("area_text") or "",
            "planted_at": row.get("planted_at"),
            "farm_note": row.get("farm_note") or "",
            "default_crop": row.get("default_crop") or config.DEFAULT_CROP,
            "interval_minutes": int(row.get("interval_minutes") or config.DEFAULT_INTERVAL_MINUTES),
            "units": row.get("units") or "°C / %",
            "map_rows": int(row.get("map_rows") or 3),
            "map_cols": int(row.get("map_cols") or 4),
            "updated_at": row.get("updated_at"),
        }

    return dict(_cached("farm", load))


def crop_catalog() -> dict[str, dict[str, Any]]:
    """画面・meta 用の作物カタログ（DB 優先）。"""

    def load() -> dict[str, dict[str, Any]]:
        rows = db.list_crop_profiles()
        if not rows:
            return {
                key: {
                    "label": profile["label"],
                    "required": list(profile["required"]),
                    "recommended": list(profile["recommended"]),
                    "ranges": {k: list(v) for k, v in profile["ranges"].items()},
                    "builtin": True,
                }
                for key, profile in config.CROP_PROFILES.items()
            }
        out: dict[str, dict[str, Any]] = {}
        for row in rows:
            try:
                ranges = _decode_ranges(row.get("ranges_json"))
            except Exception:  # noqa: BLE001 - 壊れた設定は無視
                ranges = {}
            try:
                required = json.loads(row.get("required_json") or "[]")
            except Exception:  # noqa: BLE001
                required = []
            try:
                recommended = json.loads(row.get("recommended_json") or "[]")
            except Exception:  # noqa: BLE001
                recommended = []
            out[str(row["crop"])] = {
                "label": row["label"],
                "required": required if isinstance(required, list) else [],
                "recommended": recommended if isinstance(recommended, list) else [],
                "ranges": {k: list(v) for k, v in ranges.items()},
                "builtin": bool(row.get("builtin")),
            }
        return out

    return dict(_cached("crops", load))


def crop_ranges(crop: str | None) -> dict[str, tuple[float, float]]:
    """作物の目安帯。DB に無ければ config の定義にフォールバックする。"""
    key = crop or config.DEFAULT_CROP
    catalog = crop_catalog()
    entry = catalog.get(key) or catalog.get(config.DEFAULT_CROP)
    if entry:
        ranges = entry.get("ranges") or {}
        decoded = {
            str(k): (float(v[0]), float(v[1]))
            for k, v in ranges.items()
            if isinstance(v, (list, tuple)) and len(v) == 2 and float(v[0]) < float(v[1])
        }
        if decoded:
            return decoded
    profile = config.CROP_PROFILES.get(key) or config.CROP_PROFILES[config.DEFAULT_CROP]
    return dict(profile["ranges"])


def crop_label(crop: str | None) -> str:
    key = crop or config.DEFAULT_CROP
    catalog = crop_catalog()
    entry = catalog.get(key)
    if entry and entry.get("label"):
        return str(entry["label"])
    return config.crop_label(key)


def _decode_ranges(raw: Any) -> dict[str, tuple[float, float]]:
    if not raw:
        return {}
    parsed = json.loads(raw) if isinstance(raw, str) else raw
    if not isinstance(parsed, dict):
        return {}
    out: dict[str, tuple[float, float]] = {}
    for key, pair in parsed.items():
        if isinstance(pair, (list, tuple)) and len(pair) == 2:
            low, high = float(pair[0]), float(pair[1])
            if low < high:
                out[str(key)] = (low, high)
    return out


def thresholds() -> dict[str, float]:
    """アラート判定のしきい値（DB 優先）。"""

    def load() -> dict[str, float]:
        row = db.get_alert_settings() or {}
        return {
            "moist_margin_pct": float(row.get("moist_margin_pct") or config.MOIST_MARGIN_PCT),
            "ec_out_low_factor": float(row.get("ec_out_low_factor") or config.EC_OUT_LOW_FACTOR),
            "ec_out_high_factor": float(row.get("ec_out_high_factor") or config.EC_OUT_HIGH_FACTOR),
            "ph_out_margin": float(row.get("ph_out_margin") or config.PH_OUT_MARGIN),
            "battery_low_warn_pct": float(row.get("battery_low_warn_pct") or config.BATTERY_LOW_WARN_PCT),
            "battery_low_crit_pct": float(row.get("battery_low_crit_pct") or config.BATTERY_LOW_CRIT_PCT),
            "offline_interval_factor": int(row.get("offline_interval_factor") or config.OFFLINE_INTERVAL_FACTOR),
            "offline_min_minutes": int(row.get("offline_min_minutes") or config.OFFLINE_MIN_MINUTES),
        }

    return dict(_cached("thresholds", load))
