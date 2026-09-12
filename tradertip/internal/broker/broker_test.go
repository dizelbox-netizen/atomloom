package broker

import (
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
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

func TestFillPriceFromOrderStateUsesAverageInstrumentPrice(t *testing.T) {
	state := &pb.OrderState{
		LotsExecuted:         2,
		ExecutedOrderPrice:   &pb.MoneyValue{Currency: "rub", Units: 120, Nano: 500000000},
		InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 100},
	}
	// 120.50 — средняя цена одной бумаги, а не 60.25 после деления на 2 акции.
	if p := fillPriceFromOrderState(state); math.Abs(p-120.5) > 1e-6 {
		t.Fatalf("fillPriceFromOrderState = %.4f, ожидали 120.50", p)
	}

	// При отсутствии фактического исполнения используем начальную цену инструмента.
	state.ExecutedOrderPrice = nil
	if p := fillPriceFromOrderState(state); math.Abs(p-100) > 1e-6 {
		t.Fatalf("fallback fillPriceFromOrderState = %.4f, ожидали 100", p)
	}
}

// TestGenOrderIDValidUUID — OrderId должен быть валидным UUID (36 символов), иначе
// API Т-Инвестиций отклоняет заявку с ошибкой 30028 ("'order id' is invalid UUID").
func TestGenOrderIDValidUUID(t *testing.T) {
	for i := 0; i < 25; i++ {
		id := genOrderID()
		if _, err := uuid.Parse(id); err != nil {
			t.Fatalf("genOrderID() = %q — не валидный UUID: %v", id, err)
		}
		if len(id) != 36 {
			t.Fatalf("genOrderID() = %q, длина %d, ожидали 36", id, len(id))
		}
		if !strings.Contains(id, "-") {
			t.Fatalf("genOrderID() = %q — нет дефисов UUID", id)
		}
	}
}

// tinkoffInterval: известные интервалы маппятся точно, незнакомые — на час.
func TestTinkoffInterval(t *testing.T) {
	cases := []struct {
		min  int
		want pb.CandleInterval
	}{
		{1, pb.CandleInterval_CANDLE_INTERVAL_1_MIN},
		{5, pb.CandleInterval_CANDLE_INTERVAL_5_MIN},
		{10, pb.CandleInterval_CANDLE_INTERVAL_10_MIN},
		{15, pb.CandleInterval_CANDLE_INTERVAL_15_MIN},
		{30, pb.CandleInterval_CANDLE_INTERVAL_30_MIN},
		{60, pb.CandleInterval_CANDLE_INTERVAL_HOUR},
		{120, pb.CandleInterval_CANDLE_INTERVAL_2_HOUR},
		{240, pb.CandleInterval_CANDLE_INTERVAL_4_HOUR},
		{1440, pb.CandleInterval_CANDLE_INTERVAL_DAY},
		{7, pb.CandleInterval_CANDLE_INTERVAL_HOUR}, // нестандартный → час
	}
	for _, c := range cases {
		got, _ := tinkoffInterval(c.min)
		if got != c.want {
			t.Errorf("tinkoffInterval(%d) = %v, want %v", c.min, got, c.want)
		}
	}
}
