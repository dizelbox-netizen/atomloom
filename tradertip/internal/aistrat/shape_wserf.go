package aistrat

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/console"
)

// shape_wserf.go — walk-forward ОЦЕНКА ТОЧНОСТИ основного shape-прогноза (профиль
// «типичного» дня) по накопленной истории raw + накопление его СОБСТВЕННОЙ калибровки
// смещения (shape_calib.json).
//
// Зачем: страница «ИИ-прогноз» рисует shape-линию (см. shape.go), но точность измерялась
// только у одношаговой нейросети (forecast_wserf.go) — у фактически рисуемого графика
// метрик не было, и калибровка смещения применялась «чужая» (сетевая). Здесь каждый
// исторический день прогнозируется так, как это делал бы живой процесс в ту минуту:
// профиль строится ТОЛЬКО по предыдущим дням (без утечки будущего), на каждые ~30 минут
// дня строится as-of прогноз остатка дня и сравнивается с фактом. Метрики: RMSE прогноза
// против baseline «флэт от текущей цены» (driftless random walk), skill = 1 − RMSE/база,
// точность направления остатка дня, ошибка терминальной цены. По (тикер, час) накапливается
// среднее смещение (прогноз−факт) — сохраняется в shape_calib.json, и живой shape-прогноз
// вычитает его (Shape.BiasStrength). Калибровка накапливается блоками: блок видит только
// смещения, выученные ПРЕДЫДУЩИМИ блоками.

const (
	// swEvalPointStep — шаг точек оценки по времени дня (минут): каждые полчаса.
	swEvalPointStep = 30
	// swEvalFromMin — первая точка оценки (минуты с полуночи): утро должно устояться,
	// чтобы у момента/аналогов было окно сравнения.
	swEvalFromMin = 11 * 60
	// swEvalMinAhead — минимум будущих баров анализа от точки оценки.
	swEvalMinAhead = 12
)

// ShapeWalkReport — итог walk-forward оценки точности shape-прогноза.
type ShapeWalkReport struct {
	Tickers    int       `json:"tickers"`
	EvalDays   int       `json:"eval_days"`
	Forecasts  int       `json:"forecasts"` // число as-of прогнозов (точка дня → остаток дня)
	Points     int       `json:"points"`    // сравнённых прогнозных точек
	FirstDate  string    `json:"first_date"`
	LastDate   string    `json:"last_date"`
	Blocks     []SwBlock `json:"blocks"`
	BlockCount int       `json:"block_count"`
	// Итоги по всему отложенному (OOS) периоду: RMSE в % цены и база «флэт от цены».
	TotalRmsePct     float64 `json:"total_rmse_pct"`
	TotalBaseRmsePct float64 `json:"total_base_rmse_pct"`
	Skill            float64 `json:"skill"`   // 1 − RMSE/база (>0 — прогноз точнее флэта)
	DirAcc           float64 `json:"dir_acc"` // точность направления остатка дня (случай 0.5)
	TermBiasPct      float64 `json:"term_bias_pct"`
	TermRmsePct      float64 `json:"term_rmse_pct"`
	// BandCov — доля сравнённых точек, где факт внутри конуса аналогов [lo,hi] (10/90%)
	// (полоса 15/85% «похожих дней» должна покрывать ~70% факта, если честна).
	BandCov float64 `json:"band_cov"`
	// OptAmp/SkillOpt — оптимальная амплитуда пути по всему OOS и skill при ней:
	// рекомендация для Shape.Amplitude (сколько профильного хода реально работает).
	OptAmp      float64   `json:"opt_amp"`
	SkillOpt    float64   `json:"skill_opt"`
	AmpByH      []float64 `json:"amp_by_h,omitempty"` // оптимум по куска́м горизонта (≤1ч/≤2ч/≤4ч/дальше)
	CalibTicked int       `json:"calib_tickers"`
	SavedCalib  string    `json:"saved_calib"`
}

// SwBlock — метрики одного блока времени (между пополнениями калибровки).
type SwBlock struct {
	From        string  `json:"from"`
	To          string  `json:"to"`
	Days        int     `json:"days"`
	Forecasts   int     `json:"forecasts"`
	RmsePct     float64 `json:"rmse_pct"`
	BaseRmsePct float64 `json:"base_rmse_pct"`
	Skill       float64 `json:"skill"`
	DirAcc      float64 `json:"dir_acc"`
	TermBiasPct float64 `json:"term_bias_pct"`
	TermRmsePct float64 `json:"term_rmse_pct"`
	BandCov     float64 `json:"band_cov"`
	// OptAmp/SkillOpt — оптимальная амплитуда пути блока (см. ampOpt) и skill при ней:
	// рекомендация для Shape.Amplitude и «потолок» точности сжатия пути.
	OptAmp   float64 `json:"opt_amp"`
	SkillOpt float64 `json:"skill_opt"`
	// AmpByH — оптимальная амплитуда по куска́м горизонта (≤1ч, ≤2ч, ≤4ч, дальше):
	// где профильный ход работает, а где только мешает.
	AmpByH []float64 `json:"amp_by_h,omitempty"`
}

