"""RAG（参照資料つきの回答）.

依存を増やさないため、埋め込みは接続先（LM Studio / Ollama 等）の
OpenAI 互換 /embeddings をそのまま使う。ベクトルは float32 の生バイトで
SQLite に保存し、類似度は numpy があれば numpy、無ければ標準ライブラリで計算する。

文書の取り込み（PDF は pypdf、テキストはそのまま）もここで行う。
"""

from __future__ import annotations

import hashlib
import io
import math
import re
import struct
import urllib.error
import urllib.request
import json
from typing import Any

CHUNK_CHARS = 420
CHUNK_OVERLAP = 60
MAX_TOP_K = 8
DEFAULT_EMBEDDING_MODEL = "text-embedding-nomic-embed-text-v1.5"

try:  # numpy があればベクトル演算を速くする（必須ではない）
    import numpy as _np
except Exception:  # pragma: no cover - numpy 無しでも動く
    _np = None


# ---------------------------------------------------------------------------
# テキスト抽出とチャンク化
# ---------------------------------------------------------------------------


def extract_text(name: str, data: bytes) -> tuple[str, str]:
    """ファイル名と bytes から (kind, text) を返す。

    PDF は pypdf、それ以外は UTF-8 テキストとして読む。
    文字コードが違う場合は latin-1 でフォールバックする（失敗より空よりまし）。
    """
    lower = name.lower()
    if lower.endswith(".pdf"):
        from pypdf import PdfReader

        reader = PdfReader(io.BytesIO(data))
        pages = []
        for index, page in enumerate(reader.pages):
            try:
                text = page.extract_text() or ""
            except Exception:
                text = ""
            if text.strip():
                pages.append(f"[p.{index + 1}]\n{text.strip()}")
        return "pdf", "\n\n".join(pages)
    kind = "md" if lower.endswith(".md") else "csv" if lower.endswith(".csv") else "txt"
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError:
        text = data.decode("utf-8", "replace")
    return kind, text


def clean_text(text: str) -> str:
    text = text.replace("\r\n", "\n").replace("\r", "\n")
    text = re.sub(r"[ \t]+", " ", text)
    text = re.sub(r"\n{3,}", "\n\n", text)
    return text.strip()


def chunk_text(text: str, size: int = CHUNK_CHARS, overlap: int = CHUNK_OVERLAP) -> list[str]:
    """長文を意味の切れ目優先で分割する（段落→文→文字数）。"""
    text = clean_text(text)
    if not text:
        return []
    if len(text) <= size:
        return [text]
    chunks: list[str] = []
    start = 0
    length = len(text)
    while start < length:
        end = min(start + size, length)
        if end < length:
            # できるだけ段落・文の終わりで切る
            window = text[start:end]
            cut = max(window.rfind("\n\n"), window.rfind("。"), window.rfind("\n"))
            if cut > size * 0.5:
                end = start + cut + 1
        piece = text[start:end].strip()
        if piece:
            chunks.append(piece)
        if end >= length:
            break
        start = max(end - overlap, start + 1)
    return chunks


# ---------------------------------------------------------------------------
# 埋め込み
# ---------------------------------------------------------------------------


def _pack(values: list[float]) -> bytes:
    return struct.pack(f"<{len(values)}f", *values)


def _unpack(blob: bytes, dim: int | None = None) -> list[float]:
    if dim and dim > 0 and len(blob) == dim * 4:
        return list(struct.unpack(f"<{dim}f", blob))
    count = len(blob) // 4
    return list(struct.unpack(f"<{count}f", blob[: count * 4]))


