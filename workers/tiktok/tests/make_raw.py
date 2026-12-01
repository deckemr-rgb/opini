"""Bangun respons mentah TikTok web (anonim) untuk testdata/tiktok/raw. Struktur mengikuti itemStruct yang
dibaca TikTokApi.api.video.Video.__extract_from_data, Search.search_type ("item_list","has_more","cursor","rid"),
Hashtag.info ("challengeInfo") dan Hashtag.videos ("itemList","hasMore","cursor")."""
import hashlib
import json
import os
import sys

out = sys.argv[1]
os.makedirs(out, exist_ok=True)

CAPTIONS = [
    "Banjir lagi di Kampung Melayu, air sudah sepinggang 😭 #banjir #jakarta #banjirjakarta",
    "Pompa air di Pluit katanya rusak, warga ngungsi ke masjid 🙏 #banjir",
    "Update banjir pagi ini, Jl. Kemang Raya tidak bisa dilewati motor #banjirjakarta #infojakarta",
    "ꦧꦚ꧀ꦗꦶꦂ ing Semarang uga, mugi enggal surut 🌧️ #banjir #semarang",
    "Gimana pemerintah mau atasi banjir kalau sungai masih penuh sampah? #opini #banjir",
    "Relawan bagi nasi bungkus buat korban banjir Bekasi ❤️ #banjirbekasi #peduli",
    "",
    "Tanggul jebol di Kali Bekasi, ini videonya dari atas jembatan #banjir",
    "Anak-anak malah main air banjir, hati-hati penyakit kulit ya bun #banjir #kesehatan",
    "Harga sayur naik gara-gara banjir di jalur distribusi #banjir #ekonomi",
    "Prediksi BMKG hujan lebat sampai minggu depan, siaga banjir! #bmkg #banjir",
    "Foto-foto kondisi rumah setelah banjir surut 📸 #banjir",
]

BASE_TS = 1795930000  # 2026-11-28


def h(s, n=10):
    return hashlib.sha256(s.encode()).hexdigest()[:n]


