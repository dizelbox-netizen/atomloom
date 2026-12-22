package kirovhouses

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWorkflowBundleRunsActualEditedDefinition(t *testing.T) {
	source := WorkflowFormula()
	edited := strings.Replace(source, "limit = 500", "limit = 4", 1)
	if edited == source {
		t.Fatal("missing editable step")
	}
	entry, specs, e := workflowParts(edited)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(entry, "formula kirov_houses;") {
		t.Fatal(entry)
	}
	calls := 0
	getter := func(_ context.Context, p string) ([]byte, error) {
		calls++
		switch p {
		case district:
			return []byte(sampleIndex), nil
		case bootstrapCard:
			return []byte(sampleCard), nil
		default:
			t.Fatalf("unexpected read path %s", p)
			return nil, al.Reject(al.Denied)
		}
	}
	out, e := collectM2WithPlans(context.Background(), getter, func(context.Context) error { return nil }, specs[0], specs[1])
	if e != nil || calls != 2 {
		t.Fatal(calls, e)
	}
	rows := out["rows"].([]any)
	if len(rows) != 1 || rows[0].(al.Inputs)["description"] != "Вымы" {
		t.Fatal(rows)
	}
	_, e = InspectFormula(edited)
	if e != nil {
		t.Fatal(e)
	}
}

func TestWorkflowBundleRejectsEditedReadAndWrongResult(t *testing.T) {
	source := WorkflowFormula()
	if _, _, e := workflowParts(strings.Replace(source,
		"origin = \"https://ru.m2bomber.com\"", "origin = \"https://example.test\"", 1)); !al.Is(e, al.Denied) {
		t.Fatalf("edited read: %v", e)
	}
	shape := strings.Replace(source, "output record = $steps.extracted;", "output record = true;", 1)
	if _, _, e := workflowParts(shape); !al.Is(e, al.Invalid) {
		t.Fatalf("contract edit: %v", e)
	}
}
