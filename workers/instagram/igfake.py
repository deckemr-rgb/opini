"""Klien instagrapi tiruan untuk test (tanpa jaringan, tanpa login).

Skenario JSON (tests/scenarios/*.json):
{
  "tag_pages":   [<respons mentah tags/{tag}/sections/>, ...],   # diurai extract_media_v1 asli pustaka
  "reels_pages": [<respons mentah fbsearch/reels_serp/>, ...],
  "comments":    [<komentar mentah private API>, ...],
  "raise":       {"exc": "RateLimitError", "msg": "...", "at_call": 1},   # opsional: galat pada panggilan ke-n
  "require_secret": true                                                   # bawaan: rahasia harus sah
}
Kursor halaman tiruan: "p<indeks>" dibungkus base64 seperti instagrapi agar bentuknya realistis.
"""

from __future__ import annotations

import base64
import builtins
import json
from typing import Any, Optional

import igworker as W


def _exc(name: str, msg: str) -> BaseException:
    if hasattr(builtins, name):
        return getattr(builtins, name)(msg)
    if name == "ValidationError":
        from pydantic import BaseModel

        class _M(BaseModel):
            x: int

        try:
            _M(x="bukan angka")
        except Exception as e:  # pydantic.ValidationError asli
            return e
    from instagrapi import exceptions as E

    cls = getattr(E, name)
    return cls(msg)


class FakeClient:
    def __init__(self, scenario: dict):
        self.s = scenario
        self.calls = 0

    @classmethod
    def from_file(cls, path: str, req: Optional[W.Request] = None) -> "FakeClient":
        with open(path, encoding="utf-8") as f:
            sc = json.load(f)
        if req is not None and sc.get("require_secret", True):
            W.parse_secret(req.secret)  # sama dengan klien asli: sesi tak sah → exit 11
        return cls(sc)

    def _tick(self) -> None:
        self.calls += 1
        r = self.s.get("raise")
        if r and self.calls >= int(r.get("at_call", 1)):
            raise _exc(r["exc"], r.get("msg", "tiruan"))

    @staticmethod
    def _idx(max_id: Optional[str]) -> int:
        if not max_id:
            return 0
        try:
            return int(json.loads(base64.b64decode(max_id))[0][1:])
        except Exception:
            return int(str(max_id).lstrip("p"))

    def hashtag_medias_v1_chunk(self, name: str, max_amount: int = 27, tab_key: str = "top",
                                max_id: Optional[str] = None) -> tuple[list, Optional[str]]:
        from instagrapi.extractors import extract_media_v1

        self._tick()
        pages = self.s.get("tag_pages") or []
        i = self._idx(max_id)
        if i >= len(pages):
            return [], None
        result = pages[i]
        medias = []
        for section in result["sections"]:
            for node in (section.get("layout_content") or {}).get("medias") or []:
                medias.append(extract_media_v1(node["media"]))
        nxt = None
        if result.get("more_available") and i + 1 < len(pages):
            nxt = base64.b64encode(json.dumps([f"p{i + 1}", result.get("next_media_ids") or []]).encode()).decode()
        return medias[:max_amount] if max_amount else medias, nxt

    def fbsearch_reels_v2(self, query: str, reels_max_id: Optional[str] = None, rank_token: Any = None) -> dict:
        self._tick()
        pages = self.s.get("reels_pages") or []
        i = self._idx(reels_max_id)
        if i >= len(pages):
            return {"status": "ok", "has_more": False}
        p = dict(pages[i])
        if p.get("has_more") and i + 1 < len(pages):
            p["reels_max_id"] = f"p{i + 1}"
        return p

    def media_search_top_gql(self, query: str) -> list:
        from instagrapi.extractors import extract_media_v1

        self._tick()
        return [extract_media_v1(media) for media in self.s.get("top_posts", [])]

    def media_comments_chunk(self, media_id: str, max_amount: int, min_id: Any = None) -> tuple[list, Any]:
        from instagrapi.extractors import extract_comment

        self._tick()
        out = []
        for c in self.s.get("comments") or []:
            c = dict(c)
            out.append(extract_comment(c))
        return out[:max_amount], None
