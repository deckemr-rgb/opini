"""Test unit worker Facebook: pemetaan respons→item (lewat parser asli pustaka), format sesi, sensor rahasia,
klasifikasi galat → exit, run (dedup/since/limit/cursor/deep), dan proses penuh (exit code, cancel).
Tanpa jaringan dan tanpa login."""

from __future__ import annotations

import json
import os
import sys
import threading

import pytest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
sys.path.insert(0, HERE)

import fbfake  # noqa: E402
import fbworker as W  # noqa: E402
from record_fixtures import SECRET, run_worker  # noqa: E402

SC = os.path.join(HERE, "scenarios")
W.PAGE_DELAY = (0.0, 0.0)


def scenario(name: str) -> dict:
    with open(os.path.join(SC, name), encoding="utf-8") as f:
        return json.load(f)


def run_fake(name: str, **kw) -> tuple[W.Result, list[dict], fbfake.FakeClient]:
    c = fbfake.FakeClient(scenario(name))
    req = W.Request(query=kw.pop("query", "banjir jakarta"), **kw)
    out: list[dict] = []
    res = W.run(c, req, out.append, threading.Event())
    return res, out, c


# ---------------------------------------------------------------- sesi & sensor


COOKIE_JSON = json.dumps([
    {"name": "c_user", "value": "900000000099", "domain": ".facebook.com"},
    {"name": "xs", "value": "12%3AanonAnonAnonXs%3A2%3A1700000000", "domain": ".facebook.com"},
    {"name": "sessionid", "value": "bukanMilikFacebook", "domain": ".instagram.com"},
])


@pytest.mark.parametrize("secret", [
    COOKIE_JSON,
    json.dumps({"c_user": "900000000099", "xs": "12%3AanonAnonAnonXs%3A2"}),
    json.dumps({"cookies": json.loads(COOKIE_JSON)}),
    "# Netscape HTTP Cookie File\n.facebook.com\tTRUE\t/\tTRUE\t0\tc_user\t900000000099\n"
    "#HttpOnly_.facebook.com\tTRUE\t/\tTRUE\t0\txs\t12%3AanonAnonAnonXs%3A2\n",
    SECRET,
])
def test_parse_secret_formats(secret):
    c = W.parse_secret(secret)
    assert c["c_user"] == "900000000099" and c["xs"].startswith("12%3Aanon")
    assert "sessionid" not in c  # cookie domain lain dibuang


@pytest.mark.parametrize("secret", ["", "sembarang", "c_user=abc; xs=12%3Aanonanonanon", "c_user=900000000099",
                                    "[]", "{bukan json"])
def test_parse_secret_invalid_exit11(secret):
    with pytest.raises(W.WorkerExit) as e:
        W.parse_secret(secret)
    assert e.value.code == W.EXIT_ACCOUNT
    assert "900000000099" not in e.value.msg and "anonAnon" not in e.value.msg


def test_scrub_secret():
    frags = W.secret_fragments(SECRET)
    msg = f"gagal: Cookie c_user=900000000099; xs=12%3AanonAnonAnonXs%3A2%3A1700000000%3A-1%3A-1 fr=0anonFrAnon"
    s = W.scrub(msg, frags)
    for bad in ("900000000099", "anonAnonAnonXs", "0anonFrAnon"):
        assert bad not in s
    assert "xs=[disensor]" in W.scrub("xs=99%3Arahasia_rahasia%3A1")


# ---------------------------------------------------------------- request


@pytest.mark.parametrize("obj", [
    None, [], {"type": "cancel"}, {"query": "  "}, {"query": "!!!"}, {"query": "x" * 201},
    {"query": "a", "contract": 2}, {"query": "a", "since": "kemarin"}, {"query": "a", "limit": "banyak"},
    {"query": "a", "since": "2026-12-01T00:00:00Z", "until": "2026-11-01T00:00:00Z"},
    {"query": "a", "account": "rahasia"},
])
def test_parse_request_bad_exit13(obj):
    with pytest.raises(W.WorkerExit) as e:
        W.parse_request(obj)
    assert e.value.code == W.EXIT_BAD_INPUT


def test_parse_request_ok_variant():
    r = W.parse_request({"type": "request", "query": "banjir", "variant": "banjir  jkt", "limit": -5,
                         "since": "2026-11-24T00:00:00Z", "account": {"secret": SECRET}})
    assert r.query == "banjir jkt" and r.limit == 1 and r.since.tzinfo is not None and r.secret == SECRET


def test_cursor_roundtrip_and_bad():
    assert W.decode_cursor(W.encode_cursor("AbqX")) == "AbqX"
    assert W.decode_cursor("") is None
    with pytest.raises(W.WorkerExit) as e:
        W.decode_cursor("bukan-json")
    assert e.value.code == W.EXIT_BAD_INPUT


