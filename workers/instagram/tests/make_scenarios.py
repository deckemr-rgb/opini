"""Bangun skenario respons mentah Instagram (anonim) untuk test & fixture.

Bentuk objek meniru respons private API yang diurai instagrapi 3.2.24 (``tags/{tag}/sections/``,
``fbsearch/reels_serp/``, ``media/{id}/comments/``): kunci & tipe diambil dari ``instagrapi.extractors``
(extract_media_v1 / extract_resource_v1 / extract_user_short / extract_comment) dan ``instagrapi.types``.
Semua ID, handle, nama, dan URL CDN adalah pseudonim (akun_ig_XX, cdn contoh); tidak ada cookie/token.

Jalankan: python -I -X utf8 tests/make_scenarios.py  (menulis tests/scenarios/*.json)
"""

import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "scenarios")
CDN = "https://scontent.cdninstagram.example"
BASE_TS = 1764489600  # 2025-11-30T08:00:00Z


def user(n: int, verified: bool = False) -> dict:
    return {
        "pk": str(7100000000 + n), "pk_id": str(7100000000 + n), "id": str(7100000000 + n),
        "username": f"akun_ig_{n:02d}", "full_name": f"Nama Samaran {n:02d}", "is_private": False,
        "is_verified": verified, "profile_pic_id": f"{3300000000000000000 + n}_{7100000000 + n}",
        "profile_pic_url": f"{CDN}/v/t51/profile_{n:02d}.jpg", "has_anonymous_profile_picture": False,
        "fbid_v2": str(17841400000000000 + n), "account_badges": [], "latest_reel_media": 0,
    }


def cands(tag: str) -> dict:
    return {"candidates": [
        {"width": 1080, "height": 1350, "url": f"{CDN}/v/t51/{tag}_1080.jpg"},
        {"width": 640, "height": 800, "url": f"{CDN}/v/t51/{tag}_640.jpg"},
    ]}


def media(n: int, kind: str, caption: str, ts_off: int, likes: int, comments: int, u: int, **extra) -> dict:
    pk = str(3500000000000000000 + n)
    code = f"DAnon{n:06d}"
    m = {
        "taken_at": BASE_TS - ts_off, "pk": pk, "id": f"{pk}_{7100000000 + u}", "fbid": str(17900000000000000 + n),
        "device_timestamp": (BASE_TS - ts_off) * 1000000, "code": code, "caption_is_edited": False,
        "comment_count": comments, "like_count": likes, "has_liked": False, "like_and_view_counts_disabled": False,
        "can_viewer_reshare": True, "is_paid_partnership": False, "comments_disabled": False,
        "user": user(u, verified=(u % 5 == 0)),
        "caption": {"pk": str(17800000000000000 + n), "user_id": str(7100000000 + u), "text": caption,
                    "type": 1, "created_at": BASE_TS - ts_off, "created_at_utc": BASE_TS - ts_off,
                    "content_type": "comment", "status": "Active", "bit_flags": 0, "did_report_as_spam": False,
                    "share_enabled": False, "media_id": pk, "is_covered": False},
        "usertags": {"in": []}, "sponsor_tags": [], "coauthor_producers": [], "has_audio": kind == "clip",
        "organic_tracking_token": "anon-tracking", "integrity_review_decision": "pending",
    }
    if kind == "photo":
        m.update({"media_type": 1, "product_type": "feed", "image_versions2": cands(f"p{n}"),
                  "original_width": 1080, "original_height": 1350})
    elif kind == "clip":
        m.update({"media_type": 2, "product_type": "clips", "image_versions2": cands(f"c{n}"),
                  "original_width": 720, "original_height": 1280, "video_duration": 31.4,
                  "play_count": likes * 37, "view_count": 0,
                  "video_versions": [
                      {"type": 101, "width": 720, "height": 1280, "url": f"{CDN}/o1/v/t16/c{n}_720.mp4", "id": "a"},
                      {"type": 102, "width": 480, "height": 854, "url": f"{CDN}/o1/v/t16/c{n}_480.mp4", "id": "b"},
                  ]})
    elif kind == "album":
        m.update({"media_type": 8, "product_type": "carousel_container", "carousel_media_count": 2,
                  "carousel_media": [
                      {"id": f"{pk}1_1", "pk": f"{pk}1", "media_type": 1, "image_versions2": cands(f"a{n}_1"),
                       "original_width": 1080, "original_height": 1080, "carousel_parent_id": m["id"]},
                      {"id": f"{pk}2_1", "pk": f"{pk}2", "media_type": 2, "image_versions2": cands(f"a{n}_2"),
                       "video_versions": [{"type": 101, "width": 720, "height": 720,
                                           "url": f"{CDN}/o1/v/t16/a{n}_2.mp4", "id": "c"}],
                       "video_duration": 12.0, "original_width": 720, "original_height": 720,
                       "carousel_parent_id": m["id"]},
                  ]})
    m.update(extra)
    return m


