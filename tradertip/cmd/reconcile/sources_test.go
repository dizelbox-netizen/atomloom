package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/broker"
	"tradertip/internal/evidence"
	"tradertip/internal/reconciliation"
)

func sourceCommandFixture(t *testing.T) ([]string, string, string) {
	t.Helper()
	dir := t.TempDir()
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	observed := end.Add(time.Second)
	c := broker.AccountEvidence{Version: 1, AccountID: "fixture", Environment: "SANDBOX", From: start, To: end, StartedAt: observed, FinishedAt: observed, Complete: true}
	doc := func(kind string, req, res proto.Message) broker.EvidenceDocument {
		a, _ := protojson.Marshal(req)
		b, _ := protojson.Marshal(res)
		return broker.EvidenceDocument{Kind: kind, RequestedAt: observed, ReceivedAt: observed, Request: a, Response: b}
	}
	currency, limit := pb.PortfolioRequest_RUB, int32(500)
	portfolio := func(label string) broker.EvidenceDocument {
		return doc("portfolio_"+label, &pb.PortfolioRequest{AccountId: c.AccountID, Currency: &currency}, &pb.PortfolioResponse{AccountId: c.AccountID})
	}
	positions := func(label string) broker.EvidenceDocument {
		return doc("positions_"+label, &pb.PositionsRequest{AccountId: c.AccountID}, &pb.PositionsResponse{})
	}
	c.Documents = []broker.EvidenceDocument{portfolio("before"), positions("before"), doc("operations", &pb.GetOperationsByCursorRequest{AccountId: c.AccountID, From: timestamppb.New(start), To: timestamppb.New(end), Limit: &limit}, &pb.GetOperationsByCursorResponse{}), portfolio("after"), positions("after")}
	manifest, err := evidence.Store(filepath.Join(dir, "evidence"), c)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := evidence.Load(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var x reconciliation.Export
	if json.Unmarshal([]byte(emptyFixture), &x) != nil {
		t.Fatal("invalid fixture")
	}
	x.SourceSHA256 = []string{loaded.Documents[2].Reference.SHA256}
	input, bindings, fills, out := filepath.Join(dir, "export.json"), filepath.Join(dir, "bindings.json"), filepath.Join(dir, "fills.jsonl"), filepath.Join(dir, "report.json")
	for path, value := range map[string]any{input: x, bindings: reconciliation.SourceBindings{Version: 1, ManifestSHA256: loaded.Inspection.ManifestSHA256, Links: []reconciliation.SourceLink{}, Instruments: map[string]string{}}} {
		raw, _ := json.Marshal(value)
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(fills, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return []string{"--input", input, "--out", out, "--capture", manifest, "--bindings", bindings, "--fills", fills}, out, bindings
}

func TestSourceCommandUsesRetainedBytesAndCannotCertifyHistoricalBalances(t *testing.T) {
	args, out, _ := sourceCommandFixture(t)
	var stdout bytes.Buffer
	if err := run(args, &stdout); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Status, Scope, BindingsSHA256 string
		SourceCheck                   reconciliation.SourceReport
	}
	if json.Unmarshal(raw, &result) != nil || result.Status != "REQUIRES_RECONCILIATION" || result.Scope != "stored_source_and_native_fills" || len(result.BindingsSHA256) != 64 || !result.SourceCheck.SourceProjectionMatched || !result.SourceCheck.NativeProjectionMatched || result.SourceCheck.MayClearHolds {
		t.Fatal("source command returned an unsupported status", string(raw))
	}
	if !strings.Contains(stdout.String(), "holds unchanged") || !strings.Contains(stdout.String(), "REQUIRES_RECONCILIATION") {
		t.Fatal(stdout.String())
	}
	if err := run(args, &stdout); err == nil {
		t.Fatal("source report overwritten")
	}
	after, _ := os.ReadFile(out)
	if !bytes.Equal(raw, after) {
		t.Fatal("existing source report changed")
	}
}

func TestSourceCommandRequiresAllInputsAndRejectsAmbiguousBindings(t *testing.T) {
	for _, kind := range []string{"partial-flags", "duplicate-key", "unknown-field", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			args, out, bindings := sourceCommandFixture(t)
			switch kind {
			case "partial-flags":
				args = args[:6]
			case "duplicate-key":
				raw, _ := os.ReadFile(bindings)
				raw = []byte(strings.Replace(string(raw), `"version":1`, `"VERSION":2,"version":1`, 1))
				if err := os.WriteFile(bindings, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "unknown-field":
				raw, _ := os.ReadFile(bindings)
				raw = append([]byte(`{"override":true,`), raw[1:]...)
				if err := os.WriteFile(bindings, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				raw, _ := os.ReadFile(bindings)
				target := bindings + "-copy"
				if err := os.WriteFile(target, raw, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(bindings); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, bindings); err != nil {
					t.Fatal(err)
				}
			}
			if err := run(args, &bytes.Buffer{}); err == nil {
				t.Fatal("unsafe or incomplete source inputs accepted")
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatal("invalid inputs created a report")
			}
		})
	}
}
