import asyncio
import io
import json
import os
from pathlib import Path
import sys
import threading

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
            await ui.open_search(page, "kuliner", emit)
            req = L.Request(query="kuliner", limit=1)
            await ui.read_results(page, req, emit, threading.Event())
            assert paths == ["", "search?q=kuliner", "search/video?q=kuliner"]
            it, = [row for line in buf.getvalue().splitlines() if (row := json.loads(line))["type"] == "item"]
            assert (it["native_id"], it["text"], it["collector"]) == ("12345", "Resep soto", "tiktok:browser")
            await page.set_content("<div id='captcha'>Verify to continue</div>")
            try:
                await ui.check_gate(page)
            except L.WorkerError as err:
                assert err.code == L.EXIT_RATE
            else:
                raise AssertionError("captcha ignored")
            await browser.close()
    asyncio.run(check())
