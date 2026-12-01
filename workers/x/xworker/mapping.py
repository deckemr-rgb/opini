"""Pemetaan respons SearchTimeline X (model twscrape) → item kontrak JSONL v1."""

from __future__ import annotations

from datetime import datetime, timezone
from typing import Any, Iterable

from twscrape.models import Tweet, parse_tweets
from twscrape.utils import find_obj, get_by_path

from .contract import rfc3339

COLLECTOR = "twscrape"

# X memakai kode bahasa lama/khusus: "in" = Indonesia, "iw" = Ibrani; "und"/"qme"/… = tak ditentukan.
_LANG_FIX = {"in": "id", "iw": "he", "ji": "yi"}


def norm_lang(lang: str | None) -> str:
    lang = (lang or "").strip().lower()
    if not lang or lang == "und" or lang.startswith("q"):
        return ""
    return _LANG_FIX.get(lang, lang)


def build_query(q: str, since: datetime | None, until: datetime | None) -> str:
    """Kueri pencarian X: kata kunci + operator rentang waktu presisi detik (since_time/until_time, epoch)."""
    parts = [q.strip()]
    if since is not None:
        parts.append(f"since_time:{int(since.timestamp())}")
    if until is not None:
        parts.append(f"until_time:{int(until.timestamp())}")
    return " ".join(parts)


def product_for(sort_mode: str) -> str:
    return "Top" if sort_mode in ("top", "relevance", "popular") else "Latest"


def next_cursor(obj: dict) -> str:
    cur = find_obj(obj, lambda x: x.get("cursorType") == "Bottom")
    v = cur.get("value") if cur else None
    return v if isinstance(v, str) else ""


def timeline_tweet_entries(obj: dict) -> int:
    """Jumlah entri tweet di halaman (untuk mendeteksi skema berubah: ada entri tetapi tidak ada yang terurai)."""
    n = 0
    for ins in get_by_path(obj, "instructions") or []:
        for e in (ins or {}).get("entries", []) if isinstance(ins, dict) else []:
            eid = str((e or {}).get("entryId", ""))
            if eid.startswith("tweet-"):
                n += 1
    return n


def is_search_response(obj: Any) -> bool:
    return isinstance(obj, dict) and get_by_path(obj, "search_timeline") is not None


def parse_page(obj: dict, seen: set) -> list[Tweet]:
    return list(parse_tweets(obj, seen_ids=seen))


def _https(u: str | None) -> str:
    u = (u or "").strip()
    if u.startswith("http://"):
        u = "https://" + u[len("http://") :]
    return u if u.startswith("https://") else ""


def _media(t: Tweet) -> tuple[list[dict], str, int]:
    media: list[dict] = []
    image = ""
    duration = 0
    m = t.media
    if m is None:
        return media, image, duration
    for p in m.photos:
        u = _https(p.url)
        if u:
            media.append({"type": "image", "url": u})
            image = image or u
    for v in m.videos:
        mp4 = [x for x in v.variants if (x.contentType or "").startswith("video/mp4") and _https(x.url)]
        if mp4:
            best = max(mp4, key=lambda x: x.bitrate or 0)
            media.append({"type": "video", "url": _https(best.url)})
        th = _https(v.thumbnailUrl)
        if th:
            media.append({"type": "thumbnail", "url": th})
            image = image or th
        if v.duration and not duration:
            duration = int(round(v.duration / 1000))
    for a in m.animated:
        u = _https(a.videoUrl)
        if u:
            media.append({"type": "video", "url": u})
        th = _https(a.thumbnailUrl)
        if th:
            media.append({"type": "thumbnail", "url": th})
            image = image or th
    return media, image, duration


def _author(t: Tweet) -> dict:
    u = t.user
    a: dict[str, Any] = {
        "handle": u.username,
        "id": u.id_str,
        "name": u.displayname or "",
        "followers": int(u.followersCount or 0),
        "verified": bool(u.verified or u.blue),
        "url": f"https://x.com/{u.username}",
    }
    if u.created:
        a["created"] = rfc3339(u.created)
    av = _https(u.profileImageUrl)
    if av:
        a["avatar_url"] = av
    if u.location:
        a["location"] = u.location
    return a


def tweet_to_item(t: Tweet) -> dict:
    url = f"https://x.com/i/status/{t.id_str}"
    text = t.rawContent or ""
    rt = t.retweetedTweet
    if rt is not None:
        text = f"RT @{rt.user.username}: {rt.rawContent or ''}"
    media, image, duration = _media(t)
    if not media and rt is not None:
        media, image, duration = _media(rt)
    metrics = {
        "like": int(t.likeCount or 0),
        "comment": int(t.replyCount or 0),
        "share": int(t.retweetCount or 0),
        "quote": int(t.quoteCount or 0),
        "save": int(t.bookmarkedCount or 0),
    }
    if t.viewCount is not None:
        metrics["view"] = int(t.viewCount)
    created = t.date
    if created is not None and created.tzinfo is None:
        created = created.replace(tzinfo=timezone.utc)
    item: dict[str, Any] = {
        "native_id": t.id_str,
        "url": url,
        "url_public": url,
        "author": _author(t),
        "title": "",
        "text": text,
        "text_origin": "",
        "created_at": rfc3339(created),
        "created_at_precision": "exact" if created is not None else "unknown",
        "parent_id": t.inReplyToTweetIdStr or "",
        "match_type": "keyword_match",
        "metrics": metrics,
        "media": media,
        "lang": norm_lang(t.lang),
        "collector": COLLECTOR,
        "raw": {
            "id": t.id_str,
            "conversation_id": t.conversationIdStr,
            "in_reply_to_id": t.inReplyToTweetIdStr,
            "quoted_id": t.quotedTweetIdStr,
            "retweeted_id": t.retweetedTweetIdStr,
            "hashtags": list(t.hashtags or []),
            "links": [x.url for x in (t.links or []) if x.url],
            "possibly_sensitive": t.possibly_sensitive,
            "source_label": t.sourceLabel,
            "place": t.place.fullName if t.place else None,
        },
    }
    if image:
        item["image_url"] = image
    if duration:
        item["duration_s"] = duration
    return item


def in_range(t: Tweet, since: datetime | None, until: datetime | None) -> bool:
    d = t.date
    if d is None:
        return True
    if d.tzinfo is None:
        d = d.replace(tzinfo=timezone.utc)
    if since is not None and d < since:
        return False
    if until is not None and d >= until:
        return False
    return True


def items_from(tweets: Iterable[Tweet]) -> list[dict]:
    return [tweet_to_item(t) for t in tweets]
