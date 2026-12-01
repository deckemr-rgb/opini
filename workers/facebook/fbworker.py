"""Inti worker Facebook (facebook-gql-scraper) untuk kontrak JSONL v1 (docs/KONTRAK-WORKER.md).

Modul ini bebas I/O proses: ``run()`` menerima klien (``RealClient`` di facebook.py atau ``fbfake.FakeClient``
untuk test), fungsi ``emit`` (satu objek JSONL), dan ``threading.Event`` pembatalan.

Klien hanya mengembalikan TEKS respons GraphQL mentah. Penguraiannya SELALU memakai parser asli pustaka
(``consolidate_jsonl`` + ``parse_facebook_payload``), baik di produksi maupun di test, sehingga fixture tiruan
diuji terhadap struktur respons yang benar-benar dibaca pustaka.

ATURAN RAHASIA: nilai cookie (c_user, xs, fr, datr, …) TIDAK PERNAH masuk ke emit/log/exception yang dicetak.
Pesan galat pustaka selalu lewat ``scrub()``.
"""

from __future__ import annotations

import base64
import json
import random
import re
import threading
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any, Callable, Iterable, Optional
from urllib.parse import parse_qs, unquote, urlparse

COLLECTOR = "fbgql"
FB = "https://www.facebook.com"

EXIT_OK = 0
EXIT_RETRY = 1
EXIT_RATE_LIMIT = 10
EXIT_ACCOUNT = 11
EXIT_PLATFORM = 12
EXIT_BAD_INPUT = 13

# Batas sopan. SERP Facebook mengembalikan ±5 hasil per halaman (count=5 di pustaka).
MAX_PAGES = 40
MAX_PAGES_DEEP = 80
DEEP_POSTS_MAX = 15
DEEP_COMMENTS_PER_POST = 20
PAGE_DELAY = (1.5, 4.0)

OP_SEARCH = "SearchCometResultsPaginatedResultsQuery"
OP_COMMENTS = "CommentsListComponentsPaginationQuery"


class WorkerExit(Exception):
    """Galat terklasifikasi: code = kode exit, msg = alasan aman untuk manusia (tanpa rahasia)."""

    def __init__(self, code: int, msg: str):
        super().__init__(msg)
        self.code = code
        self.msg = msg


# ---------------------------------------------------------------------------------------------------------
# Request & cursor
# ---------------------------------------------------------------------------------------------------------


@dataclass
class Request:
    query: str
    sort_mode: str = "latest"
    limit: int = 100
    cursor: str = ""
    deep: bool = False
    since: Optional[datetime] = None
    until: Optional[datetime] = None
    tmp_dir: str = ""
    secret: str = ""


def _parse_time(v: Any) -> Optional[datetime]:
    if not v:
        return None
    if not isinstance(v, str):
        raise WorkerExit(EXIT_BAD_INPUT, "since/until harus string RFC3339")
    try:
        t = datetime.fromisoformat(v.strip().replace("Z", "+00:00"))
    except ValueError as exc:
        raise WorkerExit(EXIT_BAD_INPUT, f"since/until bukan RFC3339: {v!r}") from exc
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    return t.astimezone(timezone.utc)


def parse_request(obj: Any) -> Request:
    """Request kontrak (baris 1 stdin) → Request. Input buruk → WorkerExit(13)."""
    if not isinstance(obj, dict) or obj.get("type", "request") != "request":
        raise WorkerExit(EXIT_BAD_INPUT, "baris pertama stdin bukan request JSON")
    if obj.get("contract", 1) not in (1, None):
        raise WorkerExit(EXIT_BAD_INPUT, f"versi kontrak {obj.get('contract')} tidak didukung (worker v1)")
    query = " ".join(str(obj.get("variant") or obj.get("query") or "").split())
    if not query or not re.search(r"\w", query, re.UNICODE):
        raise WorkerExit(EXIT_BAD_INPUT, "query kosong/tidak berisi kata")
    if len(query) > 200:
        raise WorkerExit(EXIT_BAD_INPUT, "query terlalu panjang (maks 200 karakter)")
    try:
        limit = int(obj.get("limit") or 100)
    except (TypeError, ValueError) as exc:
        raise WorkerExit(EXIT_BAD_INPUT, "limit bukan bilangan") from exc
    acct = obj.get("account") or {}
    if not isinstance(acct, dict):
        raise WorkerExit(EXIT_BAD_INPUT, "account harus objek")
    req = Request(
        query=query,
        sort_mode=(obj.get("sort_mode") or "latest").strip().lower(),
        limit=max(1, limit),
        cursor=obj.get("cursor") or "",
        deep=bool(obj.get("deep")),
        since=_parse_time(obj.get("since")),
        until=_parse_time(obj.get("until")),
        tmp_dir=obj.get("tmp_dir") or "",
        secret=acct.get("secret") or "",
    )
    if req.since and req.until and req.since > req.until:
        raise WorkerExit(EXIT_BAD_INPUT, "since setelah until")
    return req


