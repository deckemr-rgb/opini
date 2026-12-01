//go:build !gpu

package nlp

import "context"

// Available melaporkan apakah build ini berisi backend ONNX Runtime.
const Available = false

// New pada build non-gpu selalu gagal dengan ErrButuhBuildGPU.
func New(_ context.Context, _ Options) (Classifier, error) {
	return nil, ErrButuhBuildGPU
}

// NewEmbedder pada build non-gpu selalu gagal dengan ErrButuhBuildGPU.
func NewEmbedder(_ context.Context, _ Options) (Embedder, error) {
	return nil, ErrButuhBuildGPU
}

// NewTokenTagger pada build non-gpu selalu gagal dengan ErrButuhBuildGPU.
func NewTokenTagger(_ context.Context, _ Options) (TokenTagger, error) {
	return nil, ErrButuhBuildGPU
}

// TokenIDs pada build non-gpu selalu gagal dengan ErrButuhBuildGPU.
func TokenIDs(_ string, _ []string) ([][]int, error) {
	return nil, ErrButuhBuildGPU
}
