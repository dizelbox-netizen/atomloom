package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestListingRecipeAuthoringNativeParity(t *testing.T) {
	raw, err := os.ReadFile("../examples/listing-recipe/recipe.json")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := std.Registry().Snapshot()
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 2)}
	want, err := lab.ReviewListingRecipe(context.Background(), snapshot, raw)
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := al.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	post := func(body al.Inputs, site string, want int) al.Inputs {
		t.Helper()
		enc, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/authoring", bytes.NewReader(enc))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got HTTP %d, want %d: %s", w.Code, want, w.Body.String())
		}
		out, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return out.(al.Inputs)
	}
	body := al.Inputs{"action": "listing_recipe", "recipe": recipe}
	out := post(body, "same-origin", 200)
	expectedBytes, err := json.Marshal(al.Inputs{
		"status": want.Status, "mode": want.Mode, "coverage": want.Coverage,
		"fields": want.Fields, "inputs": want.Inputs, "plan_sha256": want.PlanSHA256,
		"canonical": want.Canonical,
	})
	if err != nil {
		t.Fatal(err)
	}
	expected, err := al.Decode(expectedBytes)
	if err != nil || !reflect.DeepEqual(out, expected) || out["coverage"] != "partial_only" {
		t.Fatal("review diverges from the locked native contract", err)
	}
	post(body, "cross-site", 403)
	body["sample"] = "not accepted"
	post(body, "same-origin", 400)
	delete(body, "sample")
	recipe.(al.Inputs)["complete"] = true
	rejected := post(body, "same-origin", 422)
	if len(rejected) != 1 || rejected["error"].(al.Inputs)["code"] != "invalid_input" {
		t.Fatal(rejected)
	}
}
