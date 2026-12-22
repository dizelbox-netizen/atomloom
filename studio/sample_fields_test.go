package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestEditableSampleFieldsAreExactAndNotExecution(t *testing.T) {
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	formula := `loom 1; formula editor; input price: money; input delta: int64; input enabled: bool; input note: string;
let result = money.multiply@1.0.0(amount = $inputs.price, factor = 2); output total = $steps.result;`
	sample := `{"price":{"currency":"RUB","minor":9223372036854775807},"delta":-9223372036854775808,"enabled":false,"note":"Цена 🏠"}`
	call := func(payload al.Inputs) *httptest.ResponseRecorder {
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		wb.ServeHTTP(out, req)
		return out
	}
	out := call(al.Inputs{"formula": formula, "inputs": sample, "execute": false, "sample_fields": true})
	var response struct {
		Fields  map[string]map[string]string `json:"sample_fields"`
		Outputs string                       `json:"outputs"`
	}
	want := map[string]map[string]string{
		"price": {"value": "9223372036854775807", "currency": "RUB"},
		"delta": {"value": "-9223372036854775808"}, "enabled": {"value": "false"}, "note": {"value": "Цена 🏠"},
	}
	if out.Code != http.StatusOK || json.Unmarshal(out.Body.Bytes(), &response) != nil ||
		response.Outputs != "" || !reflect.DeepEqual(response.Fields, want) {
		t.Fatalf("could not hydrate exact inputs: %d %s", out.Code, out.Body.String())
	}
	for _, tc := range []struct {
		code    int
		payload al.Inputs
	}{
		{400, al.Inputs{"formula": formula, "inputs": sample, "execute": true, "sample_fields": true}},
		{400, al.Inputs{"formula": formula, "inputs": "", "execute": false, "sample_fields": true}},
		{422, al.Inputs{"formula": formula, "inputs": `{"price":null}`, "execute": false, "sample_fields": true}},
		{422, al.Inputs{"formula": `loom 1; formula unsupported; input array: array; output out = $inputs.array;`, "inputs": `{"array":[]}`, "execute": false, "sample_fields": true}},
		{422, al.Inputs{"formula": formula, "inputs": sample, "execute": true}},
	} {
		if got := call(tc.payload); got.Code != tc.code {
			t.Fatalf("expected %d, got %d: %s", tc.code, got.Code, got.Body.String())
		}
	}
}
