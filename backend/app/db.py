"""SQLite 永続化層（WAL）。

接続は操作ごとに開閉する（FastAPI のスレッドプールから呼ばれるため、
スレッド跨ぎの単一 Connection を持たない）。WAL により読み書きの同時性を確保する。
"""

from __future__ import annotations

import json
import sqlite3
from contextlib import contextmanager
from typing import Any, Iterable, Iterator

from . import config
from .timeutil import now_ms

SCHEMA = """
CREATE TABLE IF NOT EXISTS devices (
    device_id        TEXT PRIMARY KEY,
    display_id       TEXT NOT NULL UNIQUE,
    bed              TEXT,
    block            TEXT,
    crop             TEXT,
    depth_cm         REAL,
    note             TEXT,
    calibrated_at    TEXT,
    ph_calibrated_at TEXT,
    interval_minutes INTEGER NOT NULL DEFAULT 5,
    -- 子機が送信時に申告した実際の周期（案C）。未申告は NULL。
    reported_interval_minutes INTEGER,
    reported_interval_at      INTEGER,
    registered_at    INTEGER NOT NULL,
    active           INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS readings (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id         TEXT NOT NULL,
    site_id           TEXT,
    sensor_id         TEXT,
    boot_id           TEXT,
    sequence          INTEGER,
    schema_version    INTEGER NOT NULL DEFAULT 1,
    measured_at       INTEGER NOT NULL,
    received_at       INTEGER NOT NULL,
    time_source       TEXT NOT NULL DEFAULT 'device',
    soil_temperature_c   REAL,
    soil_moisture_pct    REAL,
    soil_ec_us_cm        REAL,
    soil_ph              REAL,
    nitrogen_est_mg_kg   REAL,
    phosphorus_est_mg_kg REAL,
    potassium_est_mg_kg  REAL,
    salt_est_raw         REAL,
    sensor_ok         INTEGER NOT NULL DEFAULT 1,
    errors_json       TEXT,
    quality_json      TEXT,
    wifi_rssi_dbm     REAL,
    battery_mv        REAL,
    battery_pct       REAL,
    firmware_version  TEXT,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE TABLE IF NOT EXISTS sensor_reading_values (
    reading_id INTEGER NOT NULL REFERENCES readings(id) ON DELETE CASCADE,
    device_id TEXT NOT NULL,
    sensor_type TEXT NOT NULL,
    measured_at INTEGER NOT NULL,
    value REAL,
    PRIMARY KEY (reading_id, sensor_type)
);
CREATE INDEX IF NOT EXISTS idx_sensor_values_latest
    ON sensor_reading_values (device_id, sensor_type, measured_at DESC, reading_id DESC);

CREATE INDEX IF NOT EXISTS idx_readings_device_time ON readings (device_id, measured_at);
CREATE INDEX IF NOT EXISTS idx_readings_time ON readings (measured_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_readings_dedupe
    ON readings (device_id, boot_id, sequence)
    WHERE boot_id IS NOT NULL AND sequence IS NOT NULL;

CREATE TABLE IF NOT EXISTS alerts (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id        TEXT NOT NULL,
    type             TEXT NOT NULL,
    severity         TEXT NOT NULL,
    title            TEXT NOT NULL,
    detail           TEXT,
    state            TEXT NOT NULL DEFAULT 'unconfirmed',
    detected_at      INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    acknowledged_at  INTEGER,
    resolved_at      INTEGER,
    note             TEXT,
    auto_resolved    INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE INDEX IF NOT EXISTS idx_alerts_state ON alerts (state, detected_at DESC);
CREATE INDEX IF NOT EXISTS idx_alerts_device_type ON alerts (device_id, type, state);

CREATE TABLE IF NOT EXISTS alert_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    alert_id   INTEGER NOT NULL,
    at         INTEGER NOT NULL,
    state      TEXT NOT NULL,
    note       TEXT,
    FOREIGN KEY (alert_id) REFERENCES alerts (id)
);

-- ---------------------------------------------------------------------------
-- 子機・センサー構成（sensors.html の実データ化）
-- ---------------------------------------------------------------------------

-- 子機に実際に搭載されているセンサー（種別ごとに1行）
CREATE TABLE IF NOT EXISTS sensor_parts (
    device_id     TEXT NOT NULL,
    sensor_type   TEXT NOT NULL,
    depth         TEXT,
    calibrated_at TEXT,
    note          TEXT,
    installed_at  INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    PRIMARY KEY (device_id, sensor_type),
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

-- 校正の記録（追記のみ。過去の記録は消さない）
CREATE TABLE IF NOT EXISTS calibrations (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id   TEXT NOT NULL,
    performed_at TEXT NOT NULL,   -- YYYY-MM-DD
    types_json  TEXT NOT NULL,    -- ["moist","ph"] など対象センサー種別
    performed_by TEXT,
    note        TEXT,
    recorded_at INTEGER NOT NULL,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE INDEX IF NOT EXISTS idx_calibrations_device
    ON calibrations (device_id, performed_at DESC, id DESC);

-- センサー種別カタログ（組み込み8種 + 画面から追加した独自種別）
CREATE TABLE IF NOT EXISTS sensor_types (
    key         TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    units_json  TEXT NOT NULL,
    unit        TEXT NOT NULL,
    cal_days    INTEGER NOT NULL,
    builtin     INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL
);

-- ---------------------------------------------------------------------------
-- LLM 設定と参照資料（llm.html の実データ化）
-- ---------------------------------------------------------------------------

-- 画面の設定は 1 行だけ保持する（profile キーで固定）。
CREATE TABLE IF NOT EXISTS llm_settings (
    profile        TEXT PRIMARY KEY,
    mode           TEXT NOT NULL,
    provider       TEXT NOT NULL,
    model          TEXT NOT NULL,
    endpoint       TEXT,
    api_key_enc    TEXT,          -- 保存しない（キーはサーバの環境変数から読む）
    timeout_sec    INTEGER NOT NULL,
    max_tokens     INTEGER NOT NULL,
    temperature    REAL NOT NULL,
    local_priority INTEGER NOT NULL DEFAULT 0,
    fallback       TEXT,
    node_scope     TEXT,
    metrics_json   TEXT,
    period         TEXT,
    aggregate      TEXT,
    prompt         TEXT,
    language       TEXT,
    tone           TEXT,
    citations      INTEGER NOT NULL DEFAULT 1,
    -- 推論の深さ（"none" / "low" / "medium" / "high"）。推論型モデルの待ち時間を調整する。
    reasoning_effort TEXT,
    updated_at     INTEGER NOT NULL
);

-- 参照資料（RAG の対象）。本文はここに保存し、チャンクは rag_chunks に持つ。
CREATE TABLE IF NOT EXISTS documents (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL,        -- pdf / md / txt / csv / url
    source_url   TEXT,
    content      TEXT NOT NULL,        -- 抽出したプレーンテキスト
    size_bytes   INTEGER,
    enabled      INTEGER NOT NULL DEFAULT 1,
    chunk_count  INTEGER NOT NULL DEFAULT 0,
    added_at     INTEGER NOT NULL,
    error        TEXT
);

CREATE TABLE IF NOT EXISTS rag_chunks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    document_id INTEGER NOT NULL,
    seq         INTEGER NOT NULL,
    text        TEXT NOT NULL,
    embedding   BLOB,                  -- float32 の生配列（numpy 無しでも扱える）
    dim         INTEGER,
    model       TEXT,
    FOREIGN KEY (document_id) REFERENCES documents (id)
);

CREATE INDEX IF NOT EXISTS idx_rag_chunks_doc ON rag_chunks (document_id, seq);

-- ---------------------------------------------------------------------------
-- 圃場設定と作物プロファイル（settings.html の実データ化）
-- ---------------------------------------------------------------------------

-- 画面の「圃場と作物」「表示設定」を 1 行だけ保持する。
CREATE TABLE IF NOT EXISTS farm_settings (
    profile        TEXT PRIMARY KEY,
    farm_name      TEXT,
    area_text      TEXT,
    planted_at     TEXT,
    farm_note      TEXT,
    default_crop   TEXT,
    interval_minutes INTEGER,
    units          TEXT,
    map_rows       INTEGER,
    map_cols       INTEGER,
    updated_at     INTEGER NOT NULL
);

-- 作物プロファイル。ranges は目安帯（JSON）。アラート判定はこの値を使う。
-- builtin=1 は初期投入の 3 作物で、削除できない（ranges の変更は可能）。
CREATE TABLE IF NOT EXISTS crop_profiles (
    crop        TEXT PRIMARY KEY,
    label       TEXT NOT NULL,
    required_json    TEXT NOT NULL,
    recommended_json TEXT NOT NULL,
    ranges_json      TEXT NOT NULL,
    builtin     INTEGER NOT NULL DEFAULT 0,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

-- ---------------------------------------------------------------------------
-- レジスタマップ（子機が読むレジスタと計測項目の対応。D-20 / D-21）
-- ---------------------------------------------------------------------------

-- 子機ごとの「レジスタ番号 → 計測項目」の対応（1行1レジスタ）
CREATE TABLE IF NOT EXISTS register_maps (
    device_id     TEXT NOT NULL,
    register      INTEGER NOT NULL,
    metric_key    TEXT NOT NULL,
    scale         REAL NOT NULL DEFAULT 1.0,
    signed        INTEGER NOT NULL DEFAULT 0,
    unit          TEXT,
    decimals      INTEGER NOT NULL DEFAULT 0,
    min_value     REAL,
    max_value     REAL,
    reference_only INTEGER NOT NULL DEFAULT 0,
    ec_derived    INTEGER NOT NULL DEFAULT 0,
    updated_at    INTEGER NOT NULL,
    PRIMARY KEY (device_id, register),
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

-- 子機ごとの読み取り設定（開始位置・個数）
CREATE TABLE IF NOT EXISTS register_map_config (
    device_id      TEXT PRIMARY KEY,
    start_register INTEGER NOT NULL DEFAULT 0,
    register_count INTEGER NOT NULL DEFAULT 8,
    preset_id      INTEGER,
    updated_at     INTEGER NOT NULL,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

-- よく使うマップの雛形（LoRa のダウンリンクは番号だけ送る。D-22）
CREATE TABLE IF NOT EXISTS register_map_presets (
    preset_id      INTEGER PRIMARY KEY,
    name           TEXT NOT NULL,
    start_register INTEGER NOT NULL,
    register_count INTEGER NOT NULL,
    entries_json   TEXT NOT NULL,
    builtin        INTEGER NOT NULL DEFAULT 0,
    created_at     INTEGER NOT NULL
);

-- アラート判定のしきい値（目安帯からの余裕など）。画面から変更できる。
CREATE TABLE IF NOT EXISTS alert_settings (
    profile             TEXT PRIMARY KEY,
    moist_margin_pct    REAL NOT NULL,
    ec_out_low_factor   REAL NOT NULL,
    ec_out_high_factor  REAL NOT NULL,
    ph_out_margin       REAL NOT NULL,
    battery_low_warn_pct REAL NOT NULL,
    battery_low_crit_pct REAL NOT NULL,
    offline_interval_factor INTEGER NOT NULL,
    offline_min_minutes     INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);
"""

