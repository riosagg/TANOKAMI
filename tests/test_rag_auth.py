"""埋め込みAPIの認証と RAG のフォールバック（サーバ不要・ユニットテスト）.

レビューで見つかった不具合「埋め込みAPIに API キーを送っていない」の再発防止。
ローカルに偽の /embeddings サーバを立てて、実際に送信されるヘッダを検査する。
"""

from __future__ import annotations

import json
import os
import urllib.request
from unittest.mock import patch
import sys
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from backend.app import llm, rag  # noqa: E402


class FakeEmbeddings(BaseHTTPRequestHandler):
    """キーが無ければ 401、あれば固定ベクトルを返す偽の埋め込みAPI。"""

    captured: dict = {}

    def do_POST(self):  # noqa: N802
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length)
        FakeEmbeddings.captured = {
            "path": self.path,
            "headers": dict(self.headers),
            "body": json.loads(body.decode("utf-8")),
        }
        has_key = bool(self.headers.get("Authorization") or self.headers.get("api-key"))
        if not has_key:
            self.send_response(401)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"error":{"message":"no api key"}}')
            return
        count = len(FakeEmbeddings.captured["body"].get("input") or [])
        payload = {"data": [{"embedding": [0.5, 0.5, 0.5]} for _ in range(count)]}
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(payload).encode())

    def log_message(self, *args):  # pragma: no cover - ログ抑制
        pass


class EmbeddingsTestCase(unittest.TestCase):
    maxDiff = None

    @classmethod
    def setUpClass(cls):  # noqa: N802
        cls.server = HTTPServer(("127.0.0.1", 0), FakeEmbeddings)
        cls.port = cls.server.server_address[1]
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()
        cls.base = f"http://127.0.0.1:{cls.port}/v1"

    @classmethod
    def tearDownClass(cls):  # noqa: N802
        cls.server.shutdown()
        cls.server.server_close()

    def embed(self, *, provider, api_key, model="m", texts=("a",), headers=None):
        origin = "https://fixtures.example"
        # The authorization check sees the configured HTTPS origin. Replace only the final I/O.
        def local_transport(req, timeout):
            local = urllib.request.Request(self.base + "/embeddings", data=req.data,
                                           headers=dict(req.header_items()), method=req.get_method())
            return urllib.request.urlopen(local, timeout=timeout)
        with patch.dict(os.environ, {"TANOKAMI_LLM_ORIGIN_"+provider.upper():origin}), \
             patch.object(llm._provider_opener, "open", side_effect=local_transport):
            return rag.embed_texts(provider=provider, endpoint=origin+"/v1", model=model,
                                  texts=list(texts), api_key=api_key, headers=headers, timeout=10)



class TestRequestHeaders(unittest.TestCase):
    """プロバイダーごとの認証ヘッダ（キーを送る／送らないの判断）。"""

    def test_bearer_providers(self):
        for provider in ("openai", "anthropic", "google", "custom"):
            headers = llm.request_headers(provider, "sk-test")
            self.assertEqual(
                headers.get("Authorization"), "Bearer sk-test",
                f"{provider}: Authorization ヘッダが不正: {headers}",
            )

    def test_azure_uses_api_key_header(self):
        headers = llm.request_headers("azure", "az-key")
        self.assertEqual(headers.get("api-key"), "az-key", f"Azure のヘッダが不正: {headers}")
        self.assertNotIn("Authorization", headers, "Azure に Authorization を送っている")

    def test_local_does_not_send_key(self):
        for provider in ("lmstudio", "ollama", "vllm"):
            headers = llm.request_headers(provider, None)
            self.assertNotIn("Authorization", headers, f"{provider} に認証ヘッダを付けている")
            # キーを渡しても認証不要のプロバイダーには付けない（誤送信の防止）
            headers_with_key = llm.request_headers(provider, "sk-should-not-send")
            self.assertNotIn(
                "Authorization", headers_with_key,
                f"{provider} はキー不要なのに認証ヘッダを付けている",
            )

    def test_no_key_no_header(self):
        headers = llm.request_headers("openai", None)
        self.assertNotIn("Authorization", headers, "キー未設定なのに認証ヘッダを付けている")

    def test_headers_never_leak_key_into_other_fields(self):
        headers = llm.request_headers("openai", "sk-secret")
        for name, value in headers.items():
            if name != "Authorization":
                self.assertNotIn("sk-secret", str(value), f"{name} ヘッダにキーが漏れている")

    def test_user_agent_is_set(self):
        self.assertIn("User-Agent", llm.request_headers("openai", None))


class TestEmbeddingModels(unittest.TestCase):
    def test_known_models(self):
        self.assertEqual(llm.embedding_model_for("openai"), "text-embedding-3-small")
        self.assertEqual(
            llm.embedding_model_for("lmstudio"), "text-embedding-nomic-embed-text-v1.5"
        )

    def test_anthropic_has_no_embedding(self):
        self.assertIsNone(
            llm.embedding_model_for("anthropic"),
            "Anthropic は埋め込みAPIを提供しないので None であるべき",
        )

    def test_unknown_provider_falls_back_to_custom(self):
        self.assertIsNotNone(llm.embedding_model_for("unknown-provider"))

    def test_list_providers_exposes_embedding_model(self):
        providers = llm.list_providers()
        for key, info in providers.items():
            self.assertIn("embedding_model", info, f"{key} に embedding_model が無い")


