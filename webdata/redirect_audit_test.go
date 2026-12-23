package webdata

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func savedRedirectRow(u string, s int64, l any) al.Inputs {
	return al.Inputs{"request_url": u, "status": s, "location": l}
}
func TestSavedRedirectChainHandOracle(t *testing.T) {
	rows := []any{
		savedRedirectRow("HTTPS://EXAMPLE.invalid:0443/a/b", 302, "../c?private=1#x"),
		savedRedirectRow("https://example.invalid/c?private=1", 307, "//B.invalid/"),
		savedRedirectRow("https://b.invalid", 308, "http://b.invalid/%61?q=%32"),
		savedRedirectRow("http://b.invalid/a?q=2", 200, nil),
		savedRedirectRow("https://example.invalid/c?private=1#again", 301, "#same"),
	}
	want := al.Inputs{"row_count": int64(5), "mismatch_ordinals": []any{int64(2)}, "repeat_ordinals": []any{int64(4)},
		"origin_change_ordinals": []any{int64(1), int64(2)}, "downgrade_ordinals": []any{int64(2)},
		"early_terminal_ordinals": []any{int64(3)}, "unresolved_tail": true}
	got, e := auditSavedRedirectChain(t.Context(), al.Inputs{"rows": rows})
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("unexpected ordinal report", got, e)
	}
	wire, e := json.Marshal(got)
	if e != nil || strings.Contains(string(wire), "private") || strings.Contains(string(wire), "invalid/") {
		t.Fatal("address leaked")
	}
	got, e = auditSavedRedirectChain(t.Context(), al.Inputs{"rows": []any{
		savedRedirectRow("https://example.invalid", 303, "/a?"),
		savedRedirectRow("https://example.invalid/a", 404, nil)}})
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["mismatch_ordinals"], []any{int64(0)}) || got.(al.Inputs)["unresolved_tail"] != false {
		t.Fatal("empty query distinction")
	}
}
func TestSavedRedirectChainRefusalAndCaps(t *testing.T) {
	u := "https://example.invalid/"
	for _, row := range []al.Inputs{
		savedRedirectRow(u, 304, nil), savedRedirectRow(u, 300, "/"), savedRedirectRow(u, 301, nil), savedRedirectRow(u, 302, ""), savedRedirectRow(u, 200, "/"),
		savedRedirectRow(u, 302, "//private@example.invalid"), savedRedirectRow(u, 302, "/%gg"), savedRedirectRow(u, 302, "/?q=%xx"),
		savedRedirectRow("https://é.invalid/", 200, nil), savedRedirectRow("https://example.invalid:65536/", 200, nil),
		savedRedirectRow(u, 302, "javascript:private"), savedRedirectRow(u, 302, "/private\n"),
	} {
		got, e := auditSavedRedirectChain(t.Context(), al.Inputs{"rows": []any{savedRedirectRow(u, 302, "/"), row}})
		if got != nil || !al.Is(e, al.Invalid) || strings.Contains(e.Error(), "private") {
			t.Fatal("not opaque invalid", e)
		}
	}
	exact := u + strings.Repeat("a", 2048-len(u))
	rows := make([]any, 32)
	for i := range rows {
		rows[i] = savedRedirectRow(exact, 302, "#fragment")
	}
	// A fragment on the already max-size URL makes the resolved wire too large.
	if got, e := auditSavedRedirectChain(t.Context(), al.Inputs{"rows": rows}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal("resolved size cap", e)
	}
	for i := range rows {
		rows[i] = savedRedirectRow(exact, 200, nil)
	}
	if got, e := auditSavedRedirectChain(t.Context(), al.Inputs{"rows": rows}); e != nil || got == nil {
		t.Fatal("exact limits refused", e)
	}
	if got, e := auditSavedRedirectChain(t.Context(), al.Inputs{"rows": append(rows, rows[0])}); got != nil || !al.Is(e, al.Limit) {
		t.Fatal("row cap", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := auditSavedRedirectChain(ctx, al.Inputs{"rows": rows}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal("cancel", e)
	}
}

func TestSavedRedirectChainPortsAndIPv6(t *testing.T) {
	rows := []any{
		savedRedirectRow("http://[2001:DB8::1]:80", 307, "http://[2001:db8::1]:81/"),
		savedRedirectRow("http://[2001:db8::1]:81/", 308, "http://[2001:DB8::1]/"),
		savedRedirectRow("http://[2001:db8::1]/", 200, nil),
	}
	got, err := auditSavedRedirectChain(t.Context(), al.Inputs{"rows": rows})
	if err != nil {
		t.Fatal(err)
	}
	m := got.(al.Inputs)
	if !reflect.DeepEqual(m["origin_change_ordinals"], []any{int64(0), int64(1)}) ||
		!reflect.DeepEqual(m["repeat_ordinals"], []any{int64(2)}) ||
		!reflect.DeepEqual(m["mismatch_ordinals"], []any{}) {
		t.Fatal("parsed numeric port and IPv6 identity disagree", m)
	}
}
