"""Menganonimkan respons SearchTimeline X rekaman (mis. tests/mocked-data/raw_search.json di repo twscrape)
menjadi fixture test opini.

Pemakaian: python -I -X utf8 tools/anonymize_fixture.py <masuk.json> <keluar.json> <garam>

- Semua ID numerik 15–20 digit (tweet, pengguna, media, percakapan) diganti ID palsu deterministik.
- screen_name/handle diganti `akun_<hash>` di seluruh string (URL, mention, teks).
- Nama tampilan, bio, lokasi, avatar/banner, teks tweet diganti nilai sintetis; nama berkas media diganti.
- Cursor paging diganti token sintetis. Struktur JSON (kunci, tipe, urutan) dipertahankan.
"""

from __future__ import annotations

import base64
import binascii
import hashlib
import json
import re
import sys

TEXTS = [
    "Banjir lagi di Kampung Melayu, air sudah sepinggang 🌧️ semoga cepat surut",
    "Harga beras naik terus, warga mengeluh di pasar pagi ini",
    "Kemacetan parah di tol dalam kota, sudah dua jam belum bergerak 😩",
    "Sugeng enjang, ꦱꦸꦒꦼꦁꦲꦺꦚ꧀ꦗꦁ — semoga hari ini lancar semua",
    "Terima kasih petugas damkar yang sigap membantu evakuasi warga 🙏",
    "Listrik padam sejak subuh, belum ada kabar dari PLN",
    "Jalan berlubang di depan sekolah belum juga diperbaiki, bahaya untuk anak-anak",
    "Antrean BPJS mengular dari jam enam pagi, sistem antrean daringnya error",
    "Kualitas udara hari ini buruk sekali, pakai masker kalau keluar rumah",
    "Pembangunan trotoar baru bagus, tapi drainasenya perlu dicek lagi",
]
CITIES = ["Jakarta", "Bandung", "Surabaya", "Yogyakarta", "Medan", "", "Indonesia", "Makassar"]
_ID = re.compile(r"(?<![0-9A-Za-z])([0-9]{15,20})(?![0-9A-Za-z])")
_MEDIA_FILE = re.compile(r"(https://(?:pbs|video)\.twimg\.com/[^\"\s?]*/)([A-Za-z0-9_-]{6,})(\.(?:jpg|png|mp4|webp|m3u8))")


def h(salt: str, s: str, n: int = 8) -> str:
    return hashlib.sha256(f"{salt}:{s}".encode()).hexdigest()[:n]


def fake_id(salt: str, real: str) -> str:
    # Panjang sama, digit awal 1 agar tetap terlihat seperti snowflake; deterministik per garam.
    d = str(int(hashlib.sha256(f"{salt}:id:{real}".encode()).hexdigest(), 16))
    return "1" + d[: len(real) - 1]


def collect_handles(o, out: set) -> None:
    if isinstance(o, dict):
        for k, v in o.items():
            if k in ("screen_name", "in_reply_to_screen_name", "username") and isinstance(v, str) and v:
                out.add(v)
            else:
                collect_handles(v, out)
    elif isinstance(o, list):
        for v in o:
            collect_handles(v, out)


# Kunci struktural yang nilainya dipertahankan (enum/format/ID yang sudah diganti). Nilai string lain diganti.
KEEP = {
    "__typename", "entryId", "entryType", "itemType", "cursorType", "displayTreatment", "created_at", "lang",
    "type", "content_type", "media_key", "id_str", "rest_id", "conversation_id_str", "user_id_str",
    "in_reply_to_status_id_str", "in_reply_to_user_id_str", "quoted_status_id_str", "id", "tweetDisplayType",
    "state", "key", "userLabelType", "icon_name", "translator_type", "profile_image_shape", "verified_type",
    "source", "screen_name", "in_reply_to_screen_name", "media_url_https", "ext_alt_text", "card_platform",
    "scribe_key", "component", "element", "moduleDisplayType", "clientEventInfo", "feedbackKeys",
    "possibly_sensitive", "can_dm", "visibility", "highlights", "sensitive_media_warning", "media_availability",
    "reason", "value_type", "string_type", "boolean_value", "edit_tweet_ids", "editable_until_msecs",
    "is_edit_eligible", "edits_remaining", "status", "count", "vanity_url",
}


def _b64_id(v: str, salt: str | None = None):
    """ID GraphQL base64 ("User:123", "Tweet:…", "ApiMedia:<biner>"). Dengan salt → versi palsu; tanpa → cek saja."""
    try:
        raw = base64.b64decode(v, validate=True)
    except (binascii.Error, ValueError):
        return None
    head, sep, rest = raw.partition(b":")
    if not sep or not head.isalpha() or not head[:1].isupper():
        return None
    if salt is None:
        return True
    if rest.isdigit():
        new = fake_id(salt, rest.decode())
        return base64.b64encode(head + b":" + new.encode()).decode()
    return base64.b64encode(head + b":anon" + h(salt, v, 8).encode()).decode()


def anon_url(salt: str, u: str, display: bool = False) -> str:
    if re.match(r"^https?://(pbs|video|abs)\.twimg\.com/", u) or re.match(r"^https?://(x|twitter)\.com/akun_", u):
        return u
    if "t.co/" in u:
        return "https://t.co/anon" + h(salt, u, 6)
    return ("contoh.example/" if display else "https://contoh.example/") + h(salt, u, 8)


