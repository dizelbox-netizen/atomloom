package aistrat

// Файл raw_compact.go — чистка «сырых» данных от дублирующихся баров. При записи
// recordBar дедуплицирует только по памяти (r.last[тикер]), которая сбрасывается на
// рестартах/перезапусках сессии — после каждого рестарта в конец дописывается всё окно
// свечей заново, и файлы дня (raw/<год>/<мес>/<день>/<тикер>.txt) раздуваются дублями
// (наблюдалось ~10×: 9995 строк при ~1000 уникальных). Чтение (getDayData/getTickerDayData)
// дубли убирает по времени, НО на диске они есть: лишний расход места и более долгий
// разбор каждого файла на чтении. Здесь файлы переписываются, оставляя один бар на момент.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CompactStats — сводка чистки дублей raw.
type CompactStats struct {
	Files    int   // обработано файлов дня
	Unique   int   // баров оставлено
	Removed  int   // дублей удалено
	BytesBef int64 // объём до
	BytesAft int64 // объём после
}

// CompactRawDir чистит все сырые файлы дня в каталоге raw от дублирующихся баров.
// Каждый файл переписывается: по одному бару на момент времени (нормализованный к МСК,
// как в decodeLine), из повторов одного момента оставляется ПОСЛЕДНЯЯ (самая свежая)
// запись. Неразборчивые строки сохраняются как есть. dryRun — только посчитать и
// залогировать, без перезаписи (для безопасного предпросмотра).
func CompactRawDir(root string, logf func(string), dryRun bool) CompactStats {
	var st CompactStats
	log := logf
	if log == nil {
		log = func(string) {}
	}
	if !dryRun {
		cfg := DefaultConfig()
		cfg.Storage.Path = filepath.Dir(filepath.Clean(root))
		release, err := lockRawArchive(cfg)
		if err != nil {
			log("rawdedup: raw archive writer unavailable; compaction rejected")
			return st
		}
		defer release()
	}
	_ = filepath.WalkDir(root, func(path string, de os.DirEntry, err error) error {
		if err != nil || de == nil || de.IsDir() || !strings.HasSuffix(de.Name(), ".txt") {
			return nil
		}
		u, r, bf, ba, cerr := compactFile(path, !dryRun)
		if cerr != nil {
			log(fmt.Sprintf("rawdedup: %s: %v", path, cerr))
			return nil
		}
		st.Files++
		st.Unique += u
		st.Removed += r
		st.BytesBef += bf
		st.BytesAft += ba
		if !dryRun && r > 0 {
			log(fmt.Sprintf("rawdedup: %-12s баров=%6d дублей=%6d  (%d → %d б)",
				filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), u, r, bf, ba))
		}
		return nil
	})
	return st
}

// compactFile переписывает один файл дня, удаляя дубли баров по времени (МСК).
// write=false — только посчитать (dry-run), файл не изменяется.
// Возвращает (баров оставлено, дублей удалено, байт_до, байт_после).
func compactFile(path string, write bool) (int, int, int64, int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	bf := int64(len(data))
	type row struct {
		key  time.Time
		line string
	}
	var rows []row
	idx := map[time.Time]int{} // ключ → последний индекс в rows
	nonEmpty := 0
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSuffix(ln, "\r")
		if strings.TrimSpace(ln) == "" {
			continue
		}
		nonEmpty++
		key, ok := barTimeKey(ln)
		if !ok {
			// неразбираемое время — сохраняем строку как есть (не числим дублем и не меняем)
			rows = append(rows, row{line: ln})
			continue
		}
		if i, ok := idx[key]; ok {
			rows[i].line = ln // тот же момент — оставляем самую свежую (последнюю) запись
			continue
		}
		idx[key] = len(rows)
		rows = append(rows, row{key: key, line: ln})
	}
	var sb strings.Builder
	sb.Grow(len(data))
	for _, r := range rows {
		sb.WriteString(r.line)
		sb.WriteByte('\n')
	}
	out := []byte(sb.String())
	if nonEmpty == len(rows) { // дублей нет — не трогаем файл (и не сдвигаем mtime/размер)
		return len(rows), 0, bf, bf, nil
	}
	if !write {
		return len(rows), nonEmpty - len(rows), bf, int64(len(out)), nil // dry-run
	}
	if err := writeCompactFile(path, out); err != nil {
		return len(rows), nonEmpty - len(rows), bf, int64(len(out)), err
	}
	return len(rows), nonEmpty - len(rows), bf, int64(len(out)), nil
}

// barTimeKey извлекает момент времени бара из TSV-строки (первое поле, RFC 3339) и
// нормализует к МСК — как decodeLine, чтобы схлопывались повторы с разным смещением
// («…Z» и «…+03:00» — один и тот же бар).
func barTimeKey(line string) (time.Time, bool) {
	i := strings.IndexByte(line, '\t')
	if i < 0 {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, line[:i])
	if err != nil {
		return time.Time{}, false
	}
	return t.In(mskZone), true
}

// writeCompactFile пишет файл атомарно (временный файл + rename), создавая каталог.
func writeCompactFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".rawdedup-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