// swH — моменты одного куска горизонта для подбора амплитуды (см. ampOpt).
type swH struct {
	p2, pb, b2 float64
	n          int
}

// swAcc — накопитель метрик одного блока: ошибки пути по точкам, терминальные ошибки,
// направление, смещение по (тикер, час) для калибровки и моменты для подбора амплитуды
// пути — по КУСКАМ ГОРИЗОНТА (hAmp): ошибка прогноза при амплитуде λ равна λ·p + b
// (p — лог-путь прогноза от seed, b — лог-база «флэт от seed»), MSE(λ) восстанавливается
// по Σp², Σb², Σpb каждого куска. Профильный ход может иметь сигнал на ближнем горизонте
// и шум — на дальнем; куски это показывают.
type swAcc struct {
	errSq, baseSq   float64
	termSum, termSq float64
	dirOK           float64
	days            int
	forecasts       int
	points          int
	bandN, bandCov  float64 // покрытие конусом: факт внутри [lo,hi] / точек с конусом
	hAmp            [swAmpBuckets]swH
	calSum          map[string]*[24]float64
	calCnt          map[string]*[24]int
}

// swAmpBuckets — число кусков горизонта для подбора амплитуды, swAmpEdges — границы
// в минутах «вперёд» от точки прогноза (верхние границы кусков, последний — до конца дня).
const (
	swAmpBuckets = 4
	swAmpB1      = 60
	swAmpB2      = 120
	swAmpB3      = 240
)

// bandCov — доля покрытия конуса (факт внутри [lo,hi]) по накопленным точкам.
func bandCov(acc *swAcc) float64 {
	if acc.bandN <= 0 {
		return 0
	}
	return acc.bandCov / acc.bandN
}

// swAmpBucket — индекс куска горизонта для минуты «вперёд».
func swAmpBucket(ahead int) int {
	switch {
	case ahead <= swAmpB1:
		return 0
	case ahead <= swAmpB2:
		return 1
	case ahead <= swAmpB3:
		return 2
	default:
		return 3
	}
}

func newSwAcc() *swAcc {
	return &swAcc{calSum: map[string]*[24]float64{}, calCnt: map[string]*[24]int{}}
}

// rmsePct — RMSE по сумме квадратов, в процентах (лог-ошибки ≈ относительная ошибка цены).
func rmsePct(sumSq float64, n int) float64 {
	if n <= 0 {
		return 0
	}
	return math.Sqrt(sumSq/float64(n)) * 100
}

// ampOpt — по моментам (Σp², Σpb, Σb²) возвращает оптимальную амплитуду пути λ*
// (минимум MSE(λ) = λ²Σp² + 2λΣpb + Σb²) и skill при ней (1 − RMSE(λ*)/RMSE(0)).
// λ* клампится в [0, 1]: отрицательная амплитуда («разворот пути») и усиление >1
// вне смысла инструмента; отчёт показывает, есть ли смысл в профильном ходе вообще.
func ampOpt(p2, pb, b2 float64) (amp, skill float64) {
	if p2 <= 0 || b2 <= 0 {
		return 0, 0
	}
	amp = -pb / p2
	if amp < 0 {
		amp = 0
	}
	if amp > 1 {
		amp = 1
	}
	rmseAmp := math.Sqrt(amp*amp*p2 + 2*amp*pb + b2)
	rmse0 := math.Sqrt(b2)
	skill = 1 - rmseAmp/rmse0
	return amp, skill
}

// ampOptOf — оптимальная амплитуда/skill по сумме кусков горизонта.
func ampOptOf(h []swH) (amp, skill float64) {
	var p2, pb, b2 float64
	for _, x := range h {
		p2 += x.p2
		pb += x.pb
		b2 += x.b2
	}
	return ampOpt(p2, pb, b2)
}

