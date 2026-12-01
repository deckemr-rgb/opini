package accounts

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/pseudo"
	"github.com/opini-riset/opini/internal/store"
	"github.com/opini-riset/opini/internal/testpg"
)

func testKeys(t *testing.T) *pseudo.Keys {
	t.Helper()
	k, err := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSessionSealRoundtrip(t *testing.T) {
	s := New(nil, testKeys(t))
	sec := TelegramSecret{APIID: 123456, APIHash: "0123456789abcdef0123456789abcdef", Session: []byte(`{"Version":1,"Data":{"AuthKey":"AAAA"}}`)}
	plain, err := MarshalTelegram(sec)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := s.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte(sec.APIHash)) || bytes.Contains(ct, []byte("AuthKey")) {
		t.Fatal("ciphertext memuat plaintext")
	}
	ct2, _ := s.Seal(plain)
	if bytes.Equal(ct, ct2) {
		t.Fatal("nonce harus acak (ciphertext sama)")
	}
	got, err := s.Open(ct)
	if err != nil {
		t.Fatal(err)
	}
	back, err := UnmarshalTelegram(got)
	if err != nil {
		t.Fatal(err)
	}
	if back.APIID != sec.APIID || back.APIHash != sec.APIHash || !bytes.Equal(back.Session, sec.Session) {
		t.Fatalf("roundtrip berbeda: %+v", back.APIID)
	}
	// kunci salah / data diubah → gagal
	other, _ := pseudo.NewKeys(base64.StdEncoding.EncodeToString([]byte("ffffffffffffffffffffffffffffffff")))
	if _, err := New(nil, other).Open(ct); err == nil {
		t.Fatal("kunci lain harus gagal dekripsi")
	}
	ct[len(ct)-1] ^= 1
	if _, err := s.Open(ct); err == nil {
		t.Fatal("ciphertext diubah harus gagal")
	}
	if _, err := New(nil, nil).Seal(plain); err == nil {
		t.Fatal("tanpa kunci harus galat")
	}
	if _, err := UnmarshalTelegram([]byte(`{"api_id":0}`)); err == nil {
		t.Fatal("rahasia tidak lengkap harus galat")
	}
}

