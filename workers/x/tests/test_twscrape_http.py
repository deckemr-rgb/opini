"""Integrasi dengan twscrape ASLI (AccountsPool SQLite + QueueClient + API.search_raw) di atas transport HTTP
tiruan: memverifikasi pemetaan respons X nyata (429, 401 "(32)", 403 Cloudflare, "(336)", 200 berisi data) →
galat kontrak/kode exit, tanpa jaringan dan tanpa akun nyata. Hanya lapisan HTTP dan x-client-transaction-id yang
ditiru; logika rate limit/ban/rotasi akun adalah kode twscrape sendiri.
"""

from __future__ import annotations

import asyncio
import io
import json
import os
import threading

import pytest
import twscrape.account as tw_account
import twscrape.queue_client as tw_qc
from twscrape.http import HttpClient, Response

from xworker import contract, source
from xworker.main import run

DATA = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data")
AUTH = {"auth_token": "TOKEN_RAHASIA_" + "a" * 26, "ct0": "CT0_RAHASIA_" + "c" * 20}


def load(name: str) -> dict:
    with open(os.path.join(DATA, name), encoding="utf-8") as f:
        return json.load(f)


class _Raw:
    def __init__(self, status: int, body, headers: dict | None = None):
        self.status_code = status
        self._body = body
        self.text = body if isinstance(body, str) else json.dumps(body)
        self.content = self.text.encode()
        self.headers = {"content-type": "application/json", **(headers or {})}
        self.url = "https://x.com/i/api/graphql/x/SearchTimeline"
        self.request = None

    def json(self):
        if isinstance(self._body, str):
            raise json.JSONDecodeError("bukan json", self._body, 0)
        return self._body


class _FakeHttp(HttpClient):
    backend = "fake"

    def __init__(self, script: list, sent: list, cookies: dict, headers: dict):
        self._script, self._sent = script, sent
        self._cookies, self._headers = cookies, headers

    async def request(self, method, url, **kwargs) -> Response:
        self._sent.append({"url": url, "cookies": dict(self._cookies), "headers": dict(self._headers)})
        raw = self._script.pop(0) if len(self._script) > 1 else self._script[0]
        return Response(raw)

    async def aclose(self) -> None:
        pass

    @property
    def cookies(self):
        return self._cookies

    @property
    def headers(self):
        return self._headers


class _Gen:
    def calc(self, method, path):
        return "tiruan"


@pytest.fixture
def http(monkeypatch):
    state = {"script": [], "sent": []}

    def make(proxy=None, headers=None, cookies=None, seed=None):
        return _FakeHttp(state["script"], state["sent"], dict(cookies or {}), dict(headers or {}))

    async def get_gen(cls, username, proxy=None, cookies=None, fresh=False):
        return _Gen()

    monkeypatch.setattr(tw_account, "_make_http_client", make)
    monkeypatch.setattr(tw_qc.XClIdGenStore, "get", classmethod(get_gen))
    return state


def go(state, script, tmp_path, limit=20):
    state["script"][:] = script
    out = io.BytesIO()
    em = contract.Emitter(out)
    src = source.TwscrapeSource(dict(AUTH), str(tmp_path))
    r = contract.parse_request(json.dumps({"query": "banjir", "limit": limit}))
    code, exc = None, None
    try:
        code = asyncio.run(run(r, em, threading.Event(), src))
    except contract.WorkerError as e:
        exc = e
    lines = [json.loads(x) for x in out.getvalue().decode("utf-8").splitlines()]
    return code, exc, lines


def test_halaman_ok_cookie_dikirim_ke_x(http, tmp_path):
    code, exc, lines = go(http, [_Raw(200, load("search_p1.json"))], tmp_path)
    assert exc is None and code == 0
    assert lines[-1] == {"type": "done", "count": 20, "truncated": True}
    sent = http["sent"][0]
    assert sent["cookies"]["auth_token"] == AUTH["auth_token"]
    assert sent["headers"]["x-csrf-token"] == AUTH["ct0"]
    assert "SearchTimeline" in sent["url"]
    blob = json.dumps(lines)
    assert "RAHASIA" not in blob


def test_429_rate_limit_exit_10(http, tmp_path):
    _, exc, _ = go(http, [_Raw(429, {"errors": [{"code": 88, "message": "Rate limit exceeded"}]})], tmp_path)
    assert isinstance(exc, contract.RateLimited) and exc.code == contract.EXIT_RATE_LIMIT


def test_401_sesi_tidak_sah_exit_11(http, tmp_path):
    body = {"errors": [{"code": 32, "message": "Could not authenticate you"}]}
    _, exc, _ = go(http, [_Raw(401, body)], tmp_path)
    assert isinstance(exc, contract.AccountBlocked) and exc.code == contract.EXIT_BANNED


def test_akun_ditangguhkan_exit_11(http, tmp_path):
    body = {"errors": [{"code": 64, "message": "Your account is suspended and is not permitted to access this feature."}]}
    _, exc, _ = go(http, [_Raw(403, body)], tmp_path)
    assert isinstance(exc, contract.AccountBlocked) and exc.code == contract.EXIT_BANNED


def test_cloudflare_exit_10(http, tmp_path):
    rep = _Raw(403, "<html>blocked</html>", {"content-type": "text/html", "cf-ray": "1"})
    _, exc, _ = go(http, [rep], tmp_path)
    assert isinstance(exc, contract.RateLimited) and exc.code == contract.EXIT_RATE_LIMIT


def test_fitur_gql_wajib_baru_exit_12(http, tmp_path):
    body = {"errors": [{"code": 336, "message": "The following features cannot be null: fitur_baru_x"}]}
    _, exc, _ = go(http, [_Raw(400, body)], tmp_path)
    assert isinstance(exc, contract.PlatformChanged) and exc.code == contract.EXIT_PLATFORM


def test_galat_setelah_halaman_pertama_checkpoint_tetap(http, tmp_path):
    p1 = load("search_p1.json")
    script = [_Raw(200, p1), _Raw(429, {"errors": [{"code": 88, "message": "Rate limit exceeded"}]})]
    _, exc, lines = go(http, script, tmp_path, limit=100)
    assert isinstance(exc, contract.RateLimited)
    assert sum(1 for x in lines if x["type"] == "item") == 20
    assert lines[-1]["type"] == "checkpoint"
