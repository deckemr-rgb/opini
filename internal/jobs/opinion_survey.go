package jobs

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/opini-riset/opini/internal/pseudo"
	"math"
	"strings"
)

func ValidateOpinionHours(hours float64) error {
	if math.IsNaN(hours) || math.IsInf(hours, 0) || hours < 0.01 || hours > 24 || math.Abs(hours*100-math.Round(hours*100)) > 0.000001 {
		return errors.New("anggaran GPU harus 0,01–24 jam, maksimal dua desimal")
	}
	return nil
}
func CreateBudgetSurvey(ctx context.Context, db *pgxpool.Pool, title, description string, hours float64) (int64, error) {
	if err := ValidateOpinionHours(hours); err != nil {
		return 0, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, errors.New("judul survei wajib")
	}
	var id int64
	err := db.QueryRow(ctx, "INSERT INTO surveys(title,description,status,gpu_hours_budget) VALUES ($1,$2,'aktif',$3) RETURNING id", title, description, hours).Scan(&id)
	return id, err
}

// PromoteOpinionSurvey mengunci sesi sebelum membuat survei agar permintaan ulang mendapatkan survei yang sama.
func PromoteOpinionSurvey(ctx context.Context, db *pgxpool.Pool, keys *pseudo.Keys, sid string, uid int64, hours float64) (int64, error) {
	if err := ValidateOpinionHours(hours); err != nil {
		return 0, err
	}
	if keys == nil {
		return 0, errors.New("kunci lingkup belum tersedia")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var existing *int64
	var status string
	if err = tx.QueryRow(ctx, "SELECT promoted_survey_id,status FROM search_sessions WHERE id=$1 FOR UPDATE", sid).Scan(&existing, &status); err != nil {
		return 0, err
	}
	if existing != nil {
		return *existing, nil
	}
	if status == "berjalan" {
		return 0, errors.New("tunggu pencarian selesai sebelum menyimpan survei")
	}
	var id int64
	if err = tx.QueryRow(ctx, `INSERT INTO surveys(title,since,until,channels,targets,status,created_by,gpu_hours_budget) SELECT query,since,until,channels,targets,'aktif',$2,$3 FROM search_sessions WHERE id=$1 RETURNING id`, sid, uid, hours).Scan(&id); err != nil {
		return 0, err
	}
	if _, err = addSessionMembers(ctx, tx, keys, id, []string{sid}, []string{}); err != nil {
		return 0, fmt.Errorf("promosi sesi: %w", err)
	}
	return id, tx.Commit(ctx)
}
