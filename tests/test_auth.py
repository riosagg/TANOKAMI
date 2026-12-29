"""API キー認証のテスト（契約 §1 の認証）。

認証は「サーバ起動時の環境変数 TANOKAMI_ADMIN_KEY」で切り替わるため、
テストは 2 つのモードを扱う。

1. 既存の検証用サーバ（TANOKAMI_BASE_URL）に対して:
   - キー未設定なら書き込み系が認証なしで通ること
   - キー設定済みなら、キー無し/誤キーが 401、正しいキーが通ること
2. 独立したサーバを一時的に起動して（自前の使い捨て DB・別ポート）:
   - キー設定時の 401/200 を決定的に検証する

2 は環境に左右されないため、認証の実装そのものを保証する。
サーバの stdout/stderr はファイルへ流す（パイプは使わない。
サンドボックス環境で piped stdio が使えないことがあるため）。
"""

from __future__ import annotations

import json
import os
import socket
import subprocess
import sys
import tempfile
import time
import unittest
import urllib.error
import urllib.request
from pathlib import Path
from urllib.parse import urlparse

DEFAULT_BASE_URL = "http://127.0.0.1:8020"
DEMO_PORT = 8000
BASE_URL = os.environ.get("TANOKAMI_BASE_URL", DEFAULT_BASE_URL).rstrip("/")
TIMEOUT = 30

ROOT = Path(__file__).resolve().parents[1]

# 保護されるべき書き込み系エンドポイント（契約上、認証の対象）
PROTECTED_WRITES = (
    ("POST", "/api/v1/readings", {"device_id": "soil-auth-probe-01", "soil_moisture_pct": 32.0}),
    ("POST", "/api/v1/admin/run-monitor", {}),
    ("POST", "/api/v1/devices", {"display_id": "soil-auth-dev-01", "bed": "A", "sensors": ["moist"]}),
    ("POST", "/api/v1/settings/crops", {"crop": "auth-probe-crop", "label": "x", "ranges": {"moist": [10, 20]}}),
    ("POST", "/api/v1/llm/config", {"provider": "lmstudio", "model": "x"}),
    # レジスタマップ（D-20 / D-21）。書き込み系なので保護対象（LESSON 3）
    ("POST", "/api/v1/devices/soil-node-01/register-map",
     {"start_register": 0, "register_count": 8,
      "entries": [{"register": 0, "metric_key": "soil_temperature_c", "scale": 0.1}]}),
    ("DELETE", "/api/v1/devices/soil-node-01/register-map", None),
)


def http(method: str, path: str, payload=None, headers=None, base: str | None = None) -> "HttpResponse":
    url = path if path.startswith("http") else f"{(base or BASE_URL)}{path}"
    data = json.dumps(payload, ensure_ascii=False).encode("utf-8") if payload is not None else None
    request_headers = {"Accept": "application/json"}
    if data is not None:
        request_headers["Content-Type"] = "application/json; charset=utf-8"
    if headers:
        request_headers.update(headers)
    request = urllib.request.Request(url, data=data, method=method, headers=request_headers)
    try:
        with urllib.request.urlopen(request, timeout=TIMEOUT) as res:
            return HttpResponse(res.status, res.headers, res.read())
    except urllib.error.HTTPError as exc:
        return HttpResponse(exc.code, exc.headers, exc.read())


class HttpResponse:
    def __init__(self, status: int, headers, body: bytes):
        self.status = status
        self.headers = headers
        self.body = body

    @property
    def text(self) -> str:
        return self.body.decode("utf-8-sig", errors="replace")

    def json(self):
        return json.loads(self.body.decode("utf-8"))


def server_health(base: str | None = None):
    try:
        resp = http("GET", "/api/v1/health", base=base)
    except (urllib.error.URLError, ConnectionError, TimeoutError, OSError):
        return None
    if resp.status != 200:
        return None
    try:
        return resp.json()
    except ValueError:
        return None


