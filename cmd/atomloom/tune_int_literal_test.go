package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestTuneIntLiteralCLI(t *testing.T) {
	s := std.Registry().Snapshot()
	dir := t.TempDir()
	source, request := filepath.Join(dir, "formula.json"), filepath.Join(dir, "request.json")
	raw := []byte(`{"schema":1,"name":"report","inputs":{"samples":"array"},"steps":[{"id":"count","use":"metrics.threshold_count@1.0.0","with":{"samples":{"ref":"inputs.samples"},"threshold":{"value":5}}}],"outputs":{"counts":{"ref":"steps.count"}}}`)
	write := func(path string, raw []byte) {
		t.Helper()
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(source, raw)
	f, e := al.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	filePin := fmt.Sprintf("%x", sha256.Sum256(raw))
	args := []string{"tune-int-literal", request, source, "--expect-file", filePin, "--expect-incumbent", p.Hash()}
	req := `{"contract":{"description":"exact tuning","inputs":{"samples":"array"},"outputs":{"counts":"object"},"allow":["metrics.threshold_count@1.0.0"]},"location":{"step":"count","port":"threshold"},"values":VALUES,"calibration":[{"case_id":"private-fixture","input":{"samples":[5,7,9]},"expected":{"counts":{"good":2,"total":3}}}]}`
	call := func(body, status string, code al.Code) {
		t.Helper()
		write(request, []byte(body))
		v, e := tuneIntLiteralCommand(t.Context(), s, args)
		if code != "" {
			if v != nil || !al.Is(e, code) {
				t.Fatal(v, e)
			}
			return
		}
		if e != nil || v.(lab.IntLiteralTuning).Status != status {
			t.Fatal(v, e)
		}
	}
	call(strings.Replace(req, "VALUES", "[9223372036854775807,7,9]", 1), "review_only", "")
	call(strings.Replace(req, "VALUES", "[7,8]", 1), "ambiguous", "")
	call(strings.Replace(req, "VALUES", "[7.0]", 1), "", al.Invalid)
	call(strings.Replace(req, "VALUES", "[7],\"holdout\":[]", 1), "", al.Invalid)
	args[6] = strings.Repeat("0", 64)
	call(strings.Replace(req, "VALUES", "[7]", 1), "", al.Conflict)
	args[4] = strings.Repeat("0", 64)
	call("not even JSON", "", al.Conflict)
}
