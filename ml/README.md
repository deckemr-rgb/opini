# ml/ — notebook dan skrip ML (Python, di luar opini.exe)

| Berkas | Fungsi |
|---|---|
| `finetune_multihead.ipynb` | **[MANUAL, M3]** fine-tune IndoBERTweet multihead (sentimen SmSA + emosi EmoT) di Kaggle, ekspor ONNX |
| `check_notebook.py` | validasi statis notebook + uji sel praproses/tokenisasi di laptop (CPU, 50 sampel) |
| `testdata/normalize_cases.json` | kasus normalisasi teks bersama notebook ↔ Go (`nlp.NormalizeTweet`) |
| `export_onnx.py` | ekspor model HF text-classification biasa ke ONNX (baseline w11wo) |
| `e5_reference.py` | referensi embedding e5 untuk uji kesetaraan Go |

---

## Fine-tune multihead di Kaggle (langkah klik demi klik)

**Tujuan:** menghasilkan folder `indobertweet-multihead` (model ONNX satu encoder, head sentimen + emosi) lalu
memasangnya di `E:\opini-data\models\onnx\`. Selama folder ini belum ada, Opini memakai baseline sentimen
`w11wo/indonesian-roberta-base-sentiment-classifier` dan grafik **Emosi** menampilkan "Emosi belum tersedia".
Langkah ini opsional dan **tidak memblokir M4**.

Kebutuhan: akun Kaggle milik Anda sendiri yang **sudah diverifikasi nomor telepon** (syarat GPU dan Internet di
notebook). Agen tidak pernah login ke Kaggle dan tidak meminta kredensial apa pun. Kuota GPU gratis Kaggle
±30 jam/minggu; notebook ini butuh ±25–40 menit di T4 (perkiraan, belum diukur).

### A. Unggah notebook

1. Buka <https://www.kaggle.com> dan login dengan akun Anda.
2. Klik **Create** (tombol `+` di kiri atas) → **New Notebook**.
3. Di notebook kosong, klik menu **File** → **Import Notebook**.
4. Pilih tab **File**, klik **Browse Files**, pilih `E:\Superapp\opini\ml\finetune_multihead.ipynb`, lalu klik **Import**.
   Notebook kosong tergantikan oleh 23 sel notebook ini.
5. (Opsional) Klik judul di kiri atas dan ganti menjadi `opini-finetune-multihead`.

### B. Atur sesi

Panel kanan **Session options** (bila tertutup: klik ikon `>|` di kanan atas, atau menu **Settings**):

6. **Accelerator** → pilih **GPU T4 x2** (atau **GPU P100**). Notebook memakai satu GPU saja. Konfirmasi dialog
   kuota bila muncul.
7. **Internet** → **On**. Notebook mengunduh model dari Hugging Face dan data IndoNLU dari GitHub.
8. **Persistence** dibiarkan default (**No persistence**). **Environment** dibiarkan default (*Pin to original
   environment* boleh juga).

### C. Jalankan

9. Klik **Run All** (ikon ⏩ di bilah atas, atau menu **Run** → **Run all**).
10. Tunggu sampai semua sel selesai (sel 1 memasang pustaka yang dipin; pesan "restart kernel" dari pip **tidak**
    perlu diikuti). Yang perlu diperhatikan:
    - sel **Pelatihan** mencetak satu baris per epoch (`valid_macro_f1` sentimen dan emosi);
    - sel **Evaluasi test** mencetak F1 per kelas untuk kedua head dan matriks kebingungan;
    - sel **Verifikasi** harus diakhiri `VERIFIKASI OK: selisih maks ONNX vs PyTorch = …`;
    - sel terakhir mencetak `SHA256SUMS` dan `paket: /kaggle/working/indobertweet-multihead.zip`.
11. Bila sel gagal karena GPU tidak ada ("PERINGATAN: tanpa GPU"), ulangi langkah 6 lalu **Run All** lagi.
    Bila gagal karena unduhan (Internet), periksa langkah 7.

### D. Unduh hasil

12. Di panel kanan, buka bagian **Output** (atau **Data** → **Output** → `/kaggle/working`).
13. Klik ⋮ di samping `indobertweet-multihead.zip` → **Download**. Simpan ke `E:\opini-data\tmp\` (bukan C:).
    Bila browser menyimpan ke `Downloads` di C:, pindahkan berkasnya ke `E:\opini-data\tmp\` lalu hapus dari C:.
14. (Disarankan) Salin juga keluaran sel **Evaluasi test** atau unduh `indobertweet-multihead/metrics.json`
    untuk dicatat di `docs/BENCH.md`.

### E. Memasang hasil di laptop

Jalankan di PowerShell:

```powershell
# 1. ekstrak ke folder model (zip berisi folder indobertweet-multihead\)
Expand-Archive -Path E:\opini-data\tmp\indobertweet-multihead.zip -DestinationPath E:\opini-data\models\onnx\ -Force

