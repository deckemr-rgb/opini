# Bukti Mode Riset — ≥ 1.000 item berita + YouTube dalam satu sesi 7 hari, tanpa duplikat

Kriteria M1: "Mode Riset 7 hari menghasilkan ≥ 1.000 item berita + YouTube tanpa duplikat (bukti: query SQL)".

**Bukti utama (r2, kode akhir wt/riset2, live 2026-12-01 18:45 WIB, kata kunci `banjir`, rentang 7 hari):**
**1.178 item unik** dalam satu sesi (berita portal 568 + YouTube 610), di antaranya **1.176 item dalam rentang
dengan tanggal terverifikasi** dan 2 video YouTube bertanggal tak terverifikasi (tidak dihitung sebagai item
dalam rentang); **0** luar rentang. Semua kriteria "0 baris" terpenuhi: 0 duplikat `(platform, native_id)`,
0 duplikat URL berita ternormalisasi agresif (www./m./amp., query, `/amp`), 0 judul berita identik sebagai baris
ganda, 0 item di luar rentang (exact/relative ketat; `day` ±1 hari). Near-duplikat MinHash: 8 pasangan /
8 klaster (16 anggota) → 1.170 item bila tiap klaster dihitung satu.

Riwayat: bukti r1 (2026-12-01 10:20 WIB, sebelum perbaikan review M1 r2) memberi 1.196 item; angka itu bukan
lagi bukti utama karena dihasilkan kode yang kedalamannya dipicu Limit (K-07) dan cek rentangnya belum
memeriksa presisi `day` (K-04). Lihat "Riwayat percobaan".

## Apa yang berubah (mode Riset)

| Bagian | Mode Cepat (tidak berubah) | Mode Riset |
|---|---|---|
| Pemicu kedalaman (ADR-013) | — | `collect.Request.Deep` / `jobs.CollectArgs.Deep` = mode Riset DAN query utama DAN collector portal/ytdlp. Bukan besarnya Limit: Cepat dengan target besar tetap dangkal; run varian Riset dangkal |
| Antrean | `collect` | run Deep di `collect_riset` (MaxWorkers 2) agar Cepat tidak tertahan |
| Target kanal (`search.RisetTargets`) | dari form (default news 200, youtube 50) | minimum news 2000, youtube 1500 |
| Portal (`internal/collect/portal`) | maks `DefaultMaxPages` halaman | Deep & ≥ `DeepLimit` → paging dalam halaman 2..N (maks `RisetMaxPages` 60) sampai Limit terpenuhi atau halaman lebih tua dari rentang. Halaman yang mayoritas kartunya LEBIH BARU dari `until` dilewati (rentang lampau, K-1); rentang tak tercapai → galat eksplisit |
| Limiter & breaker portal | `Wait` (FIFO) | paging Riset `WaitLow` (tidak menahan Cepat). 429/403 → limiter ditunda (Retry-After/60 s) + circuit breaker ≥ 5 menit; breaker 429 → `ErrRateLimit`, breaker 403 → `ErrBanned` |
| YouTube (`internal/collect/youtube`) | `ytsearch<N>:<q>` (N ≤ 100) | 4 pencarian `/results?search_query=<q>&sp=<filter>` (3 partisi durasi urut terbaru + 1 relevansi), `youtubetab:approximate_date`, hasil tiap pencarian langsung dikirim, ≤ 100 s per pencarian, semafor global 2 proses. Rentang lampau: operator `after:`/`before:`; tanggal perkiraan berbutir bulan dicatat `unknown` |
| GNews | tetap | dilewati bila collector `portal` tersedia (27 judul ganda gnews+portal di percobaan r1-1) |
| GDELT | tetap | fan-out per hari (gagal dari jaringan ini — ADR-008; tidak memengaruhi hasil) |

## Perintah

```powershell
# DB UJI sekali-pakai (tmpfs, port acak, BUKAN DB utama 5433)
docker run -d --rm --name opini-test-riset2c -e POSTGRES_PASSWORD=test -e POSTGRES_USER=opini -e POSTGRES_DB=opini `
  -p 127.0.0.1:64916:5432 --tmpfs /var/lib/postgresql/data pgvector/pgvector:pg17