// WalkForwardShape — walk-forward оценка точности shape-прогноза по истории raw и
// накопление его калибровки смещения. evalDays — сколько календарных дней истории
// оценивать; blockDays — размер блока накопления калибровки. Шум (OU-рельеф) отключается
// (VolScale=0): измеряется точность ОЖИДАЕМОГО пути, а не стохастической текстуры.
func (s *AIStrategy) WalkForwardShape(rawDir string, evalDays, blockDays int) (*ShapeWalkReport, error) {
	if evalDays <= 0 {
		evalDays = 120
	}
	if blockDays <= 0 {
		blockDays = 14
	}
	step := s.cfg.AnalysisIntervalMin
	if step < 1 {
		step = 1
	}
	today := time.Now()
	// запас календарных дней на профиль (Shape.Days — торговые дни ≈ ×1.5 календарных)
	profileCal := s.cfg.Shape.Days * 3 / 2
	if profileCal < 60 {
		profileCal = 60
	}
	allDays := collectShapeDays(rawDir, step, evalDays+profileCal, today)
	if len(allDays) == 0 {
		return nil, fmt.Errorf("нет данных для walk-forward shape-оценки в %s", rawDir)
	}
	byTicker := map[string][]dayL{}
	tickers := map[string]bool{}
	for _, d := range allDays {
		byTicker[d.ticker] = append(byTicker[d.ticker], d.dayL)
		tickers[d.ticker] = true
	}
	for t := range byTicker {
		ds := byTicker[t]
		sort.SliceStable(ds, func(a, b int) bool { return ds[a].date.Before(ds[b].date) })
		byTicker[t] = ds
	}

	// Хронологические даты оценки: последние evalDays календарных дней истории.
	dateSet := map[int64]time.Time{}
	for _, d := range allDays {
		dateSet[d.dayL.date.Unix()/86400] = d.dayL.date
	}
	var evalList []time.Time
	for _, dt := range dateSet {
		evalList = append(evalList, dt)
	}
	sort.Slice(evalList, func(a, b int) bool { return evalList[a].Before(evalList[b]) })
	if len(evalList) > evalDays {
		evalList = evalList[len(evalList)-evalDays:]
	}

	// Конфиг без шума: оцениваем ожидаемый путь (стохастическая текстура — не точность).
	// Амплитуда — единая глобальная (AmpByH снят): пересчёт оптимальной амплитуды в
	// отчёте предполагает путь вида evalAmp×«полный ход»; кусочная амплитуда живого
	// конфига исказила бы рекомендацию по кускам горизонта — её отчёт и выдаёт сам.
	evalCfg := s.cfg
	evalCfg.Shape.VolScale = 0
	evalCfg.Shape.AmpByH = nil
	evalS := &AIStrategy{cfg: evalCfg, log: s.log}

	logf := func(f string, a ...interface{}) {
		if s.log != nil {
			s.log(fmt.Sprintf(f, a...))
		}
	}
	logf("[shape-eval] история: дней=%d тикеров=%d (%s..%s), профиль=%d торг.дней, аналоги k=%d w=%.2f",
		len(allDays), len(byTicker), evalList[0].Format("2006-01-02"), evalList[len(evalList)-1].Format("2006-01-02"),
		s.cfg.Shape.Days, s.cfg.Shape.AnalogK, s.cfg.Shape.AnalogWeight)

	rep := &ShapeWalkReport{
		Tickers:   len(tickers),
		EvalDays:  len(evalList),
		FirstDate: evalList[0].Format("2006-01-02"),
		LastDate:  evalList[len(evalList)-1].Format("2006-01-02"),
	}

	// Прогрессивная калибровка: блок оценивается со смещениями, накопленными только
	// ПРЕДЫДУЩИМИ блоками; после блока его ошибки вливаются в общую копилку.
	// Смещение калибруется ДВУХУРОВНЕВО: глобальное рыночное (сумма по всем тикерам —
	// тысячи наблюдений на час, надёжно) + отклонение тикера от глобального с усадкой
	// n/(n+shrinkN) (на блок у тикера ≤14 наблюдений на час — сырая оценка шумит и
	// на полной силе УХУДШАЛА skill: блок 07.2026 дал skill −0.085 при полной силе).
	gSum := map[string]*[24]float64{}
	gCnt := map[string]*[24]int{}
	gAllSum := &[24]float64{}
	gAllCnt := &[24]int{}
	// Действующая амплитуда пути в этой оценке (0 в конфиге = 1): измеренные моменты
	// относятся к пути, уже сжатому ею, — оптимумы в отчёте пересчитываются к ПОЛНОЙ
	// амплитуде, чтобы рекомендация была сразу пригодна для shape_amplitude в конфиге.
	evalAmp := evalCfg.Shape.Amplitude
	if evalAmp <= 0 {
		evalAmp = 1
	}
	rescaleAmp := func(a float64) float64 {
		a *= evalAmp
		if a < 0 {
			a = 0
		}
		if a > 1 {
			a = 1
		}
		return a
	}
	calibFor := func(tk string) *[24]float64 {
		var out [24]float64
		ptSum, ptCnt := gSum[tk], gCnt[tk] // nil — по тикеру ещё нет наблюдений
		for h := 0; h < 24; h++ {
			// глобальное рыночное смещение часа — полной силой
			if gAllCnt[h] >= calibMinN {
				out[h] += gAllSum[h] / float64(gAllCnt[h])
			}
			// отклонение тикера от глобального — с усадкой по числу наблюдений
			if ptCnt != nil && ptCnt[h] >= calibMinN {
				m := ptSum[h] / float64(ptCnt[h])
				shrink := float64(ptCnt[h]) / float64(ptCnt[h]+calibShrinkN)
				g := 0.0
				if gAllCnt[h] >= calibMinN {
					g = gAllSum[h] / float64(gAllCnt[h])
				}
				out[h] += (m - g) * shrink
			}
		}
		return &out
	}
	mergeAcc := func(acc *swAcc) {
		for tk, sm := range acc.calSum {
			if gSum[tk] == nil {
				gSum[tk] = &[24]float64{}
				gCnt[tk] = &[24]int{}
			}
			for h := 0; h < 24; h++ {
				gSum[tk][h] += sm[h]
				gCnt[tk][h] += acc.calCnt[tk][h]
				gAllSum[h] += sm[h]
				gAllCnt[h] += acc.calCnt[tk][h]
			}
		}
	}

	var totErrSq, totBaseSq, totTerm, totTermSq, totDir float64
	var totBandN, totBandCov float64
	var totH [swAmpBuckets]swH
	var totForecasts, totPoints int

	acc := newSwAcc()
	blockStart := evalList[0]
	closeBlock := func(endDay time.Time) {
		if acc.points > 0 {
			skill := 0.0
			if acc.baseSq > 0 {
				skill = 1 - math.Sqrt(acc.errSq)/math.Sqrt(acc.baseSq)
			}
			dirAcc := 0.0
			if acc.forecasts > 0 {
				dirAcc = acc.dirOK / float64(acc.forecasts)
			}
			termBias, termRmse := 0.0, 0.0
			if acc.forecasts > 0 {
				termBias = acc.termSum / float64(acc.forecasts)
				termRmse = math.Sqrt(acc.termSq / float64(acc.forecasts))
			}
			optAmp, skillOpt := ampOptOf(acc.hAmp[:])
			bAmps := make([]float64, len(acc.hAmp))
			for i, hb := range acc.hAmp {
				a, _ := ampOpt(hb.p2, hb.pb, hb.b2)
				bAmps[i] = rescaleAmp(a)
			}
			rep.Blocks = append(rep.Blocks, SwBlock{
				From:        blockStart.Format("2006-01-02"),
				To:          endDay.Format("2006-01-02"),
				Days:        acc.days,
				Forecasts:   acc.forecasts,
				RmsePct:     rmsePct(acc.errSq, acc.points),
				BaseRmsePct: rmsePct(acc.baseSq, acc.points),
				Skill:       skill,
				DirAcc:      dirAcc,
				TermBiasPct: termBias * 100,
				TermRmsePct: termRmse * 100,
				OptAmp:      rescaleAmp(optAmp),
				SkillOpt:    skillOpt,
				AmpByH:      bAmps,
				BandCov:     bandCov(acc),
			})
			totErrSq += acc.errSq
			totBaseSq += acc.baseSq
			totBandN += acc.bandN
			totBandCov += acc.bandCov
			totTerm += acc.termSum
			totTermSq += acc.termSq
			totDir += acc.dirOK
			for i, hb := range acc.hAmp {
				totH[i].p2 += hb.p2
				totH[i].pb += hb.pb
				totH[i].b2 += hb.b2
				totH[i].n += hb.n
			}
			totForecasts += acc.forecasts
			totPoints += acc.points
			mergeAcc(acc)
		}
		acc = newSwAcc()
		blockStart = endDay.AddDate(0, 0, 1)
	}

	// Указатель текущего дня в списке дней каждого тикера (списки отсортированы).
	dayPos := make(map[string]int, len(byTicker))
	for _, day := range evalList {
		if !day.Before(blockStart.AddDate(0, 0, blockDays)) {
			closeBlock(day.AddDate(0, 0, -1))
		}
		acc.days++
		for ticker, ds := range byTicker {
			i := dayPos[ticker]
			for i < len(ds) && ds[i].date.Unix()/86400 < day.Unix()/86400 {
				i++
			}
			dayPos[ticker] = i
			if i >= len(ds) || ds[i].date.Unix()/86400 != day.Unix()/86400 {
				continue
			}
			// окно профиля: календарный срез + последние Shape.Days торговых дней
			// (зеркало refreshShapes). Дни СТРОГО ДО дня оценки: день оценки в профиль
			// не попадает (иначе — утечка: прогнозируем день, зная его путь).
			cut := day.AddDate(0, 0, -(s.cfg.Shape.Days*2 + 15))
			var win []dayL
			for _, d := range ds[:i] {
				if !d.date.Before(cut) {
					win = append(win, d)
				}
			}
			if len(win) > s.cfg.Shape.Days {
				win = win[len(win)-s.cfg.Shape.Days:]
			}
			if len(win) < s.cfg.Shape.MinDays {
				continue
			}
			sp := buildShapeProfile(ticker, win, step, s.cfg.Shape.Smooth, s.cfg.Shape.WeekMinDays,
				s.cfg.Shape.RecencyHalflife, s.cfg.Shape.OutlierMult)
			if sp == nil || sp.nDays < s.cfg.Shape.MinDays {
				continue
			}
			// Многогоризонтная модель пути по вектору признаков (pathvec.go) обучается
			// на том же окне СТРОГО ДО дня оценки — as-of без утечки, зеркало refreshShapes.
			if s.cfg.Shape.PathEnabled {
				sp.pv = trainPathModel(sp, s.cfg.Shape)
			}
			// оценка строго БЕЗ шума (evalS — копия конфига с VolScale=0):
			// измеряется точность ожидаемого пути
			evalS.shapeEvalDay(sp, ticker, ds[i], calibFor(ticker), acc)
		}
	}
	closeBlock(evalList[len(evalList)-1])

	rep.BlockCount = len(rep.Blocks)
	rep.Forecasts = totForecasts
	rep.Points = totPoints
	if totPoints > 0 {
		rep.TotalRmsePct = rmsePct(totErrSq, totPoints)
		rep.TotalBaseRmsePct = rmsePct(totBaseSq, totPoints)
		if rep.TotalBaseRmsePct > 0 {
			rep.Skill = 1 - rep.TotalRmsePct/rep.TotalBaseRmsePct
		}
	}
	if totForecasts > 0 {
		rep.TermBiasPct = totTerm / float64(totForecasts) * 100
		rep.TermRmsePct = math.Sqrt(totTermSq/float64(totForecasts)) * 100
		rep.DirAcc = totDir / float64(totForecasts)
	}
	if totBandN > 0 {
		rep.BandCov = totBandCov / totBandN
	}
	rep.OptAmp, rep.SkillOpt = ampOptOf(totH[:])
	rep.OptAmp = rescaleAmp(rep.OptAmp)
	rep.AmpByH = make([]float64, swAmpBuckets)
	for i, hb := range totH {
		a, _ := ampOpt(hb.p2, hb.pb, hb.b2)
		rep.AmpByH[i] = rescaleAmp(a)
	}

	// Финальная калибровка смещения shape-прогноза (вся накопленная история ошибок):
	// та же двухуровневая формула, что в calibFor — глобальный час полной силой плюс
	// отклонение тикера с усадкой; значения сохраняются уже сжатыми, живой путь
	// применяет их как есть (calibReadShape).
	store := &fCalibStore{Step: step, Per: map[string][24]float64{}}
	for tk := range gSum {
		var per [24]float64
		any := false
		for h := 0; h < 24; h++ {
			if gAllCnt[h] >= calibMinN {
				per[h] += gAllSum[h] / float64(gAllCnt[h])
			}
			if n := gCnt[tk][h]; n >= calibMinN {
				m := gSum[tk][h] / float64(n)
				g := 0.0
				if gAllCnt[h] >= calibMinN {
					g = gAllSum[h] / float64(gAllCnt[h])
				}
				per[h] += (m - g) * (float64(n) / float64(n+calibShrinkN))
			}
			if per[h] != 0 {
				any = true
			}
		}
		store.Per[tk] = per
		if any {
			rep.CalibTicked++
		}
	}
	if err := s.saveShapeCalib(store); err != nil {
		return nil, fmt.Errorf("сохранить калибровку shape-прогноза: %v", err)
	}
	s.forecastMu.Lock()
	s.sCalib = store
	s.forecastMu.Unlock()
	rep.SavedCalib = s.shapeCalibPath()
	return rep, nil
}

