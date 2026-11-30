package search

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/collect"
)

func TestViewerRolePredicates(t *testing.T) {
	for _, c := range []struct {
		role          string
		srcURL, ident bool
	}{{"admin", true, true}, {"peneliti", true, false}, {"coder", false, false}, {"", false, false}} {
		v := Viewer{Role: c.role}
		if v.canSeeSourceURL() != c.srcURL || v.canSeeAuthorIdentity() != c.ident {
			t.Errorf("%q: source_url=%v identitas=%v", c.role, v.canSeeSourceURL(), v.canSeeAuthorIdentity())
		}
	}
	// peneliti dengan kunci terpasang pun tidak mendekripsi
	k := testKeys(t)
	enc, err := k.Seal([]byte("Nama Asli"))
	if err != nil {
		t.Fatal(err)
	}
	r := cardRow{Platform: "x", NameEnc: enc, SourceURL: "https://contoh.test/s", URLPublic: "https://contoh.test/p"}
	if got := (Viewer{Role: "peneliti", Keys: k}).SourceName(r); got == "Nama Asli" {
		t.Fatal("peneliti mendekripsi nama asli")
	}
	if got := (Viewer{Role: "admin", Keys: k}).SourceName(r); got != "Nama Asli" {
		t.Fatalf("admin: %q", got)
	}
	if (Viewer{Role: "peneliti"}).LinkURL(r) != r.SourceURL || (Viewer{Role: "coder"}).LinkURL(r) != r.URLPublic {
		t.Fatal("LinkURL per peran salah")
	}
}

// TestIdentityPrivacyIntegration R1: hanya admin yang menerima nama hasil dekripsi (halaman, SSE,
// /api/posts); peneliti tetap menerima source_url; dekripsi tercatat SATU baris audit per permintaan.
func TestIdentityPrivacyIntegration(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	const pass = "katasandi-panjang-123"
	if _, err := e.srv.Auth.CreateUser(ctx, "peneliti1", "peneliti1", "peneliti", pass); err != nil {
		t.Fatal(err)
	}
	res, err := e.srv.Auth.Login(ctx, "peneliti1", pass, "127.0.0.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	peneliti := res.Token

	var pks []int64
	for i, h := range []string{"HandleRahasia", "HandleKedua"} {
		pk := e.upsert(t, collect.RawItem{Platform: "x", NativeID: []string{"777", "778"}[i], URL: "https://x.com/" + h + "/status/1",
			Text: "banjir lagi di kampung", Collector: "x", Author: collect.Author{Handle: h, Name: "Nama Asli " + h}})
		pks = append(pks, pk)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE posts SET source_url = 'https://contoh.test/sumber-rahasia', url_public = 'https://contoh.test/publik' WHERE post_pk = ANY($1)`, pks); err != nil {
		t.Fatal(err)
	}
	auditN := func(user string) int {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log a JOIN users u ON u.id = a.user_id
			WHERE a.action = 'lihat_identitas' AND u.username = $1`, user).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	secrets := []string{"Nama Asli", "HandleRahasia", "HandleKedua"}

	surfaces := []string{"/pencarian/" + e.sid, "/api/posts?q=banjir&sid=" + e.sid + "&format=json", "/api/posts?q=banjir&sid=" + e.sid,
		"/api/search/" + e.sid + "/list"}
	for _, path := range surfaces {
		for _, who := range []struct{ name, tok string }{{"peneliti", peneliti}, {"coder", e.coder}} {
			code, body := e.get(t, who.tok, path)
			if code != 200 {
				t.Fatalf("%s %s: %d", who.name, path, code)
			}
			for _, bad := range secrets {
				if strings.Contains(body, bad) {
					t.Errorf("%s menerima identitas %q di %s", who.name, bad, path)
				}
			}
			hasSrc := strings.Contains(body, "sumber-rahasia")
			if who.name == "peneliti" && !hasSrc {
				t.Errorf("peneliti seharusnya tetap menerima source_url di %s", path)
			}
			if who.name == "coder" && hasSrc {
				t.Errorf("coder menerima source_url di %s", path)
			}
		}
	}

	// SSE: snapshot kanal x untuk peneliti
	evs, stop := e.openSSE(t, peneliti)
	snap, _ := waitFor(t, evs, "snapshot-x", 10*time.Second)
	stop()
	for _, bad := range secrets {
		if strings.Contains(snap.data, bad) {
			t.Errorf("SSE peneliti memuat %q", bad)
		}
	}
	if !strings.Contains(snap.data, "sumber-rahasia") || !strings.Contains(snap.data, "Akun #") {
		t.Error("SSE peneliti seharusnya memuat source_url & pseudonim")
	}
	if n := auditN("peneliti1") + auditN("coder1"); n != 0 {
		t.Fatalf("audit lihat_identitas untuk non-admin: %d", n)
	}

	// admin: nama asli terlihat, satu baris audit per permintaan (bukan per kartu)
	code, body := e.get(t, e.admin, "/pencarian/"+e.sid)
	if code != 200 || !strings.Contains(body, "Nama Asli HandleRahasia") || !strings.Contains(body, "Nama Asli HandleKedua") {
		t.Fatalf("admin seharusnya melihat nama asli (%d)", code)
	}
	if n := auditN("admin1"); n != 1 {
		t.Fatalf("audit setelah satu halaman admin = %d, mau 1", n)
	}
	evs, stop = e.openSSE(t, e.admin)
	snap, _ = waitFor(t, evs, "snapshot-x", 10*time.Second)
	waitFor(t, evs, "stats", 5*time.Second)
	stop()
	if !strings.Contains(snap.data, "Nama Asli") {
		t.Fatal("SSE admin seharusnya memuat nama asli")
	}
	if n := auditN("admin1"); n != 2 {
		t.Fatalf("audit setelah satu koneksi SSE admin = %d, mau 2", n)
	}
	var target, detail string
	if err := e.pool.QueryRow(ctx, `SELECT target, detail::text FROM audit_log WHERE action='lihat_identitas' ORDER BY id LIMIT 1`).
		Scan(&target, &detail); err != nil {
		t.Fatal(err)
	}
	if target != "session:"+e.sid || !strings.Contains(detail, "/pencarian/") {
		t.Errorf("audit target/detail: %q %s", target, detail)
	}
}

// TestUniqueSourcesUsesScopeHash R5: KPI "sumber unik" memakai survey_authors.author_hash per scope sesi;
// setelah scope dimusnahkan (survey_authors dihapus) penulis tidak lagi bisa dihubungkan lewat author_pk.
func TestUniqueSourcesUsesScopeHash(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for i, h := range []string{"PenulisA", "PenulisA", "PenulisB"} {
		e.upsert(t, collect.RawItem{Platform: "x", NativeID: []string{"901", "902", "903"}[i], URL: "https://x.com/" + h + "/status/9",
			Text: "banjir", Collector: "x", Author: collect.Author{Handle: h}})
	}
	s, err := computeStats(ctx, e.pool, e.sid)
	if err != nil {
		t.Fatal(err)
	}
	if s.UniqueSources != 2 {
		t.Fatalf("unique_sources = %d, mau 2 (PenulisA dihitung sekali)", s.UniqueSources)
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM survey_authors WHERE scope_id = $1`, "session:"+e.sid); err != nil {
		t.Fatal(err)
	}
	s, err = computeStats(ctx, e.pool, e.sid)
	if err != nil {
		t.Fatal(err)
	}
	if s.UniqueSources != 3 {
		t.Fatalf("setelah scope dimusnahkan unique_sources = %d, mau 3 (tanpa tautan author_pk)", s.UniqueSources)
	}
}
