"""Pencarian melalui kontrol dan kartu video publik pada tampilan desktop TikTok."""
import asyncio
from contextlib import ExitStack, suppress
from datetime import datetime
import errno
import hashlib
import json
import os
from pathlib import Path
import re
from tempfile import TemporaryDirectory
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


class SearchCancelled(Exception):
    pass


async def challenge_visible(page):
    panel = page.locator('iframe[src*="captcha" i]:visible, iframe[title*="captcha" i]:visible, '
                         '[id*="captcha" i]:visible')
    heading = page.get_by_text(re.compile(r"^(verify to continue|verifikasi untuk melanjutkan)$", re.I))
    return bool(await panel.count() or await heading.and_(page.locator(":visible")).count())


class BrowserWindow:
    def __init__(self, session, window_id):
        self.session = session
        self.window_id = window_id

    @classmethod
    async def attach(cls, page):
        session = await page.context.new_cdp_session(page)
        window = await session.send("Browser.getWindowForTarget")
        return cls(session, window["windowId"])

    async def set_state(self, state):
        await self.session.send("Browser.setWindowBounds", {
            "windowId": self.window_id, "bounds": {"windowState": state},
        })


class ManualVerification:
    def __init__(self, emit, cancel, seconds=120, window=None):
        self.window = window
        self.emit = emit
        self.cancel = cancel
        self.remaining = seconds

    async def check(self, page):
        if await challenge_visible(page):
            clock = asyncio.get_running_loop().time
            start = clock()
            deadline = start + self.remaining
            if self.window:
                await self.window.set_state("normal")
            await page.bring_to_front()
            self.emit.log("info", f"{datetime.now().astimezone().isoformat(timespec='seconds')} Selesaikan verifikasi langsung di jendela TikTok yang terbuka.")
            while await challenge_visible(page):
                if self.cancel.is_set():
                    raise SearchCancelled()
                left = deadline - clock()
                if left <= 0:
                    raise L.WorkerError(L.EXIT_RATE, "Batas waktu verifikasi manual TikTok telah habis")
                await asyncio.sleep(min(0.5, left))
            if self.window:
                await self.window.set_state("minimized")
            self.remaining = max(0, deadline - clock())
            self.emit.log("info", "Panel verifikasi ditutup. Memeriksa kembali halaman TikTok.")
        await check_login(page)


async def check_login(page):
    if urlsplit(page.url).path.startswith("/login"):
        raise L.WorkerError(L.EXIT_EMPTY, "TikTok membuka halaman login di browser")
    dialog = page.get_by_role("dialog").filter(has_text=re.compile(r"log in|sign in|masuk", re.I))
    if await dialog.first.is_visible():
        raise L.WorkerError(L.EXIT_EMPTY, "TikTok meminta login melalui dialog browser")


def search_url_matches(url, query):
    parts = urlsplit(url)
    return (parts.scheme == "https" and parts.hostname == "www.tiktok.com"
            and parts.path.rstrip("/") in {"/search", "/search/video"}
            and parse_qs(parts.query).get("q") == [query])


async def open_search(page, query, emit, verification):
    current = urlsplit(page.url)
    if current.scheme != "https" or current.hostname != "www.tiktok.com":
        await page.goto(HOME, wait_until="domcontentloaded")
    await verification.check(page)
    box = page.locator(BOX).and_(page.locator(':not([readonly]):not([disabled])')).first
    if not await box.is_visible():
        trigger = page.locator('button[role="searchbox"]:visible, [data-e2e="nav-search"]:visible, button[aria-label*="Search" i]:visible, '
                               'button[aria-label*="Cari" i]:visible').or_(
            page.get_by_text(re.compile(r"^(Search|Cari)$", re.I), exact=True)).first
        try:
            await trigger.click(timeout=4500)
            emit.log("info", "Tombol Search terbuka di browser")
        except BrowserTimeout:
            await verification.check(page)
    try:
        await box.wait_for(timeout=4500)
    except BrowserTimeout:
        await verification.check(page)
        emit.log("info", "Kolom Search tidak tampil. Membuka halaman hasil Videos di browser.")
    else:
        await box.fill(query)
        await box.press("Enter")
        emit.log("info", "Kueri dikirim melalui kolom Search")
        try:
            await page.wait_for_url(lambda u: search_url_matches(u, query), timeout=8000)
        except BrowserTimeout:
            await verification.check(page)
        await verification.check(page)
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
                await verification.check(page)
    await page.goto(HOME + "search/video?" + urlencode({"q": query}), wait_until="domcontentloaded")
    await verification.check(page)
    if not search_url_matches(page.url, query):
        raise L.WorkerError(L.EXIT_EMPTY, "Browser diarahkan keluar dari halaman pencarian TikTok")


async def read_results(page, req, emit, cancel, verification):
    seen = set()
    idle = 0
    for _ in range(30 if req.deep else 12):
        if cancel.is_set():
            return True
        await verification.check(page)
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


