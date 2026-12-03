package jobs

// Worker stub (review M1 r2, P/K-02). opini.exe dan opini-gpu memakai dua klien River dengan set
// worker berbeda di DB yang sama, dan keduanya ikut pemilihan leader. Layanan maintenance JobRescuer
// hanya berjalan di leader, dan River v0.51.2 (internal/maintenance/job_rescuer.go makeRetryDecision)
// MEMBUANG (discard) job macet yang kind-nya tidak terdaftar di klien leader. Akibatnya job sentiment
// yang macet (opini-gpu di-OOM-kill / `docker stop`) dibuang bila opini.exe kebetulan leader, dan job
// collect yang macet dibuang bila opini-gpu yang leader.
//
// Perbaikannya: SETIAP klien mendaftarkan SEMUA kind. Kind yang bukan milik proses ini didaftarkan
// sebagai stubWorker: rescuer kini menemukan work unit, memakai Timeout pemilik aslinya, lalu
// menjadwalkan retry (bukan discard). Stub tidak pernah mengonsumsi antrean pemilik aslinya
// (antrean gpu ditolak di opini.exe, opini-gpu hanya membuka antrean gpu); bila tetap dijalankan
// (salah konfigurasi antrean), job di-snooze dengan WARN — tidak pernah dikerjakan di proses yang salah
// dan tidak memakai jatah attempt.

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
)

// stubSnooze jeda snooze bila stub sempat menerima job (salah konfigurasi antrean).
const stubSnooze = time.Minute

// stubWorker pengganti worker milik proses lain. Timeout = timeout worker aslinya agar keputusan
// rescuer (abaikan/ulang) sama dengan di proses pemilik.
type stubWorker[T river.JobArgs] struct {
	river.WorkerDefaults[T]
	timeout time.Duration
	owner   string
	log     *slog.Logger
}

func (w *stubWorker[T]) Timeout(*river.Job[T]) time.Duration { return w.timeout }

func (w *stubWorker[T]) Work(_ context.Context, job *river.Job[T]) error {
	l := w.log
	if l == nil {
		l = slog.Default()
	}
	l.Warn("job diterima proses yang bukan pemiliknya, ditunda", "job", job.ID, "kind", job.Kind,
		"antrean", job.Queue, "pemilik", w.owner)
	return river.JobSnooze(stubSnooze)
}

// addStub mendaftarkan stub untuk kind T bila belum ada worker asli untuk kind itu.
func addStub[T river.JobArgs](ws *river.Workers, timeout time.Duration, owner string, log *slog.Logger) {
	// galat satu-satunya = kind sudah terdaftar (worker asli) → memang tidak perlu stub.
	_ = river.AddWorkerSafely(ws, &stubWorker[T]{timeout: timeout, owner: owner, log: log})
}

// allJobKinds daftar semua kind job di repo (uji memastikan kedua set worker mencakup semuanya).
var allJobKinds = []string{
	RetentionArgs{}.Kind(), LinkcheckArgs{}.Kind(), OpinionArgs{}.Kind(), BriefArgs{}.Kind(), CollectArgs{}.Kind(), ThumbsArgs{}.Kind(), EnrichArticleArgs{}.Kind(), LinkResolveArgs{}.Kind(),
	SentimentArgs{}.Kind(), EmbedArgs{}.Kind(), NERArgs{}.Kind(), TranscriptArgs{}.Kind(),
}

// Timeout worker asli per kind (dipakai juga oleh stub di proses lain).
const (
	thumbsTimeout      = time.Minute
	enrichTimeout      = 45 * time.Second
	linkResolveTimeout = 30 * time.Second
	sentimentTimeout   = 2 * time.Minute
)

// mainWorkers set worker opini.exe: worker asli collect/thumbs/enrich/linkresolve/transcript + stub
// sentiment/embed/ner.
func mainWorkers(d *Deps) *river.Workers {
	ws := river.NewWorkers()
	river.AddWorker(ws, &retentionWorker{d: d})
	river.AddWorker(ws, &linkcheckWorker{d: d})
	addStub[BriefArgs](ws, briefTimeout, "opini-gpu", d.Log)
	river.AddWorker(ws, &collectWorker{d: d})
	river.AddWorker(ws, &thumbsWorker{d: d})
	river.AddWorker(ws, &enrichWorker{d: d})
	river.AddWorker(ws, &linkResolveWorker{d: d})
	river.AddWorker(ws, &transcriptWorker{d: d})
	addStub[OpinionArgs](ws, 3*time.Minute, "opini-gpu", d.Log)
	addStub[SentimentArgs](ws, sentimentTimeout, "opini-gpu", d.Log)
	addStub[EmbedArgs](ws, embedTimeout, "opini-gpu", d.Log)
	addStub[NERArgs](ws, nerTimeout, "opini-gpu", d.Log)
	return ws
}

// gpuWorkers set worker opini-gpu: worker sentiment, embed (+ ner bila tidak nil) asli + stub untuk semua
// kind milik opini.exe. ner nil (mis. model NER belum diekspor) → nerUnavailableWorker: job ditunda, tidak
// dibuang, dan job yang melewati NERJobTTL diselesaikan agar antrean tidak menumpuk tanpa batas.
func gpuWorkers(sentiment river.Worker[SentimentArgs], embed river.Worker[EmbedArgs], ner river.Worker[NERArgs], log *slog.Logger, brief river.Worker[BriefArgs], opinion river.Worker[OpinionArgs]) *river.Workers {
	ws := river.NewWorkers()
	if brief != nil {
		river.AddWorker(ws, brief)
	} else {
		addStub[BriefArgs](ws, briefTimeout, "opini-gpu", log)
	}
	if opinion != nil {
		river.AddWorker(ws, opinion)
	} else {
		addStub[OpinionArgs](ws, 3*time.Minute, "opini-gpu", log)
	}
	river.AddWorker(ws, sentiment)
	river.AddWorker(ws, embed)
	if ner == nil {
		ner = &nerUnavailableWorker{log: log}
	}
	river.AddWorker(ws, ner)
	addStub[RetentionArgs](ws, 10*time.Minute, "opini.exe", log)
	addStub[LinkcheckArgs](ws, 10*time.Minute, "opini.exe", log)
	addStub[CollectArgs](ws, collectTimeout, "opini.exe", log)
	addStub[ThumbsArgs](ws, thumbsTimeout, "opini.exe", log)
	addStub[EnrichArticleArgs](ws, enrichTimeout, "opini.exe", log)
	addStub[LinkResolveArgs](ws, linkResolveTimeout, "opini.exe", log)
	addStub[TranscriptArgs](ws, transcriptTimeout, "opini.exe", log)
	return ws
}

// jobSnoozes membaca jumlah snooze job dari metadata River (`snoozes`).
func jobSnoozes(meta []byte) int {
	var m struct {
		Snoozes int `json:"snoozes"`
	}
	_ = json.Unmarshal(meta, &m)
	return m.Snoozes
}
