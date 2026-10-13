package main

// main_shares.go — расширение рабочего списка акций на «всю Мосбиржу».
// Полный список бумаг основной доски (TQBR) качается с MOEX ISS. Два маршрута:
//
//	--collect-shares — записать полный список в config.json рабочим списком
//	                    (существующие поля sector/priority/tinkoff/lot сохраняются);
//	--all-shares     — в CLI-режимах сбора (--edge-tf-hist) использовать полный
//	                    список прямо с биржи, не меняя конфиг.
//
// Малоликвидные/недавно вышедшие бумаги сами отсеются по числу баров при загрузке
// свечей (в сборщике — минимальный порог len(cs) < 200).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

// allSharesStocks — полный список акций MOEX (доска TQBR, без ETF/ПИФов — только
// обыкновенные и привилегированные) как рабочий список Stock, отсортированный по
// убыванию оборота ₽ за последнюю сессию (самые ликвидные — первыми). С лимитом
// --minutes-top=N / --edge-tf-hist-top=N это даёт топ-N ликвидных, без лимита —
// весь рынок (топ-112 по умолчанию НЕ подставляется — рабочий список свой).
func allSharesStocks() ([]Stock, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := moex.NewResilient(30*time.Second,
		datacenter.RetryOpts{Attempts: 3, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second}, 3)
	sec, err := client.Shares(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Stock, 0, len(sec))
	for _, s := range sec {
		out = append(out, Stock{Ticker: s.Ticker, Name: s.Name})
	}
	// Сортировка по обороту — убывание; при равенстве — по тикеру (детерминизм).
	// Обороты держим в отдельном срезе-паре, чтобы индексы не разъехались.
	type pair struct {
		st Stock
		t  float64
	}
	pairs := make([]pair, 0, len(out))
	for i := range out {
		pairs = append(pairs, pair{st: out[i], t: sec[i].Turnover})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].t != pairs[j].t {
			return pairs[i].t > pairs[j].t
		}
		return pairs[i].st.Ticker < pairs[j].st.Ticker
	})
	for i := range pairs {
		out[i] = pairs[i].st
	}
	return out, nil
}

// collectSharesToConfig скачивает полный список акций MOEX и записывает его в
// конфиг рабочим списком. Существующие бумаги сохраняют свои доп-поля
// (sector/priority/tinkoff/lot); у новых остаются тикер и актуальное биржевое имя.
func collectSharesToConfig(path string) error {
	shares, err := allSharesStocks()
	if err != nil {
		return err
	}
	existing := map[string]Stock{}
	if st, serr := os.Stat(path); serr == nil && st.Size() > 4 {
		if list, lerr := loadStocks(path); lerr == nil {
			for _, s := range list {
				existing[s.Ticker] = s
			}
		}
	}
	merged := make([]Stock, 0, len(shares))
	for _, s := range shares {
		if old, ok := existing[s.Ticker]; ok {
			old.Name = s.Name // актуальное биржевое имя
			merged = append(merged, old)
		} else {
			merged = append(merged, s)
		}
	}
	// Конфиг пишем в алфавитном порядке тикеров (детерминированно и удобно для глаза),
	// независимо от порядка биржевого списка (там бумаги по обороту).
	sort.Slice(merged, func(i, j int) bool { return merged[i].Ticker < merged[j].Ticker })
	// Резервная копия текущего конфига — откат расширения в одну команду.
	if st, serr := os.Stat(path); serr == nil && st.Size() > 0 {
		if data, rerr := os.ReadFile(path); rerr == nil {
			_ = os.WriteFile(path+".bak", data, 0o644)
		}
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	fmt.Printf("collect-shares: в %s записано %d акций основной доски MOEX (TQBR)\n", path, len(merged))
	return nil
}
