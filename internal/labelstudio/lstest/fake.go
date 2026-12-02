// Package lstest: server Label Studio tiruan untuk test.
package lstest

import (
	"encoding/json"
	ls "github.com/opini-riset/opini/internal/labelstudio"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fake server Label Studio tiruan dalam memori untuk test (paket ini dan paket validasi). Meniru rute
// dan bentuk JSON label-studio 1.23.2 yang dipakai Client: proyek, impor (return_task_ids), ekspor JSON,
// users, whoami, token/refresh. Bukan untuk produksi.
type Fake struct {
	Token string // token legacy yang diterima ("Token <x>")
	PAT   string // refresh token PAT yang diterima di /api/token/refresh/ (opsional)

	mu       sync.Mutex
	nextID   int64
	access   map[string]bool
	Projects map[int64]*ls.Project
	Tasks    map[int64][]*ls.ExportedTask // per proyek
	UserList []ls.User
	Requests []string // "METHOD path" untuk asersi
	AuthSeen []string // nilai header Authorization yang diterima (untuk memastikan skema benar)
	// ExpandCompletedBy: ekspor completed_by sebagai objek {id,email} alih-alih angka.
	ExpandCompletedBy bool
	// Paginate: /api/users/ dibungkus {"results": …}.
	Paginate bool
}

// NewFake membuat server tiruan dengan token legacy tok.
func NewFake(tok string) *Fake {
	return &Fake{Token: tok, nextID: 1, access: map[string]bool{}, Projects: map[int64]*ls.Project{}, Tasks: map[int64][]*ls.ExportedTask{}}
}

func (f *Fake) id() int64 { f.nextID++; return f.nextID }

func (f *Fake) authorized(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	f.AuthSeen = append(f.AuthSeen, h)
	if f.Token != "" && h == "Token "+f.Token {
		return true
	}
	if strings.HasPrefix(h, "Bearer ") && f.access[strings.TrimPrefix(h, "Bearer ")] {
		return true
	}
	return false
}

// ExpireAccess membatalkan semua access token (meniru kedaluwarsa) agar klien harus refresh.
func (f *Fake) ExpireAccess() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access = map[string]bool{}
}

// Annotate menambahkan anotasi Choices ke tugas (meniru coder bekerja di UI).
func (f *Fake) Annotate(projectID, taskID, userID int64, choice string, cancelled bool) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.Tasks[projectID] {
		if t.ID != taskID {
			continue
		}
		val, _ := json.Marshal(map[string]any{"choices": []string{choice}})
		a := ls.Annotation{ID: f.id(), CompletedBy: ls.UserRef{ID: userID}, WasCancelled: cancelled, LeadTime: 12.5,
			CreatedAt: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC),
			Result: []ls.Result{{FromName: "label", ToName: "text", Type: "choices", Value: val}}}
		if cancelled {
			a.Result = nil
		}
		t.Annotations = append(t.Annotations, a)
		return a.ID
	}
	return 0
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// ServeHTTP mengimplementasikan http.Handler.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, r.Method+" "+r.URL.Path)
	p := r.URL.Path
	if p == "/api/token/refresh/" && r.Method == http.MethodPost {
		var in struct {
			Refresh string `json:"refresh"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if f.PAT == "" || in.Refresh != f.PAT {
			writeJSON(w, 401, map[string]string{"detail": "Token is invalid"})
			return
		}
		tok := "acc" + strconv.FormatInt(f.id(), 10)
		f.access[tok] = true
		writeJSON(w, 200, map[string]string{"access": tok})
		return
	}
	if !f.authorized(r) {
		writeJSON(w, 401, map[string]string{"detail": "Authentication credentials were not provided."})
		return
	}
	switch {
	case p == "/api/current-user/whoami" && r.Method == http.MethodGet:
		writeJSON(w, 200, ls.User{ID: 1, Email: "admin@opini.local"})
	case p == "/api/users/" && r.Method == http.MethodGet:
		if f.Paginate {
			writeJSON(w, 200, map[string]any{"count": len(f.UserList), "results": f.UserList})
		} else {
			writeJSON(w, 200, f.UserList)
		}
	case p == "/api/projects/" && r.Method == http.MethodPost:
		var pr ls.Project
		if err := json.NewDecoder(r.Body).Decode(&pr); err != nil || pr.Title == "" {
			writeJSON(w, 400, map[string]string{"detail": "title wajib"})
			return
		}
		if !strings.Contains(pr.LabelConfig, "<View") {
			writeJSON(w, 400, map[string]any{"label_config": []string{"bukan XML View"}})
			return
		}
		pr.ID = f.id()
		f.Projects[pr.ID] = &pr
		writeJSON(w, 201, pr)
	case strings.HasPrefix(p, "/api/projects/"):
		rest := strings.Trim(strings.TrimPrefix(p, "/api/projects/"), "/")
		parts := strings.Split(rest, "/")
		pid, err := strconv.ParseInt(parts[0], 10, 64)
		pr := f.Projects[pid]
		if err != nil || pr == nil {
			writeJSON(w, 404, map[string]string{"detail": "Not found."})
			return
		}
		switch {
		case len(parts) == 1 && r.Method == http.MethodGet:
			writeJSON(w, 200, pr)
		case len(parts) == 2 && parts[1] == "import" && r.Method == http.MethodPost:
			var in []ls.Task
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, 400, map[string]string{"detail": "load_tasks: No data found in DATA or in FILES"})
				return
			}
			var ids []int64
			for _, t := range in {
				et := &ls.ExportedTask{ID: f.id(), Data: t.Data, Annotations: []ls.Annotation{}}
				f.Tasks[pid] = append(f.Tasks[pid], et)
				ids = append(ids, et.ID)
			}
			resp := map[string]any{"task_count": len(in), "annotation_count": 0, "prediction_count": 0}
			if r.URL.Query().Get("return_task_ids") == "true" {
				resp["task_ids"] = ids
			}
			writeJSON(w, 201, resp)
		case len(parts) == 2 && parts[1] == "export" && r.Method == http.MethodGet:
			if r.URL.Query().Get("exportType") != "JSON" {
				writeJSON(w, 400, map[string]string{"detail": "exportType"})
				return
			}
			all := r.URL.Query().Get("download_all_tasks") == "true"
			out := []map[string]any{}
			for _, t := range f.Tasks[pid] {
				if !all && len(t.Annotations) == 0 {
					continue
				}
				anns := []map[string]any{}
				for _, a := range t.Annotations {
					var cb any = a.CompletedBy.ID
					if f.ExpandCompletedBy {
						cb = map[string]any{"id": a.CompletedBy.ID, "email": "c" + strconv.FormatInt(a.CompletedBy.ID, 10) + "@opini.local"}
					}
					anns = append(anns, map[string]any{"id": a.ID, "completed_by": cb, "result": a.Result,
						"was_cancelled": a.WasCancelled, "lead_time": a.LeadTime, "created_at": a.CreatedAt, "updated_at": a.UpdatedAt})
				}
				out = append(out, map[string]any{"id": t.ID, "data": t.Data, "annotations": anns})
			}
			writeJSON(w, 200, out)
		default:
			writeJSON(w, 404, map[string]string{"detail": "Not found."})
		}
	default:
		writeJSON(w, 404, map[string]string{"detail": "Not found."})
	}
}
