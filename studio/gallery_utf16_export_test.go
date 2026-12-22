package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"
	"unicode/utf16"
)

func assertTSVExportBytes(t *testing.T, outputs string) {
	t.Helper()
	var result struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal([]byte(outputs), &result); err != nil || result.Data == "" {
		t.Fatal("missing data", err)
	}
	got, err := base64.StdEncoding.Strict().DecodeString(result.Data)
	if err != nil || base64.StdEncoding.EncodeToString(got) != result.Data {
		t.Fatal("not canonical Base64", err)
	}
	text, err := os.ReadFile("../examples/utf16-tsv-export/expected.tsv")
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(string(text))) {
		want = binary.LittleEndian.AppendUint16(want, unit)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("typed UTF-16 export bytes differ from independent TSV")
	}
}
