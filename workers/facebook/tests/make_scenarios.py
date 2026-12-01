"""Bangun skenario respons GraphQL Facebook mentah yang DIANONIMKAN → tests/scenarios/*.json.

Strukturnya mengikuti persis jalur yang dibaca parser facebook-gql-scraper 0.12.0
(unifiedFacebookParser.parse_facebook_serp_search, _parse_feed_post, _parse_post_attachments,
_parse_node_media, parse_facebook_comments): edge SERP ``rendering_strategy.view_model.click_model.story``
dengan ``comet_sections`` (content/context_layout/feedback), ``actors``, ``attachments``; komentar di
``data.node.comment_rendering_instance_for_feed_location.comments.edges``. Semua handle/ID/nama/URL CDN
tiruan (akun_fb_NN, ID 9000…); tidak ada cookie/token.

Jalankan: python -I -X utf8 tests/make_scenarios.py
"""

from __future__ import annotations

import base64
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "scenarios")
CDN = "https://scontent.xx.fbcdn.net/v/t39.30808-6"
VCDN = "https://video.xx.fbcdn.net/v/t42.1790-2"
T0 = 1795996800  # 2026-11-30T00:00:00Z


def b64(s: str) -> str:
    return base64.b64encode(s.encode()).decode()


def actor(n: int, profile_php: bool = False) -> dict:
    uid = f"9000000000{n:02d}"
    url = f"https://www.facebook.com/profile.php?id={uid}" if profile_php else f"https://www.facebook.com/akun_fb_{n:02d}"
    return {"__typename": "User", "id": uid, "name": f"Nama Anon {n:02d}", "url": url}


def photo(mid: str) -> dict:
    return {"styles": {"__typename": "StoryAttachmentPhotoStyleRenderer", "attachment": {
        "media": {"__typename": "Photo", "id": mid, "image": {"uri": f"{CDN}/{mid}_n.jpg?_nc_cat=1"},
                  "created_time": None}}}}


def video(mid: str, ms: int) -> dict:
    return {"styles": {"__typename": "StoryAttachmentVideoStyleRenderer", "attachment": {
        "media": {"__typename": "Video", "id": mid, "playable_duration_in_ms": ms,
                  "preferred_thumbnail": {"image": {"uri": f"{CDN}/{mid}_thumb.jpg"}},
                  "videoDeliveryResponseFragment": {"videoDeliveryResponseResult": {"progressive_urls": [
                      {"progressive_url": f"{VCDN}/{mid}_hd.mp4", "failure_reason": None,
                       "metadata": {"quality": "HD"}}]}}}}}}


def link(mid: str) -> dict:
    return {"styles": {"__typename": "StoryAttachmentFallbackStyleRenderer", "attachment": {
        "media": {"__typename": "GenericAttachmentMedia", "id": mid},
        "story_attachment_link_renderer": {"attachment": {"web_link": {"url": "https://news.example.id/artikel-anon"}}}}}}


def story(pid: str, n: int, text: str | None, ts: int, react: int, share: int, comments: int,
          attachments: list | None = None, title: str | None = None, typename: str = "Story",
          profile_php: bool = False) -> dict:
    a = actor(n, profile_php)
    handle_path = a["url"].replace("https://www.facebook.com/", "")
    www = (f"https://www.facebook.com/permalink.php?story_fbid={pid}&id={a['id']}" if profile_php
           else f"https://www.facebook.com/{handle_path}/posts/pfbid0Anon{pid}")
    content = {"__typename": "Story", "wwwURL": www}
    if text is not None:
        content["message"] = {"text": text, "ranges": []}
    s = {
        "__typename": "Story",
        "id": b64(f"S:_I{a['id']}:{pid}"),
        "post_id": pid,
        "creation_time": ts,
        "actors": [a],
        "attachments": attachments or [],
        "comet_sections": {
            "content": {"story": content},
            "feedback": {"story": {"story_ufi_container": {"story": {
                "shareable_from_perspective_of_feed_ufi": {"__typename": typename, "id": pid},
                "feedback_context": {"feedback_target_with_context": {
                    "id": b64(f"feedback:{pid}"),
                    "comet_ufi_summary_and_actions_renderer": {"feedback": {"adaptive_ufi_action_renderers": [
                        {"__typename": "UFIStoryReactActionRenderer", "feedback": {
                            "reaction_count": {"count": react},
                            "reaction_display_config": {"reaction_display_strategy": "NONE"}}},
                        {"__typename": "UFIStoryCommentActionRenderer", "feedback": {}},
                        {"__typename": "XFBUFIAdaptiveShareActionRenderer", "feedback": {"share_count": {"count": share}}},
                    ], "top_reactions": {"edges": [
                        {"node": {"id": "1635855486666999", "localized_name": "Like"}, "reaction_count": react}]}}},
                    "comment_rendering_instance": {"comments": {"total_count": comments}},
                }},
            }}}},
        },
    }
    if title:
        s["comet_sections"]["context_layout"] = {"story": {"comet_sections": {"title": {"story": {"title": {"text": title}}}}}}
    return s


def post_edge(st: dict, role: str = "TOP_PUBLIC_POSTS") -> dict:
    return {"node": {"role": role, "__typename": "SearchRenderable"},
            "rendering_strategy": {"__typename": "SearchEndpointResultRenderingStrategy",
                                   "view_model": {"__typename": "SearchStoryViewModel", "click_model": {"story": st}}}}


