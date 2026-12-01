package fourcat

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

// zeroTime waktu "tidak diketahui" menurut kontrak (created_at_precision unknown).
var zeroTime = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)

func newItem(platform string) Item {
	return Item{Platform: platform, MatchType: "keyword_match", CreatedAt: zeroTime, CreatedAtPrecision: "unknown",
		Metrics: map[string]int64{}}
}

func setCreated(it *Item, t time.Time, precision string) {
	if t.IsZero() {
		return
	}
	it.CreatedAt = t.UTC()
	it.CreatedAtPrecision = precision
}

func addMedia(it *Item, typ, u string) {
	u = absURL(u)
	if u == "" {
		return
	}
	for _, m := range it.Media {
		if m.URL == u && m.Type == typ {
			return
		}
	}
	it.Media = append(it.Media, collect.Media{Type: typ, URL: u})
}

// finish melengkapi image_url dari media pertama dan membuang peta metrik kosong.
func finish(it *Item) {
	if it.ImageURL == "" {
		for _, m := range it.Media {
			if m.Type == "image" || m.Type == "thumbnail" {
				it.ImageURL = m.URL
				break
			}
		}
	}
	if len(it.Metrics) == 0 {
		it.Metrics = nil
	}
}

// ===== X (modul Zeeschuimer twitter.com; 4CAT datasources/twitter-import) =====

// xTime format legacy.created_at X: "Wed Oct 10 20:19:24 +0000 2018".
const xTime = time.RubyDate

func mapX(d map[string]any) (Item, error) {
	// TweetWithVisibilityResults membungkus post di "tweet"
	if str(d["__typename"]) == "TweetWithVisibilityResults" {
		if t := obj(d, "tweet"); t != nil {
			d = t
		}
	}
	if str(d["type"]) == "adaptive" && !has(d, "rest_id") {
		return mapXLegacy(d)
	}
	legacy := obj(d, "legacy")
	id := firstStr(d["rest_id"], legacy["id_str"])
	if legacy == nil || id == "" {
		return Item{}, errors.New("post X tanpa rest_id/legacy (tombstone atau struktur berubah)")
	}
	it := newItem(collect.X)
	it.NativeID = id
	it.URL = "https://x.com/i/status/" + id
	it.URLPublic = it.URL

	user := obj(d, "core", "user_results", "result")
	ucore, ulegacy := obj(user, "core"), obj(user, "legacy")
	handle := firstStr(ucore["screen_name"], ulegacy["screen_name"])
	it.Author = collect.Author{
		Handle:    handle,
		ID:        firstStr(user["rest_id"], legacy["user_id_str"]),
		Name:      firstStr(ucore["name"], ulegacy["name"]),
		AvatarURL: absURL(firstStr(obj(user, "avatar")["image_url"], ulegacy["profile_image_url_https"])),
		Location:  firstStr(obj(user, "location")["location"], ulegacy["location"]),
		Verified:  truthy(user["is_blue_verified"]) || truthy(obj(user, "verification")["verified"]) || truthy(ulegacy["verified"]),
	}
	if handle != "" {
		it.Author.URL = "https://x.com/" + handle
	}
	if n, ok := num(obj(user, "relationship_counts")["followers"]); ok {
		it.Author.Followers = n
	} else if n, ok := num(ulegacy["followers_count"]); ok {
		it.Author.Followers = n
	}
	if t, err := time.Parse(xTime, firstStr(ucore["created_at"], ulegacy["created_at"])); err == nil {
		it.Author.Created = rfc3339(t)
	}

	it.Text = xFullText(d)
	if rt := obj(legacy, "retweeted_status_result", "result"); rt != nil {
		if t := obj(rt, "tweet"); t != nil {
			rt = t
		}
		rtUser := obj(rt, "core", "user_results", "result")
		rtHandle := firstStr(obj(rtUser, "core")["screen_name"], obj(rtUser, "legacy")["screen_name"])
		it.Text = "RT @" + rtHandle + ": " + xFullText(rt)
	}
	if t, err := time.Parse(xTime, str(legacy["created_at"])); err == nil {
		setCreated(&it, t, "exact")
	} else {
		return Item{}, fmt.Errorf("post X %s: created_at tidak terbaca: %w", id, err)
	}
	if p := str(legacy["in_reply_to_status_id_str"]); p != "" {
		it.ParentID = p
	}
	setMetric(it.Metrics, "like", legacy["favorite_count"])
	setMetric(it.Metrics, "comment", legacy["reply_count"])
	setMetric(it.Metrics, "share", legacy["retweet_count"])
	setMetric(it.Metrics, "quote", legacy["quote_count"])
	setMetric(it.Metrics, "save", legacy["bookmark_count"])
	setMetric(it.Metrics, "view", obj(d, "views")["count"], obj(d, "ext_views")["count"])
	xMedia(&it, legacy)
	it.Lang = cleanLang(str(legacy["lang"]))
	finish(&it)
	return it, nil
}

