package search

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// explorerRowsSQLLama kueri kartu Explorer sebelum perbaikan M0b(5) (main 945092f), dipakai sebagai
// acuan semantik: kueri baru harus mengembalikan post yang sama dengan urutan yang sama.
const explorerRowsSQLLama = cardSelect + explorerWhere + ` ORDER BY p.post_pk DESC LIMIT $6`

// explorerCountSQLLama total Explorer sebelum perbaikan (count(*) penuh).
var explorerCountSQLLama = `SELECT count(*) FROM posts p` + strings.ReplaceAll(explorerWhere, "$5", "$1")

func TestFormatExplorerTotal(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 7: "7", 1234: "1.234", 10000: "10.000", 10001: "lebih dari 10.000"} {
		if got := FormatExplorerTotal(n); got != want {
			t.Errorf("FormatExplorerTotal(%d) = %q, harap %q", n, got, want)
		}
	}
}

// ftsFixture 12.000 post (lebih besar dari ExplorerProbeWindow agar batas jendela probe teruji):
//   - "berita" di semua post (12.000 hit > ExplorerTotalCap);
//   - frasa "makan bergizi gratis" di 1/6 post (2.000); ketiga kata hanya muncul bersama, sehingga estimasi
//     planner untuk frasa (perkalian selektivitas: (1/6)³ ≈ 0,46% ≈ 55 baris) jauh di bawah kenyataan, pola
//     M0b(5) (425 vs 65.597). Kueri lama lalu memeriksa semua hit atau seluruh tabel (bitmap / Seq Scan + top-N);
//   - "banjir" 33%, "banjir rob" berdampingan 1/21, "rob" tanpa banjir 1/7, "pajak"/"kendaraan", kata jarang
//     "langka" (24 hit, jalur cabang kedua), "sembako" tidak ada.
//
// Separuh post (g genap) masuk sesi e.sid.
func ftsFixture(t *testing.T, e *env) (minPK, maxPK int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `
INSERT INTO posts (platform, native_id, source_url, url_public, title, text, collector, created_at)
SELECT (ARRAY['news','x','youtube','tiktok','kaskus'])[g % 5 + 1], 'fts-' || g, 'https://contoh.test/fts/' || g,
       'https://contoh.test/fts/' || g,
       concat_ws(' ', 'berita',
         CASE WHEN g % 6 = 0 THEN 'program makan bergizi gratis sekolah' END,
         CASE WHEN g % 21 = 0 THEN 'banjir rob pesisir' WHEN g % 3 = 0 THEN 'banjir kota' WHEN g % 7 = 0 THEN 'air rob naik' END,
         CASE WHEN g % 5 = 0 THEN 'pajak' END, CASE WHEN g % 10 = 0 THEN 'kendaraan' END,
         CASE WHEN g % 500 = 0 THEN 'langka' END, 'nomor' || g),
       '', 'fts', now() - make_interval(mins => g)
FROM generate_series(1, 12000) g`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO run_items (run_id, post_pk)
SELECT $1, post_pk FROM posts WHERE native_id LIKE 'fts-%' AND substr(native_id, 5)::int % 2 = 0`, e.runs["news"]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `ANALYZE posts; ANALYZE run_items; ANALYZE collection_runs`); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT min(post_pk), max(post_pk) FROM posts`).Scan(&minPK, &maxPK); err != nil {
		t.Fatal(err)
	}
	return minPK, maxPK
}

