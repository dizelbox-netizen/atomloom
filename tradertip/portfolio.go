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
	Qty      int     `json:"qty"`      // количество акций
	AvgPrice float64 `json:"avgPrice"` // средневзвешенная цена покупки
}

// Portfolio хранит сумму депозита и позиции и персистит их на диск в JSON-файл
// (атомарно: запись во временный файл + переименование). Все методы потокобезопасны.
type Portfolio struct {
	mu   sync.Mutex
	path string

	Deposit   float64    `json:"deposit"`
	Positions []Position `json:"positions"`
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

// saveLocked пишет файл; вызывается при удержании блокировки.
func (p *Portfolio) saveLocked() error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(p.path)
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	_ = dir
	return os.Rename(tmp, p.path)
}

// GetDeposit возвращает сумму депозита.
func (p *Portfolio) GetDeposit() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Deposit
}

// SetDeposit задаёт новую сумму депозита.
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

// Sync полностью заменяет содержимое профиля данными с реального брокерского
// счёта: позиции и сумму депозита (баланс). Используется при запуске с реальным
// токеном, чтобы локальный profile (portfolio.json) отражал фактическое владение.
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

// Buy добавляет покупку: если позиция уже есть, пересчитывает среднюю цену
// (взвешенно по количеству), иначе создаёт новую.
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
		if p.Positions[i].Ticker == ticker {
			pos := &p.Positions[i]
			total := pos.Qty + qty
			pos.AvgPrice = (pos.AvgPrice*float64(pos.Qty) + price*float64(qty)) / float64(total)
			pos.Qty = total
			return p.saveLocked()
		}
	}
	p.Positions = append(p.Positions, Position{Ticker: ticker, Qty: qty, AvgPrice: price})
	return p.saveLocked()
}

// Sell продаёт акции: уменьшает количество, удаляет позицию при обнулении.
func (p *Portfolio) Sell(ticker string, qty int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if qty <= 0 {
		return fmt.Errorf("количество должно быть > 0")
	}
	for i := range p.Positions {
		if p.Positions[i].Ticker == ticker {
			if qty > p.Positions[i].Qty {
				return fmt.Errorf("нельзя продать %d акций %s (в наличии %d)", qty, ticker, p.Positions[i].Qty)
			}
			p.Positions[i].Qty -= qty
			if p.Positions[i].Qty == 0 {
				p.Positions = append(p.Positions[:i], p.Positions[i+1:]...)
			}
			return p.saveLocked()
		}
	}
	return fmt.Errorf("тикер %s нет в портфеле", ticker)
}
