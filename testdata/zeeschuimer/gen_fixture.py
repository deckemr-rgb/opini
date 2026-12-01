# Generator fixture anonim importer 4CAT/Zeeschuimer (struktur dari map_item 4CAT & modul Zeeschuimer).
import json, os, sys, calendar, datetime
root = sys.argv[1]
def ts(s):  # "2026-11-30 08:12:00" UTC -> epoch
    return calendar.timegm(datetime.datetime.strptime(s, "%Y-%m-%d %H:%M:%S").timetuple())
def rfc_x(s):
    d = datetime.datetime.strptime(s, "%Y-%m-%d %H:%M:%S")
    return d.strftime("%a %b %d %H:%M:%S +0000 %Y")
UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0"
def env(module, item_id, data, url, src, nav="1:3:0", tc=1764576000000):
    return {"nav_index": nav, "item_id": item_id, "timestamp_collected": tc, "last_updated": tc,
            "source_platform": module, "source_platform_url": url, "source_url": src,
            "user_agent": UA, "data": data, "id": 17}
def user_new(rid, sn, name, followers, created, blue=False, loc="Jakarta"):
    return {"__typename": "User", "id": "VXNlcjo" + rid, "rest_id": rid, "is_blue_verified": blue,
            "core": {"created_at": rfc_x(created), "name": name, "screen_name": sn},
            "avatar": {"image_url": "https://pbs.twimg.com/profile_images/1000000000000000001/anon_normal.jpg"},
            "location": {"location": loc},
            "relationship_counts": {"followers": followers, "following": 10},
            "profile_bio": {"description": "bio anonim"},
            "legacy": {"followers_count": followers, "friends_count": 10, "description": "bio anonim"}}
def user_old(rid, sn, name, followers, created):
    return {"__typename": "User", "id": "VXNlcjo" + rid, "rest_id": rid, "is_blue_verified": False,
            "legacy": {"created_at": rfc_x(created), "name": name, "screen_name": sn, "followers_count": followers,
                       "friends_count": 3, "location": "Bandung",
                       "profile_image_url_https": "https://pbs.twimg.com/profile_images/1000000000000000002/anon_normal.jpg"}}
def tweet(rid, user, text, created, *, reply_to=None, media=None, views="900", note=None, lang="in", rt=None, fav=12, conv=None):
    legacy = {"bookmark_count": 1, "bookmarked": False, "created_at": rfc_x(created),
              "conversation_id_str": conv or rid, "display_text_range": [0, len(text)],
              "entities": {"hashtags": [], "symbols": [], "timestamps": [], "urls": [], "user_mentions": []},
              "favorite_count": fav, "favorited": False, "full_text": text, "is_quote_status": False,
              "lang": lang, "quote_count": 0, "reply_count": 3, "retweet_count": 1, "retweeted": False,
              "user_id_str": user["rest_id"], "id_str": rid}
    if reply_to:
        legacy["in_reply_to_status_id_str"] = reply_to
        legacy["in_reply_to_screen_name"] = "akun_lain"
    if media:
        legacy["extended_entities"] = {"media": media}
        legacy["entities"]["media"] = media[:1]
    if rt:
        legacy["retweeted_status_result"] = {"result": rt}
    t = {"__typename": "Tweet", "rest_id": rid,
         "core": {"user_results": {"result": user}},
         "unmention_data": {}, "edit_control": {"edit_tweet_ids": [rid], "editable_until_msecs": "1764577000000",
         "is_edit_eligible": True, "edits_remaining": "5"}, "is_translatable": False,
         "views": {"count": views, "state": "EnabledWithCount"},
         "source": "<a href=\"https://mobile.twitter.com\" rel=\"nofollow\">Twitter Web App</a>",
         "legacy": legacy}
    if note:
        t["note_tweet"] = {"is_expandable": True, "note_tweet_results": {"result": {"id": "Tm90ZVR3ZWV0OjE=", "text": note,
                           "entity_set": {"hashtags": [], "symbols": [], "urls": [], "user_mentions": []}}}}
    return t
