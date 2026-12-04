"""Test unit worker TikTok: pemetaan respons -> item, format cookie, klasifikasi galat, paging/cursor, dan
proses utuh (subprocess) dengan klien tiruan. Tanpa jaringan, tanpa login."""
import asyncio
import io
import json
import os
import subprocess
import sys
import threading
import time
from datetime import datetime, timezone

import pytest

HERE = os.path.dirname(os.path.abspath(__file__))
WORKER = os.path.dirname(HERE)
sys.path.insert(0, WORKER)
sys.path.insert(0, HERE)

import fake_client  # noqa: E402
import tiktok_lib as L  # noqa: E402

RAW = fake_client.RAW
SECRET_COOKIE = "Cookie: sessionid=SESSIONSECRET123; msToken=MSTOKENSECRET456"


def req_line(**kw):
    base = {"type": "request", "contract": 1, "platform": "tiktok", "collector": "tiktokapi", "run_id": 1,
            "query": "banjir", "limit": 50, "tmp_dir": "x",
            "account": {"id": 1, "label": "t", "secret": SECRET_COOKIE}}
    base.update(kw)
    return json.dumps(base, ensure_ascii=False)


# --- pemetaan ----------------------------------------------------------------------------------------------


def test_map_video_lengkap():
    v = fake_client.load("search_banjir_p1.json")["item_list"][0]
    it = L.map_video(v)
    assert it["type"] == "item" and it["native_id"] == v["id"]
    assert it["url"] == f"https://www.tiktok.com/@{v['author']['uniqueId']}/video/{v['id']}"
    assert it["url_public"] == f"https://www.tiktok.com/@_/video/{v['id']}"
    assert it["created_at"] == datetime.fromtimestamp(v["createTime"], tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    assert it["created_at_precision"] == "exact" and it["match_type"] == "keyword_match"
    assert it["metrics"] == {"like": 1200, "comment": 85, "share": 30, "view": 45000, "save": 12}
    assert it["author"]["followers"] == 1000 and it["author"]["id"] == v["author"]["id"]
    assert it["author"]["verified"] is False
    types = [m["type"] for m in it["media"]]
    assert types == ["video", "thumbnail", "audio"]
    assert all(m["url"].startswith("https://") for m in it["media"])
    assert it["image_url"] == v["video"]["cover"]
    assert it["duration_s"] == v["video"]["duration"] and it["lang"] == "id"
    assert it["text_origin"] == "caption" and it["collector"] == "tiktokapi"
    # raw tanpa blok berat/URL bertanda tangan & tanpa nama akun di music
    assert "video" not in it["raw"] and "author" not in it["raw"]
    assert "title" not in it["raw"].get("music", {})


def test_map_video_author_string_dan_stats_lama():
    v = fake_client.load("search_banjir_p1.json")["item_list"][4]
    assert isinstance(v["author"], str) and "statsV2" not in v
    it = L.map_video(v)
    assert it["author"]["handle"] == v["author"]
    assert it["metrics"]["like"] == v["stats"]["diggCount"]


def test_map_photo_post():
    v = fake_client.load("search_banjir_p2.json")["item_list"][2]
    it = L.map_video(v)
    assert "/photo/" in it["url"] and "/photo/" in it["url_public"]
    imgs = [m for m in it["media"] if m["type"] == "image"]
    assert len(imgs) == 3 and "video" not in [m["type"] for m in it["media"]]
    assert it["image_url"].startswith("https://")
    assert "duration_s" not in it


def test_map_createtime_string_dan_aksara_jawa():
    p1 = fake_client.load("search_banjir_p1.json")["item_list"]
    it5 = L.map_video(p1[5])
    assert isinstance(p1[5]["createTime"], str) and it5["created_at_precision"] == "exact"
    it3 = L.map_video(p1[3])
    assert "ꦧꦚ꧀ꦗꦶꦂ" in it3["text"] and "🌧️" in it3["text"] and it3["lang"] == "jv"


def test_map_tanpa_waktu_dan_caption_kosong():
    v = dict(fake_client.load("search_banjir_p1.json")["item_list"][0])
    v.pop("createTime")
    v["desc"] = ""
    it = L.map_video(v)
    assert it["created_at"] == L.ZERO_TIME and it["created_at_precision"] == "unknown"
    assert it["text"] == v["contents"][0]["desc"]


@pytest.mark.parametrize("bad", [None, [], {"desc": "x"}, {"id": "abc", "author": {"uniqueId": "a"}},
                                 {"id": "1", "author": None}, {"id": "1", "author": {"nickname": "x"}}])
def test_map_skema_rusak(bad):
    with pytest.raises(L.SchemaError) as e:
        L.map_video(bad)
    assert e.value.code == L.EXIT_PLATFORM


# --- request & cookie ----------------------------------------------------------------------------------------


def test_parse_request():
    r = L.parse_request(req_line(variant="banjir  jkt", since="2026-11-24T00:00:00Z", limit=99999, cursor="", deep=True))
    assert r.query == "banjir jkt" and r.limit == L.MAX_LIMIT and r.deep
    assert r.since == datetime(2026, 11, 24, tzinfo=timezone.utc)
    assert r.secret == SECRET_COOKIE


@pytest.mark.parametrize("line", ["", "bukan json", '{"type":"cancel"}', req_line(query=""), req_line(query="#!!"),
                                  req_line(since="kemarin"), req_line(contract=2), req_line(limit="banyak")])
def test_parse_request_buruk(line):
    with pytest.raises(L.WorkerError) as e:
        L.parse_request(line)
    assert e.value.code == L.EXIT_BAD_INPUT


@pytest.mark.parametrize("secret", [
    '[{"name":"sessionid","value":"S1","domain":".tiktok.com"},{"name":"msToken","value":"M1","domain":".tiktok.com"},'
    '{"name":"sid","value":"lain","domain":".google.com"}]',
    '{"cookies":[{"name":"sessionid","value":"S1","domain":"www.tiktok.com"},{"name":"msToken","value":"M1","domain":".tiktok.com"}]}',
    '{"sessionid":"S1","msToken":"M1"}',
    "# Netscape HTTP Cookie File\n.tiktok.com\tTRUE\t/\tTRUE\t1800000000\tsessionid\tS1\n"
    ".tiktok.com\tTRUE\t/\tTRUE\t1800000000\tmsToken\tM1\n",
    "Cookie: sessionid=S1; msToken=M1",
    "sessionid=S1; msToken=M1",
])
def test_parse_cookies_format(secret):
    s = L.parse_cookies(secret)
    assert s.cookies["sessionid"] == "S1" and s.ms_token == "M1" and s.has_login()
    assert "sid" not in s.cookies


@pytest.mark.parametrize("secret", ["", "   ", "omong kosong", '{"foo":"bar"}', '[{"name":"x","value":"y"}]'])
def test_parse_cookies_tidak_sah(secret):
    with pytest.raises(L.WorkerError) as e:
        L.parse_cookies(secret)
    assert e.value.code == L.EXIT_ACCOUNT
    assert "bar" not in e.value.msg and "omong" not in e.value.msg


def test_redaksi():
    sess = L.parse_cookies(SECRET_COOKIE)
    red = L.Redactor(L.secret_fragments(SECRET_COOKIE, sess))
    buf = io.StringIO()
    em = L.Emitter(buf, red)
    em.log("error", "gagal dengan SESSIONSECRET123 dan MSTOKENSECRET456")
    assert "SECRET" not in buf.getvalue() and "[REDAKSI]" in buf.getvalue()
    err = io.StringIO()
    L.RedactingStream(err, red).write("traceback msToken=MSTOKENSECRET456")
    assert "MSTOKENSECRET456" not in err.getvalue()


# --- klasifikasi galat -------------------------------------------------------------------------------------------


@pytest.mark.parametrize("name,code", [("err_login.json", 11), ("err_ratelimit.json", 10)])
def test_check_response_status(name, code):
    with pytest.raises(L.WorkerError) as e:
        L.check_response(fake_client.load(name), "x")
    assert e.value.code == code


def test_check_response_lain():
    with pytest.raises(L.NotFound):
        L.check_response(fake_client.load("challenge_notfound.json"), "x")
    with pytest.raises(L.WorkerError) as e:
        L.check_response({"status_code": 99999}, "x")
    assert e.value.code == L.EXIT_RETRY
    with pytest.raises(L.WorkerError) as e:
        L.check_response("<html>", "x")
    assert e.value.code == L.EXIT_PLATFORM
    with pytest.raises(L.WorkerError) as e:
        L.check_response(None, "x")
    assert e.value.code == L.EXIT_RETRY


def _exc(name, base=Exception):
    return type(name, (base,), {})("pesan dengan https://x/?msToken=RAHASIA")


@pytest.mark.parametrize("exc,code", [
    (_exc("CaptchaException"), 10), (_exc("EmptyResponseException"), 14), (_exc("InvalidJSONException"), 10),
    (_exc("NotFoundException"), 0), (KeyError("itemList"), 12), (Exception("Failed to generate X-Bogus"), 12),
    (RuntimeError("Executable doesn't exist at C:/x"), 13), (_exc("TimeoutError"), 1), (OSError("conn reset"), 1),
])
def test_classify_exception(exc, code):
    we = L.classify_exception(exc)
    assert we.code == code
    assert "RAHASIA" not in we.msg


# --- runner (paging, limit, cursor, cancel) --------------------------------------------------------------


def run_runner(mode="ok", limit=50, query="banjir", cursor="", deep=False, since=None, until=None, enrich=None):
    client = fake_client.FakeClient(mode)
    buf = io.StringIO()
    req = L.Request(query=query, limit=limit, cursor=cursor, deep=deep, since=since, until=until)
    r = L.Runner(req=req, client=client, emit=L.Emitter(buf), enrich=enrich, pause=(0, 0))
    trunc = asyncio.run(r.run())
    lines = [json.loads(x) for x in buf.getvalue().splitlines()]
    return trunc, lines, client


def items(lines):
    return [x for x in lines if x["type"] == "item"]


def test_search_dua_halaman_dedup():
    trunc, lines, client = run_runner()
    its = items(lines)
    assert len(its) == 11 and len({i["native_id"] for i in its}) == 11  # item(1) ganda di p2 dibuang
    assert not trunc
    assert client.calls[1] == ("search", "banjir", 12, "20261130081200ANONRID0001")
    cps = [x for x in lines if x["type"] == "checkpoint"]
    assert len(cps) == 2


def test_limit_memotong_dan_truncated():
    trunc, lines, _ = run_runner(limit=4)
    assert len(items(lines)) == 4 and trunc


def test_hashtag_dan_lanjut_dari_cursor():
    trunc, lines, client = run_runner(query="#Banjir", limit=8)
    assert client.calls[0] == ("hashtag_info", "banjir")
    assert len(items(lines)) == 8 and trunc
    last = [x for x in lines if x["type"] == "checkpoint"][0]["cursor"]
    # lanjut dari checkpoint halaman 1: tidak memanggil info hashtag lagi, mulai di offset 30
    trunc2, lines2, client2 = run_runner(query="#Banjir", limit=50, cursor=last)
    assert client2.calls == [("hashtag", "19271", 30)]
    assert len(items(lines2)) == 4 and not trunc2


def test_deep_search_lalu_hashtag():
    trunc, lines, client = run_runner(deep=True, limit=100)
    kinds = [c[0] for c in client.calls]
    assert kinds == ["search", "search", "hashtag_info", "hashtag", "hashtag"]
    assert len(items(lines)) == 21


def test_hashtag_tidak_ditemukan():
    trunc, lines, _ = run_runner(mode="notfound", query="#taada")
    assert items(lines) == [] and not trunc
    assert any(x["type"] == "log" and "tidak ditemukan" in x["msg"] for x in lines)


def test_filter_tanggal():
    since = datetime(2026, 11, 29, 8, 0, tzinfo=timezone.utc)
    _, lines, _ = run_runner(since=since)
    its = items(lines)
    assert its and all(i["created_at"] >= "2026-11-29T08:00:00Z" for i in its)
    assert any(x["type"] == "log" and "rentang" in x["msg"] for x in lines)


def test_pengayaan_ytdlp_bila_cover_hilang():
    calls = []

    def enrich(url):
        calls.append(url)
        return {"thumbnail": "https://cdn.example/c.jpg", "audio": "https://cdn.example/a.m4a", "duration": 7}

    client = fake_client.FakeClient("ok")
    v = fake_client.load("search_banjir_p1.json")["item_list"][0]
    v["video"]["cover"] = v["video"]["originCover"] = v["video"]["dynamicCover"] = ""
    v.pop("music")

    async def page(*a):
        return {"status_code": 0, "item_list": [v], "has_more": 0, "cursor": 0}

    client.search_page = page
    buf = io.StringIO()
    r = L.Runner(req=L.Request(query="banjir"), client=client, emit=L.Emitter(buf), enrich=enrich, pause=(0, 0))
    asyncio.run(r.run())
    it = items([json.loads(x) for x in buf.getvalue().splitlines()])[0]
    assert calls == [it["url"]]
    assert it["image_url"] == "https://cdn.example/c.jpg"
    assert {"type": "audio", "url": "https://cdn.example/a.m4a"} in it["media"]


def test_cursor_rusak():
    with pytest.raises(L.WorkerError) as e:
        L.Cursor.decode("bukan-json")
    assert e.value.code == L.EXIT_BAD_INPUT


# --- proses utuh (subprocess, stdin tetap terbuka seperti runner) ------------------------------------------------


def run_proc(mode, line, keep_open=True, cancel_after=None, timeout=60):
    env = dict(os.environ, OPINI_TIKTOK_FAKE=os.path.join(HERE, "fake_client.py"), FAKE_TIKTOK_MODE=mode)
    p = subprocess.Popen([sys.executable, "-I", "-X", "utf8", "-u", os.path.join(WORKER, "tiktok.py")],
                         stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env, cwd=WORKER)
    p.stdin.write((line + "\n").encode("utf-8"))
    p.stdin.flush()
    if cancel_after is not None:
        def later():
            time.sleep(cancel_after)
            try:
                p.stdin.write(b'{"type":"cancel"}\n')
                p.stdin.close()
            except OSError:
                pass
        threading.Thread(target=later, daemon=True).start()
    elif not keep_open:
        p.stdin.close()
    # bukan communicate(): itu menutup stdin (EOF = cancel menurut kontrak)
    bufs = {}

    def drain(name, f):
        bufs[name] = f.read()

    ts = [threading.Thread(target=drain, args=(n, f)) for n, f in (("out", p.stdout), ("err", p.stderr))]
    for t in ts:
        t.start()
    p.wait(timeout=timeout)
    for t in ts:
        t.join(timeout)
    out, err = bufs["out"], bufs["err"]
    lines = [json.loads(x) for x in out.decode("utf-8").splitlines() if x.strip()]
    return p.returncode, lines, err.decode("utf-8", "replace")


@pytest.mark.parametrize("mode,code", [("ok", 0), ("login", 11), ("ratelimit", 10), ("captcha", 10),
                                       ("schema", 12), ("nobrowser", 13)])
def test_proses_exit_code(mode, code):
    rc, lines, err = run_proc(mode, req_line(), cancel_after=8)
    assert rc == code, err
    blob = json.dumps(lines) + err
    assert "SESSIONSECRET123" not in blob and "MSTOKENSECRET456" not in blob
    if code == 0:
        assert lines[-1] == {"type": "done", "count": 11, "truncated": False}
    else:
        assert lines[-1]["type"] == "log" and lines[-1]["level"] == "error"


def test_proses_input_buruk():
    rc, lines, _ = run_proc("ok", "bukan json", keep_open=False)
    assert rc == 13 and lines[-1]["level"] == "error"
    rc, lines, _ = run_proc("ok", req_line(account={"id": 1, "label": "x", "secret": "tidak jelas"}), keep_open=False)
    assert rc == 11


def test_proses_cancel():
    t0 = time.monotonic()
    rc, lines, err = run_proc("slow", req_line(limit=1000), cancel_after=1.5)
    assert rc == 0, err
    assert time.monotonic() - t0 < 15
    assert lines[-1]["type"] == "done" and lines[-1]["truncated"] is True
    assert any(x["type"] == "checkpoint" for x in lines)


def test_endpoint_sama_dengan_pustaka():
    """Paging sendiri memakai endpoint/parameter yang sama dengan TikTokApi (ADR-018)."""
    pytest.importorskip("TikTokApi")
    import inspect

    from TikTokApi.api.hashtag import Hashtag
    from TikTokApi.api.search import Search

    import tiktok_client as C

    squash = lambda s: "".join(s.split())  # noqa: E731
    src = squash(inspect.getsource(Search.search_type))
    assert squash(C.WEB_SEARCH_CODE) in src and "api/search/{obj_type}/full/" in src
    hsrc = inspect.getsource(Hashtag)
    assert C.CHALLENGE_ITEMS_URL in hsrc and C.CHALLENGE_DETAIL_URL in hsrc and "challengeName" in hsrc


def test_redaksi_varian_url_encode():
    secret = '[{"name":"msToken","value":"abc/DEF+ghi==xyz","domain":".tiktok.com"}]'
    red = L.Redactor(L.secret_fragments(secret, L.parse_cookies(secret)))
    err = io.StringIO()
    L.RedactingStream(err, red).write(
        "GET https://www.tiktok.com/api/x?msToken=abc%2FDEF%2Bghi%3D%3Dxyz&a=1 | q=abc%2FDEF+ghi%3D%3Dxyz".replace("+ghi", "%2Bghi"))
    assert "ghi" not in err.getvalue() and err.getvalue().count("[REDAKSI]") == 2


def test_raw_tanpa_identitas_mention():
    v = fake_client.load("search_banjir_p1.json")["item_list"][0]
    v = dict(v, textExtra=[{"type": 0, "userId": "6900000000000000001", "userUniqueId": "akun_lain",
                            "secUid": "MS4wLjABAAAA", "start": 0, "end": 5}],
             contents=[{"desc": "halo", "textExtra": [{"type": 0, "userUniqueId": "akun_lain"}]}])
    raw = json.dumps(L.map_video(v)["raw"])
    assert "akun_lain" not in raw and "MS4wLjABAAAA" not in raw and "6900000000000000001" not in raw
    assert '"start": 0' in raw


@pytest.mark.parametrize("status,code", [(200, 14), (204, 14), (429, 10), (503, 1), (None, 14)])
def test_empty_http_response(status, code):
    err = L.empty_response_error(status)
    assert err.code == code
    if status is not None:
        assert f"HTTP {status}" in err.msg


def test_empty_search_preserves_http_status_and_removes_listener():
    from types import SimpleNamespace
    from TikTokApi.exceptions import EmptyResponseException
    from tiktok_client import RealClient, SEARCH_URL

    callbacks = {}
    page = SimpleNamespace(on=callbacks.__setitem__,
                           remove_listener=lambda event, fn: callbacks.pop(event))

    async def empty(**kwargs):
        for url, status in [(SEARCH_URL + "?secret=hidden", 429), ("https://example.org/image", 200)]:
            async def header_value(_name):
                return "sessionid=private-value"
            async def body():
                return b""
            request = SimpleNamespace(url=url, method="GET", redirected_from=None, header_value=header_value)
            callbacks["response"](SimpleNamespace(request=request, status=status, body=body, headers={"content-length":"0"}, from_service_worker=False))
        raise EmptyResponseException("", "hidden")

    client = RealClient()
    client.api = SimpleNamespace(sessions=[SimpleNamespace(page=page)], make_request=empty)
    with pytest.raises(L.WorkerError) as err:
        asyncio.run(client.search_page("uji", 0, ""))
    assert err.value.code == L.EXIT_RATE and "HTTP 429" in err.value.msg
    assert "hidden" not in err.value.msg and "private-value" not in err.value.msg
    assert "isi browser=0 byte" in err.value.msg and "cookie sesi terkirim" in err.value.msg
    assert not callbacks
