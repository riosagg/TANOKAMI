"""レジスタマップの読み書き（Python 側）.

D-20 / D-21: 子機は生レジスタを送り、解釈はサーバが持つ。
"""

from __future__ import annotations

from typing import Any

from .db import connect
from .timeutil import now_ms


def get_register_map(device_id: str) -> dict[str, Any] | None:
    """子機のレジスタマップを返す。未登録なら None。"""
    with connect() as conn:
        config_row = conn.execute(
            "SELECT * FROM register_map_config WHERE device_id = ?", (device_id,)
        ).fetchone()
        rows = conn.execute(
            "SELECT * FROM register_maps WHERE device_id = ? ORDER BY register ASC",
            (device_id,),
        ).fetchall()

    if config_row is None and not rows:
        return None

    entries = []
    for row in rows:
        entries.append(
            {
                "register": int(row["register"]),
                "metric_key": row["metric_key"],
                "scale": float(row["scale"]),
                "signed": bool(row["signed"]),
                "unit": row["unit"],
                "decimals": int(row["decimals"]),
                "min_value": row["min_value"],
                "max_value": row["max_value"],
                "reference_only": bool(row["reference_only"]),
                "ec_derived": bool(row["ec_derived"]),
            }
        )

    return {
        "config": {
            "start_register": int(config_row["start_register"]) if config_row else 0,
            "register_count": int(config_row["register_count"]) if config_row else 8,
            "preset_id": config_row["preset_id"] if config_row else None,
        },
        "entries": entries,
    }


def save_register_map(
    device_id: str,
    *,
    start_register: int,
    register_count: int,
    entries: list[dict[str, Any]],
    preset_id: int | None = None,
) -> None:
    """マップを全体置換する（D-21）。"""
    ts = now_ms()
    with connect() as conn:
        conn.execute(
            "DELETE FROM register_maps WHERE device_id = ?", (device_id,)
        )
        conn.execute(
            """
            INSERT INTO register_map_config
                (device_id, start_register, register_count, preset_id, updated_at)
            VALUES (?, ?, ?, ?, ?)
            ON CONFLICT(device_id) DO UPDATE SET
                start_register = excluded.start_register,
                register_count = excluded.register_count,
                preset_id = excluded.preset_id,
                updated_at = excluded.updated_at
            """,
            (device_id, start_register, register_count, preset_id, ts),
        )
        conn.executemany(
            """
            INSERT INTO register_maps
                (device_id, register, metric_key, scale, signed, unit, decimals,
                 min_value, max_value, reference_only, ec_derived, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            [
                (
                    device_id,
                    entry["register"],
                    entry["metric_key"],
                    entry.get("scale", 1.0),
                    1 if entry.get("signed") else 0,
                    entry.get("unit"),
                    entry.get("decimals", 0),
                    entry.get("min_value"),
                    entry.get("max_value"),
                    1 if entry.get("reference_only") else 0,
                    1 if entry.get("ec_derived") else 0,
                    ts,
                )
                for entry in entries
            ],
        )


def delete_register_map(device_id: str) -> bool:
    """マップを削除する。削除したら True。"""
    with connect() as conn:
        cur1 = conn.execute(
            "DELETE FROM register_maps WHERE device_id = ?", (device_id,)
        )
        cur2 = conn.execute(
            "DELETE FROM register_map_config WHERE device_id = ?", (device_id,)
        )
    return (cur1.rowcount or 0) > 0 or (cur2.rowcount or 0) > 0


def convert_registers(
    register_map: dict[str, Any], registers: list[int | None]
) -> tuple[dict[str, float | None], list[dict[str, Any]], list[str]]:
    """生レジスタを計測値に変換する（保存しない）.

    戻り値: (計測値の辞書, レジスタごとの詳細, エラー)
    """
    start = int(register_map["config"]["start_register"])
    entries = {entry["register"]: entry for entry in register_map["entries"]}

    values: dict[str, float | None] = {}
    details: list[dict[str, Any]] = []
    errors: list[str] = []

    for offset, raw in enumerate(registers):
        absolute = start + offset
        entry = entries.get(absolute)
        if entry is None:
            continue

        if raw is None:
            # 読めなかった（未搭載または故障）。0 埋めしない。
            values[entry["metric_key"]] = None
            details.append(
                {
                    "register": absolute,
                    "raw": None,
                    "signed": None,
                    "scaled": None,
                    "quality": "missing",
                }
            )
            continue

        signed_value = raw
        if entry["signed"] and raw >= 0x8000:
            signed_value = raw - 0x10000

        scaled = signed_value * float(entry["scale"])

        quality = "ok"
        if entry["reference_only"]:
            quality = "ec_derived_reference_only" if entry["ec_derived"] else "reference_only"
        elif entry["ec_derived"]:
            quality = "ec_derived_reference_only"

        low, high = entry["min_value"], entry["max_value"]
        if low is not None and high is not None and not (low <= scaled <= high):
            quality = "out_of_range"
            errors.append(
                f"register {absolute}: 値 {scaled} が範囲 {low}〜{high} の外です。"
            )

        decimals = int(entry["decimals"])
        values[entry["metric_key"]] = round(scaled, decimals) if decimals else round(scaled)

        details.append(
            {
                "register": absolute,
                "raw": raw,
                "signed": signed_value,
                "scaled": values[entry["metric_key"]],
                "quality": quality,
            }
        )

    return values, details, errors


def list_presets() -> list[dict[str, Any]]:
    with connect() as conn:
        rows = conn.execute(
            "SELECT * FROM register_map_presets ORDER BY preset_id ASC"
        ).fetchall()
    out = []
    for row in rows:
        out.append(
            {
                "preset_id": int(row["preset_id"]),
                "name": row["name"],
                "start_register": int(row["start_register"]),
                "register_count": int(row["register_count"]),
                "entries": as_json_list(row["entries_json"]),
                "builtin": bool(row["builtin"]),
            }
        )
    return out


def as_json_list(text: str) -> list[Any]:
    import json

    try:
        parsed = json.loads(text)
        return parsed if isinstance(parsed, list) else []
    except (TypeError, ValueError):
        return []
