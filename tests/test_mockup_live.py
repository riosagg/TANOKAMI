"""画面（mockup）の実データ接続の回帰テスト（サーバ不要）.

**なぜ必要か**: 画面の JS は Python/Go のどちらのサーバでも同じファイルが配信される。
サーバ API のテスト（`tests/test_api.py` 等）は通っても、**画面側が実データを
使っていない**ことは検出できない。実際に次の 2 つが起きていた:

  1. 概要のアラート欄が「一度も受信していない子機」を通信停止扱いし、
     初回起動で 12 枚の偽アラートを生成 → 固定高さのカードからはみ出して崩れた
  2. 環境の推移グラフが `/api/v1/history` を呼ばず、静的なデモ波形のまま
     「参考波形」と表示していた → 値が反映されない

ここでは **静的ファイルの中身**を検査して、実データ接続が外れていないかを見る。
DOM の見た目は `tools/verify_parity.py` が両サーバで比較する。
"""

from __future__ import annotations

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
INDEX = ROOT / "mockup" / "index-page.js"
ALERTS = ROOT / "mockup" / "alerts-page.js"
HISTORY = ROOT / "mockup" / "history.html"
LIVE_DATA = ROOT / "mockup" / "live-data.js"


class TestIndexLiveAlerts(unittest.TestCase):
    """概要のアラート欄が「サーバの判定」を使っているか。"""

    def setUp(self):  # noqa: N802
        self.source = INDEX.read_text(encoding="utf-8")

    def test_uses_alerts_api(self):
        """アラートは /api/v1/alerts から取る（offline の台数から作らない）。"""
        self.assertIn("api/v1/alerts", self.source,
                      "アラート欄が /api/v1/alerts を使っていない（通信状態から生成している）")

    def test_does_not_treat_never_received_as_comm_stop(self):
        """一度も受信していない子機を通信停止扱いしない。

        初回起動では全台が offline になる。これを通信停止として扱うと
        「12台が通信停止」という偽アラートが並ぶ。
        """
        self.assertIn("hasEverReceived", self.source,
                      "「一度も受信していない」の判定が無い（初回起動で偽アラートが出る）")
        # 未受信は「未設置」「受信待ち」として案内する
        self.assertTrue(
            "受信待ち" in self.source or "未受信" in self.source,
            "未受信の状態を利用者に伝えていない",
        )

    def test_caps_alert_cards(self):
        """アラートカードは上限つきで描く（固定高さのカードからはみ出さない）。"""
        self.assertIn("ALERT_CARDS_MAX", self.source,
                      "アラートカードの上限が無い（件数が多いとレイアウトが崩れる）")
        # 残りは「他 N 件」で示す
        self.assertIn("alert-more", self.source,
                      "残件数の表示が無い（上限で切ったことが分からない）")

    def test_empty_state_is_shown(self):
        """アラートが 0 件なら空状態を出す。"""
        self.assertIn("未対応のアラートはありません", self.source)

    def test_fallback_when_alerts_unavailable(self):
        """アラート取得に失敗しても画面を壊さない。"""
        self.assertIn("アラートを取得できません", self.source,
                      "取得失敗時の表示が無い")


class TestIndexLiveTrend(unittest.TestCase):
    """環境の推移グラフが実履歴を使っているか。"""

    def setUp(self):  # noqa: N802
        self.source = INDEX.read_text(encoding="utf-8")

    def test_fetches_history(self):
        """環境の推移は /api/v1/history から取る。"""
        self.assertIn("api/v1/history", self.source,
                      "環境の推移が履歴APIを使っていない（デモ波形のまま）")

    def test_draws_from_series(self):
        """履歴の値を SVG に描く関数がある。"""
        self.assertIn("renderMiniTrend", self.source,
                      "履歴からグラフを描く処理が無い")
        # 欠測（null）を線でつながない
        self.assertIn("trendRuns", self.source,
                      "欠測を飛ばして線を引く処理が無い（null を 0 として描く恐れ）")

    def test_clears_demo_waveform_when_no_history(self):
        """履歴が無いときはデモ波形を消す（実データと誤認させない）。"""
        self.assertIn("clearMiniTrend", self.source,
                      "履歴が無いときにデモ波形が残る（実データに見える）")

    def test_no_stale_unconnected_label(self):
        """「履歴は未接続」という古い表示が残っていない。"""
        for name in ("index.html", "index-dark.html", INDEX.name):
            source = INDEX.with_name(name).read_text(encoding="utf-8")
            self.assertNotIn("履歴は未接続", source, name)
            self.assertNotIn("参考波形。履歴APIは未接続です", source, name)


class TestOtherPagesStayLive(unittest.TestCase):
    """他の画面の実データ接続が外れていないこと（壊していない確認）。"""

    def test_alerts_page_uses_api(self):
        source = ALERTS.read_text(encoding="utf-8")
        self.assertIn("api/v1/alerts", source)
        self.assertIn("api/v1/nodes", source)

    def test_history_page_uses_api(self):
        for page in (HISTORY, HISTORY.with_name("history-dark.html")):
            self.assertIn('<script src="history-page.js"></script>', page.read_text(encoding="utf-8"))
        source = HISTORY.with_name("history-page.js").read_text(encoding="utf-8")
        self.assertIn("api/v1/history", source)
        self.assertIn("api/v1/nodes", source)

    def test_live_data_script_loads_datajs(self):
        source = LIVE_DATA.read_text(encoding="utf-8")
        self.assertIn("api/v1/data.js", source)
        self.assertIn("TANOKAMI_DATA", source)


class TestThemeScripts(unittest.TestCase):
    """各テーマが同じページ処理と依存スクリプトを同じ順で読み込む。"""

    def test_both_themes_load_the_same_page_script(self):
        for dark in sorted(INDEX.parent.glob("*-dark.html")):
            page = dark.name.removesuffix("-dark.html")
            scripts = []
            for path in (dark.with_name(page + ".html"), dark):
                html = path.read_text(encoding="utf-8")
                self.assertNotRegex(html, r"<script\s*>", path.name)
                sources = re.findall(r'<script src="([^"]+)"', html)
                self.assertEqual(sources.count(page + "-page.js"), 1, path.name)
                self.assertTrue(all(path.with_name(src).is_file() for src in sources), path.name)
                scripts.append(sources)
            self.assertEqual(scripts[0], scripts[1], page)

    def test_node_syntax_check(self):
        import shutil
        import subprocess

        node = shutil.which("node")
        if not node:
            self.skipTest("node が無いため構文検査はスキップ")

        for script in sorted(INDEX.parent.glob("*.js")):
            with self.subTest(script=script.name):
                result = subprocess.run([node, "--check", str(script)],
                                        capture_output=True, text=True, timeout=60)
                self.assertEqual(result.returncode, 0, result.stderr[:600])


if __name__ == "__main__":
    unittest.main(verbosity=2)
