package jaringan

import (
	"cmp"
	"slices"
	"strings"
)

type relationKind uint8

const (
	reply relationKind = iota
	mention
	hashtag
)

var kindNames = [...]string{"balasan", "mention", "tagar"}

// Compact integer keys keep an exact census without allocating PageRank maps
// and Node structures for every one-off tag.
type relation struct {
	source, target int32
	kind           relationKind
}
type evidence struct{ weight, lastRow int }
type observations struct {
	ids    []string
	index  map[string]int32
	counts map[relation]evidence
}

func (o *observations) intern(id string) int32 {
	if o.index == nil {
		o.index = make(map[string]int32)
		o.counts = make(map[relation]evidence)
	}
	if i, ok := o.index[id]; ok {
		return i
	}
	i := int32(len(o.ids))
	o.ids = append(o.ids, id)
	o.index[id] = i
	return i
}

func (o *observations) record(source, target int32, kind relationKind, row int) {
	k := relation{source, target, kind}
	f := o.counts[k]
	if f.lastRow == row {
		return
	}
	o.counts[k] = evidence{weight: f.weight + 1, lastRow: row}
}

type weightedRelation struct {
	relation
	weight int
}

func (o *observations) project(g *Graph, authors map[string]int, flagged map[string]bool) {
	g.AllNodes = len(o.ids)
	g.AllEdges = len(o.counts)
	edges := make([]weightedRelation, 0, len(o.counts))
	for r, f := range o.counts {
		edges = append(edges, weightedRelation{r, f.weight})
		g.AllWeight += f.weight
	}
	slices.SortFunc(edges, func(a, b weightedRelation) int {
		if w := cmp.Compare(b.weight, a.weight); w != 0 {
			return w
		}
		if s := cmp.Compare(o.ids[a.source], o.ids[b.source]); s != 0 {
			return s
		}
		if t := cmp.Compare(o.ids[a.target], o.ids[b.target]); t != 0 {
			return t
		}
		return cmp.Compare(a.kind, b.kind)
	})
	nodes := make(map[string]*Node, min(len(o.ids), MaxNodes))
	add := func(id string) {
		if nodes[id] != nil {
			return
		}
		n := &Node{ID: id, Kind: "akun", Label: "Akun " + id[:min(len(id), 10)], Posts: authors[id], Signal: flagged[id]}
		if strings.HasPrefix(id, "#") {
			n.Kind = "tagar"
			n.Label = id
		}
		nodes[id] = n
	}
	selected := make(map[relation]bool, min(len(edges), MaxEdges))
	take := func(e weightedRelation) {
		if selected[e.relation] || len(selected) >= MaxEdges {
			return
		}
		s, t := o.ids[e.source], o.ids[e.target]
		n := len(nodes)
		if nodes[s] == nil {
			n++
		}
		if nodes[t] == nil {
			n++
		}
		if n > MaxNodes {
			return
		}
		add(s)
		add(t)
		selected[e.relation] = true
		g.Edges = append(g.Edges, Edge{s, t, kindNames[e.kind], e.weight})
		g.Weight += e.weight
	}
	// Give each source one opportunity per relation type before the remaining
	// strongest edges compete for the budget. Round-robin kinds keep rare reply
	// and mention evidence visible even in hashtag-heavy surveys.
	type sourceKind struct {
		source int32
		kind   relationKind
	}
	first := make(map[sourceKind]bool)
	var candidates [len(kindNames)][]weightedRelation
	for _, e := range edges {
		k := sourceKind{e.source, e.kind}
		if !first[k] {
			candidates[e.kind] = append(candidates[e.kind], e)
			first[k] = true
		}
	}
	for i := 0; i < max(len(candidates[0]), len(candidates[1]), len(candidates[2])); i++ {
		for _, kind := range candidates {
			if i < len(kind) {
				take(kind[i])
			}
		}
	}
	for _, e := range edges {
		if len(selected) == MaxEdges {
			break
		}
		take(e)
	}
	if len(nodes) < min(len(o.ids), MaxNodes) {
		var remaining []string
		for _, id := range o.ids {
			if nodes[id] == nil {
				remaining = append(remaining, id)
			}
		}
		slices.SortFunc(remaining, func(a, b string) int {
			if p := cmp.Compare(authors[b], authors[a]); p != 0 {
				return p
			}
			return cmp.Compare(a, b)
		})
		for _, id := range remaining[:min(len(remaining), MaxNodes-len(nodes))] {
			add(id)
		}
	}
	rank(nodes, g.Edges)
	for _, n := range nodes {
		g.Nodes = append(g.Nodes, *n)
	}
	slices.SortFunc(g.Nodes, func(a, b Node) int {
		if r := cmp.Compare(b.Rank, a.Rank); r != 0 {
			return r
		}
		return cmp.Compare(a.ID, b.ID)
	})
}
