package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

// Generator post sintetis Indonesia untuk bench Postgres M0b(5). Deterministik per (seed, indeks):
// post ke-i selalu sama, tidak bergantung urutan pembuatan, sehingga jalur ingest dan jalur muat
// massal bisa membuat post yang berbeda (rentang indeks berbeda) secara paralel tanpa bentrok native_id.

// GenParams mengatur generator.
type GenParams struct {
	Seed uint64
	// End batas atas created_at (eksklusif). Default 2026-12-01 00:00 WIB agar hasil tidak bergantung jam.
	End time.Time
	// Days rentang tanggal ke belakang dari End (default 90).
	Days int
	// AuthorPool jumlah penulis berbeda per platform sosial (default 20.000).
	AuthorPool int
}

// DefaultGenEnd batas atas tanggal default (2026-12-01 00:00 WIB).
var DefaultGenEnd = time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)

func (p GenParams) withDefaults() GenParams {
	if p.End.IsZero() {
		p.End = DefaultGenEnd
	}
	if p.Days <= 0 {
		p.Days = 90
	}
	if p.AuthorPool <= 0 {
		p.AuthorPool = 20000
	}
	return p
}

// PlatformShare bobot platform (persen, jumlah 100): campuran yang diharapkan setelah M2–M3
// (berita & YouTube dominan, sosial lain menyusul).
var PlatformShare = []struct {
	Platform string
	Pct      int
}{
	{collect.News, 35}, {collect.YouTube, 14}, {collect.X, 15}, {collect.TikTok, 8},
	{collect.Instagram, 7}, {collect.Facebook, 6}, {collect.Telegram, 8}, {collect.Kaskus, 3},
	{collect.PlayStore, 2}, {collect.Threads, 2},
}

func pickPlatform(r *rand.Rand) string {
	x := r.IntN(100)
	for _, s := range PlatformShare {
		if x < s.Pct {
			return s.Platform
		}
		x -= s.Pct
	}
	return collect.News
}

// topik isu kebijakan (urutan = popularitas; dipilih Zipf).
type topik struct {
	kunci   []string // frasa kunci isu
	pelaku  []string // aktor
	hashtag []string
}

