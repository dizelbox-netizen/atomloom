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
	pngcontactsheet "github.com/dizelbox-netizen/atomloom/examples/png-contact-sheet"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSampleLoadPNG(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	for _, id := range []string{"png-preparation", "png-pixel-crop", "raster-pixel-resize"} {
		t.Run(id, func(t *testing.T) {
			get := map[string]func() (string, string){"png-preparation": pngPreparationSample, "png-pixel-crop": pngCropSample, "raster-pixel-resize": pngResizeSample}[id]
			source, sample := get()
			fixture := galleryExample{Formula: source, Inputs: sample}
			plan, _, err := wb.compilePreviewDocument(fixture.Formula)
			if err != nil {
				t.Fatal(err)
			}
			values, err := al.Decode([]byte(fixture.Inputs))
			if err != nil {
				t.Fatal(err)
			}
			known := values.(al.Inputs)["data"].(string)
			target := strings.Replace(fixture.Inputs, `"data"`, `"\u0064ata"`, 1)
			old := strings.Replace(target, known, "prior", 1)
			if id == "png-preparation" {
				old = strings.Replace(old, `"box_width": 1`, `"box_width": 9223372036854775807`, 1)
				if !strings.Contains(old, "9223372036854775807") {
					t.Fatal("missing exact integer fixture")
				}
			}
			body := al.Inputs{"action": "sample_load_png", "formula": fixture.Formula, "expected_plan": plan.Hash(), "sample": old, "port": "data", "text": known, "gallery": id}
			call := func(origin string, status int) string {
				t.Helper()
				payload, _ := json.Marshal(body)
				r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(payload))
				r.Header.Set("Content-Type", "application/json")
				if origin != "" {
					r.Header.Set("Origin", origin)
				}
				w := httptest.NewRecorder()
				wb.ServeHTTP(w, r)
				if w.Code != status {
					t.Fatalf("status %d, want %d: %.200s", w.Code, status, w.Body.String())
				}
				return w.Body.String()
			}
			var result struct {
				Sample string
				Pin    string `json:"plan_hash"`
			}
			if err := json.Unmarshal([]byte(call("", 200)), &result); err != nil || result.Pin != plan.Hash() || result.Sample != strings.Replace(old, `"prior"`, `"`+known+`"`, 1) {
				t.Fatal("did not preserve lexical input fields", err)
			}
			call("http://127.0.0.1:7072", 403)
			body["text"] = known + "\n"
			call("", 400)
			body["text"] = base64.StdEncoding.EncodeToString([]byte("not a PNG"))
			call("", 400)
			raw := make([]byte, maxSampleTextFile+1)
			copy(raw, []byte("\x89PNG\r\n\x1a\n"))
			body["text"] = base64.StdEncoding.EncodeToString(raw)
			call("", 413)
			body["text"] = base64.StdEncoding.EncodeToString(raw[:maxSampleTextFile])
			call("", 200) // The signature gate does not decode or run the image.
			body["text"] = known
			body["expected_plan"] = strings.Repeat("0", 64)
			call("", 422)
			body["expected_plan"] = plan.Hash()
			body["formula"] = fixture.Formula + "\n"
			call("", 403)
			body["formula"] = fixture.Formula
			body["port"] = "other"
			call("", 403)
			body["port"] = "data"
			body["filename"] = "must not be accepted"
			call("", 400)
		})
	}
}

func TestStudioSampleLoadTilesOrderAndLimits(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	source, sample := pngcontactsheet.Fixture()
	fixture := galleryExample{Formula: source, Inputs: sample}
	plan, _, e := wb.compilePreviewDocument(fixture.Formula)
	if e != nil {
		t.Fatal(e)
	}
	input, e := al.Decode([]byte(fixture.Inputs))
	if e != nil {
		t.Fatal(e)
	}
	tiles := input.(al.Inputs)["tiles"].([]any)
	reordered := []any{tiles[2], tiles[0], tiles[1]}
	oldSample := "{\n  \"columns\" : 9223372036854775807, \"\\u0074iles\" : [\"prior\"] \n}"
	body := al.Inputs{"action": "sample_load_tiles", "formula": fixture.Formula, "expected_plan": plan.Hash(),
		"sample": oldSample, "port": "tiles", "tiles": reordered}
	call := func(want int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		r := httptest.NewRecorder()
		wb.ServeHTTP(r, req)
		if r.Code != want {
			t.Fatalf("got %d want %d: %.160s", r.Code, want, r.Body.String())
		}
		return r.Body.String()
	}
	var response struct{ Sample string }
	err := json.Unmarshal([]byte(call(200)), &response)
	replacement, _ := json.Marshal(reordered)
	if err != nil || response.Sample != strings.Replace(oldSample, `["prior"]`, string(replacement), 1) {
		t.Fatal("wrong order or unrelated sample edits", err)
	}
	body["tiles"] = []any{tiles[0], "invalid"}
	call(400)
	body["tiles"] = []any{}
	call(400)
	body["tiles"] = make([]any, 17)
	call(400)
	large := make([]byte, maxSampleTextFile+1)
	copy(large, "\x89PNG\r\n\x1a\n")
	body["tiles"] = []any{base64.StdEncoding.EncodeToString(large)}
	call(413)
	withinSingle := base64.StdEncoding.EncodeToString(large[:maxSampleTextFile])
	body["tiles"] = []any{withinSingle, withinSingle}
	call(413)
	body["tiles"] = reordered
	body["formula"] = fixture.Formula + " "
	call(403)
	body["formula"] = fixture.Formula
	body["sample"] = strings.Replace(oldSample, `["prior"]`, `"prior"`, 1)
	call(422)
	body["sample"] = oldSample
	body["expected_plan"] = strings.Repeat("0", 64)
	call(422)
}
