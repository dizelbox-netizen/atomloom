//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioResearchWorkspaceGallery(t *testing.T) {
	cases := []struct {
		id, folder, workspace, sample, expected, decision string
		frontier                                          int64
		evaluated                                         bool
		bundle                                            bool
	}{
		{"saved-source-selection-lab", "saved-source-selection-lab", "workspace.json", "input.json", "expected.json", "", 0, false, true},
		{"api-contract-replay-lab", "api-contract-replay-lab", "workspace.json", "input.json", "expected.json", "", 0, false, true},
		{"incident-handoff-lab", "incident-handoff-lab", "workspace.json", "input.json", "expected.json", "", 0, false, true},
		{"multi-source-market-registry-research", "multi-source-market-registry-research", "workspace.json", "input.json", "expected.json", "", 0, false, true},
		{"flow-calibration-grid", "flow-calibration-lab", "Flow-Calibration-Lab-Workspace.json", "input.json", "expected.json", "recommend_for_review", 1, true, true},
		{"flow-calibration-shift", "flow-calibration-lab", "Flow-Calibration-Shift-Workspace.json", "holdout-shift.input.json", "", "abstain_holdout", 1, true, true},
		{"flow-calibration-tradeoff", "flow-calibration-lab", "Flow-Calibration-Tradeoff-Workspace.json", "calibration-tradeoff.input.json", "", "abstain_calibration", 3, false, true},
		{"resource-priority-lab", "resource-priority-lab", "AtomLoom-Resource-Priority-Lab-Workspace.json", "input.json", "expected.json", "", 0, false, true},
		{"saved-paper-bar-ledger", "saved-paper-bar-ledger", "AtomLoom-Synthetic-Paper-Bar-Ledger-Workspace.json", "input.json", "expected.json", "", 0, false, true},
		{"embargoed-variant-evidence", "embargoed-variant-evidence", "Validation-Workspace.json", "validation.json", "validation-expected.json", "", 0, false, false},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			decode := func(raw string) al.Inputs {
				t.Helper()
				v, e := al.Decode([]byte(raw))
				if e != nil {
					t.Fatal(e)
				}
				m, ok := v.(al.Inputs)
				if !ok {
					t.Fatal("not an object")
				}
				return m
			}
			read := func(name string) string {
				t.Helper()
				b, e := os.ReadFile(filepath.Join("..", "examples", c.folder, name))
				if e != nil {
					t.Fatal(e)
				}
				return string(b)
			}
			post := func(wb *local, path string, args al.Inputs) al.Inputs {
				t.Helper()
				raw, e := json.Marshal(args)
				if e != nil {
					t.Fatal(e)
				}
				req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", "http://127.0.0.1:7071")
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				w := httptest.NewRecorder()
				wb.ServeHTTP(w, req)
				if w.Code != 200 {
					t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
				}
				return decode(w.Body.String())
			}
			source, inputs := read("flow.loom"), read(c.sample)
			workspace := decode(read(c.workspace))
			if len(workspace) != 4 || workspace["format"] != "atomloom.studio.workspace" || workspace["version"] != int64(1) || workspace["formula"] != source || workspace["inputs"] != inputs {
				t.Fatal("Workspace bytes diverged from original editable fixture")
			}
			// Inert server has no registry and cannot compile or execute. Discovery exposes only metadata.
			inert := &local{slots: make(chan struct{}, 1)}
			list := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": c.id})
			rows := list["items"].([]any)
			if len(rows) != 1 || list["next_cursor"] != nil {
				t.Fatal("not an exact discoverable card")
			}
			row := rows[0].(al.Inputs)
			if len(row) != 5 || row["id"] != c.id || !strings.Contains(row["kind"].(string), "учебные") {
				t.Fatal("metadata not bounded or synthetic")
			}
			loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": c.id})
			if len(loaded) != 4 || loaded["id"] != c.id || loaded["formula"] != source || loaded["inputs"] != inputs {
				t.Fatal("gallery hydration altered exact Workspace bytes")
			}
			if !strings.Contains(loaded["meta"].(al.Inputs)["help"].(string), "Загрузка не запускает формулу") {
				t.Fatal("missing manual-run boundary")
			}
			reg := std.Registry()
			if err := webdata.Register(reg); err != nil {
				t.Fatal(err)
			}
			runner := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
			request := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
			inspect := post(runner, "/api/preview", request)
			if inspect["outputs"] != nil || inspect["hash"] == nil || (inspect["bundle"] == true) != c.bundle {
				t.Fatal("Inspect executed or lost document shape")
			}
			// Only explicit Preview after Inspect runs the original supplied synthetic sample.
			request["execute"] = true
			preview := post(runner, "/api/preview", request)
			if preview["hash"] != inspect["hash"] {
				t.Fatal("plan changed")
			}
			result := decode(preview["outputs"].(string))
			if c.expected != "" && !reflect.DeepEqual(result, decode(read(c.expected))) {
				t.Fatal("different from independently produced expected fixture")
			}
			if c.decision != "" {
				held := result["holdout"].(al.Inputs)
				if result["frontier_count"] != c.frontier || held["decision"] != c.decision || held["evaluated"] != c.evaluated {
					t.Fatal("wrong calibration/holdout decision")
				}
			}
		})
	}
}