var topikList = []topik{
	{[]string{"banjir", "banjir rob", "genangan air", "tanggul jebol", "luapan sungai"}, []string{"BPBD", "warga", "Pemprov", "Dinas SDA", "Basarnas"}, []string{"#banjir", "#banjirjakarta"}},
	{[]string{"harga beras", "beras mahal", "stok beras", "beras impor", "operasi pasar beras"}, []string{"Bulog", "pedagang pasar", "Kementan", "ibu rumah tangga", "Bapanas"}, []string{"#berasmahal"}},
	{[]string{"BBM subsidi", "harga pertalite", "antrean SPBU", "solar langka", "kenaikan BBM"}, []string{"Pertamina", "sopir angkot", "Kementerian ESDM", "ojol", "nelayan"}, []string{"#bbmnaik", "#tolakkenaikanbbm"}},
	{[]string{"makan bergizi gratis", "program MBG", "keracunan MBG", "dapur MBG", "menu makan siang sekolah"}, []string{"Badan Gizi Nasional", "orang tua murid", "kepala sekolah", "guru", "DPR"}, []string{"#makanbergizigratis", "#mbg"}},
	{[]string{"judi online", "situs judol", "pinjaman online", "pinjol ilegal", "rekening judol"}, []string{"Komdigi", "OJK", "polisi", "PPATK", "korban"}, []string{"#judol", "#berantasjudol"}},
	{[]string{"PHK massal", "pabrik tekstil tutup", "pesangon", "lowongan kerja", "pengangguran"}, []string{"buruh", "serikat pekerja", "Kemnaker", "Apindo", "karyawan"}, []string{"#phkmassal"}},
	{[]string{"kenaikan PPN", "PPN 12 persen", "pajak", "tarif pajak", "restitusi pajak"}, []string{"Kemenkeu", "Ditjen Pajak", "pelaku UMKM", "ekonom", "Sri Mulyani"}, []string{"#tolakppn12persen", "#pajakrakyat"}},
	{[]string{"korupsi", "suap proyek", "OTT KPK", "korupsi timah", "dana desa"}, []string{"KPK", "Kejaksaan Agung", "ICW", "kepala desa", "tersangka"}, []string{"#savekpk"}},
	{[]string{"KRL", "commuter line", "gangguan KRL", "tarif KRL", "LRT"}, []string{"KAI Commuter", "penumpang", "Kemenhub", "pengguna KRL", "Dishub"}, []string{"#krl"}},
	{[]string{"BPJS Kesehatan", "iuran BPJS", "antrean rumah sakit", "kelas rawat inap standar", "obat langka"}, []string{"BPJS", "pasien", "Kemenkes", "dokter", "rumah sakit"}, []string{"#bpjs"}},
	{[]string{"pilkada", "politik uang", "debat cagub", "hasil quick count", "sengketa pilkada"}, []string{"KPU", "Bawaslu", "paslon", "relawan", "MK"}, []string{"#pilkada2026"}},
	{[]string{"macet", "kemacetan parah", "jalan rusak", "jalan berlubang", "tol"}, []string{"Dishub", "pengendara", "Dinas PUPR", "polantas", "Jasa Marga"}, []string{"#jalanrusak"}},
	{[]string{"polusi udara", "kualitas udara buruk", "ISPA", "asap pabrik", "uji emisi"}, []string{"KLHK", "aktivis lingkungan", "Dinkes", "warga", "Walhi"}, []string{"#polusiudara"}},
	{[]string{"UKT mahal", "biaya kuliah", "KIP Kuliah", "PTN BH", "beasiswa"}, []string{"mahasiswa", "BEM", "Kemendikti", "rektor", "orang tua"}, []string{"#uktmahal"}},
	{[]string{"stunting", "gizi buruk", "posyandu", "imunisasi", "angka kematian ibu"}, []string{"kader posyandu", "Kemenkes", "bidan desa", "BKKBN", "Dinkes"}, []string{"#cegahstunting"}},
	{[]string{"IKN", "ibu kota Nusantara", "Otorita IKN", "pemindahan ASN", "investor IKN"}, []string{"Otorita IKN", "ASN", "pengamat", "Bappenas", "warga lokal"}, []string{"#ikn"}},
	{[]string{"gempa", "gempa bumi", "tsunami", "erupsi gunung", "longsor"}, []string{"BMKG", "PVMBG", "BNPB", "pengungsi", "relawan"}, []string{"#prayfor"}},
	{[]string{"honorer", "PPPK", "CPNS", "seleksi PPPK", "tunjangan guru"}, []string{"guru honorer", "KemenPAN-RB", "BKN", "PGRI", "pemda"}, []string{"#honorer"}},
	{[]string{"elpiji 3 kg", "gas melon langka", "pangkalan elpiji", "subsidi elpiji", "harga gas"}, []string{"Pertamina", "pemilik warung", "ibu rumah tangga", "agen", "Kementerian ESDM"}, []string{"#gasmelonlangka"}},
	{[]string{"tarif listrik", "token listrik", "pemadaman listrik", "PLN", "subsidi listrik"}, []string{"PLN", "pelanggan", "Kementerian ESDM", "YLKI", "warga"}, []string{"#listrikmahal"}},
	{[]string{"kebakaran hutan", "karhutla", "kabut asap", "titik panas", "lahan gambut"}, []string{"Manggala Agni", "BPBD", "KLHK", "petani", "perusahaan sawit"}, []string{"#karhutla"}},
	{[]string{"tilang elektronik", "ETLE", "razia", "SIM", "pajak kendaraan"}, []string{"Korlantas", "pengendara", "Samsat", "polisi", "pengemudi"}, []string{"#etle"}},
	{[]string{"tapera", "rumah subsidi", "KPR", "harga rumah", "backlog perumahan"}, []string{"BP Tapera", "pekerja", "pengembang", "Kementerian PKP", "milenial"}, []string{"#tolaktapera"}},
	{[]string{"harga cabai", "harga bawang", "inflasi pangan", "harga telur", "minyak goreng"}, []string{"pedagang", "BPS", "Kemendag", "petani", "ibu-ibu"}, []string{"#minyakgorengmahal"}},
	{[]string{"pupuk subsidi", "gagal panen", "harga gabah", "irigasi", "kartu tani"}, []string{"petani", "Kementan", "Pupuk Indonesia", "penyuluh", "kelompok tani"}, []string{"#pupuklangka"}},
	{[]string{"demo mahasiswa", "unjuk rasa", "RUU", "revisi UU", "omnibus law"}, []string{"mahasiswa", "DPR", "aparat", "koalisi masyarakat sipil", "buruh"}, []string{"#tolakruu", "#mahasiswabergerak"}},
	{[]string{"ojol", "tarif ojek online", "potongan aplikator", "kurir paket", "driver online"}, []string{"pengemudi ojol", "aplikator", "Kemenhub", "Garda", "konsumen"}, []string{"#ojolbersatu"}},
	{[]string{"sampah", "TPA penuh", "bank sampah", "sampah plastik", "TPST"}, []string{"DLH", "pemulung", "warga", "pemkot", "aktivis"}, []string{"#darurat_sampah"}},
	{[]string{"timnas", "PSSI", "naturalisasi pemain", "suporter", "Liga 1"}, []string{"PSSI", "suporter", "pelatih", "Menpora", "pemain"}, []string{"#timnasday"}},
	{[]string{"air bersih", "PDAM", "kekeringan", "krisis air", "sumur kering"}, []string{"PDAM", "warga", "BPBD", "pemda", "relawan"}, []string{"#krisisair"}},
}

