package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMRReferenceTypedLocalMatching(t *testing.T) {
	var r al.Registry
	if err := registerMRReference(&r); err != nil {
		t.Fatal(err)
	}
	const op = "review.mr_reference@1.0.0"
	const origin = "https://forge.example.invalid"
	const path = "/platform/payments/subgroup/sample.repo/-/merge_requests/"
	const link = origin + path + "42"
	const other = origin + path + "43"
	compiler := al.Compiler{Atoms: r.Snapshot()}
	found := al.Inputs{"status": "found", "project_path": "platform/payments/subgroup/sample.repo", "iid": int64(42)}
	none, ambiguous := al.Inputs{"status": "none"}, al.Inputs{"status": "ambiguous"}
	for _, tc := range []struct {
		name, origin string
		links        []any
		want         al.Inputs
		code         al.Code
	}{
		{"empty-structured-message", origin, []any{}, none, ""},
		{"exact-trusted-dns-dedup-with-foreign", origin, []any{
			"https://forge.example.invalid.evil.invalid" + path + "311",
			"https://forge.example.invalid/docs?q=not-an-mr", link,
			"https://FORGE.Example.INVALID" + path + "42",
			"https://forge.example.invalid@foreign.invalid" + path + "43",
		}, found, ""},
		{"ascii-fold-only", "https://forge.k.invalid", []any{
			"https://forge.K.invalid" + path + "42",
		}, none, ""},
		{"max-exact-iid", origin, []any{origin + path + fmt.Sprint(int64(math.MaxInt64))},
			al.Inputs{"status": "found", "project_path": "platform/payments/subgroup/sample.repo", "iid": int64(math.MaxInt64)}, ""},
		{"distinct-trusted-mrs-no-leak", origin, []any{link, link, other}, ambiguous, ""},
		{"same-iid-different-project", origin, []any{link, origin + "/team/other-project/-/merge_requests/42"}, ambiguous, ""},
		{"foreign-host-only", origin, []any{"https://different.invalid" + path + "42"}, none, ""},
		{"explicit-default-port-not-canonical", origin, []any{"https://forge.example.invalid:443" + path + "42"}, nil, al.Invalid},
		{"direct-userinfo-not-accepted", origin, []any{"https://person@forge.example.invalid" + path + "42"}, nil, al.Invalid},
		{"wrong-scheme", origin, []any{"http://forge.example.invalid" + path + "42"}, nil, al.Invalid},
		{"query-even-empty", origin, []any{link + "?"}, nil, al.Invalid},
		{"fragment-even-empty", origin, []any{link + "#"}, nil, al.Invalid},
		{"escape-path", origin, []any{origin + "/platform/payments/subgroup/sample%2Erepo/-/merge_requests/42"}, nil, al.Invalid},
		{"dot-segment", origin, []any{origin + "/platform/../sample/-/merge_requests/42"}, nil, al.Invalid},
		{"control", origin, []any{link + "\r"}, nil, al.Invalid},
		{"missing-iid", origin, []any{origin + strings.TrimSuffix(path, "/")}, nil, al.Invalid},
		{"iid-leading-zero", origin, []any{origin + path + "042"}, nil, al.Invalid},
		{"iid-negative", origin, []any{origin + path + "-1"}, nil, al.Invalid},
		{"iid-out-of-int64", origin, []any{origin + path + "9223372036854775808"}, nil, al.Invalid},
		{"malformed-after-ambiguity", origin, []any{link, other, link + "/notes"}, nil, al.Invalid},
		{"typed-values-only", origin, []any{int64(42)}, nil, al.Invalid},
		{"origin-cannot-include-path", origin + "/path", []any{}, nil, al.Invalid},
		{"origin-no-wildcards", "https://*.example.invalid", []any{}, nil, al.Invalid},
		{"origin-malformed-host-label", "https://forge..invalid", []any{}, nil, al.Invalid},
		{"origin-rejects-insecure-scheme", "http://forge.example.invalid", []any{}, nil, al.Invalid},
		{"oversized-link", origin, []any{strings.Repeat("u", mrMaxLinkBytes+1)}, nil, al.Limit},
		{"too-many-links", origin, make([]any, mrMaxLinks+1), nil, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compiler.Invoke(context.Background(), op, al.Inputs{"links": tc.links, "origin": tc.origin},
				al.Limits{Bytes: 128 << 10})
			if tc.code != "" {
				if !al.Is(err, tc.code) || got != nil {
					t.Fatalf("got %v / %v, expected error %s", got, err, tc.code)
				}
			} else if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v / %v, want %v", got, err, tc.want)
			}
		})
	}
}
