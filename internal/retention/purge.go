package retention

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/snapshot"
)

var scopePattern = regexp.MustCompile(`^(survey:[1-9][0-9]{0,17}|session:[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12})$`)

func validScope(scope string) bool { return scopePattern.MatchString(scope) }
func Shred(ctx context.Context, p *pgxpool.Pool, dir, scope string) error {
	if !validScope(scope) {
		return errors.New("scope tidak sah")
	}
	tx, err := locked(ctx, p)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var found bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM scope_keys WHERE scope_id=$1)", scope).Scan(&found); err != nil {
		return err
	}
	if !found {
		return pgx.ErrNoRows
	}
	e := entry{Version: 1, Shred: true, Scope: scope}
	if err := saveEvent(ctx, tx, dir, e); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const digestSQL = "sha256(convert_to(platform||':'||native_id,'UTF8'))"

func collectPosts(ctx context.Context, tx pgx.Tx, e *entry) error {
	// Existing posts belonging to an unexpired survey keep their independent basis
	// after expiry of this survey. Explicit author takedown applies globally.
	rows, err := tx.Query(ctx, `WITH RECURSIVE selected(pk) AS (
 SELECT p.post_pk FROM posts p WHERE ($1::bigint>0 AND p.post_pk IN (SELECT post_pk FROM survey_posts WHERE survey_id=$1)
 AND NOT EXISTS(SELECT 1 FROM survey_posts sp JOIN surveys s ON s.id=sp.survey_id WHERE sp.post_pk=p.post_pk AND s.id<>$1 AND s.retention_processed_at IS NULL))
 OR ($2<>'' AND p.author_pk IN(SELECT author_pk FROM authors_private WHERE platform=$2 AND handle_lookup=decode($3,'hex')))
 UNION SELECT m.transcript_post_pk FROM media m JOIN selected x ON x.pk=m.post_pk WHERE m.transcript_post_pk IS NOT NULL
 ) SELECT post_pk,encode(`+digestSQL+`,'hex') FROM posts WHERE post_pk IN(SELECT pk FROM selected) ORDER BY post_pk`, e.Survey, e.Platform, e.Lookup)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pk int64
		var d string
		if err := rows.Scan(&pk, &d); err != nil {
			return err
		}
		e.Posts = append(e.Posts, pk)
		e.Digests = append(e.Digests, d)
	}
	return rows.Err()
}
func DeleteAuthor(ctx context.Context, p *pgxpool.Pool, dir, scope, hash string) (int, error) {
	b, err := hex.DecodeString(hash)
	if err != nil || len(b) != 32 || (!strings.HasPrefix(scope, "survey:") && !strings.HasPrefix(scope, "session:")) {
		return 0, errors.New("scope atau author-hash tidak sah")
	}
	tx, err := locked(ctx, p)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	e := entry{Version: 1}
	err = tx.QueryRow(ctx, `SELECT a.platform,encode(a.handle_lookup,'hex') FROM survey_authors s JOIN authors_private a USING(author_pk) WHERE s.scope_id=$1 AND s.author_hash=$2`, scope, b).Scan(&e.Platform, &e.Lookup)
	if err != nil {
		return 0, err
	}
	return execute(ctx, tx, dir, e)
}
func Expire(ctx context.Context, p *pgxpool.Pool, dir string) (int, error) {
	total := 0
	for {
		tx, err := locked(ctx, p)
		if err != nil {
			return total, err
		}
		e := entry{Version: 1}
		err = tx.QueryRow(ctx, "SELECT id FROM surveys WHERE retention_until < current_date AND retention_processed_at IS NULL ORDER BY id LIMIT 1 FOR UPDATE").Scan(&e.Survey)
		if errors.Is(err, pgx.ErrNoRows) {
			tx.Rollback(ctx)
			return total, nil
		}
		if err != nil {
			tx.Rollback(ctx)
			return total, err
		}
		e.Scope = "survey:" + strconv.FormatInt(e.Survey, 10)
		_, err = execute(ctx, tx, dir, e)
		tx.Rollback(ctx)
		if err != nil {
			return total, err
		}
		total++
	}
}
func execute(ctx context.Context, tx pgx.Tx, dir string, e entry) (int, error) {
	if err := collectPosts(ctx, tx, &e); err != nil {
		return 0, err
	}
	if err := saveEvent(ctx, tx, dir, e); err != nil {
		return 0, err
	}
	return len(e.Posts), tx.Commit(ctx)
}
func dropUncitedArchives(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `WITH dropped AS (DELETE FROM archives a USING posts p WHERE a.post_pk=p.post_pk AND a.file_key IS NOT NULL AND NOT `+validCitation+` RETURNING a.local_path)
 INSERT INTO removal_queue SELECT 'archive',local_path FROM dropped ON CONFLICT DO NOTHING`)
	return err
}
func apply(ctx context.Context, tx pgx.Tx, e entry) error {
	if e.Shred {
		if err := pseudo.DestroyScope(ctx, tx, e.Scope); err != nil {
			return err
		}
		if strings.HasPrefix(e.Scope, "survey:") {
			id, _ := strconv.ParseInt(strings.TrimPrefix(e.Scope, "survey:"), 10, 64)
			if _, err := tx.Exec(ctx, "CREATE TEMP TABLE IF NOT EXISTS removal_posts(pk bigint PRIMARY KEY) ON COMMIT DROP"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "TRUNCATE removal_posts"); err != nil {
				return err
			}
			if err := snapshot.PurgeEvidence(ctx, tx, id); err != nil {
				return err
			}
			if err := dropUncitedArchives(ctx, tx); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM coordination WHERE survey_id=$1", id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "INSERT INTO removal_queue SELECT 'exports',a.detail->>'name' FROM audit_log a JOIN snapshots s ON s.id::text=a.target WHERE a.action='export.managed' AND s.survey_id=$1 ON CONFLICT DO NOTHING", id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "INSERT INTO removal_queue SELECT 'exports','opini-snapshot-'||s.id||'.zip' FROM snapshots s WHERE s.survey_id=$1 ON CONFLICT DO NOTHING", id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE brief_lines SET quote='',claim='Bukti ditarik dari sumber.',detail='',checked=false,reason='Kunci scope dimusnahkan' WHERE tag='p' AND brief_id IN(SELECT b.id FROM briefs b JOIN snapshots s ON b.snapshot_id=s.id WHERE s.survey_id=$1)", id); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "INSERT INTO audit_log(action,target) VALUES('retention.shred',$1)", e.Scope)
		return err
	}
	// On restore the backup may contain additional author posts absent at takedown.
	if err := collectPosts(ctx, tx, &e); err != nil {
		return err
	}
	for _, q := range []string{
		`CREATE TEMP TABLE IF NOT EXISTS removal_posts(pk bigint PRIMARY KEY) ON COMMIT DROP`,
		`TRUNCATE removal_posts`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			return err
		}
	}
	// A restored branch may reuse a numerical PK. Match the durable source identity
	// first; use the historical PK only for an orphaned frozen record.
	if _, err := tx.Exec(ctx, `WITH recorded AS(SELECT pk,decode(d,'hex') AS source FROM unnest($1::bigint[],$2::text[]) x(pk,d))
 INSERT INTO removal_posts SELECT p.post_pk FROM posts p JOIN recorded r ON r.source=`+digestSQL+`
 UNION SELECT r.pk FROM recorded r WHERE NOT EXISTS(SELECT 1 FROM posts p WHERE p.post_pk=r.pk)
 ON CONFLICT DO NOTHING`, e.Posts, e.Digests); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO revoked_posts SELECT decode(d,'hex') FROM unnest($1::text[]) d ON CONFLICT DO NOTHING", e.Digests); err != nil {
		return err
	}
	if e.Platform != "" {
		if _, err := tx.Exec(ctx, "INSERT INTO revoked_authors VALUES($1,decode($2,'hex')) ON CONFLICT DO NOTHING", e.Platform, e.Lookup); err != nil {
			return err
		}
	}
	if err := snapshot.PurgeEvidence(ctx, tx, e.Survey); err != nil {
		return err
	}
	if err := dropUncitedArchives(ctx, tx); err != nil {
		return err
	}
	for _, q := range []string{
		`INSERT INTO removal_queue SELECT 'archive',a.local_path FROM archives a JOIN removal_posts r ON a.post_pk=r.pk ON CONFLICT DO NOTHING`,
		`INSERT INTO removal_queue SELECT 'raw',p.raw_ref FROM posts p JOIN removal_posts r ON r.pk=p.post_pk WHERE nullif(p.raw_ref,'') IS NOT NULL ON CONFLICT DO NOTHING`,
		`INSERT INTO removal_queue SELECT 'media',m.local_path FROM media m JOIN removal_posts r ON r.pk=m.post_pk WHERE nullif(m.local_path,'') IS NOT NULL ON CONFLICT DO NOTHING`,
		`INSERT INTO removal_queue SELECT 'thumbs',left(p.image_hash,2)||'/'||p.image_hash||'.jpg' FROM posts p JOIN removal_posts r ON r.pk=p.post_pk WHERE p.image_hash ~ '^[0-9a-f]{64}$' AND NOT EXISTS(SELECT 1 FROM posts other WHERE other.image_hash=p.image_hash AND other.post_pk NOT IN(SELECT pk FROM removal_posts)) ON CONFLICT DO NOTHING`,
		`DELETE FROM img_cache i WHERE EXISTS(SELECT 1 FROM removal_queue WHERE kind='thumbs' AND name=left(i.hash,2)||'/'||i.hash||'.jpg')`,
		`UPDATE topics t SET keywords='{}',label='Topik dengan bukti ditarik',centroid=NULL WHERE EXISTS(SELECT 1 FROM post_topics pt JOIN removal_posts r ON r.pk=pt.post_pk WHERE pt.topic_run_id=t.topic_run_id AND pt.topic_id=t.topic_id)`,
		`UPDATE issues i SET judul='Isu dengan bukti ditarik',deskripsi='' WHERE EXISTS(SELECT 1 FROM issue_topics it JOIN post_topics pt USING(topic_run_id,topic_id) JOIN removal_posts r ON r.pk=pt.post_pk WHERE it.issue_id=i.id)`,
		`DELETE FROM claims WHERE id IN(SELECT claim_id FROM claim_evidence WHERE post_pk IN(SELECT pk FROM removal_posts))`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`INSERT INTO removal_queue SELECT 'ls',CASE WHEN b.ls_project_id IS NULL THEN ls_task_id::text ELSE concat_ws('/',b.ls_project_id,b.batch_id,v.post_pk) END FROM validation_samples v LEFT JOIN validation_batches b USING(batch_id) WHERE (ls_task_id IS NOT NULL OR b.ls_project_id IS NOT NULL) AND (post_pk IN(SELECT pk FROM removal_posts) OR b.survey_id=$1) ON CONFLICT DO NOTHING`,
		`INSERT INTO removal_queue SELECT 'exports',a.detail->>'name' FROM audit_log a JOIN snapshots s ON s.id::text=a.target WHERE a.action='export.managed' AND (s.survey_id=$1 OR EXISTS(SELECT 1 FROM snapshot_records r JOIN removal_posts p ON r.post_pk=p.pk WHERE r.snapshot_id=s.id)) ON CONFLICT DO NOTHING`,
		`INSERT INTO removal_queue SELECT 'exports','opini-snapshot-'||s.id||'.zip' FROM snapshots s WHERE s.survey_id=$1 OR EXISTS(SELECT 1 FROM snapshot_records r JOIN removal_posts p ON r.post_pk=p.pk WHERE r.snapshot_id=s.id) ON CONFLICT DO NOTHING`,
		`UPDATE brief_lines l SET claim='Bukti ditarik dari sumber.',quote='',detail='',reason='Bukti ditarik',checked=false WHERE tag='p' AND (l.ref IN(SELECT pk::text FROM removal_posts) OR l.brief_id IN(SELECT b.id FROM briefs b JOIN snapshots s ON s.id=b.snapshot_id WHERE s.survey_id=$1))`,
		`UPDATE brief_citations c SET lulus=false,alasan='Bukti ditarik' WHERE tag='p' AND (c.ref IN(SELECT pk::text FROM removal_posts) OR c.brief_id IN(SELECT b.id FROM briefs b JOIN snapshots s ON s.id=b.snapshot_id WHERE s.survey_id=$1))`,
	} {
		if _, err := tx.Exec(ctx, q, e.Survey); err != nil {
			return err
		}
	}
	if e.Survey > 0 {
		if err := pseudo.DestroyScope(ctx, tx, e.Scope); err != nil {
			return err
		}
		for _, q := range []string{
			`UPDATE surveys SET status='arsip',retention_processed_at=coalesce(retention_processed_at,now()) WHERE id=$1`,
			`DELETE FROM survey_posts WHERE survey_id=$1`,
			`DELETE FROM issues WHERE survey_id=$1`,
			`DELETE FROM post_topics WHERE topic_run_id IN(SELECT id FROM topic_runs WHERE survey_id=$1)`,
			`DELETE FROM topics WHERE topic_run_id IN(SELECT id FROM topic_runs WHERE survey_id=$1)`,
			`UPDATE topic_runs SET status='arsip' WHERE survey_id=$1`,
			`DELETE FROM llm_opinion_runs WHERE survey_id=$1`,
			`DELETE FROM validation_batches WHERE survey_id=$1`,
			`DELETE FROM memos WHERE survey_id=$1`,
			`DELETE FROM claims WHERE issue_id IN(SELECT id FROM issues WHERE survey_id=$1)`,
			`DELETE FROM run_items WHERE run_id IN(SELECT id FROM collection_runs WHERE survey_id=$1)`,
		} {
			if _, err := tx.Exec(ctx, q, e.Survey); err != nil {
				return err
			}
		}
	}
	// Restrict orphan cleanup to authors actually touched by this operation.
	if _, err := tx.Exec(ctx, "CREATE TEMP TABLE IF NOT EXISTS removal_authors(pk bigint PRIMARY KEY) ON COMMIT DROP"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO removal_authors SELECT DISTINCT author_pk FROM posts WHERE post_pk IN(SELECT pk FROM removal_posts) AND author_pk IS NOT NULL ON CONFLICT DO NOTHING"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM posts WHERE post_pk IN(SELECT pk FROM removal_posts)"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM authors_private a WHERE (a.platform=$1 AND a.handle_lookup=decode($2,'hex')) OR (a.author_pk IN(SELECT pk FROM removal_authors) AND NOT EXISTS(SELECT 1 FROM posts p WHERE p.author_pk=a.author_pk))", e.Platform, e.Lookup); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "INSERT INTO audit_log(action,target) VALUES('retention.applied',$1)", fmt.Sprintf("%d post", len(e.Posts)))
	return err
}
