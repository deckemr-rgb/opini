package isu

import (
	"strings"
	"testing"
)

func TestParseFit(t *testing.T) {
	ok := `{"type":"meta","seed":1,"sample_n":2,"input_n":2,"params":{},"versions":{}}
{"type":"topic","topic_id":0,"label":"a","keywords":["a"],"size":1,"centroid":[1,0,0],"min_similarity":0.5}
{"type":"assign","post_pk":5,"topic_id":0,"similarity":0.9}
{"type":"assign","post_pk":6,"topic_id":-1,"similarity":0}

{"type":"done","topics":1,"outliers":1}
`
	fo, err := ParseFit(strings.NewReader(ok), 3)
	if err != nil {
		t.Fatal(err)
	}
	if fo.Meta.Seed != 1 || len(fo.Topics) != 1 || len(fo.Assigns) != 2 || fo.Topics[0].MinSim != 0.5 {
		t.Fatalf("hasil: %+v", fo)
	}
	bad := map[string]string{
		"tanpa done":    `{"type":"meta"}` + "\n" + `{"type":"topic","topic_id":0,"centroid":[1,0,0]}`,
		"tanpa meta":    `{"type":"topic","topic_id":0,"centroid":[1,0,0]}` + "\n" + `{"type":"done"}`,
		"dimensi salah": `{"type":"meta"}` + "\n" + `{"type":"topic","topic_id":0,"centroid":[1,0]}` + "\n" + `{"type":"done"}`,
		"topik ganda":   `{"type":"meta"}` + "\n" + `{"type":"topic","topic_id":0,"centroid":[1,0,0]}` + "\n" + `{"type":"topic","topic_id":0,"centroid":[1,0,0]}` + "\n" + `{"type":"done"}`,
		"assign asing":  `{"type":"meta"}` + "\n" + `{"type":"topic","topic_id":0,"centroid":[1,0,0]}` + "\n" + `{"type":"assign","post_pk":1,"topic_id":4}` + "\n" + `{"type":"done"}`,
		"tanpa topik":   `{"type":"meta"}` + "\n" + `{"type":"done"}`,
		"tipe asing":    `{"type":"meta"}` + "\n" + `{"type":"x"}` + "\n" + `{"type":"done"}`,
		"json rusak":    `{"type":"meta"`,
		"setelah done":  `{"type":"meta"}` + "\n" + `{"type":"topic","topic_id":0,"centroid":[1,0,0]}` + "\n" + `{"type":"done"}` + "\n" + `{"type":"meta"}`,
		"topic negatif": `{"type":"meta"}` + "\n" + `{"type":"topic","topic_id":-1,"centroid":[1,0,0]}` + "\n" + `{"type":"done"}`,
	}
	for name, in := range bad {
		if _, err := ParseFit(strings.NewReader(in), 3); err == nil {
			t.Errorf("%s: mau galat", name)
		}
	}
}

func TestCleanJudul(t *testing.T) {
	if j, err := cleanJudul("  a \t b  "); err != nil || j != "a b" {
		t.Fatalf("%q %v", j, err)
	}
	if _, err := cleanJudul(strings.Repeat("é", MaxJudul+1)); err == nil {
		t.Fatal("terlalu panjang harus galat")
	}
	if _, err := cleanJudul(strings.Repeat("é", MaxJudul)); err != nil {
		t.Fatal(err)
	}
}