// zipfW bobot kumulatif topik (s≈1): topik awal jauh lebih sering → selektivitas FTS bervariasi.
var zipfCum = func() []float64 {
	c := make([]float64, len(topikList))
	sum := 0.0
	for i := range topikList {
		sum += 1 / math.Pow(float64(i+1), 1.0)
		c[i] = sum
	}
	for i := range c {
		c[i] /= sum
	}
	return c
}()

func pickTopik(r *rand.Rand) *topik {
	x := r.Float64()
	for i, c := range zipfCum {
		if x <= c {
			return &topikList[i]
		}
	}
	return &topikList[len(topikList)-1]
}

// wilayah nama yang dikenali gazetteer (provinsi/kab/kota) + yang tidak (tingkat kecamatan) agar geoparse realistis.
var wilayah = []string{"Jakarta", "Jakarta Utara", "Jakarta Timur", "Kota Bandung", "Kabupaten Bogor", "Kota Bekasi", "Kota Depok",
	"Tangerang", "Kota Surabaya", "Kota Semarang", "Yogyakarta", "Kota Medan", "Kota Makassar", "Kota Palembang",
	"Kota Denpasar", "Balikpapan", "Kota Pontianak", "Kabupaten Garut", "Kabupaten Cianjur", "Jawa Barat", "Jawa Tengah",
	"Jawa Timur", "Sumatera Utara", "Sulawesi Selatan", "Kalimantan Timur", "Papua", "Aceh", "Nusa Tenggara Timur",
	"Kabupaten Merauke", "Kota Padang", "Kota Malang", "Kabupaten Sleman", "Kota Batam", "Kota Manado", "Lampung",
	"Kota Samarinda", "Kabupaten Karawang", "Kota Solo", "Kecamatan Cilincing", "Desa Sukamaju", "kampung kami", "daerah kami"}

var opini = []string{"sangat mengecewakan", "cukup membantu", "makin parah", "belum ada solusi", "patut diapresiasi",
	"terlalu lambat", "tidak masuk akal", "sudah lebih baik", "membingungkan warga", "memberatkan rakyat kecil",
	"perlu dievaluasi total", "jauh dari harapan", "lumayan cepat", "tidak transparan", "jadi sorotan"}

