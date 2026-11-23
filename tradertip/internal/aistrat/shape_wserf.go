package aistrat

import (
	"context"
	"fmt"
	"math"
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
	AmplitudeFit      *AmplitudeFitReport    `json:"amplitude_fit,omitempty"`
	EvaluationShape   ShapeCfg               `json:"evaluation_shape"`
	CalibrationBasis  string                 `json:"calibration_basis,omitempty"`
	TerminalForecasts int                    `json:"terminal_forecasts"`
	HistoryInputID    string                 `json:"history_input_id"`
	HistoryInputs     *HistoricalInputReport `json:"history_inputs,omitempty"`
	HistoryQuality    ShapeHistoryQuality    `json:"history_quality"`
	Tickers           int                    `json:"tickers"`
	EvalDays          int                    `json:"eval_days"`
	Forecasts         int                    `json:"forecasts"` // число as-of прогнозов (точка дня → остаток дня)
	Points            int                    `json:"points"`    // сравнённых прогнозных точек
	FirstDate         string                 `json:"first_date"`
	LastDate          string                 `json:"last_date"`
	Blocks            []SwBlock              `json:"blocks"`
	BlockCount        int                    `json:"block_count"`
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
	// Deprecated numeric profile-grid projection; not an actionable optimum.
	// Use AmplitudeFit for parameter identity, status and posthoc limitations.
	OptAmp      float64   `json:"opt_amp"`
	SkillOpt    float64   `json:"skill_opt"`
	AmpByH      []float64 `json:"amp_by_h,omitempty"` // оптимум по куска́м горизонта (≤1ч/≤2ч/≤4ч/дальше)
	CalibTicked int       `json:"calib_tickers"`
	SavedCalib  string    `json:"saved_calib"`
}

// SwBlock — метрики одного блока времени (между пополнениями калибровки).
type SwBlock struct {
	AmplitudeFit      *AmplitudeFitReport `json:"amplitude_fit,omitempty"`
	TerminalForecasts int                 `json:"terminal_forecasts"`
	From              string              `json:"from"`
	To                string              `json:"to"`
	Days              int                 `json:"days"`
	Forecasts         int                 `json:"forecasts"`
	RmsePct           float64             `json:"rmse_pct"`
	BaseRmsePct       float64             `json:"base_rmse_pct"`
	Skill             float64             `json:"skill"`
	DirAcc            float64             `json:"dir_acc"`
	TermBiasPct       float64             `json:"term_bias_pct"`
	TermRmsePct       float64             `json:"term_rmse_pct"`
	BandCov           float64             `json:"band_cov"`
	// Deprecated profile-only grid projection. AmplitudeFit is authoritative.
	OptAmp   float64 `json:"opt_amp"`
	SkillOpt float64 `json:"skill_opt"`
	// AmpByH — оптимальная амплитуда по куска́м горизонта (≤1ч, ≤2ч, ≤4ч, дальше):
	// где профильный ход работает, а где только мешает.
	AmpByH []float64 `json:"amp_by_h,omitempty"`
}