go build -p 1 -o bin/opini.exe ./cmd/opini       # di worktree, bukan E:/Superapp/opini/bin
# membuat sesi riset, menjalankan worker antrean collect + collect_riset in-process, menunggu, mencetak bukti SQL
bin/opini.exe riset-bukti --db "postgres://opini:test@127.0.0.1:64916/opini?sslmode=disable" --q banjir --days 7 --wait 25m
bin/opini.exe riset-bukti --db "postgres://opini:test@127.0.0.1:64916/opini?sslmode=disable" --q banjir --since 2026-10-01 --until 2026-10-07 --wait 25m
# cetak ulang bukti sesi yang ada: --sid <uuid>
docker rm -f opini-test-riset2c
```

`riset-bukti` menolak DB utama (K-11): URL diurai `pgx.ParseConfig` (URL maupun DSN), port 5433 atau
host:port sama dengan `OPINI_DB_URL` ditolak. Worker hanya antrean `collect` + `collect_riset`.

Kelas tanggal per item (`rangeClass`): `dalam_rentang` = exact/relative di dalam [since, until] atau `day`
±1 hari; `tanggal_tak_terverifikasi` = created_at kosong / presisi `unknown` (TIDAK dihitung dalam rentang);
`luar_rentang` = selebihnya.

## Output 7 hari (r2, apa adanya; teks SQL dan log WARN gdelt dibuang)

```text
sesi riset 4313c272-dbee-4884-aaa8-fbd41c91c95b dibuat: q="banjir" rentang=2026-11-24 18:45..2026-12-01 18:45 kanal=[news youtube]
     10s status=berjalan item=300
     20s status=berjalan item=432
     30s status=berjalan item=559
     40s status=berjalan item=834
     80s status=berjalan item=1008
    100s status=berjalan item=1168
    140s status=selesai item=1178
durasi sesi: 2m20s

-- Run per collector (status, item)
collector  runs  status   items_found
gdelt      8     gagal    0
portal     1     selesai  568
ytdlp      1     selesai  610

-- Total item unik per platform/collector
platform  collector         items  published_min         published_max
news      portal:antara     122    2026-11-25 00:00 WIB  2026-12-01 18:25 WIB
news      portal:detik      293    2026-11-24 18:59 WIB  2026-12-01 18:40 WIB
news      portal:kompas     140    2026-11-24 19:31 WIB  2026-12-01 18:14 WIB
news      portal:republika  10     2026-11-25 15:00 WIB  2026-11-29 23:00 WIB
news      portal:sindonews  3      2026-11-25 12:04 WIB  2026-11-30 15:16 WIB
news      ∅                 568    2026-11-24 18:59 WIB  2026-12-01 18:40 WIB
youtube   ytdlp             610    2026-11-24 07:00 WIB  2026-12-01 18:36 WIB
∅         ∅                 1178   2026-11-24 07:00 WIB  2026-12-01 18:40 WIB

-- Presisi tanggal per platform
news day 79 | news exact 443 | news relative 46 | youtube day 506 | youtube relative 102 | youtube unknown 2

-- Duplikat (platform, native_id)                                   (0 baris)
-- Duplikat URL berita ternormalisasi agresif — harus 0 baris        (0 baris)
-- Judul identik (berita, lintas outlet) — baris ganda               (0 baris)
-- Item di luar rentang (exact/relative ketat; day ±1 hari)          (0 baris)

-- Item per collector menurut tanggal
platform  collector         dalam_rentang  tanggal_tak_terverifikasi  luar_rentang  total
news      portal:antara     122            0                          0             122
news      portal:detik      293            0                          0             293
news      portal:kompas     140            0                          0             140
news      portal:republika  10             0                          0             10
news      portal:sindonews  3              0                          0             3
youtube   ytdlp             608            2                          0             610
∅         ∅                 1176           2                          0             1178

-- Near-duplikat MinHash (LSH 32×4, Jaccard ≥ 0,8) atas 1178 post bertanda tangan
pasangan=8 klaster=8 anggota_klaster=16
item unik (baris) = 1178; item unik setelah klaster near-dup digabung (1 per klaster) = 1170
item dalam rentang (tanggal terverifikasi) = 1176; tanggal tak terverifikasi (tidak dihitung dalam rentang) = 2; luar rentang = 0

semua kriteria '0 baris' terpenuhi
```

Sebaran per hari (WIB), sesi yang sama:

```text
 hari       | news | youtube
 2026-11-24 |   15 |   63
 2026-11-25 |   80 |   78
 2026-11-26 |  106 |   67
 2026-11-27 |   92 |   71
 2026-11-28 |   51 |   82
 2026-11-29 |   43 |   53
 2026-11-30 |  124 |  110
 2026-12-01 |   57 |   84
 tanpa tgl  |    0 |    2
