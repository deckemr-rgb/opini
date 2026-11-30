# Review adversarial M0a+M1 putaran 1 — temuan terkonfirmasi

### R1 [keamanan / blocker → major (bukan blocker). Kebocoran tambahannya terbatas: peneliti adalah anggota tim internal di aplikasi lokal, dan mereka memang boleh melihat source_url. Untuk X/TikTok, source_url biasanya sudah memuat handle, jadi yang benar-benar baru terbuka hanya display_name hasil dekripsi. Tetap wajib diperbaiki karena melanggar aturan eksplisit di spesifikasi dan tidak tercatat di audit.]
- file: internal/search/cards.go baris 31-32 (dipakai di 206-215 SourceName dan 230-234 LinkURL; routes.go viewer() juga memuat kunci instans untuk peran ini)
- masalah: Identitas asli penulis didekripsi dan ditampilkan untuk peran 'peneliti', bukan hanya admin. Kode memakai `func (v Viewer) canSeeIdentity() bool { return v.Role == "admin" || v.Role == "peneliti" }`, sehingga peneliti melihat display_name/handle hasil dekripsi authors_private dan source_url di kartu, rail 'Baru masuk', Explorer, /api/posts, dan stream SSE.
- bukti: docs/PROMPT.md:74 menyatakan "Identitas asli dienkripsi dan hanya bisa dilihat admin." Langkah reproduksi: (1) `opini user add --role peneliti`; (2) login sebagai pengguna itu; (3) buka /pencarian/{id} untuk sesi X/TikTok. Kartu menampilkan nama asli dari `v.Keys.Open(r.NameEnc / r.HandleEnc)` (cards.go:206-213), bukan 'Akun #<hash>'. Hal yang sama terjadi di /explorer tanpa sid, karena SourceName tetap mendekripsi lintas scope.
- perbaikan: Ubah canSeeIdentity menjadi `v.Role == "admin"` saja, dan di routes.go viewer() muat Keys hanya untuk admin. Tambahkan test integrasi yang memastikan peneliti dan coder tidak pernah menerima nama hasil dekripsi atau source_url (di HTML halaman, event SSE, dan JSON /api/posts). Jika peneliti memang perlu akses, catat sebagai ADR yang disetujui pengguna dan perbarui PROMPT §2.6.
- verifikasi skeptis: Temuan ini benar untuk nama penulis. Di internal/search/cards.go:32, `canSeeIdentity()` bernilai true untuk admin dan juga peneliti. routes.go:190-191 memuat `Keys` untuk peran itu, lalu SourceName (cards.go:206-213) mendekripsi NameEnc/HandleEnc, yang di-JOIN dari `authors_private` pada cards.go:73. Ini melanggar docs/PROMPT.md:74 ("Identitas asli ... hanya bisa dilihat admin") dan KONSEP-GO.md:335 (`authors_private` hanya untuk admin). Saya juga tidak menemukan pencatatan ke audit_log untuk dekripsi ini, padahal KONSEP-GO.md:339 mensyaratkan setiap akses ke authors_private tercatat.

Ada dua bagian temuan yang keliru. Pertama, `source_url` untuk peneliti memang diizinkan. KONSEP-GO.md:336 menulis "peneliti: semua analisis dan source_url", dan PROMPT.md:647 hanya melarang coder. Jadi LinkURL (cards.go:230-234) sudah benar, dan usulan menyembunyikan source_url dari peneliti salah. Perbaikan yang tepat ada dua: pisahkan predikat menjadi canSeeSourceURL (admin dan peneliti) dan canSeeAuthorIdentity (admin saja), lalu muat Keys di viewer() hanya untuk admin. Kedua, test untuk peneliti tidak boleh memeriksa ketiadaan source_url.

### R2 [keamanan / major → medium]
- file: internal/jobs/collect.go baris 32, 144-145, 236-241, 248-254
- masalah: Job collect tidak idempoten terhadap status run dan bisa berulang tanpa batas. (a) Timeout job 8 menit membuat ctx kedaluwarsa, lalu kode mencapai `if ctx.Err() != nil { return river.JobSnooze(0) }`. Snooze di River menaikkan max_attempts, jadi run yang selalu lewat 8 menit (yt-dlp atau portal yang lambat) diulang dari nol terus-menerus. (b) Work() memuat r.Status (baris 61) tetapi tidak pernah memeriksanya, lalu baris 144 langsung `UPDATE ... SET status='berjalan'`. Akibatnya, setelah sweepLoop (client.go:304) menandai run 'gagal/macet' dan sesi sudah 'selesai', job yang masih di-snooze menghidupkan kembali run itu menjadi 'berjalan' dan mengoleksi ulang, sehingga status di UI tidak konsisten dan beban ke sumber yang membatasi laju (GDELT dan sejenisnya) bertambah. (c) Pada ingestErr (baris 241), error dikembalikan tanpa failRun. Setelah attempt habis, run tetap 'berjalan' sampai sweep 30 menit, dan selama itu sesi tidak pernah mengirim 'done'.
- bukti: Reproduksi: buat collector fixture yang tidur lebih dari 8 menit atau abaikan ctx sampai deadline, lalu enqueue CollectArgs. Hasilnya: `res.err` berisi DeadlineExceeded dan ctx.Err() != nil, sehingga JobSnooze(0) dijalankan. river_job.attempt dan max_attempts terus naik bersama, dan setiap eksekusi menjalankan ulang `UPDATE collection_runs SET status='berjalan'` meskipun sweep sudah menulis status 'gagal'.
- perbaikan: Di awal Work: jika r.Status termasuk ('selesai','gagal'), kembalikan river.JobCancel. Bedakan pembatalan karena shutdown (snooze boleh) dari timeout job (errors.Is(ctx.Err(), context.DeadlineExceeded) → selesaikan sebagian bila found>0, atau failRun memakai context.WithoutCancel). Pada ingestErr di attempt terakhir (job.Attempt >= job.MaxAttempts), panggil failRun agar sesi tertutup.
- verifikasi skeptis: Saya mencoba membantah temuan ini, tetapi intinya benar setelah kode diperiksa (internal/jobs/collect.go, internal/jobs/client.go, River v0.51.2 dari go.mod).

(a) Benar. Timeout() mengembalikan 8 menit. Saat deadline lewat, collector berhenti dengan galat. Baris 249 lolos karena res.err adalah DeadlineExceeded, bukan Canceled, dan ctx.Err() != nil. Baris 251-253 lalu langsung mengembalikan JobSnooze(0) tanpa memeriksa apakah penyebabnya shutdown atau timeout. Ada satu detail mekanisme yang keliru dalam temuan. Menurut CHANGELOG v0.51.2 baris 669, snooze di River sekarang MENURUNKAN `attempt` dan tidak lagi menaikkan `max_attempts`. Akibatnya tetap sama: snooze tidak menghabiskan jatah attempt, jadi run yang selalu lewat 8 menit diulang dari nol tanpa batas. Satu pengecualian: bila batch masih berisi saat deadline, flush di baris 234 gagal karena ctx sudah kedaluwarsa. Galat itu lalu dikembalikan di baris 241 dan dihitung sebagai attempt biasa, jadi jalur tanpa batas hanya terjadi saat batch kosong. Namun kasus ini lazim, karena timer mem-flush setiap 1,5 detik.

(b) Benar. r.Status dimuat (baris 61) tetapi tidak pernah dipakai. Baris 144 tanpa syarat menulis status='berjalan'. Setelah sweepLoop (client.go sekitar baris 293-330) menulis 'gagal/macet', eksekusi berikutnya dari job yang di-snooze menghidupkan lagi run itu dan mengoleksi ulang. Karena started_at memakai COALESCE dan tetap lama, sweep akan menandainya 'gagal' lagi dalam sekitar 1 menit. Status sesi tidak berubah, karena FinishSessionIfDone hanya memperbarui sesi yang masih 'berjalan'. Jadi dampaknya: status run berkedip di UI dan siklus koleksi ke sumber berlanjut terus.

(c) Benar. Baris 240-241 mengembalikan galat ingest tanpa failRun, juga pada attempt terakhir. Run tetap 'berjalan' dan sesi tidak mengirim 'done' sampai sweep 30 menit. Dampak ini terbatas karena sweep berfungsi sebagai jaring pengaman.

Alasan severity diturunkan: masalah paling berat, yaitu loop tanpa batas, hanya muncul bila satu collector rutin melewati 8 menit. Itu jarang terjadi dengan limit default 100 item. Bagian (c) sudah dibatasi oleh sweep.

