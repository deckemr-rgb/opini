package search

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/opini-riset/opini/internal/nlp"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestStatsEntitas(t *testing.T) {
	u := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	sid := "7a1c2c0e-2222-4a2b-9c3d-0123456789ab"
	lain := "7a1c2c0e-3333-4a2b-9c3d-0123456789ab"
	run := map[string]int64{}
	for _, s := range []string{sid, lain} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_sessions (id, query, channels, mode) VALUES ($1, 'banjir', '{news}', 'cepat')`, s); err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO collection_runs (search_session_id, query_text, platform, collector, status)
			VALUES ($1, 'banjir', 'news', 'gdelt', 'berjalan') RETURNING id`, s).Scan(&id); err != nil {
			t.Fatal(err)
		}
		run[s] = id
	}
	post := func(s, id string) int64 {
		var pk int64
		if err := pool.QueryRow(ctx, `INSERT INTO posts (platform, native_id, source_url, url_public, text, text_norm, collector)
			VALUES ('news', $1, $1, $1, 'teks', 'teks', 'gdelt') RETURNING post_pk`, "https://x.test/"+id).Scan(&pk); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO run_items (run_id, post_pk) VALUES ($1, $2)`, run[s], pk); err != nil {
			t.Fatal(err)
		}
		return pk
	}
	ent := func(pk int64, start int, typ, text, version string) {
		norm := nlp.NormalizeEntity(typ, text)
		if _, err := pool.Exec(ctx, `INSERT INTO entities (post_pk, start_pos, end_pos, type, text, norm, score, model_version)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), 0.9, $7)`, pk, start, start+len(text), typ, text, norm, version); err != nil {
			t.Fatal(err)
		}
	}
	done := func(pk int64) {
		if _, err := pool.Exec(ctx, `INSERT INTO entity_runs (post_pk, model_version, n_entities) VALUES ($1, $2, 1)`, pk, nlp.NERModelVersion); err != nil {
			t.Fatal(err)
		}
	}
	v := nlp.NERModelVersion
	p1, p2, p3, p4 := post(sid, "1"), post(sid, "2"), post(sid, "3"), post(sid, "4")
	ent(p1, 0, "PER", "Ridwan Kamil", v)
	ent(p1, 20, "PER", "Ridwan Kamil", v) // post sama: dihitung sekali
	ent(p1, 40, "GPE", "Bandung", v)
	ent(p2, 0, "PER", "Pak Ridwan Kamil", v) // norm sama → digabung
	ent(p2, 30, "NOR", "KPK", v)
	ent(p3, 0, "PER", "Ridwan Kamil", v)
	ent(p3, 15, "GPE", "Bandung", v)
	ent(p3, 30, "DAT", "Senin", v)                     // tipe tidak bernama: dibuang
	ent(p3, 40, "PER", "Ridwan Kamil", "model-lama@x") // versi model lain: dibuang
	for _, pk := range []int64{p1, p2, p3} {
		done(pk)
	}
	_ = p4 // belum diproses NER
	q := post(lain, "9")
	ent(q, 0, "PER", "Anies Baswedan", v) // sesi lain
	done(q)

	var s Stats
	if err := statsEntitas(ctx, pool, sid, &s); err != nil {
		t.Fatal(err)
	}
	want := []TopEntity{
		{Name: "Ridwan Kamil", Type: "PER", Norm: "ridwan kamil", N: 3},
		{Name: "Bandung", Type: "GPE", Norm: "bandung", N: 2},
		{Name: "KPK", Type: "NOR", Norm: "kpk", N: 1},
	}
	if len(s.TopEntitiesTyped) != len(want) {
		t.Fatalf("dapat %+v", s.TopEntitiesTyped)
	}
	for i, w := range want {
		if s.TopEntitiesTyped[i] != w {
			t.Errorf("#%d dapat %+v, ingin %+v", i, s.TopEntitiesTyped[i], w)
		}
		if s.TopEntities[i][0] != w.Name || s.TopEntities[i][1] != w.N {
			t.Errorf("#%d pair %v", i, s.TopEntities[i])
		}
	}
	if s.EntityCoverage != 0.75 {
		t.Fatalf("cakupan NER %v, ingin 0.75", s.EntityCoverage)
	}

	// lewat ComputeStats: field JSON ada
	full, err := ComputeStats(ctx, pool, sid)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(full)
	for _, k := range []string{`"top_entities":[["Ridwan Kamil",3]`, `"top_entities_typed":[{"name":"Ridwan Kamil","type":"PER"`, `"entity_coverage":0.75`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("JSON stats tanpa %s: %s", k, b)
		}
	}

	// sesi tanpa post: daftar kosong (bukan null)
	var kosong Stats
	kosong.TopEntities, kosong.TopEntitiesTyped = []Pair{}, []TopEntity{}
	if err := statsEntitas(ctx, pool, "7a1c2c0e-4444-4a2b-9c3d-0123456789ab", &kosong); err != nil {
		t.Fatal(err)
	}
	if kosong.TopEntities == nil || len(kosong.TopEntities) != 0 || kosong.EntityCoverage != 0 {
		t.Fatalf("sesi kosong %+v", kosong)
	}
}
