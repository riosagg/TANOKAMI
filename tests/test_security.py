"""セキュリティレビュー指摘の回帰テスト（サーバ不要）.

外部レビュー（16件）のうち、**静的に検査できるもの**を固定する。
実環境の攻撃再現ではなく、修正が外れていないことを見るためのもの。
"""

from __future__ import annotations

import re
import sqlite3
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
MOCKUP = ROOT / "mockup"
GO_API = ROOT / "go" / "internal" / "api"
GO_CMD = ROOT / "go" / "cmd" / "tanokami"
GO_PLATFORM = ROOT / "go" / "internal" / "platform"


class TestXssEscaping(unittest.TestCase):
    """指摘1: 子機の地点名が HTML として解釈されない。"""

    def test_escape_js_is_loaded_everywhere(self):
        """全画面が escape.js を読み込む。"""
        pages = sorted(MOCKUP.glob("*.html"))
        self.assertTrue(pages, "画面が見つからない")
        missing = [p.name for p in pages if 'src="escape.js"' not in p.read_text(encoding="utf-8")]
        self.assertEqual(missing, [], f"escape.js を読み込んでいない画面: {missing}")

    def test_escape_function_escapes_html_chars(self):
        source = (MOCKUP / "escape.js").read_text(encoding="utf-8")
        for char in ("&", "<", ">", '"', "'"):
            self.assertIn(repr(char).strip("'"), source + repr(char),
                          f"esc() が {char!r} を処理していない")
        # 置換先が正しいこと
        for entity in ("&amp;", "&lt;", "&gt;", "&quot;", "&#39;"):
            self.assertIn(entity, source)

    def test_device_card_escapes_dynamic_values(self):
        """機器カードの区画名・作物名が esc() を通る。"""
        text = (MOCKUP / "devices-page.js").read_text(encoding="utf-8")
        # 指摘の核心: bed / cropLabel を esc 無しで innerHTML に入れていない
        self.assertNotIn("+ n.bed + ' ・ ' + n.cropLabel +", text,
                         "devices.html の区画名が esc() を通っていない")
        self.assertIn("esc(n.bed)", text)
        self.assertIn("esc(n.cropLabel)", text)

    def test_device_card_escapes_dark_theme(self):
        for name in ("devices.html", "devices-dark.html"):
            self.assertIn('src="devices-page.js"', (MOCKUP / name).read_text(encoding="utf-8"))
        text = (MOCKUP / "devices-page.js").read_text(encoding="utf-8")
        for field in ("n.battery", "n.signal"):
            self.assertIn(f"esc({field})", text)
        for value in ("moist", "temp", "d.moist", "d.temp"):
            self.assertIn(f"readingMarkup({value},", text)
        self.assertRegex(text, r"function readingMarkup\(value, unit\)\s*\{\s*return esc\(value\)\.replace\(")

    def test_map_info_escapes(self):
        for name in ("index.html", "index-dark.html"):
            text = (MOCKUP / name).read_text(encoding="utf-8")
            self.assertIn('src="index-page.js"', text)
        self.assertIn("esc(bed)", (MOCKUP / "index-page.js").read_text(encoding="utf-8"))


