package trades

import (
	"sort"
	"strings"
	"time"
)

// Group — одна строка группировки сделок по атрибуту.
type Group struct {
	Key          string  `json:"key"`
	Count        int     `json:"count"`
	Wins         int     `json:"wins"`
	Pnl          float64 `json:"pnl"`
	WinRate      float64 `json:"winRate"` // 0..1
	AvgPnl       float64 `json:"avgPnl"`
	ProfitFactor float64 `json:"profitFactor"` // сумма прибыли / модуль суммы убытка; -1 — убытков нет
}

// Summary — сводка по периоду сделок.
type Summary struct {
	Total        float64 `json:"total"` // суммарный P/L
	Wins         int     `json:"wins"`
	Losses       int     `json:"losses"`
	Count        int     `json:"count"`
	WinRate      float64 `json:"winRate"`
	ProfitFactor float64 `json:"profitFactor"`
	BestTicker   string  `json:"bestTicker,omitempty"`
	WorstTicker  string  `json:"worstTicker,omitempty"`
	BestPnl      float64 `json:"bestPnl,omitempty"`
	WorstPnl     float64 `json:"worstPnl,omitempty"`
	AvgWin       float64 `json:"avgWin,omitempty"`
	AvgLoss      float64 `json:"avgLoss,omitempty"`
	Longs        int     `json:"longs,omitempty"`  // сколько сделок было длинными
	Shorts       int     `json:"shorts,omitempty"` // сколько сделок было шорт-сделками
}

// groupKey возвращает ключ группировки сделки по типу group.
func groupKey(t Trade, group string, loc *time.Location) string {
	exit, err := time.Parse(time.RFC3339, t.ExitTime)
	if err != nil {
		exit = time.Now()
	}
	msk := exit.In(loc)
	switch group {
	case "ticker":
		return t.Ticker
	case "reason":
		if t.Reason == "" {
			return "не указано"
		}
		return normalizeReason(t.Reason)
	case "regime":
		if t.Regime == "" {
			return "не указано"
		}
		return t.Regime
	case "weekday":
		return msk.Weekday().String()
	case "day":
		return msk.Format("2006-01-02")
	case "week":
		y, w := msk.ISOWeek()
		// первый день этой недели (понедельник)
		first := msk.AddDate(0, 0, -(int(msk.Weekday())+6)%7)
		return first.Format("2006-01-02") + " (нед." + itoa(w) + "/" + itoa(y) + ")"
	case "month":
		return msk.Format("2006-01")
	case "qtr":
		return msk.Format("2006") + "-Q" + itoa((int(msk.Month())+2)/3)
	case "strategy":
		if t.Strategy == "" {
			return "не указано"
		}
		return t.Strategy
	case "direction":
		if t.IsShort {
			return "шорт"
		}
		return "лонг"
	default:
		return t.Ticker
	}
}

