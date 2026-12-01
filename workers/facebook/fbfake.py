"""Klien facebook-gql-scraper tiruan untuk test (tanpa jaringan, tanpa login).

Mengembalikan TEKS respons GraphQL mentah dari skenario; penguraiannya tetap memakai parser asli pustaka
(fbworker.parse_payload), sehingga skenario harus berbentuk persis seperti yang dibaca pustaka.

Skenario JSON (tests/scenarios/*.json):
{
  "search_pages": [<respons mentah SearchCometResultsPaginatedResultsQuery>, ...],  # disambung lewat end_cursor
  "comments":     {"<post_id>": <respons mentah CommentsListComponentsPaginationQuery>},
  "raise":        {"exc": "RateLimitExceededError", "msg": "...", "at_call": 1},   # opsional
  "html_at_call": 1,                                                             # opsional: halaman login
  "require_secret": true                                                         # bawaan: rahasia harus sah
}
"""

from __future__ import annotations

import base64
import builtins
import json
from typing import Any, Optional

import fbworker as W


def _exc(name: str, msg: str) -> BaseException:
    if hasattr(W, name):
        return getattr(W, name)(msg)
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
    from facebook_gql_scraper import exceptions as E

    return getattr(E, name)(msg)


class FakeClient:
    def __init__(self, scenario: dict):
        self.s = scenario
        self.calls = 0
        self.requests: list[dict] = []

    @classmethod
    def from_file(cls, path: str, req: Optional[W.Request] = None) -> "FakeClient":
        with open(path, encoding="utf-8") as f:
            sc = json.load(f)
        if req is not None and sc.get("require_secret", True):
            W.parse_secret(req.secret)  # sama dengan klien asli: sesi tak sah → exit 11
        return cls(sc)

    def _tick(self) -> Optional[str]:
        self.calls += 1
        r = self.s.get("raise")
        if r and self.calls >= int(r.get("at_call", 1)):
            raise _exc(r["exc"], r.get("msg", "tiruan"))
        h = self.s.get("html_at_call")
        if h and self.calls >= int(h):
            return "<!DOCTYPE html><html><head><title>Log in to Facebook</title></head><body>login</body></html>"
        return None

    def search_page(self, text: str, cursor: Optional[str], recent: bool, since: Any = None, until: Any = None) -> str:
        self.requests.append({"text": text, "cursor": cursor, "recent": recent})
        html = self._tick()
        if html:
            return html
        pages = self.s.get("search_pages") or []
        idx = 0
        if cursor:
            idx = -1
            for i, p in enumerate(pages):
                pi = p["data"]["serpResponse"]["results"].get("page_info") or {}
                if pi.get("end_cursor") == cursor:
                    idx = i + 1
            if idx < 0 or idx >= len(pages):
                raise W.WorkerExit(W.EXIT_BAD_INPUT, "cursor tiruan tidak dikenal")
        if not pages:
            return json.dumps({"data": {"serpResponse": {"results": {"edges": [], "page_info": {}}}}})
        return json.dumps(pages[idx], ensure_ascii=False)

    def comments_page(self, feedback_id: str, cursor: Optional[str]) -> str:
        self._tick()
        post_id = base64.b64decode(feedback_id).decode().split(":", 1)[1]
        c = (self.s.get("comments") or {}).get(post_id)
        if c is None:
            c = {"data": {"node": {"__typename": "Feedback", "id": feedback_id,
                                   "comment_rendering_instance_for_feed_location": {"comments": {"edges": []}}}}}
        return json.dumps(c, ensure_ascii=False)
