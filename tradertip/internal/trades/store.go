// Пакет trades — хранилище реализованных сделок (прибыль/убыток по закрытым
// позициям). Сделки сохраняются на диск в каталоге data/ с разбивкой по дням и
// по аккаунтам: data/<аккаунт>/YYYY/MM/DD.json — JSON-массив сделок аккаунта,
// закрытых в этот день (по времени закрытия в московском поясе торгов). Один и
// тот же Store умеет читать и каталог одного аккаунта (относительные пути его
// дней), и корень со всеми аккаунтами — для обучения модели на всей истории.
// Позволяет агрегировать статистику (P/L, win rate, profit factor, группировки)
// для страницы «Аналитика» и для обучения модели-анализатора.
package trades

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"tradertip/internal/durablefile"
)

// Trade — одна закрытая сделка (покупка→продажа позиции), реализованная
// прибыль/убыток считается по средневзвешенной цене входа.
type Trade struct {
	CashFlow           *LifecycleCash    `json:"cashFlow,omitempty"`
	PnLPctBasis        string            `json:"pnlPctBasis,omitempty"`
	InitialRisk        *InitialRiskBasis `json:"initialRisk,omitempty"`
	EntryDecision      *EntryDecision    `json:"entryDecision,omitempty"`
	EntryDecisionIssue string            `json:"entryDecisionIssue,omitempty"`
	PolicyID           string            `json:"policyId,omitempty"`
	PolicyContextID    string            `json:"policyContextId,omitempty"`
	CommissionSource   string            `json:"commissionSource,omitempty"` // broker or estimated_or_unknown
	AccountingIssue    string            `json:"accountingIssue,omitempty"`  // amounts disputed, never erased
	ID                 string            `json:"id"`
	Ticker             string            `json:"ticker"`
	Qty                int               `json:"qty"`
	EntryPrice         float64           `json:"entryPrice"` // средняя всех исполнений входа, если cashFlow полон
	ExitPrice          float64           `json:"exitPrice"`  // средняя всех исполнений выхода, если cashFlow полон
	EntryTime          string            `json:"entryTime"`  // RFC3339
	ExitTime           string            `json:"exitTime"`   // RFC3339
	PnL                float64           `json:"pnl"`        // реализованный, с учётом комиссий
	PnLPct             float64           `json:"pnlPct"`
	Commission         float64           `json:"commission"`
	Reason             string            `json:"reason"` // стоп-лосс / тейк-профит / сигнал / выход…
	Regime             string            `json:"regime,omitempty"`
	// Индикаторы на момент ВХОДА (покупки позиции): зафиксированы при открытии, чтобы
	// самообучаемая модель видела те же признаки, что и при формировании рекомендации.
	Score float64   `json:"score,omitempty"` // балл стратегии на входе, ≈[-1,1] (композит до версии 14-вектора)
	Vol   float64   `json:"vol,omitempty"`   // волатильность на входе, %
	Ind   []float64 `json:"ind,omitempty"`   // значения всех 14 индикаторов-компонентов на входе (вход модели)
	// Показатели-фильтры на момент ВХОДА (покупки/открытия позиции): рассчитанные метрики,
	// которые отсеивают рекомендации (RVOL-подтверждение, страж «падающего ножа», трендовый
	// и старший-таймфрейм фильтры). Фиксируются при открытии и идут в самообучаемую модель,
	// чтобы она училась корреляции фильтров с прибыльностью сделки.
	EntryVwap    float64 `json:"entryVwap,omitempty"`    // сессионный VWAP на входе (проактивный модуль, этап 0)
	EntryVwapPct float64 `json:"entryVwapPct,omitempty"` // отклонение цены входа от VWAP, %
	EntryRvol    float64 `json:"entryRvol,omitempty"`    // относительный объём (RVOL) на входе
	EntryDrop    float64 `json:"entryDrop,omitempty"`    // имнульс цены за 10 свечей (нож), %
	EntryTrendOK bool    `json:"entryTrendOK,omitempty"` // тренд-фильтр разрешал новый лонг
	EntryHTFOK   bool    `json:"entryHTFOK,omitempty"`   // старший ТФ восходящий (разрешал лонг)
	EntryHTFDown bool    `json:"entryHTFDown,omitempty"` // старший ТФ нисходящий (разрешал шорт)
	// Контекст защитных отклонений перед входом (gateCounts, окно 10 минут): сколько
	// циклов каждый класс гейтов блокировал вход по тикеру прямо перед рекомендацией.
	// Идут в самообучаемую модель — она учится, что «горячий» контекст = слабый сетап
	// (IRKT 01.10: 3 отклонения фильтра-пика подряд → вход → стоп −1.3% за 11 минут).
	EntryGatePeak  int `json:"entryGatePeak,omitempty"`  // страж «пика» (покупка вершины)
	EntryGateKnife int `json:"entryGateKnife,omitempty"` // стражи «ножа» (падение/разогрев)
	EntryGateWall  int `json:"entryGateWall,omitempty"`  // прочие защиты (боковик/широта/композит/RVOL/…)
	// Контекст рынка на момент ВХОДА для атрибуции сделок (система самонастройки,
	// этап 1): ликвидность ленты и рыночная широта. Ноль = признак не зафиксирован
	// (старые сделки или вход без данных) — интерпретируется вместе с ContextSource.
	EntryTurnover float64 `json:"entryTurnover,omitempty"` // медианный оборот ленты тикера, ₽/мин (q.TurnoverPM)
	EntryBreadth  float64 `json:"entryBreadth,omitempty"`  // рыночная широта [0..1]: доля бумаг списка выше своего тренда
	// ContextSource — происхождение снимка контекста: "snapshot" — зафиксирован
	// как исходное решение до отправки (EntryDecision); старые метки snapshot
	// сами по себе не подтверждают это происхождение. "raw-replay" — восстановлен постфактум
	// по 1-минутным raw-барам (tunehist.Enrich); пусто — снимка нет, сделка
	// исключается из обучения самонастройки (ограничение «не выдумывать данные»).
	ContextSource string `json:"contextSource,omitempty"`
	// ProfileVersion — версия активного профиля параметров на момент входа
	// (контур самонастройки, этапы 4+; до их включения пусто). Поле резервируется,
	// чтобы ретроспектива сделок сразу несла привязку к версии профиля: «сделка
	// была на старых параметрах, они уже исправлены».
	ProfileVersion string `json:"profileVersion,omitempty"`
	// EntryStrats — сила каждой стратегии набора на момент ВХОДА (вход модели),
	// порядок strategy.defaultOrder. EntryStrategy — имя сильнейшей сработавшей
	// стратегии на входе (для аналитики по стратегиям).
	EntryStrats []float64 `json:"entryStrats,omitempty"`
	Strategy    string    `json:"strategy,omitempty"`
	Win         bool      `json:"win"`
	// IsShort — сделка была открыта как КОРОТКАЯ (шорт: продал то, чего не имел,
	// и выкупил дешевле). Для шорта прибыль — при падении цены, EntryPrice — цена
	// открытия, ExitPrice — цена покрытия.
	IsShort bool `json:"isShort,omitempty"`
	// RMultiple — результат сделки в единицах начального риска R (концепция Van Tharp,
	// «Trade Your Way to Financial Freedom»): чистый PnL / сумму номинального риска
	// исходных входных исполнений (InitialRisk). R=-1 — убыток равен одному такому
	// риску; R=+N — выиграно N рисков. 0 также обозначает неизвестный знаменатель;
	// наличие и пригодность источника проверяются отдельно от самого числа.
	RMultiple float64 `json:"rMultiple,omitempty"`
	// ExitDistorted — выход по тикеру искажён ошибками брокера: защитный/выходной ордер
	// отклонялся (30034 «недостаточно средств», 30079 «инструмент недоступен» и т.п.) и
	// позиция закрывалась только принудительно (рыночная эскалация после отказов / жёсткий
	// рез). Такие сделки исключаются из per-ticker EV биаса модели, чтобы он отражал
	// качество ВХОДА, а не невозможность вовремя закрыть позицию (см. model.Stats).
	ExitDistorted bool `json:"exitDistorted,omitempty"`
}

