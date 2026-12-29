"""受信鍵の権限と URL 資料の取り込み境界。"""
from __future__ import annotations

import hashlib
import hmac
import http.client
import ipaddress
import json
import os
import re
import socket
import ssl
from datetime import datetime, timezone
from urllib.parse import urljoin, urlsplit, urlunsplit

from starlette.datastructures import Headers, MutableHeaders
from starlette.responses import JSONResponse


ADMIN = object()


def local_connection(scope):
    """テスト用のDBパスはループバックでの直接接続に限定する。"""
    for endpoint in ("client", "server"):
        addr = scope.get(endpoint)
        if not addr:
            return False
        try:
            ip = ipaddress.ip_address(addr[0])
        except ValueError:
            return False
        if not (getattr(ip, "ipv4_mapped", None) or ip).is_loopback:
            return False
    return True


class BrowserPolicy:
    """管理画面は同一オリジン。Originを送らないESP32の通信は鍵で判定する。"""

    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            return await self.app(scope, receive, send)

        async def with_policy(message):
            if message["type"] == "http.response.start":
                headers = MutableHeaders(scope=message)
                headers["X-Content-Type-Options"] = "nosniff"
                headers["Referrer-Policy"] = "no-referrer"
                headers["X-Frame-Options"] = "DENY"
                if scope["path"].startswith("/api/") or scope["path"] == "/health":
                    headers["Cross-Origin-Resource-Policy"] = "same-origin"
                    headers["Cache-Control"] = "no-store"
            await send(message)

        if scope["method"] not in ("GET", "HEAD", "OPTIONS"):
            headers = Headers(scope=scope)
            origins = headers.getlist("origin")
            site = headers.getlist("sec-fetch-site")
            expected = scope["scheme"] + "://" + headers.get("host", "")
            if (origins and origins != [expected]) or (site and site not in (["same-origin"], ["none"])):
                denied = JSONResponse({"detail": "別のサイトからの操作は許可されていません。"}, status_code=403)
                return await denied(scope, receive, with_policy)
        await self.app(scope, receive, with_policy)


class RequestBodyLimit:
    """Bound the body before FastAPI reads and decodes JSON, including chunked requests."""

    def __init__(self, app, limit=16 << 20):
        self.app = app
        self.limit = limit

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http" or scope["method"] in ("GET", "HEAD", "OPTIONS"):
            return await self.app(scope, receive, send)

        rejected = JSONResponse({"detail": "リクエストが大きすぎます（上限 16 MiB）。"}, status_code=413)
        for name, value in scope["headers"]:
            if name == b"content-length" and value.isdigit() and (len(value) > 20 or int(value) > self.limit):
                return await rejected(scope, receive, send)
        body = bytearray()
        while True:
            message = await receive()
            if message["type"] == "http.disconnect":
                return
            chunk = message.get("body", b"")
            if len(body) + len(chunk) > self.limit:
                return await rejected(scope, receive, send)
            body.extend(chunk)
            if not message.get("more_body"):
                break

        ready = True

        async def replay():
            nonlocal ready
            if ready:
                ready = False
                data = bytes(body)
                body.clear()
                return {"type": "http.request", "body": data, "more_body": False}
            return await receive()

        return await self.app(scope, replay, send)


def load_access():
    admin = os.getenv("TANOKAMI_ADMIN_KEY", "")
    old = os.getenv("TANOKAMI_API_KEY", "")
    raw = os.getenv("TANOKAMI_DEVICE_KEY_HASHES", "")
    deadline = os.getenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
    if (old or raw or deadline) and (not admin or old == admin):
        raise ValueError("新しい TANOKAMI_ADMIN_KEY を子機鍵と別に設定してください。")
    devices = {}
    reserved = {hashlib.sha256(value.encode()).hexdigest() for value in (admin, old, "")}
    try:
        entries = json.loads(raw) if raw else {}
        expires = datetime.fromisoformat(deadline.replace("Z", "+00:00")) if deadline else None
        if expires and (expires.tzinfo is None or not old):
            raise ValueError
        for device, digest in entries.items():
            if not re.fullmatch(r"[a-z0-9][a-z0-9-]{1,62}", device) or not re.fullmatch(r"[0-9a-fA-F]{64}", digest):
                raise ValueError
            digest = digest.lower()
            if digest in reserved or digest in devices:
                raise ValueError
            devices[digest] = device
    except (ValueError, TypeError, AttributeError):
        raise ValueError("子機鍵の SHA-256 対応表と旧送信鍵の期限を確認してください。") from None
    return admin, devices, old, expires


def key_scope(access, supplied):
    admin, devices, old, expires = access
    if not supplied:
        return None
    token = supplied.encode()
    if hmac.compare_digest(token, admin.encode()):
        return ADMIN
    if expires and datetime.now(timezone.utc) < expires and hmac.compare_digest(token, old.encode()):
        return "*"
    return devices.get(hashlib.sha256(token).hexdigest())


def document_source(raw):
    if not raw:
        return None
    try:
        u = urlsplit(raw)
        if u.scheme not in ("http", "https") or not u.hostname:
            return None
        return urlunsplit((u.scheme, u.netloc.rsplit("@", 1)[-1], u.path, "", ""))
    except (TypeError, ValueError):
        return None


def document_name(name):
    if not name.lower().startswith(("https://", "http://")):
        return name
    source = document_source(name)
    return urlsplit(source).hostname if source else "URL の資料"


def _public_ip(raw):
    ip = ipaddress.ip_address(raw)
    if isinstance(ip, ipaddress.IPv6Address):
        if ip.ipv4_mapped:
            ip = ip.ipv4_mapped
        elif ip not in ipaddress.ip_network("2000::/3") or ip.sixtofour or ip.teredo or ip.scope_id:
            return False
    return ip.is_global and not (ip.is_multicast or ip.is_reserved or ip.is_link_local or ip.is_loopback)


def fetch_document(url):
    for _ in range(5):
        u = urlsplit(url)
        if u.scheme not in ("http", "https") or not u.hostname or u.username is not None:
            raise ValueError("公開 HTTP(S) URL が必要です。")
        port = u.port or (443 if u.scheme == "https" else 80)
        endpoints = socket.getaddrinfo(u.hostname, port, type=socket.SOCK_STREAM)
        if not endpoints or any(not _public_ip(addr[4][0]) for addr in endpoints):
            raise ValueError("資料には公開アドレスを指定してください。")
        conn = http.client.HTTPConnection(u.hostname, port, timeout=20)
        try:
            family, socktype, proto, _, addr = endpoints[0]
            conn.sock = socket.socket(family, socktype, proto)
            conn.sock.settimeout(20)
            conn.sock.connect(addr)
            if u.scheme == "https":
                conn.sock = ssl.create_default_context().wrap_socket(conn.sock, server_hostname=u.hostname)
            # Supply Host including a non-default port; the socket is already pinned.
            conn.request("GET", urlunsplit(("", "", u.path or "/", u.query, "")),
                         headers={"Host": u.netloc, "User-Agent": "TANOKAMI-SoilAPI/1.0"})
            response = conn.getresponse()
            if response.status in (301, 302, 303, 307, 308) and response.getheader("Location"):
                url = urljoin(url, response.getheader("Location"))
                continue
            if not 200 <= response.status < 300:
                raise ValueError("資料を取得できません。")
            data = response.read((8 << 20) + 1)
            if len(data) > 8 << 20:
                raise ValueError("資料が大きすぎます。")
            return data
        finally:
            conn.close()
    raise ValueError("リダイレクトが多すぎます。")
