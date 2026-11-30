# Fixture GDELT DOC 2.0 (dicek 2026-12-01)

| File | Asal |
|---|---|
| `error_invalid_country.txt` | **Respons live** untuk `sourcecountry:IDN` → teks polos `Invalid/Unsupported Country.` (HTTP 200). |
| `empty_ID.json` | **Respons live** `{}` (HTTP 200) untuk `"banjir jakarta" sourcecountry:ID`; `sourcecountry:indonesia` dan tanpa filter negara juga `{}`. |
| `error_rate_limit.txt` | **Respons live** HTTP 429, teks polos "Please limit requests to one every 5 seconds ...". |
| `artlist_sample.json` | **SINTETIS** — disusun mengikuti skema artlist terdokumentasi (`url, url_mobile, title, seendate, socialimage, domain, language, sourcecountry`) karena selama verifikasi semua query live mengembalikan `{}` atau 429. Domain `contoh-berita*.id` fiktif. Ganti dengan respons nyata saat GDELT mengembalikan artikel. |
