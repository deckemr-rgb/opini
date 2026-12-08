"""Inti worker Instagram (instagrapi) untuk kontrak JSONL v1 (docs/KONTRAK-WORKER.md).

Modul ini sengaja bebas I/O proses: ``run()`` menerima klien (instagrapi.Client asli atau tiruan untuk test),
fungsi ``emit`` untuk menulis satu objek JSONL, dan ``threading.Event`` pembatalan. Pemetaan respons pustaka
→ item, deteksi format sesi, dan klasifikasi galat → kode exit ada di sini agar bisa diuji tanpa jaringan.

ATURAN RAHASIA: nilai sesi/cookie TIDAK PERNAH masuk ke emit/log/exception yang dicetak. Pesan galat
pustaka selalu lewat ``scrub()`` sebelum ditulis.
"""

from __future__ import annotations

import json
import random
import re
import threading
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Callable, Iterable, Optional
from urllib.parse import unquote

COLLECTOR = "instagrapi"
IG = "https://www.instagram.com"

# Kode exit kontrak (KONSEP §5).
EXIT_OK = 0
EXIT_RETRY = 1
EXIT_RATE_LIMIT = 10
EXIT_ACCOUNT = 11
EXIT_PLATFORM = 12
EXIT_BAD_INPUT = 13

# Batas sopan: komentar per post dalam mode deep, jeda antarhalaman (detik).
DEEP_COMMENTS_PER_MEDIA = 20
DEEP_COMMENT_MEDIA_MAX = 15
PAGE_DELAY = (1.5, 4.0)
PAGE_SIZE = 30


class WorkerExit(Exception):
    """Galat yang sudah diklasifikasi: code = kode exit, msg = alasan aman untuk manusia (tanpa rahasia)."""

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
    account_label: str = ""


def _parse_time(v: Any) -> Optional[datetime]:
    if not v:
        return None
    if not isinstance(v, str):
        raise WorkerExit(EXIT_BAD_INPUT, "since/until harus string RFC3339")
    s = v.strip().replace("Z", "+00:00")
    try:
        t = datetime.fromisoformat(s)
    except ValueError as exc:
        raise WorkerExit(EXIT_BAD_INPUT, f"since/until bukan RFC3339: {v!r}") from exc
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    return t.astimezone(timezone.utc)


def parse_request(obj: Any) -> Request:
    """Request kontrak (baris 1 stdin) → Request. Input buruk → WorkerExit(13)."""
    if not isinstance(obj, dict) or obj.get("type", "request") != "request":
        raise WorkerExit(EXIT_BAD_INPUT, "baris pertama stdin bukan request JSON")
    contract = obj.get("contract", 1)
    if contract not in (1, None):
        raise WorkerExit(EXIT_BAD_INPUT, f"versi kontrak {contract} tidak didukung (worker v1)")
    query = (obj.get("variant") or obj.get("query") or "").strip()
    if not query:
        raise WorkerExit(EXIT_BAD_INPUT, "query kosong")
    try:
        limit = int(obj.get("limit") or 100)
    except (TypeError, ValueError) as exc:
        raise WorkerExit(EXIT_BAD_INPUT, "limit bukan bilangan") from exc
    acct = obj.get("account") or {}
    if not isinstance(acct, dict):
        raise WorkerExit(EXIT_BAD_INPUT, "account harus objek")
    return Request(
        query=query,
        sort_mode=(obj.get("sort_mode") or "latest").strip().lower(),
        limit=max(1, limit),
        cursor=obj.get("cursor") or "",
        deep=bool(obj.get("deep")),
        since=_parse_time(obj.get("since")),
        until=_parse_time(obj.get("until")),
        tmp_dir=obj.get("tmp_dir") or "",
        secret=acct.get("secret") or "",
        account_label=acct.get("label") or "",
    )


_TAG_STRIP = re.compile(r"[^\w]+", re.UNICODE)


