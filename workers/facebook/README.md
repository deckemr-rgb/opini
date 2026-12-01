# Worker Facebook (`facebook-gql-scraper`)

Worker eksternal kanal **facebook** untuk runner `internal/collect/external` (kontrak JSONL v1,
`docs/KONTRAK-WORKER.md`). Spec bawaan: collector `fbgql`, program
`E:\opini-data\venv\facebook\Scripts\python.exe -I -X utf8 -u workers\facebook\facebook.py`, butuh akun,
istirahat akun 3 menit setelah run. Keputusan desain: `docs/DECISIONS.md` ADR-M2-FB.

## Pasang venv (sekali, tanpa menulis ke C:)

```bash
export UV_CACHE_DIR='E:\uv\cache' UV_PYTHON_INSTALL_DIR='E:\uv\python' UV_PROJECT_ENVIRONMENT='E:\opini-data\venv\facebook'
uv sync --frozen --python 3.12 --project workers/facebook          # + --no-dev untuk produksi
```

## Akun

`opini account add --platform facebook --label <nama>` lalu tempel cookie dari browser yang sudah login
(akun cadangan, bukan akun pribadi):
- ekspor cookie JSON (Cookie-Editor: array `{name,value,domain}`; atau objek `{"c_user":…,"xs":…}`),
- `cookies.txt` Netscape, atau
- header `Cookie: c_user=…; xs=…; fr=…; datr=…`.

Wajib ada `c_user` (angka) dan `xs`. Worker **tidak pernah** login dengan kata sandi, tidak menulis cookie ke
disk, dan tidak mencetak cookie/token (pesan galat disensor).

## Perilaku

- Query → pencarian **post publik** (SERP GraphQL, filter `merged_public_posts`). `sort_mode` `latest` →
  filter `recent_posts`; `top` → relevansi.
- `since`/`until` dikirim sebagai filter `creation_time` dan **selalu** disaring ulang di worker. Mode latest
  berhenti bila satu halaman penuh lebih tua dari `since`. Duplikat dalam satu run dibuang.
- Satu halaman SERP ±5 hasil; jeda 1,5–4 dtk antarhalaman; maks 40 halaman (80 bila `deep`).
- `checkpoint` per halaman (`{"v":1,"c":"<end_cursor>"}`), `limit` tercapai → `done.truncated=true`.
- Post tanpa teks (foto/video lepas) dibuang. Hasil profil/grup di SERP diabaikan.
- `deep: true`: maks 20 komentar untuk maks 15 post yang punya komentar → item `reply_context`
  (`parent_id` = post, URL `…?comment_id=<id>`). Gagal ambil komentar karena skema/jaringan hanya di-log.
- Item: `metrics` like (total reaksi)/comment/share; `media` foto (image), video (video + thumbnail),
  GIF/stiker (image); `duration_s` video; `author` id/handle (username atau id dari `profile.php?id=`)/nama/URL.
  `raw` = model pustaka tanpa `author`/`feedback_id`.
- Exit: 10 rate limit (`RateLimitExceededError`, `EmptyNodeError`, HTTP 429), 11 sesi/akun
  (`SessionExpiredError`, `LoginRequiredError`, `DtsgToken*`, dialihkan ke `/checkpoint` atau `/login`, halaman
  login HTML, cookie tidak dikenali), 12 GraphQL berubah (`SchemaChangedError`, `DocIdStillInvalidError`,
  `LsdTokenFetchError`, penemuan doc_id gagal, pydantic `ValidationError`, respons tak dikenal), 13 input buruk,
  1 galat jaringan sementara.

## Test (tanpa jaringan/login)

```bash
E:\opini-data\venv\facebook\Scripts\python.exe -I -X utf8 -m pytest -q -p no:cacheprovider workers/facebook/tests
go test -p 1 -run Facebook ./internal/collect/external/
```

- `tests/make_scenarios.py` membangun respons GraphQL mentah anonim (struktur jalur parser
  facebook-gql-scraper 0.12.0) → `tests/scenarios/*.json`.
- `tests/record_fixtures.py` menjalankan worker penuh atas skenario itu (klien tiruan `fbfake.py`, aktif hanya
  lewat env `OPINI_FB_FAKE` yang dibuang runner di produksi) → `testdata/facebook/*.jsonl`.
- Penguraian di test memakai parser asli pustaka, jadi skenario yang tidak cocok dengan pustaka akan gagal.
