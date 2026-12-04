"""Logika worker TikTok (kontrak JSONL v1, docs/KONTRAK-WORKER.md) yang bebas jaringan.

Modul ini sengaja tidak mengimpor TikTokApi/Playwright/yt-dlp supaya bisa diuji unit (pytest) dengan respons
tiruan. Klien sungguhan ada di tiktok_client.py dan baru diimpor saat run nyata.

Alur:
  stdin baris 1 = Request -> parse_request()
  account.secret -> parse_cookies() (cookie JSON / cookies.txt Netscape / header "Cookie:" / JSON sesi)
  query "#tag" -> fase hashtag; selain itu -> fase search (api/search/item/full/); deep -> + fase hashtag
  setiap itemStruct -> map_video() -> baris "item"; setiap halaman -> "checkpoint"; akhir -> "done"
  galat -> WorkerError(kode exit 10/11/12/13/1)
"""
from __future__ import annotations

import asyncio
import json
import random
import re
import sys
import threading
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Callable, Iterable, Optional, Protocol
from urllib.parse import quote, quote_plus

COLLECTOR = "tiktokapi"
PLATFORM = "tiktok"
CONTRACT = 1

EXIT_OK = 0
EXIT_RETRY = 1
EXIT_EMPTY = 14
EXIT_RATE = 10
EXIT_ACCOUNT = 11
EXIT_PLATFORM = 12
EXIT_BAD_INPUT = 13

ZERO_TIME = "0001-01-01T00:00:00Z"
MAX_LIMIT = 5000
# Batas halaman kosong berturut-turut (semua item duplikat/di luar rentang) sebelum berhenti.
MAX_EMPTY_PAGES = 3
# Batas pengayaan yt-dlp per run (setiap panggilan = satu permintaan jaringan).
MAX_YTDLP = 10


class WorkerError(Exception):
    """Galat dengan kode exit kontrak. msg harus aman dibaca manusia (tanpa rahasia/data pribadi)."""

    def __init__(self, code: int, msg: str):
        super().__init__(msg)
        self.code = code
        self.msg = msg


class SchemaError(WorkerError):
    def __init__(self, msg: str):
        super().__init__(EXIT_PLATFORM, "skema respons TikTok berubah: " + msg)


# ---------------------------------------------------------------------------------------------------------
# Request


@dataclass
class Request:
    query: str
    limit: int = 100
    cursor: str = ""
    deep: bool = False
    since: Optional[datetime] = None
    until: Optional[datetime] = None
    sort_mode: str = ""
    tmp_dir: str = ""
    run_id: int = 0
    secret: str = ""
    account_label: str = ""


def _parse_time(v: Any, name: str) -> Optional[datetime]:
    if v in (None, ""):
        return None
    if not isinstance(v, str):
        raise WorkerError(EXIT_BAD_INPUT, f"{name} harus string RFC3339")
    s = v.strip()
    if s.endswith("Z"):
        s = s[:-1] + "+00:00"
    try:
        t = datetime.fromisoformat(s)
    except ValueError:
        raise WorkerError(EXIT_BAD_INPUT, f"{name} bukan RFC3339: {v!r}") from None
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    return t.astimezone(timezone.utc)