MEASUREMENT_COLUMNS = tuple(config.MEASUREMENTS.keys())


def db_path() -> str:
    return str(config.DB_PATH)


@contextmanager
def connect() -> Iterator[sqlite3.Connection]:
    config.DB_PATH.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(config.DB_PATH), timeout=15.0)
    conn.row_factory = sqlite3.Row
    try:
        conn.execute("PRAGMA journal_mode=WAL")
        conn.execute("PRAGMA synchronous=NORMAL")
        conn.execute("PRAGMA foreign_keys=ON")
        yield conn
        conn.commit()
    except Exception:
        conn.rollback()
        raise
    finally:
        conn.close()


def init_db() -> None:
    with connect() as conn:
        conn.executescript(SCHEMA)
        _migrate(conn)
        _seed_devices(conn)
        _seed_sensor_types(conn)
        _backfill_sensor_parts(conn)
        _seed_farm_settings(conn)
        _seed_crop_profiles(conn)
        _seed_alert_settings(conn)


def _migrate(conn: sqlite3.Connection) -> None:
    """既存 DB に後から増えた列を足す（CREATE TABLE IF NOT EXISTS では増えない）。"""
    migrations = (
        ("llm_settings", "reasoning_effort", "TEXT"),
        # 子機が申告した実際の周期（案C）。既存 DB にも後から足す。
        ("devices", "reported_interval_minutes", "INTEGER"),
        ("devices", "reported_interval_at", "INTEGER"),
        ("devices", "models_managed", "INTEGER NOT NULL DEFAULT 0"),
        ("sensor_parts", "model_config", "TEXT"),
        ("sensor_reading_values", "model_config", "TEXT"),
    )
    for table, column, ddl in migrations:
        existing = {row["name"] for row in conn.execute(f"PRAGMA table_info({table})").fetchall()}
        if column not in existing:
            conn.execute(f"ALTER TABLE {table} ADD COLUMN {column} {ddl}")

    from .security import document_name, document_source
    for doc in conn.execute("SELECT id,name,source_url FROM documents WHERE source_url IS NOT NULL ORDER BY id"):
        name, source = document_name(doc["name"]), document_source(doc["source_url"])
        if (name, source) != (doc["name"], doc["source_url"]):
            conn.execute("UPDATE documents SET name=?,source_url=? WHERE id=?", (name, source, doc["id"]))



def _backfill_sensor_parts(conn: sqlite3.Connection) -> None:
    """sensor_parts が空の既存 DB へ、config の搭載構成を埋める（1回だけ）。

    新規 DB は _seed_devices が投入済みなので、ここは主に
    「sensor_parts 導入前に作られた DB」の移行のために走る。
    """
    if conn.execute("SELECT COUNT(*) FROM sensor_parts").fetchone()[0]:
        return
    from .timeutil import date_text

    ts = now_ms()
    parts = []
    for display, row in [
        (r["display_id"], r) for r in conn.execute("SELECT * FROM devices").fetchall()
    ]:
        sensor_keys = config.NODE_SENSORS.get(display)
        if sensor_keys is None:
            continue
        cal_date = row["calibrated_at"] or date_text(ts)
        depth = f"{int(row['depth_cm'])} cm" if row["depth_cm"] else None
        for sensor_type in sensor_keys:
            if sensor_type == "co2":
                continue
            parts.append((row["device_id"], sensor_type, depth, cal_date, "", ts, ts))
    if parts:
        conn.executemany(
            """
            INSERT OR IGNORE INTO sensor_parts
                (device_id, sensor_type, depth, calibrated_at, note, installed_at, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            """,
            parts,
        )