def encode_cursor(end_cursor: str) -> str:
    return json.dumps({"v": 1, "c": end_cursor}, separators=(",", ":"))


def decode_cursor(cursor: str) -> Optional[str]:
    if not cursor:
        return None
    try:
        c = json.loads(cursor)
        if not isinstance(c, dict) or c.get("v") != 1 or not isinstance(c.get("c"), str):
            raise ValueError("versi")
        return c["c"] or None
    except (ValueError, TypeError) as exc:
        raise WorkerExit(EXIT_BAD_INPUT, "cursor checkpoint tidak dikenali") from exc


# ---------------------------------------------------------------------------------------------------------
# Sesi akun (cookie Facebook)
# ---------------------------------------------------------------------------------------------------------


def _cookie_header(s: str) -> dict:
    s = s.strip()
    if s.lower().startswith("cookie:"):
        s = s[7:]
    out = {}
    for part in s.split(";"):
        if "=" in part:
            k, v = part.split("=", 1)
            out[k.strip()] = v.strip()
    return out


def _cookies_netscape(s: str) -> dict:
    out = {}
    for line in s.splitlines():
        line = line.strip()
        if line.startswith("#HttpOnly_"):
            line = line[len("#HttpOnly_"):]
        elif not line or line.startswith("#"):
            continue
        cols = line.split("\t")
        if len(cols) >= 7 and "facebook.com" in cols[0]:
            out[cols[5]] = cols[6]
    return out


def parse_secret(secret: str) -> dict:
    """Rahasia akun → dict cookie facebook.com. Format: ekspor cookie JSON (array/dict), cookies.txt
    Netscape, atau header ``Cookie: c_user=…; xs=…``. Wajib ada ``c_user`` (angka) dan ``xs``.
    Gagal → WorkerExit(11) tanpa menyebut isinya."""
    s = (secret or "").strip().lstrip("﻿")
    if not s:
        raise WorkerExit(EXIT_ACCOUNT, "akun facebook tanpa sesi (secret kosong)")
    cookies: dict = {}
    if s[:1] in "{[":
        try:
            obj = json.loads(s)
        except ValueError:
            obj = None
        if isinstance(obj, dict) and isinstance(obj.get("cookies"), (list, dict)):
            obj = obj["cookies"]
        if isinstance(obj, dict):
            cookies = {str(k): str(v) for k, v in obj.items() if isinstance(v, (str, int))}
        elif isinstance(obj, list):
            for c in obj:
                if isinstance(c, dict) and "name" in c and "value" in c:
                    if "facebook.com" in str(c.get("domain") or "facebook.com"):
                        cookies[str(c["name"])] = str(c["value"])
    elif "\t" in s:
        cookies = _cookies_netscape(s)
    elif "=" in s:
        cookies = _cookie_header(s)
    if not re.fullmatch(r"\d{5,20}", cookies.get("c_user", "").strip()) or len(cookies.get("xs", "")) < 10:
        raise WorkerExit(EXIT_ACCOUNT, "sesi facebook tidak dikenali (butuh cookie c_user dan xs dari browser yang login)")
    return cookies


def secret_fragments(secret: str) -> list[str]:
    """Potongan rahasia yang wajib disensor dari teks apa pun (nilai cookie mentah dan ter-decode)."""
    frags = set()
    try:
        cookies = parse_secret(secret)
    except WorkerExit:
        cookies = _cookie_header(secret or "") if "=" in (secret or "") else {}
    for v in cookies.values():
        if len(v) >= 6:
            frags.add(v)
            frags.add(unquote(v))
    return sorted((f for f in frags if f), key=len, reverse=True)


