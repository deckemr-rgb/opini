"""Test unit pemetaan respons→item dan test proses worker (kode exit) dengan klien tiruan. Tanpa jaringan."""

import json
import os
import subprocess
import sys
import threading
from datetime import datetime, timezone

import pytest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, ROOT)

import igfake  # noqa: E402
import igworker as W  # noqa: E402

SC = os.path.join(HERE, "scenarios")
SID = "1234567890%3AabcdefGHIJKL%3A12%3AAYdummyDummyDummy"
SECRET = json.dumps([{"name": "sessionid", "value": SID, "domain": ".instagram.com"},
                     {"name": "csrftoken", "value": "csrfDummyDummy123", "domain": ".instagram.com"}])


def scenario(name):
    return os.path.join(SC, name)


def collect(name, **kw):
    req = W.Request(query=kw.pop("query", "#banjirjakarta"), secret=SECRET, **kw)
    out = []
    cl = igfake.FakeClient.from_file(scenario(name), req)
    old = W.PAGE_DELAY
    W.PAGE_DELAY = (0.0, 0.0)
    try:
        res = W.run(cl, req, out.append, threading.Event())
    finally:
        W.PAGE_DELAY = old
    return res, out


def items(lines):
    return [x for x in lines if x["type"] == "item"]


# --------------------------------------------------------------------------------------------- pemetaan


def test_hashtag_mapping_fields():
    res, out = collect("hashtag.json", limit=100)
    its = items(out)
    assert res.count == len(its) == 5  # 6 media, 1 duplikat lintas halaman
    assert res.truncated is False
    for it in its:
        assert it["native_id"] and it["url"] == f"https://www.instagram.com/p/{it['raw']['code']}/"
        assert it["url_public"] == it["url"]
        assert it["author"]["handle"].startswith("akun_ig_")
        assert it["created_at"].endswith("Z")
        datetime.strptime(it["created_at"], "%Y-%m-%dT%H:%M:%SZ")
        assert it["created_at_precision"] == "exact"
        assert it["match_type"] == "keyword_match"
        assert it["collector"] == "instagrapi"
        assert it["text_origin"] == "caption"
        for m in it["media"]:
            assert m["type"] in ("image", "video", "thumbnail") and m["url"].startswith("https://")
        # privasi: raw tidak membawa identitas akun
        assert "user" not in it["raw"] and "usertags" not in it["raw"]
        assert "akun_ig_" not in json.dumps(it["raw"])
    by = {it["raw"]["code"]: it for it in its}
    photo, clip, album = by["DAnon000001"], by["DAnon000002"], by["DAnon000003"]
    assert photo["media"] == [{"type": "image", "url": "https://scontent.cdninstagram.example/v/t51/p1_1080.jpg"}]
    assert photo["metrics"] == {"like": 120, "comment": 14}
    assert photo["created_at"] == "2025-11-30T07:50:00Z"
    assert clip["media"][0] == {"type": "video", "url": "https://scontent.cdninstagram.example/o1/v/t16/c2_720.mp4"}
    assert clip["metrics"]["view"] == 3400 * 37 and clip["duration_s"] == 31
    assert [m["type"] for m in album["media"]] == ["image", "video", "thumbnail"]
    assert album["image_url"].endswith("a3_1_1080.jpg")
    assert "ꦧꦚ꧀ꦗꦶꦂ" in album["text"] and "🙏" in album["text"]
    assert by["DAnon000005"]["author"]["verified"] is True
    assert by["DAnon000005"]["author"]["url"] == "https://www.instagram.com/akun_ig_05/"


def test_checkpoints_and_limit():
    res, out = collect("hashtag.json", limit=2)
    assert res.count == 2 and res.truncated is True
    assert out[-1]["type"] == "checkpoint"
    cur = out[-1]["cursor"]
    assert W.decode_cursor(cur)[0] == 0 and W.decode_cursor(cur)[1]  # halaman berikut
    # lanjut dari checkpoint → halaman 2 saja
    res2, out2 = collect("hashtag.json", limit=100, cursor=cur)
    assert [i["raw"]["code"] for i in items(out2)] == ["DAnon000004", "DAnon000005", "DAnon000002"]


def test_since_until_filter():
    since = datetime(2025, 11, 30, 6, 30, tzinfo=timezone.utc)
    res, out = collect("hashtag.json", limit=100, since=since)
    codes = {i["raw"]["code"] for i in items(out)}
    assert codes == {"DAnon000001", "DAnon000002", "DAnon000003"}


