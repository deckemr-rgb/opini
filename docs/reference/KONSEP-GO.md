# Konsep Sistem: "Opini" (Go-first, Python bila perlu)

**Platform riset opini publik multi-kanal.** Skala besar, 100% gratis, dan berjalan di **satu laptop**: Lenovo 83JC, Windows 11, Ryzen 7 7435HS 8C/16T, RAM 28 GB, RTX 4060 Laptop 8 GB, SSD E: 179 GB kosong. Sistem bisa diperluas ke laptop anggota tim lain **tanpa menulis ulang kode**.

*Versi 2, 01-12-2026. Sudah direvisi setelah review adversarial dari 3 sudut: rekayasa Go di Windows, kapasitas laptop, dan kelengkapan riset. Ringkasan perubahan ada di §16. Melengkapi [STACK-GOLANG.md](STACK-GOLANG.md).*

---

## 1. Sasaran dan target kapasitas

| Kebutuhan | Bentuk di sistem |
|---|---|
| Ribuan post per kanal per pencarian | Query dipecah menjadi job kecil (keyword × varian × hari × platform). **Target per kanal realistis**, lihat §7 |
| Setiap item bisa diklik ke sumber aslinya | `source_url` wajib. Status ketersediaan dicek berkala. Arsip lokal untuk post yang dikutip |
| Sentimen, isu, saran kebijakan | Encoder untuk 100% post, LLM lokal dengan anggaran per survei, dan brief dengan sitasi bertipe |
| Kredibel secara akademik | Snapshot dataset, versi prompt dan model, validasi manusia dengan ambang α, log cakupan koleksi |
| Gratis, di laptop | Semua open-source. LLM lokal. Kerja GPU diantrekan dan dijalankan malam hari |

**Target di laptop ini** (semua angka diukur ulang di M0 dengan `opini bench`):

| Lapisan | Target |
|---|---|
| Penyimpanan | **5–10 juta post**, sekitar 50–80 GB di E: |
| Tingkat encoder (sentimen, NER, embedding) | **100% post**, ≥ 100 ribu post baru per hari dengan margin besar |
| Tingkat LLM | **Dianggarkan per survei** dalam jam-GPU, bukan persentase korpus |
| Batas sebenarnya | Akun scraper dan rate limit platform. Laptop bukan penghambatnya |

---

## 2. Prinsip desain

1. **Go untuk sistem, Python untuk scraper media sosial dan ML.** Python dipanggil sebagai proses terpisah lewat kontrak JSONL (§5).
2. **`opini.exe` native Windows dibangun dengan `CGO_ENABLED=0`,** jadi tidak butuh toolchain C. Semua bagian yang butuh CUDA/cgo berjalan sebagai **sidecar** (Docker atau binary siap pakai).
3. **Postgres adalah satu-satunya sumber kebenaran,** termasuk antrean job (River). Tidak perlu Redis atau Kafka.
4. **Data mentah tidak pernah ditimpa.** Perubahan teks atau metrik disimpan sebagai versi. Hasil analisis disimpan dengan versi model dan prompt.
5. **Identitas post stabil:** `UNIQUE(platform, native_id)` pada tabel yang **tidak** dipartisi, sehingga upsert idempoten.
6. **GPU adalah sumber daya tunggal:** hanya proses utama yang berlangganan antrean `gpu` (1 worker), dan model Ollama di-unload sebelum job lain.
7. **Setiap angka yang diterbitkan merujuk ke snapshot,** supaya bisa direproduksi.
8. **Wacana online ≠ opini seluruh rakyat.** Laporan dibuat per kanal secara default. Batasan ini tertulis di UI, ekspor, dan brief.

---

## 3. Gambaran sistem

