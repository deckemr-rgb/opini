package search

// Emosi di stats sesi (M3). Label emosi ditulis opini-gpu hanya bila model multihead hasil fine-tune
// terpasang (jobs.ChooseSentimentModel). Sebelum itu status "belum_tersedia" dan UI menampilkan
// keterangan, bukan grafik kosong atau galat.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/nlp"
)

// Status emosi.
const (
	EmosiTersedia      = "tersedia"       // ada label emosi untuk post sesi
	EmosiMenunggu      = "menunggu"       // model terpasang, label belum ada (antre di opini-gpu)
	EmosiBelumTersedia = "belum_tersedia" // model multihead belum ada (fine-tune MANUAL, ml/README.md)
)

// EmotionStats distribusi emosi (label terbaru per post) + status ketersediaan.
type EmotionStats struct {
	Status  string             `json:"status"`
	Counts  map[string]int     `json:"counts"`
	Share   map[string]float64 `json:"share"`
	Labeled int                `json:"labeled"`
	Pending int                `json:"pending"`
}

var (
	emosiMu        sync.Mutex
	emosiModelsDir string
	emosiCekAt     time.Time
	emosiCekOK     bool
)

// emosiCekTTL jarak minimal antar-deteksi folder model (stat berkas, bukan per hitung stats).
const emosiCekTTL = 30 * time.Second

// SetEmotionModelsDir mengatur folder models (config.ModelsDir) tempat model multihead dicari.
// Kosong = model dianggap tidak ada.
func SetEmotionModelsDir(dir string) {
	emosiMu.Lock()
	defer emosiMu.Unlock()
	emosiModelsDir, emosiCekAt = dir, time.Time{}
}

// emotionModelReady true bila <models>/onnx/indobertweet-multihead lengkap (di-cache emosiCekTTL).
func emotionModelReady() bool {
	emosiMu.Lock()
	defer emosiMu.Unlock()
	if emosiModelsDir == "" {
		return false
	}
	if time.Since(emosiCekAt) < emosiCekTTL {
		return emosiCekOK
	}
	_, err := nlp.DetectMultihead(nlp.MultiheadDir(emosiModelsDir))
	emosiCekAt, emosiCekOK = time.Now(), err == nil
	return emosiCekOK
}

// emotionStatus menentukan status dari jumlah post berlabel dan ketersediaan model.
func emotionStatus(labeled int, modelReady bool) string {
	switch {
	case labeled > 0:
		return EmosiTersedia
	case modelReady:
		return EmosiMenunggu
	}
	return EmosiBelumTersedia
}

// statsEmosi menghitung distribusi emosi (label terbaru per post sesi). total = jumlah post sesi.
func statsEmosi(ctx context.Context, db *pgxpool.Pool, sid string, total int) (EmotionStats, error) {
	e := EmotionStats{Counts: map[string]int{}, Share: map[string]float64{}}
	rows, err := db.Query(ctx, `WITH `+sessionPosts+`,
lab AS (SELECT DISTINCT ON (l.post_pk) l.post_pk, l.label FROM labels l JOIN sp USING (post_pk)
        WHERE l.task = 'emotion' ORDER BY l.post_pk, l.created_at DESC)
SELECT label, count(*) FROM lab GROUP BY label`, sid)
	if err != nil {
		return e, fmt.Errorf("query emosi: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l string
		var n int
		if err := rows.Scan(&l, &n); err != nil {
			return e, fmt.Errorf("scan emosi: %w", err)
		}
		e.Counts[l] += n
		e.Labeled += n
	}
	if err := rows.Err(); err != nil {
		return e, fmt.Errorf("baca emosi: %w", err)
	}
	for l, n := range e.Counts {
		e.Share[l] = round3(float64(n) / float64(e.Labeled))
	}
	e.Status = emotionStatus(e.Labeled, emotionModelReady())
	if e.Status != EmosiBelumTersedia {
		e.Pending = max(total-e.Labeled, 0)
	}
	return e, nil
}
