"""LLM 接続層（OpenAI 互換 API を共通の入口にする）.

- ローカル（LM Studio / Ollama / vLLM）も、クラウド（OpenAI / Anthropic / Google）も、
  このモジュール越しに同じ形で呼ぶ。
- クラウドは「OpenAI 互換のエンドポイント」を使う（Anthropic と Google は
  OpenAI 互換のエンドポイントを持っているので、プロバイダー差をここで吸収する）。
- 外部ライブラリは使わない（urllib のみ）。pip install の追加は不要。

references:
  OpenAI:    https://api.openai.com/v1/chat/completions
  Anthropic: https://api.anthropic.com/v1/chat/completions （OpenAI 互換）
  Google:    https://generativelanguage.googleapis.com/v1beta/openai/chat/completions
"""

from __future__ import annotations

import json
import os
from urllib.parse import urlsplit
import time
import urllib.error
import urllib.request
from typing import Any

# プロバイダー定義。フロントエンド（mockup/llm.html）の providers と同じ並び。
#
# `embedding_model` は RAG の埋め込みに使うモデル名。
#   - `None` = そのプロバイダーは埋め込みAPIを提供していない（Anthropic など）。
#     この場合 RAG はキーワード検索へフォールバックする。
#   - クラウドのモデル名は各社の公開仕様にもとづく指定。**API キーが無いため実通信での検証は未実施**。
#   - 次元数はモデルごとに違うので、プロバイダーを変えたら `POST /llm/reindex` で再埋め込みする。
PROVIDERS: dict[str, dict[str, Any]] = {
    "openai": {
        "mode": "cloud",
        "label": "OpenAI",
        "endpoint": "https://api.openai.com/v1",
        "chat_path": "/chat/completions",
        "models": ["gpt-5.1", "gpt-5-mini", "gpt-4.1", "gpt-4o-mini"],
        "auth": True,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": "text-embedding-3-small",
        "docs": "https://platform.openai.com/docs/api-reference/chat",
    },
    "anthropic": {
        "mode": "cloud",
        "label": "Anthropic",
        "endpoint": "https://api.anthropic.com/v1",
        "chat_path": "/chat/completions",
        "models": ["claude-sonnet-4-5", "claude-haiku-4-5"],
        "auth": True,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": None,
        "docs": "https://docs.anthropic.com/en/api/openai-sdk",
    },
    "google": {
        "mode": "cloud",
        "label": "Google Gemini",
        "endpoint": "https://generativelanguage.googleapis.com/v1beta/openai",
        "chat_path": "/chat/completions",
        "models": ["gemini-2.5-pro", "gemini-2.5-flash"],
        "auth": True,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": "gemini-embedding-001",
        "docs": "https://ai.google.dev/gemini-api/docs/openai",
    },
    "azure": {
        "mode": "cloud",
        "label": "Azure OpenAI",
        "endpoint": "https://your-resource.openai.azure.com/openai/deployments/your-deployment",
        "chat_path": "/chat/completions?api-version=2024-10-21",
        "models": ["gpt-5.1", "gpt-4.1"],
        "auth": True,
        "auth_header": "api-key",
        "auth_prefix": "",
        # Azure はデプロイ名が埋め込みモデル名になるため、利用者が合わせて変更する
        "embedding_model": "text-embedding-3-small",
        "docs": "https://learn.microsoft.com/azure/ai-services/openai/reference",
    },
    "ollama": {
        "mode": "local",
        "label": "Ollama",
        "endpoint": "http://localhost:11434/v1",
        "chat_path": "/chat/completions",
        "models": ["llama3.3:70b", "qwen2.5:32b"],
        "auth": False,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": "nomic-embed-text",
    },
    "lmstudio": {
        "mode": "local",
        "label": "LM Studio",
        "endpoint": "http://localhost:1234/v1",
        "chat_path": "/chat/completions",
        "models": ["ternary-bonsai-2.5-27b"],
        "auth": False,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": "text-embedding-nomic-embed-text-v1.5",
    },
    "vllm": {
        "mode": "local",
        "label": "vLLM",
        "endpoint": "http://localhost:8000/v1",
        "chat_path": "/chat/completions",
        "models": ["Qwen2.5-32B-Instruct"],
        "auth": False,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": "intfloat/multilingual-e5-small",
    },
    "custom": {
        "mode": "custom",
        "label": "OpenAI互換",
        "endpoint": "",
        "chat_path": "/chat/completions",
        "models": ["custom-model"],
        "auth": True,
        "auth_header": "Authorization",
        "auth_prefix": "Bearer ",
        "embedding_model": "text-embedding-nomic-embed-text-v1.5",
    },
}