// normalizeReason убирает из причины параметры в круглых скобках (например цены
// стоп-лосса/тейка: «стоп-лосс (цена 41.49 ≤ 41.50)»). Без этого группировка по
// причине размножала один и тот же тип выхода на группы с каждой встреченной ценой.
func normalizeReason(r string) string {
	if i := strings.Index(r, " ("); i >= 0 {
		return r[:i]
	}
	return r
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [16]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ProfitFactor — сумма прибыли к модулю суммы убытка. -1 — убытков нет (∞),
// 0 — прибыли нет.
func ProfitFactor(trades []Trade) float64 {
	var win, loss float64
	for _, t := range trades {
		if t.PnL >= 0 {
			win += t.PnL
		} else {
			loss += -t.PnL
		}
	}
	if loss == 0 {
		if win > 0 {
			return -1
		}
		return 0
	}
	return win / loss
}

// SummaryTrades собирает сводку по списку сделок.
func SummaryTrades(trades []Trade) Summary {
	s := Summary{}
	var winSum, lossSum float64
	for _, t := range trades {
		if t.PnL >= 0 {
			s.Wins++
			winSum += t.PnL
			if s.BestTicker == "" || t.PnL > s.BestPnl {
				s.BestTicker, s.BestPnl = t.Ticker, t.PnL
			}
		} else {
			s.Losses++
			lossSum += t.PnL
			if s.WorstTicker == "" || t.PnL < s.WorstPnl {
				s.WorstTicker, s.WorstPnl = t.Ticker, t.PnL
			}
		}
		s.Total += t.PnL
	}
	s.Count = len(trades)
	for _, t := range trades {
		if t.IsShort {
			s.Shorts++
		} else {
			s.Longs++
		}
	}
	if s.Count > 0 {
		s.WinRate = float64(s.Wins) / float64(s.Count)
	}
	if s.Wins > 0 {
		s.AvgWin = winSum / float64(s.Wins)
	}
	if s.Losses > 0 {
		s.AvgLoss = lossSum / float64(s.Losses)
	}
	s.ProfitFactor = ProfitFactor(trades)
	return s
}

// GroupTrades группирует сделки по атрибуту; строки отсортированы по убыванию P/L.
func GroupTrades(trades []Trade, group string) []Group {
	loc := riskMSK()
	buckets := map[string][]Trade{}
	var order []string
	for _, t := range trades {
		key := groupKey(t, group, loc)
		if _, ok := buckets[key]; !ok {
			order = append(order, key)
		}
		buckets[key] = append(buckets[key], t)
	}
	out := make([]Group, 0, len(buckets))
	for _, key := range order {
		g := Group{Key: key, Count: len(buckets[key])}
		var win, loss float64
		for _, t := range buckets[key] {
			g.Pnl += t.PnL
			g.Wins += b2i(t.PnL >= 0)
			if t.PnL >= 0 {
				win += t.PnL
			} else {
				loss += -t.PnL
			}
		}
		if g.Count > 0 {
			g.AvgPnl = g.Pnl / float64(g.Count)
			g.WinRate = float64(g.Wins) / float64(g.Count)
		}
		if loss > 0 {
			g.ProfitFactor = win / loss
		} else if win > 0 {
			g.ProfitFactor = -1
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pnl > out[j].Pnl })
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// EquityPoint — точка кривой депозита/накопленного P/L.
type EquityPoint struct {
	Date    string  `json:"date"`              // YYYY-MM-DD (по МСК)
	Pnl     float64 `json:"pnl"`               // накопленный P/L на дату (включительно)
	Trade   int     `json:"trade"`             // порядковый номер сделки на дату
	Deposit float64 `json:"deposit,omitempty"` // базовый депозит + P/L, если deposit задан
}

// Equity строит временной ряд накопленного P/L по закрытым сделкам, по дате
// закрытия. Если deposit > 0, в Deposit кладём базовый депозит + накопленный P/L.
func Equity(trades []Trade, deposit float64) []EquityPoint {
	sorted := make([]Trade, len(trades))
	copy(sorted, trades)
	// RFC3339-строки могут содержать разные смещения; строим кривую по
	// распарсенному времени, а не по лексикографическому порядку.
	sort.SliceStable(sorted, func(i, j int) bool {
		ti, iErr := time.Parse(time.RFC3339, sorted[i].ExitTime)
		tj, jErr := time.Parse(time.RFC3339, sorted[j].ExitTime)
		if iErr != nil || jErr != nil {
			return sorted[i].ExitTime < sorted[j].ExitTime
		}
		return ti.Before(tj)
	})

	var out []EquityPoint
	cum := 0.0
	lastDate := ""
	idx := 0
	emit := func(t Trade, date string) {
		pt := EquityPoint{Date: date, Pnl: cum, Trade: idx}
		if deposit > 0 {
			pt.Deposit = deposit + cum
		}
		if len(out) > 0 && out[len(out)-1].Date == date {
			out[len(out)-1] = pt
		} else {
			out = append(out, pt)
		}
	}
	for _, t := range sorted {
		exit, err := time.Parse(time.RFC3339, t.ExitTime)
		if err != nil {
			continue
		}
		date := exit.In(riskMSK()).Format("2006-01-02")
		cum += t.PnL
		idx++
		if date != lastDate {
			lastDate = date
		}
		emit(t, date)
	}
	return out
}

// TopTickers — сделки, сгруппированные по тикеру (успешные/убыточные акции).
func TopTickers(trades []Trade) []Group { return GroupTrades(trades, "ticker") }
