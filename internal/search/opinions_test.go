package search

import (
	"context"
	"fmt"
	"github.com/opini-riset/opini/internal/jobs"
	"github.com/opini-riset/opini/internal/llm"
	"strings"
	"testing"
)

func TestOpinionEvidenceWithdrawnAndCoder(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if err := jobs.MigrateRiver(ctx, e.pool, nil); err != nil {
		t.Fatal(err)
	}
	pks := e.bulkNews(t, "opini", 2)
	base := "/api/search/" + e.sid + "/ai"
	var id int64
	if err := e.pool.QueryRow(ctx, "INSERT INTO llm_opinion_runs(scope,session_id,model,prompt_version,budget_ms,population) VALUES($1,$2,'uji',$3,1000,2) RETURNING id", "session:"+e.sid, e.sid, llm.OpinionVersion).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, pk := range pks {
		if _, err := e.pool.Exec(ctx, "INSERT INTO llm_opinions(run_id,post_pk,batch_no,reason) VALUES($1,$2,1,'contoh')", id, pk); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(ctx, "UPDATE llm_opinions o SET claim='Frekuensi bus rendah',demand='Tambah armada',stance='mendukung',sarcasm=false,input_hash=v.content_hash,completed_at=now() FROM llm_opinion_inputs v WHERE v.run_id=o.run_id AND v.post_pk=o.post_pk AND o.run_id=$1", id); err != nil {
		t.Fatal(err)
	}
	citation := fmt.Sprintf("[p:%d]", pks[0])
	path := fmt.Sprintf("%s/%d", base, pks[0])
	if code, body := e.get(t, e.admin, base); code != 200 || !strings.Contains(body, citation) || !strings.Contains(body, "2 post mendukung") {
		t.Fatalf("ringkasan awal %d, sitasi %t", code, strings.Contains(body, citation))
	}
	if code, _ := e.get(t, e.admin, path); code != 200 {
		t.Fatalf("bukti awal %d", code)
	}
	for _, url := range []string{base, path, "/api/search/" + e.sid + "/export.csv"} {
		if code, _ := e.get(t, e.coder, url); code != 403 {
			t.Errorf("akses coder %s: %d", url, code)
		}
	}
	if _, err := e.pool.Exec(ctx, "UPDATE posts SET title='Judul dikoreksi' WHERE post_pk=$1", pks[0]); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.get(t, e.admin, path); code != 404 {
		t.Errorf("judul berubah: %d", code)
	}
	if _, err := e.pool.Exec(ctx, "UPDATE posts SET availability='private' WHERE post_pk=$1", pks[1]); err != nil {
		t.Fatal(err)
	}
	if code, body := e.get(t, e.admin, base); code != 200 || strings.Contains(body, "Frekuensi bus rendah") || strings.Contains(body, citation) {
		t.Fatalf("status %d, klaim ditarik %t, bukti lama %t", code, strings.Contains(body, "Frekuensi bus rendah"), strings.Contains(body, citation))
	}
}
