"""Sumber halaman SearchTimeline: twscrape (jaringan, akun dari pool opini) atau replay fixture (test)."""

from __future__ import annotations

import json
import os
from contextlib import aclosing
from typing import Any, AsyncIterator, Protocol

from twscrape import API
from twscrape import models as tw_models
from twscrape.accounts_pool import AccountsPool, NoAccountError
from twscrape.logger import logger as tw_logger
from twscrape.queue_client import AbortReqError, ApiError, GqlFeaturesOutdatedError
from twscrape.xclid import XClIdError, XClIdParseError

from .contract import AccountBlocked, PlatformChanged, RateLimited, Retryable

# Nama akun di DB twscrape sementara (tmp_dir). Sengaja generik: label pengguna tidak dipakai.
POOL_USER = "opini_pool"


def _no_dump(kind: str, e: Exception, x: dict, obj: dict) -> None:
    # twscrape menulis dump galat parse ke /tmp/twscrape (di luar tmp_dir run); cukup catat ke stderr.
    tw_logger.warning(f"gagal mengurai {kind}: {type(e).__name__}")


tw_models._write_dump = _no_dump


class PageSource(Protocol):
    def pages(self, query: str, product: str, cursor: str) -> AsyncIterator[dict]: ...


def classify(exc: BaseException, account_active: bool | None) -> Exception:
    """Memetakan galat twscrape → galat kontrak (kode exit). account_active: status akun di pool twscrape setelah
    galat (None = tidak diketahui). Pesan bebas rahasia."""
    if isinstance(exc, NoAccountError):
        if account_active is False:
            return AccountBlocked("akun X ditolak platform (sesi kedaluwarsa, dikunci, atau ditangguhkan)")
        return RateLimited("akun X terkena rate limit pencarian; coba lagi setelah jeda")
    if isinstance(exc, GqlFeaturesOutdatedError):
        return PlatformChanged("API GraphQL X berubah (fitur wajib baru); perbarui twscrape")
    if isinstance(exc, XClIdParseError):
        return PlatformChanged("halaman X berubah: x-client-transaction-id tidak bisa dibuat; perbarui twscrape")
    if isinstance(exc, ApiError):
        errs = "; ".join(getattr(exc, "errors", []) or [])[:200]
        return Retryable(f"API X mengembalikan galat tanpa data: {errs or 'tidak diketahui'}")
    if isinstance(exc, AbortReqError):
        # Diblokir Cloudflare/HTML (biasanya IP/sidik jari TLS): jeda akun seperti rate limit.
        return RateLimited("permintaan X diblokir (Cloudflare/HTML); coba lagi setelah jeda")
    if isinstance(exc, XClIdError):
        return AccountBlocked("sesi X tidak lagi terautentikasi")
    return exc if isinstance(exc, Exception) else Retryable(str(exc))


class TwscrapeSource:
    """Mengambil halaman SearchTimeline lewat twscrape dengan satu akun (cookie) dari pool opini."""

    def __init__(self, cookies: dict[str, str], tmp_dir: str, api: Any = None, pool: Any = None):
        self._cookies = cookies
        self._tmp_dir = tmp_dir
        self._api = api
        self._pool = pool

    async def _setup(self) -> None:
        if self._api is not None:
            return
        db = os.path.join(self._tmp_dir, "twscrape-accounts.db")
        # raise_when_no_account + tanpa wait_timeout: jangan menunggu kunci rate limit di dalam worker — runner
        # yang mengatur jeda (exit 10) atau pindah akun (exit 11).
        pool = AccountsPool(db_file=db, raise_when_no_account=True, wait_timeout=None)
        await pool.add_account_cookies(POOL_USER, json.dumps(self._cookies))
        self._pool = pool
        self._api = API(pool)

    async def _account_active(self) -> bool | None:
        try:
            acc = await self._pool.get_account(POOL_USER)
        except Exception:  # noqa: BLE001 — status hanya untuk klasifikasi
            return None
        if acc is None:
            return None
        return bool(getattr(acc, "active", True))

    async def pages(self, query: str, product: str, cursor: str) -> AsyncIterator[dict]:
        await self._setup()
        kv: dict[str, Any] = {"product": product}
        if cursor:
            kv["cursor"] = cursor
        try:
            async with aclosing(self._api.search_raw(query, limit=-1, kv=kv)) as gen:
                async for rep in gen:
                    try:
                        obj = rep.json()
                    except ValueError:
                        raise PlatformChanged("respons pencarian X bukan JSON") from None
                    yield obj
        except (NoAccountError, AbortReqError, XClIdError) as e:
            active = await self._account_active() if isinstance(e, NoAccountError) else None
            raise classify(e, active) from None


