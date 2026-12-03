package broker

import (
	"math"
	"time"
)

// Metadata is a cached observation of the reference API, not an assertion
// about historical sessions/corporate actions. This method never calls an API.
type InstrumentMetadata struct {
	Lot     int
	Tick    float64
	KnownAt time.Time
	Source  string
}

func (t *Tinkoff) CachedInstrumentMetadata(ticker string) (InstrumentMetadata, bool) {
	i, err := t.figiFor(ticker)
	if err != nil || i.Lot <= 0 || math.IsNaN(i.MinStep) || math.IsInf(i.MinStep, 0) || i.MinStep <= 0 || i.KnownAt.IsZero() {
		return InstrumentMetadata{}, false
	}
	return InstrumentMetadata{Lot: i.Lot, Tick: i.MinStep, KnownAt: i.KnownAt, Source: "tinkoff:ShareBy:TQBR"}, true
}
