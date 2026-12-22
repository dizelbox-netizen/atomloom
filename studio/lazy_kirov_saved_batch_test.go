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
	savedbatch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioLazyKirovSavedBatch(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const id = "kirov-saved-card-batch"
	do := func(wb *local, path string, payload al.Inputs, site string, status int) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, origin+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected status %d want %d", w.Code, status)
		}
		body := w.Body.Bytes()
		if path == "/api/preview-stream" {
			lines := bytes.Split(bytes.TrimSuffix(body, []byte{'\n'}), []byte{'\n'})
			body = lines[len(lines)-1]
		}
		out, err := al.Decode(body)
		if err != nil {
			t.Fatal(err)
		}
		return out.(al.Inputs)
	}
	// Unconfigured compiler/registry proves this opening path never invokes
	// the workspace or depends on any registered executable atom.
	bare := &local{slots: make(chan struct{}, 1)}
	query := al.Inputs{"action": "builtin_example", "id": id}
	loaded := do(bare, "/api/authoring", query, "same-origin", 200)
	do(bare, "/api/authoring", query, "cross-site", 403)
	do(bare, "/api/authoring", al.Inputs{"action": "builtin_example", "id": id, "inputs": "caller attempt"}, "same-origin", 400)
	do(bare, "/api/authoring", al.Inputs{"action": "builtin_example", "id": "../" + id}, "same-origin", 404)
	wantRaw, err := os.ReadFile("../examples/kirov-saved-card-batch/kirov-saved-card-batch.workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	wantValue, err := al.Decode(wantRaw)
	if err != nil {
		t.Fatal(err)
	}
	want := wantValue.(al.Inputs)
	source, sOK := loaded["formula"].(string)
	inputs, iOK := loaded["inputs"].(string)
	if len(loaded) != 3 || loaded["id"] != id || !sOK || !iOK || source != want["formula"] || inputs != want["inputs"] ||
		len(source) > maxLazyGalleryFormula || len(inputs) > maxLazyGalleryInputs {
		t.Fatal("lazy response did not preserve exact bounded workspace")
	}
	emitted, err := savedbatch.Bundle()
	if err != nil || source != emitted {
		t.Fatal("fixed fixture different from maintained authored bundle", err)
	}
	page, err := galleryPayload()
	if err != nil || !strings.Contains(string(page), `"kirov-saved-card-batch":{"lazy":true}`) ||
		strings.Contains(string(page), "formula kirov_saved_card_batch_v1") {
		t.Fatal("batch is not lazy", err)
	}

	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	plan, bundle, err := wb.compilePreviewDocument(source)
	if err != nil || !bundle || plan.RequirePure() != nil || len(plan.Capabilities()) != 0 {
		t.Fatal("batch cannot be compiled as stock pure", err)
	}
	report := do(wb, "/api/preview", al.Inputs{"formula": source, "inputs": inputs, "execute": true}, "same-origin", 200)
	raw, ok := report["outputs"].(string)
	summary, summaryOK := report[kirovLocalSummaryKey].(al.Inputs)
	if !ok || !summaryOK || summary["profile"] != "saved_card_batch" {
		t.Fatal("ordinary Preview missing its established read-only summary")
	}
	out, err := al.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	result := out.(al.Inputs)
	if result["coverage"] != "partial_saved_cards" || len(result["card_outcomes"].([]any)) != 4 ||
		len(result["next_snapshot"].([]any)) != 4 || !strings.Contains(raw, `9223372036854775807`) {
		t.Fatal("ordinary preview did not return expected synthetic partial batch")
	}
	span, ok := report[kirovSnapshotSpanKey].([]any)
	if !ok || len(span) != 2 {
		t.Fatal("ordinary Preview lacks batch span")
	}
	start, startOK := span[0].(int64)
	end, endOK := span[1].(int64)
	if !startOK || !endOK || start < 0 || end-start < 2 || end-start > maxSampleTextFile || end > int64(len(raw)) {
		t.Fatal("invalid byte span bounds")
	}
	value := raw[start:end]
	snapshot, err := al.Decode([]byte(value))
	if err != nil || !reflect.DeepEqual(snapshot, result["next_snapshot"]) || !strings.Contains(value, "9223372036854775807") {
		t.Fatal("span differs from exact reusable batch array")
	}
	terminal := do(wb, "/api/preview-stream", al.Inputs{"formula": source, "inputs": inputs, "execute": true}, "same-origin", 200)
	streamResult, ok := terminal["result"].(al.Inputs)
	if terminal["type"] != "result" || !ok || streamResult["outputs"] != raw ||
		!reflect.DeepEqual(streamResult[kirovSnapshotSpanKey], span) {
		t.Fatal("terminal stream differs from the ordinary exact span and output")
	}
	edited := do(wb, "/api/preview", al.Inputs{"formula": source + "\n# edited", "inputs": inputs, "execute": true}, "same-origin", 200)
	if edited[kirovSnapshotSpanKey] != nil || edited["outputs"] != raw {
		t.Fatal("edited batch unexpectedly received snapshot export or modified native output")
	}
	checked := do(wb, "/api/preview", al.Inputs{"formula": source, "inputs": inputs, "execute": false}, "same-origin", 200)
	if checked[kirovSnapshotSpanKey] != nil {
		t.Fatal("input check without execution advertised snapshot export")
	}
}
