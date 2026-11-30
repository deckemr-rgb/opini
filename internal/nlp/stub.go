//go:build !gpu

package nlp

import "context"

// Available melaporkan apakah build ini berisi backend ONNX Runtime.
const Available = false

// New pada build non-gpu selalu gagal dengan ErrButuhBuildGPU.
func New(_ context.Context, _ Options) (Classifier, error) {
	return nil, ErrButuhBuildGPU
}
