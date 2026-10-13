package aistrat

import (
	"math"
	"math/rand"
	"sort"
	"time"
)

// pathvec.go — многогоризонтный путь прогноза ПО ВЕКТОРУ ПРИЗНАКОВ (подход
// питоновского ансамбля ИИ2, models.py::PathQuantiles + main.py::build_path_from_nodes).
//
// Прежний жёлтый прогноз строился профилем «типичного» дня и аналоговыми днями kNN
// (см. shape.go): линия наследовала СРЕДНИЙ рисунок истории, а не прогноз конкретного
// дня, и по жалобам «не отражает реальность» (02.10.2026) был увеличен лишь масштаб.
// Здесь применён тот же подход, что у ИИ2: в текущей точке дня собирается ВЕКТОР
// признаков состояния (featVecAt — возвраты/воля/наклоны EMA/RSI/положение в дне,
// дополненный циклическим временем суток), и по каждому горизонту {6,12,24,48,96}
// анализ-баров (30м…8ч на 5м шаге) обучается СВОЯ медианная модель будущей
// лог-доходности (ridge-регрессия по стандартизованному вектору — честная
// линейная альтернатива HistGBM без внешних зависимостей; данных в окне профиля
// 45 дней ≈ 2-10k строк — бустинг переобучается, ridge со штрафом устойчив).
//
// Путь = кусочно-линейная кривая через РЕАЛЬНЫЕ предсказания узлов (как у розовой
// линии ИИ2) + мост Брауна между узлами (AR(1)-шум в масштабе реализованной
// волатильности, нулевой В УЗЛАХ — путь точно проходит через предсказания) +
// калиброванный дрейф смещения (shape_calib). Конус неопределённости lo/hi —
// квантили 10/90% OOS-остатков модели каждого горизонта (calibrate_bands).
// Мало истории/нет вектора — прогноз откатывается на профиль «типичного» дня.

// defaultPathHorizons — горизонты узлов пути в бакетах анализа (5м): 30м, 1ч, 2ч, 4ч,
// 8ч, 12ч (зеркало PATH_HORIZONS у ИИ2: {2,6,12,24,36} на M15; 144 добавлен, чтобы
// узлы покрывали весь день с утреннего якоря — иначе хвост дня держит «полку»).
var defaultPathHorizons = []int{6, 12, 24, 48, 96, 144}

const (
	// pathMinDays — минимум торговых дней в окне, иначе модель не обучается (фолбэк).
	pathMinDays = 8
	// pathMinRows — минимум train-строк на горизонт, иначе горизонт пропускается.
	pathMinRows = 150
	// pathMaxRowsDefault — потолок строк обучения на горизонт (прореживание по stride,
	// зеркало max_rows у PathQuantiles).
	pathMaxRowsDefault = 6000
	// pathValRowsMin — минимум OOS-строк для конуса; меньше — остатки train-хвоста.
	pathValRowsMin = 30
	// pathNodeClamp — защитный кламп предсказания узла (±10% за день — не прогноз, а сбой).
	pathNodeClamp = 0.1
	// pathFeatClamp — кламп стандартизованного признака при прогнозе (устойчивость к хвостам).
	pathFeatClamp = 8.0
	// pathBridgeAR/pathBridgeInnov — мост Брауна: AR(1) с коэффициентом 0.55 и инновацией
	// sqrt(1−0.55²)≈0.832 (стационарная дисперсия ≈ 1, как у моста в build_path_from_nodes).
	pathBridgeAR    = 0.55
	pathBridgeInnov = 0.832
	// pathNFeat — длина вектора признаков: featVecAt (13) + междневной контекст
	// crossDayCtx (5: гэп/ход вчера/позиция вчера/недельный дрейф/режим воли —
	// «ситуация день и неделю назад») + sin/cos времени суток.
	pathNFeat = 20
)

// pathNode — узел пути: бакет и минута дня, предсказанная лог-доходность от якоря
// (med) и конус неопределённости (lo/hi, квантили OOS-остатков).
type pathNode struct {
	b, min      int
	med, lo, hi float64
}

// pathModel — многогоризонтная медианная модель пути: по каждому горизонту своя
// ridge-регрессия лог-доходности от стандартизованного вектора признаков + конус
// OOS-остатков. Обучается один раз на окне профиля (refreshShapes / walk-forward
// оценка), прогноз — один скаляр на узел.
type pathModel struct {
	horizons []int              // горизонты в бакетах анализа (по возрастанию)
	mu, sd   []float64          // стандартизация признаков (по train-строкам)
	meanY    map[int]float64    // горизонт → средняя лог-доходность train (свободный член)
	w        map[int][]float64  // горизонт → веса ridge (по стандартизованным признакам)
	band     map[int][2]float64 // горизонт → квантили OOS-остатков (q10, q90)
	rows     int                // строк обучения (после прореживания)
}

