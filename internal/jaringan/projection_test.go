package jaringan

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func hashtagSurvey(tags int) []Post {
	posts := make([]Post, MaxPosts)
	for i := range posts {
		var s strings.Builder
		for j := 0; j < tags; j++ {
			fmt.Fprintf(&s, " #tag%d_%d", i, j)
		}
		posts[i] = Post{ID: int64(i + 1), Platform: "fixture", Author: fmt.Sprintf("author%04d", i%MaxNodes), Text: s.String()}
	}
	return posts
}
func BenchmarkTagarUnik(b *testing.B) {
	for _, tags := range []int{5, 64} {
		posts := hashtagSurvey(tags)
		b.Run(fmt.Sprintf("%d", tags), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				g := Build(posts, nil, "")
				b.ReportMetric(float64(g.AllEdges), "relasi")
				b.ReportMetric(float64(len(g.Edges)), "terlihat")
			}
		})
	}
}

func TestProjectionBothEndpointsAndFairness(t *testing.T) {
	var o observations
	authors := map[string]int{}
	for i := 0; i < MaxNodes; i++ {
		a := fmt.Sprintf("akun%03d", i)
		authors[a] = 10
		for j := 0; j < 30; j++ {
			o.record(o.intern(a), o.intern(fmt.Sprintf("#tag%d_%d", i, j)), hashtag, 1)
		}
	}
	left, right := o.intern("akun005"), o.intern("akun179")
	for i := 1; i <= 8; i++ {
		o.record(left, right, reply, i)
		o.record(left, right, reply, i)
	}
	o.record(right, left, mention, 1)
	g := Graph{}
	o.project(&g, authors, nil)
	if g.AllEdges != MaxNodes*30+2 || g.AllWeight != MaxNodes*30+9 || len(g.Nodes) != MaxNodes || len(g.Edges) == 0 || len(g.Edges) > MaxEdges {
		t.Fatalf("census %d/%d, visible %d/%d", g.AllEdges, g.AllWeight, len(g.Nodes), len(g.Edges))
	}
	nodes := map[string]bool{}
	source := map[string]bool{}
	kinds := map[string]bool{}
	for _, n := range g.Nodes {
		nodes[n.ID] = true
	}
	var w int
	for _, e := range g.Edges {
		if !nodes[e.Source] || !nodes[e.Target] {
			t.Fatal("missing endpoint")
		}
		if e.Kind == "balasan" && e.Weight != 8 {
			t.Fatal("lost reply weight")
		}
		w += e.Weight
		source[e.Source] = true
		kinds[e.Kind] = true
	}
	if w != g.Weight || len(source) < MaxNodes/2 || len(kinds) != 3 {
		t.Fatalf("weight %d, sources %d, kinds %v", w, len(source), kinds)
	}
	var repeat Graph
	o.project(&repeat, authors, nil)
	if !reflect.DeepEqual(g, repeat) {
		t.Fatal("nondeterministic projection")
	}
}

func TestProjectionCapsDenseEdgesBeforeRanking(t *testing.T) {
	var o observations
	authors := map[string]int{}
	for i := 0; i < 50; i++ {
		s := fmt.Sprintf("akun%02d", i)
		authors[s] = 1
		o.intern(s)
	}
	for i := int32(0); i < 50; i++ {
		for j := int32(0); j < 50; j++ {
			if i != j {
				o.record(i, j, mention, 1)
			}
		}
	}
	var g Graph
	o.project(&g, authors, nil)
	if len(g.Nodes) != 50 || len(g.Edges) != MaxEdges || g.AllEdges != 2450 {
		t.Fatalf("%d nodes %d/%d edges", len(g.Nodes), len(g.Edges), g.AllEdges)
	}
}
