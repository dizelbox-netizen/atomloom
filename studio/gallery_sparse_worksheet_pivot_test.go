package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	example "github.com/dizelbox-netizen/atomloom/examples/sparse-worksheet-pivot"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func assertSparseWorksheetPivot(t *testing.T, outputs string) {
	t.Helper()
	got, err := al.Decode([]byte(outputs))
	if err != nil {
		t.Fatal(err)
	}
	cell := func(row, column int64, address, kind string, value any) al.Inputs {
		return al.Inputs{"row": row, "column": column, "address": address, "kind": kind, "value": value}
	}
	want := al.Inputs{
		"cells": []any{
			cell(2, 1, "A2", "int64", int64(-9223372036854775808)),
			cell(2, 3, "C2", "string", "Север 🚦"),
			cell(2, 27, "AA2", "bool", false),
			cell(9, 2, "B9", "string", ""),
		},
		"rows": []any{
			al.Inputs{"row": int64(2), "amount": int64(-9223372036854775808), "label": "Север 🚦", "flag": false},
			al.Inputs{"row": int64(9), "note": ""},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sparse pivot outputs differ: %v", got)
	}
}

func TestStudioSparseWorksheetPivotKeepsDeclaredBranches(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	formula, sample := example.Fixture()
	p, b, err := wb.compilePreviewDocument(formula)
	if err != nil || b || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		t.Fatal("not an ordinary pure formula", err)
	}
	graph, err := compiledGraph(p, p.Canonical())
	if err != nil || len(graph.Steps) != 3 ||
		graph.Steps[0].Operation != "archive.zip_read_text@1.0.0" ||
		graph.Steps[1].Operation != "worksheet.decode_sparse@1.0.0" ||
		graph.Steps[2].Operation != "records.pivot_sparse@1.0.0" ||
		!reflect.DeepEqual(graph.Steps[2].Dependencies, []string{"cells"}) ||
		graph.OutputRefs["cells"] != "steps.cells" || graph.OutputRefs["rows"] != "steps.rows" {
		t.Fatal("unexpected stock graph/branches", err, graph)
	}
	post := func(path string, args al.Inputs, code int) string {
		t.Helper()
		raw, _ := json.Marshal(args)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("status %d want %d: %.200s", w.Code, code, w.Body.String())
		}
		return w.Body.String()
	}
	payload, e := al.Decode([]byte(sample))
	if e != nil {
		t.Fatal(e)
	}
	input := payload.(al.Inputs)
	raw := input["archive_base64"].(string)
	prior := strings.Replace(sample, raw, "marker", 1)
	insert := post("/api/authoring", al.Inputs{"action": "sample_load_text", "formula": formula, "port": "archive_base64", "text": raw, "sample": prior, "expected_plan": p.Hash()}, 200)
	var applied struct{ Sample string }
	if e := json.Unmarshal([]byte(insert), &applied); e != nil || applied.Sample != sample {
		t.Fatal("file insertion changed mapping or named member", e)
	}
	mapping := input["columns"].([]any)
	input["columns"] = mapping[:len(mapping)-1]
	data, _ := json.Marshal(input)
	bad := post("/api/preview", al.Inputs{"formula": formula, "inputs": string(data), "execute": true}, 422)
	if strings.Contains(bad, `"outputs"`) {
		t.Fatal("unmapped cell produced partial result")
	}
}
