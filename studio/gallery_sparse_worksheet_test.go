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
	example "github.com/dizelbox-netizen/atomloom/examples/sparse-worksheet"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func assertSparseWorksheet(t *testing.T, outputs string) {
	t.Helper()
	got, err := al.Decode([]byte(outputs))
	if err != nil {
		t.Fatal(err)
	}
	cell := func(row, col int64, address, kind string, value any) al.Inputs {
		return al.Inputs{"row": row, "column": col, "address": address, "kind": kind, "value": value}
	}
	want := al.Inputs{"cells": []any{
		cell(2, 1, "A2", "int64", int64(-9223372036854775808)),
		cell(2, 3, "C2", "string", " Киров 🚦 & \r\n "),
		cell(2, 27, "AA2", "bool", false),
		cell(9, 2, "B9", "string", ""),
		cell(1048576, 16384, "XFD1048576", "int64", int64(9223372036854775807)),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("typed sparse golden differs: %v", got)
	}
}

func TestStudioSparseWorksheetNamedMember(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	formula, sample := example.Fixture()
	plan, bundle, err := wb.compilePreviewDocument(formula)
	if err != nil || bundle || plan.RequirePure() != nil || len(plan.Capabilities()) != 0 {
		t.Fatal("not a pure flat document", err)
	}
	steps := plan.Explain().Nodes
	if len(steps) != 2 || steps[0].Atom.Key() != "archive.zip_read_text@1.0.0" || steps[1].Atom.Key() != "worksheet.decode_sparse@1.0.0" {
		t.Fatal("not the two explicit atoms", steps)
	}
	call := func(route string, body al.Inputs, want int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/awake", bytes.NewReader(raw))
		req.URL.Path = route
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d want %d %.160s", route, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	value, err := al.Decode([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	base64 := value.(al.Inputs)["archive_base64"].(string)
	prior := strings.Replace(sample, base64, "placeholder", 1)
	body := al.Inputs{"action": "sample_load_text", "formula": formula, "port": "archive_base64", "text": base64, "sample": prior, "expected_plan": plan.Hash()}
	var author struct{ Sample string }
	if err := json.Unmarshal([]byte(call("/api/authoring", body, 200)), &author); err != nil || author.Sample != sample {
		t.Fatal("sample splice changed explicit member or archive bytes", err)
	}
	for _, path := range []string{"xl/worksheets/missing.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet4.xml"} {
		invalid := strings.Replace(sample, "xl/worksheets/sheet3.xml", path, 1)
		body := al.Inputs{"formula": formula, "inputs": invalid, "execute": true}
		if raw := call("/api/preview", body, 422); strings.Contains(raw, `"outputs"`) {
			t.Fatal("bad member produced partial output")
		}
	}
}
