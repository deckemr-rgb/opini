"""Alur utama worker X: Request → halaman SearchTimeline → item JSONL → done / kode exit."""

from __future__ import annotations

import asyncio
import contextlib
import math
import os
import shutil
import sys
import tempfile
import threading
import traceback

from .contract import (
    EXIT_OK,
    EXIT_RETRY,
    AccountBlocked,
    Emitter,
    PlatformChanged,
    Request,
    StdinWatcher,
    WorkerError,
    parse_request,
)
from .mapping import (
    build_query,
    in_range,
    is_search_response,
    next_cursor,
    parse_page,
    product_for,
    timeline_tweet_entries,
    tweet_to_item,
)
from .source import PageSource, TwscrapeSource, replay_source_from_env

PAGE_SIZE = 20  # SearchTimeline mengembalikan ±20 tweet per halaman


def max_pages(req: Request) -> int:
    """Batas halaman per run: cukup untuk limit (+ruang untuk halaman yang tersaring rentang tanggal)."""
    base = max(3, math.ceil(req.limit / PAGE_SIZE) * 2)
    return min(base * (3 if req.deep else 1), 500)


async def collect(req: Request, em: Emitter, src: PageSource) -> bool:
    """Mengirim item sampai limit/halaman habis. Mengembalikan truncated."""
    query = build_query(req.query, req.since, req.until)
    product = product_for(req.sort_mode)
    seen: set = set()
    pages = 0
    cap = max_pages(req)
    async for obj in src.pages(query, product, req.cursor):
        if not is_search_response(obj):
            raise PlatformChanged("skema respons pencarian X berubah (search_timeline tidak ada)")
        tweets = parse_page(obj, seen)
        if timeline_tweet_entries(obj) > 0 and not tweets:
            raise PlatformChanged("skema tweet X berubah: entri ada tetapi tidak ada yang bisa diurai")
        partial = False
        for i, t in enumerate(tweets):
            if not in_range(t, req.since, req.until):
                continue
            em.item(tweet_to_item(t))
            if em.count >= req.limit:
                partial = i < len(tweets) - 1
                break
        cur = next_cursor(obj)
        pages += 1
        if partial:
            # Limit tercapai di tengah halaman: cursor Bottom halaman ini akan melompati sisa tweet-nya, jadi
            # checkpoint terakhir tetap cursor halaman sebelumnya (lanjutan mengulang halaman ini; duplikat
            # tersaring native_id).
            return True
        em.checkpoint(cur)
        if em.count >= req.limit:
            return True
        if not cur:
            return False
        if pages >= cap:
            em.log("info", f"batas {cap} halaman tercapai")
            return True
    return False


async def run(req: Request, em: Emitter, cancelled: threading.Event, src: PageSource) -> int:
    if cancelled.is_set():
        em.done(True)
        return EXIT_OK
    task = asyncio.create_task(collect(req, em, src))

    async def watch() -> None:
        while not cancelled.is_set():
            await asyncio.sleep(0.2)

    watcher = asyncio.create_task(watch())
    done, _ = await asyncio.wait({task, watcher}, return_when=asyncio.FIRST_COMPLETED)
    if task in done:
        watcher.cancel()
        truncated = task.result()  # galat diteruskan ke pemanggil
        em.done(truncated)
        return EXIT_OK
    # Dibatalkan runner (cancel/EOF stdin): berhenti, checkpoint terakhir sudah terkirim per halaman.
    task.cancel()
    with contextlib.suppress(asyncio.CancelledError, Exception):
        await task
    em.log("info", "dibatalkan runner")
    em.done(True)
    return EXIT_OK


def _prepare_tmp(req: Request) -> tuple[str, bool]:
    """Mengembalikan (folder, dibuat_sendiri). Folder buatan sendiri dihapus worker di akhir karena berisi SQLite
    twscrape dengan cookie sesi; tmp_dir dari runner dihapus runner."""
    if req.tmp_dir:
        os.makedirs(req.tmp_dir, exist_ok=True)
        return req.tmp_dir, False
    return tempfile.mkdtemp(prefix="opini-x-"), True


def make_source(req: Request, tmp: str) -> PageSource:
    rep = replay_source_from_env()
    if rep is not None:
        return rep
    from .cookies import parse_secret

    if req.account is None:
        raise AccountBlocked("kanal X butuh akun dari pool (`opini account add --platform x`)")
    return TwscrapeSource(parse_secret(req.account.secret), tmp)


def main() -> int:
    em = Emitter()
    try:
        line = sys.stdin.buffer.readline()
        req = parse_request(line)
    except WorkerError as e:
        em.log("error", e.msg)
        return e.code
    watcher = StdinWatcher(sys.stdin.buffer)
    watcher.start()
    own_tmp = ""
    try:
        tmp, own = _prepare_tmp(req)
        own_tmp = tmp if own else ""
        src = make_source(req, tmp)
        return asyncio.run(run(req, em, watcher.cancelled, src))
    except WorkerError as e:
        em.log("error", e.msg)
        return e.code
    except Exception as e:  # noqa: BLE001 — galat tak dikenal: boleh diulang runner
        traceback.print_exc(file=sys.stderr)
        em.log("error", f"galat tak terduga di worker X: {type(e).__name__}")
        return EXIT_RETRY
    finally:
        if own_tmp:
            shutil.rmtree(own_tmp, ignore_errors=True)