```
┌──────────────────────────────── LAPTOP (Windows 11) ─────────────────────────────────┐
│                                                                                      │
│  opini.exe  (Go, CGO_ENABLED=0, native)  subcommand: serve | worker | migrate |      │
│  ┌────────────────┐  ┌──────────────────────────────────────┐   doctor | bench | cli │
│  │ WEB + API      │  │ RIVER WORKERS (CPU/IO)                │                        │
│  │ templ + htmx   │  │ collect:* · ingest · enrich:cpu ·    │                        │
│  │ ECharts·Sigma  │  │ analyze · archive · report · linkcheck│                        │
│  │ MapLibre       │  └───────┬───────────────────────┬──────┘                        │
│  │ riverui (embed)│          │ os/exec + JSONL        │ HTTP                          │
│  └───────┬────────┘   ┌──────▼─────────────┐   ┌──────▼──────────┐ ┌───────────────┐  │
│          │            │ Worker Python/Node │   │ Ollama (native) │ │ whisper-server│  │
│          │            │ (uv, E:\uv)        │   │ SEA-LION v5 9B  │ │ .exe (CUDA,   │  │
│          │            │ twscrape, TikTok-  │   │ Q4_K_M, GPU     │ │ prebuilt)     │  │
│          │            │ Api, instagrapi,   │   └─────────────────┘ └───────────────┘  │
│          │            │ fb-gql, news-watch,│                                          │
│          │            │ gplay, GlotLID,    │                                          │
│          │            │ BERTopic, pyreadstat│                                         │
│          │            └────────────────────┘                                          │
│  ┌───────▼──────────────── Docker Desktop (WSL2, VHDX dipindah ke E:) ─────────────┐  │
│  │ postgres:17 + pgvector  (named volume, shm_size 2g)          ← SATU database    │  │
│  │ opini-gpu  = binary yang SAMA, build linux/amd64 + hugot ORT CUDA (--gpus all) │  │
│  │            → berlangganan antrean `gpu`: sentimen/emosi/NER/embedding/NLI       │  │
│  │ profil "berat" (bergantian): 4cat · label-studio                                │  │
│  └─────────────────────────────────────────────────────────────────────────────────┘  │
│  E:\opini-data\  raw\(JSONL.zst)  models\  archive\  exports\  backup\(terenkripsi)    │
└──────────────────────────────────────────────────────────────────────────────────────┘
      ▲ (nanti, S2) Tailscale: laptop tim menjalankan `opini worker --queues=collect:*`
```

**Kenapa ada sidecar GPU:** hugot (ONNX Runtime CUDA) hanya diuji di Linux, dan binding Go whisper.cpp tidak bisa di-link dengan CUDA lewat cgo di Windows. Karena itu kode Go yang sama di-build untuk Linux dan dijalankan di container dengan GPU. Whisper memakai `whisper-server.exe` siap pakai yang dipanggil lewat HTTP.

**Uji go/no-go pertama di M0:** opini-gpu harus bisa menjalankan IndoBERTweet di GPU. Kalau gagal, cadangannya worker Python `onnxruntime-gpu` dengan kontrak JSONL yang sama.

---

## 4. Struktur repo

```
opini/
├─ cmd/opini/            serve, worker, migrate, doctor, bench, import, export, pause/resume
├─ internal/
│  ├─ config/            YAML + env; SEMUA path → E:\ (doctor gagal bila ada yang ke C:)
│  ├─ store/             pgx + sqlc (override tipe halfvec) + migrasi goose
│  ├─ jobs/              definisi job River, routing antrean, lease akun (SKIP LOCKED)
│  ├─ collect/
│  │  ├─ collector.go    interface Collector + Capabilities (§5)
│  │  ├─ news/ kaskus/   Colly + go-trafilatura
│  │  ├─ comments/       chromedp (Chrome dalam Windows Job Object, profil di E:)
│  │  ├─ telegram/       gotd/td
│  │  ├─ youtube/        exec yt-dlp
│  │  ├─ external/       runner Python/Node (UTF-8, unbuffered, Job Object, stderr drain)
│  │  └─ fourcat/        importer NDJSON 4CAT/Zeeschuimer
│  ├─ ingest/            validasi, normalisasi, versi teks, MinHash, pseudonimisasi, geoparse
│  ├─ nlp/               klien hugot (dijalankan di opini-gpu), lingua-go (prefilter)
│  ├─ media/             klien HTTP whisper-server, ekstraksi audio (ffmpeg)
│  ├─ llm/               klien Ollama (think:false, format=JSON schema), prompt berversi
│  ├─ analysis/          metrik, koreksi kuantifikasi, bootstrap per penulis, koordinasi, α
│  ├─ cite/              sitasi bertipe + cek entailment + cek kutipan verbatim
│  ├─ snapshot/          pembekuan dataset + manifest sha256
│  ├─ report/            brief → Quarto → PDF/DOCX
│  └─ web/               handler + komponen templ, htmx
├─ workers/python/       x.py tiktok.py instagram.py facebook.py newswatch.py glotlid.py
│                        bertopic_fit.py export_sav.py   (pyproject, uv)
├─ workers/node/         playstore.mjs
├─ ml/                   notebook: finetune (multi-head), export ONNX, evaluasi
├─ deploy/               docker-compose.yml, .wslconfig contoh, setup-e-drive.ps1
└─ docs/                 codebook.md, metodologi.md, dpia.md, takedown.md, runbook.md
```

---

## 5. Kontrak collector (inti desain hybrid)

