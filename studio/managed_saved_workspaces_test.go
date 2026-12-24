//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioTwoManagedSavedWorkspaces(t *testing.T) {
	inert := local{slots: make(chan struct{}, 1)}
	registry := std.Registry()
	if err := webdata.Register(registry); err != nil {
		t.Fatal(err)
	}
	running := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	cases := []struct {
		id, workspace, sourceAtom string
	}{
		{"dual-saved-pagination", "AtomLoom-Dual-Saved-Pagination-Workspace.json", "http.decode_link_header@1.0.0"},
		{"kirov-saved-jpeg-binding", "workspace.json", "image.jpeg_thumbnail_png@1.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			raw, err := os.ReadFile("../examples/" + tc.id + "/" + tc.workspace)
			if err != nil {
				t.Fatal(err)
			}
			v, err := al.Decode(raw)
			if err != nil {
				t.Fatal(err)
			}
			workspace := v.(al.Inputs)
			post := func(wb local, path string, input al.Inputs) al.Inputs {
				t.Helper()
				raw, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://127.0.0.1:7071")
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				w := httptest.NewRecorder()
				wb.ServeHTTP(w, req)
				v, err := al.Decode(w.Body.Bytes())
				if w.Code != 200 || err != nil {
					t.Fatal(w.Code, err, w.Body.String())
				}
				return v.(al.Inputs)
			}
			listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": tc.id})
			items := listed["items"].([]any)
			if len(items) != 1 || listed["next_cursor"] != nil {
				t.Fatal("expected one managed card")
			}
			row := items[0].(al.Inputs)
			if len(row) != 5 || row["id"] != tc.id || row["format"] != "loom_bundle" || row["formula"] != nil || row["inputs"] != nil {
				t.Fatal("the discovery response must contain metadata only")
			}
			loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": tc.id})
			if len(loaded) != 4 || loaded["id"] != tc.id || loaded["formula"] != workspace["formula"] || loaded["inputs"] != workspace["inputs"] ||
				!strings.Contains(loaded["formula"].(string), tc.sourceAtom) {
				t.Fatal("metadata hydration differs from the maintained Workspace")
			}
			input := al.Inputs{"formula": loaded["formula"], "inputs": "", "execute": false, "contract": true}
			if compiled := post(running, "/api/preview", input); compiled["outputs"] != nil || compiled["hash"] == nil {
				t.Fatal("Inspect executed or failed to bind a plan")
			}
			delete(input, "contract")
			input["execute"] = true
			input["inputs"] = loaded["inputs"]
			result := post(running, "/api/preview", input)
			value, err := al.Decode([]byte(result["outputs"].(string)))
			if err != nil {
				t.Fatal(err)
			}
			out := value.(al.Inputs)
			if tc.id == "dual-saved-pagination" {
				a, b := out["source_a"].(al.Inputs), out["source_b"].(al.Inputs)
				if a["reason"] != "repeated_cursor" || b["reason"] != "end_of_capture" ||
					a["rounds"] != int64(2) || b["rounds"] != int64(2) ||
					a["positives"].([]any)[0].(al.Inputs)["price"] != int64(9223372036854775807) {
					t.Fatal("unexpected exact two-branch replay")
				}
			} else {
				attachment := out["attachment"].(al.Inputs)
				thumbnail := attachment["thumbnail"].(al.Inputs)
				if len(out) != 2 || len(attachment) != 2 || attachment["id"] != "m2bomber:00000000000000000061" ||
					thumbnail["width"] != int64(10) || thumbnail["height"] != int64(18) ||
					!reflect.DeepEqual(out["verified_listing"], []any{al.Inputs{"id": "m2bomber:00000000000000000061", "source": "m2bomber"}}) {
					t.Fatal("unexpected selected listing and thumbnail")
				}
				assertFixedJPEGOrientation6Thumbnail(t, workspace["inputs"], thumbnail)
			}
		})
	}
}
