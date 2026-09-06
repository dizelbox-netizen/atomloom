// Конфигурация анализатора новостей: регионы с весами и список источников-агрегаторов.
// Читается из newsdata/sources.json (создаётся с разумным набором, если файла нет),
// чтобы список лент и веса можно было править без пересборки программы.
package news

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// Source — один новостной агрегатор (RSS-лента).
type Source struct {
	ID     string `json:"id"`     // уникальный id источника
	Name   string `json:"name"`   // человекочитаемое имя для UI
	Region string `json:"region"` // ru | cis | world
	Type   string `json:"type"`   // "rss" (по умолчанию) или "google" (разбор тот же: RSS)
	Feed   string `json:"feed"`   // URL ленты
}

// Config — полная конфигурация анализатора новостей.
type Config struct {
	Regions []Region `json:"regions"` // веса регионов (ru/cis/world)
	Sources []Source `json:"sources"` // источники-агрегаторы
}

// defaultSources — стартовый набор агрегаторов по умолчанию: 20 крупных российских
// новостных агентств, 5 агентств СНГ, 5 мировых плюс Google News RSS по разным
// регионам (надёжный агрегатор без ключей API). Всё это редактируется в
// newsdata/sources.json без пересборки программы.
func defaultSources() []Source {
	return []Source{
		// ---- 20 крупнейших российских агентств/СМИ ----
		{ID: "ria", Name: "РИА Новости", Region: "ru", Type: "rss", Feed: "https://ria.ru/export/rss2/archive/index.xml"},
		{ID: "tass", Name: "ТАСС", Region: "ru", Type: "rss", Feed: "https://tass.ru/rss/v2.xml"},
		{ID: "interfax", Name: "Интерфакс", Region: "ru", Type: "rss", Feed: "https://www.interfax.ru/rss.asp"},
		{ID: "rbc", Name: "РБК", Region: "ru", Type: "rss", Feed: "https://static.feed.rbc.ru/rbc/logical/footer/news.rss"},
		{ID: "vedomosti", Name: "Ведомости", Region: "ru", Type: "rss", Feed: "https://www.vedomosti.ru/rss/rubric/business"},
		{ID: "kommersant", Name: "Коммерсантъ", Region: "ru", Type: "rss", Feed: "https://www.kommersant.ru/RSS/main.xml"},
		{ID: "iz", Name: "Известия", Region: "ru", Type: "rss", Feed: "https://iz.ru/export/rss"},
		{ID: "aif", Name: "Аргументы и Факты", Region: "ru", Type: "rss", Feed: "https://aif.ru/rss/news.php"},
		{ID: "pnp", Name: "Парламентская газета", Region: "ru", Type: "rss", Feed: "https://www.pnp.ru/rss/"},
		{ID: "ng", Name: "Независимая газета", Region: "ru", Type: "rss", Feed: "https://www.ng.ru/rss/"},
		{ID: "mk", Name: "Московский комсомолец", Region: "ru", Type: "rss", Feed: "https://www.mk.ru/rss/index.xml"},
		{ID: "lenta", Name: "Lenta.ru", Region: "ru", Type: "rss", Feed: "https://lenta.ru/rss/news"},
		{ID: "rtrussian", Name: "RT на русском", Region: "ru", Type: "rss", Feed: "https://russian.rt.com/rss"},
		{ID: "1prime", Name: "ПРАЙМ (экономика)", Region: "ru", Type: "rss", Feed: "https://1prime.ru/export/rss2/index.xml"},
		{ID: "smartlab", Name: "Smart-Lab (финсообщество)", Region: "ru", Type: "rss", Feed: "https://smart-lab.ru/news/rss/"},
		{ID: "gazeta", Name: "Газета.ру", Region: "ru", Type: "rss", Feed: "https://www.gazeta.ru/export/rss/first.xml"},
		{ID: "regnum", Name: "Регнум", Region: "ru", Type: "rss", Feed: "https://regnum.ru/rss"},
		{ID: "ura", Name: "URA.RU", Region: "ru", Type: "rss", Feed: "https://ura.news/rss"},
		{ID: "moslenta", Name: "Мослента", Region: "ru", Type: "rss", Feed: "https://moslenta.ru/rss/"},
		{ID: "rosbalt", Name: "Росбалт", Region: "ru", Type: "rss", Feed: "https://www.rosbalt.ru/rss"},
		{ID: "vz", Name: "Взгляд", Region: "ru", Type: "rss", Feed: "https://vz.ru/rss.xml"},
		// ---- 5 агентств СНГ ----
		{ID: "belta", Name: "БелТА (Беларусь)", Region: "cis", Type: "rss", Feed: "https://www.belta.by/rss/"},
		{ID: "sputnik.kz", Name: "Sputnik Казахстан", Region: "cis", Type: "rss", Feed: "https://ru.sputnik.kz/export/rss2/archive/index.xml"},
		{ID: "nurkz", Name: "Nur.kz (Казахстан)", Region: "cis", Type: "rss", Feed: "https://www.nur.kz/rss/all.rss"},
		{ID: "24kg", Name: "24.kg (Киргизия)", Region: "cis", Type: "rss", Feed: "https://www.24.kg/rss/"},
		{ID: "noi", Name: "Noi.md (Молдова)", Region: "cis", Type: "rss", Feed: "https://noi.md/ru/feed"},
		// ---- 5 мировых агентств/СМИ ----
		{ID: "bbc", Name: "BBC World", Region: "world", Type: "rss", Feed: "https://feeds.bbci.co.uk/news/world/rss.xml"},
		{ID: "cnbc", Name: "CNBC World", Region: "world", Type: "rss", Feed: "https://www.cnbc.com/id/100003114/device/rss/rss.html"},
		{ID: "guardian", Name: "The Guardian", Region: "world", Type: "rss", Feed: "https://www.theguardian.com/world/rss"},
		{ID: "aljazeera", Name: "Al Jazeera", Region: "world", Type: "rss", Feed: "https://www.aljazeera.com/xml/rss/all.xml"},
		{ID: "dw", Name: "Deutsche Welle", Region: "world", Type: "rss", Feed: "https://rss.dw.com/rdf/rss-en-world"},
		// ---- Google News RSS по разным регионам ----
		{ID: "google.ru", Name: "Google Новости · РФ", Region: "ru", Type: "rss", Feed: "https://news.google.com/rss?hl=ru&gl=RU&ceid=RU:ru"},
		{ID: "google.by", Name: "Google Новости · Беларусь", Region: "cis", Type: "rss", Feed: "https://news.google.com/rss?hl=ru&gl=BY&ceid=BY:ru"},
		{ID: "google.kz", Name: "Google Новости · Казахстан", Region: "cis", Type: "rss", Feed: "https://news.google.com/rss?hl=ru&gl=KZ&ceid=KZ:ru"},
		{ID: "google.us", Name: "Google Новости · Мир (EN)", Region: "world", Type: "rss", Feed: "https://news.google.com/rss?hl=en&gl=US&ceid=US:en"},
		{ID: "google.uk", Name: "Google Новости · Великобритания", Region: "world", Type: "rss", Feed: "https://news.google.com/rss?hl=en-GB&gl=GB&ceid=GB:en"},
		{ID: "google.de", Name: "Google Новости · Германия", Region: "world", Type: "rss", Feed: "https://news.google.com/rss?hl=de&gl=DE&ceid=DE:de"},
	}
}