// shapeEvalDay — один день одного тикера: на точках дня (каждые swEvalPointStep минут
// от swEvalFromMin, при ≥swEvalMinAhead будущих барах) строится as-of прогноз остатка
// дня и сравнивается с фактом; ошибки накапливаются в acc (путь, терминал, направление,
// смещение по часам для калибровки).
func (s *AIStrategy) shapeEvalDay(sp *shapeProfile, ticker string, d dayL, calib *[24]float64, acc *swAcc) {
	step := s.cfg.AnalysisIntervalMin
	if step < 1 {
		step = 1
	}
	endMin := 24 * 60
	// фактические цены дня по бакетам (forward-fill по пропускам — сравнение идёт
	// с последней известной ценой, как её видел бы график)
	actPrice := make([]float64, sp.nb)
	for i, c := range d.closes {
		if c <= 0 {
			continue
		}
		if b := d.mins[i] / sp.step; b >= 0 && b < sp.nb {
			actPrice[b] = c
		}
	}
	lastP := 0.0
	for i := range actPrice {
		if actPrice[i] > 0 {
			lastP = actPrice[i]
		} else {
			actPrice[i] = lastP
		}
	}
	if len(d.mins) == 0 {
		return
	}
	lastAct := d.mins[len(d.mins)-1]
	lastActB := lastAct / sp.step

	for _, m := range d.mins {
		if m < swEvalFromMin || (m/swEvalPointStep)*swEvalPointStep != m {
			continue // точки оценки — кратные получасу, после разгона утра
		}
		if lastAct-m < swEvalMinAhead*step {
			continue
		}
		// бары дня до точки m (as-of: только известное к этому моменту)
		mc := make([]float64, 0, len(d.closes))
		mm := make([]int, 0, len(d.mins))
		for i := range d.closes {
			if d.mins[i] <= m && d.closes[i] > 0 {
				mc = append(mc, d.closes[i])
				mm = append(mm, d.mins[i])
			}
		}
		if len(mc) < 3 {
			continue
		}
		pts := s.shapeForecast(sp, d.date, mc, mm, step, m+step, endMin, ticker, calib)
		if len(pts) == 0 {
			continue
		}
		seed := mc[len(mc)-1]
		if seed <= 0 {
			continue
		}
		acc.forecasts++
		var fcEnd float64
		for _, p := range pts {
			b := p.min / sp.step
			if b < 0 || b >= sp.nb {
				continue
			}
			if p.min > lastAct {
				continue // дальше фактических данных дня не сравниваем
			}
			if actPrice[b] <= 0 || p.close <= 0 {
				continue
			}
			err := math.Log(p.close / actPrice[b])
			base := math.Log(seed / actPrice[b])
			acc.errSq += err * err
			acc.baseSq += base * base
			// покрытие конусом аналогов: факт внутри [lo,hi]?
			if p.lo > 0 && p.hi > p.lo {
				acc.bandN++
				if actPrice[b] >= p.lo && actPrice[b] <= p.hi {
					acc.bandCov++
				}
			}
			pl := math.Log(p.close / seed) // лог-путь прогноза от текущей цены
			hb := &acc.hAmp[swAmpBucket(p.min-m)]
			hb.p2 += pl * pl
			hb.b2 += base * base
			hb.pb += pl * base
			hb.n++
			acc.points++
			// Калибровка смещения по ГОРИЗОНТУ (насколько вперёд точка прогноза), а не
			// по абсолютному часу: ошибка точки включает весь дрейф пути от точки старта,
			// поэтому средняя ошибка точки на горизонте h — это прямая оценка системного
			// смещения «на столько часов вперёд». Разложение по абсолютным часам (прежний
			// вариант) смешивало смещения длинных и коротких горизонтов и на полной силе
			// УХУДШАЛО skill (−0.08…−0.15): короткому прогнозу вычиталось смещение,
			// накопленное длинными.
			h := (p.min - m) / 60
			if h < 0 {
				h = 0
			} else if h > 23 {
				h = 23
			}
			if acc.calSum[ticker] == nil {
				acc.calSum[ticker] = &[24]float64{}
				acc.calCnt[ticker] = &[24]int{}
			}
			acc.calSum[ticker][h] += err
			acc.calCnt[ticker][h]++
			if b == lastActB {
				fcEnd = p.close
			}
		}
		if fcEnd > 0 && lastActB < sp.nb && actPrice[lastActB] > 0 {
			l := math.Log(fcEnd / actPrice[lastActB])
			acc.termSum += l
			acc.termSq += l * l
			if (fcEnd >= seed) == (actPrice[lastActB] >= seed) {
				acc.dirOK++
			}
		}
	}
}