def _seed_farm_settings(conn: sqlite3.Connection) -> None:
    """圃場設定の初期値を 1 行だけ投入する（冪等）。"""
    if conn.execute("SELECT COUNT(*) FROM farm_settings").fetchone()[0]:
        return
    conn.execute(
        """
        INSERT INTO farm_settings
            (profile, farm_name, area_text, planted_at, farm_note, default_crop,
             interval_minutes, units, map_rows, map_cols, updated_at)
        VALUES ('default', ?, '1,250 m²', '2026-10-18', ?, ?, ?, '°C / %', 3, 4, ?)
        """,
        (
            config.FARM_NAME,
            "北区画は排水良好。南側は午後に強い日差しが入る。",
            config.DEFAULT_CROP,
            config.DEFAULT_INTERVAL_MINUTES,
            now_ms(),
        ),
    )


def _seed_crop_profiles(conn: sqlite3.Connection) -> None:
    """組み込み 3 作物のプロファイルを投入する（冪等）。

    既存行は上書きしない（画面から変更した目安帯を、再起動で戻さないため）。
    """
    ts = now_ms()
    for order, (crop, profile) in enumerate(config.CROP_PROFILES.items()):
        conn.execute(
            """
            INSERT OR IGNORE INTO crop_profiles
                (crop, label, required_json, recommended_json, ranges_json, builtin, sort_order, created_at, updated_at)
            VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)
            """,
            (
                crop,
                profile["label"],
                json.dumps(profile["required"], ensure_ascii=False),
                json.dumps(profile["recommended"], ensure_ascii=False),
                json.dumps({k: list(v) for k, v in profile["ranges"].items()}, ensure_ascii=False),
                order,
                ts,
                ts,
            ),
        )


def _seed_alert_settings(conn: sqlite3.Connection) -> None:
    """アラート判定のしきい値の初期値を 1 行だけ投入する（冪等）。"""
    if conn.execute("SELECT COUNT(*) FROM alert_settings").fetchone()[0]:
        return
    conn.execute(
        """
        INSERT INTO alert_settings
            (profile, moist_margin_pct, ec_out_low_factor, ec_out_high_factor, ph_out_margin,
             battery_low_warn_pct, battery_low_crit_pct, offline_interval_factor, offline_min_minutes,
             updated_at)
        VALUES ('default', ?, ?, ?, ?, ?, ?, ?, ?, ?)
        """,
        (
            config.MOIST_MARGIN_PCT,
            config.EC_OUT_LOW_FACTOR,
            config.EC_OUT_HIGH_FACTOR,
            config.PH_OUT_MARGIN,
            config.BATTERY_LOW_WARN_PCT,
            config.BATTERY_LOW_CRIT_PCT,
            config.OFFLINE_INTERVAL_FACTOR,
            config.OFFLINE_MIN_MINUTES,
            now_ms(),
        ),
    )


def _seed_sensor_types(conn: sqlite3.Connection) -> None:
    """既存の独自定義を保ち、カタログに増えた測定項目を投入する。"""
    builtin_keys = {item["key"] for item in config.CATALOG_SENSOR_TYPES}
    existing = {
        row["key"]
        for row in conn.execute("SELECT key FROM sensor_types WHERE builtin = 1").fetchall()
    }
    if builtin_keys <= existing:
        return
    ts = now_ms()
    conn.executemany(
        """
        INSERT OR IGNORE INTO sensor_types (key, name, units_json, unit, cal_days, builtin, created_at)
        VALUES (?, ?, ?, ?, ?, 1, ?)
        """,
        [
            (
                item["key"],
                item["name"],
                json.dumps(item["units"], ensure_ascii=False),
                item["unit"],
                int(item["calDays"]),
                ts,
            )
            for item in config.CATALOG_SENSOR_TYPES
        ],
    )


def _seed_devices(conn: sqlite3.Connection) -> None:
    """devices が空のときだけ 12 台を投入する（冪等）。"""
    from .timeutil import date_text

    count = conn.execute("SELECT COUNT(*) FROM devices").fetchone()[0]
    if count:
        return
    ts = now_ms()
    rows = []
    for display, (bed, block, crop, depth, cal_days_ago, note) in config.FIELD_NOTE.items():
        device_id = config.device_id_from_display(display)
        cal_date = date_text(ts - int(cal_days_ago) * 86_400_000)
        rows.append(
            (
                device_id,
                display,
                bed,
                block,
                crop,
                float(depth),
                note,
                cal_date,
                cal_date,
                config.DEFAULT_INTERVAL_MINUTES,
                ts,
                1,
            )
        )
    conn.executemany(
        """
        INSERT INTO devices (device_id, display_id, bed, block, crop, depth_cm, note,
                             calibrated_at, ph_calibrated_at, interval_minutes, registered_at, active)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        """,
        rows,
    )
    # 搭載センサー（初回のみ）。以降は画面からの追加・削除が正。
    parts = []
    for display, (bed, block, crop, depth, cal_days_ago, note) in config.FIELD_NOTE.items():
        device_id = config.device_id_from_display(display)
        cal_date = date_text(ts - int(cal_days_ago) * 86_400_000)
        for sensor_type in config.NODE_SENSORS.get(display, []):
            if sensor_type == "co2":
                # この土壌センサーに CO2 は無い（モックアップの欄だけ残る）
                continue
            parts.append(
                (
                    device_id,
                    sensor_type,
                    f"{int(depth)} cm",
                    cal_date,
                    "",
                    ts,
                    ts,
                )
            )
    conn.executemany(
        """
        INSERT OR IGNORE INTO sensor_parts
            (device_id, sensor_type, depth, calibrated_at, note, installed_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?, ?)
        """,
        parts,
    )


def ensure_device(
    device_id: str,
    *,
    site_id: str | None = None,
    interval_minutes: int | None = None,
) -> dict[str, Any]:
    """未登録の device_id を仮登録して返す。登録済みなら既存行を返す。

    `interval_minutes` は**新規登録時のみ**使う（圃場設定の「更新間隔」が既定値）。
    既存行の interval_minutes は書き換えない（子機ごとの設定を尊重する）。
    """
    display = config.display_id(device_id)
    with connect() as conn:
        row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
        if row is None:
            # display_id の衝突（soil-a と a）を避ける
            same = conn.execute("SELECT device_id FROM devices WHERE display_id = ?", (display,)).fetchone()
            if same is not None and same["device_id"] != device_id:
                display = f"{display}-{device_id[:4]}"
            conn.execute(
                """
                INSERT INTO devices (device_id, display_id, bed, block, crop, depth_cm, note,
                                     calibrated_at, ph_calibrated_at, interval_minutes, registered_at, active)
                VALUES (?, ?, NULL, NULL, NULL, NULL, ?, NULL, NULL, ?, ?, 1)
                """,
                (
                    device_id,
                    display,
                    f"未登録の子機（{site_id or '自動登録'}）",
                    interval_minutes or config.DEFAULT_INTERVAL_MINUTES,
                    now_ms(),
                ),
            )
            row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
        return dict(row)


def set_devices_interval(interval_minutes: int) -> dict[str, Any]:
    """稼働中の全子機（active=1）の更新間隔を一括変更する。

    圃場設定の「更新間隔」を全子機へ適用するときに使う。
    戻り値: {"updated": 件数, "device_ids": [...]}
    """
    changed: list[str] = []
    with connect() as conn:
        rows = conn.execute(
            "SELECT device_id, interval_minutes FROM devices WHERE active = 1 ORDER BY display_id"
        ).fetchall()
        for row in rows:
            if int(row["interval_minutes"] or 0) == int(interval_minutes):
                continue
            conn.execute(
                "UPDATE devices SET interval_minutes = ? WHERE device_id = ?",
                (int(interval_minutes), row["device_id"]),
            )
            changed.append(str(row["device_id"]))
    return {"updated": len(changed), "device_ids": changed}