var namaDepan = []string{"Budi", "Siti", "Agus", "Dewi", "Rizky", "Putri", "Andi", "Nur", "Hendra", "Ayu", "Joko", "Rina",
	"Fajar", "Lestari", "Bambang", "Wulan", "Yusuf", "Indah", "Dimas", "Ratna", "Arif", "Maya", "Teguh", "Sari"}
var namaBelakang = []string{"Santoso", "Wijaya", "Hidayat", "Saputra", "Nugroho", "Rahmawati", "Siregar", "Lubis",
	"Pratama", "Kusuma", "Simanjuntak", "Hakim", "Setiawan", "Purnomo", "Situmorang", "Harahap", "Wibowo", "Ramadhan"}
var hari = []string{"Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu", "Minggu"}

var outletList = []struct{ domain, collector string }{
	{"detik.com", "portal:detik"}, {"kompas.com", "portal:kompas"}, {"cnnindonesia.com", "gnews"},
	{"tribunnews.com", "gdelt"}, {"liputan6.com", "gnews"}, {"tempo.co", "portal:tempo"}, {"antaranews.com", "portal:antara"},
	{"kumparan.com", "gnews"}, {"okezone.com", "gdelt"}, {"sindonews.com", "gdelt"}, {"republika.co.id", "gnews"},
	{"merdeka.com", "gdelt"}, {"suara.com", "gdelt"}, {"idntimes.com", "gnews"}, {"jpnn.com", "gdelt"},
	{"bisnis.com", "gnews"}, {"katadata.co.id", "gnews"}, {"cnbcindonesia.com", "gnews"}, {"tirto.id", "gnews"},
	{"jawapos.com", "gdelt"}, {"pikiran-rakyat.com", "gdelt"}, {"radarbogor.id", "gdelt"}, {"tribunjateng.com", "gdelt"},
	{"bantenhits.com", "gdelt"}, {"kabarpapua.co", "gdelt"},
}

var appList = []string{"com.bpjs.mobile", "id.go.pajak.mpajak", "com.pertamina.mypertamina", "id.co.pln.mobile",
	"com.kai.commuter", "id.go.kemkes.satusehat", "com.gojek.app", "com.grabtaxi.passenger"}

var tembungSosial = []string{"bgt", "gak", "udh", "yg", "anjir", "parah", "wkwk", "sumpah", "jujurly", "plis", "dong",
	"sih", "kok", "deh", "lho", "btw", "min", "kak", "gaes", "mantul"}

// pick memilih elemen acak.
func pick(r *rand.Rand, s []string) string { return s[r.IntN(len(s))] }

func tanggalTeks(r *rand.Rand) string {
	return fmt.Sprintf("%s (%d/%d/2026)", pick(r, hari), 1+r.IntN(28), 9+r.IntN(4))
}

func namaOrang(r *rand.Rand) string { return pick(r, namaDepan) + " " + pick(r, namaBelakang) }

// kalimatBerita satu kalimat gaya berita tentang topik t.
func kalimatBerita(r *rand.Rand, t *topik) string {
	k, p, w := pick(r, t.kunci), pick(r, t.pelaku), pick(r, wilayah)
	switch r.IntN(10) {
	case 0:
		return fmt.Sprintf("%s menyoroti %s di %s yang dinilai %s.", p, k, w, pick(r, opini))
	case 1:
		return fmt.Sprintf("Hal itu disampaikan %s, %s, kepada wartawan di %s, %s.", namaOrang(r), p, w, tanggalTeks(r))
	case 2:
		return fmt.Sprintf("Menurut %s, penanganan %s di %s masih %s.", p, k, w, pick(r, opini))
	case 3:
		return fmt.Sprintf("Data yang dihimpun menunjukkan sedikitnya %d warga terdampak %s dalam sepekan terakhir.", 10+r.IntN(5000), k)
	case 4:
		return fmt.Sprintf("Anggaran sebesar Rp %d miliar disiapkan untuk mengatasi %s tahun ini.", 1+r.IntN(900), k)
	case 5:
		return fmt.Sprintf("\"Kami minta %s segera turun tangan soal %s,\" kata %s.", p, k, namaOrang(r))
	case 6:
		return fmt.Sprintf("Sebelumnya, %s sempat menjadi perbincangan warganet setelah video %s di %s viral.", k, p, w)
	case 7:
		return fmt.Sprintf("Pengamat kebijakan publik %s menilai langkah %s terkait %s %s.", namaOrang(r), p, k, pick(r, opini))
	case 8:
		return fmt.Sprintf("Hingga berita ini diturunkan, %s belum memberikan keterangan resmi terkait %s.", p, k)
	default:
		return fmt.Sprintf("Warga %s mengeluhkan %s yang terjadi sejak %s.", w, k, tanggalTeks(r))
	}
}

