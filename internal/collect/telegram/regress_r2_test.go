package telegram

// Test regresi temuan review M1 putaran 2 (F-1, F-2, K-2, K-3, K-4, F/P-7).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

// retryAfterer/snoozer dibaca paket jobs lewat errors.As (antarmuka struktural).
type retryAfterer interface{ RetryAfter() time.Duration }
type snoozer interface{ SnoozeFor() time.Duration }

// F-1: akun ada tetapi masih cooldown FLOOD_WAIT → ErrRateLimit dengan sisa jeda, bukan "tambahkan akun".
func TestR2CooldownIsRateLimit(t *testing.T) {
	ch := []accounts.Channel{{ID: 1, Username: "kanala", Active: true}}
	until := time.Now().Add(5 * time.Minute)
	st := &fakeStore{noAcc: true, chans: ch, cooldown: &until}
	_, err := drain(t, New(st, nil), collect.Request{Query: "x"})
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRateLimit {
		t.Fatalf("akun cooldown harus ErrRateLimit, dapat %v", err)
	}
	if strings.Contains(err.Error(), "tambahkan akun") {
		t.Fatalf("pesan menyesatkan: %v", err)
	}
	var ra retryAfterer
	if !errors.As(err, &ra) || ra.RetryAfter() < 4*time.Minute || ra.RetryAfter() > 6*time.Minute {
		t.Fatalf("sisa jeda tidak dibawa: %v", err)
	}
	// tanpa akun sama sekali → tetap permanen dengan langkah aktivasi
	_, err = drain(t, New(&fakeStore{noAcc: true, chans: ch}, nil), collect.Request{Query: "x"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrPermanent {
		t.Fatalf("tanpa akun: %v", err)
	}
	// FLOOD_WAIT di tengah run → ErrRateLimit yang membawa durasi tunggu
	st = &fakeStore{secret: testSecret(t), chans: ch}
	a := &fakeAPI{peers: map[string]peer{"kanala": {ID: 10, AccessHash: 1}},
		searchErr: &FloodError{Wait: 7 * time.Minute, Err: tgerr.New(420, "FLOOD_WAIT_420")}}
	_, err = drain(t, newTestCollector(t, st, a, false), collect.Request{Query: "x"})
	if !errors.As(err, &ra) || ra.RetryAfter() < 6*time.Minute {
		t.Fatalf("FLOOD_WAIT harus membawa RetryAfter: %v", err)
	}
}

// F/P-7: semafor sibuk → kembali cepat dengan permintaan snooze, tidak memblok slot collect.
func TestR2BusyDoesNotBlock(t *testing.T) {
	sem <- struct{}{}
	defer func() { <-sem }()
	st := &fakeStore{secret: testSecret(t), chans: []accounts.Channel{{ID: 1, Username: "kanala", Active: true}}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	out := make(chan collect.RawItem, 10)
	_, err := New(st, nil).Collect(ctx, collect.Request{Query: "x"}, out)
	if el := time.Since(start); el > time.Second {
		t.Fatalf("Collect memblok %v menunggu semafor", el)
	}
	var sz snoozer
	if !errors.As(err, &sz) || sz.SnoozeFor() <= 0 {
		t.Fatalf("harus minta snooze, dapat %v", err)
	}
}

// K-2: 40 kanal, target 200 → setiap kanal kebagian (jatah adil), bukan hanya 20 kanal awal alfabet.
func TestR2FairShareAllChannels(t *testing.T) {
	base := int(time.Now().Unix())
	a := &fakeAPI{peers: map[string]peer{}, msgs: map[int64][]*tg.Message{}}
	var chans []accounts.Channel
	for i := 0; i < 40; i++ {
		u := fmt.Sprintf("kanal%02d", i)
		a.peers[u] = peer{ID: int64(100 + i), AccessHash: 1, Title: u}
		a.msgs[int64(100+i)] = msgs(base, 20, 1000)
		chans = append(chans, accounts.Channel{ID: int64(i + 1), Username: u, Active: true})
	}
	st := &fakeStore{secret: testSecret(t), chans: chans}
	items, err := drain(t, newTestCollector(t, st, a, false), collect.Request{RunID: 1, Query: "x", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	per := map[string]int{}
	for _, it := range items {
		per[it.Author.Handle]++
	}
	if len(items) != 200 || len(per) != 40 {
		t.Fatalf("item=%d kanal tersentuh=%d (mau 200 / 40)", len(items), len(per))
	}
	// target < jumlah kanal: urutan dirotasi per run, kanal yang tersentuh berbeda antar-run
	union := map[string]bool{}
	for run := int64(1); run <= 8; run++ {
		items, err := drain(t, newTestCollector(t, st, a, false), collect.Request{RunID: run, Query: "x", Limit: 10})
		if err != nil || len(items) != 10 {
			t.Fatalf("run %d: n=%d err=%v", run, len(items), err)
		}
		for _, it := range items {
			union[it.Author.Handle] = true
		}
	}
	if len(union) < 25 {
		t.Fatalf("rotasi: hanya %d kanal berbeda tersentuh dalam 8 run", len(union))
	}
}

// K-3: supergrup (megagroup) ditolak saat resolve maupun saat dicari dari cache.
func TestR2RejectMegagroup(t *testing.T) {
	mk := func(broadcast bool) *tg.Channel {
		c := &tg.Channel{ID: 55, AccessHash: 9, Title: "Grup", Photo: &tg.ChatPhotoEmpty{}}
		if broadcast {
			c.Broadcast = true
		} else {
			c.Megagroup = true
		}
		return c
	}
	reply := func(res bin.Encoder) invokerFunc {
		return func(_ context.Context, _ bin.Encoder, out bin.Decoder) error {
			var b bin.Buffer
			if err := res.Encode(&b); err != nil {
				return err
			}
			return out.Decode(&b)
		}
	}
	for _, bc := range []bool{false, true} {
		api := gotdAPI{raw: tg.NewClient(reply(&tg.ContactsResolvedPeer{Peer: &tg.PeerChannel{ChannelID: 55},
			Chats: []tg.ChatClass{mk(bc)}}))}
		p, err := api.Resolve(context.Background(), "grupdiskusi")
		if bc && (err != nil || p.ID != 55) {
			t.Fatalf("kanal siaran harus diterima: %v", err)
		}
		if !bc && (err == nil || !isChannelError(err)) {
			t.Fatalf("supergrup harus ditolak sebagai galat kanal, dapat %v", err)
		}
	}
	// peer dari cache lama yang ternyata supergrup → messages.search ditolak juga
	api := gotdAPI{raw: tg.NewClient(reply(&tg.MessagesChannelMessages{Chats: []tg.ChatClass{mk(false)},
		Messages: []tg.MessageClass{&tg.Message{ID: 1, PeerID: &tg.PeerChannel{ChannelID: 55}, Date: 1, Message: "x"}}}))}
	if _, err := api.Search(context.Background(), peer{ID: 55, AccessHash: 9}, "x", 0, 0, 0, 10); err == nil || !isChannelError(err) {
		t.Fatalf("search supergrup harus ditolak, dapat %v", err)
	}
}

// K-4: login ulang (secret_enc diganti) selama run → sesi lama tidak boleh menimpa, status tidak boleh diubah.
func TestR2StaleSessionDoesNotOverwrite(t *testing.T) {
	ch := []accounts.Channel{{ID: 1, Username: "kanala", Active: true}}
	st := &fakeStore{secret: testSecret(t), chans: ch}
	st.current = []byte("enc-lama")
	a := &fakeAPI{peers: map[string]peer{"kanala": {ID: 10, AccessHash: 1}}, searchErr: tgerr.New(401, "SESSION_REVOKED")}
	c := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.run = func(ctx context.Context, _ accounts.TelegramSecret, ms *memStorage, fn func(context.Context, api) error) error {
		_ = ms.StoreSession(ctx, []byte("sesi-lama-diperbarui"))
		st.mu.Lock()
		st.current = []byte("enc-login-baru") // `opini account add` dengan label sama di tengah run
		st.mu.Unlock()
		return fn(ctx, a)
	}
	_, _ = drain(t, c, collect.Request{Query: "x"})
	if string(st.current) != "enc-login-baru" {
		t.Fatalf("sesi hasil login ulang ditimpa: %q", st.current)
	}
	if st.status != "" {
		t.Fatalf("status akun hasil login ulang tidak boleh diubah, jadi %q", st.status)
	}
}

// F-2: dua akun bergantian A,B,A → tiap akun me-resolve sekali saja (cache per (kanal, akun)).
func TestR2PeerCachePerAccount(t *testing.T) {
	base := int(time.Now().Unix())
	a := &fakeAPI{peers: map[string]peer{"kanala": {ID: 10, AccessHash: 1}}, msgs: map[int64][]*tg.Message{10: msgs(base, 3, 50)}}
	st := &fakeStore{secret: testSecret(t), chans: []accounts.Channel{{ID: 1, Username: "kanala", Active: true}},
		accSeq: []int64{1, 2, 1, 2, 1}}
	for i := 0; i < 5; i++ {
		if _, err := drain(t, newTestCollector(t, st, a, false), collect.Request{Query: "x", Limit: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if a.resolves != 2 {
		t.Fatalf("resolve = %d, mau 2 (sekali per akun)", a.resolves)
	}
}

// R2 minor #1: galat DB saat NextCooldown → ErrRetry (sementara), bukan ErrPermanent "tambahkan akun".
func TestR2NextCooldownErrorIsRetry(t *testing.T) {
	ch := []accounts.Channel{{ID: 1, Username: "kanala", Active: true}}
	st := &fakeStore{noAcc: true, chans: ch, cdErr: errors.New("conn reset by peer")}
	_, err := drain(t, New(st, nil), collect.Request{Query: "x"})
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRetry {
		t.Fatalf("galat NextCooldown harus ErrRetry, dapat %v", err)
	}
	if strings.Contains(err.Error(), "tambahkan akun") || !strings.Contains(err.Error(), "conn reset") {
		t.Fatalf("pesan: %v", err)
	}
}

// R2 minor #3: supergrup yang ditolak (K-3) dinonaktifkan → run berikutnya tidak me-resolve ulang.
func TestR2RejectedMegagroupDisabled(t *testing.T) {
	base := int(time.Now().Unix())
	a := &fakeAPI{peers: map[string]peer{"kanala": {ID: 10, AccessHash: 1}}, msgs: map[int64][]*tg.Message{10: msgs(base, 3, 50)},
		errFor: map[string]error{"grupdiskusi": fmt.Errorf("resolve: %w", errNotChannel)}}
	st := &fakeStore{secret: testSecret(t), chans: []accounts.Channel{
		{ID: 1, Username: "kanala", Active: true}, {ID: 2, Username: "grupdiskusi", Active: true}}}
	for i := 0; i < 3; i++ {
		items, err := drain(t, newTestCollector(t, st, a, false), collect.Request{RunID: int64(i + 1), Query: "x", Limit: 10})
		if err != nil || len(items) != 3 {
			t.Fatalf("run %d: n=%d err=%v", i, len(items), err)
		}
	}
	if a.resolves != 2 { // kanala sekali (lalu cache) + grupdiskusi sekali (lalu nonaktif)
		t.Fatalf("resolve = %d, mau 2", a.resolves)
	}
	if msg := st.disabled["grupdiskusi"]; !strings.Contains(msg, "bukan kanal siaran") {
		t.Fatalf("alasan nonaktif: %q", msg)
	}
	if _, off := st.disabled["kanala"]; off {
		t.Fatal("kanal siaran tidak boleh dinonaktifkan")
	}
	// galat kanal lain (mis. USERNAME_NOT_OCCUPIED) hanya dicatat, kanal tetap aktif
	st2 := &fakeStore{secret: testSecret(t), chans: []accounts.Channel{{ID: 3, Username: "hilang", Active: true},
		{ID: 1, Username: "kanala", Active: true}}}
	if _, err := drain(t, newTestCollector(t, st2, a, false), collect.Request{Query: "x", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, off := st2.disabled["hilang"]; off || st2.chErr["hilang"] == "" {
		t.Fatalf("USERNAME_NOT_OCCUPIED: nonaktif=%v galat=%q", off, st2.chErr["hilang"])
	}
}
