//go:build gpu

package nlp

import (
	"context"
	"fmt"
	"math"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/backends"
	"github.com/knights-analytics/hugot/pipelines"
)

// Entailment uses the three-way model logits, including neutral. Each pair is
// encoded as premise then hypothesis using the model's paired tokenizer.
func Entailment(ctx context.Context, opts Options, pairs [][2]string) ([]float64, error) {
	sess, name, err := acquireSession(ctx, opts, "nli")
	if err != nil {
		return nil, err
	}
	defer releaseSession(name)
	pipe, err := sess.NewPipeline(hugot.ZeroShotClassificationConfig{ModelPath: opts.ModelPath, Name: name, Options: []hugot.ZeroShotClassificationOption{pipelines.WithLabels([]string{"entailment"})}})
	if err != nil {
		return nil, err
	}
	if pipe.EntailmentID < 0 {
		return nil, fmt.Errorf("model NLI tanpa label entailment")
	}
	out := make([]float64, 0, len(pairs))
	for _, pair := range pairs {
		batch := backends.NewBatch(1)
		backends.TokenizeInputPairs(batch, pipe.Model.Tokenizer, [][2]string{pair}, pipe.Model.SeparatorToken)
		if err := backends.CreateInputTensors(batch, pipe.Model); err != nil {
			batch.Destroy()
			return nil, err
		}
		if err := backends.RunSessionOnBatch(ctx, batch, pipe.BasePipeline); err != nil {
			batch.Destroy()
			return nil, err
		}
		scores, ok := batch.OutputValues[0].([][]float32)
		if !ok || len(scores) != 1 || len(scores[0]) != 3 || pipe.EntailmentID >= len(scores[0]) {
			batch.Destroy()
			return nil, fmt.Errorf("keluaran NLI tidak sesuai")
		}
		logit := float64(scores[0][pipe.EntailmentID])
		den := 0.0
		for _, v := range scores[0] {
			den += math.Exp(float64(v) - logit)
		}
		out = append(out, 1/den)
		if err := batch.Destroy(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
