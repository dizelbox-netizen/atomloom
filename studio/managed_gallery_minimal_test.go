//go:build atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestExperimentalMinimalManagedGallery(t *testing.T) {
	wb := local{slots: make(chan struct{}, 1), snapshot: std.Registry().Snapshot()}
	post := func(path, origin string, input al.Inputs, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(input)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		out, e := al.Decode(w.Body.Bytes())
		if e != nil || w.Code != status {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, status, w.Body.Bytes())
		}
		return out.(al.Inputs)
	}
	const localOrigin = "http://127.0.0.1:7071"
	const author = "/api/authoring"
	const preview = "/api/preview"
	const removed = "cutoff-source-agreement"
	list := post(author, localOrigin, al.Inputs{"action": "gallery_list_v1", "q": ""}, 200)
	items := list["items"].([]any)
	if len(list) != 2 || len(items) != 1 || list["next_cursor"] != nil {
		t.Fatal("unexpected roster")
	}
	entry := items[0].(al.Inputs)
	if entry["id"] != minimalManagedFixtureID || entry["formula"] != nil || entry["inputs"] != nil || entry["fixture"] != nil {
		t.Fatal("list did not return exact ID and metadata only")
	}
	filtered := post(author, localOrigin, al.Inputs{"action": "gallery_list_v1", "q": removed}, 200)
	if len(filtered["items"].([]any)) != 0 {
		t.Fatal("removed ID discoverable")
	}
	for _, action := range []string{"gallery_item_v1", "builtin_example"} {
		bad := post(author, localOrigin, al.Inputs{"action": action, "id": removed}, 404)
		if len(bad) != 1 || bad["error"].(al.Inputs)["code"] != string(al.Unavailable) {
			t.Fatal("removed ID unexpectedly hydrated")
		}
	}
	post(author, "http://127.0.0.1:7072", al.Inputs{"action": "gallery_item_v1", "id": minimalManagedFixtureID}, 403)
	fixed := post(author, localOrigin, al.Inputs{"action": "gallery_item_v1", "id": minimalManagedFixtureID}, 200)
	if len(fixed) != 4 || fixed["id"] != minimalManagedFixtureID ||
		fixed["formula"] != minimalManagedFixtureSource || fixed["inputs"] != minimalManagedFixtureInputs {
		t.Fatal("hydration changed the exact synthetic fixture")
	}
	if !noLegacyGallery {
		legacy := post(author, localOrigin, al.Inputs{"action": "builtin_example", "id": lazyCalendarOverlapID}, 200)
		if len(legacy) != 3 || legacy["id"] != lazyCalendarOverlapID ||
			!strings.HasPrefix(legacy["formula"].(string), "loom bundle 1;") || legacy["inputs"] == "" {
			t.Fatal("legacy exact builtin no longer available")
		}
	}
	boot, e := galleryPayload()
	if e != nil || bytes.Contains(boot, []byte(removed)) ||
		bytes.Contains(boot, []byte(minimalManagedFixtureID)) || (!noLegacyGallery && !bytes.Contains(boot, []byte(`"calendar-utc-overlaps":{"lazy":true}`))) {
		t.Fatal("managed contents leaked into bootstrap, or legacy marker missing", e)
	}
	descriptor := post(author, localOrigin, al.Inputs{"action": "atom_detail", "operation": "records.count@1.0.0"}, 200)
	atom := descriptor["atom"].(al.Inputs)
	if atom["name"] != "records.count" || atom["output"] != "int64" || atom["effect"] != "pure" {
		t.Fatal("catalog changed")
	}
	inspect := post(preview, localOrigin, al.Inputs{"formula": minimalManagedFixtureSource, "inputs": "", "execute": false}, 200)
	if inspect["outputs"] != nil || inspect["graph"].(al.Inputs)["inputs"].(al.Inputs)["rows"] != "records" {
		t.Fatal("Inspect did not stay compile-only")
	}
	run := post(preview, localOrigin, al.Inputs{"formula": minimalManagedFixtureSource,
		"inputs": minimalManagedFixtureInputs, "execute": true}, 200)
	raw, e := al.Decode([]byte(run["outputs"].(string)))
	if e != nil || len(raw.(al.Inputs)) != 1 || raw.(al.Inputs)["count"] != int64(2) {
		t.Fatal("generic Preview output mismatch", e)
	}
}
