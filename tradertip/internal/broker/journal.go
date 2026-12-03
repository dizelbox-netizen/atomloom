package broker

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"
)

// Entry — одна запись журнала автоторговли: намерение или исполненная заявка.
type Entry struct {
	Time             time.Time `json:"time"`
	Ticker           string    `json:"ticker"`
	IsBuy            bool      `json:"isBuy"`
	Shares           int       `json:"shares"`
	Price            float64   `json:"price"`
	FillPrice        float64   `json:"fillPrice,omitempty"`        // средняя цена исполнения
	Commission       float64   `json:"commission,omitempty"`       // комиссия исполненного объёма, руб.
	CommissionSource string    `json:"commissionSource,omitempty"` // broker, estimated or unknown
	OrderID          string    `json:"orderId,omitempty"`
	Status           string    `json:"status,omitempty"`   // предложена | в работе | исполнена | отменена | ошибка
	StopLoss         float64   `json:"stopLoss,omitempty"` // привязанный стоп-лосс (блок рисков)
	Short            bool      `json:"short,omitempty"`    // открытие шорта (продажа без позиции)
	Message          string    `json:"message,omitempty"`
}

// Journal — потокобезопасный журнал сделок. Хранит последние Max записей
// в памяти и, если задан файл, дописывает каждую запись строкой JSON.
// Файл — append-only JSONL; когда он разрастается сверх journalCompactBytes,
// переписывается до последних Max записей (раньше файл рос неограниченно:
// наблюдались десятки МБ, а загрузка после рестарта читала их целиком).
type Journal struct {
	mu    sync.Mutex
	file  string
	items []Entry
	Max   int
	size  int64 // текущий размер файла на диске (для решения о компакции)
}

// journalCompactBytes — порог размера файла журнала, при превышении которого файл
// переписывается до последних Max записей.
const journalCompactBytes = 4 << 20 // 4 МБ

// NewJournal создаёт журнал. file может быть пустым (только в памяти).
func NewJournal(file string) *Journal {
	j := &Journal{file: file, Max: 500}
	if file != "" {
		if f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			if st, serr := f.Stat(); serr == nil {
				j.size = st.Size()
			}
			_ = f.Close()
		}
		j.load()
	}
	return j
}

// load восстанавливает последние события из JSON-lines журнала: после рестарта
// лента заявок и статусная история не начинаются с нуля.
func (j *Journal) load() {
	if j.file == "" {
		return
	}
	f, err := os.Open(j.file)
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		j.items = append(j.items, e)
	}
	if len(j.items) > j.Max {
		j.items = j.items[len(j.items)-j.Max:]
	}
}

// Add записывает событие в журнал.
func (j *Journal) Add(e Entry) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	j.items = append(j.items, e)
	if len(j.items) > j.Max {
		j.items = j.items[len(j.items)-j.Max:]
	}
	if j.file != "" {
		if line, err := json.Marshal(e); err == nil {
			line = append(line, '\n')
			if f, err := os.OpenFile(j.file, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = f.Write(line)
				_ = f.Close()
				j.size += int64(len(line))
			}
		}
		if j.size > journalCompactBytes {
			j.compactLocked()
		}
	}
}

// compactLocked переписывает файл журнала до последних Max записей (атомарно:
// временный файл + rename). Вызывается под j.mu при превышении порога размера —
// иначе журнал рос без ограничений и читался после рестарта целиком.
func (j *Journal) compactLocked() {
	var b strings.Builder
	for _, e := range j.items {
		if line, err := json.Marshal(e); err == nil {
			b.Write(line)
			b.WriteByte('\n')
		}
	}
	data := []byte(b.String())
	tmp := j.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return // не смогли — файл остаётся как есть, попробуем в следующий раз
	}
	if err := os.Rename(tmp, j.file); err == nil {
		j.size = int64(len(data))
	}
}

// Snapshot возвращает копию последних записей (новые — последними).
func (j *Journal) Snapshot() []Entry {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Entry, len(j.items))
	copy(out, j.items)
	return out
}