class TestEmbedTextsAuth(EmbeddingsTestCase):
    """実際に送られるヘッダの検証（偽サーバで受信）。"""

    def test_cloud_with_key_is_authenticated(self):
        result = self.embed(provider="openai", api_key="sk-test-12345",
                            headers=llm.request_headers("openai", "sk-test-12345"))
        self.assertTrue(result["ok"], f"認証ありで失敗: {result}")
        self.assertEqual(
            FakeEmbeddings.captured["headers"].get("Authorization"),
            "Bearer sk-test-12345",
            "Authorization ヘッダが送られていない",
        )
        self.assertEqual(result["dim"], 3)

    def test_cloud_without_key_returns_401(self):
        result = self.embed(provider="openai", api_key=None,
                            headers=llm.request_headers("openai", None))
        self.assertFalse(result["ok"], "キー無しで成功してしまった")
        self.assertIn("401", result["error"], f"401 を報告していない: {result['error']}")

    def test_local_sends_no_authorization(self):
        result = self.embed(provider="lmstudio", api_key=None,
                            headers=llm.request_headers("lmstudio", None))
        self.assertFalse(result["ok"], "偽サーバは 401 を返すので成功しないはず")
        self.assertNotIn(
            "Authorization", FakeEmbeddings.captured["headers"],
            "ローカル接続に認証ヘッダを送っている",
        )

    def test_azure_api_key_header_is_accepted(self):
        result = self.embed(provider="azure", api_key="az-999",
                            headers=llm.request_headers("azure", "az-999"))
        self.assertTrue(result["ok"], f"Azure 形式で失敗: {result}")
        # HTTP ヘッダ名は大文字小文字を区別しない（http.server は Api-Key で返す）
        headers = {name.lower(): value for name, value in FakeEmbeddings.captured["headers"].items()}
        self.assertEqual(headers.get("api-key"), "az-999", f"ヘッダが届いていない: {headers}")

    def test_headers_fallback_uses_provider_definition(self):
        """headers を渡さなくても、プロバイダー定義から認証を組み立てる（後方互換）。"""
        result = self.embed(provider="openai", api_key="sk-fallback")
        self.assertTrue(result["ok"], f"後方互換の認証が効いていない: {result}")
        self.assertEqual(
            FakeEmbeddings.captured["headers"].get("Authorization"), "Bearer sk-fallback"
        )

    def test_all_inputs_are_sent(self):
        result = self.embed(provider="lmstudio", api_key=None, texts=("a", "b", "c"),
                            headers=llm.request_headers("lmstudio", None))
        self.assertEqual(
            FakeEmbeddings.captured["body"]["input"], ["a", "b", "c"],
            "入力テキストが正しく送られていない",
        )
        self.assertEqual(FakeEmbeddings.captured["body"]["model"], "m")
        self.assertEqual(FakeEmbeddings.captured["path"], "/v1/embeddings")

    def test_missing_endpoint_returns_error(self):
        result = rag.embed_texts(
            provider="openai", endpoint="", model="m", texts=["a"],
            api_key="sk", headers=llm.request_headers("openai", "sk"),
        )
        self.assertFalse(result["ok"])
        self.assertIn("エンドポイント", result["error"], f"理由が不明瞭: {result['error']}")


class TestCosineDimension(unittest.TestCase):
    """次元が違うベクトル同士を比較しないこと。"""

    def test_cosine_rejects_different_dims(self):
        score = rag._cosine([1.0, 0.0, 0.0], [1.0, 0.0])
        self.assertNotEqual(
            score, 1.0,
            "次元の違うベクトルが 1.0（完全一致）になっている",
        )

    def test_cosine_same_direction(self):
        self.assertAlmostEqual(rag._cosine([1.0, 0.0], [2.0, 0.0]), 1.0, places=6)

    def test_cosine_orthogonal(self):
        self.assertAlmostEqual(rag._cosine([1.0, 0.0], [0.0, 1.0]), 0.0, places=6)

    def test_similar_chunks_skips_wrong_dim(self):
        chunks = [
            {"document_id": 1, "document_name": "a", "seq": 0, "text": "x",
             "embedding": rag._pack([1.0, 0.0, 0.0]), "dim": 3},
            {"document_id": 2, "document_name": "b", "seq": 0, "text": "y",
             "embedding": rag._pack([1.0, 0.0]), "dim": 2},
        ]
        hits = rag.similar_chunks([1.0, 0.0, 0.0], chunks)
        names = [hit["document_name"] for hit in hits]
        self.assertIn("a", names, "次元が一致するチャンクが漏れている")
        self.assertNotIn("b", names, "次元が違うチャンクを検索対象にしている")


if __name__ == "__main__":
    unittest.main(verbosity=2)
