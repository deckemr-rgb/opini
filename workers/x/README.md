# Worker X (twscrape)

Worker eksternal kanal **x** untuk runner opini (`internal/collect/external`, collector `twscrape`), mengikuti
`docs/KONTRAK-WORKER.md` (JSONL v1).

- Pasang: `cd workers/x; UV_PROJECT_ENVIRONMENT=E:\opini-data\venv\x UV_CACHE_DIR=E:\uv\cache uv sync --frozen`.
  Runner menjalankan `E:\opini-data\venv\x\Scripts\python.exe -I -X utf8 -u workers\x\x.py`.
- Pencarian: `SearchTimeline` (produk `Latest`, atau `Top` untuk `sort_mode` top/relevance) dengan operator
  `since_time:`/`until_time:` (epoch detik) dari `since`/`until`; item di luar rentang tetap disaring di worker.
  `variant` (bila ada) menggantikan `query`. Checkpoint = cursor `Bottom` tiap halaman; `cursor` di request
  melanjutkan dari situ.
- Akun: `account.secret` dari pool (stdin) — ekspor cookie JSON, `cookies.txt` Netscape, header `Cookie:` atau
  base64-nya; wajib berisi `auth_token` dan `ct0`. Sesi disimpan hanya di SQLite twscrape di `tmp_dir` run (dihapus
  runner). Worker tidak pernah login dan tidak pernah mencetak cookie. Telemetri twscrape dimatikan.
- Kode exit: 0 selesai (`done`), 10 rate limit / diblokir Cloudflare, 11 sesi tidak sah/akun ditangguhkan/kedaluwarsa,
  12 API/skema X berubah (fitur GQL wajib baru, x-client-transaction-id, entri tidak bisa diurai), 13 input buruk,
  1 galat lain (boleh diulang).
- Test: `uv run --frozen pytest -q` (tanpa jaringan) dan `go test ./internal/collect/external -run TestX`
  (fixture `testdata/x/*.jsonl` + worker asli lewat runner dalam mode replay).
- Mode replay (khusus test/perekaman fixture): `XWORKER_REPLAY=<skenario.json>` berisi
  `{"pages": [respons SearchTimeline…], "error": "rate_limit|banned|features|xclid|cloudflare|api_error|crash", "after": n}`.
  Runner opini tidak pernah mengisi variabel ini.
- Fixture: `tools/anonymize_fixture.py` menganonimkan respons asli dari repo twscrape (lihat `docs/VERSIONS.md`),
  `tools/record_fixtures.py` merekam ulang `testdata/x/*.jsonl`.