### R3 [keamanan / major → minor (laten; naik menjadi major begitu collector platform sosial atau worker JSONL diaktifkan)]
- file: internal/ingest/upsert.go baris 79-83 (stripHandle), 105-123 (PublicURL), 268-275
- masalah: Ada beberapa jalur yang membuat handle tersimpan plaintext di posts.url_public dan source_url, padahal url_public ditampilkan ke coder dan masuk ekspor CSV. (1) Jika url.Parse gagal atau `u.Host == ""`, stripHandle mengembalikan `raw` apa adanya, termasuk segmen @handle. (2) Query hanya dibuang jika memuat string handle, sehingga identitas numerik seperti facebook.com/profile.php?id=1000123 atau share-param TikTok/IG yang memuat id pengguna tetap tersimpan. (3) Segmen path hanya dibuang jika sama persis dengan handle, jadi slug profil Facebook atau Kaskus yang berbeda dari Author.Handle tetap ada.
- bukti: Contoh: RawItem{Platform:"tiktok", URL:"tiktok.com/@budi/video/123" (tanpa skema), Author.Handle:"budi"}. Canonicalize/url.Parse menghasilkan Host kosong, sehingga stripHandle mengembalikan string asli dan url_public = "tiktok.com/@budi/video/123". Nilai ini terekspor di kolom url_public (export.go) dan dirender untuk coder (cards.go:234). Ini bertentangan dengan PROMPT.md:75 "url_public tanpa handle untuk coder dan ekspor".
- perbaikan: Gagal-tertutup (fail-closed): jika URL tidak bisa di-parse atau tanpa host, simpan url_public kosong (kartu menjadi Unavailable) alih-alih nilai mentah. Untuk platform sosial, buang seluruh query secara default (pakai allowlist parameter, misalnya v= untuk YouTube). Untuk facebook, bangun URL publik dari native_id seperti untuk X. Tambahkan test tabel per platform.
- verifikasi skeptis: Celah di kodenya memang ada, tetapi saat ini belum bisa dipicu. Tiga klaim temuan cocok dengan kode di E:\Superapp\opini\internal\ingest\upsert.go:
(1) stripHandle (baris 80-82) mengembalikan `raw` apa adanya bila url.Parse gagal atau Host kosong. Canonicalize (links.go:67-71) juga mengembalikan raw tanpa menambah skema. Jadi "tiktok.com/@budi/video/123" lolos utuh ke url_public dan source_url.
(2) Query hanya dibuang bila memuat string handle (baris 98), sehingga profile.php?id=... tetap tersimpan.
(3) Segmen path hanya dibuang bila diawali '@' atau sama persis dengan handle.
Desain ini gagal-terbuka (fail-open), bertentangan dengan docs/PROMPT.md:75 dan KONSEP-GO.md:400.

Namun dampaknya saat ini nol:
- Semua collector yang ada hanya menghasilkan Platform News (fixture, gdelt, gnews, portal) atau YouTube (ytdlp). Keduanya diambil oleh case khusus di PublicURL (baris 108-118) dan tidak pernah lewat stripHandle.
- Untuk News, sourceURL juga tidak diubah (baris 268).
- Tidak ada collector atau worker untuk tiktok, instagram, facebook, kaskus, threads, atau telegram.
- collect.ReadJSONL belum dipakai di jalur produksi. Satu-satunya pemanggil ingest.Upsert ada di jobs/collect.go:307, dengan collector dari registry tadi.

Jadi belum ada jalur nyata yang membocorkan handle ke url_public atau CSV ekspor. Ini cacat laten yang akan menjadi kebocoran privasi begitu collector sosial ditambahkan. Perbaikan fail-closed yang diusulkan tetap layak dikerjakan sebelum itu. Severity major berlebihan untuk kondisi sekarang.

### R4 [keamanan / minor]
- file: internal/search/routes.go baris 141-148 (loadSession), 61-69 (pendaftaran rute)
- masalah: Tidak ada pemeriksaan kepemilikan atau otorisasi sesi pencarian. search_sessions.created_by disimpan (service.go:350) tetapi tidak pernah dicek. Pengguna login mana pun, termasuk coder, bisa membuka /pencarian/{id}, men-stream /api/search/{id}/stream, dan mengunduh export.csv sesi milik pengguna lain bila mengetahui UUID-nya. Tidak ada pula RequireRole untuk membuat atau mengekspor sesi.
- bukti: loadSession hanya menjalankan `SELECT ... FROM search_sessions WHERE id = $1` tanpa filter created_by atau peran. Reproduksi: pengguna A membuat sesi; pengguna B (peran apa pun) melakukan GET /api/search/<sid A>/export.csv dan mendapat 200 beserta CSV. Risikonya terbatas karena UUID v4 sulit ditebak dan /explorer tanpa sid memang menampilkan semua post lintas sesi. Spesifikasi juga tidak menyatakan sesi bersifat privat, sehingga ini lebih ke keputusan desain yang belum dicatat.
- perbaikan: Putuskan dan catat di ADR apakah sesi bersifat milik tim atau per pengguna. Jika per pengguna, tambahkan `AND (created_by = $2 OR $3 = 'admin')` di loadSession dan teruskan pengguna dari context. Pertimbangkan RequireRole untuk ekspor.
- verifikasi skeptis: minor, tidak diverifikasi

### R5 [keamanan / minor]
- file: internal/search/stats.go baris 241
- masalah: View analisis (KPI 'sumber unik') memakai posts.author_pk langsung (`'a:' || p.author_pk::text`), bukan author_hash dari survey_authors per scope.
- bukti: PROMPT.md:771 / ADR-001: "Semua view analisis, coder, dan ekspor memakai author_hash dari tabel ini dan tidak pernah memakai author_pk." Nilai yang terekspos hanya hitungan, jadi tidak ada kebocoran langsung. Namun jika kunci scope dimusnahkan (DestroyScope menghapus survey_authors), statistik tetap bisa menghubungkan penulis lintas scope lewat author_pk, sehingga crypto-shredding tidak lagi memutus keterkaitan itu.
- perbaikan: Join ke survey_authors sa ON sa.scope_id = 'session:'||sid AND sa.author_pk = p.author_pk, lalu hitung DISTINCT sa.author_hash.
- verifikasi skeptis: minor, tidak diverifikasi

### R6 [kepatuhan / major → major (tetap; bukan critical karena tidak ada kehilangan data atau masalah keamanan)]
- file: web/static/js/live.js baris 167-182 (pangkas) + internal/search/cards.go:130-136 (TopCards) + internal/search/sse.go:118-134,237-251
- masalah: Saat live, kartu terbaik dan terbaru dibuang dari carousel. Snapshot `snapshot-<kanal>` diurutkan collectorRank lalu `created_at DESC` (terbaik/terbaru di DEPAN track). Kartu inkremen `items-<kanal>` ditambahkan `beforeend` (di BELAKANG). Lalu pangkas() membuang `firstElementChild`, yaitu kartu teratas, bukan yang tertua. Pill "+N baru" ikut menghitung kartu yang dibuang itu sebagai kartu 'baru'.
- bukti: Screenshot docs/screenshots/m1-hasil-1536-light.png: sesi sudah 'Selesai' tetapi pill '+19 baru' tampil, dan track berisi kartu 24→21 Nov, sementara rail 'Baru masuk' menampilkan judul lain yang tidak ada di track. docs/E2E.md #15: post XSS 'tidak di DOM (bukan 24 teratas)'. Reproduksi: snapshot 24 kartu, lalu 1 item baru tiba; kartu peringkat-1 hilang dan item baru muncul di ujung kanan.
- perbaikan: Samakan arah urutannya. Pilihan pertama: kirim inkremen dengan `hx-swap="afterbegin"` lalu pangkas `lastElementChild`. Pilihan kedua: balik urutan snapshot agar terlama di depan. Pill '+N baru' hanya menghitung kartu baru yang tidak ditampilkan dan dibuat sebagai tautan ke Explorer terfilter (§5.4B.4).
- verifikasi skeptis: Temuan ini benar, dan saya tidak menemukan bantahan setelah memeriksa kodenya.