photo = {"display_url": "pic.x.com/anon1", "expanded_url": "https://x.com/akun_7f3a2c1d/status/1864000000000000002/photo/1",
         "id_str": "1864000000000000900", "media_key": "3_1864000000000000900",
         "media_url_https": "https://pbs.twimg.com/media/AnonFoto01.jpg", "type": "photo", "url": "https://t.co/anon1",
         "original_info": {"height": 1080, "width": 1920}}
video = {"display_url": "pic.x.com/anon2", "expanded_url": "https://x.com/akun_7f3a2c1d/status/1864000000000000003/video/1",
         "id_str": "1864000000000000901", "media_key": "7_1864000000000000901",
         "media_url_https": "https://pbs.twimg.com/amplify_video_thumb/1864000000000000901/img/anon.jpg", "type": "video",
         "url": "https://t.co/anon2",
         "video_info": {"aspect_ratio": [16, 9], "duration_millis": 31200, "variants": [
             {"content_type": "application/x-mpegURL", "url": "https://video.twimg.com/amplify_video/1864000000000000901/pl/anon.m3u8"},
             {"bitrate": 256000, "content_type": "video/mp4", "url": "https://video.twimg.com/amplify_video/1864000000000000901/vid/avc1/480x270/anon.mp4"},
             {"bitrate": 2176000, "content_type": "video/mp4", "url": "https://video.twimg.com/amplify_video/1864000000000000901/vid/avc1/1280x720/anon.mp4"}]}}