def test_deep_comments_reply_context():
    res, out = collect("hashtag.json", limit=100, deep=True)
    rc = [i for i in items(out) if i["match_type"] == "reply_context"]
    assert rc and all(i["parent_id"] for i in rc)
    assert rc[0]["url"].startswith("https://www.instagram.com/p/DAnon") and "/c/" in rc[0]["url"]
    assert len({i["native_id"] for i in rc}) == 2  # dedup komentar yang sama antarpost


def test_keyword_reels_then_hashtag():
    res, out = collect("reels.json", query="banjir jakarta", limit=100)
    codes = [i["raw"]["code"] for i in items(out)]
    assert codes == ["DAnon000006", "DAnon000007", "DAnon000008", "DAnon000009"]
    assert any(x["type"] == "checkpoint" and W.decode_cursor(x["cursor"])[0] == 1 for x in out)


def test_top_posts_supply_results_when_keyword_sources_empty():
    with open(scenario("hashtag.json"), encoding="utf-8") as file:
        media = json.load(file)["tag_pages"][0]["sections"][0]["layout_content"]["medias"][0]["media"]
    client = igfake.FakeClient({"top_posts": [media, media]})
    out = []
    res = W.run(client, W.Request(query="presiden"), out.append, threading.Event())
    assert res.count == 1
    assert items(out)[0]["raw"]["code"] == media["code"]


def test_plan_phases():
    assert W.plan_phases("#BanjirJakarta") == [{"kind": "tag", "tag": "banjirjakarta"}]
    assert W.plan_phases("pemilu") == [{"kind": "tag", "tag": "pemilu"}, {"kind": "reels", "q": "pemilu"}, {"kind": "top_posts", "q": "pemilu"}]
    assert W.plan_phases("banjir jakarta")[0] == {"kind": "reels", "q": "banjir jakarta"}
    assert W.plan_phases("banjir jakarta")[1] == {"kind": "tag", "tag": "banjirjakarta"}
    with pytest.raises(W.WorkerExit) as e:
        W.plan_phases("#!!")
    assert e.value.code == 13


@pytest.mark.parametrize("secret,sid", [
    (SECRET, "1234567890:abcdefGHIJKL:12:AYdummyDummyDummy"),
    ("Cookie: csrftoken=x; sessionid=" + SID + "; ds_user_id=1234567890", "1234567890:abcdefGHIJKL:12:AYdummyDummyDummy"),
    ("# Netscape HTTP Cookie File\n.instagram.com\tTRUE\t/\tTRUE\t0\tsessionid\t" + SID + "\n",
     "1234567890:abcdefGHIJKL:12:AYdummyDummyDummy"),
    (SID, "1234567890:abcdefGHIJKL:12:AYdummyDummyDummy"),
])
def test_parse_secret_formats(secret, sid):
    assert W.parse_secret(secret).sessionid == sid


def test_parse_secret_settings_and_invalid():
    s = W.parse_secret(json.dumps({"uuids": {"uuid": "x"}, "authorization_data": {"sessionid": SID}}))
    assert s.settings is not None
    for bad in ("", "halo", "[]", '{"c_user":"1"}'):
        with pytest.raises(W.WorkerExit) as e:
            W.parse_secret(bad)
        assert e.value.code == 11 and SID not in e.value.msg


def test_scrub_removes_secrets():
    frags = W.secret_fragments(SECRET)
    msg = f"bad request sessionid={SID} raw 1234567890:abcdefGHIJKL:12:AYdummyDummyDummy Bearer IGT:2:abcDEF=="
    out = W.scrub(msg, frags)
    assert "AYdummy" not in out and "IGT:2" not in out and "[disensor]" in out


@pytest.mark.parametrize("exc,code", [
    ("RateLimitError", 10), ("PleaseWaitFewMinutes", 10), ("ClientThrottledError", 10),
    ("LoginRequired", 11), ("ChallengeRequired", 11), ("FeedbackRequired", 11), ("ClientUnauthorizedError", 11),
    ("ClientJSONDecodeError", 12), ("ValidationError", 12), ("KeyError", 12),
    ("ClientConnectionError", 1), ("ClientRequestTimeout", 1),
])
def test_classify(exc, code):
    assert W.classify(igfake._exc(exc, "x")).code == code


