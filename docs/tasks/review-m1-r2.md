# Review adversarial M1 putaran 2 (2026-12-01) — temuan terkonfirmasi

3 lensa (K kebenaran+keamanan data, P kepatuhan/performa — id bisa tumpang tindih antar-lensa; pakai judul), tiap temuan diverifikasi agen terpisah. 25 terkonfirmasi, 6 ditolak.

## [K/K-1] Mode Riset dengan rentang tanggal di masa lalu: portal berhenti di halaman 1 dan YouTube hampir tidak mengembalikan apa pun (tinggi)
- File: internal/collect/portal/portal.go:176
- Detail: Hasil portal urut terbaru dulu. FilterPage membuang semua kartu bertanggal di luar rentang, dan bila tidak ada satu pun yang masuk rentang, kartu tanpa tanggal ikut dibuang. Lalu `fresh == 0` langsung menghentikan paging. Akibatnya halaman yang seluruhnya LEBIH BARU dari `until` diperlakukan sama dengan halaman yang sudah lebih tua dari `since`. Paging dalam (DeepLimit/RisetMaxPages) tidak pernah sampai ke rentang yang diminta. YouTube Riset bernasib serupa: RisetArgSets memakai urut tanggal upload (terbaru dulu, tiap daftar berhenti di sekitar 250–550 video) dan uploadFilter dihitung relatif ke now, sehingga daftar terbaru habis dibuang oleh FilterByDate. Di mode Riset, GNews juga dilewati (risetSkipGNews), jadi kanal berita hanya terisi GDELT.
- Skenario: Pada Desember 2026 pengguna membuat sesi Riset `banjir` dengan since=2026-01-01 dan until=2026-01-31 (diizinkan normalize, rentang ≤366 hari). Halaman 1 portal berisi artikel November 2026, semuanya > until, jadi inRange=0 dan fresh=0, lalu return. Hasilnya 0 item dari semua portal. YouTube: 3 partisi durasi urut terbaru hanya memuat video Oktober–Desember dan semuanya terbuang. Sesi selesai 'sukses' dengan berita hanya dari GDELT dan YouTube nyaris kosong, tanpa galat apa pun.
- Saran perbaikan: Bedakan arah keluar rentang. Bila semua kartu bertanggal pada halaman lebih baru dari `until`, lanjutkan ke halaman berikutnya (jangan hitung sebagai berhenti, cukup batasi dengan RisetMaxPages). Hanya berhenti bila halaman sudah lebih tua dari `since`. Untuk YouTube, bila until jauh sebelum now, jangan pakai urut terbaru saja: andalkan relevansi atau tambahkan kata kunci tanggal. Setidaknya beri catatan `truncated`/galat bila 0 item dalam rentang.
- Verifikasi: Temuan ini terkonfirmasi untuk portal. Untuk YouTube intinya benar, tetapi temuan melebih-lebihkannya.

Validasi masukan mengizinkan rentang di masa lalu. Di internal/search/service.go:215-243, Until hanya dipotong bila melewati now. Syaratnya cuma since < until dan rentang tidak lebih dari 366 hari. Jadi since=2026-01-01, until=2026-01-31 lolos pada 2026-12-01. planRuns meneruskan req.Since dan req.Until apa adanya ke portal dan YouTube, tanpa fan-out per hari (service.go:302). Di mode Riset, gnews dilewati bila collector portal terdaftar (service.go:291).

Portal: SearchURL(q, page) tidak memakai parameter tanggal. Satu-satunya pemakaian Since/Until ada di FilterPage (portal.go:160). Bila halaman 1 berisi artikel November 2026, hasilnya dated>0 dan inRange=0. Item bertanggal semuanya dibuang oleh FilterByDate, dan item tanpa tanggal ikut dibuang (portal.go:205-210). Akibatnya fresh=0, dan portal.go:176 langsung return "", nil tanpa galat. Halaman yang lebih baru dari until diperlakukan sama dengan halaman yang lebih tua dari since. Komentar di portal.go:128-129 hanya memperhitungkan kasus yang kedua. Paging dalam (pagesFor/RisetMaxPages) tidak pernah tercapai, sehingga semua portal menghasilkan 0 item tanpa tanda apa pun.

YouTube: uploadFilter dihitung relatif ke now. Umur since sekitar 334 hari, jadi filternya 5 ("tahun ini"). Tiga partisi durasi memakai urut terbaru (byDate) dan daftarnya terpotong, jadi rentang Januari kemungkinan besar tidak tercapai. Namun RisetArgSets juga punya pencarian keempat berdasarkan relevansi (ytdlp.go:151) yang masih bisa memuat video Januari. Hasil YouTube berkurang tajam, tetapi tidak pasti "nyaris kosong".

Severity tetap tinggi. Data hilang secara diam-diam pada fitur yang didukung (Riset dengan rentang kustom di masa lalu), dan kanal berita praktis hanya berisi GDELT.

## [K/F-1] FLOOD_WAIT panjang berubah menjadi kegagalan permanen dengan pesan 'tambahkan akun' yang salah (sedang)
- File: internal/collect/telegram/telegram.go:108
- Detail: classify() men-cooldown akun sampai now+Wait lalu mengembalikan ErrRateLimit. Job collect men-snooze 90 detik (rateLimitSnz). Pada percobaan berikutnya Acquire hanya memilih akun aktif atau yang cooldown-nya sudah lewat. Dengan satu akun yang masih cooldown, hasilnya ErrNoAccount, lalu Collect mengembalikan ErrPermanent berisi MsgTelegramNoAccount, dan Work memanggil failRun. Run lain untuk varian kueri yang sama, yang antre di belakang semaphore, juga langsung gagal permanen.
- Skenario: Satu akun telegram, 3 varian kueri. Run pertama memicu FLOOD_WAIT_3600 pada contacts.resolveUsername (wajar untuk resolve banyak kanal). Akun di-cooldown 1 jam, run di-snooze 90 detik. Percobaan kedua dan dua run varian lainnya berakhir 'gagal' dengan pesan "Telegram belum aktif: tambahkan akun di terminal …", padahal akun ada dan hanya sedang menunggu. Pengguna diarahkan login ulang, yang mereset status ke aktif dan memicu flood lagi.
- Saran perbaikan: Di Collect, bila ErrNoAccount tetapi ada akun telegram berstatus cooldown dengan cooldown_until > now, kembalikan ErrRateLimit (pesan berisi sisa waktu jeda). Lebih baik lagi, snooze job sampai min(cooldown_until) alih-alih 90 detik. Pesan 'tambahkan akun' dipakai hanya bila memang tidak ada akun.
- Verifikasi: I traced the code and the reported path happens as described.

1. In flood.go:79-80, any FLOOD_WAIT longer than maxWait (30 s) becomes a *FloodError.
2. classify (telegram.go:160-163) puts the account in cooldown until now+Wait and returns ErrRateLimit.
3. In jobs/collect.go:319-325, a run with found==0 and ErrRateLimit is snoozed for 90 s (rateLimitSnz), provided the run is less than 10 minutes old.
4. On the next attempt, Acquire (accounts.go:186, 200-209) only picks accounts with status 'aktif', or 'cooldown' whose cooldown_until <= now(). An account that is still cooling down is not picked, so Acquire returns ErrNoAccount.
5. Collect (telegram.go:109-110) turns that into ErrPermanent with MsgTelegramNoAccount ("tambahkan akun ...").
6. In Work, ErrPermanent is neither RateLimit nor Retry, so failRun runs with code 'permanen' and that message.

Other runs for the same platform that wait on the semaphore, or start later, call Acquire after the cooldown is set and fail permanently straight away, with no snooze.

The message is also misleading. Following it (account add) calls Upsert, which resets the account to 'aktif' with cooldown_until=NULL (accounts.go:110-111), so a new FLOOD_WAIT can happen.

What limits the impact: for a very long wait such as 3600 s, the run would still fail under correct logic, because rateLimitGiveUp is 10 minutes. The real loss is that waits between about 90 s and 10 min, which could have succeeded, fail instead, and every failure carries the wrong error code and message. No data is corrupted or leaked, which is why I rate it sedang, not tinggi.

## [K/F-2] Cache resolve kanal hanya untuk satu akun: dengan ≥2 akun, setiap run me-resolve ulang semua kanal (memicu FLOOD_WAIT) (sedang)
- File: internal/collect/telegram/telegram.go:227
- Detail: cached hanya berlaku bila ch.ResolvedBy == accID. Acquire memilih akun yang paling lama tidak dipakai (ORDER BY last_used_at NULLS FIRST), sehingga dengan dua akun pemakaian bergantian A, B, A, B. Setiap run mendapati resolved_account_id milik akun lain, lalu memanggil contacts.resolveUsername untuk SETIAP kanal dan SaveResolved menimpa pemiliknya. Kanal tidak pernah tersimpan per akun, jadi cache tidak pernah kena. resolveUsername adalah metode dengan batas paling ketat di Telegram.
- Skenario: 2 akun telegram, 30 kanal kurasi, sesi Cepat dengan 3 varian, menghasilkan 3 run berurutan. Run 1 (akun A) melakukan 30 resolve, run 2 (akun B) 30 resolve, run 3 (akun A) 30 resolve lagi karena resolved_account_id sudah B. 90 resolve per sesi memicu FLOOD_WAIT berjam-jam (lalu F-1), padahal access_hash akun A sudah pernah didapat.
- Saran perbaikan: Simpan access_hash per (kanal, akun), misalnya tabel telegram_channel_peers(channel_id, account_id, access_hash), atau pilih akun yang konsisten (sticky) untuk Telegram. Minimal, jangan timpa resolved_account_id bila akun lain sudah punya hash valid.
- Verifikasi: Masalahnya nyata di kode sekarang. Telegram Collect memanggil store.Acquire tanpa preferensi akun (telegram.go:108). Acquire memilih akun aktif berdasarkan `ORDER BY last_used_at NULLS FIRST, id` lalu langsung men-set last_used_at = now() (accounts.go:203-206), jadi dua akun aktif dipakai bergantian A, B, A, B. collectChannel hanya memakai cache bila `ch.ResolvedBy == accID` (telegram.go:227). Kalau tidak, ia memanggil c.resolve, yaitu contacts.resolveUsername (client.go:98). Setelah itu SaveResolved menimpa satu-satunya kolom resolved_account_id beserta access_hash untuk kanal itu (channels.go:105). Tidak ada cache peer per akun di tempat lain: memStorage hanya menyimpan sesi, dan grep tidak menemukan peer cache. Akibatnya dengan ≥2 akun, setiap run mendapati resolved_account_id milik akun yang dipakai run sebelumnya, sehingga cache hampir tidak pernah kena dan setiap kanal yang dikunjungi di-resolve ulang. Ada sedikit koreksi pada skenario. collectAll berhenti saat total >= limit (telegram.go:191), jadi jumlah resolve per run adalah jumlah kanal yang sempat dikunjungi, belum tentu ke-30 kanal. Kanal yang sedang error dilewati setelah resolve gagal. Meski begitu, resolve berulang yang tidak perlu tetap terjadi pada setiap run dengan lebih dari satu akun dan menaikkan risiko FLOOD_WAIT pada metode resolveUsername. Dampaknya berupa cooldown akun atau kegagalan pengumpulan, bukan kerusakan data, sehingga severity sedang.

