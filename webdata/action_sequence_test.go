package webdata

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func sequenceBytes(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sequenceReadThenBrowser(t *testing.T) ([]al.Inputs, al.Inputs) {
	t.Helper()
	source, err := os.ReadFile("../examples/browser-action/formula.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := al.Decode(source)
	if err != nil {
		t.Fatal(err)
	}
	check := al.New("lookup", al.Ports{"item": al.String})
	state := check.Add("load", getKey, al.Args{"url": al.Ref("inputs.item")})
	check.Outputs["approved"] = state
	check.Outputs["verified"] = check.Add("check", "logic.equal_string@1.0.0", al.Args{"a": state, "b": al.Value("Finish")})
	address := "https://example.invalid/check"
	first := al.Inputs{"profile": "http-read", "id": "query", "document": check, "input": al.Inputs{"item": address}, "gets": []HTTPGet{{"load", address}}}
	browser := al.Inputs{"profile": "browser", "id": "page", "document": doc, "input": al.Inputs{"url": "https://page.invalid/item", "label": "Finish", "expected": "Done"},
		"bind": al.Inputs{"label": al.Inputs{"stage": "query", "output": "approved"}}}
	return []al.Inputs{first, browser}, al.Inputs{"schema": 1, "stages": al.Inputs{"query": al.Inputs{"load": "Finish"}, "page": al.Inputs{"ready": true, "check": true}}}
}

func actionSpecJSON(t *testing.T, rows []al.Inputs) []byte {
	return sequenceBytes(t, al.Inputs{"schema": 1, "stages": rows})
}

func TestActionSequenceTypedTransfer(t *testing.T) {
	rows, replay := sequenceReadThenBrowser(t)
	spec := actionSpecJSON(t, rows)
	r := std.Registry()
	p, err := PlanActionSequence(r, spec)
	if err != nil || len(p.Stages) != 2 || len(p.Scope) != 64 || p.Stages[0].VerificationStep != "check" || p.Stages[1].Bind["label"].Output != "approved" {
		t.Fatal(err, p.Scope)
	}
	if _, ok := r.Snapshot().Lookup(getKey); ok {
		t.Fatal("private handler escaped")
	}
	q, err := PlanActionSequence(r, append([]byte(" \n "), spec...))
	if err != nil || q.Scope != p.Scope {
		t.Fatal("format drift", err)
	}
	called := 0
	ctx := WithHTTPAuthorization(t.Context(), func(context.Context, string) error { called++; return errors.New("not live") })
	values := replay["stages"].(al.Inputs)
	for _, tc := range []struct {
		status                   string
		ready, checked, verified bool
		stop, delivery           string
	}{
		{"Finish", true, true, true, "", "simulated"},
		{"Finish", false, true, true, "", "skipped"},
		{"Finish", true, false, false, "page", "simulated"},
		{"Other", true, true, false, "query", ""},
	} {
		values["query"].(al.Inputs)["load"] = tc.status
		values["page"] = al.Inputs{"ready": tc.ready, "check": tc.checked}
		result, err := ReplayActionSequence(ctx, r, spec, sequenceBytes(t, replay))
		if err != nil || result.Mode != "replay" || result.Scope != p.Scope || result.Verified != tc.verified ||
			result.StoppedAt != tc.stop || len(result.Stages) < 1 || result.Stages[0].Outputs["approved"] != tc.status {
			t.Fatal(err, result)
		}
		if tc.stop == "query" {
			if len(result.Stages) != 1 {
				t.Fatal("dispatched after rejected predicate", result)
			}
		} else if len(result.Stages) != 2 || result.Stages[1].Delivery != tc.delivery || result.Stages[1].Checks["check"] != tc.checked {
			t.Fatal(result)
		}
	}
	if called != 0 {
		t.Fatal("replay reached live host")
	}
	values["query"].(al.Inputs)["load"] = "Finish"
	rows[1]["input"].(al.Inputs)["label"] = "Unexpected"
	changed := actionSpecJSON(t, rows)
	q, err = PlanActionSequence(r, changed)
	if err != nil || p.Scope == q.Scope {
		t.Fatal("input not pinned", err)
	}
	result, err := ReplayActionSequence(ctx, r, changed, sequenceBytes(t, replay))
	if !al.Is(err, al.Conflict) || result.Verified || result.StoppedAt != "page" || len(result.Stages) != 1 {
		t.Fatal(result, err)
	}
}

func TestActionSequenceRejectsAmbiguousContracts(t *testing.T) {
	bad := []func([]al.Inputs){
		func(s []al.Inputs) { s[0]["id"] = "page" },
		func(s []al.Inputs) { slices.Reverse(s) },
		func(s []al.Inputs) { s[0]["profile"] = "browser" },
		func(s []al.Inputs) { s[1]["id"] = "x/y" },
		func(s []al.Inputs) { s[1]["bearer"] = "forbidden" },
		func(s []al.Inputs) {
			s[0]["gets"] = []al.Inputs{{"url": "https://example.invalid/check", "step": "load", "header": "ignored"}}
		},
		func(s []al.Inputs) {
			s[1]["bind"] = al.Inputs{"unknown": al.Inputs{"stage": "query", "output": "approved"}}
		},
		func(s []al.Inputs) {
			s[1]["bind"] = al.Inputs{"label": al.Inputs{"stage": "query", "output": "verified"}}
		},
		func(s []al.Inputs) {
			s[1]["bind"] = al.Inputs{"label": al.Inputs{"stage": "query", "output": "missing"}}
		},
		func(s []al.Inputs) {
			s[1]["bind"] = al.Inputs{"label": al.Inputs{"stage": "page", "output": "delivery"}}
		},
		func(s []al.Inputs) { s[1]["bind"] = nil },
		func(s []al.Inputs) { s[1]["input"].(al.Inputs)["label"] = true },
		func(s []al.Inputs) { s[0]["document"].(al.Formula).Outputs["verified"] = al.Value(true) },
		func(s []al.Inputs) {
			doc := s[0]["document"].(al.Formula)
			doc.Steps[1].With["a"] = al.Value("Finish")
			doc.Steps[1].Depends = []string{"load"}
		},
	}
	for i, edit := range bad {
		rows, _ := sequenceReadThenBrowser(t)
		edit(rows)
		if _, err := PlanActionSequence(std.Registry(), actionSpecJSON(t, rows)); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	rows, _ := sequenceReadThenBrowser(t)
	ok := string(actionSpecJSON(t, rows))
	for _, bad := range []string{strings.Replace(ok, `"schema":1`, `"schema":1,"schema":1`, 1), `{"schema":1,"stages":[]}`, ok + "{}", `{"schema":1,"stages":null}`} {
		if _, err := PlanActionSequence(std.Registry(), []byte(bad)); err == nil {
			t.Fatal("accepted malformed sequence")
		}
	}
	if _, err := PlanActionSequence(std.Registry(), actionSpecJSON(t, make([]al.Inputs, MaxActionStages+1))); !al.Is(err, al.Limit) {
		t.Fatal(err)
	}
}

func TestActionSequenceValidatesSkippedRepliesBeforeEvaluation(t *testing.T) {
	rows, replies := sequenceReadThenBrowser(t)
	spec := actionSpecJSON(t, rows)
	items := replies["stages"].(al.Inputs)
	items["query"] = al.Inputs{"load": "No"}
	executed := 0
	ctx := WithHTTPOnStep(t.Context(), func(string, int, int) { executed++ })
	for _, page := range []any{nil, al.Inputs{"ready": true}, al.Inputs{"check": "yes", "ready": true},
		al.Inputs{"check": true, "ready": true, "other": false}} {
		items["page"] = page
		if _, err := ReplayActionSequence(ctx, std.Registry(), spec, sequenceBytes(t, replies)); err == nil {
			t.Fatal(page)
		}
	}
	if executed != 0 {
		t.Fatal("evaluated with malformed replies")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ReplayActionSequence(ctx, std.Registry(), spec, nil); !al.Is(err, al.Canceled) {
		t.Fatal(err)
	}
}