```go
type Collector interface {
    Platform() string
    Capabilities() Caps  // DateFilter bool, SortModes []string, MaxPerQuery int
    Collect(ctx context.Context, req Request, out chan<- RawItem) (nextCursor string, err error)
}
type Request struct {
    RunID, SurveyID, QueryID int64
    Query, Variant  string
    Since, Until    time.Time   // diabaikan oleh platform tanpa filter tanggal → dicatat
    SortMode        string      // latest | top | relevance
    Limit           int
    Cursor          string
    Account         *AccountLease  // cookie dikirim lewat stdin, bukan argumen
}
```

**Worker eksternal (Python/Node) lewat `os/exec`:**
- **stdin:** JSON `Request`.
- **stdout:** JSON Lines.

```
{"type":"item","native_id":"183...","url":"https://x.com/i/status/183...","author":{"handle":"u","id":"99","created":"2019-01-02","followers":120,"verified":false},
 "text":"...","created_at":"2026-11-30T08:12:00Z","created_at_precision":"exact|relative","parent_id":null,
 "match_type":"keyword_match|reply_context","metrics":{"like":12,"view":900},"media":[{"type":"video","url":"..."}],"raw":{...}}
{"type":"checkpoint","cursor":"..."}
{"type":"done","count":1834,"truncated":true}
```

**Exit code:**

| Exit code | Arti | Tindakan Go |
|---|---|---|
| `0` | Selesai | — |
| `10` | Rate limited | Backoff |
| `11` | Akun banned/checkpoint | Akun ditandai, job pindah akun |
| `12` | Platform berubah | Kanal dijeda dan alarm dinyalakan |
| `13` | Input tidak valid | Gagal permanen |
| Lainnya | Tidak dikenal | Dianggap bisa dicoba ulang |

**Detail wajib di Windows** (sudah diverifikasi sebagai sumber masalah):
- Env `PYTHONUTF8=1`, `PYTHONIOENCODING=utf-8`, `PYTHONUNBUFFERED=1`. Tanpa ini, emoji dan teks Indonesia rusak, dan checkpoint terlambat terkirim.
- Pembacaan stdout memakai `bufio.Reader` (bukan `Scanner` dengan batas 64 KB), dan `\r` dipangkas.
- Stderr dikuras di goroutine terpisah ke log run, supaya proses anak tidak macet.
- Setiap proses anak dimasukkan ke **Windows Job Object** (`KILL_ON_JOB_CLOSE`), supaya Python, Playwright, dan Chrome ikut mati kalau opini.exe crash. Pembatalan: kirim `{"type":"cancel"}` lewat stdin, lalu `WaitDelay`, lalu kill.

**Pool akun:** `accounts` (cookie dienkripsi AES-GCM). Akun dipinjam lewat `SELECT … FOR UPDATE SKIP LOCKED` dengan cooldown per akun. Cara ini tetap benar walaupun worker berjalan di beberapa laptop. Batas konkurensi global River adalah fitur berbayar, jadi tidak dipakai.

---

## 6. Model data (PostgreSQL 17 + pgvector)

**Identitas dan isi post:**
```
posts            (post_pk bigserial PK, platform, native_id, UNIQUE(platform,native_id),
                  source_url, url_public (tanpa handle, mis. x.com/i/status/<id>), canonical_url,
                  author_hash, text, text_norm (slang dinormalisasi; untuk FTS/topik),
                  text_origin, lang, lang_conf, created_at, created_at_precision, first_collected_at,
                  parent_pk, thread_root_pk, content_hash, dup_cluster_id,
                  availability (active|deleted|private|unavailable), availability_checked_at, raw_ref)
                  -- TIDAK dipartisi (≤ 20 juta baris cukup dengan indeks B-tree/BRIN)
post_versions    (post_pk, text_hash, text, observed_at, run_id)      -- hanya bila teks berubah
post_metrics     (post_pk, observed_at, metrics jsonb)                -- deret waktu like/view
media            (id, post_pk, type, url_private, local_path, sha256, transcript_post_pk)
authors          (author_hash, platform, account_created, followers_bucket, verified,
                  first_seen, last_seen)                               -- pseudonim, untuk analisis
authors_private  (author_hash, handle, profile_url, location_text)    -- admin saja, akses tercatat
post_regions     (post_pk, region_code, metode (teks|profil|outlet), confidence)
```

**Koleksi dan cakupan** (inti metodologi):
```
surveys, queries(id, survey_id, teks, varian[])
collection_runs  (id, survey_id, query_id, variant, platform, since, until, sort_mode,
                  date_filter_supported, collector, collector_version, account_label,
                  status, items_found, items_new, truncated, error_code, started_at, finished_at)
run_items        (run_id, post_pk, rank, match_type, matched_variant, first_seen_at)
survey_posts     (survey_id, post_pk, inclusion_status, relevance_label)
coverage         (survey_id, platform, day, target, collected, status)  -- untuk masking tren
events           (id, survey_id, tanggal, judul, sumber_url, jenis)     -- penanda event kebijakan
```

