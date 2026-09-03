package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// Stock — бумага в портфеле для web-дашборда.
type Stock struct {
	Ticker string `json:"ticker"` // тикер на MOEX
	Name   string `json:"name"`   // краткое название
	Sector string `json:"sector"` // отрасль экономики
}

// defaultStocks — 20 наиболее ликвидных и стабильных компаний российского
// рынка, представляющих разные отрасли экономики.
var defaultStocks = []Stock{
	{Sector: "Финансы", Name: "Сбербанк", Ticker: "SBER"},
	{Sector: "Финансы", Name: "ВТБ", Ticker: "VTBR"},
	{Sector: "Биржа", Name: "Мосбиржа", Ticker: "MOEX"},
	{Sector: "Нефть и газ", Name: "Газпром", Ticker: "GAZP"},
	{Sector: "Нефть и газ", Name: "Лукойл", Ticker: "LKOH"},
	{Sector: "Нефть и газ", Name: "Роснефть", Ticker: "ROSN"},
	{Sector: "Нефть и газ", Name: "Сургутнефтегаз", Ticker: "SNGS"},
	{Sector: "Нефть и газ", Name: "Новатэк", Ticker: "NVTK"},
	{Sector: "Металлургия", Name: "Норникель", Ticker: "GMKN"},
	{Sector: "Металлургия", Name: "Северсталь", Ticker: "CHMF"},
	{Sector: "Металлургия", Name: "НЛМК", Ticker: "NLMK"},
	{Sector: "Золотодобыча", Name: "Полюс", Ticker: "PLZL"},
	{Sector: "Алмазы и добыча", Name: "АЛРОСА", Ticker: "ALRS"},
	{Sector: "IT", Name: "Яндекс", Ticker: "YDEX"},
	{Sector: "Телеком", Name: "МТС", Ticker: "MTSS"},
	{Sector: "Ритейл", Name: "Магнит", Ticker: "MGNT"},
	{Sector: "Ритейл", Name: "Лента", Ticker: "LENT"},
	{Sector: "Электроэнергетика", Name: "РусГидро", Ticker: "HYDR"},
	{Sector: "Электроэнергетика", Name: "Интер РАО", Ticker: "IRAO"},
	{Sector: "Химия", Name: "ФосАгро", Ticker: "PHOR"},
}

// loadStocks читает список бумаг из JSON-конфига вида {"stocks":[...]}.
// Если файл не указан или отсутствует / пуст — используется встроенный список.
func loadStocks(path string) ([]Stock, error) {
	if path == "" {
		return defaultStocks, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultStocks, nil
		}
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	var cfg struct {
		Stocks []Stock `json:"stocks"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if len(cfg.Stocks) == 0 {
		return defaultStocks, nil
	}
	for _, s := range cfg.Stocks {
		if s.Ticker == "" {
			return nil, fmt.Errorf("config %s: бумага без тикера", path)
		}
	}
	return cfg.Stocks, nil
}