class TestServerSideIdentifierValidation(unittest.TestCase):
    """指摘1の多層防御: サーバーでも HTML 記号を弾く。"""

    def setUp(self):  # noqa: N802
        sys.path.insert(0, str(ROOT))
        import backend.app.main as main

        self.main = main

    def test_rejects_html_symbols(self):
        errors: list[str] = []
        for value in ("<script>", "a&b", 'a"b', "a'b", "a`b"):
            errors.clear()
            result = self.main._clean_identifier(value, errors, "site_id")
            self.assertIsNone(result, f"{value!r} を受理した")
            self.assertTrue(errors, f"{value!r} のエラーが無い")

    def test_accepts_normal_values(self):
        errors: list[str] = []
        self.assertEqual(self.main._clean_identifier("field-01", errors, "site_id"), "field-01")
        self.assertEqual(self.main._clean_identifier("区画A", errors, "site_id"), "区画A")
        self.assertEqual(errors, [])

    def test_rejects_control_chars_and_long_values(self):
        errors: list[str] = []
        self.assertIsNone(self.main._clean_identifier("a\x01b", errors, "site_id"))
        errors.clear()
        self.assertIsNone(self.main._clean_identifier("x" * 65, errors, "site_id"))
        self.assertTrue(errors)

    def test_allows_missing(self):
        errors: list[str] = []
        self.assertIsNone(self.main._clean_identifier(None, errors, "site_id"))
        self.assertIsNone(self.main._clean_identifier("", errors, "site_id"))
        self.assertEqual(errors, [])

    def test_parse_payload_rejects_html_in_site_id(self):
        """_parse_payload が 422 を投げる（検証が握り潰されない）.

        回帰: 検証関数を return 文の中で呼ぶと、後続の `if errors: raise` より
        後になり、エラーが 422 にならず None として捨てられていた。
        """
        from fastapi import HTTPException

        with self.assertRaises(HTTPException) as ctx:
            self.main._parse_payload({
                "device_id": "soil-node-01",
                "site_id": "<script>alert(1)</script>",
                "soil_moisture_pct": 33.0,
            })
        self.assertEqual(ctx.exception.status_code, 422)
        self.assertIn("site_id", str(ctx.exception.detail))

    def test_parse_payload_accepts_normal_site_id(self):
        parsed = self.main._parse_payload({
            "device_id": "soil-node-01",
            "site_id": "field-01",
            "soil_moisture_pct": 33.0,
        })
        self.assertEqual(parsed["site_id"], "field-01")

    def test_validation_happens_before_raise(self):
        """検証呼び出しが errors の検査より前にある（ソース上の順序）.

        Go 側は正しい順序なので、Python 側だけ壊れやすい。
        """
        source = (ROOT / "backend" / "app" / "main.py").read_text(encoding="utf-8")
        start = source.find("def _parse_payload(")
        end = source.find("def _prepare(", start)
        body = source[start:end]

        clean_pos = body.find('_clean_identifier(raw.get("site_id")')
        raise_pos = body.find("if errors:")
        self.assertGreaterEqual(clean_pos, 0, "_parse_payload に検証呼び出しが無い")
        self.assertGreaterEqual(raise_pos, 0, "_parse_payload に errors 検査が無い")
        self.assertLess(clean_pos, raise_pos,
                        "検証が 422 判定より後にある（エラーが握り潰される）")


class TestCsvInjection(unittest.TestCase):
    """指摘9: CSV の数式インジェクション。"""

    def setUp(self):  # noqa: N802
        sys.path.insert(0, str(ROOT))
        import backend.app.main as main

        self.main = main

    def test_formula_prefix_is_neutralised(self):
        self.assertEqual(self.main._csv_cell("=1+1"), "'=1+1")
        self.assertEqual(self.main._csv_cell("@SUM(A1)"), "'@SUM(A1)")

    def test_negative_numbers_are_preserved(self):
        """負の計測値を壊さない（数式ではない）。"""
        self.assertEqual(self.main._csv_cell("-3.5"), "-3.5")
        self.assertEqual(self.main._csv_cell("-0.1"), "-0.1")

    def test_normal_text_is_unchanged(self):
        self.assertEqual(self.main._csv_cell("ほうれん草"), "ほうれん草")
        self.assertEqual(self.main._csv_cell("A-1"), "A-1")

    def test_go_has_same_logic(self):
        source = (GO_API / "csv.go").read_text(encoding="utf-8")
        self.assertIn("neutraliseFormula", source, "Go 側に CSV 無害化が無い")
        self.assertIn("ParseFloat", source, "Go 側で数値を除外していない")

    def test_frontend_csv_is_neutralised(self):
        for base in ("sensors", "history", "index"):
            name = base + "-page.js"
            for suffix in (".html", "-dark.html"):
                self.assertIn(f'<script src="{name}"></script>', (MOCKUP / (base + suffix)).read_text(encoding="utf-8"))
            text = (MOCKUP / name).read_text(encoding="utf-8")
            has = "csvSafe" in text or "histCsvSafe" in text
            self.assertTrue(has, f"{name} の CSV 出力が無害化されていない")