def auth_enforced(base: str | None = None) -> bool:
    """そのサーバが API キーを要求しているかを、書き込み系の 401 で判定する。"""
    try:
        resp = http("POST", "/api/v1/admin/run-monitor", {}, base=base)
    except (urllib.error.URLError, ConnectionError, TimeoutError, OSError):
        return False
    return resp.status == 401


def free_port(start: int = 8035, end: int = 8099) -> int:
    for port in range(start, end):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
            try:
                sock.bind(("127.0.0.1", port))
            except OSError:
                continue
        return port
    raise RuntimeError("空きポートが見つかりません")


def setUpModule():  # noqa: N802 - unittest 規約
    port = urlparse(BASE_URL).port
    if port == DEMO_PORT and os.environ.get("TANOKAMI_ALLOW_TESTS_ON_8000") != "1":
        raise unittest.SkipTest(
            f"{BASE_URL} はデモ用の本番 DB です。認証テストは子機や設定を書き込みます。"
            " 使い捨て DB で起動した別ポート（例 8020）を TANOKAMI_BASE_URL で指定してください。"
        )
    if server_health() is None:
        raise unittest.SkipTest(
            f"バックエンドが起動していません ({BASE_URL})。"
            " `pwsh -File scripts/test.ps1 -StartServer -Port 8020 -Db <scratch>` で起動できます。"
        )


# ---------------------------------------------------------------------------
# 1) 既存の検証用サーバでの挙動（キーの有無に応じて期待値を切り替える）
# ---------------------------------------------------------------------------


class TestAuthOnTestServer(unittest.TestCase):
    maxDiff = None

    def test_public_reads_need_no_key(self):
        """読み取り系は認証の有無に関わらずキー不要で読めること。"""
        for path in ("/api/v1/health", "/api/v1/nodes", "/api/v1/history?hours=1", "/api/v1/meta"):
            resp = http("GET", path)
            self.assertEqual(resp.status, 200, f"{path} が認証なしで読めない: {resp.status} {resp.text[:200]}")

    def test_write_without_key_matches_server_mode(self):
        """キー未設定なら通る。設定済みなら 401。

        どちらのモードでも「実装が一貫している」ことを確認する。
        """
        for method, path, payload in PROTECTED_WRITES:
            resp = http(method, path, payload)
            if auth_enforced():
                self.assertEqual(
                    resp.status, 401,
                    f"{method} {path}: キー設定済みなのに 401 でない: {resp.status} {resp.text[:200]}",
                )
                self.assertIn("API", resp.text, f"401 の本文に説明が無い: {resp.text[:160]}")
            else:
                self.assertNotIn(
                    resp.status, (401, 403),
                    f"{method} {path}: キー未設定なのに認証エラー: {resp.status} {resp.text[:200]}",
                )

    def test_llm_test_is_protected(self):
        """LLM の接続テストは外部へ通信するため、書き込み相当として保護すること。"""
        resp = http("POST", "/api/v1/llm/test", {})
        if auth_enforced():
            self.assertEqual(resp.status, 401, f"llm/test が保護されていない: {resp.status}")
        else:
            self.assertIn(resp.status, (200, 503), f"llm/test が想定外の応答: {resp.status} {resp.text[:200]}")

    def test_alert_ack_is_protected(self):
        """アラートの ack は状態を書き換えるため、他の書き込み系と同じく保護すること。"""
        # ack の対象を作る（このテスト用サーバに open のアラートが無い場合がある）
        http(
            "POST",
            "/api/v1/readings",
            {
                "device_id": "soil-auth-ack-01",
                "boot_id": "auth-ack-boot",
                "sequence": 1,
                "soil_moisture_pct": 10.0,
                "soil_temperature_c": 18.0,
            },
        )
        alerts = http("GET", "/api/v1/alerts?state=open&limit=50")
        rows = alerts.json().get("alerts", []) if alerts.status == 200 else []
        if not rows:
            self.skipTest("アラートを作れず、ack の認証を検証できない")
        alert_id = rows[0]["id"]
        resp = http("POST", f"/api/v1/alerts/{alert_id}/ack", {"state": "unconfirmed"})
        if auth_enforced():
            self.assertEqual(resp.status, 401, f"ack が保護されていない: {resp.status} {resp.text[:200]}")
        else:
            self.assertIn(resp.status, (200, 404), f"ack が想定外の応答: {resp.status} {resp.text[:200]}")