## [K/K-2] Jatah per kanal + urutan alfabet: kanal kurasi di belakang alfabet tidak pernah dikoleksi (sedang)
- File: internal/collect/telegram/telegram.go:187
- Detail: per = max(ceil(limit/n), minPerChan=10), dan loop berhenti saat total ≥ limit. Channels() diurutkan ORDER BY username. Bila jumlah kanal × 10 > limit, kanal-kanal awal alfabet menghabiskan jatah, sehingga kanal sisanya tidak pernah dicari di run mana pun. Biasnya sistematis (selalu kanal yang sama yang hilang), bukan acak.
- Skenario: Target Telegram 200 (DefaultTargets) dan 40 kanal kurasi: per = max(5,10) = 10. Bila 20 kanal pertama (a…m) masing-masing punya ≥10 pesan cocok untuk topik populer, total mencapai 200 setelah kanal ke-20, dan kanal n…z (misalnya @tempodotco, @tribunnews) tidak pernah tersentuh. Sebaran sumber dan sentimen per kanal di statistik bias.
- Saran perbaikan: Gunakan jatah per = ceil(limit/n) tanpa minimum yang melampaui limit/n, atau lakukan round-robin (halaman pertama tiap kanal dulu, lalu redistribusi sisa). Acak/rotasikan urutan kanal per run.
- Verifikasi: Temuan ini terkonfirmasi pada kode sekarang.

1. Di telegram.go:187, `per = max(ceil(limit/n), minPerChan=10)`. Loop di baris 190-193 berhenti (`break`) begitu `total >= limit`. Setiap kanal mendapat jatah `min(per, limit-total)`.
2. accounts/channels.go:83 mengurutkan kanal dengan `ORDER BY username`, jadi urutannya selalu sama dan tidak diacak atau dirotasi.
3. Nilai limit berasal dari `ss.targets ->> platform` (jobs/collect.go:66-83). Untuk telegram defaultnya 200 (search/service.go:42), dibatasi maxLimit 500. Pengguna bisa menambah kanal kurasi tanpa batas jumlah (AddChannel).
4. Akibatnya, dengan n > limit/10 kanal (lebih dari 20 kanal pada target 200), jika kanal-kanal awal alfabet masing-masing punya 10 atau lebih pesan cocok, total mencapai 200 setelah kira-kira 20 kanal. Kanal sisanya tidak pernah dicari.
5. Setiap varian dibuat sebagai run terpisah (planRuns), tetapi memakai urutan dan jatah yang sama, sehingga kanal yang sama selalu terlewat. Biasnya sistematis.

Batasan:
- Masalah hanya muncul bila jumlah kanal aktif lebih dari target/10 dan topiknya cukup populer. Jika kanal awal punya kurang dari 10 hasil, kanal berikutnya tetap kebagian.
- Ini bukan crash atau kehilangan data. Dampaknya adalah bias representasi sumber dan sentimen per kanal.

Karena itu severity yang tepat adalah sedang.

## [K/P-1] OPINI_INSTANCE_KEY (kunci AES akun/pseudonim) masuk env container opini-gpu dan terbaca lewat `docker inspect` (rendah)
- File: deploy/docker-compose.yml:56
- Detail: opini-gpu memuat env_file opini.env yang berisi OPINI_INSTANCE_KEY (kunci yang mendekripsi sesi Telegram dan pseudonim). `unset` di entrypoint hanya menghapusnya dari proses yang di-exec. Nilai env_file tetap tersimpan di Config.Env container dan terlihat lewat `docker inspect opini-gpu` / `docker compose config`, serta di /proc/1/environ shell sebelum exec. Worker gpu sama sekali tidak butuh kunci itu (komentar sendiri mengatakan demikian). Ini melanggar PROMPT §7 (rahasia tidak boleh keluar dari E:\opini-data\secrets).
- Skenario: Siapa pun yang dapat menjalankan `docker inspect opini-gpu` (misalnya anggota grup docker-users, atau tangkapan layar/diagnostik yang dibagikan) melihat OPINI_INSTANCE_KEY dalam bentuk plaintext. Dengan kunci itu, dump accounts.secret_enc dapat didekripsi menjadi api_hash + auth key sesi Telegram (pengambilalihan akun).
- Saran perbaikan: Buat env_file terpisah khusus opini-gpu yang hanya berisi POSTGRES_PASSWORD (atau gunakan docker secrets / file ter-mount read-only lalu dibaca di entrypoint). Jangan masukkan opini.env ke container yang tidak butuh kunci instans.
- Verifikasi: The finding holds for the current code, but the severity is too high. deploy/docker-compose.yml:56 loads env_file E:/opini-data/secrets/opini.env into opini-gpu. Per tasks.ps1:144, that file holds POSTGRES_PASSWORD and OPINI_INSTANCE_KEY. That key decrypts accounts.secret_enc and pseudonyms (internal/accounts/accounts.go, internal/pseudo). Compose copies env_file values into the container's Config.Env. So `docker inspect opini-gpu` shows the key in plaintext, and so does `docker compose config`, which inlines env_file. The `unset` at line 70 only clears it for the process started by exec. It does not touch the container metadata. It also does not cover PID 1's /proc/<pid>/environ before exec, or any process started with `docker exec`, which gets Config.Env again. The worker does not need the key: it is unset before exec, and the secrets directory is not mounted. So the exposure buys nothing. I am rating it rendah, not sedang. On Docker Desktop for Windows, anyone who can run `docker inspect` (the docker-users group) is already effectively an admin over the daemon. They can bind-mount E:/opini-data/secrets directly or exec into a container. The extra risk comes mostly from accidental leaks: docker inspect output, Docker Desktop diagnostic bundles, or `compose config` output that gets shared. It is not a new privilege boundary being crossed. The fix is still worth doing: give opini-gpu a separate env_file with only POSTGRES_PASSWORD, or use a secret file mounted read-only.

## [K/K-3] Supergrup publik diterima sebagai 'kanal'; pesan anggota perorangan diatribusikan ke grup (rendah)
- File: internal/collect/telegram/client.go:102
- Detail: Resolve menerima *tg.Channel apa pun, termasuk Megagroup (supergrup). MapMessage selalu memakai identitas kanal/grup sebagai Author (Handle = username grup, ID = channel_id) dan membuang FromID. Untuk supergrup, ribuan pesan dari orang berbeda tercatat sebagai satu 'sumber'. Selain itu, pesan perorangan dari grup diskusi ikut terkumpul, padahal spesifikasi (ADR-009/m1-telegram) membatasinya pada kanal siaran publik.
- Skenario: Admin menambahkan `opini telegram channel add diskusipolitik` (sebuah supergrup publik). Run berhasil dan 150 pesan dari 90 warga berbeda masuk dengan author = grup. Stats 'sumber unik' menghitung 1, dan analisis per penulis/pseudonim salah. Data perorangan dikumpulkan di luar cakupan kurasi yang dirancang.
- Saran perbaikan: Di Resolve, tolak `ch.Megagroup` (atau `!ch.Broadcast`) dengan errNotChannel agar kanal itu tercatat last_error. Alternatifnya, bila supergrup memang diinginkan, petakan FromID ke Author agar dipseudonimisasi per pengguna.
- Verifikasi: The code behaves as described, but the impact is smaller than reported. In client.go:97-112, Resolve only checks that the peer is a *tg.PeerChannel and that the matching *tg.Channel exists. It never checks ch.Megagroup or ch.Broadcast, so a public supergroup passes and gets messages.search. In map.go:43-47 and 55-57, MapMessage always sets Author to the channel's own identity (Handle = channel username, ID = channel_id, Name = title) and never reads m.FromID. If an admin adds a public supergroup, every member's messages are attributed to one 'author', the group. That skews counts of unique sources and any per-author or pseudonym analysis.

Parts of the finding are overstated. (1) ADR-009 says nothing about broadcast-only. m1-telegram.md and SETUP-MANUAL only say "kanal publik yang dikurasi", which is ambiguous. The errNotChannel text ("username bukan kanal/supergrup publik") shows supergroups were accepted on purpose, so "outside the spec" does not hold. (2) The privacy angle is weak: the identities of individual senders are not stored at all, only the message text, which is public. (3) It only happens if an admin deliberately curates a supergroup, which is a manual step, not a default path.

So the defect is real but limited. If supergroups are intended, mapping the author to the group is wrong for them. If they are not intended, Resolve is too permissive. Severity: low.

## [K/K-4] Sesi lama dapat menimpa sesi hasil login ulang yang dilakukan saat run berjalan (rendah)
- File: internal/collect/telegram/telegram.go:128
- Detail: Setelah run, bila memStorage berubah, Collect memanggil UpdateSecret(lease.ID, sesi_lama_diperbarui) tanpa memeriksa apakah secret_enc sudah diganti oleh `opini account add` (Upsert) di antara Acquire dan akhir run. Tidak ada versi atau compare-and-swap.
- Skenario: Run telegram sedang berjalan (bisa beberapa menit). Pengguna melihat akun 'checkpoint' di daftar dan melakukan login ulang dengan label sama, sehingga secret_enc baru tersimpan. Run selesai, gotd sempat memperbarui salt/DC, lalu UpdateSecret menulis kembali sesi lama. Bila sesi lama sudah dicabut, akun kembali tidak sah dan login ulang pengguna hilang.
- Saran perbaikan: UpdateSecret dengan kondisi optimistik, misalnya `WHERE id=$1 AND secret_enc = $old` (atau kolom versi/updated_at yang dibaca saat Acquire).
- Verifikasi: Saya mencoba membantah temuan ini tetapi tidak berhasil: race-nya memang ada di kode sekarang. Berkas yang diperiksa adalah E:\Superapp\opini\internal\collect\telegram\telegram.go (baris 131-146), E:\Superapp\opini\internal\accounts\accounts.go (Acquire baris 200-219, UpdateSecret baris 222-231, Upsert baris 98-116) dan E:\Superapp\opini\cmd\opini\cmd_account.go (runAccountAdd).

Alur kegagalannya:
- Collect mengambil sesi lewat Acquire, membuat memStorage dari sesi itu, lalu menjalankan gotd selama beberapa menit.
- Di akhir run, bila st.snapshot() menunjukkan changed=true, Collect memanggil UpdateSecret(lease.ID, ...). Query-nya adalah `UPDATE accounts SET secret_enc = $2 WHERE id = $1`, tanpa kolom versi dan tanpa compare-and-swap.
- Acquire tidak menahan lock sepanjang run. `FOR UPDATE SKIP LOCKED` hanya berlaku selama satu statement.
- `opini account add` dengan label yang sama menjalankan Upsert, yaitu `ON CONFLICT DO UPDATE SET secret_enc=..., status='aktif'`, dengan id yang sama. Perintah ini tidak memeriksa apakah akun sedang dipakai, padahal ia memang menyatakan "sesi akan diganti dengan login baru".
- Akibatnya, bila login ulang selesai di tengah run, UpdateSecret di akhir run menimpanya dengan sesi lama. Isi yang ditimpa juga mencakup api_id/api_hash lama.

Kondisi changed=true hampir pasti terpenuhi. gotd memanggil StoreSession saat koneksi dibuat (salt, DC, config), dan memStorage menandai changed setiap kali datanya berbeda. Path ini juga tetap jalan ketika run berakhir dengan galat auth, karena UpdateSecret dipanggil sebelum classify. Selain itu, classify/markStatus bisa menimpa status 'aktif' hasil Upsert menjadi checkpoint.

