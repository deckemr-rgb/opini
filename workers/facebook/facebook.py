"""Worker eksternal Facebook (collector ``fbgql``, pustaka facebook-gql-scraper), kontrak JSONL v1.

Dijalankan runner Go: ``python -I -X utf8 -u workers/facebook/facebook.py`` (docs/KONTRAK-WORKER.md).
stdin  : baris 1 = Request JSON (cookie sesi akun di ``account.secret``), baris berikut = {"type":"cancel"}.
stdout : HANYA JSONL item/checkpoint/log/done. sys.stdout dialihkan ke stderr selama worker berjalan karena
         pustaka mencetak pesan diagnostik dengan print(); JSONL ditulis ke stdout asli.
stderr : log bebas (tanpa rahasia).
exit   : 0 selesai, 10 rate limit, 11 akun/sesi/checkpoint, 12 GraphQL berubah, 13 input buruk, 1 sementara.

Mode uji (hanya test; runner membuang semua env OPINI_*, jadi tidak bisa aktif di produksi):
``OPINI_FB_FAKE=<berkas skenario JSON>`` memakai klien tiruan fbfake.FakeClient tanpa jaringan.
"""

from __future__ import annotations

import functools
import json
import logging
import os
import sys
import threading
from urllib.parse import urlparse

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import fbworker as W  # noqa: E402

_OUT = sys.stdout
_out_lock = threading.Lock()


def emit(obj: dict) -> None:
    line = json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
    with _out_lock:
        _OUT.write(line + "\n")
        _OUT.flush()


def log(level: str, msg: str) -> None:
    emit({"type": "log", "level": level, "msg": msg})


def _quiet_libraries() -> None:
    # requests/urllib3 bisa me-log URL/header ber-token pada DEBUG: hanya WARNING+ ke stderr.
    logging.basicConfig(stream=sys.stderr, level=logging.WARNING, format="%(levelname)s %(name)s: %(message)s")
    for name in ("urllib3", "requests", "facebook_gql_scraper"):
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


class RealClient:
    """Klien facebook-gql-scraper asli dengan sesi cookie dari pool. Tidak pernah login kata sandi."""

    HTTP_TIMEOUT = 30

    def __init__(self, req: W.Request):
        import facebook_gql_scraper as fgs
        from facebook_gql_scraper.facebookGraphql import (
            CommentsListComponentsPaginationQueryGraphQL,
            SearchCometResultsPaginatedResultsQueryGraphQL,
        )

        cookies = W.parse_secret(req.secret)
        tmp = req.tmp_dir or os.environ.get("TEMP") or "."
        os.makedirs(tmp, exist_ok=True)
        # state_file menyimpan doc_id + fb_dtsg (token) → hanya di tmp_dir per run (dihapus runner).
        ctx = fgs.FacebookContext(state_file=os.path.join(tmp, "fb_state.json"), quiet=True,
                                  debug_dir=os.path.join(tmp, "graphql_debug"))
        ctx.login = True  # cookie dimuat langsung dari memori, tanpa berkas cookie di disk
        for k, v in cookies.items():
            ctx.session.cookies.set(k, v, domain=".facebook.com", path="/")
        ctx.session.request = functools.partial(ctx.session.request, timeout=self.HTTP_TIMEOUT)
        ctx.session.hooks["response"].append(self._hook)
        self.ctx = ctx

        class _Serp(SearchCometResultsPaginatedResultsQueryGraphQL):
            def send_posts(self, text, cursor, recent, since, until):
                filters = ['{"name":"merged_public_posts","args":""}']
                if recent:
                    filters.append('{"name":"recent_posts","args":""}')
                if since or until:
                    args = {}
                    if since:
                        args.update(start_year=str(since.year), start_month=f"{since:%Y-%m}", start_day=f"{since:%Y-%m-%d}")
                    if until:
                        args.update(end_year=str(until.year), end_month=f"{until:%Y-%m}", end_day=f"{until:%Y-%m-%d}")
                    filters.append(json.dumps({"name": "creation_time", "args": json.dumps(args, separators=(",", ":"))},
                                              separators=(",", ":")))
                variables = dict(self.VARIABLES)
                variables["args"] = {
                    **self.VARIABLES["args"],
                    "experience": {**self.VARIABLES["args"]["experience"], "type": "GLOBAL_SEARCH"},
                    "filters": filters,
                    "text": text,
                }
                variables["cursor"] = cursor
                return self.context.post_graphql(self.OPERATION_NAME, self.REFERENCE_PAGE_URL, variables)

        self._serp = _Serp(ctx)
        self._comments = CommentsListComponentsPaginationQueryGraphQL(ctx)

    @staticmethod
    def _hook(r, *args, **kwargs):
        if r.status_code == 429:
            raise W.RateLimited("HTTP 429")
        for h in list(r.history) + [r]:
            p = urlparse(h.url or "")
            host = (p.hostname or "").lower()
            if host.endswith("facebook.com") and (p.path.startswith("/checkpoint") or p.path.startswith("/login")):
                raise W.AccountBlocked("dialihkan ke " + p.path.split("/")[1])
        return r

    def search_page(self, text, cursor, recent, since, until) -> str:
        return self._serp.send_posts(text, cursor, recent, since, until).text

    def comments_page(self, feedback_id, cursor) -> str:
        return self._comments.send(feedbackId=feedback_id, commentsAfterCursor=cursor).text


def make_client(req: W.Request):
    fake = os.environ.get("OPINI_FB_FAKE")
    if fake:
        import fbfake

        W.PAGE_DELAY = (0.0, 0.0)
        return fbfake.FakeClient.from_file(fake, req)
    return RealClient(req)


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
        res = W.run(client, req, emit, cancel, log)
    except BaseException as exc:  # noqa: BLE001 — semua galat diklasifikasi ke kode exit
        if isinstance(exc, (KeyboardInterrupt, SystemExit)):
            raise
        w = W.classify(exc, frags)
        log("error", w.msg)
        print(f"facebook worker: exit {w.code}: {w.msg}", file=sys.stderr)
        return w.code
    emit({"type": "done", "count": res.count, "truncated": res.truncated})
    return W.EXIT_OK


if __name__ == "__main__":
    sys.stdout = sys.stderr  # print() pustaka → stderr; JSONL lewat _OUT
    rc = main()
    _OUT.flush()
    sys.stderr.flush()
    # os._exit: thread pembaca stdin (daemon) memblok readline; shutdown normal bisa macet di Windows.
    os._exit(rc)
