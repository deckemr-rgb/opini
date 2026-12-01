package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/config"
)

// memStorage session.Storage di memori: data awal dari accounts.secret_enc (sudah didekripsi), perubahan
// ditandai agar disimpan kembali terenkripsi. Tidak pernah menulis file.
type memStorage struct {
	mu      sync.Mutex
	data    []byte
	changed bool
}

var _ session.Storage = (*memStorage)(nil)

func newMemStorage(data []byte) *memStorage {
	return &memStorage{data: bytes.Clone(data)}
}

func (s *memStorage) LoadSession(context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.data) == 0 {
		return nil, session.ErrNotFound
	}
	return bytes.Clone(s.data), nil
}

func (s *memStorage) StoreSession(_ context.Context, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bytes.Equal(s.data, data) {
		clear(s.data)
		s.data = bytes.Clone(data)
		s.changed = true
	}
	return nil
}

// snapshot salinan data sesi dan apakah berubah sejak dimuat.
func (s *memStorage) snapshot() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.data), s.changed
}

func newClient(apiID int, apiHash string, st session.Storage) *telegram.Client {
	return telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: st,
		NoUpdates:      true, // collector hanya membaca lewat permintaan eksplisit
		Middlewares:    []telegram.Middleware{newFloodLimiter()},
		Device: telegram.DeviceConfig{
			DeviceModel:    "Opini",
			SystemVersion:  "Windows",
			AppVersion:     config.Version,
			SystemLangCode: "id",
			LangCode:       "id",
		},
		// Logger nil = gotd tidak mencatat apa pun (tidak ada risiko kebocoran sesi/nomor di log).
	})
}

// gotdRun runner bawaan: konek dengan sesi tersimpan, pastikan masih sah, lalu jalankan fn.
func gotdRun(ctx context.Context, sec accounts.TelegramSecret, st *memStorage, fn func(context.Context, api) error) error {
	cl := newClient(sec.APIID, sec.APIHash, st)
	return cl.Run(ctx, func(ctx context.Context) error {
		s, err := cl.Auth().Status(ctx)
		if err != nil {
			return fmt.Errorf("status otorisasi: %w", err)
		}
		if !s.Authorized {
			return errUnauthorized
		}
		return fn(ctx, gotdAPI{raw: cl.API()})
	})
}

// gotdAPI implementasi api di atas tg.Client (hanya metode baca).
type gotdAPI struct{ raw *tg.Client }

// errNotChannel username bukan kanal siaran publik. Grup/supergrup (megagroup) ditolak: pesannya dari anggota
// perorangan, sedangkan MapMessage mengatribusikan semua pesan ke identitas kanal (satu "sumber").
var errNotChannel = errors.New("username bukan kanal siaran publik (grup/supergrup tidak didukung)")

// isBroadcast kanal siaran (bukan supergrup/grup gigantis).
func isBroadcast(ch *tg.Channel) bool { return ch.Broadcast && !ch.Megagroup && !ch.Gigagroup }

func errorsIsNotChannel(err error) bool { return errors.Is(err, errNotChannel) }

func (a gotdAPI) Resolve(ctx context.Context, username string) (peer, error) {
	res, err := a.raw.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return peer{}, err
	}
	pc, ok := res.Peer.(*tg.PeerChannel)
	if !ok {
		return peer{}, errNotChannel
	}
	for _, c := range res.Chats {
		if ch, ok := c.(*tg.Channel); ok && ch.ID == pc.ChannelID {
			if !isBroadcast(ch) {
				return peer{}, errNotChannel
			}
			return peer{ID: ch.ID, AccessHash: ch.AccessHash, Title: ch.Title}, nil
		}
	}
	return peer{}, errNotChannel
}

func (a gotdAPI) Search(ctx context.Context, p peer, q string, minDate, maxDate, offsetID, limit int) ([]*tg.Message, error) {
	res, err := a.raw.MessagesSearch(ctx, &tg.MessagesSearchRequest{
		Peer:     &tg.InputPeerChannel{ChannelID: p.ID, AccessHash: p.AccessHash},
		Q:        q,
		Filter:   &tg.InputMessagesFilterEmpty{},
		MinDate:  minDate,
		MaxDate:  maxDate,
		OffsetID: offsetID,
		Limit:    limit,
	})
	if err != nil {
		return nil, err
	}
	m, ok := res.AsModified()
	if !ok {
		return nil, nil
	}
	// peer dari cache (di-resolve sebelum supergrup ditolak) → tolak juga di sini tanpa RPC tambahan.
	for _, c := range m.GetChats() {
		if ch, ok := c.(*tg.Channel); ok && ch.ID == p.ID && !isBroadcast(ch) {
			return nil, errNotChannel
		}
	}
	var out []*tg.Message
	for _, mc := range m.GetMessages() {
		if msg, ok := mc.(*tg.Message); ok {
			out = append(out, msg)
		}
	}
	return out, nil
}