_XS_RE = re.compile(r"\b\d{1,3}(?:%3A|:)[A-Za-z0-9_\-]{10,}(?:(?:%3A|:)[A-Za-z0-9_\-]+)*")
_KV_RE = re.compile(r"\b(c_user|xs|fr|datr|sb|fb_dtsg|lsd|presence|i_user)=([^;\s&\"']+)", re.I)


def scrub(text: Any, frags: Iterable[str] = (), limit: int = 300) -> str:
    """Sensor rahasia dari teks (pesan galat pustaka) dan potong panjangnya."""
    t = str(text or "")
    for f in frags:
        t = t.replace(f, "[disensor]")
    t = _KV_RE.sub(lambda m: m.group(1) + "=[disensor]", t)
    t = _XS_RE.sub("[disensor]", t)
    return " ".join(t.split())[:limit]


# ---------------------------------------------------------------------------------------------------------
# Penguraian respons (parser asli pustaka)
# ---------------------------------------------------------------------------------------------------------


def parse_payload(text: str, expect_op: str) -> Optional[Any]:
    """Teks respons GraphQL → parsed_data (model pydantic pustaka). None = halaman kosong/tak ada hasil.

    HTML (halaman login/checkpoint) → 11; JSON yang dikenali pustaka sebagai operasi lain → 12."""
    from facebook_gql_scraper import consolidate_jsonl, parse_facebook_payload

    t = (text or "").lstrip()
    if t.startswith("<"):
        low = t[:20000].lower()
        if "checkpoint" in low or "login" in low or "log in" in low:
            raise WorkerExit(EXIT_ACCOUNT, "facebook mengembalikan halaman login/checkpoint (sesi tidak berlaku)")
        raise WorkerExit(EXIT_PLATFORM, "respons GraphQL facebook berupa HTML, bukan JSON")
    if t.startswith("for (;;);"):
        t = t[len("for (;;);"):]
    obj = consolidate_jsonl(t)
    if obj is None:
        raise WorkerExit(EXIT_PLATFORM, "respons GraphQL facebook bukan JSON yang dikenali")
    if isinstance(obj, dict) and obj.get("errors") and not obj.get("data"):
        raise WorkerExit(EXIT_PLATFORM, "GraphQL facebook mengembalikan errors tanpa data")
    parsed = parse_facebook_payload(obj)
    if parsed is None:
        return None
    if parsed.operation != expect_op:
        raise WorkerExit(EXIT_PLATFORM, f"struktur respons berubah: diharapkan {expect_op}, terbaca {parsed.operation}")
    return parsed.parsed_data


# ---------------------------------------------------------------------------------------------------------
# Pemetaan → item kontrak
# ---------------------------------------------------------------------------------------------------------


def _iso_epoch(ts: Any) -> tuple[str, str, Optional[datetime]]:
    try:
        t = datetime.fromtimestamp(int(ts), tz=timezone.utc)
    except (TypeError, ValueError, OverflowError, OSError):
        return "0001-01-01T00:00:00Z", "unknown", None
    if t.year < 2004:  # Facebook belum ada → nilai rusak
        return "0001-01-01T00:00:00Z", "unknown", None
    return t.strftime("%Y-%m-%dT%H:%M:%SZ"), "exact", t


def _s(v: Any) -> str:
    return "" if v is None else str(v)


def _abs_url(u: Any) -> str:
    u = _s(u).strip()
    return u if u.startswith("https://") or u.startswith("http://") else ""


def _fb_url(u: Any) -> str:
    """URL facebook.com dinormalkan ke https://www.facebook.com (web./m. → www.)."""
    u = _abs_url(u)
    if not u:
        return ""
    p = urlparse(u)
    host = (p.hostname or "").lower()
    if host != "facebook.com" and not host.endswith(".facebook.com"):
        return ""
    return p._replace(scheme="https", netloc="www.facebook.com").geturl()