func queryPKs(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) []int64 {
	t.Helper()
	rows, err := pool.Query(context.Background(), sql, append([]any{ExplorerExecMode}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	pks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (int64, error) {
		v, err := r.Values()
		if err != nil {
			return 0, err
		}
		return v[0].(int64), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return pks
}

// TestExplorerFTSIntegration semantik kartu/total Explorer baru = kueri lama pada data kecil, total dipotong
// jujur di UI, dan kartu frasa tidak me-recheck semua hit (regresi M0b(5)).
func TestExplorerFTSIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("butuh Docker")
	}
	e := setup(t)
	minPK, maxPK := ftsFixture(t, e)
	ctx := context.Background()

	t.Run("kartu dan total sama dengan kueri lama", func(t *testing.T) {
		queries := []string{"", "berita", `"makan bergizi gratis"`, "banjir", `"banjir rob"`, "banjir rob",
			"pajak -kendaraan", "langka or kendaraan", "langka", "sembako"}
		afters := []int64{0, maxPK - 50, maxPK - ExplorerProbeWindow + 30, maxPK - ExplorerProbeWindow - 5, minPK + 400}
		n := 0
		for _, q := range queries {
			for _, ch := range []string{"", "news", "kaskus"} {
				for _, sid := range []string{"", e.sid} {
					for _, after := range afters {
						for _, limit := range []int{listPage, 7} {
							args := []any{scopeOf(sid), sid, q, ch, after, limit}
							got := queryPKs(t, e.pool, explorerRowsSQL, args...)
							want := queryPKs(t, e.pool, explorerRowsSQLLama, args...)
							if !reflect.DeepEqual(got, want) {
								t.Fatalf("kartu q=%q ch=%q sid=%q after=%d limit=%d: %d baris %v…, harap %d baris %v…",
									q, ch, sid, after, limit, len(got), head(got), len(want), head(want))
							}
							n++
						}
					}
				}
				for _, sid := range []string{"", e.sid} {
					var got, want int64
					if err := e.pool.QueryRow(ctx, explorerCountSQL, ExplorerExecMode, int64(0), sid, q, ch).Scan(&got); err != nil {
						t.Fatal(err)
					}
					if err := e.pool.QueryRow(ctx, explorerCountSQLLama, ExplorerExecMode, int64(0), sid, q, ch).Scan(&want); err != nil {
						t.Fatal(err)
					}
					if got != min(want, ExplorerTotalCap+1) {
						t.Fatalf("total q=%q ch=%q sid=%q = %d, harap min(%d, %d)", q, ch, sid, got, want, ExplorerTotalCap+1)
					}
				}
			}
		}
		t.Logf("%d kombinasi kartu identik", n)
	})

	t.Run("total di atas batas tampil lebih dari 10.000", func(t *testing.T) {
		code, body := e.get(t, e.admin, "/explorer?q=berita")
		if code != 200 || !strings.Contains(body, "lebih dari 10.000 hasil") || strings.Contains(body, "12.000 hasil") {
			t.Fatalf("explorer q=berita: %d, harap 'lebih dari 10.000 hasil'; status: %q", code, statusLine(body))
		}
		code, body = e.get(t, e.admin, "/explorer?q=banjir")
		if st := statusLine(body); code != 200 || !strings.Contains(st, ">4.000 hasil") || strings.Contains(st, "lebih") {
			t.Fatalf("explorer q=banjir: %d, harap total persis 4.000; status: %q", code, statusLine(body))
		}
	})

	t.Run("kartu frasa tidak me-recheck semua hit", func(t *testing.T) {
		// 2.000 post cocok dengan frasa; 100 kartu terbaru cukup diambil dari ±600 post terbaru.
		examined := postsRowsExamined(t, e.pool, explorerRowsSQL, "", "", `"makan bergizi gratis"`, "", int64(0), listPage)
		if examined > 1500 {
			t.Fatalf("kartu frasa memeriksa %.0f baris posts, harap ≤ 1.500 (hit 2.000; kueri lama me-recheck semua hit)", examined)
		}
		t.Logf("kartu frasa memeriksa %.0f baris posts", examined)
	})
}

func head(p []int64) []int64 {
	if len(p) > 5 {
		return p[:5]
	}
	return p
}

func statusLine(body string) string {
	i := strings.Index(body, `class="hint" role="status"`)
	if i < 0 {
		return ""
	}
	return strings.Join(strings.Fields(body[i:min(len(body), i+160)]), " ")
}

// postsRowsExamined menjalankan EXPLAIN (ANALYZE, FORMAT JSON) dan menjumlahkan baris tabel posts yang
// dibaca node pemindai (baris keluar + dibuang filter + dibuang recheck indeks) × loop.
func postsRowsExamined(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) float64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var raw string
	if err := pool.QueryRow(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+sql, append([]any{ExplorerExecMode}, args...)...).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var plans []struct {
		Plan map[string]any `json:"Plan"`
	}
	if err := json.Unmarshal([]byte(raw), &plans); err != nil || len(plans) == 0 {
		t.Fatalf("urai plan: %v", err)
	}
	num := func(n map[string]any, k string) float64 {
		f, _ := n[k].(float64)
		return f
	}
	var total float64
	var walk func(n map[string]any)
	var lines []string
	walk = func(n map[string]any) {
		if n["Relation Name"] == "posts" {
			r := (num(n, "Actual Rows") + num(n, "Rows Removed by Filter") + num(n, "Rows Removed by Index Recheck")) * num(n, "Actual Loops")
			total += r
			lines = append(lines, fmt.Sprintf("%v %v: %.0f", n["Node Type"], n["Index Name"], r))
		}
		if sub, ok := n["Plans"].([]any); ok {
			for _, s := range sub {
				if m, ok := s.(map[string]any); ok {
					walk(m)
				}
			}
		}
	}
	walk(plans[0].Plan)
	if testing.Verbose() {
		var txt []string
		rows, err := pool.Query(ctx, "EXPLAIN (ANALYZE) "+sql, append([]any{ExplorerExecMode}, args...)...)
		if err == nil {
			for rows.Next() {
				var l string
				_ = rows.Scan(&l)
				txt = append(txt, l)
			}
			rows.Close()
		}
		t.Logf("plan:\n%s", strings.Join(txt, "\n"))
	}
	t.Logf("node posts: %s", strings.Join(lines, "; "))
	return total
}