**Analisis (berversi):**
```
prompts          (id, task, versi, template, sha256)
labels           (post_pk, task, label, score, model_id, model_version, prompt_id, created_at)
entities, embeddings(post_pk, model_id, vec halfvec(384))   -- TANPA indeks HNSW global
topic_runs       (id, survey_id, params+seed, sample_n, assign_method)
post_topics, issues, issue_topics(issue_id, topic_run_id, topic_id)
claims           (id, issue_id, teks, stance, jenis, model_version, prompt_id)
claim_evidence   (claim_id, post_pk, peran)
coordination     (cluster_id, metode, skor) + coordination_members(cluster_id, author_hash, post_pk)
policy_docs      (id, judul, jenis, url, file)                -- regulasi, data BPS, kajian
```

**Validasi, reproduksi, dan kolaborasi:**
```
validation_samples (sample_id, post_pk, stratum, inclusion_prob, tujuan)
annotations      (post_pk, task, coder_id, label, guideline_versi, is_adjudicated, created_at)
reliability      (batch_id, task, alpha, n, coders, computed_at)
model_eval       (model_version, task, channel, lang, macro_f1, ci_low, ci_high, confusion jsonb)
snapshots        (id, survey_id, created_at, filter_spec, label_versions, topic_run_id,
                  codebook_versi, post_count, manifest_sha256)  + snapshot_posts
briefs           (id, snapshot_id, issue_id, versi, markdown, status) + brief_citations
saved_searches, memos, audit_log, accounts, archives(post_pk, local_path, captured_at)
```

**Strategi skala dan disk:**
- `post_pk bigint` dipakai di semua tabel turunan, jadi indeks lebih kecil daripada memakai kunci teks.
- Embedding disimpan **tanpa indeks HNSW global**. Embedding dipakai untuk BERTopic, dedup semantik, dan penugasan topik. Kalau dibutuhkan pencarian semantik, buat indeks parsial per survei.
- Pencarian memakai **FTS (`simple` + `unaccent`) pada `text_norm`**, dan **pg_trgm hanya pada field pendek** (handle, hashtag, judul).
- Dashboard memakai materialized view per snapshot/survei × hari × platform.
- **Perkiraan disk: 5–8 GB per 1 juta post** (semua indeks, label, mentah .zst, bloat). 10 juta post ≈ 50–80 GB, ditambah model sekitar 15 GB. Masih muat di E:. Alarm dinyalakan di 70%.

---

## 7. Siklus hidup sebuah Survei

```
1  BUAT ─ isu, keyword, rentang, kanal, TARGET per kanal (realistis, lihat tabel), kodebuku
2  PERLUAS ─ LLM mengusulkan sinonim, slang, hashtag → peneliti menyetujui
3  FAN-OUT ─ platform × varian × hari (atau × sort_mode bila tidak ada filter tanggal)
4  KUMPULKAN ─ collector → run_items (match_type!) + coverage; balasan/komentar = reply_context
5  INGEST ─ validasi → post_keys/upsert → versi teks dan metrik → MinHash → pseudonimisasi
           → normalisasi slang (text_norm) → geoparse (teks, profil, lokasi outlet)
6  BAHASA ─ lingua-go (prefilter id/en/ms) → GlotLID batch (jav, sun, min, ban, bug, …)
           → id: IndoBERTweet | bahasa daerah: model NusaX atau tandai "perlu validasi"
7  PERKAYA (GPU, opini-gpu) ─ satu encoder multi-head: sentimen + emosi (1 pass) → NER → e5
           → video: subtitle yt-dlp dulu, kalau tidak ada: whisper-server → teks masuk ke langkah 5
8  TOPIK ─ BERTopic fit pada sampel 100–200 rb (seed tercatat, tanpa probabilitas)
           → post lain ditugaskan ke CENTROID topik terdekat (cosine, cepat; metode tercatat)
           → peneliti mengurasi klaster menjadi ISU (audit_log)
9  PAHAMI (LLM, anggaran jam-GPU per survei) ─ untuk setiap isu: N klaster × K perwakilan
           + post ragu (score<0,6) + post "positif" dengan istilah politik negatif/emoji ironi
           + 1% acak untuk kalibrasi → stance, klaim, tuntutan, SARKASME
10 VALIDASI ─ sampel acak (prevalensi) + berstrata (kanal × bahasa × kelas) → Label Studio
           → 2 coder + adjudikasi coder ke-3 → α (manusia) dan macro-F1 per kanal (model)
11 BUZZER ─ co-text/co-link dalam jendela pendek + atribut akun → laporan dengan/tanpa
12 SNAPSHOT ─ bekukan dataset (manifest sha256) → semua angka dan brief merujuk ke snapshot ini
13 BRIEF ─ Go menghitung metrik → LLM memilih dan merangkai → cek sitasi + entailment → peninjauan
14 EKSPOR ─ PDF/DOCX, CSV/Parquet/GEXF, SPSS .sav/Stata .dta (pyreadstat), XLSX untuk NVivo,
           kamus data + kodebuku + lampiran metodologi (ID snapshot + hash)
```

