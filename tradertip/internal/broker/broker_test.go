package broker

import (
	"math"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestMoneyToFloat(t *testing.T) {
	m := &pb.MoneyValue{Currency: "rub", Units: 123, Nano: 456000000}
	if v := moneyToFloat(m, "rub"); math.Abs(v-123.456) > 1e-6 {
		t.Fatalf("moneyToFloat = %v, хотим 123.456", v)
	}
	// чужая валюта → 0
	if v := moneyToFloat(m, "usd"); v != 0 {
		t.Fatalf("чужая валюта должна дать 0, получили %v", v)
	}
	if v := moneyToFloat(nil, "rub"); v != 0 {
		t.Fatalf("nil → 0, получили %v", v)
	}
}

func TestQuotationRoundTrip(t *testing.T) {
	for _, f := range []float64{0, 1, 12.5, 100.01, 999.99, 0.25} {
		got := quotationToFloat(quotationOf(f))
		if math.Abs(got-f) > 1e-6 {
			t.Fatalf("круговая конверсия %v → %v", f, got)
		}
	}
}

func TestStepRound(t *testing.T) {
	// шаг 0.1: 12.36 → 12.4
	if v := stepRound(12.36, 0.1); math.Abs(v-12.4) > 1e-6 {
		t.Fatalf("stepRound(12.36, 0.1) = %v, хотим 12.4", v)
	}
	// шаг 1: 12.6 → 13
	if v := stepRound(12.6, 1); math.Abs(v-13) > 1e-6 {
		t.Fatalf("stepRound(12.6, 1) = %v, хотим 13", v)
	}
	// шаг <= 0 → без изменений
	if v := stepRound(12.36, 0); v != 12.36 {
		t.Fatalf("stepRound(step=0) должен вернуть вход, получили %v", v)
	}
}
