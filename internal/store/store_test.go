package store_test

import (
	"context"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

// tabelAplikasi menghitung tabel di schema public selain tabel versi goose.
func tabelAplikasi(t *testing.T, ctx context.Context, c *pgx.Conn) int {
	t.Helper()
	var n int
	err := c.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema='public' AND table_type='BASE TABLE' AND table_name <> 'goose_db_version'`).Scan(&n)
	if err != nil {
		t.Fatalf("hitung tabel: %v", err)
	}
	return n
}

func TestMigrasiNaikTurun(t *testing.T) {
	url := testpg.StartRaw(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := store.MigrateUp(ctx, url); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	v, err := store.Version(ctx, url)
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if want := versiTerbaru(t); v != want {
		t.Fatalf("versi = %d, mau %d", v, want)
	}

	c, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("konek: %v", err)
	}
	defer c.Close(ctx)

	for _, tb := range []string{"posts", "survey_authors", "img_cache", "users", "run_items", "embeddings"} {
		var ok bool
		if err := c.QueryRow(ctx, `SELECT to_regclass('public.'||$1) IS NOT NULL`, tb).Scan(&ok); err != nil {
			t.Fatalf("cek tabel %s: %v", tb, err)
		}
		if !ok {
			t.Errorf("tabel %s tidak ada", tb)
		}
	}
	var udt string
	if err := c.QueryRow(ctx, `SELECT udt_name FROM information_schema.columns
		WHERE table_name='embeddings' AND column_name='vec'`).Scan(&udt); err != nil {
		t.Fatalf("kolom embeddings.vec: %v", err)
	}
	if udt != "halfvec" {
		t.Errorf("embeddings.vec bertipe %s, mau halfvec", udt)
	}

	if err := store.MigrateDownTo(ctx, url, 0); err != nil {
		t.Fatalf("MigrateDownTo 0: %v", err)
	}
	if n := tabelAplikasi(t, ctx, c); n != 0 {
		t.Errorf("setelah down-to 0 masih ada %d tabel aplikasi", n)
	}
	if v, err := store.Version(ctx, url); err != nil || v != 0 {
		t.Errorf("versi setelah down = %d (%v), mau 0", v, err)
	}

	if err := store.MigrateUp(ctx, url); err != nil {
		t.Fatalf("MigrateUp ulang: %v", err)
	}
	if n := tabelAplikasi(t, ctx, c); n == 0 {
		t.Errorf("setelah up ulang tidak ada tabel aplikasi")
	}
}

func TestConstraint(t *testing.T) {
	url := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("konek: %v", err)
	}
	defer c.Close(ctx)

	var surveyID int64
	if err := c.QueryRow(ctx, `INSERT INTO surveys(title) VALUES ('uji') RETURNING id`).Scan(&surveyID); err != nil {
		t.Fatalf("insert survey: %v", err)
	}
	sessID := "00000000-0000-0000-0000-000000000001"
	if _, err := c.Exec(ctx, `INSERT INTO search_sessions(id, query, mode) VALUES ($1, 'uji', 'cepat')`, sessID); err != nil {
		t.Fatalf("insert search_session: %v", err)
	}

	ins := `INSERT INTO collection_runs(survey_id, search_session_id, query_text, platform, collector)
		VALUES ($1, $2, 'q', 'news', 'gdelt')`
	t.Run("collection_runs keduanya NULL ditolak", func(t *testing.T) {
		if _, err := c.Exec(ctx, ins, nil, nil); err == nil {
			t.Error("insert dengan survey_id & search_session_id NULL seharusnya ditolak")
		}
	})
	t.Run("collection_runs keduanya terisi ditolak", func(t *testing.T) {
		if _, err := c.Exec(ctx, ins, surveyID, sessID); err == nil {
			t.Error("insert dengan survey_id & search_session_id terisi seharusnya ditolak")
		}
	})
	t.Run("collection_runs salah satu terisi diterima", func(t *testing.T) {
		if _, err := c.Exec(ctx, ins, surveyID, nil); err != nil {
			t.Errorf("survey saja: %v", err)
		}
		if _, err := c.Exec(ctx, ins, nil, sessID); err != nil {
			t.Errorf("sesi saja: %v", err)
		}
	})
	t.Run("posts UNIQUE(platform,native_id)", func(t *testing.T) {
		p := `INSERT INTO posts(platform, native_id, source_url, url_public) VALUES ($1, $2, 'https://x/1', 'https://x/1')`
		if _, err := c.Exec(ctx, p, "news", "abc"); err != nil {
			t.Fatalf("insert pertama: %v", err)
		}
		if _, err := c.Exec(ctx, p, "news", "abc"); err == nil {
			t.Error("duplikat (platform,native_id) seharusnya ditolak")
		}
		if _, err := c.Exec(ctx, p, "youtube", "abc"); err != nil {
			t.Errorf("native_id sama beda platform seharusnya diterima: %v", err)
		}
	})
}

// versiTerbaru jumlah berkas migrasi ter-embed (nomor urut goose 00001..000NN berurutan).
func versiTerbaru(t *testing.T) int64 {
	t.Helper()
	m, err := fs.Glob(store.Migrations, "migrations/*.sql")
	if err != nil || len(m) == 0 {
		t.Fatalf("daftar migrasi: %v", err)
	}
	// versi = prefiks angka terbesar (bukan jumlah berkas): nomor migrasi boleh tidak berurutan
	// (mis. nomor sementara 0090_* dari agen sebelum dinomori ulang saat merge).
	var maxV int64
	for _, f := range m {
		base := path.Base(f)
		num, _, _ := strings.Cut(base, "_")
		v, err := strconv.ParseInt(num, 10, 64)
		if err != nil {
			t.Fatalf("nama migrasi %s tanpa nomor: %v", base, err)
		}
		maxV = max(maxV, v)
	}
	return maxV
}