def test_bad_request_inputs():
    for obj in (None, {"type": "cancel"}, {"type": "request", "query": "  "}, {"type": "request", "query": "a", "contract": 2},
                {"type": "request", "query": "a", "since": "kemarin"}):
        with pytest.raises(W.WorkerExit) as e:
            W.parse_request(obj)
        assert e.value.code == 13
    r = W.parse_request({"type": "request", "query": "q", "variant": "v", "since": "2026-11-24T00:00:00Z"})
    assert r.query == "v" and r.since == datetime(2026, 11, 24, tzinfo=timezone.utc)
    with pytest.raises(W.WorkerExit) as e:
        W.decode_cursor("bukan-json")
    assert e.value.code == 13


# --------------------------------------------------------------------------------------------- proses


PY = sys.executable


def run_worker(scen, req=None, secret=SECRET, cancel_after=None, timeout=60):
    env = dict(os.environ, OPINI_IG_FAKE=scenario(scen), PYTHONUTF8="1")
    r = {"type": "request", "contract": 1, "platform": "instagram", "collector": "instagrapi", "run_id": 7,
         "query": "#banjirjakarta", "limit": 100, "tmp_dir": os.environ.get("TEMP", ""),
         "account": {"id": 1, "label": "r1", "secret": secret}}
    r.update(req or {})
    p = subprocess.Popen([PY, "-I", "-X", "utf8", "-u", os.path.join(ROOT, "instagram.py")], env=env,
                         stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    p.stdin.write((json.dumps(r) + "\n").encode())
    p.stdin.flush()
    if cancel_after is not None:
        p.stdin.write(b'{"type":"cancel"}\n')
        p.stdin.flush()
    out, err = _wait_then_close(p, timeout)
    lines = [json.loads(x) for x in out.decode("utf-8").splitlines() if x.strip()]
    return p.returncode, lines, err.decode("utf-8", "replace")


def _wait_then_close(p, timeout):
    # stdin dibiarkan terbuka sampai worker selesai (seperti runner); stdout/stderr dikuras di thread.
    buf = {}

    def drain(name, f):
        buf[name] = f.read()

    ts = [threading.Thread(target=drain, args=(n, f)) for n, f in (("out", p.stdout), ("err", p.stderr))]
    for t in ts:
        t.start()
    try:
        p.wait(timeout=timeout)
    finally:
        if p.poll() is None:
            p.kill()
        p.stdin.close()
        for t in ts:
            t.join(10)
    return buf.get("out", b""), buf.get("err", b"")


def test_process_ok_utf8_and_done():
    code, lines, err = run_worker("hashtag.json")
    assert code == 0, err
    assert lines[-1] == {"type": "done", "count": 5, "truncated": False}
    assert SID not in err and "AYdummy" not in json.dumps(lines)


@pytest.mark.parametrize("scen,code", [
    ("ratelimit.json", 10), ("checkpoint.json", 11), ("loginrequired.json", 11), ("schema.json", 12),
    ("transient.json", 1),
])
def test_process_exit_codes(scen, code):
    rc, lines, err = run_worker(scen)
    assert rc == code, (lines, err)
    assert lines[-1]["type"] == "log" and lines[-1]["level"] == "error"
    assert all(x["type"] != "done" for x in lines)
    assert "AYdummy" not in err and "AYdummy" not in json.dumps(lines)


def test_process_items_kept_before_error():
    rc, lines, _ = run_worker("loginrequired.json")
    assert rc == 11 and len(items(lines)) == 3
    assert any(x["type"] == "checkpoint" for x in lines)


def test_process_notfound_is_empty_done():
    rc, lines, _ = run_worker("notfound.json")
    assert rc == 0 and lines[-1] == {"type": "done", "count": 0, "truncated": False}


def test_process_bad_input_and_bad_secret():
    rc, lines, _ = run_worker("hashtag.json", req={"query": ""})
    assert rc == 13
    rc, lines, err = run_worker("hashtag.json", secret="Cookie: c_user=1; xs=rahasiaFacebookPanjang")
    assert rc == 11 and "rahasiaFacebook" not in err + json.dumps(lines)


def test_process_cancel():
    rc, lines, _ = run_worker("hashtag.json", cancel_after=0)
    assert rc == 0 and lines[-1]["type"] == "done"


def test_process_cursor_past_last_phase_single_done():
    # Cursor fase di luar rencana (mis. checkpoint "fase berikut" setelah limit pada fase terakhir):
    # worker harus selesai dengan TEPAT satu baris done, dan done adalah baris terakhir.
    code, lines, err = run_worker("hashtag.json", req={"cursor": W.encode_cursor(1, None)})
    assert code == 0, err
    dones = [x for x in lines if x["type"] == "done"]
    assert len(dones) == 1 and lines[-1]["type"] == "done", lines