1. **Urutan snapshot.** `internal/search/cards.go` (TopCards) mengurutkan dengan `ORDER BY collectorRank, p.created_at DESC NULLS LAST, p.post_pk DESC LIMIT 24`. Hasilnya dipasang lewat `internal/web/views/hasil.templ:193` dengan `sse-swap="snapshot-<kanal>"`, `hx-target="#track-<kanal>"` dan `hx-swap="innerHTML"`. Jadi kartu peringkat terbaik berada di depan track.
2. **Arah inkremen.** Track di `hasil.templ:337` memakai `sse-swap="items-<kanal>"` dengan `hx-swap="beforeend"`, sehingga kartu baru masuk di belakang. Di `sse.go` (sekitar baris 237-251), kalau satu batch lebih dari MaxTrack, yang disimpan adalah ekor slice (`comps[len(comps)-MaxTrack:]`).
3. **Pemangkasan.** `web/static/js/live.js:171` menjalankan `while (track.children.length > MAKS_KARTU) track.removeChild(track.firstElementChild)`. Yang dibuang adalah kartu di depan, yaitu kartu peringkat-1 dari snapshot, bukan kartu tertua. Komentar "yang tertua dibuang" tidak sesuai dengan arah urutan snapshot.
4. **Pill "+N baru".** Variabel `buang` dijumlahkan ke pill, jadi kartu peringkat atas yang dibuang ikut terhitung sebagai "baru". Ini cocok dengan pill "+19 baru" di screenshot pada sesi yang sudah Selesai.

Contoh: snapshot berisi 24 kartu, lalu 1 item tiba. Kartu peringkat-1 (portal bergambar) hilang, item baru muncul di ujung kanan, dan pill menampilkan +1.

Soal severity, "major" masih wajar. Bug ini tidak merusak data dan tidak menyangkut keamanan. Tetapi ia membuang kartu terbaik dari tampilan utama setiap kali live berjalan, dan pill-nya menyesatkan. Tidak ada test yang menangkapnya: E2E #15 malah menganggap "bukan 24 teratas" sebagai hal normal. Perbaikan yang diusulkan reviewer masuk akal.

Saya hanya membaca kode untuk temuan ini. `uv cache prune` tidak saya jalankan karena di luar langkah ini.

### R7 [kepatuhan / major → minor]
- file: internal/search/service.go baris 44-48 + internal/search/cards.go:126-127 + internal/web/views/hasil.templ:178
- masalah: Prioritas sumber berita dibalik menjadi portal > GDELT > Google News. §5.4C menetapkan urutan wajib GDELT > Google News RSS > portal. Daftar portal juga berbeda dari spesifikasi: detik, kompas, antara, republika, sindonews, bukan detik, kompas, cnnindonesia, tempo, liputan6, tribun. Tidak ada ADR untuk keduanya di docs/DECISIONS.md, yang hanya memuat ADR-001..007.
- bukti: `ChannelCollectors[collect.News] = {"portal","gdelt","gnews"}`; `collectorRank` 'portal > gdelt > gnews'; subjudul UI 'prioritas portal › GDELT › Google News'. Alasannya hanya tertulis di pesan chat (GDELT kena rate-limit, link Google News tidak bisa di-resolve).
- perbaikan: Tulis ADR-008: konteksnya GDELT 429/kosong dari IP ini dan redirect Google News tidak ter-resolve; keputusannya urutan portal-dulu plus daftar portal; konsekuensinya bagi target kartu pertama < 5 dtk. Catat juga verifikasi format/batas per Des 2026 di VERSIONS.md (§5.4C).
- verifikasi skeptis: Penyimpangannya memang ada. PROMPT.md:446-450 (§5.4C) menetapkan urutan 1 GDELT, 2 Google News RSS, 3 portal (detik, kompas, cnnindonesia, tempo, liputan6, tribun). Kode membalik urutan itu: internal/search/service.go:47 berisi {"portal","gdelt","gnews"}, internal/search/cards.go:126-127 memakai collectorRank portal=0, gdelt=1, gnews=2, dan subjudul UI di hasil.templ:178 berbunyi 'prioritas portal › GDELT › Google News'. Portal yang dipakai juga lain: detik, kompas, antara, republika, sindonews. PROMPT.md:108 mewajibkan ADR di docs/DECISIONS.md untuk setiap penyimpangan dari prompt, tetapi DECISIONS.md baru memuat ADR-001 sampai ADR-007 dan tidak ada ADR soal sumber berita. Jadi celah prosesnya nyata.

Namun dua bagian klaim temuan berlebihan.
(1) Alasannya bukan 'hanya di chat'. Alasan itu tercatat di repo. docs/sources.md:13-23 dan :99 mencatat GDELT 11-33 dtk, 0 item atau 429, serta sourcecountry:IDN yang ditolak. docs/tasks/w2-kontrak.md:8 mencatat link gnews yang tidak ter-resolve dan urutan tampilan portal > gdelt > gnews. docs/sources-portal.md:40-50 mencatat pengujian live tiap portal di spesifikasi beserta alasan konkret mengapa dilewati: cnnindonesia dirender JS, tempo 403 Cloudflare, liputan6 dialihkan ke beranda, tribun memakai Google CSE.
(2) Tidak ada dampak fungsional. Keputusan ini justru menjaga target kartu pertama < 5 dtk dan tautan ke artikel asli. Ketiga collector tetap berjalan, dan yang diubah hanya urutan tampilan.

Yang kurang hanya entri ADR formal (dan catatan verifikasi sumber di VERSIONS.md). Ini masalah dokumentasi atau kepatuhan proses, bukan bug major.

### R8 [kepatuhan / major → minor]
- file: internal/search/service.go baris 255-259 (planRuns, Telegram → failCode belum_tersedia)
- masalah: Collector Telegram (gotd, kanal publik terkurasi, `opini account add --platform telegram`) adalah lingkup wajib M1 (§6 M1 Collector), tetapi diimplementasikan sebagai run yang langsung gagal. Tidak ada ADR yang menunda kanal ini.
- bukti: Setiap run Telegram dibuat dengan `failCode: "belum_tersedia", failMsg: jobs.MsgTelegram`. docs/E2E.md #13 `telegram:gagal(0)[belum_tersedia]`. Screenshot m1-hasil menampilkan notifikasi 'Kanal Telegram gagal'. DECISIONS.md tidak menyebut Telegram.
- perbaikan: Implementasikan collector gotd, atau tulis ADR penundaan dengan alasan, konsekuensi, dan milestone target. Selain itu tampilkan status 'belum tersedia' (abu, ⏸), bukan '⚠ gagal'.
- verifikasi skeptis: The finding holds, but calling it major overstates it.

What checks out:
- internal/search/service.go:262-265 creates every Telegram run with failCode "belum_tersedia" and failMsg jobs.MsgTelegram.
- internal/collect has only news, portal, youtube and fixture. There is no telegram/gotd collector.
- docs/DECISIONS.md does not mention Telegram or any deferral.
- PROMPT.md §M1 (line 634) and KONSEP-GO.md list Telegram (gotd) as M1 scope.
- E2E.md #13 records telegram:gagal(0)[belum_tersedia].
- service_test.go:352 asserts the status "gagal".

Why the severity is lower:
- The deferral was planned, not an oversight. docs/tasks/w2-backend.md:36-37 and w2-kontrak.md:14 tell the agent to mark Telegram as gagal/belum_tersedia. The user-facing message in internal/jobs/collect.go:24 says "M1 lanjutan" and gives the account-add command.
- PROGRESS.md does not declare M1 finished.
- A Telegram session needs an OTP typed by the user (`opini account add`), so the collector could not be run end to end unattended anyway.

The real gaps are smaller than a scope violation:
1. The deferral is not recorded in DECISIONS.md as an ADR.
2. The UI shows the run as "gagal" (failed) rather than "belum tersedia" (not yet available), which looks like an error to the user.

The missing collector itself is tracked M1 work still in progress, not a regression.

