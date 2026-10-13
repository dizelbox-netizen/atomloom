package moex

// Файл audit_resample_test.go — Фаза 1 аудита: РЕСЕМПЛ 1-мин → 5-мин и
// календарные/структурные проверки данных. Данные — ТОЛЬКО фикстуры реальных
// исторических баров MOEX (1-мин: internal/moex/testdata/ohlcv_1m, 5-мин:
// internal/strategy/testdata/ohlcv_5m; генерируются cmd/auditfixture). Тест
// сверяет resampleMinutes с независимой эталонной агрегацией и с готовой
// 5-минутной фикстурой (сгенерированной ДРУГИМ кодом — это сквозная проверка),
// а также проверяет границы бакетов, календарь и целостность OHLCV.
//
// Пакет moex, а не moex_test: нужен доступ к unexported resampleMinutes; testutil
// импортировать нельзя (цикл: testutil → moex), поэтому у теста собственный
// минимальный читатель CSV.

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// msk — пояс МСК (время фикстур).
var msk = time.FixedZone("MSK", 3*60*60)

const resampleTol = 1e-6

// resampleTickers — бумаги с 1-минутными фикстурами.
var resampleTickers = []string{"SBER", "GAZP", "LKOH"}

// fixtureRoot — корень модуля tradertip (от расположения этого файла).
func fixtureRoot() string {
	_, src, _, ok := runtime.Caller(0)
	if !ok {
		panic("moex audit: runtime.Caller(0) failed")
	}
	// file лежит в <root>/internal/moex/ — на два уровня выше корень модуля.
	return filepath.Join(filepath.Dir(src), "..", "..")
}

// loadFixtureCSV — читатель фикстуры `unix_seconds,open,high,low,close,volume`.
func loadFixtureCSV(t *testing.T, path string) []Candle {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("фикстура %s не найдена (запустите go run ./cmd/auditfixture)", path)
		}
		t.Fatalf("открытие %s: %v", path, err)
	}
	defer f.Close()
	var out []Candle
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 6 {
			t.Fatalf("%s: ожидалось 6 колонок, got %d", path, len(parts))
		}
		sec, _ := strconv.ParseInt(parts[0], 10, 64)
		o, _ := strconv.ParseFloat(parts[1], 64)
		h, _ := strconv.ParseFloat(parts[2], 64)
		l, _ := strconv.ParseFloat(parts[3], 64)
		c, _ := strconv.ParseFloat(parts[4], 64)
		v, _ := strconv.ParseInt(parts[5], 10, 64)
		out = append(out, Candle{
			Open: o, High: h, Low: l, Close: c, Volume: int(v),
			Begin: time.Unix(sec, 0).In(msk),
		})
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("чтение %s: %v", path, err)
	}
	return out
}

func oneFixture(t *testing.T, ticker string) []Candle {
	t.Helper()
	return loadFixtureCSV(t, filepath.Join(fixtureRoot(), "internal/moex/testdata/ohlcv_1m", ticker+".csv"))
}

func fiveFixture(t *testing.T, ticker string) []Candle {
	t.Helper()
	return loadFixtureCSV(t, filepath.Join(fixtureRoot(), "internal/strategy/testdata/ohlcv_5m", ticker+".csv"))
}

// refResample — независимая эталонная агрегация 1-мин баров в minutes-мин:
// бакет = Unix/300, Open — первая свеча бакета, High/Low — экстремумы, Close —
// последняя, Volume — сумма, Begin — начало бакета. Полностью повторяет
// ДОКУМЕНТИРОВАННУЮ семантику (см. комментарий resampleMinutes), но написана
// иначе (явная группа по бакету) — ловит ошибки индексации/границ.
func refResample(cs []Candle, minutes int) []Candle {
	if minutes <= 1 || len(cs) == 0 {
		return cs
	}
	step := int64(minutes * 60)
	var out []Candle
	for i := 0; i < len(cs); {
		bkt := cs[i].Begin.Unix() / step
		b := Candle{
			Open: cs[i].Open, High: cs[i].High, Low: cs[i].Low,
			Close: cs[i].Close, Volume: cs[i].Volume,
			Begin: time.Unix(bkt*step, 0).In(msk),
		}
		j := i + 1
		for j < len(cs) && cs[j].Begin.Unix()/step == bkt {
			if cs[j].High > b.High {
				b.High = cs[j].High
			}
			if cs[j].Low < b.Low {
				b.Low = cs[j].Low
			}
			b.Close = cs[j].Close
			b.Volume += cs[j].Volume
			j++
		}
		out = append(out, b)
		i = j
	}
	return out
}