def record_reported_interval(
    device_id: str, interval_minutes: int, *, at_ms: int | None = None
) -> dict[str, Any] | None:
    """子機が申告した実際の周期を記録する（案C）。

    申告値は「子機の実態」なので、サーバ側の設定値（interval_minutes）が
    まだ申告と違っていても、**アラート判定には申告値を使う**（判定根拠を実態に合わせる）。
    戻り値: 更新後の devices 行（存在しなければ None）。
    """
    value = max(1, min(int(interval_minutes), 1440))
    ts = int(at_ms if at_ms is not None else now_ms())
    with connect() as conn:
        row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
        if row is None:
            return None
        # 同じ値の再申告ではタイムスタンプだけ更新しない（毎回書くとWALが膨らむ）
        if int(row["reported_interval_minutes"] or 0) != value:
            conn.execute(
                "UPDATE devices SET reported_interval_minutes = ?, reported_interval_at = ? "
                "WHERE device_id = ?",
                (value, ts, device_id),
            )
        elif row["reported_interval_at"] is None:
            conn.execute(
                "UPDATE devices SET reported_interval_at = ? WHERE device_id = ?",
                (ts, device_id),
            )
        row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
    return dict(row) if row else None


def effective_interval_minutes(device: Any) -> int:
    """アラート判定に使う周期。**子機の申告値があればそれを優先する**（案C）。

    申告が無い子機（旧ファーム・Wi-Fi の現行機）はサーバ側の設定値、
    それも無ければ既定値。判定の根拠が「実態」に寄るので、設定と実周期が
    ずれていても通信停止を正しく検出できる。
    """
    try:
        reported = device.get("reported_interval_minutes")
    except AttributeError:  # dict でない行が来ても落とさない
        reported = None
    if reported:
        return max(1, min(int(reported), 1440))
    try:
        configured = device.get("interval_minutes")
    except AttributeError:
        configured = None
    if configured:
        return max(1, min(int(configured), 1440))
    return int(config.DEFAULT_INTERVAL_MINUTES)


def list_devices() -> list[dict[str, Any]]:
    """子機を display_id 昇順で返す（契約 §4.2）。"""
    with connect() as conn:
        rows = conn.execute(
            "SELECT * FROM devices WHERE active = 1 ORDER BY display_id ASC"
        ).fetchall()
    return [dict(r) for r in rows]


def get_device(device_id: str) -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
    return dict(row) if row else None


def update_device(device_id: str, **fields: Any) -> dict[str, Any] | None:
    allowed = {
        "bed", "block", "crop", "depth_cm", "note", "calibrated_at",
        "ph_calibrated_at", "interval_minutes", "active",
    }
    updates = {k: v for k, v in fields.items() if k in allowed and v is not None}
    if not updates:
        return get_device(device_id)
    assignments = ", ".join(f"{k} = ?" for k in updates)
    with connect() as conn:
        conn.execute(f"UPDATE devices SET {assignments} WHERE device_id = ?", (*updates.values(), device_id))
        row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
    return dict(row) if row else None


# ---------------------------------------------------------------------------
# sensor_parts / calibrations / sensor_types
# ---------------------------------------------------------------------------


def list_sensor_parts(device_id: str | None = None) -> dict[str, list[dict[str, Any]]]:
    """device_id -> 搭載センサー配列。device_id 省略時は全機器。"""
    out: dict[str, list[dict[str, Any]]] = {}
    with connect() as conn:
        if device_id:
            rows = conn.execute(
                "SELECT * FROM sensor_parts WHERE device_id = ? ORDER BY installed_at ASC, sensor_type ASC",
                (device_id,),
            ).fetchall()
        else:
            rows = conn.execute(
                "SELECT * FROM sensor_parts ORDER BY device_id ASC, installed_at ASC, sensor_type ASC"
            ).fetchall()
    for row in rows:
        out.setdefault(row["device_id"], []).append(dict(row))
    return out


def sensor_parts_for(device_id: str) -> list[dict[str, Any]]:
    return list_sensor_parts(device_id).get(device_id, [])


def add_sensor_part(
    device_id: str,
    sensor_type: str,
    *,
    depth: str | None = None,
    calibrated_at: str | None = None,
    note: str | None = None,
) -> dict[str, Any]:
    ts = now_ms()
    with connect() as conn:
        # calibrated_at は「新しい方」を残す（古い日付の入力で期限切れに戻さない）
        conn.execute(
            """
            INSERT INTO sensor_parts
                (device_id, sensor_type, depth, calibrated_at, note, installed_at, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT(device_id, sensor_type) DO UPDATE SET
                depth = excluded.depth,
                calibrated_at = CASE
                    WHEN sensor_parts.calibrated_at IS NULL THEN excluded.calibrated_at
                    WHEN excluded.calibrated_at IS NULL THEN sensor_parts.calibrated_at
                    WHEN sensor_parts.calibrated_at < excluded.calibrated_at THEN excluded.calibrated_at
                    ELSE sensor_parts.calibrated_at
                END,
                note = excluded.note,
                updated_at = excluded.updated_at
            """,
            (device_id, sensor_type, depth, calibrated_at, note, ts, ts),
        )
        row = conn.execute(
            "SELECT * FROM sensor_parts WHERE device_id = ? AND sensor_type = ?",
            (device_id, sensor_type),
        ).fetchone()
    return dict(row)


def remove_sensor_part(device_id: str, sensor_type: str) -> bool:
    with connect() as conn:
        cur = conn.execute(
            "DELETE FROM sensor_parts WHERE device_id = ? AND sensor_type = ? AND model_config IS NULL",
            (device_id, sensor_type),
        )
        return cur.rowcount > 0


def get_sensor_type(key: str) -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute("SELECT * FROM sensor_types WHERE key = ?", (key,)).fetchone()
    return dict(row) if row else None


def list_sensor_types() -> list[dict[str, Any]]:
    with connect() as conn:
        rows = conn.execute(
            "SELECT * FROM sensor_types ORDER BY builtin DESC, created_at ASC, key ASC"
        ).fetchall()
    return [dict(r) for r in rows]


def add_sensor_type(
    key: str,
    name: str,
    units: list[str],
    unit: str,
    cal_days: int,
    *,
    builtin: bool = False,
) -> dict[str, Any]:
    with connect() as conn:
        conn.execute(
            """
            INSERT INTO sensor_types (key, name, units_json, unit, cal_days, builtin, created_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT(key) DO UPDATE SET
                name = excluded.name, units_json = excluded.units_json,
                unit = excluded.unit, cal_days = excluded.cal_days
            """,
            (key, name, json.dumps(units, ensure_ascii=False), unit, int(cal_days), 1 if builtin else 0, now_ms()),
        )
        row = conn.execute("SELECT * FROM sensor_types WHERE key = ?", (key,)).fetchone()
    return dict(row)


def remove_sensor_type(key: str) -> bool:
    """独自種別のみ削除可（組み込み種別は消さない）。"""
    with connect() as conn:
        cur = conn.execute(
            "DELETE FROM sensor_types WHERE key = ? AND builtin = 0", (key,)
        )
        return cur.rowcount > 0


def sensor_type_in_use(key: str) -> bool:
    with connect() as conn:
        row = conn.execute(
            "SELECT 1 FROM sensor_parts WHERE sensor_type = ? LIMIT 1", (key,)
        ).fetchone()
    return row is not None


