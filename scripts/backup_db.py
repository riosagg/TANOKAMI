"""SQLite のオンラインバックアップと世代管理.

サーバ（uvicorn）を止めずにバックアップを取れるよう、SQLite の `VACUUM INTO` を使う。
WAL モードのまま整合性のあるスナップショットが作れるため、稼働中の実行で問題ない
（読み取りトランザクションとして扱われ、書き込みはブロックしない）。

取得したバックアップは `PRAGMA integrity_check` と主要テーブルの行数で検証し、
壊れていればファイルを削除して失敗として扱う（壊れたバックアップを残さない）。

世代管理:
  - 直近 N 日分の「日次」バックアップを残す（既定 30 日）
  - 各月の最初のバックアップを「月次」として残す（既定は無期限）
  - それ以外は削除する

使い方:
    python scripts/backup_db.py
    python scripts/backup_db.py --dry-run
    python scripts/backup_db.py --keep-daily 14 --out D:\\backup\\tanokami
"""

from __future__ import annotations

import argparse
import os
import shutil
import sqlite3
import sys
import time
from datetime import datetime, timedelta
from pathlib import Path
from urllib.parse import quote

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_DB = ROOT / "backend" / "data" / "tanokami.db"
DEFAULT_OUT = ROOT / "backend" / "backups"
NAME_PREFIX = "tanokami"
NAME_SUFFIX = ".db"

# 検証で行数を確認するテーブル（空でも構わないが、存在と読めることは確かめる）
EXPECTED_TABLES = (
    "devices",
    "readings",
    "alerts",
    "calibrations",
    "sensor_parts",
    "crop_profiles",
    "farm_settings",
    "alert_settings",
)


def parse_stamp(path: Path) -> datetime | None:
    """ファイル名 tanokami-YYYYMMDD-HHMMSS.db から日時を取り出す。"""
    stem = path.stem
    if not stem.startswith(f"{NAME_PREFIX}-"):
        return None
    text = stem[len(NAME_PREFIX) + 1:]
    for fmt in ("%Y%m%d-%H%M%S", "%Y%m%d"):
        try:
            return datetime.strptime(text, fmt)
        except ValueError:
            continue
    return None


def find_backups(out_dir: Path) -> list[tuple[Path, datetime]]:
    if not out_dir.is_dir():
        return []
    found: list[tuple[Path, datetime]] = []
    for path in out_dir.glob(f"{NAME_PREFIX}-*{NAME_SUFFIX}"):
        stamp = parse_stamp(path)
        if stamp is not None:
            found.append((path, stamp))
    found.sort(key=lambda pair: pair[1])
    return found


def plan_retention(
    backups: list[tuple[Path, datetime]], keep_daily: int, keep_monthly: int, now: datetime
) -> tuple[list[tuple[Path, datetime]], list[tuple[Path, datetime]]]:
    """(残す, 消す) に振り分ける。

    入力の並び順に依存しないよう、内部で古い順に並べ替える
    （月次の代表は「その月で最も古いバックアップ」）。
    """
    backups = sorted(backups, key=lambda pair: pair[1])
    keep: list[tuple[Path, datetime]] = []
    drop: list[tuple[Path, datetime]] = []
    daily_floor = (now - timedelta(days=max(0, keep_daily))).date()

    # 月次の代表（その月の最初のバックアップ）を集める
    monthly_reps: dict[tuple[int, int], Path] = {}
    for path, stamp in backups:
        key = (stamp.year, stamp.month)
        monthly_reps.setdefault(key, path)

    # 月次として残す対象（新しい月から keep_monthly 件。0 なら全部）
    monthly_keep: set[Path] = set()
    if keep_monthly > 0:
        ordered = sorted(monthly_reps.items(), reverse=True)[:keep_monthly]
        monthly_keep = {path for _, path in ordered}
    else:
        monthly_keep = set(monthly_reps.values())

    for path, stamp in backups:
        if stamp.date() >= daily_floor:
            keep.append((path, stamp))  # 日次として残す
        elif path in monthly_keep:
            keep.append((path, stamp))  # 月次として残す
        else:
            drop.append((path, stamp))
    return keep, drop


def human_size(size: int) -> str:
    if size >= 1024 * 1024:
        return f"{size / 1048576:.1f} MB"
    if size >= 1024:
        return f"{size / 1024:.0f} KB"
    return f"{size} B"


def readonly_uri(path: Path) -> str:
    # ファイル名中の # や ? で URI の mode=ro が途切れないようにする。
    filename = quote(str(path.absolute()), safe="/:")
    return f"file:{filename}?mode=ro"


def verify_backup(path: Path) -> tuple[bool, str, dict[str, int]]:
    """バックアップの整合性と行数を確認する。"""
    counts: dict[str, int] = {}
    try:
        conn = sqlite3.connect(readonly_uri(path), uri=True)
    except sqlite3.Error as err:
        return False, f"開けません: {err}", counts
    try:
        result = conn.execute("PRAGMA integrity_check").fetchone()
        message = str(result[0]) if result else "no result"
        if message != "ok":
            return False, f"integrity_check={message}", counts
        existing = {
            row[0]
            for row in conn.execute(
                "SELECT name FROM sqlite_master WHERE type='table'"
            ).fetchall()
        }
        missing = [name for name in EXPECTED_TABLES if name not in existing]
        if missing:
            return False, f"テーブルが欠けています: {', '.join(missing)}", counts
        for name in EXPECTED_TABLES:
            counts[name] = int(conn.execute(f"SELECT COUNT(*) FROM {name}").fetchone()[0])
        return True, "ok", counts
    except sqlite3.Error as err:
        return False, f"検証中にエラー: {err}", counts
    finally:
        conn.close()