// dayT — день тикера с именем тикера (для группировки по тикерам в WalkForwardShape).
type dayT struct {
	ticker string
	dayL
}

// collectShapeDays — быстрое чтение raw за окно days календарных дней (текущий
// незакрытый день исключается): парсятся только время и закрытие бара (полный разбор
// индикаторов/стратегий decodeLine в разы медленнее, а shape-прогнозу они не нужны).
// Бары агрегируются до шага анализа, как в живом прогнозе.
func collectShapeDays(rawRoot string, step, days int, today time.Time) []dayT {
	if days <= 0 {
		days = 180
	}
	if step < 1 {
		step = 1
	}
	cut := today.AddDate(0, 0, -days)
	var out []dayT
	walk := func(path string) {
		name := filepath.Base(path)
		if !strings.HasSuffix(name, ".txt") {
			return
		}
		rel, err := filepath.Rel(rawRoot, path)
		if err != nil {
			return
		}
		parts := strings.Split(rel, "/")
		if len(parts) < 3 {
			return
		}
		var y, mo, d int
		if _, e := fmt.Sscanf(parts[0], "%d", &y); e != nil {
			return
		}
		if _, e := fmt.Sscanf(parts[1], "%d", &mo); e != nil {
			return
		}
		if _, e := fmt.Sscanf(parts[2], "%d", &d); e != nil {
			return
		}
		fd := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.Local)
		if fd.Before(cut) || sameDay(fd, today) {
			return
		}
		ticker := strings.TrimSuffix(name, ".txt")
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return
		}
		var closes []float64
		var mins []int
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if t, c, ok := decodeLineClose(line); ok {
				t = t.In(mskZone)
				closes = append(closes, c)
				mins = append(mins, t.Hour()*60+t.Minute())
			}
		}
		if len(closes) >= 2 {
			cl, mn := closesMinsToStep(closes, mins, step)
			if len(cl) >= 2 {
				out = append(out, dayT{ticker: ticker, dayL: dayL{date: fd, dow: fd.Weekday(), closes: cl, mins: mn}})
			}
		}
	}
	_ = filepath.WalkDir(rawRoot, func(path string, de os.DirEntry, err error) error {
		if de != nil && !de.IsDir() {
			walk(path)
		}
		return nil
	})
	return out
}

