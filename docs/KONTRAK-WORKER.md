# Kontrak worker eksternal (JSONL v1)

Dokumen ini wajib dibaca agen yang menulis worker `workers/<kanal>/<kanal>.py` (proyek uv per kanal: `pyproject.toml` + `uv.lock`, venv `E:\opini-data\venv\<kanal>`) atau `workers/playstore/playstore.mjs`.
Sumbernya KONSEP §5 dan PROMPT §M2. Implementasi runner ada di `internal/collect/external`, dan worker palsu
acuannya di `internal/collect/external/testdata/fakeworker/main.go`.

## 1. Cara worker dijalankan

| Kanal | Collector (`collection_runs.collector`) | Program bawaan | Akun |
|---|---|---|---|
| x | `twscrape` | `E:\opini-data\venv\x\Scripts\python.exe -I -X utf8 -u workers\x\x.py` | wajib |
| tiktok | `tiktokapi` | `…\venv\tiktok\Scripts\python.exe -I -X utf8 -u workers\tiktok\tiktok.py` (pyproject + uv.lock sendiri, lihat `workers/tiktok/README.md`) | wajib |
| instagram | `instagrapi` | `…\venv\instagram\…\python.exe … workers\instagram\instagram.py` (lihat `workers/instagram/README.md`) | wajib |
| facebook | `fbgql` | `…\venv\facebook\…\python.exe … workers\facebook\facebook.py` (lihat `workers/facebook/README.md`) | wajib |
| threads | `threads` | `…\venv\threads\…\python.exe … workers\threads\threads.py` | wajib |
| playstore | `gplay` | `node workers\playstore\playstore.mjs` (`npm ci` di `workers/playstore`) | tidak |

- Collector hanya didaftarkan bila program **dan** skripnya ada di disk. Kalau belum ada, run kanal itu langsung
  gagal dengan kode `belum_tersedia`.
- Spec bawaan bisa diganti lewat `%OPINI_DATA%\config\workers.json`. Isinya array objek `{name, platform, command,
  args, dir, env, needs_account, timeout, stall_timeout, wait_delay, account_cooldown, account_rest,
  platform_pause, max_account_switch, date_filter, sort_modes, max_per_query}`. Durasi ditulis `"5m"` atau angka
  detik. Entri yang `name`-nya sama dengan bawaan hanya mengganti field yang diisi.
- Folder `workers\` dicari dari `OPINI_WORKERS_DIR`, lalu `<folder exe>\..\workers`, lalu `.\workers`.
- Direktori kerja bawaan adalah folder skrip.
- **`-I` (mode isolasi)** membuat folder skrip dan cwd tidak masuk `sys.path`. Karena itu worker Python harus
  menambahkan foldernya sendiri sebelum mengimpor modul bersama:
  ```python
  import os, sys
  sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
  from common.contract import ...
  ```
  `-I` juga mengabaikan variabel `PYTHON*`, maka runner menambahkan `-X utf8 -u` agar stdio tetap UTF-8 dan
  tidak di-buffer.

**Lingkungan proses** yang disiapkan runner:
- `PYTHONUTF8=1`, `PYTHONIOENCODING=utf-8`, `PYTHONUNBUFFERED=1`.
- `TEMP`, `TMP`, dan `TMPDIR` menunjuk ke folder sementara per run di bawah `E:\opini-data\tmp`. Folder ini
  dihapus setelah run, jadi jangan menyimpan apa pun yang harus bertahan di sana.
- `OPINI_WORKER_CONTRACT=1`.
- Variabel `OPINI_*`, `POSTGRES_*`, dan `PG*` **dibuang**: worker tidak pernah melihat kredensial DB.

**Job Object.** Di Windows proses worker dimasukkan ke Job Object `KILL_ON_JOB_CLOSE` tepat setelah start.
Akibatnya semua proses turunan (Playwright, Chrome, yt-dlp, ffmpeg) **ikut mati** ketika:
- worker keluar,
- run dibatalkan, atau
- opini.exe crash.

Jangan mengandalkan proses latar yang hidup lebih lama dari worker.

## 2. stdin

**Baris 1** adalah Request JSON, diakhiri `\n`:

```json
{"type":"request","contract":1,"platform":"x","collector":"twscrape","run_id":42,
 "session_id":"7a1c…","query":"banjir jakarta","variant":"banjir jkt",
 "since":"2026-11-24T00:00:00Z","until":"2026-12-01T00:00:00Z","sort_mode":"latest",
 "limit":200,"cursor":"<checkpoint terakhir atau kosong>","deep":false,
 "tmp_dir":"E:\\opini-data\\tmp\\w-twscrape-123",
 "account":{"id":3,"label":"riset1","secret":"<teks sesi/cookie apa adanya>"}}
