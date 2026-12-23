//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/docx-table-reconciliation"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioDOCXTableReconciliationManagedFixture(t *testing.T) {
	const id = "docx-table-reconciliation"
	source, sample := fixture.Fixture()
	pin := func(s, h string) {
		t.Helper()
		if fmt.Sprintf("%x", sha256.Sum256([]byte(s))) != h {
			t.Fatal("fixture differs from verified CLI example")
		}
	}
	pin(source, "d7d2d3c35af2671e76a68ef94d73d299777979248720f631de0597679c89b821")
	pin(sample, "1f4e8df172f0aa9009829b8a9f4e83a439dba05a37159a52532d506ae861c58b")
	read := func(name, hash string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "examples", id, name))
		if err != nil {
			t.Fatal(err)
		}
		pin(string(b), hash)
		return string(b)
	}
	decode := func(s string) al.Inputs {
		t.Helper()
		v, err := al.Decode([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	marshal := func(v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	post := func(wb *local, path string, body al.Inputs, status int) al.Inputs {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewBufferString(marshal(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d expected %d: %s", w.Code, status, w.Body.String())
		}
		return decode(w.Body.String())
	}
	inert := &local{slots: make(chan struct{}, 1)}
	meta := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id}, 200)
	wantMeta := al.Inputs{"id": id, "label": "Сравнить ячейки таблиц двух DOCX", "kind": "Документы · текст .loom", "description": "Читает сохранённые простые таблицы Word и сравнивает текст ячеек по их позициям.", "format": "loom"}
	if !reflect.DeepEqual(meta, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("wrong inert metadata")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong hydrated fixture")
	}
	help := loaded["meta"].(al.Inputs)["help"].(string)
	if !strings.Contains(help, "только простые прямоугольные таблицы") || !strings.Contains(help, "позиции, а не смысл или перемещения") {
		t.Fatal("missing narrow positional boundary")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": sample, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	wantOps := map[string]string{"before_xml": "archive.zip_read_text@1.0.0", "after_xml": "archive.zip_read_text@1.0.0", "before_cells": "wordml.direct_body_table_cells@1.0.0", "after_cells": "wordml.direct_body_table_cells@1.0.0", "changes": "records.snapshot_diff@1.0.0"}
	if inspect["outputs"] != nil || inspect["hash"] == nil || len(steps) != len(wantOps) ||
		!reflect.DeepEqual(graph["inputs"], al.Inputs{"before": "string", "after": "string"}) ||
		!reflect.DeepEqual(graph["outputs"], al.Inputs{"before": "records", "after": "records", "changes": "records"}) {
		t.Fatal("wrong typed Inspect without execution")
	}
	for _, raw := range steps {
		step := raw.(al.Inputs)
		sid := step["id"].(string)
		op, ok := wantOps[sid]
		if !ok || step["operation"] != op || step["effect"] != "pure" {
			t.Fatal("wrong visible operation", sid)
		}
		delete(wantOps, sid)
	}
	golden := read("expected.json", "738f7a19971a0237bb655fc2be7f56a8fea865863e87a1104035fe9eb91d746b")
	want := decode(golden)
	run := func(expected al.Inputs) {
		t.Helper()
		req["execute"] = true
		v := post(runner, "/api/preview", req, 200)
		wire, ok := v["outputs"].(string)
		if !ok || v["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(wire), expected) {
			t.Fatal("wrong exact Preview")
		}
	}
	run(want)
	portable := read("flow.loom.json", "ca887363b1f898e72311f92b578ce5985f9463063b9bcc7fc83f4c2f46b2b593")
	req["formula"], req["execute"] = portable, false
	other := post(runner, "/api/preview", req, 200)
	if other["outputs"] != nil || other["hash"] != inspect["hash"] || other["canonical"] != inspect["canonical"] {
		t.Fatal("text and JSON Inspect differ")
	}
	run(want)
	req["formula"] = source
	// Edit only the after package back to before: ordinal diff disappears,
	// exact before/after cell arrays remain intact (including blank cells).
	edited := decode(sample)
	edited["after"] = edited["before"]
	req["inputs"] = marshal(edited)
	same := decode(golden)
	same["after"] = same["before"]
	same["changes"] = []any{}
	run(same)
	// Valid ZIP packages with only document XML mutated to an unsupported
	// merged-cell or ragged-row profile. Nothing is written to disk.
	mutate := func(wire, before, after string) string {
		t.Helper()
		raw, err := base64.StdEncoding.DecodeString(wire)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		out := zip.NewWriter(&b)
		changed := false
		for _, f := range z.File {
			in, e := f.Open()
			if e != nil {
				t.Fatal(e)
			}
			payload, e := io.ReadAll(in)
			ce := in.Close()
			if e != nil || ce != nil {
				t.Fatal(e, ce)
			}
			if f.Name == "word/document.xml" {
				if !strings.Contains(string(payload), before) {
					t.Fatal("mutation fixture missing")
				}
				payload = []byte(strings.Replace(string(payload), before, after, 1))
				changed = true
			}
			header := &zip.FileHeader{Name: f.Name, Method: zip.Store}
			header.SetMode(0o644)
			w, e := out.CreateHeader(header)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write(payload); e != nil {
				t.Fatal(e)
			}
		}
		if !changed {
			t.Fatal("missing document member")
		}
		if err = out.Close(); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	for _, mutation := range [][2]string{
		{`<w:tcW w:type="dxa" w:w="3000"/>`, `<w:gridSpan w:val="2"/>`},
		{`<w:tc><w:tcPr><w:tcW w:type="dxa" w:w="3000"/></w:tcPr><w:p/></w:tc>`, ""},
	} {
		bad := decode(sample)
		bad["after"] = mutate(bad["after"].(string), mutation[0], mutation[1])
		req["inputs"], req["execute"] = marshal(bad), false
		checked := post(runner, "/api/preview", req, 200)
		if checked["outputs"] != nil || checked["hash"] != inspect["hash"] {
			t.Fatal("Inspect executed invalid table")
		}
		req["execute"] = true
		if reject := post(runner, "/api/preview", req, 422); reject["outputs"] != nil {
			t.Fatal("merged/ragged table produced output")
		}
	}
	if original, inputs := fixture.Fixture(); original != source || inputs != sample {
		t.Fatal("fixture mutated")
	}
}
