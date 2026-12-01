"""Test unit worker X: request, sesi cookie, pemetaan respons→item, klasifikasi galat, alur run (tanpa jaringan)."""

from __future__ import annotations

import asyncio
import base64
import io
import json
import os
import subprocess
import sys
import threading
from datetime import datetime, timezone

import pytest
from twscrape.accounts_pool import NoAccountError
from twscrape.queue_client import AbortReqError, ApiError, GqlFeaturesOutdatedError
from twscrape.xclid import XClIdParseError

from xworker import contract, cookies, mapping, source
from xworker.main import collect, run

HERE = os.path.dirname(os.path.abspath(__file__))
DATA = os.path.join(HERE, "data")
WORKER = os.path.join(os.path.dirname(HERE), "x.py")


def load(name: str) -> dict:
    with open(os.path.join(DATA, name), encoding="utf-8") as f:
        return json.load(f)


P1, P2 = load("search_p1.json"), load("search_p2.json")


def req(**kw) -> contract.Request:
    base = {"type": "request", "contract": 1, "query": "banjir", "limit": 100}
    base.update(kw)
    return contract.parse_request(json.dumps(base))


def run_fake(r: contract.Request, pages, error="", after=0, cancel=False):
    out = io.BytesIO()
    em = contract.Emitter(out)
    src, api = source.fake_source(pages, error, after)
    ev = threading.Event()
    if cancel:
        ev.set()
    code, exc = None, None
    try:
        code = asyncio.run(run(r, em, ev, src))
    except contract.WorkerError as e:
        exc = e
    lines = [json.loads(x) for x in out.getvalue().decode("utf-8").splitlines()]
    return code, exc, lines, api


# ---- request ----


@pytest.mark.parametrize(
    "line,msg",
    [
        (b"", "stdin kosong"),
        (b"bukan json", "bukan JSON"),
        (b"[1]", "bukan objek"),
        (b'{"query":"  "}', "query kosong"),
        (b'{"query":"a","contract":2}', "kontrak"),
        (b'{"query":"a","since":"kemarin"}', "RFC3339"),
        (b'{"query":"a","since":"2026-12-01T00:00:00Z","until":"2026-11-01T00:00:00Z"}', "rentang"),
    ],
)
def test_request_tidak_sah(line, msg):
    with pytest.raises(contract.BadInput, match=msg) as ei:
        contract.parse_request(line)
    assert ei.value.code == contract.EXIT_BAD_INPUT


def test_request_sah_variant_dan_waktu():
    r = contract.parse_request(
        '\ufeff{"query":"banjir jakarta","variant":"banjir jkt","since":"2026-11-24T07:00:00+07:00",'
        '"limit":-5,"account":{"id":3,"label":"riset1","secret":"RAHASIA"}}'.encode("utf-8")
    )
    assert r.query == "banjir jkt"
    assert r.since == datetime(2026, 11, 24, 0, 0, tzinfo=timezone.utc)
    assert r.limit == 1 and r.sort_mode == "latest"
    assert "RAHASIA" not in repr(r) and "RAHASIA" not in repr(r.account)


# ---- sesi cookie ----

AUTH = {"auth_token": "a" * 40, "ct0": "c" * 32}


@pytest.mark.parametrize(
    "secret",
    [
        json.dumps([{"name": k, "value": v, "domain": ".x.com"} for k, v in AUTH.items()]
                   + [{"name": "auth_token", "value": "LAIN", "domain": ".google.com"}]),
        json.dumps(AUTH),
        json.dumps({"url": "https://x.com", "cookies": [{"name": k, "value": v} for k, v in AUTH.items()]}),
        "# Netscape HTTP Cookie File\n"
        + "".join(f".twitter.com\tTRUE\t/\tTRUE\t1999999999\t{k}\t{v}\n" for k, v in AUTH.items())
        + "#HttpOnly_.x.com\tTRUE\t/\tTRUE\t1999999999\tkdt\tz\n",
        "Cookie: " + "; ".join(f"{k}={v}" for k, v in AUTH.items()),
        base64.b64encode(json.dumps(AUTH).encode()).decode(),
    ],
    ids=["json-array", "json-dict", "ekstensi", "netscape", "header", "base64"],
)
def test_format_sesi(secret):
    got = cookies.parse_secret(secret)
    assert got["auth_token"] == AUTH["auth_token"] and got["ct0"] == AUTH["ct0"]