def sections(medias: list, more: bool) -> dict:
    return {
        "sections": [{"layout_type": "media_grid", "layout_content": {"medias": [{"media": x} for x in medias]},
                      "feed_type": "media", "explore_item_info": {"num_columns": 3, "total_num_columns": 3,
                                                                    "aspect_ratio": 1, "autoplay": False}}],
        "more_available": more, "next_page": 2 if more else None,
        "next_media_ids": [int(x["pk"]) for x in medias][-3:], "next_max_id": "QVFBYW5vbg==" if more else None,
        "status": "ok",
    }


def comment(n: int, text: str, u: int, ts_off: int) -> dict:
    return {"pk": str(17850000000000000 + n), "user_id": str(7100000000 + u), "text": text, "type": 0,
            "created_at": BASE_TS - ts_off, "created_at_utc": BASE_TS - ts_off, "content_type": "comment",
            "status": "Active", "bit_flags": 0, "did_report_as_spam": False, "share_enabled": False,
            "user": user(u), "comment_like_count": n % 7, "has_liked_comment": False,
            "is_covered": False, "child_comment_count": 0}


def main() -> None:
    os.makedirs(OUT, exist_ok=True)
    p1 = [
        media(1, "photo", "Banjir lagi di Kampung Melayu 🌧️ #banjirjakarta warga mengungsi ke masjid", 600, 120, 14, 1),
        media(2, "clip", "Detik-detik air masuk rumah 😢 #banjirjakarta #jakarta", 1800, 3400, 210, 2),
        media(3, "album", "Posko bantuan buka 24 jam. Butuh selimut & susu bayi 🙏 ꦧꦚ꧀ꦗꦶꦂ #banjirjakarta", 3600, 56, 3, 3),
    ]
    p2 = [
        media(4, "photo", "Pompa air di Pluit belum berfungsi optimal, kata warga #banjirjakarta", 7200, 9, 0, 4),
        media(5, "clip", "Update genangan Jalan Sudirman pagi ini #banjirjakarta", 10800, 780, 41, 5),
        # Duplikat lintas halaman (feed hashtag kadang mengulang post) — harus di-dedup worker.
        media(2, "clip", "Detik-detik air masuk rumah 😢 #banjirjakarta #jakarta", 1800, 3400, 210, 2),
    ]
    tag = {"tag_pages": [sections(p1, True), sections(p2, False)],
           "comments": [comment(1, "Semoga cepat surut ya 🙏", 11, 300), comment(2, "Pemprov ke mana?", 12, 200)]}
    reels = {"reels_pages": [
        {"reels_serp_modules": [{"module_type": "clips", "clips": [{"media": media(6, "clip",
            "Warga Bekasi keluhkan banjir rob, ꦲꦪꦺꦴ ꦒꦺꦴꦠꦺꦴꦁꦫꦺꦴꦪꦺꦴꦁ", 900, 40, 2, 6)},
            {"media": media(7, "clip", "banjir jakarta hari ini parah", 2400, 15, 1, 7)}]}],
         "has_more": True, "rank_token": "anon-rank", "status": "ok"},
        {"reels_serp_modules": [{"module_type": "clips", "clips": [{"media": media(8, "clip",
            "Liputan banjir jakarta dari udara", 5000, 220, 9, 8)}]}], "has_more": False, "status": "ok"},
    ], "tag_pages": [sections([media(9, "photo", "#banjirjakarta jalan tergenang", 4000, 3, 0, 9)], False)]}
    files = {
        "hashtag.json": tag,
        "reels.json": reels,
        "ratelimit.json": {"raise": {"exc": "PleaseWaitFewMinutes", "msg": "Please wait a few minutes", "at_call": 1}},
        "checkpoint.json": {"raise": {"exc": "ChallengeRequired", "msg": "challenge_required", "at_call": 1}},
        "loginrequired.json": {"tag_pages": [sections(p1, True), sections(p2, False)],
                               "raise": {"exc": "LoginRequired", "msg": "login_required", "at_call": 2}},
        "schema.json": {"tag_pages": [{"status": "ok", "more_available": False, "items_baru": []}]},
        "notfound.json": {"raise": {"exc": "HashtagNotFound", "msg": "not found", "at_call": 1}},
        "transient.json": {"raise": {"exc": "ClientConnectionError", "msg": "connection reset", "at_call": 1}},
    }
    for name, obj in files.items():
        with open(os.path.join(OUT, name), "w", encoding="utf-8", newline="\n") as f:
            json.dump(obj, f, ensure_ascii=False, indent=1)
            f.write("\n")
    print("ok", len(files))


if __name__ == "__main__":
    main()
