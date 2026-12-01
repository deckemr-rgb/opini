package bench

import "math/rand/v2"

// llmPosts adalah post sintetis berbahasa Indonesia yang lebih beragam daripada SyntheticPosts:
// campuran opini publik (positif/negatif/netral), berita datar, iklan/spam, dan urusan pribadi,
// dengan slang dan panjang bervariasi. Semuanya karangan; tidak ada data orang sungguhan.
var llmPosts = []string{
	"Harga beras di pasar dekat rumah udah tembus 16 ribu per kilo, gaji segini doang gimana mau cukup coba",
	"Alhamdulillah KRL sekarang tambah rangkaian di jam sibuk, berangkat kerja jadi nggak desak-desakan lagi",
	"BMKG: hujan lebat disertai petir berpotensi terjadi di sebagian wilayah Jabodetabek sore hingga malam ini.",
	"Program makan bergizi gratis di sekolah anak saya lauknya cuma tahu sama sayur bening, katanya anggaran besar??",
	"Promo akhir tahun! Diskon 70% semua produk skincare, klik link di bio sebelum kehabisan 🔥🔥",
	"Jalan provinsi di kecamatan kami rusak parah sudah 3 tahun, lapor ke dinas nggak pernah ditanggapi. Malu sama tetangga kabupaten.",
	"Salut sama petugas Dukcapil, bikin KTP elektronik cuma 1 jam dan nggak dipungut biaya sepeserpun",
	"Besok ada yang mau nitip bakso? aku lewat depan kampus jam 12an",
	"Menurut saya kebijakan subsidi BBM tepat sasaran itu bagus, asal datanya bener. Kalau datanya ngawur ya percuma.",
	"Sidang lanjutan perkara korupsi tata niaga timah dijadwalkan kembali pekan depan di Pengadilan Tipikor Jakarta.",
	"Tarif PDAM naik lagi tapi air masih sering mati tiap pagi. Ini pelayanan publik apa prank?",
	"Pembangunan bendungan di desa kami akhirnya selesai, sawah bisa panen dua kali setahun. Terima kasih pemerintah 🙏",
	"Antre BPJS dari jam 6 pagi, baru dipanggil jam 1 siang. Petugasnya cuma dua orang padahal pasien ratusan",
	"Kurs rupiah hari ini ditutup melemah 0,3 persen ke level Rp16.420 per dolar AS.",
	"Gw sih netral aja soal ibu kota pindah, yang penting jangan sampai mangkrak dan duit rakyat kebuang",
	"Wih sinyal 4G akhirnya masuk ke kampung, anak-anak bisa sekolah daring tanpa harus naik bukit lagi",
	"Pajak kendaraan diputihkan dendanya sampai akhir bulan, lumayan buat yang telat bayar kayak saya hehe",
	"Debat cagub semalam isinya saling sindir doang, program konkret nggak ada yang dijelasin. Kecewa.",
	"Dijual cepat rumah tipe 36 di Bekasi, SHM, harga nego, hubungi WA 08xx-xxxx-xxxx",
	"Kenapa ya tiap musim hujan Jalan Pemuda selalu banjir? Drainase nggak pernah dibenahi dari dulu",
	"Pemerintah kota resmi memberlakukan sistem ganjil-genap di lima ruas jalan mulai Senin.",
	"Kartu Prakerja gelombang ini ngebantu banget, aku dapat pelatihan desain gratis dan sekarang udah dapat klien",
	"Mau curhat, kucingku hilang dari kemarin sore, warnanya oranye ada belang putih di kaki, kalau lihat kabarin ya",
	"Pelayanan imigrasi sekarang cepet banget, paspor jadi 3 hari kerja. Mantap, pertahankan!",
	"Harga cabai rawit anjlok, petani di desa rugi besar. Pemerintah ke mana pas harga jatuh begini?",
	"Gimana pendapat kalian soal rencana kenaikan PPN jadi 12%? Aku sih khawatir harga barang makin naik",
	"Kemenkes melaporkan cakupan imunisasi campak nasional mencapai 87 persen hingga Oktober.",
	"Bus Transjakarta rute baru ke perumahan kami sangat membantu, ongkos cuma 3.500. Semoga konsisten jadwalnya.",
	"Ini guru honorer udah ngajar 15 tahun gajinya masih 300 ribu sebulan. Di mana keadilan buat pendidik?",
	"Yang menang giveaway kemarin silakan DM ya, hadiah dikirim minggu ini",
	"Puskesmas di kecamatan kami sekarang buka sampai malam, bagus buat pekerja yang nggak bisa izin siang",
	"Sekadar info: SIM keliling hari ini ada di depan Mal Ciputra sampai jam 2 siang.",
	"Lucu ya, waktu kampanye janji turunin harga sembako, setelah menang malah diam seribu bahasa",
	"Polisi tilang elektronik di perempatan rumah saya salah kirim surat, plat nomornya beda. Ngurusnya ribet banget",
	"Taman kota yang baru direnovasi bersih dan banyak tempat duduk, cocok buat bawa anak sore-sore",
	"Rapat paripurna DPRD membahas rancangan APBD tahun depan ditunda karena tidak kuorum.",
	"Udah 2 minggu listrik byar-pet terus di daerah kami, PLN tolong dong kasih penjelasan",
	"Bersyukur banget beasiswa KIP Kuliah cair tepat waktu semester ini, bisa fokus kuliah tanpa mikirin UKT",
	"Hari ini masak opor buat arisan keluarga, resepnya dari almarhumah nenek",
	"Kebijakan zonasi PPDB bikin anak saya nggak dapat sekolah negeri padahal nilainya bagus. Sistemnya perlu dievaluasi total.",
}

// LLMPosts mengembalikan n post dari llmPosts dalam urutan acak deterministik (berulang bila n > 40).
func LLMPosts(n int, seed uint64) []string {
	r := rand.New(rand.NewPCG(seed, seed^0x51ea110e))
	out := make([]string, 0, n)
	for len(out) < n {
		idx := r.Perm(len(llmPosts))
		for _, i := range idx {
			if len(out) == n {
				break
			}
			out = append(out, llmPosts[i])
		}
	}
	return out
}
