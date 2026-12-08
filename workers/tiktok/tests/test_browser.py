import asyncio
import io
import json
import os
from pathlib import Path
import sys
import threading

from playwright.async_api import Error
from playwright.async_api import async_playwright

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import tiktok_browser as ui
import tiktok_lib as L


def test_chromium_search_control_submit_videos_and_gate():
    async def check():
        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        async with async_playwright() as pw:
            browser = await pw.chromium.launch()
            page = await browser.new_page()
            paths = []

            async def serve(route):
                path = route.request.url.removeprefix(ui.HOME)
                paths.append(path)
                if not path:
                    html = """<button role="searchbox" aria-label="Search" onclick="this.hidden=true;document.querySelector('input').hidden=false">Search</button>
                    <form action="/search"><input hidden type="search" name="q"></form>"""
                elif path.startswith("search?"):
                    html = '<a href="/search/video?q=kuliner">Videos</a>'
                else:
                    html = '<aside><a href="/@lain/video/999">rekomendasi</a></aside><main><article><a href="/@contoh/video/12345">Resep soto</a></article></main>'
                await route.fulfill(content_type="text/html", body=html)

            await page.route("**/*", serve)
            buf = io.StringIO()
            emit = L.Emitter(buf)
            cancel = threading.Event()
            verification = ui.ManualVerification(emit, cancel)
            await ui.open_search(page, "kuliner", emit, verification)
            req = L.Request(query="kuliner", limit=1)
            await page.evaluate("""() => { const el = document.createElement("div"); el.textContent = "Verifikasi untuk melanjutkan";
                document.body.append(el); setTimeout(() => el.remove(), 900) }""")
            await ui.read_results(page, req, emit, cancel, verification)
            assert verification.remaining < 120
            assert paths == ["", "search?q=kuliner", "search/video?q=kuliner"]
            it, = [row for line in buf.getvalue().splitlines() if (row := json.loads(line))["type"] == "item"]
            assert (it["native_id"], it["text"], it["collector"]) == ("12345", "Resep soto", "tiktok:browser")
            await page.set_content("<div id='captcha'>Verify to continue</div>")
            try:
                await ui.ManualVerification(emit, cancel, seconds=0).check(page)
            except L.WorkerError as err:
                assert err.code == L.EXIT_RATE
            else:
                raise AssertionError("captcha ignored")
            await browser.close()
    asyncio.run(check())


def test_reopen_profile_preserves_only_matching_account_state(tmp_path):
    async def check():
        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        req = L.Request(query="kuliner", account_label="a")
        sess = L.parse_cookies("sessionid=fixture-one")
        directory = ui.profile_directory(tmp_path, req, sess)
        async with async_playwright() as pw:
            for expected in (None, "tersimpan"):
                ctx = await ui.open_profile(pw.chromium, directory, sess, headless=True)
                try:
                    page = ctx.pages[0]
                    await page.route("**/*", lambda route: route.fulfill(body="<html></html>", content_type="text/html"))
                    await page.goto(ui.HOME)
                    assert await page.evaluate("localStorage.getItem('preferensi')") == expected
                    assert any(c["name"] == "sessionid" for c in await ctx.cookies(ui.HOME))
                    await page.evaluate("localStorage.setItem('preferensi','tersimpan')")
                finally:
                    await ctx.close()
            assert ui.profile_directory(tmp_path, req, L.parse_cookies("sessionid=fixture-two")) != directory
            req.account_label = "b"
            assert ui.profile_directory(tmp_path, req, sess) != directory
    asyncio.run(check())


def test_browser_session_reuses_tab_for_same_account(tmp_path):
    async def check():
        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        async with async_playwright() as pw:
            session = ui.BrowserSession(pw.chromium, tmp_path, headless=True)
            request = L.Request(query="kuliner", account_label="a")
            cookies = L.parse_cookies("sessionid=fixture-one")
            try:
                first = await session.page_for(request, cookies)
                await first.route("**/*", lambda route: route.fulfill(
                    body="<input type='search'>", content_type="text/html"))
                await first.goto(ui.HOME + "search/video?q=kuliner")
                await first.evaluate("sessionStorage.setItem('fixture', 'tab pertama')")

                request.query = "transportasi"
                second = await session.page_for(request, cookies)
                assert second is first
                assert await second.evaluate("sessionStorage.getItem('fixture')") == "tab pertama"

                request.account_label = "b"
                other = await session.page_for(request, L.parse_cookies("sessionid=fixture-two"))
                assert first.is_closed()
                assert next(c["value"] for c in await other.context.cookies(ui.HOME)
                            if c["name"] == "sessionid") == "fixture-two"

                await other.close()
                replacement = await session.page_for(request, L.parse_cookies("sessionid=fixture-two"))
                assert replacement is not other and not replacement.is_closed()
            finally:
                await session.close()
    asyncio.run(check())


