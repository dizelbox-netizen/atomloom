package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestOddLotDiagnosticNeverAddsShares(t *testing.T) {
	for _, tc := range []struct{ qty, whole, rest int }{{0, 0, 0}, {9, 0, 9}, {10, 10, 0}, {19, 10, 9}, {20, 20, 0}} {
		r, err := inspectOddLot("FESH", tc.qty, 10)
		if err != nil || r.OrdersSent != 0 || r.WholeLotShares != tc.whole || r.Remainder != tc.rest {
			t.Fatalf("incorrect plan: %+v %v", r, err)
		}
	}
}

func TestOddLotRejectsMissingEvidenceAndLegacyMutationFlags(t *testing.T) {
	for _, args := range [][]string{nil, {"--quantity", "9"}, {"--quantity", "-1", "--lot", "10"}, {"--quantity", "9", "--lot", "0"}, {"--quantity", "9", "--lot", "10", "--token-file", "should-not-read"}, {"--endpoint", "production"}, {"--account", "unexpected"}} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Fatal("unsafe/unsupported command accepted", args)
		}
	}
}

func TestOddLotJSONReport(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"--ticker", "FESH", "--quantity", "9", "--lot", "10"}, &out); err != nil {
		t.Fatal(err)
	}
	var r oddLotReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Mode != "OFFLINE_DIAGNOSTIC" || r.Remainder != 9 {
		t.Fatal("invalid report", err)
	}
}