// xFullText teks utuh: note_tweet (post > 280 karakter) bila lebih panjang dari legacy.full_text.
func xFullText(t map[string]any) string {
	text := str(obj(t, "legacy")["full_text"])
	note := str(obj(t, "note_tweet", "note_tweet_results", "result")["text"])
	if len(note) > len(text) {
		return note
	}
	return text
}

// xMedia foto → image; video/GIF → thumbnail (gambar diam) + video bitrate tertinggi (playlist m3u8 dilewati).
func xMedia(it *Item, legacy map[string]any) {
	list := append(arr(obj(legacy, "extended_entities")["media"]), arr(obj(legacy, "entities")["media"])...)
	for _, mv := range list {
		m, _ := mv.(map[string]any)
		still := str(m["media_url_https"])
		if still == "" {
			continue
		}
		typ := str(m["type"])
		if typ != "video" && typ != "animated_gif" {
			addMedia(it, "image", still)
			continue
		}
		addMedia(it, "thumbnail", still)
		var best string
		var bestRate int64 = -1
		for _, vv := range arr(obj(m, "video_info")["variants"]) {
			v, _ := vv.(map[string]any)
			if !strings.HasPrefix(str(v["content_type"]), "video/") {
				continue
			}
			rate, _ := num(v["bitrate"])
			if rate > bestRate {
				best, bestRate = str(v["url"]), rate
			}
		}
		addMedia(it, "video", best)
		if n, ok := num(obj(m, "video_info")["duration_millis"]); ok && n > 0 && it.DurationS == 0 {
			it.DurationS = int((n + 500) / 1000)
		}
	}
}

// mapXLegacy format "adaptive" lama (4CAT map_item_legacy): user terpisah di tweet.user.
func mapXLegacy(d map[string]any) (Item, error) {
	legacy, user := obj(d, "legacy"), obj(d, "user")
	id := str(legacy["id_str"])
	if id == "" {
		return Item{}, errors.New("post X (adaptive) tanpa legacy.id_str")
	}
	it := newItem(collect.X)
	it.NativeID = id
	it.URL = "https://x.com/i/status/" + id
	it.URLPublic = it.URL
	handle := str(user["screen_name"])
	it.Author = collect.Author{Handle: handle, ID: str(user["id_str"]), Name: str(user["name"]),
		Location: str(user["location"]), Verified: truthy(user["verified"])}
	if handle != "" {
		it.Author.URL = "https://x.com/" + handle
	}
	if n, ok := num(user["followers_count"]); ok {
		it.Author.Followers = n
	}
	if t, err := time.Parse(xTime, str(user["created_at"])); err == nil {
		it.Author.Created = rfc3339(t)
	}
	it.Text = str(legacy["full_text"])
	t, err := time.Parse(xTime, str(legacy["created_at"]))
	if err != nil {
		return Item{}, fmt.Errorf("post X %s: created_at tidak terbaca: %w", id, err)
	}
	setCreated(&it, t, "exact")
	it.ParentID = str(legacy["in_reply_to_status_id_str"])
	setMetric(it.Metrics, "like", legacy["favorite_count"])
	setMetric(it.Metrics, "comment", legacy["reply_count"])
	setMetric(it.Metrics, "share", legacy["retweet_count"])
	setMetric(it.Metrics, "quote", legacy["quote_count"])
	setMetric(it.Metrics, "view", obj(d, "ext_views")["count"])
	xMedia(&it, legacy)
	it.Lang = cleanLang(str(legacy["lang"]))
	finish(&it)
	return it, nil
}

