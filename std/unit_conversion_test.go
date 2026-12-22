package std

import (
	"context"
	"math"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExactUnitConversion(t *testing.T) {
	var r al.Registry
	if err := registerUnitConversion(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, tc := range []struct {
		name, from, to string
		value, want    int64
		invalid        bool
	}{
		{"negative minutes", "min", "s", -90, -5400, false},
		{"binary kibibytes", "KiB", "B", 1536, 1572864, false},
		{"decimal gigabytes", "GB", "MB", 3, 3000, false},
		{"binary gibibytes", "GiB", "MiB", 3, 3072, false},
		{"decimal kilobytes", "kB", "B", 3, 3000, false},
		{"exact decimal binary", "kB", "KiB", 128, 125, false},
		{"nanoseconds to microseconds", "ns", "us", -1000, -1, false},
		{"microseconds to milliseconds", "us", "ms", 1000, 1, false},
		{"minimum identity", "h", "h", math.MinInt64, math.MinInt64, false},
		{"maximum identity", "h", "h", math.MaxInt64, math.MaxInt64, false},
		{"nontrivial intermediate overflow", "MiB", "GiB", math.MinInt64, -9007199254740992, false},
		{"exact minimum output", "KiB", "B", -9007199254740992, math.MinInt64, false},
		{"zero valid units", "us", "h", 0, 0, false},
		{"positive final overflow", "s", "ns", math.MaxInt64, 0, true},
		{"negative final overflow", "KiB", "B", -9007199254740993, 0, true},
		{"positive fractional", "KiB", "kB", 1, 0, true},
		{"negative fractional", "ms", "s", -1, 0, true},
		{"opposite families", "ms", "B", 0, 0, true},
		{"case literal", "KB", "kB", 1, 0, true},
		{"whitespace literal", " B", "B", 1, 0, true},
		{"unknown identity", "hour", "hour", 0, 0, true},
		{"compound rejected", "B", "B/s", 1, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(context.Background(), "units.convert_exact@1.0.0",
				al.Inputs{"value": tc.value, "from": tc.from, "to": tc.to}, al.Limits{})
			if tc.invalid {
				if got != nil || !al.Is(err, al.Invalid) {
					t.Fatalf("wanted invalid_input; got %v (%v)", got, err)
				}
			} else if err != nil || got != tc.want {
				t.Fatalf("wanted %d; got %v (%v)", tc.want, got, err)
			}
		})
	}
}