### R9 [kepatuhan / major → minor]
- file: web/static/js/charts.js baris 169 (builder `kata`) + web/static/vendor/echarts-wordcloud-2.1.0.min.js
- masalah: §5.4B.3 meminta chart 'Kata/frasa teratas' berupa bar n-gram + word cloud, dan §5.6 mewajibkan uji echarts-wordcloud dengan ECharts v6 di M1, atau ganti dengan treemap DAN tulis ADR. Implementasinya hanya bar. Word cloud tidak dimuat (tidak ada di layout.templ head) dan tidak ada ADR.
- bukti: `kata: function (s) { ... option: barH(r, 'Frekuensi') ... }`. grep 'wordCloud|treemap' di js/templ tidak menemukan apa pun. Vendor echarts-wordcloud sudah di-pin di VERSIONS.md:50 tetapi tidak pernah dirujuk.
- perbaikan: Muat echarts-wordcloud setelah echarts-6.1.0 dan tambahkan seri wordCloud dengan formatter encodeHTML. Kalau tidak kompatibel dengan v6, pakai treemap lalu tulis ADR.
- verifikasi skeptis: Temuan ini tidak bisa dibantah. Di web/static/js/charts.js:155, builder `kata` hanya membuat barH(r,'Frekuensi') dan tabel. Pencarian 'wordcloud|treemap' di luar file *.min.js hanya cocok dengan docs/PROMPT.md:413 dan 522 (spesifikasinya) serta VERSIONS.md:50 (pin vendor). Tidak ada kecocokan di JS atau templ. internal/web/views/layout.templ:26 hanya memuat echarts-6.1.0.min.js; echarts-wordcloud tidak dimuat. Folder docs/ tidak punya direktori ADR. docs/DECISIONS.md juga tidak menyebut wordcloud, treemap, atau echarts, jadi uji kompatibilitas v6 dan ADR pengganti yang diwajibkan §5.6 tidak ada. Meski begitu, severity major terlalu tinggi. Chart 'Kata/frasa teratas' tetap berfungsi, dengan bar n-gram dan tabel alternatif yang aksesibel. Yang tidak ada hanya pelengkap visual (word cloud) dan dokumentasi keputusannya. Tidak ada dampak ke keamanan, data, atau alur utama, jadi ini penyimpangan spesifikasi yang kosmetik atau berupa celah dokumentasi.

### R10 [kepatuhan / major → minor]
- file: internal/web/views/pages.templ baris 95-100 (fieldset 'Saran varian')
- masalah: Chip saran varian (sinonim/slang/hashtag, bisa dicentang, sumber LLM lokal dengan cadangan kamus) di §5.4A tidak diimplementasikan, termasuk cadangan kamusnya, padahal cadangan itu tidak bergantung pada Ollama. Tidak ada ADR.
- bukti: Isi #variant-chips hanya `<span class="hint">Saran sinonim, slang, dan hashtag muncul di sini setelah tersedia.</span>`. Tidak ada endpoint saran dan tidak ada kamus varian. ParseCreateForm memang menerima `variants`, tetapi UI tidak pernah mengirimnya.
- perbaikan: Tambah endpoint saran (misalnya GET /api/search/variants?q=) dengan kamus slang/sinonim lokal sebagai cadangan, yang dirender sebagai checkbox chip `name=variants`. LLM via Ollama bisa menyusul di M3/M5 dengan ADR.
- verifikasi skeptis: Temuan ini benar. Di E:\Superapp\opini\internal\web\views\pages.templ baris 95-100, #variant-chips hanya berisi span hint statis. Tidak ada endpoint saran varian (grep internal/web hanya menemukan /api/search, /stream, /links, /list, /timeline, /promote, /export.csv), tidak ada JS di web/static/js yang menyebut variant, dan tidak ada input name=variants di form. Akibatnya jalur varian di backend (service.go:113 ParseCreateForm, MaxVariants, fan-out runSpec per varian, kolom search_sessions.variants dan run_items.matched_variant) tidak bisa dijangkau dari UI. Yang bisa mengirim varian hanya klien JSON/form manual. Spesifikasi PROMPT.md:398 (§5.4A) meminta chip yang bisa dicentang dengan cadangan kamus, dan M1 (PROMPT.md:636) memasukkan Halaman Pencarian §5.4 ke cakupan. Pengecualian state kosong di M1 hanya disebut untuk entitas dan klaster, bukan varian. Tidak ada ADR untuk penundaan ini. Meski begitu, severity 'major' berlebihan, dengan tiga alasan. (1) Rencana tugas docs/tasks/ui.md:68 sengaja menetapkan 'chip saran varian (kosong)', jadi ini penundaan yang direncanakan dan sudah diberi label hint di UI, bukan bug. (2) Sumber utamanya, LLM, memang milik M5 (PROMPT.md:714), dan fitur ini tidak tercantum di kriteria terima M1 (PROMPT.md:638-647). (3) Kamus yang ada (data/slang_id.tsv) memetakan slang ke bentuk baku untuk normalisasi. Kamus itu bisa dipakai sebagian untuk saran (pemetaan balik baku ke slang), tetapi tidak mencakup sinonim maupun hashtag, jadi klaim bahwa cadangan kamus 'tidak bergantung pada Ollama dan tinggal dipakai' agak dilebih-lebihkan. Dampaknya: recall pencarian lebih rendah karena varian tidak bisa dipilih lewat UI. Pencarian inti tetap berjalan.

### R11 [kepatuhan / major → minor]
- file: internal/e2e/metrics.go baris 18
- masalah: Ambang time-to-first-card di E2E dilonggarkan menjadi 10 detik, sementara kriteria terima M1 dan §5.4C menetapkan target < 5 detik. Pengukurannya juga hanya di mode fixture dengan jeda buatan. Belum ada angka TTFC mode `--live` untuk 'banjir Jakarta' seperti yang diminta kriteria M1.
- bukti: `MaxTTFC = 10 * time.Second // target waktu-ke-kartu-pertama (mode fixture)`. docs/E2E.md #5 'LULUS | 1591 ms | ≤ 10s'. Belum ada baris hasil `opini e2e --live`.
- perbaikan: Set MaxTTFC = 5s. Jalankan `opini e2e --live` dengan kueri 'banjir Jakarta', lalu tempel angkanya di PROGRESS/E2E.md.
- verifikasi skeptis: Saya tidak bisa membantah intinya. Temuan ini nyata, hanya bobotnya yang berlebihan. (1) `internal/e2e/metrics.go:18` memang berisi `MaxTTFC = 10 * time.Second`. PROMPT.md:446 dan :639 menetapkan target < 5 detik, jadi ambang uji lebih longgar dari spesifikasi. Dalam mode `--live` lebih parah lagi: `internal/e2e/browser.go:383-386` memakai `limit = 60 * time.Second`. (2) Di docs/E2E.md hanya ada hasil mode fixture (2026-12-01 02:26, 1638 ms, '≤ 10s'). Belum ada hasil `opini e2e --live` untuk 'banjir Jakarta', padahal PROMPT.md:639 meminta angkanya ditempel. Ada dua hal yang meringankan. Angka fixture yang terukur (1,6 detik) sudah lolos target 5 detik, jadi menurunkan MaxTTFC ke 5 detik tidak mengubah hasil saat ini. Masalahnya terletak pada gerbang uji yang longgar dan bukti live yang belum ada, bukan pada performa yang terbukti buruk. Hasil live juga terhambat masalah sumber eksternal (GDELT terkena rate-limit, lihat docs/sources.md:22-23). Karena itu yang kurang adalah bukti untuk kriteria penerimaan, bukan cacat fungsional. Perbaikan yang disarankan tetap berlaku, ditambah satu: ambang live 60 detik juga harus diselaraskan ke 5 detik, atau setidaknya dilaporkan terhadap target 5 detik.