// DefaultConfig — конфигурация по умолчанию (файл sources.json ещё не создан).
func DefaultConfig() Config {
	return Config{Regions: defaultRegions(), Sources: defaultSources()}
}

// regionWeight возвращает вес региона (ru/cis/world); если региона нет в конфиге — 0.
func (c *Config) regionWeight(key string) float64 {
	for _, r := range c.Regions {
		if r.Key == key {
			return r.Weight
		}
	}
	return 0
}

// normalize приводит веса регионов к сумме 1 (если все нулевые — остаются как есть).
func (c Config) normalize() Config {
	var sum float64
	for _, r := range c.Regions {
		sum += r.Weight
	}
	if sum <= 0 {
		return c
	}
	for i := range c.Regions {
		c.Regions[i].Weight = c.Regions[i].Weight / sum
	}
	return c
}

// LoadConfig читает конфигурацию источников из файла. При отсутствии файла создаёт
// его с набором по умолчанию и возвращает дефолт. sourcesPath == "" предопределяет
// дефолт без записи на диск (удобно для тестов и бездисковых режимов).
func LoadConfig(sourcesPath string) (Config, error) {
	cfg := DefaultConfig()
	if sourcesPath == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(sourcesPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Первый запуск — записываем дефолтный набор, чтобы его можно было править.
			if werr := writeDefaultConfig(sourcesPath, cfg); werr != nil {
				return cfg, fmt.Errorf("news: создать %s: %w", sourcesPath, werr)
			}
			return cfg, nil
		}
		return cfg, fmt.Errorf("news: читать %s: %w", sourcesPath, err)
	}
	var got Config
	if err := json.Unmarshal(data, &got); err != nil {
		return cfg, fmt.Errorf("news: разобрать %s: %w", sourcesPath, err)
	}
	if len(got.Sources) == 0 {
		got.Sources = cfg.Sources
	}
	if len(got.Regions) == 0 {
		got.Regions = cfg.Regions
	}
	return got.normalize(), nil
}

// writeDefaultConfig сохраняет набор по умолчанию в каталог файла источников.
func writeDefaultConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// feedItem — нормализованная запись ленты (общая для RSS и Atom).
// Теги задают только для RSS (title/link/pubDate); Atom разбирается отдельно в parseAtom.
type feedItem struct {
	Title string `xml:"title"`
	Link  string `xml:"link"`
	Pub   string `xml:"pubDate"`
}

// rssChannel — канал RSS 2.0.
type rssChannel struct {
	Items []feedItem `xml:"item"`
}

// rssDoc — корень RSS-документа.
type rssDoc struct {
	Channel rssChannel `xml:"channel"`
}

