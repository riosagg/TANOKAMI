"""バックアップ機能の回帰テスト（サーバ不要・一時ディレクトリで完結）.

`scripts/backup_db.py` のうち DB を作らずに検証できる部分を対象にする:

  - ファイル名から日時を読む
  - 世代管理（日次 + 月次）の振り分け
  - 壊れたファイルを「壊れている」と判定する
  - 実 DB（小さな使い捨て SQLite）から取得 → 検証まで通る
  - 同じ秒に連続実行しても既存ファイルを壊さない

実運用の DB（backend/data/tanokami.db）には触れない。
"""

from __future__ import annotations

import sqlite3
import sys
import tempfile
import unittest
from datetime import datetime, timedelta
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))

import backup_db  # noqa: E402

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

SCHEMA = """
CREATE TABLE devices (device_id TEXT PRIMARY KEY);
CREATE TABLE readings (id INTEGER PRIMARY KEY AUTOINCREMENT, device_id TEXT);
CREATE TABLE alerts (id INTEGER PRIMARY KEY AUTOINCREMENT);
CREATE TABLE calibrations (id INTEGER PRIMARY KEY AUTOINCREMENT);
CREATE TABLE sensor_parts (device_id TEXT);
CREATE TABLE crop_profiles (crop TEXT);
CREATE TABLE farm_settings (profile TEXT);
CREATE TABLE alert_settings (profile TEXT);
"""


def make_source_db(path: Path, readings: int = 3) -> None:
    conn = sqlite3.connect(path)
    conn.executescript(SCHEMA)
    conn.execute("INSERT INTO devices VALUES ('soil-node-01')")
    for index in range(readings):
        conn.execute("INSERT INTO readings (device_id) VALUES ('soil-node-01')")
    conn.execute("INSERT INTO crop_profiles VALUES ('spinach')")
    conn.commit()
    conn.close()


class BackupTestCase(unittest.TestCase):
    maxDiff = None

    def setUp(self):  # noqa: N802
        self.tmp = Path(tempfile.mkdtemp(prefix="tanokami_backup_test_"))

    def tearDown(self):  # noqa: N802
        import shutil

        shutil.rmtree(self.tmp, ignore_errors=True)


class TestParseStamp(BackupTestCase):
    def test_parse_datetime_name(self):
        path = self.tmp / "tanokami-20261127-131500.db"
        stamp = backup_db.parse_stamp(path)
        self.assertEqual(stamp, datetime(2026, 11, 27, 13, 15, 0))

    def test_parse_other_names_returns_none(self):
        for name in ("backup.db", "tanokami.db", "other-20261127-131500.db", "tanokami-broken.db"):
            self.assertIsNone(backup_db.parse_stamp(self.tmp / name), f"{name} を日時として解釈した")

    def test_find_backups_is_sorted(self):
        names = [
            "tanokami-20261127-131500.db",
            "tanokami-20261120-090000.db",
            "tanokami-20261125-120000.db",
        ]
        for name in names:
            (self.tmp / name).write_bytes(b"")
        found = backup_db.find_backups(self.tmp)
        self.assertEqual(
            [p.name for p, _ in found],
            [
                "tanokami-20261120-090000.db",
                "tanokami-20261125-120000.db",
                "tanokami-20261127-131500.db",
            ],
            "古い順に並んでいない",
        )

    def test_find_backups_missing_dir(self):
        self.assertEqual(backup_db.find_backups(self.tmp / "nosuch"), [])