```

Aturan field:
- `since` dan `until` dalam UTC RFC3339. Keduanya opsional. Kalau platform tidak bisa memfilter tanggal, abaikan
  saja; runner mencatatnya lewat `date_filter`.
- `limit` adalah target item (minimal 1, bawaan 100). Begitu target tercapai, berhenti dan kirim
  `done` dengan `truncated: true`.
- `cursor` tidak kosong berarti lanjutkan dari checkpoint itu. Ini terjadi saat retry atau setelah pindah akun.
- `deep: true` berarti mode Riset query utama. Paging boleh lebih dalam.

**`account`** hanya ada bila kanal butuh akun:
- `secret` adalah **teks persis** yang dimasukkan pengguna lewat `opini account add`. Bentuknya bisa ekspor
  cookie JSON (array `{name,value,domain,…}`), `cookies.txt` Netscape, header `Cookie: a=b; c=d`, atau JSON sesi
  pustaka (mis. `instagrapi` `dump_settings`). Worker yang mendeteksi formatnya.
- Rahasia **hanya** lewat stdin, tidak pernah lewat argumen atau env.
- Worker **DILARANG** mencetak, me-log, atau menulis rahasia ke berkas di luar `tmp_dir`. Bila pustaka butuh
  berkas sesi, tulis ke `tmp_dir`, karena folder itu dihapus runner.
- Runner meredaksi rahasia yang muncul utuh di stderr, tetapi ini hanya jaring pengaman.

**Baris berikutnya** adalah kontrol. Saat ini hanya ada `{"type":"cancel"}`, setelah itu stdin ditutup.
- Worker sebaiknya membaca stdin di thread terpisah.
- Saat menerima `cancel` **atau EOF stdin**: berhenti secepatnya, kirim `checkpoint` (bila ada), kirim `done`,
  lalu exit 0.
- Runner menunggu `wait_delay` (bawaan 10 dtk). Setelah itu seluruh Job Object di-terminate.

## 3. stdout: JSON Lines (satu objek per baris, UTF-8, `\n` atau `\r\n`)

Aturan umum:
- Flush setiap baris.
- Tidak ada batas 64 KB per baris. Batas keras per baris 32 MB.
- Jangan mencetak apa pun selain JSONL ke stdout; log bebas ditulis ke stderr.
- Baris yang bukan JSON atau ber-`type` tak dikenal dihitung rusak dan dilewati. Bila lebih dari 100 baris rusak,
  run gagal.

### 3.1 `item`

```json
{"type":"item","native_id":"1830000000000000001","url":"https://x.com/i/status/1830000000000000001",
 "url_public":"https://x.com/i/status/1830000000000000001",
 "author":{"handle":"akun_a","id":"99","name":"Nama","created":"2019-01-02","followers":120,"verified":false,
           "avatar_url":"https://…","location":"Jakarta","url":"https://x.com/akun_a"},
 "title":"","text":"isi post 🌧️ ꦗꦮ","text_origin":"",
 "created_at":"2026-11-30T08:12:00Z","created_at_precision":"exact",
 "parent_id":"","match_type":"keyword_match",
 "metrics":{"like":12,"comment":3,"share":1,"view":900},
 "media":[{"type":"video","url":"https://…/v.mp4"},{"type":"thumbnail","url":"https://…/t.jpg"}],
 "image_url":"https://…/t.jpg","duration_s":31,"lang":"id","collector":"twscrape",
 "raw":{…objek asli pustaka, sudah dianonimkan di fixture…}}
