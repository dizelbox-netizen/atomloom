package aistrat

// reversal.go — реверс-фильтр стратегии «ИИ-прогноз»: live-детекция внутридневного
// разворота тренда по РЕАЛЬНЫМ барам дня (в отличие от прогнозной кривой, которая
// экстраполирует сложившийся тренд и потому не видит точку разворота — см. SBER
// 18:05→18:58 2026-09-23, когда кривая прогнозировала падение, а цена развернулась
// вверх). Если после недавнего внутридневного снижения цена начала отскакивать от
// свежего локального минимума (перепроданность + первые бычьи бары), фильтр выдаёт
// BUY даже когда прогнозная кривая показывает продолжение падения. Симметрично для
// SELL после недавнего разгона вверх. При конфликте с прогнозной кривой (в точке
// разворота она чаще всего неверна) live-разворот перекрывает экстраполяцию.

import (
	"fmt"
	"math"
)

// Reversal — live-разворотный сетуп на последнем закрытом баре анализа.
type Reversal struct {
	Side      string  // "BUY" | "SELL"
	Entry     float64 // цена входа (последнее закрытие)
	Target    float64 // целевая цена (уровень, с которого началось падение/рост)
	Stop      float64 // стоп (за экстремумом дня в окне)
	ReturnPct float64 // ожидаемая доходность до цели, %
	Reason    string
}

// DetectReversal — чистая функция детекции разворота по барам анализа текущего дня
// (массивы по возрастанию времени; последний элемент = «сейчас»). Возвращает nil,
// если разворотного сетапа нет. Проверяет BUY (отскок после падения), затем SELL.
func DetectReversal(opens, closes, highs, lows []float64, cfg ReversalCfg) *Reversal {
	if !cfg.Enabled || cfg.LookbackBars < 4 {
		return nil
	}
	if b := bullReversal(closes, highs, lows, cfg); b != nil {
		return b
	}
	return bearReversal(closes, highs, lows, cfg)
}

// descendingMinima считает число «падений» падающего ножа в ряду минимумов — то есть
// нисходящих локальных минимумов (каждая более глубокая впадина = ещё одно падение;
// между впадинами должен быть отскок — строгое неравенство справа, мелкое плато не
// засчитывается). Используется, чтобы НЕ ловить первое падение, а дождаться нескольких
// минимумов (см. ReversalCfg.MinMinima): на первом отскоке от первой впадины падающий
// нож чаще всего продолжает падать — отсюда убыточные входы «по первому падению».
func descendingMinima(lows []float64) int {
	count, prevPivot := 0, math.Inf(1)
	n := len(lows)
	i := 1
	for i < n-1 {
		if lows[i] <= lows[i-1] && lows[i] < lows[i+1] {
			// впадина: ниже левого соседа и строго ниже правого (отскок начался)
			if lows[i] < prevPivot*(1-1e-6) {
				count++
				prevPivot = lows[i]
			}
			for i+1 < n && lows[i+1] == lows[i] {
				i++
			}
		}
		i++
	}
	return count
}

// ascendingPeaks — зеркало descendingMinima для шортов: число ВОСХОДЯЩИХ локальных
// пиков (каждый выше предыдущего = ещё один импульс роста, на вершине разгон которого
// разворачивается в падение). Чтобы не ловить ПЕРВЫЙ разгон, а дождаться нескольких
// пиков (мин. MinMinima).
func ascendingPeaks(highs []float64) int {
	count, prevPivot := 0, math.Inf(-1)
	n := len(highs)
	i := 1
	for i < n-1 {
		if highs[i] >= highs[i-1] && highs[i] > highs[i+1] {
			if highs[i] > prevPivot*(1+1e-6) {
				count++
				prevPivot = highs[i]
			}
			for i+1 < n && highs[i+1] == highs[i] {
				i++
			}
		}
		i++
	}
	return count
}

