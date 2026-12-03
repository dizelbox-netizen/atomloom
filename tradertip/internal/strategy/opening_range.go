package strategy

import (
	"fmt"

	"tradertip/internal/moex"
	"tradertip/internal/openingrange"
	"tradertip/internal/trades"
)

type openingRangeNamed struct {
	name string
	rule *openingrange.Rule
}

func (r openingRangeNamed) Name() string { return r.name }

func (r openingRangeNamed) Evaluate([]Candle) Result {
	return Result{Name: r.name, Signal: Hold, Detail: "Для ORB нужна закрытая минутная свеча с квитанцией Sandbox"}
}

func OpeningRangeSelection(names []string) (string, error) {
	for _, name := range names {
		if IsOpeningRange(name) {
			if len(names) != 1 {
				return "", fmt.Errorf("профиль ORB должен содержать один вариант пробоя")
			}
			return name, nil
		}
	}
	return "", nil
}

func IsOpeningRange(name string) bool {
	_, ok := openingrange.Config{}.ForVariant(name)
	return ok
}

func (s *Set) EvaluateOpeningRange(candles []moex.Candle, market *trades.EntryMarketData) (Result, bool) {
	if len(s.list) != 1 {
		return Result{}, false
	}
	item, ok := s.list[0].(openingRangeNamed)
	if !ok {
		return Result{}, false
	}
	result := item.Evaluate(nil)
	if market == nil || market.IntervalMinutes != 1 || market.VolumeReceiptID == "" || len(candles) == 0 ||
		!candles[len(candles)-1].Begin.Equal(market.BarBegin) || market.ValidateFreshness(market.ObservedAt) != nil {
		return result, true
	}
	decision := item.rule.EvaluateClosedMinutes(candles)
	result.Detail = openingRangeReasons[decision.Reason]
	if result.Detail == "" {
		result.Detail = "Условия входа ORB не выполнены"
	}
	if decision.Buy {
		result.Signal, result.Score, result.Fired = Buy, 1, true
	}
	return result, true
}

var openingRangeReasons = map[string]string{
	"orb_breakout_confirmed":      "Подтверждён пробой утреннего диапазона",
	"orb_delayed_entry":           "Закрылась следующая пятиминутная свеча после пробоя",
	"orb_persistence_confirmed":   "Цена удержалась выше диапазона после пробоя",
	"orb_before_main_session":     "Ожидается начало окна ORB",
	"orb_opening_history_missing": "Не хватает минутных свечей с начала окна",
	"orb_session_gap_or_disorder": "В минутном ряду есть пропуск или нарушен порядок свечей",
	"orb_invalid_or_illiquid_bar": "В минутном ряду повреждённая свеча или нулевой объём",
	"orb_range_forming":           "Утренний диапазон ещё формируется",
	"orb_range_ready":             "Утренний диапазон рассчитан",
	"orb_range_outside_bounds":    "Ширина диапазона вне допустимых границ",
	"orb_outside_entry_window":    "Окно входа ORB закрыто",
	"orb_no_fresh_breakout":       "Свежего пробоя нет",
	"orb_waiting_signal_candle":   "Ожидается закрытие пятиминутной свечи",
	"orb_waiting_confirmation":    "Ожидается следующая пятиминутная свеча после пробоя",
	"orb_already_signalled":       "Первый пробой по этой бумаге уже рассмотрен",
	"orb_anomalous_signal_bar":    "У пробойной свечи слишком резкий скачок цены",
	"orb_nonbullish_breakout":     "Пробойная свеча закрылась на уровне открытия или ниже",
	"orb_volume_unconfirmed":      "Объём пробоя ниже порога",
	"orb_vwap_unconfirmed":        "Пробойная свеча закрылась на уровне VWAP или ниже",
	"orb_persistence_failed":      "Цена не удержалась после пробоя",
}
