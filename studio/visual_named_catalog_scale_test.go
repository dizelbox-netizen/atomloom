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

func TestStudioNamedCatalogScale(t *testing.T) {
	const section = "local.selected@1.0.0"
	const source = "loom bundle 1;\ndef " + section + " {\nloom 1; formula selected; input n: int64;\noutput value = $inputs.n;\n}\nentry { loom 1; formula entry; input n: int64; let selected = " + section + "(n=$inputs.n); output answer = $steps.selected; }"
	for _, size := range []int{2048, 2049, 5000} {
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
			body := al.Inputs{"action": "visual_describe", "formula": source, "section": section}
			origin := "http://127.0.0.1:7071"
			post := func(body al.Inputs) *httptest.ResponseRecorder {
				raw, e := json.Marshal(body)
				if e != nil {
					t.Fatal(e)
				}
				req := httptest.NewRequest(http.MethodPost, origin+"/api/authoring", bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", origin)
				w := httptest.NewRecorder()
				wb.ServeHTTP(w, req)
				return w
			}
			full := post(body)
			if full.Code != 422 || !strings.Contains(full.Body.String(), `"code":"limit"`) {
				t.Fatalf("full response should exceed cap: %d %d", full.Code, full.Body.Len())
			}
			entry := al.Inputs{"action": "visual_describe", "formula": source}
			if initial := post(entry); initial.Code != 422 {
				t.Fatalf("entry full status %d", initial.Code)
			}
			entry["compact_named"] = true
			opened := post(entry)
			if opened.Code != 200 || opened.Body.Len() > 8192 {
				t.Fatalf("entry compact: %d %s", opened.Code, opened.Body.String())
			}
			raw, e := al.Decode(opened.Body.Bytes())
			if e != nil {
				t.Fatal(e)
			}
			entryView := raw.(al.Inputs)
			if entryView["section"] != "" || entryView["compact_named"] != true || len(fmt.Sprint(entryView["hash"])) != 64 || !strings.Contains(opened.Body.String(), section) {
				t.Fatal("entry navigation/pin missing")
			}
			flat := al.Inputs{"action": "visual_describe", "formula": "loom 1; formula flat; input n: int64; output value = $inputs.n;"}
			if reply := post(flat); reply.Code != 422 {
				t.Fatalf("flat full status %d", reply.Code)
			}
			flat["compact_named"] = true
			if reply := post(flat); reply.Code != 400 {
				t.Fatalf("flat compact status %d", reply.Code)
			}
			body["compact_named"] = true
			compact := post(body)
			t.Logf("registry=%d full_status=%d full_reply_bytes=%d compact_reply_bytes=%d", size, full.Code, full.Body.Len(), compact.Body.Len())
			if compact.Code != 200 || compact.Body.Len() > 8192 {
				t.Fatalf("compact: %d %s", compact.Code, compact.Body.String())
			}
			v, e := al.Decode(compact.Body.Bytes())
			if e != nil {
				t.Fatal(e)
			}
			d := v.(al.Inputs)
			if d["compact_named"] != true || d["section"] != section || d["insert_bundle_sha256"] != visualBundleIdentity(source) || len(d["insert_carriers"].([]any)) != 1 || len(d["atoms"].([]any)) != 1 {
				t.Fatalf("compact: %s", compact.Body.String())
			}
			last := post(al.Inputs{"action": "atom_search", "query": al.Inputs{"after": fmt.Sprintf("test.bulk%04d@1.0.0", size-2), "limit": int64(24)}})
			detail := post(al.Inputs{"action": "atom_detail", "operation": "test.zzlast@1.0.0"})
			if last.Code != 200 || detail.Code != 200 || !strings.Contains(last.Body.String(), `"name":"test.zzlast"`) || !strings.Contains(detail.Body.String(), `"value":"int64"`) || calls != 0 {
				t.Fatalf("metadata search/detail failed: %d %d calls=%d", last.Code, detail.Code, calls)
			}
		})
	}
}