class TestAuthFailClosed(unittest.TestCase):
    """指摘2: 非ループバックでキー未設定なら起動を拒否する。"""

    def setUp(self):  # noqa: N802
        self.source = (GO_CMD / "main.go").read_text(encoding="utf-8")

    def test_startup_checks_auth(self):
        self.assertIn("checkAuthForListen", self.source,
                      "起動時に認証設定を検査していない")

    def test_loopback_detection_exists(self):
        self.assertIn("isLoopbackAddr", self.source)
        self.assertIn("IsLoopback", self.source)

    def test_insecure_flag_requires_explicit_opt_in(self):
        self.assertIn("insecure-no-auth", self.source,
                      "明示的な回避フラグが無い（設定できない環境で起動不能になる）")

    def test_error_message_explains_fix(self):
        """拒否メッセージが対処を示す（利用者が詰まらない）。"""
        self.assertIn("TANOKAMI_API_KEY", self.source)
        self.assertIn("127.0.0.1", self.source)


class TestServiceHardening(unittest.TestCase):
    """指摘3: 常駐サービスが展開先のバイナリを root で実行しない。"""

    def test_linux_unit_uses_dedicated_user(self):
        text = (ROOT / "scripts/service/linux/tanokami.service").read_text(encoding="utf-8")
        self.assertIn("User=__SERVICE_USER__", text,
                      "実行ユーザーの指定が無い（root で動く）")
        self.assertIn("EnvironmentFile", text,
                      "APIキーの設定場所が無い（指摘2）")

    def test_installer_copies_to_root_owned_path(self):
        text = (ROOT / "scripts/service/linux/install-service.sh").read_text(encoding="utf-8")
        self.assertIn("/opt/tanokami", text,
                      "展開先をそのままサービス登録している（指摘3）")
        self.assertIn("install -o root", text, "root 所有でコピーしていない")
        self.assertIn("useradd", text, "専用ユーザーを作っていない")


class TestSsrfGuard(unittest.TestCase):
    """指摘8: 資料URLの取り込みで内部アドレスを拒否する。"""

    def test_fetch_uses_dedicated_client(self):
        text = (GO_API / "llm.go").read_text(encoding="utf-8")
        self.assertIn("documentClient", text, "取得専用クライアントが無い")
        self.assertNotIn("http.DefaultClient.Do", text,
                         "資料取得に既定クライアントを使っている（SSRF）")

    def test_private_addresses_are_rejected(self):
        text = (GO_API / "llm.go").read_text(encoding="utf-8")
        for check in ("IsLoopback", "IsPrivate", "IsLinkLocalUnicast"):
            self.assertIn(check, text, f"{check} の検査が無い")

    def test_redirects_are_checked(self):
        text = (GO_API / "llm.go").read_text(encoding="utf-8")
        self.assertIn("CheckRedirect", text, "リダイレクト先を検査していない")


class TestBodySizeLimit(unittest.TestCase):
    """指摘7: 本文サイズをデコード前に制限する。"""

    def test_max_bytes_reader_is_applied(self):
        text = (GO_API / "jsonbody.go").read_text(encoding="utf-8")
        self.assertIn("MaxBytesReader", text, "本文サイズの上限が無い")
        self.assertIn("maxJSONBodyBytes", text)

    def test_limit_is_before_decode(self):
        """MaxBytesReader が Decode より前にある（順序が重要）。"""
        text = (GO_API / "jsonbody.go").read_text(encoding="utf-8")
        max_pos = text.find("MaxBytesReader")
        decode_pos = text.find("decoder.Decode")
        self.assertLess(max_pos, decode_pos,
                        "上限の適用がデコードより後になっている")


