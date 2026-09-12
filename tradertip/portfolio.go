package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Position — одна бумага в портфеле.
type Position struct {
	Ticker   string  `json:"ticker"`
	Qty      int     `json:"qty"`      // количество акций (отрицательное = шорт)
	AvgPrice float64 `json:"avgPrice"` // средневзвешенная цена открытия
}

// Portfolio хранит общий капитал бумажного счёта и позиции, персистит их на диск
// (атомарно: временный файл + переименование). Deposit — это equity, а не свободные
// деньги; закрытие позиций реализует P/L. Все методы потокобезопасны.
type Portfolio struct {
	mu   sync.Mutex
	path string

	Deposit   float64    `json:"deposit"`
	Positions []Position `json:"positions"`
	// Short — разрешена ли маржинальная торговля/шорты в бумажном портфеле.
	// Когда false, Sell без имеющейся позиции запрещён (как раньше).
	Short bool `json:"short"`
}

// NewPortfolio загружает портфель из файла path; если файла нет — создаёт
// файл с нулевым портфелем и депозитом по умолчанию.
func NewPortfolio(path string) (*Portfolio, error) {
	p := &Portfolio{path: path}
	if err := p.load(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Portfolio) load() error {
	data, err := os.ReadFile(p.path)
	if err != nil {
		if os.IsNotExist(err) {
			p.Deposit = 100_000 // депозит по умолчанию
			return p.saveLocked()
		}
		return fmt.Errorf("portfolio %s: %w", p.path, err)
	}
	return json.Unmarshal(data, p)
}

// saveLocked пишет файл; вызывается при удержании блокировки. Каталог создаётся
// при необходимости (по умолчанию портфель живёт в data/<аккаунт>/).
func (p *Portfolio) saveLocked() error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

// GetDeposit возвращает общий капитал (equity), а не свободные средства.
func (p *Portfolio) GetDeposit() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Deposit
}

// SetDeposit задаёт новый общий капитал бумажного счёта.
func (p *Portfolio) SetDeposit(v float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v < 0 {
		return fmt.Errorf("депозит не может быть отрицательным")
	}
	p.Deposit = v
	return p.saveLocked()
}

// Snapshot возвращает копию позиций.
func (p *Portfolio) Snapshot() []Position {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Position, len(p.Positions))
	copy(out, p.Positions)
	return out
}

// Sync полностью заменяет содержимое профиля данными реального брокерского счёта:
// позиции и общий капитал. Используется при запуске с реальным токеном, чтобы
// локальный профиль (portfolio.json) отражал фактическое состояние счёта.
func (p *Portfolio) Sync(positions []Position, deposit float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if deposit < 0 {
		return fmt.Errorf("депозит не может быть отрицательным")
	}
	p.Deposit = deposit
	p.Positions = positions
	return p.saveLocked()
}

// Held возвращает количество акций тикера в портфеле.
func (p *Portfolio) Held(ticker string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.heldLocked(ticker)
}

func (p *Portfolio) heldLocked(ticker string) int {
	for _, pos := range p.Positions {
		if pos.Ticker == ticker {
			return pos.Qty
		}
	}
	return 0
}