@pytest.mark.parametrize("secret", ["", "   ", "sessionid=abc", '[{"name":"ct0","value":"x"}]', "{rusak"])
def test_sesi_tidak_lengkap_exit_11_tanpa_bocor(secret):
    with pytest.raises(contract.AccountBlocked) as ei:
        cookies.parse_secret(secret)
    assert ei.value.code == contract.EXIT_BANNED
    if secret.strip():
        assert secret.strip() not in ei.value.msg


# ---- pemetaan ----


def test_pemetaan_halaman_fixture():
    tweets = mapping.parse_page(P1, set())
    assert len(tweets) == 20 and mapping.timeline_tweet_entries(P1) == 20
    items = mapping.items_from(tweets)
    ids = set()
    for it in items:
        assert it["native_id"].isdigit() and it["native_id"] not in ids
        ids.add(it["native_id"])
        assert it["url"] == f"https://x.com/i/status/{it['native_id']}" == it["url_public"]
        assert it["author"]["handle"].startswith("akun_") and it["author"]["id"].isdigit()
        assert it["author"]["url"] == "https://x.com/" + it["author"]["handle"]
        assert datetime.strptime(it["created_at"], "%Y-%m-%dT%H:%M:%SZ")
        assert it["created_at_precision"] == "exact" and it["match_type"] == "keyword_match"
        assert it["lang"] == "id" and it["collector"] == "twscrape" and it["text"]
        assert set(it["metrics"]) <= {"like", "comment", "share", "view", "quote", "save"}
        for m in it["media"]:
            assert m["type"] in ("image", "video", "thumbnail") and m["url"].startswith("https://")
        json.dumps(it)  # bisa diserialisasi
    vids = [it for it in items if any(m["type"] == "video" for m in it["media"])]
    assert vids and all(it.get("duration_s", 0) > 0 and it["image_url"].startswith("https://") for it in vids)
    # varian video: bitrate tertinggi
    v = next(it for it in items if it["native_id"] == vids[0]["native_id"])
    assert v["media"][0]["url"].startswith("https://video.twimg.com/")


def test_query_dan_urutan():
    s = datetime(2026, 11, 24, tzinfo=timezone.utc)
    u = datetime(2026, 12, 1, tzinfo=timezone.utc)
    assert mapping.build_query("banjir jakarta", s, u) == "banjir jakarta since_time:1795478400 until_time:1796083200"
    assert mapping.build_query("a", None, None) == "a"
    assert mapping.product_for("top") == "Top" and mapping.product_for("latest") == "Latest"
    assert mapping.norm_lang("in") == "id" and mapping.norm_lang("und") == "" and mapping.norm_lang("qme") == ""


# ---- klasifikasi galat twscrape ----


@pytest.mark.parametrize(
    "exc,active,cls",
    [
        (NoAccountError("x"), False, contract.AccountBlocked),
        (NoAccountError("x"), True, contract.RateLimited),
        (NoAccountError("x"), None, contract.RateLimited),
        (GqlFeaturesOutdatedError("f"), None, contract.PlatformChanged),
        (XClIdParseError("k"), None, contract.PlatformChanged),
        (ApiError("e", ["(0) x"]), None, contract.Retryable),
        (AbortReqError("Blocked by Cloudflare: 403"), None, contract.RateLimited),
    ],
)
def test_klasifikasi(exc, active, cls):
    assert isinstance(source.classify(exc, active), cls)


def test_pool_twscrape_nyata_akun_ditandai_nonaktif(tmp_path):
    """Pool twscrape asli (SQLite di tmp_dir): akun yang ditandai nonaktif oleh twscrape → exit 11."""
    src = source.TwscrapeSource(dict(AUTH), str(tmp_path))

    async def go():
        await src._setup()
        assert (tmp_path / "twscrape-accounts.db").exists()

        async def search_raw(q, limit=-1, kv=None):
            await src._pool.mark_inactive(source.POOL_USER, "(64) Your account is suspended")
            raise NoAccountError("No account available for queue SearchTimeline")
            yield  # pragma: no cover

        src._api.search_raw = search_raw
        async for _ in src.pages("q", "Latest", ""):
            pass

    with pytest.raises(contract.AccountBlocked):
        asyncio.run(go())