**Target per kanal yang jujur** (ditulis di kodebuku):

| Kanal | Filter tanggal? | Target per keyword |
|---|---|---|
| Berita, YouTube, Telegram, X, Play Store | Ya | Ribuan |
| TikTok, Instagram | Tidak (urutan algoritmik) | Ratusan per hashtag/keyword |
| Threads | Tidak | Ratusan, setengah manual lewat Zeeschuimer |
| Facebook | Terbatas | Best-effort |

Kanal tanpa filter tanggal diberi label **"sampel algoritmik"** di brief. Tren dan deteksi lonjakan **dimasking** pada hari yang cakupannya tidak lengkap.

---

## 8. Analisis dan saran kebijakan

**Metrik (dihitung Go, bukan ditulis LLM; setiap angka merujuk ke snapshot):**

| Metrik | Aturan |
|---|---|
| Volume | Post `keyword_match` yang relevan, setelah dedup. **Default per kanal.** Gabungan lintas kanal hanya dengan bobot eksplisit |
| Penulis unik | Satu akun satu suara (bukan satu orang), berdampingan dengan level post |
| Proporsi sentimen | **Dikoreksi confusion matrix** (kuantifikasi ACC/PACC dari data validasi), CI dengan **bootstrap per penulis** |
| Stance | Terpisah dari sentimen. Juga dikoreksi |
| Lonjakan | PELT (ruptures) dengan biaya Poisson/NB pada hitungan yang dinormalisasi cakupan. Uji sensitivitas penalti. Hari dengan cakupan bolong dilewati |
| Sensitivitas | Dengan/tanpa klaster buzzer, dengan/tanpa 1% penulis teratas |

**Gerbang publikasi:**

| Gerbang | Ambang | Status |
|---|---|---|
| α manusia | ≥ 0,800 | **Boleh terbit** |
| α manusia | 0,667–0,800 | Tampil dengan label **"tentatif"** |
| α manusia | < 0,667 | **Diblokir** |
| Model | macro-F1 per kanal ≥ target di kodebuku (dengan CI) | Wajib terpenuhi |
| Sampel validasi | ≥ 100–150 per strata kanal, plus sampel acak untuk prevalensi | Wajib terpenuhi |

**Sitasi bertipe di brief:**

| Tag | Untuk | Dicek dengan |
|---|---|---|
| `[p:ID]` | Klaim atau kutipan warga | **Cek entailment** (model NLI multibahasa via ONNX) + **kutipan harus verbatim** |
| `[s:metric@snapshot]` | Angka | Angka disisipkan Go, LLM tidak boleh menulis angka |
| `[d:ID]` | Dokumen kebijakan (`policy_docs`) | Regulasi, data BPS, kajian |
| `[r]` | Kalimat rekomendasi | Ditandai **"rekomendasi tim"**. Wajib disetujui peneliti, tidak dicek ke post |

Persentase kalimat yang ditolak dicatat di lampiran metodologi.

**Struktur brief:**
1. Ringkasan isu
2. Peta klaim (keluhan, tuntutan, dukungan, usulan) dengan kutipan
3. Kelompok opini: konsensus vs. yang memecah
4. Konteks kebijakan `[d:]`
5. 2–4 opsi kebijakan `[r]` dengan trade-off
6. Keterbatasan: representativitas, kanal lemah, α dan F1, sampel algoritmik

---

## 9. Website (templ + htmx)

| Halaman | Isi |
|---|---|
| **Survei** | Progres per kanal secara live, target vs. terkumpul, **peta cakupan per hari**, estimasi jam-GPU |
| **Explorer** | Filter faceted (kanal, tanggal, sentimen, stance, isu, wilayah, bahasa, buzzer, match_type). State filter ada di URL (`hx-push-url`), **saved search**. Kartu sumber dengan **"Buka sumber asli ↗"**, status ketersediaan, dan arsip lokal. **Coding manual** (tag ke isu atau kode) dan **memo** per post |
| **Isu** | Tren (dimasking cakupan), sentimen terkoreksi + CI, subisu, klaim + kutipan, perbandingan kanal/periode/survei, riwayat kurasi |
| **Peta** | Choropleth provinsi/kab-kota, beserta persentase post yang berhasil dipetakan |
| **Jaringan** | Graf mention/reply/hashtag (Sigma.js), komunitas, klaster buzzer, ekspor GEXF |
| **Validasi** | Batch anotasi, α, adjudikasi, F1 per kanal dan bahasa, confusion matrix, status gerbang |
| **Brief** | Draf → tinjau → final per snapshot. Sitasi bisa diklik. Kalimat yang gagal cek ditandai |
| **Operasional** | Collector, pool akun, error per kanal, River (riverui tertanam), VRAM bebas, disk C:/E:, mode daya |
| **Ekspor** | Paket per snapshot: data + kamus data + kodebuku + metodologi (CSV, Parquet, .sav, .dta, XLSX-NVivo, GEXF) |