// ===== TikTok (modul tiktok.com; 4CAT datasources/tiktok) =====

func mapTikTok(d map[string]any) (Item, error) {
	id := str(d["id"])
	if id == "" {
		return Item{}, errors.New("post TikTok tanpa id")
	}
	// 4CAT map_item mewajibkan desc, createTime, dan video: tanpa itu struktur respons berubah
	if _, ok := d["desc"]; !ok || !has(d, "createTime") || obj(d, "video") == nil && !has(d, "imagePost") {
		return Item{}, fmt.Errorf("post TikTok %s tanpa desc/createTime/video (struktur berubah?)", id)
	}
	it := newItem(collect.TikTok)
	it.NativeID = id
	var handle string
	if a := obj(d, "author"); a != nil {
		// respons API yang dicegat
		handle = str(a["uniqueId"])
		it.Author = collect.Author{Handle: handle, ID: str(a["id"]), Name: str(a["nickname"]),
			AvatarURL: absURL(firstStr(a["avatarThumb"], a["avatarMedium"])), Verified: truthy(a["verified"])}
		if t, ok := unixTime(a["createTime"]); ok {
			it.Author.Created = rfc3339(t)
		}
	} else {
		// objek JSON tertanam di halaman: author = teks handle
		handle = str(d["author"])
		it.Author = collect.Author{Handle: handle, ID: str(d["authorId"]), Name: str(d["nickname"])}
	}
	if handle != "" {
		it.Author.URL = "https://www.tiktok.com/@" + handle
	}
	stats := obj(d, "authorStats")
	if n, ok := num(stats["followerCount"]); ok {
		it.Author.Followers = n
	}
	kind := "video"
	if has(d, "imagePost") {
		kind = "photo"
	}
	h := handle
	if h == "" {
		h = "_"
	}
	it.URL = "https://www.tiktok.com/@" + h + "/" + kind + "/" + id
	it.URLPublic = "https://www.tiktok.com/@_/" + kind + "/" + id
	it.Text = str(d["desc"])
	if t, ok := unixTime(d["createTime"]); ok {
		setCreated(&it, t, "exact")
	}
	s, s2 := obj(d, "stats"), obj(d, "statsV2")
	setMetric(it.Metrics, "like", s["diggCount"], s2["diggCount"])
	setMetric(it.Metrics, "comment", s["commentCount"], s2["commentCount"])
	setMetric(it.Metrics, "share", s["shareCount"], s2["shareCount"])
	setMetric(it.Metrics, "view", s["playCount"], s2["playCount"])
	setMetric(it.Metrics, "save", s["collectCount"], s2["collectCount"])
	video := obj(d, "video")
	cover := firstStr(video["cover"], video["originCover"], video["dynamicCover"])
	if cover == "" {
		if sc := arr(video["shareCover"]); len(sc) > 0 {
			cover = str(sc[len(sc)-1])
		}
	}
	for _, iv := range arr(obj(d, "imagePost")["images"]) {
		im, _ := iv.(map[string]any)
		if l := arr(obj(im, "imageURL")["urlList"]); len(l) > 0 {
			addMedia(&it, "image", str(l[0]))
		}
	}
	if kind == "video" {
		addMedia(&it, "video", firstStr(video["playAddr"], video["downloadAddr"]))
	}
	addMedia(&it, "thumbnail", cover)
	addMedia(&it, "audio", str(obj(d, "music")["playUrl"]))
	it.ImageURL = absURL(cover)
	if n, ok := num(video["duration"]); ok && n > 0 {
		it.DurationS = int(n)
	}
	it.Lang = cleanLang(str(d["textLanguage"]))
	finish(&it)
	return it, nil
}

// TikTokCommentPrefix awalan native_id komentar TikTok. cid berupa angka seperti ID video; tanpa awalan,
// URL kanonik per ID (ingest.canonicalByID) akan menunjuk ke video yang salah dan dedup bisa bentrok.
const TikTokCommentPrefix = "c"

