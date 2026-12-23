package std

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func cursorAuditRow(key, next any) al.Inputs {
	return al.Inputs{"cursor": key, "next_cursor": next}
}

func TestCursorWalkExhaustiveAgreement(t *testing.T) {
	keys := []any{nil, "a", "b"}
	poss := []any{nil, "a", "b", "outside"}
	for mask := 0; mask < 8; mask++ {
		for a := range poss {
			for b := range poss {
				for c := range poss {
					indices := []int{a, b, c}
					pages := make([]any, 0)
					for _, i := range []int{2, 0, 1} {
						if mask&(1<<i) != 0 {
							pages = append(pages, cursorAuditRow(keys[i], poss[indices[i]]))
						}
					}
					// Reference scans rows on each edge, rather than building a
					// key index or using a visit bitmap. Original row index is the witness.
					linearFind := func(key any) int64 {
						for i, p := range pages {
							if p.(al.Inputs)["cursor"] == key {
								return int64(i)
							}
						}
						return -1
					}
					order, left := []any{}, []any{}
					status := "missing_initial"
					var again, key any
					if linearFind(nil) >= 0 {
						for {
							i := linearFind(key)
							if i < 0 {
								status = "missing_successor"
								break
							}
							if slices.Contains(order, any(i)) {
								status = "cycle"
								again = i
								break
							}
							order = append(order, i)
							key = pages[i].(al.Inputs)["next_cursor"]
							if key == nil {
								status = "terminal"
								break
							}
						}
					}
					for i := range pages {
						if !slices.Contains(order, any(int64(i))) {
							left = append(left, int64(i))
						}
					}
					want := al.Inputs{"state": status, "page_count": int64(len(pages)), "walk_ordinals": order,
						"unvisited_ordinals": left, "unvisited_count": int64(len(left)), "revisit_ordinal": again}
					got, err := auditCursorWalk(t.Context(), al.Inputs{"pages": pages})
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("reference mismatch: %d/%v: %#v %v", mask, indices, got, err)
					}
				}
			}
		}
	}
}

func TestCursorWalkExactOpaqueBoundsAndCycle(t *testing.T) {
	pages := make([]any, cursorWalkRows)
	token := func(i int) string { return fmt.Sprintf("PRIVATE_%04d_", i) + strings.Repeat("x", 499) }
	// Every generated token is exactly 512 bytes, distinct and never emitted.
	if len(token(0)) != cursorWalkTokenBytes {
		t.Fatal("wrong fixture byte length")
	}
	for i := range pages {
		key := any(token(i))
		if i == 0 {
			key = nil
		}
		var next any = token(i + 1)
		if i == len(pages)-1 {
			next = token(3)
		}
		pages[i] = cursorAuditRow(key, next)
	}
	got, err := auditCursorWalk(t.Context(), al.Inputs{"pages": pages})
	if err != nil {
		t.Fatal(err)
	}
	result := got.(al.Inputs)
	if result["state"] != "cycle" || result["revisit_ordinal"] != int64(3) || result["unvisited_count"] != int64(0) ||
		len(result["walk_ordinals"].([]any)) != cursorWalkRows {
		t.Fatal("unexpected complete-length walk")
	}
	body, e := json.Marshal(got)
	if e != nil || strings.Contains(string(body), "PRIVATE_") {
		t.Fatal("opaque token leaked")
	}
	over := append(pages, cursorAuditRow("extra", nil))
	if v, e := auditCursorWalk(t.Context(), al.Inputs{"pages": over}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal("row cap", e)
	}
	// No normalization or trimming: decomposed and composed names differ.
	v, e := auditCursorWalk(t.Context(), al.Inputs{"pages": []any{cursorAuditRow("é", nil), cursorAuditRow(nil, "e\u0301"), cursorAuditRow("e\u0301", "é")}})
	if e != nil || !reflect.DeepEqual(v.(al.Inputs)["walk_ordinals"], []any{int64(1), int64(2), int64(0)}) {
		t.Fatal("normalized token unexpectedly", e)
	}
}