**Peran:**
- `admin`: akun scraper, `authors_private`, takedown.
- `peneliti`: semua analisis dan `source_url`.
- `coder`: hanya anotasi, dengan `url_public` tanpa handle.

Akses ke `authors_private` tercatat di `audit_log`.

---

## 10. Anggaran sumber daya laptop (sudah dikoreksi)

### GPU: RTX 4060 8 GB, sekitar **6,5–7 GB yang bisa dipakai**
Laptop ini tidak punya iGPU, jadi RTX 4060 juga menjalankan desktop Windows.

- Di NVIDIA Control Panel, set **"CUDA – Sysmem Fallback Policy = Prefer No Sysmem Fallback"**. Tanpa ini, VRAM yang penuh diam-diam tumpah ke RAM dan job jadi 5–20× lebih lambat tanpa pesan error.
- Sebelum setiap job GPU, panggil Ollama dengan `keep_alive:0` (unload), lalu cek VRAM bebas lewat nvidia-smi.

| Tugas | Perkiraan (diukur di M0) |
|---|---|
| Encoder multi-head IndoBERTweet (sentimen + emosi), 128 token | **~500–1.000 post/detik** → 1 juta post ≈ 20–60 menit per pass |
| NER, embedding e5-small | NER setara di atas. e5-small ≥ 1.500/detik |
| Whisper large-v3-turbo (whisper-server CUDA) | Target ≥ 15× real-time, sekitar 4 jam audio per jam GPU |
| LLM SEA-LION v5 9B Q4_K_M (~7 GB di konteks 8k) | **~500–900 klasifikasi/jam** apa adanya. Bisa ~1.500–2.500/jam dengan `think:false`, output JSON ~100 token, **5–10 post per prompt**, 2 slot konteks 2–4k, tanpa vision projector |

**Anggaran LLM:** di skala 10 juta post, 1% saja sudah 100 ribu panggilan, setara 40–200 jam GPU. Karena itu LLM **dibatasi per survei** (N klaster × K perwakilan + M post ragu), dan estimasi jam-GPU-nya tampil saat survei dibuat. Cadangannya llama.cpp `llama-server` (build CUDA Windows), atau model Q4_K_S/IQ4_XS.

### RAM: 28 GB
- **`.wslconfig`:** `memory=12GB`, `swap=8GB`, `processors=8`, `autoMemoryReclaim=gradual`, `sparseVhd=true`. Semua container dibatasi 12 GB.
- **Postgres** (di dalam 12 GB itu): `shared_buffers=2GB`, `effective_cache_size=6GB`, `work_mem=32–64MB`, `maintenance_work_mem=1GB` (dinaikkan hanya saat membangun indeks malam hari), `shm_size: 2gb` di compose.
- **Host Windows:** opini.exe sekitar 0,5–1 GB. lingua-go **hanya bahasa id/en/ms dalam mode low-accuracy** (~100 MB, bukan 1,8 GB). **Maksimal 2 worker berbasis browser** (TikTok-Api/Playwright, chromedp) sekaligus, dan maksimal 4 worker Python.
- **Profil berat saling eksklusif** (diatur oleh `opini pause`): BERTopic fit (6–10 GB), 4CAT (2–3 GB), Label Studio (~1 GB).
- M0 mencatat puncak working set dan vmmem saat scraping dan enrich berjalan bersamaan.

### Disk: ⚠️ C: hanya tersisa 14 GB
Langkah M0, **sebelum menginstal apa pun:**
1. Docker Desktop → Settings → Resources → Advanced → **Disk image location = E:**. Cek hasilnya. Data Postgres memakai **named volume** (bukan bind mount dari E:, karena itu 5–20× lebih lambat).
2. Set env user: `OLLAMA_MODELS`, `HF_HOME`, `UV_CACHE_DIR`, `UV_PYTHON_INSTALL_DIR`, `PLAYWRIGHT_BROWSERS_PATH`, `GOPATH`, `GOMODCACHE`, `GOCACHE`, dan `TEMP` untuk job batch. Semuanya diarahkan ke E:.
3. CUDA/cuDNN **tidak** diinstal di Windows, karena sudah ada di dalam image opini-gpu.
4. `opini doctor` gagal kalau ada path yang mengarah ke C:. VHDX dikompak berkala (`wsl --shutdown` lalu `Optimize-VHD`).

