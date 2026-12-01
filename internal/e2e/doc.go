package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const docHead = `# E2E M1 — pencarian live (` + "`opini e2e`" + `)

Harness ` + "`opini e2e`" + ` (paket ` + "`internal/e2e`" + `, collector fixture ` + "`internal/collect/fixture`" + `) menguji alur inti
M1 secara end-to-end di Chrome sungguhan dan mengukur anggaran kinerja PROMPT §3.9.

## Cara menjalankan

` + "```powershell" + `
# dari root repo (butuh Docker + Chrome); semua file sementara di E:\opini-data\tmp
go build -o bin\opini.exe .\cmd\opini
.\bin\opini.exe e2e                      # fixture testdata, headless, screenshot ke docs\screenshots
.\bin\opini.exe e2e --headful            # tampilkan jendela Chrome
.\bin\opini.exe e2e --live               # collector nyata (internet), tanpa post XSS
.\bin\opini.exe e2e --stream 20s --scroll 5s   # putaran cepat saat pengembangan
.\bin\opini.exe e2e --live --gpu --stream 45s --doc docs/E2E-live.md --out docs/screenshots/live   # + sentimen live (opini-gpu)
` + "```" + `

Opsi lain: ` + "`--out DIR`" + ` (screenshot), ` + "`--doc FILE`" + ` (Markdown hasil, kosong = tidak ditulis), ` + "`--query`" + `,
` + "`--fixture-delay`" + ` (jeda antar-item fixture, default 400 ms), ` + "`--chrome`" + `, ` + "`--tmp`" + `, ` + "`--testdata`" + `.
Kode keluar 1 bila ada pemeriksaan gagal.

` + "`--gpu`" + `: setelah Postgres uji siap, container ` + "`opini-gpu`" + ` utama dihentikan sementara (GPU satu pemilik) dan
` + "`opini-test-gpu-<acak>`" + ` (image ` + "`--gpu-image`" + `, default ` + "`opini-gpu:dev`" + `) dinyalakan pada DB uji yang sama; E2E menunggu log
"worker gpu berjalan". Pemeriksaan tambahan: dalam ≤ 15 s setelah kartu pertama, ≥ 80% kartu tampil berchip sentimen
(bukan "sentimen menyusul"), KPI "Sentimen bersih" terisi, dan chart sentimen punya seri bernilai > 0; setelah sesi selesai
semua post bertekst berlabel di DB (latensi & distribusi dicatat). Container uji dihapus dan ` + "`opini-gpu`" + ` dinyalakan lagi di akhir.

## Apa yang dilakukan

1. Menyalakan Postgres uji ` + "`opini-test-pg-<acak>`" + ` (pgvector/pgvector:pg17, data di tmpfs, dihapus di akhir) dan migrasi.
2. Konfigurasi terisolasi di ` + "`E:\\opini-data\\tmp\\e2e-*`" + ` (kunci instans acak, bukan secrets produksi); pengguna
   ` + "`e2e-admin`" + ` (admin) & ` + "`e2e-coder`" + ` (coder) dengan kata sandi acak di memori.
3. ` + "`collect.Override`" + ` untuk ` + "`gdelt`" + `, ` + "`gnews`" + `, ` + "`ytdlp`" + ` (fixture dari ` + "`testdata/`" + `, tanggal digeser ke "sekarang",
   jeda antar-item agar live) dan ` + "`portal`" + ` (post berjudul ` + "`<img src=x onerror=alert(1)>`" + ` di depan — prioritas portal + tanggal terbaru → pasti dirender —
   lalu ≤ 2 artikel nyata per situs dari ` + "`testdata/portal/*.html`" + ` lewat ` + "`portal.ParseHTML`" + `).
   Collector fixture bertanda ` + "`Offline()`" + `: worker tidak meng-enqueue thumbs/enrich_article/linkresolve untuk itemnya
   (tidak ada unduhan halaman/gambar situs asli; kartu memakai placeholder gambar). Pipeline lengkap diuji ` + "`--live`" + `.
4. Server (` + "`server.New`" + ` + ` + "`server.Extras`" + `) dan worker River (` + "`server.WorkerStarter`" + `) in-process di 127.0.0.1:port-acak.
5. Satu proses Chrome (` + "`UserDataDir`" + ` ` + "`E:\\opini-data\\tmp\\chrome-e2e`" + `), viewport 1536×730:
   login → ` + "`/pencarian`" + ` → "banjir Jakarta" mode Cepat → submit → time-to-first-card → scroll 10 s (p95 frame, long task)
   → chart ≥1 seri → streaming 60 s (CLS, node DOM, heap) → semua ChartCard aktif ≥1 seri → sesi selesai (DB)
   → tautan "Buka Sumber"/"Tonton" = ` + "`posts.source_url`" + ` DAN = URL golden tulisan tangan per item fixture (` + "`internal/e2e/golden_urls.go`" + `, bukan keluaran parser; hanya URL redirect Google News yang sudah di-resolve worker boleh beda; berita portal & GDELT serta YouTube wajib terwakili) → XSS
   → M3 peta provinsi: 38 provinsi di SVG, provinsi berwarna = provinsi ` + "`post_regions`" + ` sesi; klik provinsi teratas → panel
   kartu (semua kartu di provinsi itu menurut DB, jumlah = min(total, 24)) + kartu entitas terfilter (oob) + ` + "`?prov=`" + ` di URL;
   axe dengan filter aktif → chart entitas: state awal, lalu entitas tiruan (PER/NOR/GPE) disuntik ke tabel ` + "`entities`" + ` DB uji
   → "Hapus filter" → kartu entitas berisi tiga kelompok Orang/Organisasi/Lokasi → screenshot ` + "`m3-peta-*`" + `
   → axe light/dark + screenshot (1536×730, 1280×600, 1920×960)
   → semua halaman menu → dasbor survei (survei dibuat dari post sesi): peta + entitas + klik provinsi, axe gelap & terang,
   screenshot ` + "`m3-survei-*`" + ` → tab coder (BrowserContext terpisah): kartu tanpa ` + "`source_url`" + ` (bila ≠ ` + "`url_public`" + `) & nama asli (hanya di ` + "`.author-name`" + ` kartu non-berita; outlet berita = lembaga publik).
6. Sepanjang jalan: error konsol (` + "`Runtime.exceptionThrown`" + `, ` + "`Log.entryAdded`" + ` level error), pelanggaran CSP
   (listener ` + "`securitypolicyviolation`" + ` dipasang lewat ` + "`Page.addScriptToEvaluateOnNewDocument`" + `), dialog JS
   (` + "`Page.javascriptDialogOpening`" + ` → gagal). axe-core disuntik lewat ` + "`Runtime.evaluate`" + ` (tidak terkena CSP).

`

// WriteDoc menulis docs/E2E.md: cara jalan + hasil terakhir.
func WriteDoc(path string, r *Report, o Options) error {
	var b strings.Builder
	b.WriteString(docHead)
	fmt.Fprintf(&b, "## Hasil terakhir\n\nDijalankan %s, mode **%s**, durasi %s, kueri %q, stream %s, scroll %s.\n\n",
		r.Started.Format("2006-01-02 15:04 MST"), r.Mode, r.Duration.Round(time.Second), o.Query, o.StreamFor, o.ScrollFor)
	b.WriteString(r.Markdown())
	fmt.Fprintf(&b, "\nScreenshot: `%s/m1-*.png`.\n", filepath.ToSlash(o.OutDir))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("buat folder %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("tulis %s: %w", path, err)
	}
	return nil
}
