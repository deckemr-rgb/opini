"""Keep the local Chromium session alive across individual TikTok worker runs."""
import asyncio
from contextlib import suppress
import hmac
import json
import os
from pathlib import Path
from secrets import token_hex
import sys
import threading

sys.path.insert(0, str(Path(__file__).resolve().parent))

from playwright.async_api import async_playwright

import tiktok_browser as browser
import tiktok_lib as L


MAX_RESULT_LINE = 1024 * 1024
# The account store accepts 1 MiB before JSON escaping and request metadata.
MAX_REQUEST_LINE = 8 * 1024 * 1024


def proof(key, role, client_nonce, server_nonce):
    return hmac.digest(key.encode("ascii"), role + client_nonce + server_nonce, "sha256").hex().encode("ascii")


class Output:
    def __init__(self, writer):
        self.writer = writer

    def write(self, text):
        self.writer.write(text.encode("utf-8"))

    def flush(self):
        pass  # The running asyncio transport streams the buffered lines.


async def mark_disconnect(reader, cancel):
    try:
        await reader.read(1)
    except ConnectionError:
        pass
    finally:
        cancel.set()


async def start_server(session, key, *, restart=None):
    lock = asyncio.Lock()

    async def handle(reader, writer):
        disconnect = None
        try:
            async with asyncio.timeout(5):
                client_nonce = await reader.readexactly(33)
                if client_nonce[-1:] != b"\n":
                    return
                client_nonce = client_nonce[:-1]
                server_nonce = token_hex(16).encode("ascii")
                writer.write(server_nonce + b"\n" + proof(key, b"server", client_nonce, server_nonce) + b"\n")
                await writer.drain()
                if not hmac.compare_digest(await reader.readexactly(65),
                                           proof(key, b"client", client_nonce, server_nonce) + b"\n"):
                    return
                wire = (await reader.readline()).decode("utf-8")
            cancel = asyncio.Event()
            disconnect = asyncio.create_task(mark_disconnect(reader, cancel))
            emit = L.Emitter(Output(writer))
            try:
                req = L.parse_request(wire)
                try:
                    sess = L.parse_cookies(req.secret)
                except L.WorkerError:
                    emit.redact.add(L.secret_fragments(req.secret, None))
                    raise
                emit.redact.add(L.secret_fragments(req.secret, sess))
                req.secret = ""
                async with lock:
                    if cancel.is_set() or (restart is not None and restart.is_set()):
                        return
                    search = asyncio.create_task(session.search(req, sess, emit, cancel))
                    try:
                        finished, _ = await asyncio.wait((search, disconnect), return_when=asyncio.FIRST_COMPLETED)
                        if disconnect in finished:
                            return
                        truncated = search.result()
                    finally:
                        if not search.done():
                            search.cancel()
                        await asyncio.gather(search, return_exceptions=True)
                emit.done(truncated)
                code = L.EXIT_OK
            except L.WorkerError as exc:
                emit.log("error", exc.msg)
                code = exc.code
            except Exception:
                emit.log("error", "Sesi Chromium Opini gagal merespons. Pencarian dapat dicoba kembali.")
                code = L.EXIT_RETRY
            writer.write((json.dumps({"service_exit": code}) + "\n").encode("utf-8"))
            if code == L.EXIT_RETRY and restart is not None:
                restart.set()
            await asyncio.wait_for(writer.drain(), timeout=5)
        except (OSError, ValueError, TimeoutError, EOFError):
            pass  # Closed clients and invalid input never trigger a new search.
        finally:
            if disconnect is not None:
                disconnect.cancel()
                await asyncio.gather(disconnect, return_exceptions=True)
            writer.close()

    return await asyncio.start_server(handle, "127.0.0.1", 0, limit=MAX_REQUEST_LINE)


async def close_on_cancel(writer, cancel):
    while not cancel.is_set():
        await asyncio.sleep(0.1)
    writer.close()


async def run_client(port, key, wire, out, cancel):
    writer = watcher = None
    if cancel.is_set():
        return L.EXIT_OK
    try:
        reader, writer = await asyncio.wait_for(
            asyncio.open_connection("127.0.0.1", int(port), limit=MAX_RESULT_LINE), timeout=5,
        )
        watcher = asyncio.create_task(close_on_cancel(writer, cancel))
        async with asyncio.timeout(5):
            client_nonce = token_hex(16).encode("ascii")
            writer.write(client_nonce + b"\n")
            await writer.drain()
            nonce_line = await reader.readexactly(33)
            server_nonce = nonce_line[:-1]
            presented = await reader.readexactly(65)
            if nonce_line[-1:] != b"\n" or not hmac.compare_digest(
                presented, proof(key, b"server", client_nonce, server_nonce) + b"\n",
            ):
                raise ValueError("Sesi Chromium lokal belum terautentikasi")
            writer.write(proof(key, b"client", client_nonce, server_nonce) + b"\n")
            writer.write((wire.rstrip("\r\n") + "\n").encode("utf-8"))
            await writer.drain()
        async for line in reader:
            obj = json.loads(line)
            if "service_exit" in obj:
                return obj["service_exit"]
            out.write(line.decode("utf-8"))
            out.flush()
    except (OSError, ValueError, TimeoutError, EOFError):
        pass
    finally:
        if watcher is not None:
            watcher.cancel()
            with suppress(asyncio.CancelledError):
                await watcher
        if writer is not None:
            writer.close()
    if cancel.is_set():
        return L.EXIT_OK
    L.Emitter(out).log("error", "Sesi Chromium Opini terputus. Jalankan pencarian kembali.")
    return L.EXIT_RETRY


async def serve(profiles):
    os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", r"E:\opini-data\ms-playwright")
    key = sys.stdin.readline().strip()
    if len(key) != 64:
        raise ValueError("Kunci sesi Chromium Opini tidak sah")
    stop = asyncio.Event()
    loop = asyncio.get_running_loop()

    def watch_owner():
        try:
            os.read(sys.stdin.fileno(), 1)
        finally:
            with suppress(RuntimeError):
                loop.call_soon_threadsafe(stop.set)

    # The worker owns stdin. An unbuffered daemon read lets the service also exit on a driver failure.
    threading.Thread(target=watch_owner, daemon=True).start()
    async with async_playwright() as pw:
        session = browser.BrowserSession(pw.chromium, profiles)
        try:
            async with await start_server(session, key, restart=stop) as server:
                print(server.sockets[0].getsockname()[1], flush=True)
                await stop.wait()
        finally:
            await session.close()


if __name__ == "__main__":
    asyncio.run(serve(Path(sys.argv[1])))
