package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/retention"
	"github.com/opini-riset/opini/internal/testpg"
)

// Opt-in real pg_dump, encrypted restic, pg_restore and withdrawal replay.
// Both databases are independently generated disposable Docker containers.
func TestResticRoundTrip(t *testing.T) {
	restic := os.Getenv("OPINI_TEST_RESTIC")
	root := os.Getenv("OPINI_TEST_BACKUP_TMP")
	if restic == "" || root == "" {
		t.Skip("restic lokal dan direktori fixture diperlukan")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	base, e := os.MkdirTemp(root, "opini-test-backup-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(base)
	data := filepath.Join(base, "source")
	for _, d := range []string{"secrets", "raw"} {
		if e = os.MkdirAll(filepath.Join(data, d), 0700); e != nil {
			t.Fatal(e)
		}
	}
	pw := filepath.Join(data, "secrets", "restic.password")
	for p, v := range map[string]string{pw: "test-key-for-fixture", filepath.Join(data, "secrets", "opini.env"): "INSTANCE_SECRET=fixture-key", filepath.Join(data, "raw", "retired.zst"): "kopi sintetis yang ditarik"} {
		if e = os.WriteFile(p, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s := Service{Data: data, Repo: filepath.Join(base, "repo"), PasswordFile: pw, Restic: restic, DBURL: testpg.Start(t)}
	dbc, e := pgxpool.ParseConfig(s.DBURL)
	if e != nil {
		t.Fatal(e)
	}
	dbc.MaxConns = 1
	db, e := pgxpool.NewWithConfig(ctx, dbc)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec(ctx, `INSERT INTO surveys(id,title) VALUES(1,'Survei uji');
 INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text,raw_ref) VALUES(10,'news','10','https://example.test','https://example.test','Teks sintetis yang ditarik','retired.zst');
 INSERT INTO posts(post_pk,platform,native_id,source_url,url_public,text) VALUES(11,'news','11','https://example.test','https://example.test','Sumber aktif');
 INSERT INTO survey_posts(survey_id,post_pk) VALUES(1,10)`); e != nil {
		t.Fatal(e)
	}
	if e = s.Init(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = s.Run(ctx, db); e != nil {
		t.Fatal(e)
	}
	old, e := s.snapshots(ctx)
	if e != nil || len(old) != 1 {
		t.Fatalf("snapshot %v err %v", old, e)
	}
	ls, e := s.restic(ctx, "ls", old[0].ID)
	if e != nil || bytes.Contains(ls, []byte("restic.password")) || bytes.Contains(ls, []byte(ledgerName)) {
		t.Fatalf("isi cadangan %s err %v", ls, e)
	}
	wrong := s
	wrong.PasswordFile = filepath.Join(base, "wrong")
	if e = os.WriteFile(wrong.PasswordFile, []byte("salah"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = wrong.snapshots(ctx); e == nil {
		t.Fatal("repositori dapat dibuka tanpa sandi yang benar")
	}
	if _, e = db.Exec(ctx, "UPDATE surveys SET retention_until=current_date-1 WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	if n, e := retention.Expire(ctx, db, s.Data); e != nil || n != 1 {
		t.Fatalf("kedaluwarsa %d %v", n, e)
	}
	if e = retention.Drain(ctx, db, s.Data); e != nil {
		t.Fatal(e)
	}
	dsn := testpg.StartRaw(t)
	stage := filepath.Join(base, "restore")
	ledgerPath := filepath.Join(data, "secrets", ledgerName)
	original, e := os.ReadFile(ledgerPath)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(ledgerPath, append(append([]byte{}, original...), []byte("rusak\n")...), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.Restore(ctx, stage, dsn, old[0].ID); e == nil {
		t.Fatal("restore dengan ledger rusak lolos")
	}
	if _, e = os.Stat(stage); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("target terbuka setelah gagal replay")
	}
	if e = os.WriteFile(ledgerPath, original, 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.Restore(ctx, stage, dsn, old[0].ID); e != nil {
		t.Fatal(e)
	}
	target, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer target.Close()
	var wiped bool
	if e = target.QueryRow(ctx, "SELECT NOT EXISTS(SELECT 1 FROM posts WHERE post_pk=10 AND (text IS NOT NULL OR raw_ref IS NOT NULL))").Scan(&wiped); e != nil || !wiped {
		t.Fatalf("teks lama muncul kembali %v %v", wiped, e)
	}
	var text string
	if e = target.QueryRow(ctx, "SELECT text FROM posts WHERE post_pk=11").Scan(&text); e != nil || text != "Sumber aktif" {
		t.Fatal("sumber aktif gagal dipulihkan", e)
	}
	secret, e := os.ReadFile(filepath.Join(stage, "secrets", "opini.env"))
	if e != nil || string(secret) != "INSTANCE_SECRET=fixture-key" {
		t.Fatal("rahasia gagal dipulihkan")
	}
	if _, e = os.Stat(filepath.Join(stage, "raw", "retired.zst")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("raw yang dicabut muncul kembali")
	}
	if e = s.Restore(ctx, filepath.Join(base, "bad"), dsn, old[0].ID); e == nil {
		t.Fatal("restore menerima target DB tidak kosong")
	}

	broken := s
	broken.DBURL = strings.Replace(s.DBURL, "/opini?", "/fixture_missing?", 1)
	if e = broken.Run(ctx, db); e == nil {
		t.Fatal("dump basis data yang hilang harus gagal")
	}
	if kept, e := s.snapshots(ctx); e != nil || len(kept) != 1 || kept[0].ID != old[0].ID {
		t.Fatal("penggantian gagal menghilangkan cadangan terakhir")
	}
	if e = s.Run(ctx, db); e != nil {
		t.Fatal(e)
	}
	snaps, e := s.snapshots(ctx)
	if e != nil || len(snaps) != 1 || snaps[0].ID == old[0].ID {
		t.Fatal("snapshot lama masih tersedia", e)
	}
	if _, e = s.restic(ctx, "check", "--read-data"); e != nil {
		t.Fatal(e)
	}
}
