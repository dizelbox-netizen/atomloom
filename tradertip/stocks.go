package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// Stock — бумага в портфеле для web-дашборда.
type Stock struct {
	Ticker  string `json:"ticker"`            // тикер на MOEX
	Name    string `json:"name"`              // краткое название
	Sector  string `json:"sector"`            // отрасль экономики
	Tinkoff string `json:"tinkoff,omitempty"` // тикер на Т-Инвестициях (пусто → как MOEX)
}

// TinkoffTicker возвращает тикер для ссылки на страницу Т-Инвестиций:
// по умолчанию совпадает с тикером MOEX, но может отличаться (например YDEX → YNDX).
func (s Stock) TinkoffTicker() string {
	if s.Tinkoff != "" {
		return s.Tinkoff
	}
	return s.Ticker
}

// defaultStocks — 50 наиболее ликвидных и стабильных компаний российского
// рынка, представляющих разные отрасли экономики. Все тикеры проверены
// на доступность в секции TQBR Московской биржи.
var defaultStocks = []Stock{
	// Финансы и лизинг
	{Sector: "Финансы", Name: "Сбербанк", Ticker: "SBER"},
	{Sector: "Финансы", Name: "ВТБ", Ticker: "VTBR"},
	{Sector: "Финансы", Name: "МКБ", Ticker: "CBOM"},
	{Sector: "Лизинг", Name: "Европлан", Ticker: "LEAS"},
	{Sector: "Биржа", Name: "Мосбиржа", Ticker: "MOEX"},
	// Нефть и газ
	{Sector: "Нефть и газ", Name: "Газпром", Ticker: "GAZP"},
	{Sector: "Нефть и газ", Name: "Лукойл", Ticker: "LKOH"},
	{Sector: "Нефть и газ", Name: "Роснефть", Ticker: "ROSN"},
	{Sector: "Нефть и газ", Name: "Сургутнефтегаз", Ticker: "SNGS"},
	{Sector: "Нефть и газ", Name: "Новатэк", Ticker: "NVTK"},
	{Sector: "Нефть и газ", Name: "Газпромнефть", Ticker: "SIBN"},
	{Sector: "Нефть и газ", Name: "Татнефть", Ticker: "TATN"},
	{Sector: "Нефть и газ", Name: "Транснефть (пр)", Ticker: "TRNFP"},
	{Sector: "Нефть и газ", Name: "Башнефть", Ticker: "BANE"},
	// Металлургия и добыча
	{Sector: "Металлургия", Name: "Норникель", Ticker: "GMKN"},
	{Sector: "Металлургия", Name: "Северсталь", Ticker: "CHMF"},
	{Sector: "Металлургия", Name: "НЛМК", Ticker: "NLMK"},
	{Sector: "Металлургия", Name: "ММК", Ticker: "MAGN"},
	{Sector: "Металлургия", Name: "Русал", Ticker: "RUAL"},
	{Sector: "Титан", Name: "ВСМПО-Ависма", Ticker: "VSMO"},
	{Sector: "Металлургия", Name: "Эн+", Ticker: "ENPG"},
	{Sector: "Уголь", Name: "Распадская", Ticker: "RASP"},
	{Sector: "Золотодобыча", Name: "Полюс", Ticker: "PLZL"},
	{Sector: "Золотодобыча", Name: "Селигдар", Ticker: "SELG"},
	{Sector: "Алмазы и добыча", Name: "АЛРОСА", Ticker: "ALRS"},
	// Химия
	{Sector: "Химия", Name: "ФосАгро", Ticker: "PHOR"},
	{Sector: "Химия", Name: "Акрон", Ticker: "AKRN"},
	{Sector: "Химия", Name: "Казаньоргсинтез", Ticker: "KZOS"},
	// Электроэнергетика
	{Sector: "Электроэнергетика", Name: "РусГидро", Ticker: "HYDR"},
	{Sector: "Электроэнергетика", Name: "Интер РАО", Ticker: "IRAO"},
	{Sector: "Электроэнергетика", Name: "Мосэнерго", Ticker: "MSNG"},
	{Sector: "Электроэнергетика", Name: "Юнипро", Ticker: "UPRO"},
	// Телеком и IT
	{Sector: "Телеком", Name: "МТС", Ticker: "MTSS"},
	{Sector: "Телеком", Name: "Ростелеком", Ticker: "RTKM"},
	{Sector: "IT", Name: "Яндекс", Ticker: "YDEX", Tinkoff: "YNDX"},
	{Sector: "IT", Name: "Positive", Ticker: "POSI"},
	{Sector: "IT", Name: "VK", Ticker: "VKCO"},
	{Sector: "IT", Name: "Астра", Ticker: "ASTR"},
	// Ритейл и продовольствие
	{Sector: "Ритейл", Name: "Магнит", Ticker: "MGNT"},
	{Sector: "Ритейл", Name: "Лента", Ticker: "LENT"},
	{Sector: "Ритейл", Name: "М.Видео", Ticker: "MVID"},
	{Sector: "e-commerce", Name: "Ozon", Ticker: "OZON"},
	{Sector: "Продовольствие", Name: "Черкизово", Ticker: "GCHE"},
	// Транспорт
	{Sector: "Транспорт", Name: "Аэрофлот", Ticker: "AFLT"},
	{Sector: "Транспорт", Name: "ДВМП", Ticker: "FESH"},
	{Sector: "Транспорт", Name: "Совкомфлот", Ticker: "FLOT"},
	// Строительство и девелопмент
	{Sector: "Строительство", Name: "ЛСР", Ticker: "LSRG"},
	{Sector: "Строительство", Name: "ПИК", Ticker: "PIKK"},
	{Sector: "Строительство", Name: "Самолет", Ticker: "SMLT"},
	// Медицина
	{Sector: "Медицина", Name: "Мать и дитя", Ticker: "MDMG"},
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
