"""Klien sungguhan: TikTokApi 7.x (Playwright) untuk halaman pencarian/hashtag, yt-dlp untuk cover/audio.

Hanya diimpor oleh tiktok.py saat run nyata. Endpoint dan parameter mengikuti TikTokApi.api.search.Search
.search_type (obj_type "item") dan TikTokApi.api.hashtag.Hashtag.info/.videos, tetapi paging dikendalikan
worker agar setiap halaman bisa di-checkpoint.
"""
from __future__ import annotations

import logging
from urllib.parse import urlsplit
import os
from typing import Any, Optional

from tiktok_lib import Request, Session, WorkerError, empty_response_error

SEARCH_URL = "https://www.tiktok.com/api/search/item/full/"
CHALLENGE_DETAIL_URL = "https://www.tiktok.com/api/challenge/detail/"
CHALLENGE_ITEMS_URL = "https://www.tiktok.com/api/challenge/item_list/"
# Sama dengan TikTokApi Search.search_type.
WEB_SEARCH_CODE = ('{"tiktok":{"client_params_x":{"search_engine":{"ies_mt_user_live_video_card_use_libra":1,'
                   '"mt_search_general_user_live_card":1}},"search_server":{}}}')


async def describe_empty_response(response):
    """Keep only bounded categorical metadata. Never log cookie values or signed URLs."""
    from playwright.async_api import Error

    details = []
    headers = response.headers
    length = headers.get("content-length", "")
    if length.isascii() and length.isdigit() and len(length) < 12:
        details.append("Content-Length=" + length)
    mime = headers.get("content-type", "").split(";", 1)[0].strip().lower()
    details.append("tipe=" + (mime if mime in {"application/json", "text/html", "text/plain", "application/octet-stream"} else "lain" if mime else "absen"))
    if response.from_service_worker:
        details.append("service-worker")
    if response.request.redirected_from is not None:
        details.append("redirect-login" if urlsplit(response.url).path.startswith("/login") else "redirect")
    if any(headers.get(key) for key in ("x-vc-bdturing-parameters", "bdturing-verify")):
        details.append("header verifikasi platform")
    try:
        cookie = await response.request.header_value("cookie") or ""
        names = {part.partition("=")[0].strip() for part in cookie.split(";")}
        details.append("cookie sesi terkirim" if names & {"sessionid", "sessionid_ss"} else "cookie sesi absen")
    except Error:
        details.append("pengiriman cookie tidak terukur")
    try:
        # Chromium transfer accounting can include overhead. Compare the actual
        # decoded payload against fetch().text(); never serialize the payload.
        details.append(f"isi browser={len(await response.body())} byte")
    except Error:
        pass
    return ", ".join(details)


class RealClient:
    def __init__(self) -> None:
        self.api = None

    async def start(self, sess: Session, req: Request) -> None:
        from TikTokApi import TikTokApi  # impor berat (Playwright) hanya di run nyata

        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        self.api = TikTokApi(logging_level=logging.WARNING)
        await self.api.__aenter__()
        browser = os.environ.get("TIKTOK_BROWSER", "chromium")
        headless = os.environ.get("TIKTOK_HEADLESS", "1") != "0"
        cookies = {k: v for k, v in sess.cookies.items() if k != "msToken"}
        await self.api.create_sessions(
            num_sessions=1,
            headless=headless,
            ms_tokens=[sess.ms_token] if sess.ms_token else None,
            cookies=[cookies] if cookies else None,
            sleep_after=3,
            browser=browser,
            suppress_resource_load_types=["image", "media", "font", "stylesheet"],
            timeout=45000,
            enable_session_recovery=False,
        )

    async def _get(self, url: str, params: dict) -> Any:
        from TikTokApi.exceptions import EmptyResponseException

        # TikTokApi returns response.text() and discards the HTTP status.
        # Observe only the matching request; never persist URLs, bodies, or cookies.
        page = self.api.sessions[0].page
        matched = None

        def record(response):
            nonlocal matched
            request = response.request
            while request is not None:
                if request.method == "GET" and request.url.partition("?")[0] == url:
                    matched = response
                    break
                request = request.redirected_from

        page.on("response", record)
        try:
            return await self.api.make_request(url=url, params=params, retries=2)
        except EmptyResponseException:
            error = empty_response_error(matched.status if matched is not None else None)
            if matched is not None:
                raise WorkerError(error.code, f"{error.msg}. {await describe_empty_response(matched)}") from None
            raise error from None
        finally:
            page.remove_listener("response", record)

    async def search_page(self, keyword: str, offset: int, search_id: str) -> Any:
        params = {"keyword": keyword, "cursor": offset, "from_page": "search", "web_search_code": WEB_SEARCH_CODE}
        if search_id:
            params["search_id"] = search_id
        return await self._get(SEARCH_URL, params)

    async def hashtag_info(self, name: str) -> Any:
        return await self._get(CHALLENGE_DETAIL_URL, {"challengeName": name})

    async def hashtag_page(self, challenge_id: str, offset: int) -> Any:
        return await self._get(CHALLENGE_ITEMS_URL, {"challengeID": challenge_id, "count": 30, "cursor": offset})

    async def close(self) -> None:
        if self.api is not None:
            try:
                await self.api.__aexit__(None, None, None)
            except Exception:
                pass
            self.api = None


class _QuietLogger:
    def debug(self, msg): pass
    def info(self, msg): pass
    def warning(self, msg): pass
    def error(self, msg): pass


def ytdlp_enrich(url: str) -> Optional[dict]:
    """Ambil cover, URL audio, dan durasi lewat yt-dlp tanpa mengunduh (dipakai bila respons TikTok tidak
    memuat cover/URL video). Tanpa cookie: hanya video publik."""
    import yt_dlp

    opts = {"quiet": True, "no_warnings": True, "skip_download": True, "noprogress": True,
            "logger": _QuietLogger(), "socket_timeout": 20, "cachedir": False}
    with yt_dlp.YoutubeDL(opts) as ydl:
        info = ydl.extract_info(url, download=False)
    if not isinstance(info, dict):
        return None
    audio = ""
    fmts = [f for f in (info.get("formats") or []) if isinstance(f, dict) and f.get("url")]
    aud_only = [f for f in fmts if f.get("vcodec") == "none" and f.get("acodec") not in (None, "none")]
    if aud_only:
        audio = max(aud_only, key=lambda f: f.get("abr") or 0)["url"]
    return {"thumbnail": info.get("thumbnail") or "", "audio": audio, "duration": info.get("duration")}