// mapTikTokComment komentar TikTok (modul tiktok-comments; 4CAT datasources/tiktok_comments) → item
// reply_context, induk = video (aweme_id) atau komentar yang dibalas (reply_id ≠ "0").
func mapTikTokComment(d map[string]any) (Item, error) {
	cid, aweme := str(d["cid"]), str(d["aweme_id"])
	if cid == "" || aweme == "" {
		return Item{}, errors.New("komentar TikTok tanpa cid/aweme_id")
	}
	it := newItem(collect.TikTok)
	it.NativeID = TikTokCommentPrefix + cid
	it.MatchType = "reply_context"
	it.TextOrigin = "comment"
	u := obj(d, "user")
	handle := str(u["unique_id"])
	it.Author = collect.Author{Handle: handle, ID: str(u["uid"]), Name: str(u["nickname"])}
	if l := arr(obj(u, "avatar_thumb")["url_list"]); len(l) > 0 {
		it.Author.AvatarURL = absURL(str(l[0]))
	}
	if handle != "" {
		it.Author.URL = "https://www.tiktok.com/@" + handle
	}
	it.URLPublic = "https://www.tiktok.com/@_/video/" + aweme
	it.URL = it.URLPublic
	if su := absURL(str(obj(d, "share_info")["url"])); su != "" {
		it.URL = su
	}
	it.Text = str(d["text"])
	if t, ok := unixTime(d["create_time"]); ok {
		setCreated(&it, t, "exact")
	}
	if r := str(d["reply_id"]); r != "" && r != "0" {
		it.ParentID = TikTokCommentPrefix + r
	} else {
		it.ParentID = aweme
	}
	setMetric(it.Metrics, "like", d["digg_count"])
	setMetric(it.Metrics, "comment", d["reply_comment_total"])
	it.Lang = cleanLang(str(d["comment_language"]))
	finish(&it)
	return it, nil
}

// ===== Instagram (modul instagram.com; 4CAT datasources/instagram) =====

const (
	igPhoto    = 1
	igVideo    = 2
	igCarousel = 8
)

// igAuthor gabungan user + owner (4CAT get_author), user diutamakan.
func igAuthor(d map[string]any) map[string]any {
	a := map[string]any{}
	for k, v := range obj(d, "owner") {
		a[k] = v
	}
	for k, v := range obj(d, "user") {
		if v != nil {
			a[k] = v
		}
	}
	return a
}

// igIDTime waktu terbit dari ID media Instagram (41 bit teratas = milidetik sejak epoch Instagram).
func igIDTime(pk string) (time.Time, bool) {
	var n uint64
	if _, err := fmt.Sscan(pk, &n); err != nil || n == 0 {
		return time.Time{}, false
	}
	const epoch = 1314220021
	ms := int64(n >> (64 - 41))
	return time.Unix(epoch, 0).Add(time.Duration(ms) * time.Millisecond).UTC().Truncate(time.Second), true
}

func igFirstCandidate(v any) string {
	iv, _ := v.(map[string]any)
	for _, c := range arr(iv["candidates"]) {
		if m, _ := c.(map[string]any); m != nil && str(m["url"]) != "" {
			return str(m["url"])
		}
	}
	return ""
}