def test_pool_twscrape_nyata_rate_limit(tmp_path):
    src = source.TwscrapeSource(dict(AUTH), str(tmp_path))

    async def go():
        await src._setup()

        async def search_raw(q, limit=-1, kv=None):
            raise NoAccountError("No account available for queue SearchTimeline")
            yield  # pragma: no cover

        src._api.search_raw = search_raw
        async for _ in src.pages("q", "Latest", ""):
            pass

    with pytest.raises(contract.RateLimited):
        asyncio.run(go())


# ---- alur run ----


def test_run_limit_checkpoint_done():
    code, exc, lines, api = run_fake(req(limit=30), [P1, P2])
    assert code == 0 and exc is None
    items = [x for x in lines if x["type"] == "item"]
    cps = [x["cursor"] for x in lines if x["type"] == "checkpoint"]
    # Limit tercapai di tengah halaman 2 → checkpoint halaman 2 TIDAK dikirim (akan melompati sisa tweet-nya).
    assert len(items) == 30 and cps == [mapping.next_cursor(P1)]
    assert lines[-1] == {"type": "done", "count": 30, "truncated": True}
    assert api.calls[0]["product"] == "Latest" and "cursor" not in api.calls[0]
    # Lanjutan dari checkpoint terakhir mencakup sisa halaman 2 yang belum terkirim.
    sent = {x["native_id"] for x in items}
    _, _, lines2, _ = run_fake(req(limit=100, cursor=cps[-1]), [P1, P2])
    rest = {x["native_id"] for x in lines2 if x["type"] == "item"}
    all_ids = {t.id_str for t in mapping.parse_page(P1, set()) + mapping.parse_page(P2, set())}
    assert sent | rest == all_ids


def test_run_limit_pas_akhir_halaman_checkpoint_dikirim():
    _, _, lines, _ = run_fake(req(limit=20), [P1, P2])
    cps = [x["cursor"] for x in lines if x["type"] == "checkpoint"]
    assert cps == [mapping.next_cursor(P1)] and lines[-1]["count"] == 20


def test_tmp_buatan_sendiri_dihapus(monkeypatch, tmp_path):
    """Tanpa tmp_dir dari runner, folder sementara (berisi SQLite twscrape + cookie) dihapus worker sendiri."""
    from xworker import main as xmain

    made = []
    real = xmain.tempfile.mkdtemp

    def mk(**kw):
        d = real(dir=str(tmp_path), **kw)
        made.append(d)
        return d

    monkeypatch.setattr(xmain.tempfile, "mkdtemp", mk)
    monkeypatch.delenv("XWORKER_REPLAY", raising=False)
    line = json.dumps({"type": "request", "query": "banjir",
                       "account": {"id": 1, "label": "a", "secret": "auth_token=x"}}).encode() + b"\n"
    monkeypatch.setattr(xmain.sys, "stdin", type("S", (), {"buffer": io.BytesIO(line)})())
    monkeypatch.setattr(xmain, "Emitter", lambda: contract.Emitter(io.BytesIO()))
    assert xmain.main() == contract.EXIT_BANNED
    assert made and not os.path.exists(made[0])


def test_run_habis_tidak_truncated_dan_top():
    code, _, lines, api = run_fake(req(limit=500, sort_mode="top"), [P1])
    assert code == 0 and api.calls[0]["product"] == "Top"
    # P1 masih punya cursor Bottom, tetapi halaman berikutnya tidak ada → generator selesai
    assert lines[-1] == {"type": "done", "count": 20, "truncated": False}


def test_run_lanjut_dari_cursor():
    cur = mapping.next_cursor(P1)
    code, _, lines, api = run_fake(req(cursor=cur), [P1, P2])
    assert api.calls[0]["cursor"] == cur
    ids = {x["native_id"] for x in lines if x["type"] == "item"}
    assert ids == {t.id_str for t in mapping.parse_page(P2, set())}


