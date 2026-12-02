// Package store: koneksi pgx + migrasi goose ter-embed.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	pgxvec "github.com/pgvector/pgvector-go/pgx"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var Migrations embed.FS

// Open membuat pool pgx dan mendaftarkan tipe pgvector di AfterConnect.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse db url: %w", err)
	}
	cfg.MaxConns = 16
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		// Tipe vector/halfvec hanya ada setelah migrasi; abaikan bila extension belum dibuat.
		if err := pgxvec.RegisterTypes(ctx, c); err != nil {
			return nil
		}
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("buka pool: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return pool, nil
}

func gooseDB(url string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse db url: %w", err)
	}
	db := stdlib.OpenDB(*cfg)
	goose.SetBaseFS(Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// MigrateUp menjalankan semua migrasi.
func MigrateUp(ctx context.Context, url string) error {
	db, err := gooseDB(url)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := goose.UpContext(ctx, db, "migrations"); err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	return nil
}

// MigrateDownTo menurunkan skema ke versi v (0 = kosong). HANYA untuk DB uji / dengan persetujuan.
func MigrateDownTo(ctx context.Context, url string, v int64) error {
	db, err := gooseDB(url)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := goose.DownToContext(ctx, db, "migrations", v); err != nil {
		return fmt.Errorf("goose down-to %d: %w", v, err)
	}
	return nil
}

// LatestVersion nomor goose terbesar di antara migrasi ter-embed (awalan angka nama berkas). Nomor tidak harus
// berurutan: cabang paralel memakai nomor sementara (mis. 0090_*) sebelum dinomori ulang.
func LatestVersion() (int64, error) {
	m, err := fs.Glob(Migrations, "migrations/*.sql")
	if err != nil {
		return 0, err
	}
	var maks int64
	for _, p := range m {
		base := path.Base(p)
		num, _, ok := strings.Cut(base, "_")
		v, err := strconv.ParseInt(num, 10, 64)
		if !ok || err != nil {
			return 0, fmt.Errorf("nama migrasi tanpa awalan nomor: %s", base)
		}
		maks = max(maks, v)
	}
	if maks == 0 {
		return 0, fmt.Errorf("tidak ada migrasi ter-embed")
	}
	return maks, nil
}

// Version mengembalikan versi migrasi saat ini.
func Version(ctx context.Context, url string) (int64, error) {
	db, err := gooseDB(url)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	return goose.GetDBVersionContext(ctx, db)
}