// decodeLineClose — быстрый разбор TSV-строки raw: только время (колонка 0) и закрытие
// (колонка 4). Формат тот же, что у decodeLine, но без индикаторов/стратегий.
func decodeLineClose(line string) (time.Time, float64, bool) {
	tab := strings.IndexByte(line, '\t')
	if tab < 0 {
		return time.Time{}, 0, false
	}
	t, err := time.Parse(time.RFC3339, line[:tab])
	if err != nil {
		return time.Time{}, 0, false
	}
	rest := line[tab+1:]
	for i := 0; i < 3; i++ { // open, high, low
		if j := strings.IndexByte(rest, '\t'); j >= 0 {
			rest = rest[j+1:]
		} else {
			return time.Time{}, 0, false
		}
	}
	if j := strings.IndexByte(rest, '\t'); j >= 0 {
		rest = rest[:j]
	}
	c := atof(rest)
	if c <= 0 {
		return time.Time{}, 0, false
	}
	return t, c, true
}

// closesMinsToStep — агрегация 1-минутных закрытий до баров шага step: закрытие —
// последнее в бакете, минута — начало бакета (то же, что analysisCloses, но для уже
// прочитанных массивов без BarRecord).
func closesMinsToStep(closes []float64, mins []int, step int) ([]float64, []int) {
	byBucket := map[int]float64{}
	var order []int
	for i, c := range closes {
		if c <= 0 {
			continue
		}
		bucket := (mins[i] / step) * step
		if _, ok := byBucket[bucket]; !ok {
			order = append(order, bucket)
		}
		byBucket[bucket] = c
	}
	sort.Ints(order)
	out := make([]float64, 0, len(order))
	outM := make([]int, 0, len(order))
	for _, bucket := range order {
		if c := byBucket[bucket]; c > 0 {
			out = append(out, c)
			outM = append(outM, bucket)
		}
	}
	return out, outM
}

