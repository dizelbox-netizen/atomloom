// Пакет news — фоновый анализатор новостного фона российского рынка. Собирает
// новости с конфигурируемых агрегаторов РФ (вес 80%), СНГ (10%) и мира (10%),
// сопоставляет их с отраслями, отдельными акциями (тикерами MOEX) и общим настроением
// рынка, считает тональность (позитив/негатив) без внешних API и в реальном времени
// добавляет смещение к базовым рекомендациям движка. Данные систематизируются в
// каталоге newsdata/, а эффективность рекомендаций оценивает и самообучается
// встроенная нейросеть на истории закрытых сделок.
package news

import "time"

// Article — одна новость, классифицированная анализатором: привязана к региону,
// источнику, отраслям/тикерам из рабочего списка бумаг и к тональности [-1, 1].
type Article struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"`               // id агрегатора (стабильный ключ)
	SourceName string    `json:"sourceName,omitempty"` // отображаемое имя агрегатора
	Region     string    `json:"region"`               // ru | cis | world
	Title      string    `json:"title"`
	URL        string    `json:"url,omitempty"`
	Published  time.Time `json:"published"`
	FetchedAt  time.Time `json:"fetchedAt"`
	Sentiment  float64   `json:"sentiment"`         // -1..1: негативно / положительно
	Sectors    []string  `json:"sectors,omitempty"` // отрасли рабочего списка, к которым относится
	Tickers    []string  `json:"tickers,omitempty"` // тикеры MOEX, к которым относится
}

// Region — вес одного региона в общем фоне рынка. Стандартное распределение:
// российские агрегаторы — 80%, СНГ — 10%, мировые — 10% (настраивается).
type Region struct {
	Key    string  `json:"key"`    // ru | cis | world
	Weight float64 `json:"weight"` // доля влияния региона (0..1)
}

// defaultRegions — инженерные веса регионов по умолчанию.
func defaultRegions() []Region {
	return []Region{
		{Key: "ru", Weight: 0.8},    // российские агрегаторы
		{Key: "cis", Weight: 0.1},   // агрегаторы СНГ
		{Key: "world", Weight: 0.1}, // мировые агрегаторы
	}
}

// RegionWeights возвращает веса регионов (ru/cis/world) из конфига (для сообщений
// о запуске и UI). Веса уже нормализованы в LoadConfig.
func RegionWeights(cfg Config) (map[string]float64, error) {
	w := map[string]float64{}
	for _, r := range cfg.Regions {
		w[r.Key] = r.Weight
	}
	return w, nil
}