// kalimatSosial satu kalimat gaya media sosial (slang, hashtag, mention, kadang tautan).
func kalimatSosial(r *rand.Rand, t *topik) string {
	k, p, w := pick(r, t.kunci), pick(r, t.pelaku), pick(r, wilayah)
	var s string
	switch r.IntN(9) {
	case 0:
		s = fmt.Sprintf("%s di %s %s %s", k, w, pick(r, opini), pick(r, tembungSosial))
	case 1:
		s = fmt.Sprintf("udh berapa kali %s begini, %s ke mana aja?", k, p)
	case 2:
		s = fmt.Sprintf("gimana nih %s? %s makin parah %s", p, k, pick(r, tembungSosial))
	case 3:
		s = fmt.Sprintf("jujur gak ngerti lagi sama %s, %s", k, pick(r, opini))
	case 4:
		s = fmt.Sprintf("@%s tolong dong %s di %s diberesin", strings.ToLower(strings.ReplaceAll(p, " ", "")), k, w)
	case 5:
		s = fmt.Sprintf("baca ini dulu soal %s https://www.%s/berita/%d", k, outletList[r.IntN(len(outletList))].domain, r.IntN(1e7))
	case 6:
		s = fmt.Sprintf("salut buat %s yang gercep nanganin %s di %s", p, k, w)
	case 7:
		s = fmt.Sprintf("%s lagi, %s lagi. capek bgt jadi rakyat", k, k)
	default:
		s = fmt.Sprintf("info %s hari ini di %s: %s", k, w, pick(r, opini))
	}
	if r.IntN(3) == 0 {
		s += " " + pick(r, t.hashtag)
	}
	return s
}

func judulBerita(r *rand.Rand, t *topik) string {
	k, p, w := pick(r, t.kunci), pick(r, t.pelaku), pick(r, wilayah)
	switch r.IntN(6) {
	case 0:
		return fmt.Sprintf("%s Soroti %s di %s", p, titleCase(k), w)
	case 1:
		return fmt.Sprintf("%s di %s, %s Janji Lakukan Evaluasi", titleCase(k), w, p)
	case 2:
		return fmt.Sprintf("Warga %s Keluhkan %s, Ini Kata %s", w, titleCase(k), p)
	case 3:
		return fmt.Sprintf("%d Fakta %s yang Perlu Diketahui", 3+r.IntN(8), titleCase(k))
	case 4:
		return fmt.Sprintf("%s: %s %s", titleCase(k), p, titleCase(pick(r, opini)))
	default:
		return fmt.Sprintf("Update %s di %s %s", titleCase(k), w, tanggalTeks(r))
	}
}

func titleCase(s string) string {
	w := strings.Fields(s)
	for i, x := range w {
		if x == strings.ToLower(x) && x != "" {
			w[i] = strings.ToUpper(x[:1]) + x[1:]
		}
	}
	return strings.Join(w, " ")
}

// panjangTarget panjang teks (karakter) log-normal di antara lo..hi dengan median med.
func panjangTarget(r *rand.Rand, lo, med, hi int) int {
	v := float64(med) * math.Exp(r.NormFloat64()*0.6)
	return max(lo, min(hi, int(v)))
}

func isiTeks(r *rand.Rand, t *topik, target int, sosial bool) string {
	var b strings.Builder
	for b.Len() < target {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		if sosial {
			b.WriteString(kalimatSosial(r, t))
		} else {
			b.WriteString(kalimatBerita(r, t))
		}
		// sesekali ganti topik (post menyinggung beberapa isu)
		if r.IntN(8) == 0 {
			t = pickTopik(r)
		}
	}
	return b.String()
}