def parse_request(line: str) -> Request:
    """Urai baris Request. Input buruk -> WorkerError(13)."""
    if not line or not line.strip():
        raise WorkerError(EXIT_BAD_INPUT, "stdin kosong: Request tidak diterima")
    try:
        obj = json.loads(line.lstrip("\ufeff"))
    except json.JSONDecodeError as e:
        raise WorkerError(EXIT_BAD_INPUT, f"Request bukan JSON ({e.msg})") from None
    if not isinstance(obj, dict) or obj.get("type") != "request":
        raise WorkerError(EXIT_BAD_INPUT, "baris pertama stdin bukan {\"type\":\"request\"}")
    if obj.get("contract", CONTRACT) != CONTRACT:
        raise WorkerError(EXIT_BAD_INPUT, f"versi kontrak {obj.get('contract')} tidak didukung (butuh {CONTRACT})")
    q = obj.get("variant") or obj.get("query") or ""
    if not isinstance(q, str) or not q.strip():
        raise WorkerError(EXIT_BAD_INPUT, "query kosong")
    q = " ".join(q.split())
    if len(q) > 200:
        raise WorkerError(EXIT_BAD_INPUT, "query terlalu panjang (>200 karakter)")
    if q.startswith("#") and not normalize_tag(q):
        raise WorkerError(EXIT_BAD_INPUT, f"hashtag tidak sah: {q!r}")
    try:
        limit = int(obj.get("limit") or 100)
    except (TypeError, ValueError):
        raise WorkerError(EXIT_BAD_INPUT, "limit bukan bilangan") from None
    limit = max(1, min(limit, MAX_LIMIT))
    acct = obj.get("account") or {}
    if not isinstance(acct, dict):
        raise WorkerError(EXIT_BAD_INPUT, "account harus objek")
    cursor = obj.get("cursor") or ""
    if not isinstance(cursor, str):
        raise WorkerError(EXIT_BAD_INPUT, "cursor harus string")
    return Request(
        query=q,
        limit=limit,
        cursor=cursor,
        deep=bool(obj.get("deep")),
        since=_parse_time(obj.get("since"), "since"),
        until=_parse_time(obj.get("until"), "until"),
        sort_mode=str(obj.get("sort_mode") or ""),
        tmp_dir=str(obj.get("tmp_dir") or ""),
        run_id=int(obj.get("run_id") or 0),
        secret=str(acct.get("secret") or ""),
        account_label=str(acct.get("label") or ""),
    )


_TAG_RE = re.compile(r"[^\w]", re.UNICODE)


def normalize_tag(q: str) -> str:
    """'#Banjir Jakarta' -> 'banjirjakarta' (hashtag TikTok tanpa spasi/tanda baca)."""
    return _TAG_RE.sub("", q.lstrip("#")).lower()


# ---------------------------------------------------------------------------------------------------------
# Cookie / sesi


@dataclass
class Session:
    cookies: dict[str, str]
    ms_token: Optional[str]

    def has_login(self) -> bool:
        return bool(self.cookies.get("sessionid") or self.cookies.get("sessionid_ss"))


def _cookie_pairs_from_json(obj: Any) -> dict[str, str]:
    out: dict[str, str] = {}
    if isinstance(obj, dict):
        # {"cookies":[...]} (ekspor ekstensi / storage_state Playwright) atau {"nama":"nilai"}
        if isinstance(obj.get("cookies"), (list, dict)):
            return _cookie_pairs_from_json(obj["cookies"])
        for k, v in obj.items():
            if isinstance(k, str) and isinstance(v, (str, int)) and k:
                out[k] = str(v)
        return out
    if isinstance(obj, list):
        for c in obj:
            if not isinstance(c, dict):
                continue
            name, value = c.get("name"), c.get("value")
            dom = str(c.get("domain") or "tiktok.com")
            if isinstance(name, str) and name and value is not None and "tiktok" in dom.lower():
                out[name] = str(value)
    return out


def parse_cookies(secret: str) -> Session:
    """Deteksi format rahasia akun. Rahasia tak terbaca -> WorkerError(11) (sesi harus ditambah ulang).

    Pesan galat TIDAK PERNAH memuat isi rahasia.
    """
    s = (secret or "").strip().lstrip("\ufeff")
    if not s:
        raise WorkerError(EXIT_ACCOUNT, "akun TikTok tanpa sesi/cookie: tambahkan lewat `opini account add --platform tiktok`")
    cookies: dict[str, str] = {}
    if s[0] in "[{":
        try:
            cookies = _cookie_pairs_from_json(json.loads(s))
        except json.JSONDecodeError:
            cookies = {}
    if not cookies:
        lines = s.splitlines()
        netscape = [ln for ln in lines if ln.count("\t") >= 6 and not ln.startswith("#")]
        if netscape or any(ln.startswith("# Netscape") for ln in lines):
            for ln in netscape:
                parts = ln.split("\t")
                dom, name, value = parts[0], parts[5], "\t".join(parts[6:])
                if "tiktok" in dom.lower() and name:
                    cookies[name] = value.strip()
        else:
            hdr = s
            if hdr.lower().startswith("cookie:"):
                hdr = hdr[7:]
            for part in re.split(r";\s*|\r?\n", hdr):
                if "=" in part:
                    k, v = part.split("=", 1)
                    k = k.strip()
                    if k and " " not in k:
                        cookies[k] = v.strip()
    if not cookies:
        raise WorkerError(EXIT_ACCOUNT, "format sesi TikTok tidak dikenali (butuh ekspor cookie JSON, cookies.txt, atau header Cookie)")
    if not (cookies.get("sessionid") or cookies.get("sessionid_ss") or cookies.get("msToken")):
        raise WorkerError(EXIT_ACCOUNT, "sesi TikTok tanpa cookie sessionid/msToken: login ulang lalu ekspor cookie lagi")
    return Session(cookies=cookies, ms_token=cookies.get("msToken") or None)