def plan_phases(query: str) -> list[dict]:
    """Tag eksplisit hanya memakai feed hashtag. Untuk kata kunci, pertahankan urutan
    sumber dan indeks cursor lama, lalu lengkapi hasil dari halaman pertama Top.
    """
    q = query.strip()
    words = q.split()
    if q.startswith("#") or len(words) == 1:
        tag = _TAG_STRIP.sub("", q.lstrip("#")).lower()
        if not tag:
            raise WorkerExit(EXIT_BAD_INPUT, f"hashtag tidak sah: {query!r}")
        phases = [{"kind": "tag", "tag": tag}]
        if not q.startswith("#"):
            phases.extend([{"kind": "reels", "q": q}, {"kind": "top_posts", "q": q}])
        return phases
    phases: list[dict] = [{"kind": "reels", "q": q}]
    tag = _TAG_STRIP.sub("", "".join(words)).lower()
    if tag:
        phases.append({"kind": "tag", "tag": tag})
    phases.append({"kind": "top_posts", "q": q})
    return phases


def encode_cursor(phase: int, max_id: Optional[str]) -> str:
    return json.dumps({"v": 1, "phase": phase, "max_id": max_id or ""}, separators=(",", ":"))


def decode_cursor(cursor: str) -> tuple[int, Optional[str]]:
    if not cursor:
        return 0, None
    try:
        c = json.loads(cursor)
        if not isinstance(c, dict) or c.get("v") != 1:
            raise ValueError("versi")
        return int(c.get("phase", 0)), (c.get("max_id") or None)
    except (ValueError, TypeError) as exc:
        raise WorkerExit(EXIT_BAD_INPUT, "cursor checkpoint tidak dikenali") from exc


# ---------------------------------------------------------------------------------------------------------
# Sesi akun
# ---------------------------------------------------------------------------------------------------------


@dataclass
class Session:
    """Sesi hasil deteksi format: settings (dump_settings instagrapi) ATAU sessionid (+cookie lain)."""

    settings: Optional[dict] = None
    sessionid: str = ""
    cookies: dict = field(default_factory=dict)


def _cookie_pairs_header(s: str) -> dict:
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
        if len(cols) >= 7 and "instagram.com" in cols[0]:
            out[cols[5]] = cols[6]
    return out


def parse_secret(secret: str) -> Session:
    """Deteksi format rahasia akun (lihat KONTRAK-WORKER §2). Gagal → WorkerExit(11) tanpa menyebut isinya."""
    s = (secret or "").strip().lstrip("﻿")
    if not s:
        raise WorkerExit(EXIT_ACCOUNT, "akun instagram tanpa sesi (secret kosong)")
    cookies: dict = {}
    if s[:1] in "{[":
        try:
            obj = json.loads(s)
        except ValueError:
            obj = None
        if isinstance(obj, dict):
            if any(k in obj for k in ("authorization_data", "uuids", "device_settings")):
                return Session(settings=obj)
            if isinstance(obj.get("cookies"), dict):
                cookies = {str(k): str(v) for k, v in obj["cookies"].items()}
            else:
                cookies = {str(k): str(v) for k, v in obj.items() if isinstance(v, (str, int))}
        elif isinstance(obj, list):
            for c in obj:
                if isinstance(c, dict) and "name" in c and "value" in c:
                    dom = str(c.get("domain") or "instagram.com")
                    if "instagram.com" in dom:
                        cookies[str(c["name"])] = str(c["value"])
    elif "\t" in s:
        cookies = _cookies_netscape(s)
    elif "=" in s:
        cookies = _cookie_pairs_header(s)
    else:
        cookies = {"sessionid": s}
    sid = unquote(cookies.get("sessionid", "")).strip()
    if not re.match(r"^\d+:", sid) or len(sid) <= 30:
        raise WorkerExit(EXIT_ACCOUNT, "sesi instagram tidak dikenali (butuh cookie sessionid atau dump_settings instagrapi)")
    return Session(sessionid=sid, cookies=cookies)


def secret_fragments(secret: str) -> list[str]:
    """Potongan rahasia yang wajib disensor dari teks apa pun (sessionid mentah & ter-encode, token)."""
    frags = set()
    try:
        sess = parse_secret(secret)
    except WorkerExit:
        sess = None
    if sess:
        if sess.sessionid:
            frags.add(sess.sessionid)
        for k, v in sess.cookies.items():
            if len(v) >= 12:
                frags.add(v)
                frags.add(unquote(v))
        if sess.settings:
            auth = sess.settings.get("authorization_data") or {}
            for v in list(auth.values()) + list((sess.settings.get("cookies") or {}).values()):
                if isinstance(v, str) and len(v) >= 12:
                    frags.add(v)
    return sorted((f for f in frags if f), key=len, reverse=True)


