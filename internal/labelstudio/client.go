// Package labelstudio adalah klien REST minimal untuk Label Studio LOKAL (profil compose `annotate`,
// 127.0.0.1:8081): buat proyek, impor tugas, ekspor anotasi, daftar pengguna. Tanpa login pihak ketiga:
// token adalah token API instans lokal yang dibuat saat setup (tasks.ps1 annotate-up) dan disimpan di
// E:\opini-data\secrets\labelstudio.env. Token tidak pernah dicetak, di-log, atau dimasukkan ke pesan error.
//
// Autentikasi (diverifikasi dari source label-studio 1.23.2, jwt_auth/auth.py + urls.py):
//   - token legacy (tanpa titik): header "Authorization: Token <token>" (butuh --enable-legacy-api-token);
//   - Personal Access Token (JWT refresh, "xxx.yyy.zzz"): ditukar ke access token lewat
//     POST /api/token/refresh/ {"refresh": …} → {"access": …}, lalu "Authorization: Bearer <access>".
package labelstudio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultURL alamat Label Studio di profil compose `annotate`.
const DefaultURL = "http://127.0.0.1:8081"

// ImportBatch jumlah tugas per permintaan impor (impor sinkron edisi Community).
const ImportBatch = 500

// maxBody batas ukuran respons yang dibaca (ekspor JSON ribuan tugas muat jauh di bawah ini).
const maxBody = 256 << 20

// Client klien Label Studio. Aman dipakai bersamaan.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client

	mu        sync.Mutex
	access    string
	accessExp time.Time
}

// Options pengaturan klien.
type Options struct {
	HTTP *http.Client
	// AllowRemote mengizinkan host non-loopback. Bawaan false: token instans hanya dikirim ke 127.0.0.1/::1/
	// localhost agar tidak bocor ke host lain karena salah konfigurasi.
	AllowRemote bool
}

// New membuat klien. baseURL wajib http(s); token wajib (tidak divalidasi isinya).
func New(baseURL, token string, opt Options) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("URL Label Studio tidak sah: %q", baseURL)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("URL Label Studio tidak boleh memuat kredensial/query/fragment")
	}
	if !opt.AllowRemote && !isLoopback(u.Hostname()) {
		return nil, fmt.Errorf("host Label Studio harus loopback (127.0.0.1/localhost), bukan %q", u.Hostname())
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("token Label Studio kosong (lihat secrets\\labelstudio.env)")
	}
	hc := opt.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	// Jangan ikuti redirect ke host lain dengan header Authorization (Go sudah membuangnya lintas host,
	// tapi redirect apa pun dari API berarti salah alamat — gagal saja).
	cp := *hc
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: u, token: token, http: &cp}, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// isJWT: PAT Label Studio berbentuk JWT tiga bagian; token legacy adalah hex/alfanumerik tanpa titik.
func isJWT(tok string) bool { return strings.Count(tok, ".") == 2 }

// APIError galat HTTP dari Label Studio (tanpa token).
type APIError struct {
	Method, Path string
	Status       int
	Body         string // dipotong
}

