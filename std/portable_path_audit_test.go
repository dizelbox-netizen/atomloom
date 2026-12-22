package std

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPortablePathAudit(t *testing.T) {
	row := func(path, kind string) al.Inputs { return al.Inputs{"path": path, "kind": kind} }
	valid := []any{row("Data/A.csv", "file"), row("data/b.csv", "file"), row("Data/A.csv", "directory"), row("data/a.csv/child", "file"), row("Elsewhere/data", "file")}
	in := al.Inputs{"entries": valid, "witness_limit": int64(1)}
	value, err := auditPortablePaths(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	m := value.(al.Inputs)
	if m["duplicate_pairs"] != int64(1) || m["case_alias_pairs"] != int64(4) || m["file_ancestor_pairs"] != int64(1) || m["truncated"] != true {
		t.Fatalf("unexpected report: %#v", m)
	}
	w := m["witnesses"].([]any)
	if len(w) != 1 || w[0].(al.Inputs)["status"] != "case_alias" || w[0].(al.Inputs)["first"] != int64(1) || w[0].(al.Inputs)["second"] != int64(2) {
		t.Fatalf("wrong first witness: %#v", w)
	}
	for _, p := range []string{"/a", "a/", "a//b", "a/../b", "aux.csv", "OK/LPT0.log", "a\\b", "a.", "é", "a b"} {
		in["entries"] = append(append([]any{}, valid...), row(p, "file"))
		if got, e := auditPortablePaths(t.Context(), in); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("%q: %#v %v", p, got, e)
		}
	}
	in["entries"] = []any{row(strings.Repeat("x", 65), "file")}
	if got, e := auditPortablePaths(t.Context(), in); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("component cap: %#v %v", got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	in["entries"] = valid
	if got, e := auditPortablePaths(ctx, in); got != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("cancel: %#v %v", got, e)
	}
}
