"""Worker kanal TikTok (collector `tiktokapi`), kontrak JSONL v1 — lihat docs/KONTRAK-WORKER.md.

Dijalankan runner: python -I -X utf8 -u workers/tiktok/tiktok.py
  stdin  : baris 1 Request JSON (account.secret = cookie sesi TikTok), lalu {"type":"cancel"} / EOF
  stdout : item/checkpoint/log/done (JSONL)
  stderr : log bebas (sudah diredaksi dari nilai cookie)
  exit   : 0 selesai, 10 rate limit/captcha, 11 sesi ditolak, 12 skema/penandatangan berubah, 13 input buruk

Untuk test tanpa jaringan: env OPINI_TIKTOK_FAKE=<berkas .py> yang mendefinisikan make_client() (dan opsional
make_enricher()). Runner membuang semua env OPINI_*, jadi jalur ini tidak bisa aktif di produksi.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import asyncio  # noqa: E402
import importlib.util  # noqa: E402
import threading  # noqa: E402
import traceback  # noqa: E402

import tiktok_lib as L  # noqa: E402


def _load_fake(path: str):
    spec = importlib.util.spec_from_file_location("opini_tiktok_fake", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def _watch_stdin(stream, cancel: threading.Event, emit: L.Emitter) -> None:
    try:
        for raw in stream:
            line = raw.decode("utf-8", "replace").strip() if isinstance(raw, bytes) else raw.strip()
            if not line:
                continue
            if '"cancel"' in line:
                emit.log("info", "cancel diterima, berhenti")
                break
    except Exception:
        pass
    cancel.set()  # cancel atau EOF stdin


def main() -> int:
    redact = L.Redactor()
    sys.stderr = L.RedactingStream(sys.stderr, redact)
    emit = L.Emitter(sys.stdout, redact)
    stdin = sys.stdin.buffer
    first = stdin.readline().decode("utf-8", "replace")
    try:
        req = L.parse_request(first)
    except L.WorkerError as e:
        emit.log("error", e.msg)
        return e.code

    fake = os.environ.get("OPINI_TIKTOK_FAKE", "")
    try:
        sess = L.parse_cookies(req.secret)
    except L.WorkerError as e:
        redact.add(L.secret_fragments(req.secret, None))
        emit.log("error", e.msg)
        return e.code
    redact.add(L.secret_fragments(req.secret, sess))
    req.secret = ""  # tidak dibawa lebih jauh

    cancel = threading.Event()
    threading.Thread(target=_watch_stdin, args=(stdin, cancel, emit), daemon=True).start()

    use_browser = not fake and os.environ.get("OPINI_TIKTOK_MODE", "browser") != "api" and not req.cursor
    if use_browser and (port := os.environ.get("OPINI_TIKTOK_SESSION_PORT")):
        from tiktok_browser_service import run_client

        return asyncio.run(run_client(port, os.environ["OPINI_TIKTOK_SESSION_KEY"], first, sys.stdout, cancel))

    async def go() -> bool:
        if use_browser:
            from tiktok_browser import run
            return await run(req, sess, emit, cancel)
        if fake:
            mod = _load_fake(fake)
            client = mod.make_client()
            enrich = getattr(mod, "make_enricher", lambda: None)()
            pause = (0.0, 0.0)
        else:
            from tiktok_client import RealClient, ytdlp_enrich

            client, enrich, pause = RealClient(), ytdlp_enrich, (1.5, 3.5)

        runner = L.Runner(req=req, client=client, emit=emit, cancel=cancel, enrich=enrich, pause=pause)

        try:
            await client.start(sess, req)
            return await runner.run()
        finally:
            await client.close()

    try:
        truncated = asyncio.run(go())
    except BaseException as e:  # noqa: BLE001 — semua galat dipetakan ke kode exit kontrak
        if isinstance(e, KeyboardInterrupt):
            emit.done(True)
            return L.EXIT_OK
        we = L.classify_exception(e)
        if we.code == L.EXIT_OK:
            emit.done(False)
            return L.EXIT_OK
        if not isinstance(e, L.WorkerError):
            traceback.print_exception(type(e), e, None, file=sys.stderr)  # tanpa frame lokal
        emit.log("error", we.msg)
        return we.code
    emit.done(truncated or cancel.is_set() and emit.count < req.limit)
    return L.EXIT_OK


if __name__ == "__main__":
    try:
        code = main()
    except BaseException:  # noqa: BLE001
        traceback.print_exc(file=sys.stderr)
        code = 1
    try:
        sys.stdout.flush()
        sys.stderr.flush()
    finally:
        # os._exit: thread pengawas stdin (daemon) masih memblokir readline; finalisasi interpreter normal
        # bisa crash ("could not acquire lock for stdin"). Semua keluaran sudah di-flush.
        os._exit(code)