### Daya dan mode malam
- Job malam memanggil `SetThreadExecutionState`, supaya laptop tidak tidur.
- Wajib **mode Performance + charger terpasang + aksi tutup lid "do nothing"**. Atur jam aktif Windows Update.
- opini dijalankan sebagai Task Scheduler/service dengan restart otomatis. Karena job idempoten, River mengulang job yang terputus.
- `opini bench` mencatat mode daya, status AC, suhu, dan clock GPU, dan menjalankan uji berkelanjutan selama 30 menit.

---

## 11. Skala lebih besar tanpa menulis ulang

| Tahap | Kapan | Perubahan |
|---|---|---|
| **S1 – laptop tunggal** | ≤ ~10 juta post | Dokumen ini |
| **S2 – laptop tim** | Butuh lebih banyak IP/akun | Laptop lain: `opini worker --queues=collect:*` lewat Tailscale. **Antrean `gpu` hanya di laptop utama.** Lease akun lewat Postgres tetap aman lintas mesin |
| **S3 – server kampus atau Oracle Free** | Website harus selalu menyala | Postgres dan web pindah ke server. Laptop menjadi worker GPU dan scraping |
| **S4 – > 20–50 juta post** | Riset multi-tahun | Partisi `posts` berbasis hash `post_pk`, ClickHouse untuk agregat, OpenSearch untuk full-text (adapter `store`) |

---

## 12. Keamanan, legal, dan etika (UU PDP 27/2022)

- **Data ini adalah data pribadi terpseudonimisasi, bukan anonim.** Hal ini harus dinyatakan di DPIA.
- **`author_hash = HMAC-SHA256(kunci_survei, platform:handle)`.**
  - Kunci **per survei**, disimpan di keystore OS atau `.env` di luar repo, supaya data lintas proyek tidak bisa ditautkan.
  - Saat retensi berakhir, **kunci dimusnahkan** (crypto-shredding), sehingga hash tidak bisa ditautkan lagi.
- **Minimisasi:**
  - Coder dan ekspor publik memakai `url_public` tanpa handle, atau ID saja ("dehydrated").
  - Regex masking (NIK 16 digit, +62/08, email, NPWP) sebelum ekspor dan sebelum dikirim ke LLM.
- **Arsip lokal** (WARC/screenshot via chromedp di `E:\opini-data\archive`, akses terbatas) **menggantikan arsip publik** seperti Wayback. Arsip publik hanya untuk konten lembaga atau pejabat publik.
- **Retensi** mencakup `posts.text`, `authors_private`, `source_url`, mentah, dan **backup**. Setelah retensi, yang tersisa hanya agregat dan ID.
- Backup **dienkripsi (restic/age)** sebelum keluar dari laptop. Hindari cloud luar negeri untuk data mentah (Pasal 56).
- **Post yang terhapus** tetap dihitung dalam agregat snapshot, tapi **kutipannya disembunyikan** dari brief dan ekspor.
- **Prosedur takedown** (`docs/takedown.md` + perintah `opini delete --author-hash`).
- LLM berjalan lokal, jadi tidak ada transfer data lintas negara.
- Dokumen KEPK dan AoIR 3.0: parafrasekan kutipan pengguna rentan.
- Risiko ToS platform diterima. Pakai akun tumbal dan cookie terenkripsi.

---

## 13. Roadmap

| Milestone | Durasi* | Hasil |
|---|---|---|
| **M0 Persiapan + go/no-go** | 1–2 minggu | Pemindahan ke E: (§10), `.wslconfig`, Go + uv, compose (Postgres, opini-gpu), `opini doctor`, **`opini bench`**: hugot GPU di container ✔/✘, throughput encoder, SEA-LION v5 9B muat atau tidak + jam/klasifikasi, whisper-server, 1 juta post sintetis → ukuran disk sebenarnya, puncak RAM. Kodebuku v1, akun tumbal |
| **M1 Inti + kanal Go** | 2–3 minggu | Skema v1 (post_keys, run_items, coverage, snapshot), fan-out, berita (Colly + news-watch), YouTube, Telegram, ingest + dedup + pseudonimisasi + normalisasi, **Explorer dengan link sumber** |
| **M2 Kanal Python** | 2 minggu | Runner eksternal (Job Object, UTF-8), lease akun, worker X/TikTok/IG/FB/Play Store, importer 4CAT, halaman Operasional |
| **M3 Pengayaan** | 2–3 minggu | Fine-tune multi-head di Kaggle → ONNX → opini-gpu, GlotLID + routing bahasa daerah, NER, e5, geoparse, dashboard + peta |
| **M4 Isu + validasi** | 2–3 minggu | BERTopic + penugasan centroid, kurasi isu, Label Studio, α + F1 + koreksi kuantifikasi, gerbang publikasi |
| **M5 LLM + brief** | 3 minggu | Prompt berversi, anggaran jam-GPU, klaim/stance/sarkasme, sitasi bertipe + NLI, snapshot, brief Quarto, ekspor SPSS/Stata/NVivo |
| **M6 Lanjutan** | Berkelanjutan | Whisper, buzzer + Jaringan, komentar portal, Kaskus, link-check, S2 laptop tim |

