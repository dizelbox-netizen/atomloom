package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func calibrationCommandData(t *testing.T, days int) (aistrat.Config, string) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	// macOS exposes its default temporary directory through /var or /tmp
	// symlinks. Use its physical location without weakening production guards.
	storage, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Storage.Path = storage
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("MSK", 3*3600)
	now := time.Now().In(zone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	ctx, _ := json.Marshal(aistrat.ObservationContext{Schema: aistrat.DenseFeatureSchema, IntervalMinutes: 5})
	for d := days; d >= 1; d-- {
		day := today.AddDate(0, 0, -d)
		folder := filepath.Join(root, day.Format("2006/01/02"))
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		var lines strings.Builder
		for i := 0; i < 60; i++ {
			price := fmt.Sprintf("%.6f", 100+.001*float64(i))
			columns := []string{day.Add(10*time.Hour + time.Duration(i*5)*time.Minute).Format(time.RFC3339), price, price, price, price, "100", strings.TrimSuffix(strings.Repeat("0,", 14), ","), ""}
			for len(columns) < 23 {
				columns = append(columns, "0")
			}
			columns = append(columns, "@obs:"+string(ctx))
			lines.WriteString(strings.Join(columns, "\t") + "\n")
		}
		if err := os.WriteFile(filepath.Join(folder, "SBER.txt"), []byte(lines.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return cfg, root
}

func shapeCalibrationCommandFixture(t *testing.T) (string, string, []byte) {
	t.Helper()
	cfg, root := calibrationCommandData(t, 10)
	ai := aistrat.NewAIStrategy(cfg, nil)
	report, err := ai.WalkForwardShape(root, 6, 2)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	return report.SavedCalib, root, raw
}

func TestShapeCalibrationCommandActualRebuildIsReadOnly(t *testing.T) {
	file, root, raw := shapeCalibrationCommandFixture(t)
	h := sha256.Sum256(raw)
	expected := hex.EncodeToString(h[:])
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if err := run([]string{"--shape-calibration", file, "--shape-calibration-raw-root", root, "--expected-shape-calibration-sha256", expected}, &out, &errs); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Status      string `json:"status"`
		ReadOnly    bool   `json:"readOnly"`
		Targets     int    `json:"targets"`
		Full        bool   `json:"fullProfileReady"`
		Execution   bool   `json:"executionAuthorized"`
		Live        bool   `json:"liveAuthorized"`
		Independent bool   `json:"independentImplementation"`
	}
	if json.Unmarshal(out.Bytes(), &report) != nil || report.Status != "VERIFIED_SHAPE_CALIBRATION_BINDING" || !report.ReadOnly || report.Targets != 1260 || report.Full || report.Execution || report.Live || report.Independent {
		t.Fatal("misleading CLI verification", out.String())
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("read-only command changed calibration", err)
	}
	stAfter, err := os.Stat(file)
	if err != nil || !st.ModTime().Equal(stAfter.ModTime()) {
		t.Fatal("read-only command rewrote artifact")
	}
}

func TestShapeCalibrationCommandIncompleteMixedAndUnexpectedIdentity(t *testing.T) {
	for _, args := range [][]string{
		{"--shape-calibration", "absent"},
		{"--shape-calibration-raw-root", "absent"},
		{"--shape-calibration", "absent", "--shape-calibration-raw-root", "absent", "--expected-shape-calibration-sha256", strings.Repeat("a", 64), "--compose"},
		{"--shape-calibration", "absent", "--shape-calibration-raw-root", "absent", "--expected-shape-calibration-sha256", strings.Repeat("a", 64), "--forecast-network", "absent"},
	} {
		var out, errs bytes.Buffer
		if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("invalid mode produced success", args)
		}
	}
	file, root, _ := shapeCalibrationCommandFixture(t)
	var out, errs bytes.Buffer
	if err := run([]string{"--shape-calibration", file, "--shape-calibration-raw-root", root, "--expected-shape-calibration-sha256", strings.Repeat("b", 64)}, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("untrusted exact identity produced success")
	}
}
