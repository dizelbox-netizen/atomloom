package lab

import (
	"bytes"
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestRegressionArchiveAndRejectionHistory(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	c, _ := draftFixtureCases()
	incumbent := []byte(draftFixture)
	candidate := []byte(`{"schema":1,"name":"trim_candidate","inputs":{"x":"string"},"steps":[],"outputs":{"y":{"ref":"inputs.x"}}}`)
	makeCase := func(id, x, y string) Scenario {
		return Scenario{ID: id, Input: al.Inputs{"x": x}, Expected: al.Inputs{"y": y}}
	}
	cases := []Scenario{
		makeCase("label-one", "  synthetic-example  ", "synthetic-example"),
		makeCase("label-two", "stable", "stable"),
		makeCase("label-three", " \t ", ""),
	}
	record, e := RecordDraftRegression(ctx, s, c, incumbent, candidate, cases)
	if e != nil || record.Disposition != RegressionObserved || record.Comparison.Regressions != 2 ||
		record.Comparison.Incumbent.Correct != 3 || record.Comparison.Candidate.Correct != 1 {
		t.Fatal(record, e)
	}
	raw, e := MarshalRegressionRecord(record)
	if e != nil {
		t.Fatal(e)
	}
	for _, omitted := range []string{"label-one", "synthetic-example", "stable", "expected"} {
		if bytes.Contains(raw, []byte(omitted)) {
			t.Fatal("fixture data in archive", omitted)
		}
	}
	actual, e := ParseRegressionRecord(raw)
	if e != nil || actual != record {
		t.Fatal(actual, e)
	}
	newLabel := append([]Scenario(nil), cases...)
	newLabel[0].ID = "different-metadata"
	newLabel[0].MaxSteps = 1024 // same effective limit as omitted
	same, e := RecordDraftRegression(ctx, s, c, incumbent, candidate, newLabel)
	if e != nil || same != record {
		t.Fatal(same, e)
	}
	then, e := MatchRegressionRejection(same, actual)
	if e != nil || then != RepeatedRejection {
		t.Fatal(then, e)
	}
	newOrder := []Scenario{cases[2], cases[0], cases[1]}
	stale, e := RecordDraftRegression(ctx, s, c, incumbent, candidate, newOrder)
	if e != nil || stale.Comparison != record.Comparison || stale.SuiteHash == record.SuiteHash {
		t.Fatal(stale, e)
	}
	if got, e := MatchRegressionRejection(stale, record); e != nil || got != StaleRejection {
		t.Fatal(got, e)
	}
	noReg, e := RecordDraftRegression(ctx, s, c, incumbent, incumbent, cases)
	if e != nil || noReg.Disposition != NoRegressionObserved {
		t.Fatal(noReg, e)
	}
	if got, e := MatchRegressionRejection(record, noReg); e != nil || got != NoPriorRejection {
		t.Fatal(got, e)
	}
	if got, e := MatchRegressionRejection(noReg, record); e != nil || got != StaleRejection {
		t.Fatal(got, e)
	}
	for _, corrupt := range [][]byte{
		append([]byte(" "), raw...),
		bytes.Replace(raw, []byte(`"schema":1`), []byte(`"schema":2`), 1),
		bytes.Replace(raw, []byte(`"schema":1`), []byte(`"schema":1,"schema":1`), 1),
		bytes.Replace(raw, []byte(`"schema":1`), []byte(`"schema":1,"extra":"x"`), 1),
		bytes.Replace(raw, []byte(`"regressions":2`), []byte(`"regressions":1`), 1),
		bytes.Replace(raw, []byte(RegressionObserved), []byte(NoRegressionObserved), 1),
	} {
		if _, e := ParseRegressionRecord(corrupt); !al.Is(e, al.Invalid) {
			t.Fatal(e, string(corrupt))
		}
	}
	if _, e := ParseRegressionRecord([]byte(strings.Repeat(" ", MaxRegressionRecordBytes+1))); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