// swAcc keeps actual forecast metrics, raw calibration targets and separate
// exact coordinate-grid losses. Candidate fits reuse the evaluated targets and
// are explicitly posthoc, never independent validation.
type swAcc struct {
	calibrationTrace *shapeCalibrationTrace
	errSq, baseSq    float64
	termSum, termSq  float64
	dirOK            float64
	days             int
	forecasts        int
	terminalN        int
	points           int
	bandN, bandCov   float64 // покрытие конусом: факт внутри [lo,hi] / точек с конусом
	hAmp             [swAmpBuckets]swH
	calSum           map[string]*[24]float64
	calCnt           map[string]*[24]int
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

// WalkForwardShape — walk-forward оценка точности shape-прогноза по истории raw и
// накопление его калибровки смещения. evalDays — сколько календарных дней истории
// оценивать; blockDays — размер блока накопления калибровки. Шум (OU-рельеф) отключается
// (VolScale=0): измеряется точность ОЖИДАЕМОГО пути, а не стохастической текстуры.
func (s *AIStrategy) WalkForwardShape(rawDir string, evalDays, blockDays int) (*ShapeWalkReport, error) {
	return s.WalkForwardShapeContext(context.Background(), rawDir, evalDays, blockDays)
}

// Deterministic research computation over an explicit source root and clock.
// No checkpoint writes, broker access or publication occur in this method.
func (s *AIStrategy) shapeCalibrationCandidate(rawDir string, evalDays, blockDays int, asOf time.Time) (*ShapeWalkReport, *fCalibStore, error) {
	return s.shapeCalibrationCandidateContext(context.Background(), rawDir, evalDays, blockDays, asOf)
}

func (s *AIStrategy) shapeCalibrationCandidateContext(ctx context.Context, rawDir string, evalDays, blockDays int, asOf time.Time) (*ShapeWalkReport, *fCalibStore, error) {
	if err := workCheck(ctx); err != nil {
		return nil, nil, err
	}

	if evalDays <= 0 {
		evalDays = 120
	}
	if blockDays <= 0 {
		blockDays = 14
	}
	if evalDays > 1000000 || blockDays > 1000000 {
		return nil, nil, fmt.Errorf("shape calibration calendar budget exceeded")
	}
	step := s.cfg.AnalysisIntervalMin
	today := forecastDate(asOf)
	profileDays := shapeProfileDays(s.cfg.Shape.Days)
	profileCal, err := shapeHistoryWindow(profileDays)
	if err != nil || evalDays > int(^uint(0)>>1)-profileCal {
		return nil, nil, fmt.Errorf("invalid shape evaluation window")
	}
	input, err := readShapeDaysContext(ctx, rawDir, step, evalDays+profileCal, today)
	if err != nil {
		return nil, nil, err
	}
	allDays := input.days
	if len(allDays) == 0 {
		return nil, nil, fmt.Errorf("нет пригодных дней для walk-forward shape-оценки")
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
	evalFrom := today.AddDate(0, 0, -evalDays)
	for _, dt := range dateSet {
		if !dt.Before(evalFrom) && dt.Before(today) {
			evalList = append(evalList, dt)
		}
	}
	sort.Slice(evalList, func(a, b int) bool { return evalList[a].Before(evalList[b]) })
	if len(evalList) == 0 {
		return nil, nil, fmt.Errorf("нет пригодных дней в заявленном календарном периоде оценки")
	}

	tickerOrder := make([]string, 0, len(byTicker))
	for ticker := range byTicker {
		tickerOrder = append(tickerOrder, ticker)
	}
	sort.Strings(tickerOrder)

	// Evaluate the actual configured amplitudes and horizon overrides. The
	// coordinate fits below vary only their own parameter, not fixed terms.
	evalCfg := s.cfg.Clone()
	evalCfg.Shape.VolScale = 0
	evalS := &AIStrategy{cfg: evalCfg, log: s.log}
	trace, err := newShapeCalibrationTrace(input, s.cfg.Shape, evalCfg.Shape, evalDays, blockDays, evalDays+profileCal)
	if err != nil {
		return nil, nil, err
	}

	logf := func(f string, a ...interface{}) {
		if s.log != nil {
			s.log(fmt.Sprintf(f, a...))
		}
	}
	logf("[shape-eval] история: дней=%d тикеров=%d (%s..%s), профиль=%d торг.дней, аналоги k=%d w=%.2f",
		len(allDays), len(byTicker), evalList[0].Format("2006-01-02"), evalList[len(evalList)-1].Format("2006-01-02"),
		profileDays, s.cfg.Shape.AnalogK, s.cfg.Shape.AnalogWeight)

	rep := &ShapeWalkReport{EvaluationShape: evalCfg.Shape,
		HistoryInputID: input.quality.InputID, HistoryInputs: &input.report, HistoryQuality: input.quality,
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
		for _, tk := range tickerOrder {
			sm := acc.calSum[tk]
			if sm == nil {
				continue
			}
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
	var totForecasts, totPoints, totTerminal int

	acc := newSwAcc()
	acc.calibrationTrace = trace
	blockStart := evalList[0]
	closeBlock := func(endDay time.Time) {
		if acc.points > 0 {
			skill := 0.0
			if acc.baseSq > 0 {
				skill = 1 - math.Sqrt(acc.errSq)/math.Sqrt(acc.baseSq)
			}
			dirAcc := 0.0
			if acc.terminalN > 0 {
				dirAcc = acc.dirOK / float64(acc.terminalN)
			}
			termBias, termRmse := 0.0, 0.0
			if acc.terminalN > 0 {
				termBias = acc.termSum / float64(acc.terminalN)
				termRmse = math.Sqrt(acc.termSq / float64(acc.terminalN))
			}
			optAmp, skillOpt := ampOptOf(acc.hAmp[:])

			rep.Blocks = append(rep.Blocks, SwBlock{AmplitudeFit: amplitudeFitOf(acc.hAmp[:]),
				From:      blockStart.Format("2006-01-02"),
				To:        endDay.Format("2006-01-02"),
				Days:      acc.days,
				Forecasts: acc.forecasts, TerminalForecasts: acc.terminalN,
				RmsePct:     rmsePct(acc.errSq, acc.points),
				BaseRmsePct: rmsePct(acc.baseSq, acc.points),
				Skill:       skill,
				DirAcc:      dirAcc,
				TermBiasPct: termBias * 100,
				TermRmsePct: termRmse * 100,
				OptAmp:      optAmp,
				SkillOpt:    skillOpt,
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
				totH[i].merge(hb)
			}
			totForecasts += acc.forecasts
			totTerminal += acc.terminalN
			totPoints += acc.points
			mergeAcc(acc)
			trace.block(blockStart, endDay, acc.calSum, acc.calCnt)
		}
		acc = newSwAcc()
		acc.calibrationTrace = trace
		blockStart = endDay.AddDate(0, 0, 1)
	}

	// Указатель текущего дня в списке дней каждого тикера (списки отсортированы).
	dayPos := make(map[string]int, len(byTicker))
	for _, day := range evalList {
		if err := workCheck(ctx); err != nil {
			return nil, nil, err
		}
		if !day.Before(blockStart.AddDate(0, 0, blockDays)) {
			// A weekend, suspension or missing source date must not stretch
			// the declared calibration block beyond its calendar budget.
			closeBlock(blockStart.AddDate(0, 0, blockDays-1))
			blockStart = day
		}
		acc.days++
		for _, ticker := range tickerOrder {
			if err := workCheck(ctx); err != nil {
				return nil, nil, err
			}
			ds := byTicker[ticker]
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
			cut := day.AddDate(0, 0, -profileCal)
			var win []dayL
			for _, d := range ds[:i] {
				if !d.date.Before(cut) {
					win = append(win, d)
				}
			}
			if len(win) > profileDays {
				win = win[len(win)-profileDays:]
			}
			if len(win) < s.cfg.Shape.MinDays {
				continue
			}
			sp := buildShapeProfileContext(ctx, ticker, win, step, s.cfg.Shape.Smooth, s.cfg.Shape.WeekMinDays,
				s.cfg.Shape.RecencyHalflife, s.cfg.Shape.OutlierMult)
			if err := workCheck(ctx); err != nil {
				return nil, nil, err
			}
			if sp == nil || sp.nDays < s.cfg.Shape.MinDays {
				continue
			}
			// Многогоризонтная модель пути по вектору признаков (pathvec.go) обучается
			// на том же окне СТРОГО ДО дня оценки — as-of без утечки, зеркало refreshShapes.
			if s.cfg.Shape.PathEnabled {
				sp.pv = trainPathModelContext(ctx, sp, s.cfg.Shape)
				if err := workCheck(ctx); err != nil {
					return nil, nil, err
				}
			}
			// оценка строго БЕЗ шума (evalS — копия конфига с VolScale=0):
			// измеряется точность ожидаемого пути
			if err := trace.begin(ticker, ds[i], win, sp); err != nil {
				return nil, nil, err
			}
			if err := evalS.shapeEvalDayContext(ctx, sp, ticker, ds[i], calibFor(ticker), acc); err != nil {
				return nil, nil, err
			}
			if err := trace.end(); err != nil {
				return nil, nil, err
			}
		}
	}
	closeBlock(evalList[len(evalList)-1])

	rep.BlockCount = len(rep.Blocks)
	rep.Forecasts = totForecasts
	rep.TerminalForecasts = totTerminal
	rep.Points = totPoints
	if totForecasts == 0 || totPoints == 0 {
		return nil, nil, fmt.Errorf("нет фактически оценённых прогнозов: калибровка не изменена")
	}
	if totPoints > 0 {
		rep.TotalRmsePct = rmsePct(totErrSq, totPoints)
		rep.TotalBaseRmsePct = rmsePct(totBaseSq, totPoints)
		if rep.TotalBaseRmsePct > 0 {
			rep.Skill = 1 - rep.TotalRmsePct/rep.TotalBaseRmsePct
		}
	}
	if totTerminal > 0 {
		rep.TermBiasPct = totTerm / float64(totTerminal) * 100
		rep.TermRmsePct = math.Sqrt(totTermSq/float64(totTerminal)) * 100
		rep.DirAcc = totDir / float64(totTerminal)
	}
	if totBandN > 0 {
		rep.BandCov = totBandCov / totBandN
	}
	rep.OptAmp, rep.SkillOpt = ampOptOf(totH[:])
	rep.AmplitudeFit = amplitudeFitOf(totH[:])
	// No horizon-specific recommendation is inferred from posthoc global fits.

	// Финальная калибровка смещения shape-прогноза (вся накопленная история ошибок):
	// та же двухуровневая формула, что в calibFor — глобальный час полной силой плюс
	// отклонение тикера с усадкой; значения сохраняются уже сжатыми, живой путь
	// применяет их как есть (calibReadShape).
	store := &fCalibStore{Basis: calibrationBasisShape, Step: step, Per: map[string][24]float64{}}
	for _, tk := range tickerOrder {
		if gSum[tk] == nil {
			continue
		}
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
	if err := trace.finish(store); err != nil {
		return nil, nil, err
	}
	rep.CalibrationBasis = store.Basis
	if err := workCheck(ctx); err != nil {
		return nil, nil, err
	}
	return rep, store, nil
}

// shapeEvalDay — один день одного тикера: на точках дня (каждые swEvalPointStep минут
// от swEvalFromMin, при ≥swEvalMinAhead будущих барах) строится as-of прогноз остатка
// дня и сравнивается с фактом; ошибки накапливаются в acc (путь, терминал, направление,
// смещение по часам для калибровки).
func (s *AIStrategy) shapeEvalDay(sp *shapeProfile, ticker string, d dayL, calib *[24]float64, acc *swAcc) {
	_ = s.shapeEvalDayContext(context.Background(), sp, ticker, d, calib, acc)
}

func (s *AIStrategy) shapeEvalDayContext(ctx context.Context, sp *shapeProfile, ticker string, d dayL, calib *[24]float64, acc *swAcc) error {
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
	if len(d.mins) == 0 {
		return workCheck(ctx)
	}
	lastAct := d.mins[len(d.mins)-1]
	lastActB := lastAct / sp.step

	for _, m := range d.mins {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		knownMinute := m + step
		if knownMinute < swEvalFromMin || knownMinute%swEvalPointStep != 0 {
			continue // точки оценки — кратные получасу, после разгона утра
		}
		if lastAct-m < swEvalMinAhead*step {
			continue
		}
		// бары дня до точки m (as-of: только известное к этому моменту)
		mc := make([]float64, 0, len(d.closes))
		mm := make([]int, 0, len(d.mins))
		for i := range d.closes {
			if d.mins[i]+step <= knownMinute && d.closes[i] > 0 {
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
		// Learn replacement bias from the uncalibrated path. Metrics below still
		// measure the actually calibrated prediction. Adding the old bias back to
		// an error cannot undo clipping/rounding, so evaluate the raw path itself.
		rawPath := pts
		if shapeCorrectionActive(calib, s.cfg.Shape.BiasStrength) {
			rawPath = s.shapeForecast(sp, d.date, mc, mm, step, m+step, endMin, ticker, nil)
		}
		if err := workSpend(ctx, "", 0, len(pts)+len(rawPath)); err != nil {
			return err
		}
		acc.learnShapeCalibration(ticker, d.date, m, step, sp.step, sp.nb, lastAct, actPrice, rawPath)
		acc.forecasts++
		var fcEnd float64
		for _, p := range pts {
			if _, ok := forecastTargetTime(d.date, p.min, step); !ok {
				continue
			}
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
			acc.hAmp[swAmpBucket(p.min-m)].add(p, seed, actPrice[b])
			acc.points++
			if b == lastActB {
				fcEnd = p.close
			}
		}
		if fcEnd > 0 && lastActB < sp.nb && actPrice[lastActB] > 0 {
			acc.terminalN++
			l := math.Log(fcEnd / actPrice[lastActB])
			acc.termSum += l
			acc.termSq += l * l
			if (fcEnd >= seed) == (actPrice[lastActB] >= seed) {
				acc.dirOK++
			}
		}
	}
	return workCheck(ctx)
}

// dayT — день тикера с именем тикера (для группировки по тикерам в WalkForwardShape).
type dayT struct {
	ticker string
	dayL
}

// Compatibility query; active refresh/evaluation call readShapeDays directly
// and handle its error and exclusion report. Invalid input returns no partial day.
func collectShapeDays(rawRoot string, step, days int, today time.Time) []dayT {
	input, err := readShapeDays(rawRoot, step, days, today)
	if err != nil {
		return nil
	}
	return input.days
}

// The close helper validates the full price row; NaN/invalid OHLC cannot become
// an apparently successful close observation.
func decodeLineClose(line string) (time.Time, float64, bool) {
	parts := strings.SplitN(line, "\t", 2)
	if len(parts) != 2 {
		return time.Time{}, 0, false
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, 0, false
	}
	record, err := trainingRaw("CHECK", line, forecastDate(at))
	if err != nil {
		return time.Time{}, 0, false
	}
	return record.Bar.Time, record.Bar.Close, true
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

// saveShapeCalib uses the same atomic set as both network parameter families.
func (s *AIStrategy) saveShapeCalib(c *fCalibStore) error {
	update, err := s.beginForecastUpdate()
	if err != nil {
		return err
	}
	defer update.close()
	_, err = update.commit(update.base.network, update.base.networkCalibration, c)
	return err
}

// loadShapeCalib читает калибровку смещения shape-прогноза (ошибка при отсутствии файла —
// это нормально для свежего запуска). Вызывается только из Open(), уже держащего s.mu, —
// блокировку внутри не берём (RWMutex не реентерабелен, см. loadCalib).
func (s *AIStrategy) loadShapeCalib() error {
	return s.loadForecastSnapshot()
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
	if r.HistoryInputID != "" {
		q := r.HistoryQuality
		sb.WriteString(fmt.Sprintf("  Входная история: %s; файлов=%d, принято тикер-дней=%d, исключено неполных=%d с разрывами=%d коротких=%d\n", r.HistoryInputID, q.SelectedFiles, q.AcceptedTickerDays, q.ExcludedIncomplete, q.ExcludedGaps, q.ExcludedShort))
	}
	sb.WriteString(console.Mut("  Итог по всем отложенным дням (без утечки будущего):\n"))
	sb.WriteString(fmt.Sprintf("    RMSE=%.3f%% | база (флэт от цены)=%.3f%% | skill=%s (>0 — прогноз точнее флэта)\n",
		r.TotalRmsePct, r.TotalBaseRmsePct, colSkill(r.Skill)))
	if r.TerminalForecasts > 0 {
		sb.WriteString(fmt.Sprintf("    направление остатка дня=%s (случай 0.50) | терминальная цена: смещение=%+.3f%% RMSE=%.3f%%\n",
			colDir(r.DirAcc), r.TermBiasPct, r.TermRmsePct))
		sb.WriteString(fmt.Sprintf("    терминальных сравнений=%d\n", r.TerminalForecasts))
	} else {
		sb.WriteString("    терминальная оценка: нет наблюдённых конечных целей\n")
	}
	if r.BandCov > 0 {
		sb.WriteString(fmt.Sprintf("    покрытие конусом аналогов 10/90%%=%.1f%% (честной полосой считается 70%%)\n", r.BandCov*100))
	}
	if r.AmplitudeFit == nil {
		sb.WriteString("    Старый отчёт амплитуды: действие параметров не проверено.\n")
	} else {
		sb.WriteString(fmt.Sprintf("    POSTHOC: %d проверок амплитуды на уже оценённых целях; независимого подтверждения нет.\n", r.AmplitudeFit.Trials))
		for _, fit := range []AmplitudeCoordinateFit{r.AmplitudeFit.Profile, r.AmplitudeFit.Path} {
			if fit.Candidate != nil {
				sb.WriteString(fmt.Sprintf("      %s: исследовательский кандидат %.2f; требуется отдельная проверка.\n", fit.Parameter, *fit.Candidate))
			} else {
				sb.WriteString(fmt.Sprintf("      %s: %s; кандидата для применения нет.\n", fit.Parameter, fit.Status))
			}
		}
	}

	sb.WriteString(console.Mut("  Эволюция по блокам (калибровка смещения накапливается):\n"))
	headers := []string{"БЛОК (OOS)", "ДНЕЙ", "ПРОГНОЗОВ", "RMSE", "БАЗА", "SKILL", "DIR", "GRIDAMP", "SKILL@GRID", "ДИНАМИКА"}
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
		ampText := "—"
		if b.AmplitudeFit != nil && b.AmplitudeFit.Profile.Candidate != nil {
			ampText = fmt.Sprintf("%.2f", *b.AmplitudeFit.Profile.Candidate)
		}
		rows = append(rows, []console.Cell{
			console.Str(b.From + ".." + b.To),
			console.Str(fmt.Sprintf("%d", b.Days)),
			console.Str(fmt.Sprintf("%d", b.Forecasts)),
			console.Str(fmt.Sprintf("%.3f%%", b.RmsePct)),
			console.Str(fmt.Sprintf("%.3f%%", b.BaseRmsePct)),
			{S: fmt.Sprintf("%+.3f", b.Skill), C: skillCode(b.Skill)},
			{S: fmt.Sprintf("%.3f", b.DirAcc), C: dirCode(b.DirAcc)},
			console.Str(ampText),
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

func shapeCorrectionActive(calib *[24]float64, strength float64) bool {
	if calib == nil || strength == 0 {
		return false
	}
	for _, value := range calib {
		if value != 0 {
			return true
		}
	}
	return false
}

// The target is log(raw prediction / observed price), grouped by elapsed
// horizon. Prior corrections never enter these replacement-bias observations.
func (acc *swAcc) learnShapeCalibration(ticker string, day time.Time, anchor, step, bucketStep, buckets, lastObserved int, actual []float64, raw []fBar) {
	for _, p := range raw {
		if _, ok := forecastTargetTime(day, p.min, step); !ok {
			continue
		}
		b := p.min / bucketStep
		if p.min > lastObserved || b < 0 || b >= buckets || b >= len(actual) || actual[b] <= 0 || p.close <= 0 {
			continue
		}
		h := (p.min - anchor) / 60
		if h < 0 {
			h = 0
		} else if h > 23 {
			h = 23
		}
		if acc.calSum[ticker] == nil {
			acc.calSum[ticker] = &[24]float64{}
			acc.calCnt[ticker] = &[24]int{}
		}
		value := math.Log(p.close / actual[b])
		acc.calSum[ticker][h] += value
		if acc.calibrationTrace != nil {
			acc.calibrationTrace.observe(anchor, p.min, p.close, actual[b], value)
		}
		acc.calCnt[ticker][h]++
	}
}
