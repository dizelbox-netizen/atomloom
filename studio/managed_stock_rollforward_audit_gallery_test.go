//go:build !atomloom_experimental_minimal_managed_gallery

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
	fixture "github.com/dizelbox-netizen/atomloom/examples/stock-rollforward-audit"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedStockRollforwardAudit(t *testing.T) {
	const id = "stock-rollforward-audit"
	source, sample := fixture.Fixture()
	post := func(wb *local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		reply := httptest.NewRecorder()
		wb.ServeHTTP(reply, req)
		obj, err := al.Decode(reply.Body.Bytes())
		if reply.Code != 200 || err != nil {
			t.Fatalf("managed route failed: %d %v", reply.Code, err)
		}
		return obj.(al.Inputs)
	}
	inert := &local{slots: make(chan struct{}, 1)}
	page := httptest.NewRecorder()
	inert.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	_, boot, marker := strings.Cut(page.Body.String(), `<script id="embedded-example-data" type="application/json">`)
	boot, _, closed := strings.Cut(boot, "</script>")
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "reconcile_saved_stock_movements") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Сверить остатки и движения" || meta["formula"] != nil || meta["inputs"] != nil {
		t.Fatal("managed discovery must be metadata only")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong exact lazy-loaded fixture")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	inspect := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": "", "execute": false})
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ports := graph["outputs"].(al.Inputs)
	if inspect["outputs"] != nil || len(steps) != 1 || ports["audit"] != "records" ||
		steps[0].(al.Inputs)["operation"] != "records.audit_rollforward_int@1.0.0" {
		t.Fatal("Inspect must show the explicit balance audit without executing")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"audit":[{"key":"0007","opening_balance":7,"closing_balance":3,"movement_count":1,"movement_total":"-4","expected_closing":"3","difference":"0","status":"agrees"},{"key":"bulk","opening_balance":9223372036854775807,"closing_balance":-9223372036854775808,"movement_count":2,"movement_total":"18446744073709551614","expected_closing":"27670116110564327421","difference":"-36893488147419103229","status":"disagrees"},{"key":"no-ending","opening_balance":0,"closing_balance":null,"movement_count":0,"movement_total":"0","expected_closing":"0","difference":null,"status":"missing_closing"},{"key":"idle","opening_balance":0,"closing_balance":0,"movement_count":0,"movement_total":"0","expected_closing":"0","difference":"0","status":"agrees"},{"key":"new-ledger","opening_balance":null,"closing_balance":null,"movement_count":1,"movement_total":"0","expected_closing":null,"difference":null,"status":"missing_both"},{"key":"new","opening_balance":null,"closing_balance":0,"movement_count":0,"movement_total":"0","expected_closing":null,"difference":null,"status":"missing_opening"}]}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong balances, movements, exact totals or missing status: %v / %v", err, err2)
	}
}
