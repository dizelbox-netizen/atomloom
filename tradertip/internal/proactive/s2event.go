// Файл s2event.go — запись телеметрии срабатывания правила S2_scale_out
// (этап 3 ТЗ 13.10.2026). Живёт в пакете, чтобы движок (журнал) и будущий
// отчёт paper-фазы использовали один тип.
package proactive

import "time"

// S2Event — одно срабатывание S2_scale_out (JSONL data/<аккаунт>/proactive/
// proactive/scale-outs.jsonl). Все поля условия — снимок на момент срабатывания.
type S2Event struct {
	T      time.Time `json:"ts"` // момент решения (RFC3339, МСК)
	Ticker string    `json:"ticker"`
	Dir    string    `json:"dir"` // "long"|"short"
	// Price — цена частичного выхода: SellLimit (лонг) / BuyLimit (шорт).
	Price float64 `json:"price"`
	// RequestedShares — заявленный объём частичного выхода (исполненный — из
	// сделки с причиной «проактив S2»: лимитка может исполниться частично).
	RequestedShares int `json:"requestedShares"`
	// RemainingShares — остаток позиции после частичного выхода (для лонга >0,
	// для шорта <0).
	RemainingShares int `json:"remainingShares"`
	// Avg — средняя входа; Peak — пик цены с входа (лонг max / шорт min).
	Avg  float64 `json:"avg"`
	Peak float64 `json:"peak"`
	// Условия S2 на момент срабатывания.
	PeakFrac float64 `json:"peakFrac"` // пик прибыли, доля (≥ 0.01)
	Drawdown float64 `json:"drawdown"` // откат от пика, доля (≥ 0.003)
	RVOL     float64 `json:"rvol"`     // ≥ 1.5
	DropPct  float64 `json:"dropPct"`  // импульс против позиции
	Regime   string  `json:"regime,omitempty"`
	ScalePct float64 `json:"scalePct"` // доля частичного выхода
	Reason   string  `json:"reason"`   // причина Action (дублируется для сверки)
}