*Perkiraan untuk 1–2 developer. **M0 menentukan:** kalau GPU di container gagal, M3 memakai worker Python onnxruntime-gpu tanpa mengubah desain lain.

---

## 14. Risiko utama dan mitigasinya

| Risiko | Mitigasi |
|---|---|
| Scraper rusak | Kontrak JSONL, exit code 12, Zeeschuimer sebagai cadangan |
| Akun banned (X sejak 11-2026) | Lease dan cooldown, tempo lambat, banyak IP (S2) |
| GPU di Windows bermasalah | Sidecar Linux (opini-gpu), cadangan Python, dibuktikan di M0 |
| VRAM tumpah diam-diam | Sysmem fallback dimatikan, Ollama di-unload, cek VRAM per job |
| C: penuh | Semua path ke E:, `doctor`, kompak VHDX |
| Laptop tidur atau update | Cegah tidur, service + restart, job idempoten |
| Angka tidak bisa direproduksi | Snapshot, prompt dan model berversi, manifest sha256 |
| Bias klasifikasi atau sarkasme | Koreksi kuantifikasi, sampel sarkasme, F1 per kanal |
| Bias sampel platform | Label "sampel algoritmik", masking cakupan, laporan per kanal |
| Re-identifikasi warga | Pseudonim per survei, url_public, crypto-shredding, arsip lokal |

---

## 15. Keputusan berikutnya

1. Nama dan lokasi repo (usul: `E:\Superapp\opini`).
2. Survei uji coba pertama (isu dan rentang tanggal) untuk M1.
3. Siapa saja coder untuk validasi (minimal 2 orang + 1 adjudikator).

---

## 16. Perubahan dari versi 1 (hasil review)

**Blocker yang diperbaiki:**
- hugot CUDA dan whisper.cpp cgo tidak jalan native di Windows. Solusinya opini-gpu di container dan whisper-server.exe.
- Partisi `posts` merusak upsert unik. Solusinya tanpa partisi + `post_pk`.
- Tidak ada relasi query↔post. Solusinya `run_items` dengan `match_type` dan `survey_posts`.
- Tidak ada snapshot/versi untuk reproduksi.
- Grounding check bisa dikelabui. Solusinya sitasi bertipe + NLI + kutipan verbatim.

**Angka yang dikoreksi:**

| Item | Versi 1 | Versi 2 |
|---|---|---|
| VRAM yang bisa dipakai | 8 GB | 6,5–7 GB |
| Encoder | 1.000+ post/detik | 500–1.000 post/detik |
| LLM | 1.000–2.000 klasifikasi/jam | 500–900/jam (bisa ~2.000 dengan batching) |
| Disk | 3–4 GB per 1 juta post | 5–8 GB per 1 juta post |
| RAM | Belum memperhitungkan VM WSL2 | Dibatasi lewat `.wslconfig` |
| lingua-go | — | Mode hemat (~100 MB) |

**Ditambahkan:**
- **Metodologi:** ambang α 0,8, gerbang F1 model, koreksi kuantifikasi, bootstrap per penulis, sampel sarkasme, routing bahasa daerah (GlotLID), normalisasi slang, cakupan dan "sampel algoritmik", metode change-point dan tabel event.
- **Fitur riset:** saved search, memo, coding manual, audit, ekspor SPSS/Stata/NVivo.
- **UU PDP:** pseudonim ≠ anonim, kunci per survei + crypto-shredding, retensi termasuk backup, backup terenkripsi, takedown, arsip lokal.
- **Windows:** UTF-8/unbuffered, Job Object, pemindahan semua cache ke E:, mode daya.

**Terverifikasi benar:**
- **SEA-LION v5 9B GGUF ada** (`aisingapore/Qwen-SEA-LION-v5-9B-GGUF`, MIT, 23-11-2026, dicek ke API Hugging Face).
- Pustaka Go inti (pgx, River, templ, Colly, chromedp, gotd, go-trafilatura, lingua-go, sqlc, goose) murni Go dan bisa dibangun di Windows tanpa cgo.
- Kontrak JSONL + exit code sudah tepat.
