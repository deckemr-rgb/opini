# Tugas agen INGEST — ingest, pseudonimisasi, parser JSONL

Rujukan: PROMPT §6 M1 "Ingest", §2.6, ADR-001 (§7), KONSEP §5–§6.

## File milikmu
`internal/ingest/**`, `internal/pseudo/**`, `internal/collect/jsonl.go`, `internal/collect/jsonl_test.go`,
`data/slang_id.tsv`, `data/stopwords_id.txt`, `data/embed.go` (package `data`, embed kedua file), `testdata/jsonl/**`.

## Wajib
1. `internal/pseudo`: `type Keys struct{ Instance []byte }` dari base64 32 byte (`config.Secret("OPINI_INSTANCE_KEY")`
   dibaca PEMANGGIL, bukan di dalam fungsi). `Seal/Open` AES-256-GCM (nonce acak 12 byte di depan).
   `Lookup(platform, handle)` = HMAC-SHA256(instans, platform+":"+lower(handle)). Kunci scope di tabel
   `scope_keys` (32 byte acak, disimpan `Seal`-ed): `ScopeKey(ctx, db, scopeID)` buat bila belum ada (idempoten:
   INSERT ON CONFLICT DO NOTHING lalu SELECT; galat bila `key_enc IS NULL` = sudah dimusnahkan).
   `AuthorHash(scopeKey, platform, handle)` = HMAC-SHA256(kunci_scope, platform+":"+lower(handle)).
   `DestroyScope(ctx, db, scopeID)` = crypto-shredding: `key_enc=NULL`, `destroyed_at=now()`, hapus
   `survey_authors` scope itu. `Mask(text)` regex sebelum ekspor/LLM: NIK 16 digit, telepon +62/62/08 (spasi/
   titik/strip), email, NPWP (99.999.999.9-999.999 dan 15/16 digit) → `[NIK]` `[TELEPON]` `[EMAIL]` `[NPWP]`.
   Test lengkap, termasuk TIDAK memask "Rp 1.000.000", tahun, jam, persentase.
2. `internal/collect/jsonl.go`: `ReadJSONL(r io.Reader, h Handlers) (Stats, error)` dengan `Handlers{OnItem
   func(RawItem) error; OnCheckpoint func(string); OnDone func(count int, truncated bool); OnLog func(string)}`;
   `bufio.Reader` (BUKAN Scanner), baris bisa >64 KB, pangkas `\r`, abaikan baris kosong; baris rusak dilaporkan
   dengan nomor baris tanpa berhenti (berhenti bila >100 galat). Tipe: item/checkpoint/done/log. Test: emoji,
   aksara Jawa (ꦲꦏ꧀ꦱꦫ), CRLF, baris 1 MB.
3. `internal/ingest`:
   a. `NormalizeText(s) string` → `text_norm`: lower, hapus URL & @mention, `#tag` → `tag`, rapikan spasi,
      kamus slang `data/slang_id.tsv` (≥300 entri umum buatan sendiri, mis. gak→tidak, yg→yang, bgt→banget,
      dgn→dengan, utk→untuk, krn→karena, sdh→sudah, blm→belum, tdk→tidak, gmn→bagaimana, aja→saja, emg→memang —
      JANGAN menyalin dataset berlisensi tak jelas), ditambah kamus tim `E:\opini-data\dict\slang_tim.tsv` bila ada
      (`LoadDict(path)`). `Tokens(text_norm)` dan `TopTerms(texts, n)` unigram+bigram tanpa stopword
      (`data/stopwords_id.txt` ~300 kata buatan sendiri) — dipakai chart kata teratas.
   b. MinHash buatan sendiri: 128 hash 64-bit (FNV-1a + seed/mixing), shingle 5-karakter `text_norm`;
      `Signature(text) []int64`; `Jaccard(a,b)`; LSH 32 band × 4 baris → `BandKeys`. Test: identik ≈1, berbeda
      <0,2, hampir sama >0,8.
   c. `ExtractLinks(text) []Link{URL, Canonical, Domain, Kind, VideoID, Resolved}`: http/https; kanonik (hapus
      utm_*, fbclid, gclid, si, igsh; host lower; tanpa fragmen); domain eTLD+1 sederhana (tangani .co.id,
      .go.id, .ac.id, .or.id, .web.id, .my.id, .sch.id, .com, .net, .org, .id); kind news|youtube|tiktok|other;
      YouTube → `VideoID` (youtu.be/ID, watch?v=, /shorts/, /embed/, /live/; 11 char valid); shortener
      t.co/bit.ly/s.id/lnkd.in/tinyurl → `Resolved=false`. `YouTubeID(url)` diekspor.
   d. `Highlight(text string, terms []string, maxRunes int) []views.Seg` — case-insensitive, segmen asli,
      potong ≤maxRunes dengan "…" sambil memastikan kecocokan pertama terlihat. `WeakMatch(text, title string,
      terms []string) bool` = tidak ada term (atau semua kata dari term multi-kata) yang muncul.
   e. `Upsert(ctx, tx pgx.Tx, keys *pseudo.Keys, scopeID string, it collect.RawItem, runID int64, rank int,
      matchedVariant string, terms []string) (Result{PostPK int64; IsNew bool}, error)`: validasi (native_id &
      url wajib; platform dikenal; created_at nol → precision `unknown`); authors_private (handle_enc Seal,
      handle_lookup Lookup; ON CONFLICT (platform, handle_lookup) DO UPDATE last_seen; display name & avatar URL
      terenkripsi); survey_authors untuk scope; posts UPSERT ON CONFLICT (platform,native_id) DO UPDATE metrik/
      image/title bila ada — idempoten; text_norm, content_hash (sha256 text_norm), minhash; url_public (X
      `https://x.com/i/status/<id>`, YouTube `https://www.youtube.com/watch?v=<id>`, berita = URL artikel, lainnya
      URL tanpa segmen handle bila memungkinkan); post_versions hanya bila text_hash berubah; post_metrics bila
      metrik berubah; post_links; run_items (ON CONFLICT DO NOTHING; match_type `weak_match` bila WeakMatch, else
      `keyword_match` atau dari item); image_url + image_hash (hex sha256(url) = kunci imgproxy).
      IsNew via `RETURNING (xmax = 0)`.
   f. Integration (`testpg.Start(t)`): upsert item sama 2× → 1 baris posts, 1 post_versions; teks berubah → 2
      versi; dua scope → author_hash berbeda untuk penulis sama; DestroyScope menghapus survey_authors scope dan
      ScopeKey berikutnya gagal; handle TIDAK muncul sebagai plaintext di posts/authors_private (cek semua kolom
      teks); run_items terisi; weak_match benar.