// assertOHLCVNear покомпонентно сверяет две свечи с допуском resampleTol.
func assertOHLCVNear(t *testing.T, label string, i int, got, want Candle) {
	t.Helper()
	for _, f := range []struct {
		name string
		g, w float64
	}{
		{"open", got.Open, want.Open},
		{"high", got.High, want.High},
		{"low", got.Low, want.Low},
		{"close", got.Close, want.Close},
	} {
		if d := math.Abs(f.g - f.w); d > resampleTol {
			t.Fatalf("[%s bar=%d] %s: расхождение %.3e: got=%.12g want=%.12g", label, i, f.name, d, f.g, f.w)
		}
	}
	if got.Volume != want.Volume {
		t.Fatalf("[%s bar=%d] volume: got=%d want=%d", label, i, got.Volume, want.Volume)
	}
	if !got.Begin.Equal(want.Begin) {
		t.Fatalf("[%s bar=%d] begin: got=%v want=%v", label, i, got.Begin, want.Begin)
	}
}

// TestResampleAgainstReference — resampleMinutes vs независимая агрегация по
// реальным 1-мин данным: поэлементная сверка OHLCV + Begin.
func TestResampleAgainstReference(t *testing.T) {
	for _, tk := range resampleTickers {
		one := oneFixture(t, tk)
		got := resampleMinutes(one, 5)
		want := refResample(one, 5)
		if len(got) != len(want) {
			t.Fatalf("[%s] длина: got=%d want=%d", tk, len(got), len(want))
		}
		for i := range got {
			assertOHLCVNear(t, "resample-ref "+tk, i, got[i], want[i])
		}
		t.Logf("resample %s: %d бар 5-мин из %d бар 1-мин — совпало с эталоном", tk, len(got), len(one))
	}
}

// TestResampleMatchesStoredFixture — resampleMinutes(1-мин фикстура) == готовая
// 5-мин фикстура на ПЕРЕСЕЧЕНИИ периодов (5-мин фикстура — окт-25…апр-26,
// 1-мин — фев-26…май-26; общие бары ровно совпадают). 5-мин фикстура сгенерирована
// ДРУГИМ кодом (cmd/auditfixture.resample5) — это сквозная сверка двух
// независимых ресемплеров на реальных данных.
func TestResampleMatchesStoredFixture(t *testing.T) {
	for _, tk := range resampleTickers {
		got := resampleMinutes(oneFixture(t, tk), 5)
		want := fiveFixture(t, tk)
		byBegin := make(map[int64]Candle, len(got))
		for _, g := range got {
			byBegin[g.Begin.Unix()] = g
		}
		matched := 0
		for i, w := range want {
			g, ok := byBegin[w.Begin.Unix()]
			if !ok {
				continue // вне периода 1-мин фикстуры
			}
			assertOHLCVNear(t, "resample-fixture "+tk, i, g, w)
			matched++
		}
		if matched == 0 {
			t.Fatalf("[%s] периоды фикстур не пересекаются: resample=%d, 5m=%d", tk, len(got), len(want))
		}
		t.Logf("resample %s: %d общих баров — сходится с готовой 5-мин фикстурой", tk, matched)
	}
}

