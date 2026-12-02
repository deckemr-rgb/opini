package snapshot

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/testpg"
	"testing"
)

func TestFrozenSnapshot(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(query string) {
		t.Helper()
		if _, err := pool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO surveys(id,title) VALUES(1,'Uji'); INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text,text_norm,collector,created_at) VALUES(1,'news','1','private','https://example.org','Kontak a@b.id','kontak','test',now()),(2,'news','2','private','public','lain','lain','test',now()); INSERT INTO survey_posts VALUES(1,1,'masuk',NULL),(1,2,'dikecualikan',NULL)`)
	makeSnapshot := func() Manifest {
		m, err := Create(ctx, pool, 1)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := makeSnapshot()
	if m.Count != 1 || m.SHA256 != makeSnapshot().SHA256 {
		t.Fatal("manifest tidak deterministik")
	}
	exec(`UPDATE posts SET text='berubah' WHERE post_pk=1`)
	visit := func(hidden bool) {
		t.Helper()
		err := Walk(ctx, pool, m.ID, func(r Row) error {
			if r.PostID != 1 || r.Withdrawn != hidden {
				t.Fatalf("%+v", r)
			}
			if hidden {
				if r.Text != "" || r.PublicURL != "" {
					t.Fatal("konten ditarik masih terlihat")
				}
			} else if r.Text != "Kontak [EMAIL]" {
				t.Fatalf("teks beku %q", r.Text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	visit(false)
	exec(`DELETE FROM posts WHERE post_pk=1`)
	visit(true)
	exec(`UPDATE snapshots SET filter_spec=jsonb_set(filter_spec,'{validation_f1}','0.99')`)
	if err := Walk(ctx, pool, m.ID, func(Row) error { return nil }); err == nil {
		t.Fatal("perubahan F1 melewati pemeriksaan manifest")
	}
	exec(`UPDATE snapshots SET filter_spec=jsonb_set(filter_spec,'{validation_f1}','null')`)
	exec(`UPDATE snapshots SET manifest_sha256='rusak'`)
	if err := Walk(ctx, pool, m.ID, func(Row) error { return nil }); err == nil {
		t.Fatal("manifest rusak lolos")
	}
}
func TestSnapshotAcrossPages(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testpg.Start(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, `INSERT INTO surveys(id,title) VALUES(1,'Uji paginasi');
 INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text,text_norm,collector)
 SELECT i,'news',i::text,'https://example.org','https://example.org','Contoh','contoh','uji' FROM generate_series(1,513) i;
 INSERT INTO survey_posts(survey_id,post_pk) SELECT 1,post_pk FROM posts`)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Create(ctx, pool, 1)
	if err != nil {
		t.Fatal(err)
	}
	var last int64
	err = Walk(ctx, pool, m.ID, func(r Row) error {
		if r.PostID != last+1 {
			t.Fatalf("post %d setelah %d", r.PostID, last)
		}
		last = r.PostID
		return nil
	})
	if err != nil || last != 513 || m.Count != 513 {
		t.Fatalf("manifest %+v last %d err %v", m, last, err)
	}
}
