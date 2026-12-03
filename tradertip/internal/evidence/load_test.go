package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReturnsTheSameInspectedBytesAndIndependentCopies(t *testing.T) {
	c := observationFixture()
	_, path := inspectFixture(t, c)
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	inspected, err := Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(loaded.Inspection)
	b, _ := json.Marshal(inspected)
	if string(a) != string(b) || loaded.Inspection.AccountSHA256 != digest([]byte(c.AccountID)) || len(loaded.Documents) != len(c.Documents) {
		t.Fatal("loader did not share the inspected capture")
	}
	for i, doc := range loaded.Documents {
		if string(doc.Body) != string(c.Documents[i].Response) || digest(doc.Body) != doc.Reference.SHA256 {
			t.Fatal("verified source bytes lost")
		}
	}
	loaded.Documents[2].Body[0] = '!'
	loadedAgain, err := Load(path)
	if err != nil || loadedAgain.Documents[2].Body[0] != '{' {
		t.Fatal("a caller mutated retained source bytes")
	}
}

func TestLoadDiscardsPartialReadWhenObjectIntegrityFails(t *testing.T) {
	_, path := inspectFixture(t, observationFixture())
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(filepath.Dir(filepath.Dir(path)), "objects", loaded.Documents[2].Reference.SHA256+".json")
	if err := os.WriteFile(object, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	failed, err := Load(path)
	if err == nil || len(failed.Documents) != 0 || failed.Inspection.Status != "" {
		t.Fatal("a partial source read survived an integrity failure")
	}
}
