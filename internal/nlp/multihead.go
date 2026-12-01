package nlp

// Model multihead hasil fine-tune (ml/finetune_multihead.ipynb, KONSEP §7 langkah 7: satu encoder
// IndoBERTweet, head sentimen + emosi dalam satu pass). File ini tanpa build tag: deteksi folder,
// validasi manifest, normalisasi teks, dan pemecahan skor per head diuji di Windows. Pemuatan ONNX
// sendiri ada di multihead_gpu.go (tag gpu).
//
// Format folder (ditulis sel ekspor notebook, disalin pengguna ke E:\opini-data\models\onnx\):
//
//	indobertweet-multihead/
//	  model.onnx      satu keluaran "logits" [batch, Σ label] = gabungan logit semua head, urut heads.json
//	  tokenizer.json  tokenizer WordPiece (BertTokenizerFast, uncased)
//	  config.json     id2label "task:label" (dibaca hugot)
//	  heads.json      manifest (MultiheadSpec)
//
// Skor per head: hugot menghitung softmax atas SEMUA logit, lalu tiap head dinormalisasi ulang atas
// irisannya sendiri. Penyebut softmax global saling meniadakan, jadi hasilnya sama persis dengan softmax
// per head (ADR-M3-finetune-multihead).

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	// MultiheadDirName nama folder model multihead di bawah <models>/onnx.
	MultiheadDirName = "indobertweet-multihead"
	// MultiheadFormat versi format heads.json yang dikenali.
	MultiheadFormat = "opini-multihead/1"
	// MultiheadModelID model_id tetap untuk label hasil model multihead (tabel labels). Versi
	// (model_version) diambil dari heads.json sehingga fine-tune ulang menghasilkan versi baru.
	MultiheadModelID = "opini/indobertweet-multihead"
	// MultiheadBaseModel encoder dasar yang di-fine-tune.
	MultiheadBaseModel = "indolem/indobertweet-base-uncased"
	// NormalizeIndoBERTweet nama normalisasi teks yang dipakai saat pelatihan (lihat NormalizeTweet).
	NormalizeIndoBERTweet = "indobertweet-v1"
	// HeadSentiment dan HeadEmotion nama head wajib.
	HeadSentiment = "sentiment"
	HeadEmotion   = "emotion"
)

// ErrMultiheadTidakAda: folder model multihead tidak ada (fine-tune belum dijalankan/disalin).
// Ini keadaan normal sebelum langkah MANUAL M3: emosi berstatus "belum tersedia".
var ErrMultiheadTidakAda = errors.New("nlp: model multihead belum tersedia")

// ErrMultiheadRusak: folder ada tetapi tidak lengkap atau manifest tidak valid.
var ErrMultiheadRusak = errors.New("nlp: model multihead tidak valid")

// Head satu kepala klasifikasi: task (kolom labels.task) + label urut indeks logit.
type Head struct {
	Task   string   `json:"task"`
	Labels []string `json:"labels"`
}

// MultiheadSpec isi heads.json.
type MultiheadSpec struct {
	Format       string `json:"format"`
	ModelID      string `json:"model_id"`
	ModelVersion string `json:"model_version"`
	BaseModel    string `json:"base_model"`
	BaseRevision string `json:"base_revision"`
	MaxTokens    int    `json:"max_tokens"`
	Normalize    string `json:"normalize"`
	OnnxFile     string `json:"onnx_file"`
	Output       string `json:"output"`
	Heads        []Head `json:"heads"`

	// Dir folder asal (diisi DetectMultihead, tidak dari JSON).
	Dir string `json:"-"`
}

// MultiheadDir lokasi baku folder model multihead untuk modelsDir (mis. E:\opini-data\models).
func MultiheadDir(modelsDir string) string {
	return filepath.Join(modelsDir, "onnx", MultiheadDirName)
}

// NumLabels jumlah total logit (semua head).
func (s *MultiheadSpec) NumLabels() int {
	n := 0
	for _, h := range s.Heads {
		n += len(h.Labels)
	}
	return n
}