_SID_RE = re.compile(r"\d{5,}(?:%3A|:)[A-Za-z0-9%_\-:]{8,}")
_BEARER_RE = re.compile(r"(Bearer\s+IGT:[^\s\"']+|IGT:2:[A-Za-z0-9=+/_\-]+)")


def scrub(text: str, frags: Iterable[str] = (), limit: int = 300) -> str:
    """Sensor rahasia dari teks (pesan galat pustaka) dan potong panjangnya."""
    t = str(text or "")
    for f in frags:
        t = t.replace(f, "[disensor]")
    t = _BEARER_RE.sub("[disensor]", t)
    t = _SID_RE.sub("[disensor]", t)
    t = " ".join(t.split())
    return t[:limit]


# ---------------------------------------------------------------------------------------------------------
# Pemetaan respons → item
# ---------------------------------------------------------------------------------------------------------


def _iso(t: Optional[datetime]) -> str:
    if t is None:
        return "0001-01-01T00:00:00Z"
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    return t.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _s(v: Any) -> str:
    return "" if v is None else str(v)


def _author(user: Any) -> dict:
    if user is None:
        return {"handle": ""}
    handle = _s(getattr(user, "username", ""))
    a = {"handle": handle, "id": _s(getattr(user, "pk", ""))}
    name = getattr(user, "full_name", "") or ""
    if name:
        a["name"] = name
    if getattr(user, "is_verified", None):
        a["verified"] = True
    pic = getattr(user, "profile_pic_url", None)
    if pic:
        a["avatar_url"] = str(pic)
    if handle:
        a["url"] = f"{IG}/{handle}/"
    return {k: v for k, v in a.items() if v not in ("", None)} | {"handle": handle}


def _https(u: Any) -> str:
    u = _s(u)
    return u if u.startswith("https://") or u.startswith("http://") else ""


# Field Media yang dibuang dari raw: identitas akun lain (privasi), dan blok besar yang tidak berguna untuk audit.
_RAW_DROP = {
    "user", "usertags", "coauthor_producers", "sponsor_tags", "comments_preview", "hoisted_comments",
    "image_versions2", "dash_info", "clips_music_attribution_info", "clips_metadata", "crosspost_metadata",
    "resources", "has_liked", "viewer_can_reshare", "viewer_has_saved", "commenting_disabled_for_viewer",
}


def media_raw(m: Any) -> dict:
    try:
        d = m.model_dump(mode="json")
    except AttributeError:
        d = dict(m.__dict__)
    raw = {k: v for k, v in d.items() if k not in _RAW_DROP}
    loc = d.get("location")
    if isinstance(loc, dict):
        raw["location"] = {k: loc.get(k) for k in ("pk", "name", "lat", "lng") if loc.get(k) is not None}
    raw["resource_count"] = len(getattr(m, "resources", []) or [])
    return raw


def media_to_item(m: Any, match_type: str = "keyword_match") -> dict:
    """instagrapi.types.Media → baris item kontrak."""
    code = _s(m.code)
    url = f"{IG}/p/{code}/"
    mt = int(getattr(m, "media_type", 0) or 0)
    media: list[dict] = []
    thumb = _https(getattr(m, "thumbnail_url", None))
    video = _https(getattr(m, "video_url", None))
    if mt == 8:
        for r in getattr(m, "resources", []) or []:
            rv, rt = _https(getattr(r, "video_url", None)), _https(getattr(r, "thumbnail_url", None))
            if rv:
                media.append({"type": "video", "url": rv})
                if rt:
                    media.append({"type": "thumbnail", "url": rt})
            elif rt:
                media.append({"type": "image", "url": rt})
    elif video:
        media.append({"type": "video", "url": video})
        if thumb:
            media.append({"type": "thumbnail", "url": thumb})
    elif thumb:
        media.append({"type": "image", "url": thumb})
    image_url = thumb or next((x["url"] for x in media if x["type"] in ("image", "thumbnail")), "")
    metrics = {"like": int(getattr(m, "like_count", 0) or 0), "comment": int(getattr(m, "comment_count", 0) or 0)}
    views = int(getattr(m, "play_count", 0) or 0) or int(getattr(m, "view_count", 0) or 0)
    if views:
        metrics["view"] = views
    item = {
        "type": "item",
        "native_id": _s(m.pk),
        "url": url,
        "url_public": url,
        "author": _author(getattr(m, "user", None)),
        "title": _s(getattr(m, "title", "")),
        "text": _s(getattr(m, "caption_text", "")),
        "text_origin": "caption",
        "created_at": _iso(getattr(m, "taken_at", None)),
        "created_at_precision": "exact" if getattr(m, "taken_at", None) else "unknown",
        "parent_id": "",
        "match_type": match_type,
        "metrics": metrics,
        "media": media,
        "image_url": image_url,
        "collector": COLLECTOR,
        "raw": media_raw(m),
    }
    dur = float(getattr(m, "video_duration", 0) or 0)
    if dur > 0:
        item["duration_s"] = int(round(dur))
    return item


