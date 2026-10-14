// Файл candidate.go — вектор признаков отклонённого кандидата (ЭТАП 0 ТЗ
// проактивного модуля 13.10.2026). Структура живёт в пакете proactive, чтобы
// аудит фильтров (filteraudit.go) и движок (журнал) использовали один тип.
package proactive

// Candidate — запись журнала data/<аккаунт>/candidates/ГГГГ/ММ/ДД.jsonl:
// кандидат, отклонённый фильтром decide(). Все поля — снимок на момент
// решения (без lookahead).
type Candidate struct {
	TS     string  `json:"ts"` // RFC3339, МСК
	Ticker string  `json:"ticker"`
	Dir    string  `json:"dir"`    // "long"|"short"
	Reason string  `json:"reason"` // тег фильтра decide() («min-score», «RVOL», …)
	Price  float64 `json:"price"`
	Score  float64 `json:"score"`
	Rvol   float64 `json:"rvol,omitempty"`
	// TurnoverPM — медианный оборот ленты ₽/мин (группа ликвидности для ячеек бандита).
	TurnoverPM float64 `json:"turnoverPm,omitempty"`
	Volatility float64 `json:"volatility,omitempty"`
	Vwap       float64 `json:"vwap,omitempty"`
	VwapPct    float64 `json:"vwapPct,omitempty"`
	DropPct    float64 `json:"dropPct,omitempty"`
	GrindDrop  float64 `json:"grindDrop,omitempty"`
	Regime     string  `json:"regime,omitempty"`
	Strategy   string  `json:"strategy,omitempty"`
	// Strats — сила всех стратегий (вкл. «ИИ-модуль»/«ИИ-прогноз»/ИИ2) — ЭТАП 2в.
	Strats map[string]float64 `json:"strats,omitempty"`
	// HTFUp/HTFDown — дневной тренд на момент кандидата (ЭТАП 2б: «дневной
	// тренд против»).
	HTFUp   bool `json:"htfUp,omitempty"`
	HTFDown bool `json:"htfDown,omitempty"`
	Hour    int  `json:"hour"` // МСК
	Minute  int  `json:"minute"`
	Weekday int  `json:"weekday"` // 0=вс…6=сб (time.Weekday)
}
