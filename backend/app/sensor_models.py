"""型番カタログ、排他的な配線端子、子機へ返す構成。"""
import json
import re
import secrets
from fastapi import HTTPException

from . import config, db
from .timeutil import now_ms

CATALOG = json.loads((config.ROOT / "go/internal/config/sensor_models.json").read_text(encoding="utf-8"))
MODELS = CATALOG["models"]
MAX_MODELS_PER_DEVICE = CATALOG["max_models_per_device"]
LEGACY_MAX = CATALOG["legacy_max_models_per_device"]
MAX_CONFIG_BYTES = 768
BY_ID = {m["id"]: m for m in MODELS}
SOIL = set(config.LONG_TO_SHORT.values())


def model_limit(firmware):
    return MAX_MODELS_PER_DEVICE if firmware in CATALOG["expanded_firmware"] else LEGACY_MAX


def validate(model, slot, params):
    port = model["port"]
    max_slot = 3 if port in ("adc", "loop") else 9 if port == "sdi" else 0
    if type(slot) is not int or not 0 <= slot <= max_slot or not isinstance(params, list) or len(params) != len(model["params"]):
        raise HTTPException(422, "端子・アドレスまたは設定値の数が正しくありません。")
    for x, p in zip(params, model["params"]):
        if type(x) not in (int, float) or not p["min"] <= x <= p["max"]:
            raise HTTPException(422, p["label"] + "が範囲外です。")
    if model["driver"] == "loop" and params[0] >= params[1]:
        raise HTTPException(422, "20 mAの値は4 mAの値より大きくしてください。")
    if model["driver"] == "level" and params[1] > params[0] - 21:
        raise HTTPException(422, "満水時にもセンサー面から21 cm以上空けてください。")


def resources(model, slot):
    port = model["port"]
    if port in ("adc", "loop"): return {f"adc:{slot}"}
    if port == "diff": return {"adc:0", "adc:1"}
    if port == "sdi": return {f"sdi:{slot}"}
    if port == "sdi-pair": return {"sdi:0", "sdi:1"}
    if port in ("pulse", "contact"): return {"aux2"}
    return {port}


def configure(device, model_id, body):
    model = BY_ID.get(model_id)
    if not model:
        raise HTTPException(404, "カタログにない型番です。")
    remove = body is None
    if not remove:
        slot, params = body.get("slot"), body.get("params")
        validate(model, slot, params)
    token = model_id
    with db.connect() as conn:
        conn.execute("BEGIN IMMEDIATE")
        if not conn.execute("SELECT 1 FROM devices WHERE device_id=? AND active=1", (device,)).fetchone():
            raise HTTPException(409, "子機が無効です。")
        rows = conn.execute("SELECT DISTINCT model_config FROM sensor_parts WHERE device_id=? AND model_config IS NOT NULL", (device,))
        others = 0
        size = len("v2|15")
        for row in list(rows):
            existing = row[0]
            old_id, old_slot, *old_params = existing.split("@", 1)[0].split(",")
            if old_id == model_id:
                if not remove and int(old_slot) == slot and [float(v) for v in old_params] == params:
                    token = existing
                if remove:
                    conn.execute("DELETE FROM sensor_parts WHERE device_id=? AND model_config=?", (device, existing))
                continue
            if remove: continue
            others += 1
            size += len(existing) + 1
            old = BY_ID[old_id]
            bus_conflict = {old["port"], model["port"]} in ({"onewire", "sdi"}, {"onewire", "sdi-pair"})
            if bus_conflict or resources(model, slot) & resources(old, int(old_slot)) or set(old["metrics"]) & set(model["metrics"]):
                raise HTTPException(409, old["name"] + "と測定項目または配線端子が重なります。")
        if not remove:
            conn.execute("UPDATE devices SET models_managed=1 WHERE device_id=?", (device,))
            if others >= LEGACY_MAX:
                live = conn.execute("""SELECT firmware_version FROM readings WHERE device_id=?
                    AND COALESCE(schema_version,1)<>2 ORDER BY id DESC LIMIT 1""", (device,)).fetchone()
                limit = model_limit(live[0] if live else None)
                if others >= limit:
                    message = (f"現在は{limit}枠までです。子機のファームを更新し、次の受信を待ってください。"
                               if limit < MAX_MODELS_PER_DEVICE else f"読み取り設定は子機1台につき{limit}枠までです。")
                    raise HTTPException(409, message)
            if token == model_id:
                token = ",".join([model_id, str(slot), *(str(p) for p in params)]) + "@" + secrets.token_hex(8)
            if size + len(token) + 1 > MAX_CONFIG_BYTES:
                raise HTTPException(409, f"設定の送信サイズが{MAX_CONFIG_BYTES}バイトを超えます。")
            ts = now_ms()
            conn.executemany("""INSERT INTO sensor_parts(device_id,sensor_type,model_config,installed_at,updated_at,note)
                VALUES(?,?,?,?,?,'') ON CONFLICT(device_id,sensor_type) DO UPDATE SET
                installed_at=CASE WHEN sensor_parts.model_config=excluded.model_config THEN sensor_parts.installed_at ELSE excluded.installed_at END,
                model_config=excluded.model_config,updated_at=excluded.updated_at""",
                [(device, key, token, ts, ts) for key in model["metrics"]])
    return {"ok": True, "model": model_id, "config": token}


def header(parts, version, managed=False):
    soil = False
    tokens = set()
    legacy = []
    mask = 0
    for p in parts:
        key, token = p["sensor_type"], p.get("model_config")
        if token: tokens.add(token)
        if key in SOIL: soil = True
        if key in ("illuminance", "air-temp", "air-rh"):
            if token and (version == "2" or token.split(",")[0] not in ("bh1750", "sht3x")): continue
            mask |= {"illuminance": 1, "air-temp": 2, "air-rh": 4}[key]
            legacy.append(key)
    if not soil and (mask or tokens or managed):
        mask |= 8
        legacy.append("no-soil")
    return ",".join(["v1", *legacy]) if version == "1" else "|".join(["v2", str(mask), *sorted(tokens)])


def frame_tags(raw):
    if raw == "": return {}
    if not isinstance(raw, str) or len(raw) > MAX_CONFIG_BYTES:
        raise ValueError("model_config: 型番設定の形式が正しくありません。")
    fields = raw.split("|")
    if not 2 <= len(fields) <= MAX_MODELS_PER_DEVICE + 2 or fields[0] != "v2" or not 0 <= int(fields[1]) <= 15:
        raise ValueError("model_config: 測定構成が正しくありません。")
    tags = {}
    for token in fields[2:]:
        base, sep, revision = token.partition("@")
        if sep and not re.fullmatch("[0-9a-f]{16}", revision): raise ValueError("型番の設定版が正しくありません。")
        parts = base.split(",")
        if not 2 <= len(parts) <= 4 or parts[0] not in BY_ID: raise ValueError("model_config: 型番設定の形式が正しくありません。")
        model = BY_ID[parts[0]]
        validate(model, int(parts[1]), [float(v) for v in parts[2:]])
        for key in model["metrics"]:
            if key in tags: raise ValueError("model_config: 測定項目が重複しています。")
            tags[key] = token
    return tags
