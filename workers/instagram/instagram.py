"""Worker eksternal Instagram (collector ``instagrapi``), kontrak JSONL v1 — docs/KONTRAK-WORKER.md.

Dijalankan runner Go: ``python -I -X utf8 -u workers/instagram/instagram.py``.
stdin  : baris 1 = Request JSON (sesi akun di ``account.secret``), baris berikut = {"type":"cancel"}.
stdout : JSONL item/checkpoint/log/done (hanya JSONL).
stderr : log bebas (tanpa rahasia).
exit   : 0 selesai, 10 rate limit, 11 akun/sesi, 12 platform berubah, 13 input buruk, 1 galat sementara.

Mode uji (hanya test; runner membuang semua env OPINI_*, jadi tidak bisa aktif di produksi):
``OPINI_IG_FAKE=<berkas skenario JSON>`` memakai klien tiruan igfake.FakeClient tanpa jaringan.
"""

from __future__ import annotations

import json
import logging
import os
import sys
import threading

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import igworker as W  # noqa: E402

_out_lock = threading.Lock()


def emit(obj: dict) -> None:
    line = json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
    with _out_lock:
        sys.stdout.write(line + "\n")
        sys.stdout.flush()


def log(level: str, msg: str) -> None:
    emit({"type": "log", "level": level, "msg": msg})


def _quiet_libraries() -> None:
    # instagrapi/requests/urllib3 bisa me-log header & URL ber-token pada DEBUG/INFO: bungkam ke stderr WARNING+.
    logging.basicConfig(stream=sys.stderr, level=logging.WARNING, format="%(levelname)s %(name)s: %(message)s")
    for name in ("instagrapi", "public_request", "private_request", "urllib3", "requests"):
        logging.getLogger(name).setLevel(logging.ERROR)


def _stdin_watch(cancel: threading.Event) -> None:
    try:
        for line in sys.stdin:
            line = line.strip()
            if not line:
                continue
            try:
                if json.loads(line).get("type") == "cancel":
                    break
            except (ValueError, AttributeError):
                continue
    except (OSError, ValueError):
        pass
    cancel.set()  # cancel ATAU EOF stdin → berhenti


def make_client(req: W.Request):
    """instagrapi.Client yang sudah memuat sesi akun. Tidak ada login kata sandi."""
    fake = os.environ.get("OPINI_IG_FAKE")
    if fake:
        import igfake

        W.PAGE_DELAY = (0.0, 0.0)
        return igfake.FakeClient.from_file(fake, req)

    from instagrapi import Client

    sess = W.parse_secret(req.secret)
    cl = Client(logger=logging.getLogger("instagrapi"))
    cl.delay_range = [1, 3]
    cl.request_timeout = 30
    if sess.settings is not None:
        cl.set_settings(sess.settings)
    else:
        cl.login_by_sessionid(sess.sessionid)
        for k in ("csrftoken", "mid", "ig_did", "rur"):
            if sess.cookies.get(k):
                cl.private.cookies.set(k, sess.cookies[k])
    return cl


def main() -> int:
    _quiet_libraries()
    first = sys.stdin.readline()
    try:
        try:
            raw = json.loads(first)
        except ValueError as exc:
            raise W.WorkerExit(W.EXIT_BAD_INPUT, "baris pertama stdin bukan JSON") from exc
        req = W.parse_request(raw)
    except W.WorkerExit as w:
        log("error", w.msg)
        return w.code

    frags = W.secret_fragments(req.secret)
    cancel = threading.Event()
    threading.Thread(target=_stdin_watch, args=(cancel,), daemon=True).start()

    try:
        client = make_client(req)
        res = W.run(client, req, emit, cancel)
    except BaseException as exc:  # noqa: BLE001 — semua galat diklasifikasi ke kode exit
        if isinstance(exc, (KeyboardInterrupt, SystemExit)):
            raise
        w = W.classify(exc, frags)
        if isinstance(exc, AssertionError):  # login_by_sessionid: "Invalid sessionid"
            w = W.WorkerExit(W.EXIT_ACCOUNT, "sesi instagram tidak sah")
        log("error", w.msg)
        print(f"instagram worker: exit {w.code}: {w.msg}", file=sys.stderr)
        return w.code
    emit({"type": "done", "count": res.count, "truncated": res.truncated})
    return W.EXIT_OK


if __name__ == "__main__":
    rc = main()
    sys.stdout.flush()
    sys.stderr.flush()
    # os._exit: thread pembaca stdin (daemon) sedang memblok readline; shutdown interpreter normal bisa
    # macet/fatal saat mengunci buffer stdin di Windows. Semua output sudah di-flush.
    os._exit(rc)