class TestRetention(BackupTestCase):
    def make_backups(self, days_ago: tuple[int, ...]) -> list[tuple[Path, datetime]]:
        now = datetime(2026, 11, 27, 13, 0, 0)
        out = []
        for offset in days_ago:
            stamp = now - timedelta(days=offset)
            path = self.tmp / f"tanokami-{stamp.strftime('%Y%m%d-%H%M%S')}.db"
            path.write_bytes(b"")
            out.append((path, stamp))
        return out

    def test_keep_daily_window(self):
        backups = self.make_backups((0, 1, 5, 10, 29, 40, 200))
        now = datetime(2026, 11, 27, 13, 0, 0)
        keep, drop = backup_db.plan_retention(backups, keep_daily=30, keep_monthly=0, now=now)
        kept_days = {stamp.date() for _, stamp in keep}
        # 直近30日は残る
        for offset in (0, 1, 5, 10, 29):
            self.assertIn((now - timedelta(days=offset)).date(), kept_days, f"{offset}日前が残っていない")
        # 月次（=その月の最初のバックアップ）として古いものも残る
        self.assertTrue(len(drop) <= 1, f"消す対象が多い: {[p.name for p, _ in drop]}")

    def test_keep_daily_zero_and_monthly_limited(self):
        backups = self.make_backups((0, 1, 5, 10, 29, 40, 70, 200))
        now = datetime(2026, 11, 27, 13, 0, 0)
        keep, drop = backup_db.plan_retention(backups, keep_daily=7, keep_monthly=2, now=now)
        self.assertGreaterEqual(len(drop), 3, f"古いものが十分に消えない: {len(drop)}")
        self.assertGreaterEqual(len(keep), 3, f"直近が残っていない: {len(keep)}")
        # 同じバックアップが keep と drop の両方に入らないこと
        keep_names = {p.name for p, _ in keep}
        drop_names = {p.name for p, _ in drop}
        self.assertFalse(keep_names & drop_names, f"振り分けが重複: {keep_names & drop_names}")
        # 全件がいずれかに振り分けられていること
        self.assertEqual(len(keep) + len(drop), len(backups), "振り分け漏れがある")

    def test_all_backups_accounted_for(self):
        backups = self.make_backups((0, 3, 15, 60, 400))
        now = datetime(2026, 11, 27, 13, 0, 0)
        for daily in (0, 1, 7, 30, 365):
            keep, drop = backup_db.plan_retention(backups, keep_daily=daily, keep_monthly=0, now=now)
            self.assertEqual(
                len(keep) + len(drop), len(backups),
                f"keep_daily={daily} で件数が合わない（keep={len(keep)} drop={len(drop)}）",
            )


class TestVerify(BackupTestCase):
    def test_verify_valid_database(self):
        src = self.tmp / "src.db"
        make_source_db(src, readings=2)
        ok, message, counts = backup_db.verify_backup(src)
        self.assertTrue(ok, f"正常な DB を ok と判定しない: {message}")
        self.assertEqual(counts["readings"], 2, f"readings の件数が違う: {counts}")

    def test_verify_corrupt_file(self):
        broken = self.tmp / "tanokami-20260101-000000.db"
        broken.write_bytes(b"this is not a sqlite database")
        ok, message, _ = backup_db.verify_backup(broken)
        self.assertFalse(ok, "壊れたファイルを ok と判定した")
        self.assertTrue(message, "失敗理由が空")

    def test_verify_missing_tables(self):
        partial = self.tmp / "partial.db"
        conn = sqlite3.connect(partial)
        conn.execute("CREATE TABLE devices (device_id TEXT)")
        conn.commit()
        conn.close()
        ok, message, _ = backup_db.verify_backup(partial)
        self.assertFalse(ok, "テーブル不足の DB を ok と判定した")
        self.assertIn("テーブル", message, f"理由がテーブル不足でない: {message}")


