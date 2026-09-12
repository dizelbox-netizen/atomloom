package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Stock — бумага в портфеле для web-дашборда.
type Stock struct {
	Ticker   string `json:"ticker"`             // тикер на MOEX
	Name     string `json:"name"`               // краткое название
	Sector   string `json:"sector"`             // отрасль экономики
	Tinkoff  string `json:"tinkoff,omitempty"`  // тикер на Т-Инвестициях (пусто → как MOEX)
	Priority bool   `json:"priority,omitempty"` // «голубая фишка»: приоритет при создании заявок
	Lot      int    `json:"lot,omitempty"`      // размер лота MOEX; 0 — определить автоматически
}

// TinkoffTicker возвращает тикер для ссылки на страницу Т-Инвестиций:
// по умолчанию совпадает с тикером MOEX, но может отличаться (например YDEX → YNDX).
func (s Stock) TinkoffTicker() string {
	if s.Tinkoff != "" {
		return s.Tinkoff
	}
	return s.Ticker
}

// defaultStocks — встроенный список ликвидных и стабильных компаний российского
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
	{Sector: "Металлургия", Name: "ЕВРАЗ", Ticker: "EVRZ"},
	{Sector: "Титан", Name: "ВСМПО-Ависма", Ticker: "VSMO"},
	{Sector: "Металлургия", Name: "Эн+", Ticker: "ENPG"},
	{Sector: "Уголь", Name: "Распадская", Ticker: "RASP"},
	{Sector: "Золотодобыча", Name: "Полюс", Ticker: "PLZL"},
	{Sector: "Золотодобыча", Name: "Селигдар", Ticker: "SELG"},
	{Sector: "Золотодобыча", Name: "ЮГК", Ticker: "UGLD"},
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
	{Sector: "Телеком", Name: "VEON", Ticker: "VEON-RX"},
	{Sector: "IT", Name: "Яндекс", Ticker: "YDEX", Tinkoff: "YNDX"},
	{Sector: "IT", Name: "Positive", Ticker: "POSI"},
	{Sector: "IT", Name: "VK", Ticker: "VKCO"},
	{Sector: "IT", Name: "Астра", Ticker: "ASTR"},
	{Sector: "IT", Name: "Элемент", Ticker: "ELMT"},
	{Sector: "IT", Name: "Аренадата", Ticker: "DATA"},
	{Sector: "IT", Name: "В2В-РТС", Ticker: "BTBR"},
	{Sector: "IT", Name: "ВИ.ру", Ticker: "VSEH"},
	// Ритейл и продовольствие
	{Sector: "Ритейл", Name: "Магнит", Ticker: "MGNT"},
	{Sector: "Ритейл", Name: "Лента", Ticker: "LENT"},
	{Sector: "Ритейл", Name: "М.Видео", Ticker: "MVID"},
	{Sector: "Ритейл", Name: "Фикс Прайс", Ticker: "FIXR"},
	{Sector: "Ритейл", Name: "Светофор Групп", Ticker: "SVET"},
	{Sector: "Ритейл", Name: "X5", Ticker: "X5"},
	{Sector: "e-commerce", Name: "Ozon", Ticker: "OZON"},
	{Sector: "e-commerce", Name: "Озон Фармацевтика", Ticker: "OZPH"},
	{Sector: "Продовольствие", Name: "Черкизово", Ticker: "GCHE"},
	{Sector: "Продовольствие", Name: "Русагро", Ticker: "RAGR"},
	// Транспорт
	{Sector: "Транспорт", Name: "Аэрофлот", Ticker: "AFLT"},
	{Sector: "Транспорт", Name: "ДВМП", Ticker: "FESH"},
	{Sector: "Транспорт", Name: "Совкомфлот", Ticker: "FLOT"},
	// Строительство и девелопмент
	{Sector: "Строительство", Name: "ЛСР", Ticker: "LSRG"},
	{Sector: "Строительство", Name: "ПИК", Ticker: "PIKK"},
	{Sector: "Строительство", Name: "Самолет", Ticker: "SMLT"},
	{Sector: "Строительство", Name: "Эталон", Ticker: "ETLN"},
	{Sector: "Строительство", Name: "ДОМ.РФ", Ticker: "DOMRF"},
	// Медицина
	{Sector: "Медицина", Name: "Мать и дитя", Ticker: "MDMG"},
	{Sector: "Медицина", Name: "Юнайтед Медикал Груп", Ticker: "GEMC"},
	// Фармацевтика и дистрибуция
	// Холдинги и новые отрасли	{Sector: "Холдинг", Name: "АФК «Система»", Ticker: "AFKS"},
	{Sector: "Финансы", Name: "Т-Технологии", Ticker: "T"},
	{Sector: "Финансы", Name: "ЭсЭфАй", Ticker: "SFIN"},
	{Sector: "Финансы", Name: "Банк «Санкт-Петербург»", Ticker: "BSPB"},
	{Sector: "Финансы", Name: "Сбербанк (прив.)", Ticker: "SBERP"},
	{Sector: "Финансы", Name: "МТС-Банк", Ticker: "MBNK"},
	{Sector: "Биржа", Name: "СПБ Биржа", Ticker: "SPBE"},
	// Металлургия и добыча
	{Sector: "Металлургия", Name: "Мечел", Ticker: "MTLR"},
	// Лесопромышленность
	{Sector: "Лесопром", Name: "Сегежа Групп", Ticker: "SGZH"},
	// Транспорт и логистика
	{Sector: "Транспорт", Name: "НМТП", Ticker: "NMTP"},
	// Нефть и газ — привилегированные акции
	{Sector: "Нефть и газ", Name: "Сургутнефтегаз (прив.)", Ticker: "SNGSP"},
	{Sector: "Нефть и газ", Name: "Татнефть (прив.)", Ticker: "TATNP"},
	{Sector: "Нефть и газ", Name: "Башнефть (прив.)", Ticker: "BANEP"},
	{Sector: "Нефть и газ", Name: "Роснефть (прив.)", Ticker: "RNFT"},
	// Химия
	{Sector: "Химия", Name: "Нижнекамскнефтехим", Ticker: "NKNC"},
	{Sector: "Химия", Name: "НКНХ (прив.)", Ticker: "NKNCP"},
	// Телеком и IT
	{Sector: "Телеком", Name: "Ростелеком (прив.)", Ticker: "RTKMP"},
	{Sector: "IT", Name: "HeadHunter", Ticker: "HEAD"},
	{Sector: "IT", Name: "Диасофт", Ticker: "DIAS"},
	{Sector: "IT", Name: "Softline", Ticker: "SOFL"},
	{Sector: "IT", Name: "ЦИАН", Ticker: "CNRU"},
	// Электроэнергетика и сети
	{Sector: "Электроэнергетика", Name: "ТГК-1", Ticker: "TGKA"},
	{Sector: "Электроэнергетика", Name: "ТГК-2", Ticker: "TGKB"},
	{Sector: "Электроэнергетика", Name: "ОГК-2", Ticker: "OGKB"},
	{Sector: "Электроэнергетика", Name: "ЭЛ5-Энерго", Ticker: "ELFV"},
	{Sector: "Электроэнергетика", Name: "Ленэнерго", Ticker: "LSNG"},
	{Sector: "Электроэнергетика", Name: "Мосэнергосбыт", Ticker: "MSRS"},
	{Sector: "Электроэнергетика", Name: "Россети Центр", Ticker: "MRKC"},
	{Sector: "Электроэнергетика", Name: "Россети Северо-Запад", Ticker: "MRKS"},
	{Sector: "Электроэнергетика", Name: "Россети Урал", Ticker: "MRKU"},
	{Sector: "Электроэнергетика", Name: "Россети Волга", Ticker: "MRKZ"},
	{Sector: "Электроэнергетика", Name: "Россети Приволжье", Ticker: "MRKP"},
	{Sector: "Электроэнергетика", Name: "Россети МР", Ticker: "MRKV"},
	{Sector: "Электроэнергетика", Name: "Россети (ФСК)", Ticker: "FEES"},
	{Sector: "Электроэнергетика", Name: "Иркутскэнерго", Ticker: "IRKT"},
	// Транспорт и машиностроение
	{Sector: "Транспорт", Name: "Whoosh", Ticker: "WUSH"},
	{Sector: "Транспорт", Name: "Делимобиль", Ticker: "DELI"},
	{Sector: "Машиностроение", Name: "КамАЗ", Ticker: "KMAZ"},
	{Sector: "Машиностроение", Name: "ОВК", Ticker: "UWGN"},
	// Ритейл
	{Sector: "Ритейл", Name: "Henderson", Ticker: "HNFG"},
	// Финансы и страхование
	{Sector: "Финансы", Name: "Совкомбанк", Ticker: "SVCB"},
	{Sector: "Финансы", Name: "Ренессанс Страхование", Ticker: "RENI"},
	{Sector: "Финансы", Name: "Авангард", Ticker: "AVAN"},
	// Медицина и фармацевтика
	{Sector: "Фармацевтика", Name: "Аптека «36,6»", Ticker: "APTK"},
	// Продовольствие
	{Sector: "Продовольствие", Name: "НКХП", Ticker: "NKHP"},
	{Sector: "Продовольствие", Name: "Новабев", Ticker: "BELU"},
	// Металлургия
	{Sector: "Металлургия", Name: "Мечел (прив.)", Ticker: "MTLRP"},
	{Sector: "Металлургия", Name: "ЧТПЗ", Ticker: "TRMK"},
}

