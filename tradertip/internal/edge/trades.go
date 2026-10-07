package edge

// Закрытые сделки аккаунта как второй источник точек: реализованный результат
// «как торговались» (брутто/нетто) + контекст входа из trades.Trade
// (EntryRvol, EntryTrendOK, EntryStrats, entryGate*, час входа). Связка с
// сырыми барами не требуется: форварды 1ч/6ч/EOD у сделки уже реализованы
// механикой движка (стоп/тейк/сигнал), поэтому для сделок приводим
// реализованный результат и не выдумываем гипотетические форварды.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

// TradePoint — сделка в терминах статистики эджа: направление, стратегия-
// победитель, реализованный брутто/нетто, контекст входа.
type TradePoint struct {
	Ticker   string
	Day      string
	Min      int
	Strat    string
	Dir      int     // +1 лонг, −1 шорт
	GrossPct float64 // брутто (PnL% + комиссия в % от номинала)
	NetPct   float64 // нетто (PnL%)
	RVOL     float64
	TrendOK  bool
	TurnPm   float64
	GatePeak int
	GateWall int
	Reason   string
	IsShort  bool
}

// LoadTrades — закрытые сделки аккаунта за последние days торговых дней.
// dir — каталог аккаунта data/<аккаунт> (файлы ГГГГ/ММ/ДД.json).
func LoadTrades(dir string, days int) ([]trades.Trade, []string) {
	base := time.Now().AddDate(0, 0, -days)
	var all []trades.Trade
	var paths []string
	// Каталоги годов/месяцев сортируем — порядок детерминирован.
	years, _ := filepath.Glob(filepath.Join(dir, "2*"))
	sort.Strings(years)
	for _, y := range years {
		months, _ := filepath.Glob(filepath.Join(y, "*"))
		sort.Strings(months)
		for _, m := range months {
			days_, _ := filepath.Glob(filepath.Join(m, "*.json"))
			sort.Strings(days_)
			for _, f := range days_ {
				paths = append(paths, f)
			}
		}
	}
	for _, f := range paths {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var day []trades.Trade
		if json.Unmarshal(b, &day) != nil {
			continue
		}
		for _, tr := range day {
			et, err := time.Parse(time.RFC3339, tr.EntryTime)
			if err != nil {
				continue
			}
			if et.Before(base) {
				continue
			}
			all = append(all, tr)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].EntryTime < all[j].EntryTime })
	return all, nil
}

// TradePointsOf — конвертация сделок в точки + текстовые предупреждения
// о неполноте контекста.
func TradePointsOf(all []trades.Trade) ([]TradePoint, []string) {
	var pts []TradePoint
	warns := map[string]int{}
	for _, tr := range all {
		et, err := time.Parse(time.RFC3339, tr.EntryTime)
		if err != nil {
			warns["сделок с нечитаемым временем входа"]++
			continue
		}
		if tr.EntryPrice <= 0 {
			warns["сделок с нулевой ценой входа"]++
			continue
		}
		strat := strings.TrimSpace(tr.Strategy)
		if strat == "" {
			strat = "неизвестно"
		}
		dir := 1
		if tr.IsShort {
			dir = -1
		}
		// Комиссия в % номинала обеих сторон (вход+выход).
		notional := tr.EntryPrice * float64(tr.Qty)
		commPct := 0.0
		if notional > 0 {
			commPct = tr.Commission / notional * 100
		}
		pts = append(pts, TradePoint{
			Ticker:   tr.Ticker,
			Day:      et.Format("2006-01-02"),
			Min:      DayMin(et),
			Strat:    strat,
			Dir:      dir,
			GrossPct: tr.PnLPct + commPct,
			NetPct:   tr.PnLPct,
			RVOL:     tr.EntryRvol,
			TrendOK:  tr.EntryTrendOK,
			TurnPm:   tr.EntryTurnover,
			GatePeak: tr.EntryGatePeak,
			GateWall: tr.EntryGateWall,
			Reason:   tr.Reason,
			IsShort:  tr.IsShort,
		})
	}
	var out []string
	for k, v := range warns {
		out = append(out, k+": "+itoa(v))
	}
	sort.Strings(out)
	return pts, out
}
