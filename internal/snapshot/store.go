package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/analysis/validasi"
	"github.com/opini-riset/opini/internal/pseudo"
)

const header = "opini/snapshot/v1"

func Create(ctx context.Context, pool *pgxpool.Pool, surveyID int64) (Manifest, error) {
	var m Manifest
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return m, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "LOCK TABLE snapshot_records IN ROW EXCLUSIVE MODE"); err != nil {
		return m, err
	}
	var topic int64
	err = tx.QueryRow(ctx, `INSERT INTO snapshots(survey_id,codebook_versi,topic_run_id,filter_spec,post_count,manifest_sha256)
 SELECT id,codebook_versi,(SELECT id FROM topic_runs WHERE survey_id=s.id AND status='aktif'), '{"inclusion_status":"masuk","format":"opini/snapshot/v1"}',0,'' FROM surveys s WHERE id=$1 AND s.retention_processed_at IS NULL AND NOT EXISTS(SELECT 1 FROM scope_keys k WHERE k.scope_id='survey:'||s.id::text AND k.destroyed_at IS NOT NULL)
 RETURNING id,survey_id,codebook_versi,coalesce(topic_run_id,0)`, surveyID).Scan(&m.ID, &m.SurveyID, &m.Codebook, &topic)
	if err != nil {
		return m, fmt.Errorf("buat snapshot survei %d: %w", surveyID, err)
	}
	result, err := validasi.Hitung(ctx, tx, validasi.Scope{SurveyID: surveyID}, validasi.Opsi{})
	if err != nil {
		return m, fmt.Errorf("bekukan validasi: %w", err)
	}
	m.Gate = string(result.Gate.Status)
	m.ValidationVersion = 1
	if !math.IsNaN(result.Alpha) {
		m.ValidationAlpha = &result.Alpha
	}
	if !math.IsNaN(result.MacroF1) {
		m.ValidationF1 = &result.MacroF1
	}
	h := manifestHash(m, topic)
	var cursor int64
	for {
		rows, err := tx.Query(ctx, `SELECT p.post_pk,p.platform,coalesce(p.lang,''),coalesce(encode(a.author_hash,'hex'),''),
 coalesce(nullif(p.text,''),p.title,''),p.url_public,coalesce(l.label,''),coalesce(l.model_id||'@'||l.model_version,''),p.created_at,p.availability <> 'active'
 FROM survey_posts sp JOIN posts p USING(post_pk)
 LEFT JOIN survey_authors a ON a.scope_id='survey:'||sp.survey_id::text AND a.author_pk=p.author_pk
 LEFT JOIN LATERAL (SELECT label,model_id,model_version FROM labels WHERE post_pk=p.post_pk AND task='sentiment' ORDER BY created_at DESC, model_id,model_version LIMIT 1) l ON true
 WHERE sp.survey_id=$1 AND sp.inclusion_status='masuk' AND sp.post_pk>$2 ORDER BY sp.post_pk LIMIT 512`, surveyID, cursor)
		if err != nil {
			return m, err
		}
		records := make([][]any, 0, 512)
		members := make([][]any, 0, 512)
		for rows.Next() {
			var r Row
			if err := rows.Scan(&r.PostID, &r.Channel, &r.Language, &r.AuthorHash, &r.Text, &r.PublicURL, &r.Sentiment, &r.ModelVersion, &r.CreatedAt, &r.Withdrawn); err != nil {
				rows.Close()
				return m, err
			}
			if r.CreatedAt != nil {
				utc := r.CreatedAt.UTC()
				r.CreatedAt = &utc
			}
			r.Text = pseudo.Mask(r.Text)
			r.PublicURL = pseudo.ExportURL(r.PublicURL)
			if r.Withdrawn {
				r.Text = ""
				r.PublicURL = ""
				r.AuthorHash = ""
			}
			raw, err := json.Marshal(r)
			if err != nil {
				rows.Close()
				return m, err
			}
			sum := sha256.Sum256(raw)
			digest := hex.EncodeToString(sum[:])
			fmt.Fprintln(h, digest)
			records = append(records, []any{m.ID, r.PostID, string(raw), digest})
			members = append(members, []any{m.ID, r.PostID})
			cursor = r.PostID
		}
		if err := rows.Err(); err != nil {
			return m, err
		}
		if len(records) == 0 {
			break
		}
		if _, err = tx.CopyFrom(ctx, pgx.Identifier{"snapshot_records"}, []string{"snapshot_id", "post_pk", "payload", "row_sha256"}, pgx.CopyFromRows(records)); err != nil {
			return m, fmt.Errorf("bekukan baris: %w", err)
		}
		if _, err = tx.CopyFrom(ctx, pgx.Identifier{"snapshot_posts"}, []string{"snapshot_id", "post_pk"}, pgx.CopyFromRows(members)); err != nil {
			return m, err
		}
		m.Count += len(records)
	}
	m.SHA256 = hex.EncodeToString(h.Sum(nil))
	_, err = tx.Exec(ctx, `UPDATE snapshots SET post_count=$2,manifest_sha256=$3,filter_spec=filter_spec || jsonb_build_object('gate',$4::text,'validation_version',1,'validation_alpha',$5::float8,'validation_f1',$6::float8),label_versions=(SELECT coalesce(jsonb_agg(DISTINCT payload->>'model_version' ORDER BY payload->>'model_version'),'[]'::jsonb) FROM snapshot_records WHERE snapshot_id=$1 AND payload->>'model_version'<>'') WHERE id=$1`, m.ID, m.Count, m.SHA256, m.Gate, m.ValidationAlpha, m.ValidationF1)
	if err != nil {
		return m, err
	}
	return m, tx.Commit(ctx)
}