class TestTempFileSafety(unittest.TestCase):
    """指摘14: 固定名の一時ファイルを切り詰めない。"""

    def test_uses_create_temp(self):
        text = (GO_PLATFORM / "platform.go").read_text(encoding="utf-8")
        self.assertIn("CreateTemp", text, "排他的な一時ファイル生成を使っていない")
        self.assertNotIn("O_TRUNC", text, "固定名を切り詰めている（CWE-59）")


class TestDocumentUrlRedaction(unittest.TestCase):
    """指摘12: 取り込んだ署名付きURLの資格情報を公開しない。"""

    def test_go_has_redact_url(self):
        from backend.app.security import document_source, document_name
        url = "https://user:fixture@files.example/a.pdf?ticket=fixture#part"
        self.assertEqual(document_source(url), "https://files.example/a.pdf")
        self.assertEqual(document_name(url), "files.example")
        self.assertEqual(document_name("農場メモ"), "農場メモ")

    def test_source_url_uses_redacted_value(self):
        text = (GO_API / "llm.go").read_text(encoding="utf-8")
        self.assertIn("sourceURL = redactURL(url)", text,
                      "取り込み時の URL をそのまま保存している")
        self.assertNotIn("sourceURL = url\n", text)

    def test_frontend_does_not_use_url_as_name(self):
        text = (MOCKUP / "llm-page.js").read_text(encoding="utf-8")
        self.assertNotIn("name: name || url", text)
        self.assertIn("new URL(url).hostname", text)


class TestBrowserPolicy(unittest.IsolatedAsyncioTestCase):
    def test_diagnostic_path_scope(self):
        from backend.app.security import local_connection

        for peer, server, expected in (("127.0.0.1", "127.0.0.1", True), ("::1", "::1", True),
                                       ("192.0.2.1", "192.0.2.2", False), ("127.0.0.1", "192.0.2.2", False)):
            self.assertEqual(local_connection({"client": (peer, 1234), "server": (server, 8000)}), expected)
        self.assertFalse(local_connection({}))

    def test_provider_read_limit(self):
        from io import BytesIO
        from backend.app.llm import read_response

        self.assertEqual(read_response(BytesIO(b"{} "), 3), {})
        stream = BytesIO(b"{}      ")
        with self.assertRaises(ValueError):
            read_response(stream, 3)
        self.assertEqual(stream.tell(), 4)
        with self.assertRaises(ValueError):
            read_response(BytesIO(b"[]"))

    async def test_browser_policy(self):
        from backend.app.security import BrowserPolicy

        async def route(scope, receive, send):
            await send({"type": "http.response.start", "headers": [], "status": 200})

        for method, extra, expected in (
            ("GET", [], 200), ("POST", [], 200),
            ("POST", [(b"origin", b"https://receiver.example")], 200),
            ("POST", [(b"origin", b"https://other.example")], 403),
            ("POST", [(b"sec-fetch-site", b"cross-site")], 403),
        ):
            events = []

            async def send(message):
                events.append(message)

            await BrowserPolicy(route)({"type": "http", "scheme": "https", "method": method,
                                        "path": "/api/v1/data.js", "headers": [(b"host", b"receiver.example"), *extra]},
                                       None, send)
            self.assertEqual(events[0]["status"], expected)
            headers = dict(events[0]["headers"])
            self.assertEqual(headers[b"cross-origin-resource-policy"], b"same-origin")
            self.assertEqual(headers[b"cache-control"], b"no-store")
            self.assertNotIn(b"access-control-allow-origin", headers)


