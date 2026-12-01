package geo

import (
	"reflect"
	"strings"
	"testing"
)

func codes(ms []Match) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.Code)
	}
	return out
}

func TestGazetteerLengkap(t *testing.T) {
	g := Default()
	var prov, adm2 int
	for _, c := range g.Codes() {
		if len(c) == 2 {
			prov++
		} else {
			adm2++
		}
	}
	if prov != 38 || adm2 != 514 {
		t.Fatalf("provinsi=%d kab/kota=%d, mau 38/514", prov, adm2)
	}
	// setiap provinsi dikenali dari nama resminya
	for _, c := range g.Codes() {
		if len(c) != 2 {
			continue
		}
		got := codes(g.Find("Berita dari " + g.Name(c) + " hari ini"))
		if !reflect.DeepEqual(got, []string{c}) {
			t.Errorf("provinsi %s %q → %v", c, g.Name(c), got)
		}
	}
	// setiap kab/kota dikenali dari nama resminya dengan penanda ("Kabupaten X"/"Kota X")
	for _, c := range g.Codes() {
		if len(c) == 2 {
			continue
		}
		got := codes(g.Find("Banjir melanda " + g.Name(c) + " pagi tadi"))
		if !reflect.DeepEqual(got, []string{c}) {
			t.Errorf("kab/kota %s %q → %v", c, g.Name(c), got)
		}
	}
}

// Presisi pada contoh judul berita: kata umum / nama orang tidak boleh tertangkap sebagai wilayah.
func TestFindJudulBerita(t *testing.T) {
	g := Default()
	cases := []struct {
		teks string
		mau  []string
	}{
		{"Banjir rendam ratusan rumah di Jakarta Timur", []string{"31.75"}},
		{"Banjir Jakarta, Pemprov DKI siagakan pompa", []string{"31"}},
		{"Gubernur Jawa Barat tinjau longsor di Kabupaten Bandung Barat", []string{"32", "32.17"}},
		{"Wali Kota Bandung resmikan taman baru", []string{"32.73"}},
		{"Kemacetan parah di Bandung akhir pekan", []string{"32"}},
		{"Pemkot Batu gelar festival apel", []string{"35.79"}},
		{"Kota Batu diguyur hujan es", []string{"35.79"}},
		{"Kabupaten Bangli siapkan lahan relokasi", []string{"51.06"}},
		{"Bupati Pati Sudewo didemo warga", []string{"33.18"}},
		// kata umum: tidak boleh menjadi wilayah
		{"Harga batu bara acuan turun pekan ini", nil},
		{"Pria dilempar batu saat melintas", nil},
		{"Israel serang Gaza lagi, puluhan tewas", nil},
		{"Tepung pati singkong jadi primadona ekspor", nil},
		{"Bangli dan Batu dalam daftar kata umum", nil},
		{"Natal di gereja: roh kudus dan damai", nil},
		{"Pemain senior itu berlari ke puncak klasemen", nil},
		{"Palu hakim diketuk, terdakwa divonis 5 tahun", nil},
		{"Bima Arya hadiri rapat koordinasi", nil},
		{"Warung nasi padang naikkan harga rendang", nil},
		{"Pasukan dikirim ke medan perang", nil},
		{"Nasib malang menimpa pedagang kaki lima", nil},
		{"Penyanyi itu memulai karier solo tahun depan", nil},
		{"Timnas hadapi Papua Nugini di laga uji coba", nil},
		{"Ibu kota baru mulai dibangun", nil},
		{"Kecelakaan di tol, sopir mengantuk", nil},
		// nama wilayah polos yang unik & alias
		{"Gempa guncang Cianjur, warga mengungsi", []string{"32.03"}},
		{"Macet horor di Puncak Bogor", []string{"32"}},
		{"Demo buruh di Medan dan Surabaya", []string{"12.71", "35.78"}},
		{"Banjir rob kembali landa Semarang", []string{"33"}},
		{"Wisatawan padati Jogja saat libur", []string{"34"}},
		{"Pembangunan IKN di Kaltim dikebut", []string{"64"}},
		{"Kebakaran hutan di Papua Barat Daya", []string{"96"}},
		{"Nelayan Kepulauan Riau ditangkap", []string{"21"}},
		{"Gelombang tinggi di perairan Aceh Selatan", []string{"11.01"}},
		{"Pasar Gede Solo ramai pembeli", []string{"33.72"}},
		{"Harga cabai di Bukit Tinggi melonjak", []string{"13.75"}},
		{"Kecelakaan di Tangsel tewaskan 2 orang", []string{"36.74"}},
		{"Jambi dan Gorontalo masuk zona merah", []string{"15", "75"}},
		{"Kota Jambi terendam", []string{"15.71"}},
		{"Dari Sabang sampai Merauke, harga BBM sama", nil},
		{"Pertemuan di Kuningan, Jakarta Selatan", []string{"31.74"}},
	}
	for _, c := range cases {
		got := g.Find(c.teks)
		var gc []string
		if len(got) > 0 {
			gc = codes(got)
		}
		if !reflect.DeepEqual(gc, c.mau) {
			t.Errorf("Find(%q) = %v, mau %v", c.teks, gc, c.mau)
		}
	}
}

func TestFindConfidenceDanUnik(t *testing.T) {
	g := Default()
	got := g.Find("Kota Surabaya dan Surabaya lagi; Bandung juga")
	want := []Match{{"32", confAmbiguous}, {"35.78", confQualified}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if g.Find("") != nil || g.Find("   ...  ") != nil {
		t.Fatal("teks kosong harus nil")
	}
	if Province("35.78") != "35" || Province("31") != "31" {
		t.Fatal("Province salah")
	}
}

func TestFindTeksPanjang(t *testing.T) {
	g := Default()
	teks := strings.Repeat("kata biasa tanpa wilayah ", 2000) + " di Kabupaten Sleman"
	if got := codes(g.Find(teks)); !reflect.DeepEqual(got, []string{"34.04"}) {
		t.Fatalf("got %v", got)
	}
}