DEFAULT_TIMEOUT = 30
MAX_TIMEOUT = 120
MAX_TOKENS_CAP = 8192
MAX_LENGTH_RETRIES = 3


def provider_meta(key: str) -> dict[str, Any]:
    return dict(PROVIDERS.get(key) or PROVIDERS["custom"])


def list_providers() -> dict[str, Any]:
    """画面のプルダウン用。model 一覧と接続タイプを返す。"""
    return {
        key: {
            "key": key,
            "mode": info["mode"],
            "label": info["label"],
            "endpoint": info["endpoint"],
            "models": list(info["models"]),
            "auth": info["auth"],
            "embedding_model": info.get("embedding_model"),
        }
        for key, info in PROVIDERS.items()
    }


def request_headers(provider: str, api_key: str | None) -> dict[str, str]:
    """接続先へ送るヘッダ。認証が必要なプロバイダーにだけキーを付ける。

    RAG の埋め込み（`/embeddings`）も同じ認証を使うため、公開関数にしている。
    キーが無い場合やローカルのように認証不要の場合はヘッダを増やさない。
    """
    info = provider_meta(provider)
    headers = {"Content-Type": "application/json", "Accept": "application/json"}
    if api_key and info.get("auth"):
        header = str(info.get("auth_header") or "Authorization")
        prefix = str(info.get("auth_prefix") or "")
        headers[header] = f"{prefix}{api_key}"
    headers["User-Agent"] = "TANOKAMI-SoilAPI/1.0"
    return headers


def _headers(provider: str, api_key: str | None) -> dict[str, str]:
    return request_headers(provider, api_key)


def embedding_model_for(provider: str) -> str | None:
    """そのプロバイダーで埋め込みに使うモデル名。

    `None` は「このプロバイダーでは埋め込みを使わない」の意味
    （例: Anthropic は埋め込みAPIを提供していない）。呼び出し側は
    キーワード検索へフォールバックする。
    """
    return provider_meta(provider).get("embedding_model")


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


_provider_opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), _NoRedirect())


def allowed_endpoint(provider, endpoint):
    info = PROVIDERS.get(provider)
    if not info:
        return False
    try:
        u = urlsplit(endpoint or info["endpoint"])
        if not u.hostname or u.username is not None or u.query or u.fragment or u.scheme not in ("http", "https"):
            return False
        if not info["auth"]:
            return True
        default = info["endpoint"] if provider not in ("azure", "custom") else ""
        allowed = urlsplit(os.getenv("TANOKAMI_LLM_ORIGIN_" + provider.upper(), default))
        return (u.scheme == allowed.scheme == "https" and allowed.username is None
                and not allowed.query and not allowed.fragment and u.hostname == allowed.hostname
                and (u.port or 443) == (allowed.port or 443))
    except (TypeError, ValueError):
        return False