# ---------------------------------------------------------------- penguraian & pemetaan


def test_scenario_parsed_by_real_library():
    from facebook_gql_scraper.parserModels import ParserSearchResults

    page = W.parse_payload(json.dumps(scenario("search.json")["search_pages"][0]), W.OP_SEARCH)
    assert isinstance(page, ParserSearchResults)
    assert page.page_info.has_next_page and page.page_info.end_cursor == "AbqAnonCursor01"
    assert len(page.profiles) == 1  # edge ENTITY_USER
    kinds = [p.type for p in page.posts]
    assert "post" in kinds and "media_post" in kinds  # post tanpa Story → media_post lepas


def test_post_mapping():
    page = W.parse_payload(json.dumps(scenario("search.json")["search_pages"][0]), W.OP_SEARCH)
    items = {it["native_id"]: it for it in (W.post_to_item(p.model_dump(exclude_none=True)) for p in page.posts) if it}
    assert set(items) == {"900100000000001", "900100000000002", "900100000000003", "900100000000005"}
    a = items["900100000000001"]
    assert a["created_at"] == "2026-11-29T23:00:00Z" and a["created_at_precision"] == "exact"
    assert a["metrics"] == {"like": 120, "comment": 3, "share": 14}
    assert a["media"] == [{"type": "image", "url": a["image_url"]}] and a["image_url"].startswith("https://scontent")
    assert a["author"] == {"handle": "akun_fb_01", "id": "900000000001", "name": "Nama Anon 01",
                           "url": "https://www.facebook.com/akun_fb_01"}
    assert "author" not in a["raw"]
    assert items["900100000000002"]["author"]["handle"] == "900000000002"  # profile.php?id=
    assert "ꦧꦚ꧀ꦗꦶꦂ" in items["900100000000002"]["text"]
    v = items["900100000000003"]
    assert [m["type"] for m in v["media"]] == ["video", "thumbnail"] and v["duration_s"] == 31
    assert items["900100000000005"]["title"].endswith("membagikan tautan.")
    for it in items.values():
        assert it["match_type"] == "keyword_match" and it["collector"] == "fbgql" and it["url"] == it["url_public"]


def test_media_post_and_url_fallbacks():
    mp = {"id": "555", "type": "media_post", "text": "foto banjir", "creation_time": 1795996800,
          "media": {"type": "photo", "id": "555", "image_url": "https://scontent.xx.fbcdn.net/x.jpg"}}
    it = W.post_to_item(mp)
    assert it["url"] == "https://www.facebook.com/photo/?fbid=555" and it["media"][0]["type"] == "image"
    vid = dict(mp, media={"type": "video", "id": "556", "length_in_second": 9.6}, id="556")
    assert W.post_to_item(vid)["url"] == "https://www.facebook.com/watch/?v=556"
    assert W.post_to_item({"id": "1", "type": "post", "text": "x", "url": "https://web.facebook.com/a/posts/1?x=1"})["url"] \
        == "https://www.facebook.com/a/posts/1?x=1"
    assert W.post_to_item({"id": "2", "type": "post", "text": "x", "url": "https://evil.example/2"})["url"] \
        == "https://www.facebook.com/2"
    nt = W.post_to_item({"id": "3", "type": "post", "text": "x", "creation_time": None})
    assert nt["created_at"] == "0001-01-01T00:00:00Z" and nt["created_at_precision"] == "unknown"
    assert W.post_to_item({"id": "4", "type": "post"}) is None
    assert W.post_to_item({"type": "post", "text": "x"}) is None


def test_parse_payload_errors():
    with pytest.raises(W.WorkerExit) as e:
        W.parse_payload("<!DOCTYPE html><title>Log in to Facebook</title>", W.OP_SEARCH)
    assert e.value.code == W.EXIT_ACCOUNT
    with pytest.raises(W.WorkerExit) as e:
        W.parse_payload("<html>oops</html>", W.OP_SEARCH)
    assert e.value.code == W.EXIT_PLATFORM
    deep = scenario("deep.json")
    with pytest.raises(W.WorkerExit) as e:  # respons komentar padahal yang diminta SERP
        W.parse_payload(json.dumps(deep["comments"]["900100000000001"]), W.OP_SEARCH)
    assert e.value.code == W.EXIT_PLATFORM
    with pytest.raises(W.WorkerExit) as e:
        W.parse_payload('{"errors":[{"message":"x"}]}', W.OP_SEARCH)
    assert e.value.code == W.EXIT_PLATFORM
    assert W.parse_payload('{"data":{"apa":1}}', W.OP_SEARCH) is None


# ---------------------------------------------------------------- klasifikasi


