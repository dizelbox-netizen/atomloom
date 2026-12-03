package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tradertip/internal/aistrat"
)

func networkCalibrationCommandFixture(t *testing.T) (string, string, []byte) {
	t.Helper()
	cfg, root := calibrationCommandData(t, 40)
	ai := aistrat.NewAIStrategy(cfg, nil)
	report, err := ai.WalkForwardForecast(root, 60, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	return report.SavedCalib, root, raw
}

func TestNetworkCalibrationCommandRebuildReadOnlyAndChangedData(t *testing.T) {
	file, root, raw := networkCalibrationCommandFixture(t)
	h := sha256.Sum256(raw)
	args := []string{"--network-calibration", file, "--calibration-raw-root", root, "--expected-calibration-sha256", hex.EncodeToString(h[:])}
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if err := run(args, &out, &errs); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Status      string `json:"status"`
		ReadOnly    bool   `json:"readOnly"`
		Targets     int    `json:"targets"`
		Independent bool   `json:"independentImplementation"`
		Full        bool   `json:"fullProfileReady"`
		Execution   bool   `json:"executionAuthorized"`
		Live        bool   `json:"liveAuthorized"`
	}
	if json.Unmarshal(out.Bytes(), &report) != nil || report.Status != "VERIFIED_NETWORK_CALIBRATION_BINDING" || !report.ReadOnly || report.Targets != 190 || report.Independent || report.Full || report.Execution || report.Live {
		t.Fatal("misleading calibration verification", out.String())
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("read-only verification changed calibration", err)
	}
	statAfter, err := os.Stat(file)
	if err != nil || !statAfter.ModTime().Equal(st.ModTime()) {
		t.Fatal("read-only verification rewrote calibration")
	}
	var c struct {
		NetworkFit struct {
			FinalModel struct {
				Fit struct {
					Inputs struct {
						Files []struct {
							Path string `json:"path"`
						} `json:"files"`
					} `json:"inputs"`
				} `json:"fit"`
			} `json:"finalModel"`
		} `json:"networkFit"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(c.NetworkFit.FinalModel.Fit.Inputs.Files[0].Path))
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(content, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errs.Reset()
	if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("changed raw data were verified")
	}
}

func TestNetworkCalibrationCommandRejectsIncompleteMixedOrWrongIdentity(t *testing.T) {
	for _, args := range [][]string{
		{"--network-calibration", "absent"},
		{"--calibration-raw-root", "absent"},
		{"--expected-calibration-sha256", strings.Repeat("a", 64)},
		{"--network-calibration", "absent", "--calibration-raw-root", "absent", "--expected-calibration-sha256", strings.Repeat("a", 64), "--compose"},
		{"--network-calibration", "absent", "--calibration-raw-root", "absent", "--expected-calibration-sha256", strings.Repeat("a", 64), "--shape-calibration", "absent"},
		{"--shape-calibration", "absent", "--calibration-raw-root", "absent"},
		{"--forecast-network", "absent", "--expected-calibration-sha256", strings.Repeat("a", 64)},
	} {
		var out, errs bytes.Buffer
		if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("invalid mode produced success", args)
		}
	}
	file, root, _ := networkCalibrationCommandFixture(t)
	var out, errs bytes.Buffer
	if err := run([]string{"--network-calibration", file, "--calibration-raw-root", root, "--expected-calibration-sha256", strings.Repeat("b", 64)}, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("wrong calibration identity verified")
	}
}
