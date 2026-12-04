// fakeworker worker palsu untuk test runner eksternal (dibangun saat test). Perilaku dipilih lewat -mode.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type account struct {
	ID     int64  `json:"id"`
	Label  string `json:"label"`
	Secret string `json:"secret"`
}

type request struct {
	Type     string   `json:"type"`
	Contract int      `json:"contract"`
	Platform string   `json:"platform"`
	Query    string   `json:"query"`
	Limit    int      `json:"limit"`
	Cursor   string   `json:"cursor"`
	TmpDir   string   `json:"tmp_dir"`
	Account  *account `json:"account"`
}

var out = bufio.NewWriterSize(os.Stdout, 4096)

func emit(v any) {
	b, _ := json.Marshal(v)
	out.Write(b)
	out.WriteString("\r\n") // CRLF sengaja: runner wajib memangkas \r
	out.Flush()
}

func item(id, text string, raw map[string]any) map[string]any {
	return map[string]any{"type": "item", "native_id": id, "url": "https://x.com/i/status/" + id,
		"author": map[string]any{"handle": "pengguna_" + id, "id": "99", "followers": 120, "verified": false,
			"created": "2019-01-02"},
		"text": text, "created_at": "2026-11-30T08:12:00Z", "created_at_precision": "exact",
		"match_type": "keyword_match", "metrics": map[string]int64{"like": 12, "view": 900},
		"media": []map[string]string{{"type": "image", "url": "https://pbs.twimg.com/media/" + id + ".jpg"}},
		"raw":   raw}
}

func main() {
	mode := flag.String("mode", "ok", "perilaku")
	n := flag.Int("n", 3, "jumlah item")
	flag.Parse()
	if *mode == "sleep" {
		time.Sleep(10 * time.Minute)
		return
	}
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	line, err := in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(os.Stderr, "tidak ada request:", err)
		os.Exit(13)
	}
	var req request
	if err := json.Unmarshal([]byte(line), &req); err != nil || req.Type != "request" {
		fmt.Fprintln(os.Stderr, "request rusak")
		os.Exit(13)
	}
	cancel := make(chan struct{})
	go func() {
		for {
			l, err := in.ReadString('\n')
			if err != nil || strings.Contains(l, `"cancel"`) {
				close(cancel)
				return
			}
		}
	}()
	acctRaw := map[string]any{"has_account": req.Account != nil, "args": os.Args, "temp": os.Getenv("TEMP"),
		"pyutf8": os.Getenv("PYTHONUTF8"), "tmp_dir": req.TmpDir, "cursor_in": req.Cursor,
		"opini_env": os.Getenv("OPINI_TEST_RAHASIA")}
	if req.Account != nil {
		h := sha256.Sum256([]byte(req.Account.Secret))
		acctRaw["label"] = req.Account.Label
		acctRaw["secret_sha"] = hex.EncodeToString(h[:])
		envHas := false
		for _, kv := range os.Environ() {
			if req.Account.Secret != "" && strings.Contains(kv, req.Account.Secret) {
				envHas = true
			}
		}
		acctRaw["env_has_secret"] = envHas
	}
	switch *mode {
	case "ok", "utf8":
		for i := range *n {
			emit(item(fmt.Sprintf("1830%d", i), fmt.Sprintf("banjir 🌧️🔥 ꦗꦮ aksara Jawa — ke-%d «uji»", i), acctRaw))
			emit(map[string]any{"type": "checkpoint", "cursor": fmt.Sprintf("c%d", i)})
		}
		emit(map[string]any{"type": "done", "count": *n, "truncated": false})
	case "ban-a1":
		if req.Account != nil && req.Account.Label == "a1" {
			emit(item("ban0", "sebelum blokir", acctRaw))
			emit(map[string]any{"type": "checkpoint", "cursor": "setelah-ban0"})
			emit(map[string]any{"type": "log", "level": "error", "msg": "checkpoint_required"})
			os.Exit(11)
		}
		emit(item("ban1", "akun kedua", acctRaw))
		emit(map[string]any{"type": "done", "count": 1, "truncated": true})
	case "exit10", "exit11", "exit12", "exit13", "exit14", "exit3":
		code := map[string]int{"exit10": 10, "exit11": 11, "exit12": 12, "exit13": 13, "exit14": 14, "exit3": 3}[*mode]
		emit(map[string]any{"type": "log", "level": "error", "msg": fmt.Sprintf("galat uji %d", code)})
		fmt.Fprintln(os.Stderr, "Traceback: galat uji")
		out.Flush()
		os.Exit(code)
	case "cancel":
		emit(item("c1", "sebelum cancel", acctRaw))
		<-cancel
		emit(map[string]any{"type": "checkpoint", "cursor": "dibatalkan"})
		emit(map[string]any{"type": "done", "count": 1, "truncated": true})
	case "ignorecancel":
		emit(item("ic1", "abaikan cancel", acctRaw))
		time.Sleep(10 * time.Minute)
	case "spawn", "orphan":
		self, _ := os.Executable()
		cmd := exec.Command(self, "-mode", "sleep")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr // cucu mewarisi pipe stdout (kasus terburuk)
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "spawn:", err)
			os.Exit(1)
		}
		emit(item(fmt.Sprintf("child-%d", cmd.Process.Pid), "pid cucu", acctRaw))
		if *mode == "orphan" {
			emit(map[string]any{"type": "done", "count": 1, "truncated": false})
			os.Exit(0)
		}
		time.Sleep(10 * time.Minute)
	case "long":
		emit(item("long1", strings.Repeat("ꦗꦮ🌧️a", 400_000), nil)) // ±5 MB satu baris
		emit(map[string]any{"type": "done", "count": 1})
	case "stderrflood":
		chunk := strings.Repeat("log deras ꦗꦮ 🔥 ", 200) + "\n"
		for i := range 4000 { // ±4 MB ke stderr, berselang-seling dengan stdout
			os.Stderr.WriteString(chunk)
			if i%400 == 0 {
				emit(item(fmt.Sprintf("f%d", i), "deras", nil))
			}
		}
		emit(map[string]any{"type": "done", "count": 10})
	case "badlines":
		out.WriteString("bukan json\n{\"type\":\"aneh\"}\n")
		emit(item("b1", "baik", nil))
		emit(map[string]any{"type": "done", "count": 1})
	case "leak":
		// pustaka ceroboh mencetak SATU cookie (bukan rahasia utuh) ke stderr dan ke log error
		v := ""
		if req.Account != nil {
			var cs []map[string]string
			_ = json.Unmarshal([]byte(req.Account.Secret), &cs)
			for _, c := range cs {
				if c["name"] == "auth_token" {
					v = c["value"]
				}
			}
		}
		fmt.Fprintln(os.Stderr, "DEBUG header Cookie: auth_token="+v+"; lang=id")
		emit(map[string]any{"type": "log", "level": "error", "msg": "login gagal token=" + v})
		out.Flush()
		os.Exit(13)
	case "nodone":
		emit(item("nd1", "tanpa done", nil))
	case "stall":
		time.Sleep(10 * time.Minute)
	case "nomatch":
		it := item("nm1", "tanpa match_type", nil)
		delete(it, "match_type")
		it["created_at_precision"] = "ngawur"
		it["platform"] = "news"
		emit(it)
		emit(map[string]any{"type": "done", "count": 1})
	default:
		os.Exit(13)
	}
}
