package studio

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func assertZIPBundlePreview(t *testing.T, outputs string) {
	t.Helper()
	v, err := al.Decode([]byte(outputs))
	if err != nil {
		t.Fatal(err)
	}
	result := v.(al.Inputs)
	encoded, ok := result["data"].(string)
	if !ok || encoded == "" {
		t.Fatal("missing archive")
	}
	wire, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.StdEncoding.EncodeToString(wire) != encoded {
		t.Fatal("not canonical", err)
	}
	delete(result, "data")
	expected, err := os.ReadFile("../examples/zip-text-bundle/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	counts, err := al.Decode(expected)
	if err != nil || !reflect.DeepEqual(result, counts) {
		t.Fatal("inventory or preview differs", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(wire), int64(len(wire)))
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../examples/zip-text-bundle/input.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct{ Entries []struct{ Name, Text string } }
	if err := json.Unmarshal(fixture, &raw); err != nil || len(zr.File) != len(raw.Entries) {
		t.Fatal("entry count", err)
	}
	for i, f := range zr.File {
		entry := raw.Entries[i]
		if f.Name != entry.Name || f.Method != zip.Store || f.Mode().Perm() != 0644 || !f.Mode().IsRegular() {
			t.Fatal("entry metadata", f.Name)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		payload, err := io.ReadAll(r)
		r.Close()
		if err != nil || string(payload) != entry.Text {
			t.Fatal("entry bytes", f.Name, err)
		}
	}
}