func TestCursorWalkRefusesMalformedAndDuplicate(t *testing.T) {
	for _, tt := range []struct {
		pages []any
		code  al.Code
	}{
		{[]any{cursorAuditRow(nil, nil), cursorAuditRow(nil, nil)}, al.Conflict},
		{[]any{cursorAuditRow(nil, nil), cursorAuditRow("private", nil), cursorAuditRow("private", nil)}, al.Conflict},
		{[]any{al.Inputs{"cursor": nil}}, al.Invalid},
		{[]any{al.Inputs{"next_cursor": nil}}, al.Invalid},
		{[]any{al.Inputs{"cursor": nil, "next_cursor": nil, "private": "secret"}}, al.Invalid},
		{[]any{cursorAuditRow(nil, "")}, al.Invalid},
		{[]any{cursorAuditRow("", nil)}, al.Invalid},
		{[]any{cursorAuditRow(nil, int64(1))}, al.Invalid},
		{[]any{cursorAuditRow("\x00private", nil)}, al.Invalid},
		{[]any{cursorAuditRow(nil, "\uFFFD")}, al.Invalid},
		{[]any{cursorAuditRow("\xff", nil)}, al.Invalid},
		{[]any{cursorAuditRow(nil, strings.Repeat("é", 257))}, al.Limit},
	} {
		out, err := auditCursorWalk(t.Context(), al.Inputs{"pages": tt.pages})
		if out != nil || !al.Is(err, tt.code) || strings.Contains(err.Error(), "private") {
			t.Fatal("expected opaque typed refusal", tt.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := auditCursorWalk(ctx, al.Inputs{"pages": []any{}}); out != nil || !al.Is(err, al.Canceled) {
		t.Fatal("cancellation", err)
	}
}

func TestCursorWalkExplicitDetachedAndMalformedWire(t *testing.T) {
	for _, tt := range []struct {
		pages           []any
		state           string
		ordered, unseen []any
		revisit         any
	}{
		{[]any{cursorAuditRow("canary-detached", "canary-detached"), cursorAuditRow(" edge ", nil), cursorAuditRow(nil, " edge ")}, "terminal", []any{int64(2), int64(1)}, []any{int64(0)}, nil},
		{[]any{cursorAuditRow("edge", nil)}, "missing_initial", []any{}, []any{int64(0)}, nil},
		{[]any{cursorAuditRow(nil, "missing"), cursorAuditRow("edge", nil)}, "missing_successor", []any{int64(0)}, []any{int64(1)}, nil},
		{[]any{cursorAuditRow("edge", "edge"), cursorAuditRow(nil, "edge")}, "cycle", []any{int64(1), int64(0)}, []any{}, int64(0)},
		{[]any{}, "missing_initial", []any{}, []any{}, nil},
		{[]any{cursorAuditRow(nil, " "), cursorAuditRow(" ", nil)}, "terminal", []any{int64(0), int64(1)}, []any{}, nil},
		{[]any{cursorAuditRow(nil, " edge "), cursorAuditRow("edge", nil)}, "missing_successor", []any{int64(0)}, []any{int64(1)}, nil},
	} {
		got, err := auditCursorWalk(t.Context(), al.Inputs{"pages": tt.pages})
		want := al.Inputs{"state": tt.state, "page_count": int64(len(tt.pages)), "walk_ordinals": tt.ordered,
			"unvisited_ordinals": tt.unseen, "unvisited_count": int64(len(tt.unseen)), "revisit_ordinal": tt.revisit}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("explicit walk mismatch", tt.state, err)
		}
	}

	// Real strict engine decoder admits the JSON structure but repairs lone
	// surrogate escapes to U+FFFD. The atom rejects that ambiguous identity
	// the same way as an explicitly represented U+FFFD and emits no result.
	for _, raw := range []string{
		"{\"pages\":[{\"cursor\":null,\"next_cursor\":null},{\"cursor\":\"canary\\ud800\",\"next_cursor\":null}]}",
		"{\"pages\":[{\"cursor\":null,\"next_cursor\":null},{\"cursor\":\"canary\\udc00\",\"next_cursor\":null}]}",
		"{\"pages\":[{\"cursor\":null,\"next_cursor\":null},{\"cursor\":\"canary\\ufffd\",\"next_cursor\":null}]}",
		"{\"pages\":[{\"cursor\":null,\"next_cursor\":null},{\"cursor\":\"canary\\u0000\",\"next_cursor\":null}]}",
	} {
		v, err := al.Decode([]byte(raw))
		if err != nil {
			t.Fatal("test JSON failed to reach atom", al.CodeOf(err))
		}
		got, err := auditCursorWalk(t.Context(), v.(al.Inputs))
		if got != nil || !al.Is(err, al.Invalid) || strings.Contains(err.Error(), "canary") {
			t.Fatal("ambiguous decoded wire did not fail closed")
		}
	}
	if got, err := auditCursorWalk(t.Context(), al.Inputs{"pages": []any{cursorAuditRow(nil, strings.Repeat("x", 513))}}); got != nil || !al.Is(err, al.Limit) {
		t.Fatal("513-byte cursor accepted", err)
	}
}
