package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestElapsedDuration(t *testing.T) {
	r := new(al.Registry)
	if err := utilities(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(text string) (any, error) {
		return c.Invoke(context.Background(), "time.decode_elapsed_duration@1.0.0", al.Inputs{"text": text}, al.Limits{})
	}
	for _, tc := range []struct {
		text          string
		seconds, nano int64
	}{
		{"P0D", 0, 0}, {"PT0S", 0, 0}, {"PT000.10S", 0, 100000000}, {"P1DT2H3M4.000000001S", 93784, 1},
		{"PT90M", 5400, 0}, {"P2DT01S", 172801, 0}, {"PT1H1M", 3660, 0},
		{"PT9223372036854775807.999999999S", math.MaxInt64, 999999999},
		{"PT153722867280912930M7S", math.MaxInt64, 0},
		{"PT" + strings.Repeat("0", 93) + "S", 0, 0},
	} {
		value, err := call(tc.text)
		if err != nil || !reflect.DeepEqual(value, al.Inputs{"seconds": tc.seconds, "nanoseconds": tc.nano}) {
			t.Errorf("%s: got %v / %v", tc.text, value, err)
		}
	}
	for _, malformed := range []string{
		"", "P", "PT", "P1DT", "-PT1S", "+PT1S", " P1D", "P1D\n", "pt1s", "P1W", "P1M", "P1Y",
		"P1H", "PT1S1M", "PT1M1M", "P1D2D", "PT1.5H", "PT1,5S", "PT.5S", "PT1.S",
		"PT1.0000000001S", "PT١S", "PT1S\x00", "PT9223372036854775808S", "PT153722867280912931M",
		"PT153722867280912930M8S", "P9999999999999999999D",
	} {
		if value, err := call(malformed); value != nil || !al.Is(err, al.Invalid) {
			t.Errorf("%q: expected Invalid and no output, got %v / %v", malformed, value, err)
		}
	}
	if value, err := call("PT" + strings.Repeat("0", 94) + "S"); value != nil || !al.Is(err, al.Limit) {
		t.Errorf("byte cap not enforced: %v / %v", value, err)
	}
}
