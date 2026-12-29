"""設定キャッシュの回帰テスト（サーバ不要・ユニットテスト）.

リクエスト単位キャッシュ（`settings.request_scope()`）が
  - スコープ内で DB 参照を減らす
  - スコープを抜けると破棄される
  - 書き込み後は `invalidate()` で新しい値を返す
ことを確認する。実 DB は触らず、スコープの有無だけを見る。
"""

from __future__ import annotations

import os
import sqlite3
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from backend.app import config, settings  # noqa: E402


class TestRequestCache(unittest.TestCase):
    maxDiff = None

    def setUp(self):  # noqa: N802
        self.tmp = Path(tempfile.mkdtemp(prefix="tanokami_cache_test_"))
        self.original_db = config.DB_PATH
        config.DB_PATH = self.tmp / "cache.db"
        from backend.app import db

        db.init_db()
        self.db = db
        self.connects = 0
        self._original_connect = sqlite3.connect

    def tearDown(self):  # noqa: N802
        sqlite3.connect = self._original_connect
        config.DB_PATH = self.original_db
        import shutil

        shutil.rmtree(self.tmp, ignore_errors=True)

    def count_connects(self) -> None:
        original = self._original_connect
        counter = {"n": 0}

        def counting(*args, **kwargs):
            counter["n"] += 1
            return original(*args, **kwargs)

        sqlite3.connect = counting
        self.counter = counter

    def test_scope_reduces_db_access(self):
        """スコープ内では同じ設定を何度読んでも DB 接続は 1 回に抑えられる。"""
        self.count_connects()
        with settings.request_scope():
            for _ in range(12):
                settings.thresholds()
                settings.crop_label("spinach")
        self.assertEqual(
            self.counter["n"], 2,
            f"スコープ内で DB 接続が多い（期待 2 = thresholds + crops）: {self.counter['n']}",
        )

    def test_without_scope_does_not_cache(self):
        """スコープ外（バックグラウンド処理・テスト）ではキャッシュしない。

        常駐プロセスで古い設定を握り続けないようにするため。
        """
        self.count_connects()
        for _ in range(3):
            settings.thresholds()
        self.assertEqual(
            self.counter["n"], 3,
            f"スコープ外でキャッシュされた: {self.counter['n']}",
        )

    def test_scope_is_discarded_after_exit(self):
        """スコープを抜けたら別リクエスト扱い（次のスコープで読み直す）。"""
        self.count_connects()
        with settings.request_scope():
            settings.thresholds()
            settings.thresholds()
        self.assertEqual(self.counter["n"], 1)
        self.count_connects()
        with settings.request_scope():
            settings.thresholds()
        self.assertEqual(
            self.counter["n"], 1,
            "前のリクエストのキャッシュが残っている",
        )

    def test_invalidate_reflects_new_values(self):
        """書き込み後に invalidate すると、同じスコープ内でも新しい値を返す。"""
        with settings.request_scope():
            before = settings.thresholds()["moist_margin_pct"]
            self.assertAlmostEqual(before, 5.0, places=3)

            # 設定を書き換える（本番では PATCH ハンドラが行う）
            self.db.save_alert_settings({"moist_margin_pct": 8.0})
            settings.invalidate()

            after = settings.thresholds()["moist_margin_pct"]
            self.assertAlmostEqual(
                after, 8.0,
                msg=f"invalidate 後も古い値を返している: {after}",
            )

    def test_nested_scopes_are_independent(self):
        """スコープが入れ子になっても壊れない（ContextVar の独立性）。"""
        self.count_connects()
        with settings.request_scope():
            settings.thresholds()
            with settings.request_scope():
                settings.thresholds()
                settings.thresholds()
            settings.thresholds()
        # 内側で 1 回、外側で 1 回（内側のスコープは独立）
        self.assertGreaterEqual(self.counter["n"], 2, "入れ子で壊れている")

    def test_crop_catalog_is_cached_in_scope(self):
        self.count_connects()
        with settings.request_scope():
            for _ in range(12):
                settings.crop_catalog()
        self.assertEqual(
            self.counter["n"], 1,
            f"作物カタログが毎回 DB を引いている: {self.counter['n']}",
        )

    def test_farm_summary_is_cached_in_scope(self):
        self.count_connects()
        with settings.request_scope():
            for _ in range(12):
                settings.farm_summary()
        self.assertEqual(
            self.counter["n"], 1,
            f"圃場設定が毎回 DB を引いている: {self.counter['n']}",
        )

    def test_crop_ranges_fall_back_to_config(self):
        """DB に無い作物は config の定義に戻る（キャッシュ経由でも同じ）。"""
        with settings.request_scope():
            ranges = settings.crop_ranges("unknown-crop")
        self.assertIn("moist", ranges, f"フォールバックに失敗: {ranges}")
        self.assertIsInstance(ranges["moist"], tuple)


if __name__ == "__main__":
    unittest.main(verbosity=2)