def comment_to_item(c: Any, media: Any) -> dict:
    """instagrapi.types.Comment (komentar pada post hasil) → item reply_context."""
    code = _s(media.code)
    url = f"{IG}/p/{code}/c/{_s(c.pk)}/"
    parent = _s(getattr(c, "replied_to_comment_id", None)) or _s(media.pk)
    created = getattr(c, "created_at_utc", None)
    return {
        "type": "item",
        "native_id": _s(c.pk),
        "url": url,
        "url_public": url,
        "author": _author(getattr(c, "user", None)),
        "title": "",
        "text": _s(getattr(c, "text", "")),
        "text_origin": "",
        "created_at": _iso(created),
        "created_at_precision": "exact" if created else "unknown",
        "parent_id": parent,
        "match_type": "reply_context",
        "metrics": {"like": int(getattr(c, "like_count", 0) or 0)},
        "media": [],
        "image_url": "",
        "collector": COLLECTOR,
        "raw": {"pk": _s(c.pk), "media_pk": _s(media.pk), "content_type": _s(getattr(c, "content_type", "")),
                "status": _s(getattr(c, "status", "")), "created_at_utc": _iso(created)},
    }


def reels_serp_medias(payload: Any, extract: Callable[[dict], Any]) -> tuple[list, Optional[str]]:
    """Ambil Media dari respons fbsearch/reels_serp (struktur bersarang yang sering berubah).

    Simpul media dicari rekursif: dict dengan kunci ``media`` berisi ``pk``+``code``+``taken_at``.
    Respons yang bukan dict atau tanpa status → platform berubah (12).
    """
    if not isinstance(payload, dict) or ("status" not in payload and "reels_serp_modules" not in payload
                                         and "items" not in payload):
        raise WorkerExit(EXIT_PLATFORM, "skema respons reels_serp berubah (tanpa status/items)")
    found: list = []
    seen: set = set()

    def walk(n: Any, depth: int = 0) -> None:
        if depth > 12:
            return
        if isinstance(n, dict):
            med = n.get("media")
            if isinstance(med, dict) and {"pk", "code", "taken_at"} <= med.keys():
                if med["pk"] not in seen:
                    seen.add(med["pk"])
                    found.append(extract(med))
                return
            for v in n.values():
                walk(v, depth + 1)
        elif isinstance(n, list):
            for v in n:
                walk(v, depth + 1)

    walk(payload)
    more = payload.get("has_more")
    if more is None:
        more = payload.get("more_available")
    nxt = payload.get("reels_max_id") or payload.get("next_max_id")
    return found, (str(nxt) if more and nxt else None)


# ---------------------------------------------------------------------------------------------------------
# Klasifikasi galat
# ---------------------------------------------------------------------------------------------------------

_RATE = ("RateLimitError", "PleaseWaitFewMinutes", "ClientThrottledError", "ProxyAddressIsBlocked")
_ACCOUNT = (
    "LoginRequired", "ClientLoginRequired", "ChallengeError", "ChallengeRequired", "ChallengeRedirection",
    "ChallengeSelfieCaptcha", "ChallengeUnknownStep", "SelectContactPointRecoveryForm", "RecaptchaChallengeForm",
    "SubmitPhoneNumberForm", "LegacyForceSetNewPasswordForm", "ReloginAttemptExceeded", "BadCredentials",
    "BadPassword", "TwoFactorRequired", "AccountSuspended", "SentryBlock", "FeedbackRequired",
    "ClientUnauthorizedError", "ClientForbiddenError", "SignupSpamError", "CaptchaChallengeRequired",
)
_PLATFORM = ("ClientJSONDecodeError", "ValidationError", "ClientNeedsUpgradeError", "KeyError", "TypeError",
             "AttributeError", "ClientGraphqlError")
