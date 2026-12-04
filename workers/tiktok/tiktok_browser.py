"""Pencarian melalui kontrol dan kartu video publik pada tampilan desktop TikTok."""
import asyncio
from datetime import datetime
import os
import re
from urllib.parse import parse_qs, urlencode, urlsplit

from playwright.async_api import Error, TimeoutError as BrowserTimeout, async_playwright

import tiktok_lib as L

HOME = "https://www.tiktok.com/"
BOX = ('input[data-e2e*="search" i]:visible, input[placeholder*="search" i]:visible, '
       'input[placeholder*="cari" i]:visible, input[type="search"]:visible, [contenteditable="true"][role="searchbox"]:visible')
# Only read links in the results pane; recommendation rails may also contain videos.
LINK = (':is([data-e2e*="search-card"], [data-e2e*="search_top-item"], '
        '[data-e2e*="search_video-item"], main article, [role="tabpanel"]) a[href*="/video/"]:visible')
VIDEO = re.compile(r"^/@([\w.]+)/video/([0-9]+)/?$", re.ASCII)


async def check_gate(page):
    if urlsplit(page.url).path.startswith("/login"):
        raise L.WorkerError(L.EXIT_EMPTY, "TikTok membuka halaman login di browser")
    gate = page.locator('iframe[src*="captcha" i]:visible, [id*="captcha" i]:visible')
    verify = page.get_by_text(re.compile(r"^(verify to continue|verifikasi untuk melanjutkan)$", re.I))
    if await gate.count() or await verify.first.is_visible():
        raise L.WorkerError(L.EXIT_RATE, "TikTok meminta verifikasi di browser")
    dialog = page.get_by_role("dialog").filter(has_text=re.compile(r"log in|sign in|masuk", re.I))
    if await dialog.first.is_visible():
        raise L.WorkerError(L.EXIT_EMPTY, "TikTok meminta login melalui dialog browser")


def search_url_matches(url, query):
    parts = urlsplit(url)
    return (parts.scheme == "https" and parts.hostname == "www.tiktok.com"
            and parts.path.rstrip("/") in {"/search", "/search/video"}
            and parse_qs(parts.query).get("q") == [query])


async def open_search(page, query, emit):
    await page.goto(HOME, wait_until="domcontentloaded")
    await check_gate(page)
    box = page.locator(BOX).and_(page.locator(':not([readonly]):not([disabled])')).first
    if not await box.is_visible():
        trigger = page.locator('button[role="searchbox"]:visible, [data-e2e="nav-search"]:visible, button[aria-label*="Search" i]:visible, '
                               'button[aria-label*="Cari" i]:visible').or_(
            page.get_by_text(re.compile(r"^(Search|Cari)$", re.I), exact=True)).first
        try:
            await trigger.click(timeout=4500)
            emit.log("info", "Tombol Search terbuka di browser")
        except BrowserTimeout:
            await check_gate(page)
    try:
        await box.wait_for(timeout=4500)
    except BrowserTimeout:
        await check_gate(page)
        emit.log("info", "Kolom Search tidak tampil. Membuka halaman hasil Videos di browser.")
    else:
        await box.fill(query)
        await box.press("Enter")
        emit.log("info", "Kueri dikirim melalui kolom Search")
        try:
            await page.wait_for_url(lambda u: search_url_matches(u, query), timeout=8000)
        except BrowserTimeout:
            await check_gate(page)
        await check_gate(page)
        if search_url_matches(page.url, query):
            if urlsplit(page.url).path.rstrip("/") == "/search/video":
                return
            tab = page.get_by_text(re.compile(r"^(Videos|Video)$", re.I), exact=True).first
            try:
                await tab.click(timeout=4000)
                await page.wait_for_url(lambda u: search_url_matches(u, query) and
                                        urlsplit(u).path.rstrip("/") == "/search/video", timeout=4000)
                return
            except BrowserTimeout:
                await check_gate(page)
    await page.goto(HOME + "search/video?" + urlencode({"q": query}), wait_until="domcontentloaded")
    await check_gate(page)
    if not search_url_matches(page.url, query):
        raise L.WorkerError(L.EXIT_EMPTY, "Browser diarahkan keluar dari halaman pencarian TikTok")


async def read_results(page, req, emit, cancel):
    seen = set()
    idle = 0
    for _ in range(30 if req.deep else 12):
        if cancel.is_set():
            return True
        await check_gate(page)
        if not search_url_matches(page.url, req.query):
            raise L.WorkerError(L.EXIT_EMPTY, "Browser meninggalkan halaman pencarian")
        cards = await page.locator(LINK).evaluate_all("""links => links.map(a => {
            const c = a.closest('[data-e2e="search_top-item"],[data-e2e="search-card-container"],article') || a;
            const desc = c.querySelector('[data-e2e="search-card-desc"],[data-e2e="video-desc"]');
            return {url:a.href, desc:(desc?.innerText || a.querySelector('img')?.alt || a.innerText || '').slice(0,12000),
                    date:c.querySelector('time[datetime]')?.dateTime};
        })""")
        before = len(seen)
        for card in cards:
            u = urlsplit(card["url"])
            m = VIDEO.fullmatch(u.path)
            if u.scheme != "https" or u.hostname != "www.tiktok.com" or not m or m[2] in seen:
                continue
            seen.add(m[2])
            data = {"id": m[2], "author": {"uniqueId": m[1]}, "desc": card["desc"]}
            item = L.map_video(data)
            if card.get("date") and re.search(r"(Z|[+-]\d\d:\d\d)$", card["date"]):
                try:
                    date = datetime.fromisoformat(card["date"].replace("Z", "+00:00"))
                    item.update(created_at=date.isoformat(), created_at_precision="exact")
                except ValueError:
                    pass
            if L.in_range(item, req.since, req.until):
                item["collector"] = "tiktok:browser"
                emit.item(item)
                if emit.count >= req.limit:
                    return True
        idle = idle + 1 if before == len(seen) else 0
        if not seen:
            no_results = page.get_by_text(re.compile(r"^(No results found|Tidak ada hasil ditemukan|Tidak ada hasil)$", re.I))
            if await no_results.first.is_visible():
                return False
        if idle >= (3 if seen else 8):
            if not seen:
                raise L.WorkerError(L.EXIT_EMPTY, "Halaman Videos terbuka tetapi tidak menampilkan kartu video atau pesan hasil kosong")
            return True
        await page.mouse.wheel(0, 800)
        await asyncio.sleep(1)
    return True


async def run(req, sess, emit, cancel):
    os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
    async with async_playwright() as pw:
        browser = await pw.chromium.launch(headless=False)
        try:
            context = await browser.new_context()
            await context.add_cookies([{"name": k, "value": v, "domain": ".tiktok.com", "path": "/", "secure": True}
                                       for k, v in sess.cookies.items()])
            page = await context.new_page()
            page.set_default_navigation_timeout(25000)
            page.set_default_timeout(5000)
            await open_search(page, req.query, emit)
            return await read_results(page, req, emit, cancel)
        except BrowserTimeout:
            raise L.WorkerError(L.EXIT_EMPTY, "Tampilan pencarian TikTok tidak siap dalam batas waktu") from None
        except Error:
            raise L.WorkerError(L.EXIT_EMPTY, "Browser TikTok gagal membuka atau membaca halaman pencarian") from None
        finally:
            await browser.close()