def user_edge(n: int) -> dict:
    a = actor(n)
    return {"node": {"role": "ENTITY_USER"}, "rendering_strategy": {"view_model": {
        "profile": {"__typename": "User", "id": a["id"], "name": a["name"], "url": a["url"],
                    "profile_picture": {"uri": f"{CDN}/p{n}.jpg"}, "is_verified": False},
        "logging_model": {"tapped_result_id": a["id"]}}}}


def serp(edges: list, cursor: str | None) -> dict:
    return {"data": {"serpResponse": {"results": {
        "edges": edges, "page_info": {"has_next_page": bool(cursor), "end_cursor": cursor}}}},
        "extensions": {"is_final": True}}


def comment_edge(pid: str, cid: str, n: int, text: str, ts: int, likes: int) -> dict:
    a = actor(n)
    return {"node": {"__typename": "Comment", "id": b64(f"comment:{pid}_{cid}"), "created_time": ts,
                     "body": {"text": text}, "attachments": [],
                     "author": {**a, "gender": "UNKNOWN", "profile_picture_depth_0": {"uri": f"{CDN}/c{n}.jpg"}},
                     "feedback": {"id": b64(f"feedback:{pid}_{cid}"), "reactors": {"count_reduced": likes},
                                  "replies_fields": {"total_count": 0}}}}


def comments(pid: str, edges: list) -> dict:
    return {"data": {"node": {"__typename": "Feedback", "id": b64(f"feedback:{pid}"),
                              "comment_rendering_instance_for_feed_location": {"comments": {
                                  "edges": edges, "page_info": {"has_next_page": False, "end_cursor": None}}}}},
            "extensions": {"is_final": True}}


def build() -> dict[str, dict]:
    p1 = serp([
        post_edge(story("900100000000001", 1, "Banjir lagi di Jakarta Timur 🌧️ warga butuh perahu karet", T0 - 3600, 120, 14, 3,
                        [photo("900200000000001")])),
        user_edge(9),  # hasil profil: diabaikan worker (filter post)
        post_edge(story("900100000000002", 2, "ꦧꦚ꧀ꦗꦶꦂ ꦗꦏꦂꦠ — banjir jakarta wis surut durung?", T0 - 7200, 8, 0, 0,
                        profile_php=True), role="PUBLIC_POSTS"),
        post_edge(story("900100000000003", 3, "Video genangan di Kampung Melayu", T0 - 10800, 55, 9, 2,
                        [video("900300000000003", 31400)])),
        post_edge(story("900100000000004", 4, None, T0 - 14400, 1, 0, 0, [photo("900200000000004")],
                        typename="Photo")),  # unggahan foto tanpa teks → media_post, dibuang worker
        post_edge(story("900100000000005", 5, "Pemprov janji normalisasi kali, kapan?", T0 - 18000, 40, 3, 0,
                        [link("900400000000005")], title="Nama Anon 05 membagikan tautan.")),
    ], "AbqAnonCursor01")
    p2 = serp([
        post_edge(story("900100000000005", 5, "Pemprov janji normalisasi kali, kapan?", T0 - 18000, 40, 3, 0)),  # duplikat
        post_edge(story("900100000000006", 6, "Posko pengungsian di GOR butuh selimut", T0 - 86400 * 2, 12, 1, 1)),
        post_edge(story("900100000000007", 7, "Banjir rob Muara Baru, jalan ditutup", T0 - 86400 * 9, 3, 0, 0)),  # tua
    ], None)
    deep = serp([
        post_edge(story("900100000000001", 1, "Banjir lagi di Jakarta Timur 🌧️ warga butuh perahu karet", T0 - 3600, 120, 14, 3,
                        [photo("900200000000001")])),
        post_edge(story("900100000000003", 3, "Video genangan di Kampung Melayu", T0 - 10800, 55, 9, 2,
                        [video("900300000000003", 31400)])),
    ], None)
    cm = {
        "900100000000001": comments("900100000000001", [
            comment_edge("900100000000001", "700000000000011", 11, "Semoga cepat surut, aamiin 🙏", T0 - 3000, 4),
            comment_edge("900100000000001", "700000000000012", 12, "Pemerintah harus tanggap!", T0 - 2900, 9),
            comment_edge("900100000000001", "700000000000013", 13, "", T0 - 2800, 0),  # stiker tanpa teks
        ]),
        "900100000000003": comments("900100000000003", [
            comment_edge("900100000000003", "700000000000031", 14, "Itu dekat rumah saya", T0 - 9000, 1),
        ]),
    }
    base = {"search_pages": [p1, p2]}
    return {
        "search.json": base,
        "deep.json": {"search_pages": [deep], "comments": cm},
        "ratelimit.json": {**base, "raise": {"exc": "RateLimitExceededError", "msg": "'Facebook rate limit exceeded.", "at_call": 1}},
        "checkpoint.json": {**base, "raise": {"exc": "SessionExpiredError", "msg": "Facebook Cookies are expired.", "at_call": 1}},
        "schema.json": {**base, "raise": {"exc": "SchemaChangedError", "msg": "Facebook GraphQL schema for 'SearchCometResultsPaginatedResultsQuery' required variables no longer match.", "at_call": 1}},
        "loginpage.json": {**base, "html_at_call": 2},
        "transient.json": {**base, "raise": {"exc": "ConnectionError", "msg": "koneksi terputus", "at_call": 2}},
    }


def main() -> None:
    os.makedirs(OUT, exist_ok=True)
    for name, sc in build().items():
        with open(os.path.join(OUT, name), "w", encoding="utf-8", newline="\n") as f:
            json.dump(sc, f, ensure_ascii=False, indent=1)
            f.write("\n")
        print("tulis", name)


if __name__ == "__main__":
    main()
