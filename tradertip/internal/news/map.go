// Маппинг новостей на бумаги и отрасли. Индексируется от рабочего списка акций
// (тикеры + названия + отрасли), который передаётся из движка, а возможно — из
// конфига источников. Для каждой новости ищет, к каким тикерам и отраслям она
// относится (по совпадению слов/ключевых слов в тексте) — на это опирается вклад
// тональности статьи в бумаги, отрасли и рынок.
package news

import (
	"strings"
)

// ListedStock — лёгкая копия рабочей бумаги (тикер/название/отрасль), чтобы не
// тянуть в этот пакет корневой тип Stock (циклический импорт недопустим).
type ListedStock struct {
	Ticker string
	Name   string
	Sector string
}

// Mapper — статичный индекс соответствий «слово→тикер» и «ключ→отрасль».
type Mapper struct {
	// токен (нижний регистр) → тикер: и сам тикер (sber), и название (сбер).
	byToken map[string]string
	// тикер (верхний) → отрасль рабочего списка.
	sectorByTicker map[string]string
	// ключевые слова (нижний регистр) → название отрасли.
	byKeyword []keywordSector
}

type keywordSector struct {
	kw     string
	sector string
}

// NewMapper строит индекс по переданному рабочему списку бумаг.
func NewMapper(stocks []ListedStock) *Mapper {
	m := &Mapper{
		byToken:        make(map[string]string),
		sectorByTicker: make(map[string]string),
	}
	for _, s := range stocks {
		if s.Ticker == "" {
			continue
		}
		ticker := strings.ToLower(s.Ticker)
		if _, ok := m.byToken[ticker]; !ok {
			m.byToken[ticker] = s.Ticker
		}
		if n := strings.ToLower(strings.TrimSpace(s.Name)); n != "" {
			if _, ok := m.byToken[n]; !ok {
				m.byToken[n] = s.Ticker
			}
		}
		if _, ok := m.sectorByTicker[s.Ticker]; !ok && s.Sector != "" {
			m.sectorByTicker[s.Ticker] = s.Sector
		}
	}
	m.byKeyword = defaultSectorKeywords()
	return m
}

// defaultSectorKeywords — ключевые слова отраслей, по которым новость относится к
// сектору (нижний регистр, подстрока текста). Рабочие отрасли берутся из списка
// бумаг; здесь — фиксированная база соответствий «признак → название отрасли».
func defaultSectorKeywords() []keywordSector {
	return []keywordSector{
		{"банк", "Финансы"}, {"финанс", "Финансы"}, {"страхов", "Финансы"}, {"клиринг", "Финансы"},
		{"биржа", "Биржа"}, {"торги на", "Биржа"},
		{"нефт", "Нефть и газ"}, {"нефтегаз", "Нефть и газ"}, {"газпром", "Нефть и газ"},
		{"лукойл", "Нефть и газ"}, {"росатом", "Нефть и газ"},
		{"металл", "Металлургия"}, {"сталелитей", "Металлургия"}, {"алюмини", "Металлургия"},
		{"никел", "Металлургия"}, {"en+", "Металлургия"}, {"норник", "Металлургия"},
		{"титан", "Титан"}, {"уголь", "Уголь"}, {"золот", "Золотодобыча"},
		{"алмаз", "Алмазы и добыча"}, {"добыча руд", "Алмазы и добыча"},
		{"хими", "Химия"}, {"удобрен", "Химия"}, {"каучук", "Химия"},
		{"электроэнерг", "Электроэнергетика"}, {"генераци", "Электроэнергетика"},
		{"телеком", "Телеком"}, {"мобильн", "Телеком"},
		{"информтехнолог", "IT"}, {"программн", "IT"}, {"облачн", "IT"},
		{"кибербезопасност", "IT"}, {"нейросет", "IT"}, {"искусственн", "IT"},
		{"ритейл", "Ритейл"}, {"торговы", "Ритейл"}, {"магазин", "Ритейл"},
		{"маркетплейс", "e-commerce"}, {"e-commerce", "e-commerce"}, {"интернет-торговл", "e-commerce"},
		{"продукт", "Продовольствие"}, {"продовольств", "Продовольствие"}, {"агрохолдинг", "Продовольствие"},
		{"транспорт", "Транспорт"}, {"перевозк", "Транспорт"}, {"авиакомпан", "Транспорт"},
		{"авиалини", "Транспорт"},
		{"строител", "Строительство"}, {"девелопер", "Строительство"},
		{"медицин", "Медицина"}, {"фармацевт", "Фармацевтика"}, {"лекарств", "Фармацевтика"},
		{"машиностроен", "Машиностроение"}, {"авиастроен", "Машиностроение"}, {"судостроен", "Машиностроение"},
		{"лесопром", "Лесопром"}, {"пиломатериал", "Лесопром"},
		{"лизинг", "Лизинг"}, {"холдинг", "Холдинг"},
	}
}

// Classify определяет, к каким тикерам и отраслям относится текст статьи.
// Возвращает тикеры (как в рабочем списке, уникальные) и отрасли (уникальные).
func (m *Mapper) Classify(title, body string) (tickers, sectors []string) {
	text := strings.ToLower(title + " " + body)
	seenT := map[string]bool{}
	seenS := map[string]bool{}
	// Тикеры и названия компаний по отдельным словам.
	for _, w := range rxWord.FindAllString(text, -1) {
		if t, ok := m.byToken[w]; ok && !seenT[t] {
			seenT[t] = true
			tickers = append(tickers, t)
			if sec := m.sectorOf(t); sec != "" && !seenS[sec] {
				seenS[sec] = true
				sectors = append(sectors, sec)
			}
		}
	}
	// Отраслевые признаки как подстроки всего текста.
	for _, ks := range m.byKeyword {
		if strings.Contains(text, ks.kw) && !seenS[ks.sector] {
			seenS[ks.sector] = true
			sectors = append(sectors, ks.sector)
		}
	}
	return tickers, sectors
}

// SectorOf возвращает отрасль бумаги по тикеру (пусто, если неизвестна).
func (m *Mapper) SectorOf(ticker string) string {
	if sec, ok := m.sectorByTicker[strings.ToUpper(ticker)]; ok {
		return sec
	}
	return ""
}

// sectorOf — внутренняя версия SectorOf по уже нормализованному (верхнему) тикеру.
func (m *Mapper) sectorOf(ticker string) string {
	if sec, ok := m.sectorByTicker[ticker]; ok {
		return sec
	}
	return ""
}
