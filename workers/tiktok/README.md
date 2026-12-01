# Worker TikTok (`tiktokapi`)

Kontrak: `docs/KONTRAK-WORKER.md`. Keputusan: `docs/DECISIONS.md` (ADR-M2-TikTok).

| Berkas | Isi |
|---|---|
| `tiktok.py` | titik masuk (stdin Request → stdout JSONL, kode exit) |
| `tiktok_lib.py` | request, cookie, pemetaan itemStruct → item, klasifikasi galat, paging/cursor (tanpa jaringan) |
| `tiktok_client.py` | TikTokApi 7.3.6 (Playwright) + yt-dlp |
| `tests/` | pytest + klien tiruan + pembangun respons mentah anonim |

## Pasang (semua di E:)

```bash
cd workers/tiktok
export UV_CACHE_DIR='E:\uv\cache' UV_PROJECT_ENVIRONMENT='E:\opini-data\venv\tiktok'
uv sync --locked
PLAYWRIGHT_BROWSERS_PATH='E:\opini-data\ms-playwright' /e/opini-data/venv/tiktok/Scripts/python.exe -I -m playwright install chromium
```

Akun: `opini account add --platform tiktok --label <nama> --file cookies.json` (ekspor cookie JSON, cookies.txt,
atau header `Cookie:` dari browser yang sudah login; wajib `sessionid`/`msToken`). Isi tidak pernah dicetak.

Query `#tag` = video hashtag; kata kunci = pencarian video (butuh sesi login); mode Riset (`deep`) = pencarian lalu
hashtag gabungan kata kunci.

## Test (tanpa jaringan/login)

```bash
/e/opini-data/venv/tiktok/Scripts/python.exe -I -X utf8 -m pytest -q -p no:cacheprovider tests   # dari workers/tiktok
go test -p 1 ./internal/collect/external -run TikTok                                             # dari akar repo
bash workers/tiktok/tests/regen_fixtures.sh   # bangun ulang testdata/tiktok/*.jsonl
```
