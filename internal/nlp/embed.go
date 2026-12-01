package nlp

// Prefiks wajib model keluarga e5 (intfloat/multilingual-e5-*): kueri pencarian diberi "query: ",
// dokumen/post yang diindeks diberi "passage: ". Tanpa prefiks kualitas retrieval turun.
const (
	E5QueryPrefix   = "query: "
	E5PassagePrefix = "passage: "
)

// E5SmallDim adalah dimensi embedding intfloat/multilingual-e5-small.
const E5SmallDim = 384

// E5MaxTokens adalah panjang posisi maksimum e5 (XLM-R): 512 token termasuk token khusus.
const E5MaxTokens = 512

// Embedder menghasilkan embedding kalimat (mean pooling atas attention mask + normalisasi L2).
type Embedder interface {
	// EmbedBatch mengembalikan satu vektor per teks, urutan sama dengan input. Teks dipakai
	// apa adanya: pemanggil bertanggung jawab menambahkan prefiks e5.
	EmbedBatch(texts []string) ([][]float32, error)
	Close() error
}
