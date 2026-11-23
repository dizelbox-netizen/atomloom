package backtest

import (
	"math"
	"testing"
)

func TestPurgedFoldsCoverTail(t *testing.T) {
	folds := PurgedFolds(250, 4, 5)
	if len(folds) != 4 {
		t.Fatalf("ожидались 4 фолда, got %d", len(folds))
	}
	for i, f := range folds {
		if f.TestEnd <= f.TestStart {
			t.Fatalf("фолд %d: пустое тестовое окно", i)
		}
		if f.TrainEnd > f.TestStart {
			t.Fatalf("фолд %d: обучение перекрывает тест без embargo", i)
		}
		if f.TestStart-f.TrainEnd < 5 {
			t.Fatalf("фолд %d: карантин меньше embargo", i)
		}
	}
	// Фолды не пересекаются и идут по порядку.
	for i := 1; i < len(folds); i++ {
		if folds[i].TestStart < folds[i-1].TestEnd {
			t.Fatalf("фолды %d и %d пересекаются", i-1, i)
		}
	}
	if folds[len(folds)-1].TestEnd != 250 {
		t.Fatalf("последний фолд должен доходить до конца ряда, got %d", folds[len(folds)-1].TestEnd)
	}
}

func TestDeflatedSharpeBasics(t *testing.T) {
	// Один прогон, приличный дневной Sharpe — значимость высокая.
	d := DeflatedSharpe(0.10, 250, 1, 0, 3)
	if d < 0.9 || d > 1 {
		t.Fatalf("дневной Sharpe 0.10 на 250 днях без перебора должен быть значим, got %.3f", d)
	}
	// Тот же Sharpe после перебора 1000 конфигураций — почти нулевая значимость.
	d2 := DeflatedSharpe(0.10, 250, 1000, 0, 3)
	if d2 >= d {
		t.Fatalf("перебор конфигураций должен снижать значимость: %.3f → %.3f", d, d2)
	}
	if d2 > 0.5 {
		t.Fatalf("после перебора 1000 конфигураций Sharpe 0.10 значим лишь случайно, got %.3f", d2)
	}
	// Нулевой Sharpe — значимость не выше случайной.
	if DeflatedSharpe(0, 250, 1, 0, 3) > 0.5 {
		t.Fatal("нулевой Sharpe не может быть значимым")
	}
	// Отрицательный — ниже случайной.
	if DeflatedSharpe(-1, 250, 1, 0, 3) >= 0.5 {
		t.Fatal("отрицательный Sharpe не может быть значимым")
	}
	// Монотонность по длине серии.
	short := DeflatedSharpe(0.10, 60, 1, 0, 3)
	long := DeflatedSharpe(0.10, 500, 1, 0, 3)
	if long <= short {
		t.Fatalf("более длинная серия должна давать большую значимость: %.3f → %.3f", short, long)
	}
	if math.IsNaN(long) || math.IsNaN(short) {
		t.Fatal("NaN в deflated Sharpe")
	}
}

func TestDeflatedSharpeUsesSkewAndPSRReference(t *testing.T) {
	sr, n, skew, kurt := .1, 250., .7, 3.
	z := sr * math.Sqrt(n-1) / math.Sqrt(1-skew*sr+(kurt-1)*sr*sr/4)
	want := .5 * (1 + math.Erf(z/math.Sqrt2))
	if got := DeflatedSharpe(sr, n, 1, skew, kurt); math.Abs(got-want) > 1e-12 {
		t.Fatalf("PSR got %.12f want %.12f", got, want)
	}
	if DeflatedSharpe(sr, n, 1, -skew, kurt) == want {
		t.Fatal("skew ignored")
	}
	if DeflatedSharpe(math.NaN(), n, 1, 0, 3) != 0 {
		t.Fatal("non-finite accepted")
	}
}
