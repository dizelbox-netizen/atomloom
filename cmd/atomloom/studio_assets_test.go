package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioAssetsOfflineReportAndComparison(t *testing.T) {
	c := func(args ...string) (any, error) {
		return command(t.Context(), append([]string{"studio-assets"}, args...))
	}
	v, e := c()
	if e != nil {
		t.Fatal(e)
	}
	report := v.(al.Inputs)
	raw, e := json.Marshal(report)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "capture.json")
	check := func(data []byte, status string, code al.Code) {
		t.Helper()
		if e := os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
		out, e := c("--compare", path)
		if status != "" {
			if e != nil || !reflect.DeepEqual(out, al.Inputs{"status": status}) {
				t.Fatal(out, e)
			}
		} else if out != nil || !al.Is(e, code) {
			t.Fatal(out, e)
		}
	}
	check(raw, "match", "")
	check([]byte(strings.Replace(string(raw), report["js_sha256"].(string), strings.Repeat("0", 64), 1)), "mismatch", "")
	check([]byte(strings.Replace(string(raw), report["css_sha256"].(string), "REDACTED", 1)), "", al.Invalid)
	check([]byte(strings.TrimSuffix(string(raw), "}")+`,"schema":1}`), "", al.Invalid)
	check([]byte(strings.Repeat(" ", studioAssetReportBytes+1)), "", al.Limit)
	if out, e := c("--compare", "-"); out != nil || !al.Is(e, al.Invalid) {
		t.Fatal(out, e)
	}
}