def test_browser_service_authenticates_and_keeps_session_across_worker_calls(tmp_path):
    from tiktok_browser_service import start_server
    from tiktok_browser_service import run_client

    async def check():
        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        async with async_playwright() as pw:
            session = ui.BrowserSession(pw.chromium, tmp_path, headless=True)
            request = L.Request(query="pertama", account_label="uji")
            cookies = L.parse_cookies("sessionid=fixture-one")
            page = await session.page_for(request, cookies)
            await page.route("**/*", lambda route: route.fulfill(
                body='<main><article><a href="/@contoh/video/12345">Hasil</a></article></main>',
                content_type="text/html"))
            server = await start_server(session, "token-uji")
            port = server.sockets[0].getsockname()[1]

            async def search(query, token):
                wire = json.dumps({"type": "request", "query": query, "limit": 1,
                                   "account": {"label": "uji", "secret": "sessionid=fixture-one"}})
                out = io.StringIO()
                code = await run_client(port, token, wire, out, threading.Event())
                return code, [json.loads(line) for line in out.getvalue().splitlines()]

            try:
                code, _ = await search("diblokir", "salah")
                assert code != L.EXIT_OK and page.url == "about:blank"

                first, events = await search("pertama", "token-uji")
                assert first == L.EXIT_OK
                assert events[-1]["type"] == "done" and events[-1]["count"] == 1
                await page.evaluate("sessionStorage.setItem('fixture', 'tersimpan')")

                second, events = await search("berikutnya", "token-uji")
                assert second == L.EXIT_OK and events[-1]["count"] == 1
                assert page.url.endswith("search/video?q=berikutnya")
                assert await page.evaluate("sessionStorage.getItem('fixture')") == "tersimpan"
            finally:
                server.close()
                await server.wait_closed()
                await session.close()
    asyncio.run(check())


def test_browser_session_replaces_crashed_tab(tmp_path):
    async def check():
        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        async with async_playwright() as pw:
            session = ui.BrowserSession(pw.chromium, tmp_path, headless=True)
            try:
                req = L.Request(query="pertama", account_label="uji")
                cookies = L.parse_cookies("sessionid=fixture-one")
                page = await session.page_for(req, cookies)
                cdp = await page.context.new_cdp_session(page)
                async with page.expect_event("crash", timeout=5000):
                    try:
                        await asyncio.wait_for(cdp.send("Page.crash"), 1)
                    except (TimeoutError, Error):
                        pass
                next_page = await session.page_for(req, cookies)
                assert next_page is not page
                assert await next_page.evaluate("1 + 1") == 2
            finally:
                await session.close()
    asyncio.run(check())


def test_disconnected_worker_releases_browser_for_next_search():
    from tiktok_browser_service import run_client, start_server

    async def check():
        entered = asyncio.Event()
        exited = asyncio.Event()
        finish_first = asyncio.Event()

        class WaitingSearch:
            async def search(self, req, _sess, _emit, _cancel):
                if req.query == "pertama":
                    entered.set()
                    try:
                        await finish_first.wait()
                    finally:
                        exited.set()
                return False

        server = await start_server(WaitingSearch(), "token-uji")
        port = server.sockets[0].getsockname()[1]

        def search(query, cancel):
            wire = json.dumps({"type": "request", "query": query,
                               "account": {"secret": "sessionid=fixture-one"}})
            return run_client(port, "token-uji", wire, io.StringIO(), cancel)

        first_cancel = threading.Event()
        async with server:
            first = asyncio.create_task(search("pertama", first_cancel))
            try:
                await asyncio.wait_for(entered.wait(), 2)
                first_cancel.set()
                assert await asyncio.wait_for(first, 2) == L.EXIT_OK
                assert await asyncio.wait_for(search("kedua", threading.Event()), 2) == L.EXIT_OK
                assert exited.is_set()
            finally:
                first_cancel.set()
                finish_first.set()
                await asyncio.gather(first, return_exceptions=True)
    asyncio.run(check())


def test_two_browser_owners_do_not_share_a_locked_profile(tmp_path):
    if sys.platform != "win32":
        return

    async def check():
        os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
        async with async_playwright() as pw:
            primary = ui.BrowserSession(pw.chromium, tmp_path)
            secondary = ui.BrowserSession(pw.chromium, tmp_path)
            req = L.Request(query="pertama", account_label="uji")
            cookies = L.parse_cookies("sessionid=fixture-one")
            try:
                primary_page = await primary.page_for(req, cookies)
                secondary_page = await secondary.page_for(req, cookies)
                assert not primary_page.is_closed()
                assert await secondary.page_for(req, cookies) is secondary_page
            finally:
                await secondary.close()
                await primary.close()
    asyncio.run(check())


def test_broken_browser_service_is_retryable():
    from tiktok_browser_service import run_client, start_server

    async def check():
        restart = asyncio.Event()

        class BrokenBrowser:
            async def search(self, *_args):
                raise L.WorkerError(L.EXIT_RETRY, "Browser tidak tersedia")

        server = await start_server(BrokenBrowser(), "token-uji", restart=restart)
        port = server.sockets[0].getsockname()[1]
        out = io.StringIO()
        wire = json.dumps({"type": "request", "query": "uji",
                           "account": {"secret": "sessionid=fixture-one"}})
        async with server:
            assert await run_client(port, "token-uji", wire, out, threading.Event()) == L.EXIT_RETRY
            assert restart.is_set()
        assert await run_client(port, "token-uji", wire, out, threading.Event()) == L.EXIT_RETRY

    asyncio.run(check())


def test_browser_service_accepts_json_escaping_in_large_valid_cookie_export():
    from tiktok_browser_service import run_client, start_server

    async def check():
        class EmptyResults:
            async def search(self, _req, cookies, _emit, _cancel):
                assert cookies.cookies["sessionid"] == "fixture-one"
                return False

        server = await start_server(EmptyResults(), "token-uji")
        port = server.sockets[0].getsockname()[1]
        raw = "sessionid=fixture-one" + "\n" * 600_000
        wire = json.dumps({"type": "request", "query": "uji", "account": {"secret": raw}})
        assert len(raw) < 1024 * 1024 < len(wire)
        out = io.StringIO()
        async with server:
            assert await run_client(port, "token-uji", wire, out, threading.Event()) == L.EXIT_OK
        assert json.loads(out.getvalue()) == {"type": "done", "count": 0, "truncated": False}

    asyncio.run(check())