// atomLink — ссылка Atom (<link href="..." rel="alternate"/>).
type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

// atomEntry — запись Atom (<entry>).
type atomEntry struct {
	Title     string     `xml:"title"`
	Links     []atomLink `xml:"link"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
}

// atomFeed — корень Atom-документа.
type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

// parseFeed разбирает тело ленты (RSS 2.0 или Atom), приводя кодировку к UTF-8
// (Russian ленты часто в Windows-1251), и возвращает нормализованные записи.
func parseFeed(body []byte) ([]feedItem, error) {
	body = toUTF8(body)
	if rootTag(body) == "feed" {
		return parseAtom(body)
	}
	return parseRSS(body)
}

// rootTag возвращает имя корневого XML-тега ("rss"/"feed"/""), пропуская XML-объявление
// (<?xml ...?>) и комментарии (<!-- ... -->), которые встречаются до него.
func rootTag(body []byte) string {
	s := bytesTrimLeftSpace(body)
	for {
		if len(s) >= 5 && string(s[:5]) == "<?xml" {
			if i := indexOf(s, []byte("?>")); i >= 0 {
				s = bytesTrimLeftSpace(s[i+2:])
				continue
			}
		}
		if len(s) >= 4 && string(s[:4]) == "<!--" {
			if i := indexOf(s, []byte("-->")); i >= 0 {
				s = bytesTrimLeftSpace(s[i+3:])
				continue
			}
		}
		break
	}
	if len(s) > 1 && s[0] == '<' {
		name := s[1:]
		j := 0
		for j < len(name) && name[j] != ' ' && name[j] != '>' && name[j] != '/' {
			j++
		}
		return string(name[:j])
	}
	return ""
}

// indexOf возвращает индекс первого вхождения sub в b или -1.
func indexOf(b, sub []byte) int {
	for i := 0; i+len(sub) <= len(b); i++ {
		if string(b[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}

// parseRSS разбирает тело RSS-ленты в нормализованные записи.
func parseRSS(body []byte) ([]feedItem, error) {
	var doc rssDoc
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	return doc.Channel.Items, nil
}

// parseAtom разбирает тело Atom-ленты в нормализованные записи (RSS-совместимо).
func parseAtom(body []byte) ([]feedItem, error) {
	var doc atomFeed
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	items := make([]feedItem, 0, len(doc.Entries))
	for _, e := range doc.Entries {
		item := feedItem{Title: e.Title, Pub: firstNonEmpty(e.Published, e.Updated)}
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				item.Link = l.Href
				break
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// toUTF8 приводит байты к UTF-8: если тело уже валидный UTF-8 — без изменений,
// иначе декодирует как Windows-1251 (распространённая кодировка российских лент).
// Также снимает UTF-8 BOM, если он есть в начале.
func toUTF8(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		b = b[3:]
	}
	if utf8.Valid(b) {
		return b
	}
	return []byte(decodeCP1251(b))
}

// decodeCP1251 преобразует байты Windows-1251 в строку UTF-8.
func decodeCP1251(b []byte) string {
	runes := make([]rune, 0, len(b))
	for _, c := range b {
		switch {
		case c < 0x80:
			runes = append(runes, rune(c))
		case c >= 0xC0 && c <= 0xDF:
			runes = append(runes, 0x0410+rune(c-0xC0)) // А..Я
		case c >= 0xE0:
			runes = append(runes, 0x0430+rune(c-0xE0)) // а..я
		default:
			runes = append(runes, cp1251High[c-0x80])
		}
	}
	return string(runes)
}

// cp1251High — перевод байтов 0x80..0xBF Windows-1251 в Unicode.
var cp1251High = [...]rune{
	0x0402, 0x0403, 0x201A, 0x0453, 0x201E, 0x2026, 0x2020, 0x2021,
	0x20AC, 0x2030, 0x0409, 0x2039, 0x040A, 0x040C, 0x040B, 0x040F,
	0x0452, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0459, 0x203A, 0x045A, 0x045C, 0x045B, 0x045F,
	0x00A0, 0x040E, 0x045E, 0x0408, 0x00A4, 0x0490, 0x00A6, 0x00A7,
	0x0401, 0x00A9, 0x0404, 0x00AB, 0x00AC, 0x00AD, 0x00AE, 0x0407,
	0x00B0, 0x00B1, 0x0406, 0x0456, 0x0491, 0x00B5, 0x00B6, 0x00B7,
	0x0451, 0x2116, 0x0454, 0x00BB, 0x0458, 0x0405, 0x0455, 0x0457,
}

// bytesTrimLeftSpace убирает пробельные символы в начале байтов.
func bytesTrimLeftSpace(b []byte) []byte {
	i := 0
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return b[i:]
		}
	}
	return b[i:]
}

// firstNonEmpty возвращает первое непустое значение из списка.
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// fetchFeed запрашивает ленту источника с таймаутом и возвращает тело ответа.
func fetchFeed(ctx context.Context, client *http.Client, s Source) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "TraderTip-news/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}