ua = user_new("1500000000000000001", "akun_7f3a2c1d", "Warga Satu", 120, "2019-01-02 03:04:05")
ub = user_old("1500000000000000002", "akun_0b9e44aa", "Warga Dua", 4500, "2015-06-07 08:09:10")
x_lines = [
    env("twitter.com", "1864000000000000001", tweet("1864000000000000001", ua, "Banjir lagi di Kemang 🌧️ ꦧꦚ꧀ꦗꦶꦂ #banjirjakarta", "2026-11-30 08:12:00"),
        "https://x.com/search?q=banjir&src=typed_query&f=live", "https://x.com/i/api/graphql/anon/SearchTimeline"),
    env("twitter.com", "1864000000000000002", tweet("1864000000000000002", ua, "Foto genangan di jalan https://t.co/anon1", "2026-11-30 09:00:00",
        media=[photo], reply_to="1864000000000000001", conv="1864000000000000001"),
        "https://x.com/search?q=banjir&src=typed_query&f=live", "https://x.com/i/api/graphql/anon/SearchTimeline"),
    env("twitter.com", "1864000000000000003", {"__typename": "TweetWithVisibilityResults",
        "tweet": tweet("1864000000000000003", ub, "Teks dipotong…", "2026-11-30 10:30:00", media=[video],
                       note="Teks panjang lebih dari 280 karakter tentang banjir rob di pesisir utara. " * 5)},
        "https://x.com/search?q=banjir&src=typed_query&f=live", "https://x.com/i/api/graphql/anon/SearchTimeline"),
    env("twitter.com", "1864000000000000004", tweet("1864000000000000004", ub, "RT @akun_7f3a2c1d: Banjir lagi…", "2026-11-30 11:00:00",
        rt=tweet("1864000000000000001", ua, "Banjir lagi di Kemang 🌧️ ꦧꦚ꧀ꦗꦶꦂ #banjirjakarta", "2026-11-30 08:12:00"), lang="qme", views=None, fav=0),
        "https://x.com/search?q=banjir&src=typed_query&f=live", "https://x.com/i/api/graphql/anon/SearchTimeline"),
]
# tiktok (respons API item_list yang dicegat Zeeschuimer)
def tt(vid, handle, desc, created, *, image=False, stats_v2=False):
    d = {"id": vid, "desc": desc, "createTime": ts(created), "scheduleTime": 0,
         "author": {"id": "6900000000000000001", "uniqueId": handle, "nickname": "Pengguna Anonim", "verified": False,
                    "avatarThumb": "https://p16-sign-sg.tiktokcdn.com/tos-alisg-avt-0068/anon~c5_100x100.jpeg?x-expires=1764662400",
                    "secUid": "MS4wLjABAAAAanon", "createTime": ts("2020-03-04 05:06:07")},
         "authorStats": {"followerCount": 2300, "followingCount": 50, "heart": 10000, "diggCount": 10, "videoCount": 42},
         "music": {"id": "7000000000000000001", "title": "suara asli - Pengguna Anonim", "authorName": "Pengguna Anonim",
                   "playUrl": "https://sf16-ies-music-sg.tiktokcdn.com/obj/anon.mp3", "duration": 31},
         "stats": {"diggCount": 1500, "shareCount": 40, "commentCount": 120, "playCount": 52000, "collectCount": 77},
         "video": {"id": vid, "height": 1024, "width": 576, "duration": 31, "ratio": "540p",
                   "cover": "https://p16-sign-sg.tiktokcdn.com/obj/tos-alisg-p-0037/anon-cover?x-expires=1764662400",
                   "originCover": "https://p16-sign-sg.tiktokcdn.com/obj/tos-alisg-p-0037/anon-origin?x-expires=1764662400",
                   "playAddr": "https://v16-webapp-prime.tiktok.com/video/tos/alisg/anon/?a=1988&mime_type=video_mp4",
                   "downloadAddr": "https://v16-webapp-prime.tiktok.com/video/tos/alisg/anon-dl/?a=1988",
                   "shareCover": ["", "https://p16-sign-sg.tiktokcdn.com/obj/anon-share?x-expires=1764662400"]},
         "challenges": [{"id": "1", "title": "banjir"}], "textExtra": [{"hashtagName": "banjir"}],
         "textLanguage": "id", "isAd": False, "duetInfo": {"duetFromId": "0"}, "locationCreated": "ID"}
    if stats_v2:
        d["statsV2"] = {k: str(v) for k, v in d.pop("stats").items()}
    if image:
        d["imagePost"] = {"images": [{"imageURL": {"urlList": ["https://p16-sign-sg.tiktokcdn.com/tos-alisg-i-photomode/anon1~tplv.jpeg"]}},
                                     {"imageURL": {"urlList": ["https://p16-sign-sg.tiktokcdn.com/tos-alisg-i-photomode/anon2~tplv.jpeg"]}}]}
    return d
tt_lines = [
    env("tiktok.com", "7440000000000000001", tt("7440000000000000001", "akun_51c0ffee", "Banjir di Bekasi pagi ini 😭 #banjir ꦧꦚ꧀ꦗꦶꦂ", "2026-11-29 23:00:00"),
        "https://www.tiktok.com/search?q=banjir", "https://www.tiktok.com/api/search/general/full/?keyword=banjir"),
    env("tiktok.com", "7440000000000000002", tt("7440000000000000002", "akun_9d2e7b10", "Foto-foto genangan #banjir", "2026-11-30 01:30:00", image=True, stats_v2=True),
        "https://www.tiktok.com/search?q=banjir", "https://www.tiktok.com/api/search/general/full/?keyword=banjir"),
]
def ttc(cid, aweme, reply_id, text, created, handle):
    return {"cid": cid, "aweme_id": aweme, "reply_id": reply_id, "reply_to_reply_id": "0", "text": text,
            "create_time": ts(created), "digg_count": 7, "reply_comment_total": 2 if reply_id == "0" else 0,
            "status": 1, "stick_position": 0, "is_author_digged": False, "author_pin": False, "comment_language": "id",
            "share_info": {"acl": {"code": 0, "extra": "{}"}, "desc": "Komentar", "title": "Banjir di Bekasi pagi ini",
                           "url": "https://www.tiktok.com/@akun_51c0ffee/video/" + aweme + "?_r=1&u_code=anon&share_comment_id=" + cid},
            "user": {"uid": "6900000000000000099", "unique_id": handle, "nickname": "Komentator Anonim", "sec_uid": "MS4wLjABAAAAanon2",
                     "avatar_thumb": {"uri": "anon", "url_list": ["https://p16-sign-sg.tiktokcdn.com/aweme/100x100/anon.jpeg?x-expires=1764662400"]}}}
