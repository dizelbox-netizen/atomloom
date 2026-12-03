package broker

import (
	"math"
	"testing"
	"time"
)

func TestCachedInstrumentMetadataRequiresRecordedProvenance(t *testing.T) {
	at := time.Date(2026, 10, 9, 9, 0, 0, 0, time.UTC)
	b := &Tinkoff{figis: map[string]figiInfo{"SBER": {Lot: 10, MinStep: .01, KnownAt: at}}}
	m, ok := b.CachedInstrumentMetadata("SBER")
	if !ok || m.Lot != 10 || m.Tick != .01 || !m.KnownAt.Equal(at) || m.Source == "" {
		t.Fatal(m, ok)
	}
	for _, i := range []figiInfo{{Lot: 10, MinStep: .01}, {Lot: 0, MinStep: .01, KnownAt: at}, {Lot: 10, MinStep: math.NaN(), KnownAt: at}, {Lot: 10, MinStep: math.Inf(1), KnownAt: at}} {
		b.figis["SBER"] = i
		if _, ok := b.CachedInstrumentMetadata("SBER"); ok {
			t.Fatal("invented missing metadata")
		}
	}
	if _, ok := b.CachedInstrumentMetadata("UNKNOWN"); ok {
		t.Fatal("unknown instrument admitted")
	}
}