def open_provider(provider, endpoint, request, timeout):
    if not allowed_endpoint(provider, endpoint):
        raise urllib.error.URLError("プロバイダーの接続先が許可されていません。")
    base = urlsplit(endpoint or provider_meta(provider)["endpoint"])
    target = urlsplit(request.full_url)
    if (target.scheme, target.hostname, target.port) != (base.scheme, base.hostname, base.port) or target.username is not None:
        raise urllib.error.URLError("接続先が一致しません。")
    if not provider_meta(provider)["auth"]:
        request.remove_header("Authorization")
        request.remove_header("Api-key")
    return _provider_opener.open(request, timeout=timeout)


def read_response(response, limit: int = 8 << 20) -> dict[str, Any]:
    """Content-Length の有無にかかわらず、読み込み時点で上限を適用する。"""
    raw = response.read(limit + 1)
    if len(raw) > limit:
        raise ValueError("接続先の応答が上限を超えました。")
    data = json.loads(raw.decode("utf-8", "replace"))
    if not isinstance(data, dict):
        raise ValueError("接続先の応答形式が異なります。")
    return data


def _post_json(provider: str, endpoint: str, url: str, body: dict[str, Any], headers: dict[str, str], timeout: int) -> dict[str, Any]:
    data = json.dumps(body, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(url, data=data, headers=headers, method="POST")
    with open_provider(provider, endpoint, req, timeout) as res:
        return read_response(res)


def _error_message(status: int, body_text: str) -> str:
    """外部 API のエラーを、画面に出せる日本語の短い文にする。"""
    detail = ""
    try:
        parsed = json.loads(body_text)
        if isinstance(parsed, dict):
            err = parsed.get("error")
            if isinstance(err, dict):
                detail = str(err.get("message") or err.get("type") or "")
            elif isinstance(err, str):
                detail = err
            if not detail:
                detail = str(parsed.get("message") or parsed.get("detail") or "")
    except (ValueError, TypeError):
        detail = body_text.strip()[:200]
    hint = {
        401: "APIキーが正しくない可能性があります。",
        403: "このキーではこのモデルを利用できません。",
        404: "エンドポイントまたはモデル名が見つかりません。",
        429: "レート制限または残量不足です。",
    }.get(status, "")
    message = f"HTTP {status}"
    if hint:
        message += f"（{hint}）"
    if detail:
        message += f": {detail[:160]}"
    return message


def chat(
    *,
    provider: str,
    model: str,
    messages: list[dict[str, str]],
    api_key: str | None = None,
    endpoint: str | None = None,
    timeout: int = DEFAULT_TIMEOUT,
    max_tokens: int = 2048,
    temperature: float = 0.2,
    retry_on_length: bool = True,
    reasoning_effort: str | None = None,
) -> dict[str, Any]:
    """チャット補完を 1 回呼ぶ。

    推論モデル（reasoning_content を返すモデル）は、思考でトークンを使い切ると
    本文が空のまま `finish_reason="length"` で返る。その場合は max_tokens を
    広げて再試行する（画面に「空の回答」を出さないため）。

    `reasoning_effort` で思考の深さを制御する（LM Studio / llama.cpp 系で有効）。
    - `"none"`: 思考なし。実測 45秒 → 9秒、思考トークン 0。
    - `"low"` / `"medium"` / `"high"`: 思考あり。長い文脈では思考だけで
      2,000トークン以上消費し、既定の max_tokens では本文が出ないことがある。

    返り値:
      {"ok": bool, "content": str, "reasoning": str|None, "latency_ms": int,
       "usage": {...}, "error": str|None, "provider": str, "model": str}
    """
    attempt = 0
    # 推論型モデルは本文を出す前に思考トークンを消費する。
    # 512 のような小さい予算から始めると毎回 length で打ち切られるため、
    # 最初から十分な予算を確保し、必要なら段階的に広げる。
    # 思考を止めない設定では、思考で 2,000 トークン以上使う実測があるため多めに取る。
    if reasoning_effort in (None, "", "none"):
        floor = 512
    elif reasoning_effort == "high":
        floor = 3072
    else:
        floor = 2048
    tokens = max(floor, min(int(max_tokens), MAX_TOKENS_CAP))
    per_attempt_timeout = max(int(timeout), 60) if retry_on_length else int(timeout)
    deadline = time.time() + per_attempt_timeout * (MAX_LENGTH_RETRIES + 1)
    while True:
        remaining = deadline - time.time()
        if remaining <= 0:
            return {
                "ok": False,
                "content": "",
                "reasoning": None,
                "latency_ms": 0,
                "usage": None,
                "finish_reason": None,
                "error": "推論に時間がかかりすぎて応答を取得できませんでした。",
                "provider": provider,
                "model": model,
            }
        result = _chat_once(
            provider=provider,
            model=model,
            messages=messages,
            api_key=api_key,
            endpoint=endpoint,
            timeout=int(min(per_attempt_timeout, remaining)),
            max_tokens=tokens,
            temperature=temperature,
            reasoning_effort=reasoning_effort,
        )
        if result["ok"] or not retry_on_length:
            return result
        finish = result.get("finish_reason")
        usage = result.get("usage") or {}
        burned = bool(usage.get("completion_tokens_details", {}).get("reasoning_tokens"))
        # 推論型モデルは思考でトークンを使い切る。本文が出るまで段階的に広げる。
        if finish == "length" and burned and tokens < MAX_TOKENS_CAP and attempt < MAX_LENGTH_RETRIES:
            attempt += 1
            tokens = min(tokens * 2, MAX_TOKENS_CAP)
            continue
        return result


def _chat_once(
    *,
    provider: str,
    model: str,
    messages: list[dict[str, str]],
    api_key: str | None,
    endpoint: str | None,
    timeout: int,
    max_tokens: int,
    temperature: float,
    reasoning_effort: str | None = None,
) -> dict[str, Any]:
    info = provider_meta(provider)
    base = (endpoint or info["endpoint"]).rstrip("/")
    if not base:
        return {
            "ok": False,
            "content": "",
            "reasoning": None,
            "latency_ms": 0,
            "usage": None,
            "error": "エンドポイントが未設定です。",
            "provider": provider,
            "model": model,
        }
    timeout = max(5, min(int(timeout or DEFAULT_TIMEOUT), MAX_TIMEOUT))
    url = base + info["chat_path"]
    body: dict[str, Any] = {
        "model": model,
        "messages": messages,
        "temperature": float(temperature),
        "max_tokens": int(max_tokens),
        "stream": False,
    }
    if reasoning_effort:
        # LM Studio / llama.cpp 系は reasoning_effort で思考の深さを制御できる。
        # "none" で思考を止めると、同一プロンプトで 35秒 → 9秒になる（実測）。
        body["reasoning_effort"] = reasoning_effort
    started = time.time()
    try:
        payload = _post_json(provider, base, url, body, _headers(provider, api_key), timeout)
    except urllib.error.HTTPError as err:
        return {
            "ok": False,
            "content": "",
            "reasoning": None,
            "latency_ms": int((time.time() - started) * 1000),
            "usage": None,
            "error": _error_message(err.code, "" if info["auth"] else err.read(1024).decode("utf-8", "replace")),
            "provider": provider,
            "model": model,
        }
    except urllib.error.URLError as err:
        return {
            "ok": False,
            "content": "",
            "reasoning": None,
            "latency_ms": int((time.time() - started) * 1000),
            "usage": None,
            "error": "接続できませんでした。接続先の設定を確認してください。",
            "provider": provider,
            "model": model,
        }
    except TimeoutError:
        return {
            "ok": False,
            "content": "",
            "reasoning": None,
            "latency_ms": int((time.time() - started) * 1000),
            "usage": None,
            "error": f"{timeout}秒以内に応答がありませんでした。",
            "provider": provider,
            "model": model,
        }
    except (ValueError, json.JSONDecodeError):
        return {
            "ok": False,
            "content": "",
            "reasoning": None,
            "latency_ms": int((time.time() - started) * 1000),
            "usage": None,
            "error": "応答を JSON として解釈できませんでした。",
            "provider": provider,
            "model": model,
        }
    latency = int((time.time() - started) * 1000)
    choices = payload.get("choices") or []
    choice = choices[0] or {}
    message = choice.get("message") or {}
    content = str(message.get("content") or "")
    reasoning = message.get("reasoning_content")
    return {
        "ok": bool(content),
        "content": content,
        "reasoning": str(reasoning) if reasoning else None,
        "latency_ms": latency,
        "usage": payload.get("usage"),
        "finish_reason": choice.get("finish_reason"),
        "error": None if content else "応答が空でした。",
        "provider": provider,
        "model": model,
    }


def list_models(
    *,
    provider: str,
    endpoint: str | None = None,
    api_key: str | None = None,
    timeout: int = 10,
) -> dict[str, Any]:
    """接続先が実際に公開しているモデル一覧を取る（接続テストにも使える）。"""
    info = provider_meta(provider)
    base = (endpoint or info["endpoint"]).rstrip("/")
    if not base:
        return {"ok": False, "models": [], "error": "エンドポイントが未設定です。"}
    url = base + "/models"
    req = urllib.request.Request(url, headers=_headers(provider, api_key), method="GET")
    started = time.time()
    try:
        with open_provider(provider, base, req, max(3, min(timeout, MAX_TIMEOUT))) as res:
            payload = read_response(res)
    except urllib.error.HTTPError as err:
        return {
            "ok": False,
            "models": [],
            "error": _error_message(err.code, "" if info["auth"] else err.read(1024).decode("utf-8", "replace")),
        }
    except urllib.error.URLError as err:
        return {"ok": False, "models": [], "error": "接続できませんでした。"}
    except (ValueError, json.JSONDecodeError):
        return {"ok": False, "models": [], "error": "モデル一覧を解釈できませんでした。"}
    items = payload.get("data") or []
    models = [str(item.get("id")) for item in items if isinstance(item, dict) and item.get("id")]
    return {
        "ok": True,
        "models": models,
        "latency_ms": int((time.time() - started) * 1000),
        "error": None,
    }


def health_check(
    *,
    provider: str,
    model: str,
    endpoint: str | None = None,
    api_key: str | None = None,
    timeout: int = 10,
) -> dict[str, Any]:
    """接続テスト。モデル一覧 →（取れなければ）最小のチャット呼び出しで疎通を確かめる。"""
    info = provider_meta(provider)
    listing = list_models(provider=provider, endpoint=endpoint, api_key=api_key, timeout=timeout)
    if listing["ok"]:
        available = listing["models"]
        return {
            "ok": True,
            "latency_ms": listing["latency_ms"],
            "models": available,
            "model_available": (model in available) if available else None,
            "error": None,
            "method": "models",
            "provider": provider,
            "model": model,
        }
    # 一覧を公開していないエンドポイント（Azure 等）は、短いチャットで確かめる
    probe = chat(
        provider=provider,
        model=model,
        messages=[{"role": "user", "content": "接続確認です。「OK」とだけ返してください。"}],
        api_key=api_key,
        endpoint=endpoint,
        timeout=max(10, timeout),
        max_tokens=16,
        temperature=0.0,
    )
    if probe["ok"]:
        return {
            "ok": True,
            "latency_ms": probe["latency_ms"],
            "models": [],
            "model_available": True,
            "error": None,
            "method": "chat",
            "provider": provider,
            "model": model,
        }
    return {
        "ok": False,
        "latency_ms": probe.get("latency_ms", 0),
        "models": listing.get("models", []),
        "model_available": None,
        "error": probe.get("error") or listing.get("error") or "接続できませんでした。",
        "method": "chat",
        "provider": provider,
        "model": model,
    }
