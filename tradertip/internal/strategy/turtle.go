package strategy

import (
	"fmt"
	"math"
)

// Файл turtle.go — стратегия «Черепаха» (классика системы Ричарда Денниса/Turtle
// Trading, правила каналов Дончиана, популяризирована в «Way of the Turtle» Кёртиса
// Фейт). Вход — сильный пробой закрытием 20-периодного канала; сила сигнала
// нормируется размером выхода из канала в единицах ATR, чтобы отсеять проколы
// на шуме (фильтр «доверия» пробою). Это SELECTABLE-стратегия: по умолчанию не
// входит в набор движка (см. NewSet), подключается явно, чтобы не менять
// дефолтный композит/вектор признаков модели.

// turtle — пробой канала Дончиана как самостоятельная NamedStrategy.
type turtle struct {
	Period int     // окно канала (по умолчанию 20)
	ATR    int     // период ATR для нормировки силы пробоя
	MinATR float64 // минимальная сила пробоя (в ATR) для входа — фильтр проколов
}

func (s turtle) Name() string { return "черепаха" }

// Evaluate оценивает пробой канала на последней свече. Picks период канала из
// цикла «высокий/низкий за Period баров»; силу считаем как выход за границу,
// делённый на ATR: сильный уверенный выход в одну сторону.
func (s turtle) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Period+1 {
		return r
	}
	hi := DonchianHigh(cs, s.Period)
	lo := DonchianLow(cs, s.Period)
	last := cs[n-1].Close
	atr := ATR(cs, s.ATR)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last * 0.01
	}
	if last > hi {
		strength := (last - hi) / atr
		if strength < s.MinATR {
			return r // прокол канала на шуме — слабый выход, игнорируем
		}
		sc := clamp(0.3+strength*0.2, 0, 1)
		r.Signal, r.Fired, r.Score = Buy, true, sc
		r.Detail = fmt.Sprintf("черепаха %d: пробой верха %.2f силой %.2f×ATR", s.Period, hi, strength)
		return r
	}
	if last < lo {
		strength := (lo - last) / atr
		if strength < s.MinATR {
			return r
		}
		sc := clamp(-(0.3 + strength*0.2), -1, 0)
		r.Signal, r.Fired, r.Score = Sell, true, sc
		r.Detail = fmt.Sprintf("черепаха %d: пробой низа %.2f силой %.2f×ATR", s.Period, lo, strength)
		return r
	}
	return r
}

// NewTurtle создаёт стратегию «Черепаха» со значениями по умолчанию.
func NewTurtle() NamedStrategy { return turtle{Period: 20, ATR: 14, MinATR: 0.15} }
