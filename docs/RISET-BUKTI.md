# Bukti Mode Riset — ≥ 1.000 item berita + YouTube dalam satu sesi 7 hari, tanpa duplikat

Kriteria M1: "Mode Riset 7 hari menghasilkan ≥ 1.000 item berita + YouTube tanpa duplikat (bukti: query SQL)".
Hasil (live, 2026-12-01 10:20 WIB, kata kunci `banjir`, rentang 7 hari): **1.196 item unik** dalam satu sesi
(berita portal 566 + YouTube 630), **0** duplikat `(platform, native_id)`, **0** duplikat URL kanonik,
**0** judul berita identik sebagai baris ganda, **0** item bertanggal pasti/relatif di luar rentang sesi.
Near-duplikat MinHash: 13 pasangan / 11 klaster (baris tetap unik; dilaporkan sebagai klaster).

## Apa yang berubah (mode Riset)

| Bagian | Mode Cepat (tidak berubah) | Mode Riset |
|---|---|---|
| Target kanal (`search.RisetTargets`) | dari form (default news 200, youtube 50) | minimum news 2000, youtube 1500 |
| Portal (`internal/collect/portal`) | `Limit/5` per portal (40) → maks 3 halaman | ≈400/portal ≥ `DeepLimit` (100) → paging dalam halaman 2..N (maks `RisetMaxPages` 60) sampai Limit terpenuhi atau halaman keluar rentang tanggal |
| Penyaring halaman portal (`FilterPage`) | — | kartu tanpa tanggal di halaman yang semua kartu bertanggalnya di luar rentang ikut dibuang (mencegah artikel lama masuk saat paging dalam) |
| YouTube (`internal/collect/youtube`) | `ytsearch<N>:<q>` (N ≤ 100) | 4 pencarian `/results?search_query=<q>&sp=<filter>`: filter "tanggal upload" (hari/minggu/bulan/tahun sesuai rentang) dipartisi durasi pendek/sedang/panjang (urut terbaru) + 1 urut relevansi; `--playlist-end N` (maks 1000) dan `youtubetab:approximate_date` → tiap video punya perkiraan tanggal upload (presisi `day`/`relative`) lalu disaring pasca-ambil; duplikat antar-pencarian dibuang |
| GNews | tetap | dilewati bila collector `portal` tersedia: tautan perantara Google News (native_id ≠ URL artikel asli) membuat artikel yang sama dengan hasil portal menjadi baris ganda (terbukti di percobaan 1: 27 judul ganda gnews+portal) |
| GDELT | tetap | tetap fan-out per hari (gagal dari jaringan ini — ADR-008; tidak memengaruhi hasil) |

Kesopanan tetap: limiter per portal (1 req/dtk/domain) dipertahankan, User-Agent sama, satu proses
yt-dlp per pencarian (berurutan). Mode Cepat: target default di bawah ambang → jalur kode lama
(diuji `TestCollectorDeepPaging` bagian cepat & `TestCollectRiset` bagian cepat).

## Perintah

```powershell
# DB UJI sekali-pakai (tmpfs, BUKAN DB utama 5433)
docker run -d --rm --name opini-test-riset -e POSTGRES_PASSWORD=test -e POSTGRES_USER=opini -e POSTGRES_DB=opini `
  -p 127.0.0.1:55437:5432 --tmpfs /var/lib/postgresql/data pgvector/pgvector:pg17
go build -o bin\opini.exe .\cmd\opini        # worktree, bukan E:\Superapp\opiniin
# membuat sesi riset, menjalankan worker antrean collect in-process, menunggu selesai, mencetak bukti SQL
.in\opini.exe riset-bukti --db "postgres://opini:test@127.0.0.1:55437/opini?sslmode=disable" --q banjir --days 7
# cetak ulang bukti sesi yang ada: --sid <uuid>
docker rm -f opini-test-riset
```

`riset-bukti` menolak URL DB berport 5433 (DB utama). Worker hanya antrean `collect` (thumbs/enrich/
linkresolve tidak dijalankan agar tidak menulis thumbnail uji ke folder data utama).

## Output (percobaan 3, apa adanya; baris log WARN gdelt/enqueue dibuang)

```text
sesi riset 16425a75-8172-4514-8afc-05160d96244c dibuat: q="banjir" rentang=2026-11-24 10:20..2026-12-01 10:20 kanal=[news youtube]
     10s status=berjalan item=287
     20s status=berjalan item=448
     30s status=berjalan item=566
     40s status=berjalan item=566
     50s status=berjalan item=566
     60s status=berjalan item=566
     70s status=berjalan item=566
     80s status=berjalan item=943
     90s status=berjalan item=1196
    100s status=berjalan item=1196
    110s status=berjalan item=1196
    120s status=berjalan item=1196
    130s status=selesai item=1196
durasi sesi: 2m10s

== Bukti sesi riset 16425a75-8172-4514-8afc-05160d96244c ==

-- Run per collector (status, item)
SELECT collector, count(*) AS runs, string_agg(DISTINCT status, ',') AS status,
  sum(items_found) AS items_found
FROM collection_runs WHERE search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid GROUP BY collector ORDER BY collector;
collector  runs  status   items_found
gdelt      8     gagal    0
portal     1     selesai  566
ytdlp      1     selesai  630
(3 baris)