def embed_texts(
    *,
    provider: str,
    endpoint: str | None,
    model: str,
    texts: list[str],
    api_key: str | None = None,
    timeout: int = 30,
    headers: dict[str, str] | None = None,
) -> dict[str, Any]:
    """OpenAI 互換 /embeddings で埋め込みを取る。

    返り値 {"ok", "vectors": [[float...]], "dim", "model", "error"}

    `headers` を渡すと、そのヘッダをそのまま使う（認証付きの接続先向け）。
    渡さない場合はキー無しの公開エンドポイントとして扱う。
    """
    base = (endpoint or "").rstrip("/")
    if not base:
        return {"ok": False, "vectors": [], "dim": 0, "model": model, "error": "エンドポイントが未設定です。"}
    from . import llm

    body = {"model": model, "input": texts}
    if headers:
        request_headers = dict(headers)
    else:
        # 認証は llm 側の定義（プロバイダーごとのヘッダ名・前置き）に合わせる。
        # クラウドはここで API キーを付けるため、渡さないと 401 になる。
        request_headers = llm.request_headers(provider, api_key)
    request_headers.setdefault("Content-Type", "application/json")
    request_headers.setdefault("Accept", "application/json")
    request = urllib.request.Request(
        base + "/embeddings", data=json.dumps(body, ensure_ascii=False).encode("utf-8"),
        headers=request_headers, method="POST",
    )
    try:
        with llm.open_provider(provider, base, request, max(5, min(timeout, 120))) as res:
            payload = llm.read_response(res, 16 << 20)
    except urllib.error.HTTPError as err:
        return {
            "ok": False, "vectors": [], "dim": 0, "model": model,
            "error": f"埋め込みAPIが HTTP {err.code} を返しました。",
        }
    except urllib.error.URLError as err:
        return {
            "ok": False, "vectors": [], "dim": 0, "model": model,
            "error": "埋め込みAPIに接続できません。",
        }
    except (TimeoutError, ValueError):
        return {"ok": False, "vectors": [], "dim": 0, "model": model, "error": "埋め込みAPIの応答を解釈できません。"}
    items = payload.get("data") or []
    vectors = []
    for item in items:
        vector = item.get("embedding") if isinstance(item, dict) else None
        if isinstance(vector, list) and vector:
            vectors.append([float(v) for v in vector])
    if not vectors:
        return {"ok": False, "vectors": [], "dim": 0, "model": model, "error": "埋め込みが空でした。"}
    return {"ok": True, "vectors": vectors, "dim": len(vectors[0]), "model": model, "error": None}


# ---------------------------------------------------------------------------
# 類似度
# ---------------------------------------------------------------------------


def _cosine(a: list[float], b: list[float]) -> float:
    """コサイン類似度。

    次元が違うベクトルは比較できない（zip が短い方で打ち切られ、
    別モデルの埋め込み同士が 1.0 になる）ため None を返す。
    呼び出し側は「比較不能」として扱うこと。
    """
    if not a or not b or len(a) != len(b):
        return None  # type: ignore[return-value]
    dot = 0.0
    na = 0.0
    nb = 0.0
    for x, y in zip(a, b):
        dot += x * y
        na += x * x
        nb += y * y
    if na <= 0 or nb <= 0:
        return 0.0
    return dot / (math.sqrt(na) * math.sqrt(nb))


def similar_chunks(
    query_vector: list[float], chunks: list[dict[str, Any]], top_k: int = MAX_TOP_K
) -> list[dict[str, Any]]:
    """クエリベクトルに近いチャンクを返す（score 付き・降順）。"""
    top_k = max(1, min(int(top_k), MAX_TOP_K))
    if not chunks or not query_vector:
        return []
    dim = len(query_vector)
    candidates = []
    for chunk in chunks:
        blob = chunk.get("embedding")
        if not blob:
            continue
        vector = _unpack(blob, chunk.get("dim") or dim)
        if len(vector) != dim:
            continue
        candidates.append((chunk, vector))
    if not candidates:
        return []
    if _np is not None:
        matrix = _np.array([vec for _, vec in candidates], dtype="float32")
        query = _np.array(query_vector, dtype="float32")
        norms = _np.linalg.norm(matrix, axis=1) * _np.linalg.norm(query)
        norms[norms == 0] = 1.0
        scores = matrix.dot(query) / norms
        order = scores.argsort()[::-1][:top_k]
        return [
            {
                "document_id": candidates[int(i)][0]["document_id"],
                "document_name": candidates[int(i)][0].get("document_name"),
                "seq": candidates[int(i)][0]["seq"],
                "text": candidates[int(i)][0]["text"],
                "score": round(float(scores[int(i)]), 4),
            }
            for i in order
            if float(scores[int(i)]) > 0
        ]
    scored = [(_cosine(query_vector, vec), chunk) for chunk, vec in candidates]
    scored = [(score, chunk) for score, chunk in scored if score is not None]
    scored.sort(key=lambda pair: pair[0], reverse=True)
    return [
        {
            "document_id": chunk["document_id"],
            "document_name": chunk.get("document_name"),
            "seq": chunk.get("seq"),
            "text": chunk["text"],
            "score": round(score, 4),
        }
        for score, chunk in scored[:top_k]
        if score > 0
    ]


def short_hash(text: str) -> str:
    return hashlib.sha1(text.encode("utf-8")).hexdigest()[:12]