// pathFeatVec — вектор признаков для модели пути: featVecAt (возвраты/воля/EMA/RSI/
// положение в дне/время) + междневной контекст ctx (crossDayCtx — «день/неделю
// назад») + циклическое время суток (sin/cos от минуты дня). Линейной модели нужны
// именно sin/cos: границы сессии (10:00/18:50) — резкие смены режима, которые
// монотонный признак b/nb передаёт плохо. До прогрева (b < stateWarmup) — nil.
func pathFeatVec(lp []float64, b, nb, step int, ctx []float64) []float64 {
	fv := featVecCtx(lp, b, nb, ctx)
	if fv == nil {
		return nil
	}
	ang := 2 * math.Pi * float64(b*step) / 1440
	return append(fv, math.Sin(ang), math.Cos(ang))
}

// trainPathModel обучает многогоризонтную модель пути по дням окна профиля sp.days.
// Хронологическая честность: конус калибруется по OOS-остаткам ПОСЛЕДНИХ valFrac дней
// (модель учится на первых 85%), внутри refreshShapes/оценки окно и так не содержит
// прогнозируемого дня. rows/horizons без данных пропускаются; ни одного горизонта — nil.
func trainPathModel(sp *shapeProfile, sh ShapeCfg) *pathModel {
	if sp == nil || len(sp.days) < pathMinDays {
		return nil
	}
	horizons := normalizeHorizons(sh.PathHorizons)
	lambda := sh.PathLambda
	if lambda <= 0 {
		lambda = 0.05 // штраф в нормировке ковариации (XᵀX/n + λI): лёгкая регуляризация
	}
	valFrac := sh.PathValFrac
	if valFrac <= 0 || valFrac >= 0.5 {
		valFrac = 0.15
	}
	maxRows := sh.PathMaxRows
	if maxRows <= 0 {
		maxRows = pathMaxRowsDefault
	}
	nDays := len(sp.days)
	nVal := int(valFrac * float64(nDays))
	if nVal < 1 {
		nVal = 1
	}
	if nDays-nVal < pathMinDays-1 { // train не должен выродиться
		nVal = nDays - (pathMinDays - 1)
		if nVal < 1 {
			nVal = 1
		}
	}

	// Сбор строк: по всем дням окна, бакеты реальных баров с прогревом признаков.
	// y[h] = лог-доходность через h бакетов В ПРЕДЕЛАХ ДНЯ (b+h ≤ последнего реального
	// бара; за закрытием путь фиктивно флэтовый — такие строки в обучение не идут).
	var xs [][]float64
	ys := make([][]float64, len(horizons))
	var dayIdx []int
	for di := range sp.days {
		d := &sp.days[di]
		if len(d.closes) < stateWarmup/2 {
			continue
		}
		feats := sp.dayFeatVecs(d)
		lp := sp.dayLogPath(d)
		firstB := d.mins[0] / sp.step
		lastB := d.mins[len(d.mins)-1] / sp.step
		if lastB >= sp.nb {
			lastB = sp.nb - 1
		}
		for b := firstB; b <= lastB; b++ {
			fv := feats[b]
			if fv == nil { // до прогрева признаков вектора нет
				continue
			}
			x := make([]float64, pathNFeat)
			copy(x, fv)
			ang := 2 * math.Pi * float64(b*sp.step) / 1440
			x[len(fv)] = math.Sin(ang)
			x[len(fv)+1] = math.Cos(ang)
			xs = append(xs, x)
			dayIdx = append(dayIdx, di)
			for hi, h := range horizons {
				if ys[hi] == nil {
					ys[hi] = make([]float64, 0, len(xs))
				}
				if b+h <= lastB {
					ys[hi] = append(ys[hi], lp[b+h]-lp[b])
				} else {
					ys[hi] = append(ys[hi], math.NaN())
				}
			}
		}
	}
	if len(xs) < pathMinRows {
		return nil
	}
	// Прореживание длинной истории (stride по хронологии — как max_rows у ИИ2).
	if len(xs) > maxRows {
		stride := int(math.Ceil(float64(len(xs)) / float64(maxRows)))
		var xs2 [][]float64
		var ys2 [][]float64 = make([][]float64, len(horizons))
		var day2 []int
		for i := 0; i < len(xs); i += stride {
			xs2 = append(xs2, xs[i])
			day2 = append(day2, dayIdx[i])
			for hi := range horizons {
				ys2[hi] = append(ys2[hi], ys[hi][i])
			}
		}
		xs, ys, dayIdx = xs2, ys2, day2
	}

	// Стандартизация признаков по train-части (val — хвост дней).
	split := len(xs) // индекс первой val-строки (строки идут по дням по возрастанию)
	for i, di := range dayIdx {
		if di >= nDays-nVal {
			split = i
			break
		}
	}
	nFeat := len(xs[0])
	mu := make([]float64, nFeat)
	sd := make([]float64, nFeat)
	for i := 0; i < split; i++ {
		for j, v := range xs[i] {
			mu[j] += v
		}
	}
	if split > 0 {
		for j := range mu {
			mu[j] /= float64(split)
		}
	}
	for i := 0; i < split; i++ {
		for j, v := range xs[i] {
			d := v - mu[j]
			sd[j] += d * d
		}
	}
	for j := range sd {
		sd[j] = math.Sqrt(sd[j] / float64(max(split, 1)))
		if sd[j] < 1e-9 {
			sd[j] = 1 // константный признак — после стандартизации даст 0
		}
	}
	std := func(x []float64) []float64 {
		z := make([]float64, len(x))
		for j, v := range x {
			d := (v - mu[j]) / sd[j]
			if d > pathFeatClamp {
				d = pathFeatClamp
			} else if d < -pathFeatClamp {
				d = -pathFeatClamp
			}
			z[j] = d
		}
		return z
	}

	pm := &pathModel{horizons: horizons, mu: mu, sd: sd,
		meanY: map[int]float64{}, w: map[int][]float64{}, band: map[int][2]float64{}}
	for hi, h := range horizons {
		// train-строки горизонта: конечная цель, день из train-части
		var XtX = make([][]float64, nFeat)
		for j := range XtX {
			XtX[j] = make([]float64, nFeat)
		}
		var Xty = make([]float64, nFeat)
		meanY, nTr := 0.0, 0
		var trainIdx []int
		for i := 0; i < split; i++ {
			if y := ys[hi][i]; !math.IsNaN(y) {
				meanY += y
				nTr++
				trainIdx = append(trainIdx, i)
			}
		}
		if nTr < pathMinRows {
			continue
		}
		meanY /= float64(nTr)
		for _, i := range trainIdx {
			z := std(xs[i])
			r := ys[hi][i] - meanY
			for j := 0; j < nFeat; j++ {
				for k := j; k < nFeat; k++ {
					XtX[j][k] += z[j] * z[k]
				}
				Xty[j] += z[j] * r
			}
		}
		for j := 0; j < nFeat; j++ {
			for k := j; k < nFeat; k++ {
				XtX[j][k] /= float64(nTr)
			}
			XtX[j][j] += lambda // (XᵀX/n + λI)w = Xᵀy/n — штраф НЕ масштабируется числом строк
			for k := 0; k < j; k++ {
				XtX[j][k] = XtX[k][j]
			}
			Xty[j] /= float64(nTr)
		}
		w := solveSPD(XtX, Xty)
		if w == nil {
			continue
		}
		// Конус по OOS-остаткам валидационного хвоста (честная ширина полосы);
		// хвост короток — остатки последних 30% train (занижение лучше отсутствия).
		var res []float64
		nVa := 0
		for i := split; i < len(xs); i++ {
			if y := ys[hi][i]; !math.IsNaN(y) {
				res = append(res, y-(meanY+dotF(w, std(xs[i]))))
				nVa++
			}
		}
		if nVa < pathValRowsMin {
			res = res[:0]
			lo := trainIdx[len(trainIdx)*7/10:] // последние 30% train-строк
			for _, i := range lo {
				res = append(res, ys[hi][i]-(meanY+dotF(w, std(xs[i]))))
			}
		}
		q10, q90 := 0.0, 0.0
		if len(res) >= 10 {
			s := append([]float64(nil), res...)
			sort.Float64s(s)
			q10, q90 = quantileF(s, 0.10), quantileF(s, 0.90)
		}
		pm.meanY[h] = meanY
		pm.w[h] = w
		pm.band[h] = [2]float64{q10, q90}
	}
	if len(pm.w) == 0 {
		return nil
	}
	pm.rows = len(xs)
	return pm
}

