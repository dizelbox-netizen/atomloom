package ai

import "time"

// LabelSnapshots применяет hindsight-разметку к хронологическим снимкам одного тикера.
// Метка ставится только для точек, у которых есть полный future window: последние
// N баров дня/диапазона остаются неразмеченными (NULL) — это исключает частичный lookahead.
func LabelSnapshots(items []Snapshot, cfg Config, now time.Time) []Snapshot {
	if len(items) < 2 {
		return items
	}
	// Работаем по копии: дневной файл может быть прочитан другими частями программы.
	out := make([]Snapshot, len(items))
	copy(out, items)
	stamp := time.Now().UTC().Format(time.RFC3339)
	for i := 0; i < len(out); i++ {
		end := i + cfg.FutureWindow
		// Для живого последнего дня не используем точки без завершённого горизонта.
		if end >= len(out) {
			clearLabel(&out[i])
			continue
		}
		if !out[i+1].Timestamp.After(out[i].Timestamp) {
			clearLabel(&out[i])
			continue
		}
		// Горизонт должен быть непрерывным: разрыв больше двух интервалов (праздник,
		// приостановка торгов, пропуск данных) делает будущую прибыль несопоставимой.
		futureContinuous := true
		for j := i + 1; j <= end; j++ {
			gap := out[j].Timestamp.Sub(out[j-1].Timestamp)
			gapMultiplier := 2
			if cfg.CandleInterval >= 1440 {
				// На дневных свечах выходные/праздники дают разрыв в 2–4 календарных дня.
				gapMultiplier = 5
			}
			maxGap := time.Duration(gapMultiplier*cfg.CandleInterval) * time.Minute
			if gap <= 0 || gap > maxGap {
				futureContinuous = false
				break
			}
		}
		if !futureContinuous {
			clearLabel(&out[i])
			continue
		}
		price := out[i].Price
		if price <= 0 {
			clearLabel(&out[i])
			continue
		}
		var maxF, minF float64
		for j := i + 1; j <= end && j < len(out); j++ {
			high, low := out[j].High, out[j].Low
			if high <= 0 {
				high = out[j].Price
			}
			if low <= 0 {
				low = out[j].Price
			}
			// Полностью пустой future-бар — это дыра в данных, а не нейтральная точка:
			// считаем горизонт непрерывно недоступным.
			if high <= 0 || low <= 0 {
				futureContinuous = false
				break
			}
			if high < low {
				high, low = low, high
			}
			if j == i+1 {
				maxF, minF = high, low
				continue
			}
			if high > maxF {
				maxF = high
			}
			if low < minF {
				minF = low
			}
		}
		if !futureContinuous || maxF <= 0 || minF <= 0 {
			clearLabel(&out[i])
			continue
		}
		profitBuy := maxF/price - 1 - 2*cfg.CommissionPerTrade
		profitSell := price/minF - 1 - 2*cfg.CommissionPerTrade
		profitPotential := profitBuy
		label := LabelHold
		switch {
		case profitBuy >= cfg.ProfitThreshold && profitBuy > profitSell:
			label = LabelBuy
		case profitSell >= cfg.ProfitThreshold && profitSell > profitBuy:
			label = LabelSell
		default:
			label = LabelHold
		}
		if profitSell > profitPotential {
			profitPotential = profitSell
		}
		if profitPotential < 0 {
			profitPotential = 0
		}
		// Полный горизонт должен быть в прошлом: иначе оставляем все метки NULL
		// и не даём будущей информации попасть в обучающую выборку.
		futureDay := out[i+cfg.FutureWindow].Timestamp.UTC().Format("2006-01-02")
		currentDay := out[i].Timestamp.UTC().Format("2006-01-02")
		if cfg.CandleInterval < 1440 && futureDay != currentDay {
			// Разметка не должна склеивать торговые дни: конец одного дня не оцениваем
			// по открытию следующего дня.
			clearLabel(&out[i])
			continue
		}
		// Snapshot.Timestamp уже равен времени закрытия свечи (Begin + interval),
		// поэтому здесь нельзя добавлять ещё один интервал: это задерживало разметку.
		if !now.IsZero() && out[i+cfg.FutureWindow].Timestamp.After(now) {
			clearLabel(&out[i])
			continue
		}
		pb, ps, pp, maxFp, minFp := profitBuy, profitSell, profitPotential, maxF, minF
		b, s, h := 0.0, 0.0, 0.0
		switch label {
		case LabelBuy:
			b = 1
		case LabelSell:
			s = 1
		default:
			h = 1
		}
		out[i].PositionSignal = label.String()
		out[i].LabelBuy, out[i].LabelSell, out[i].LabelHold = &b, &s, &h
		out[i].ProfitBuy, out[i].ProfitSell, out[i].ProfitPotential = &pb, &ps, &pp
		out[i].MaxFuture, out[i].MinFuture = &maxFp, &minFp
		out[i].Labeled = true
		out[i].LabeledAt = stamp
	}
	return out
}

// labelOf возвращает класс снимка, если он размечен.
func labelOf(s Snapshot) (Label, bool) {
	switch {
	case s.LabelBuy != nil && *s.LabelBuy == 1:
		return LabelBuy, true
	case s.LabelSell != nil && *s.LabelSell == 1:
		return LabelSell, true
	case s.LabelHold != nil && *s.LabelHold == 1:
		return LabelHold, true
	}
	return LabelHold, false
}

func clearLabel(s *Snapshot) {
	s.Labeled = false
	s.PositionSignal = ""
	s.LabelBuy, s.LabelSell, s.LabelHold = nil, nil, nil
	s.ProfitBuy, s.ProfitSell, s.ProfitPotential = nil, nil, nil
	s.MaxFuture, s.MinFuture = nil, nil
	s.LabeledAt = ""
}
