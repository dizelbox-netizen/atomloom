package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type appInvokeUnread struct{ t *testing.T }

func (r appInvokeUnread) Read([]byte) (int, error) {
	r.t.Fatal("rejected request read stdin")
	return 0, nil
}

func TestAppInvokeLockedCLI(t *testing.T) {
	s := std.Registry().Snapshot()
	const app = "../../examples/pinned-workbench/app.json"
	packs := []string{"--pinned-pack", "../../examples/pinned-map/lookup.pack.json", "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e",
		"--pinned-pack", "../../examples/pinned-map/mapper.pack.json", "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"}
	lock, e := appLockCommand(t.Context(), s, append([]string{"app-lock", app}, packs...))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(lock)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "lock.json")
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	plan := lock.(appLock).Routes[0].PlanSHA256
	args := append([]string{"app-invoke", app, "POST", "/api/check", "--lock", path, "--lock-sha256", appShadowSHA(raw), "--expect-plan", plan}, packs...)
	in, e := os.ReadFile("../../examples/pinned-workbench/input.json")
	if e != nil {
		t.Fatal(e)
	}
	got, e := appInvokeCommand(t.Context(), s, args, bytes.NewReader(in))
	b, _ := json.Marshal(got)
	if e != nil || string(b) != `{"rows":[{"id":"zulu","value":{"amount":9223372036854775807}},{"id":"alpha","value":{"amount":-9223372036854775808}}]}` {
		t.Fatalf("unexpected output %s (%v)", b, e)
	}
	for _, i := range []int{7, 9} {
		bad := append([]string(nil), args...)
		bad[i] = strings.Repeat("0", 64)
		if got, e := appInvokeCommand(t.Context(), s, bad, appInvokeUnread{t}); got != nil || !al.Is(e, al.Conflict) {
			t.Fatalf("stale %s was not refused: %#v %v", bad[i-1], got, e)
		}
	}
	for _, tc := range []struct {
		in   string
		code al.Code
	}{
		{`{"rows":[],"rows":[]}`, al.Invalid}, {`[]`, al.Invalid},
		{strings.Repeat(" ", appInvokeInputBytes+1), al.Limit},
	} {
		if got, e := appInvokeCommand(t.Context(), s, args, strings.NewReader(tc.in)); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("unexpected malformed input result %#v %v", got, e)
		}
	}
}