// Head mengembalikan head untuk task (nil bila tidak ada).
func (s *MultiheadSpec) Head(task string) *Head {
	for i := range s.Heads {
		if s.Heads[i].Task == task {
			return &s.Heads[i]
		}
	}
	return nil
}

// IDLabel label gabungan "task:label" untuk config.json id2label.
func IDLabel(task, label string) string { return task + ":" + label }

// DetectMultihead memeriksa folder dir: mengembalikan spec bila model lengkap dan konsisten,
// ErrMultiheadTidakAda bila folder (atau heads.json) tidak ada, ErrMultiheadRusak bila tidak valid.
func DetectMultihead(dir string) (*MultiheadSpec, error) {
	if dir == "" {
		return nil, ErrMultiheadTidakAda
	}
	st, err := os.Stat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("%w: folder %s tidak ada", ErrMultiheadTidakAda, dir)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrMultiheadRusak, err)
	case !st.IsDir():
		return nil, fmt.Errorf("%w: %s bukan folder", ErrMultiheadRusak, dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, "heads.json"))
	if errors.Is(err, os.ErrNotExist) {
		// folder kosong/setengah tersalin: diperlakukan belum tersedia, bukan rusak
		return nil, fmt.Errorf("%w: heads.json tidak ada di %s", ErrMultiheadTidakAda, dir)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: baca heads.json: %w", ErrMultiheadRusak, err)
	}
	var s MultiheadSpec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%w: heads.json: %w", ErrMultiheadRusak, err)
	}
	s.Dir = dir
	if s.OnnxFile == "" {
		s.OnnxFile = "model.onnx"
	}
	if err := s.validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMultiheadRusak, err)
	}
	for _, f := range []string{s.OnnxFile, "tokenizer.json", "config.json"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Size() == 0 {
			return nil, fmt.Errorf("%w: %s tidak ada atau kosong di %s", ErrMultiheadRusak, f, dir)
		}
	}
	if err := s.checkConfig(filepath.Join(dir, "config.json")); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMultiheadRusak, err)
	}
	return &s, nil
}

func (s *MultiheadSpec) validate() error {
	if s.Format != MultiheadFormat {
		return fmt.Errorf("format %q, ingin %q", s.Format, MultiheadFormat)
	}
	if s.ModelID != MultiheadModelID {
		return fmt.Errorf("model_id %q, ingin %q", s.ModelID, MultiheadModelID)
	}
	if strings.TrimSpace(s.ModelVersion) == "" {
		return errors.New("model_version kosong")
	}
	if s.Normalize != "" && s.Normalize != NormalizeIndoBERTweet {
		return fmt.Errorf("normalize %q tidak dikenal", s.Normalize)
	}
	if s.MaxTokens < 0 || s.MaxTokens > 512 {
		return fmt.Errorf("max_tokens %d di luar 0..512", s.MaxTokens)
	}
	if strings.ContainsAny(s.OnnxFile, `/\`) {
		return fmt.Errorf("onnx_file %q harus nama file, bukan path", s.OnnxFile)
	}
	seen := map[string]bool{}
	for _, h := range s.Heads {
		if h.Task == "" || seen[h.Task] {
			return fmt.Errorf("task head kosong/duplikat %q", h.Task)
		}
		seen[h.Task] = true
		if len(h.Labels) < 2 {
			return fmt.Errorf("head %s: minimal 2 label", h.Task)
		}
		ls := map[string]bool{}
		for _, l := range h.Labels {
			if l == "" || ls[l] {
				return fmt.Errorf("head %s: label kosong/duplikat %q", h.Task, l)
			}
			ls[l] = true
		}
	}
	if !seen[HeadSentiment] || !seen[HeadEmotion] {
		return fmt.Errorf("head wajib %q dan %q", HeadSentiment, HeadEmotion)
	}
	return nil
}

// checkConfig memastikan id2label config.json = "task:label" urut heads.json (dasar pemecahan logit).
func (s *MultiheadSpec) checkConfig(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("baca config.json: %w", err)
	}
	var cfg struct {
		ID2Label map[string]string `json:"id2label"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return fmt.Errorf("config.json: %w", err)
	}
	if len(cfg.ID2Label) != s.NumLabels() {
		return fmt.Errorf("config.json id2label %d entri, heads.json %d label", len(cfg.ID2Label), s.NumLabels())
	}
	i := 0
	for _, h := range s.Heads {
		for _, l := range h.Labels {
			if got := cfg.ID2Label[strconv.Itoa(i)]; got != IDLabel(h.Task, l) {
				return fmt.Errorf("config.json id2label[%d] = %q, ingin %q", i, got, IDLabel(h.Task, l))
			}
			i++
		}
	}
	return nil
}