def add_calibration(
    device_id: str,
    performed_at: str,
    types: list[str],
    *,
    performed_by: str | None = None,
    note: str | None = None,
) -> dict[str, Any]:
    """校正を1件記録する（追記のみ）。

    あわせて対象センサーの calibrated_at を更新し、devices の代表校正日も
    新しい方に更新する（品質フラグ・校正期限アラートの判定基準になる）。
    """
    ts = now_ms()
    with connect() as conn:
        cur = conn.execute(
            """
            INSERT INTO calibrations (device_id, performed_at, types_json, performed_by, note, recorded_at)
            VALUES (?, ?, ?, ?, ?, ?)
            """,
            (device_id, performed_at, json.dumps(types, ensure_ascii=False), performed_by, note, ts),
        )
        cal_id = int(cur.lastrowid)
        for sensor_type in types:
            # 過去の校正を後から登録しても、最終校正日は「新しい方」を残す。
            # 上書きにすると、古い日付を追記しただけで校正期限切れに戻ってしまう。
            conn.execute(
                """
                UPDATE sensor_parts
                   SET calibrated_at = CASE
                           WHEN calibrated_at IS NULL OR calibrated_at < ? THEN ?
                           ELSE calibrated_at
                       END,
                       updated_at = ?
                 WHERE device_id = ? AND sensor_type = ?
                """,
                (performed_at, performed_at, ts, device_id, sensor_type),
            )
        row = conn.execute("SELECT * FROM devices WHERE device_id = ?", (device_id,)).fetchone()
        if row is not None:
            updates: dict[str, Any] = {}
            if not row["calibrated_at"] or str(row["calibrated_at"]) < performed_at:
                updates["calibrated_at"] = performed_at
            if "ph" in types and (not row["ph_calibrated_at"] or str(row["ph_calibrated_at"]) < performed_at):
                updates["ph_calibrated_at"] = performed_at
            if updates:
                assignments = ", ".join(f"{k} = ?" for k in updates)
                conn.execute(
                    f"UPDATE devices SET {assignments} WHERE device_id = ?",
                    (*updates.values(), device_id),
                )
        created = conn.execute("SELECT * FROM calibrations WHERE id = ?", (cal_id,)).fetchone()
    return dict(created)


def list_calibrations(
    device_id: str | None = None, *, limit: int = 200
) -> list[dict[str, Any]]:
    limit = max(1, min(int(limit), 1000))
    with connect() as conn:
        if device_id:
            rows = conn.execute(
                "SELECT * FROM calibrations WHERE device_id = ? "
                "ORDER BY performed_at DESC, id DESC LIMIT ?",
                (device_id, limit),
            ).fetchall()
        else:
            rows = conn.execute(
                "SELECT * FROM calibrations ORDER BY performed_at DESC, id DESC LIMIT ?",
                (limit,),
            ).fetchall()
    return [dict(r) for r in rows]


def latest_calibration(device_id: str) -> dict[str, Any] | None:
    rows = list_calibrations(device_id, limit=1)
    return rows[0] if rows else None


# ---------------------------------------------------------------------------
# llm_settings / documents / rag_chunks
# ---------------------------------------------------------------------------

LLM_PROFILE = "default"


def get_llm_settings() -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute(
            "SELECT * FROM llm_settings WHERE profile = ?", (LLM_PROFILE,)
        ).fetchone()
    return dict(row) if row else None


def save_llm_settings(fields: dict[str, Any]) -> dict[str, Any]:
    ts = now_ms()
    record = {
        "profile": LLM_PROFILE,
        "mode": fields["mode"],
        "provider": fields["provider"],
        "model": fields["model"],
        "endpoint": fields.get("endpoint"),
        "api_key_enc": None,
        "timeout_sec": int(fields.get("timeout_sec", 30)),
        "max_tokens": int(fields.get("max_tokens", 2048)),
        "temperature": float(fields.get("temperature", 0.2)),
        "local_priority": 1 if fields.get("local_priority") else 0,
        "fallback": fields.get("fallback"),
        "node_scope": fields.get("node_scope"),
        "metrics_json": json.dumps(fields.get("metrics") or [], ensure_ascii=False),
        "period": fields.get("period"),
        "aggregate": fields.get("aggregate"),
        "prompt": fields.get("prompt"),
        "language": fields.get("language"),
        "tone": fields.get("tone"),
        "citations": 1 if fields.get("citations", True) else 0,
        "reasoning_effort": fields.get("reasoning_effort"),
        "updated_at": ts,
    }
    with connect() as conn:
        conn.execute(
            """
            INSERT INTO llm_settings
                (profile, mode, provider, model, endpoint, api_key_enc, timeout_sec, max_tokens,
                 temperature, local_priority, fallback, node_scope, metrics_json, period,
                 aggregate, prompt, language, tone, citations, reasoning_effort, updated_at)
            VALUES (:profile, :mode, :provider, :model, :endpoint, :api_key_enc, :timeout_sec, :max_tokens,
                    :temperature, :local_priority, :fallback, :node_scope, :metrics_json, :period,
                    :aggregate, :prompt, :language, :tone, :citations, :reasoning_effort, :updated_at)
            ON CONFLICT(profile) DO UPDATE SET
                mode = excluded.mode, provider = excluded.provider, model = excluded.model,
                endpoint = excluded.endpoint, timeout_sec = excluded.timeout_sec,
                max_tokens = excluded.max_tokens, temperature = excluded.temperature,
                local_priority = excluded.local_priority, fallback = excluded.fallback,
                node_scope = excluded.node_scope, metrics_json = excluded.metrics_json,
                period = excluded.period, aggregate = excluded.aggregate, prompt = excluded.prompt,
                language = excluded.language, tone = excluded.tone, citations = excluded.citations,
                reasoning_effort = excluded.reasoning_effort,
                updated_at = excluded.updated_at
            """,
            record,
        )
        row = conn.execute("SELECT * FROM llm_settings WHERE profile = ?", (LLM_PROFILE,)).fetchone()
    return dict(row)


def list_documents() -> list[dict[str, Any]]:
    with connect() as conn:
        rows = conn.execute(
            "SELECT id, name, kind, source_url, size_bytes, enabled, chunk_count, added_at, error "
            "FROM documents ORDER BY added_at DESC, id DESC"
        ).fetchall()
    return [dict(r) for r in rows]


def get_document(doc_id: int) -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute("SELECT * FROM documents WHERE id = ?", (doc_id,)).fetchone()
    return dict(row) if row else None


def add_document(
    name: str,
    kind: str,
    content: str,
    *,
    source_url: str | None = None,
    size_bytes: int | None = None,
) -> tuple[int, bool]:
    """資料を追加する。同名・同種・同本文が既にあれば再利用する（冪等）。

    Returns: (document_id, created)
    """
    import hashlib

    fingerprint = hashlib.sha1(f"{kind}\n{name}\n{content}".encode("utf-8")).hexdigest()
    with connect() as conn:
        row = conn.execute("SELECT id, content FROM documents WHERE name = ? AND kind = ?", (name, kind)).fetchone()
        if row is not None:
            existing = hashlib.sha1(f"{kind}\n{name}\n{row['content']}".encode("utf-8")).hexdigest()
            if existing == fingerprint:
                return int(row["id"]), False
        cur = conn.execute(
            """
            INSERT INTO documents (name, kind, source_url, content, size_bytes, enabled, chunk_count, added_at)
            VALUES (?, ?, ?, ?, ?, 1, 0, ?)
            """,
            (name, kind, source_url, content, size_bytes, now_ms()),
        )
        return int(cur.lastrowid), True


def set_document_enabled(doc_id: int, enabled: bool) -> dict[str, Any] | None:
    with connect() as conn:
        conn.execute("UPDATE documents SET enabled = ? WHERE id = ?", (1 if enabled else 0, doc_id))
        row = conn.execute(
            "SELECT id, name, kind, source_url, size_bytes, enabled, chunk_count, added_at "
            "FROM documents WHERE id = ?",
            (doc_id,),
        ).fetchone()
    return dict(row) if row else None


