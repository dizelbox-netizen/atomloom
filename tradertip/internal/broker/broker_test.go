package broker

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/russianinvestments/invest-api-go-sdk/investgo"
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

func TestFillPriceFromOrderStateUsesTotalDividedByShares(t *testing.T) {
	state := &pb.OrderState{
		LotsExecuted:         2,
		ExecutedOrderPrice:   &pb.MoneyValue{Currency: "rub", Units: 120, Nano: 500000000}, // 120.50 ₽ ВСЕГО
		InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 100},
	}
	// ExecutedOrderPrice — общая стоимость исполнения, делим на число акций (2 шт):
	// цена за бумагу = 120.50 / 2 = 60.25, а НЕ 120.50 (иначе exitPrice=номинал сделки).
	if p := fillPriceFromOrderState(state, 2); math.Abs(p-60.25) > 1e-6 {
		t.Fatalf("fillPriceFromOrderState = %.4f, ожидали 60.25", p)
	}
	// shares неизвестен → не выводим фантомную цену из общей суммы, полагаемся на 0.
	if p := fillPriceFromOrderState(state, 0); p != 0 {
		t.Fatalf("shares=0 должен дать 0, получили %v", p)
	}

	// При отсутствии фактического исполнения используем начальную цену инструмента
	// (это уже цена за единицу — не делим).
	state.ExecutedOrderPrice = nil
	if p := fillPriceFromOrderState(state, 0); math.Abs(p-100) > 1e-6 {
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

// TestFigiCacheRoundTripSkipsInvalidEntries проверяет атомарность и валидацию
// кэша FIGI: поврежденные записи с пустым FIGI или нулевым лотом не восстанавливаются.
func TestFigiCacheRoundTripSkipsInvalidEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "figi_cache.json")
	src := &Tinkoff{figis: map[string]figiInfo{
		"SBER": {Figi: "figi-sber", Lot: 10, MinStep: 0.1, Currency: "rub"},
		"BAD":  {Figi: "", Lot: 1},
	}, byFigi: map[string]string{"figi-sber": "SBER"}}
	src.saveFigiCache(path)

	dst := &Tinkoff{figis: map[string]figiInfo{}, byFigi: map[string]string{}}
	dst.loadFigiCache(path)
	if got, ok := dst.figis["SBER"]; !ok || got.Figi != "figi-sber" || got.Lot != 10 {
		t.Fatalf("корректная запись кэша не восстановлена: %+v", dst.figis)
	}
	if _, ok := dst.figis["BAD"]; ok {
		t.Fatal("запись без FIGI не должна восстанавливаться")
	}
	if dst.byFigi["figi-sber"] != "SBER" {
		t.Fatalf("обратный индекс FIGI не восстановлен: %+v", dst.byFigi)
	}
}

// TestFillPriceFromPostOrderUsesTotalDividedByShares проверяет, что цена из ответа
// на размещение считается как ОБЩАЯ стоимость исполнения, делённая на акции:
// ExecutedOrderPrice в PostOrderResponse — общий объём, а не цена за единицу.
func TestFillPriceFromPostOrderUsesTotalDividedByShares(t *testing.T) {
	resp := &investgo.PostOrderResponse{PostOrderResponse: &pb.PostOrderResponse{
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
		LotsExecuted:          2,
		ExecutedOrderPrice:    &pb.MoneyValue{Currency: "rub", Units: 120, Nano: 500000000}, // 120.50 ₽ ВСЕГО
		InitialSecurityPrice:  &pb.MoneyValue{Currency: "rub", Units: 100},
	}}
	// 2 исполненные акции: цена за бумагу = 120.50 / 2 = 60.25.
	if got := fillPriceFromPostOrder(resp, 2); math.Abs(got-60.25) > 1e-6 {
		t.Fatalf("цена частичного филла = %.4f, ожидали 60.25", got)
	}
	// shares неизвестен → фантомную цену из общей суммы не выводим.
	if got := fillPriceFromPostOrder(resp, 0); got != 0 {
		t.Fatalf("shares=0 должен дать 0, got %.2f", got)
	}
}

func TestFillPriceFromPostOrderDoesNotUseInitialPriceForNewOrder(t *testing.T) {
	resp := &investgo.PostOrderResponse{PostOrderResponse: &pb.PostOrderResponse{
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW,
		LotsExecuted:          0,
		InitialSecurityPrice:  &pb.MoneyValue{Currency: "rub", Units: 120},
	}}
	if got := fillPriceFromPostOrder(resp, 0); got != 0 {
		t.Fatalf("NEW-заявка не должна выдавать фиктивный филл, got %.2f", got)
	}
}

// TestFillPriceFromPostOrderUnitPrefersPerUnit — корневой фикс half-fill: цена
// исполнения за 1 акцию берётся из per-unit InitialSecurityPrice. Деление
// ExecutedOrderPrice на shares для заказа qty>1 давало РОВНО долю лимита
// (реальные аварии: PHOR 5043→2521.5, LKOH 23.09 5429→2715.75 — оба qty=2), уводя
// P/L в фантомный минус при плоском ходе цены.
func TestFillPriceFromPostOrderUnitPrefersPerUnit(t *testing.T) {
	resp := &investgo.PostOrderResponse{PostOrderResponse: &pb.PostOrderResponse{
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL,
		LotsExecuted:          1,
		// ExecutedOrderPrice здесь «уже per-акцию» (признак битых ответов) — лимит 5429.
		ExecutedOrderPrice:   &pb.MoneyValue{Currency: "rub", Units: 5429, Nano: 460000000},
		InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 5429, Nano: 460000000}, // лимит, per-акцию
	}}
	// executedShares = LotsExecuted(1) × lot — если лот 1 и заказ на 1 шт, деление
	// не било бы; но эталонный случай: InitialSecurityPrice должен вернуться ПРЯМО,
	// а не делиться на 2.
	if got := fillPriceFromPostOrderUnit(resp.PostOrderResponse, 1); math.Abs(got-5429.46) > 1e-2 {
		t.Fatalf("цена за 1 акцию = %.4f, ожидали 5429.46 (InitialSecurityPrice per-unit)", got)
	}
	// Ключевой случай: заказ qty=2 (executedShares=2). Со старым путём
	// (ExecutedOrderPrice/shares) получили бы 5429.46/2≈2714.7 — фантом. Новый путь
	// возвращает InitialSecurityPrice без деления.
	if got := fillPriceFromPostOrderUnit(resp.PostOrderResponse, 2); math.Abs(got-5429.46) > 1e-2 {
		t.Fatalf("цена за 1 акцию при qty=2 = %.4f, ожидали 5429.46 без деления", got)
	}
	// Нет исполнения → 0.
	if got := fillPriceFromPostOrderUnit(resp.PostOrderResponse, 0); got != 0 {
		t.Fatalf("нет исполнения → 0, got %.2f", got)
	}
	// Запасной путь: если InitialSecurityPrice отсутствует, ExecutedOrderPrice
	// трактуется как общая стоимость и делится на shares.
	resp2 := &investgo.PostOrderResponse{PostOrderResponse: &pb.PostOrderResponse{
		LotsExecuted:       1,
		ExecutedOrderPrice: &pb.MoneyValue{Currency: "rub", Units: 120, Nano: 500000000}, // 120.50 всего
	}}
	if got := fillPriceFromPostOrderUnit(resp2.PostOrderResponse, 2); math.Abs(got-60.25) > 1e-6 {
		t.Fatalf("запасной путь = %.4f, ожидали 60.25", got)
	}
}