// Buy добавляет покупку (или покрывает шорт). Если позиции нет — создаёт long.
// Если есть КОРОТКАЯ позиция (Qty<0) — покрывает её к нулю; излишек сверх шорта
// становится новой длинной позицией. Long-позиция усредняется взвешенно.
func (p *Portfolio) Buy(ticker string, qty int, price float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if qty <= 0 {
		return fmt.Errorf("количество должно быть > 0")
	}
	if price <= 0 {
		return fmt.Errorf("цена должна быть > 0")
	}
	for i := range p.Positions {
		if p.Positions[i].Ticker != ticker {
			continue
		}
		pos := &p.Positions[i]
		if pos.Qty < 0 {
			// Покрываем шорт: сводим к нулю, излишек — как обычную покупку.
			cover := qty
			if cover > -pos.Qty {
				cover = -pos.Qty
			}
			// Реализованный P/L покрытия сразу меняет капитал бумажного счёта.
			p.Deposit += (pos.AvgPrice - price) * float64(cover)
			remain := qty - cover
			newQ := pos.Qty + cover
			if newQ == 0 {
				if remain > 0 {
					pos.Qty, pos.AvgPrice = remain, price
				} else {
					*pos = p.Positions[len(p.Positions)-1]
					p.Positions = p.Positions[:len(p.Positions)-1]
				}
			} else {
				pos.Qty = newQ // частичное покрытие шорта: средняя цена шорта не меняется
			}
			return p.saveLocked()
		}
		// Длинная позиция: усреднение по количеству.
		total := pos.Qty + qty
		pos.AvgPrice = (pos.AvgPrice*float64(pos.Qty) + price*float64(qty)) / float64(total)
		pos.Qty = total
		return p.saveLocked()
	}
	p.Positions = append(p.Positions, Position{Ticker: ticker, Qty: qty, AvgPrice: price})
	return p.saveLocked()
}

// Sell продаёт акции (или открывает/наращивает шорт). price — цена открытия шорта
// (для Avgerp). При позиции Qty>0 уменьшает её; если продаётся больше, чем есть,
// а шорты разрешены (Short) — остаток становится короткой позицией. Без позиции
// шорт открывается, только если Short.
func (p *Portfolio) Sell(ticker string, qty int, price float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if qty <= 0 {
		return fmt.Errorf("количество должно быть > 0")
	}
	for i := range p.Positions {
		pos := &p.Positions[i]
		if pos.Ticker != ticker {
			continue
		}
		if pos.Qty > 0 {
			if qty <= pos.Qty {
				// Продажа лонга фиксирует P/L в капитале: цена входа уже была
				// в позициях, поэтому депозит меняется только на разницу цен.
				p.Deposit += (price - pos.AvgPrice) * float64(qty)
				pos.Qty -= qty
				if pos.Qty == 0 {
					*pos = p.Positions[len(p.Positions)-1]
					p.Positions = p.Positions[:len(p.Positions)-1]
				}
				return p.saveLocked()
			}
			if !p.Short {
				return fmt.Errorf("нельзя продать %d акций %s (в наличии %d)", qty, ticker, pos.Qty)
			}
			// Только после разрешения шорта фиксируем продажу всей длинной части.
			p.Deposit += (price - pos.AvgPrice) * float64(pos.Qty)
			remain := qty - pos.Qty
			*pos = p.Positions[len(p.Positions)-1]
			p.Positions = p.Positions[:len(p.Positions)-1]
			p.openShortLocked(ticker, remain, price)
			return p.saveLocked()
		}
		// Уже шорт (Qty<0) — наращиваем короткую позицию.
		if !p.Short {
			return fmt.Errorf("продажа при шорте запрещена (включите шорты)")
		}
		p.openShortLockedAt(pos, qty, price)
		return p.saveLocked()
	}
	if !p.Short {
		return fmt.Errorf("тикер %s нет в портфеле", ticker)
	}
	p.openShortLocked(ticker, qty, price)
	return p.saveLocked()
}

// openShortLocked открывает новую короткую позицию (отрицательный Qty).
func (p *Portfolio) openShortLocked(ticker string, qty int, price float64) {
	p.Positions = append(p.Positions, Position{Ticker: ticker, Qty: -qty, AvgPrice: price})
}

// openShortLockedAt наращивает существующую короткую позицию pos на qty (взвешенно).
func (p *Portfolio) openShortLockedAt(pos *Position, qty int, price float64) {
	cur := -pos.Qty
	total := cur + qty
	pos.AvgPrice = (pos.AvgPrice*float64(cur) + price*float64(qty)) / float64(total)
	pos.Qty = -total
}

// SetShort включает/выключает разрешение шортов в бумажном портфеле.
func (p *Portfolio) SetShort(v bool) {
	p.mu.Lock()
	p.Short = v
	p.mu.Unlock()
}
