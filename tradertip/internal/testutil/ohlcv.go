// Package testutil — вспомогательные функции для офлайн-тестов аудита: загрузка
// фикс-файлов исторических OHLCV (генерируются командой cmd/auditfixture из
// локального raw-хранилища MOEX; тесты не ходят в сеть).
package testutil

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// msk — пояс МСК (время свечей в фикстурах, как у moex.Candles).
var msk = time.FixedZone("MSK", 3*60*60)

// FixtureDir5m — каталог 5-минутных фикстур (индикаторы).
// FixtureDir1m — каталог 1-минутных фикстур (ресемпл/календарь).
// Пути строятся от расположения этого файла, а не от рабочего каталога: go test
// запускает бинарь пакета из каталога пакета, где относительный путь не резолвится.
var (
	FixtureDir5m string
	FixtureDir1m string
)

func init() {
	_, src, _, ok := runtime.Caller(0)
	if !ok {
		panic("testutil: runtime.Caller(0) failed")
	}
	// ohlcv.go лежит в <root>/internal/testutil/ — поднимаемся к корню модуля.
	root := filepath.Join(filepath.Dir(src), "..", "..")
	FixtureDir5m = filepath.Join(root, "internal/strategy/testdata/ohlcv_5m")
	FixtureDir1m = filepath.Join(root, "internal/moex/testdata/ohlcv_1m")
}

// LoadCSV читает фикстуру формата `unix_seconds,open,high,low,close,volume`
// (хронологически) в []moex.Candle с временем в МСК.
func LoadCSV(path string) ([]moex.Candle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []moex.Candle
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 6 {
			return nil, fmt.Errorf("%s: ожидалось 6 колонок, got %d: %q", path, len(parts), line)
		}
		sec, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: unix: %w", path, err)
		}
		o, _ := strconv.ParseFloat(parts[1], 64)
		h, _ := strconv.ParseFloat(parts[2], 64)
		l, _ := strconv.ParseFloat(parts[3], 64)
		c, _ := strconv.ParseFloat(parts[4], 64)
		v, _ := strconv.ParseInt(parts[5], 10, 64)
		out = append(out, moex.Candle{
			Open: o, High: h, Low: l, Close: c, Volume: int(v),
			Begin: time.Unix(sec, 0).In(msk),
		})
	}
	return out, sc.Err()
}

// LoadTicker5m загружает 5-минутную фикстуру тикера. Пустой список тикеров — все.
func LoadTicker5m(ticker string) ([]moex.Candle, error) {
	return LoadCSV(FixtureDir5m + "/" + ticker + ".csv")
}

// LoadTicker1m загружает 1-минутную фикстуру тикера.
func LoadTicker1m(ticker string) ([]moex.Candle, error) {
	return LoadCSV(FixtureDir1m + "/" + ticker + ".csv")
}