// normalizeHorizons — горизонты узлов: без пустых/нулевых и дублей, по возрастанию.
func normalizeHorizons(in []int) []int {
	src := in
	if len(src) == 0 {
		src = defaultPathHorizons
	}
	seen := map[int]bool{}
	out := make([]int, 0, len(src))
	for _, h := range src {
		if h <= 0 || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	sort.Ints(out)
	return out
}

// predictNodes — узлы пути на текущем векторе: якорь (0,0,0) + предсказания горизонтов.
// Конус: med + clamp(q10,−∞,0] / med + clamp(q90,[0,+∞) — lo ≤ med ≤ hi, как у ИИ2.
func (pm *pathModel) predictNodes(tv []float64) []pathNodePred {
	if len(tv) != len(pm.mu) {
		return nil
	}
	z := make([]float64, len(tv))
	for j, v := range tv {
		d := (v - pm.mu[j]) / pm.sd[j]
		if d > pathFeatClamp {
			d = pathFeatClamp
		} else if d < -pathFeatClamp {
			d = -pathFeatClamp
		}
		z[j] = d
	}
	out := make([]pathNodePred, 0, len(pm.horizons))
	for _, h := range pm.horizons {
		w, ok := pm.w[h]
		if !ok {
			continue
		}
		med := pm.meanY[h] + dotF(w, z)
		med = clampF(med, -pathNodeClamp, pathNodeClamp)
		e10, e90 := pm.band[h][0], pm.band[h][1]
		if e10 > 0 {
			e10 = 0
		}
		if e90 < 0 {
			e90 = 0
		}
		lo := clampF(med+e10, -pathNodeClamp, pathNodeClamp)
		hi := clampF(med+e90, -pathNodeClamp, pathNodeClamp)
		out = append(out, pathNodePred{h: h, med: med, lo: lo, hi: hi})
	}
	return out
}

// pathNodePred — предсказание одного горизонта (до привязки к времени дня).
type pathNodePred struct {
	h           int
	med, lo, hi float64
}

// pathVecForecast — жёлтый прогноз по многогоризонтной модели пути: узлы из
// предсказаний по вектору признаков, кусочно-линейная интерполяция между ними,
// мост Брауна (AR(1) по абсолютным минутам дня — текстура стабильна при движении
// ползунка «at», в узлах нулевая), калиброванный дрейф смещения, конус lo/hi.
// nil — модель недоступна (вызывающий откатывается на профиль «типичного» дня).
func (s *AIStrategy) pathVecForecast(sp *shapeProfile, day time.Time, todayCloses []float64, todayMins []int, stepMin, startMin, endMin int, ticker string, calib *[24]float64) []fBar {
	pv := sp.pv
	if pv == nil || len(todayCloses) == 0 {
		return nil
	}
	cur := todayMins[len(todayMins)-1]
	seed := todayCloses[len(todayCloses)-1]
	if seed <= 0 {
		return nil
	}
	sh := s.cfg.Shape
	todayPath := bucketLogPath(sp, todayCloses, todayMins)
	anchor := cur / sp.step
	if anchor >= sp.nb {
		anchor = sp.nb - 1
	}
	tv := pathFeatVec(todayPath, anchor, sp.nb, sp.step, todayCtxFeat(sp, todayCloses))
	if tv == nil {
		return nil
	}
	preds := pv.predictNodes(tv)
	if len(preds) == 0 {
		return nil
	}

	// Смесь с аналоговыми днями kNN (AnalogWeight — вес аналогов, как в профильном
	// пути): у ridge-медиан нет направленного сигнала (walk-forward: dir ≈ 0.5 —
	// поминутный ход ≈ random walk, тот же вывод, что у питоновского ИИ2), а медиана
	// «похожих дней» — единственный компонент с измеримым сигналом (dir 0.52-0.54).
	// Узлы = AnalogWeight×медиана аналогов + (1−AnalogWeight)×ridge; конус — смесь
	// конуса аналогов и OOS-остатков ridge. Аналоги неприменимы — чистый ridge.
	baseVol := realizedVol(todayCloses)
	if baseVol < 1e-5 {
		baseVol = 1e-5
	}
	cands := analogCandsOf(sp, sh, todayCloses, todayMins, cur, baseVol)
	var anMed, anLo, anHi []float64
	if len(cands) >= 2 {
		anMed, anLo, anHi = analogAggregate(cands, sp.nb)
	}
	aw := sh.AnalogWeight
	if aw < 0 || aw > 1 || anMed == nil {
		aw = 0
	}
	if aw > 0 {
		for i := range preds {
			b := anchor + preds[i].h
			if b >= sp.nb {
				continue
			}
			preds[i].med = aw*anMed[b] + (1-aw)*preds[i].med
			preds[i].lo = clampF(aw*anLo[b]+(1-aw)*preds[i].lo, -pathNodeClamp, pathNodeClamp)
			preds[i].hi = clampF(aw*anHi[b]+(1-aw)*preds[i].hi, -pathNodeClamp, pathNodeClamp)
			if preds[i].lo > preds[i].med {
				preds[i].lo = preds[i].med
			}
			if preds[i].hi < preds[i].med {
				preds[i].hi = preds[i].med
			}
		}
	}
	// Калибровка РАЗМАХА пути (PathSwing): медиана путей аналогов сжимает ход
	// (усреднение гасит индивидуальные размахи), а реальный день ходит как ОДИН
	// случайный похожий день. Узлы масштабируются так, чтобы размах линии до конца
	// дня совпадал с медианным размахом отдельных аналогов (фактор [1..3]; вниз
	// не сжимаем — линия и так не шире медианы). Медленный «квантовый» сдвиг уровня
	// (bias, конус) применяется после и от масштаба не зависит.
	if sh.PathSwing && aw > 0 {
		target := analogSwing(cands, anchor, sp.nb)
		mx, mn := 0.0, 0.0
		for i := range preds {
			if preds[i].med > mx {
				mx = preds[i].med
			}
			if preds[i].med < mn {
				mn = preds[i].med
			}
		}
		if cur := mx - mn; cur > 1e-6 && target > cur {
			f := target / cur
			if f > 3 {
				f = 3
			}
			for i := range preds {
				// Масштабируется только ЛИНИЯ (med): ширина конуса — измеренный 10/90%
				// разброс аналогов, она остаётся честной; центр конуса следует за линией.
				dl, dh := preds[i].lo-preds[i].med, preds[i].hi-preds[i].med
				preds[i].med *= f
				preds[i].lo = clampF(preds[i].med+dl, -pathNodeClamp*3, pathNodeClamp*3)
				preds[i].hi = clampF(preds[i].med+dh, -pathNodeClamp*3, pathNodeClamp*3)
				if preds[i].lo > preds[i].med {
					preds[i].lo = preds[i].med
				}
				if preds[i].hi < preds[i].med {
					preds[i].hi = preds[i].med
				}
			}
		}
	}

	// Узлы пути в координатах дня: якорь (текущая точка, доходность 0) + горизонты,
	// чьи узлы попадают в прогнозируемый отрезок (до конца дня).
	nodes := make([]pathNode, 0, len(preds)+1)
	nodes = append(nodes, pathNode{b: anchor, min: anchor * sp.step, med: 0, lo: 0, hi: 0})
	for _, p := range preds {
		b := anchor + p.h
		if b >= sp.nb || b*sp.step >= endMin {
			continue
		}
		nodes = append(nodes, pathNode{b: b, min: b * sp.step, med: p.med, lo: p.lo, hi: p.hi})
	}
	if len(nodes) < 2 {
		return nil
	}

	// Амплитуда предсказаний (PathAmp): 0/1 — полная (как у ИИ2; предсказания не сжимаются).
	amp := sh.PathAmp
	if amp <= 0 || amp > 1 {
		amp = 1
	}
	// Текстура — AR(1) по абсолютным минутам, масштаб реализованной воли дня × VolScale
	// (в walk-forward оценке VolScale=0 — путь без шума) × NoiseScale.
	noiseScale := sh.NoiseScale
	if noiseScale <= 0 || noiseScale > 1 {
		noiseScale = 1
	}
	texScale := baseVol * sh.VolScale * noiseScale
	tex := pathBridgeTex(ticker, day, stepMin, endMin)

	out := make([]fBar, 0, (endMin-startMin+stepMin-1)/stepMin+1)
	ni := 0 // индекс узла слева от t (nodes отсортированы по min)
	for t := startMin; t < endMin; t += stepMin {
		for ni+1 < len(nodes) && nodes[ni+1].min <= t {
			ni++
		}
		var med, lo, hi float64
		if ni+1 < len(nodes) {
			n0, n1 := nodes[ni], nodes[ni+1]
			w := float64(t-n0.min) / float64(n1.min-n0.min)
			med = n0.med + (n1.med-n0.med)*w
			lo = n0.lo + (n1.lo-n0.lo)*w
			hi = n0.hi + (n1.hi-n0.hi)*w
		} else {
			med, lo, hi = nodes[ni].med, nodes[ni].lo, nodes[ni].hi
		}
		// Мост Брауна: AR(1)-поле дня с занулением в узлах (линейная интерполяция
		// endpoints); за последним узлом — блуждание вокруг его уровня.
		dev := 0.0
		if texScale > 0 {
			if ni+1 < len(nodes) {
				n0, n1 := nodes[ni], nodes[ni+1]
				w := float64(t-n0.min) / float64(n1.min-n0.min)
				dev = tex[t] - ((1-w)*tex[n0.min] + w*tex[n1.min])
			} else {
				dev = tex[t] - tex[nodes[ni].min]
			}
			dev *= texScale
		}
		biasDrift := biasDriftAt(calib, sh, cur, t)
		closeP := clampF(amp*med+biasDrift+dev, -shapeMaxLog, shapeMaxLog)
		fb := fBar{min: t, close: roundSig(seed * math.Exp(closeP))}
		if lo != hi { // конус есть (вырожденный нулевой не рисуем)
			loP := clampF(amp*lo+biasDrift+dev, -shapeMaxLog, shapeMaxLog)
			hiP := clampF(amp*hi+biasDrift+dev, -shapeMaxLog, shapeMaxLog)
			fb.lo = roundSig(seed * math.Exp(loP))
			fb.hi = roundSig(seed * math.Exp(hiP))
			if fb.lo > fb.hi {
				fb.lo, fb.hi = fb.hi, fb.lo
			}
		}
		out = append(out, fb)
	}
	return out
}

// pathBridgeTex — AR(1)-поле отклонений по абсолютным минутам сессии (10:00..endMin),
// сеется по (тикер, дата): текстура дня одна и та же при перестроении прогноза на
// разное время (как shapeOUDay) — ползунок «at» меняет уровень/узлы, а не рельеф.
// Единичная стационарная дисперсия; масштабирует вызывающий (texScale).
func pathBridgeTex(ticker string, day time.Time, stepMin, endMin int) []float64 {
	openMin := 10 * 60
	start := openMin
	if start%stepMin != 0 {
		start = ((start / stepMin) + 1) * stepMin
	}
	dayNum := int(day.Unix() / 86400)
	rng := rand.New(rand.NewSource(shapeSeed(ticker, 0) ^ int64(dayNum)*2654435761))
	tex := make([]float64, endMin)
	v := 0.0
	for m := start; m < endMin; m += stepMin {
		v = v*pathBridgeAR + pathBridgeInnov*rng.NormFloat64()
		tex[m] = v
	}
	return tex
}

// biasDriftAt — калиброванное смещение из walk-forward самообучения (shape_calib.json):
// среднее систематическое отклонение «прогноз vs факт» на горизонте (t−cur). Вынесено
// из shapeForecast для общего применения в обоих построителях пути.
func biasDriftAt(calib *[24]float64, sh ShapeCfg, cur, t int) float64 {
	if calib == nil || sh.BiasStrength == 0 {
		return 0
	}
	aheadH := (t - cur) / 60
	if aheadH < 0 {
		aheadH = 0
	} else if aheadH > 23 {
		aheadH = 23
	}
	return -calib[aheadH] * sh.BiasStrength
}

// dotF — скалярное произведение.
func dotF(a, b []float64) float64 {
	var s float64
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// solveSPD решает A·x = b для симметричной положительно определённой A методом
// Холецкого (система признаков мала: pathNFeat×pathNFeat). nil — матрица не SPD.
func solveSPD(a [][]float64, b []float64) []float64 {
	n := len(b)
	l := make([][]float64, n)
	for i := range l {
		l[i] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		for j := 0; j <= i; j++ {
			var s float64
			for k := 0; k < j; k++ {
				s += l[i][k] * l[j][k]
			}
			if i == j {
				v := a[i][i] - s
				if v <= 1e-12 {
					return nil
				}
				l[i][j] = math.Sqrt(v)
			} else {
				l[i][j] = (a[i][j] - s) / l[j][j]
			}
		}
	}
	y := make([]float64, n)
	for i := 0; i < n; i++ {
		var s float64
		for k := 0; k < i; k++ {
			s += l[i][k] * y[k]
		}
		y[i] = (b[i] - s) / l[i][i]
	}
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		var s float64
		for k := i + 1; k < n; k++ {
			s += l[k][i] * x[k]
		}
		x[i] = (y[i] - s) / l[i][i]
	}
	return x
}