@pytest.mark.parametrize("name,code", [
    ("RateLimitExceededError", 10), ("EmptyNodeError", 10), ("RateLimited", 10),
    ("SessionExpiredError", 11), ("LoginRequiredError", 11), ("DtsgTokenFetchError", 11),
    ("DtsgTokenStillInvalidError", 11), ("AccountBlocked", 11),
    ("SchemaChangedError", 12), ("DocIdStillInvalidError", 12), ("LsdTokenFetchError", 12),
    ("LookupError", 12), ("ValidationError", 12), ("KeyError", 12),
    ("InvalidUsageError", 13), ("InvalidIdTypeError", 13),
    ("ConnectionError", 1), ("TimeoutError", 1), ("RuntimeError", 1),
])
def test_classify(name, code):
    w = W.classify(fbfake._exc(name, "c_user=900000000099 gagal"), W.secret_fragments(SECRET))
    assert w.code == code
    assert "900000000099" not in w.msg


def test_classify_http_status():
    class R:
        status_code = 429

    class E(Exception):
        response = R()

    assert W.classify(E("x")).code == 10
    R.status_code = 403
    assert W.classify(E("x")).code == 11


# ---------------------------------------------------------------- run


def test_run_dedup_pages_checkpoint():
    res, out, c = run_fake("search.json", sort_mode="latest", limit=100)
    items = [o for o in out if o["type"] == "item"]
    ids = [o["native_id"] for o in items]
    assert len(ids) == len(set(ids)) == 6 and res.count == 6 and not res.truncated
    assert [o["type"] for o in out].count("checkpoint") == 1
    assert c.requests[0] == {"text": "banjir jakarta", "cursor": None, "recent": True}
    assert c.requests[1]["cursor"] == "AbqAnonCursor01"


def test_run_top_mode_not_recent():
    _, _, c = run_fake("search.json", sort_mode="top")
    assert c.requests[0]["recent"] is False


def test_run_since_until_filter():
    from datetime import datetime, timezone

    res, out, _ = run_fake("search.json", since=datetime(2026, 11, 24, tzinfo=timezone.utc),
                           until=datetime(2026, 11, 29, 22, 30, tzinfo=timezone.utc))
    ids = [o["native_id"] for o in out if o["type"] == "item"]
    assert "900100000000007" not in ids and "900100000000001" not in ids  # terlalu tua / setelah until
    assert "900100000000002" in ids


def test_run_limit_truncated_and_resume():
    res, out, _ = run_fake("search.json", limit=2)
    assert res.truncated and res.count == 2
    cp = [o for o in out if o["type"] == "checkpoint"][-1]["cursor"]
    res2, out2, c2 = run_fake("search.json", cursor=cp)
    assert c2.requests[0]["cursor"] == "AbqAnonCursor01"
    assert [o["native_id"] for o in out2 if o["type"] == "item"] == ["900100000000005", "900100000000006", "900100000000007"]  # seen baru: duplikat lintas halaman lolos, dedup di ingest


def test_run_deep_comments():
    res, out, _ = run_fake("deep.json", deep=True)
    replies = [o for o in out if o.get("match_type") == "reply_context"]
    assert len(replies) == 3  # komentar tanpa teks dibuang
    for r in replies:
        assert r["parent_id"] in ("900100000000001", "900100000000003")
        assert f"comment_id={r['native_id']}" in r["url"] and r["author"]["handle"].startswith("akun_fb_")
        assert "author" not in r["raw"] and "feedback_id" not in r["raw"]
    assert res.count == len([o for o in out if o["type"] == "item"]) == 5


def test_run_cancel_before_start():
    c = fbfake.FakeClient(scenario("search.json"))
    ev = threading.Event()
    ev.set()
    out: list = []
    res = W.run(c, W.Request(query="banjir"), out.append, ev)
    assert res.truncated and res.count == 0 and c.calls == 0


def test_feedback_id():
    import base64

    assert base64.b64decode(W.feedback_id_for("123")).decode() == "feedback:123"


# ---------------------------------------------------------------- proses penuh


def _lines(out: bytes) -> list[dict]:
    return [json.loads(l) for l in out.decode("utf-8").splitlines() if l.strip()]


@pytest.mark.parametrize("scen,code", [
    ("ratelimit.json", 10), ("checkpoint.json", 11), ("schema.json", 12), ("loginpage.json", 11),
    ("transient.json", 1),
])
def test_process_exit_codes(scen, code):
    rc, out, err = run_worker(scen, {"query": "banjir jakarta", "limit": 100})
    assert rc == code, err.decode("utf-8", "replace")
    lines = _lines(out)  # stdout hanya JSONL
    assert lines[-1]["type"] == "log" and lines[-1]["level"] == "error"
    assert not any(l["type"] == "done" for l in lines)
    for blob in (out, err):
        for bad in (b"900000000099", b"anonAnonAnonXs", b"0anonFrAnon"):
            assert bad not in blob
    if scen in ("loginpage.json", "transient.json"):  # item halaman 1 tetap terkirim sebelum galat
        assert any(l["type"] == "item" for l in lines)


