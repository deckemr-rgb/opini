// Package jaringan summarizes observed interactions within a single survey.
package jaringan

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/opini-riset/opini/internal/pseudo"
)

const MaxPosts = 2000
const MaxNodes = 180

type Post struct {
	ID, Parent                     int64
	Platform, Author, Lookup, Text string
	At                             *time.Time
	Exact                          bool
	AccountCreated                 *time.Time
}
type Node struct {
	ID, Label, Kind  string
	Posts, Community int
	Rank             float64
	Signal           bool
}
type Edge struct {
	Source, Target, Kind string
	Weight               int
}
type Graph struct {
	SignalAgeKnown, SignalNewAccounts                 int
	Nodes                                             []Node
	Edges                                             []Edge
	Posts, Used, Authors, Signals, AllNodes, AllEdges int
	Limited                                           bool
}

var tokens = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_@.])([@#])([\p{L}\p{N}_]{1,64})`)
var links = regexp.MustCompile(`https?://[^\s<>"']+`)

func signatures(text string) []string {
	var out []string
	words := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	if utf8.RuneCountInString(words) >= 32 {
		h := sha256.Sum256([]byte(words))
		out = append(out, "text:"+hex.EncodeToString(h[:]))
	}
	seen := map[string]bool{}
	for _, raw := range links.FindAllString(text, 12) {
		u, err := url.Parse(strings.TrimRight(raw, ".,;:!?)]"))
		if err != nil || u.Hostname() == "" || u.User != nil {
			continue
		}
		u.Fragment = ""
		u.Host = strings.ToLower(u.Host)
		k := "url:" + u.String()
		if !seen[k] {
			out = append(out, k)
			seen[k] = true
		}
	}
	return out
}

// Each distinct signature contributes once per author. Authorship and source
// timestamps must be known. A window qualifies only with three distinct authors.
func signals(posts []Post) map[string]bool {
	type event struct {
		at  time.Time
		who string
	}
	groups := map[string][]event{}
	for _, p := range posts {
		if p.At == nil || !p.Exact || p.Author == "" {
			continue
		}
		for _, s := range signatures(p.Text) {
			groups[s] = append(groups[s], event{*p.At, p.Author})
		}
	}
	result := map[string]bool{}
	for _, ev := range groups {
		sort.Slice(ev, func(i, j int) bool { return ev[i].at.Before(ev[j].at) })
		counts := map[string]int{}
		start, next := 0, 0
		for i, e := range ev {
			counts[e.who]++
			for e.at.Sub(ev[start].at) > 5*time.Minute {
				id := ev[start].who
				counts[id]--
				if counts[id] == 0 {
					delete(counts, id)
				}
				start++
			}
			if len(counts) >= 3 {
				next = max(next, start)
				for ; next <= i; next++ {
					result[ev[next].who] = true
				}
			}
		}
	}
	return result
}

func Build(posts []Post, keys *pseudo.Keys, filter string) Graph {
	g := Graph{Posts: len(posts), Nodes: []Node{}, Edges: []Edge{}}
	flagged := signals(posts)
	authors := map[string]int{}
	lookup := map[string]string{}
	parents := map[int64]string{}
	for _, p := range posts {
		if p.Author != "" {
			authors[p.Author]++
			parents[p.ID] = p.Author
			lookup[p.Platform+":"+p.Lookup] = p.Author
		}
	}
	g.Authors = len(authors)
	g.Signals = len(flagged)
	// Report aggregate account age only when the creation date precedes a dated post.
	known, young := map[string]bool{}, map[string]bool{}
	for _, p := range posts {
		if !flagged[p.Author] || p.At == nil || p.AccountCreated == nil || p.At.Before(*p.AccountCreated) {
			continue
		}
		known[p.Author] = true
		if p.At.Sub(*p.AccountCreated) < 30*24*time.Hour {
			young[p.Author] = true
		}
	}
	g.SignalAgeKnown = len(known)
	g.SignalNewAccounts = len(young)

	omit := map[string]bool{}
	if filter == "tanpa-sinyal" {
		omit = flagged
	}
	if filter == "tanpa-teratas" && len(authors) > 0 {
		ids := make([]string, 0, len(authors))
		for id := range authors {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			if authors[ids[i]] != authors[ids[j]] {
				return authors[ids[i]] > authors[ids[j]]
			}
			return ids[i] < ids[j]
		})
		for _, id := range ids[:(len(ids)+99)/100] {
			omit[id] = true
		}
	}
	nodes := map[string]*Node{}
	edges := map[[3]string]int{}
	add := func(id, kind, label string) {
		if nodes[id] == nil {
			nodes[id] = &Node{ID: id, Kind: kind, Label: label, Signal: flagged[id]}
		}
	}
	for _, p := range posts {
		if p.Author == "" || omit[p.Author] {
			continue
		}
		g.Used++
		add(p.Author, "akun", "Akun "+p.Author[:min(len(p.Author), 10)])
		nodes[p.Author].Posts++
		seen := map[[3]string]bool{}
		edge := func(to, kind string) {
			if to != "" && to != p.Author && !omit[to] {
				k := [3]string{p.Author, to, kind}
				if !seen[k] {
					edges[k]++
					seen[k] = true
				}
			}
		}
		edge(parents[p.Parent], "balasan")
		for _, m := range tokens.FindAllStringSubmatch(p.Text, 64) {
			name := strings.ToLower(m[2])
			if m[1] == "#" {
				if pseudo.Mask(name) != name {
					continue
				}
				id := "#" + name
				add(id, "tagar", id)
				edge(id, "tagar")
			} else if keys != nil {
				edge(lookup[p.Platform+":"+hex.EncodeToString(keys.Lookup(p.Platform, name))], "mention")
			}
		}
	}
	// Every resolved target belongs to a retained post in this same input.
	for key, w := range edges {
		g.Edges = append(g.Edges, Edge{key[0], key[1], key[2], w})
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		if a.Target != b.Target {
			return a.Target < b.Target
		}
		return a.Kind < b.Kind
	})
	rank(nodes, g.Edges)
	for _, n := range nodes {
		g.Nodes = append(g.Nodes, *n)
	}
	sort.Slice(g.Nodes, func(i, j int) bool {
		if math.Abs(g.Nodes[i].Rank-g.Nodes[j].Rank) > 1e-14 {
			return g.Nodes[i].Rank > g.Nodes[j].Rank
		}
		return g.Nodes[i].ID < g.Nodes[j].ID
	})
	g.AllEdges = len(g.Edges)
	g.AllNodes = len(g.Nodes)
	if len(g.Nodes) > MaxNodes {
		g.Nodes = g.Nodes[:MaxNodes]
		keep := map[string]bool{}
		for _, n := range g.Nodes {
			keep[n.ID] = true
		}
		subset := g.Edges[:0]
		for _, e := range g.Edges {
			if keep[e.Source] && keep[e.Target] {
				subset = append(subset, e)
			}
		}
		g.Edges = subset
	}
	return g
}