# ---------------------------------------------------------------------------
# 2) 独立サーバを立てて、キー設定時の挙動を決定的に検証する
# ---------------------------------------------------------------------------


class TestAuthWithKeyedServer(unittest.TestCase):
    """TANOKAMI_ADMIN_KEY を設定したサーバを自前で起動して検証する。

    既存の検証用サーバの設定に依存しないため、認証の実装そのものを保証する。
    """

    TEST_KEY = "test-key-for-auth-suite-0123456789"

    @classmethod
    def setUpClass(cls):  # noqa: N802
        cls.port = free_port()
        cls.base = f"http://127.0.0.1:{cls.port}"
        cls.tmpdir = Path(tempfile.mkdtemp(prefix="tanokami_auth_"))
        cls.db_path = cls.tmpdir / "auth.db"
        cls.log_out = cls.tmpdir / "uvicorn.out.log"
        cls.log_err = cls.tmpdir / "uvicorn.err.log"

        env = dict(os.environ)
        env["TANOKAMI_DB"] = str(cls.db_path)
        env["TANOKAMI_ADMIN_KEY"] = cls.TEST_KEY
        env["TANOKAMI_ALLOW_BACKFILL"] = "1"
        env["PYTHONPATH"] = str(ROOT)
        # サンドボックスではパイプを使えない環境があるため、ファイルへ流す
        cls._out = open(cls.log_out, "w", encoding="utf-8")
        cls._err = open(cls.log_err, "w", encoding="utf-8")
        cls.proc = subprocess.Popen(
            [
                sys.executable,
                "-m",
                "uvicorn",
                "backend.app.main:app",
                "--host",
                "127.0.0.1",
                "--port",
                str(cls.port),
            ],
            cwd=str(ROOT),
            env=env,
            stdout=cls._out,
            stderr=cls._err,
        )
        deadline = time.time() + 40
        while time.time() < deadline:
            if server_health(cls.base) is not None:
                break
            if cls.proc.poll() is not None:
                raise unittest.SkipTest(
                    "認証テスト用のサーバを起動できませんでした: "
                    + cls.log_err.read_text(encoding="utf-8", errors="replace")[-400:]
                )
            time.sleep(0.5)
        else:
            cls._terminate()
            raise unittest.SkipTest("認証テスト用のサーバが 40 秒以内に起動しませんでした")

    @classmethod
    def _terminate(cls):  # noqa: N802
        proc = getattr(cls, "proc", None)
        if proc is not None and proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                proc.kill()
        for handle in (getattr(cls, "_out", None), getattr(cls, "_err", None)):
            try:
                if handle is not None:
                    handle.close()
            except Exception:  # noqa: BLE001
                pass

    @classmethod
    def tearDownClass(cls):  # noqa: N802
        cls._terminate()
        try:
            import shutil

            shutil.rmtree(cls.tmpdir, ignore_errors=True)
        except Exception:  # noqa: BLE001
            pass

    def test_server_requires_key(self):
        """この検証用サーバがキーを要求していること（前提の確認）。"""
        self.assertTrue(auth_enforced(self.base), "TANOKAMI_ADMIN_KEY を設定したのに認証が有効でない")

    def test_reads_are_open(self):
        for path in ("/api/v1/health", "/api/v1/nodes", "/api/v1/meta", "/api/v1/alerts"):
            resp = http("GET", path, base=self.base)
            self.assertEqual(resp.status, 200, f"{path} がキー無しで読めない: {resp.status}")

    def test_write_without_key_is_401(self):
        for method, path, payload in PROTECTED_WRITES:
            resp = http(method, path, payload, base=self.base)
            self.assertEqual(
                resp.status, 401,
                f"{method} {path}: キー無しで 401 でない: {resp.status} {resp.text[:200]}",
            )
            body = resp.text
            self.assertIn("API", body, f"401 の本文が説明になっていない: {body[:160]}")

    def test_write_with_wrong_key_is_401(self):
        wrong = {"X-Api-Key": "wrong-key-000"}
        for method, path, payload in PROTECTED_WRITES:
            resp = http(method, path, payload, headers=wrong, base=self.base)
            self.assertEqual(
                resp.status, 401,
                f"{method} {path}: 誤ったキーで 401 でない: {resp.status} {resp.text[:200]}",
            )

    def test_write_with_correct_key_succeeds(self):
        good = {"X-Api-Key": self.TEST_KEY}
        payload = {
            "device_id": "soil-auth-ok-01",
            "boot_id": "auth-1",
            "sequence": 1,
            "soil_moisture_pct": 32.0,
            "soil_temperature_c": 18.0,
        }
        resp = http("POST", "/api/v1/readings", payload, headers=good, base=self.base)
        self.assertEqual(resp.status, 200, f"正しいキーで受信できない: {resp.status} {resp.text[:300]}")
        self.assertTrue(resp.json().get("ok"))

    def test_ack_is_protected(self):
        """アラートの ack も同じキーで保護されていること。"""
        alerts = http("GET", "/api/v1/alerts?state=open&limit=50", base=self.base)
        self.assertEqual(alerts.status, 200)
        # 認証テスト用サーバには 12 台のシードしかないので、アラートを作ってから確認する
        http(
            "POST",
            "/api/v1/readings",
            {
                "device_id": "soil-auth-alert-01",
                "boot_id": "auth-alert",
                "sequence": 1,
                "soil_moisture_pct": 10.0,
                "soil_temperature_c": 18.0,
            },
            headers={"X-Api-Key": self.TEST_KEY},
            base=self.base,
        )
        rows = [a for a in http("GET", "/api/v1/alerts?state=open&limit=50", base=self.base).json()["alerts"]]
        if not rows:
            self.skipTest("アラートを作れなかったため ack の認証を検証できない")
        alert_id = rows[0]["id"]
        resp = http("POST", f"/api/v1/alerts/{alert_id}/ack", {"state": "unconfirmed"}, base=self.base)
        self.assertEqual(resp.status, 401, f"キー無しで ack できてしまう: {resp.status} {resp.text[:200]}")
        resp = http(
            "POST",
            f"/api/v1/alerts/{alert_id}/ack",
            {"state": "unconfirmed"},
            headers={"X-Api-Key": self.TEST_KEY},
            base=self.base,
        )
        self.assertEqual(resp.status, 200, f"正しいキーで ack できない: {resp.status} {resp.text[:200]}")

    def test_key_is_not_leaked_in_responses(self):
        """キーが API 応答に出ていないこと（ヘルス・meta・設定）。"""
        for path in ("/api/v1/health", "/api/v1/meta", "/api/v1/settings", "/api/v1/llm/config"):
            resp = http("GET", path, base=self.base)
            self.assertEqual(resp.status, 200, f"{path} が読めない: {resp.status}")
            self.assertNotIn(
                self.TEST_KEY, resp.text,
                f"{path} の応答に API キーが含まれている（情報漏洩）",
            )

    def test_wrong_key_does_not_authorize_other_endpoints(self):
        """誤キーで他の書き込み系も通らないこと（保護漏れが無いこと）。"""
        wrong = {"X-Api-Key": "wrong-key-000"}
        for method, path, payload in (
            ("POST", "/api/v1/devices", {"display_id": "auth-wrong-dev", "bed": "B", "sensors": ["moist"]}),
            ("PATCH", "/api/v1/settings/thresholds", {"moist_margin_pct": 1.0}),
            ("DELETE", "/api/v1/devices/soil-auth-ok-01", None),
            ("POST", "/api/v1/llm/reindex", {}),
        ):
            resp = http(method, path, payload, headers=wrong, base=self.base)
            self.assertEqual(
                resp.status, 401,
                f"{method} {path}: 誤キーで 401 でない: {resp.status} {resp.text[:200]}",
            )


if __name__ == "__main__":
    unittest.main(verbosity=2)
