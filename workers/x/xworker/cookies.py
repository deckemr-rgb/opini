"""Deteksi format sesi akun X dari teks `opini account add` → dict cookie.

Format yang dikenali: ekspor JSON (array {name,value,domain,…}, objek {nama: nilai}, atau {"cookies": [...]}),
cookies.txt Netscape, header `Cookie: a=b; c=d` / `a=b; c=d`, dan base64 dari salah satunya.
Pesan galat TIDAK PERNAH memuat isi rahasia.
"""

from __future__ import annotations

import base64
import binascii
import json

from .contract import AccountBlocked

REQUIRED = ("auth_token", "ct0")
_X_DOMAINS = ("x.com", "twitter.com")


def _domain_ok(domain: str) -> bool:
    d = domain.strip().lstrip(".").lower()
    return not d or any(d == x or d.endswith("." + x) for x in _X_DOMAINS)


def _from_json(obj) -> dict[str, str] | None:
    if isinstance(obj, dict) and isinstance(obj.get("cookies"), (list, dict)):
        obj = obj["cookies"]
    if isinstance(obj, list):
        out: dict[str, str] = {}
        for c in obj:
            if not isinstance(c, dict) or "name" not in c or "value" not in c:
                continue
            if not _domain_ok(str(c.get("domain") or "")):
                continue
            out[str(c["name"])] = str(c["value"])
        return out
    if isinstance(obj, dict):
        return {str(k): str(v) for k, v in obj.items() if isinstance(v, (str, int))}
    return None


def _from_netscape(text: str) -> dict[str, str] | None:
    out: dict[str, str] = {}
    seen_line = False
    for line in text.splitlines():
        line = line.strip()
        if line.startswith("#HttpOnly_"):
            line = line[len("#HttpOnly_") :]
        elif not line or line.startswith("#"):
            continue
        parts = line.split("\t")
        if len(parts) < 7:
            return None
        seen_line = True
        if _domain_ok(parts[0]):
            out[parts[5]] = parts[6]
    return out if seen_line else None


def _from_header(text: str) -> dict[str, str] | None:
    t = text.strip()
    if t.lower().startswith("cookie:"):
        t = t[len("cookie:") :]
    out: dict[str, str] = {}
    for part in t.replace("\n", ";").split(";"):
        if "=" not in part:
            continue
        k, v = part.split("=", 1)
        k = k.strip()
        if k:
            out[k] = v.strip().strip('"')
    return out or None


def _parse_text(text: str) -> dict[str, str] | None:
    t = text.strip().lstrip("\ufeff")
    if not t:
        return None
    if t[0] in "[{":
        try:
            return _from_json(json.loads(t))
        except json.JSONDecodeError:
            return None
    if "\t" in t:
        r = _from_netscape(t)
        if r is not None:
            return r
    return _from_header(t)


def parse_secret(secret: str) -> dict[str, str]:
    """Mengembalikan cookie sesi X. AccountBlocked (exit 11) bila sesi tidak bisa dipakai."""
    if not secret or not secret.strip():
        raise AccountBlocked("sesi akun X kosong; tambahkan ulang dengan `opini account add --platform x`")
    cookies = _parse_text(secret)
    if not cookies or not all(cookies.get(k) for k in REQUIRED):
        # Coba base64 (beberapa ekstensi mengekspor sesi terenkode).
        compact = "".join(secret.split())
        try:
            dec = base64.b64decode(compact, validate=True).decode("utf-8")
        except (binascii.Error, UnicodeDecodeError, ValueError):
            dec = ""
        alt = _parse_text(dec) if dec else None
        if alt and all(alt.get(k) for k in REQUIRED):
            cookies = alt
    if not cookies or not all(cookies.get(k) for k in REQUIRED):
        raise AccountBlocked(
            "sesi akun X tidak memuat cookie auth_token dan ct0 (ekspor ulang cookie x.com setelah login)"
        )
    return cookies
