package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/jackc/pgx/v5"
)

// PurgeEvidence physically replaces frozen identifiers and quotations. Historical
// manifests commit to the original row digest, the redacted projection has its own digest.
// The caller provides removal_posts(pk) inside the same transaction.
func PurgeEvidence(ctx context.Context, tx pgx.Tx, survey int64) error {
	if _, err := tx.Exec(ctx, "LOCK TABLE snapshot_records IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	var afterSnap, afterPost int64
	for {
		rows, err := tx.Query(ctx, `SELECT r.snapshot_id,r.post_pk,r.payload FROM snapshot_records r JOIN snapshots s ON s.id=r.snapshot_id WHERE
 (r.snapshot_id,r.post_pk)>($1,$2) AND public_sha256 IS NULL AND (s.survey_id=$3 OR r.post_pk IN(SELECT pk FROM removal_posts)) ORDER BY r.snapshot_id,r.post_pk LIMIT 250 FOR UPDATE OF r`, afterSnap, afterPost, survey)
		if err != nil {
			return err
		}
		type item struct {
			snap, pk int64
			r        Row
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.snap, &it.pk, &it.r); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for _, it := range items {
			r := it.r
			r.Text = ""
			r.PublicURL = ""
			r.AuthorHash = ""
			r.Withdrawn = true
			data, err := json.Marshal(r)
			if err != nil {
				return err
			}
			h := sha256.Sum256(data)
			if _, err = tx.Exec(ctx, "UPDATE snapshot_records SET payload=$3,public_sha256=$4 WHERE snapshot_id=$1 AND post_pk=$2", it.snap, it.pk, data, hex.EncodeToString(h[:])); err != nil {
				return err
			}
			afterSnap, afterPost = it.snap, it.pk
		}
	}
}