// Store — потокобезопасный доступ к сделкам на диске (каталог data/).
type Store struct {
	mu            sync.Mutex
	dir           string
	sourceVersion atomic.Uint64 // generation << 1 | ready; execution reads without locks/I/O
	version       uint64        // guarded by mu, never persisted or supplied by clients
	sourceDigest  string        // complete last successfully read typed history
}

// NewStore открывает каталог сделок; при отсутствии создаёт его.
// Возвращает nil, если dir == "" (хранилище отключено).
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("trades: каталог %s: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// Enabled — включено ли хранилище.
func (s *Store) Enabled() bool { return s != nil }

// Dir возвращает корневой каталог хранилища (используется в стартовой
// конфигурации для отображения пути сделок аккаунта).
func (s *Store) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// dailyJSON возвращает путь к файлу сделок за день ms (в поясе торгов MSK).
func (s *Store) dailyJSON(t time.Time) string {
	msk := t.In(riskMSK())
	return filepath.Join(s.dir, fmt.Sprintf("%04d/%02d/%02d.json",
		msk.Year(), int(msk.Month()), msk.Day()))
}

// Add дописывает сделку в файл дня её закрытия.
func (s *Store) Add(t Trade) error {
	if s == nil {
		return nil
	}
	exit, err := time.Parse(time.RFC3339, t.ExitTime)
	if err != nil {
		return fmt.Errorf("trades: invalid exit time: %w", err)
	}
	if t.ID == "" {
		return fmt.Errorf("trades: stable trade ID required")
	}
	path := s.dailyJSON(exit)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.invalidateSnapshotLocked(); err != nil {
		return err
	}

	var day []Trade
	if data, err := os.ReadFile(path); err == nil {
		if jerr := json.Unmarshal(data, &day); jerr != nil {
			return fmt.Errorf("trades: чтение %s: %w", path, jerr)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("trades: чтение %s: %w", path, err)
	}
	// Дедупликация по ID защищает от повторной записи при ретраях или повторном
	// импорте. Идентификатор генерируется движком из тикера и nanoseconds, поэтому
	// коллизия между разными сделками практически исключена.
	for _, old := range day {
		if old.ID != "" && old.ID == t.ID {
			oldJSON, oldErr := json.Marshal(old)
			newJSON, newErr := json.Marshal(t)
			if oldErr != nil || newErr != nil || !bytes.Equal(oldJSON, newJSON) {
				return fmt.Errorf("trades: conflicting content for existing trade ID %s", t.ID)
			}
			// A retry can see the new file after rename succeeded and the
			// directory sync failed. Confirm it before acknowledging the ID.
			return durablefile.SyncDir(filepath.Dir(path))
		}
	}
	day = append(day, t)
	if err := writeAtomic(path, day); err != nil {
		return err
	}
	return nil
}

// writeAtomic пишет JSON-массив сделок атомарно (временный файл + rename).
func writeAtomic(path string, trades []Trade) error {
	data, err := json.MarshalIndent(trades, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return durablefile.Write(path, data, 0600)
}

// All возвращает все сделки каталога, самые новые первыми.
func (s *Store) All() ([]Trade, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadAllLocked()
}

// loadAllLocked совершает обход дерева; вызывается при удержании блокировки.
// Читаются только файлы сделок вида data/ГГГГ/ММ/ДД.json — остальные .json-файлы
// в каталоге (например data/model.json с весами нейросети) не являются сделками
// и пропускаются.
func (s *Store) loadAllUnversionedLocked() ([]Trade, error) {
	var out []Trade
	err := filepath.Walk(s.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".json" || strings.HasSuffix(path, ".tmp") {
			return nil
		}
		if !isDayFile(s.dir, path) {
			return nil // не файл сделки (например model.json)
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		var day []Trade
		if jerr := json.Unmarshal(data, &day); jerr != nil {
			return jerr
		}
		out = append(out, day...)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("trades: чтение %s: %w", s.dir, err)
	}
	// Новые первыми. Сравниваем распарсенное время: строки RFC3339 с разными
	// часовыми поясами при лексикографической сортировке идут неправильно.
	sort.SliceStable(out, func(i, j int) bool {
		ti, ji := exitTimeOrZero(out[i]), exitTimeOrZero(out[j])
		return ti.After(ji)
	})
	return out, nil
}

// Range возвращает сделки, закрытые в полуинтервале [from, to) по ExitTime
// (любое из значений может быть нулевым — без ограничения). Новые первыми.
func (s *Store) Range(from, to time.Time) ([]Trade, error) {
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	var out []Trade
	for _, t := range all {
		exit := exitTimeOrZero(t)
		if exit.IsZero() {
			continue
		}
		if !from.IsZero() && exit.Before(from) {
			continue
		}
		if !to.IsZero() && !exit.Before(to) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// exitTimeOrZero разбирает RFC3339 время закрытия; при ошибке возвращает zero,
// чтобы сортировка и выборка не падали на исторических/ручных записях.
func exitTimeOrZero(t Trade) time.Time {
	ts, err := time.Parse(time.RFC3339, t.ExitTime)
	if err != nil {
		return time.Time{}
	}
	return ts
}

// dayFileRe — файл сделок: data/ГГГГ/ММ/ДД.json в каталоге аккаунта, либо
// data/<аккаунт>/ГГГГ/ММ/ДД.json в корневом каталоге (необязательный префикс-аккаунт).
// Посторонние .json (например data/model.json с весами модели) не матчатся и игнорируются.
var dayFileRe = regexp.MustCompile(`^(?:[^/]+/)?(\d{4})/(\d{2})/(\d{2})\.json$`)

// isDayFile возвращает true, если файл в хранилище — файл сделок вида
// ГГГГ/ММ/ДД.json (в каталоге аккаунта) или <аккаунт>/ГГГГ/ММ/ДД.json (в корне),
// а не, например, data/model.json с весами модели.
func isDayFile(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return dayFileRe.MatchString(filepath.ToSlash(rel))
}

// Dates возвращает отсортированное множество дат (YYYY-MM-DD, в МСК), для которых
// в хранилище есть сделки. Используется для границ «Аналитики».
func (s *Store) Dates() ([]string, error) {
	if s == nil {
		return nil, nil
	}
	set := map[string]bool{}
	err := filepath.Walk(s.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		rel, rerr := filepath.Rel(s.dir, path)
		if rerr != nil {
			return nil
		}
		if m := dayFileRe.FindStringSubmatch(filepath.ToSlash(rel)); m != nil {
			set[m[1]+"-"+m[2]+"-"+m[3]] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// riskMSK возвращает пояс торгов Московской биржи (UTC+3).
func riskMSK() *time.Location {
	return time.FixedZone("MSK", 3*60*60)
}