def delete_document(doc_id: int) -> bool:
    with connect() as conn:
        conn.execute("DELETE FROM rag_chunks WHERE document_id = ?", (doc_id,))
        cur = conn.execute("DELETE FROM documents WHERE id = ?", (doc_id,))
        return cur.rowcount > 0


def replace_chunks(doc_id: int, chunks: list[dict[str, Any]]) -> int:
    with connect() as conn:
        conn.execute("DELETE FROM rag_chunks WHERE document_id = ?", (doc_id,))
        for item in chunks:
            conn.execute(
                """
                INSERT INTO rag_chunks (document_id, seq, text, embedding, dim, model)
                VALUES (?, ?, ?, ?, ?, ?)
                """,
                (
                    doc_id,
                    int(item["seq"]),
                    item["text"],
                    item.get("embedding"),
                    item.get("dim"),
                    item.get("model"),
                ),
            )
        conn.execute(
            "UPDATE documents SET chunk_count = ?, error = NULL WHERE id = ?",
            (len(chunks), doc_id),
        )
    return len(chunks)


def set_document_error(doc_id: int, error: str | None) -> None:
    with connect() as conn:
        conn.execute("UPDATE documents SET error = ? WHERE id = ?", (error, doc_id))


def enabled_chunks() -> list[dict[str, Any]]:
    with connect() as conn:
        rows = conn.execute(
            """
            SELECT c.id, c.document_id, c.seq, c.text, c.embedding, c.dim, c.model,
                   d.name AS document_name, d.kind AS document_kind
              FROM rag_chunks c
              JOIN documents d ON d.id = c.document_id
             WHERE d.enabled = 1
             ORDER BY c.document_id ASC, c.seq ASC
            """
        ).fetchall()
    return [dict(r) for r in rows]


# ---------------------------------------------------------------------------
# farm_settings / crop_profiles / alert_settings
# ---------------------------------------------------------------------------

FARM_PROFILE = "default"
ALERT_PROFILE = "default"


def get_farm_settings() -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute(
            "SELECT * FROM farm_settings WHERE profile = ?", (FARM_PROFILE,)
        ).fetchone()
    return dict(row) if row else None


def save_farm_settings(fields: dict[str, Any]) -> dict[str, Any]:
    current = get_farm_settings() or {}
    merged = {
        "farm_name": fields.get("farm_name", current.get("farm_name")),
        "area_text": fields.get("area_text", current.get("area_text")),
        "planted_at": fields.get("planted_at", current.get("planted_at")),
        "farm_note": fields.get("farm_note", current.get("farm_note")),
        "default_crop": fields.get("default_crop", current.get("default_crop")),
        "interval_minutes": fields.get("interval_minutes", current.get("interval_minutes")),
        "units": fields.get("units", current.get("units")),
        "map_rows": fields.get("map_rows", current.get("map_rows")),
        "map_cols": fields.get("map_cols", current.get("map_cols")),
    }
    with connect() as conn:
        conn.execute(
            """
            INSERT INTO farm_settings
                (profile, farm_name, area_text, planted_at, farm_note, default_crop,
                 interval_minutes, units, map_rows, map_cols, updated_at)
            VALUES (:profile, :farm_name, :area_text, :planted_at, :farm_note, :default_crop,
                    :interval_minutes, :units, :map_rows, :map_cols, :updated_at)
            ON CONFLICT(profile) DO UPDATE SET
                farm_name = excluded.farm_name, area_text = excluded.area_text,
                planted_at = excluded.planted_at, farm_note = excluded.farm_note,
                default_crop = excluded.default_crop, interval_minutes = excluded.interval_minutes,
                units = excluded.units, map_rows = excluded.map_rows, map_cols = excluded.map_cols,
                updated_at = excluded.updated_at
            """,
            {"profile": FARM_PROFILE, **merged, "updated_at": now_ms()},
        )
        row = conn.execute(
            "SELECT * FROM farm_settings WHERE profile = ?", (FARM_PROFILE,)
        ).fetchone()
    return dict(row)


def list_crop_profiles() -> list[dict[str, Any]]:
    with connect() as conn:
        rows = conn.execute(
            "SELECT * FROM crop_profiles ORDER BY sort_order ASC, crop ASC"
        ).fetchall()
    return [dict(r) for r in rows]


def get_crop_profile(crop: str) -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute("SELECT * FROM crop_profiles WHERE crop = ?", (crop,)).fetchone()
    return dict(row) if row else None