def profile_directory(root, req, sess):
    # A replacement credential or different account must not inherit the prior identity.
    identity = json.dumps([req.account_label, sess.cookies], sort_keys=True).encode()
    return root / hashlib.sha256(identity).hexdigest()


async def open_profile(chromium, directory, sess, *, headless=False):
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    context = await chromium.launch_persistent_context(
        directory, headless=headless, timeout=25000, args=[] if headless else ["--start-minimized"],
    )
    try:
        stored = {cookie["name"] for cookie in await context.cookies(HOME)}
        missing = [{"name": k, "value": v, "domain": ".tiktok.com", "path": "/", "secure": True}
                   for k, v in sess.cookies.items() if k not in stored]
        if missing:
            await context.add_cookies(missing)
        return context
    except BaseException:
        await context.close()
        raise


def reserve_profile(directory, resources):
    if os.name != "nt":
        return directory
    import msvcrt

    directory.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    with ExitStack() as lock:
        handle = lock.enter_context(directory.with_suffix(".lock").open("a+b"))
        handle.seek(0)
        try:
            msvcrt.locking(handle.fileno(), msvcrt.LK_NBLCK, 1)
        except OSError as exc:
            if exc.errno not in {errno.EACCES, errno.EAGAIN, errno.EDEADLK}:
                raise
            # Another local Opini worker owns the persistent account directory.
            return Path(resources.enter_context(TemporaryDirectory(
                prefix="worker-", dir=directory.parent, ignore_cleanup_errors=True,
            )))
        resources.enter_context(lock.pop_all())
    return directory


class BrowserSession:
    def __init__(self, chromium, profiles, *, headless=False):
        self.chromium = chromium
        self.profiles = profiles
        self.headless = headless
        self.directory = None
        self.context = None
        self.page = None
        self.crashed = None
        self.resources = ExitStack()

    def context_closed(self, context):
        if self.context is context:
            self.context = self.page = self.directory = self.crashed = None

    def page_crashed(self, page):
        if self.page is page:
            self.crashed = page

    async def close(self):
        context = self.context
        try:
            if context is not None:
                self.context_closed(context)
                await context.close()
        finally:
            self.resources.close()

    async def page_for(self, req, sess):
        directory = profile_directory(self.profiles, req, sess)
        if self.crashed is not None:
            crashed = self.crashed
            self.page = self.crashed = None
            with suppress(Error):
                await crashed.close()
        if self.context is None or self.directory != directory:
            await self.close()
            profile = reserve_profile(directory, self.resources)
            try:
                self.context = await open_profile(self.chromium, profile, sess, headless=self.headless)
            except BaseException:
                self.resources.close()
                raise
            self.directory = directory
            self.context.on("close", self.context_closed)
        if self.page is None or self.page.is_closed():
            self.page = self.context.pages[0] if self.context.pages else await self.context.new_page()
            self.page.set_default_navigation_timeout(25000)
            self.page.set_default_timeout(5000)
            self.page.on("crash", self.page_crashed)
        return self.page

    async def search(self, req, sess, emit, cancel):
        window = None
        try:
            opening = asyncio.create_task(self.page_for(req, sess))
            try:
                page = await asyncio.shield(opening)
            except asyncio.CancelledError:
                # Finish attaching the browser so a canceled launch cannot orphan a profile process.
                await asyncio.gather(opening, return_exceptions=True)
                raise
            if not self.headless:
                window = await BrowserWindow.attach(page)
                await window.set_state("minimized")
            verification = ManualVerification(emit, cancel, window=window)
            await open_search(page, req.query, emit, verification)
            return await read_results(page, req, emit, cancel, verification)
        except SearchCancelled:
            return True
        except asyncio.CancelledError:
            if window is not None:
                with suppress(Error, TimeoutError):
                    await asyncio.wait_for(window.session.send("Page.stopLoading"), timeout=2)
            raise
        except BrowserTimeout:
            raise L.WorkerError(L.EXIT_EMPTY, "Tampilan pencarian TikTok tidak siap dalam batas waktu") from None
        except Error:
            raise L.WorkerError(L.EXIT_RETRY, "Browser TikTok gagal membuka atau membaca halaman pencarian") from None
        finally:
            if window is not None:
                with suppress(Error):
                    await window.set_state("minimized")
                    await window.session.detach()


async def run(req, sess, emit, cancel):
    os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
    data_dir = Path(os.environ.get("OPINI_DATA", r"E:\opini-data"))
    if req.tmp_dir and Path(req.tmp_dir).parent.name.lower() == "tmp":
        data_dir = Path(req.tmp_dir).resolve().parents[1]
    async with async_playwright() as pw:
        session = BrowserSession(pw.chromium, data_dir / "secrets" / "tiktok-browser-profiles")
        try:
            return await session.search(req, sess, emit, cancel)
        finally:
            await session.close()
