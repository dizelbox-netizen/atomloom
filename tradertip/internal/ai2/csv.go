package ai2

// csv.go — чтение/слияние CSV-рядов для инкрементального экспорта (05.10.2026):
// прежде каждый проход ExportOnce перечитывал ВСЕ raw-дни окна (~22 ГБ) каждые
// 30 минут — сотни гигабайт дисковых чтений в сутки. Теперь по хвосту CSV
// определяется последняя экспортированная дата, старые дни не читаются вовсе,
// свежие минуты сливаются с рядом (хвостовой 15-мин бакет пересобирается).

import (
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
)

// ReadCSV читает CSV формата WriteCSV (строки после заголовка). Битая строка —
// ошибка: такой ряд лучше пересобрать целиком, чем тихо потерять бары.
func ReadCSV(path string) ([]moex.Candle, error) {
	return readCSV(path, false)
}

func readCSV(path string, requireComplete bool) ([]moex.Candle, error) {
	raw, err := researchstore.ReadFile(path, CSVMaxBytes)
	if err != nil {
		return nil, err
	}
	return decodeCSV(raw, requireComplete)
}

// Only a validated declared-share dataset can define an incremental watermark.
func readCSVLastDate(path string) time.Time {
	bars, err := ReadCSV(path)
	if err != nil || len(bars) == 0 {
		return time.Time{}
	}
	return bars[len(bars)-1].Begin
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

// Complete bars are replaced only by a complete observation of the same time.
func mergeCompleteM15(old, add []moex.Candle) []moex.Candle {
	out := make([]moex.Candle, 0, len(old)+len(add))
	for len(old) > 0 && len(add) > 0 {
		switch {
		case old[0].Begin.Before(add[0].Begin):
			out = append(out, old[0])
			old = old[1:]
		default:
			if old[0].Begin.Equal(add[0].Begin) {
				old = old[1:]
			}
			out = append(out, add[0])
			add = add[1:]
		}
	}
	return append(append(out, old...), add...)
}
