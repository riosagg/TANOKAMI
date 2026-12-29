"""画面から LLM への接続の回帰テスト（サーバ不要）.

**なぜ必要か**: LLM の API（`/api/v1/llm/*`）は完成していても、
画面がそれを呼んでいなければ利用者は使えない。実際に次の状態だった:

  - `llm.html`（LLM設定画面）は `llm-live.js` 経由で接続済み
  - **`assistant.js`（全画面のチャットパネル）は 1 度も API を呼ばず**、
    定型文を返していた（「デモ応答 / 実APIは呼びません」と表示）

ここでは静的ファイルの中身を検査して、実 API 接続が外れていないかを見る。
実際の疎通（LM Studio への問い合わせ）は `tests/test_devices_llm_api.py` が見る。
"""

from __future__ import annotations

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
ASSISTANT = ROOT / "mockup" / "assistant.js"
LLM_HTML = ROOT / "mockup" / "llm.html"
LLM_DARK = ROOT / "mockup" / "llm-dark.html"
LLM_PAGE = ROOT / "mockup" / "llm-page.js"
LLM_LIVE = ROOT / "mockup" / "llm-live.js"


class TestAssistantChatPanelUsesAPI(unittest.TestCase):
    """（全画面の）チャットパネルが実 LLM API を呼ぶか。"""

    def setUp(self):  # noqa: N802
        self.source = ASSISTANT.read_text(encoding="utf-8")

    def test_calls_chat_api(self):
        self.assertIn("api/v1/llm/chat", self.source,
                      "チャットパネルが /api/v1/llm/chat を呼んでいない（定型文のまま）")

    def test_loads_llm_config(self):
        self.assertIn("api/v1/llm/config", self.source,
                      "起動時にサーバの LLM 設定を読んでいない（モデル名が出ない）")

    def test_no_demo_reply_label(self):
        """「実APIは呼びません」という表示が残っていない。"""
        self.assertNotIn("実APIは呼びません", self.source,
                         "「実APIは呼びません」の表示が残っている（実装は接続済み）")
        self.assertNotIn("デモ接続", self.source,
                         "「デモ接続」の表示が残っている（実装は接続済み）")

    def test_shows_connection_state(self):
        """接続状態とモデル名を表示する。"""
        self.assertIn("接続中", self.source)
        self.assertIn("odAssistModel", self.source)

    def test_has_typing_indicator_while_waiting(self):
        """LLM の応答を待つ間の表示がある（数秒〜数十秒かかる）。"""
        self.assertIn("appendTyping", self.source,
                      "待機中の表示が無い（無反応に見える）")

    def test_reports_errors_to_user(self):
        """接続に失敗したら理由を画面に出す（黙って止まらない）。"""
        self.assertIn("回答を取得できませんでした", self.source,
                      "LLM 呼び出しの失敗が利用者に伝わらない")

    def test_falls_back_when_server_unreachable(self):
        """サーバに届かないときは定型文で動く（画面が壊れない）。"""
        self.assertIn("buildReply", self.source,
                      "サーバ未接続時のフォールバックが無い")

    def test_attachment_uploads_document(self):
        """添付ファイルは /api/v1/llm/documents に送る（参照資料になる）。"""
        self.assertIn("api/v1/llm/documents", self.source,
                      "添付がサーバに送られない（参照資料に追加されない）")

    def test_sync_xhr_has_no_timeout(self):
        """同期 XHR に timeout を設定していない。

        ブラウザは同期 XHR への timeout 設定で InvalidAccessError を投げる。
        これを設定すると bootLive 全体が catch に落ち、接続判定が false のままになる。
        """
        # 同期で開いている箇所（open(..., false)）の後ろに timeout 設定が無いこと
        for match in re.finditer(r"xhr\.open\([^)]*,\s*false\s*\)(.*?)xhr\.send", self.source, re.S):
            block = match.group(1)
            self.assertNotIn("xhr.timeout", block,
                             "同期 XHR に timeout を設定している（接続判定が落ちる）")


class TestLLMSettingsPageUsesAPI(unittest.TestCase):
    """LLM 設定画面が実 API を使っているか。"""

    def setUp(self):  # noqa: N802
        self.live = LLM_LIVE.read_text(encoding="utf-8")
        self.html = LLM_HTML.read_text(encoding="utf-8")

    def test_all_endpoints_used(self):
        for path in ("api/v1/llm/config", "api/v1/llm/test", "api/v1/llm/chat",
                     "api/v1/llm/documents"):
            self.assertIn(path, self.live, f"{path} を呼んでいない")

    def test_no_stale_demo_copy(self):
        """「デモ」と書かれた古い説明が残っていない（実装は実接続）。"""
        for phrase in ("接続テストはデモです", "プレビューはデモ応答です",
                       "デモでは登録のみで内容は解析しません"):
            self.assertNotIn(phrase, self.html, f"古い説明が残っている: {phrase}")

    def test_explains_key_handling(self):
        """API キーがサーバの環境変数から読まれることを説明している。"""
        self.assertTrue("環境変数" in self.html,
                        "APIキーの扱い（環境変数から読む）が説明されていない")


class TestNoSecretsInFrontend(unittest.TestCase):
    """画面側に秘密情報を埋め込んでいないこと（不変条件）。"""

    def test_no_api_key_literals(self):
        for path in (ASSISTANT, LLM_HTML, LLM_DARK, LLM_PAGE, LLM_LIVE):
            source = path.read_text(encoding="utf-8")
            # sk- で始まる OpenAI 風キー、長い16進文字列などを検出
            self.assertNotRegex(source, r"sk-[A-Za-z0-9]{20,}",
                                f"{path.name} に API キーらしき文字列がある")
            self.assertNotIn("TANOKAMI_LLM_KEY_=", source,
                             f"{path.name} にキーの値が書かれている")

    def test_key_is_not_stored_in_localstorage(self):
        """キー入力を localStorage に保存していない（サーバの環境変数のみ）。"""
        source = LLM_PAGE.read_text(encoding="utf-8")
        save_match = re.search(r"function saveState\(\)(.*?)\n  \}", source, re.S)
        self.assertIsNotNone(save_match)
        self.assertNotIn("key:", save_match.group(1), "APIキーを localStorage に保存している")


if __name__ == "__main__":
    unittest.main(verbosity=2)