_NOTFOUND = ("HashtagNotFound", "NotFoundError", "ClientNotFoundError")


def _mro_names(exc: BaseException) -> set:
    return {c.__name__ for c in type(exc).__mro__}


def is_not_found(exc: BaseException) -> bool:
    return bool(_mro_names(exc) & set(_NOTFOUND))


def classify(exc: BaseException, frags: Iterable[str] = ()) -> WorkerExit:
    """Exception pustaka → WorkerExit(kode, pesan aman)."""
    if isinstance(exc, WorkerExit):
        return exc
    names = _mro_names(exc)
    cls = type(exc).__name__
    detail = scrub(str(exc), frags, 160)
    if names & set(_RATE):
        return WorkerExit(EXIT_RATE_LIMIT, f"instagram membatasi laju ({cls})")
    if names & set(_ACCOUNT):
        return WorkerExit(EXIT_ACCOUNT, f"sesi/akun instagram perlu tindakan ({cls}): login ulang atau verifikasi akun")
    if names & set(_PLATFORM):
        return WorkerExit(EXIT_PLATFORM, f"respons instagram tidak sesuai skema instagrapi ({cls}: {detail})")
    return WorkerExit(EXIT_RETRY, f"galat sementara instagram ({cls}: {detail})")


# ---------------------------------------------------------------------------------------------------------
# Loop pengumpulan
# ---------------------------------------------------------------------------------------------------------


@dataclass
class Result:
    count: int = 0
    truncated: bool = False


def _in_range(t: Optional[datetime], req: Request) -> bool:
    if t is None:
        return True
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    if req.since and t < req.since:
        return False
    if req.until and t >= req.until:
        return False
    return True


def response_summary(payload: Any) -> str:
    """Log only structural counts, never content, identifiers, or session values."""
    if not isinstance(payload, dict):
        return "struktur=tidak_tersedia"
    counts = {k: 0 for k in ("sections", "items", "reels_serp_modules", "media", "medias", "clips", "layout_content")}
    media_nodes = 0
    def visit(node):
        nonlocal media_nodes
        if isinstance(node, dict):
            if {"pk", "code", "taken_at"} <= node.keys():
                media_nodes += 1
            for key, value in node.items():
                if key in counts:
                    counts[key] += len(value) if isinstance(value, list) else 1
                visit(value)
        elif isinstance(node, list):
            for value in node:
                visit(value)
    visit(payload)
    return " ".join(f"{key}={value}" for key, value in counts.items()) + f" simpul_unggahan={media_nodes}"


def fetch_page(client: Any, phase: dict, req: Request, max_id: Optional[str]) -> tuple[list, Optional[str]]:
    """Satu halaman sumber → (medias, next_max_id)."""
    if phase["kind"] == "top_posts":
        # Use the full first page: the caller filters dates before applying its limit.
        return client.media_search_top_gql(phase["q"]), None
    if phase["kind"] == "tag":
        tab = "top" if req.sort_mode == "top" else "recent"
        try:
            return client.hashtag_medias_v1_chunk(phase["tag"], max_amount=PAGE_SIZE, tab_key=tab, max_id=max_id)
        except Exception as exc:  # hashtag yang tidak ada = hasil kosong, bukan galat
            if is_not_found(exc):
                return [], None
            raise
    from instagrapi.extractors import extract_media_v1  # impor malas: test pemetaan tak butuh pustaka

    payload = client.fbsearch_reels_v2(phase["q"], reels_max_id=max_id)
    return reels_serp_medias(payload, extract_media_v1)


