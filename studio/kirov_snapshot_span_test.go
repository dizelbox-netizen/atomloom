package studio

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
	batch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
)

func TestKirovSnapshotSpanExactUTF8(t *testing.T) {
	source, _, err := replay.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	batchSource, err := batch.Bundle()
	if err != nil {
		t.Fatal(err)
	}
	pairGraph := graphView{
		Outputs: al.Ports{"new": al.Records, "price_changes": al.Records,
			"unobserved": al.Records, "next_snapshot": al.Records},
		OutputRefs: map[string]string{"new": "steps.arrivals", "price_changes": "steps.prices",
			"unobserved": "steps.unmatched", "next_snapshot": "steps.snapshot_next"},
	}
	batchGraph := graphView{
		Outputs: al.Ports{"new": al.Records, "price_changes": al.Records, "unobserved": al.Records,
			"next_snapshot": al.Records, "card_outcomes": al.Records, "coverage": al.String},
		OutputRefs: map[string]string{"new": "steps.new", "price_changes": "steps.price_changes",
			"unobserved": "steps.unobserved", "next_snapshot": "steps.next_snapshot",
			"card_outcomes": "steps.source_outcomes", "coverage": "steps.coverage"},
	}
	for _, item := range []struct {
		name, source string
		graph        graphView
	}{
		{"pair", source, pairGraph},
		{"batch", batchSource, batchGraph},
	} {
		t.Run(item.name, func(t *testing.T) {
			assertKirovSnapshotSpans(t, item.source, item.graph)
		})
	}
	// Changing only an output reference cannot opt another result into export.
	wrong := batchGraph
	wrong.OutputRefs = maps.Clone(wrong.OutputRefs)
	wrong.OutputRefs["next_snapshot"] = pairGraph.OutputRefs["next_snapshot"]
	if _, ok := kirovSnapshotSpan(batchSource, true, wrong, []byte(`{"next_snapshot":[]}`)); ok {
		t.Fatal("batch accepted pair graph reference")
	}
}

func assertKirovSnapshotSpans(t *testing.T, source string, graph graphView) {
	t.Helper()
	row := json.RawMessage("[{\"price_rub\":9223372036854775807},\n{\"price_rub\":-9223372036854775808}]")
	prefix := "{\"earlier\":\"Ё界🙂 \\\"next_snapshot\\\"\", \"next_snapshot\": "
	output := []byte(prefix + string(row) + "}")
	span, ok := kirovSnapshotSpan(source, true, graph, output)
	if !ok || span[0] != len(prefix) || string(output[span[0]:span[1]]) != string(row) {
		t.Fatalf("not exact byte span: %v", span)
	}
	boundary := func(count int) []byte {
		return []byte("{\"next_snapshot\":[\"" + strings.Repeat("x", count-4) + "\"]}")
	}
	if _, ok := kirovSnapshotSpan(source, true, graph, boundary(maxSampleTextFile)); !ok {
		t.Fatal("exact file cap rejected")
	}
	for _, tc := range []struct {
		name, source string
		bundle       bool
		graph        graphView
		body         []byte
	}{
		{"different source", source + "# edited", true, graph, output},
		{"flat", source, false, graph, output},
		{"missing declared port", source, true, graphView{}, output},
		{"absent value", source, true, graph, []byte("{\"other\":[]}")},
		{"not array", source, true, graph, []byte("{\"next_snapshot\":null}")},
		{"duplicate", source, true, graph, []byte("{\"next_snapshot\":[],\"next_snapshot\":[]}")},
		{"oversize", source, true, graph, boundary(maxSampleTextFile + 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := kirovSnapshotSpan(tc.source, tc.bundle, tc.graph, tc.body); ok {
				t.Fatal("unexpected downloadable span")
			}
		})
	}
}
