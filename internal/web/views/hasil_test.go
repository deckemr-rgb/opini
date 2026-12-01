package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// Kontrak halaman hasil untuk perbaikan review r1 (R6, R16, CLS strip progres) dan R9/R10.
func TestHasilPageKontrakR1(t *testing.T) {
	vm := HasilVM{
		ID: "11111111-2222-4333-8444-555555555555", Query: "banjir", StatusLabel: "Berjalan",
		Channels: []HasilChannelVM{
			{Key: "news", Label: "Berita", Status: "berjalan", Found: 3, Target: 200},
			{Key: "telegram", Label: "Telegram", Status: "gagal", Error: "Telegram butuh sesi akun — opini account add --platform telegram"},
		},
	}
	var b bytes.Buffer
	if err := HasilPage(contohPage("Hasil pencarian", "", "pencarian"), vm).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{
		// R6: kartu inkremen masuk di awal track
		`id="track-news" tabindex="0" sse-swap="items-news" hx-swap="afterbegin"`,
		// R16: pill "+N baru" berupa tautan ke Explorer terfilter
		`<a class="chip chip-issue invisible" href="/explorer?sid=11111111-2222-4333-8444-555555555555&amp;ch=news" data-baru-pill="news"`,
		// CLS: strip satu baris; chip galat berteks pendek (pesan lengkap di title)
		`class="glass progress-strip`,
		`data-channel-error="telegram" title="Telegram butuh sesi akun — opini account add --platform telegram">gagal</span>`,
		// R9: plugin word cloud dimuat setelah ECharts
		`echarts-wordcloud-2.1.0`,
		// M3: kartu entitas HTML (EntitasCard, ADR peta-entitas) menggantikan chart canvas "entitas"
		`id="entitas-card"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("halaman hasil tidak memuat %q", want)
		}
	}
	if strings.Contains(s, `data-chart="entitas"`) {
		t.Error("chart canvas entitas lama masih dirender di samping kartu entitas")
	}
	if strings.Contains(s, "flex-wrap items-center gap-x-4") {
		t.Error("strip progres masih flex-wrap (sumber CLS 26 px)")
	}
	if i, j := strings.Index(s, "echarts-6.1.0"), strings.Index(s, "echarts-wordcloud-2.1.0"); i < 0 || j < i {
		t.Error("echarts-wordcloud harus dimuat SETELAH echarts")
	}
}

func TestPencarianVarianChip(t *testing.T) {
	var b bytes.Buffer
	if err := PencarianForm(contohPage("Pencarian", "", "pencarian"), contohForm()).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{`hx-get="/api/varian"`, `hx-target="#variant-chips"`, `hx-include="#variant-chips"`, `Ketik kata kunci`} {
		if !strings.Contains(s, want) {
			t.Errorf("hero pencarian tidak memuat %q", want)
		}
	}
	b.Reset()
	items := []VarianVM{{Teks: "harga bahan bakar minyak", Jenis: "sinonim"}, {Teks: "#bbmnaik", Jenis: "hashtag", Checked: true}, {Teks: `<script>x</script>`, Jenis: "slang"}}
	if err := VarianChips(items, true).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s = b.String()
	if strings.Count(s, `name="variants"`) != 3 || !strings.Contains(s, `value="#bbmnaik" checked`) {
		t.Errorf("chip varian tidak sesuai: %s", s)
	}
	if strings.Contains(s, "<script>") {
		t.Errorf("teks varian tidak di-escape: %s", s)
	}
}

// M3: kartu emosi selalu dirender (aktif); status "belum tersedia" digambar charts.js dari stats.emotion.
func TestHasilKartuEmosi(t *testing.T) {
	var b bytes.Buffer
	vm := HasilVM{ID: "11111111-2222-4333-8444-555555555555", Query: "banjir", Stats: devStats()}
	if err := HasilPage(contohPage("Hasil pencarian", "", "pencarian"), vm).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{`data-chart="emosi"`, `data-chart-table="emosi"`, `"emotion":{"counts":{},"labeled":0,"pending":0,"share":{},"status":"belum_tersedia"}`} {
		if !strings.Contains(s, want) {
			t.Errorf("halaman hasil tidak memuat %q", want)
		}
	}
}