def secret_fragments(secret: str, sess: Optional[Session]) -> list[str]:
    """Potongan rahasia yang wajib diredaksi dari stdout/stderr (nilai cookie >= 6 karakter + teks utuh)."""
    frags = set()
    if secret and secret.strip():
        frags.add(secret.strip())
    if sess:
        for v in sess.cookies.values():
            if v and len(v) >= 6:
                frags.add(v)
    return sorted(frags, key=len, reverse=True)


class Redactor:
    def __init__(self, frags: Iterable[str] = ()):
        self.frags: list[str] = []
        self.add(frags)

    def add(self, frags: Iterable[str]) -> None:
        # Nilai cookie juga bisa muncul ter-URL-encode (mis. msToken di query URL bertanda tangan pada pesan
        # galat pustaka), jadi varian quote/quote_plus ikut diredaksi.
        more = set()
        for f in frags:
            if f:
                more.update({f, quote(f, safe=""), quote_plus(f, safe=""), quote(f)})
        self.frags = sorted(set(self.frags) | more, key=len, reverse=True)

    def __call__(self, s: str) -> str:
        for f in self.frags:
            if f in s:
                s = s.replace(f, "[REDAKSI]")
        return s


class RedactingStream:
    """Pembungkus stderr: semua tulisan (termasuk logger pustaka) melewati Redactor."""

    def __init__(self, inner, redact: Redactor):
        self._inner = inner
        self._redact = redact

    def write(self, s):
        return self._inner.write(self._redact(s))

    def flush(self):
        self._inner.flush()

    def __getattr__(self, name):
        return getattr(self._inner, name)


# ---------------------------------------------------------------------------------------------------------
# Emitter JSONL


class Emitter:
    def __init__(self, out=None, redact: Optional[Redactor] = None):
        self.out = out if out is not None else sys.stdout
        self.redact = redact or Redactor()
        self.count = 0
        self.lock = threading.Lock()

    def _write(self, obj: dict) -> None:
        line = json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
        line = self.redact(line)
        with self.lock:
            self.out.write(line + "\n")
            self.out.flush()

    def item(self, it: dict) -> None:
        self._write(it)
        self.count += 1

    def checkpoint(self, cursor: str) -> None:
        self._write({"type": "checkpoint", "cursor": cursor})

    def done(self, truncated: bool) -> None:
        self._write({"type": "done", "count": self.count, "truncated": bool(truncated)})

    def log(self, level: str, msg: str) -> None:
        self._write({"type": "log", "level": level, "msg": msg})


# ---------------------------------------------------------------------------------------------------------
# Pemetaan itemStruct TikTok -> item kontrak


def _int(v: Any) -> Optional[int]:
    if v is None or isinstance(v, bool):
        return None
    try:
        return int(str(v).strip())
    except (TypeError, ValueError):
        try:
            return int(float(v))
        except (TypeError, ValueError):
            return None


def _url(v: Any) -> str:
    if isinstance(v, dict):  # {"urlList":[...]} / {"url_list":[...]}
        lst = v.get("urlList") or v.get("url_list") or []
        v = lst[0] if lst else ""
    if isinstance(v, list):
        v = v[0] if v else ""
    if not isinstance(v, str):
        return ""
    v = v.strip()
    if v.startswith("//"):
        v = "https:" + v
    return v if v.startswith(("https://", "http://")) else ""


