package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

// Active checkpoints still acknowledge every event before returning read data.
// A sealed v2 checkpoint uses this exact byte bundle as its canonical event
// representation. The original node files are retained as redundant archives.
type researchCheckpointBundle struct {
	Version int      `json:"version"`
	Start   string   `json:"start"`
	Seed    string   `json:"seed"`
	Nodes   [][]byte `json:"nodes"`
}

func researchCheckpointBundlePath(cfg Config, h researchCheckpointHead) string {
	day, _ := time.ParseInLocation("2006-01-02", h.Day, mskZone)
	return filepath.Join(researchCheckpointRoot(cfg, day, h.Attempt), "bundle-"+h.Bundle+".json")
}

func (w *researchCheckpointWriter) retainBundleNode(raw []byte) {
	// Base64 encoding is at most 4/3 plus array punctuation. Reserve fixed
	// envelope space, and release the optional cache if it cannot fit.
	cost := ((len(raw)+2)/3)*4 + 3
	if w.bundleLimit <= 0 || cost > w.bundleLimit-1024-w.nodeBytes {
		w.bundleLimit, w.nodeBytes, w.nodes = 0, 0, nil
		return
	}
	w.nodes = append(w.nodes, append([]byte(nil), raw...))
	w.nodeBytes += cost
}

func (w *researchCheckpointWriter) bundleReady() bool {
	return w != nil && w.bundleLimit > 0 && w.head.Count > 0 && len(w.nodes) == w.head.Count && w.nodeBytes+1024 <= w.bundleLimit
}

// No market/model IO or additional quota is created here: these are the same
// already-owned acknowledged metadata bytes, bounded by the pending allowance.
func (w *researchCheckpointWriter) prepareBundle() error {
	if !w.bundleReady() {
		return nil // Backward-compatible v1 for oversized/unretained prefixes.
	}
	raw, err := json.Marshal(researchCheckpointBundle{Version: 1, Start: w.head.Start, Seed: w.head.Seed, Nodes: w.nodes})
	if err != nil || len(raw) > w.bundleLimit || len(raw) > researchReceiptMaxBytes {
		return fmt.Errorf("sealed input checkpoint bundle exceeds owned metadata bound")
	}
	h := w.head
	h.Version, h.Bundle = 2, trainingHash(raw)
	path := researchCheckpointBundlePath(w.cfg, h)
	if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("sealed input checkpoint bundle already exists or is unavailable")
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		return err
	}
	w.head = h
	return nil
}

func readResearchCheckpointBundleContext(ctx context.Context, cfg Config, h researchCheckpointHead) ([][]byte, error) {
	if h.Version == 1 && h.Bundle == "" {
		return nil, nil
	}
	if h.Version != 2 || !trainingDigest(h.Bundle) || !dailyAttemptIdentity(h.Attempt) || !trainingDigest(h.Start) || !trainingDigest(h.Seed) || h.Count < 1 || h.Count > researchCheckpointMaxEvents || h.Receipt == "" {
		return nil, fmt.Errorf("invalid sealed input checkpoint bundle binding")
	}
	raw, err := trainingReadContext(ctx, researchCheckpointBundlePath(cfg, h), researchReceiptMaxBytes)
	if err != nil || trainingHash(raw) != h.Bundle {
		return nil, fmt.Errorf("sealed input checkpoint bundle unavailable or changed")
	}
	var bundle researchCheckpointBundle
	if trainingJSON(raw, &bundle) != nil || bundle.Version != 1 || bundle.Start != h.Start || bundle.Seed != h.Seed || len(bundle.Nodes) != h.Count {
		return nil, fmt.Errorf("sealed input checkpoint bundle content binding changed")
	}
	for _, node := range bundle.Nodes {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if len(node) == 0 || len(node) > researchCheckpointNodeBytes {
			return nil, fmt.Errorf("sealed input checkpoint node exceeds boundary")
		}
	}
	return bundle.Nodes, nil
}

func researchCheckpointNodeContext(ctx context.Context, cfg Config, h researchCheckpointHead, n int, packed [][]byte) ([]byte, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if n < 1 || n > h.Count {
		return nil, fmt.Errorf("input checkpoint node index outside acknowledged prefix")
	}
	if h.Version == 2 {
		if len(packed) != h.Count {
			return nil, fmt.Errorf("sealed input checkpoint nodes unavailable")
		}
		return packed[n-1], nil
	}
	day, err := time.ParseInLocation("2006-01-02", h.Day, mskZone)
	if err != nil || h.Version != 1 {
		return nil, fmt.Errorf("invalid input checkpoint node source")
	}
	return trainingReadContext(ctx, researchCheckpointNodePath(researchCheckpointRoot(cfg, day, h.Attempt), n), researchCheckpointNodeBytes)
}
