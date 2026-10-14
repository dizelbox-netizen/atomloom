// Файл live.go — точки интеграции проактивного контура «план сессии» в ЖИВОЙ
// торговый движок (14.10.2026): загрузка конфига с оверлеем частичного файла,
// поиск ветки по ID (для exit-планов позиции), учёт P/L дня для риск-бюджета.
// Контур по-прежнему НЕ генерирует сделок (B0): только фильтр входа,
// подстройка размера и exit-правила веток поверх механики движка.
package proactive

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// LoadCfgOverlay — дефолтный конфиг контура, поверх которого применяются
// только ключи, реально присутствующие в файле (data/tune/proactive.json —
// тот же файл, что и для правил «ведения по ветвям»; ключ rules загрузчиком
// конфига игнорируется). Второй возврат — был ли найден и разобран файл.
func LoadCfgOverlay(path string) (Cfg, bool) {
	cfg := DefaultCfg()
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil || len(raw) == 0 {
		return cfg, false
	}
	mb, err := json.Marshal(cfg)
	if err != nil {
		return cfg, false
	}
	mm := map[string]json.RawMessage{}
	if json.Unmarshal(mb, &mm) != nil {
		return cfg, false
	}
	for k, v := range raw {
		mm[k] = v
	}
	nb, err := json.Marshal(mm)
	if err != nil {
		return cfg, false
	}
	merged := cfg
	if json.Unmarshal(nb, &merged) != nil {
		return cfg, false
	}
	return merged, true
}

// BranchByID — ветка плана текущего дня по ID (для exit-правил позиции:
// флет-выход и всплеск объёма против позиции — ExitCheck). nil — ветки нет
// (план ещё не построен, смена дня, позиция открыта без ветки).
func (c *Controller) BranchByID(ticker, id string) *Branch {
	if id == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	pl := c.plans[ticker]
	if pl == nil {
		return nil
	}
	for _, br := range pl.Branches {
		if br.ID == id {
			return br
		}
	}
	return nil
}

// AddDayPnL — результат закрытой сделки в дневной бюджет контура (учитываются
// ВСЕ закрытия живого движка, не только веточные): дневной лимит убытка
// (Filter → «бюджет дня исчерпан») должен видеть весь результат портфеля.
func (c *Controller) AddDayPnL(pnl float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dayPnL += pnl
}

// StopTakeFrac — дистанции стопа/тейка ветки в долях цены входа (для MC-гейта
// живого движка). 0 — нет данных (ATR плана не построен).
func (br *Branch) StopTakeFrac(price float64) (float64, float64) {
	if br == nil || price <= 0 || br.atr <= 0 {
		return 0, 0
	}
	f := br.atr / price
	return br.Exit.StopATR * f, br.Exit.TakeATR * f
}

// CfgDir — каталог по умолчанию для реестра веток аккаунта.
func CfgDir(accountDir string) string {
	return filepath.Join(accountDir, "proactive")
}