def _handle_from_url(u: str, fallback_id: str) -> str:
    """Handle akun dari URL profil: /namapengguna → namapengguna; /profile.php?id=N → N."""
    if u:
        p = urlparse(u)
        if p.path.rstrip("/") == "/profile.php":
            pid = (parse_qs(p.query).get("id") or [""])[0]
            if pid:
                return pid
        seg = [x for x in p.path.split("/") if x]
        if seg and seg[0] not in ("people", "groups", "watch", "photo", "reel", "story.php", "permalink.php"):
            return seg[0]
        if len(seg) >= 3 and seg[0] == "people":
            return seg[2]
    return fallback_id


def _author(a: Optional[dict]) -> dict:
    a = a or {}
    aid = _s(a.get("id"))
    url = _fb_url(a.get("url"))
    out = {"handle": _handle_from_url(url, aid) if (url or aid) else ""}
    if aid:
        out["id"] = aid
    if a.get("display_name"):
        out["name"] = a["display_name"]
    if a.get("is_verified"):
        out["verified"] = True
    if _abs_url(a.get("profile_picture_url")):
        out["avatar_url"] = a["profile_picture_url"]
    if url:
        out["url"] = url
    elif out["handle"]:
        out["url"] = f"{FB}/{out['handle']}"
    return out


def _media_of(m: Optional[dict]) -> tuple[list[dict], Optional[float]]:
    """Satu media pustaka (photo/video/genericMedia*/sticker) → daftar media kontrak + durasi."""
    if not m:
        return [], None
    typ = m.get("type")
    out: list[dict] = []
    dur = None
    if typ == "photo" and _abs_url(m.get("image_url")):
        out.append({"type": "image", "url": m["image_url"]})
    elif typ == "video":
        if _abs_url(m.get("video_url")):
            out.append({"type": "video", "url": m["video_url"]})
        thumb = _abs_url(m.get("thumbnail_image_url")) or _abs_url(m.get("fallback_image_url"))
        if thumb:
            out.append({"type": "thumbnail", "url": thumb})
        dur = m.get("length_in_second")
    elif typ in ("genericMediaAnimatedImage", "sticker") and _abs_url(m.get("image_url")):
        out.append({"type": "image", "url": m["image_url"]})
    return out, dur


# raw: tanpa identitas akun (author → hanya id), tanpa token feedback.
_RAW_DROP = {"author", "feedback_id"}


def _raw(d: dict) -> dict:
    raw = {k: v for k, v in d.items() if k not in _RAW_DROP}
    if isinstance(raw.get("media_posts"), list):
        raw["media_posts"] = [{k: v for k, v in mp.items() if k not in _RAW_DROP} for mp in raw["media_posts"]]
    return raw


def post_to_item(d: dict) -> Optional[dict]:
    """Post/MediaPost pustaka (model_dump) → baris item kontrak. None bila tanpa teks (bukan opini)."""
    pid = _s(d.get("id"))
    if not pid:
        return None
    typ = d.get("type") or "post"
    text = _s(d.get("text")).strip()
    title = _s(d.get("title")).strip()
    if not text and not title:
        return None
    media: list[dict] = []
    dur = None
    if typ == "media_post":
        media, dur = _media_of(d.get("media"))
    else:
        for mp in d.get("media_posts") or []:
            ms, md = _media_of(mp.get("media"))
            media += ms
            dur = dur if dur is not None else md
        for att in d.get("attachments") or []:
            media += _media_of(att)[0]
    url = _fb_url(d.get("url"))
    if not url:
        if typ == "media_post":
            kind = (d.get("media") or {}).get("type")
            url = f"{FB}/watch/?v={pid}" if kind == "video" else f"{FB}/photo/?fbid={pid}"
        else:
            url = f"{FB}/{pid}"
    created, prec, _ = _iso_epoch(d.get("creation_time"))
    metrics = {}
    for k, src in (("like", "reaction_count"), ("comment", "comments_count"), ("share", "share_count")):
        if isinstance(d.get(src), int):
            metrics[k] = d[src]
    item = {
        "type": "item",
        "native_id": pid,
        "url": url,
        "url_public": url,
        "author": _author(d.get("author")),
        "title": title,
        "text": text or title,
        "text_origin": "",
        "created_at": created,
        "created_at_precision": prec,
        "parent_id": "",
        "match_type": "keyword_match",
        "metrics": metrics,
        "media": media,
        "collector": COLLECTOR,
        "raw": _raw(d),
    }
    img = next((m["url"] for m in media if m["type"] in ("image", "thumbnail")), "")
    if img:
        item["image_url"] = img
    if isinstance(dur, (int, float)) and dur > 0:
        item["duration_s"] = int(round(dur))
    return item


