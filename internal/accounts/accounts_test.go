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
	if err != nil || len(chans) != 1 || chans[0].ChannelID != 99 || chans[0].ResolvedBy != id || chans[0].Title != "Kanal Uji" {
		t.Fatalf("channels: %+v %v", chans, err)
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