// TestResampleBucketBoundaries — границы бакетов resampleMinutes на реальных
// данных: Begin кратен 300 с; соседние бары либо ровно +300 с (сессия), либо с
// перерывом (обед/пересменка/вечерняя сессия) — никогда строго внутри 5 минут;
// перекрытий нет.
func TestResampleBucketBoundaries(t *testing.T) {
	for _, tk := range resampleTickers {
		rs := resampleMinutes(oneFixture(t, tk), 5)
		for i, c := range rs {
			if c.Begin.Unix()%300 != 0 {
				t.Fatalf("[%s bar=%d] начало бара не кратно 5 мин: %v", tk, i, c.Begin)
			}
			if i+1 < len(rs) {
				d := rs[i+1].Begin.Sub(c.Begin)
				if d <= 0 {
					t.Fatalf("[%s bar=%d] время не возрастает: %v -> %v", tk, i, c.Begin, rs[i+1].Begin)
				}
				if d%(5*time.Minute) != 0 {
					t.Fatalf("[%s bar=%d] шаг %v не кратен 5 мин", tk, i, d)
				}
				if d.Seconds() >= 6*60 && d.Seconds() < 10*60 {
					// Между сессиями нет интервалов 6–10 минут (бакет перекрыл бы чужой).
					// Реальных разрешённых пауз в диапазоне 6–10 мин на MOEX нет;
					// оставляем как защиту от «склейки» двух сессий в один бакет.
					t.Fatalf("[%s bar=%d] подозрительный перерыв между барами: %v", tk, i, d)
				}
			}
			// OHLC бара: Low ≤ Open/Close ≤ High.
			if c.High < c.Low || c.High < c.Open || c.High < c.Close || c.Low > c.Open || c.Low > c.Close {
				t.Fatalf("[%s bar=%d] OHLC неконсистентен: %+v", tk, i, c)
			}
		}
	}
}

// TestMinuteCalendar — календарь 1-минутной фикстуры: строго возрастающая
// прогрессия времени, выравнивание на минуту (Unix%60==0), консистентность OHLC,
// положительные цены. Гэпы сессий и нулевые объёмы — легитимны, логируются.
func TestMinuteCalendar(t *testing.T) {
	for _, tk := range resampleTickers {
		cs := oneFixture(t, tk)
		zeroVol, gaps := 0, 0
		maxGap := time.Duration(0)
		dayStarts := map[string]int{} // час:минута открытия торгового дня
		prevDay := ""
		for i := 1; i < len(cs); i++ {
			a, b := cs[i-1], cs[i]
			if !b.Begin.After(a.Begin) {
				t.Fatalf("[%s bar=%d] время не возрастает: %v -> %v", tk, i, a.Begin, b.Begin)
			}
			if b.Begin.Unix()%60 != 0 {
				t.Fatalf("[%s bar=%d] начало не кратно минуте: %v", tk, i, b.Begin)
			}
			c := b
			if c.High < c.Low || c.High < c.Close || c.High < c.Open || c.Low > c.Close || c.Low > c.Open {
				t.Fatalf("[%s bar=%d] OHLC неконсистентен: %+v", tk, i, c)
			}
			if c.Close <= 0 || c.Open <= 0 {
				t.Fatalf("[%s bar=%d] неположительная цена", tk, i)
			}
			if c.Volume <= 0 {
				zeroVol++
			}
			d := b.Begin.Sub(a.Begin)
			if day := b.Begin.Format("2006-01-02"); day != prevDay {
				// Первый бар торгового дня — запоминаем время открытия.
				dayStarts[b.Begin.Format("15:04")]++
				prevDay = day
			}
			if d > 2*time.Minute { // >2 мин — это гэп (обед/пересменка/выходной)
				gaps++
				if d > maxGap {
					maxGap = d
				}
			}
		}
		// Первая свеча суток обязана быть утренней сессией: в данных МСК-биржи
		// (фикстура из raw) это либо расширенное утро 06:59 (будни: 07:00–09:55 +
		// основная 10:00–18:50 + вечерняя 19:00–23:50), либо 09:59 (короткая сессия
		// выходного 09:59–18:59). «Открытие» в 11:00+ (ночной/вечерний остаток иного
		// дня) — признак битых данных.
		for tm, n := range dayStarts {
			hh, _ := strconv.Atoi(strings.Split(tm, ":")[0])
			if hh < 6 || hh > 10 {
				t.Fatalf("[%s] торговый день открывается в %s (ожидается утренняя сессия 06–10 ч МСК)", tk, tm)
			}
			_ = n
		}
		t.Logf("календарь %s: баров=%d, нулевых объёмов=%d, гэпов сессий=%d (макс %v), первые часы дня=%v",
			tk, len(cs), zeroVol, gaps, maxGap, sortKeys(dayStarts))
	}
}

func sortKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	// простая вставка — ключей немного
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
