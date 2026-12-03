package aistrat

import (
	"encoding/json"
	"math/rand"
	"testing"
)

func TestBoostOrderCachePreservesNumericalControls(t *testing.T) {
	expected := map[string]string{"constant": "f754c278c07ce10d65f3d25934df8ac1d598f26cab544a55d4d0fafaea8d55b2", "empty": "ba8be1695803064c7e25baaf7756977a59cfbb90ac6d6e3a9a34b14e09c323f1", "mixed": "18301307f6d644561291d66a1deeca1c749e0849cba3025021feb5bd56f7ad77", "one": "dee3c9987f16f7c411852b48ae4422c43d948b75c8f75bb5ca0d3eb3deaaaa53", "reverse": "01d5ddcbfe736486fc86e9df2b0acdfecf47bd3d62d289b849e788ba65fca2a0", "ties": "14ee11288befea4af41c93ad5cbbe246a4a9d3615c9b4925d12a80d897b2fe6e", "unique": "fae567adcc3939ffc18fd05427eecc1f1cdb6d2e7ac6e440af03f17bfcdc856a"}
	for _, kind := range []string{"unique", "ties", "mixed", "constant", "reverse", "one", "empty"} {
		n := 257
		if kind == "one" {
			n = 1
		}
		if kind == "empty" {
			n = 0
		}
		samples := make([]sample, n)
		for i := range samples {
			x := make([]float64, 7)
			for f := range x {
				x[f] = float64((i * (2*f + 1)) % 263)
				switch kind {
				case "ties":
					x[f] = float64((i + f) % 5)
				case "mixed":
					if f%2 == 0 {
						x[f] = float64(i % 3)
					}
				case "constant":
					x[f] = 1
				case "reverse":
					if f%2 == 0 {
						x[f] = -x[f]
					} else {
						x[f] = float64(i % 4)
					}
				}
			}
			y := 0.
			if (i*17+3)%11 < 4 {
				y = 1
			}
			samples[i] = sample{x: x, y: y, w: .2 + float64(i%7)/3}
		}
		trees, base := fitBoost(samples, 24, 4, .1, .9, rand.New(rand.NewSource(92417)))
		raw, err := json.Marshal(struct {
			Trees []*gbNode
			Base  float64
		}{trees, base})
		if err != nil {
			t.Fatal(err)
		}
		if got := trainingHash(raw); got != expected[kind] {
			t.Fatalf("%s booster weights changed: got%s want%s", kind, got, expected[kind])
		}
	}
}
