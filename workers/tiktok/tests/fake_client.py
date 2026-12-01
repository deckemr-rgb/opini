"""Klien TikTok tiruan untuk test (tanpa jaringan/login). Dimuat tiktok.py lewat env OPINI_TIKTOK_FAKE.

Respons diambil dari testdata/tiktok/raw/*.json (struktur respons TikTok web, dianonimkan; dibangun ulang
dengan tests/make_raw.py). Skenario dipilih env FAKE_TIKTOK_MODE.
"""
import asyncio
import json
import os

RAW = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "testdata", "tiktok", "raw")


def load(name):
    with open(os.path.join(RAW, name), encoding="utf-8") as f:
        return json.load(f)


class CaptchaException(Exception):
    """Nama kelas sama dengan TikTokApi.exceptions.CaptchaException."""


class FakeClient:
    def __init__(self, mode):
        self.mode = mode
        self.calls = []
        self.started = None

    async def start(self, sess, req):
        self.started = sess
        if self.mode == "nobrowser":
            raise RuntimeError("BrowserType.launch: Executable doesn't exist at E:/ms-playwright/chrome.exe")

    async def search_page(self, keyword, offset, search_id):
        self.calls.append(("search", keyword, offset, search_id))
        if self.mode == "slow":
            await asyncio.sleep(0.5)
            if offset == 0:
                return load("search_banjir_p1.json")
            return {"status_code": 0, "item_list": [], "has_more": 1, "cursor": offset + 12, "rid": "x"}
        if self.mode == "login":
            return load("err_login.json")
        if self.mode == "ratelimit":
            return load("err_ratelimit.json")
        if self.mode == "captcha":
            raise CaptchaException("captcha")
        if self.mode == "schema":
            return load("err_schema.json")
        if self.mode == "ratelimit_p2" and offset > 0:
            return load("err_ratelimit.json")
        return load("search_banjir_p1.json" if offset == 0 else "search_banjir_p2.json")

    async def hashtag_info(self, name):
        self.calls.append(("hashtag_info", name))
        if self.mode == "notfound":
            return load("challenge_notfound.json")
        return load("challenge_detail_banjir.json")

    async def hashtag_page(self, challenge_id, offset):
        self.calls.append(("hashtag", challenge_id, offset))
        return load("challenge_items_banjir_p1.json" if offset == 0 else "challenge_items_banjir_p2.json")

    async def close(self):
        pass


def make_client():
    return FakeClient(os.environ.get("FAKE_TIKTOK_MODE", "ok"))


def make_enricher():
    def enrich(url):
        return {"thumbnail": "https://p16-sign-sg.tiktokcdn.com/ytdlp/cover.jpeg",
                "audio": "https://v16-webapp-prime.tiktok.com/ytdlp/audio.m4a", "duration": 9}
    return enrich
