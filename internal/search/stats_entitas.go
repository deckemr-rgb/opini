package search

// Entitas teratas per sesi (M3, chart "Entitas teratas"). Entitas ditulis job `ner` (opini-gpu) ke
// tabel entities tanpa mengubah xmin posts, jadi bagian ini dihitung SETIAP kali (tahap 1 computeStats),
// bukan di cache berat yang bergantung pada sidik post.

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opini-riset/opini/internal/nlp"
)

// topEntitiesN jumlah entitas yang dikirim ke chart.
const topEntitiesN = 20

// TopEntity satu entitas teratas: nama tampilan (bentuk asli yang paling sering muncul), tipe
// (paling sering), kunci normal, dan jumlah post BERBEDA yang menyebutnya.
type TopEntity struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Norm string `json:"norm"`
	N    int    `json:"n"`
}

// statsEntitas mengisi s.TopEntities ([nama, n]), s.TopEntitiesTyped, dan s.EntityCoverage (pecahan
// post sesi yang sudah diproses NER model kini). Entitas digabung per kunci normal (nlp.NormalizeEntity),
// hanya tipe nlp.NamedEntityTypes.
func statsEntitas(ctx context.Context, db *pgxpool.Pool, sid string, s *Stats) error {
	rows, err := db.Query(ctx, `WITH `+sessionPosts+`
SELECT e.norm,
       mode() WITHIN GROUP (ORDER BY e.text) AS nama,
       mode() WITHIN GROUP (ORDER BY e.type) AS tipe,
       count(DISTINCT e.post_pk) AS n
FROM sp JOIN entities e USING (post_pk)
WHERE e.model_version = $2 AND e.norm IS NOT NULL AND e.type = ANY($3)
GROUP BY e.norm
ORDER BY n DESC, e.norm
LIMIT $4`, sid, nlp.NERModelVersion, nlp.NamedEntityTypes, topEntitiesN)
	if err != nil {
		return err
	}
	defer rows.Close()
	top := []Pair{}
	typed := []TopEntity{}
	for rows.Next() {
		var e TopEntity
		if err := rows.Scan(&e.Norm, &e.Name, &e.Type, &e.N); err != nil {
			return err
		}
		top = append(top, Pair{e.Name, e.N})
		typed = append(typed, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var total, done int
	if err := db.QueryRow(ctx, `WITH `+sessionPosts+`
SELECT count(*), count(r.post_pk) FROM sp LEFT JOIN entity_runs r ON r.post_pk = sp.post_pk AND r.model_version = $2`,
		sid, nlp.NERModelVersion).Scan(&total, &done); err != nil {
		return err
	}
	s.TopEntities, s.TopEntitiesTyped = top, typed
	if total > 0 {
		s.EntityCoverage = round3(float64(done) / float64(total))
	}
	return nil
}