def save_crop_profile(
    crop: str,
    *,
    label: str,
    required: list[str],
    recommended: list[str],
    ranges: dict[str, list[float]],
    builtin: bool = False,
) -> dict[str, Any]:
    ts = now_ms()
    order = len(list_crop_profiles())
    with connect() as conn:
        existing = conn.execute("SELECT builtin FROM crop_profiles WHERE crop = ?", (crop,)).fetchone()
        if existing is not None:
            conn.execute(
                """
                UPDATE crop_profiles SET label = ?, required_json = ?, recommended_json = ?,
                       ranges_json = ?, updated_at = ?
                 WHERE crop = ?
                """,
                (
                    label,
                    json.dumps(required, ensure_ascii=False),
                    json.dumps(recommended, ensure_ascii=False),
                    json.dumps(ranges, ensure_ascii=False),
                    ts,
                    crop,
                ),
            )
        else:
            conn.execute(
                """
                INSERT INTO crop_profiles
                    (crop, label, required_json, recommended_json, ranges_json, builtin, sort_order, created_at, updated_at)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (
                    crop,
                    label,
                    json.dumps(required, ensure_ascii=False),
                    json.dumps(recommended, ensure_ascii=False),
                    json.dumps(ranges, ensure_ascii=False),
                    1 if builtin else 0,
                    order,
                    ts,
                    ts,
                ),
            )
        row = conn.execute("SELECT * FROM crop_profiles WHERE crop = ?", (crop,)).fetchone()
    return dict(row)


def delete_crop_profile(crop: str) -> bool:
    """組み込み作物は削除しない（目安帯の変更のみ許可）。"""
    with connect() as conn:
        row = conn.execute("SELECT builtin FROM crop_profiles WHERE crop = ?", (crop,)).fetchone()
        if row is None or row["builtin"]:
            return False
        conn.execute("DELETE FROM crop_profiles WHERE crop = ?", (crop,))
        return True


def crop_in_use(crop: str) -> bool:
    with connect() as conn:
        row = conn.execute(
            "SELECT 1 FROM devices WHERE crop = ? AND active = 1 LIMIT 1", (crop,)
        ).fetchone()
    return row is not None


def get_alert_settings() -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute(
            "SELECT * FROM alert_settings WHERE profile = ?", (ALERT_PROFILE,)
        ).fetchone()
    return dict(row) if row else None


def save_alert_settings(fields: dict[str, Any]) -> dict[str, Any]:
    current = get_alert_settings() or {}
    merged = {
        "moist_margin_pct": fields.get("moist_margin_pct", current.get("moist_margin_pct")),
        "ec_out_low_factor": fields.get("ec_out_low_factor", current.get("ec_out_low_factor")),
        "ec_out_high_factor": fields.get("ec_out_high_factor", current.get("ec_out_high_factor")),
        "ph_out_margin": fields.get("ph_out_margin", current.get("ph_out_margin")),
        "battery_low_warn_pct": fields.get("battery_low_warn_pct", current.get("battery_low_warn_pct")),
        "battery_low_crit_pct": fields.get("battery_low_crit_pct", current.get("battery_low_crit_pct")),
        "offline_interval_factor": fields.get("offline_interval_factor", current.get("offline_interval_factor")),
        "offline_min_minutes": fields.get("offline_min_minutes", current.get("offline_min_minutes")),
    }
    with connect() as conn:
        conn.execute(
            """
            INSERT INTO alert_settings
                (profile, moist_margin_pct, ec_out_low_factor, ec_out_high_factor, ph_out_margin,
                 battery_low_warn_pct, battery_low_crit_pct, offline_interval_factor, offline_min_minutes,
                 updated_at)
            VALUES (:profile, :moist_margin_pct, :ec_out_low_factor, :ec_out_high_factor, :ph_out_margin,
                    :battery_low_warn_pct, :battery_low_crit_pct, :offline_interval_factor, :offline_min_minutes,
                    :updated_at)
            ON CONFLICT(profile) DO UPDATE SET
                moist_margin_pct = excluded.moist_margin_pct,
                ec_out_low_factor = excluded.ec_out_low_factor,
                ec_out_high_factor = excluded.ec_out_high_factor,
                ph_out_margin = excluded.ph_out_margin,
                battery_low_warn_pct = excluded.battery_low_warn_pct,
                battery_low_crit_pct = excluded.battery_low_crit_pct,
                offline_interval_factor = excluded.offline_interval_factor,
                offline_min_minutes = excluded.offline_min_minutes,
                updated_at = excluded.updated_at
            """,
            {"profile": ALERT_PROFILE, **merged, "updated_at": now_ms()},
        )
        row = conn.execute(
            "SELECT * FROM alert_settings WHERE profile = ?", (ALERT_PROFILE,)
        ).fetchone()
    return dict(row)


# ---------------------------------------------------------------------------
# readings
# ---------------------------------------------------------------------------


READING_COLUMNS = (
    "device_id", "site_id", "sensor_id", "boot_id", "sequence", "schema_version",
    "measured_at", "received_at", "time_source",
    *MEASUREMENT_COLUMNS,
    "sensor_ok", "errors_json", "quality_json",
    "wifi_rssi_dbm", "battery_mv", "battery_pct", "firmware_version",
)


def insert_readings(records: list[dict[str, Any]]) -> list[int | None]:
    """まとめて保存する。重複（device_id, boot_id, sequence）は None。

    1 トランザクションで処理する（バックフィル時に数千件を送るため）。
    """
    if not records:
        return []
    placeholders = ", ".join("?" for _ in READING_COLUMNS)
    sql = f"INSERT INTO readings ({', '.join(READING_COLUMNS)}) VALUES ({placeholders})"
    ids: list[int | None] = []
    with connect() as conn:
        for record in records:
            values = [record.get(col) for col in READING_COLUMNS]
            try:
                cur = conn.execute(sql, values)
            except sqlite3.IntegrityError:
                ids.append(None)
                continue
            reading_id = int(cur.lastrowid)
            ids.append(reading_id)
            if record.get("sensor_values"):
                conn.executemany(
                    "INSERT INTO sensor_reading_values (reading_id, device_id, sensor_type, measured_at, value, model_config) VALUES (?,?,?,?,?,?)",
                    [(reading_id, record["device_id"], key, record["measured_at"], value, record.get("model_tags", {}).get(key))
                     for key, value in record["sensor_values"].items()],
                )
    return ids


def insert_reading(record: dict[str, Any]) -> int | None:
    """1件保存。重複（device_id, boot_id, sequence）なら None を返す。"""
    return insert_readings([record])[0]


def is_duplicate(device_id: str, boot_id: str | None, sequence: int | None) -> bool:
    if boot_id is None or sequence is None:
        return False
    with connect() as conn:
        row = conn.execute(
            "SELECT 1 FROM readings WHERE device_id = ? AND boot_id = ? AND sequence = ? LIMIT 1",
            (device_id, boot_id, sequence),
        ).fetchone()
    return row is not None


def latest_sensor_values() -> dict[str, dict[str, tuple[float | None, int]]]:
    result = {}
    with connect() as conn:
        for row in conn.execute("""SELECT p.device_id, p.sensor_type, v.value, v.measured_at
FROM sensor_parts AS p
JOIN sensor_reading_values AS v ON v.rowid = (
    SELECT x.rowid FROM sensor_reading_values AS x
    WHERE x.device_id = p.device_id AND x.sensor_type = p.sensor_type AND x.measured_at >= p.installed_at
      AND (p.model_config IS NULL OR x.model_config = p.model_config)
    ORDER BY x.measured_at DESC, x.reading_id DESC LIMIT 1
)"""):
            result.setdefault(row["device_id"], {})[row["sensor_type"]] = (row["value"], row["measured_at"])
    return result


def sensor_value_history(device_id: str, key: str, limit: int) -> list[dict]:
    with connect() as conn:
        return [dict(row) for row in conn.execute(
            "SELECT measured_at, value FROM sensor_reading_values WHERE device_id=? AND sensor_type=? "
            "ORDER BY measured_at DESC, reading_id DESC LIMIT ?", (device_id, key, limit)
        )]


def latest_readings(device_ids: Iterable[str] | None = None) -> dict[str, dict[str, Any]]:
    """機器ごとの最終レコード。"""
    out: dict[str, dict[str, Any]] = {}
    with connect() as conn:
        if device_ids is None:
            rows = conn.execute(
                """
                SELECT r.* FROM readings r
                JOIN (SELECT device_id, MAX(id) AS max_id FROM readings GROUP BY device_id) t
                  ON r.id = t.max_id
                """
            ).fetchall()
            for row in rows:
                out[row["device_id"]] = dict(row)
            return out
        ids = list(device_ids)
        for device_id in ids:
            row = conn.execute(
                "SELECT * FROM readings WHERE device_id = ? ORDER BY id DESC LIMIT 1", (device_id,)
            ).fetchone()
            if row:
                out[device_id] = dict(row)
    return out


def reading_count() -> int:
    with connect() as conn:
        return int(conn.execute("SELECT COUNT(*) FROM readings").fetchone()[0])


def recent_readings(device_id: str | None = None, limit: int = 100) -> list[dict[str, Any]]:
    limit = max(1, min(int(limit), 1000))
    with connect() as conn:
        if device_id:
            rows = conn.execute(
                "SELECT * FROM readings WHERE device_id = ? ORDER BY id DESC LIMIT ?",
                (device_id, limit),
            ).fetchall()
        else:
            rows = conn.execute("SELECT * FROM readings ORDER BY id DESC LIMIT ?", (limit,)).fetchall()
    return [dict(r) for r in rows]


def iter_readings_between(start_ms: int, end_ms: int, device_id: str | None = None):
    query = "SELECT * FROM readings WHERE measured_at >= ? AND measured_at < ?"
    args = [start_ms, end_ms]
    if device_id:
        query += " AND device_id = ?"
        args.append(device_id)
    with connect() as conn:
        for row in conn.execute(query + " ORDER BY measured_at, id", args):
            yield dict(row)


def reading_pages(start_ms, end_ms, device_id, page_size=128):
    with connect() as conn:
        upper = conn.execute("SELECT COALESCE(MAX(id),0) FROM readings").fetchone()[0]
    at, last_id = start_ms, -1
    while True:
        sql = "SELECT * FROM readings WHERE (measured_at,id) > (?,?) AND measured_at < ? AND id <= ?"
        args = [at, last_id, end_ms, upper]
        if device_id:
            sql += " AND device_id=?"
            args.append(device_id)
        with connect() as conn:
            page = [dict(row) for row in conn.execute(sql+" ORDER BY measured_at,id LIMIT ?", [*args,page_size])]
        if not page:
            return
        yield page
        if len(page) < page_size:
            return
        at, last_id = page[-1]["measured_at"], page[-1]["id"]


def range_stats(device_id: str, start_ms: int, end_ms: int) -> dict[str, Any]:
    """24h などの min/max/avg/件数。"""
    stats: dict[str, Any] = {"count": 0, "missing_pct": None, "range": {}}
    with connect() as conn:
        total = conn.execute(
            "SELECT COUNT(*) FROM readings WHERE device_id = ? AND measured_at >= ? AND measured_at < ?",
            (device_id, start_ms, end_ms),
        ).fetchone()[0]
        if not total:
            for key in MEASUREMENT_COLUMNS:
                stats["range"][key] = None
            stats["missing_pct"] = 100.0
            return stats
        stats["count"] = int(total)
        for key in MEASUREMENT_COLUMNS:
            row = conn.execute(
                f"SELECT MIN({key}) AS lo, MAX({key}) AS hi, AVG({key}) AS avg, COUNT({key}) AS n "
                f"FROM readings WHERE device_id = ? AND measured_at >= ? AND measured_at < ?",
                (device_id, start_ms, end_ms),
            ).fetchone()
            if row is None or row["n"] == 0:
                stats["range"][key] = None
            else:
                stats["range"][key] = {
                    "min": _round(row["lo"]),
                    "max": _round(row["hi"]),
                    "avg": _round(row["avg"]),
                    "count": int(row["n"]),
                }
        moisture = stats["range"].get("soil_moisture_pct") or {}
        stats["missing_pct"] = round((1 - moisture.get("count", 0) / total) * 100, 1)
    return stats


def _round(value: Any) -> float | None:
    if value is None:
        return None
    return round(float(value), 3)


# ---------------------------------------------------------------------------
# alerts
# ---------------------------------------------------------------------------


def open_alert(device_id: str, type_: str) -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute(
            "SELECT * FROM alerts WHERE device_id = ? AND type = ? AND state != 'resolved' "
            "ORDER BY id DESC LIMIT 1",
            (device_id, type_),
        ).fetchone()
    return dict(row) if row else None


def create_alert(record: dict[str, Any]) -> int:
    with connect() as conn:
        cur = conn.execute(
            """
            INSERT INTO alerts (device_id, type, severity, title, detail, state,
                                detected_at, updated_at, acknowledged_at, resolved_at, note, auto_resolved)
            VALUES (:device_id, :type, :severity, :title, :detail, :state,
                    :detected_at, :updated_at, :acknowledged_at, :resolved_at, :note, :auto_resolved)
            """,
            record,
        )
        alert_id = int(cur.lastrowid)
        conn.execute(
            "INSERT INTO alert_events (alert_id, at, state, note) VALUES (?, ?, ?, ?)",
            (alert_id, record["detected_at"], "unconfirmed", "アラートを検知。"),
        )
    return alert_id


def refresh_alert(alert_id: int, *, severity: str, detail: str) -> None:
    with connect() as conn:
        conn.execute(
            "UPDATE alerts SET severity = ?, detail = ?, updated_at = ? WHERE id = ?",
            (severity, detail, now_ms(), alert_id),
        )


def resolve_alert(alert_id: int, *, detail: str | None = None, auto: bool = True) -> None:
    ts = now_ms()
    with connect() as conn:
        conn.execute(
            "UPDATE alerts SET state = 'resolved', resolved_at = ?, updated_at = ?, "
            "detail = COALESCE(?, detail), auto_resolved = ? WHERE id = ?",
            (ts, ts, detail, 1 if auto else 0, alert_id),
        )
        conn.execute(
            "INSERT INTO alert_events (alert_id, at, state, note) VALUES (?, ?, 'resolved', ?)",
            (alert_id, ts, "条件が解消したため自動復旧。" if auto else "解決済みに更新。"),
        )


def set_alert_state(alert_id: int, state: str, note: str | None = None) -> dict[str, Any] | None:
    ts = now_ms()
    with connect() as conn:
        row = conn.execute("SELECT * FROM alerts WHERE id = ?", (alert_id,)).fetchone()
        if row is None:
            return None
        acknowledged = row["acknowledged_at"]
        resolved_at = row["resolved_at"]
        if state in ("holding", "resolved") and acknowledged is None:
            acknowledged = ts
        if state == "resolved":
            resolved_at = resolved_at or ts
        elif state != "resolved":
            resolved_at = None
        conn.execute(
            "UPDATE alerts SET state = ?, acknowledged_at = ?, resolved_at = ?, updated_at = ?, "
            "note = COALESCE(?, note), auto_resolved = 0 WHERE id = ?",
            (state, acknowledged, resolved_at, ts, note, alert_id),
        )
        conn.execute(
            "INSERT INTO alert_events (alert_id, at, state, note) VALUES (?, ?, ?, ?)",
            (alert_id, ts, state, note or "手動更新。"),
        )
        updated = conn.execute("SELECT * FROM alerts WHERE id = ?", (alert_id,)).fetchone()
    return dict(updated)


def list_alerts(
    *,
    state: str | None = None,
    device_id: str | None = None,
    limit: int = 200,
    since_ms: int | None = None,
) -> list[dict[str, Any]]:
    limit = max(1, min(int(limit), 1000))
    where = []
    params: list[Any] = []
    if state == "open":
        where.append("state IN ('unconfirmed', 'holding')")
    elif state:
        where.append("state = ?")
        params.append(state)
    if device_id:
        where.append("device_id = ?")
        params.append(device_id)
    if since_ms:
        where.append("detected_at >= ?")
        params.append(since_ms)
    clause = f"WHERE {' AND '.join(where)}" if where else ""
    with connect() as conn:
        rows = conn.execute(
            f"SELECT * FROM alerts {clause} ORDER BY detected_at DESC, id DESC LIMIT ?",
            (*params, limit),
        ).fetchall()
    return [dict(r) for r in rows]


def get_alert(alert_id: int) -> dict[str, Any] | None:
    with connect() as conn:
        row = conn.execute("SELECT * FROM alerts WHERE id = ?", (alert_id,)).fetchone()
    return dict(row) if row else None


def alert_events(alert_id: int) -> list[dict[str, Any]]:
    with connect() as conn:
        rows = conn.execute(
            "SELECT * FROM alert_events WHERE alert_id = ? ORDER BY id ASC", (alert_id,)
        ).fetchall()
    return [dict(r) for r in rows]


def open_alert_counts(device_ids: Iterable[str]) -> dict[str, int]:
    ids = list(device_ids)
    if not ids:
        return {}
    placeholders = ", ".join("?" for _ in ids)
    with connect() as conn:
        rows = conn.execute(
            f"SELECT device_id, COUNT(*) AS n FROM alerts "
            f"WHERE state != 'resolved' AND device_id IN ({placeholders}) GROUP BY device_id",
            ids,
        ).fetchall()
    return {row["device_id"]: int(row["n"]) for row in rows}


def stats() -> dict[str, Any]:
    with connect() as conn:
        devices = conn.execute("SELECT COUNT(*) FROM devices").fetchone()[0]
        readings = conn.execute("SELECT COUNT(*) FROM readings").fetchone()[0]
        alerts_open = conn.execute(
            "SELECT COUNT(*) FROM alerts WHERE state != 'resolved'"
        ).fetchone()[0]
    return {"devices": int(devices), "readings": int(readings), "alerts_open": int(alerts_open)}


def as_json(value: Any) -> str | None:
    if value is None:
        return None
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))