class TestMakeBackup(BackupTestCase):
    def test_make_and_verify(self):
        source_dir = self.tmp / "受信 #1%"
        source_dir.mkdir()
        src = source_dir / "src.db"
        make_source_db(src, readings=4)
        out = self.tmp / "復元 #1%"
        stamp = datetime(2026, 11, 27, 13, 0, 0)
        target, size = backup_db.make_backup(src, out, stamp=stamp)
        self.assertTrue(target.exists(), "バックアップファイルが作られていない")
        self.assertEqual(target.name, "tanokami-20261127-130000.db")
        self.assertGreater(size, 0, "ファイルサイズが 0")
        ok, message, counts = backup_db.verify_backup(target)
        self.assertTrue(ok, f"取得したバックアップの検証に失敗: {message}")
        self.assertEqual(counts["readings"], 4, f"行数が違う: {counts}")

    def test_same_second_does_not_overwrite(self):
        src = self.tmp / "src.db"
        make_source_db(src, readings=1)
        out = self.tmp / "out"
        stamp = datetime(2026, 11, 27, 13, 0, 0)
        first, _ = backup_db.make_backup(src, out, stamp=stamp)
        second, _ = backup_db.make_backup(src, out, stamp=stamp)
        self.assertNotEqual(first.name, second.name, "同じ秒で同名になった（既存を上書きする）")
        self.assertTrue(first.exists() and second.exists(), "連番ファイルが作られていない")

    def test_missing_source_db(self):
        rc = backup_db.main(["--db", str(self.tmp / "nosuch.db"), "--out", str(self.tmp / "out"), "--quiet"])
        self.assertEqual(rc, 2, f"存在しない DB で終了コードが 2 でない: {rc}")

    def test_main_runs_and_reports_ok(self):
        src = self.tmp / "src.db"
        make_source_db(src, readings=2)
        out = self.tmp / "out"
        rc = backup_db.main(["--db", str(src), "--out", str(out), "--quiet"])
        self.assertEqual(rc, 0, "backup_db.main が失敗した")
        created = sorted(out.glob("tanokami-*.db"))
        self.assertTrue(created, "バックアップが作られていない")
        ok, message, counts = backup_db.verify_backup(created[-1])
        self.assertTrue(ok, f"作成されたバックアップが壊れている: {message}")
        self.assertEqual(counts["readings"], 2)

    def test_dry_run_creates_nothing(self):
        src = self.tmp / "src.db"
        make_source_db(src)
        out = self.tmp / "out"
        rc = backup_db.main(["--db", str(src), "--out", str(out), "--dry-run", "--quiet"])
        self.assertEqual(rc, 0, "dry-run が失敗した")
        self.assertEqual(sorted(out.glob("tanokami-*.db")) if out.is_dir() else [], [], "dry-run でファイルが作られた")

    def test_retention_removes_old_files(self):
        src = self.tmp / "src.db"
        make_source_db(src)
        out = self.tmp / "out"
        out.mkdir(parents=True)
        # 古い（keep_daily の外側）ダミーを作る
        for offset in (100, 200, 300):
            stamp = datetime(2026, 11, 27, 13, 0, 0) - timedelta(days=offset)
            (out / f"tanokami-{stamp.strftime('%Y%m%d-%H%M%S')}.db").write_bytes(b"")
        # 月次として残るのは「その月の最初」だけなので、月をずらして作成してある
        rc = backup_db.main(
            ["--db", str(src), "--out", str(out), "--keep-daily", "1", "--keep-monthly", "1", "--quiet"]
        )
        self.assertEqual(rc, 0, "世代管理付きの実行が失敗した")
        remaining = {p.name for p in out.glob("tanokami-*.db")}
        self.assertTrue(remaining, "バックアップが全部消えた")
        self.assertLess(len(remaining), 4, f"古いバックアップが消えていない: {remaining}")