func mapInstagram(d map[string]any) (Item, error) {
	if str(d["product_type"]) == "ad" || strings.HasPrefix(str(d["link"]), "https://www.facebook.com/ads/ig_redirect") {
		return Item{}, errAd
	}
	if strings.HasPrefix(str(d["__typename"]), "Graph") {
		return mapInstagramGraph(d)
	}
	code := str(d["code"])
	if code == "" {
		return Item{}, errors.New("post Instagram tanpa code")
	}
	pk := str(d["pk"])
	if pk == "" {
		if id := str(d["id"]); id != "" {
			pk, _, _ = strings.Cut(id, "_")
		}
	}
	it := newItem(collect.Instagram)
	// native_id = pk media (angka), sama dengan worker instagrapi agar dedup lintas sumber
	it.NativeID = pk
	if it.NativeID == "" {
		it.NativeID = code
	}
	it.URL = "https://www.instagram.com/p/" + code + "/"
	it.URLPublic = it.URL
	a := igAuthor(d)
	handle := str(a["username"])
	it.Author = collect.Author{Handle: handle, ID: firstStr(a["pk"], a["id"]), Name: str(a["full_name"]),
		AvatarURL: absURL(str(a["profile_pic_url"])), Verified: truthy(a["is_verified"])}
	if it.Author.ID == "" {
		if id := str(d["id"]); strings.Contains(id, "_") {
			_, it.Author.ID, _ = strings.Cut(id, "_")
		}
	}
	if handle != "" {
		it.Author.URL = "https://www.instagram.com/" + handle + "/"
	}
	if n, ok := num(a["follower_count"]); ok {
		it.Author.Followers = n
	}
	it.Text = str(obj(d, "caption")["text"])
	if t, ok := unixTime(d["taken_at"]); ok {
		setCreated(&it, t, "exact")
	} else if t, ok := igIDTime(pk); ok {
		setCreated(&it, t, "exact")
	}
	if !truthy(d["like_and_view_counts_disabled"]) {
		setMetric(it.Metrics, "like", d["like_count"])
	}
	if n, ok := num(d["comment_count"]); ok {
		it.Metrics["comment"] = n
	} else if c := arr(d["comments"]); c != nil {
		it.Metrics["comment"] = int64(len(c))
	}
	setMetric(it.Metrics, "view", d["view_count"], d["play_count"], d["ig_play_count"])
	nodes := []map[string]any{d}
	if mt, _ := num(d["media_type"]); mt == igCarousel {
		if cm := arr(d["carousel_media"]); len(cm) > 0 {
			nodes = nodes[:0]
			for _, c := range cm {
				if m, _ := c.(map[string]any); m != nil {
					nodes = append(nodes, m)
				}
			}
		}
	}
	for _, n := range nodes {
		thumb := igFirstCandidate(n["image_versions2"])
		var video string
		if vv := arr(n["video_versions"]); len(vv) > 0 {
			if m, _ := vv[0].(map[string]any); m != nil {
				video = str(m["url"])
			}
		}
		mt, _ := num(n["media_type"])
		if mt == igVideo || video != "" {
			addMedia(&it, "video", video)
			addMedia(&it, "thumbnail", thumb)
		} else {
			addMedia(&it, "image", thumb)
		}
	}
	if n, ok := num(d["video_duration"]); ok && n > 0 {
		it.DurationS = int(n)
	}
	finish(&it)
	return it, nil
}

// mapInstagramGraph format web lama (GraphImage/GraphVideo/GraphSidecar).
func mapInstagramGraph(d map[string]any) (Item, error) {
	code := str(d["shortcode"])
	id := str(d["id"])
	if code == "" || id == "" {
		return Item{}, errors.New("post Instagram (Graph) tanpa shortcode/id")
	}
	it := newItem(collect.Instagram)
	it.NativeID = id
	it.URL = "https://www.instagram.com/p/" + code + "/"
	it.URLPublic = it.URL
	o := obj(d, "owner")
	handle := str(o["username"])
	it.Author = collect.Author{Handle: handle, ID: str(o["id"]), Name: str(o["full_name"]),
		AvatarURL: absURL(str(o["profile_pic_url"])), Verified: truthy(o["is_verified"])}
	if handle != "" {
		it.Author.URL = "https://www.instagram.com/" + handle + "/"
	}
	if e := arr(obj(d, "edge_media_to_caption")["edges"]); len(e) > 0 {
		if m, _ := e[0].(map[string]any); m != nil {
			it.Text = str(obj(m, "node")["text"])
		}
	}
	if t, ok := unixTime(d["taken_at_timestamp"]); ok {
		setCreated(&it, t, "exact")
	}
	setMetric(it.Metrics, "like", obj(d, "edge_liked_by")["count"], obj(d, "edge_media_preview_like")["count"])
	setMetric(it.Metrics, "comment", obj(d, "edge_media_to_comment")["count"], obj(d, "edge_media_to_parent_comment")["count"])
	setMetric(it.Metrics, "view", d["video_view_count"], d["video_play_count"])
	nodes := []map[string]any{d}
	if str(d["__typename"]) == "GraphSidecar" {
		nodes = nodes[:0]
		for _, e := range arr(obj(d, "edge_sidecar_to_children")["edges"]) {
			if m, _ := e.(map[string]any); m != nil && obj(m, "node") != nil {
				nodes = append(nodes, obj(m, "node"))
			}
		}
	}
	for _, n := range nodes {
		if truthy(n["is_video"]) || str(n["__typename"]) == "GraphVideo" {
			addMedia(&it, "video", str(n["video_url"]))
			addMedia(&it, "thumbnail", str(n["display_url"]))
		} else {
			addMedia(&it, "image", str(n["display_url"]))
		}
	}
	if n, ok := num(d["video_duration"]); ok && n > 0 {
		it.DurationS = int(n)
	}
	finish(&it)
	return it, nil
}