# ---- replay (test/fixture; tanpa jaringan, tanpa akun nyata) ----


class _FakeRep:
    def __init__(self, obj: dict):
        self._obj = obj

    def json(self) -> dict:
        return self._obj


class _FakeAcc:
    def __init__(self, active: bool):
        self.active = active


class _FakePool:
    def __init__(self, active: bool):
        self.active = active

    async def get_account(self, username: str):
        return _FakeAcc(self.active)


_REPLAY_ERRORS = {
    "rate_limit": lambda: NoAccountError("No account available for queue SearchTimeline"),
    "banned": lambda: NoAccountError("No account available for queue SearchTimeline"),
    "features": lambda: GqlFeaturesOutdatedError("Update GQL_FEATURES in api.py: (336) The following features cannot be null: x"),
    "xclid": lambda: XClIdParseError("Couldn't get KEY_BYTE indices"),
    "cloudflare": lambda: AbortReqError("Blocked by Cloudflare: 403"),
    "api_error": lambda: ApiError("API error: 200 - SearchTimeline - (0) x", ["(0) x"]),
    "crash": lambda: RuntimeError("galat tiruan"),
}


class _FakeAPI:
    def __init__(self, pages: list[dict], error: str, after: int, pool: _FakePool):
        self._pages, self._error, self._after = pages, error, after
        self.pool = pool
        self.calls: list[dict] = []

    async def search_raw(self, q: str, limit: int = -1, kv: dict | None = None):
        kv = dict(kv or {})
        self.calls.append({"q": q, **kv})
        start = 0
        cur = kv.get("cursor")
        if cur:
            from .mapping import next_cursor

            for i, p in enumerate(self._pages):
                if next_cursor(p) == cur:
                    start = i + 1
                    break
        for n, p in enumerate(self._pages[start:]):
            if self._error and n >= self._after:
                break
            yield _FakeRep(p)
        if self._error:
            raise _REPLAY_ERRORS[self._error]()


def fake_source(pages: list[dict], error: str = "", after: int = 0) -> tuple[TwscrapeSource, _FakeAPI]:
    if error and error not in _REPLAY_ERRORS:
        raise ValueError(f"galat replay tidak dikenal: {error}")
    pool = _FakePool(active=(error != "banned"))
    api = _FakeAPI(pages, error, after, pool)
    return TwscrapeSource({}, "", api=api, pool=pool), api


def replay_source_from_env() -> TwscrapeSource | None:
    """XWORKER_REPLAY=<berkas JSON {"pages":[…respons SearchTimeline…], "error":"", "after":0}> — hanya untuk test
    dan perekaman fixture. Runner opini tidak pernah mengisi variabel ini."""
    path = os.environ.get("XWORKER_REPLAY", "")
    if not path:
        return None
    with open(path, encoding="utf-8") as f:
        sc = json.load(f)
    pages = []
    for p in sc.get("pages", []):
        if isinstance(p, str):  # path relatif terhadap berkas skenario
            with open(os.path.join(os.path.dirname(os.path.abspath(path)), p), encoding="utf-8") as g:
                p = json.load(g)
        pages.append(p)
    src, _ = fake_source(pages, str(sc.get("error") or ""), int(sc.get("after") or 0))
    return src