# 2. periksa isi: model.onnx, tokenizer.json, config.json, heads.json, metrics.json, SHA256SUMS
Get-ChildItem E:\opini-data\models\onnx\indobertweet-multihead

# 3. cocokkan sha256 dengan SHA256SUMS
Set-Location E:\opini-data\models\onnx\indobertweet-multihead
Get-Content SHA256SUMS | ForEach-Object {
  $h, $f = $_ -split '\s+', 2
  $ok = (Get-FileHash $f -Algorithm SHA256).Hash.ToLower() -eq $h
  "{0}  {1}" -f ($(if ($ok) {'OK  '} else {'BEDA'})), $f
}
```

Semua baris harus `OK`. Lalu muat ulang worker GPU agar model terdeteksi (deteksi folder terjadi saat worker
start):

```powershell
docker restart opini-gpu
docker logs --since 2m opini-gpu 2>&1 | Select-String "multihead"
```

Log yang diharapkan: `model multihead dipakai (sentimen + emosi)` dengan `versi` = `model_version` di
`heads.json`. Bila muncul `model multihead tidak valid, memakai baseline sentimen`, pesan `err` menyebut berkas
yang hilang atau tidak cocok. Server web (`opini serve`) memeriksa folder yang sama tiap 30 detik: grafik Emosi
berubah dari "Emosi belum tersedia" menjadi "Emosi sedang dianalisis", lalu menampilkan distribusi setelah post
baru dilabeli.

Pengaturan lanjutan (env container `opini-gpu`):
- `OPINI_MULTIHEAD_MODEL=<folder>` memakai folder lain; `OPINI_MULTIHEAD_MODEL=off` memaksa baseline w11wo.
- Label disimpan dengan `model_id = opini/indobertweet-multihead` dan `model_version` dari `heads.json`. Post yang
  sudah berlabel baseline tidak dilabeli ulang otomatis; post baru memakai model multihead.

### F. Melepas model (kembali ke baseline)

Pindahkan folder `E:\opini-data\models\onnx\indobertweet-multihead` ke `E:\opini-data\tmp\` lalu
`docker restart opini-gpu`. Label emosi lama tetap tersimpan dan tetap ditampilkan.

---

## Format folder `indobertweet-multihead`

| Berkas | Isi |
|---|---|
| `model.onnx` | input `input_ids`, `attention_mask`, `token_type_ids` (int64 `[batch, seq]`); **keluaran tunggal** `logits` `[batch, 8]` = logit sentimen (3) lalu emosi (5), urut `heads.json` |
| `tokenizer.json` | WordPiece uncased IndoBERTweet (dibaca hugot/go-huggingface) |
| `config.json` | `id2label` = `"sentiment:positive"`, …, `"emotion:sadness"` (urut indeks logit) |
| `heads.json` | `format: opini-multihead/1`, `model_id`, `model_version`, `max_tokens`, `normalize: indobertweet-v1`, daftar head + label, metadata pelatihan (seed, sha256 data, versi pustaka, F1 test) |
| `metrics.json` | riwayat epoch + F1 per kelas test |
| `SHA256SUMS` | sha256 semua berkas |

Skor per head di Go: hugot menghitung softmax atas 8 logit, lalu `MultiheadSpec.SplitHeads` menormalisasi ulang
tiap irisan head (hasilnya sama persis dengan softmax per head; dicek juga di sel Verifikasi). Teks dinormalisasi
`nlp.NormalizeTweet` (karakter format seperti zero-width dibuang, URL → `httpurl`, mention → `@user`, huruf kecil), identik dengan `normalize_tweet` di notebook.

## Uji lokal notebook (tanpa GPU)

Membuktikan sel praproses dan tokenisasi berjalan, tanpa melatih. Data IndoNLU diunduh sekali ke `E:`:

```powershell
$env:HF_HOME='E:\hf'; $env:UV_CACHE_DIR='E:\uv\cache'; $env:PYTHONUTF8='1'
$d='E:\opini-data\tmp\m3-finetune\data'; New-Item -ItemType Directory -Force $d | Out-Null
$c='ce728f6926a36174b9923dfe49d6a6839b6e9bb7'
foreach ($f in 'smsa_doc-sentiment-prosa/train_preprocess.tsv','smsa_doc-sentiment-prosa/valid_preprocess.tsv',
               'smsa_doc-sentiment-prosa/test_preprocess.tsv','emot_emotion-twitter/train_preprocess.csv',
               'emot_emotion-twitter/valid_preprocess.csv','emot_emotion-twitter/test_preprocess.csv') {
  Invoke-WebRequest "https://raw.githubusercontent.com/IndoNLP/indonlu/$c/dataset/$f" -OutFile (Join-Path $d ($f -replace '/','_'))
}
uv run --no-project --python 3.12 --with nbformat==5.11.1 --with pandas==3.1.2 `
  --with transformers==5.25.0 --with tokenizers==0.23.3 python -I ml/check_notebook.py --data $d
```

Keluaran terakhir yang diharapkan: `SEMUA OK`. Sel notebook memverifikasi sha256 setiap berkas data.
