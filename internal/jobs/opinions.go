package jobs

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/gpuown"
	"github.com/opini-riset/opini/internal/llm"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"math"
	"time"
)

const OpinionRate = 6193 // post/jam pada bench SEA-LION E2B, M0b
const DefaultOpinionHours = 0.25

type OpinionArgs struct {
	Run   int64 `json:"run"`
	Batch int   `json:"batch"`
}

func (OpinionArgs) Kind() string { return "opinion_analysis" }
func (OpinionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueGPU, Priority: 4, MaxAttempts: 3}
}

// PlanOpinions menyimpan sampel dan job River dalam transaksi yang sama. Sampel
// kalibrasi diacak secara deterministik per scope sebelum memilih contoh isu/ragu.
func PlanOpinions(ctx context.Context, db *pgxpool.Pool, sid string, survey int64, model string) (int64, error) {
	if (sid == "") == (survey == 0) {
		return 0, errors.New("pilih satu sesi atau survei")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	scope := "session:" + sid
	hours := 0.05 // ringkasan sesi: maksimal delapan contoh
	var sess, sv any
	if sid != "" {
		sess = sid
	} else {
		scope = fmt.Sprintf("survey:%d", survey)
		sv = survey
		if err = tx.QueryRow(ctx, "SELECT coalesce(gpu_hours_budget,0.25)::float8 FROM surveys WHERE id=$1 FOR UPDATE", survey).Scan(&hours); err != nil {
			return 0, err
		}
	}
	if hours <= 0 || hours > 24 || math.IsNaN(hours) {
		return 0, errors.New("anggaran LLM harus lebih dari nol hingga 24 jam")
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,15))", scope); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, "SELECT id FROM llm_opinion_runs WHERE scope=$1 AND prompt_version=$2", scope, llm.OpinionVersion).Scan(&id)
	if err == nil {
		if err = resumeOpinionBatches(ctx, db, tx, id); err != nil {
			return 0, err
		}
		return id, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	budget := int64(hours * 3600000)
	if survey > 0 {
		var previous int64
		if err = tx.QueryRow(ctx, "SELECT coalesce(sum(charged_ms),0)::bigint FROM llm_opinion_runs WHERE survey_id=$1", survey).Scan(&previous); err != nil {
			return 0, err
		}
		budget -= previous
	}
	capacity := int(float64(budget) * OpinionRate / 3600000)
	if capacity < 1 {
		return 0, errors.New("anggaran survei habis")
	}
	if sid != "" {
		capacity = min(8, capacity)
	}
	err = tx.QueryRow(ctx, `INSERT INTO llm_opinion_runs(scope,session_id,survey_id,model,prompt_version,budget_ms) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, scope, sess, sv, model, llm.OpinionVersion, budget).Scan(&id)
	if err != nil {
		return 0, err
	}
	const members = `WITH members AS (SELECT DISTINCT ri.post_pk FROM collection_runs c JOIN run_items ri ON ri.run_id=c.id WHERE c.search_session_id=$1::uuid
 UNION ALL SELECT post_pk FROM survey_posts WHERE survey_id=$2::bigint AND inclusion_status='masuk'), corpus AS (SELECT p.post_pk,p.text,p.title FROM members JOIN posts p USING(post_pk) WHERE p.availability='active' AND concat_ws('',p.title,p.text)<>'') `
	var population int
	if err = tx.QueryRow(ctx, members+"SELECT count(*) FROM corpus", sess, sv).Scan(&population); err != nil {
		return 0, err
	}
	if population == 0 {
		return 0, errors.New("belum ada post berteks")
	}
	calibration := (population + 99) / 100
	if sid != "" {
		calibration = 0
	}
	if calibration > capacity {
		return 0, errors.New("anggaran belum cukup untuk sampel kalibrasi 1%")
	}
	_, err = tx.Exec(ctx, members+`,
 ranked AS (SELECT p.post_pk, md5($3||':'||p.post_pk::text) AS shuffle,
 i.issue_id,i.similarity,
 coalesce(l.score<0.6 OR (l.label='pos' AND concat_ws(' ',p.title,p.text) ~* '(korupsi|suap|🙃|🤡)'), false) AS uncertain
 FROM corpus p LEFT JOIN LATERAL (SELECT it.issue_id,pt.similarity FROM post_topics pt JOIN topic_runs tr ON tr.id=pt.topic_run_id AND tr.status='aktif'
 JOIN issue_topics it USING(topic_run_id,topic_id) JOIN issues i ON i.id=it.issue_id AND i.merged_into IS NULL AND NOT i.hidden
 WHERE pt.post_pk=p.post_pk AND (tr.survey_id=$2 OR tr.survey_id IS NULL) ORDER BY (tr.survey_id IS NOT NULL) DESC,pt.similarity DESC NULLS LAST,it.issue_id LIMIT 1) i ON true
 LEFT JOIN LATERAL (SELECT score,label FROM labels WHERE post_pk=p.post_pk AND task='sentiment' ORDER BY created_at DESC,model_id,model_version LIMIT 1) l ON true),
 indices AS (SELECT *,row_number() OVER(ORDER BY shuffle,post_pk) rnd,row_number() OVER(PARTITION BY issue_id ORDER BY similarity DESC NULLS LAST,post_pk) representative FROM ranked),
 candidates AS (SELECT *,CASE WHEN rnd<=$4 THEN 1 WHEN issue_id IS NOT NULL AND representative<=3 THEN 2 WHEN uncertain THEN 3 ELSE 4 END category FROM indices),
 chosen AS (SELECT * FROM candidates WHERE category<4 OR rnd<=8 ORDER BY category,CASE WHEN category=2 THEN representative END,shuffle,post_pk LIMIT $5),
 numbered AS (SELECT *,ntile(greatest(1,(SELECT (count(*)::int+9)/10 FROM chosen))) OVER(ORDER BY category,shuffle,post_pk) batch FROM chosen)
 INSERT INTO llm_opinions(run_id,post_pk,batch_no,reason)
 SELECT $6,post_pk,batch,CASE category WHEN 1 THEN 'kalibrasi' WHEN 2 THEN 'wakil_isu' WHEN 3 THEN 'ragu' ELSE 'contoh' END FROM numbered`, sess, sv, scope, calibration, capacity, id)
	if err != nil {
		return 0, fmt.Errorf("sampel opini: %w", err)
	}
	if _, err = tx.Exec(ctx, "UPDATE llm_opinion_runs SET population=$2 WHERE id=$1", id, population); err != nil {
		return 0, err
	}
	var batches int
	if err = tx.QueryRow(ctx, "SELECT max(batch_no) FROM llm_opinions WHERE run_id=$1", id).Scan(&batches); err != nil {
		return 0, err
	}
	client, err := river.NewClient(riverpgxv5.New(db), &river.Config{})
	if err != nil {
		return 0, err
	}
	ins := make([]river.InsertManyParams, batches)
	for i := range ins {
		ins[i] = river.InsertManyParams{Args: OpinionArgs{id, i + 1}}
	}
	if _, err = client.InsertManyTx(ctx, tx, ins); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// Permintaan ulang hanya menjadwalkan batch yang masih memiliki input aktif dan
// belum mempunyai pekerjaan aktif. Kunci lingkup di PlanOpinions menserialkan klik ulang.
func resumeOpinionBatches(ctx context.Context, db *pgxpool.Pool, tx pgx.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `UPDATE llm_opinions o SET completed_at=NULL,input_hash=NULL,stance=NULL,claim=NULL,demand=NULL,sarcasm=NULL
    FROM llm_opinion_inputs v WHERE o.run_id=$1 AND v.run_id=o.run_id AND v.post_pk=o.post_pk AND v.completed_at IS NOT NULL AND v.input_hash IS DISTINCT FROM v.content_hash`, id); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT v.batch_no FROM llm_opinion_inputs v JOIN llm_opinion_runs r ON r.id=v.run_id
    WHERE r.id=$1 AND r.charged_ms<r.budget_ms AND v.completed_at IS NULL AND NOT EXISTS
    (SELECT 1 FROM river_job j WHERE j.kind='opinion_analysis' AND j.state NOT IN ('completed','cancelled','discarded') AND j.args->>'run'=r.id::text AND j.args->>'batch'=v.batch_no::text)`, id)
	if err != nil {
		return err
	}
	batches, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil || len(batches) == 0 {
		return err
	}
	client, err := river.NewClient(riverpgxv5.New(db), &river.Config{})
	if err != nil {
		return err
	}
	jobs := make([]river.InsertManyParams, len(batches))
	for i, batch := range batches {
		jobs[i] = river.InsertManyParams{Args: OpinionArgs{id, batch}}
	}
	_, err = client.InsertManyTx(ctx, tx, jobs)
	return err
}

type opinionWorker struct {
	river.WorkerDefaults[OpinionArgs]
	db     *pgxpool.Pool
	client *llm.Client
	gate   GPUGate
	probe  gpuown.Probe
}

func (*opinionWorker) Timeout(*river.Job[OpinionArgs]) time.Duration { return 3 * time.Minute }
func (w *opinionWorker) Work(ctx context.Context, j *river.Job[OpinionArgs]) error {
	if w.gate == nil {
		return errors.New("koordinator GPU belum tersedia")
	}
	lease, err := w.gate.Acquire(ctx, gpuown.Request{Kind: gpuown.KindLLM, Priority: 4, NeedMB: 2400})
	if err != nil {
		if d, ok := gpuown.SnoozeFor(err, jobSnoozes(j.Metadata)); ok {
			return river.JobSnooze(d)
		}
		return err
	}
	defer lease.End()
	work, cancel := lease.Context(ctx)
	defer cancel()
	type sample struct {
		PK   int64
		Text string
		Hash []byte
	}
	rows, err := w.db.Query(work, `SELECT post_pk,concat_ws(' ',title,text),content_hash FROM llm_opinion_inputs
 WHERE run_id=$1 AND batch_no=$2 AND completed_at IS NULL ORDER BY post_pk`, j.Args.Run, j.Args.Batch)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sample])
	if err != nil || len(items) == 0 {
		return err
	}
	// Bayar batas maksimum percobaan sebelum memanggil Ollama. Pada crash biaya
	// tetap tersimpan. Pada respons atau pembatalan, kembalikan sisa waktu.
	if w.probe != nil {
		v, e := w.probe(work)
		if e != nil {
			return river.JobSnooze(time.Minute)
		}
		models, e := w.client.Ps(work)
		if e != nil {
			return e
		}
		var selected string
		if e = w.db.QueryRow(work, "SELECT model FROM llm_opinion_runs WHERE id=$1", j.Args.Run).Scan(&selected); e != nil {
			return e
		}
		need := 2400
		for _, m := range models {
			if m.Name == selected && m.SizeVRAM > 0 {
				need = 200
			}
		}
		if e = gpuown.CheckFit(v, need, gpuown.BudgetFromEnv(), gpuown.DefaultReserveMB); e != nil {
			return river.JobSnooze(time.Minute)
		}
	}
	var reserved int64
	var model string
	reserveTx, err := w.db.Begin(work)
	if err != nil {
		return err
	}
	defer reserveTx.Rollback(work)
	// Kunci satu survei lintas versi prompt sebelum membaca total biaya. Sisa anggaran
	// dari run sebelumnya dapat dipakai kembali tanpa melampaui batas bersama.
	if _, err = reserveTx.Exec(work, "SELECT s.id FROM surveys s JOIN llm_opinion_runs r ON r.survey_id=s.id WHERE r.id=$1 FOR UPDATE OF s", j.Args.Run); err != nil {
		return err
	}
	err = reserveTx.QueryRow(work, `WITH locked AS (SELECT r.id,greatest(0,least(90000,r.budget_ms-r.charged_ms,
 coalesce((SELECT (coalesce(s.gpu_hours_budget,0.25)*3600000)::bigint - (SELECT coalesce(sum(q.charged_ms),0) FROM llm_opinion_runs q WHERE q.survey_id=s.id) FROM surveys s WHERE s.id=r.survey_id),r.budget_ms-r.charged_ms)))::bigint reserve
 FROM llm_opinion_runs r WHERE r.id=$1 FOR UPDATE)
 UPDATE llm_opinion_runs r SET charged_ms=charged_ms+locked.reserve FROM locked WHERE r.id=locked.id RETURNING locked.reserve,r.model`, j.Args.Run).Scan(&reserved, &model)
	if err == nil {
		err = reserveTx.Commit(work)
	}
	if err != nil {
		return err
	}
	if reserved <= 0 {
		return nil
	}
	start := time.Now()
	bounded, end := context.WithTimeout(work, time.Duration(reserved)*time.Millisecond)
	defer end()
	texts := make([]string, len(items))
	for i, v := range items {
		texts[i] = v.Text
	}
	opinions, inferErr := w.client.Opinions(bounded, model, texts)
	used := min(reserved, max(int64(1), time.Since(start).Milliseconds()))
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	tx, err := w.db.Begin(finish)
	if err != nil {
		return err
	}
	defer tx.Rollback(finish)
	if _, err = tx.Exec(finish, "UPDATE llm_opinion_runs SET charged_ms=charged_ms-$2 WHERE id=$1", j.Args.Run, reserved-used); err != nil {
		return err
	}
	if inferErr == nil {
		for i, x := range opinions {
			_, err = tx.Exec(finish, `UPDATE llm_opinions o SET stance=$3,claim=$4,demand=$5,sarcasm=$6,completed_at=now(),input_hash=$7 FROM llm_opinion_inputs v WHERE v.run_id=o.run_id AND v.post_pk=o.post_pk AND o.run_id=$1 AND o.post_pk=$2 AND v.content_hash IS NOT DISTINCT FROM $7`, j.Args.Run, items[i].PK, x.Stance, x.Claim, x.Demand, x.Sarcasm, items[i].Hash)
			if err != nil {
				return err
			}
		}
	}
	if err = tx.Commit(finish); err != nil {
		return err
	}
	if work.Err() != nil && ctx.Err() == nil {
		return river.JobSnooze(time.Minute)
	}
	return inferErr
}
