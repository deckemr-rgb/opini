//go:build !gpu

package nlp

import "context"

// NewMultihead pada build non-gpu selalu gagal dengan ErrButuhBuildGPU.
func NewMultihead(_ context.Context, _ Options, _ *MultiheadSpec) (HeadsClassifier, error) {
	return nil, ErrButuhBuildGPU
}
