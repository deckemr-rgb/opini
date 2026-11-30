// Package data menyematkan kamus bahasa yang dipakai normalisasi teks (ingest).
package data

import _ "embed"

// SlangTSV kamus slang→baku (slang<TAB>baku), disusun sendiri.
//
//go:embed slang_id.tsv
var SlangTSV string

// StopwordsTXT daftar stopword Bahasa Indonesia, satu kata per baris.
//
//go:embed stopwords_id.txt
var StopwordsTXT string

// VarianTSV kamus saran varian kata kunci (kunci<TAB>varian<TAB>jenis), disusun sendiri; dipakai
// GET /api/varian (internal/search/varian.go) sebagai cadangan sebelum LLM lokal (M5).
//
//go:embed varian_id.tsv
var VarianTSV string
