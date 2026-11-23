package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"tradertip/internal/durablefile"
)

// Position — одна бумага в портфеле.
type Position struct {
	Ticker   string  `json:"ticker"`
	Qty      int     `json:"qty"`      // количество акций (отрицательное = шорт)
	AvgPrice float64 `json:"avgPrice"` // средневзвешенная цена открытия
}

// Portfolio is a broker snapshot used by quotes and UI. It never simulates
// orders or allocates a default deposit. Broker Sync is its only writer.
type Portfolio struct {
	mu   sync.Mutex
	path string

	Deposit   float64    `json:"deposit"`
	Positions []Position `json:"positions"`
	// Short is a legacy serialization field used only by test fixtures.
	// The runtime short permission belongs to Engine and Risk Engine.
	Short bool `json:"short"`
}

// saveLocked пишет файл; вызывается при удержании блокировки. Каталог создаётся
// при необходимости (по умолчанию портфель живёт в data/<аккаунт>/).
func (p *Portfolio) saveLocked() error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return durablefile.Write(p.path, data, 0600)
}

// GetDeposit возвращает общий капитал (equity), а не свободные средства.
func (p *Portfolio) GetDeposit() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Deposit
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
	if deposit < 0 || math.IsNaN(deposit) || math.IsInf(deposit, 0) {
		return fmt.Errorf("капитал должен быть конечным неотрицательным числом")
	}
	seen := make(map[string]bool, len(positions))
	for _, pos := range positions {
		if strings.TrimSpace(pos.Ticker) == "" || seen[pos.Ticker] || pos.Qty == 0 || pos.Qty == -int(^uint(0)>>1)-1 || pos.AvgPrice <= 0 ||
			math.IsNaN(pos.AvgPrice) || math.IsInf(pos.AvgPrice*float64(pos.Qty), 0) {
			return fmt.Errorf("некорректная или повторная позиция")
		}
		seen[pos.Ticker] = true
	}
	// Commit to memory only after the durable write succeeds. Copy caller data.
	next := &Portfolio{path: p.path, Deposit: deposit, Positions: append([]Position{}, positions...), Short: p.Short}
	if err := next.saveLocked(); err != nil {
		return err
	}
	p.Deposit, p.Positions = next.Deposit, next.Positions
	return nil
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

// NewBrokerPortfolio starts empty; old local paper balances are never loaded.
func NewBrokerPortfolio(path string) *Portfolio { return &Portfolio{path: path} }
