package broker

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// Entry — одна запись журнала автоторговли: намерение или исполненная заявка.
type Entry struct {
	Time       time.Time `json:"time"`
	Ticker     string    `json:"ticker"`
	IsBuy      bool      `json:"isBuy"`
	Shares     int       `json:"shares"`
	Price      float64   `json:"price"`
	FillPrice  float64   `json:"fillPrice,omitempty"`  // цена исполнения с учётом спреда (блок исполнения)
	Commission float64   `json:"commission,omitempty"` // комиссия брокера, руб.
	OrderID    string    `json:"orderId,omitempty"`
	Status     string    `json:"status,omitempty"`   // предложена | в работе | исполнена | отменена | ошибка
	StopLoss   float64   `json:"stopLoss,omitempty"` // привязанный стоп-лосс (блок рисков)
	Short      bool      `json:"short,omitempty"`    // открытие шорта (продажа без позиции)
	Message    string    `json:"message,omitempty"`
}

// Journal — потокобезопасный журнал сделок. Хранит последние Max записей
// в памяти и, если задан файл, дописывает каждую запись строкой JSON.
type Journal struct {
	mu    sync.Mutex
	file  string
	items []Entry
	Max   int
}

// NewJournal создаёт журнал. file может быть пустым (только в памяти).
func NewJournal(file string) *Journal {
	j := &Journal{file: file, Max: 500}
	if f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_ = f.Close()
	}
	return j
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
			if f, err := os.OpenFile(j.file, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = f.Write(append(line, '\n'))
				_ = f.Close()
			}
		}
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
