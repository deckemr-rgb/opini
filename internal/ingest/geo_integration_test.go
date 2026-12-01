package ingest

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/testpg"
)

// Geoparse di ingest: post_regions (metode 'teks') diisi dari judul+teks, diperbarui saat teks berubah,
// dipertahankan saat update tanpa teks, dan kata umum ("batu bara") tidak tertangkap.
func TestUpsertRegionsIntegration(t *testing.T) {
	dbURL := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	keys := newKeys(t)

	upsert := func(it collect.RawItem) Result {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		r, err := Upsert(ctx, tx, keys, "", it, 0, 0, "", nil)
		if err != nil {
			t.Fatalf("Upsert: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return r
	}
	regions := func(pk int64) []string {
		t.Helper()
		rows, err := conn.Query(ctx, `SELECT region_code || ':' || metode FROM post_regions WHERE post_pk=$1 ORDER BY 1`, pk)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	berita := collect.RawItem{Platform: collect.News, NativeID: "n1", URL: "https://news.example.id/a/1",
		Title: "Banjir rendam Jakarta Timur", Text: "Wali Kota Bandung mengirim bantuan.",
		CreatedAt: time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC), Collector: "uji"}
	r := upsert(berita)
	if got, want := regions(r.PostPK), []string{"31.75:teks", "32.73:teks"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("awal: %v mau %v", got, want)
	}

	// update tanpa teks (mis. hanya metrik) → wilayah lama dipertahankan
	tanpaTeks := berita
	tanpaTeks.Title, tanpaTeks.Text = "", ""
	tanpaTeks.Metrics = map[string]int64{"view": 5}
	upsert(tanpaTeks)
	if got := regions(r.PostPK); len(got) != 2 {
		t.Fatalf("update tanpa teks menghapus wilayah: %v", got)
	}

	// regresi: update membawa teks tapi judul kosong → judul tersimpan ("Jakarta Timur") tetap ikut
	// di-geoparse, wilayah yang hanya ada di judul tidak terhapus
	tanpaJudul := berita
	tanpaJudul.Title, tanpaJudul.Text = "", "Wali Kota Bandung mengirim bantuan tambahan."
	upsert(tanpaJudul)
	if got, want := regions(r.PostPK), []string{"31.75:teks", "32.73:teks"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("update tanpa judul: %v mau %v", got, want)
	}

	// teks berubah → wilayah diganti (yang tidak disebut lagi dihapus); metode lain tidak disentuh
	if _, err := conn.Exec(ctx, `INSERT INTO post_regions (post_pk, region_code, metode) VALUES ($1, '51', 'outlet')`, r.PostPK); err != nil {
		t.Fatal(err)
	}
	ganti := berita
	ganti.Title, ganti.Text = "Gempa di Cianjur", "Warga Kota Batu mengirim relawan."
	upsert(ganti)
	if got, want := regions(r.PostPK), []string{"32.03:teks", "35.79:teks", "51:outlet"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("setelah ganti teks: %v mau %v", got, want)
	}

	// kata umum tidak menjadi wilayah
	umum := collect.RawItem{Platform: collect.News, NativeID: "n2", URL: "https://news.example.id/a/2",
		Title: "Harga batu bara turun, Israel serang Gaza", Text: "Pasar khawatir.", Collector: "uji"}
	r2 := upsert(umum)
	if got := regions(r2.PostPK); len(got) != 0 {
		t.Fatalf("kata umum tertangkap: %v", got)
	}
}
