package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioFlatCatalogScale(t *testing.T) {
	const schema = "loom 1; formula flat; input n: int64; let original = test.zzlast@1.0.0(value = $inputs.n); output value = $steps.original;"
	for _, size := range []int{10, 2048, 2049, 5000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			r := new(al.Registry)
			calls := 0
			ports := al.Ports{}
			for i := 0; i < 24; i++ {
				ports[fmt.Sprintf("source_parameter_%02d", i)] = al.String
			}
			for i := 0; i < size; i++ {
				name, inputs := fmt.Sprintf("test.bulk%04d", i), ports
				if i == size-1 {
					name, inputs = "test.zzlast", al.Ports{"value": al.Int}
				}
				if e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: inputs, Output: al.Int, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }}); e != nil {
					t.Fatal(e)
				}
			}
			wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
			post := func(body al.Inputs) *httptest.ResponseRecorder {
				raw, e := json.Marshal(body)
				if e != nil {
					t.Fatal(e)
				}
				req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://127.0.0.1:7071")
				w := httptest.NewRecorder()
				wb.ServeHTTP(w, req)
				return w
			}
			full := post(al.Inputs{"action": "visual_describe", "formula": schema})
			if size == 10 {
				if full.Code != 200 || strings.Contains(full.Body.String(), "\"compact_flat\"") {
					t.Fatalf("legacy reply: %d %s", full.Code, full.Body.String())
				}
			} else if full.Code != 422 || !strings.Contains(full.Body.String(), "\"code\":\"limit\"") {
				t.Fatalf("full cap: %d", full.Code)
			}
			compact := post(al.Inputs{"action": "visual_describe", "formula": schema, "compact_flat": true})
			if compact.Code != 200 || compact.Body.Len() > 8192 {
				t.Fatalf("compact: %d %s", compact.Code, compact.Body.String())
			}
			raw, e := al.Decode(compact.Body.Bytes())
			if e != nil {
				t.Fatal(e)
			}
			v := raw.(al.Inputs)
			if v["compact_flat"] != true || v["section"] != "" || v["rename_steps"] != true || len(v["sections"].([]any)) != 0 || len(v["atoms"].([]any)) != 1 || !strings.Contains(compact.Body.String(), "test.zzlast@1.0.0") {
				t.Fatal("compact descriptor mismatch")
			}
			last := post(al.Inputs{"action": "atom_search", "query": al.Inputs{"after": fmt.Sprintf("test.bulk%04d@1.0.0", size-2), "limit": int64(24)}})
			detail := post(al.Inputs{"action": "atom_detail", "operation": "test.zzlast@1.0.0"})
			if last.Code != 200 || detail.Code != 200 || !strings.Contains(last.Body.String(), "test.zzlast") || !strings.Contains(detail.Body.String(), "\"value\":\"int64\"") {
				t.Fatal("paged metadata")
			}
			edit := post(al.Inputs{"action": "visual_edit", "formula": schema, "mode": "append", "role": "step", "name": "", "statement": "let added = test.zzlast@1.0.0(value = $steps.original);"})
			if edit.Code != 200 {
				t.Fatalf("edit: %d %s", edit.Code, edit.Body.String())
			}
			raw, e = al.Decode(edit.Body.Bytes())
			if e != nil {
				t.Fatal(e)
			}
			next := raw.(al.Inputs)
			checked := post(al.Inputs{"action": "visual_describe", "formula": next["formula"], "compact_flat": true})
			if checked.Code != 200 || !strings.Contains(checked.Body.String(), "\"added\"") {
				t.Fatalf("recheck: %d %s", checked.Code, checked.Body.String())
			}
			if post(al.Inputs{"action": "visual_describe", "formula": schema, "compact_flat": false}).Code != 400 ||
				post(al.Inputs{"action": "visual_describe", "formula": schema, "compact_flat": true, "compact_named": true}).Code != 400 ||
				post(al.Inputs{"action": "visual_edit", "formula": schema, "compact_flat": true, "mode": "append", "role": "step", "name": "", "statement": "let added = test.zzlast@1.0.0(value = $inputs.n);"}).Code != 400 {
				t.Fatal("profile/mutation refusal")
			}
			if calls != 0 {
				t.Fatal("visual metadata unexpectedly executed handlers")
			}
		})
	}
}