def run(client: Any, req: Request, emit: Callable[[dict], None], cancel: threading.Event,
        sleep: Callable[[float], bool] = None) -> Result:
    """Kumpulkan item sampai limit/habis/batal. Galat pustaka dilempar ulang sebagai WorkerExit oleh pemanggil.

    ``sleep(d)`` menunggu d detik dan mengembalikan True bila dibatalkan selama menunggu.
    """
    if sleep is None:
        sleep = cancel.wait
    phases = plan_phases(req.query)
    start_phase, start_max = decode_cursor(req.cursor)
    if start_phase >= len(phases):
        return Result()  # semua fase sudah habis; baris done ditulis pemanggil (tepat satu kali)
    res = Result()
    seen: set = set()
    comment_budget = DEEP_COMMENT_MEDIA_MAX if req.deep else 0
    for pi in range(start_phase, len(phases)):
        phase = phases[pi]
        max_id = start_max if pi == start_phase else None
        first = True
        while True:
            if cancel.is_set():
                res.truncated = True
                emit({"type": "checkpoint", "cursor": encode_cursor(pi, max_id)})
                return res
            if not first and sleep(random.uniform(*PAGE_DELAY)):
                res.truncated = True
                emit({"type": "checkpoint", "cursor": encode_cursor(pi, max_id)})
                return res
            first = False
            medias, nxt = fetch_page(client, phase, req, max_id)
            page_old = 0
            outside = 0
            duplicates = 0
            for m in medias:
                pk = _s(m.pk)
                taken = getattr(m, "taken_at", None)
                if taken is not None and taken.tzinfo is None:
                    taken = taken.replace(tzinfo=timezone.utc)
                if req.since and taken is not None and taken < req.since:
                    page_old += 1
                if not _in_range(taken, req):
                    outside += 1
                    continue
                if pk in seen:
                    duplicates += 1
                    continue
                seen.add(pk)
                emit(media_to_item(m))
                res.count += 1
                if res.count >= req.limit:
                    res.truncated = True
                    emit({"type": "checkpoint", "cursor": encode_cursor(pi, nxt) if nxt else encode_cursor(pi + 1, None)})
                    return res
                if comment_budget > 0 and int(getattr(m, "comment_count", 0) or 0) > 0:
                    comment_budget -= 1
                    res.count += _emit_comments(client, m, req, emit, seen, req.limit - res.count)
                    if res.count >= req.limit:
                        res.truncated = True
                        emit({"type": "checkpoint", "cursor": encode_cursor(pi, nxt) if nxt else encode_cursor(pi + 1, None)})
                        return res
            if res.count == 0:
                emit({"type": "log", "level": "info", "msg": (
                    f"Instagram sumber={phase['kind']} media_terbaca={len(medias)} "
                    f"di_luar_rentang={outside} duplikat={duplicates} "
                    + response_summary(getattr(client, "last_json", None))
                )})
            # Tab recent urut waktu mundur: satu halaman penuh lebih tua dari since → sumber ini selesai.
            recent = phase["kind"] == "tag" and req.sort_mode != "top"
            if recent and medias and page_old == len(medias):
                nxt = None
            if not nxt:
                break
            max_id = nxt
            emit({"type": "checkpoint", "cursor": encode_cursor(pi, max_id)})
        if pi + 1 < len(phases):
            emit({"type": "checkpoint", "cursor": encode_cursor(pi + 1, None)})
    return res


def _emit_comments(client: Any, m: Any, req: Request, emit: Callable[[dict], None], seen: set,
                   remaining: int) -> int:
    """Mode deep: komentar teratas post sebagai reply_context. Gagal ambil komentar tidak menggagalkan run
    kecuali galat akun/rate limit (yang dilempar ke atas)."""
    n = 0
    try:
        comments, _ = client.media_comments_chunk(_s(m.id or m.pk), max_amount=DEEP_COMMENTS_PER_MEDIA)
    except Exception as exc:
        w = classify(exc, secret_fragments(req.secret))
        if w.code in (EXIT_RATE_LIMIT, EXIT_ACCOUNT):
            raise
        emit({"type": "log", "level": "warn", "msg": f"komentar post dilewati: {w.msg}"})
        return 0
    for c in comments or []:
        key = "c" + _s(c.pk)
        if key in seen or not _in_range(getattr(c, "created_at_utc", None), req):
            continue
        seen.add(key)
        emit(comment_to_item(c, m))
        n += 1
        if n >= remaining or n >= DEEP_COMMENTS_PER_MEDIA:
            break
    return n
