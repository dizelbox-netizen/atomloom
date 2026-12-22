package kirovhouses

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestQueueUsesEditableCapAndDoesNotFetchForeignURLs(t *testing.T) {
	raw := WorkflowFormula()
	modified := strings.Replace(raw, "count = 32);", "count = 1);", 1)
	if modified == raw {
		t.Fatal("queue was not found")
	}
	_, specs, e := workflowParts(modified)
	if e != nil {
		t.Fatal(e)
	}
	spec := specs[1]
	var calls []string
	getter := func(_ context.Context, p string) ([]byte, error) {
		calls = append(calls, p)
		return []byte(sampleCard), nil
	}
	extra := strings.Replace(bootstrapCard, "1408950347", "1408950348", 1)
	var counts documentCounters
	paths := []string{bootstrapCard, extra}
	rows, n, failed, capped, e := spec.runQueue(context.Background(), getter, func(context.Context) error { return nil }, paths, &counts)
	if e != nil || n != 1 || failed != 0 || len(rows) != 1 || !capped || len(calls) != 1 || calls[0] != bootstrapCard {
		t.Fatal(n, failed, capped, calls, e)
	}
	foreign := strings.Replace(modified, `prefix = "https://ru.m2bomber.com");`, `prefix = "https://example.test");`, 1)
	// Put the bad binding directly in the named queue without altering the
	// independent URL validation in the card or catalog formula.
	if !strings.Contains(foreign, "https://example.test") {
		t.Fatal("did not edit")
	}
	spec.queueOverride = strings.Replace(spec.queueFormula(), `prefix = "https://ru.m2bomber.com");`, `prefix = "https://example.test");`, 1)
	calls = nil
	if _, _, _, _, e = spec.runQueue(context.Background(), getter, func(context.Context) error { return nil }, paths, &counts); !al.Is(e, al.Denied) || len(calls) != 0 {
		t.Fatal(calls, e)
	}
}
