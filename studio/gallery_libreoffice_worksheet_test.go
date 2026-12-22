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
	example "github.com/dizelbox-netizen/atomloom/examples/libreoffice-worksheet"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioLibreOfficeWorksheetExactPreset(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	formula, sample := example.Fixture()
	p, b, err := wb.compilePreviewDocument(formula)
	if err != nil || b || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		t.Fatal(err)
	}
	graph, err := compiledGraph(p, p.Canonical())
	keys := map[string]string{"workbook": "archive.zip_read_text", "relationships": "archive.zip_read_text", "member": "worksheet.resolve_member", "strings_xml": "archive.zip_read_text", "shared_strings": "worksheet.decode_shared_strings", "worksheet_xml": "archive.zip_read_text", "cells": "worksheet.decode_exported_cells"}
	if err != nil || len(graph.Steps) != len(keys) || graph.OutputRefs["member"] != "steps.member" || graph.OutputRefs["cells"] != "steps.cells" {
		t.Fatal(err, graph)
	}
	for _, node := range graph.Steps {
		if node.Operation != keys[node.ID]+"@1.0.0" {
			t.Fatal(node)
		}
	}
	post := func(path string, args al.Inputs, status int) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(args)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d vs %d: %.200s", w.Code, status, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	data, e := al.Decode([]byte(sample))
	if e != nil {
		t.Fatal(e)
	}
	xlsx := data.(al.Inputs)["archive_base64"].(string)
	prior := strings.Replace(sample, xlsx, "placeholder", 1)
	patch := post("/api/authoring", al.Inputs{"action": "sample_load_text", "formula": formula, "sample": prior, "port": "archive_base64", "expected_plan": p.Hash(), "text": xlsx}, 200)
	if patch["sample"] != sample || patch["outputs"] != nil {
		t.Fatal("unexpected patch")
	}
	out := post("/api/preview", al.Inputs{"formula": formula, "inputs": sample, "execute": true}, 200)
	if out["step_values"] != nil {
		t.Fatal("ordinary preview exposed intermediate values")
	}
	assertLibreOfficeWorksheet(t, out["outputs"].(string))
	failure := post("/api/preview", al.Inputs{"formula": formula, "inputs": strings.Replace(sample, "Сверка", "сверка", 1), "execute": true}, 422)
	if failure["outputs"] != nil {
		t.Fatal("wrong sheet published partial result")
	}
}

func assertLibreOfficeWorksheet(t *testing.T, outputs string) {
	t.Helper()
	v, e := al.Decode([]byte(outputs))
	if e != nil {
		t.Fatal(e)
	}
	obj := v.(al.Inputs)
	rows := obj["cells"].([]any)
	if len(rows) != 11 || obj["member"] != "xl/worksheets/sheet2.xml" {
		t.Fatal(obj)
	}
	want := []any{al.Inputs{"address": "A2", "column": int64(1), "row": int64(2), "kind": "string", "value": "0009007199254740993"}, al.Inputs{"address": "B2", "column": int64(2), "row": int64(2), "kind": "string", "value": "Дом"}, al.Inputs{"address": "C2", "column": int64(3), "row": int64(2), "kind": "int64", "value": int64(0)}, al.Inputs{"address": "D2", "column": int64(4), "row": int64(2), "kind": "string", "value": ""}, al.Inputs{"address": "F2", "column": int64(6), "row": int64(2), "kind": "int64", "value": int64(1500000)}}
	headers := []string{"Код", "Объект", "Ноль", "Пустой текст", "Пропуск", "Сумма"}
	for i, label := range headers {
		head := al.Inputs{"address": string(rune('A'+i)) + "1", "column": int64(i + 1), "row": int64(1), "kind": "string", "value": label}
		if !reflect.DeepEqual(rows[i], head) {
			t.Fatal(rows[i])
		}
	}
	if !reflect.DeepEqual(rows[6:], want) {
		t.Fatal(rows)
	}
}
