#!/usr/bin/env python3
"""tools/seed_demo.py — 12 台 × 直近 7 日 × 10 分間隔のデモ履歴を API 経由で投入する。

`API_CONTRACT.md` を正とする。標準ライブラリ（urllib / json）のみ使用。pip install 不要。

投入する内容（意図的に「全部そろった完璧なデータ」にしない）:
  - node-01〜12: 直近 7 日を 10 分間隔（`--days` / `--node-interval` で変更可）
  - node-04     : 途中から通信停止（最終受信が 20 時間前）→ nodes で offline・comm_stop アラート
  - node-06/10  : 水分・地温のみ（pH / EC / N / P / K は null）
  - node-11/12  : 深さ 18cm（地温振幅が小さく、水分の乾きが遅い）
  - node-05     : 電池低下（battery_low の確認用）
  - node-09     : 乾燥気味（moist_low の確認用）
  - 塩分は全ノード null（このセンサーでは EC 由来の参考値。契約 §3）

受信時刻（received_at）:
  各レコードに `timestamp`（測定時刻）と `received_at`（測定の 3〜10 秒後）の両方を入れる。
  TANOKAMI_ALLOW_BACKFILL=1 のサーバだけが received_at を受理し、過去の履歴をそのまま保存する
  （契約の拡張。未設定のサーバはこの項目を無視するので、通常運用の送信には影響しない）。
  計測値アラートを出すため、各ノードの最後の 1 件だけは received_at 無しの
  「いま届いた受信」として送る（node-04 は停止中なので送らない）。

冪等性:
  boot_id をノードごとに固定し、sequence を「2026-01-01 からの秒数」で決める。
  同じ時刻のデータは 2 回実行しても (device_id, boot_id, sequence) が一致するため、
  サーバ側の UNIQUE 制約で duplicate として弾かれ、履歴は二重にならない（HTTP 200）。

前提（重要）:
  サーバを `TANOKAMI_ALLOW_BACKFILL=1` で起動しておくこと。
  契約 §4.1 の「timestamp が受信時刻 ±24 時間超ならサーバ受信時刻を採用」により、
  既定のサーバでは過去データがすべて「今」に丸められて履歴が作れない。
  起動コマンド（PowerShell）:
    $env:TANOKAMI_ALLOW_BACKFILL='1'
    python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000

使用例:
    python tools/seed_demo.py
    python tools/seed_demo.py --days 3 --node-interval 600 --batch-size 200
    python tools/seed_demo.py --dry-run          # 送信せず計画だけ表示
    python tools/seed_demo.py --base-url http://192.168.1.20:8000
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import time
import urllib.error
from datetime import datetime, timedelta
from pathlib import Path
from typing import Any, Iterable

# 同じ tools/ ディレクトリの simulate_node.py を読み込む（ESP32 の値生成を共有する）
sys.path.insert(0, str(Path(__file__).resolve().parent))
import simulate_node as sim  # noqa: E402  (sys.path 操作のあと)

__version__ = "1.0.0"

EPOCH = datetime(2026, 1, 1, 0, 0, 0, tzinfo=sim.JST)
EPOCH_MS = int(EPOCH.timestamp() * 1000)

# デモで「全部きれい」に見せないための、ノード別シナリオ。
DEMO_NODE_SCENARIO: dict[str, str] = {
    "soil-node-05": "low_battery",
    "soil-node-09": "dry",
}

# node-04 は通信途絶。最終受信をこの時間だけ前にする（既定 20 時間 → offline 判定の 15 分を大きく超える）。
NODE04_STOP_HOURS = 20.0

# 1 POST の上限（契約 §4.1: 最大 500 件）
MAX_BATCH = 500


# ---------------------------------------------------------------------------
# 表示・HTTP ヘルパ
# ---------------------------------------------------------------------------

def setup_stdio() -> None:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace")  # type: ignore[attr-defined]
        except (AttributeError, ValueError):
            pass


def log(message: str = "") -> None:
    print(message, flush=True)


def http_json(
    url: str,
    payload: Any | None = None,
    *,
    method: str | None = None,
    timeout: float = 30.0,
    api_key: str | None = None,
) -> tuple[int | None, Any, str | None]:
    return sim.request_json(url, payload, method=method, timeout=timeout, api_key=api_key)


def get_json(url: str, *, timeout: float = 30.0, api_key: str | None = None) -> Any:
    status, body, error = http_json(url, timeout=timeout, api_key=api_key)
    if error is not None:
        raise RuntimeError(error)
    if status is None or not (200 <= status < 300):
        detail = ""
        if isinstance(body, dict):
            detail = str(body.get("detail") or "")
        raise RuntimeError(f"HTTP {status} {detail}".strip())
    return body


# ---------------------------------------------------------------------------
# 投入計画
# ---------------------------------------------------------------------------

def build_slots(now: datetime, days: float, interval_seconds: int) -> list[int]:
    """now を末尾に、interval_seconds 刻みの「スロット開始時刻(epoch ms)」を古い順に返す。"""
    step_ms = max(1, int(interval_seconds)) * 1000
    now_ms = int(now.timestamp() * 1000)
    end_slot = (now_ms // step_ms) * step_ms
    count = max(1, int(round(days * 86400_000 / step_ms)) + 1)
    return [end_slot - step_ms * (count - 1 - index) for index in range(count)]


def sequence_for(slot_ms: int) -> int:
    """冪等キー。2026-01-01 からの秒数（--node-interval を変えても重複検出できる）。"""
    return max(0, int((slot_ms - EPOCH_MS) // 1000))


def received_at_for(slot_ms: int) -> str:
    """受信時刻 = 測定時刻 + 3〜10 秒（送信の遅れを模す。値は決定論的）。"""
    delay = 3 + (int(slot_ms // 1000) % 8)
    return sim.iso(datetime.fromtimestamp(slot_ms / 1000.0 + delay, sim.JST))


class NodePlan:
    """1 台ぶんの投入計画。"""

    def __init__(
        self,
        device_id: str,
        scenario: str,
        slots: list[int],
        *,
        now: datetime,
        stop_ms: int | None = None,
        node_interval: int = 600,
    ) -> None:
        self.device_id = device_id
        self.scenario = scenario
        self.now = now
        self.stop_ms = stop_ms
        self.sim = sim.SoilSimulator(device_id, scenario, now=now)
        self.boot_id = f"demo-b-{sim.display_of(device_id)}"
        # 実際に投入する間隔（秒）。実機と同じく周期として申告する（契約 §4.1・案C）。
        self.node_interval = max(1, int(node_interval))
        active = [slot for slot in slots if stop_ms is None or slot <= stop_ms]
        self.slots = active
        skipped = len(slots) - len(active)
        self.stopped_slots = skipped
        self.live_last = stop_ms is None

    def record(self, slot_ms: int, *, live: bool = False) -> dict[str, Any]:
        """1 スロット分の受信 JSON を作る。

        `timestamp`（測定時刻）と `received_at`（受信時刻）の両方を入れる。
        サーバは TANOKAMI_ALLOW_BACKFILL=1 のときだけ received_at を受理し、
        過去の履歴をそのまま保存する（契約の拡張）。

        `live=True` のレコードだけは received_at を付けない = 通常のリアルタイム受信。
        これを各ノードの最後に 1 件だけ送ることで、
        実機が今まさに送ってきた状態（と計測値アラートの判定）を再現する。
        """
        at = datetime.fromtimestamp(slot_ms / 1000.0, sim.JST)
        boot_id = f"{self.boot_id}-live" if live else self.boot_id
        payload = self.sim.payload(
            at,
            sequence_for(slot_ms),
            boot_id=boot_id,
            site_id="field-01",
            sensor_id=f"soil-rs485-{sim.display_of(self.device_id)[-2:]}",
            firmware_version="0.1.0",
            report_interval_minutes=max(1, int(round(self.node_interval / 60.0))),
        )
        if not live:
            payload["received_at"] = received_at_for(slot_ms)
        return payload

    def batches(self, size: int) -> Iterable[list[dict[str, Any]]]:
        step = max(1, min(int(size), MAX_BATCH))
        buffer: list[dict[str, Any]] = []
        total = len(self.slots)
        for index, slot in enumerate(self.slots):
            # 最後のスロットは「いま届いた 1 件」として送る（node-04 は停止中なので除く）
            buffer.append(self.record(slot, live=(self.live_last and index == total - 1)))
            if len(buffer) >= step:
                yield buffer
                buffer = []
        if buffer:
            yield buffer

    @property
    def total(self) -> int:
        return len(self.slots)


def build_plans(
    devices: list[str],
    *,
    now: datetime,
    slots: list[int],
    scenarios: dict[str, str],
    node_interval: int = 600,
) -> list[NodePlan]:
    plans: list[NodePlan] = []
    for device_id in devices:
        scenario = scenarios.get(device_id, "normal")
        stop_ms = None
        if device_id == "soil-node-04":
            stop_ms = int((now - timedelta(hours=NODE04_STOP_HOURS)).timestamp() * 1000)
        plans.append(
            NodePlan(
                device_id,
                scenario,
                slots,
                now=now,
                stop_ms=stop_ms,
                node_interval=node_interval,
            )
        )
    return plans


# ---------------------------------------------------------------------------
# 事前チェック
# ---------------------------------------------------------------------------

def check_meta(base_url: str, api_key: str | None) -> dict[str, Any]:
    """サーバの /api/v1/meta を見て backfill 可否を確認する。"""
    try:
        meta = get_json(f"{base_url}/api/v1/meta", api_key=api_key)
    except RuntimeError as exc:
        raise SystemExit(
            f"サーバに接続できません: {exc}\n"
            f"  1) 別ターミナルでサーバを起動してください:\n"
            f"     python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000\n"
            f"  2) URL が違う場合は --base-url で指定してください（現在: {base_url}）"
        )

    allowed = bool(meta.get("backfill_allowed"))
    if not allowed:
        raise SystemExit(
            "このサーバは過去データの投入を受け付けません（/api/v1/meta の backfill_allowed=false）。\n"
            "  契約 §4.1 により、受信時刻から ±24 時間を超える timestamp はサーバ受信時刻に丸められ、\n"
            "  7 日分の履歴を作れません。サーバを次のように起動し直してください（PowerShell）:\n"
            "    $env:TANOKAMI_ALLOW_BACKFILL='1'\n"
            "    python -m uvicorn backend.app.main:app --host 0.0.0.0 --port 8000\n"
            "  サーバを起動し直せない場合は、このスクリプトを実行しないでください\n"
            "  （DB へ直接書き込むフォールバックは、WAL とスキーマの整合性を崩すため用意していません）。"
        )
    return meta


# ---------------------------------------------------------------------------
# 投入
# ---------------------------------------------------------------------------

def post_batches(
    endpoint: str,
    plan: NodePlan,
    *,
    batch_size: int,
    api_key: str | None,
    timeout: float,
    retries: int,
    dry_run: bool,
    quiet: bool,
) -> dict[str, int]:
    stats = {"accepted": 0, "duplicate": 0, "failed": 0, "batches": 0, "posted": 0}
    for index, batch in enumerate(plan.batches(batch_size)):
        stats["batches"] += 1
        stats["posted"] += len(batch)
        if dry_run:
            if not quiet:
                first, last = batch[0]["timestamp"], batch[-1]["timestamp"]
                log(
                    f"  [dry-run] {plan.device_id}: batch {index + 1} {len(batch)} 件 "
                    f"({first} … {last})"
                )
            stats["accepted"] += len(batch)
            continue

        result = sim.post_json_retry(
            endpoint,
            {"readings": batch},
            retries=retries,
            timeout=timeout,
            api_key=api_key,
        )
        body = result.get("body") or {}
        if result["kind"] in ("ok", "duplicate"):
            accepted = int(body.get("accepted") or 0)
            stats["accepted"] += accepted
            stats["duplicate"] += len(batch) - accepted
            if not quiet:
                log(
                    f"  {plan.device_id}: batch {index + 1} {len(batch)} 件 → "
                    f"新規 {accepted} / 重複 {len(batch) - accepted}"
                )
        else:
            stats["failed"] += len(batch)
            log(
                f"  [失敗] {plan.device_id}: batch {index + 1} ({len(batch)} 件) "
                f"{result.get('error')}",
                file=sys.stderr,
            )
            if result.get("status") == 422:
                # 原因が分かるように、先頭レコードとサーバの detail を出す
                log(f"    先頭レコード例: {json.dumps(batch[0], ensure_ascii=False)[:600]}", file=sys.stderr)
                log("    422 は 1 件でも不正なら全件拒否です（契約 §4.1）。", file=sys.stderr)
                break
    return stats


# ---------------------------------------------------------------------------
# 検証
# ---------------------------------------------------------------------------

def verify(base_url: str, api_key: str | None, *, days: float, interval: int) -> None:
    log("")
    log("=== 投入後の確認 ===")
    try:
        health = get_json(f"{base_url}/api/v1/health", api_key=api_key)
        log(
            f"GET /api/v1/health        : devices={health.get('devices')} "
            f"readings={health.get('readings')} alerts_open={health.get('alerts_open')}"
        )
    except RuntimeError as exc:
        log(f"health 取得失敗: {exc}")

    try:
        nodes = get_json(f"{base_url}/api/v1/nodes", api_key=api_key).get("nodes") or []
        offline = [n for n in nodes if n.get("status") == "offline"]
        log(f"GET /api/v1/nodes         : {len(nodes)} 台 / offline {len(offline)} 台"
            + ("（" + ", ".join(n['display_id'] for n in offline) + "）" if offline else ""))
        node04 = next((n for n in nodes if n.get("display_id") == "node-04"), None)
        if node04:
            log(
                f"  node-04: status={node04.get('status')} quality={node04.get('quality')} "
                f"last_seen={node04.get('last_seen')}"
            )
        node06 = next((n for n in nodes if n.get("display_id") == "node-06"), None)
        if node06:
            values = node06.get("values") or {}
            log(
                f"  node-06: moist={values.get('soil_moisture_pct')} "
                f"temp={values.get('soil_temperature_c')} ph={values.get('soil_ph')} "
                f"ec={values.get('soil_ec_us_cm')}（null が正しい）"
            )
        node11 = next((n for n in nodes if n.get("display_id") == "node-11"), None)
        if node11:
            log(f"  node-11: depth_cm={node11.get('depth_cm')}（18cm）")
    except RuntimeError as exc:
        log(f"nodes 取得失敗: {exc}")

    try:
        hours = max(1, int(round(days * 24)))
        log(f"受入確認コマンド: GET {base_url}/api/v1/history?hours={hours}&interval=240")
        interval_q = max(1, int(round(min(1440, max(1, interval * 4 / 60)))))
        history = get_json(
            f"{base_url}/api/v1/history?hours={hours}&interval={interval_q}", api_key=api_key
        )
        points = history.get("points") or []
        filled = [p for p in points if p.get("count")]
        log(
            f"GET /api/v1/history?hours={hours}&interval={interval_q} : "
            f"{len(points)} 点中 {len(filled)} 点にデータ"
        )
        if points:
            last = filled[-1] if filled else None
            if last:
                log(f"  最新バケット: ts={last.get('ts')} moist={last.get('soil_moisture_pct')} count={last.get('count')}")
    except RuntimeError as exc:
        log(f"history 取得失敗: {exc}")

    try:
        alerts = get_json(f"{base_url}/api/v1/alerts?state=open&limit=200", api_key=api_key)
        items = alerts.get("alerts") or []
        types = sorted({a.get("type") for a in items})
        log(f"GET /api/v1/alerts        : OPEN {len(items)} 件 / 種別 {', '.join(types) or '-'}")
        for alert in items[:8]:
            log(f"  {alert.get('detected_at')} {alert.get('display_id')} "
                f"{alert.get('type')} ({alert.get('severity')}) {alert.get('title')}")
    except RuntimeError as exc:
        log(f"alerts 取得失敗: {exc}")


def run_monitor(base_url: str, api_key: str | None) -> None:
    """監視系アラート（comm_stop / battery_low / cal_expired）を即時評価する。"""
    for path in ("/api/v1/admin/run-monitor",):
        try:
            status, body, error = http_json(
                f"{base_url}{path}", {}, api_key=api_key, timeout=30.0
            )
        except RuntimeError as exc:  # 念のため
            log(f"POST {path}: {exc}")
            return
        if error is not None or status is None:
            log(f"POST {path}: 利用できません（{error or status}）— サーバ側の実装に依存します")
            return
        if 200 <= status < 300 and isinstance(body, dict):
            changed = body.get("changed") or {}
            log(
                f"POST {path}: ok — 作成 {changed.get('created') or 'なし'} / "
                f"解決 {changed.get('resolved') or 'なし'}"
            )
        else:
            log(f"POST {path}: HTTP {status} {body if not isinstance(body, dict) else body.get('detail')}")
        return


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------

def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="seed_demo.py",
        description="12 台 × 直近 7 日 × 10 分間隔のデモ履歴を API 経由で投入します（冪等）。",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=(
            "例:\n"
            "  python tools/seed_demo.py\n"
            "  python tools/seed_demo.py --days 3 --node-interval 600\n"
            "  python tools/seed_demo.py --dry-run\n"
            "  python tools/seed_demo.py --node node-04,node-06 --days 2\n"
        ),
    )
    parser.add_argument("--base-url", default=os.environ.get("TANOKAMI_BASE_URL", "http://127.0.0.1:8000"),
                        help="API のベース URL（既定: http://127.0.0.1:8000）")
    parser.add_argument("--days", type=float, default=7.0, help="何日ぶん作るか（既定 7）")
    parser.add_argument("--node-interval", type=int, default=600,
                        help="ノードあたりの記録間隔・秒（既定 600 = 10 分）")
    parser.add_argument("--batch-size", type=int, default=MAX_BATCH,
                        help=f"1 POST の件数（既定 {MAX_BATCH}、契約上の上限も {MAX_BATCH}）")
    parser.add_argument("--node", action="append", metavar="ID",
                        help="対象ノードを絞る（soil-node-01 / node-01）。複数回・カンマ区切り可")
    parser.add_argument("--scenario", default=None,
                        help="全ノード共通のシナリオ（既定は演示用に node-05=low_battery, node-09=dry、他 normal）")
    parser.add_argument("--plain", action="store_true",
                        help="全ノード normal にする（演示用の電池低下・乾燥をやめる）")
    parser.add_argument("--stop-hours", type=float, default=NODE04_STOP_HOURS,
                        help=f"node-04 の通信停止位置（何時間前で途切れるか。既定 {NODE04_STOP_HOURS:g}）")
    parser.add_argument("--dry-run", action="store_true", help="送信せず計画だけ表示")
    parser.add_argument("--no-verify", action="store_true", help="投入後の確認 GET をしない")
    parser.add_argument("--no-monitor", action="store_true",
                        help="最後に監視アラートの即時評価（POST /api/v1/admin/run-monitor）をしない")
    parser.add_argument("--api-key", default=os.environ.get("TANOKAMI_ADMIN_KEY", ""),
                        help="管理鍵（TANOKAMI_ADMIN_KEY）。")
    parser.add_argument("--timeout", type=float, default=60.0, help="1 リクエストのタイムアウト秒（既定 60）")
    parser.add_argument("--retries", type=int, default=3, help="再試行回数（既定 3）")
    parser.add_argument("--now", default=None,
                        help="基準時刻（ISO8601）。再現用。既定は実行時の現在時刻")
    parser.add_argument("--quiet", action="store_true", help="バッチごとの進捗を出さない")
    return parser


def resolve_devices(raw: list[str] | None, all_devices: list[str]) -> list[str]:
    if not raw:
        return list(all_devices)
    items: list[str] = []
    for entry in raw:
        for chunk in str(entry).replace(";", ",").split(","):
            key = sim.device_key(chunk)
            if key and key not in items:
                items.append(key)
    return items


def main(argv: list[str] | None = None) -> int:
    setup_stdio()
    parser = build_parser()
    args = parser.parse_args(argv)

    if args.days <= 0:
        parser.error("--days は正の値で指定してください。")
    if args.node_interval < 60:
        parser.error("--node-interval は 60 秒以上で指定してください（API の履歴集計は分単位のため）。")
    if not 1 <= args.batch_size <= MAX_BATCH:
        parser.error(f"--batch-size は 1〜{MAX_BATCH} で指定してください（契約 §4.1）。")

    base_url = args.base_url.rstrip("/")
    endpoint = f"{base_url}/api/v1/readings"
    api_key = args.api_key or None
    now = sim.parse_datetime(args.now) or datetime.now(sim.JST)

    all_devices = list(sim.NODE_META)
    devices = resolve_devices(args.node, all_devices)
    unknown = [d for d in devices if d not in sim.NODE_META]
    if unknown:
        parser.error(f"未知のノード: {', '.join(unknown)}（指定可能: {', '.join(all_devices)}）")

    scenarios: dict[str, str] = {}
    if args.scenario:
        scenarios = {device: args.scenario for device in devices}
    elif not args.plain:
        scenarios = {device: DEMO_NODE_SCENARIO.get(device, "normal") for device in devices}
    else:
        scenarios = {device: "normal" for device in devices}

    slots = build_slots(now, args.days, args.node_interval)
    plans = build_plans(
        devices, now=now, slots=slots, scenarios=scenarios, node_interval=args.node_interval
    )
    total = sum(plan.total for plan in plans)

    log(f"TANOKAMI デモ履歴シーダ v{__version__}")
    log(f"接続先     : {base_url}")
    log(f"期間       : 直近 {args.days:g} 日 / 間隔 {args.node_interval} 秒 / ノード {len(devices)} 台")
    log(f"投入予定   : {total} 件" + (f"（{total // min(args.batch_size, MAX_BATCH) + 1} POST 前後）" if total else ""))
    log("")

    if args.dry_run:
        log("[dry-run] /api/v1/meta の確認はスキップします。")
    else:
        meta = check_meta(base_url, api_key)
        log(
            f"サーバ確認 : backfill_allowed={meta.get('backfill_allowed')} "
            f"(max {meta.get('backfill_max_days', '?')} 日) version={meta.get('version')}"
        )

    # 停止時刻を反映（--stop-hours は node-04 のみ）
    if args.stop_hours != NODE04_STOP_HOURS:
        stop_ms = int((now - timedelta(hours=args.stop_hours)).timestamp() * 1000)
        for plan in plans:
            if plan.device_id == "soil-node-04":
                plan.stop_ms = stop_ms
                plan.slots = [slot for slot in slots if slot <= stop_ms]
                plan.stopped_slots = len(slots) - len(plan.slots)

    log("")
    log("ノード別計画:")
    for plan in plans:
        first = (
            datetime.fromtimestamp(plan.slots[0] / 1000.0, sim.JST).strftime("%m/%d %H:%M")
            if plan.slots else "-"
        )
        last = (
            datetime.fromtimestamp(plan.slots[-1] / 1000.0, sim.JST).strftime("%m/%d %H:%M")
            if plan.slots else "-"
        )
        note = ""
        if plan.device_id == "soil-node-04":
            note = f" / 通信停止: 最終 {last}（{plan.stopped_slots} スロット欠測）"
        if plan.device_id in ("soil-node-06", "soil-node-10"):
            note += " / 水分・地温のみ"
        if plan.device_id in ("soil-node-11", "soil-node-12"):
            note += " / 深さ18cm"
        log(
            f"  {plan.device_id:<13} {plan.scenario:<11} {plan.total:>5} 件 "
            f"boot={plan.boot_id} {first} → {last}{note}"
        )

    if args.dry_run:
        log("")
        for plan in plans[:1]:
            for batch in list(plan.batches(args.batch_size))[:1]:
                log("[dry-run] 先頭バッチの先頭レコード:")
                log(json.dumps(batch[0], ensure_ascii=False, indent=2))
        log("")
        log("dry-run のため送信していません。--dry-run を外すと投入します。")
        return 0

    log("")
    log("投入中...")
    started = time.monotonic()
    totals = {"accepted": 0, "duplicate": 0, "failed": 0, "batches": 0, "posted": 0}
    for plan in plans:
        stats = post_batches(
            endpoint,
            plan,
            batch_size=args.batch_size,
            api_key=api_key,
            timeout=args.timeout,
            retries=args.retries,
            dry_run=False,
            quiet=args.quiet,
        )
        for key in totals:
            totals[key] += stats.get(key, 0)
        if stats["failed"]:
            log("")
            log(f"失敗があったため中断しました（{plan.device_id}）。", file=sys.stderr)
            return 1

    elapsed = max(time.monotonic() - started, 1e-9)
    log("")
    log("=== 投入レポート ===")
    log(f"POST 回数    : {totals['batches']}（送信 {totals['posted']} 件）")
    log(f"新規保存     : {totals['accepted']} 件")
    log(f"重複スキップ : {totals['duplicate']} 件"
        + ("（2 回目以降の実行。履歴は増えていません）" if totals["duplicate"] else ""))
    log(f"失敗         : {totals['failed']} 件")
    log(f"所要時間     : {elapsed:.1f}s（{totals['posted'] / elapsed:.0f} 件/秒）")

    if not args.no_monitor:
        log("")
        run_monitor(base_url, api_key)

    if not args.no_verify:
        verify(base_url, api_key, days=args.days, interval=args.node_interval)

    log("")
    log("ブラウザで確認: " + base_url + "/index.html , " + base_url + "/history.html")
    log("（同じコマンドを再実行しても duplicate になるだけで、履歴は二重になりません）")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        print("\n中断しました。", file=sys.stderr)
        sys.exit(130)
