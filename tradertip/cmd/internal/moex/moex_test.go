package moex

import (
	"testing"
	"time"
)

// baseTime — старт торговой сессии "10:00" для детерминированных тестов агрегации.
func baseTime(minute int) time.Time {
	return time.Unix(int64(10*60*60+minute*60), 0) // 10:00:00 + minute минут (UTC)
}

func mk1m(minute int, open, closeP, high, low float64, vol int) Candle {
	return Candle{Open: open, Close: closeP, High: high, Low: low, Volume: vol, Begin: baseTime(minute)}
}

// 5-минутные свечи агрегируются из 1-минутных: OHLC по границам бакета (10:00, 10:05, …).
func TestResampleMinutesBuckets(t *testing.T) {
	in := []Candle{
		mk1m(0, 100, 101, 102, 99, 11),  // 10:00 → бакет 1
		mk1m(1, 101, 103, 104, 100, 11), // 10:01
		mk1m(2, 103, 102, 105, 101, 11), // 10:02
		mk1m(3, 102, 104, 106, 102, 11), // 10:03
		mk1m(4, 104, 105, 107, 103, 11), // 10:04
		mk1m(5, 105, 106, 107, 104, 12), // 10:05 → бакет 2
		mk1m(6, 106, 108, 109, 105, 12), // 10:06
	}
	out := resampleMinutes(in, 5)
	if len(out) != 2 {
		t.Fatalf("ожидали 2 бакета, получили %d", len(out))
	}
	b0 := out[0]
	if b0.Open != 100 || b0.Close != 105 || b0.High != 107 || b0.Low != 99 || b0.Volume != 55 {
		t.Fatalf("бакет 1 (Open/Close/High/Low/Vol) некорректен: %+v", b0)
	}
	if b0.Begin.Unix() != baseTime(0).Unix() {
		t.Fatalf("бакет 1 должен начинаться в 10:00, got %v", b0.Begin)
	}
	if b0.Begin.Location() != moscowLoc {
		t.Fatalf("бакет 1 должен быть в МСК, got %v", b0.Begin.Location())
	}
	b1 := out[1]
	if b1.Open != 105 || b1.Close != 108 || b1.High != 109 || b1.Low != 104 || b1.Volume != 24 {
		t.Fatalf("бакет 2 некорректен: %+v", b1)
	}
	if b1.Begin.Unix() != baseTime(5).Unix() {
		t.Fatalf("бакет 2 должен начинаться в 10:05, got %v", b1.Begin)
	}
	if b1.Begin.Location() != moscowLoc {
		t.Fatalf("бакет 2 должен быть в МСК, got %v", b1.Begin.Location())
	}
}

// Крайние случаи: пустой вход и minutes<=1 возвращаются без изменений.
func TestResampleMinutesEdge(t *testing.T) {
	if got := resampleMinutes(nil, 5); len(got) != 0 {
		t.Fatalf("пустой вход → пустой выход, got %+v", got)
	}
	one := []Candle{mk1m(0, 1, 2, 3, 0.5, 7)}
	if got := resampleMinutes(one, 1); len(got) != 1 || got[0].Close != 2 {
		t.Fatalf("minutes=1 не агрегирует, got %+v", got)
	}
}