// shapeCalibPath — путь к файлу калибровки смещения shape-прогноза.
func (s *AIStrategy) shapeCalibPath() string {
	dir, err := s.cfg.Dir("models")
	if err != nil {
		return filepath.Join(s.cfg.BaseDir(), "shape_calib.json")
	}
	return filepath.Join(dir, "shape_calib.json")
}

// saveShapeCalib пишет калибровку смещения shape-прогноза в JSON.
func (s *AIStrategy) saveShapeCalib(c *fCalibStore) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.shapeCalibPath(), b, 0o644)
}

// loadShapeCalib читает калибровку смещения shape-прогноза (ошибка при отсутствии файла —
// это нормально для свежего запуска). Вызывается только из Open(), уже держащего s.mu, —
// блокировку внутри не берём (RWMutex не реентерабелен, см. loadCalib).
func (s *AIStrategy) loadShapeCalib() error {
	c := &fCalibStore{}
	b, err := os.ReadFile(s.shapeCalibPath())
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return err
	}
	s.forecastMu.Lock()
	s.sCalib = c
	s.forecastMu.Unlock()
	return nil
}

// calibReadShape возвращает профиль смещения shape-прогноза тикера БЕЗ блокировки —
// вызывается только когда вызывающий уже держит s.mu (RLock), как calibRead.
func (s *AIStrategy) calibReadShape(ticker string) *[24]float64 {
	if s.sCalib == nil {
		return nil
	}
	if p, ok := s.sCalib.Per[ticker]; ok {
		return &p
	}
	return nil
}

