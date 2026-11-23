package aistrat

import (
	"testing"
)

// A zero-return network must stay exactly at its observed anchor. Randomly
// initialized weights are not a trained model, and texture is not a signal.
func TestForecastLevelAnchoredNet(t *testing.T) {
	closes := risingDay(100)
	mins := make([]int, len(closes))
	for i := range mins {
		mins[i] = 600 + i*5 // 10:00..14:55
	}
	seed := closes[len(closes)-1]
	m := &fnet{}
	vol := realizedVol(closes)
	fc := m.predictPath(closes, mins, 900, 5, 1440, vol, len("SBER"), nil)
	if len(fc) == 0 {
		t.Fatal("прогноз не построился")
	}
	for _, b := range fc {
		if b.close != roundSig(seed) {
			t.Fatalf("zero-return network moved its observed anchor: got %v want %v", b.close, roundSig(seed))
		}
	}
}