```

| Field | Wajib | Catatan |
|---|---|---|
| `native_id` | ya | ID unik di platform (string). Bersama platform menjadi kunci dedup. |
| `url` | ya | URL post. Handle di URL dibuang ingest bila platform punya URL kanonik per ID. |
| `author.handle` | ya* | *Kosong hanya bila platform memang anonim. Dienkripsi (`authors_private`), tidak pernah tampil ke coder. |
| `author.id/created/followers/verified` | sebisanya | **Atribut akun**. `created` = `YYYY-MM-DD` atau RFC3339. |
| `text` | ya | Teks utuh. Caption/transkrip boleh, lalu isi `text_origin` (`caption`, `ocr`, `subtitle`). |
| `created_at` | ya | RFC3339 UTC. Kalau tidak diketahui, kirim `"0001-01-01T00:00:00Z"` dengan presisi `unknown`. |
| `created_at_precision` | **ya** | `exact` (timestamp platform), `relative` (dari "3 jam lalu"), `day` (tanggal saja), `unknown`. Nilai lain diganti `unknown`. |
| `match_type` | **ya** | `keyword_match` (hasil pencarian) atau `reply_context` (balasan/induk yang diambil sebagai konteks). Kosong/lain diganti `keyword_match`. |
| `parent_id` | bila balasan | `native_id` induk. |
| `metrics` | sebisanya | Kunci: `like`, `comment`, `share`, `view`, `quote`, `save`, `rating_x10` (Play Store, bintang×10). Bilangan bulat. |
| `media` | sebisanya | **URL media**. `type` ∈ `image`, `video`, `audio`, `thumbnail`. URL langsung (CDN) bila ada. |
| `image_url` | sebisanya | Gambar utama kartu (cover/thumbnail). |
| `platform` | tidak | Diabaikan: runner **selalu** menimpa dengan platform spec. |
| `raw` | opsional | Objek asli untuk audit. Jangan memasukkan cookie/token. |

### 3.2 `checkpoint`

Kirim setelah tiap halaman. Runner menyimpan checkpoint terakhir dan mengirimkannya sebagai `cursor` saat
retry atau pindah akun:

```json
{"type":"checkpoint","cursor":"<opaque, mis. token paging>"}
```

Bila `limit` tercapai di tengah halaman, checkpoint halaman itu **tidak** dikirim: cursornya akan melompati
sisa item halaman itu. Lanjutan mengulang halaman tersebut; duplikat tersaring `native_id`.

### 3.3 `done`

Baris terakhir yang **wajib** pada exit 0:

```json
{"type":"done","count":183,"truncated":true}
```

- `count` adalah jumlah item yang dikirim.
- `truncated: true` berarti masih ada hasil yang tidak diambil, karena `limit` tercapai atau ada batas platform.
- Exit 0 **tanpa** `done` dianggap galat yang bisa diulang.

### 3.4 `log` (opsional)

```json
{"type":"log","level":"info|warn|error","msg":"…"}
```

Baris log masuk ke berkas log run. Pesan `level:"error"` terakhir dipakai sebagai alasan di `error_msg` run, jadi
tuliskan alasan singkat yang bisa dibaca manusia **tanpa data pribadi atau rahasia**.

## 4. stderr

stderr dikuras terus ke `E:\opini-data\logs\workers\<collector>-run<id>-<waktu>.log` (maksimal 8 MB per run,
sisanya dibuang). Traceback Python boleh ke sini. Delapan baris terakhir dipakai sebagai alasan bila tidak ada
`log` error.

## 5. Kode exit

| Exit | Arti | Tindakan runner/Go |
|---|---|---|
| `0` | Selesai (wajib ada `done`) | Akun → aktif, atau jeda istirahat bila `account_rest` diisi. |
| `10` | Rate limit | Akun → `cooldown` selama `account_cooldown` (bawaan 15 m). Job di-snooze, lalu meminjam akun lain atau menunggu jeda. |
| `11` | Akun diblokir/checkpoint/sesi kedaluwarsa | Akun → `checkpoint`. Run **pindah akun** (maks `max_account_switch`, bawaan 2) dan melanjutkan dari checkpoint terakhir. |
| `12` | Platform berubah (selector/API rusak, skema respons beda) | Run gagal `platform_berubah` dan **kanal dijeda** `platform_pause` (bawaan 30 m) di proses ini. Log level ERROR `ALARM`. Kanal lain dalam pencarian tetap jalan. Akun tidak disalahkan. |
| `13` | Input tidak valid (query/argumen tidak bisa diproses) | Gagal permanen, tidak di-retry. |
| `14` | Sumber mengembalikan isi kosong dengan status HTTP tercatat bila tersedia | Hentikan run dengan kode `respons_kosong`. Pertahankan status akun dan simpan hasil parsial bila ada. |
| lain | Tidak dikenal (crash, OOM, traceback) | Bisa diulang (River retry). |

Ketentuan tambahan:
- Item yang sudah dikirim sebelum exit non-0 **tetap disimpan**.
- Runner mematikan worker (Job Object terminate) bila salah satu terjadi:
  - melewati `timeout` (bawaan 7 m; runner mengirim `cancel` dulu),
  - stdout diam lebih dari `stall_timeout` (bawaan 3 m),
  - satu baris lebih dari 32 MB.

  Ketiganya dianggap galat yang bisa diulang.

## 6. Pool akun

- Tambah akun: `opini account add --platform <x|tiktok|instagram|facebook|threads> --label <nama>`.
  - Sumber sesi: pipa stdin (`Get-Content cookies.json | opini account add …`), `--file <berkas>`, atau tempel
    tersembunyi bila stdin terminal.
  - Isi **tidak pernah** dicetak ulang. Disimpan AES-256-GCM dengan kunci instans `secrets\opini.env`
    (`accounts.secret_enc`).
  - Perintah hanya memperingatkan bila nama cookie yang lazim tidak ada: x `auth_token`/`ct0`, tiktok
    `sessionid`/`msToken`, instagram/threads `sessionid`, facebook `c_user`/`xs`.
- Peminjaman memakai `SELECT … FOR UPDATE SKIP LOCKED`:
  - lease eksklusif dengan `leased_until` (timeout + wait_delay + 1 m) dan `lease_token`;
  - yang dipilih akun yang paling lama tidak dipakai;
  - akun yang sedang `cooldown` (sebelum `cooldown_until`), `banned`, `checkpoint`, atau `nonaktif` dilewati.
- Saat lease dilepas, hasilnya dicatat (lihat tabel exit). Login ulang di tengah run (rahasia berganti) tidak
  ditimpa status dari run lama.
- Bila tidak ada akun sama sekali, run gagal permanen dengan langkah aktivasi. Bila semua akun sedang jeda atau
  dipinjam, statusnya rate limit dan job di-snooze sampai ada akun tersedia.

## 7. Test kontrak per worker (milik agen worker)

- Fixture rekaman di `testdata/<kanal>/*.jsonl` berisi struktur respons nyata pustaka yang **dianonimkan**:
  handle, ID, dan nama diganti, tanpa cookie/token.
- Test memastikan setiap baris `item` memuat field wajib di atas, `created_at` RFC3339, `match_type` dan
  `created_at_precision` sah, dan URL media absolut.
- Test juga memastikan baris terakhir `done` dan kode exit cocok untuk tiap kasus galat: rate limit → 10,
  login/checkpoint → 11, skema berubah → 12, input buruk → 13.
- Tanpa akun media sosial, test **tidak boleh** login atau memanggil jaringan. Play Store boleh diuji live
  karena endpoint publik.

## 8. Cadangan tanpa worker: impor 4CAT/Zeeschuimer

Kanal yang belum punya akun atau scraper-nya sedang rusak (exit 12) bisa diisi manual: kumpulkan dengan ekstensi
Zeeschuimer (ekspor ".ndjson (original)") atau unduh dataset `.ndjson` dari 4CAT, lalu
`opini import --format zeeschuimer|4cat <berkas> [--query "kata kunci"] [--session <uuid>]`. Item dipetakan ke
kontrak yang sama (§3.1) dan di-ingest seperti keluaran worker (ADR-021). `--dry-run --out -` mencetak baris
kontrak tanpa menyentuh DB.

### Jeda lintas worker setelah exit 12

Sejak build M6.2, worker yang terhubung ke basis data menyimpan tenggat per platform di tabel `channel_pauses` (migrasi 00017). Sebelum meluncurkan kolektor eksternal, setiap worker membaca tenggat aktif. Jika dua proses melaporkan exit 12, tenggat paling akhir berlaku. Setelah tenggat lewat, kanal bisa berjalan kembali. Halaman Operasional membaca tabel yang sama. Uji integrasi `TestPencarianTetapBerhasilWalauSatuKanalExit12` memverifikasi worker baru, isolasi antarplatform dan pemulihan setelah tenggat.
