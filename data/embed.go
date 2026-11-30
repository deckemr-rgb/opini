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