Alasan severity rendah:
1. Jendela race-nya sempit. Login ulang interaktif (OTP) harus selesai tepat saat ada run Telegram yang sedang berjalan.
2. Skenario "akun checkpoint terlihat di daftar padahal run masih memakainya" praktis butuh dua proses, misalnya server dan CLI. Dalam satu proses, sem membatasi satu sesi aktif, dan run yang terkena galat auth langsung berhenti.
3. Login baru di Telegram tidak mencabut sesi lama. Dalam banyak kasus sesi lama yang tertulis kembali masih sah, jadi dampaknya hanya login ulang yang terbuang.
4. Kerusakan hanya terjadi bila sesi lama memang sudah dicabut. Itu pun bisa dipulihkan dengan menjalankan `account add` sekali lagi, dan tidak ada kebocoran data.

Perbaikan yang diusulkan (UPDATE bersyarat `WHERE id=$1 AND secret_enc=$old`, atau memakai kolom versi) memang tepat.

## [P/K-01] Geoparse (syarat M1) belum ada, padahal chart Peta provinsi diklaim 'terisi live' (sedang)
- File: internal/search/stats.go:275
- Detail: PROMPT §6 M1 bagian Ingest mewajibkan 'Geoparse dengan gazetteer cahyadsn/wilayah beserta aliasnya', dan §5.4B mencantumkan chart 'Peta provinsi' beserta persentase yang terpetakan. Tabel post_regions memang ada (00001_init.sql:170), tetapi tidak satu pun kode Go yang menulis ke tabel itu (grep post_regions/geoparse/gazetteer di internal/ hanya menemukan migrasi). computeStats hanya menginisialisasi `Regions: map[string]int{}`, sedangkan GeoCoverage tidak pernah diisi. Penyimpangan ini tidak punya ADR. KONSEP menaruh geoparse di M3, tetapi PROMPT lebih tinggi dan menaruhnya di M1, jadi tetap perlu ADR. PROGRESS sudah menulis 'chart live' tanpa catatan ini.
- Skenario: Pencarian 'banjir Jakarta' dengan ratusan berita yang menyebut 'Jakarta Timur'. Event SSE stats selalu mengirim regions={} dan geo_coverage=0, sehingga peta provinsi kosong permanen. Kriteria M1 'Chart terisi live' diklaim padahal satu chart wajib tidak pernah terisi.
- Saran perbaikan: Implementasikan geoparse di ingest (gazetteer wilayah + alias), lalu isi post_regions dan regions/geo_coverage di stats. Kalau ditunda, tulis ADR yang memindahkan geoparse ke M3 dan tampilkan peta dalam state kosong 'Tersedia setelah pengayaan'.
- Verifikasi: Inti temuan benar. docs/PROMPT.md:629 (Ingest M1) mewajibkan "Geoparse dengan gazetteer cahyadsn/wilayah beserta aliasnya". Tidak ada kode Go yang melakukan geoparse atau menulis ke post_regions. Saya grep provinsi/wilayah/region_code/gazetteer di internal/ dan hasilnya hanya migrasi 00001_init.sql:170. stats.go:275 hanya menginisialisasi Regions: map[string]int{}, dan GeoCoverage tidak pernah diisi. Penyimpangan ini juga tidak punya ADR: DECISIONS.md hanya berisi ADR-001 s.d. 012, dan tidak satu pun membahas geo. Daftar "Belum:" di PROGRESS.md:8 pun tidak mencantumkannya.

Ada tiga hal yang melemahkan skenario dan dampaknya:
(1) UI tidak mengklaim peta terisi. hasil.templ:220 merender ChartCard("peta", ..., "Tersedia setelah pengayaan lokasi", false), artinya peta sudah tampil sebagai state kosong yang jujur. Sebagian fix yang diusulkan pun sudah diterapkan.
(2) PROMPT sendiri tidak konsisten. Baris 696 (bagian M3) berbunyi "Chart entitas dan peta aktif", jadi peta aktif memang dijadwalkan di M3, dan "Chart terisi live" di M1 bisa ditafsirkan tidak mencakup peta.
(3) regions={} dan geo_coverage=0 sesuai kontrak sementara di docs/tasks/w2-kontrak.md:63.

Jadi tidak ada bug runtime dan tidak ada klaim palsu di UI. Yang tersisa adalah celah kepatuhan spesifikasi: syarat ingest M1 (geoparse) belum ada, ADR penundaannya tidak ada, dan PROGRESS tidak mencatatnya. Karena itu severity saya turunkan dari tinggi ke sedang.

## [P/K-02] Dua klien River dengan set worker berbeda di satu DB: rescuer milik leader membuang job yang kind-nya tak ia kenal (tinggi)
- File: internal/jobs/gpu_worker_gpu.go:170
- Detail: opini.exe (NewClientWith, client.go:202-211, RescueStuckJobsAfter 15 menit) hanya mendaftarkan collect/thumbs/enrich/linkresolve. opini-gpu (startGPU) hanya mendaftarkan sentiment. Keduanya ikut pemilihan leader River di DB yang sama, dan maintenance JobRescuer hanya berjalan di leader. River v0.51.2 internal/maintenance/job_rescuer.go:339-343: bila WorkUnitFactoryFunc(job.Kind)==nil, rescuer mencatat 'Attempted to rescue unhandled job kind, discarding' lalu MEMBUANG job itu. Aturan GPU satu pemilik terpenuhi untuk eksekusi, tetapi pemulihan job GPU bergantung pada proses mana yang kebetulan menjadi leader.
- Skenario: opini-gpu terkena OOM-kill (mem_limit 4g) atau di-`docker stop` oleh `e2e --gpu` saat memproses job sentiment. Job tertinggal berstatus running, dan leader saat itu opini.exe. Setelah 15 menit rescuer opini.exe men-discard job tersebut, sehingga ≤256 post tidak pernah berlabel dan kartunya selamanya menampilkan 'sentimen menyusul'. Kebalikannya juga terjadi: bila opini-gpu menjadi leader dan opini.exe crash saat job collect, job collect yang macet ikut di-discard.
- Saran perbaikan: Daftarkan worker stub untuk semua kind di kedua klien (stub yang men-snooze/menolak di proses yang salah), atau atur rescuer/leader agar hanya satu klien yang mengenal semua kind. Tambahkan test integrasi job sentiment yang macet.
- Verifikasi: Temuan ini terbukti. Saya sudah mencoba membantahnya, tetapi kode sekarang dan River v0.51.2 mendukung setiap langkahnya.

(1) Kedua klien berbagi DB yang sama. opini.exe memakai `NewClientWith` (client.go:196-211) dan hanya mendaftarkan worker collect, thumbs, enrich, dan linkResolve, dengan `RescueStuckJobsAfter` 15 menit. opini-gpu memakai `startGPU` (gpu_worker_gpu.go:169-178) dan hanya mendaftarkan sentimentWorker, tanpa `RescueStuckJobsAfter`, sehingga berlaku default 1 jam. Container opini-gpu tersambung ke Postgres yang sama lewat host.docker.internal:5433 (deploy/docker-compose.yml:60-69). Keduanya juga memakai schema default yang sama.

(2) Di River v0.51.2, client.go:951-1025 menjalankan elector dan layanan maintenance pada setiap klien yang punya Queues, kecuali `LeaderElectionDisabled` di-set, dan kode ini tidak men-set-nya. `WorkUnitFactoryFunc` milik rescuer hanya membaca `config.Workers.workersMap` milik klien itu sendiri.

(3) internal/maintenance/job_rescuer.go:338-343 berperilaku sesuai klaim. Bila `WorkUnitFactoryFunc(job.Kind)` mengembalikan nil, rescuer langsung mengembalikan `jobRetryDecisionDiscard`, lalu `runOnce` (baris 271-274) menyimpan job dengan state discarded. Jalur ini tidak memeriksa timeout per-kind maupun sisa attempt.

(4) Job running yang macet memang bisa terjadi. e2e/gpu.go:46 menjalankan `docker stop` pada container GPU. Grace period default docker adalah 10 detik, padahal `c.Stop` diberi timeout 15 detik dan job sentiment boleh berjalan sampai 2 menit. Akibatnya proses bisa di-SIGKILL di tengah job, dan job tertinggal berstatus running. OOM-kill karena `mem_limit` 4g memberi hasil yang sama. Klien GPU yang baru tidak mengambil ulang job yang berstatus running.

(5) Tidak ada jaring pengaman. Saya tidak menemukan backfill atau sweeper yang mengantrekan ulang post tanpa label sentimen (grep backfill dan "sentiment IS NULL" tidak memberi hasil). Jadi bila opini.exe sedang menjadi leader, job sentiment yang macet di-discard setelah 15 menit dan post-nya tetap 'sentimen menyusul' selamanya.

Arah kebalikannya juga terjadi. Bila opini-gpu menjadi leader, job collect, thumbs, enrich, atau linkresolve yang macet di-discard setelah 1 jam, bukan di-retry.

Saya menilai severity tinggi karena pemicunya operasi rutin (docker stop di e2e, OOM), data hilang tanpa tanda, dan hasilnya bergantung pada proses mana yang kebetulan menjadi leader. Tidak ada korupsi data. Yang terjadi adalah job yang hilang secara permanen.

## [P/K-04] Bukti 'Mode Riset tanpa duplikat' sebagian tautologis dan mengecualikan kasus yang relevan (rendah)
- File: cmd/opini/cmd_riset.go:150
- Detail: (1) Query duplikat (platform, native_id) pasti 0 karena posts punya UNIQUE(platform,native_id). (2) Untuk portal, native_id = NativeID(news.CanonicalURL(link)) (portal.go:324-331) dan canonical_url diisi dari Canonicalize(it.URL), jadi query 'Duplikat URL kanonik' setara dengan (1). URL kanonik sebenarnya (rel=canonical/og:url) datang dari enrich:article, padahal riset-bukti sengaja hanya menjalankan antrean collect. (3) Near-dup MinHash menemukan 13 pasangan / 11 klaster Jaccard ≥0,8, tetapi didefinisikan ulang sebagai 'bukan duplikat', dan dup_cluster_id tidak diisi pipeline. (4) Cek 'di luar rentang' hanya untuk presisi exact/relative, sehingga 580 item presisi 'day' dan 2 item tanpa tanggal tidak diperiksa. Klaim RISET-BUKTI '1.196 item unik tanpa duplikat' dengan demikian hanya didukung secara bermakna oleh cek judul identik.
- Skenario: Artikel yang sama muncul dengan dua URL berbeda di satu portal (mis. versi amp/parameter yang lolos Canonicalize, atau sindikasi Antara ke portal lain dengan judul sedikit berbeda). Keduanya lolos (1) dan (2) karena native_id berbeda, dan near-dup-nya dihitung sebagai 'klaster'. Bukti tetap menulis 0 duplikat dan kriteria M1 dianggap terbukti.
- Saran perbaikan: Jalankan enrich_article dalam bukti (canonical_url sebenarnya) atau cek duplikat pada URL kanonik hasil enrich. Isi dup_cluster_id di pipeline dan laporkan item unik setelah dedup klaster. Sertakan item presisi 'day' dalam cek rentang (dengan toleransi 1 hari), lalu perbarui teks klaim di RISET-BUKTI.md.
- Verifikasi: Saya mencoba membantah keempat poin temuan, dan semuanya tetap berlaku pada kode sekarang. (1) Migrasi internal/store/migrations/00001_init.sql:136 memasang UNIQUE (platform, native_id), dan upsert.go memakai ON CONFLICT (platform, native_id). Karena itu query 'Duplikat (platform, native_id)' di cmd_riset.go pasti mengembalikan 0 baris (tautologis). (2) Untuk portal, portal.go:324-331 membentuk native_id = NativeID(news.CanonicalURL(link)) dengan URL = canon. Di upsert.go:382 canonical_url diisi Canonicalize(it.URL), yaitu normalisasi yang hampir identik (beda hanya pada daftar parameter pelacak dan path "/"). Untuk YouTube, canonical_url = watch?v=<id>, juga turunan dari native_id. Jadi cek 'Duplikat URL kanonik' praktis setara dengan cek (1). URL kanonik sebenarnya (rel=canonical) baru ditulis oleh jobs/media.go:135-140 (enrich). Padahal runRisetBukti sengaja hanya menjalankan QueueCollect (ada komentar eksplisit soal ini). (3) printEvidence mencetak 13 pasangan / 11 klaster near-dup sebagai 'bukan baris ganda', dan dup_cluster_id tidak pernah diisi kode Go mana pun (grep hanya menemukannya di migrasi). (4) Cek rentang dibatasi IN ('exact','relative'), sehingga 580 item 'day' dan 2 item 'unknown' tidak diperiksa. Skenario dua URL berbeda untuk artikel yang sama (amp, host m., atau sindikasi dengan judul sedikit beda) memang lolos cek (1) dan (2) lalu terhitung unik. Dengan begitu klaim '1.196 item unik tanpa duplikat' di bagian awal RISET-BUKTI.md memang hanya ditopang secara bermakna oleh cek judul identik. Severity saya turunkan ke rendah karena tiga alasan: ini kelemahan kekuatan bukti/dokumentasi, bukan bug runtime yang merusak data; RISET-BUKTI.md sendiri sudah mengungkap poin (3) dan (4) di bagian 'Catatan & batasan'; dan jumlah near-dup (13 pasangan) tidak cukup untuk menurunkan hasil di bawah ambang 1.000 item.