func TestNormalizeUsername(t *testing.T) {
	ok := map[string]string{
		"@KompasTV": "kompastv", "kompastv": "kompastv", "https://t.me/kompastv": "kompastv",
		"t.me/s/kompastv": "kompastv", "https://t.me/kompastv/123": "kompastv", " cnn_indonesia ": "cnn_indonesia",
	}
	for in, want := range ok {
		got, err := NormalizeUsername(in)
		if err != nil || got != want {
			t.Errorf("%q → %q, %v (mau %q)", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ab", "1abc", "nama-strip", "a'; drop table x;--", "https://t.me/+AbCdEf"} {
		if _, err := NormalizeUsername(bad); err == nil {
			t.Errorf("%q harus ditolak", bad)
		}
	}
}

func TestStoreDB(t *testing.T) {
	url := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := New(pool, testKeys(t))

	if ready, msg, err := TelegramReadiness(ctx, pool); err != nil || ready || msg != MsgTelegramNoAccount {
		t.Fatalf("kosong: %v %q %v", ready, msg, err)
	}
	if _, err := s.Acquire(ctx, "telegram"); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("acquire kosong: %v", err)
	}
	plain, _ := MarshalTelegram(TelegramSecret{APIID: 1, APIHash: "rahasia-sekali-0123", Session: []byte("sesi")})
	id, ins, err := s.Upsert(ctx, "telegram", "riset1", plain)
	if err != nil || !ins {
		t.Fatalf("upsert: %v %v", ins, err)
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT secret_enc FROM accounts WHERE id=$1`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("rahasia-sekali")) || bytes.Contains(raw, []byte("sesi")) {
		t.Fatal("secret_enc tersimpan plaintext")
	}
	if ready, msg, _ := TelegramReadiness(ctx, pool); ready || msg != MsgTelegramNoChannels {
		t.Fatalf("akun tanpa kanal: %v %q", ready, msg)
	}
	if ins, err := s.AddChannel(ctx, "@KanalUji"); err != nil || !ins {
		t.Fatalf("add channel: %v %v", ins, err)
	}
	if ins, _ := s.AddChannel(ctx, "kanaluji"); ins {
		t.Fatal("kanal ganda harus upsert")
	}
	if ready, _, _ := TelegramReadiness(ctx, pool); !ready {
		t.Fatal("akun + kanal harus siap")
	}
	l, err := s.Acquire(ctx, "telegram")
	if err != nil || l.ID != id || !bytes.Equal(l.Secret, plain) {
		t.Fatalf("acquire: %v", err)
	}
	// login ulang label sama → baris sama, status pulih
	if err := s.SetStatus(ctx, id, StatusCheckpoint, nil); err != nil {
		t.Fatal(err)
	}
	if ready, _, _ := TelegramReadiness(ctx, pool); ready {
		t.Fatal("akun checkpoint tidak boleh siap")
	}
	id2, ins, err := s.Upsert(ctx, "telegram", "riset1", plain)
	if err != nil || ins || id2 != id {
		t.Fatalf("upsert ulang: %d %v %v", id2, ins, err)
	}
	// cooldown lewat → siap; cooldown berjalan → tidak
	past, future := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	_ = s.SetStatus(ctx, id, StatusCooldown, &future)
	if ok, _ := s.HasActive(ctx, "telegram"); ok {
		t.Fatal("cooldown berjalan tidak boleh aktif")
	}
	_ = s.SetStatus(ctx, id, StatusCooldown, &past)
	if ok, _ := s.HasActive(ctx, "telegram"); !ok {
		t.Fatal("cooldown lewat harus aktif")
	}
	list, err := s.List(ctx, "telegram")
	if err != nil || len(list) != 1 || list[0].Label != "riset1" {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := s.SaveResolved(ctx, "kanaluji", id, 99, 1234, "Kanal Uji"); err != nil {
		t.Fatal(err)
	}
	chans, err := s.Channels(ctx, true)
	if err != nil || len(chans) != 1 || chans[0].ChannelID != 99 || chans[0].Title != "Kanal Uji" {
		t.Fatalf("channels: %+v %v", chans, err)
	}
	// R2 minor #3: kanal yang ditolak (supergrup) dinonaktifkan + alasan; channel add mengaktifkan & membersihkan galat
	if err := s.DisableChannel(ctx, "kanaluji", "dinonaktifkan otomatis: bukan kanal siaran"); err != nil {
		t.Fatal(err)
	}
	if act, _ := s.Channels(ctx, true); len(act) != 0 {
		t.Fatalf("kanal nonaktif masih dibaca collector: %+v", act)
	}
	if all, _ := s.Channels(ctx, false); len(all) != 1 || all[0].Active || all[0].LastError == "" {
		t.Fatalf("kanal nonaktif: %+v", all)
	}
	if _, err := s.AddChannel(ctx, "kanaluji"); err != nil {
		t.Fatal(err)
	}
	if act, _ := s.Channels(ctx, true); len(act) != 1 || act[0].LastError != "" {
		t.Fatalf("aktifkan ulang: %+v", act)
	}
	if err := s.SetStatus(ctx, id, StatusNonaktif, nil); err != nil {
		t.Fatal(err)
	}
	if ready, msg, _ := TelegramReadiness(ctx, pool); ready || msg != MsgTelegramNoAccount {
		t.Fatal("akun nonaktif tidak boleh siap")
	}
	if err := s.RemoveChannel(ctx, "kanaluji"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveChannel(ctx, "kanaluji"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hapus dua kali: %v", err)
	}
}

// Regresi review M1 r2: K-4 (tulis optimistik), F-2 (cache peer per (kanal, akun)), F-1 (NextCooldown).
func TestStoreR2(t *testing.T) {
	url := testpg.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := New(pool, testKeys(t))
	plain, _ := MarshalTelegram(TelegramSecret{APIID: 1, APIHash: "rahasia-sekali-0123", Session: []byte("sesi-1")})

	// Migrasi 00005 menyalin cache resolve lama (telegram_channels.resolved_account_id) ke telegram_channel_peers.
	if err := store.MigrateDownTo(ctx, url, 4); err != nil {
		t.Fatal(err)
	}
	var legacy int64
	if err := pool.QueryRow(ctx, `INSERT INTO accounts (platform, label, secret_enc) VALUES ('telegram','lama','\x00') RETURNING id`).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO telegram_channels (username, channel_id, access_hash, resolved_account_id)
		VALUES ('kanallama', 5, 77, $1), ('kanalbaru', NULL, NULL, NULL)`, legacy); err != nil {
		t.Fatal(err)
	}
	if err := store.MigrateUp(ctx, url); err != nil {
		t.Fatal(err)
	}
	if p, err := s.ChannelPeers(ctx, legacy); err != nil || len(p) != 1 {
		t.Fatalf("cache lama tersalin: %v %v", p, err)
	} else {
		for _, v := range p {
			if v.ChannelID != 5 || v.AccessHash != 77 {
				t.Fatalf("isi cache: %+v", v)
			}
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM telegram_channels; DELETE FROM accounts`); err != nil {
		t.Fatal(err)
	}

	idA, _, err := s.Upsert(ctx, "telegram", "a", plain)
	if err != nil {
		t.Fatal(err)
	}
	idB, _, _ := s.Upsert(ctx, "telegram", "b", plain)

	// K-4: lease dibaca, lalu login ulang (Upsert) → UpdateSecret/SetStatusIfSecret dari run lama ditolak.
	lease, err := s.Acquire(ctx, "telegram")
	if err != nil || len(lease.Enc) == 0 {
		t.Fatalf("acquire: %v enc=%d", err, len(lease.Enc))
	}
	enc2, err := s.UpdateSecret(ctx, lease.ID, lease.Enc, plain) // versi cocok → sukses, versi baru dikembalikan
	if err != nil || len(enc2) == 0 {
		t.Fatalf("update cocok: %v", err)
	}
	if _, err := s.UpdateSecret(ctx, lease.ID, lease.Enc, plain); !errors.Is(err, ErrSecretChanged) {
		t.Fatalf("versi lama harus ditolak: %v", err)
	}
	relogin, _ := MarshalTelegram(TelegramSecret{APIID: 1, APIHash: "rahasia-sekali-0123", Session: []byte("sesi-login-baru")})
	if _, _, err := s.Upsert(ctx, "telegram", map[int64]string{idA: "a", idB: "b"}[lease.ID], relogin); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSecret(ctx, lease.ID, enc2, plain); !errors.Is(err, ErrSecretChanged) {
		t.Fatalf("setelah login ulang harus ErrSecretChanged: %v", err)
	}
	if err := s.SetStatusIfSecret(ctx, lease.ID, enc2, StatusCheckpoint, nil); !errors.Is(err, ErrSecretChanged) {
		t.Fatalf("status dari sesi lama harus ditolak: %v", err)
	}
	var st string
	var raw []byte
	_ = pool.QueryRow(ctx, `SELECT status, secret_enc FROM accounts WHERE id=$1`, lease.ID).Scan(&st, &raw)
	got, _ := s.Open(raw)
	if st != StatusAktif || !bytes.Equal(got, relogin) {
		t.Fatalf("hasil login ulang tertimpa: status=%s", st)
	}
	if err := s.SetStatusIfSecret(ctx, 99999, raw, StatusCheckpoint, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("akun hilang: %v", err)
	}

	// F-2: dua akun me-resolve kanal sama → masing-masing punya access_hash sendiri, tidak saling timpa.
	if _, err := s.AddChannel(ctx, "kanaluji"); err != nil {
		t.Fatal(err)
	}
	_ = s.SaveResolved(ctx, "kanaluji", idA, 99, 111, "Kanal Uji")
	_ = s.SaveResolved(ctx, "kanaluji", idB, 99, 222, "")
	chans, _ := s.Channels(ctx, true)
	pa, _ := s.ChannelPeers(ctx, idA)
	pb, _ := s.ChannelPeers(ctx, idB)
	if len(chans) != 1 || pa[chans[0].ID].AccessHash != 111 || pb[chans[0].ID].AccessHash != 222 || chans[0].Title != "Kanal Uji" {
		t.Fatalf("cache per akun: chans=%+v A=%v B=%v", chans, pa, pb)
	}

	// F-1: NextCooldown hanya untuk cooldown yang masih berjalan.
	if tm, err := s.NextCooldown(ctx, "telegram"); err != nil || !tm.IsZero() {
		t.Fatalf("tanpa cooldown: %v %v", tm, err)
	}
	soon, later := time.Now().Add(5*time.Minute), time.Now().Add(time.Hour)
	_ = s.SetStatus(ctx, idA, StatusCooldown, &later)
	_ = s.SetStatus(ctx, idB, StatusCooldown, &soon)
	if tm, err := s.NextCooldown(ctx, "telegram"); err != nil || tm.Sub(soon).Abs() > time.Second {
		t.Fatalf("cooldown terdekat: %v %v", tm, err)
	}
}