ttc_lines = [
    env("tiktok-comments", "7440000000000009001", ttc("7440000000000009001", "7440000000000000001", "0", "Semoga cepat surut 🙏", "2026-11-30 02:00:00", "akun_c0mme171"),
        "https://www.tiktok.com/@akun_51c0ffee/video/7440000000000000001", "https://www.tiktok.com/api/comment/list/?aweme_id=7440000000000000001"),
    env("tiktok-comments", "7440000000000009002", ttc("7440000000000009002", "7440000000000000001", "7440000000000009001", "Amin, di sini juga naik", "2026-11-30 02:10:00", "akun_rep1y002"),
        "https://www.tiktok.com/@akun_51c0ffee/video/7440000000000000001", "https://www.tiktok.com/api/comment/reply/list/?comment_id=7440000000000009001"),
]
IG_EPOCH = 1314220021
def igpk(created, seq=1234):
    ms = (ts(created) - IG_EPOCH) * 1000
    return str((ms << 23) | seq)
def ig_user(pk, u):
    return {"pk": pk, "pk_id": pk, "id": pk, "username": u, "full_name": "Akun Anonim", "is_private": False,
            "is_verified": False, "profile_pic_url": "https://scontent-sin6-1.cdninstagram.com/v/t51.2885-19/anon_profile.jpg"}
def cand(name):
    return {"candidates": [{"url": "https://scontent-sin6-1.cdninstagram.com/v/t51.29350-15/" + name + ".jpg", "height": 1350, "width": 1080}]}
def ig_item(created, code, user, caption, media_type, *, carousel=None, video=False, taken=True, ad=False):
    pk = igpk(created)
    d = {"__typename": "XDTMediaDict", "pk": pk, "id": pk + "_" + user["pk"], "code": code,
         "media_type": media_type, "caption": {"pk": "1800000000000000001", "text": caption, "created_at": ts(created)},
         "user": user, "owner": {"pk": user["pk"], "id": user["pk"], "username": user["username"]},
         "like_count": 345, "comment_count": 12, "like_and_view_counts_disabled": False,
         "image_versions2": cand("anon_" + code), "video_versions": None, "carousel_media": None,
         "product_type": "feed", "location": {"pk": 1, "name": "Jakarta, Indonesia", "lat": -6.2, "lng": 106.8}}
    if taken:
        d["taken_at"] = ts(created)
    if video:
        d["product_type"] = "clips"
        d["video_versions"] = [{"type": 101, "url": "https://scontent-sin6-1.cdninstagram.com/o1/v/t16/f2/m86/anon_" + code + ".mp4", "width": 720, "height": 1280}]
        d["play_count"] = 9100
        d["video_duration"] = 15.4
    if carousel:
        d["carousel_media"] = carousel
        d["carousel_media_count"] = len(carousel)
    if ad:
        d["product_type"] = "ad"
        d["link"] = "https://www.facebook.com/ads/ig_redirect/?d=anon"
    return d
u1 = ig_user("5500000000000000001", "akun_1a2b3c4d")
u2 = ig_user("5500000000000000002", "akun_5e6f7a8b")
car = [{"pk": "1", "media_type": 1, "image_versions2": cand("anon_c1"), "video_versions": None},
       {"pk": "2", "media_type": 2, "image_versions2": cand("anon_c2"),
        "video_versions": [{"url": "https://scontent-sin6-1.cdninstagram.com/o1/v/t16/f2/m86/anon_c2.mp4"}]}]
