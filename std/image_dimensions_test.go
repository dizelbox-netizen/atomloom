package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestImageContainDimensions(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		w, h, bw, bh int64
		up           bool
		x, y         int64
		code         al.Code
	}{
		{300, 200, 100, 100, false, 100, 66, ""},
		{200, 300, 100, 100, false, 66, 100, ""},
		{3, 2, 9, 6, false, 3, 2, ""},
		{3, 2, 9, 6, true, 9, 6, ""},
		{1, 1_000_000_000, 4, 1, false, 1, 1, ""},
		{1_000_000_000, 999_999_999, 999_999_999, 1_000_000_000, true, 999_999_999, 999_999_998, ""},
		{0, 3, 3, 3, true, 0, 0, al.Invalid},
		{3, 3, 1_000_000_001, 3, true, 0, 0, al.Limit},
	} {
		got, e := c.Invoke(context.Background(), "image.contain_dimensions@1.0.0", al.Inputs{
			"width": tc.w, "height": tc.h, "box_width": tc.bw, "box_height": tc.bh, "upscale": tc.up,
		}, al.Limits{})
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatal(tc, got, e)
			}
			continue
		}
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"width": tc.x, "height": tc.y}) {
			t.Fatal(tc, got, e)
		}
	}
}