// Summary — краткая сводка отчёта для консоли в стиле OpenCode: значения окрашены
// по смыслу (skill/dir — зелёным при сигнале, красным при анти-сигнале), блоки OOS —
// таблицей пакета console. Вне TTY — тот же плоский текст (машинно-читаемый).
func (r *ShapeWalkReport) Summary() string {
	colSkill := func(v float64) string {
		s := fmt.Sprintf("%+.3f", v)
		switch {
		case v > 0:
			return console.Good(s)
		case v < 0:
			return console.Bad(s)
		}
		return console.Mut(s)
	}
	colDir := func(v float64) string {
		s := fmt.Sprintf("%.3f", v)
		if v > 0.5 {
			return console.Good(s)
		}
		if v < 0.5 {
			return console.Bad(s)
		}
		return console.Mut(s)
	}
	var sb strings.Builder
	sb.WriteString(console.Paint(console.Bold+console.Accent, "Walk-forward оценка точности shape-прогноза"))
	sb.WriteString(fmt.Sprintf(": тикеров=%d дней(OOS)=%d (%s..%s)\n", r.Tickers, r.EvalDays, r.FirstDate, r.LastDate))
	sb.WriteString(console.Mut("  Итог по всем отложенным дням (без утечки будущего):\n"))
	sb.WriteString(fmt.Sprintf("    RMSE=%.3f%% | база (флэт от цены)=%.3f%% | skill=%s (>0 — прогноз точнее флэта)\n",
		r.TotalRmsePct, r.TotalBaseRmsePct, colSkill(r.Skill)))
	sb.WriteString(fmt.Sprintf("    направление остатка дня=%s (случай 0.50) | терминальная цена: смещение=%+.3f%% RMSE=%.3f%%\n",
		colDir(r.DirAcc), r.TermBiasPct, r.TermRmsePct))
	if r.BandCov > 0 {
		sb.WriteString(fmt.Sprintf("    покрытие конусом аналогов 10/90%%=%.1f%% (честной полосой считается 70%%)\n", r.BandCov*100))
	}
	sb.WriteString(fmt.Sprintf("    оптимальная амплитуда пути=%.2f → skill=%s (рекомендация для shape_amplitude)\n",
		r.OptAmp, colSkill(r.SkillOpt)))
	if len(r.AmpByH) > 0 {
		sb.WriteString("    амплитуда по горизонту прогноза:\n")
		edges := []string{fmt.Sprintf("≤%dм", swAmpB1), fmt.Sprintf("≤%dм", swAmpB2), fmt.Sprintf("≤%dм", swAmpB3), "дальше"}
		for i, a := range r.AmpByH {
			if i < len(edges) {
				sb.WriteString(fmt.Sprintf("      %s: %.2f\n", edges[i], a))
			}
		}
	}
	sb.WriteString(console.Mut("  Эволюция по блокам (калибровка смещения накапливается):\n"))
	headers := []string{"БЛОК (OOS)", "ДНЕЙ", "ПРОГНОЗОВ", "RMSE", "БАЗА", "SKILL", "DIR", "OPTAMP", "SKILL@OPT", "ДИНАМИКА"}
	right := []bool{false, true, true, true, true, true, true, true, true, false}
	rows := make([][]console.Cell, 0, len(r.Blocks))
	for i, b := range r.Blocks {
		trend, trendCol := "", ""
		if i > 0 {
			switch {
			case b.RmsePct < r.Blocks[i-1].RmsePct:
				trend, trendCol = "↓ лучше", console.Green
			case b.RmsePct > r.Blocks[i-1].RmsePct:
				trend, trendCol = "↑ хуже", console.Red
			default:
				trend = "="
			}
		}
		rows = append(rows, []console.Cell{
			console.Str(b.From + ".." + b.To),
			console.Str(fmt.Sprintf("%d", b.Days)),
			console.Str(fmt.Sprintf("%d", b.Forecasts)),
			console.Str(fmt.Sprintf("%.3f%%", b.RmsePct)),
			console.Str(fmt.Sprintf("%.3f%%", b.BaseRmsePct)),
			{S: fmt.Sprintf("%+.3f", b.Skill), C: skillCode(b.Skill)},
			{S: fmt.Sprintf("%.3f", b.DirAcc), C: dirCode(b.DirAcc)},
			console.Str(fmt.Sprintf("%.2f", b.OptAmp)),
			{S: fmt.Sprintf("%+.3f", b.SkillOpt), C: skillCode(b.SkillOpt)},
			{S: trend, C: trendCol},
		})
	}
	sb.WriteString(console.TableS(headers, right, rows))
	sb.WriteString(fmt.Sprintf("  Калибровка смещения shape-прогноза: тикеров с ненулевым профилем=%d\n", r.CalibTicked))
	sb.WriteString("  " + console.Good("✓") + " Сохранено: калибровка=" + r.SavedCalib + "\n")
	return sb.String()
}

// skillCode — цвет ячейки skill: положительный — зелёный, отрицательный — красный.
func skillCode(v float64) string {
	if v > 0 {
		return console.Green
	}
	if v < 0 {
		return console.Red
	}
	return ""
}

// dirCode — цвет ячейки направления: выше случая — зелёный, ниже — красный.
func dirCode(v float64) string {
	if v > 0.5 {
		return console.Green
	}
	if v < 0.5 {
		return console.Red
	}
	return ""
}
