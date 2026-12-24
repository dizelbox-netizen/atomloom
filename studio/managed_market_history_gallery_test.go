//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioMarketHistoryExperimentManagedFixtures(t *testing.T) {
	read := func(name, pin string) string {
		t.Helper()
		b, e := os.ReadFile(filepath.Join("..", "examples", "market-history-experiment", name))
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != pin {
			t.Fatal("fixture integrity", name, e)
		}
		return string(b)
	}
	decode := func(s string) al.Inputs {
		t.Helper()
		v, e := al.Decode([]byte(s))
		m, ok := v.(al.Inputs)
		if e != nil || !ok {
			t.Fatal("not exact object", e)
		}
		return m
	}
	post := func(wb *local, path string, args al.Inputs, code int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(args)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("status %d want %d: %s", w.Code, code, w.Body.String())
		}
		return decode(w.Body.String())
	}
	var cases []struct{ ID, File, SHA256 string }
	if e := json.Unmarshal([]byte(read("candidates.json", "41d36a0a05fe8436679e703f088e161b8c098bec5e9d4cb0af308de06ec7cf4a")), &cases); e != nil || len(cases) != 20 {
		t.Fatal("candidate roster", e)
	}
	input := read("input.json", "439daf903ba97a2576494460037bbf6a45d60e0ea269661361623389bf1eaf23")
	expected := decode(read("expected.json", "9a089978ad68bd1e951ecceaadc8efa11780e48acab77723da7838ad494def95"))
	inert := &local{slots: make(chan struct{}, 1)}
	found := map[string]bool{}
	var cursor any
	for i := 0; i < 2; i++ {
		q := al.Inputs{"action": "gallery_list_v1", "q": "market-history-"}
		if cursor != nil {
			q["cursor"] = cursor
		}
		page := post(inert, "/api/authoring", q, 200)
		rows, ok := page["items"].([]any)
		if !ok || len(rows) != []int{16, 4}[i] {
			t.Fatal("bounded discoverable pages")
		}
		for _, r := range rows {
			m := r.(al.Inputs)
			id := m["id"].(string)
			if found[id] || len(m) != 5 || m["format"] != "loom_bundle" {
				t.Fatal("invalid metadata", id)
			}
			found[id] = true
		}
		cursor = page["next_cursor"]
	}
	if cursor != nil || len(found) != 20 {
		t.Fatal("incomplete roster")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			if !found[c.ID] {
				t.Fatal("not discoverable")
			}
			source := read(c.File, c.SHA256)
			if len(source) > maxLazyGalleryFormula || len(input) > maxLazyGalleryInputs {
				t.Fatal("fixture exceeds bounded loader")
			}
			item := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": c.ID}, 200)
			if len(item) != 4 || item["id"] != c.ID || item["formula"] != source || item["inputs"] != input {
				t.Fatal("inert exact source/input")
			}
			help := item["meta"].(al.Inputs)["help"].(string)
			if !strings.Contains(help, "Вымышленные") || !strings.Contains(help, "Загрузка не запускает формулу") {
				t.Fatal("missing boundaries")
			}
			args := al.Inputs{"formula": source, "inputs": input, "execute": false}
			inspect := post(runner, "/api/preview", args, 200)
			if inspect["outputs"] != nil || inspect["bundle"] != true || inspect["hash"] == nil {
				t.Fatal("not inert bundle inspection")
			}
			for _, section := range []string{"", "local.paper_bar@1.0.0", "local.market_signal@1.0.0"} {
				v := post(runner, "/api/authoring", al.Inputs{"action": "visual_describe", "formula": source, "section": section}, 200)
				graph := v["graph"].(al.Inputs)
				steps := graph["steps"].([]any)
				if len(steps) == 0 || len(steps) > maxSteps || graph["inputs"] == nil || graph["outputs"] == nil {
					t.Fatal("missing bounded typed section")
				}
				for _, step := range steps {
					m := step.(al.Inputs)
					if m["output"] == nil || m["operation"] == nil || m["effect"] != "pure" {
						t.Fatal("untyped or effectful atom")
					}
				}
			}
			args["execute"] = true
			output := post(runner, "/api/preview", args, 200)
			if output["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(output["outputs"].(string)), expected[c.ID]) {
				t.Fatal("different from independent synthetic oracle")
			}
		})
	}
}