// ===== Threads (modul threads.net; 4CAT datasources/threads) =====

func mapThreads(d map[string]any) (Item, error) {
	code := str(d["code"])
	pk := str(d["pk"])
	if pk == "" {
		if id := str(d["id"]); id != "" {
			pk, _, _ = strings.Cut(id, "_")
		}
	}
	if code == "" && pk == "" {
		return Item{}, errors.New("post Threads tanpa code/pk")
	}
	it := newItem(collect.Threads)
	it.NativeID = pk
	if it.NativeID == "" {
		it.NativeID = code
	}
	u := obj(d, "user")
	handle := str(u["username"])
	it.Author = collect.Author{Handle: handle, ID: firstStr(u["pk"], u["id"]), Name: str(u["full_name"]),
		AvatarURL: absURL(str(u["profile_pic_url"])), Verified: truthy(u["is_verified"])}
	h := handle
	if h != "" {
		it.Author.URL = "https://www.threads.com/@" + handle
	} else {
		h = "_"
	}
	if code != "" {
		it.URL = "https://www.threads.com/@" + h + "/post/" + code
		it.URLPublic = "https://www.threads.com/post/" + code
	} else {
		it.URL = "https://www.threads.com/@" + h
	}
	it.Text = str(obj(d, "caption")["text"])
	if t, ok := unixTime(d["taken_at"]); ok {
		setCreated(&it, t, "exact")
	}
	// Threads hanya memberi penulis yang dibalas (reply_to_author), bukan ID post induk: parent_id kosong.
	tpa := obj(d, "text_post_app_info")
	setMetric(it.Metrics, "like", d["like_count"])
	setMetric(it.Metrics, "comment", tpa["direct_reply_count"])
	setMetric(it.Metrics, "share", tpa["repost_count"])
	setMetric(it.Metrics, "quote", tpa["quote_count"])
	nodes := []map[string]any{d}
	if cm := arr(d["carousel_media"]); len(cm) > 0 {
		nodes = nodes[:0]
		for _, c := range cm {
			if m, _ := c.(map[string]any); m != nil {
				nodes = append(nodes, m)
			}
		}
	}
	for _, n := range nodes {
		thumb := igFirstCandidate(n["image_versions2"])
		var video string
		if vv := arr(n["video_versions"]); len(vv) > 0 {
			if m, _ := vv[0].(map[string]any); m != nil {
				video = str(m["url"])
			}
		}
		if video != "" {
			addMedia(&it, "video", video)
			addMedia(&it, "thumbnail", thumb)
		} else {
			addMedia(&it, "image", thumb)
		}
	}
	addMedia(&it, "audio", str(obj(d, "audio")["audio_src"]))
	finish(&it)
	return it, nil
}

// ===== Item hasil map_item 4CAT (bentuk generik: id, body, author, timestamp, …) =====

// hostPlatform menebak platform dari host URL.
func hostPlatform(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	h = strings.TrimPrefix(h, "m.")
	switch {
	case h == "x.com" || h == "twitter.com" || h == "mobile.twitter.com":
		return collect.X
	case strings.HasSuffix(h, "tiktok.com"):
		return collect.TikTok
	case h == "instagram.com":
		return collect.Instagram
	case h == "threads.net" || h == "threads.com":
		return collect.Threads
	case h == "facebook.com" || h == "fb.com" || h == "fb.watch":
		return collect.Facebook
	case h == "youtube.com" || h == "youtu.be" || h == "music.youtube.com":
		return collect.YouTube
	case h == "t.me" || h == "telegram.me":
		return collect.Telegram
	case h == "play.google.com":
		return collect.PlayStore
	case strings.HasSuffix(h, "kaskus.co.id"):
		return collect.Kaskus
	}
	return ""
}

