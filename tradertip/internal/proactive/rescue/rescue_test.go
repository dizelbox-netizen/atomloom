package rescue

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestRecovery(t *testing.T) {
	t0 := time.Unix(3600, 0)
	for _, tc := range []struct {
		name   string
		prices []float64
		net    float64
		want   string
	}{
		{"fall", []float64{99.7, 99.6, 99.5}, -.006, "weak"},
		{"recover", []float64{99.3, 99.4, 99.5}, -.006, "recovery"},
		{"accelerate", []float64{99.3, 100.5, 100.6}, .004, "recovery"},
		{"costs", []float64{99.3, 100.5, 100.15}, -.0005, "recovery"},
		{"lock", []float64{99.3, 100.5, 100.35}, .0015, "reversal"},
		{"noise", []float64{99.9, 99.85, 99.8}, -.005, "watch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h History
			for i, c := range tc.prices {
				now := t0.Add(time.Duration(8+i) * time.Minute)
				d := h.Observe(Default(), t0, now, 100, c, .05, tc.net, .001)
				if i == 2 && d.State != tc.want || i < 2 && d.Exit() {
					t.Fatal(i, d)
				}
				b, _ := json.Marshal(h)
				var persisted History
				if json.Unmarshal(b, &persisted) != nil || persisted.Count != i+1 {
					t.Fatal("restore")
				}
				h = persisted
				if h.Observe(Default(), t0, now, 100, c, .05, tc.net, .001).Exit() {
					t.Fatal("duplicate")
				}
			}
			if d := h.Observe(Default(), t0, t0.Add(12*time.Minute), 100, 98, .05, -.02, .001); d.State != "warming" {
				t.Fatal("gap", d)
			}
		})
	}
	var h History
	for _, v := range []float64{math.NaN(), math.Inf(1), -1, 0} {
		if h.Observe(Default(), t0, t0.Add(time.Minute), 100, v, .05, 0, .001).State != "unavailable" || h.Count != 0 {
			t.Fatal("invalid")
		}
	}
}
