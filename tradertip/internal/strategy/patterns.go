package strategy

// Файл patterns.go — стратегия «свечные паттерны». Распознаёт классические
// разворотные паттерны на последних барах (молот, падающая звезда, доджи,
// «звёзды») по диапазону бара High-Low и положению закрытия (в модели свечи нет
// Open — используем тени и положение Close). Здесь же общие хелперы разворота,
// используемые стратегией отскока (isBullReversal/isBearReversal).

import "math"

// patterns — свечные паттерны.
type patterns struct{}

func (patterns) Name() string { return "паттерны" }

func (patterns) Evaluate(cs []Candle) Result {
	r := Result{Name: "паттерны", Signal: Hold}
	if len(cs) < 4 {
		return r
	}
	if name, ok := bullPattern(cs); ok {
		r.Signal, r.Fired, r.Score = Buy, true, 0.75
		r.Detail = "бычий паттерн: " + name
		return r
	}
	if name, ok := bearPattern(cs); ok {
		r.Signal, r.Fired, r.Score = Sell, true, -0.75
		r.Detail = "медвежий паттерн: " + name
	}
	return r
}

// isBullReversal — бычья разворотная свеча на последнем баре (для стратегии отскока).
func isBullReversal(cs []Candle) bool {
	_, ok := bullPattern(cs)
	return ok
}

// isBearReversal — медвежья разворотная свеча (для стратегии отскока).
func isBearReversal(cs []Candle) bool {
	_, ok := bearPattern(cs)
	return ok
}

// bullPattern возвращает имя бычьего паттерна и true, если он распознан.
// Тени считаем от закрытия (в модели свечи нет Open): lower = Close−Low,
// upper = High−Close.
func bullPattern(cs []Candle) (string, bool) {
	h := cs[len(cs)-1]
	rg := h.High - h.Low
	if rg <= 0 {
		return "", false
	}
	lower := h.Close - h.Low
	upper := h.High - h.Close
	// Молот: длинная нижняя тень, закрытие у верха бара.
	if lower >= 3*upper && h.Close >= h.High-rg*0.25 {
		return "молот", true
	}
	// Перевёрнутый молот: длинная верхняя тень, но бычье закрытие у верха.
	if upper >= 3*lower && h.Close >= h.High-rg*0.3 {
		return "перевёрнутый молот", true
	}
	// Доджи с бычьим смещением (закрытие выше предыдущего бара).
	if isDoji(h) && len(cs) >= 2 && h.Close > cs[len(cs)-2].Close {
		return "доджи-разворот", true
	}
	// Утренняя звезда: медвежий бар, затем доджи, затем бычий бар выше первой свечи.
	if n := len(cs); n >= 4 {
		if cs[n-4].Close > cs[n-3].Close && isDoji(cs[n-2]) && h.Close > cs[n-3].Close && h.Close >= h.High-rg*0.3 {
			return "утренняя звезда", true
		}
	}
	return "", false
}

// bearPattern возвращает имя медвежьего паттерна и true, если он распознан.
func bearPattern(cs []Candle) (string, bool) {
	h := cs[len(cs)-1]
	rg := h.High - h.Low
	if rg <= 0 {
		return "", false
	}
	lower := h.Close - h.Low
	upper := h.High - h.Close
	// Падающая звезда: длинная верхняя тень, медвежье закрытие у низа бара.
	if upper >= 3*lower && h.Close <= h.Low+rg*0.25 {
		return "падающая звезда", true
	}
	// Висящий человек: длинная нижняя тень, но медвежье закрытие у низа.
	if lower >= 3*upper && h.Close <= h.Low+rg*0.3 {
		return "висящий человек", true
	}
	// Доджи с медвежьим смещением.
	if isDoji(h) && len(cs) >= 2 && h.Close < cs[len(cs)-2].Close {
		return "доджи-разворот (медв.)", true
	}
	// Вечерняя звезда: бычий бар, затем доджи, затем медвежий бар ниже первой свечи.
	if n := len(cs); n >= 4 {
		if cs[n-4].Close < cs[n-3].Close && isDoji(cs[n-2]) && h.Close < cs[n-3].Close && h.Close <= h.Low+rg*0.3 {
			return "вечерняя звезда", true
		}
	}
	return "", false
}

// isDoji — «тело» мало относительно диапазона: обе тени сравнимы (закрытие в
// середине бара), ни одна не доминирует.
func isDoji(c Candle) bool {
	rg := c.High - c.Low
	if rg <= 0 {
		return false
	}
	lower := c.Close - c.Low
	upper := c.High - c.Close
	return math.Abs(lower-upper) <= rg*0.25
}
