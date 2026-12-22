package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	utf16tsvimport "github.com/dizelbox-netizen/atomloom/examples/utf16-tsv-import"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSampleLoadUTF16(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	source, frozenInputs := utf16tsvimport.Fixture()
	fixture := galleryExample{Formula: source, Inputs: frozenInputs}
	plan, _, err := wb.compilePreviewDocument(fixture.Formula)
	if err != nil {
		t.Fatal(err)
	}
	in, err := al.Decode([]byte(fixture.Inputs))
	if err != nil {
		t.Fatal(err)
	}
	want := in.(al.Inputs)["data"].(string)
	sample := strings.Replace(fixture.Inputs, want, "prior", 1)
	body := al.Inputs{"action": "sample_load_utf16", "formula": fixture.Formula, "expected_plan": plan.Hash(), "sample": sample, "port": "data", "text": want}
	call := func(status int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%d want %d: %.200s", w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	var result struct {
		Sample string
		Pin    string `json:"plan_hash"`
	}
	err = json.Unmarshal([]byte(call(200)), &result)
	if err != nil || result.Sample != fixture.Inputs || result.Pin != plan.Hash() {
		t.Fatal("non-exact splice", err)
	}
	body["text"] = "AA==" // Deliberately odd: accepted as bytes, no decoder dispatched by authoring.
	call(200)
	body["text"] = "AB==" // Noncanonical alternate padding bits.
	call(400)
	body["text"] = want + "\n"
	call(400)
	body["text"] = base64.StdEncoding.EncodeToString(make([]byte, maxSampleTextFile+1))
	call(413)
	body["text"] = want
	body["expected_plan"] = strings.Repeat("0", 64)
	call(422)
	body["expected_plan"] = plan.Hash()
	body["port"] = "endian"
	call(403)
	body["port"] = "data"
	body["formula"] = fixture.Formula + " "
	call(403)
	body["formula"] = fixture.Formula
	body["file_name"] = "disallowed"
	call(400)
}
