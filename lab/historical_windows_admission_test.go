package lab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestHistoricalWindowsLegacyFrozenPairCanonicalBytes(t *testing.T) {
	_, req, calls := historicalToyFixture(t, nil)
	// Old wire oracle derived independently from the exact canonical
	// property sequence in the legacy frozen-draft-shortlist check.py.
	// No marshal of FrozenShortlist or another call to freeze for want.
	contract := sha256.Sum256(req.Contract)
	incumbent := sha256.Sum256(req.Incumbent.Document)
	candidate := sha256.Sum256(req.Candidate.Document)
	want := fmt.Sprintf(`{"schema":1,"profile":"paired-shortlist-v1","metric":"exact_paired_correctness","family_adjustment":"bonferroni_all_candidates","alpha_numerator":1,"alpha_denominator":20,"contract_sha256":"%x","incumbent":{"source_sha256":"%x","plan_sha256":"%s"},"candidates":[{"source_sha256":"%x","plan_sha256":"%s"}]}`+"\n",
		contract, incumbent, req.Incumbent.PlanSHA256, candidate, req.Candidate.PlanSHA256)
	if !bytes.Equal(req.Frozen, []byte(want)) || calls.Load() != 0 {
		t.Fatal("legacy frozen pair bytes changed or freeze dispatched")
	}
}

func TestHistoricalWindowsReaderCancellationNeverDispatches(t *testing.T) {
	atoms, req, calls := historicalToyFixture(t, nil)
	for _, precanceled := range []bool{true, false} {
		ctx, stop := context.WithCancel(t.Context())
		if precanceled {
			stop()
		}
		loads := 0
		report, err := ReplayFrozenDraftWindows(ctx, atoms, req, func(readCtx context.Context) ([]byte, error) {
			loads++
			if _, ok := readCtx.Deadline(); !ok {
				t.Fatal("reader did not inherit bounded context")
			}
			stop()
			return []byte(historicalToyCases), nil
		})
		stop()
		want := 1
		if precanceled {
			want = 0
		}
		if !al.Is(err, al.Canceled) || !reflect.DeepEqual(report, HistoricalWindowsReport{}) ||
			loads != want || calls.Load() != 0 {
			t.Fatal(report, err, loads, calls.Load())
		}
	}
}

func TestHistoricalWindowsFrozenAdmissionAndUTF8(t *testing.T) {
	atoms, good, calls := historicalToyFixture(t, nil)
	third := ShortlistDocument{Document: bytes.Replace(good.Candidate.Document, []byte("shift=1"), []byte("shift=2"), 1)}
	p, err := textdsl.CompileWorkflowDocument(third.Document, al.Compiler{Atoms: atoms})
	if err != nil {
		t.Fatal(err)
	}
	third.SourceSHA256, third.PlanSHA256 = chainDigest(third.Document), p.Hash()
	larger, err := FreezeDraftShortlist(t.Context(), atoms, good.Contract, good.ContractSHA256, good.Incumbent,
		[]ShortlistDocument{good.Candidate, third})
	if err != nil || len(larger.Candidates) != 2 || calls.Load() != 0 {
		t.Fatal("larger legacy roster fixture", err, calls.Load())
	}
	// Canonical old receipt using the original multi-candidate profile.
	largerRaw := []byte(fmt.Sprintf(`{"schema":1,"profile":"paired-shortlist-v1","metric":"exact_paired_correctness","family_adjustment":"bonferroni_all_candidates","alpha_numerator":1,"alpha_denominator":20,"contract_sha256":"%s","incumbent":{"source_sha256":"%s","plan_sha256":"%s"},"candidates":[{"source_sha256":"%s","plan_sha256":"%s"},{"source_sha256":"%s","plan_sha256":"%s"}]}`+"\n",
		good.ContractSHA256, good.Incumbent.SourceSHA256, good.Incumbent.PlanSHA256,
		good.Candidate.SourceSHA256, good.Candidate.PlanSHA256, third.SourceSHA256, third.PlanSHA256))
	legacyBytes, err := json.Marshal(larger)
	if err != nil || !bytes.Equal(append(legacyBytes, '\n'), largerRaw) {
		t.Fatal("broader legacy fixture did not match independent wire oracle", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*FrozenDraftWindowsRequest, *[]byte)
		load int
		want al.Code
	}{
		{"same plan different candidate source even with its matching SHA", func(r *FrozenDraftWindowsRequest, _ *[]byte) {
			r.Candidate.Document = append(bytes.Clone(r.Candidate.Document), '\n')
			r.Candidate.SourceSHA256 = chainDigest(r.Candidate.Document)
		}, 0, al.Conflict},
		{"well shaped stale candidate plan", func(r *FrozenDraftWindowsRequest, _ *[]byte) {
			r.Candidate.PlanSHA256 = strings.Repeat("a", 64)
		}, 0, al.Conflict},
		{"valid broader legacy roster is not a valid historical pair", func(r *FrozenDraftWindowsRequest, _ *[]byte) {
			r.Frozen = largerRaw
			r.FrozenSHA256 = chainDigest(largerRaw)
		}, 0, al.Conflict},
		{"invalid raw UTF8 in windows with matching pin", func(r *FrozenDraftWindowsRequest, _ *[]byte) {
			r.Windows = bytes.Replace(r.Windows, []byte("train-b"), []byte{'b', 0xff}, 1)
			r.WindowsSHA256 = chainDigest(r.Windows)
		}, 0, al.Invalid},
		{"invalid raw UTF8 in oracle with matching pin", func(r *FrozenDraftWindowsRequest, data *[]byte) {
			*data = bytes.Replace(*data, []byte(`"case_id":"f"`), []byte{'"', 'c', 'a', 's', 'e', '_', 'i', 'd', '"', ':', '"', 'f', 0xff, '"'}, 1)
			r.CasesSHA256 = chainDigest(*data)
		}, 1, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, data, loads := good, []byte(historicalToyCases), 0
			tc.edit(&req, &data)
			r, err := ReplayFrozenDraftWindows(t.Context(), atoms, req, func(context.Context) ([]byte, error) {
				loads++
				return data, nil
			})
			if !al.Is(err, tc.want) || !reflect.DeepEqual(r, HistoricalWindowsReport{}) ||
				loads != tc.load || calls.Load() != 0 {
				t.Fatal(r, err, loads, calls.Load())
			}
		})
	}
}