ig_lines = [
    env("instagram.com", "AnonCode01", ig_item("2026-11-28 12:00:00", "AnonCode01", u1, "Banjir di Jakarta Utara #banjir ꦧꦚ꧀ꦗꦶꦂ", 8, carousel=car),
        "https://www.instagram.com/explore/tags/banjir/", "https://www.instagram.com/api/graphql"),
    env("instagram.com", "AnonCode02", ig_item("2026-11-29 07:30:00", "AnonCode02", u2, "Reels evakuasi warga 🚣", 2, video=True),
        "https://www.instagram.com/explore/tags/banjir/", "https://www.instagram.com/api/graphql"),
    env("instagram.com", "AnonCode03", ig_item("2026-11-27 18:45:00", "AnonCode03", u1, "Iklan pompa air", 1, ad=True),
        "https://www.instagram.com/explore/tags/banjir/", "https://www.instagram.com/api/graphql"),
    env("instagram.com", "AnonCode04", {k: v for k, v in ig_item("2026-11-26 06:15:00", "AnonCode04", u2, "Tampilan grid tanpa taken_at", 1, taken=False).items() if k not in ("user",)},
        "https://www.instagram.com/akun_5e6f7a8b/", "https://www.instagram.com/api/graphql"),
]
th = {"pk": "3500000000000000001", "id": "3500000000000000001_6300000000000000001", "code": "DAnonThr01",
      "taken_at": ts("2026-11-30 04:20:00"), "caption": {"text": "Banjir lagi, pemerintah ke mana? 😤"},
      "user": {"pk": "6300000000000000001", "id": "6300000000000000001", "username": "akun_77aa88bb", "is_verified": True,
               "profile_pic_url": "https://scontent-sin6-1.cdninstagram.com/v/t51.2885-19/anon_th.jpg"},
      "like_count": 88, "is_paid_partnership": False, "carousel_media": None,
      "image_versions2": {"candidates": []}, "video_versions": [], "audio": None, "media_type": 19,
      "text_post_app_info": {"direct_reply_count": 9, "repost_count": 4, "quote_count": 1, "reply_to_author": None,
                             "link_preview_attachment": None, "share_info": {"is_reposted_by_viewer": False}}}
th_lines = [env("threads.net", "3500000000000000001_6300000000000000001", th, "https://www.threads.com/search?q=banjir", "https://www.threads.com/api/graphql")]
unsup = [env("9gag.com", "aAnon01", {"id": "aAnon01", "title": "meme", "creationTs": ts("2026-11-30 00:00:00")}, "https://9gag.com/", "https://9gag.com/v1/feed-posts"),
         env("linkedin.com", "urn:li:activity:1", {"id": "x"}, "https://www.linkedin.com/feed/", "https://www.linkedin.com/voyager/api/feed")]
def write(path, lines, raw_tail=()):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        for l in lines:
            f.write(json.dumps(l, ensure_ascii=False, separators=(",", ":")) + "\n")
        for t in raw_tail:
            f.write(t + "\n")
zs = os.path.join(root, "zeeschuimer")
write(os.path.join(zs, "x.ndjson"), x_lines)
write(os.path.join(zs, "tiktok.ndjson"), tt_lines)
write(os.path.join(zs, "tiktok-comments.ndjson"), ttc_lines)
write(os.path.join(zs, "instagram.ndjson"), ig_lines)
write(os.path.join(zs, "threads.ndjson"), th_lines)
write(os.path.join(zs, "campuran-rusak.ndjson"), unsup + [x_lines[0]], ["{bukan json", '{"source_platform":"tiktok.com","data":{"id":"1"}}'])
# 4CAT: dataset .ndjson hasil impor Zeeschuimer = {...data, "__import_meta": {...selain data}}
def fmt4(e):
    d = dict(e["data"]); d["__import_meta"] = {k: v for k, v in e.items() if k != "data"}; return d
