package aistrat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLabelingFinalVerificationResumesBeforePublication(t *testing.T) {
	if !relabelStableRawIdentity {
		t.Skip("filesystem change time required")
	}
	for _, mutation := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%t", mutation), func(t *testing.T) {
			s, cfg := labelingWorkerFixture(t)
			before := catchUpView(t, cfg).id
			stopAfter := func(s *AIStrategy, marker string) LabelAllAndRetrainResult {
				t.Helper()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s.log = func(line string) {
					if strings.Contains(line, marker) {
						cancel()
					}
				}
				result, err := s.LabelAllAndRetrainContext(ctx)
				if !errors.Is(err, context.Canceled) || !result.StagingSaved || result.DatasetUpdated ||
					catchUpView(t, cfg).id != before {
					t.Fatal("private progress did not survive the stop", result, err)
				}
				return result
			}
			stopAfter(s, "full relabel candidate ready;")
			verified := stopAfter(NewAIStrategy(cfg, nil), "full relabel sources verified")
			if verified.VerifiedSources == 0 || verified.TotalSources != verified.VerifiedSources {
				t.Fatal("expected the fixture receipt to be sealed", verified)
			}
			stage, _, err := readRelabelStageContext(context.Background(), cfg)
			if err != nil || stage.Verification == nil || stage.Verification.Verified != verified.VerifiedSources {
				t.Fatal("sealed raw parts could not be recovered", err)
			}
			if mutation {
				path := filepath.Join(cfg.BaseDir(), "raw", "2026", "10", "03", "SBER.txt")
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				raw[0] = 'X'
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			restored := NewAIStrategy(cfg, nil)
			out, err := restored.LabelAllAndRetrainContext(context.Background())
			if mutation {
				if err == nil || !strings.Contains(err.Error(), "raw input changed after verification") ||
					out.DatasetUpdated || catchUpView(t, cfg).id != before {
					t.Fatal("modified bytes with preserved mtime bypassed publication fence", out, err)
				}
				return
			}
			if err != nil || !out.ModelUpdated || !out.WorkflowComplete || out.VerifiedSources != verified.VerifiedSources ||
				out.Train != 47 || out.Val != 121 || restored.mdl.fit.RawInputsSHA256 != stage.Verification.InputsSHA256 {
				t.Fatal("reopened verification changed the published fit", out, err)
			}
			receipt, err := readResearchReceipt(context.Background(), cfg, workerView(t, cfg).last.End.InputsSHA256)
			if err != nil {
				t.Fatal(err)
			}
			for _, source := range receipt.Entries {
				if source.Kind == "file" && strings.HasPrefix(source.Path, "raw/") {
					t.Fatal("resumed publication reread an already verified raw file", source.Path)
				}
			}
		})
	}
}

func TestLabelingFinalVerificationPartsBindAbsenceAndOrder(t *testing.T) {
	if !relabelStableRawIdentity {
		t.Skip("filesystem change time required")
	}
	ctx := context.Background()
	cfg := trainingTestConfig(t)
	inputs := make(map[string]string, 2*relabelVerificationPartPaths+1)
	for i := 0; i < 2*relabelVerificationPartPaths+1; i++ {
		inputs[fmt.Sprintf("raw/2026/10/03/T%04d.txt", i)] = ""
	}
	keys, digest, err := relabelVerificationPlan(inputs)
	if err != nil {
		t.Fatal(err)
	}
	v := relabelVerification{InputsSHA256: digest, Total: len(keys)}
	for v.Verified < v.Total {
		if err := verifyRelabelSourcePart(ctx, cfg, keys, inputs, &v, func() bool { return false }); err != nil {
			t.Fatal(err)
		}
	}
	if len(v.Parts) != 3 || checkRelabelSourceStamps(ctx, cfg, keys, inputs, &v) != nil {
		t.Fatal("parts did not cover the complete staged manifest", v)
	}
	v.Parts[0], v.Parts[1] = v.Parts[1], v.Parts[0]
	if err := checkRelabelSourceStamps(ctx, cfg, keys, inputs, &v); err == nil {
		t.Fatal("reordered source parts were accepted")
	}
	v.Parts[0], v.Parts[1] = v.Parts[1], v.Parts[0]
	first := filepath.Join(cfg.BaseDir(), filepath.FromSlash(keys[0]))
	if err := os.MkdirAll(filepath.Dir(first), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first, []byte("new data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkRelabelSourceStamps(ctx, cfg, keys, inputs, &v); err == nil {
		t.Fatal("source that appeared after a verified absence was accepted")
	}
}
