package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type calibrationResearchRequest struct {
	Schema        string    `json:"schema"`
	Mode          string    `json:"mode"`
	RawRoot       string    `json:"raw_root"`
	RootKind      string    `json:"root_kind"`
	AsOf          time.Time `json:"as_of"`
	Days          int       `json:"days"`
	WarmupDays    int       `json:"warmup_days"`
	RetrainWindow int       `json:"retrain_window"`
	BlockDays     int       `json:"block_days"`
}

func pathWithin(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func validCalibrationRequest(v calibrationResearchRequest) bool {
	return v.Schema == "calibration-research-request-v1" && (v.Mode == "calibration_network" || v.Mode == "calibration_shape") &&
		(v.RootKind == "configured_raw" || v.RootKind == "declared_raw") && !v.AsOf.IsZero() &&
		filepath.IsAbs(v.RawRoot) && filepath.Clean(v.RawRoot) == v.RawRoot && len(v.RawRoot) <= 4096
}

// A declared root is an explicit file source, never an alias for the strategy's
// configured raw. Its exact request document is captured before its first IO.
func bindCalibrationRequestContext(ctx context.Context, cfg Config, v calibrationResearchRequest) error {
	if !validCalibrationRequest(v) {
		return fmt.Errorf("invalid explicit calibration request")
	}
	base, err := filepath.Abs(cfg.BaseDir())
	if err != nil {
		return err
	}
	if v.RootKind == "declared_raw" {
		if _, ancestor := pathWithin(v.RawRoot, base); ancestor {
			return fmt.Errorf("declared raw root contains the research store")
		}
		for _, name := range []string{"models", "training-store", "forecast-store", "research-jobs", "research-inputs", "raw-recovery", "catchup-work", "model-candidates", "model-admissions", "labeled"} {
			owned := filepath.Join(base, name)
			_, a := pathWithin(owned, v.RawRoot)
			_, b := pathWithin(v.RawRoot, owned)
			if a || b {
				return fmt.Errorf("declared raw overlaps research output/evidence")
			}
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := offlineInputContext(ctx, cfg, raw); err != nil {
		return err
	}
	if v.RootKind != "declared_raw" {
		return nil
	}
	c := researchCapture(ctx)
	if c == nil {
		return fmt.Errorf("declared raw requires an admitted input capture")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.declaredRoot != "" {
		return fmt.Errorf("research source binding already set")
	}
	c.declaredRoot, c.declaredAlias = v.RawRoot, "declared-raw/"+trainingHash(raw)
	return nil
}

// The logical prefix identifies a separately captured declaration. Verification
// requires that declaration, not the continued existence of the original path.
func verifyDeclaredResearchBindings(ctx context.Context, cfg Config, v researchInputReceipt) error {
	wanted := map[string]bool{}
	declared := map[string]bool{}
	for i, entry := range v.Entries {
		if i%1024 == 0 {
			if err := workCheck(ctx); err != nil {
				return err
			}
		}
		parts := strings.Split(entry.Path, "/")
		if len(parts) >= 2 && parts[0] == "declared-raw" {
			if !trainingDigest(parts[1]) {
				return fmt.Errorf("invalid declared raw identity")
			}
			wanted[parts[1]] = true
		}
		if entry.Kind == "file" && strings.HasPrefix(entry.Path, "models/research-snapshots/") && strings.HasSuffix(entry.Path, ".json") {
			id := strings.TrimSuffix(strings.TrimPrefix(entry.Path, "models/research-snapshots/"), ".json")
			if trainingDigest(id) {
				for _, version := range entry.Versions {
					declared[id] = declared[id] || version.State == "read" && version.SHA256 == id
				}
			}
		}
	}
	for id := range wanted {
		if !declared[id] {
			return fmt.Errorf("declared raw has no acknowledged source request")
		}
		raw, err := trainingReadContext(ctx, researchInputObject(cfg, id), trainingMaxBytes)
		var request calibrationResearchRequest
		if err != nil {
			return err
		}
		if trainingHash(raw) != id || trainingJSON(raw, &request) != nil || !validCalibrationRequest(request) || request.RootKind != "declared_raw" {
			return fmt.Errorf("declared source request unavailable or invalid")
		}
	}
	return nil
}