def make_backup(db_path: Path, out_dir: Path, *, stamp: datetime) -> tuple[Path, int]:
    """VACUUM INTO で 1 ファイルにスナップショットを作る。

    同じ秒に 2 回実行された場合は上書きせず、連番を付けて別ファイルにする
    （既存のバックアップを壊さない）。
    """
    out_dir.mkdir(parents=True, exist_ok=True)
    base = f"{NAME_PREFIX}-{stamp.strftime('%Y%m%d-%H%M%S')}"
    target = out_dir / f"{base}{NAME_SUFFIX}"
    if target.exists():
        for index in range(1, 100):
            candidate = out_dir / f"{base}-{index:02d}{NAME_SUFFIX}"
            if not candidate.exists():
                target = candidate
                break
        else:
            raise FileExistsError(f"連番の上限に達しました: {base}")
    # VACUUM INTO は SQL リテラルなので、パス中のシングルクォートをエスケープする
    literal = str(target).replace("'", "''")
    conn = sqlite3.connect(readonly_uri(db_path), uri=True, timeout=30)
    try:
        conn.execute("PRAGMA busy_timeout=30000")
        conn.execute(f"VACUUM INTO '{literal}'")
    finally:
        conn.close()
    return target, target.stat().st_size


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="SQLite のオンラインバックアップ（VACUUM INTO）と世代管理"
    )
    parser.add_argument("--db", default=str(DEFAULT_DB), help="バックアップ対象の DB")
    parser.add_argument("--out", default=str(DEFAULT_OUT), help="保存先ディレクトリ")
    parser.add_argument("--keep-daily", type=int, default=30, help="日次で残す日数（既定30）")
    parser.add_argument(
        "--keep-monthly", type=int, default=0,
        help="月次で残す件数（0=無期限、既定0）",
    )
    parser.add_argument("--dry-run", action="store_true", help="取得も削除もせず計画だけ表示")
    parser.add_argument("--no-verify", action="store_true", help="取得後の検証を省略")
    parser.add_argument("--quiet", action="store_true", help="成功時の詳細を減らす")
    args = parser.parse_args(argv)

    db_path = Path(args.db).expanduser().resolve()
    out_dir = Path(args.out).expanduser().resolve()
    now = datetime.now()

    if not db_path.is_file():
        print(f"対象の DB が見つかりません: {db_path}", file=sys.stderr)
        return 2

    size_before = db_path.stat().st_size
    if not args.quiet:
        print(f"対象 : {db_path}（{human_size(size_before)}）")
        print(f"保存先: {out_dir}")

    if args.dry_run:
        target = out_dir / f"{NAME_PREFIX}-{now.strftime('%Y%m%d-%H%M%S')}{NAME_SUFFIX}"
        backups = find_backups(out_dir)
        keep, drop = plan_retention(
            backups + [(target, now)], args.keep_daily, args.keep_monthly, now
        )
        if not args.quiet:
            print(f"[dry-run] 作成予定: {target.name}")
            print(f"[dry-run] 既存 {len(backups)} 件 / 実行後に残る {len(keep)} 件 / 消す {len(drop)} 件")
            for path, stamp in drop:
                print(f"  削除予定: {path.name}")
        return 0

    try:
        target, size_after = make_backup(db_path, out_dir, stamp=now)
    except (sqlite3.Error, OSError) as err:
        print(f"バックアップに失敗しました: {err}", file=sys.stderr)
        return 1

    if not args.quiet:
        print(f"取得 : {target.name}（{human_size(size_after)}）")

    if not args.no_verify:
        ok, message, counts = verify_backup(target)
        if not ok:
            print(f"検証に失敗したため、このバックアップを削除します: {message}", file=sys.stderr)
            try:
                target.unlink()
            except OSError:
                pass
            return 1
        if not args.quiet:
            readings = counts.get("readings", 0)
            print(
                f"検証 : {message}（devices={counts.get('devices', 0)} / "
                f"readings={readings} / alerts={counts.get('alerts', 0)}）"
            )

    backups = find_backups(out_dir)
    keep, drop = plan_retention(backups, args.keep_daily, args.keep_monthly, now)
    removed = 0
    for path, _stamp in drop:
        try:
            path.unlink()
            removed += 1
        except OSError as err:
            print(f"削除できません: {path.name}（{err}）", file=sys.stderr)
    if not args.quiet:
        total = sum(p.stat().st_size for p, _ in keep if p.is_file())
        print(
            f"世代管理: 残す {len(keep)} 件（{human_size(total)}） / 削除 {removed} 件"
        )
    return 0


if __name__ == "__main__":
    sys.exit(main())
