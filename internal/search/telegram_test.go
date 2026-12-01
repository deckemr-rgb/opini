package search

import (
	"context"
	"testing"
	"time"

	"github.com/opini-riset/opini/internal/accounts"
	"github.com/opini-riset/opini/internal/collect"
	"github.com/opini-riset/opini/internal/jobs"
)

func tgRuns(rs []runSpec) (real, blocked int, msg string) {
	for _, r := range rs {
		if r.platform != collect.Telegram {
			continue
		}
		if r.failCode == "" {
			real++
		} else {
			blocked++
			msg = r.failMsg
		}
	}
	return
}

func TestPlanRunsTelegram(t *testing.T) {
	req := CreateReq{Query: "beras", Variants: []string{"harga beras"}, Channels: []string{collect.Telegram}, Mode: ModeCepat}
	// nilai nol: belum siap → belum_tersedia dengan pesan aktivasi
	if real, blocked, msg := tgRuns(planRuns(req)); real != 0 || blocked != 2 || msg != jobs.MsgTelegram {
		t.Fatalf("tanpa akun: real=%d blocked=%d msg=%q", real, blocked, msg)
	}
	req.tg = tgReadiness{msg: accounts.MsgTelegramNoChannels}
	if _, _, msg := tgRuns(planRuns(req)); msg != accounts.MsgTelegramNoChannels {
		t.Fatalf("tanpa kanal: %q", msg)
	}
	req.tg = tgReadiness{ready: true}
	if real, blocked, _ := tgRuns(planRuns(req)); real != 2 || blocked != 0 {
		t.Fatalf("siap: real=%d blocked=%d", real, blocked)
	}
}

// planRuns + DB: tanpa akun → belum_tersedia; akun aktif + kanal → run nyata (status antri).
func TestCreateSessionTelegramReadiness(t *testing.T) {
	e := setupDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rc, err := jobs.NewClient(ctx, e.pool, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	req := CreateReq{Query: "beras", Channels: []string{collect.Telegram}, Mode: ModeCepat}
	sid, err := CreateSession(ctx, e.pool, rc, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	var status, code, msg string
	if err := e.pool.QueryRow(ctx, `SELECT status, COALESCE(error_code,''), COALESCE(error_msg,'') FROM collection_runs
		WHERE search_session_id=$1::uuid AND platform='telegram'`, sid).Scan(&status, &code, &msg); err != nil {
		t.Fatal(err)
	}
	if status != "gagal" || code != "belum_tersedia" || msg != accounts.MsgTelegramNoAccount {
		t.Fatalf("tanpa akun: %s %s %q", status, code, msg)
	}

	st := accounts.New(e.pool, testKeys(t))
	plain, _ := accounts.MarshalTelegram(accounts.TelegramSecret{APIID: 1, APIHash: "x0123456789abcdef", Session: []byte("s")})
	if _, _, err := st.Upsert(ctx, collect.Telegram, "riset1", plain); err != nil {
		t.Fatal(err)
	}
	sid, err = CreateSession(ctx, e.pool, rc, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT status, COALESCE(error_msg,'') FROM collection_runs
		WHERE search_session_id=$1::uuid AND platform='telegram'`, sid).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if status != "gagal" || msg != accounts.MsgTelegramNoChannels {
		t.Fatalf("akun tanpa kanal: %s %q", status, msg)
	}

	if _, err := st.AddChannel(ctx, "kanaluji"); err != nil {
		t.Fatal(err)
	}
	sid, err = CreateSession(ctx, e.pool, rc, 0, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT status FROM collection_runs WHERE search_session_id=$1::uuid AND platform='telegram'`,
		sid).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "antri" {
		t.Fatalf("akun + kanal: status run %s, mau antri", status)
	}
	if n := count(t, e.pool, `SELECT count(*) FROM river_job WHERE kind = $1`, jobs.CollectArgs{}.Kind()); n != 1 {
		t.Fatalf("job collect telegram = %d, mau 1", n)
	}
}
