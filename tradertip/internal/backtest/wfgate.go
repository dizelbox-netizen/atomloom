// Файл wfgate.go — честная валидация стратегий: purged walk-forward расколы и
// deflated Sharpe (Бейли — Лопес де Прадо). Классический бэктест «перебрал
// параметры — получил красивую кривую» обманывает: эти инструменты дают оценку,
// устойчивую к подглядыванию и к перебору множества конфигураций.
//
//   - PurgedFolds режет историю на фолды walk-forward: обучение — на префиксе,
//     проверка — на следующем окне, между ними «embargo» (карантин), отсекающий
//     утечку информации от перекрывающихся сделок (метка сделки смотрит вперёд,
//     поэтому соседние окна могут делить информацию).
//   - DeflatedSharpe — вероятность, что измеренный Sharpe отличим от нуля С
//     УЧЁТОМ того, сколько конфигураций было перебрано (trials) и «толщины»
//     распределения сделок (асимметрия/эксцесс). Чем больше перебрали — тем
//     выше планка, которую должен взять Sharpe, чтобы считаться настоящим.
package backtest

import "math"

// Fold — один фолд walk-forward: обучение [0, TrainEnd), тест [TestStart, TestEnd).
type Fold struct {
	TrainEnd  int
	TestStart int
	TestEnd   int
}

// PurgedFolds — фолды expanding-window walk-forward с embargo-карантином.
// n — длина ряда, folds — число фолдов, embargo — карантин в барах между
// обучением и тестом (не менее 1). Тестовые окна равны, покрывают хвост ряда.
func PurgedFolds(n, folds, embargo int) []Fold {
	if n < folds*2 || folds < 1 {
		return nil
	}
	if embargo < 1 {
		embargo = 1
	}
	testLen := (n - folds*embargo) / (folds + 1) // хвост резервируем под первый train
	if testLen < 1 {
		return nil
	}
	out := make([]Fold, 0, folds)
	start := n - folds*testLen
	for i := 0; i < folds; i++ {
		ts := start + i*testLen
		te := ts + testLen
		if te > n {
			te = n
		}
		trainEnd := ts - embargo
		if trainEnd < 1 {
			trainEnd = 1
		}
		out = append(out, Fold{TrainEnd: trainEnd, TestStart: ts, TestEnd: te})
	}
	return out
}

// normInv — обратная функция стандартного нормального распределения
// (рациональная аппроксимация Морена; точность ~1e-9).
func normInv(p float64) float64 {
	if p <= 0 || p >= 1 {
		if p == 0 {
			return math.Inf(-1)
		}
		if p == 1 {
			return math.Inf(1)
		}
		p = 0.5
	}
	a := []float64{-3.969683028665376e+01, 2.209460984245205e+02, -2.759285104469687e+02,
		1.383577518672690e+02, -3.066479806614716e+01, 2.506628277459239e+00}
	b := []float64{-5.447609879822406e+01, 1.615858368580409e+02, -1.556989798598866e+02,
		6.680131188771972e+01, -1.328068155288572e+01}
	c := []float64{-7.784894002430293e-03, -3.223964580411365e-01, -2.400758277161838e+00,
		-2.549732539343734e+00, 4.374664141464968e+00, 2.938163982698783e+00}
	d := []float64{7.784695709041462e-03, 3.224671290700398e-01, 2.445134137142996e+00,
		3.754408661907416e+00}
	plow, phigh := 0.02425, 1-0.02425
	var q, r float64
	switch {
	case p < plow:
		q = math.Sqrt(-2 * math.Log(p))
		return (((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q + c[5]) /
			((((d[0]*q+d[1])*q+d[2])*q+d[3])*q + 1)
	case p > phigh:
		q = math.Sqrt(-2 * math.Log(1-p))
		return -(((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q + c[5]) /
			((((d[0]*q+d[1])*q+d[2])*q+d[3])*q + 1)
	}
	q = p - 0.5
	r = q * q
	return (((((a[0]*r+a[1])*r+a[2])*r+a[3])*r+a[4])*r + a[5]) * q /
		(((((b[0]*r+b[1])*r+b[2])*r+b[3])*r+b[4])*r + 1)
}

const eulerMascheroni = 0.5772156649015329

// DeflatedSharpe — вероятность (0..1), что Sharpe значим с учётом перебора
// trials конфигураций, длины серии n и формы распределения (skew, kurt —
// асимметрия и эксцесс доходностей; для нормального: 0 и 3).
// По Bailey, Borwein, López de Prado, Zhu (2014–2017).
func DeflatedSharpe(sr, n, trials, skew, kurt float64) float64 {
	if n < 2 || trials < 1 || math.IsNaN(sr+n+trials+skew+kurt) || math.IsInf(sr+n+trials+skew+kurt, 0) || kurt < 1 {
		return 0
	}
	T := trials
	// Дисперсия оценок Sharpe по перебираемым конфигурациям.
	vSR := (1 - skew*sr + (kurt-1)/4*sr*sr) / (n - 1)
	if vSR < 0 {
		vSR = 0
	}
	// Ожидаемый максимум Sharpe среди T независимых попыток.
	// При T=1 порог нулевой — формула вырождается в классический PSR.
	var sr0 float64
	if T > 1 {
		sr0 = math.Sqrt(vSR) * ((1-eulerMascheroni)*normInv(1-1/T) + eulerMascheroni*normInv(1-1/(T*math.E)))
	}
	// Вероятностный Sharpe против порога sr0.
	den := 1 - skew*sr + (kurt-1)/4*sr*sr
	if den <= 0 {
		return 0
	}
	z := (sr - sr0) * math.Sqrt(n-1) / math.Sqrt(den)
	return 0.5 * (1 + math.Erf(z/math.Sqrt2))
}
