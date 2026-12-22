package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"testing"
)

func TestParseScaledDecimal(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		s, p, g     string
		scale, want int64
		code        al.Code
	}{
		{"9\u202f223\u202f372\u202f036\u202f854\u202f775\u202f807", ",", "\u202f", 0, 9223372036854775807, ""},
		{"-92 233 720 368 547 758,08", ",", " ", 2, -9223372036854775808, ""},
		{"123,4", ",", "", 2, 12340, ""},
		{"0.001", ".", "", 3, 1, ""},
		{"1\u00a023,4", ",", "\u00a0", 2, 0, al.Invalid},
		{"01,5", ",", "", 2, 0, al.Invalid},
		{"-0,00", ",", "", 2, 0, al.Invalid},
		{"+1,1", ",", "", 2, 0, al.Invalid},
		{"1,000", ",", "", 2, 0, al.Invalid},
		{"92 233 720 368 547 758,08", ",", " ", 2, 0, al.Invalid},
		{" 1,5", ",", " ", 2, 0, al.Invalid},
		{"١,٥", ",", "", 2, 0, al.Invalid},
		{"1.5", ".", "", 0, 0, al.Invalid},
	} {
		got, e := c.Invoke(context.Background(), "integer.parse_scaled_decimal@1.0.0", al.Inputs{"text": tc.s, "point": tc.p, "group": tc.g, "scale": tc.scale}, al.Limits{})
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatal(tc, got, e)
			}
		} else if e != nil || got != tc.want {
			t.Fatal(tc, got, e)
		}
	}
}
