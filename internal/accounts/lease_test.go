package accounts

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func TestValidateGenericSecret(t *testing.T) {
	if _, err := ValidateGenericSecret("telegram", []byte("x")); err == nil {
		t.Fatal("telegram bukan generik")
	}
	if _, err := ValidateGenericSecret("x", []byte("  \n")); err == nil {
		t.Fatal("kosong mestinya ditolak")
	}
	if _, err := ValidateGenericSecret("x", []byte{0xff, 0xfe, 'a'}); err == nil {
		t.Fatal("bukan UTF-8 mestinya ditolak")
	}
	if _, err := ValidateGenericSecret("x", bytes.Repeat([]byte("a"), MaxGenericSecret+1)); err == nil {
		t.Fatal("terlalu besar mestinya ditolak")
	}
	miss, err := ValidateGenericSecret("x", []byte(`auth_token=RAHASIA; ct0=abc`))
	if err != nil || len(miss) != 0 {
		t.Fatalf("x lengkap: %v %v", miss, err)
	}
	miss, err = ValidateGenericSecret("instagram", []byte(`{"cookies":{"csrftoken":"RAHASIA"}}`))
	if err != nil || len(miss) != 1 || miss[0] != "sessionid" {
		t.Fatalf("instagram tanpa sessionid: %v %v", miss, err)
	}
}

func TestLeasePoolGenerik(t *testing.T) {
	url := testpg.Start(t)
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := New(pool, testKeys(t))

	if _, err := s.Lease(ctx, "x", time.Minute); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("tanpa akun: %v", err)
	}
	if _, ok, err := s.NextAvailable(ctx, "x"); ok || err != nil {
		t.Fatalf("NextAvailable tanpa akun: %v %v", ok, err)
	}
	id1, _, err := s.Upsert(ctx, "x", "a1", []byte("auth_token=SATU; ct0=1"))
	if err != nil {
		t.Fatal(err)
	}
	id2, _, err := s.Upsert(ctx, "x", "a2", []byte("auth_token=DUA; ct0=2"))
	if err != nil {
		t.Fatal(err)
	}
	var enc []byte
	if err := pool.QueryRow(ctx, `SELECT secret_enc FROM accounts WHERE id=$1`, id1).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("SATU")) {
		t.Fatal("rahasia tersimpan polos")
	}

	// dua lease paralel → dua akun berbeda (SKIP LOCKED + leased_until), lease ketiga → tidak ada akun
	var wg sync.WaitGroup
	leases := make([]*Lease, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			leases[i], errs[i] = s.Lease(ctx, "x", time.Minute)
		}()
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || leases[0].ID == leases[1].ID {
		t.Fatalf("lease paralel: %v %v", errs, leases)
	}
	for _, l := range leases {
		want := map[int64]string{id1: "auth_token=SATU; ct0=1", id2: "auth_token=DUA; ct0=2"}[l.ID]
		if string(l.Secret) != want || l.Token == "" {
			t.Fatalf("rahasia lease %d salah", l.ID)
		}
	}
	if _, err := s.Lease(ctx, "x", time.Minute); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("semua dipinjam: %v", err)
	}
	if at, ok, err := s.NextAvailable(ctx, "x"); !ok || err != nil || time.Until(at) < 30*time.Second {
		t.Fatalf("NextAvailable saat dipinjam: %v %v %v", at, ok, err)
	}
	// platform lain tidak terpengaruh
	if _, err := s.Lease(ctx, "tiktok", time.Minute); !errors.Is(err, ErrNoAccount) {
		t.Fatal("tiktok tanpa akun")
	}

	byID := map[int64]*Lease{leases[0].ID: leases[0], leases[1].ID: leases[1]}
	// a1 rate limit → cooldown; a2 sukses → aktif
	if err := s.Release(ctx, byID[id1], Outcome{Status: StatusCooldown, Until: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, byID[id2], Outcome{Status: StatusAktif}); err != nil {
		t.Fatal(err)
	}
	// token lama tidak bisa melepas lagi / mengubah status
	if err := s.Release(ctx, byID[id1], Outcome{Status: StatusBanned}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List(ctx, "x")
	st := map[string]string{}
	for _, a := range list {
		st[a.Label] = a.Status
	}
	if st["a1"] != StatusCooldown || st["a2"] != StatusAktif {
		t.Fatalf("status setelah lepas: %v", st)
	}
	// a1 jeda → hanya a2 yang bisa dipinjam
	l, err := s.Lease(ctx, "x", time.Minute)
	if err != nil || l.ID != id2 {
		t.Fatalf("lease saat a1 jeda: %v %v", l, err)
	}
	// login ulang a2 di tengah lease → status checkpoint dari run lama tidak menimpa, lease tetap dilepas
	if _, _, err := s.Upsert(ctx, "x", "a2", []byte("auth_token=BARU; ct0=3")); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, l, Outcome{Status: StatusCheckpoint}); err != nil {
		t.Fatal(err)
	}
	var status string
	var leased *time.Time
	if err := pool.QueryRow(ctx, `SELECT status, leased_until FROM accounts WHERE id=$1`, id2).Scan(&status, &leased); err != nil {
		t.Fatal(err)
	}
	if status != StatusAktif || leased != nil {
		t.Fatalf("login ulang ditimpa: status=%s leased=%v", status, leased)
	}
	// lease kedaluwarsa (proses mati) → akun bisa dipinjam lagi
	l, err = s.Lease(ctx, "x", time.Minute)
	if err != nil || l.ID != id2 {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE accounts SET leased_until = now() - interval '1 second' WHERE id=$1`, id2); err != nil {
		t.Fatal(err)
	}
	l2, err := s.Lease(ctx, "x", time.Minute)
	if err != nil || l2.ID != id2 || l2.Token == l.Token {
		t.Fatalf("lease kedaluwarsa: %v %v", l2, err)
	}
	// pemegang lama tidak bisa melepas lease baru
	_ = s.Release(ctx, l, Outcome{Status: StatusBanned})
	if err := pool.QueryRow(ctx, `SELECT status, leased_until FROM accounts WHERE id=$1`, id2).Scan(&status, &leased); err != nil {
		t.Fatal(err)
	}
	if status != StatusAktif || leased == nil {
		t.Fatalf("token lama melepas lease baru: %s %v", status, leased)
	}
	// akun nonaktif/banned tidak dipinjam
	if err := s.Release(ctx, l2, Outcome{Status: StatusBanned}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE accounts SET cooldown_until = now() - interval '1 second' WHERE id=$1`, id1); err != nil {
		t.Fatal(err)
	}
	l, err = s.Lease(ctx, "x", time.Minute)
	if err != nil || l.ID != id1 {
		t.Fatalf("cooldown usai → a1 bisa dipinjam: %v %v", l, err)
	}
	if _, err := s.Lease(ctx, "x", time.Minute); !errors.Is(err, ErrNoAccount) {
		t.Fatal("a2 banned tidak boleh dipinjam")
	}
}
