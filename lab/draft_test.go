package lab

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type draftTestPlanner func(context.Context, string, []al.Spec, json.RawMessage) ([]byte, error)

func (f draftTestPlanner) Propose(ctx context.Context, d string, s []al.Spec, b json.RawMessage) ([]byte, error) {
	return f(ctx, d, s, b)
}

const draftFixture = `{"schema":1,"name":"demo","inputs":{"x":"string"},"steps":[{"id":"x","use":"text.trim@1.0.0","with":{"text":{"ref":"inputs.x"}}}],"outputs":{"y":{"ref":"steps.x"}}}`

func draftFixtureCases() (DraftContract, []Scenario) {
	return DraftContract{"trim", al.Ports{"x": al.String}, al.Ports{"y": al.String}, []string{"text.trim@1.0.0"}}, []Scenario{{ID: "secret-id", Input: al.Inputs{"x": " secret "}, Expected: al.Inputs{"y": "secret"}}}
}
func TestDraftIsolatedOracleAndModelErrors(t *testing.T) {
	c, examples := draftFixtureCases()
	s := std.Registry().Snapshot()
	calls := 0
	m := draftTestPlanner(func(_ context.Context, d string, specs []al.Spec, schema json.RawMessage) ([]byte, error) {
		calls++
		if d != "trim" || len(specs) != 1 || specs[0].Key() != "text.trim@1.0.0" || strings.Contains(string(schema), "secret") || string(schema) != `{"inputs":{"x":"string"},"outputs":{"y":"string"}}` {
			t.Fatal(d, specs, string(schema))
		}
		c.Inputs["x"] = al.Bool
		c.Outputs["y"] = al.Int
		examples[0].Expected["y"] = "changed"
		specs[0].Inputs["text"] = al.Int
		return []byte(draftFixture), nil
	})
	got, e := ProposeChecked(context.Background(), m, s, c, examples)
	if e != nil || calls != 1 || got.Status != "draft" || got.Cases != 1 || len(got.PlanHash) != 64 {
		t.Fatal(got, calls, e)
	}
	c, examples = draftFixtureCases()
	m = draftTestPlanner(func(context.Context, string, []al.Spec, json.RawMessage) ([]byte, error) {
		return nil, errors.New("secret-error")
	})
	if out, e := ProposeChecked(context.Background(), m, s, c, examples); !al.Is(e, al.Unavailable) || strings.Contains(e.Error(), "secret") || out != (DraftReport{}) {
		t.Fatal(out, e)
	}
}
func TestDraftRejections(t *testing.T) {
	c, ex := draftFixtureCases()
	s := std.Registry().Snapshot()
	for _, tc := range []struct {
		p    string
		code al.Code
	}{
		{strings.Replace(draftFixture, "text.trim@1.0.0", "unknown.atom@1.0.0", 1), al.Denied},
		{strings.Replace(draftFixture, `"with":{"text":{"ref":"inputs.x"}}`, `"with":{"text":{"ref":"inputs.x"},"when":{"value":true}},"control":{"op":"if","cases":{"else":"unknown.atom@1.0.0"}}`, 1), al.Denied},
		{strings.Replace(draftFixture, `"ref":"steps.x"`, `"value":"wrong"`, 1), al.Invalid},
		{strings.Repeat("a", MaxDraftBytes+1), al.Limit},
	} {
		if out, e := CheckDraft(context.Background(), s, c, []byte(tc.p), ex); !al.Is(e, tc.code) || out != (DraftReport{}) {
			t.Fatal(tc.code, out, e)
		}
	}
	m := draftTestPlanner(func(context.Context, string, []al.Spec, json.RawMessage) ([]byte, error) {
		t.Fatal("invalid cases reached planner")
		return nil, nil
	})
	if _, e := ProposeChecked(context.Background(), m, s, c, append(ex, ex[0])); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m = draftTestPlanner(func(context.Context, string, []al.Spec, json.RawMessage) ([]byte, error) {
		cancel()
		return []byte(draftFixture), nil
	})
	if _, e := ProposeChecked(ctx, m, s, c, ex); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
}

func TestDraftPlannerContextHidesValues(t *testing.T) {
	type privateKey struct{}
	c, ex := draftFixtureCases()
	deadline := time.Now().Add(time.Second)
	ctx, cancel := context.WithDeadline(context.WithValue(context.Background(), privateKey{}, "hidden"), deadline)
	defer cancel()
	m := draftTestPlanner(func(provider context.Context, _ string, _ []al.Spec, _ json.RawMessage) ([]byte, error) {
		if provider.Value(privateKey{}) != nil {
			t.Fatal("caller context value leaked")
		}
		if d, ok := provider.Deadline(); !ok || !d.Equal(deadline) {
			t.Fatal("deadline not inherited", d, ok)
		}
		cancel()
		select {
		case <-provider.Done():
			if !errors.Is(provider.Err(), context.Canceled) {
				t.Fatal(provider.Err())
			}
		default:
			t.Fatal("cancellation not propagated")
		}
		return []byte(draftFixture), nil
	})
	if out, e := ProposeChecked(ctx, m, std.Registry().Snapshot(), c, ex); !al.Is(e, al.Canceled) || out != (DraftReport{}) {
		t.Fatal(out, e)
	}
}