### R12 [kepatuhan / major → medium. CLS adalah kegagalan nyata pada kriteria M1 yang masih berstatus WIP. Butir coder adalah false positive di uji (nama muncul dari judul video publik, bukan dari nama penulis). Tidak ada kebocoran identitas.]
- file: docs/E2E.md baris #9 CLS (GAGAL 0,3022) + #21 coder (GAGAL)
- masalah: Dua kriteria terima M1 belum terpenuhi. (1) Ukuran §3.9 'CLS < 0,05 selama 60 detik streaming' gagal dengan nilai 0,30. (2) Uji coder gagal. Untuk (2), perlu diputuskan apakah nama outlet berita ('Liputan6') termasuk identitas. Kalau tidak, aturan uji salah dan harus diperbaiki, bukan dibiarkan merah. Status keduanya belum tercatat di PROGRESS §4/§5.
- bukti: E2E.md: '9 | CLS (streaming) | GAGAL | 0.3022 | < 0,05 | ... 12 entri' dan '21 | coder ... | GAGAL | ... card-30 memuat nama asli "Liputan6"'. Penyebab CLS yang mungkin: pangkas() menghapus kartu dari depan track sehingga semua kartu bergeser (lihat temuan #1), dan donut/KPI berubah lebar.
- perbaikan: Perbaiki arah pangkas, reservasi ukuran KPI/strip, lalu ukur ulang. Untuk uji coder, kecualikan outlet berita (`posts.outlet`, bukan `authors_private`) atau jelaskan lewat ADR. Catat sisa kegagalan di 'Utang teknis'.
- verifikasi skeptis: Saya tidak bisa membantah temuan ini. Hanya bobotnya yang perlu diturunkan.

(1) CLS memang gagal. E2E.md baris 52 mencatat 0.3022 terhadap batas < 0,05 (total semua shift 0.7716). Itu pun dari putaran cepat stream 20 s, bukan 60 s seperti di §3.9, jadi angka resmi untuk kriteria ini belum pernah diukur. Penyebab yang dituduhkan masuk akal. live.js:171 `pangkas()` menghapus `track.firstElementChild` ketika jumlah kartu di track lebih dari 24, sehingga kartu-kartu di depannya bergeser.

(2) Uji coder masih gagal dengan kode sekarang. browser.go:759-773 sudah berusaha mengecualikan nama outlet berita, tetapi daftar pengecualiannya hanya diambil dari fixture platform `news`. Kata "Liputan6" ternyata hanya muncul di testdata/youtube/ytsearch20_banjir_jakarta.json, sebagai channel atau uploader, dan juga di judul video "Banjir Rob Tak Kunjung Surut | Liputan6". Akibatnya "Liputan6" tetap masuk daftar nama asli, dan kartu tetap ditandai gagal.

Ini bukan kebocoran identitas. Di cards.go:199-216, coder untuk platform non-berita selalu mendapat pseudonim "Akun #…". Kata "Liputan6" di card-30 hampir pasti berasal dari judul publik video. Jadi uji inilah yang salah: ia mencocokkan nama di seluruh teks kartu, termasuk judul. Sesuai arahan temuan, aturan ujinya yang perlu diperbaiki, misalnya hanya memeriksa elemen `.author-name`, atau mengecualikan kanal lembaga media.

(3) PROGRESS.md terakhir diubah 01:59, sebelum E2E 02:26. §4/§5 belum memuat kedua kegagalan ini.

Kenapa bobotnya diturunkan: gelombang 2 masih berjalan, dan kegagalan ini dicatat jujur di E2E.md, jadi bukan klaim lulus yang keliru. Butir coder adalah false positive dari uji, bukan bug privasi. Butir yang benar-benar memblokir hanya CLS, dan hanya untuk penutupan M1.

### R13 [kepatuhan / major → minor (celah cakupan uji E2E; escaping sisi server sudah teruji di search_live_test.go, dan tidak ada bukti kerentanan)]
- file: internal/e2e (pemeriksaan #15) / docs/E2E.md baris E2E.md baris #15
- masalah: Uji XSS (kriteria M1 'Uji XSS lulus', §5.4C 'E2E menyuntikkan <img src=x onerror=alert(1)> dan memastikan tidak ada dialog') dinyatakan LULUS secara hampa: post XSS tidak pernah dirender di DOM.
- bukti: '15 | XSS judul <img onerror> ter-escape | LULUS | tidak terlihat | ... | post_pk 3 tidak di DOM (bukan 24 teratas)'. Post itu terpangkas, jadi escaping di MediaCard, rail Baru masuk, Daftar padat, tooltip chart, dan card-update tidak pernah teruji di browser.
- perbaikan: Pastikan post XSS berada di top-24 (misalnya disisipkan paling akhir dengan created_at terbaru, atau dibuka lewat Explorer/Daftar padat dengan filter). Assert bahwa teks literal '<img src=x' terlihat sebagai teks dan 0 dialog, di semua tampilan yang merender judul.
- verifikasi skeptis: Temuan ini benar. Di internal/e2e/browser.go:638-658, pemeriksaan #15 hanya memastikan `!document.querySelector('img[src="x"]')`, sedangkan kartu XSS dicari di `cards`. Ketika post_pk XSS tidak ada di DOM, hasilnya tetap LULUS dengan catatan "tidak di DOM (bukan 24 teratas)". docs/E2E.md:58 mencatat persis keadaan itu. Fixture menyisipkan post XSS di urutan ke-2 aliran gdelt (fixture.go:102), sehingga post itu terdorong keluar dari 24 teratas. Akibatnya, di browser uji ini lulus tanpa menguji apa pun: escaping lewat jalur JS (live.js menyisipkan HTML kartu lewat tpl.innerHTML, rail, dan tooltip) tidak pernah dijalankan dengan payload tersebut. Tidak ada juga assert bahwa teks literal terlihat. Meski begitu, dampaknya lebih kecil daripada yang diklaim. Ada uji integrasi di internal/search/search_live_test.go:293-320 yang merender halaman pencarian dengan judul XSS dan memeriksa bahwa hasilnya `&lt;img src=x onerror=alert(1)&gt;`. Jadi escaping templ di sisi server sudah teruji, dan live.js memasang HTML kartu yang sudah di-escape server. Celahnya ada pada bukti E2E di browser (kriteria §5.4C/M1) dan jalur render sisi klien, bukan bukti adanya kerentanan.

### R14 [kepatuhan / minor]
- file: internal/search/service.go baris 222-223 (komentar 'priority 1 cepat, 3 riset') dan implementasi prioritas di CreateSession
- masalah: §5.4C menetapkan `POST /api/search` mem-fan-out job River dengan priority 1, sedangkan implementasinya memberi mode Riset priority 3. Pemisahan ini wajar, tetapi menyimpang dari teks 'wajib persis' tanpa ADR.
- bukti: Komentar CreateSession: 'job collect (priority 1 cepat, 3 riset)'. DECISIONS.md tidak membahasnya.
- perbaikan: Tulis ADR singkat (Riset = latar belakang, priority 3, agar tidak menahan sesi Cepat), atau samakan ke priority 1.
- verifikasi skeptis: minor, tidak diverifikasi

### R15 [kepatuhan / minor]
- file: internal/web/views/hasil.templ baris 241-258 (hasilTop: kpiMini, text-xl) 
- masalah: Angka KPI di halaman hasil memakai `text-xl` (20 px), sedangkan §5.1 menetapkan angka KPI 28–32 px/800 dan CHECKLIST #14 ~28 px/800. Kebutuhan baris ringkas ≤120 px (§5.2) bisa jadi alasannya, tetapi penyimpangan token tipografi ini tidak tercatat.
- bukti: `<div class="text-xl font-extrabold ..." id="kpi-sent">`. Pada screenshot m1-hasil-1536-light.png angka '63', '37' tampak jauh lebih kecil daripada KPI di m0a-ui-komponen-light.png (~28 px).
- perbaikan: Naikkan ke ~26–28 px dengan padding lebih rapat (strip progres + KPI tetap ≤120 px), atau catat sebagai ADR/penilaian CHECKLIST.
- verifikasi skeptis: minor, tidak diverifikasi

### R16 [kepatuhan / minor]
- file: internal/web/views/hasil.templ baris 332
- masalah: Pill '+N baru' berupa `<span>` biasa, padahal §5.4B.4 meminta pill '+N baru' dan 'Lihat semua (N)' mengarah ke Explorer terfilter.
- bukti: `<span class="chip chip-issue" data-baru-pill={ c.Key } hidden>+<span data-baru-n=...>0</span> baru</span>`, tanpa href.
- perbaikan: Jadikan `<a href={ explorerHref(sid, c.Key) }>`.
- verifikasi skeptis: minor, tidak diverifikasi

### R17 [kepatuhan / minor]
- file: internal/search/cards.go baris 133
- masalah: Snapshot/TopCards memfilter dengan `cr.search_session_id::text = $2`. Cast ke text membuat indeks pada search_session_id tidak terpakai, sementara kueri ini dijalankan untuk setiap kanal pada setiap koneksi/reconnect SSE. Tidak konsisten dengan kueri lain (hub.go:344, cards.go:152) yang membandingkan uuid langsung.
- bukti: `WHERE cr.search_session_id::text = $2` vs `WHERE cr.search_session_id = $1` di SessionPKsSince.
- perbaikan: Bandingkan sebagai uuid (`= $2::uuid`).
- verifikasi skeptis: minor, tidak diverifikasi

### R18 [performa / major → minor (medium at most): affects only the fallback path when NOTIFY is lost or LISTEN disconnects; data stays in the DB and appears on reload]
- file: internal/search/hub.go baris 341-375 (juga internal/search/cards.go:149-153, sse.go:164-169)
- masalah: Jaring pengaman polling 2 s bisa macet permanen. Rekonsiliasi 15 s juga tidak pernah melihat item setelah 500 item pertama sejak koneksi dibuka. Kursor hanya maju lewat baris yang dikembalikan, padahal query mengurutkan ASC dengan LIMIT 500 dan jendela tumpang-tindih 10 s.
- bukti: Query: `ri.first_seen_at > cur-10s ORDER BY ri.first_seen_at LIMIT 500`, lalu `maxT` = maksimum baris yang dikembalikan. first_seen_at = now() saat transaksi mulai, jadi 25 item per batch (collect.go:297, batchSize=25) berbagi stempel waktu yang sama. Baris run_items juga tidak di-DISTINCT, sehingga satu post dari beberapa varian/collector dihitung berkali-kali. Reproduksi: sesi riset (target hingga 2000) menghasilkan ≥500 baris run_items dalam satu jendela 10 s. Semua baris yang kembali ≤ cur, sehingga maxT == cur. Setiap tick berikutnya mengembalikan 500 baris lama yang sama, kursor tidak pernah maju, dan item baru tidak pernah tertangkap polling. SessionPKsSince(connStart-5s, LIMIT 500, ORDER BY min(first_seen_at) ASC) mengalami hal sama: setelah 500 post sejak connect, rekonsiliasi selalu mengembalikan 500 post pertama yang sudah terkirim. Akibatnya, bila satu NOTIFY hilang (NotifyItems hanya di-log saat gagal, collect.go:337-339; atau LISTEN tersambung ulang), kartu itu tidak pernah muncul live. Selain itu query 500 baris tetap berjalan tiap 2 s tanpa hasil berguna.
- perbaikan: Pakai kursor keyset (first_seen_at, run_id, post_pk) dan majukan kursor ke baris terakhir yang dikembalikan, bukan hanya bila lebih besar dari cur. Alternatifnya, pakai kursor berbasis post_pk/sequence (mis. kolom bigserial di run_items) dengan `> last_seq ORDER BY seq LIMIT 500` yang diulang sampai habis. Rekonsiliasi per koneksi harus mengurutkan DESC (yang terbaru) atau ber-halaman sampai kosong.
- verifikasi skeptis: I could not refute this finding. The code matches the description.

(1) Polling, hub.go:341-369. The query is `first_seen_at > cur-10s ORDER BY first_seen_at LIMIT 500` with no DISTINCT and no tie-breaker. `maxT` starts at `cur` and only moves up when a returned row is newer than `cur`. Suppose the rows from (cur-10s, cur] alone number 500 or more. Then the same 500 rows come back on every tick and the cursor never moves. Those rows are already in the past, so nothing changes them, and the stall is permanent until the session has no subscribers left. During it the poll keeps returning old rows that per-connection dedup throws away. MarkStatsDirty from polling also stops firing, because `maxT.After(cur)` is false.

(2) Reconciliation, cards.go:149-153 and sse.go:165. `SessionPKsSince` filters on connStart-5s, sorts ASC by min(first_seen_at) and stops at LIMIT 500, with no paging. Once a connection has seen 500 distinct posts, every reconciliation returns the same first 500, which were already sent. This matters because the LISTEN reconnect (hub.go:269-270) relies on exactly this reconciliation to recover missed notifications. In a large session, items whose NOTIFY was lost are never sent live.

Why I am lowering the severity: this only affects the fallback path. The main path is NOTIFY/Dispatch (hub.go:235-242), which still works and also marks stats dirty. The impact appears only when a NOTIFY is lost or LISTEN disconnects, and only in a large session: 50 or more run_items rows per second within one 10 s window, or 500 or more posts since the connection opened. Even then, data is not lost. It is still in the DB and shows up on the next snapshot or a page reload. So the result is a degraded safety net, plus a 500-row query every 2 s that does no useful work. It is not a failure of the main live feature.

### R19 [performa / major → medium]
- file: internal/jobs/media.go baris 44 (skema: internal/store/migrations/00001_init.sql:129-137)
- masalah: Setiap job thumbs menjalankan `SELECT post_pk FROM posts WHERE image_hash = $1`, padahal posts.image_hash tidak punya indeks. Hasilnya seq scan seluruh tabel posts (lintas semua sesi) untuk setiap gambar.
- bukti: Migrasi hanya membuat indeks brin(created_at), first_collected_at, (platform,created_at), author_pk, tsv, dup_cluster_id, dan title trgm. Tidak ada indeks image_hash. Satu sesi mode cepat bisa menghasilkan ratusan job thumbs (8 worker paralel, args.go:25). Jumlah scan = jumlah gambar × ukuran posts, jadi biayanya tumbuh O(N²) seiring basis data membesar. Scan ini juga memperebutkan CPU dan shared_buffers 2 GB di WSL 12 GB dengan query halaman live.
- perbaikan: Tambah migrasi `CREATE INDEX CONCURRENTLY posts_image_hash_idx ON posts(image_hash) WHERE image_hash IS NOT NULL;` (goose: `-- +goose NO TRANSACTION`).
- verifikasi skeptis: Temuan ini terbukti. internal/jobs/media.go:44 menjalankan `SELECT post_pk FROM posts WHERE image_hash = $1 LIMIT 500` setiap kali job thumbs berhasil. Hanya ada satu migrasi, internal/store/migrations/00001_init.sql, dan indeks posts di sana (baris 138-144) memang cuma brin(created_at), first_collected_at, (platform,created_at), author_pk, tsv, dup_cluster_id parsial, dan title trgm. Tidak ada indeks yang diawali image_hash, jadi planner terpaksa seq scan. LIMIT 500 tidak menolong karena satu hash biasanya cocok dengan 1-2 baris saja, sehingga scan tetap berjalan sampai ujung tabel. enqueueFollowups (collect.go:372-399) membuat satu job thumbs untuk setiap post yang punya image_url dan berhasil masuk antrean di Images.Enqueue. Antrean thumbs memakai 8 worker (args.go:25), jadi scan ini bisa berjalan paralel dan bersaing dengan query halaman live. Ada dua bagian klaim yang berlebihan. Pertama, sebutan "O(N²)" kurang tepat: biaya per sesi adalah O(jumlah gambar × ukuran posts), yaitu linear terhadap ukuran DB untuk tiap sesi. Totalnya baru kuadratik kalau dijumlahkan sepanjang umur DB. Kedua, tidak ada yang salah secara fungsional: hasilnya tetap benar, ini murni soal performa. Pada skala alat riset lokal (puluhan sampai ratusan ribu post), satu scan hanya butuh beberapa sampai puluhan ms. Dampaknya baru terasa saat tabel posts sudah besar. Perbaikan yang diusulkan (indeks parsial pada image_hash WHERE image_hash IS NOT NULL dengan CONCURRENTLY dan goose NO TRANSACTION) tepat dan murah.

### R20 [performa / major → minor]
- file: internal/search/stats.go baris 185-390 (pemicu: hub.go:243-248, sse.go:175-186; pages.go:61-82)
- masalah: Stats dihitung ulang dengan 10 query berat hampir setiap 2 detik selama pencarian berjalan. Biaya utamanya: regexp hashtag atas teks penuh semua post sesi, ditambah transfer hingga 2000 teks penuh ke Go untuk TopTerms.
- bukti: Setiap NOTIFY post_updates (setiap thumbs/enrich selesai, media.go:53/162/212) memanggil markAllStatsDirty() untuk SEMUA sesi (hub.go:247). SSE lalu menyetel statsDirty saat card-update terkirim (sse.go:185), sehingga stats praktis dihitung ulang setiap StatsEvery=2 s. Satu kali hitung menjalankan 9 query yang masing-masing mengulang CTE sessionPosts (DISTINCT run_items⋈collection_runs), lalu sessionKPI menghitung ulang total, sumber unik, dan engagement yang sudah dihitung di query pertama (pages.go:43-58 vs stats.go:185-243). stats.go:316-317 menjalankan `regexp_matches(p.text, ...)` atas seluruh teks. stats.go:301-303 menarik `title || text_norm` 2000 post (setelah enrich, teks berita = artikel penuh, media.go:113-116) lalu menormalisasi dan men-tokenisasi di Go setiap kali. Untuk sesi 2000 artikel × ~5 KB, itu sekitar 10 MB data dan regex setiap 2 detik di laptop.
- perbaikan: Pisahkan stats ringan (total/kanal/sentimen/timeline) yang boleh 2 s dari stats berat (top_terms/hashtag/domain/links/videos) yang dihitung paling sering tiap 15-30 s atau saat done. Batasi teks di SQL (left(text_norm, 1000)). Jangan tandai dirty semua sesi pada post_updates; tandai hanya sesi yang punya pk tersebut, atau abaikan karena thumbs tidak mengubah stats. Hapus duplikasi sessionKPI.
- verifikasi skeptis: Pokok temuannya benar. Saya memeriksanya hanya dengan membaca kode. Selama pencarian berjalan, setiap kartu baru (sse.go:176) atau card-update milik koneksi itu (sse.go:185, sendUpdates hanya memproses pk di c.sent) menyetel statsDirty. Ticker StatsEvery=2s (sse.go:20,144,156) lalu memanggil Hub.StatsJSON. Fungsi itu menghitung ulang bila e.dirty dan sudah lewat 2 s (hub.go:421-433). Isi computeStatsJSON (pages.go:61-82) adalah ComputeStats, yaitu 9 query yang masing-masing mengulang CTE sessionPosts (stats.go:185-385), ditambah sessionKPI (pages.go:44-58). sessionKPI menghitung ulang total dan engagement yang sudah ada di query ringkasan, dan sumber unik yang sudah ada di stats.go:243-247 (definisinya sedikit berbeda). regexp_matches dijalankan atas p.text penuh (stats.go:316-317). LIMIT 2000 untuk title||text_norm ditarik ke Go lalu dinormalisasi ulang (stats.go:300-311). Setelah enrich, teks memang menjadi artikel penuh (media.go:113-116). Jadi sepanjang pencarian aktif, stats berat memang dihitung ulang kira-kira tiap 2 s.

Ada beberapa hal yang dilebihkan. (1) markAllStatsDirty di hub.go:247 hanya menyentuh entri h.stats, yaitu sesi yang statsnya pernah diminta (dipangkas ke sekitar 64 dan diutamakan yang punya subscriber). Flag itu juga tidak memicu perhitungan sendiri: perhitungan baru terjadi bila SSE sesi tersebut menyetel statsDirty lokalnya, dan itu hanya terjadi untuk pk milik koneksinya. Jadi pemborosan lintas sesi kecil. Pemicu utama sebenarnya post baru di sesi itu sendiri, yang memang wajar mengubah stats. (2) Enrich teks memang mengubah top_terms dan hashtag, jadi menandai dirty karena post_updates tidak sepenuhnya keliru. Yang tidak perlu hanya pada pembaruan thumbs. (3) Ada batas atas: paling banyak 1 perhitungan per 2 s per sesi, dengan single-flight (stats.go:88-128 dan mutex entri hub). Konteksnya pun aplikasi lokal satu pengguna. Angka 10 MB per 2 s adalah skenario terburuk (2000 artikel penuh × 5 KB), bukan beban umum. Dampaknya berupa beban CPU dan DB tambahan di laptop, bukan kesalahan fungsi atau kehilangan data. Saran perbaikannya (pisahkan stats ringan dan berat, potong teks dengan left() di SQL, hapus duplikasi sessionKPI) masuk akal, tetapi severity major berlebihan.

### R21 [performa / major → minor (dampaknya hanya kinerja, dan baru terasa pada DB berita yang sangat besar)]
- file: internal/search/pages.go baris 426-427
- masalah: Tab 'Tautan & Media' menjalankan subquery berkorelasi `p2.canonical_url = l.u OR p2.source_url = l.u` atas SELURUH tabel posts berita tanpa indeks. Untuk 12 URL teratas totalnya 24 scan penuh posts news.
- bukti: canonical_url dan source_url posts tidak berindeks (migrasi hanya punya post_links_canon_idx untuk post_links), dan kondisi OR mencegah pemakaian indeks. Filter hanya `p2.platform = 'news'`, tidak dibatasi pada post sesi (beda dengan versi di stats.go:337-340 yang JOIN sp). Waktu muat tab tumbuh linear dengan jumlah semua berita di DB, dan HandlerTimeout 30 s bisa terlampaui pada DB besar.
- perbaikan: Batasi subquery ke post sesi (JOIN s) seperti stats.go:337-340, atau pakai hasil TopLinks dari stats yang sudah di-cache. Bila tetap global, pecah OR menjadi dua lookup dan tambahkan indeks parsial `posts(canonical_url) WHERE platform='news'`.
- verifikasi skeptis: Temuannya benar. Di pages.go:426-427, kedua subquery skalar memfilter `posts p2` hanya dengan `p2.platform = 'news' AND (p2.canonical_url = l.u OR p2.source_url = l.u)`. Filternya tidak dibatasi ke post sesi (CTE s), padahal stats.go:337-340 membatasinya lewat `FROM sp JOIN posts p`.

Migrasi 00001_init.sql tidak punya indeks untuk posts(canonical_url) maupun posts(source_url). Indeks yang ada hanya post_links_canon_idx, dan itu untuk post_links. Satu-satunya jalan yang tersedia adalah posts_platform_created_idx untuk memfilter platform. Jadi setiap evaluasi subquery memindai semua post berita.

Pemindaian penuh pasti terjadi untuk URL dari post_links yang bukan artikel di tabel posts. URL seperti itu banyak, karena kind 'other' dan berita yang tidak dikoleksi, sehingga LIMIT 1 tidak pernah berhenti lebih awal. Karena ada ORDER BY ... LIMIT 12, Postgres (9.6+) menunda evaluasi ekspresi tlist yang mahal sampai setelah sort/limit. Hasilnya sekitar 24 scan, sesuai klaim temuan. Kalau penundaan itu tidak terjadi, jumlah scan malah lebih banyak lagi (2× jumlah URL distinct).

Meski begitu, severity "major" berlebihan. Dampaknya hanya kinerja, tidak ada kesalahan data dan tidak ada risiko keamanan. Aplikasinya lokal dan berpengguna tunggal. Batas HandlerTimeout 30 s baru realistis terlampaui pada tabel berita berukuran jutaan baris, karena 24 seq scan atas puluhan ribu sampai ratusan ribu baris masih dalam orde ratusan ms sampai beberapa detik.

Perbaikan yang disarankan sudah tepat dan murah: batasi subquery ke post sesi lewat JOIN s, seperti di stats.go.

### R22 [performa / major → minor]
- file: internal/server/middleware.go baris 110-119 (dipakai oleh internal/search/routes.go:271-281, export.go:47-100)
- masalah: Ekspor CSV melewati http.TimeoutHandler. TimeoutHandler mem-buffer SELURUH body di memori sampai handler selesai, dan memutus ekspor yang lebih dari 30 s dengan 503.
- bukti: timeout() hanya mengecualikan path berakhiran '/stream'. `/api/search/{id}/export.csv` ikut dibungkus TimeoutHandler(HandlerTimeout=30s). ExportCSV menulis teks penuh semua post sesi (artikel hasil enrich), sehingga sesi riset 10 kanal × 2000 bisa menghasilkan puluhan MB yang ditahan di RAM, lalu disalin lagi ke gzip. Setiap unduhan paralel menggandakan pemakaian memori, dan ekspor besar gagal total setelah 30 s alih-alih mengalir.
- perbaikan: Kecualikan rute ekspor (dan unduhan besar lain) dari timeout() seperti SSE. Pakai context.WithTimeout yang lebih panjang di handler dan alirkan langsung ke ResponseWriter dengan Flush berkala.
- verifikasi skeptis: Inti temuan benar. Di internal/server/server.go:77-78, timeout() membungkus seluruh mux. Di middleware.go:23 dan 113, isStream hanya mengecualikan path berakhiran "/stream". Artinya GET /api/search/{id}/export.csv (routes.go:271-281) lewat http.TimeoutHandler, yang memang mem-buffer seluruh body di memori sampai handler selesai. Kalau melewati HandlerTimeout (30 s, middleware.go:20), TimeoutHandler membalas 503 dan membatalkan ctx, sehingga query di ExportCSV juga gagal. ExportCSV (export.go:47-102) menulis teks penuh setiap post, jadi besar buffer naik sebanding ukuran sesi.

Ada beberapa bagian yang berlebihan. (1) "Disalin lagi ke gzip" salah. compressible() (middleware.go:128-133) tidak menyertakan text/csv, jadi CSV tidak dikompresi. (2) Batas 30 s kecil kemungkinan tercapai dalam praktik. Ini satu query streaming ke Postgres lokal ditambah encoding CSV. Untuk puluhan ribu baris waktunya biasanya hitungan detik, bukan lebih dari 30 s. (3) Aplikasi ini berjalan di 127.0.0.1 untuk peneliti, dengan login, jadi "unduhan paralel" hampir tidak terjadi. Buffer puluhan MB per ekspor memang boros, tetapi tidak membuat server tumbang.

Kesimpulan: ini cacat desain yang nyata. Perbaikannya murah: kecualikan rute ekspor dari timeout() seperti rute SSE. Namun dampaknya minor, bukan major.

### R23 [performa / minor]
- file: internal/search/sse.go baris 204-241
- masalah: sendNew mengambil dan merender CardVM untuk SEMUA pk baru (bisa ratusan saat rekonsiliasi atau saat set pending penuh), lalu membuang semua kecuali 24 terakhir per kanal.
- bukti: CardsByPK(ctx, l.DB, v, fresh) dijalankan untuk seluruh `fresh` dengan 3 subquery berkorelasi per baris (cards.go:65-71) dan v.Card(r), termasuk dekripsi AES nama penulis (cards.go:206-214) per baris. Setelah itu `comps = comps[len(comps)-MaxTrack:]`. Dengan 500 pk rekonsiliasi, ada 500 baris query dan dekripsi untuk 24 kartu yang benar-benar dikirim.
- perbaikan: Pilih dulu post_pk terbaru per kanal (≤24) dengan query ringan (post_pk, platform), tandai sisanya sebagai terkirim tanpa membangun kartu, lalu panggil CardsByPK hanya untuk ≤24×kanal.
- verifikasi skeptis: minor, tidak diverifikasi

### R24 [performa / minor]
- file: internal/search/hub.go baris 302-327, 374 (konsumen: sse.go:188-191, service.go:418-466)
- masalah: Polling memberi sinyal progress=true ke semua pelanggan setiap 2 s tanpa syarat. Akibatnya setiap koneksi SSE menjalankan Progress() (2 query, termasuk count DISTINCT run_items per kanal) tiap 2 s walau tidak ada perubahan. Polling run_items juga tetap jalan untuk sesi yang sudah selesai selama tab terbuka.
- bukti: `h.forSID(sid, func(s *Sub) { s.add(pks, nil, true, false, reconcile) })` selalu mengirim progress=true, sehingga handleStream masuk ke sendProgress → progressMap → Progress setiap tick. pollLoop tidak memeriksa status sesi, jadi tab hasil yang dibiarkan terbuka setelah 'selesai' tetap memicu query run_items setiap 2 s dan SessionPKsSince setiap 15 s tanpa batas waktu.
- perbaikan: Kirim progress hanya bila len(pks)>0 atau rekonsiliasi. Hentikan polling (hapus kursor) setelah sesi berstatus final, atau turunkan frekuensinya ke 30-60 s.
- verifikasi skeptis: minor, tidak diverifikasi

### R25 [performa / minor]
- file: internal/search/cards.go baris 69-71, 133 (juga pages.go:27)
- masalah: `cr.search_session_id::text = $2` memaksa cast kolom uuid ke text, sehingga indeks collection_runs_session_idx tidak terpakai dan collection_runs di-seq-scan di TopCards, daftar, timeline, Explorer, dan galeri.
- bukti: Kolom search_session_id bertipe uuid dan berindeks (00001_init.sql:221). Ekspresi `::text` di sisi kolom tidak bisa memakai indeks itu. TopCards dipanggil sekali per kanal di setiap muat halaman dan setiap koneksi SSE (pages.go:282, sse.go:119). collection_runs bertambah sesi × kanal × varian × collector.
- perbaikan: Bandingkan dengan `cr.search_session_id = NULLIF($2,'')::uuid` (cast parameter, bukan kolom). Untuk kasus tanpa sesi, `$2 = ''` sudah menyaring.
- verifikasi skeptis: minor, tidak diverifikasi

### R26 [performa / minor]
- file: internal/search/sse.go baris 155-161 (dengan hub.go:423-425, stats.go:89-108)
- masalah: Stats akhir bisa tertinggal sampai 15 s setelah 'done'. SSE mereset statsDirty walaupun hub mengembalikan cache lama karena throttle 2 s. Ada juga dua lapis cache 2 s (Hub.StatsJSON dan ComputeStats) yang saling menyimpan hasil basi.
- bukti: Urutan: event done pada t=1.2 s, padahal hitungan terakhir terjadi pada t=0.1 s. Tick SSE pada t=2.0 s: hub melihat `dirty && since(e.at) < 2s`, jadi mengembalikan JSON lama, dan SSE menyetel statsDirty=false. Tidak ada pemicu lagi sampai rekonsiliasi 15 s, sehingga KPI dan chart menampilkan angka lama saat sesi sudah 'Selesai'. Bila hub menghitung ulang <2 s setelah ComputeStats, statsCache global juga mengembalikan hasil lama dan hub menandainya dirty=false.
- perbaikan: Di SSE, jangan reset statsDirty bila hub mengembalikan cache yang masih dirty (kembalikan flag 'fresh' dari StatsJSON). Hapus salah satu cache (cukup cache hub). Pada 'done', paksa hitung ulang tanpa throttle.
- verifikasi skeptis: minor, tidak diverifikasi

### R27 [performa / minor]
- file: internal/search/hub.go baris 66-69
- masalah: Bila set updPKs pelanggan mencapai 2000, pk berikutnya dibuang diam-diam tanpa menyetel reconcile. card-update untuk post itu hilang, jadi thumbnail tetap placeholder dan sentimen tetap 'pending' sampai halaman dimuat ulang.
- bukti: Untuk newPKs, overflow menyetel s.reconcile=true, tetapi untuk updPKs hanya `break`. post_updates disebar ke SEMUA pelanggan semua sesi (hub.go:248), sehingga burst thumbs dari sesi lain ikut memenuhi set selama handler SSE sibuk (mis. CardsByPK 500 baris).
- perbaikan: Saring post_updates per sesi sebelum add (atau simpan sesi pemilik pk). Saat overflow, setel flag 'refreshAll' agar SSE mengirim ulang kartu terlihat (≤24 per kanal).
- verifikasi skeptis: minor, tidak diverifikasi

### R28 [performa / minor]
- file: internal/search/routes.go baris 63-64 (cmd/opini/cmd_serve.go:126-131)
- masalah: Hub dijalankan dengan context.Background() dan tidak pernah di-Close. Koneksi SSE juga tidak dibatalkan saat Shutdown, sehingga setiap shutdown dengan tab hasil terbuka menunggu penuh 10 s lalu Close paksa, sementara goroutine LISTEN dan polling masih memakai pool yang sedang ditutup.
- bukti: hs.Shutdown tidak membatalkan context request yang sedang berjalan, sedangkan handleStream hanya keluar saat ctx.Done atau saat tulis gagal (sse.go:147-150). Tidak ada RegisterOnShutdown atau BaseContext, dan Hub.Close tidak dipanggil di mana pun (grep: hanya didefinisikan di hub.go:152).
- perbaikan: Teruskan ctx serve ke Hub.Start dan panggil Hub.Close saat shutdown. Setel http.Server.BaseContext ke context yang dibatalkan sebelum Shutdown (atau RegisterOnShutdown) agar SSE berhenti segera.
- verifikasi skeptis: minor, tidak diverifikasi

### R29 [performa / minor]
- file: internal/server/middleware.go baris 128-133, 110-119 (web/static/static.go:17, 74-91)
- masalah: Sprite Lucide 627 KB (image/svg+xml) tidak dikompres karena SVG tidak ada di daftar compressible(). echarts 1,1 MB dikompres ulang dengan gzip di setiap permintaan dan di-buffer penuh oleh TimeoutHandler. axe-core 653 KB (khusus E2E menurut PROMPT §JS) ikut ter-embed di biner produksi.
- bukti: compressible() hanya menerima html/css/js/json/geo+json. static.Handler membaca seluruh file lalu menulis ke rantai timeout→gzip (server.go:78-79) tanpa varian .gz yang sudah dikompres. `//go:embed all:vendor` memasukkan axe-core-4.14.1.min.js (653 780 byte). Sprite berisi ±1600 simbol, padahal UI memakai puluhan ikon, dan browser harus mengurai seluruh dokumen sprite untuk setiap `<use>`.
- perbaikan: Tambahkan image/svg+xml ke compressible(). Simpan varian .gz yang sudah dikompres (atau cache hasil gzip per hash) dan kecualikan /static/ dari TimeoutHandler. Buat sprite subset berisi ikon yang dipakai saja. Pindahkan axe-core ke build tag e2e.
- verifikasi skeptis: minor, tidak diverifikasi
