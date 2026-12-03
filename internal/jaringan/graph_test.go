package jaringan

import (
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"github.com/opini-riset/opini/internal/pseudo"
	"math"
	"strings"
	"testing"
	"time"
)

func TestSurveySignalsAndEdges(t *testing.T) {
	keys := &pseudo.Keys{Instance: bytes.Repeat([]byte{23}, 32)}
	base := time.Unix(100000, 0)
	names := []string{"rahasia", "dua", "tiga", "empat"}
	var posts []Post
	for i, name := range names {
		at := base.Add(time.Duration(i) * 2 * time.Minute)
		posts = append(posts, Post{ID: int64(i + 1), Author: strings.Repeat(string(rune('a'+i)), 12), Platform: "x", Lookup: hex.EncodeToString(keys.Lookup("x", name)), Exact: i < 3, At: &at, Text: "Mari diskusikan usulan tentang sistem angkutan umum hari ini #angkutan"})
	}
	posts[3].Text = "@rahasia #jalan #jalan"
	posts[3].Parent = 1
	g := Build(posts, keys, "")
	if g.Signals != 3 || g.Used != 4 || g.AllNodes != 6 || g.AllEdges != 6 {
		t.Fatalf("%+v", g)
	}
	var rank float64
	for _, n := range g.Nodes {
		rank += n.Rank
	}
	if math.Abs(rank-1) > 1e-8 {
		t.Fatalf("jumlah PageRank %v", rank)
	}
	if got := Build(posts, keys, "tanpa-sinyal"); got.Used != 1 || len(got.Edges) != 1 {
		t.Fatalf("filter sinyal: %+v", got)
	}
	if got := Build(posts, keys, "tanpa-teratas"); got.Used != 3 {
		t.Fatalf("filter teratas %+v", got)
	}
	var out bytes.Buffer
	if err := GEXF(&out, g); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "rahasia") || !strings.Contains(out.String(), "mention") {
		t.Fatal("GEXF privasi/mention")
	}
	if err := xml.Unmarshal(out.Bytes(), new(any)); err != nil {
		t.Fatal(err)
	}
}
func TestRollingWindowsDistinctAuthors(t *testing.T) {
	base := time.Unix(0, 0)
	var posts []Post
	for i, minute := range []int{4, 5, 8, 20} {
		at := base.Add(time.Duration(minute) * time.Minute)
		posts = append(posts, Post{Author: string(rune('a' + i)), At: &at, Exact: true, Text: "https://example.org/a"})
	}
	if got := signals(posts); len(got) != 3 {
		t.Fatal(got)
	}
	posts[2].Author = "b"
	if got := signals(posts); len(got) != 0 {
		t.Fatal(got)
	}
}