def comment_to_item(c: dict, post_item: dict) -> Optional[dict]:
    """Komentar pustaka → item reply_context (parent_id = native_id post)."""
    cid = _s(c.get("id"))
    text = _s(c.get("text")).strip()
    if not cid or not text:
        return None
    media: list[dict] = []
    for att in c.get("attachments") or []:
        media += _media_of(att)[0]
    created, prec, _ = _iso_epoch(c.get("creation_time"))
    parent = post_item["native_id"]
    sep = "&" if "?" in post_item["url"] else "?"
    url = f"{post_item['url']}{sep}comment_id={cid}"
    metrics = {}
    if isinstance(c.get("reaction_count"), int):
        metrics["like"] = c["reaction_count"]
    if isinstance(c.get("reply_count"), int):
        metrics["comment"] = c["reply_count"]
    return {
        "type": "item",
        "native_id": cid,
        "url": url,
        "url_public": url,
        "author": _author(c.get("author")),
        "title": "",
        "text": text,
        "text_origin": "",
        "created_at": created,
        "created_at_precision": prec,
        "parent_id": parent,
        "match_type": "reply_context",
        "metrics": metrics,
        "media": media,
        "collector": COLLECTOR,
        "raw": {k: v for k, v in c.items() if k not in ("author", "feedback_id", "reply_expansion_token", "parent_comment")},
    }


def feedback_id_for(post_id: str) -> str:
    """ID feedback GraphQL post = base64("feedback:<post_id>") (lihat PostBase._feedback_id pustaka)."""
    return base64.b64encode(f"feedback:{post_id}".encode()).decode()


# ---------------------------------------------------------------------------------------------------------
# Klasifikasi galat → kode exit
# ---------------------------------------------------------------------------------------------------------


class RateLimited(Exception):
    """HTTP 429 / pembatasan (dideteksi hook respons klien asli)."""


class AccountBlocked(Exception):
    """Akun dialihkan ke checkpoint/login (dideteksi hook respons klien asli)."""


_RATE = {"RateLimitExceededError", "EmptyNodeError", "RateLimited"}
_ACCOUNT = {"SessionExpiredError", "LoginRequiredError", "DtsgTokenFetchError", "DtsgTokenStillInvalidError",
            "AccountBlocked"}
_PLATFORM = {"SchemaChangedError", "DocIdStillInvalidError", "LsdTokenFetchError", "LookupError", "ValidationError",
             "KeyError", "JSONDecodeError", "TypeError", "AttributeError", "NotFacebookProfileException"}
_INPUT = {"InvalidUsageError", "InvalidIdTypeError"}


def _mro(exc: BaseException) -> set:
    return {c.__name__ for c in type(exc).__mro__}


def classify(exc: BaseException, frags: Iterable[str] = ()) -> WorkerExit:
    if isinstance(exc, WorkerExit):
        return WorkerExit(exc.code, scrub(exc.msg, frags))
    names = _mro(exc)
    msg = scrub(f"{type(exc).__name__}: {exc}", frags)
    if names & _INPUT:
        return WorkerExit(EXIT_BAD_INPUT, f"input ditolak pustaka: {msg}")
    if names & _RATE:
        return WorkerExit(EXIT_RATE_LIMIT, f"facebook membatasi permintaan: {msg}")
    if names & _ACCOUNT:
        return WorkerExit(EXIT_ACCOUNT, f"sesi/akun facebook bermasalah: {msg}")
    if names & _PLATFORM or any("MiniRacer" in n or n.startswith("JS") for n in names):
        return WorkerExit(EXIT_PLATFORM, f"GraphQL facebook berubah: {msg}")
    status = getattr(getattr(exc, "response", None), "status_code", None)
    if status == 429:
        return WorkerExit(EXIT_RATE_LIMIT, f"facebook membatasi permintaan (HTTP 429): {msg}")
    if status in (401, 403):
        return WorkerExit(EXIT_ACCOUNT, f"facebook menolak sesi (HTTP {status}): {msg}")
    return WorkerExit(EXIT_RETRY, f"galat sementara: {msg}")