// potong memangkas s ke ≤ n rune di batas kata.
func potong(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	cut := string(rs[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return cut
}

const b62 = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

func kode(r *rand.Rand, n int, alfabet string) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alfabet[r.IntN(len(alfabet))]
	}
	return string(b)
}

// perm32 bijeksi pada uint32 (kali bilangan ganjil + xorshift kanan): indeks berurutan → ID tampak acak
// (seperti ID platform asli, sehingga sisipan ke indeks unik tidak selalu di ujung kanan btree).
func perm32(x uint32) uint32 {
	x *= 0x9E3779B1
	x ^= x >> 16
	x *= 0x85EBCA6B
	x ^= x >> 13
	x *= 0xC2B2AE35
	x ^= x >> 16
	return x
}

// idUnik ID unik untuk indeks i: ekor lebar tetap = perm32(i) dalam basis len(alfabet) (injektif),
// didahului padding acak sampai panjang n. Unik untuk semua i < 2^32 apa pun padding-nya.
func idUnik(r *rand.Rand, i, n int, alfabet string) string {
	base := uint64(len(alfabet))
	w, lim := 0, uint64(1)
	for lim < 1<<32 {
		lim *= base
		w++
	}
	x := uint64(perm32(uint32(i)))
	tail := make([]byte, w)
	for k := w - 1; k >= 0; k-- {
		tail[k] = alfabet[x%base]
		x /= base
	}
	return kode(r, max(0, n-w), alfabet) + string(tail)
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(s) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() > 80 {
			break
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func metrik(r *rand.Rand, keys ...string) map[string]int64 {
	m := map[string]int64{}
	base := math.Exp(r.NormFloat64()*1.8 + 3) // log-normal: mayoritas kecil, ekor panjang (viral)
	for _, k := range keys {
		f := 1.0
		switch k {
		case "view":
			f = 40
		case "comment":
			f = 0.15
		case "share":
			f = 0.08
		}
		m[k] = int64(base * f * (0.5 + r.Float64()))
	}
	return m
}

// genRand RNG per post: deterministik dari (seed, i).
func genRand(seed uint64, i int) *rand.Rand {
	return rand.New(rand.NewPCG(seed^0x5851f42d4c957f2d, uint64(i)*0x9e3779b97f4a7c15+1))
}

// AuthorHandle handle penulis ke-idx untuk platform (deterministik).
func AuthorHandle(platform string, idx int) string {
	switch platform {
	case collect.YouTube:
		return fmt.Sprintf("kanalwarga%d", idx)
	case collect.Telegram:
		return fmt.Sprintf("info_warga_%d", idx)
	default:
		return fmt.Sprintf("warga_%s%d", platform, idx)
	}
}

// pickAuthor indeks penulis Zipf-ish (sedikit akun sangat aktif, banyak akun sekali posting).
func pickAuthor(r *rand.Rand, pool int) int {
	u := r.Float64()
	return int(math.Pow(u, 2.2) * float64(pool))
}

// GenPost membuat post sintetis ke-i (deterministik). Tanggal created_at seragam dalam rentang
// Days hari sebelum End dengan pola harian (lebih ramai siang–malam).
func GenPost(p GenParams, i int) collect.RawItem {
	p = p.withDefaults()
	r := genRand(p.Seed, i)
	t := pickTopik(r)
	pf := pickPlatform(r)
	// tanggal: hari seragam, jam berbobot (pagi sepi)
	day := r.IntN(p.Days)
	jam := []int{0, 1, 5, 6, 7, 8, 9, 10, 11, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 20, 20, 21, 21, 22, 23}[r.IntN(25)]
	created := p.End.Add(-time.Duration(day+1) * 24 * time.Hour).Add(time.Duration(jam)*time.Hour + time.Duration(r.IntN(3600))*time.Second)
	it := collect.RawItem{Platform: pf, CreatedAt: created.UTC(), CreatedAtPrecision: "exact", Lang: "id", MatchType: "keyword_match"}
	if r.IntN(25) == 0 {
		it.Lang = "en"
	}
	author := func() {
		idx := pickAuthor(r, p.AuthorPool)
		h := AuthorHandle(pf, idx)
		it.Author = collect.Author{Handle: h, Name: namaOrang(r), Followers: int64(math.Exp(r.NormFloat64()*2 + 6)),
			URL: "https://" + pf + ".example/" + h}
		if idx%7 == 0 {
			it.Author.Location = pick(r, wilayah)
		}
	}
	switch pf {
	case collect.News:
		o := outletList[int(math.Pow(r.Float64(), 1.6)*float64(len(outletList)))]
		it.Outlet = o.domain
		it.Collector = o.collector
		it.Title = judulBerita(r, t)
		it.URL = fmt.Sprintf("https://www.%s/berita/%s/%s", o.domain, idUnik(r, i, 10, b62[:10]), slug(it.Title))
		sum := sha256.Sum256([]byte(it.URL))
		it.NativeID = hex.EncodeToString(sum[:])
		if r.IntN(100) < 45 {
			it.Text = isiTeks(r, t, panjangTarget(r, 1200, 2800, 7000), false)
			it.TextOrigin = "article"
		} else {
			it.Text = potong(isiTeks(r, t, panjangTarget(r, 120, 220, 400), false), 400)
		}
		if r.IntN(100) < 80 {
			it.ImageURL = fmt.Sprintf("https://cdn.%s/img/%d/%s.jpg", o.domain, 2026, kode(r, 16, b62))
		}
		if r.IntN(100) < 15 {
			it.CreatedAtPrecision = "day"
		}
	case collect.YouTube:
		author()
		id := idUnik(r, i, 11, b62+"-_")
		it.NativeID = id
		it.URL = "https://www.youtube.com/watch?v=" + id
		it.Title = potong(judulBerita(r, t), 100)
		it.Text = isiTeks(r, t, panjangTarget(r, 60, 450, 3000), r.IntN(2) == 0)
		it.TextOrigin = "post"
		it.ImageURL = "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg"
		it.DurationS = 30 + int(math.Exp(r.NormFloat64()*1.1+5.5))
		it.Metrics = metrik(r, "view", "like", "comment")
		it.Collector = "ytdlp"
	case collect.X:
		author()
		id := strconv.FormatInt(1_850_000_000_000_000_000+int64(i)*7919+int64(r.IntN(7919)), 10)
		it.NativeID = id
		it.URL = "https://x.com/" + it.Author.Handle + "/status/" + id
		it.Text = potong(isiTeks(r, t, panjangTarget(r, 25, 140, 280), true), 280)
		it.Metrics = metrik(r, "like", "comment", "share", "view")
		it.Collector = "twscrape"
	case collect.TikTok:
		author()
		id := strconv.FormatInt(7_400_000_000_000_000_000+int64(i)*7919+int64(r.IntN(7919)), 10)
		it.NativeID = id
		it.URL = "https://www.tiktok.com/@" + it.Author.Handle + "/video/" + id
		it.Text = potong(isiTeks(r, t, panjangTarget(r, 15, 90, 300), true), 300)
		it.ImageURL = "https://p16-sign.tiktokcdn.com/obj/" + kode(r, 24, b62) + ".jpeg"
		it.DurationS = 8 + r.IntN(170)
		it.Metrics = metrik(r, "view", "like", "comment", "share")
		it.Collector = "tiktok-scraper"
	case collect.Instagram:
		author()
		id := idUnik(r, i, 11, b62+"_-")
		it.NativeID = id
		it.URL = "https://www.instagram.com/p/" + id + "/"
		it.Text = isiTeks(r, t, panjangTarget(r, 20, 220, 1500), true)
		it.ImageURL = "https://scontent.cdninstagram.com/v/" + kode(r, 24, b62) + ".jpg"
		it.Metrics = metrik(r, "like", "comment")
		it.Collector = "instaloader"
	case collect.Facebook:
		author()
		page := strconv.Itoa(100000000 + pickAuthor(r, p.AuthorPool))
		id := page + "_" + strconv.Itoa(1_000_000_000+i)
		it.NativeID = id
		it.URL = "https://www.facebook.com/" + it.Author.Handle + "/posts/" + strconv.Itoa(1_000_000_000+i)
		it.Text = isiTeks(r, t, panjangTarget(r, 20, 260, 2000), true)
		if r.IntN(2) == 0 {
			it.ImageURL = "https://scontent.xx.fbcdn.net/v/" + kode(r, 24, b62) + ".jpg"
		}
		it.Metrics = metrik(r, "like", "comment", "share")
		it.Collector = "facebook-scraper"
	case collect.Telegram:
		author()
		cid := strconv.Itoa(1_001_000_000 + pickAuthor(r, p.AuthorPool/10+1))
		mid := strconv.Itoa(i)
		it.NativeID = cid + ":" + mid
		it.URL = "https://t.me/" + it.Author.Handle + "/" + mid
		it.URLPublic = "https://t.me/c/" + cid + "/" + mid
		it.Text = isiTeks(r, t, panjangTarget(r, 40, 500, 4000), r.IntN(3) == 0)
		it.Metrics = metrik(r, "view", "share", "comment")
		it.Collector = "telegram"
	case collect.Kaskus:
		author()
		id := idUnik(r, i, 24, b62[:16])
		it.NativeID = id
		it.Title = judulBerita(r, t)
		it.URL = "https://www.kaskus.co.id/thread/" + id + "/" + slug(it.Title)
		it.Text = isiTeks(r, t, panjangTarget(r, 100, 800, 4000), true)
		it.Metrics = metrik(r, "comment", "view")
		it.Collector = "kaskus"
	case collect.PlayStore:
		author()
		app := pick(r, appList)
		id := "gp:" + idUnik(r, i, 40, b62+"-_")
		it.NativeID = id
		it.URL = "https://play.google.com/store/apps/details?id=" + app + "&reviewId=" + id
		it.Text = potong(isiTeks(r, t, panjangTarget(r, 10, 120, 500), true), 500)
		it.TextOrigin = "review"
		it.Metrics = map[string]int64{"rating_x10": int64(10 * (1 + r.IntN(5))), "like": int64(r.IntN(50))}
		it.Collector = "google-play-scraper"
	case collect.Threads:
		author()
		id := idUnik(r, i, 11, b62+"_-")
		it.NativeID = id
		it.URL = "https://www.threads.net/@" + it.Author.Handle + "/post/" + id
		it.Text = potong(isiTeks(r, t, panjangTarget(r, 20, 160, 500), true), 500)
		it.Metrics = metrik(r, "like", "comment", "share")
		it.Collector = "threads"
	}
	return it
}

// FTSQueries 50 kueri Indonesia seperti diketik peneliti di Explorer (sintaks websearch_to_tsquery: kutip
// = frasa, "or", "-" = kecuali). Campuran kata sangat umum, sedang, jarang, dan tidak ada di korpus.
var FTSQueries = []string{
	"banjir", "banjir jakarta", "\"banjir rob\"", "harga beras", "beras impor", "bbm subsidi", "pertalite",
	"\"makan bergizi gratis\"", "keracunan mbg", "judi online", "pinjol ilegal", "phk massal", "pesangon buruh",
	"ppn 12 persen", "pajak -kendaraan", "korupsi", "ott kpk", "dana desa korupsi", "krl", "gangguan krl or lrt",
	"bpjs kesehatan", "iuran bpjs", "pilkada", "politik uang", "macet", "jalan rusak", "polusi udara", "ukt mahal",
	"stunting", "ikn", "\"ibu kota nusantara\"", "gempa", "erupsi gunung", "honorer pppk", "elpiji 3 kg",
	"gas melon langka", "token listrik", "karhutla", "kabut asap", "tilang elektronik", "tapera", "harga cabai",
	"pupuk subsidi", "demo mahasiswa", "ojol", "sampah", "timnas", "air bersih pdam", "kota bandung", "sembako murah",
}