// bullReversal — покупка на отскоке от свежего внутридневного дна после падения.
func bullReversal(closes, highs, lows []float64, cfg ReversalCfg) *Reversal {
	n := len(closes)
	if n < cfg.LookbackBars+2 {
		return nil
	}
	lb := cfg.LookbackBars
	// Окно: последние lb+1 баров (индексы n-1-lb..n-1). Индекс 0 окна соответствует n-1-lb.
	wL, wH := lows[n-1-lb:], highs[n-1-lb:]
	lo, loAt := math.Inf(1), 0
	hi := math.Inf(-1)
	for i := range wL {
		if wL[i] < lo {
			lo, loAt = wL[i], i
		}
		if wH[i] > hi {
			hi = wH[i]
		}
	}
	if !(hi > lo && lo > 0) {
		return nil
	}
	decline := (hi - lo) / hi
	if decline < cfg.DeclinePct {
		return nil // движения не было — не за чем разворачиваться
	}
	// НЕ покупаем на ПЕРВОМ падении: ждём, пока падающий нож сделает не меньше
	// MinMinima нисходящих минимумов (по умолчанию три). На первом отскоке от первой
	// впадины нож чаще всего продолжает падать — это и были убыточные входы «по
	// первому падению». На третьем минимуме (глубокая тройная впадина) разворот устоит.
	if descendingMinima(wL) < cfg.MinMinima {
		return nil
	}
	// Минимум должен быть СВЕЖИМ (не старше LowWindowBars баров) и уже позади
	// (хотя бы один бар после него), иначе это давний уровень или ещё идёт падение.
	// Индекс последнего бара в окне — lb (длина окна lb+1, индексы 0..lb).
	if loAt < lb-cfg.LowWindowBars || loAt >= lb {
		return nil
	}
	lastClose := closes[n-1]
	// Отскок начался (выше дна на BouncePct), но не ушли далеко (вход у дна, не гонка).
	if lastClose <= lo*(1+cfg.BouncePct) || lastClose >= lo*(1+cfg.ChasePct) {
		return nil
	}
	// Подтверждение импульса: на последнем баре НЕ пробит новый минимум (разворот,
	// а не продолжение падения). Жёсткое требование «закрылся выше предыдущего» здесь
	// не работает: на границе 5-м бакета последний бар неполный и закрывается почти
	// на той же цене — ловим отскок раньше, по не-новому-минимуму.
	if lows[n-1] <= lo {
		return nil
	}
	// Цель — недавний максимум (уровень, с которого упали); ожидаемая доходность к нему.
	ret := (hi - lastClose) / lastClose
	if ret < cfg.MinReturnPct {
		return nil
	}
	return &Reversal{
		Side: "BUY", Entry: lastClose, Target: hi,
		Stop:      lo * (1 - cfg.StopBufferPct),
		ReturnPct: ret * 100,
		Reason: fmt.Sprintf("реверс: отскок от внутридневного дна %.2f после падения %.1f%%, цель %.2f",
			lo, decline*100, hi),
	}
}

// bearReversal — продажа на откате от свежего внутридневного пика после роста (зеркало).
func bearReversal(closes, highs, lows []float64, cfg ReversalCfg) *Reversal {
	n := len(closes)
	if n < cfg.LookbackBars+2 {
		return nil
	}
	lb := cfg.LookbackBars
	wL, wH := lows[n-1-lb:], highs[n-1-lb:]
	hi, hiAt, lo := math.Inf(-1), 0, math.Inf(1)
	for i := range wH {
		if wH[i] > hi {
			hi, hiAt = wH[i], i
		}
		if wL[i] < lo {
			lo = wL[i]
		}
	}
	if !(hi > lo && lo > 0) {
		return nil
	}
	rise := (hi - lo) / lo
	if rise < cfg.DeclinePct {
		return nil
	}
	// НЕ продаём на ПЕРВОМ разгоне: ждём MinMinima восходящих пиков (зеркало BUY).
	if ascendingPeaks(wH) < cfg.MinMinima {
		return nil
	}
	// Пик свежий (не старше LowWindowBars баров) и уже позади (хотя бы бар после него).
	if hiAt < lb-cfg.LowWindowBars || hiAt >= lb {
		return nil
	}
	lastClose := closes[n-1]
	if lastClose >= hi*(1-cfg.BouncePct) || lastClose <= hi*(1-cfg.ChasePct) {
		return nil
	}
	// Подтверждение: на последнем баре НЕ пробит новый максимум (разворот вниз).
	if highs[n-1] >= hi {
		return nil
	}
	ret := (lastClose - lo) / lastClose
	if ret < cfg.MinReturnPct {
		return nil
	}
	return &Reversal{
		Side: "SELL", Entry: lastClose, Target: lo,
		Stop:      hi * (1 + cfg.StopBufferPct),
		ReturnPct: ret * 100,
		Reason: fmt.Sprintf("реверс: откат от внутридневного пика %.2f после роста %.1f%%, цель %.2f",
			hi, rise*100, lo),
	}
}

// analysisOHLC агрегирует сырые 1-м бары дня до шага stepMin и возвращает серии
// открытий/закрытий/минимумов/максимумов анализа-баров (по возрастанию времени).
// Логика бакетирования идентична analysisCloses (день → bucket = минута/step*step).
func analysisOHLC(bars []BarRecord, stepMin int) (opens, closes, highs, lows []float64) {
	if stepMin < 1 {
		stepMin = 1
	}
	type item struct {
		open, high, low, close float64
	}
	byBucket := map[int]item{}
	var order []int
	seen := map[int]bool{}
	for _, b := range bars {
		t := b.Bar.Time
		bucket := (t.Hour()*60 + t.Minute()) / stepMin * stepMin
		cur := byBucket[bucket]
		if !seen[bucket] {
			seen[bucket] = true
			order = append(order, bucket)
			cur = item{open: b.Bar.Open, high: b.Bar.High, low: b.Bar.Low, close: b.Bar.Close}
		} else {
			if b.Bar.High > cur.high {
				cur.high = b.Bar.High
			}
			if cur.low == 0 || b.Bar.Low < cur.low {
				cur.low = b.Bar.Low
			}
			cur.close = b.Bar.Close
		}
		byBucket[bucket] = cur
	}
	sortInts(order)
	for _, bucket := range order {
		it := byBucket[bucket]
		if it.close > 0 {
			opens = append(opens, it.open)
			closes = append(closes, it.close)
			highs = append(highs, it.high)
			lows = append(lows, it.low)
		}
	}
	return
}
