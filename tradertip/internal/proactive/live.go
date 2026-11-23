// Файл live.go — точки интеграции проактивного контура «план сессии» в ЖИВОЙ
// торговый движок (14.10.2026): загрузка конфига с оверлеем частичного файла,
// поиск ветки по ID (для exit-планов позиции), учёт P/L дня для риск-бюджета.
// Контур по-прежнему НЕ генерирует сделок (B0): только фильтр входа,
// подстройка размера и exit-правила веток поверх механики движка.
package proactive

import (
	"path/filepath"
)

// LoadCfgOverlay preserves the legacy tuple API. Production startup and UI use
// LoadSettings, whose evidence distinguishes missing from rejected sources.
// Invalid files return false; no file is created or repaired here.
func LoadCfgOverlay(path string) (Cfg, bool) {
	s, err := LoadSettings(path, false)
	if err != nil {
		return DefaultCfg(), false
	}
	return s.Config, s.Evidence.Status == "LOADED"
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
			return cloneRuntimeBranch(br)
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