func manifestHash(m Manifest, topic int64) hash.Hash {
	h := sha256.New()
	fields := []any{header, m.SurveyID, m.Codebook, topic, m.Gate}
	if m.ValidationVersion != 0 {
		fields = append(fields, m.ValidationVersion, m.ValidationAlpha, m.ValidationF1)
	}
	meta, _ := json.Marshal(fields)
	fmt.Fprintln(h, string(meta))
	return h
}

func Get(ctx context.Context, pool *pgxpool.Pool, id int64) (Manifest, error) {
	var m Manifest
	err := pool.QueryRow(ctx, `SELECT id,survey_id,post_count,manifest_sha256,codebook_versi,filter_spec->>'gate',coalesce((filter_spec->>'validation_version')::int,0),(filter_spec->>'validation_alpha')::float8,(filter_spec->>'validation_f1')::float8 FROM snapshots WHERE id=$1 AND filter_spec->>'format'=$2`, id, header).Scan(&m.ID, &m.SurveyID, &m.Count, &m.SHA256, &m.Codebook, &m.Gate, &m.ValidationVersion, &m.ValidationAlpha, &m.ValidationF1)
	return m, err
}

// Lookup serves one citation after checking its frozen row and current visibility.
func Lookup(ctx context.Context, pool *pgxpool.Pool, id, postID int64) (Row, error) {
	r, _, err := readPublicRow(pool.QueryRow(ctx, `SELECT r.payload,r.row_sha256,coalesce(r.public_sha256,r.row_sha256),p.availability IS DISTINCT FROM 'active'
 FROM snapshot_records r LEFT JOIN posts p ON p.post_pk=r.post_pk WHERE r.snapshot_id=$1 AND r.post_pk=$2`, id, postID))
	return r, err
}

func readPublicRow(scanner pgx.Row) (Row, string, error) {
	var r Row
	var digest, publicDigest string
	var hidden bool
	if err := scanner.Scan(&r, &digest, &publicDigest, &hidden); err != nil {
		return Row{}, "", err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return Row{}, "", err
	}
	sum := sha256.Sum256(raw)
	if publicDigest != hex.EncodeToString(sum[:]) || (publicDigest != digest && (!r.Withdrawn || r.Text != "" || r.PublicURL != "" || r.AuthorHash != "")) {
		return Row{}, "", fmt.Errorf("checksum post %d tidak cocok", r.PostID)
	}
	r.PublicURL = pseudo.ExportURL(r.PublicURL)
	if hidden || r.Withdrawn {
		r.Withdrawn = true
		r.Text = ""
		r.PublicURL = ""
		r.AuthorHash = ""
	}
	return r, digest, nil
}

// Walk reads frozen records, checking their integrity before exposing the
// current public projection. Withdrawn posts retain their aggregate fields.
func Walk(ctx context.Context, pool *pgxpool.Pool, id int64, visit func(Row) error) error {
	m, err := Get(ctx, pool, id)
	if err != nil {
		return err
	}
	var topic int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(topic_run_id,0) FROM snapshots WHERE id=$1`, id).Scan(&topic); err != nil {
		return err
	}
	h := manifestHash(m, topic)
	rows, err := pool.Query(ctx, `SELECT r.payload,r.row_sha256,coalesce(r.public_sha256,r.row_sha256),p.availability IS DISTINCT FROM 'active' FROM snapshot_records r LEFT JOIN posts p ON p.post_pk=r.post_pk WHERE r.snapshot_id=$1 ORDER BY r.post_pk`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		r, digest, err := readPublicRow(rows)
		if err != nil {
			return err
		}
		fmt.Fprintln(h, digest)
		if err := visit(r); err != nil {
			return err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return fmt.Errorf("manifest snapshot %d tidak cocok", id)
	}
	if n != m.Count {
		return fmt.Errorf("jumlah baris %d berbeda dari manifest %d", n, m.Count)
	}
	return nil
}