def test_run_filter_rentang():
    tweets = mapping.parse_page(P1, set())
    dates = sorted(t.date for t in tweets)
    since, until = dates[5], dates[15]
    r = req(since=since.isoformat(), until=until.isoformat())
    assert "since_time:" in mapping.build_query(r.query, r.since, r.until)
    _, _, lines, api = run_fake(r, [P1])
    got = [x for x in lines if x["type"] == "item"]
    assert len(got) == 10 and "until_time:" in api.calls[0]["q"]


def test_skema_berubah():
    _, exc, _, _ = run_fake(req(), [{"data": {}}])
    assert isinstance(exc, contract.PlatformChanged)
    rusak = json.loads(json.dumps(P1).replace('"legacy"', '"legacy_baru"'))
    _, exc, _, _ = run_fake(req(), [rusak])
    assert isinstance(exc, contract.PlatformChanged) and exc.code == 12


def test_galat_setelah_halaman_pertama_item_tetap_terkirim():
    _, exc, lines, _ = run_fake(req(), [P1, P2], error="rate_limit", after=1)
    assert isinstance(exc, contract.RateLimited) and exc.code == 10
    assert sum(1 for x in lines if x["type"] == "item") == 20
    assert lines[-1]["type"] == "checkpoint" and not any(x["type"] == "done" for x in lines)


def test_cancel():
    code, _, lines, _ = run_fake(req(), [P1], cancel=True)
    assert code == 0 and lines[-1] == {"type": "done", "count": 0, "truncated": True}


# ---- proses utuh (subprocess, tanpa jaringan) ----


def run_proc(stdin: bytes, env_extra: dict | None = None, keep_open: bool = True):
    env = {k: v for k, v in os.environ.items() if k != "XWORKER_REPLAY"}
    env.update(env_extra or {})
    p = subprocess.Popen(
        [sys.executable, "-I", "-X", "utf8", "-u", WORKER],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env,
    )
    p.stdin.write(stdin)
    p.stdin.flush()
    if not keep_open:
        p.stdin.close()
    # stdin dibiarkan terbuka seperti runner (EOF = cancel); worker keluar sendiri setelah `done`/galat.
    out = p.stdout.read()
    if keep_open:
        p.stdin.close()
    err = p.stderr.read()
    p.wait(timeout=60)
    return p.returncode, out.decode("utf-8"), err.decode("utf-8", "replace")


def test_proses_rahasia_tidak_pernah_tercetak(tmp_path):
    secret = "auth_token=RAHASIA_SANGAT_PANJANG_123; lain=1"  # tanpa ct0 → exit 11 sebelum jaringan
    line = json.dumps({"type": "request", "contract": 1, "query": "banjir", "tmp_dir": str(tmp_path),
                       "account": {"id": 1, "label": "a1", "secret": secret}}) + "\n"
    code, out, err = run_proc(line.encode())
    assert code == contract.EXIT_BANNED
    assert "RAHASIA" not in out and "RAHASIA" not in err
    assert json.loads(out.splitlines()[-1])["level"] == "error"


def test_proses_tanpa_akun_dan_input_buruk(tmp_path):
    code, out, _ = run_proc(b'{"type":"request","query":"banjir"}\n')
    assert code == contract.EXIT_BANNED
    code, _, _ = run_proc(b"bukan json\n")
    assert code == contract.EXIT_BAD_INPUT
    code, _, _ = run_proc(b"", keep_open=False)
    assert code == contract.EXIT_BAD_INPUT


def test_proses_replay_utf8(tmp_path):
    sc = tmp_path / "sc.json"
    sc.write_text(json.dumps({"pages": [os.path.join(DATA, "search_p1.json")]}), encoding="utf-8")
    line = json.dumps({"type": "request", "query": "banjir", "limit": 20, "tmp_dir": str(tmp_path)}) + "\n"
    code, out, err = run_proc(line.encode(), {"XWORKER_REPLAY": str(sc)})
    assert code == 0, err
    rows = [json.loads(x) for x in out.splitlines()]
    assert rows[-1]["type"] == "done" and rows[-1]["count"] == 20
    assert any("ꦱꦸꦒꦼꦁ" in r.get("text", "") for r in rows)
    assert any("🌧️" in r.get("text", "") for r in rows)