var genericPlatforms = map[string]bool{
	collect.X: true, collect.TikTok: true, collect.Instagram: true, collect.Facebook: true, collect.Threads: true,
	collect.YouTube: true, collect.Telegram: true, collect.PlayStore: true, collect.Kaskus: true, collect.News: true,
}

// fourcatTimestamp format kolom timestamp 4CAT ("2006-01-02 15:04:05", zona server; dianggap UTC).
const fourcatTimestamp = "2006-01-02 15:04:05"

func mapGeneric(d map[string]any, forced string) (Item, error) {
	id := str(d["id"])
	if id == "" {
		return Item{}, errors.New("item 4CAT tanpa id")
	}
	link := firstStr(d["url"], d["link"], d["tiktok_url"], d["post_url"], d["permalink"])
	platform := forced
	if platform == "" {
		platform = hostPlatform(link)
	}
	if platform == "" {
		return Item{}, fmt.Errorf("item 4CAT %s: platform tidak bisa ditebak dari URL %q; pakai --platform", id, link)
	}
	if !genericPlatforms[platform] {
		return Item{}, &unsupportedError{module: platform}
	}
	if absURL(link) == "" {
		return Item{}, fmt.Errorf("item 4CAT %s: url/link kosong atau tidak absolut", id)
	}
	it := newItem(platform)
	it.NativeID = id
	it.URL = link
	handle := strings.TrimPrefix(str(d["author"]), "@")
	it.Author = collect.Author{Handle: handle, ID: str(d["author_id"]),
		Name:      firstStr(d["author_fullname"], d["author_full"], d["author_name"]),
		AvatarURL: absURL(firstStr(d["author_avatar_url"], d["author_avatar"])),
		Location:  str(d["author_location"]),
		Verified:  truthy(d["verified"]) || truthy(d["author_is_verified"])}
	if n, ok := num(d["author_followers"]); ok {
		it.Author.Followers = n
	}
	it.Title = firstStr(d["subject"], d["title"])
	it.Text = str(d["body"])
	if t, ok := unixTime(d["unix_timestamp"]); ok {
		setCreated(&it, t, "exact")
	} else if t, err := time.Parse(fourcatTimestamp, str(d["timestamp"])); err == nil {
		// tanpa zona: jam bisa bergeser sesuai zona server 4CAT, maka presisinya hanya tanggal
		setCreated(&it, t, "day")
	}
	if tid := str(d["thread_id"]); tid != "" && tid != id {
		it.ParentID = tid
		it.MatchType = "reply_context"
		// baris map_item 4CAT tiktok_comments: id = cid, thread_id = aweme_id. Samakan native_id dengan
		// jalur Zeeschuimer (c<cid>) agar dedup lintas sumber dan URL kanonik tidak menunjuk video lain.
		if platform == collect.TikTok && allDigits(id) {
			it.NativeID = TikTokCommentPrefix + id
			it.TextOrigin = "comment"
		}
	}
	setMetric(it.Metrics, "like", d["likes"], d["like_count"], d["num_likes"])
	setMetric(it.Metrics, "comment", d["comments"], d["reply_count"], d["num_comments"], d["replies"])
	setMetric(it.Metrics, "share", d["shares"], d["retweet_count"], d["reposts"])
	setMetric(it.Metrics, "view", d["plays"], d["impression_count"], d["play_count"], d["views"])
	setMetric(it.Metrics, "quote", d["quote_count"], d["quotes"])
	for _, k := range []string{"image_url", "image_urls", "images", "thumbnail_url"} {
		for _, u := range strings.Split(str(d[k]), ",") {
			typ := "image"
			if k == "thumbnail_url" {
				typ = "thumbnail"
			}
			addMedia(&it, typ, u)
		}
	}
	for _, k := range []string{"video_url", "videos", "media_urls"} {
		for _, u := range strings.Split(str(d[k]), ",") {
			if !mediaHas(it.Media, u) {
				addMedia(&it, "video", u)
			}
		}
	}
	it.Lang = cleanLang(str(d["language_guess"]))
	finish(&it)
	return it, nil
}

func mediaHas(ms []collect.Media, u string) bool {
	u = strings.TrimSpace(u)
	for _, m := range ms {
		if m.URL == u {
			return true
		}
	}
	return false
}

// SortedKeys kunci peta terurut (untuk ringkasan yang stabil).
func SortedKeys(m map[string]int) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