```

## Rentang lampau: 2026-10-01 .. 2026-10-07 (r2, jujur)

Sesi `4cde1897-f84b-4f67-98b3-fab425a2f043`, durasi 2m0s, 391 item unik, semua kriteria "0 baris" terpenuhi.

| Collector | Hasil | Dalam rentang (terverifikasi) | Tanggal tak terverifikasi |
|---|---|---|---|
| portal (total) | selesai | **70** | 0 |
| — antara | 68 item (presisi `day`, 1–7 Okt) | 68 | 0 |
| — sindonews | 2 item (exact) | 2 | 0 |
| — detik | **0**: paging melewati halaman yang lebih baru dari rentang, lalu galat `http2: timeout awaiting response headers` di halaman 45 sebelum rentang tercapai | 0 | 0 |
| — kompas | **0**: galat eksplisit "rentang tanggal tidak tercapai dalam 60 halaman (semua hasil lebih baru dari 2026-10-07)" | 0 | 0 |
| — republika | 0 (tanpa galat) | 0 | 0 |
| GDELT | 7 run per hari gagal (jaringan ini tidak menjangkau api.gdeltproject.org — ADR-008) | 0 | 0 |
| YouTube (ytdlp) | 321 video dari pencarian `after:2026-09-30 before:2026-10-08` | **0** | **321** |

Sebaran berita per hari: 14 / 11 / 5 / 3 / 15 / 13 / 9 (1–7 Okt). Item YouTube rentang lampau: tanggal
`approximate_date` berasal dari teks relatif YouTube yang untuk video > 4 minggu berbutir bulan ("2 bulan lalu"),
jadi tanggalnya dicatat `unknown`. Video itu dibatasi ke rentang oleh operator kueri server YouTube, tetapi
Opini tidak bisa memverifikasinya; karena itu **tidak dihitung sebagai item dalam rentang** (0 dalam rentang,
321 tak terverifikasi). Ringkasan cetakan `riset-bukti`:

```text
item dalam rentang (tanggal terverifikasi) = 70; tanggal tak terverifikasi (tidak dihitung dalam rentang) = 321; luar rentang = 0
```

## Riwayat percobaan (jujur)

1. r1 percobaan 1 (portal paging dalam + YouTube satu pencarian berfilter tanggal + GNews): 929 item
   (portal 568, ytdlp 257, gnews 104). 27 judul berita identik = pasangan gnews (URL news.google.com,
   belum di-resolve) + portal → GNews dilewati di mode riset (ADR-013).
2. r1 percobaan 2 (tanpa GNews, YouTube 2 urutan): 826 item (portal 567, ytdlp 259). Daftar hasil YouTube
   berfluktuasi (kadang berhenti di ±260, kadang ±550 per pencarian) → partisi durasi.
3. r1 percobaan 3 (2026-12-01 10:20 WIB, sesi `16425a75-…`): 1.196 item (portal 566, ytdlp 630) — bukti
   utama r1. Diganti oleh bukti r2 di atas (kedalaman per mode, cek `day` ±1 hari, kelas tanggal terpisah).
4. r2 (kode sebelum perbaikan reviewer terakhir, 13.35): 7 hari 1.184 item; Oktober 324 item (portal 70,
   YouTube 254 — 184 tanpa tanggal, 70 bertanggal perkiraan kasar). Ringkasan saat itu belum memisahkan
   tanggal tak terverifikasi dari item dalam rentang.

## Catatan & batasan

- Tanggal YouTube dari `approximate_date` berasal dari teks relatif ("2 hari lalu"): presisi `day`
  (tengah malam UTC) atau `relative`. Item `day` dipertahankan bila harinya beririsan dengan rentang,
  karena itu `published_min` YouTube = 2026-11-24 07:00 WIB (00:00 UTC) sedikit sebelum `since` 18:45;
  cek rentang memberi toleransi ±1 hari untuk presisi `day`.
- Rentang lampau: portal hanya mencapai rentang bila jumlah halaman hasil terbaru sebelum rentang < 60
  (antara, sindonews). Detik/Kompas untuk kata kunci populer seperti `banjir` butuh lebih dari 60 halaman
  untuk mundur dua bulan, sehingga hasil Oktober didominasi antara.
- Antara memakai tanggal relatif ("x hari lalu") → presisi `relative`/`day`.
- `dup_cluster_id` belum diisi oleh pipeline; near-dup di atas dihitung oleh `riset-bukti`
  (LSH `ingest.BandKeys` + `ingest.Jaccard` ≥ 0,8).