// blueChips — «голубые фишки» российского рынка: крупнейшие ликвидные и надёжные
// эмитенты, которым движок отдаёт приоритет при создании заявок. Признак можно
// переопределить в config.json явным полем "priority" у конкретной бумаги.
var blueChips = map[string]bool{
	// Финансы и биржа
	"SBER": true, "SBERP": true, "VTBR": true, "MOEX": true,
	// Нефть и газ
	"GAZP": true, "LKOH": true, "ROSN": true, "NVTK": true, "TATN": true, "TATNP": true, "SNGS": true,
	// Металлургия и добыча
	"GMKN": true, "CHMF": true, "NLMK": true, "RUAL": true, "PLZL": true,
	// Потребительские/IT
	"MGNT": true, "YDEX": true, "MTSS": true, "PHOR": true,
}

// applyPriority ставит бумагам признак «голубая фишка»: явное поле Priority из
// конфига имеет приоритет, иначе — встроенный справочник blueChips. Возвращает
// копию (не мутирует defaultStocks) с проставленным признаком.
func applyPriority(stocks []Stock) []Stock {
	out := make([]Stock, len(stocks))
	for i, s := range stocks {
		s.Priority = s.Priority || blueChips[s.Ticker]
		out[i] = s
	}
	return out
}

// loadStocks читает список бумаг из JSON-конфига вида {"stocks":[...]}.
// Если файл не указан или отсутствует / пуст — используется встроенный список.
func loadStocks(path string) ([]Stock, error) {
	stocks := defaultStocks
	if path != "" {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			// Поддерживаем три формата: {"stocks":[...]} (внутренний), массив объектов
			// и краткий массив тикеров ["SBER","GAZP"] для быстрых списков/бэктестов.
			var tickers []string
			if strErr := json.Unmarshal(data, &tickers); strErr == nil && len(tickers) > 0 {
				list := make([]Stock, 0, len(tickers))
				for _, ticker := range tickers {
					ticker = strings.ToUpper(strings.TrimSpace(ticker))
					if ticker == "" {
						return nil, fmt.Errorf("config %s: пустой тикер", path)
					}
					list = append(list, Stock{Ticker: ticker})
				}
				stocks = list
				break
			}
			var list []Stock
			if arrErr := json.Unmarshal(data, &list); arrErr == nil && len(list) > 0 {
				for _, s := range list {
					if s.Ticker == "" {
						return nil, fmt.Errorf("config %s: бумага без тикера", path)
					}
				}
				stocks = list
				break
			}
			var cfg struct {
				Stocks json.RawMessage `json:"stocks"`
			}
			if uerr := json.Unmarshal(data, &cfg); uerr != nil {
				return nil, fmt.Errorf("config %s: %w", path, uerr)
			}
			if len(cfg.Stocks) > 0 {
				var objs []Stock
				var tickers []string
				switch {
				case json.Unmarshal(cfg.Stocks, &objs) == nil && len(objs) > 0:
					for _, st := range objs {
						if st.Ticker == "" {
							return nil, fmt.Errorf("config %s: бумага без тикера", path)
						}
					}
					stocks = objs
				case json.Unmarshal(cfg.Stocks, &tickers) == nil && len(tickers) > 0:
					stocks = make([]Stock, 0, len(tickers))
					for _, ticker := range tickers {
						ticker = strings.ToUpper(strings.TrimSpace(ticker))
						if ticker == "" {
							return nil, fmt.Errorf("config %s: пустой тикер", path)
						}
						stocks = append(stocks, Stock{Ticker: ticker})
					}
				}
			}
		case os.IsNotExist(err):
			// нет файла — встроенный список
		default:
			return nil, fmt.Errorf("config %s: %w", path, err)
		}
	}
	return applyPriority(stocks), nil
}