# ---------------------------------------------------------------------------------------------------------
# Run
# ---------------------------------------------------------------------------------------------------------


@dataclass
class Result:
    count: int = 0
    truncated: bool = False


def _sleep(cancel: threading.Event) -> None:
    lo, hi = PAGE_DELAY
    if hi > 0:
        cancel.wait(random.uniform(lo, hi))


def run(client: Any, req: Request, emit: Callable[[dict], None], cancel: threading.Event,
        log: Callable[[str, str], None] = lambda lvl, msg: None) -> Result:
    """Cari post publik ``req.query`` lewat SERP Facebook, halaman demi halaman.

    - sort_mode ``latest`` → filter "recent_posts" (terbaru), selain itu relevansi (top).
    - since/until disaring di worker (filter tanggal server tidak dijamin); mode latest berhenti bila satu
      halaman penuh lebih tua dari since.
    - checkpoint setelah tiap halaman; limit tercapai → truncated.
    - deep: maks DEEP_COMMENTS_PER_POST komentar untuk maks DEEP_POSTS_MAX post → item reply_context.
    """
    res = Result()
    recent = req.sort_mode in ("latest", "recent", "terbaru")
    cursor = decode_cursor(req.cursor)
    seen: set[str] = set()
    deep_done = 0
    max_pages = MAX_PAGES_DEEP if req.deep else MAX_PAGES
    keyword = 0
    for page_no in range(max_pages):
        if cancel.is_set():
            res.truncated = True
            return res
        if page_no:
            _sleep(cancel)
            if cancel.is_set():
                res.truncated = True
                return res
        text = client.search_page(req.query, cursor, recent, req.since, req.until)
        page = parse_payload(text, OP_SEARCH)
        if page is None:
            return res
        posts = [p.model_dump(exclude_none=True) for p in page.posts]
        nxt = page.page_info.end_cursor if page.page_info.has_next_page else None
        older = 0
        dated = 0
        for d in posts:
            it = post_to_item(d)
            if it is None or it["native_id"] in seen:
                continue
            seen.add(it["native_id"])
            _, prec, t = _iso_epoch(d.get("creation_time"))
            if t is not None:
                dated += 1
                if req.since and t < req.since:
                    older += 1
                    continue
                if req.until and t >= req.until:
                    continue
            emit(it)
            res.count += 1
            keyword += 1
            if req.deep and deep_done < DEEP_POSTS_MAX and (d.get("comments_count") or 0) > 0 and d.get("type") == "post":
                deep_done += 1
                res.count += _emit_comments(client, it, req, emit, seen, cancel, log)
            if keyword >= req.limit:
                if nxt:
                    emit({"type": "checkpoint", "cursor": encode_cursor(nxt)})
                res.truncated = True
                return res
            if cancel.is_set():
                break
        if nxt:
            emit({"type": "checkpoint", "cursor": encode_cursor(nxt)})
        if cancel.is_set():
            res.truncated = bool(nxt)
            return res
        if not nxt:
            return res
        if recent and req.since and dated and older == dated:
            log("info", "halaman terbaru sudah lebih tua dari since; berhenti")
            return res
        cursor = nxt
    res.truncated = True
    log("info", f"batas {max_pages} halaman tercapai")
    return res


def _emit_comments(client: Any, post: dict, req: Request, emit: Callable[[dict], None], seen: set,
                   cancel: threading.Event, log: Callable[[str, str], None]) -> int:
    n = 0
    try:
        _sleep(cancel)
        page = parse_payload(client.comments_page(feedback_id_for(post["native_id"]), None), OP_COMMENTS)
    except Exception as exc:  # noqa: BLE001
        w = classify(exc, secret_fragments(req.secret))  # pesan pustaka bisa memuat nilai cookie
        if w.code in (EXIT_PLATFORM, EXIT_RETRY):  # komentar gagal tidak menggagalkan post
            log("warn", f"komentar post dilewati: {w.msg}")
            return 0
        raise w from exc
    if page is None:
        return 0
    for c in page.comments[:DEEP_COMMENTS_PER_POST]:
        it = comment_to_item(c.model_dump(exclude_none=True), post)
        if it is None or it["native_id"] in seen:
            continue
        seen.add(it["native_id"])
        emit(it)
        n += 1
    return n

