package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedFormatsWave48(t *testing.T) {
	bed := "chr1\t0\t10\nchr1\t10\t20\n"
	rows := []any{al.Inputs{"chrom": "chr1", "start": int64(0), "end": int64(10)}, al.Inputs{"chrom": "chr1", "start": int64(10), "end": int64(20)}}
	pax := "9 path=a\n15 path=дом\n12 comment=\n"
	records := []any{al.Inputs{"key": "path", "value": "a"}, al.Inputs{"key": "path", "value": "дом"}, al.Inputs{"key": "comment", "value": ""}}
	for _, tc := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  al.Inputs
	}{
		{savedWave48BEDRead, al.Inputs{"text": bed}, rows, al.Inputs{"text": "chr1\t0\t0\n"}},
		{savedWave48BEDWrite, al.Inputs{"rows": rows}, bed, al.Inputs{"rows": []any{al.Inputs{"chrom": "chr1", "start": int64(-1), "end": int64(0)}}}},
		{savedWave48PAXRead, al.Inputs{"text": pax}, records, al.Inputs{"text": "14 path=дом\n"}},
		{savedWave48PAXWrite, al.Inputs{"records": records}, pax, al.Inputs{"records": []any{al.Inputs{"key": "path", "value": "a\nb"}}}},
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
