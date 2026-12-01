package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
)

func TestMapMessage(t *testing.T) {
	m := &tg.Message{ID: 4521, Date: 1764547200, Message: "  Harga beras naik lagi di pasar induk  "}
	m.SetViews(12000)
	m.SetForwards(34)
	m.SetReplies(tg.MessageReplies{Replies: 7})
	it, ok := MapMessage(1234567890, "@KompasTV", "Kompas TV", m)
	if !ok {
		t.Fatal("pesan valid ditolak")
	}
	want := collect.RawItem{
		Platform: collect.Telegram, NativeID: "1234567890:4521",
		URL: "https://t.me/kompastv/4521", URLPublic: "https://t.me/c/1234567890/4521",
		Text: "Harga beras naik lagi di pasar induk", CreatedAtPrecision: "exact", MatchType: "keyword_match", Collector: "telegram",
	}
	if it.Platform != want.Platform || it.NativeID != want.NativeID || it.URL != want.URL || it.URLPublic != want.URLPublic ||
		it.Text != want.Text || it.CreatedAtPrecision != want.CreatedAtPrecision || it.MatchType != want.MatchType || it.Collector != want.Collector {
		t.Fatalf("hasil peta:\n%+v\nmau\n%+v", it, want)
	}
	if !it.CreatedAt.Equal(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("created_at %v", it.CreatedAt)
	}
	if it.Author.Handle != "kompastv" || it.Author.ID != "1234567890" || it.Author.Name != "Kompas TV" || it.Author.URL != "https://t.me/kompastv" {
		t.Errorf("author %+v", it.Author)
	}
	if it.Metrics["view"] != 12000 || it.Metrics["share"] != 34 || it.Metrics["comment"] != 7 {
		t.Errorf("metrics %v", it.Metrics)
	}
	if it.ImageURL != "" || len(it.Media) != 0 {
		t.Errorf("tanpa gambar diharapkan: %+v", it)
	}

	// tanpa metrik → nil; tanpa teks → dilewati
	it2, ok := MapMessage(1, "kanal", "", &tg.Message{ID: 2, Date: 1764547200, Message: "x"})
	if !ok || it2.Metrics != nil {
		t.Errorf("tanpa metrik: ok=%v %v", ok, it2.Metrics)
	}
	if _, ok := MapMessage(1, "kanal", "", &tg.Message{ID: 3, Date: 1, Message: "   "}); ok {
		t.Error("pesan tanpa teks harus dilewati")
	}
	if _, ok := MapMessage(1, "kanal", "", nil); ok {
		t.Error("nil harus dilewati")
	}
}

// --- palsu ---

type fakeAPI struct {
	mu        sync.Mutex
	peers     map[string]peer
	msgs      map[int64][]*tg.Message // per channel, terbaru dulu
	resolves  int
	searches  int
	errFor    map[string]error // per username saat resolve
	searchErr error
}

func (f *fakeAPI) Resolve(_ context.Context, u string) (peer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolves++
	if err := f.errFor[u]; err != nil {
		return peer{}, err
	}
	p, ok := f.peers[u]
	if !ok {
		return peer{}, tgerr.New(400, "USERNAME_NOT_OCCUPIED")
	}
	return p, nil
}