class TestChunkedRequestLimit(unittest.IsolatedAsyncioTestCase):
    async def test_size_limit_before_route(self):
        from backend.app.security import RequestBodyLimit

        for chunks, expected in (([b"{}", b" "], 200), ([b"{}", b"  "], 413)):
            events = []
            incoming = iter({"type": "http.request", "body": chunk, "more_body": index + 1 < len(chunks)}
                            for index, chunk in enumerate(chunks))

            async def receive():
                return next(incoming)

            async def send(message):
                events.append(message)

            async def route(scope, reader, writer):
                self.assertEqual((await reader())["body"], b"{} ")
                await writer({"type": "http.response.start", "status": 200})

            await RequestBodyLimit(route, limit=3)({"type": "http", "method": "POST", "headers": []}, receive, send)
            self.assertEqual(events[0]["status"], expected)


class TestLlmPayloadMinimisation(unittest.TestCase):
    """指摘13: LLM に送る計測項目を画面の選択に従わせる。"""

    def test_sensor_context_accepts_metrics(self):
        text = (GO_API / "sensor_context.go").read_text(encoding="utf-8")
        self.assertIn("metrics []string", text,
                      "sensorContext が計測項目の絞り込みを受け取らない")
        self.assertIn("selectedMeasurements", text)

    def test_empty_metrics_stay_empty(self):
        from unittest.mock import patch
        from backend.app import main
        with patch.object(main, "_nodes_snapshot", return_value=[{"device_id":"soil-node-01", "display_id":"node-01", "status":"online"}]):
            for metrics in ([], ["unknown"]):
                block, used = main._sensor_context("all", metrics, "latest", "raw")
                self.assertEqual(used, [])
                self.assertNotIn("node-01", block)

    def test_chat_passes_metrics(self):
        text = (GO_API / "llm.go").read_text(encoding="utf-8")
        self.assertIn("s.sensorContext(r.Context(), scope, metrics)", text,
                      "チャットが計測項目を渡していない")


class TestNoKeyInLocalStorage(unittest.TestCase):
    """指摘10: 画面が API キーを localStorage に残さない。

    セッション中に入力欄の値をメモリへ持つのは問題ない（「設定済み」の表示に使う）。
    問題は **localStorage へ書き出されること** なので、そちらを検査する。
    """

    def test_save_state_clears_key_before_persisting(self):
        text = (MOCKUP / "llm-page.js").read_text(encoding="utf-8")
        match = re.search(r"function saveState\(\)\s*\{(.*?)\n  \}", text, re.S)
        self.assertIsNotNone(match)
        body = match.group(1)
        self.assertLess(body.index("state.key = ''"), body.index("localStorage.setItem"))

    def test_old_key_is_cleared_on_load(self):
        """旧バージョンが残した鍵も起動時に消す。"""
        text = (MOCKUP / "llm-page.js").read_text(encoding="utf-8")
        self.assertRegex(text, r"if \(state\.key\)\s*\{\s*state\.key = ''")

    def test_key_input_is_not_autocompleted(self):
        """ブラウザーの自動保存にも預けない。"""
        for name in ("llm.html", "llm-dark.html"):
            text = (MOCKUP / name).read_text(encoding="utf-8")
            match = re.search(r'id="llmKey"[^>]*', text)
            self.assertIsNotNone(match)
            self.assertIn('autocomplete="off"', match.group(0))


class TestTestsDoNotOpenProductionDb(unittest.TestCase):
    """指摘16: Go テストが本番 DB を暗黙に開かない。"""

    def test_parity_test_requires_explicit_db(self):
        text = (GO_API / "parity_test.go").read_text(encoding="utf-8")
        self.assertIn("TANOKAMI_TEST_DB", text,
                      "本番 DB を暗黙に開く（指摘16）")
        self.assertNotIn('path := "../../../backend/data/tanokami.db"', text)

    def test_store_test_requires_explicit_db(self):
        text = (ROOT / "go/internal/store/store_test.go").read_text(encoding="utf-8")
        self.assertIn("TANOKAMI_TEST_DB", text)

    def test_parity_log_does_not_dump_bodies(self):
        text = (GO_API / "parity_test.go").read_text(encoding="utf-8")
        self.assertNotIn("python=%s", text,
                         "差分ログに応答本文（計測値）を出している")


if __name__ == "__main__":
    unittest.main(verbosity=2)
