# Worker Instagram (`instagrapi`)

Worker eksternal kanal **instagram** untuk runner `internal/collect/external` (kontrak JSONL v1,
`docs/KONTRAK-WORKER.md`). Spec bawaan: collector `instagrapi`, program
`E:\opini-data\venv\instagram\Scripts\python.exe -I -X utf8 -u workers\instagram\instagram.py`, butuh akun.

## Pasang venv (sekali, tanpa menulis ke C:)

```bash
export UV_CACHE_DIR='E:\uv\cache' UV_PYTHON_INSTALL_DIR='E:\uv\python' UV_PROJECT_ENVIRONMENT='E:\opini-data\venv\instagram'
uv sync --frozen --python 3.12 --project workers/instagram          # + --no-dev untuk produksi
```

## Akun

`opini account add --platform instagram --label <nama>` lalu tempel salah satu:
- JSON `dump_settings` instagrapi (paling stabil: perangkat/uuid tetap),
- ekspor cookie JSON (array `{name,value,domain}`), `cookies.txt` Netscape, header `Cookie: …`, atau nilai
  `sessionid` saja.

Worker **tidak pernah** login dengan kata sandi dan tidak mencetak cookie/token (pesan galat disensor).

## Perilaku

| Query | Sumber |
|---|---|
| satu kata tanpa # | feed hashtag, lalu pencarian kata kunci Reels jika target belum tercapai |
| `#tag` | feed hashtag (`sort_mode` `latest` → tab *recent*, `top` → tab *top*) |
| beberapa kata | pencarian Reels kata kunci (`fbsearch/reels_serp`), lalu hashtag gabungan (`banjir jakarta` → `#banjirjakarta`) |

- Untuk kueri tanpa awalan `#`, worker juga membaca halaman pertama unggahan Top jika target belum tercapai. Hasil melewati filter tanggal dan deduplikasi yang sama.
- `since`/`until` disaring di worker (platform tidak punya filter tanggal; tab recent berhenti saat satu halaman
  penuh lebih tua dari `since`). Duplikat antarhalaman dibuang.
- `deep: true`: maks 20 komentar teratas untuk maks 15 post → item `reply_context` (`parent_id` = post).
- `checkpoint` per halaman (`{"v":1,"phase":n,"max_id":"…"}`), `limit` tercapai → `done.truncated=true`.
- `raw` tanpa identitas akun (user/usertag/coauthor/komentar pratinjau dibuang).
- Exit: 10 rate limit (`PleaseWaitFewMinutes`, `RateLimitError`, 429), 11 sesi/akun (`LoginRequired`,
  `Challenge*`, `FeedbackRequired`, sesi tidak dikenali), 12 skema berubah (pydantic `ValidationError`,
  `KeyError`, JSON rusak), 13 input buruk, 1 galat jaringan sementara. Hashtag tidak ada → `done` 0 item.
- **Threads tidak didukung** (instagrapi tidak punya API Threads) — lihat DECISIONS ADR-019.

## Test (tanpa jaringan/login)

```bash
E:\opini-data\venv\instagram\Scripts\python.exe -I -X utf8 -m pytest -q -p no:cacheprovider workers/instagram/tests
go test -p 1 -run Instagram ./internal/collect/external/
```

- `tests/make_scenarios.py` membangun respons mentah private API anonim (struktur dari `instagrapi.extractors`
  3.2.24) → `tests/scenarios/*.json`.
- `tests/record_fixtures.py` menjalankan worker penuh atas skenario itu (klien tiruan `igfake.py`, aktif hanya
  lewat env `OPINI_IG_FAKE` yang dibuang runner di produksi) → `testdata/instagram/*.jsonl`.