def test_process_bad_input_and_bad_secret():
    rc, out, _ = run_worker("search.json", {"query": "   "})
    assert rc == 13 and _lines(out)[-1]["level"] == "error"
    rc, out, err = run_worker("search.json", {"query": "banjir"}, secret="c_user=900000000099; xs=pendek")
    assert rc == 11 and b"900000000099" not in out + err


def test_process_ok_and_cancel():
    rc, out, _ = run_worker("search.json", {"query": "banjir jakarta", "limit": 100})
    lines = _lines(out)
    assert rc == 0 and lines[-1] == {"type": "done", "count": 6, "truncated": False}
    rc, out, _ = run_worker("search.json", {"query": "banjir jakarta", "limit": 100}, cancel_after_first=True)
    lines = _lines(out)
    assert rc == 0 and lines[-1]["type"] == "done" and lines[-1]["count"] <= 6


# ---------------------------------------------------------------- klien asli (tanpa jaringan)


def _real_client(tmp_path):
    import facebook as F

    req = W.Request(query="banjir", tmp_dir=str(tmp_path), secret=SECRET)
    return F, F.RealClient(req)


def test_real_client_cookie_memori_dan_filter_serp(tmp_path):
    from datetime import datetime, timezone

    F, c = _real_client(tmp_path)
    assert c.ctx.login and c.ctx.session.cookies.get("c_user", domain=".facebook.com") == "900000000099"
    assert not any(tmp_path.iterdir())  # cookie tidak pernah ditulis ke disk
    sent = {}

    def fake_post(op, ref, variables):
        sent.update(op=op, v=json.loads(json.dumps(variables)))

        class R:
            text = "{}"
        return R()

    c.ctx.post_graphql = fake_post
    since = datetime(2026, 11, 24, tzinfo=timezone.utc)
    until = datetime(2026, 12, 1, tzinfo=timezone.utc)
    c.search_page("banjir jakarta", "CUR", True, since, until)
    v = sent["v"]
    assert sent["op"] == W.OP_SEARCH and v["cursor"] == "CUR" and v["args"]["text"] == "banjir jakarta"
    f = [json.loads(x) for x in v["args"]["filters"]]
    assert [x["name"] for x in f] == ["merged_public_posts", "recent_posts", "creation_time"]
    assert json.loads(f[2]["args"]) == {"start_year": "2026", "start_month": "2026-11", "start_day": "2026-11-24",
                                        "end_year": "2026", "end_month": "2026-12", "end_day": "2026-12-01"}
    # VARIABLES kelas pustaka tidak ikut termutasi
    assert c._serp.VARIABLES["args"]["filters"] == []
    c.search_page("banjir", None, False, None, None)
    assert [json.loads(x)["name"] for x in sent["v"]["args"]["filters"]] == ["merged_public_posts"]


def test_real_client_hook_429_dan_redirect_login(tmp_path):
    F, c = _real_client(tmp_path)

    class R:
        def __init__(self, url, status=200, history=()):
            self.url, self.status_code, self.history = url, status, list(history)

    with pytest.raises(W.RateLimited):
        c._hook(R("https://web.facebook.com/api/graphql/", 429))
    with pytest.raises(W.AccountBlocked):
        c._hook(R("https://www.facebook.com/checkpoint/1501092823525282/", 200,
                  [R("https://www.facebook.com/", 302)]))
    with pytest.raises(W.AccountBlocked):
        c._hook(R("https://www.facebook.com/login/?next=x"))
    assert c._hook(R("https://web.facebook.com/api/graphql/")) is not None
    assert W.classify(W.AccountBlocked("x")).code == W.EXIT_ACCOUNT
    assert W.classify(W.RateLimited("x")).code == W.EXIT_RATE_LIMIT


def test_real_client_timeout_http(tmp_path):
    F, c = _real_client(tmp_path)
    assert c.ctx.session.request.keywords["timeout"] == F.RealClient.HTTP_TIMEOUT


def test_komentar_gagal_pesan_disensor():
    class C(fbfake.FakeClient):
        def comments_page(self, feedback_id, cursor):
            raise RuntimeError("gagal sesi 900000000099 fr 0anonFrAnon")

    c = C(scenario("deep.json"))
    logs: list = []
    W.run(c, W.Request(query="banjir jakarta", deep=True, secret=SECRET), lambda o: None, threading.Event(),
          lambda lvl, msg: logs.append(msg))
    assert logs and not any("900000000099" in m or "0anonFrAnon" in m for m in logs)
