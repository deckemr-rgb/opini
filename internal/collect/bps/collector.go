package bps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/opini-riset/opini/internal/collect"
)

const Name = "bps-kabupaten"

type Collector struct{}

func (Collector) Platform() string           { return "bps" }
func (Collector) Name() string               { return Name }
func (Collector) Capabilities() collect.Caps { return collect.Caps{DateFilter: true} }

func (Collector) Collect(ctx context.Context, req collect.Request, out chan<- collect.RawItem) (string, error) {
	py := os.Getenv("OPINI_BPS_PYTHON")
	if py == "" {
		py = "python"
	}
	script := filepath.Join("workers", "bps", "collector.py")
	cmd := exec.CommandContext(ctx, py, script, "--output", req.Query, "--job", strconv.FormatInt(req.RunID, 10))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return "", &collect.Error{Kind: collect.ErrRetry, Err: fmt.Errorf("koleksi BPS: %w: %.500s", err, stderr.String())}
	}
	var receipt struct{ Manifest string }
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Manifest == "" {
		return "", &collect.Error{Kind: collect.ErrPlatformChanged, Err: errors.New("manifest BPS tidak valid")}
	}
	select {
	case out <- collect.RawItem{Platform: "bps", NativeID: strconv.FormatInt(req.RunID, 10), Raw: raw}:
		return "", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
