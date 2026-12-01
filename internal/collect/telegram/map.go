package telegram

import (
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"github.com/opini-riset/opini/internal/collect"
)

// MapMessage memetakan pesan kanal ke RawItem. native_id = "<channel_id>:<msg_id>", URL publik
// https://t.me/<username>/<msg_id>; url_public memakai bentuk tanpa handle https://t.me/c/<channel_id>/<msg_id>.
// Pesan tanpa teks (media saja) dilewati (ok=false).
func MapMessage(channelID int64, username, title string, m *tg.Message) (collect.RawItem, bool) {
	if m == nil || m.ID <= 0 || channelID == 0 {
		return collect.RawItem{}, false
	}
	text := strings.TrimSpace(m.Message)
	if text == "" {
		return collect.RawItem{}, false
	}
	username = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(username)), "@")
	cid, mid := strconv.FormatInt(channelID, 10), strconv.Itoa(m.ID)
	metrics := map[string]int64{}
	if v, ok := m.GetViews(); ok {
		metrics["view"] = int64(v)
	}
	if v, ok := m.GetForwards(); ok {
		metrics["share"] = int64(v)
	}
	if r, ok := m.GetReplies(); ok {
		metrics["comment"] = int64(r.Replies)
	}
	if len(metrics) == 0 {
		metrics = nil
	}
	it := collect.RawItem{
		Platform:  collect.Telegram,
		NativeID:  cid + ":" + mid,
		URLPublic: "https://t.me/c/" + cid + "/" + mid,
		Author: collect.Author{
			Handle: username,
			ID:     cid,
			Name:   strings.TrimSpace(title),
		},
		Text:               text,
		CreatedAt:          time.Unix(int64(m.Date), 0).UTC(),
		CreatedAtPrecision: "exact",
		MatchType:          "keyword_match",
		Metrics:            metrics,
		Collector:          Name,
	}
	if username != "" {
		it.URL = "https://t.me/" + username + "/" + mid
		it.Author.URL = "https://t.me/" + username
	} else {
		it.URL = it.URLPublic
	}
	if m.Date <= 0 {
		it.CreatedAt = time.Time{}
		it.CreatedAtPrecision = "unknown"
	}
	return it, true
}