def _rfc3339(ts: int) -> str:
    return datetime.fromtimestamp(ts, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _day(ts: Any) -> str:
    n = _int(ts)
    if not n or n <= 0:
        return ""
    return datetime.fromtimestamp(n, tz=timezone.utc).strftime("%Y-%m-%d")


# Kunci itemStruct yang TIDAK disalin ke raw: berat (bitrate/subtitle per resolusi) atau URL bertanda tangan
# yang memuat id perangkat. raw tetap memuat id/desc/createTime/stats/challenges untuk audit.
_RAW_DROP = {"video", "music", "author", "authorStats", "authorStatsV2", "imagePost", "duetInfo",
             "stitchDuet", "itemControl", "warnInfo", "effectStickers", "anchors", "playlistId"}


_MENTION_KEYS = ("userId", "userUniqueId", "secUid", "nickname", "awemeId")


def _scrub_text_extra(te: Any) -> Any:
    if not isinstance(te, list):
        return te
    return [{k: val for k, val in e.items() if k not in _MENTION_KEYS} if isinstance(e, dict) else e for e in te]


def map_video(v: Any, match_type: str = "keyword_match") -> dict:
    """itemStruct (api/search/item/full/ item_list[] atau api/challenge/item_list/ itemList[]) -> item.

    Struktur yang tidak dikenali -> SchemaError (exit 12).
    """
    if not isinstance(v, dict):
        raise SchemaError("item bukan objek")
    vid = str(v.get("id") or "").strip()
    if not vid.isdigit():
        raise SchemaError("item tanpa id numerik")
    author = v.get("author")
    astats = v.get("authorStatsV2") or v.get("authorStats") or {}
    if isinstance(author, str):
        author = {"uniqueId": author}
    if not isinstance(author, dict):
        raise SchemaError("author tidak dikenali")
    handle = str(author.get("uniqueId") or author.get("unique_id") or "").strip()
    if not handle:
        raise SchemaError("author.uniqueId kosong")

    is_photo = isinstance(v.get("imagePost"), dict)
    kind = "photo" if is_photo else "video"
    url = f"https://www.tiktok.com/@{handle}/{kind}/{vid}"

    ts = _int(v.get("createTime"))
    if ts and ts > 0:
        created, prec = _rfc3339(ts), "exact"
    else:
        created, prec = ZERO_TIME, "unknown"

    stats = v.get("statsV2") if isinstance(v.get("statsV2"), dict) else (v.get("stats") or {})
    if not isinstance(stats, dict):
        stats = {}
    metrics = {}
    for src, dst in (("diggCount", "like"), ("commentCount", "comment"), ("shareCount", "share"),
                     ("playCount", "view"), ("collectCount", "save")):
        n = _int(stats.get(src))
        if n is None and stats is not v.get("stats") and isinstance(v.get("stats"), dict):
            n = _int(v["stats"].get(src))
        if n is not None and n >= 0:
            metrics[dst] = n

    video = v.get("video") if isinstance(v.get("video"), dict) else {}
    music = v.get("music") if isinstance(v.get("music"), dict) else {}
    media: list[dict] = []
    cover = _url(video.get("cover")) or _url(video.get("originCover")) or _url(video.get("dynamicCover"))
    play = _url(video.get("playAddr")) or _url(video.get("downloadAddr"))
    if is_photo:
        for img in (v["imagePost"].get("images") or []):
            u = _url((img or {}).get("imageURL")) if isinstance(img, dict) else ""
            if u:
                media.append({"type": "image", "url": u})
        if not cover:
            cover = _url((v["imagePost"].get("cover") or {}).get("imageURL")) if isinstance(v["imagePost"].get("cover"), dict) else ""
        if not cover and media:
            cover = media[0]["url"]
    elif play:
        media.append({"type": "video", "url": play})
    if cover:
        media.append({"type": "thumbnail", "url": cover})
    audio = _url(music.get("playUrl"))
    if audio:
        media.append({"type": "audio", "url": audio})

    text = str(v.get("desc") or "")
    if not text and is_photo:
        text = str(v["imagePost"].get("title") or "")
    if not text:
        parts = [str(c.get("desc") or "") for c in (v.get("contents") or []) if isinstance(c, dict)]
        text = " ".join(p for p in parts if p)

    followers = _int(astats.get("followerCount")) if isinstance(astats, dict) else None
    auth = {
        "handle": handle,
        "id": str(author.get("id") or author.get("uid") or ""),
        "name": str(author.get("nickname") or ""),
        "created": _day(author.get("createTime")),
        "verified": bool(author.get("verified")),
        "avatar_url": _url(author.get("avatarThumb")) or _url(author.get("avatarMedium")),
        "url": f"https://www.tiktok.com/@{handle}",
    }
    if followers is not None:
        auth["followers"] = followers
    auth = {k: val for k, val in auth.items() if val not in ("", None)}
    auth.setdefault("verified", False)

    raw = {k: val for k, val in v.items() if k not in _RAW_DROP}
    # textExtra memuat id/handle/secUid akun yang di-mention: identitas pihak ketiga tidak disimpan di raw.
    if "textExtra" in raw:
        raw["textExtra"] = _scrub_text_extra(raw["textExtra"])
    if isinstance(raw.get("contents"), list):
        raw["contents"] = [dict(c, textExtra=_scrub_text_extra(c["textExtra"]))
                           if isinstance(c, dict) and "textExtra" in c else c for c in raw["contents"]]
    raw["author_sec_uid_present"] = bool(author.get("secUid"))
    if music:
        raw["music"] = {k: music.get(k) for k in ("id", "original", "duration") if k in music}

    item = {
        "type": "item",
        "native_id": vid,
        "url": url,
        "url_public": f"https://www.tiktok.com/@_/{kind}/{vid}",
        "author": auth,
        "title": "",
        "text": text,
        "text_origin": "caption",
        "created_at": created,
        "created_at_precision": prec,
        "match_type": match_type,
        "metrics": metrics,
        "media": media,
        "collector": COLLECTOR,
        "raw": raw,
    }
    if cover:
        item["image_url"] = cover
    dur = _int(video.get("duration"))
    if dur and dur > 0:
        item["duration_s"] = dur
    lang = str(v.get("textLanguage") or "").strip().lower()
    if re.fullmatch(r"[a-z]{2,3}", lang) and lang != "un":
        item["lang"] = lang
    return item


def in_range(item: dict, since: Optional[datetime], until: Optional[datetime]) -> bool:
    if item.get("created_at_precision") != "exact":
        return True
    t = datetime.fromisoformat(item["created_at"].replace("Z", "+00:00"))
    if since and t < since:
        return False
    if until and t >= until:
        return False
    return True


# ---------------------------------------------------------------------------------------------------------
# Klasifikasi galat


# statusCode/status_code TikTok web yang diketahui. Sumber: perilaku endpoint web yang dipakai TikTok-Api
# (lihat docs/DECISIONS.md ADR TikTok). Kode tak dikenal -> galat yang bisa diulang (bukan 12) agar gangguan
# sesaat tidak menjeda kanal.
LOGIN_CODES = {8, 2483, 2484, 10101, 10102}
RATE_CODES = {10000, 10003, 10011, 2053}
NOTFOUND_CODES = {10201, 10202, 10203, 10204, 10205, 10215, 10221, 10222, 10223}
_LOGIN_WORDS = ("login", "log in", "sign in", "session expired", "not logged")
_RATE_WORDS = ("too many", "too frequent", "rate limit", "verify", "captcha", "slow down", "maximum number")


def response_status(resp: Any) -> tuple[int, str]:
    if not isinstance(resp, dict):
        return (-1, "")
    code = resp.get("status_code", resp.get("statusCode", 0))
    msg = str(resp.get("status_msg") or resp.get("statusMsg") or resp.get("message") or "")
    return (_int(code) or 0, msg)


def check_response(resp: Any, what: str) -> dict:
    """Validasi respons halaman. Mengembalikan dict atau melempar WorkerError dengan kode yang sesuai."""
    if resp is None:
        raise WorkerError(EXIT_RETRY, f"{what}: TikTok tidak mengembalikan respons")
    if not isinstance(resp, dict):
        raise SchemaError(f"{what}: respons bukan objek JSON")
    code, msg = response_status(resp)
    low = msg.lower()
    if code == 0:
        return resp
    if code in LOGIN_CODES or any(w in low for w in _LOGIN_WORDS):
        raise WorkerError(EXIT_ACCOUNT, f"{what}: sesi TikTok ditolak/kedaluwarsa (status {code})")
    if code in RATE_CODES or any(w in low for w in _RATE_WORDS):
        raise WorkerError(EXIT_RATE, f"{what}: TikTok membatasi permintaan/meminta verifikasi (status {code})")
    if code in NOTFOUND_CODES:
        raise NotFound(code)
    raise WorkerError(EXIT_RETRY, f"{what}: status TikTok tak dikenal {code}")


class NotFound(Exception):
    def __init__(self, code: int):
        super().__init__(f"tidak ditemukan (status {code})")
        self.code = code


def empty_response_error(status: Optional[int]) -> WorkerError:
    if status == 429:
        return WorkerError(EXIT_RATE, "TikTok membatasi permintaan (HTTP 429, isi kosong)")
    if status is not None and 500 <= status <= 599:
        return WorkerError(EXIT_RETRY, f"Layanan TikTok mengembalikan HTTP {status} dengan isi kosong")
    http = f"HTTP {status}" if status is not None else "status HTTP tidak tersedia"
    return WorkerError(EXIT_EMPTY, f"Pencarian TikTok mengembalikan isi kosong ({http}); tidak ada data yang dapat diverifikasi")


def classify_exception(e: BaseException) -> WorkerError:
    """Petakan eksepsi pustaka (TikTokApi/Playwright) ke kode exit. Nama kelas dipakai agar modul ini bebas
    impor pustaka. Pesan asli eksepsi TIDAK disalin (bisa memuat URL bertanda tangan/cookie)."""
    if isinstance(e, WorkerError):
        return e
    names = {c.__name__ for c in type(e).__mro__}
    text = str(e).lower()
    if "CaptchaException" in names:
        return WorkerError(EXIT_RATE, "TikTok menampilkan captcha (deteksi bot); akun/IP dijeda")
    if "EmptyResponseException" in names:
        return empty_response_error(None)
    if "InvalidJSONException" in names:
        return WorkerError(EXIT_RATE, "TikTok mengembalikan halaman non-JSON (kemungkinan verifikasi/blokir)")
    if "NotFoundException" in names:
        return WorkerError(EXIT_OK, "tidak ditemukan")
    if "executable doesn't exist" in text or "playwright install" in text:
        return WorkerError(EXIT_BAD_INPUT, "browser Playwright belum dipasang: jalankan `python -m playwright install chromium` dengan PLAYWRIGHT_BROWSERS_PATH=E:\\opini-data\\ms-playwright")
    if "X-Bogus" in str(e) or "Failed to generate" in str(e):
        return WorkerError(EXIT_PLATFORM, "penandatanganan URL TikTok (X-Bogus) gagal: kemungkinan skrip web TikTok berubah")
    if isinstance(e, (KeyError, TypeError, AttributeError)):
        return SchemaError(f"{type(e).__name__} saat membaca respons")
    if "TimeoutError" in names or isinstance(e, asyncio.TimeoutError):
        return WorkerError(EXIT_RETRY, "waktu habis menunggu TikTok")
    return WorkerError(EXIT_RETRY, f"galat {type(e).__name__} saat menghubungi TikTok")


# ---------------------------------------------------------------------------------------------------------
# Cursor (opaque bagi runner)


@dataclass
class Cursor:
    phase: int = 0          # indeks fase di plan
    offset: int = 0         # cursor/offset halaman TikTok
    search_id: str = ""     # rid pencarian (search_id halaman berikut)
    challenge_id: str = ""  # id hashtag (hemat satu permintaan saat lanjut)
    sent: int = 0           # item yang sudah dikirim sebelum checkpoint (lintas run lanjutan)

    def encode(self) -> str:
        d = {"v": 1, "p": self.phase, "o": self.offset}
        if self.search_id:
            d["r"] = self.search_id
        if self.challenge_id:
            d["h"] = self.challenge_id
        if self.sent:
            d["n"] = self.sent
        return json.dumps(d, separators=(",", ":"))

    @staticmethod
    def decode(s: str) -> "Cursor":
        if not s:
            return Cursor()
        try:
            d = json.loads(s)
            if not isinstance(d, dict) or d.get("v") != 1:
                raise ValueError
            return Cursor(phase=int(d.get("p", 0)), offset=int(d.get("o", 0)), search_id=str(d.get("r", "")),
                          challenge_id=str(d.get("h", "")), sent=int(d.get("n", 0)))
        except (ValueError, TypeError):
            raise WorkerError(EXIT_BAD_INPUT, "cursor checkpoint tidak dikenali") from None


def plan_for(req: Request) -> list[tuple[str, str]]:
    """Daftar fase (jenis, kata). '#tag' -> hashtag saja; kata kunci -> search (+ hashtag gabungan bila deep)."""
    if req.query.startswith("#"):
        return [("hashtag", normalize_tag(req.query))]
    phases = [("search", req.query)]
    tag = normalize_tag(req.query)
    if req.deep and tag and len(tag) <= 100:
        phases.append(("hashtag", tag))
    return phases


# ---------------------------------------------------------------------------------------------------------
# Klien (diinjeksi): tiktok_client.RealClient atau tiruan di test


class Client(Protocol):
    async def start(self, sess: Session, req: Request) -> None: ...
    async def search_page(self, keyword: str, offset: int, search_id: str) -> Any: ...
    async def hashtag_info(self, name: str) -> Any: ...
    async def hashtag_page(self, challenge_id: str, offset: int) -> Any: ...
    async def close(self) -> None: ...


Enricher = Callable[[str], Any]  # url post -> {"thumbnail":..,"audio":..,"duration":..} (yt-dlp) atau None


@dataclass
class Runner:
    req: Request
    client: Client
    emit: Emitter
    cancel: threading.Event = field(default_factory=threading.Event)
    enrich: Optional[Enricher] = None
    pause: tuple[float, float] = (1.5, 3.5)
    seen: set = field(default_factory=set)
    skipped_range: int = 0
    enriched: int = 0
    cut: bool = False

    async def _sleep(self) -> None:
        lo, hi = self.pause
        if hi <= 0:
            return
        end = asyncio.get_running_loop().time() + random.uniform(lo, hi)
        while not self.cancel.is_set() and asyncio.get_running_loop().time() < end:
            await asyncio.sleep(0.1)

    async def _maybe_enrich(self, item: dict) -> None:
        if self.enrich is None or self.enriched >= MAX_YTDLP:
            return
        types = {m["type"] for m in item["media"]}
        if "thumbnail" in types and ("video" in types or "image" in types):
            return
        self.enriched += 1
        try:
            info = await asyncio.to_thread(self.enrich, item["url"])
        except Exception as e:  # pengayaan opsional: jangan gagalkan run
            self.emit.log("warn", f"yt-dlp gagal untuk {item['native_id']}: {type(e).__name__}")
            return
        if not isinstance(info, dict):
            return
        thumb, audio = _url(info.get("thumbnail")), _url(info.get("audio"))
        if thumb and "thumbnail" not in types:
            item["media"].append({"type": "thumbnail", "url": thumb})
            item.setdefault("image_url", thumb)
        if audio and "audio" not in types:
            item["media"].append({"type": "audio", "url": audio})
        d = _int(info.get("duration"))
        if d and "duration_s" not in item:
            item["duration_s"] = d
        item["raw"]["ytdlp"] = True

    def _left(self) -> int:
        return self.req.limit - self.emit.count

    async def _emit_page(self, videos: Any, cur: Cursor) -> int:
        """Kirim item halaman; kembalikan jumlah item baru yang dikirim."""
        if videos is None:
            videos = []
        if not isinstance(videos, list):
            raise SchemaError("daftar item bukan array")
        new = 0
        for v in videos:
            if self.cancel.is_set() or self._left() <= 0:
                self.cut = True  # sisa halaman tidak dikirim (limit tercapai/dibatalkan)
                break
            it = map_video(v)
            if it["native_id"] in self.seen:
                continue
            self.seen.add(it["native_id"])
            if not in_range(it, self.req.since, self.req.until):
                self.skipped_range += 1
                continue
            await self._maybe_enrich(it)
            self.emit.item(it)
            new += 1
        cur.sent += new
        return new

    async def run(self) -> bool:
        """Jalankan rencana. Kembalikan truncated (masih ada hasil yang tidak diambil)."""
        plan = plan_for(self.req)
        cur = Cursor.decode(self.req.cursor)
        if cur.phase >= len(plan):
            return False
        if self.req.sort_mode == "latest":
            self.emit.log("info", "TikTok tidak mendukung urutan terbaru; hasil memakai urutan relevansi platform")
        truncated = False
        while cur.phase < len(plan):
            kind, word = plan[cur.phase]
            more = await (self._search(word, cur) if kind == "search" else self._hashtag(word, cur))
            if self.cancel.is_set():
                return True
            if self._left() <= 0:
                truncated = more or self.cut or cur.phase + 1 < len(plan)
                break
            cur = Cursor(phase=cur.phase + 1, sent=cur.sent)
            if cur.phase < len(plan):
                self.emit.checkpoint(cur.encode())
        if self.skipped_range:
            self.emit.log("info", f"{self.skipped_range} video di luar rentang tanggal dilewati")
        return truncated

    async def _search(self, keyword: str, cur: Cursor) -> bool:
        empty = 0
        while not self.cancel.is_set() and self._left() > 0:
            resp = check_response(await self.client.search_page(keyword, cur.offset, cur.search_id), "pencarian")
            items = resp.get("item_list", [])
            new = await self._emit_page(items, cur)
            has_more = bool(resp.get("has_more"))
            nxt = _int(resp.get("cursor"))
            cur.search_id = str(resp.get("rid") or (resp.get("log_pb") or {}).get("impr_id") or cur.search_id)
            if has_more and (nxt is None or nxt <= cur.offset):
                raise SchemaError("pencarian: has_more tanpa cursor maju")
            if has_more:
                cur.offset = nxt
            self.emit.checkpoint(cur.encode())
            if not has_more:
                return False
            empty = empty + 1 if new == 0 else 0
            if empty >= MAX_EMPTY_PAGES:
                self.emit.log("warn", "pencarian: beberapa halaman tanpa item baru, berhenti")
                return True
            if self._left() > 0:
                await self._sleep()
        return True

    async def _hashtag(self, tag: str, cur: Cursor) -> bool:
        if not cur.challenge_id:
            try:
                info = check_response(await self.client.hashtag_info(tag), "info hashtag")
            except NotFound:
                self.emit.log("info", f"hashtag #{tag} tidak ditemukan di TikTok")
                return False
            ch = ((info.get("challengeInfo") or {}).get("challenge") or {})
            cid = str(ch.get("id") or "")
            if not cid:
                if info.get("challengeInfo") is None:
                    self.emit.log("info", f"hashtag #{tag} tidak ditemukan di TikTok")
                    return False
                raise SchemaError("challengeInfo.challenge.id kosong")
            cur.challenge_id = cid
            await self._sleep()
        empty = 0
        while not self.cancel.is_set() and self._left() > 0:
            try:
                resp = check_response(await self.client.hashtag_page(cur.challenge_id, cur.offset), "video hashtag")
            except NotFound:
                return False
            new = await self._emit_page(resp.get("itemList", []), cur)
            has_more = bool(resp.get("hasMore"))
            nxt = _int(resp.get("cursor"))
            if has_more and (nxt is None or nxt <= cur.offset):
                raise SchemaError("hashtag: hasMore tanpa cursor maju")
            if has_more:
                cur.offset = nxt
            self.emit.checkpoint(cur.encode())
            if not has_more:
                return False
            empty = empty + 1 if new == 0 else 0
            if empty >= MAX_EMPTY_PAGES:
                self.emit.log("warn", "hashtag: beberapa halaman tanpa item baru, berhenti")
                return True
            if self._left() > 0:
                await self._sleep()
        return True