def item(i, photo=False, author_as_string=False, stats_v2=True):
    vid = str(7580000000000000000 + i * 7919)
    uid = str(6900000000000000000 + i * 104729)
    handle = f"pengguna_{h('u' + str(i), 8)}"
    cdn = "https://p16-sign-sg.tiktokcdn.com"
    it = {
        "id": vid,
        "desc": CAPTIONS[i % len(CAPTIONS)],
        "createTime": BASE_TS + i * 3600 if i != 5 else str(BASE_TS + i * 3600),
        "scheduleTime": 0,
        "author": {
            "id": uid,
            "uniqueId": handle,
            "nickname": f"Warga {h('n' + str(i), 4).upper()}",
            "avatarThumb": f"{cdn}/tos-alisg-avt-0068/{h('a' + str(i), 32)}~tplv-tiktokx-cropcenter:100:100.jpeg?x-expires=1796500000&x-signature=ANON",
            "avatarMedium": f"{cdn}/tos-alisg-avt-0068/{h('a' + str(i), 32)}~tplv-tiktokx-cropcenter:720:720.jpeg?x-expires=1796500000&x-signature=ANON",
            "signature": "akun anonim untuk fixture",
            "verified": i == 2,
            "secUid": "MS4wLjABAAAA" + h('s' + str(i), 40),
            "secret": False,
            "ftc": False,
            "relation": 0,
            "openFavorite": False,
            "commentSetting": 0,
            "duetSetting": 0,
            "stitchSetting": 0,
            "privateAccount": False,
            "downloadSetting": 0,
            "createTime": 1600000000 + i * 86400 * 30 if i % 3 else 0,
        },
        "authorStats": {"followerCount": 1000 + i * 37, "followingCount": 120, "heart": 5000 + i,
                        "heartCount": 5000 + i, "videoCount": 40 + i, "diggCount": 10, "friendCount": 3},
        "music": {
            "id": str(7400000000000000000 + i),
            "title": f"original sound - {handle}",
            "playUrl": f"https://sf16-ies-music-sg.tiktokcdn.com/obj/tos-alisg-ve-2774/{h('m' + str(i), 32)}.mp3",
            "coverThumb": f"{cdn}/aweme/100x100/{h('c' + str(i), 32)}.jpeg",
            "authorName": f"Warga {h('n' + str(i), 4).upper()}",
            "original": True,
            "duration": 15 + i,
        },
        "challenges": [{"id": "19271", "title": "banjir", "desc": "", "profileThumb": "", "coverThumb": ""}],
        "stats": {"diggCount": 1200 + i * 11, "shareCount": 30 + i, "commentCount": 85 + i, "playCount": 45000 + i * 1000,
                  "collectCount": 12 + i},
        "textExtra": [{"awemeId": "", "start": 0, "end": 7, "hashtagName": "banjir", "hashtagId": "19271", "type": 1,
                       "userId": "", "isCommerce": False, "userUniqueId": "", "secUid": "", "subType": 0}],
        "textLanguage": "id" if i != 3 else "jv",
        "locationCreated": "ID",
        "isAd": False,
        "duetDisplay": 0,
        "stitchDisplay": 0,
        "shareEnabled": True,
        "contents": [{"desc": CAPTIONS[i % len(CAPTIONS)], "textExtra": []}],
        "diversificationId": 10002,
    }
    if stats_v2:
        it["statsV2"] = {k: str(v) for k, v in it["stats"].items()}
        it["statsV2"]["repostCount"] = "0"
        it["authorStatsV2"] = {k: str(v) for k, v in it["authorStats"].items()}
    if photo:
        it["imagePost"] = {
            "images": [{"imageURL": {"urlList": [f"{cdn}/tos-alisg-i-photomode-sg/{h('p' + str(i) + str(k), 32)}~tplv-photomode-image.jpeg?x-signature=ANON",
                                                  f"https://p19-sign-sg.tiktokcdn.com/tos-alisg-i-photomode-sg/{h('p' + str(i) + str(k), 32)}.jpeg"]},
                        "imageWidth": 1080, "imageHeight": 1440} for k in range(3)],
            "cover": {"imageURL": {"urlList": [f"{cdn}/tos-alisg-i-photomode-sg/{h('pc' + str(i), 32)}~tplv-photomode-image-cover.jpeg"]},
                      "imageWidth": 1080, "imageHeight": 1440},
            "title": "Kondisi setelah banjir",
        }
        it["video"] = {"id": "", "height": 1440, "width": 1080, "duration": 0, "ratio": "540p",
                       "cover": "", "originCover": "", "dynamicCover": "", "playAddr": "", "downloadAddr": ""}
    else:
        it["video"] = {
            "id": vid,
            "height": 1024,
            "width": 576,
            "duration": 12 + i * 3,
            "ratio": "540p",
            "cover": f"{cdn}/tos-alisg-p-0037/{h('v' + str(i), 32)}~tplv-tiktokx-origin.image?dr=14575&x-expires=1796500000&x-signature=ANON",
            "originCover": f"{cdn}/tos-alisg-p-0037/{h('o' + str(i), 32)}~tplv-tiktokx-360p.jpeg",
            "dynamicCover": f"{cdn}/obj/tos-alisg-p-0037/{h('d' + str(i), 32)}",
            "playAddr": f"https://v16-webapp-prime.tiktok.com/video/tos/alisg/tos-alisg-pve-0037c001/{h('pl' + str(i), 32)}/?a=1988&bti=ANON&ch=0&cr=3&dr=0&lr=all&cd=0%7C0%7C0%7C&cv=1&br=1000&bt=500&ft=ANON&mime_type=video_mp4&qs=0&rc=ANON&l=ANON&btag=e000b8000",
            "downloadAddr": f"https://v16-webapp-prime.tiktok.com/video/tos/alisg/tos-alisg-pve-0037c001/{h('dl' + str(i), 32)}/?a=1988&mime_type=video_mp4",
            "format": "mp4",
            "videoQuality": "normal",
            "codecType": "h264",
            "definition": "540p",
            "bitrateInfo": [{"Bitrate": 1000000, "QualityType": 20, "GearName": "normal_540_0",
                             "PlayAddr": {"UrlList": ["https://v16-webapp-prime.tiktok.com/video/ANON"]}}],
            "subtitleInfos": [{"LanguageID": "11", "LanguageCodeName": "ind-ID", "Url": "https://v16-webapp.tiktok.com/subtitle/ANON", "Format": "webvtt", "Source": "ASR"}],
        }
    if author_as_string:
        it["author"] = it["author"]["uniqueId"]
    return it


