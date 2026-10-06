package ai2

// csv.go — чтение/слияние CSV-рядов для инкрементального экспорта (05.10.2026):
// прежде каждый проход ExportOnce перечитывал ВСЕ raw-дни окна (~22 ГБ) каждые
// 30 минут — сотни гигабайт дисковых чтений в сутки. Теперь по хвосту CSV
// определяется последняя экспортированная дата, старые дни не читаются вовсе,
// свежие минуты сливаются с рядом (хвостовой 15-мин бакет пересобирается).

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// ReadCSV читает CSV формата WriteCSV (строки после заголовка). Битая строка —
// ошибка: такой ряд лучше пересобрать целиком, чем тихо потерять бары.
func ReadCSV(path string) ([]moex.Candle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []moex.Candle
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first { // заголовок
			first = false
			continue
		}
		p := strings.Split(line, ",")
		if len(p) < 6 {
			return out, fmt.Errorf("битая строка %q", line)
		}
		ts, err := time.Parse(time.RFC3339, p[0])
		if err != nil {
			return out, fmt.Errorf("дата %q: %w", p[0], err)
		}
		o, _ := strconv.ParseFloat(p[1], 64)
		h, _ := strconv.ParseFloat(p[2], 64)
		l, _ := strconv.ParseFloat(p[3], 64)
		c, err := strconv.ParseFloat(p[4], 64)
		if err != nil {
			return out, fmt.Errorf("close %q: %w", p[4], err)
		}
		v, _ := strconv.ParseFloat(p[5], 64)
		out = append(out, moex.Candle{Open: o, High: h, Low: l, Close: c, Volume: int(v), Begin: ts})
	}
	return out, sc.Err()
}

// readCSVLastDate — дата ПОСЛЕДНЕГО бара CSV по хвосту файла (4 КБ, без полного
// чтения). Нет файла / битый хвост → нулевая дата (полная пересборка тикера).
func readCSVLastDate(path string) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return time.Time{}
	}
	const tail = 4096
	off := int64(0)
	if st.Size() > tail {
		off = st.Size() - tail
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil {
		return time.Time{}
	}
	lines := strings.Split(string(buf), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		p := strings.SplitN(line, ",", 2)
		if len(p) == 0 {
			continue
		}
		ts, err := time.Parse(time.RFC3339, p[0])
		if err != nil {
			return time.Time{} // битый/разорванный хвост — пересборка
		}
		return ts
	}
	return time.Time{}
}

// sameTail — ряд add уже содержится в хвосте old без изменений (последние бары
// совпадают один в один, включая пересобранный хвостовой 15-мин бакет): новых
// данных нет, CSV переписывать не нужно. Время сравнивается по Unix-метке —
// бары Resample и ReadCSV несут разные часовые пояса (UTC-бакет против зоны строки).
func sameTail(old, add []moex.Candle) bool {
	if len(add) == 0 || len(old) < len(add) {
		return false
	}
	tail := old[len(old)-len(add):]
	for i := range add {
		if tail[i].Begin.Unix() != add[i].Begin.Unix() ||
			tail[i].Open != add[i].Open || tail[i].High != add[i].High ||
			tail[i].Low != add[i].Low || tail[i].Close != add[i].Close ||
			tail[i].Volume != add[i].Volume {
			return false
		}
	}
	return true
}

// mergeBars приклеивает новые бары к существующему ряду: старые бары с того же
// 15-минутного бакета, что первый новый (и позже), отбрасываются — хвостовой
// бакет мог быть неполным на прошлом проходе, пересобираем его из свежих минут.
func mergeBars(old, add []moex.Candle) []moex.Candle {
	if len(add) == 0 {
		return old
	}
	if len(old) == 0 {
		return add
	}
	first := add[0].Begin
	cut := len(old)
	for cut > 0 && !old[cut-1].Begin.Before(first) {
		cut--
	}
	out := make([]moex.Candle, 0, cut+len(add))
	out = append(out, old[:cut]...)
	return append(out, add...)
}