def scrub(o, salt: str, counter: list, parent_key: str = "") -> None:
    """Mengganti setiap string bukan-struktural dengan nilai sintetis (pendekatan daftar-izin)."""
    items = o.items() if isinstance(o, dict) else enumerate(o) if isinstance(o, list) else []
    for k, v in list(items):
        key = k if isinstance(k, str) else parent_key
        if isinstance(v, (dict, list)):
            scrub(v, salt, counter, key)
            continue
        if not isinstance(v, str) or not v:
            continue
        if key in ("full_text", "text", "preview_text"):
            nv = TEXTS[counter[0] % len(TEXTS)]
            counter[0] += 1
            if isinstance(o, dict) and "lang" in o:
                o["lang"] = "in"  # kode X untuk bahasa Indonesia (teks sintetis berbahasa Indonesia)
        elif key == "name" and isinstance(o, dict) and "binding_values" in o:
            continue  # nama jenis kartu (summary_large_image, poll2choice_text_only, …)
        elif key in ("name", "title"):
            nv = f"Nama Anon {h(salt, v, 4)}"
        elif key in ("description", "bio"):
            nv = ""
        elif key == "location":
            nv = CITIES[int(h(salt, v, 4), 16) % len(CITIES)]
        elif key in ("profile_image_url_https", "profile_image_url") or "profile_images/" in v:
            nv = f"https://pbs.twimg.com/profile_images/1000000000000000000/anon{h(salt, v, 6)}_normal.jpg"
        elif key == "profile_banner_url":
            nv = "https://pbs.twimg.com/profile_banners/1000000000000000000/1700000000"
        elif key == "value" and isinstance(o, dict) and o.get("cursorType"):
            nv = f"DAACCgACANON{h(salt, v, 16)}"
        elif key == "id" and _b64_id(v) is not None:
            nv = _b64_id(v, salt)
        elif v.isdigit():
            continue  # ID/angka (ID sudah diganti peta ID palsu)
        elif "profile_banners/" in v:
            nv = "https://pbs.twimg.com/profile_banners/1000000000000000000/1700000000"
        elif key == "controllerData":
            nv = "DAACDAAFANON"
        elif key in KEEP and not v.startswith("http"):
            continue
        elif v.startswith("http"):
            nv = anon_url(salt, v, display=False)
        elif key == "display_url":
            nv = anon_url(salt, "https://" + v, display=True)
        elif key.endswith("_handle"):
            nv = "anon"
        elif re.fullmatch(r"[A-Z][a-z]+|[A-Z][A-Z_]+", v) and len(v) <= 24:
            continue  # enum pendek (mis. "Business", "LIGHT"); bukan teks bebas
        else:
            nv = "anon"
        o[k] = nv

def collect_ids(o, out: set) -> None:
    if isinstance(o, dict):
        for k, v in o.items():
            if (k == "rest_id" or k.endswith("id_str") or k == "id") and isinstance(v, (str, int)) and str(v).isdigit():
                if len(str(v)) >= 5:
                    out.add(str(v))
            elif k.endswith("ids_str") and isinstance(v, list):
                out.update(str(x) for x in v if str(x).isdigit())
            else:
                collect_ids(v, out)
    elif isinstance(o, list):
        for v in o:
            collect_ids(v, out)


def anonymize(obj, salt: str):
    handles: set = set()
    collect_handles(obj, handles)
    ids: set = set()
    collect_ids(obj, ids)
    hmap = {x: f"akun_{h(salt, x.lower())}" for x in handles}
    text = json.dumps(obj, ensure_ascii=False)
    text = _ID.sub(lambda m: fake_id(salt, m.group(1)), text)
    for real in sorted((x for x in ids if len(x) < 15), key=len, reverse=True):
        text = re.sub(rf"(?<![0-9A-Za-z]){real}(?![0-9A-Za-z])", fake_id(salt, real), text)
    for real in sorted(hmap, key=len, reverse=True):
        text = re.sub(rf"(?<![A-Za-z0-9_]){re.escape(real)}(?![A-Za-z0-9_])", hmap[real], text, flags=re.I)
    text = _MEDIA_FILE.sub(lambda m: m.group(1) + "anon" + h(salt, m.group(2), 10) + m.group(3), text)
    obj = json.loads(text)
    scrub(obj, salt, [int(h(salt, "teks", 2), 16)])
    # Entitas pengguna (bio/URL pribadi) dibuang.
    def drop_user_entities(o):
        if isinstance(o, dict):
            if "screen_name" in o and "entities" in o and isinstance(o["entities"], dict):
                o["entities"] = {"description": {"urls": []}}
            for v in o.values():
                drop_user_entities(v)
        elif isinstance(o, list):
            for v in o:
                drop_user_entities(v)

    drop_user_entities(obj)
    return obj


def main() -> int:
    src, dst, salt = sys.argv[1], sys.argv[2], sys.argv[3]
    with open(src, encoding="utf-8") as f:
        obj = json.load(f)
    out = anonymize(obj, salt)
    with open(dst, "w", encoding="utf-8", newline="\n") as f:
        json.dump(out, f, ensure_ascii=False, separators=(",", ":"))
        f.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