## [P/K-05] Penyimpangan kanal berita tanpa ADR: GNews dilewati di mode Riset dan GDELT/GNews ditunda 6 s, dengan merujuk ADR-008 yang menyatakan sebaliknya (rendah)
- File: internal/search/service.go:291
- Detail: planRuns melewati gnews di mode Riset bila portal terdaftar, dengan komentar '(ADR-008)'. CreateSession (baris 423-428) menjadwalkan job gdelt/gnews PelengkapDelay=6 s kemudian di SEMUA mode bila ada portal. ADR-008 di DECISIONS.md justru menulis 'kanal news menjalankan ketiganya paralel (portal + gdelt + gnews); kartu diurutkan portal > gdelt > gnews'. §5.4C menempatkan GDELT sebagai prioritas 1. Kedua perubahan tidak tercatat di ADR mana pun (CLAUDE.md: penyimpangan → ADR).
- Skenario: Pada sesi Cepat, kartu GDELT/GNews baru mulai dikoleksi ≥6 s setelah submit. Pada sesi Riset, Google News tidak pernah dipanggil sama sekali, padahal §5.4C menjadikannya sumber nomor 2. Peninjau yang membaca ADR-008 akan mengira ketiganya berjalan paralel.
- Saran perbaikan: Tambahkan ADR baru (atau amandemen ADR-008) yang mencatat penundaan 6 s, pelewatan GNews di Riset beserta buktinya (27 judul ganda percobaan 1), dan konsekuensinya. Perbaiki komentar kode agar merujuk ADR yang benar.
- Verifikasi: Temuan ini benar: kode dan dokumen keputusan memang tidak cocok. Namun ini penyimpangan dokumentasi/proses, bukan bug saat program berjalan, jadi severity diturunkan menjadi rendah.

Bukti di kode (E:\Superapp\opini\internal\search\service.go):
- Baris 291-295: planRuns melewati gnews bila `req.Mode == ModeRiset && col == "gnews" && risetSkipGNews()`. Komentarnya merujuk "(ADR-008)". risetSkipGNews (baris 310-313) hanya mengecek `collect.Get("portal")`, artinya apakah collector portal terdaftar.
- Baris 336-337: `PelengkapDelay = 6 * time.Second`.
- Baris 399-428: komentarnya juga merujuk "ADR-008". Bila plan memuat run portal yang tidak gagal, setiap job gdelt/gnews diberi `ScheduledAt = now+6s`. Ini berlaku di semua mode, termasuk Cepat.

Bukti di dokumen (E:\Superapp\opini\docs\DECISIONS.md, baris 54):
- ADR-008 tertulis "kanal news menjalankan ketiganya paralel (portal + gdelt + gnews); kartu diurutkan portal > gdelt > gnews". Penundaan 6 s maupun pelewatan GNews di Riset tidak disebut di ADR mana pun (ADR-001 s.d. ADR-012).
- CLAUDE.md baris 45 mewajibkan setiap penyimpangan dari KONSEP/PROMPT dicatat sebagai ADR di docs/DECISIONS.md.
- Pelewatan GNews di Riset sudah diberi alasan di docs/RISET-BUKTI.md (baris 17 dan 155-158, termasuk 27 judul ganda pada percobaan 1). Tetapi dokumen itu bukan ADR. Penundaan 6 s sama sekali tidak terdokumentasi di luar komentar kode.

Mengapa severity rendah:
- Perilakunya disengaja dan beralasan: carousel diisi kartu bergambar dari portal lebih dulu, dan baris ganda dari GNews dihindari.
- Tidak ada kehilangan data atau crash. Kartu GDELT/GNews tetap terkumpul, hanya mulai 6 s lebih lambat di sesi Cepat.
- Klaim bahwa "Google News tidak pernah dipanggil" di sesi Riset benar selama portal terdaftar. Ini keputusan desain yang sudah punya bukti, bukan kegagalan.
- Dampak nyatanya hanya dua: komentar kode menyesatkan peninjau, dan aturan "penyimpangan → ADR" di CLAUDE.md dilanggar.

Perbaikan yang disarankan temuan (amandemen ADR-008 atau ADR baru) sudah tepat.

## [P/K-06] Cek E2E 'href = URL mentah collector' tidak membuktikan URL asli yang benar untuk sumber berita utama (rendah)
- File: internal/e2e/rawurl.go:115
- Detail: Kriteria M1: 'Setiap Buka Sumber/Tonton mengarah ke URL asli yang benar (E2E memeriksa href)'. (1) URL pembanding dihasilkan oleh parser produksi yang SAMA (news.ParseGDELT/ParseGNews/youtube.Parse atas testdata), sehingga regresi di parser (mis. youtube.Parse kehilangan ?v=) membuat href dan 'mentah' sama-sama salah lalu tetap lulus; hanya regresi di upsert yang tertangkap. (2) Item portal di fixture hanya XSSItem() (fixture.go:104). Parser portal, sumber berita utama menurut ADR-008 dan satu-satunya sumber berita di bukti Riset, tidak pernah dicek href-nya; 'news 24' berasal dari gdelt/gnews. (3) Di --live cek ini dilewati seluruhnya.
- Skenario: Perubahan di portal.ParseHTML atau di news.CanonicalURL membuang path artikel detik/kompas, sehingga href kartu menunjuk ke halaman indeks. E2E fixture tetap 25/25 lulus karena tidak ada kartu portal selain XSS. Pada youtube.Parse yang rusak, href dan 'mentah' sama-sama salah dan cek tetap lulus.
- Saran perbaikan: Tambahkan fixture HTML portal ke fixture.Load dan bandingkan href dengan URL yang ditulis tangan (golden) per item, bukan keluaran parser saat runtime. Contoh: daftar ekspektasi watch?v=<id> untuk YouTube dan URL artikel untuk portal.
- Verifikasi: Secara faktual temuan ini benar untuk cek E2E-nya sendiri, tetapi skenario "regresi lolos tanpa terdeteksi" sebagian besar terbantah oleh unit test yang ada.

