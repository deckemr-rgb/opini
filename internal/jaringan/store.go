package jaringan

import (
	"context"
	"encoding/xml"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/pseudo"
	"io"
)

func Load(ctx context.Context, pool *pgxpool.Pool, survey int64, keys *pseudo.Keys, filter string) (Graph, error) {
	rows, err := pool.Query(ctx, `SELECT p.post_pk,coalesce(p.parent_pk,0),p.platform,coalesce(encode(sa.author_hash,'hex'),''),coalesce(encode(a.handle_lookup,'hex'),''),left(coalesce(nullif(p.text,''),p.title,''),8000),p.created_at,p.created_at_precision='exact',a.account_created
 FROM survey_posts sp JOIN posts p USING(post_pk)
 LEFT JOIN survey_authors sa ON sa.scope_id='survey:'||sp.survey_id::text AND sa.author_pk=p.author_pk
 LEFT JOIN authors_private a ON a.author_pk=sa.author_pk
 WHERE sp.survey_id=$1 AND sp.inclusion_status='masuk' AND p.availability='active' ORDER BY sp.post_pk DESC LIMIT $2`, survey, MaxPosts+1)
	if err != nil {
		return Graph{}, err
	}
	defer rows.Close()
	var posts []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Parent, &p.Platform, &p.Author, &p.Lookup, &p.Text, &p.At, &p.Exact, &p.AccountCreated); err != nil {
			return Graph{}, err
		}
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return Graph{}, err
	}
	truncated := len(posts) > MaxPosts
	if truncated {
		posts = posts[:MaxPosts]
	}
	g := Build(posts, keys, filter)
	g.Limited = truncated
	return g, nil
}

func GEXF(w io.Writer, g Graph) error {
	type attribute struct {
		ID    string `xml:"id,attr"`
		Title string `xml:"title,attr"`
		Type  string `xml:"type,attr"`
	}
	type value struct {
		For   string `xml:"for,attr"`
		Value string `xml:"value,attr"`
	}
	type node struct {
		Values []value `xml:"attvalues>attvalue"`
		ID     string  `xml:"id,attr"`
		Label  string  `xml:"label,attr"`
	}
	type edge struct {
		ID     int    `xml:"id,attr"`
		Source string `xml:"source,attr"`
		Target string `xml:"target,attr"`
		Label  string `xml:"label,attr"`
		Weight int    `xml:"weight,attr"`
	}
	doc := struct {
		XMLName xml.Name `xml:"http://gexf.net/1.3 gexf"`
		Version string   `xml:"version,attr"`
		Graph   struct {
			Type       string `xml:"defaultedgetype,attr"`
			Attributes struct {
				Class string      `xml:"class,attr"`
				Items []attribute `xml:"attribute"`
			} `xml:"attributes"`
			Nodes []node `xml:"nodes>node"`
			Edges []edge `xml:"edges>edge"`
		} `xml:"graph"`
	}{Version: "1.3"}
	doc.Graph.Type = "directed"
	doc.Graph.Attributes.Class = "node"
	doc.Graph.Attributes.Items = []attribute{{"jenis", "Jenis simpul", "string"}, {"post", "Jumlah post", "integer"}, {"rank", "PageRank", "double"}, {"komunitas", "Komponen terhubung", "integer"}, {"sinyal", "Sinyal koordinasi", "boolean"}}
	for _, n := range g.Nodes {
		doc.Graph.Nodes = append(doc.Graph.Nodes, node{ID: n.ID, Label: n.Label, Values: []value{{"jenis", n.Kind}, {"post", fmt.Sprint(n.Posts)}, {"rank", fmt.Sprint(n.Rank)}, {"komunitas", fmt.Sprint(n.Community)}, {"sinyal", fmt.Sprint(n.Signal)}}})
	}
	for i, e := range g.Edges {
		doc.Graph.Edges = append(doc.Graph.Edges, edge{i, e.Source, e.Target, e.Kind, e.Weight})
	}
	if _, err := fmt.Fprint(w, xml.Header); err != nil {
		return err
	}
	return xml.NewEncoder(w).Encode(doc)
}
