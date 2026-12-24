package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFormatsWave49(t *testing.T) {
	tree := "(A,B)Root;\n"
	nodes := []any{al.Inputs{"parent": int64(-1), "label": "Root"}, al.Inputs{"parent": int64(0), "label": "A"}, al.Inputs{"parent": int64(0), "label": "B"}}
	wire := "fixedStep chrom=chr1 start=1 step=2 span=1\n-3\n5\n"
	blocks := []any{al.Inputs{"chrom": "chr1", "start": int64(1), "step": int64(2), "span": int64(1), "samples": []any{int64(-3), int64(5)}}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedWave49NewickRead, al.Inputs{"text": tree}, nodes, al.Inputs{"text": "(A)Root;\n"}},
		{savedWave49NewickWrite, al.Inputs{"nodes": nodes}, tree, al.Inputs{"nodes": []any{al.Inputs{"parent": int64(-1), "label": ""}}}},
		{savedWave49WIGRead, al.Inputs{"text": wire}, blocks, al.Inputs{"text": "fixedStep chrom=chr1 start=0 step=2 span=1\n0\n"}},
		{savedWave49WIGWrite, al.Inputs{"blocks": blocks}, wire, al.Inputs{"blocks": []any{al.Inputs{"chrom": "chr1", "start": int64(1), "step": int64(2), "span": int64(1), "samples": []any{}}}}},
	} {
		got, e := tc.fn(t.Context(), tc.in)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
		for _, bad := range []al.Inputs{tc.bad, {}} {
			if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
				t.Fatalf("accepted %#v", v)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := tc.fn(ctx, tc.in); e == nil || v != nil {
			t.Fatal("accepted canceled input")
		}
	}
}