class TestRestoreDrill(BackupTestCase):
    """復旧ドリル（バックアップを実際に DB として戻せるか）。

    README §6「復旧手順」を**そのまま実行して**確かめる。取得と検証だけでは
    「戻せないバックアップ」を見逃す。ここでは:

      1. 元 DB を作る（データ入り）
      2. バックアップを取る
      3. 元 DB を壊す（復旧対象の事故を模擬）
      4. README の手順どおりに戻す（退避 → コピー → WAL 削除）
      5. 戻した DB を開いて**中身が一致する**ことを確認

    実運用の DB には触れない（すべて一時ディレクトリ）。
    """

    def _restore(self, backup: Path, live: Path) -> None:
        """README §6 の手順を実行する（退避 → コピー → WAL/SHM 削除）。"""
        import shutil

        # 2) 現在の DB を退避（上書きしない）
        if live.exists():
            shutil.move(str(live), str(live) + ".before-restore")
        # 3) バックアップを戻す
        shutil.copyfile(backup, live)
        # WAL の残骸も消す（これを忘れると古い WAL が適用されて壊れる）
        for suffix in ("-wal", "-shm"):
            leftover = Path(str(live) + suffix)
            if leftover.exists():
                leftover.unlink()

    def test_restore_recovers_all_rows(self):
        """バックアップから戻すと、全行が同じ状態で復元される。"""
        src = self.tmp / "live.db"
        make_source_db(src, readings=5)

        # 1) バックアップを取る
        out = self.tmp / "backups"
        backup, _ = backup_db.make_backup(src, out, stamp=datetime(2026, 11, 27, 13, 0, 0))

        # 2) 事故を模擬（データを全部消す）
        conn = sqlite3.connect(src)
        conn.execute("DELETE FROM readings")
        conn.execute("DELETE FROM devices")
        conn.commit()
        conn.close()

        # 3) README の手順で戻す
        self._restore(backup, src)

        # 4) 戻した DB を開いて中身を確認
        conn = sqlite3.connect(src)
        try:
            readings = conn.execute("SELECT COUNT(*) FROM readings").fetchone()[0]
            devices = conn.execute("SELECT COUNT(*) FROM devices").fetchone()[0]
        finally:
            conn.close()
        self.assertEqual(readings, 5, f"復旧後の readings が {readings} 件（5 件であるべき）")
        self.assertEqual(devices, 1, f"復旧後の devices が {devices} 件")

    def test_restore_leaves_no_stale_wal(self):
        """復旧後に WAL / SHM が残っていない（残ると古い内容が適用される）。"""
        src = self.tmp / "live.db"
        make_source_db(src, readings=3)
        out = self.tmp / "backups"
        backup, _ = backup_db.make_backup(src, out, stamp=datetime(2026, 11, 27, 13, 0, 0))

        # WAL モードで開いて書き込み、-wal を残す
        conn = sqlite3.connect(src)
        conn.execute("PRAGMA journal_mode=WAL")
        conn.execute("INSERT INTO readings (device_id) VALUES ('stale')")
        conn.commit()
        self.assertTrue(Path(str(src) + "-wal").exists(), "WAL が作られていない（テスト前提の失敗）")
        # README 手順 1「サーバを止める」に相当。開いたままだと Windows では復旧できない
        conn.close()

        self._restore(backup, src)

        for suffix in ("-wal", "-shm"):
            leftover = Path(str(src) + suffix)
            self.assertFalse(leftover.exists(), f"復旧後に {suffix} が残っている")

        # 戻した DB はバックアップ時点の内容（'stale' が入っていない）
        conn = sqlite3.connect(src)
        try:
            stale = conn.execute(
                "SELECT COUNT(*) FROM readings WHERE device_id = 'stale'").fetchone()[0]
        finally:
            conn.close()
        self.assertEqual(stale, 0, "復旧後に WAL の内容（stale 行）が適用されている")

    def test_restore_requires_stopping_server_first(self):
        """DB を開いたままでは復旧できない（README 手順 1「サーバを止める」が必須）。

        Windows では開いている SQLite ファイルを移動/上書きできない。
        **これは制約ではなく安全装置**（稼働中に差し替えると壊れる）。
        README の手順が「まず止める」と書いている理由をテストで固定する。
        """
        src = self.tmp / "live.db"
        make_source_db(src, readings=2)
        out = self.tmp / "backups"
        backup, _ = backup_db.make_backup(src, out, stamp=datetime(2026, 11, 27, 13, 0, 0))

        conn = sqlite3.connect(src)
        try:
            conn.execute("PRAGMA journal_mode=WAL")
            conn.execute("INSERT INTO readings (device_id) VALUES ('open')")
            conn.commit()
            # 開いたまま復旧しようとすると失敗する
            with self.assertRaises(OSError):
                self._restore(backup, src)
        finally:
            conn.close()

        # 止めれば成功する
        self._restore(backup, src)
        ok, message, counts = backup_db.verify_backup(src)
        self.assertTrue(ok, f"停止後に復旧できない: {message}")
        self.assertEqual(counts["readings"], 2)

    def test_restore_keeps_previous_db_as_before_restore(self):
        """元の DB が `.before-restore` として退避されている（上書きしない）。"""
        src = self.tmp / "live.db"
        make_source_db(src, readings=2)
        out = self.tmp / "backups"
        backup, _ = backup_db.make_backup(src, out, stamp=datetime(2026, 11, 27, 13, 0, 0))

        conn = sqlite3.connect(src)
        conn.execute("INSERT INTO readings (device_id) VALUES ('after-backup')")
        conn.commit()
        conn.close()

        self._restore(backup, src)

        aside = Path(str(src) + ".before-restore")
        self.assertTrue(aside.exists(), "退避ファイルが作られていない（上書きした可能性）")
        conn = sqlite3.connect(aside)
        try:
            after = conn.execute(
                "SELECT COUNT(*) FROM readings WHERE device_id = 'after-backup'").fetchone()[0]
        finally:
            conn.close()
        self.assertEqual(after, 1, "退避した DB にバックアップ後の行が残っていない")

    def test_restored_db_passes_verify(self):
        """復旧した DB が verify_backup を通る（壊れていない）。"""
        src = self.tmp / "live.db"
        make_source_db(src, readings=4)
        out = self.tmp / "backups"
        backup, _ = backup_db.make_backup(src, out, stamp=datetime(2026, 11, 27, 13, 0, 0))

        self._restore(backup, src)
        ok, message, counts = backup_db.verify_backup(src)
        self.assertTrue(ok, f"復旧した DB が検証を通らない: {message}")
        self.assertEqual(counts["readings"], 4)


if __name__ == "__main__":
    unittest.main(verbosity=2)