fc = os.path.join(root, "4cat")
write(os.path.join(fc, "zeeschuimer-import.ndjson"), [fmt4(l) for l in tt_lines + x_lines[:2] + ig_lines[:2] + th_lines + ttc_lines[:1]])
# X format "adaptive" lama + Instagram Graph tanpa __import_meta (ditebak dari bentuk)
adaptive = {"type": "adaptive", "legacy": {"id_str": "1700000000000000001", "created_at": rfc_x("2023-09-01 10:00:00"),
            "full_text": "Format adaptive lama: banjir Semarang", "conversation_id_str": "1700000000000000001",
            "favorite_count": 5, "reply_count": 1, "retweet_count": 2, "quote_count": 0, "lang": "in",
            "source": "<a href=\"https://mobile.twitter.com\">Twitter Web App</a>", "entities": {"hashtags": []}},
            "user": {"screen_name": "akun_ad4p71ve", "name": "Akun Lama", "id_str": "1500000000000000003", "followers_count": 77,
                     "created_at": rfc_x("2012-02-03 04:05:06"), "location": "Semarang"}}
graph = {"__typename": "GraphSidecar", "id": "3000000000000000001", "shortcode": "AnonGraph1", "taken_at_timestamp": ts("2024-01-15 09:00:00"),
         "edge_media_to_caption": {"edges": [{"node": {"text": "Format Graph lama: banjir Medan"}}]},
         "owner": {"id": "5500000000000000003", "username": "akun_9a9b9c9d"},
         "edge_liked_by": {"count": 21}, "edge_media_to_comment": {"count": 2}, "is_video": False,
         "display_url": "https://scontent-sin6-1.cdninstagram.com/v/t51.2885-15/anon_graph.jpg",
         "edge_sidecar_to_children": {"edges": [
             {"node": {"__typename": "GraphImage", "display_url": "https://scontent-sin6-1.cdninstagram.com/v/t51.2885-15/anon_g1.jpg", "is_video": False}},
             {"node": {"__typename": "GraphVideo", "display_url": "https://scontent-sin6-1.cdninstagram.com/v/t51.2885-15/anon_g2.jpg", "is_video": True,
                       "video_url": "https://scontent-sin6-1.cdninstagram.com/o1/v/anon_g2.mp4"}}]}}
write(os.path.join(fc, "raw-tanpa-meta.ndjson"), [adaptive, graph])
# item hasil map_item 4CAT (kolom CSV 4CAT, mis. dataset dikonversi ke NDJSON)
mapped = [
    {"id": "1864000000000000101", "thread_id": "1864000000000000101", "timestamp": "2026-11-30 08:00:00", "unix_timestamp": ts("2026-11-30 08:00:00"),
     "link": "https://x.com/akun_m4pped01/status/1864000000000000101", "body": "Item map_item 4CAT: banjir Bandung", "author": "akun_m4pped01",
     "author_fullname": "Akun Mapped", "author_id": "1500000000000000010", "author_followers": 33, "verified": False,
     "like_count": 4, "reply_count": 0, "retweet_count": 1, "quote_count": 0, "impression_count": "250",
     "images": "https://pbs.twimg.com/media/AnonMapped.jpg", "videos": "", "language_guess": "in"},
    {"id": "1864000000000000102", "thread_id": "1864000000000000101", "timestamp": "2026-11-30 09:00:00",
     "link": "https://x.com/akun_m4pped02/status/1864000000000000102", "body": "Balasan (thread_id beda) tanpa unix_timestamp", "author": "akun_m4pped02",
     "like_count": 0},
    {"id": "abc", "body": "Tanpa URL dan platform", "timestamp": "2026-11-30 09:00:00", "author": "x"},
]
write(os.path.join(fc, "mapped.ndjson"), mapped)
