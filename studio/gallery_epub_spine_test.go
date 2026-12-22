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
	epublocalspine "github.com/dizelbox-netizen/atomloom/examples/epub-local-spine"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioEPUBGalleryManualInertPreview(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	const id = "epub-local-spine"
	post := func(path string, in al.Inputs, want int) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("status/content type: %d vs %d: %.200s", w.Code, want, w.Body.String())
		}
		if bytes.Contains(w.Body.Bytes(), []byte("<p id=")) {
			t.Fatal("raw XHTML in HTTP response")
		}
		v, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	source, sample := epublocalspine.Fixture()
	fixture := post("/api/authoring", al.Inputs{"action": "builtin_example", "id": id}, 200)
	if !reflect.DeepEqual(fixture, al.Inputs{"id": id, "formula": source, "inputs": sample}) {
		t.Fatal("fixture mismatch")
	}
	page := httptest.NewRecorder()
	wb.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	if page.Code != 200 || strings.Contains(page.Body.String(), "/EPUB/sample/") ||
		strings.Contains(page.Body.String(), "formula "+id) || strings.Contains(page.Body.String(), "epub-chapter-probe") {
		t.Fatal("fixture body or XHTML leaked before opening")
	}
	p, bundle, err := wb.compilePreviewDocument(source)
	if err != nil || bundle || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		t.Fatal("unexpected recipe scope", err)
	}
	graph, err := compiledGraph(p, p.Canonical())
	if err != nil {
		t.Fatal(err)
	}
	wantNodes := map[string]string{"container": "archive.zip_read_text@1.0.0", "rootfiles": "xml.attribute_rows@1.0.0", "package_xml": "archive.zip_read_text@1.0.0", "spine": "epub.spine_members@1.0.0", "chapter_xhtml": "archive.zip_read_text@1.0.0"}
	for _, n := range graph.Steps {
		if want, ok := wantNodes[n.ID]; ok {
			if n.Operation != want {
				t.Fatal("wrong operation", n)
			}
			delete(wantNodes, n.ID)
		}
	}
	if len(wantNodes) != 0 {
		t.Fatal("missing inspectable binding steps", wantNodes)
	}
	if graph.OutputRefs["chapter_xhtml"] != "steps.chapter_xhtml" || graph.OutputRefs["spine"] != "steps.spine" {
		t.Fatal("unexpected output refs", graph.OutputRefs)
	}
	request := al.Inputs{"formula": source, "inputs": sample, "execute": false}
	if post("/api/preview", request, 200)["outputs"] != nil {
		t.Fatal("inspection ran recipe")
	}
	request["execute"] = true
	result := post("/api/preview", request, 200)
	exact, err := al.Decode([]byte(result["outputs"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	want := al.Inputs{
		"opf_member":     "EPUB/sample/book.opf",
		"chapter_member": "EPUB/sample/text/intro.xhtml",
		"chapter_xhtml":  `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Учебный EPUB</title></head><body><p id="epub-chapter-probe">Учебное вступление.</p></body></html>`,
		"spine":          []any{al.Inputs{"id": "preview", "linear": true, "member_path": "EPUB/sample/text/intro.xhtml"}, al.Inputs{"id": "appendix", "linear": false, "member_path": "EPUB/sample/notes.xhtml"}},
	}
	if !reflect.DeepEqual(exact, want) || result["step_values"] != nil {
		t.Fatalf("bad manual output %#v", exact)
	}
	pinned := al.Inputs{"formula": source, "inputs": sample, "execute": true, "epub_sample_plan": p.Hash()}
	if post("/api/preview", pinned, 200)["outputs"] != result["outputs"] {
		t.Fatal("pinned sample changed ordinary output")
	}
	pinned["epub_sample_plan"] = strings.Repeat("0", 64)
	pinned["inputs"] = "not JSON"
	if reply := post("/api/preview", pinned, 422); reply["outputs"] != nil || reply["error"].(al.Inputs)["code"] != string(al.Conflict) {
		t.Fatal("pin not checked before input processing", reply)
	}
	pinned["inputs"] = sample
	pinned["epub_sample_plan"] = p.Hash()
	pinned["formula"] = source + "\n# not exact reviewed source"
	if post("/api/preview", pinned, 422)["outputs"] != nil {
		t.Fatal("unreviewed source ran")
	}
	pinned["formula"] = source
	pinned["inputs"] = `{"archive_base64":"!","chapter_id":"preview"}`
	if post("/api/preview", pinned, 422)["outputs"] != nil {
		t.Fatal("malformed file ran")
	}
	pinned["trace"] = "top_level"
	if post("/api/preview", pinned, 400)["outputs"] != nil {
		t.Fatal("overlay accepted special preview")
	}
	request["inputs"] = strings.Replace(sample, `"chapter_id": "preview"`, `"chapter_id": "nav"`, 1)
	if post("/api/preview", request, 422)["outputs"] != nil {
		t.Fatal("non-spine selection returned partial data")
	}
}

// Call the decoded preview handler as well as the full HTTP path: the public
// router independently rejects nonempty queries and escaped path aliases.
func TestStudioEPUBPinnedPreviewExactTransport(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		origins    []string
		status     int
		code       al.Code
	}{
		{"alias", "/api/%70review", nil, 400, al.Invalid},
		{"wrong route", "/api/preview-stream", nil, 400, al.Invalid},
		{"query", "/api/preview?test=1", nil, 400, al.Invalid},
		{"empty query", "/api/preview?", nil, 400, al.Invalid},
		{"duplicate origin", "/api/preview", []string{"http://127.0.0.1:7071", "http://127.0.0.1:7071"}, 403, al.Denied},
		{"empty origin", "/api/preview", []string{""}, 403, al.Denied},
		{"wrong origin", "/api/preview", []string{"http://127.0.0.1:7072"}, 403, al.Denied},
		{"comma origin", "/api/preview", []string{"http://127.0.0.1:7071,http://127.0.0.1:7071"}, 403, al.Denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+tc.path, nil)
			for _, origin := range tc.origins {
				r.Header.Add("Origin", origin)
			}
			got := httptest.NewRecorder()
			// Deliberately bad formula/inputs and an empty registry: the
			// transport refusal must win before compilation or dispatch.
			wb := local{}
			wb.preview(got, r, al.Inputs{"formula": "not a formula", "inputs": "not JSON", "execute": true, "epub_sample_plan": strings.Repeat("0", 64)})
			reply, e := al.Decode(got.Body.Bytes())
			if e != nil || got.Code != tc.status {
				t.Fatalf("response %d, %s", got.Code, got.Body)
			}
			body := reply.(al.Inputs)
			if body["error"].(al.Inputs)["code"] != string(tc.code) || body["outputs"] != nil {
				t.Fatal(body)
			}
		})
	}
}