-- Total item unik per platform/collector
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid)
SELECT p.platform, p.collector, count(*) AS items, min(p.created_at) AS published_min, max(p.created_at) AS published_max
FROM posts p JOIN sp USING (post_pk) GROUP BY ROLLUP (p.platform, p.collector) ORDER BY 1, 2;
platform  collector         items  published_min         published_max
news      portal:antara     116    2026-11-25 00:00 WIB  2026-12-01 09:58 WIB
news      portal:detik      294    2026-11-24 11:01 WIB  2026-12-01 09:30 WIB
news      portal:kompas     143    2026-11-24 10:38 WIB  2026-12-01 09:57 WIB
news      portal:republika  10     2026-11-25 15:00 WIB  2026-11-29 23:00 WIB
news      portal:sindonews  3      2026-11-25 12:04 WIB  2026-11-30 15:16 WIB
news      ∅                 566    2026-11-24 10:38 WIB  2026-12-01 09:58 WIB
youtube   ytdlp             630    2026-11-24 07:00 WIB  2026-12-01 10:09 WIB
youtube   ∅                 630    2026-11-24 07:00 WIB  2026-12-01 10:09 WIB
∅         ∅                 1196   2026-11-24 07:00 WIB  2026-12-01 10:09 WIB
(9 baris)

-- Presisi tanggal per platform
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid)
SELECT p.platform, p.created_at_precision, count(*) FROM posts p JOIN sp USING (post_pk) GROUP BY 1, 2 ORDER BY 1, 2;
platform  created_at_precision  count
news      day                   77
news      exact                 446
news      relative              43
youtube   day                   503
youtube   relative              125
youtube   unknown               2
(6 baris)

-- Duplikat (platform, native_id) — harus 0 baris
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid)
SELECT p.platform, p.native_id, count(*) FROM posts p JOIN sp USING (post_pk)
GROUP BY p.platform, p.native_id HAVING count(*) > 1;
platform  native_id  count
(0 baris)

-- Duplikat URL kanonik (COALESCE(canonical_url, source_url)) — harus 0 baris
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid)
SELECT COALESCE(p.canonical_url, p.source_url) AS url, count(*) FROM posts p JOIN sp USING (post_pk)
GROUP BY 1 HAVING count(*) > 1;
url  count
(0 baris)

-- Judul identik antar-outlet (berita) — baris ganda
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid)
SELECT lower(p.title) AS judul, count(*), string_agg(DISTINCT p.outlet, ',') AS outlet FROM posts p JOIN sp USING (post_pk)
WHERE p.platform = 'news' GROUP BY 1 HAVING count(*) > 1 ORDER BY 2 DESC LIMIT 20;
judul  count  outlet
(0 baris)

-- Item di luar rentang sesi (presisi exact/relative)
WITH sp AS (SELECT DISTINCT ri.post_pk FROM run_items ri
  JOIN collection_runs cr ON cr.id = ri.run_id WHERE cr.search_session_id = '16425a75-8172-4514-8afc-05160d96244c'::uuid)
SELECT p.platform, count(*) FROM posts p JOIN sp USING (post_pk), search_sessions s
WHERE s.id = '16425a75-8172-4514-8afc-05160d96244c'::uuid AND p.created_at_precision IN ('exact','relative')
  AND (p.created_at < s.since OR p.created_at > s.until) GROUP BY 1;
platform  count
(0 baris)

-- Near-duplikat MinHash (LSH 32×4, Jaccard ≥ 0,8) atas 1196 post bertanda tangan
pasangan=13 klaster=11 (baris tetap unik; near-dup dihitung sebagai klaster, bukan baris ganda)
```

Sebaran per hari (WIB) dari DB uji yang sama:

```text
 hari       | news | youtube
 2026-11-24 |   47 |   72
 2026-11-25 |   83 |   73
 2026-11-26 |  107 |   77
 2026-11-27 |   93 |   62
 2026-11-28 |   51 |   88
 2026-11-29 |   40 |   70
 2026-11-30 |  131 |  159
 2026-12-01 |   14 |   27
 tanpa tgl  |    0 |    2
```

## Riwayat percobaan (jujur)

1. Percobaan 1 (portal paging dalam + YouTube satu pencarian berfilter tanggal + GNews): 929 item
   (portal 568, ytdlp 257, gnews 104). 27 judul berita identik = pasangan gnews (URL news.google.com,
   belum di-resolve) + portal → GNews dilewati di mode riset.
2. Percobaan 2 (tanpa GNews, YouTube 2 urutan): 826 item (portal 567, ytdlp 259). Daftar hasil YouTube
   berfluktuasi (kadang berhenti di ±260, kadang ±550 per pencarian) → partisi durasi.
3. Percobaan 3 (di atas): 1.196 item. Uji live terpisah collector YouTube pada jam yang sama sempat
   memberi 1.442 video (`go test -tags live -run TestLiveRiset ./internal/collect/youtube/`), jadi
   jumlah YouTube bergantung pada respons YouTube saat itu.

## Catatan & batasan

- Tanggal YouTube dari `approximate_date` berasal dari teks relatif ("2 hari lalu"): presisi `day`
  (tengah malam UTC) atau `relative`. Item `day` dipertahankan bila harinya beririsan dengan rentang,
  karena itu `published_min` YouTube = 2026-11-24 07:00 WIB (00:00 UTC) sedikit sebelum `since` 10:20.
  Query "di luar rentang" di atas hanya memeriksa presisi exact/relative (0 baris).
- Antara memakai tanggal relatif ("x hari lalu") → presisi `relative`/`day`.
- Republika & Sindonews memang sedikit memuat "banjir" dalam 7 hari (hasilnya urut terbaru; halaman 2
  sudah keluar rentang).
- `dup_cluster_id` belum diisi oleh pipeline; near-dup di atas dihitung oleh `riset-bukti`
  (LSH `ingest.BandKeys` + `ingest.Jaccard` ≥ 0,8).