// SplitHeads memecah skor softmax global (panjang NumLabels, urut heads.json) menjadi label teratas per
// head. Skor tiap head dinormalisasi ulang atas irisannya (= softmax per head).
func (s *MultiheadSpec) SplitHeads(probs []float32) (map[string]Label, error) {
	if len(probs) != s.NumLabels() {
		return nil, fmt.Errorf("nlp: %d skor, ingin %d", len(probs), s.NumLabels())
	}
	out := make(map[string]Label, len(s.Heads))
	off := 0
	for _, h := range s.Heads {
		part := probs[off : off+len(h.Labels)]
		off += len(h.Labels)
		var sum float64
		best := 0
		for j, p := range part {
			if math.IsNaN(float64(p)) || p < 0 {
				return nil, fmt.Errorf("nlp: skor head %s tidak valid (%v)", h.Task, p)
			}
			sum += float64(p)
			if p > part[best] {
				best = j
			}
		}
		if sum <= 0 {
			// seluruh irisan underflow (selisih logit antar-head > ±100): tidak bisa dinormalisasi
			return nil, fmt.Errorf("nlp: skor head %s nol semua", h.Task)
		}
		out[h.Task] = Label{Label: h.Labels[best], Score: float32(float64(part[best]) / sum)}
	}
	return out, nil
}

// HeadsClassifier classifier multihead: satu pass menghasilkan label teratas setiap head.
// ClassifyBatch (Classifier) mengembalikan head sentimen saja.
type HeadsClassifier interface {
	Classifier
	ClassifyHeads(texts []string) ([]map[string]Label, error)
	Spec() *MultiheadSpec
}

var (
	// Pola sengaja memakai kelas karakter ASCII eksplisit agar identik dengan re Python di notebook
	// (\s, \S, \b Python berbasis Unicode, RE2 berbasis ASCII).
	reTweetURL     = regexp.MustCompile(`(?i:\[url\]|https?://[^\t\n\f\r ]+|www\.[^\t\n\f\r ]+)`)
	reTweetMention = regexp.MustCompile(`(?i:\[username\])|@[A-Za-z0-9_]+`)
	reSpasi        = regexp.MustCompile(`[\t\n\f\r ]+`)
)

// NormalizeTweet normalisasi "indobertweet-v1" (sama persis dengan fungsi normalize_tweet di notebook):
// karakter format/privat/tak-terdefinisi (Cf, Co, Cs, Cn: zero-width, soft hyphen, BOM, penanda arah)
// dibuang dan pemisah baris/paragraf Unicode (Zl, Zp) menjadi spasi, URL dan placeholder [URL] → "httpurl",
// mention dan [USERNAME] → "@user", huruf kecil, spasi dirapatkan. Mengikuti praproses IndoBERTweet
// (HTTPURL/@USER, model uncased); emoji dibiarkan apa adanya.
//
// Pembersihan karakter di awal diperlukan karena BertNormalizer Rust (dipakai saat pelatihan) membuang
// karakter itu, sedangkan tokenizer Go hugot (gomlx hftokenizer) tidak: tanpa ini "tweet<U+200B>dengan"
// menjadi [UNK] di Go tetapi "tweet ##dengan" di Python.
func NormalizeTweet(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.In(r, unicode.Zl, unicode.Zp):
			return ' '
		case unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs), !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z, unicode.C):
			return -1
		}
		return r
	}, s)
	s = reTweetURL.ReplaceAllString(s, " httpurl ")
	s = reTweetMention.ReplaceAllString(s, " @user ")
	s = strings.ToLower(s)
	return strings.Trim(reSpasi.ReplaceAllString(s, " "), " ")
}