func (f *fakeAPI) Search(_ context.Context, p peer, _ string, minDate, maxDate, offsetID, limit int) ([]*tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches++
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	var out []*tg.Message
	for _, m := range f.msgs[p.ID] {
		if offsetID != 0 && m.ID >= offsetID {
			continue
		}
		if minDate > 0 && m.Date < minDate || maxDate > 0 && m.Date > maxDate {
			continue
		}
		out = append(out, m)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

type fakeStore struct {
	mu       sync.Mutex
	chans    []accounts.Channel
	secret   []byte
	noAcc    bool
	saved    []byte
	status   string
	until    *time.Time
	resolved map[string]int64
	chErr    map[string]string
	cooldown *time.Time                        // cooldown_until akun telegram terdekat (noAcc + cooldown = akun sedang jeda)
	current  []byte                            // secret_enc "di DB" (versi untuk tulis optimistik, K-4)
	accSeq   []int64                           // urutan id akun yang dipilih Acquire (kosong = selalu 7)
	peers    map[int64]map[int64]accounts.Peer // akun → kanal (Channel.ID) → peer
	writes   int
	cdErr    error             // galat NextCooldown (DB sementara)
	disabled map[string]string // kanal dinonaktifkan → alasan
}

func (s *fakeStore) Acquire(context.Context, string) (*accounts.Lease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.noAcc {
		return nil, accounts.ErrNoAccount
	}
	id := int64(7)
	if len(s.accSeq) > 0 {
		id, s.accSeq = s.accSeq[0], s.accSeq[1:]
	}
	if s.current == nil {
		s.current = []byte("enc-0")
	}
	return &accounts.Lease{ID: id, Label: "riset1", Secret: append([]byte(nil), s.secret...), Enc: bytes.Clone(s.current)}, nil
}
func (s *fakeStore) NextCooldown(context.Context, string) (time.Time, error) {
	if s.cdErr != nil {
		return time.Time{}, s.cdErr
	}
	if s.cooldown == nil {
		return time.Time{}, nil
	}
	return *s.cooldown, nil
}
func (s *fakeStore) Channels(_ context.Context, onlyActive bool) ([]accounts.Channel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []accounts.Channel
	for _, c := range s.chans {
		if _, off := s.disabled[c.Username]; !(onlyActive && off) {
			out = append(out, c)
		}
	}
	return out, nil
}
func (s *fakeStore) DisableChannel(_ context.Context, u, msg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled == nil {
		s.disabled = map[string]string{}
	}
	s.disabled[u] = msg
	return nil
}
func (s *fakeStore) ChannelPeers(_ context.Context, acc int64) (map[int64]accounts.Peer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int64]accounts.Peer{}
	for k, v := range s.peers[acc] {
		out[k] = v
	}
	return out, nil
}
func (s *fakeStore) SaveResolved(_ context.Context, u string, acc, id, hash int64, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolved == nil {
		s.resolved = map[string]int64{}
	}
	if s.peers == nil {
		s.peers = map[int64]map[int64]accounts.Peer{}
	}
	if s.peers[acc] == nil {
		s.peers[acc] = map[int64]accounts.Peer{}
	}
	s.resolved[u] = id
	for _, ch := range s.chans {
		if ch.Username == u {
			s.peers[acc][ch.ID] = accounts.Peer{ChannelID: id, AccessHash: hash}
		}
	}
	return nil
}
func (s *fakeStore) SetChannelError(_ context.Context, u, msg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chErr == nil {
		s.chErr = map[string]string{}
	}
	s.chErr[u] = msg
	return nil
}
func (s *fakeStore) UpdateSecret(_ context.Context, _ int64, prev, b []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bytes.Equal(prev, s.current) {
		return nil, accounts.ErrSecretChanged
	}
	s.writes++
	s.saved = append([]byte(nil), b...)
	s.current = []byte(fmt.Sprintf("enc-%d", s.writes))
	return bytes.Clone(s.current), nil
}
func (s *fakeStore) SetStatusIfSecret(_ context.Context, _ int64, prev []byte, st string, until *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bytes.Equal(prev, s.current) {
		return accounts.ErrSecretChanged
	}
	s.status, s.until = st, until
	return nil
}

func newTestCollector(t *testing.T, st *fakeStore, a *fakeAPI, mutateSession bool) *Collector {
	t.Helper()
	c := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.run = func(ctx context.Context, sec accounts.TelegramSecret, ms *memStorage, fn func(context.Context, api) error) error {
		if sec.APIID != 111 || sec.APIHash != "hash-rahasia-0123456789" {
			t.Errorf("rahasia tidak terdekripsi benar: %+v", sec.APIID)
		}
		if mutateSession {
			_ = ms.StoreSession(ctx, []byte("sesi-baru"))
		}
		return fn(ctx, a)
	}
	return c
}

func testSecret(t *testing.T) []byte {
	b, err := accounts.MarshalTelegram(accounts.TelegramSecret{APIID: 111, APIHash: "hash-rahasia-0123456789", Session: []byte("sesi-lama")})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func msgs(base, n, start int) []*tg.Message {
	var out []*tg.Message
	for i := 0; i < n; i++ {
		out = append(out, &tg.Message{ID: start - i, Date: base - i*60, Message: "beras mahal"})
	}
	return out
}

func drain(t *testing.T, c *Collector, req collect.Request) ([]collect.RawItem, error) {
	t.Helper()
	out := make(chan collect.RawItem, 1000)
	_, err := c.Collect(context.Background(), req, out)
	close(out)
	var items []collect.RawItem
	for it := range out {
		items = append(items, it)
	}
	return items, err
}

func TestCollectPaginationAndDates(t *testing.T) {
	base := int(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC).Unix())
	a := &fakeAPI{
		peers: map[string]peer{"kanala": {ID: 10, AccessHash: 1, Title: "A"}, "kanalb": {ID: 20, AccessHash: 2, Title: "B"}},
		msgs:  map[int64][]*tg.Message{10: msgs(base, 130, 5000), 20: msgs(base, 5, 900)},
	}
	st := &fakeStore{secret: testSecret(t), chans: []accounts.Channel{
		{ID: 1, Username: "kanala", Active: true},
		{ID: 2, Username: "kanalb", Active: true, ChannelID: 20},
		{ID: 3, Username: "hilang", Active: true},
	}, peers: map[int64]map[int64]accounts.Peer{
		7: {2: {ChannelID: 20, AccessHash: 2}}, // cache kanalb milik akun 7
		8: {1: {ChannelID: 10, AccessHash: 1}}, // cache kanala milik akun LAIN → tidak boleh dipakai akun 7
	}}
	c := newTestCollector(t, st, a, true)
	since := time.Unix(int64(base-100*60), 0)
	items, err := drain(t, c, collect.Request{Query: "beras", Limit: 300, Since: since, Until: time.Unix(int64(base), 0)})
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	// kanala: 101 pesan dalam rentang (menit 0..100). Putaran 1 jatah ceil(300/3)=100 → kanala 100, kanalb 5
	// (habis), hilang galat; putaran 2 sisa 195 dibagi ulang ke kanala → +1 (lanjut dari offset, tanpa duplikat).
	perCh := map[string]int{}
	seen := map[string]bool{}
	for _, it := range items {
		perCh[it.Author.Handle]++
		if seen[it.NativeID] {
			t.Fatalf("duplikat %s", it.NativeID)
		}
		seen[it.NativeID] = true
		if it.CreatedAt.Before(since) {
			t.Fatalf("item di luar rentang: %v", it.CreatedAt)
		}
	}
	if perCh["kanala"] != 101 || perCh["kanalb"] != 5 {
		t.Fatalf("per kanal: %v", perCh)
	}
	if st.resolved["kanala"] != 10 {
		t.Errorf("kanala harus di-resolve & disimpan: %v", st.resolved)
	}
	if _, ok := st.resolved["kanalb"]; ok {
		t.Errorf("kanalb memakai cache, tidak boleh resolve ulang")
	}
	if st.chErr["hilang"] == "" {
		t.Errorf("galat kanal tidak tercatat: %v", st.chErr)
	}
	sec, err := accounts.UnmarshalTelegram(st.saved)
	if err != nil || string(sec.Session) != "sesi-baru" || sec.APIID != 111 {
		t.Fatalf("sesi diperbarui tidak disimpan: %v %q", err, sec.Session)
	}
}

func TestCollectLimitAndVariant(t *testing.T) {
	base := int(time.Now().Unix())
	a := &fakeAPI{peers: map[string]peer{"kanala": {ID: 10, AccessHash: 1}}, msgs: map[int64][]*tg.Message{10: msgs(base, 80, 500)}}
	st := &fakeStore{secret: testSecret(t), chans: []accounts.Channel{{ID: 1, Username: "kanala", Active: true}}}
	items, err := drain(t, newTestCollector(t, st, a, false), collect.Request{Query: "x", Variant: "beras", Limit: 30})
	if err != nil || len(items) != 30 {
		t.Fatalf("limit: n=%d err=%v", len(items), err)
	}
	if st.saved != nil {
		t.Error("sesi tidak berubah → tidak boleh disimpan ulang")
	}
}

func TestCollectErrors(t *testing.T) {
	ch := []accounts.Channel{{ID: 1, Username: "kanala", Active: true}}
	peers := map[string]peer{"kanala": {ID: 10, AccessHash: 1}}

	// tanpa akun
	_, err := drain(t, New(&fakeStore{noAcc: true, chans: ch}, nil), collect.Request{Query: "x"})
	var ce *collect.Error
	if !errors.As(err, &ce) || ce.Kind != collect.ErrPermanent {
		t.Fatalf("tanpa akun: %v", err)
	}
	// tanpa kanal
	_, err = drain(t, New(&fakeStore{secret: testSecret(t)}, nil), collect.Request{Query: "x"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrPermanent {
		t.Fatalf("tanpa kanal: %v", err)
	}
	// FLOOD_WAIT panjang → ErrRateLimit + cooldown akun
	st := &fakeStore{secret: testSecret(t), chans: ch}
	a := &fakeAPI{peers: peers, searchErr: &FloodError{Wait: 5 * time.Minute, Err: tgerr.New(420, "FLOOD_WAIT_300")}}
	_, err = drain(t, newTestCollector(t, st, a, false), collect.Request{Query: "x"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRateLimit {
		t.Fatalf("flood: %v", err)
	}
	if st.status != accounts.StatusCooldown || st.until == nil || time.Until(*st.until) < 4*time.Minute {
		t.Fatalf("cooldown akun: %s %v", st.status, st.until)
	}
	// sesi dicabut → ErrBanned + checkpoint
	st = &fakeStore{secret: testSecret(t), chans: ch}
	a = &fakeAPI{peers: peers, searchErr: tgerr.New(401, "SESSION_REVOKED")}
	_, err = drain(t, newTestCollector(t, st, a, false), collect.Request{Query: "x"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrBanned || st.status != accounts.StatusCheckpoint {
		t.Fatalf("sesi dicabut: %v status=%s", err, st.status)
	}
	// galat jaringan biasa → ErrRetry
	st = &fakeStore{secret: testSecret(t), chans: ch}
	a = &fakeAPI{peers: peers, searchErr: errors.New("koneksi putus")}
	_, err = drain(t, newTestCollector(t, st, a, false), collect.Request{Query: "x"})
	if !errors.As(err, &ce) || ce.Kind != collect.ErrRetry {
		t.Fatalf("retry: %v", err)
	}
}

type invokerFunc func(ctx context.Context, in bin.Encoder, out bin.Decoder) error

func (f invokerFunc) Invoke(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
	return f(ctx, in, out)
}

func TestFloodLimiter(t *testing.T) {
	var slept []time.Duration
	f := newFloodLimiter()
	f.minGap = 0
	f.sleep = func(_ context.Context, d time.Duration) error {
		if d > 0 {
			slept = append(slept, d)
		}
		return nil
	}
	calls := 0
	h := f.Handle(invokerFunc(func(context.Context, bin.Encoder, bin.Decoder) error {
		calls++
		if calls == 1 {
			return tgerr.New(420, "FLOOD_WAIT_3")
		}
		return nil
	}))
	if err := h(context.Background(), nil, nil); err != nil || calls != 2 {
		t.Fatalf("flood pendek harus ditunggu lalu diulang: err=%v calls=%d", err, calls)
	}
	if len(slept) != 1 || slept[0] != 4*time.Second {
		t.Fatalf("tidur %v", slept)
	}
	// FLOOD_WAIT panjang → FloodError tanpa menunggu
	slept, calls = nil, 0
	h = f.Handle(invokerFunc(func(context.Context, bin.Encoder, bin.Decoder) error {
		calls++
		return tgerr.New(420, "FLOOD_WAIT_600")
	}))
	err := h(context.Background(), nil, nil)
	var fe *FloodError
	if !errors.As(err, &fe) || fe.Wait != 10*time.Minute || calls != 1 || len(slept) != 0 {
		t.Fatalf("flood panjang: %v calls=%d slept=%v", err, calls, slept)
	}
}

func TestMemStorage(t *testing.T) {
	s := newMemStorage(nil)
	if _, err := s.LoadSession(context.Background()); err == nil {
		t.Fatal("kosong harus ErrNotFound")
	}
	s = newMemStorage([]byte("abc"))
	_ = s.StoreSession(context.Background(), []byte("abc"))
	if _, ch := s.snapshot(); ch {
		t.Fatal("data sama tidak dianggap berubah")
	}
	_ = s.StoreSession(context.Background(), []byte("xyz"))
	if d, ch := s.snapshot(); !ch || string(d) != "xyz" {
		t.Fatalf("snapshot %q %v", d, ch)
	}
}