func (e *APIError) Error() string {
	return fmt.Sprintf("label studio %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Body)
}

func (c *Client) authHeader(ctx context.Context, force bool) (string, error) {
	if !isJWT(c.token) {
		return "Token " + c.token, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !force && c.access != "" && time.Now().Before(c.accessExp) {
		return "Bearer " + c.access, nil
	}
	body, _ := json.Marshal(map[string]string{"refresh": c.token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("/api/token/refresh/", nil), bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("label studio refresh: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("label studio refresh: %w", scrub(err))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", &APIError{Method: "POST", Path: "/api/token/refresh/", Status: resp.StatusCode, Body: trunc(b)}
	}
	var out struct {
		Access string `json:"access"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.Access == "" {
		return "", errors.New("label studio refresh: respons tanpa access token")
	}
	c.access = out.Access
	c.accessExp = time.Now().Add(4 * time.Minute) // access token LS berumur pendek; segarkan lebih awal
	return "Bearer " + c.access, nil
}

func (c *Client) endpoint(path string, q url.Values) string {
	u := *c.base
	u.Path = strings.TrimRight(c.base.Path, "/") + path
	if q != nil {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// do mengirim permintaan JSON dan men-decode respons ke out (boleh nil). 401 pada PAT → segarkan sekali.
func (c *Client) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return fmt.Errorf("label studio %s %s: encode: %w", method, path, err)
		}
	}
	for attempt := 0; ; attempt++ {
		auth, err := c.authHeader(ctx, attempt > 0)
		if err != nil {
			return err
		}
		var body io.Reader
		if payload != nil {
			body = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.endpoint(path, q), body)
		if err != nil {
			return fmt.Errorf("label studio %s %s: %w", method, path, err)
		}
		req.Header.Set("Authorization", auth)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("label studio %s %s: %w", method, path, scrub(err))
		}
		b, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		resp.Body.Close()
		if rerr != nil {
			return fmt.Errorf("label studio %s %s: baca respons: %w", method, path, rerr)
		}
		if resp.StatusCode == http.StatusUnauthorized && isJWT(c.token) && attempt == 0 {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return &APIError{Method: method, Path: path, Status: resp.StatusCode, Body: trunc(b)}
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("label studio %s %s: decode: %w", method, path, err)
		}
		return nil
	}
}

// scrub membuang URL (yang bisa memuat query) dari *url.Error; token memang tidak pernah ada di URL.
func scrub(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}

func trunc(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// Project proyek Label Studio.
type Project struct {
	ID          int64  `json:"id,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	LabelConfig string `json:"label_config,omitempty"`
	// Maksimum anotasi per tugas = jumlah coder (overlap penuh untuk α Krippendorff).
	MaximumAnnotations int  `json:"maximum_annotations,omitempty"`
	ShowSkipButton     bool `json:"show_skip_button"`
	EnableEmptyAnnot   bool `json:"enable_empty_annotation"`
	TaskNumber         int  `json:"task_number,omitempty"`
}

// CreateProject membuat proyek dan mengembalikan id-nya.
func (c *Client) CreateProject(ctx context.Context, p Project) (int64, error) {
	var out Project
	if err := c.do(ctx, http.MethodPost, "/api/projects/", nil, p, &out); err != nil {
		return 0, err
	}
	if out.ID == 0 {
		return 0, errors.New("label studio: proyek dibuat tanpa id")
	}
	return out.ID, nil
}

// GetProject membaca proyek (untuk memastikan proyek batch masih ada).
func (c *Client) GetProject(ctx context.Context, id int64) (*Project, error) {
	var out Project
	if err := c.do(ctx, http.MethodGet, "/api/projects/"+strconv.FormatInt(id, 10)+"/", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Task tugas impor: data ditampilkan ke coder (sudah dimasking, tanpa handle), meta untuk pelacakan.
type Task struct {
	Data map[string]any `json:"data"`
	Meta map[string]any `json:"meta,omitempty"`
}

type importResp struct {
	TaskCount int     `json:"task_count"`
	TaskIDs   []int64 `json:"task_ids"`
}

// ImportTasks mengimpor tugas per ImportBatch dan mengembalikan id tugas berurutan sesuai masukan.
func (c *Client) ImportTasks(ctx context.Context, projectID int64, tasks []Task) ([]int64, error) {
	ids := make([]int64, 0, len(tasks))
	q := url.Values{"return_task_ids": {"true"}}
	path := "/api/projects/" + strconv.FormatInt(projectID, 10) + "/import"
	for i := 0; i < len(tasks); i += ImportBatch {
		chunk := tasks[i:min(i+ImportBatch, len(tasks))]
		var out importResp
		if err := c.do(ctx, http.MethodPost, path, q, chunk, &out); err != nil {
			return ids, fmt.Errorf("impor tugas %d–%d: %w", i, i+len(chunk)-1, err)
		}
		if len(out.TaskIDs) != len(chunk) {
			return ids, fmt.Errorf("impor tugas %d–%d: Label Studio mengembalikan %d id (count %d), mau %d",
				i, i+len(chunk)-1, len(out.TaskIDs), out.TaskCount, len(chunk))
		}
		ids = append(ids, out.TaskIDs...)
	}
	return ids, nil
}

// UserRef completed_by di ekspor: bisa angka id atau objek {id,email,…} (expand); keduanya diterima.
type UserRef struct {
	ID    int64  `json:"id"`
	Email string `json:"email,omitempty"`
}

// UnmarshalJSON menerima angka atau objek.
func (u *UserRef) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '{' {
		type alias UserRef
		var a alias
		if err := json.Unmarshal(b, &a); err != nil {
			return err
		}
		*u = UserRef(a)
		return nil
	}
	return json.Unmarshal(b, &u.ID)
}

// Result satu region hasil anotasi (Choices: value.choices).
type Result struct {
	FromName string          `json:"from_name"`
	ToName   string          `json:"to_name"`
	Type     string          `json:"type"`
	Value    json.RawMessage `json:"value"`
}

// Choices isi value.choices untuk hasil bertipe "choices".
func (r Result) Choices() []string {
	var v struct {
		Choices []string `json:"choices"`
	}
	_ = json.Unmarshal(r.Value, &v)
	return v.Choices
}

// Annotation satu anotasi pada tugas.
type Annotation struct {
	ID           int64     `json:"id"`
	CompletedBy  UserRef   `json:"completed_by"`
	Result       []Result  `json:"result"`
	WasCancelled bool      `json:"was_cancelled"`
	LeadTime     float64   `json:"lead_time"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ExportedTask tugas hasil ekspor JSON.
type ExportedTask struct {
	ID          int64          `json:"id"`
	Data        map[string]any `json:"data"`
	Annotations []Annotation   `json:"annotations"`
}

// Export mengekspor tugas proyek beserta anotasinya (format JSON). all=false → hanya tugas yang sudah
// dianotasi (bawaan Label Studio).
func (c *Client) Export(ctx context.Context, projectID int64, all bool) ([]ExportedTask, error) {
	q := url.Values{"exportType": {"JSON"}, "download_all_tasks": {strconv.FormatBool(all)}}
	var out []ExportedTask
	if err := c.do(ctx, http.MethodGet, "/api/projects/"+strconv.FormatInt(projectID, 10)+"/export", q, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// User pengguna Label Studio lokal.
type User struct {
	ID        int64  `json:"id"`
	Email     string `json:"email"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// Users daftar pengguna organisasi (untuk memetakan coder → ls_user_id).
func (c *Client) Users(ctx context.Context) ([]User, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/api/users/", nil, nil, &raw); err != nil {
		return nil, err
	}
	// Daftar polos atau halaman DRF {"results": […]} — keduanya diterima.
	var out []User
	if err := json.Unmarshal(raw, &out); err == nil {
		return out, nil
	}
	var page struct {
		Results []User `json:"results"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("label studio /api/users/: decode: %w", err)
	}
	return page.Results, nil
}

// Whoami pengguna pemilik token (cek koneksi + token).
func (c *Client) Whoami(ctx context.Context) (*User, error) {
	var out User
	if err := c.do(ctx, http.MethodGet, "/api/current-user/whoami", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteTask removes a linked task during takedown. Already deleted is idempotent.
func (c *Client) DeleteTask(ctx context.Context, id int64) error {
	if id <= 0 {
		return errors.New("id tugas tidak sah")
	}
	err := c.do(ctx, http.MethodDelete, "/api/tasks/"+strconv.FormatInt(id, 10)+"/", nil, nil, nil)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return nil
	}
	return err
}
