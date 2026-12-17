package liquidity

import (
	"testing"
	"time"
	"tradertip/internal/moex"
)

func TestClosedOnly(t *testing.T) {
	now := time.Date(2026, 11, 4, 10, 15, 0, 0, time.UTC)
	var b []moex.Candle
	for i := 0; i < 16; i++ {
		b = append(b, moex.Candle{Begin: now.Add(time.Duration(i-15) * time.Minute), Volume: 23999})
	}
	for _, n := range []int{5, 15} {
		if PriorLimit(b[:15], now, n, 10) != 50 || PriorLimit(b[:15], now, n, 1) != 59 {
			t.Fatal("rounding")
		}
		b[15].Volume = 99999999
		if PriorLimit(b[:15], now, n, 10) != 50 || PriorLimit(b, now, n, 10) != 0 {
			t.Fatal("future data")
		}
		if PriorLimit(b[:4], now, n, 10) != 0 || PriorLimit(b[:15], now, n, 0) != 0 {
			t.Fatal("bad lot or prefix")
		}
		b[14].Volume = 23999 + n
		if PriorLimit(b[:15], now, n, 10) != 60 {
			t.Fatal("exact threshold")
		}
		b[14].Volume = 0
		if PriorLimit(b[:15], now, n, 10) != 0 {
			t.Fatal("suspended or gap")
		}
		b[14].Volume = int(^uint(0) >> 1)
		if PriorLimit(b[:15], now, n, 10) != 0 {
			t.Fatal("overflow")
		}
		b[14].Volume = 23999
		save := b[12].Begin
		b[12].Begin = now
		if PriorLimit(b[:15], now, n, 10) != 0 {
			t.Fatal("missing candle")
		}
		b[12].Begin = save
	}
}
