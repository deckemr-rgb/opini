// Package jobs: antrean River Opini (w2-kontrak §Alur) — collect, thumbs, enrich_article, linkresolve.
// Semua job idempoten (upsert / ON CONFLICT); antrean `gpu` TIDAK dikonsumsi di sini (hanya opini-gpu).
package jobs

import (
	"time"

	"github.com/riverqueue/river"
)

// Nama antrean.
const (
	QueueCollect = "collect"
	// QueueCollectRiset antrean run Riset yang panjang (paging dalam portal, pencarian YouTube berlapis),
	// terpisah dari collect agar run Cepat tidak menunggu slot yang dimonopoli job Riset (F/P-2, ADR-013).
	QueueCollectRiset = "collect_riset"
	QueueIngest       = "ingest"
	QueueEnrich       = "enrich_article"
	QueueThumbs       = "thumbs"
	QueueLinkResolve  = "linkresolve"
)

// DefaultQueues antrean yang dikonsumsi opini.exe beserta MaxWorkers.
var DefaultQueues = map[string]int{
	QueueCollect: 6,
	// QueueCollectRiset kecil: membatasi job Riset panjang yang berjalan bersamaan (RAM, beban portal/YouTube).
	QueueCollectRiset: 2,
	QueueIngest:       2,
	QueueEnrich:       8,
	QueueThumbs:       8,
	QueueLinkResolve:  4,
	// QueueTranscript 1: satu yt-dlp/whisper sekaligus (GPU dipakai bersama, transcript.go).
	QueueTranscript: 1,
}

// CollectArgs menjalankan satu collection_runs.
type CollectArgs struct {
	RunID int64 `json:"run_id"`
	// Deep = run berkedalaman Riset (collect.Request.Deep): diteruskan ke collector dan dijalankan di
	// antrean QueueCollectRiset. Diisi search.CreateSession (mode Riset, query utama, portal/ytdlp).
	Deep bool `json:"deep,omitempty"`
}

func (CollectArgs) Kind() string { return "collect" }

// InsertOpts default job collect: run Deep ke antrean collect_riset, selain itu collect.
func (a CollectArgs) InsertOpts() river.InsertOpts {
	q := QueueCollect
	if a.Deep {
		q = QueueCollectRiset
	}
	return river.InsertOpts{Queue: q, MaxAttempts: 3, Priority: 1}
}

// ThumbsArgs mengunduh & memproses satu gambar img_cache.
type ThumbsArgs struct {
	Hash string `json:"hash"`
}

func (ThumbsArgs) Kind() string { return "thumbs" }

func (ThumbsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueThumbs, MaxAttempts: 2, Priority: 2,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// EnrichArticleArgs mengambil teks penuh/og:image/canonical artikel berita.
type EnrichArticleArgs struct {
	PostPK int64 `json:"post_pk"`
}

func (EnrichArticleArgs) Kind() string { return "enrich_article" }

func (EnrichArticleArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueEnrich, MaxAttempts: 2, Priority: 2,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// LinkResolveArgs me-resolve tautan perantara (Google News) ke URL artikel asli.
type LinkResolveArgs struct {
	PostPK int64 `json:"post_pk"`
}

func (LinkResolveArgs) Kind() string { return "linkresolve" }

func (LinkResolveArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueLinkResolve, MaxAttempts: 2, Priority: 2,
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}
