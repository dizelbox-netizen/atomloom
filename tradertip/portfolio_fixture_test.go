package main

// Legacy local execution exists only as test fixtures, never in the binary.
import (
	"encoding/json"
	"fmt"
	"os"
)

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