Yang terkonfirmasi:
(1) fixtureRawURLs (rawurl.go:38) membangun pembanding dari fixture.Load, yang memanggil parser produksi news.ParseGDELT, news.ParseGNews dan youtube.Parse atas testdata. Jadi oracle-nya berasal dari kode yang diuji, dan compareRawURLs hanya bisa menangkap selisih antara keluaran parser dan href kartu (upsert/render), bukan kesalahan parser.
(2) Collector "portal" di fixture.Load hanya berisi XSSItem() dengan URL .invalid. testdata/portal/*.html (detik, kompas, antara, republika, sindonews) tidak pernah dimuat ke E2E. pass() hanya mensyaratkan per["news"]>0, dan syarat itu terpenuhi oleh item gdelt/gnews. Akibatnya href kartu dari portal.ParseHTML tidak pernah dicek E2E.
(3) checkRawURLs langsung return bila e.opt.Live.

Kriteria docs/PROMPT.md:641 ("E2E memeriksa href") memang hanya terpenuhi sebagian.

Yang membantah dampaknya:
- Regresi youtube.Parse yang membuang ?v= tertangkap oleh internal/collect/youtube/ytdlp_test.go:41, yang memakai golden "https://www.youtube.com/watch?v=Gm8OTGW3-QU". Regresi itu juga tertangkap oleh internal/e2e/rawurl_test.go:67, yang mengharuskan URL mentah YouTube = "https://www.youtube.com/watch?v="+id.
- Regresi portal.ParseHTML yang membuang path artikel kompas tertangkap oleh internal/collect/portal/portal_test.go:105, TestParseSpecifics, yang mencari sufiks path artikel tertentu.
- Regresi di tahap setelah parser (upsert/CanonicalURL saat ingest) tetap tertangkap E2E untuk berita gdelt/gnews dan YouTube.

Yang tersisa adalah celah cakupan E2E untuk jalur portal. Regresi di tahap upsert/render yang hanya mengenai item portal tidak terdeteksi E2E. Ditambah lagi, oracle-nya bergantung pada parser. Celah ini nyata tetapi dampaknya rendah, bukan sedang.

## [P/K-07] Jalur Riset YouTube/portal dipicu oleh besarnya Limit, bukan oleh mode: mode Cepat dengan slider >100 memakai jalur Riset (sedang)
- File: internal/collect/youtube/ytdlp.go:203
- Detail: `riset := req.Limit > maxLimit` (100) mengganti `ytsearch<N>` dengan 4 pencarian /results berurutan (--playlist-end hingga 1000). Portal juga memakai paging dalam hingga 60 halaman bila Limit per portal ≥ DeepLimit 100. Slider target di form Cepat mengizinkan 10–2000 (pages.templ:141), dan normalize hanya membatasi ke MaxTarget. §5.4C mewajibkan YouTube mode Cepat = `ytsearch20 --flat-playlist -J` (50–200 per kanal), dan Capabilities tetap melaporkan DateFilter=false walau jalur Riset memakai filter tanggal unggah.
- Skenario: Pengguna memilih mode Cepat dengan target YouTube 300 dan berita 600. YouTube menjalankan 4 proses yt-dlp berurutan (masing-masing hingga 300 hasil halaman pencarian) dan tiap portal melakukan paging dalam hingga 60 halaman (1 req/dtk). Sesi 'Cepat' berjalan bermenit-menit di priority 1 dan menahan pencarian interaktif lain.
- Saran perbaikan: Teruskan mode sesi ke collect.Request (atau flag Deep) dan aktifkan jalur Riset hanya untuk mode Riset. Batasi slider/target Cepat sesuai §5.4A, dan laporkan date_filter_supported sesuai jalur yang dipakai.
- Verifikasi: Temuan ini terkonfirmasi pada kode sekarang. Pemilihan jalur ditentukan oleh besarnya Limit, bukan oleh mode sesi.

Alur yang terjadi:
1. Slider target di pages.templ:141 bernilai 10–2000 untuk semua mode. Tidak ada JS yang membatasinya saat mode Cepat dipilih.
2. normalize (service.go:253) hanya meng-clamp target ke [MinTarget, MaxTarget=2000]. applyRisetTargets langsung return bila mode bukan Riset, jadi target Cepat 300 lolos apa adanya.
3. jobs/collect.go:168-172 memakai limit = r.Target dan membentuk collect.Request tanpa field mode.
4. ytdlp.go:203 menghitung `riset := req.Limit > maxLimit` (100). Untuk YouTube 300 di mode Cepat, RisetArgSets menjalankan 4 proses yt-dlp berurutan ke /results dengan --playlist-end 300 dan approximate_date.
5. Di jalur portal, jobs/portal.go membagi target berita ke 5 portal. Berita 600 berarti 120 per portal, yang melewati ambang DeepLimit 100, sehingga pagesFor memakai paging dalam.
6. Komentar di service.go:47 ("Mode Cepat tidak terpengaruh") dan portal.go:36 ("Cepat tidak melambat") hanya benar untuk target default. Asumsi itu tidak berlaku begitu pengguna menggeser slider.

Hal ini menyimpang dari PROMPT §5.4 (Cepat sekitar 50–200 per kanal, YouTube `ytsearch20`). Capabilities juga tetap melaporkan DateFilter=false padahal jalur Riset memakai filter tanggal unggah.

Bagian skenario yang dilebih-lebihkan: untuk berita 600, jumlah halaman per portal kira-kira ceil(120/PerPage)+3, yaitu sekitar 9–15 halaman, bukan 60. Batas 60 baru mendekati bila target Cepat 2000 (400 per portal). Paging juga berhenti lebih awal begitu hasil keluar dari rentang tanggal.

Dampaknya berupa lambat dan beban, bukan korupsi data. Pengguna sendiri yang meminta target besar. Karena itu severity sedang sudah tepat.

## [P/K-09] Cek VRAM dilompati diam-diam bila nvidia-smi gagal, padahal §2.3 mewajibkan menunda (rendah)
- File: internal/jobs/gpu.go:198
- Detail: checkVRAM: bila FreeVRAM mengembalikan galat, hasilnya 'cek VRAM gagal, dilanjutkan tanpa cek' dan return nil. §2.3: 'Cek VRAM bebas sebelum setiap batch, dan tunda kalau kurang dari kebutuhan + 500 MB'. Saat VRAM tidak dapat diketahui, kode memilih melanjutkan, bukan menunda.
- Skenario: nvidia-smi di container gagal (driver sedang reset/TDR di Windows, timeout, atau kapabilitas utility hilang setelah perubahan compose) saat Ollama/desktop memakai sebagian besar dari 8 GB VRAM. Sesi ORT tetap dibuat dan batch dijalankan, lalu CUDA OOM atau sysmem fallback memperlambat desktop. Pengamanan yang diwajibkan tidak bekerja.
- Saran perbaikan: Perlakukan galat FreeVRAM sebagai ErrVRAMKurang (snooze), mungkin dengan batas percobaan dan log WARN, bukan melanjutkan tanpa cek.
- Verifikasi: Perilaku yang dilaporkan memang ada di kode sekarang. Di internal/jobs/gpu.go:196-199, checkVRAM mengembalikan nil saat FreeVRAM gagal, jadi pemeriksaan "tunda kalau kurang" tidak berjalan. Dengan begitu, sesi ORT tetap dibuat (classifier(), baris 215) dan batch tetap diproses (baris 210). Ini terjadi setiap kali nvidia-smi gagal: timeout 5 detik (gpu_worker_gpu.go:69), biner hilang, atau output tidak bisa di-parse. Sementara itu, PROMPT.md:69 mewajibkan cek sebelum setiap batch dan menunda bila kurang. Kode memilih jalan fail-open, jadi pengaman ini tidak bekerja tepat pada saat kondisi VRAM tidak bisa diketahui.

Beberapa hal yang melemahkan temuan ini:
(1) Klaim "diam-diam" tidak tepat, karena kegagalan dicatat lewat log Warn dan perilaku ini sengaja didokumentasikan di komentar field FreeVRAM ("galat = dicatat lalu dilanjutkan").
(2) Dockerfile.gpu:58 sudah memasang NVIDIA_DRIVER_CAPABILITIES=compute,utility, sehingga kegagalan nvidia-smi biasanya hanya sesaat (TDR atau timeout), bukan permanen.
(3) Sebelum sesi dibuat, BeforeSession lebih dulu meng-unload Ollama. Sesi biasanya juga sudah dipanaskan saat worker start, sehingga per batch hanya perlu alokasi kecil (sekitar 300 MB).
(4) Bila VRAM benar-benar penuh, akibat yang paling mungkin adalah CUDA OOM: job gagal lalu di-retry (MaxAttempts 5) tanpa kerusakan data. Sysmem fallback pun diwajibkan mati di SETUP-MANUAL.md.

Kesimpulannya, skenario ini bisa terjadi, tetapi butuh dua kondisi bersamaan, yaitu nvidia-smi gagal dan VRAM sedang sempit, dan dampaknya terbatas. Karena itu severity-nya rendah. Perbaikan yang wajar adalah men-snooze job saat galat, dengan batas jumlah percobaan supaya tidak macet permanen.

## [P/K-10] sha256 sprite Lucide di VERSIONS.md tidak lagi cocok dengan aset yang dilayani (rendah)
- File: docs/VERSIONS.md:51
- Detail: VERSIONS.md mencatat c6b4c805… untuk lucide-sprite-1.84.0.svg. Setelah subset, web/static/vendor/lucide-sprite-1.84.0.svg ber-sha256 069fa46fb22eef0d3207ead289d4c2c6e33463dfcdd7b96a5057cd67051391d7. Hash lama kini milik internal/tools/spritesubset/testdata/. Aset turunan dengan nama berkas versi upstream tidak tercatat (CLAUDE.md: VERSIONS mencatat sha256 aset JS/font/aset vendor).
- Skenario: Audit integritas aset vendor membandingkan sha256 berkas yang di-embed dengan VERSIONS.md dan mendapati tidak cocok, sehingga aset dianggap dimodifikasi tanpa catatan. Sebaliknya, modifikasi sprite yang tidak sah juga tidak bisa dideteksi dari catatan.
- Saran perbaikan: Tambahkan baris VERSIONS untuk subset (sha256 069fa46f…, sumber = sprite penuh c6b4c805… + `go run ./internal/tools/spritesubset`), dan tandai baris lama sebagai sumber testdata.
- Verifikasi: I checked the hashes myself, and they match the claim. The served file web/static/vendor/lucide-sprite-1.84.0.svg has sha256 069fa46fb22eef0d3207ead289d4c2c6e33463dfcdd7b96a5057cd67051391d7. docs/VERSIONS.md:51 only records c6b4c805..., which belongs to internal/tools/spritesubset/testdata/lucide-sprite-1.84.0.svg, the full upstream source.

Because both files have the same name, someone checking the embedded asset against VERSIONS.md would get a mismatch. VERSIONS.md has no row for the derived subset asset, which goes against CLAUDE.md:39 (record the sha256 of vendor assets).

Part of the failure scenario is overstated. internal/tools/spritesubset/main.go pins srcSHA = c6b4c805... and has a -check mode that fails when the committed subset differs from the regenerated one. So an unauthorized change to the sprite can still be detected deterministically through that tool, just not from VERSIONS.md. The impact is limited to documentation and audit tracking, with no effect at runtime or on security. Severity: rendah.

## [P/K-11] Pengaman 'tolak DB utama' riset-bukti mudah terlewati (cek substring ':5433/') (rendah)
- File: cmd/opini/cmd_riset.go:49
- Detail: Pengaman hanya menolak URL yang memuat ':5433/'. URL DB utama tanpa path atau dengan bentuk lain (mis. `postgres://opini:x@127.0.0.1:5433?sslmode=disable`, atau DSN key=value `host=127.0.0.1 port=5433 ...` yang diterima pgx) lolos. Perintah lalu menjalankan MigrateUp, membuat sesi riset, dan menulis ribuan post ke DB utama. §2.8: test selalu memakai container/volume opini-test-*.
- Skenario: `opini riset-bukti --db "host=127.0.0.1 port=5433 user=opini dbname=opini"`: guard lolos, lalu migrasi dan sekitar 1.200 post uji serta sesi riset masuk ke DB utama, sehingga mencemari data produksi.
- Saran perbaikan: Parse URL dengan pgx.ParseConfig lalu tolak bila Port==5433 atau bila host:port = cfg.DBURL utama. Lebih aman lagi: wajibkan nama DB/kontainer berawalan opini-test.
- Verifikasi: Temuan ini benar ada di kode sekarang. Di cmd/opini/cmd_riset.go:49, satu-satunya pengaman adalah `strings.Contains(*dbURL, ":5433/")`. Setelah itu, URL diteruskan ke store.Open (internal/store/store.go:23, `pgxpool.ParseConfig`) dan ke store.MigrateUp. pgx menerima URL tanpa path, misalnya `postgres://opini:pw@127.0.0.1:5433?sslmode=disable`; bila dbname tidak diisi, nama DB default ke nama user, yaitu `opini`, sama dengan DB utama. pgx juga menerima DSN key=value seperti `host=127.0.0.1 port=5433 user=opini dbname=opini`. Kedua bentuk ini tidak memuat ":5433/", jadi pengaman terlewati. DB utama memang di 127.0.0.1:5433 (deploy/docker-compose.yml:30, internal/config/config.go:57). Bila --sid kosong, perintah lalu menjalankan MigrateUp, membuat sesi riset, dan menjalankan worker collect yang menulis post ke DB utama. Alias seperti host.docker.internal:5433 tanpa '/' juga lolos. Severity tetap rendah karena kegagalan butuh salah input operator pada perintah dev/bukti yang dijalankan manual, bukan jalur yang terpapar ke luar. Selain itu, migrasi di DB utama kemungkinan besar no-op karena sudah berjalan. Dampaknya terbatas pada data uji (satu sesi riset dan post hasil collect) yang tercampur ke DB utama, tanpa kehilangan data.

## [F/P-1] Target Riset berlaku penuh untuk SETIAP run varian, sehingga yt-dlp dan paging portal berlipat 9× tanpa batas global (sedang)
- File: internal/search/service.go:48
- Detail: applyRisetTargets menaikkan targets[news]=2000 dan targets[youtube]=1500 per kanal. jobs/collect.go:168 memakai `limit := r.Target` untuk setiap collection_run, padahal planRuns membuat satu run per (kanal × varian × collector) dan MaxVariants=8. Akibatnya setiap run varian YouTube menjalankan RisetArgSets: 4 proses yt-dlp berurutan dengan --playlist-end sampai 1000. Setiap run portal juga mendapat Limit 400 per portal (paging dalam sampai 60 halaman). Antrean collect punya 6 slot, jadi sampai 6 proses Python yt-dlp bisa jalan bersamaan. Tidak ada semafor yt-dlp di paket youtube. Bukti di RISET-BUKTI.md (2m10s, 1.196 item) dibuat tanpa varian, jadi skenario ini belum pernah diukur.
- Skenario: Sesi Riset 'banjir' 7 hari, kanal news+youtube, 8 varian dicentang. Hasilnya 9 run youtube × 4 pencarian = 36 pemanggilan yt-dlp (masing-masing sampai ±50 permintaan lanjutan ke YouTube), dengan sampai 6 python.exe bersamaan (±100 MB/proses ditambah parsing JSON). Ada juga 9 run portal × ≤43–60 halaman per portal. Di laptop dengan RAM sempit, RAM dan CPU habis. YouTube berisiko membalas 'Sign in to confirm you're not a bot', dan blokir IP itu ikut mematikan YouTube di mode Cepat.
- Saran perbaikan: Terapkan kedalaman Riset hanya pada query utama, atau bagi target Riset dengan jumlah varian (mis. limit = max(DefaultTargets, RisetTargets/(1+len(variants)))). Tambahkan semafor global yt-dlp per proses (mis. 2) di youtube.YtDlp.Collect. Ulangi riset-bukti dengan varian untuk mengukurnya.
- Verifikasi: The core mechanism is confirmed in the current code, but several parts of the finding are overstated.

What I confirmed:
- In Riset mode, applyRisetTargets raises targets[youtube] to 1500 and targets[news] to 2000 (MaxTarget). This happens in both normalize and CreateSession (service.go:51-60, 255, 360).
- planRuns creates one run per (channel × ['' + variants] × collector) (service.go:270-303). MaxVariants=8, so youtube gets up to 9 runs.
- loadRun reads ss.targets ->> platform, which is the per-channel target and is not divided by the number of variants. collect.go:168 then uses it directly as Limit.
- In ytdlp.go:203-206, Limit 1500 > maxLimit 100 sets riset=true, so each run executes RisetArgSets: 4 yt-dlp processes in sequence with --playlist-end min(1500,1000)=1000. That gives 9 × 4 = 36 yt-dlp calls.
- The collect queue has MaxWorkers 6 (args.go:22). There is no semaphore or limiter for yt-dlp in the youtube package. The only global limiters are gdeltLimiter, the per-site portal limiter, and the telegram sem. Nothing in the UI or the validation prevents variants in Riset mode. So up to 6 yt-dlp processes can run at once, and YouTube bot detection (classifyErr -> ErrBanned) is a realistic risk that can also affect Cepat mode on the same IP.

What is overstated:
1. The portal side is fairly safe. Each portal site has its own limiter, and it is shared across concurrent runs if the collector is registered once. Collect stops as soon as a page yields no new in-range items. On a 7-day range, paging ends long before 43-60 pages, so the "9 × ≤60 pages" multiplier is not realistic.
2. "RAM/CPU habis" (RAM and CPU exhausted) is exaggerated. 6 Python processes at about 100 MB each comes to about 600 MB, which is heavy but not catastrophic. Actual YouTube search lists also stop at about 250-550 results, not 1000.
3. Giving each variant full depth may be partly a deliberate design choice, since variants are separate queries.

Overall this is a real performance and rate-limit risk for YouTube, not a correctness bug. It belongs at sedang (medium) severity, not tinggi (high).

## [F/P-2] Job Riset yang panjang memonopoli 6 slot antrean collect dan limiter portal bersama, sehingga mode Cepat ikut lambat (sedang)
- File: internal/jobs/args.go:22
- Detail: Mode Riset hanya membedakan Priority (3 vs 1). Prioritas River menentukan urutan fetch, tidak menghentikan job yang sedang berjalan. Job Riset berdurasi menit: YouTube 4 yt-dlp berurutan, portal menunggu limiter 1 req/s per portal. news.Limiter adalah reservasi FIFO per instance portal.Collector yang dibagi semua run (collector terdaftar sekali di jobs/client.go:49). Run Cepat dengan 3 halaman per portal harus bergiliran dengan semua run Riset yang sedang mem-paging portal yang sama.
- Skenario: Pengguna A menjalankan sesi Riset dengan varian. Pengguna B (atau tab lain) membuat sesi Cepat. Keenam slot collect masih terisi job Riset, jadi job Cepat B baru mulai setelah salah satu selesai (bisa 1–4 menit). Setelah mulai, setiap halaman portal B menunggu giliran di belakang k run Riset (≈k detik per halaman, bukan 1 detik). Carousel Cepat yang biasanya terisi dalam beberapa detik jadi menunggu menit.
- Saran perbaikan: Pisahkan antrean (mis. QueueCollectRiset dengan MaxWorkers 2–3) dari antrean collect Cepat. Beri limiter portal jalur prioritas, atau limiter terpisah dengan kuota untuk run Cepat.
- Verifikasi: I couldn't refute it: the code matches what the finding describes. The delay it predicts is too large, though, and this is a fairness/performance problem rather than broken behaviour.

What the code shows:
(1) Cepat and Riset differ only in Priority. search/service.go:379-382 sets 1 for Cepat and 3 for Riset. Both use the same QueueCollect queue, which has MaxWorkers 6 (jobs/args.go:22, client.go:201-203). River's priority only decides which job is fetched next. It never preempts a job that is already running.
(2) A single portalCollector is registered once per process (jobs/client.go:49, newPortal -> portal.NewMulti). Each portal.Collector has one news.Limiter of 1 req/s (portal.go:91). That limiter hands out FIFO slots when Wait is called (limiter.go:25-33), and every concurrent run shares it.
(3) Riset sets the news target to 2000 (RisetTargets). That works out to about 400 per portal, which is at or above DeepLimit (100), so pagesFor allows up to 60 pages per portal (portal.go:108-116). YouTube Riset runs 4 sequential yt-dlp searches (RisetArgSets). planRuns creates one portal run and one ytdlp run per variant, plus GDELT runs per day (service.go:269-307).

So one Riset session with 2 variants gives 3 long portal runs and 3 long ytdlp runs. Once the GDELT runs drain, those can hold all 6 slots at once, and a new Cepat job waits until one of them finishes. That can take minutes, especially because 3 concurrent portal runs share the limiter, which slows each one about 3x.

Where the finding overstates the impact:
- The limiter alone only adds about k seconds per page. With k Riset runs on the same portal, a Cepat run of 3 pages waits roughly 3k seconds, which is seconds, not minutes.
- Minutes of delay need all 6 slots taken by long jobs at the same time. That takes at least 2 variants or several concurrent Riset sessions.
- While the GDELT Riset runs are still in progress, slots free up about every 5 seconds (global gdeltLimiter), and the Cepat job gets fetched first because of its priority.
- Nothing is lost or corrupted. Cepat only gets slower, which contradicts the design intent stated in the portal.go comment ("Cepat tidak melambat", i.e. Cepat does not slow down).

The scenario is real but conditional, so I rate it medium (sedang), not high (tinggi).

## [F/P-3] Job sentimen di-enqueue ulang untuk SEMUA post batch (termasuk yang sudah berlabel), dan backlog menumpuk saat opini-gpu mati (sedang)
- File: internal/jobs/collect.go:431
- Detail: ingestBatch memanggil enqueueSentiment(ctx, r.SID, pks), dengan pks berisi semua post yang di-upsert, bukan hanya res.IsNew atau yang belum berlabel. Post yang dilihat ulang oleh run varian lain, fan-out GDELT per hari, atau sesi berikutnya dengan topik sama diklasifikasi ulang. Upsert labels memakai DO UPDATE, dan NotifyPostUpdates memicu refresh SSE untuk post itu. Antrean gpu hanya dikonsumsi container opini-gpu yang opsional (DEMO: gpu-up). Selama container mati, job 'available' tidak pernah dibersihkan River dan bertumpuk dengan prioritas sama (1). Begitu GPU menyala, sesi yang sedang dibuka menunggu di belakang backlog lama.
- Skenario: Hari pertama tanpa gpu-up: 20 sesi Cepat/Riset menghasilkan ribuan job sentiment (≤256 pk per job, sebagian besar post yang sama berulang). Hari kedua gpu-up lalu membuka sesi baru: job sesi baru antre FIFO di belakang semua job lama berprioritas 1. Target 'sentimen live ≤15 s' gagal, dan VRAM serta waktu GPU habis untuk melabeli ulang post yang labelnya sudah ada untuk model_version yang sama.
- Saran perbaikan: Enqueue hanya pk yang belum punya label (task='sentiment', model_version saat ini) atau yang teksnya berubah: filter dengan satu query NOT EXISTS sebelum InsertMany. Tambahkan kedaluwarsa job (lewati/selesaikan job yang lebih tua dari X menit atau yang sesinya sudah selesai), atau beri prioritas lebih tinggi untuk sesi yang sedang dibuka.
- Verifikasi: Temuan ini terkonfirmasi di kode sekarang. Di collect.go:365-386, pks berisi setiap post_pk unik yang berhasil di-upsert, baik post baru maupun lama. Lalu baris 431 memanggil d.enqueueSentiment(ctx, r.SID, pks) tanpa penyaring: tidak ada cek res.IsNew dan tidak ada NOT EXISTS terhadap labels. Di gpu.go:92-111, EnqueueSentiment/SentimentJobs memecah pks menjadi job berisi ≤256 post dengan Queue 'gpu' dan Priority 1. Job itu tidak punya UniqueOpts, tidak punya kedaluwarsa, dan tidak punya deadline.

SentimentProcessor.Process (gpu.go:252-340) juga tidak melewati post yang sudah berlabel untuk model_version yang sama. Fungsi itu memuat semua teks, mengklasifikasi semuanya di GPU, lalu menjalankan INSERT ... ON CONFLICT DO UPDATE dan NotifyPostUpdates untuk semua post. Jadi post yang terlihat lagi (run varian lain, sesi berikutnya dengan topik sama) dilabeli ulang dan memicu refresh SSE.

Antrean 'gpu' hanya dikonsumsi oleh opini-gpu, yang memakai build tag gpu dan dinyalakan dengan tasks.ps1 gpu-up. cmd_worker.go menolak antrean gpu di opini.exe. Saya tidak menemukan mekanisme yang membatalkan atau membersihkan job sentiment yang menunggu: tidak ada JobCancel atau DELETE/UPDATE river_job untuk kind sentiment. River tidak menghapus job berstatus available. Karena semua job berprioritas 1, urutannya FIFO menurut scheduled_at/id, sehingga sesi baru antre di belakang backlog lama begitu GPU menyala.

Saya menilai severity sedang, bukan tinggi. Labelnya tetap benar karena upsert-nya idempoten, tidak ada data yang rusak, dan antrean memang terkuras pada akhirnya. Dampaknya ada pada latensi target 'sentimen live', pemborosan waktu dan VRAM GPU, dan SSE berlebih di fitur GPU yang opsional. Besar backlog bergantung pada volume. Angka 'ribuan job' dalam skenario adalah perkiraan, tetapi mekanismenya nyata.

## [F/P-5] HTTP 429/403 dari portal tidak memperlambat limiter bersama, sehingga run varian lain tetap memukul portal 1 req/s (rendah)
- File: internal/collect/portal/portal.go:244
- Detail: fetch memetakan 429 menjadi ErrRateLimit, tetapi c.limiter.Penalize tidak pernah dipanggil (news.Limiter punya Penalize untuk keperluan ini). Di Multi, galat satu portal hanya di-log. Di halaman >1 dengan sent>0, galat ditelan (`return "", nil`). Run lain yang berbagi collector yang sama (varian Riset, sesi lain) terus mengirim permintaan dengan laju penuh ke portal yang sudah meminta berhenti.
- Skenario: Pada sesi Riset dengan 9 run varian, kompas membalas 429 di halaman 12 run pertama. Run itu berhenti diam-diam dan dianggap sukses, sementara 8 run lain langsung meminta halaman 1..N ke kompas tiap detik dan juga mendapat 429/403. Akibatnya portal memblokir IP lebih lama (anti-bot), mode Cepat berikutnya ikut gagal, dan run ditutup 'selesai' tanpa error yang terlihat.
- Saran perbaikan: Pada 429/403 panggil c.limiter.Penalize (mis. Retry-After atau 60 s) dan pasang circuit breaker per portal untuk beberapa menit di tingkat Collector, agar run lain berhenti mencoba portal itu.
- Verifikasi: Kekurangan intinya memang ada, tetapi skenario dampaknya dibesar-besarkan.

Yang terkonfirmasi:
(1) portal.go:244-247 memetakan 429 ke ErrRateLimit dan 403 ke ErrBanned. Tidak ada pemanggilan c.limiter.Penalize di paket portal. Satu-satunya pemanggil Penalize adalah gdelt.go:304. Retry-After juga tidak dibaca.
(2) Collector bersifat singleton. jobs/client.go:49 mendaftarkan newPortal(hc) satu kali, sehingga Limiter tiap portal dipakai bersama oleh semua run dan sesi. Antrean collect punya MaxWorkers 6 (args.go:22).
(3) portal.go:149-151 menelan galat halaman >1 bila sent>0 (`return "", nil`). Multi.Collect (multi.go:106-111, 140-144) hanya me-log galat per portal dan mengembalikan nil bila ada portal lain yang berhasil.
(4) Multi.Failed() tidak pernah dipakai di luar test, jadi galat parsial tidak terlihat dan run ditutup 'selesai'.

Bantahan terhadap skenario: karena limiter dipakai bersama, laju gabungan ke satu portal tetap ≤1 req/s, bukan 1 req/s per run. Klaim "8 run lain meminta halaman 1..N tiap detik" juga tidak tepat. Collector.Collect berhenti pada galat pertama, dan pada halaman 1 galat langsung dikembalikan. Jadi tiap run lain paling banyak mengirim satu permintaan gagal ke portal itu, ditambah run yang sedang paging sampai ia sendiri terkena 429. Untuk 9 varian, tambahannya hanya sekitar belasan permintaan dengan jarak ≥1 detik, bukan banjir. Risiko perpanjangan blokir anti-bot memang ada tetapi kecil. Fakta bahwa galat tidak terlihat adalah masalah observabilitas yang terpisah.

Kesimpulan: tidak ada backoff atau circuit breaker untuk 429/403 pada limiter bersama, dan ini nyata. Dampaknya rendah karena laju sudah dibatasi limiter bersama dan tiap run berhenti pada galat pertama.

## [F/P-6] Mode Riset YouTube menahan semua hasil sampai 4 yt-dlp selesai: tidak ada progres live, dan timeout membuang semuanya (sedang)
- File: internal/collect/youtube/ytdlp.go:210
- Detail: Loop argSets menampung semua item di slice `items`. Item baru dikirim ke `out` setelah keempat pencarian (masing-masing sampai 1000 entri, berurutan) selesai. Tidak ada batas waktu per pencarian, sementara job collect dibatasi collectTimeout 8 menit. Jika batas itu tercapai, ctx.Err() mengembalikan galat dan hasil pencarian yang sudah selesai tidak pernah di-ingest.
- Skenario: Sesi Riset 31 hari dengan query populer, saat CPU sibuk (P-1/P-2: beberapa yt-dlp bersamaan). Setiap pencarian butuh 2–3 menit, jadi total 4 pencarian melewati 8 menit. Job gagal, 3 pencarian yang sudah selesai (±1.500 video) hilang, River mengulang dari awal (MaxAttempts 3) dan beban YouTube berlipat. Selama itu kanal YouTube di UI tetap 0 item.
- Saran perbaikan: Kirim item ke `out` setelah setiap argSet selesai (dedup `seen` dipindah ke luar loop), dan beri tiap pencarian context dengan batas waktu sendiri (mis. collectTimeout/5).
- Verifikasi: The main claim holds for the current code. In internal/collect/youtube/ytdlp.go:208-249, Collect puts the results of all 4 argSets (RisetArgSets: short/medium/long plus relevance, each with --playlist-end up to 1000) into the `items` slice. It runs them one after another with no timeout per search. Nothing is sent to `out` until the loop ends, after markApprox, FilterByDate and dedup. At line 212, if ctx.Err() != nil after any run(), the function returns an error right away and every item already collected is thrown away. No item ever reaches `out`, so the drain/flush in internal/jobs/collect.go:255-285 has nothing to save. In jobs/collect.go:42 the job timeout is collectTimeout = 8 minutes. When it fires, jobTimedOut=true and found==0, so failRun(code "timeout") runs at line 312-316. The run fails even if 3 searches had already finished. The YouTube channel also shows 0 items in the UI until all 4 searches are done, because there is no flush before the end. The live test (live_test.go:33) gives Riset mode a 6-minute timeout, which shows its run time is measured in minutes and sits close to the 8-minute limit, so the scenario is realistic under load. One correction to the finding's scenario: a timeout is NOT retried by River from the start. jobTimedOut leads to failRun/terminal ("JANGAN snooze", line 313), so the claim that the YouTube load multiplies through MaxAttempts 3 is wrong for timeouts. It only applies to a worker shutdown (JobSnooze), which repeats the whole collection. Without the retry amplification, the impact is losing all partial results plus no live progress on a long Riset session. Severity: sedang (medium).

## [F/P-7] Semafor Telegram global (1) ditunggu sambil memegang slot collect dan memakan jatah timeout 8 menit job (sedang)
- File: internal/collect/telegram/telegram.go:95
- Detail: sem berkapasitas 1 diambil di dalam Collect, setelah job River berjalan dan run ditandai 'berjalan'. Setiap run varian Telegram membuka koneksi MTProto sendiri dan mengiterasi semua kanal kurasi (floodLimiter jeda 0,7 s per permintaan). Run yang menunggu sem tetap memegang salah satu dari 6 slot collect, dan waktunya dihitung ke collectTimeout.
- Skenario: Ada 80 kanal kurasi dan sesi dengan 8 varian berkanal telegram, jadi 9 run. Setiap run ±80 search × 0,7 s ≈ 60 s, ditambah connect dan resolve. Run ke-9 menunggu ±8 × 60 s ≥ 8 menit lalu gagal 'melewati batas waktu job'. Sementara itu sampai 5 slot collect lain diam menunggu sem, sehingga portal/YouTube sesi lain tertunda.
- Saran perbaikan: Jika sem sibuk, kembalikan river.JobSnooze (jangan blok), atau gabungkan semua varian menjadi satu run Telegram per sesi (satu koneksi, query per varian per kanal).
- Verifikasi: Mekanismenya ada di kode sekarang, tetapi angka dalam skenario terlalu besar.

Yang terbukti dari kode:
(1) `internal/jobs/collect.go:158` menandai run 'berjalan' sebelum `c.Collect` dipanggil, lalu `telegram.go:94-99` menunggu `sem` (kapasitas 1, global per proses). Penantian itu memakai ctx job yang dibatasi `collectTimeout` 8 menit (`Timeout()` di collect.go:42).
(2) `planRuns` (search/service.go:269-305) membuat satu run Telegram untuk setiap varian, ditambah query utama. `MaxVariants` = 8, jadi bisa ada 9 run. Setiap run membuka koneksi gotd sendiri (`gotdRun`) dengan `floodLimiter` baru (minGap 0,7 s). Run itu mengiterasi semua kanal aktif, dan jumlah kanal tidak dibatasi (channels.go:83). Tiap kanal butuh paling sedikit satu `messages.search`. FLOOD_WAIT sampai 30 s ditunggu di dalam run hingga 2 kali.
(3) Antrean collect punya `MaxWorkers` 6 (args.go:22). Run yang menunggu `sem` tetap memegang slot, jadi sampai 5 slot bisa diam saja. Akibatnya job portal, YouTube, atau GDELT dari sesi lain tertunda. Bagian ini pasti terjadi.
(4) Bila tenggat habis selagi menunggu, `Collect` mengembalikan `ctx.Err()` (DeadlineExceeded). Karena `jobTimedOut` dan `found`==0, `failRun` dipanggil dengan "melewati batas waktu job". Run gagal permanen tanpa retry (collect.go:312-316).

Koreksi skenario: karena hanya ada 6 slot, paling banyak 5 job menunggu `sem` sekaligus. Antrean pengirim channel Go itu FIFO, dan job ke-7 sampai ke-9 baru memulai timer saat mendapat slot. Jadi waktu terburuk sebuah job kira-kira 6×D (5 run menunggu + run sendiri), bukan 9×D. Dengan 80 kanal, D ≈ 56 s + connect, sehingga total ≈ 6 menit, masih di bawah 8 menit, dan run ke-9 tidak gagal.

Kegagalan timeout baru realistis bila:
- kanal lebih dari kira-kira 105-110,
- run pertama juga harus me-resolve kanal yang belum ter-cache (2 RPC per kanal), atau
- `messages.search` beruntun memicu FLOOD_WAIT pendek (≤30 s, ditunggu di dalam run). Ini masuk akal mengingat sampai ±720 search dalam beberapa menit.

Kesimpulan: masalah penahanan slot collect itu nyata. Gagal karena timeout mungkin terjadi, tetapi bergantung pada kondisi tersebut. Severity: sedang.

## [F/P-10] Hitung stats dijalankan inline di loop SSE: pengiriman kartu dan heartbeat terblokir selama komputasi (sampai 10 s) (rendah)
- File: internal/search/sse.go:168
- Detail: sendStats -> statsJSON -> computeStats dipanggil langsung di goroutine handler SSE (sebelum loop dan setiap tick 2 s saat kotor), di bawah kunci e.comp. Komputasi dingin sesi besar mencakup regex hashtag Postgres atas semua teks post sesi (artikel penuh setelah enrich) dan NormalizeText 2.000 teks di Go. Selama itu sub.C (kartu baru) dan hb tidak dilayani. Koneksi SSE lain untuk sesi yang sama ikut menunggu e.comp.
- Skenario: Setelah restart server (cache statsSesi kosong), pengguna membuka sesi Riset berisi ±10.000 artikel. Snapshot terkirim, lalu sendStats awal butuh beberapa detik (bisa mendekati batas 10 s), sehingga progres dan kartu baru tidak muncul. Jika batas 10 s tercapai, hasil istilah yang sudah diambil dibuang (baru diterapkan di akhir) dan dihitung ulang dari nol pada tick berikutnya.
- Saran perbaikan: Hitung stats di goroutine terpisah per sesi (hub) dan kirim ke pelanggan lewat kanal/notify, agar loop SSE tidak pernah menunggu DB berat. Terapkan hasil istilah per potongan supaya progres tidak hilang saat timeout.
- Verifikasi: Temuan ini benar dan bisa terjadi pada kode sekarang, tetapi dampaknya hanya latensi dan detail di temuan sedikit dilebih-lebihkan.

Rantai blokir terkonfirmasi:
- Di internal/search/sse.go, sendStats dipanggil langsung di goroutine handler: sekali sebelum loop (baris 144), di case st.C saat statsDirty (baris 168), dan setelah done (baris 220).
- sendStats memanggil statsJSON (pages.go:90), lalu Hub.StatsJSON (hub.go:536). Fungsi ini memegang e.comp.Lock selama compute, yaitu computeStatsJSON dengan context.WithTimeout 10 s, lalu computeStats. computeStats juga memegang statsSesi.mu per sesi.
- Selama itu `select` tidak melayani sub.C maupun hb.C. Koneksi SSE lain pada sesi yang sama ikut menunggu e.comp.
- Saat cache dingin (setelah restart, sesiPeta atau c.tags kosong, atau heavyOK=false), hitungBerat menjalankan regexp_matches atas teks semua post sesi dalam potongan 1000 (maks 4 paralel), plus terms.update dengan NormalizeText untuk hingga 2000 teks. Untuk sesi besar berisi artikel penuh, beberapa detik itu masuk akal.

Yang dilebih-lebihkan:
- Tidak ada kehilangan data. Sub.Take mengagregasi notifikasi, jadi kartu hanya tertunda, tidak hilang.
- Heartbeat 15 s tidak membuat koneksi putus akibat blokir 10 s itu.
- Klaim "progres dibuang saat timeout" hanya berlaku untuk istilah. termWindow.update menerapkan `baru` di akhir, jadi pada timeout semuanya dihitung ulang. Hashtag tidak hilang, karena c.tags diisi per potongan dan langsung tersimpan.
- Bila compute gagal dan sudah ada cache, yang dikembalikan e.json yang basi dengan stale=true.

Catatan tambahan yang memperkuat dampaknya: pada panggilan awal (baris 144), nilai stale diabaikan. Jika hitung awal timeout dan cache kosong, statsDirty tetap false. Stats tidak dicoba lagi sampai ada kartu baru, update, atau reconcile.

Kesimpulan: temuan valid sebagai masalah responsivitas UX. Tidak ada korupsi atau kehilangan data dan tidak menjatuhkan koneksi, jadi severity rendah.

## [F/P-11] Kedalaman Riset dipicu oleh besarnya Limit, bukan oleh mode, sehingga sesi Cepat lewat API dengan target besar ikut paging dalam dan menjalankan 4 yt-dlp (rendah)
- File: internal/collect/portal/portal.go:108
- Detail: pagesFor memakai `limit >= DeepLimit` (100 per portal) dan YtDlp.Collect memakai `riset := req.Limit > maxLimit` (100). normalize mengizinkan target sampai MaxTarget=2000 untuk mode apa pun (service.go: min(max(t, MinTarget), MaxTarget)). Klaim 'Cepat tidak melambat' hanya berlaku untuk target default.
- Skenario: Klien API membuat sesi mode 'cepat' dengan targets {news: 600, youtube: 200}. Hasilnya portal per-portal 120 (≥100), sehingga paging sampai 13–15 halaman per portal (≈15 s per portal), dan YouTube menjalankan 4 pencarian sampai 200 hasil, bukan 1. Sesi 'Cepat' butuh menit.
- Saran perbaikan: Bawa Mode di collect.Request (atau flag Deep) dan aktifkan paging dalam dan RisetArgSets hanya bila mode riset. Mode Cepat tetap ytsearch dengan MaxPages default, berapa pun target-nya.
- Verifikasi: The code path is real, but this is a design trade-off more than a defect, and the scenario overstates the slowdown.

What I confirmed in the code:
1. `normalize` (`internal/search/service.go`, line 253) clamps targets to `[MinTarget, MaxTarget]` = [10, 2000] in every mode. Only `applyRisetTargets` checks the mode, and it only raises Riset targets. The web form also lets a Cepat user pick up to 2000 with the `target_*` slider (`pages.templ`, line 141), so the API is not the only way in.
2. `jobs/collect.go` (line 172) sets `Limit` to the run's target. `jobs/portal.go` splits it across the 5 sites in `sites.go` (detik, kompas, antara, republika, sindonews), so news 600 gives `per` = 120.
3. `pagesFor` in `portal.go` (line 110) checks only `limit < DeepLimit` (100). With 120 per portal it turns on deep paging, up to `ceil(120/PerPage)+3` pages and at most `RisetMaxPages` = 60.
4. In `ytdlp.go` (line 203), `riset := req.Limit > maxLimit` (100), so YouTube 200 runs `RisetArgSets`: 4 yt-dlp calls with `approximate_date`. Neither collector knows the mode, because `collect.Request` has no Mode field.
5. This contradicts the comments "Mode Cepat tidak terpengaruh" (`service.go`, line 47) and "Cepat tidak melambat" (`portal.go`, line 36), which only hold at the default targets.

Why it is only rendah, and arguably intended:
- The user explicitly asked for a large target. With 3 pages per portal and plain `ytsearch` (capped at 100), Cepat could never reach 120 per portal or 200 videos. Deep paging is what lets the target be met, and the comment in `planRuns` says depth comes from the target.
- The 5 portals run in parallel, so news adds about 15 s in total, not 15 s per portal in sequence. Paging also stops early once a page has no new in-range items (`fresh == 0`); the default range is 7 days. The YouTube part can take longer, but nothing breaks and there is no data or security impact.

Net: the scenario does happen on the current code, so real=true. It is a gap between the "Cepat" label and the documented behaviour, not a functional bug.

## [F/P-12] Kamus istilah per sesi (termWindow.ids/words) dan peta hashtag tumbuh tanpa pernah menyusut selama sesi hidup (rendah)
- File: internal/search/stats.go:745
- Detail: seqOf menginternir setiap token, termasuk non-kata-konten (id 0), ke w.ids. Kata dari post yang sudah keluar jendela 2.000 tidak pernah dihapus dari ids/words. c.tags menyimpan hashtag semua post sesi, bukan hanya jendela. Cache ini disimpan sampai 8 sesi (statsSesiMax) dengan idle 15 menit.
- Skenario: Sesi Riset yang terus dibuka saat koleksi berjalan berjam-jam (atau beberapa sesi besar dibuka bergiliran) menumpuk seluruh kosakata semua artikel yang pernah masuk jendela, ratusan ribu string, ditambah peta tags puluhan ribu post. Untuk 8 sesi besar, puluhan sampai ratusan MB heap opini.exe tertahan tanpa manfaat.
- Saran perbaikan: Pangkas ids/words secara berkala (bangun ulang kamus dari w.posts saat len(words) melebihi mis. 4× jumlah kata aktif), dan jangan internir token non-konten (cukup cek isContentWord tanpa menyimpan id 0).
- Verifikasi: Sebagian benar, sebagian berlebihan. Yang benar ada di stats.go:735-753. seqOf menginternir setiap token baru ke w.ids, termasuk token non-konten yang disimpan dengan id 0 (baris 745). Kata konten juga ditambahkan ke w.words. Kode itu tidak punya jalur yang menghapus entri dari ids/words. update() (775-857) hanya memangkas w.posts dan w.counts saat post keluar dari jendela 2000. Akibatnya, selama statsSesi masih ada di sesiPeta, kamus tumbuh monoton sebanyak kosakata semua post yang pernah masuk jendela. Pada sesi yang koleksinya terus berjalan dan statistiknya rutin dibuka (used diperbarui, jadi tidak pernah menganggur 15 menit), pertumbuhan ini nyata.

Yang keliru atau berlebihan:
(1) Klaim soal c.tags salah. hashtag() (629-633) menghapus pk yang tidak lagi ada di posts sesi. Peta itu sengaja mencakup semua post sesi karena hashtag teratas dihitung atas seluruh sesi, bukan hanya jendela. Ukurannya mengikuti ukuran sesi, tidak tumbuh tanpa batas, jadi ini bukan kebocoran.
(2) Besarnya dilebih-lebihkan. Kosakata cenderung jenuh (hukum Heaps), dan tiap entri hanya sekitar 50-100 byte. Untuk satu sesi ekstrem, perkiraannya paling banyak belasan sampai puluhan MB, bukan ratusan MB. Delapan sesi besar yang sama-sama aktif dan berputar jendelanya juga jarang terjadi.
(3) Cache dibuang setelah 15 menit menganggur, dan LRU membatasinya di 8 sesi.

Kesimpulan: retensi memori itu ada (ids/words tidak pernah dipangkas), tetapi dampaknya kecil dan terbatas. Perbaikan yang masuk akal: bangun ulang kamus dari w.posts saat len(words) jauh melebihi jumlah id aktif. Bagian temuan tentang tags sebaiknya dibuang.

## Ditolak
- F-3 Pembatas satu sesi Telegram hanya per proses; dua proses worker bisa memakai auth key yang sama bersamaan (AUTH_KEY_DUPLICATED, akun jatuh ke checkpoint) — Bagian kodenya benar. `sem` di internal/collect/telegram/telegram.go:71 hanya berlaku per proses. Accounts.Acquire (internal/accounts/accounts.go:200-219) cuma memakai FOR UPDATE SKIP LOCKED selama satu pernyataan UPDATE dan memperbarui last_used_at, tanpa lease atau kunci yang bertahan selama run. 
- K-03 Job sentimen selalu priority 1, termasuk sesi Riset dan backlog: target ≤15 s §5.4C terancam, ADR-010 tidak diterapkan — The code fact holds, but the claimed failure isn't shown to happen with the current code.  What is true: - collect.go:431 calls enqueueSentiment. - That calls EnqueueSentiment(..., PrioritySession=1) in gpu.go:108 for every mode, including Riset. - Riset mode affects only the collect jobs: search/se
- K-08 Collector Telegram belum pernah dijalankan terhadap MTProto nyata, sementara ADR-009 dan PROGRESS sudah usang — Temuan ini benar soal fakta: jalur MTProto nyata (gotdRun, Login, memStorage di internal/collect/telegram/client.go dan login.go) belum pernah dijalankan secara live, dan m1-telegram-hasil.md mengakuinya ("Bukti live tidak mungkin (butuh OTP pengguna)"). Tetapi skenario kegagalannya tidak terjadi pa
- P-4 Satu hitung stats bisa memakai sampai ±12 koneksi pool sekaligus dari pool 16 yang dibagi dengan River worker — The numbers in the finding are right, but the failure it describes does not follow from the code. Checked in internal/search/stats.go, internal/store/store.go, cmd/opini/cmd_serve.go, internal/jobs/args.go and internal/jobs/heartbeat.go.  What holds: - Stage 1 of computeStats runs 5 queries in paral
- P-8 Saat VRAM kurang, job sentimen di-snooze tanpa melepas sesi ORT, sehingga VRAM terkunci dan sentimen macet tanpa batas — The code does what the finding describes. In internal/jobs/gpu.go:209-210, classifier() calls checkVRAM(NeedBatchMB=300) on every job even when p.cls already exists, and each check runs nvidia-smi as a new process. In gpu_worker_gpu.go:46-48, Work turns ErrVRAMKurang into JobSnooze(10s), and nothing
- P-9 gotd/td diimpor tanpa build tag oleh paket jobs, sehingga setiap build/test search, jobs, server dan image GPU ikut mengompilasi paket tg raksasa — Rantai impornya memang ada. Baris 14 internal/jobs/collect.go mengimpor internal/collect/telegram, yang memakai gotd/td/tg (client.go), dan search/service.go serta search/telegram.go mengimpor jobs. Namun ini soal waktu dan memori build, bukan cacat yang membuat kode salah. Skenario kegagalan yang d