// PageRank uses directed weighted interactions. Communities here are weakly
// connected components; the UI names this definition explicitly.
func rank(nodes map[string]*Node, edges []Edge) {
	n := float64(len(nodes))
	if n == 0 {
		return
	}
	ids := make([]string, 0, len(nodes))
	for k := range nodes {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	adj := map[string][]string{}
	out := map[string]int{}
	for _, e := range edges {
		adj[e.Source] = append(adj[e.Source], e.Target)
		adj[e.Target] = append(adj[e.Target], e.Source)
		out[e.Source] += e.Weight
	}
	c := 0
	for _, id := range ids {
		nodes[id].Rank = 1 / n
		if nodes[id].Community != 0 {
			continue
		}
		c++
		nodes[id].Community = c
		stack := []string{id}
		for len(stack) > 0 {
			u := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, v := range adj[u] {
				if nodes[v].Community == 0 {
					nodes[v].Community = c
					stack = append(stack, v)
				}
			}
		}
	}
	for i := 0; i < 40; i++ {
		next := map[string]float64{}
		var sink float64
		for _, id := range ids {
			if out[id] == 0 {
				sink += nodes[id].Rank
			}
		}
		for _, e := range edges {
			next[e.Target] += nodes[e.Source].Rank * float64(e.Weight) / float64(out[e.Source])
		}
		for _, id := range ids {
			nodes[id].Rank = .15/n + .85*(next[id]+sink/n)
		}
	}
}