def write(name, obj):
    with open(os.path.join(out, name), "w", encoding="utf-8", newline="\n") as f:
        json.dump(obj, f, ensure_ascii=False, indent=1)
        f.write("\n")


extra = {"api_debug_info": None, "fatal_item_ids": [], "logid": "2026113008120000000000000000ANON", "now": 1796020320000, "search_request_id": "", "unavailable_query": False}
p1 = [item(i) for i in range(0, 6)]
p1[4] = item(4, author_as_string=True, stats_v2=False)  # bentuk lama: author string + authorStats
write("search_banjir_p1.json", {"status_code": 0, "item_list": p1, "has_more": 1, "cursor": 12,
                                 "rid": "20261130081200ANONRID0001", "extra": extra, "log_pb": {"impr_id": "20261130081200ANONRID0001"},
                                 "global_doodle_config": {"keyword": "banjir", "display_filter_bar": True, "search_channel": "tiktok_general"},
                                 "backtrace": "ANON", "ad_info": {}})
p2 = [item(i) for i in range(6, 11)] + [item(1)]  # item(1) ganda (lintas halaman)
p2[2] = item(8, photo=True)
write("search_banjir_p2.json", {"status_code": 0, "item_list": p2, "has_more": 0, "cursor": 24,
                                 "rid": "20261130081200ANONRID0001", "extra": extra, "log_pb": {"impr_id": "20261130081200ANONRID0001"}})
write("challenge_detail_banjir.json", {
    "challengeInfo": {"challenge": {"id": "19271", "title": "banjir", "desc": "", "profileLarger": "", "profileMedium": "",
                                    "profileThumb": "", "coverLarger": "", "coverMedium": "", "coverThumb": "", "isCommerce": False},
                      "stats": {"videoCount": 512000, "viewCount": 2300000000},
                      "statsV2": {"videoCount": "512000", "viewCount": "2300000000"}},
    "extra": {"fatal_item_ids": [], "logid": "ANON", "now": 1796020320000}, "log_pb": {"impr_id": "ANON"},
    "shareMeta": {"desc": "", "title": ""}, "statusCode": 0, "status_code": 0, "status_msg": ""})
write("challenge_items_banjir_p1.json", {"cursor": "30", "extra": {"fatal_item_ids": [], "logid": "ANON", "now": 1796020320000},
                                          "hasMore": True, "itemList": [item(i) for i in range(20, 26)],
                                          "log_pb": {"impr_id": "ANON"}, "statusCode": 0, "status_code": 0, "status_msg": ""})
write("challenge_items_banjir_p2.json", {"cursor": "60", "extra": {"fatal_item_ids": [], "logid": "ANON", "now": 1796020320000},
                                          "hasMore": False, "itemList": [item(i) for i in range(26, 30)],
                                          "log_pb": {"impr_id": "ANON"}, "statusCode": 0, "status_code": 0, "status_msg": ""})
# Respons galat yang dikenal (bentuk status TikTok web).
write("err_login.json", {"status_code": 2483, "status_msg": "Please log in to continue", "item_list": None, "extra": extra})
write("err_ratelimit.json", {"status_code": 10000, "status_msg": "verify", "extra": extra})
write("err_schema.json", {"status_code": 0, "item_list": [{"desc": "tanpa id", "video": {}}], "has_more": 0, "cursor": 0})
write("challenge_notfound.json", {"statusCode": 10205, "status_code": 10205, "status_msg": "challenge not found"})
