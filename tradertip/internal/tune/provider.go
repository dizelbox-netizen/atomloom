// Контур 1 системы самонастройки (этап 4): бандит по ячейкам контекста.
// Обучаемые пороги входа (min-score, rvol, min-turnover, запрет входа) становятся
// функциями контекста: ячейка = (час МСК, режим рынка, кластер ликвидности,
// кластер волатильности). Флаги запуска остаются ЖЁСТКИМ ДЕФОЛТОМ — провайдер
// может только ДОБАВЛЯТЬ ужесточение к активной копии (никогда не ослаблять
// ниже флага и не трогать замороженные риск-параметры: risk-max-daily-loss,
// risk-max-pos-share, panic-stop и пр. в лестницу не входят).
//
// Правила обучения ячейки (бандит-подход, раздел 2 ТЗ):
//   - N < 10 сделок — ячейка не трогается;
//   - винрейт ячейки хуже бенчмарка ПО ВЕРХНЕМУ доверительному интервалу
//     (Уилсон, 95%) глобального винрейта → ужесточение НА ОДИН шаг;
//   - за раз меняется один параметр; между изменениями — окно наблюдения
//     (12 часов И ≥2 сделок ячейки), чтобы атрибуция понимала, что помогло;
//   - «время жизни»: 7 дней без нового ужесточения → ослабление на один шаг
//     (нестационарность рынка).
//
// Лестница ужесточения (по одному рангу за раз): добавка к min-score → добавка
// к rvol → множитель порога оборота → запрет входа в ячейке. Ослабление — в
// обратном порядке.
//
// Иерархия состояний — как в bootstrap (table.go): точная ячейка → час →
// ликвидность → режим → волатильность. Полная ячейка при живом потоке набирает
// 20 сделок медленно, поэтому правилом может обладать и отдельная ось.
//
// Режимы --auto-tune: off (провайдер не создаётся), observe (диагностика:
// статистика копится, изменения только ПРЕДЛАГАЮТСЯ в журнал, пороги не
// меняются), apply (живая корректировка). Все изменения пишутся в
// param_journal.jsonl с причинами (сделки-доказательства) и версией профиля.
//
// Никаких блокирующих вызовов в торговом цикле: журнал и сохранение таблицы —
// фоновая горутина (канал + периодический сброс), чтение Active — короткий
// лок мьютекса.
package tune

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tradertip/internal/trades"
)

// Параметры бандита (разделы 2 и 5 ТЗ: границы диапазонов, один шаг, окно
// наблюдения, время жизни). Интенсивность (05.10.2026, решение пользователя):
// короче окно наблюдения и TTL, меньше порог N — контур реагирует на смену
// режима рынка за часы, а не за недели; цена — больше шума в атрибуции,
// его гасят walk-forward-гейт и канарейка контура 2.
const (
	MinCellN       = 10             // мин. сделок ячейки, чтобы её трогать
	ObsWindow      = 12 * time.Hour // окно наблюдения между изменениями
	MinTradesObs   = 2              // мин. сделок ячейки с последнего изменения
	RelaxAfterDays = 7              // «время жизни»: дней без ужесточения → ослабление
	// RelaxForbiddenAfterDays — «время жизни» ПОЛНОГО запрета ячейки (1 день):
	// запрет — дно лестницы, недельный TTL держал ячейку закрытой после одной
	// плохой серии, тогда как на следующий день в тех же ячейках шел рынок
	// (13.10.2026: ячейка «час 11, волатильность» была запрещена после стопов
	// 12.10 — и в ней же прошла пачка лучших сделок следующего дня; CHMF
	// заблокирован трижды, затем +3%). Ежедневная переоценка: запрет снимается,
	// оставшиеся ступени гейтов продолжают урезать размер/частоту входов, и
	// бандит заново поднимает запрет по свежим доказательствам.
	RelaxForbiddenAfterDays = 1
	StepMinScore            = 0.05 // шаг порога композита (макс 0.30 = 6 ступеней)
	MaxMinScoreAdd          = 0.30
	StepRVOL                = 0.10 // шаг порога RVOL (макс 0.50 = 5 ступеней)
	MaxRVOLAdd              = 0.50
	StepTurnMult            = 1.5 // множитель порога оборота ячейки (кап ×4.0)
	MaxTurnMult             = 4.0

	// «Жёсткие» ступени порогов ПЕРЕД полным запретом (T285, 27.10.2026, разбор
	// дня 27.10 — 2392 отклонения auto-tune при живом рейлли): запрет ячейки —
	// крайняя мера, а не «даеш бан рынка». Лестница ужесточения после исчерпания
	// мягкого капа проходит ещё +2 ступени min-score и +1 ступень RVOL
	// («ужесточение порогов вместо полного бана»), и только потом запрещает
	// ячейку. Ослабление (relax) зеркально снимает жёсткие ступени сразу после
	// снятия запрета.
	HardMinScoreAdd = MaxMinScoreAdd + 2*StepMinScore // 0.40
	HardRVOLAdd     = MaxRVOLAdd + StepRVOL           // 0.60
)

// EvidenceMinTrades — мораторий фазы 5 (07.10.2026): новое правило входа
// принимается только на ≥ этого числа сделок walk-forward с агрегатной
// t-оценкой (не единичный инцидент). До минимума — «недостаточно данных».
// Переменная (дефолт 50): тесты механики лестницы временно снижают порог,
// production-инвариант — дефолт (тест TestEvidenceMoratorium фиксирует).
var EvidenceMinTrades = 50

const (
	z95 = 1.96 // квантиль 95% для интервала Уилсона
)

// Режимы --auto-tune.
const (
	ModeOff     = "off"
	ModeObserve = "observe"
	ModeApply   = "apply"
)

// EntryCtx — контекст входа (снимок котировки/сделки на момент решения).
// Score/RVOL используются только контуром 2 (фильтр кандидата в shadow);
// Active() их игнорирует. Ноль = признак не записан (кандидат не заваливает).
type EntryCtx struct {
	Hour     int     // час МСК
	Regime   string  // режим рынка
	Turnover float64 // медианный оборот ленты ₽/мин
	Vol      float64 // волатильность, %
	Score    float64 // композит на входе
	RVOL     float64 // RVOL на входе
	Ticker   string  // тикер (ось «тикер X» — правила грида самонастройки; "" — не указан)
}

// Thresholds — активные значения обучаемых порогов для контекста (добавки к
// флаговым дефолтам; TurnMult — множитель порога оборота). Расширение 05.10.2026:
// добавки гейтов входа (расширенная лестница, см. gates.go) — применяются движком
// к соответствующим флагам только если флаг ВКЛЮЧЁН (0 — параметр вне тюнинга).
type Thresholds struct {
	MinScoreAdd float64
	RVOLAdd     float64
	TurnMult    float64 // 0 → трактуется как 1.0 (без изменения)
	Forbidden   bool    // вход в контексте запрещён

	// Гейты входа (расширенная лестница; отрицательные добавки — ужесточение
	// порогов-«потолков»: конфликт-вето, кап-вол, пик, нож, ai-max-vol).
	CompositeGateSub float64 // ужесточение = меньше порога гейта
	ConflictSub      float64
	BreadthAdd       float64
	MaxVolSub        float64
	PeakSub          float64
	KnifeSub         float64
	MinPriceMult     float64 // ≥1
	NoEntryAdd       int     // минуты
	EntriesDaySub    int
	CooldownMult     float64 // ≥1
	WeakRvolAdd      float64
	WeakCompAdd      float64
	AIMinCompAdd     float64
	AIMinRvolAdd     float64
	AIMaxVolSub      float64
	AIConfirmAdd     int
	AIGateVetoSub    int
	StopVetoAdd      float64
}

// Outcome — исход закрытой сделки.
type Outcome struct {
	TradeID string
	PnL     float64
	Win     bool
	// Notional — номинал позиции на входе (цена × объём): из него считается
	// БРУТТО-исход сделки (нетто + издержки круга, фаза 2 «диагностика эджа»).
	// 0 — номинал не передан, брутто-оценка недоступна (нет сигнала по нетто).
	Notional float64
}

// GrossCostPct — круг издержек, % номинала (зеркало FitCfg.CostRoundTripPct
// оптимизатора; одинаковая модель execution.Default).
const GrossCostPct = 0.3

// grossOf — брутто-исход сделки: нетто + круг издержек от номинала.
func (o Outcome) grossOf() float64 {
	if o.Notional > 0 {
		return o.PnL + o.Notional*GrossCostPct/100
	}
	return o.PnL
}

// ParamProvider — интерфейс чтения «текущего значения обучаемого параметра»
// (раздел 7 ТЗ): остальной код спрашивает активные пороги, а не читает константу.
// Report — учёт КАЖДОЙ закрытой сделки для роллинг-метрик самоокупаемости (4.1);
// Observe — обучение бандита (только сделки со снимком контекста).
type ParamProvider interface {
	Active(EntryCtx) Thresholds
	Observe(EntryCtx, Outcome, time.Time)
	Report(day time.Time, pnl, rMultiple float64)
	Version() string
	Close()
}

// CellState — состояние бандита одной группы (ячейки или оси контекста).
type CellState struct {
	MinScoreSteps int  `json:"minScoreSteps"` // ступени: ×StepMinScore, макс 6
	RVOLSteps     int  `json:"rvolSteps"`     // ступени: ×StepRVOL, макс 5
	TurnSteps     int  `json:"turnSteps"`     // ступени: ×StepTurnMult, макс 3
	Forbidden     bool `json:"forbidden,omitempty"`
	// ExtraSteps/Gates — расширенная лестница гейтов (05.10.2026, gates.go):
	// сколько ступеней пройдено и накопленные добавки. Персистентны вместе
	// с ячейкой; старые файлы без полей читаются как «лестница не тронута».
	ExtraSteps int        `json:"extraSteps,omitempty"`
	Gates      Thresholds `json:"gates,omitempty"`

	N    int     `json:"n"`
	Wins int     `json:"wins"`
	PnL  float64 `json:"pnl"`
	// GrossSum/GrossSq — накопители БРУТТО-исходов для t-оценки «нет сигнала»
	// (фаза 2): брутто-эдж ячейки, статистически неотличимый от нуля, честно
	// помечается NoSignal, а не держится в ротации «надеждой на лучшее».
	GrossSum     float64  `json:"grossSum,omitempty"`
	GrossSq      float64  `json:"grossSq,omitempty"`
	NoSignal     bool     `json:"noSignal,omitempty"`
	SinceChange  int      `json:"sinceChange,omitempty"`  // сделок с последнего изменения
	RecentLosses []string `json:"recentLosses,omitempty"` // сделки-доказательства (до 3)

	LastChange   string `json:"lastChange,omitempty"`   // последнее изменение (любое)
	LastTighten  string `json:"lastTighten,omitempty"`  // последнее УЖЕСТОЧЕНИЕ (для TTL)
	LastProposed string `json:"lastProposed,omitempty"` // анти-спам предложений в observe

	// StockSrc — ось «тикер X» создана/ведётся слоем stock-tune (19.10.2026):
	// при пересчёте такие оси ЗАМЕНЯЮТСЯ новым правилом целиком (включая
	// снятие запрета, потерявшего OOS-оправдание), а оси чужого происхождения
	// (грид/бандит) по-прежнему только ужесточаются. Старые файлы без поля
	// читаются как «ось чужая» — голые запреты без ступеней при этом всё
	// равно снимаются как наследие старого stock-tune (см. ApplyStockTune).
	StockSrc bool `json:"stockSrc,omitempty"`
}

// MinSignalN — минимум наблюдений для t-оценки «нет сигнала» (фаза 2):
// ниже — выборка мала, метка не ставится («недостаточно данных»).
const MinSignalN = 10

// cellNoSignal — брутто-эдж ячейки статистически неотличим от нуля?
// Простая t-оценка: t = mean/σ·√n; |t| < 1 при n ≥ MinSignalN → сигнала нет.
func CellNoSignal(n int, grossSum, grossSq float64) bool {
	if n < MinSignalN {
		return false // мало данных — не «нет сигнала», а «недостаточно данных»
	}
	mean := grossSum / float64(n)
	variance := (grossSq - grossSum*grossSum/float64(n)) / float64(n-1)
	if variance <= 0 {
		return mean == 0
	}
	t := mean / math.Sqrt(variance/float64(n))
	return math.Abs(t) < 1.0
}

// tightened — есть ли активное ужесточение.
func (s *CellState) tightened() bool {
	return s != nil && (s.Forbidden || s.MinScoreSteps > 0 || s.RVOLSteps > 0 || s.TurnSteps > 0 || s.ExtraSteps > 0)
}

// LiveTable — состояние бандита (JSON-артефакт data/tune/tune-live.json).
type LiveTable struct {
	Version int                   `json:"version"` // растёт с каждым применённым изменением
	Updated string                `json:"updated"`
	Mode    string                `json:"mode"`
	Cells   map[string]*CellState `json:"cells"` // полные ячейки (ключ Cell.String())
	Axes    map[string]*CellState `json:"axes"`  // оси: "час 10", "режим боковик", "ликв …", "волат …"
	// GateLadder — включённые ступени расширенной лестницы гейтов (05.10.2026,
	// --tune-gates; пусто — только базовая тройка). Персистентно: состав лестницы
	// переживает рестарт и журнал.
	GateLadder []string `json:"gateLadder,omitempty"`
	// Versions — цепочка версий профилей для отката (4.4); Sustain — состояние
	// самоокупаемости (4.1), переживает рестарт.
	Versions []ProfileSnapshot `json:"versions,omitempty"`
	Sustain  *SustainState     `json:"sustain,omitempty"`
	// Global — глобальная базовая линия контура 2 (ночной sweep через shadow);
	// ячейки/оси контура 1 ужесточают её сверху (аддитивно).
	Global *CellState `json:"global,omitempty"`
	// Candidate — кандидат в shadow-канарейке (контур 2); nil — нет кандидата.
	Candidate *ShadowState `json:"candidate,omitempty"`
	// Relax — контур ослабления простоя (IdleRelax, 24.10.2026, relax.go);
	// nil/отсутствие ключа — старый файл, контур неактивен.
	Relax *RelaxState `json:"relax,omitempty"`
}

// ProfileSnapshot — снимок профиля в цепочке версий (для отката).
type ProfileSnapshot struct {
	Version int                   `json:"version"`
	Applied string                `json:"applied"`
	Reason  string                `json:"reason"`
	Status  string                `json:"status"` // applied | rolled-back
	Global  *CellState            `json:"global,omitempty"`
	Cells   map[string]*CellState `json:"cells,omitempty"`
	Axes    map[string]*CellState `json:"axes,omitempty"`
}

// ShadowState — кандидат на канарейке: копит контрфактическую статистику
// (что было бы, будь фильтры кандидата активны) ShadowDays торговых дней.
type ShadowState struct {
	MinScoreAdd float64 `json:"minScoreAdd"`
	RVOLAdd     float64 `json:"rvolAdd"`
	TurnMult    float64 `json:"turnMult"`
	Source      string  `json:"source"`
	Started     string  `json:"started"`
	Status      string  `json:"status"` // shadow | applied | rejected

	Days              []string  `json:"days,omitempty"` // торговые дни с закрытиями (уникальные)
	LiveN             int       `json:"liveN"`          // живых сделок в окне канарейки
	AdaptN            int       `json:"adaptN"`         // пропущено кандидатом
	livePnL, adaptPnL []float64 // кривые P/L (не сериализуются, восстанавливаются заново)
}

// JournalEntry — запись журнала изменений (param_journal.jsonl, раздел 6 ТЗ).
type JournalEntry struct {
	Ts      string  `json:"ts"`
	Param   string  `json:"param"`
	Old     float64 `json:"old"`
	New     float64 `json:"new"`
	Cell    string  `json:"cell"`
	Reason  string  `json:"reason"`  // статистика + сделки-доказательства
	Source  string  `json:"source"`  // бандит | bootstrap
	Version int     `json:"version"` // версия профиля после изменения
	Status  string  `json:"status"`  // applied | proposed | seeded
}

// journalWriter — асинхронный append-писатель jsonl (не блокирует торговый
// цикл; при переполнении буфера запись жертвуется).
type journalWriter struct {
	f    *os.File
	ch   chan JournalEntry
	done chan struct{}
	wg   sync.WaitGroup
}

func newJournalWriter(path string) (*journalWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	j := &journalWriter{f: f, ch: make(chan JournalEntry, 256), done: make(chan struct{})}
	j.wg.Add(1)
	go func() {
		defer j.wg.Done()
		write := func(e JournalEntry) {
			if data, err := json.Marshal(e); err == nil {
				j.f.Write(append(data, '\n'))
			}
		}
		for {
			select {
			case e := <-j.ch:
				write(e)
			case <-j.done:
				for {
					select {
					case e := <-j.ch:
						write(e)
						continue
					default:
					}
					return
				}
			}
		}
	}()
	return j, nil
}

func (j *journalWriter) log(e JournalEntry) {
	if j == nil {
		return
	}
	select {
	case j.ch <- e:
	default:
	}
}

func (j *journalWriter) Close() {
	if j == nil {
		return
	}
	close(j.done)
	j.wg.Wait()
	j.f.Close()
}

// LiveProvider — реализация ParamProvider (контур 1).
type LiveProvider struct {
	mu                  sync.Mutex
	mode                string
	tbl                 *LiveTable
	tblPath             string
	ledgerPath          string // файл роллинг-кривой сделок (переживает рестарт движка)
	jrnl                *journalWriter
	bases               Bases      // флаговые дефолты движка (для фильтра кандидата контура 2)
	expectedPF          float64    // офлайн-ожидание PF (для decay, 4.4)
	ledger              []tradeRec // роллинг-кривая закрытых сделок (4.1, в памяти)
	globalN, globalWins int
	dirty               bool
	stop                chan struct{}
	wg                  sync.WaitGroup
	closeOnce           sync.Once
	lastTTLSweep        time.Time // последняя проверка истёкших TTL запретов (ttl_sweep.go)
	// Закреплённая гридом база (tune/tune-bases.json): переживает рестарт,
	// пока флаговые дефолты (--min-score/--rvol/--min-turnover) не изменились —
	// смена флагов оператором осознанно сбрасывает закрепление (инвариант
	// «провайдер только ужесточает» сохраняется относительно новых флагов).
	basesPath   string
	flagBases   Bases // последняя флаговая база, переданная SetBases
	savedPinned Bases // закреплённая база из файла
	savedFlags  Bases // флаги, поверх которых она закреплена
	hasSavedPin bool
	// gateLadder — активная расширенная лестница гейтов (gates.go): собирается
	// из tbl.GateLadder (--tune-gates) при создании и SetGateLadder.
	gateLadder []GateRung
}

// SetGateLadder — включить ступени расширенной лестницы гейтов (имена GateRungNames,
// --tune-gates). Пустой список — прежнее поведение (только базовая тройка + запрет).
// Состав персистентен (LiveTable.GateLadder) и переживает рестарт.
func (p *LiveProvider) SetGateLadder(names []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tbl.GateLadder = append([]string(nil), names...)
	p.gateLadder = buildGateLadder(names)
	p.dirty = true
}

// SetBases — сообщить провайдеру флаговые дефолты движка (нужны фильтру
// кандидата контура 2 и маппингу в ступени при применении).
func (p *LiveProvider) SetBases(b Bases) {
	p.mu.Lock()
	// Восстановление закрепления: если флаговые дефолты не изменились с
	// прошлого запуска — база остаётся закреплённой (max по полям); если
	// изменились — оператор осознанно сдвинул базу, закрепление сбрасывается.
	p.flagBases = b
	if p.hasSavedPin && basesEqual(p.savedFlags, b) {
		b = maxBases(b, p.savedPinned)
	} else if p.hasSavedPin {
		p.hasSavedPin = false
		_ = os.Remove(p.basesPath)
	}
	p.bases = b
	p.mu.Unlock()
}

// PinBases — закрепление базы офлайн-инструментом (грид «Закрепить»):
// только ужесточение относительно текущей базы, закрепление persists
// в tune/tune-bases.json и переживает рестарт (пока флаги не изменились).
func (p *LiveProvider) PinBases(b Bases) {
	p.mu.Lock()
	flagBases := p.flagBases
	if basesEqual(flagBases, Bases{}) {
		flagBases = b // провайдер без движка: фиксируем базу как флаговую
	}
	p.bases = maxBases(p.bases, b)
	p.flagBases = flagBases
	_ = saveBasesPin(p.basesPath, basesPin{Pinned: p.bases, Flags: flagBases})
	p.hasSavedPin, p.savedPinned, p.savedFlags = true, p.bases, flagBases
	p.mu.Unlock()
}

// basesPin — файл закреплённой базы: закреплённые пороги + флаговые дефолты,
// поверх которых они закреплены (для распознавания смены флагов рестартом).
type basesPin struct {
	Pinned Bases `json:"pinned"`
	Flags  Bases `json:"flags"`
}

func loadBasesPin(path string) (pin basesPin, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return basesPin{}, false
	}
	if err := json.Unmarshal(b, &pin); err != nil {
		return basesPin{}, false
	}
	return pin, pin.Pinned.MinScore > 0 || pin.Pinned.RVOLMin > 0
}

func saveBasesPin(path string, pin basesPin) error {
	b, err := json.Marshal(pin)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func basesEqual(a, b Bases) bool {
	const eps = 1e-9
	return math.Abs(a.MinScore-b.MinScore) < eps && math.Abs(a.RVOLMin-b.RVOLMin) < eps && math.Abs(a.MinTurnover-b.MinTurnover) < eps
}

// maxBases — поразмерный максимум (закрепление может только ужесточать).
func maxBases(a, b Bases) Bases {
	out := a
	if b.MinScore > out.MinScore {
		out.MinScore = b.MinScore
	}
	if b.RVOLMin > out.RVOLMin {
		out.RVOLMin = b.RVOLMin
	}
	if b.MinTurnover > out.MinTurnover {
		out.MinTurnover = b.MinTurnover
	}
	return out
}

// NewLiveProvider открывает (или создаёт) состояние бандита: таблица
// data/tune/tune-live.json, журнал data/tune/param_journal.jsonl.
// seedBootstrap — перенести правила артефакта этапа 3 (tune-config.json) в
// начальные ступени, если файл есть.
func NewLiveProvider(dataDir, mode string, seedBootstrap bool) (*LiveProvider, error) {
	switch mode {
	case ModeOff, ModeObserve, ModeApply:
	default:
		return nil, fmt.Errorf("tune: недопустимый режим %q (off|observe|apply)", mode)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "tune"), 0o755); err != nil {
		return nil, err
	}
	p := &LiveProvider{
		mode:       mode,
		tblPath:    filepath.Join(dataDir, "tune", "tune-live.json"),
		ledgerPath: filepath.Join(dataDir, "tune", "trade_ledger.json"),
		basesPath:  filepath.Join(dataDir, "tune", "tune-bases.json"),
		stop:       make(chan struct{}),
	}
	tbl, err := loadLiveTable(p.tblPath)
	if err != nil {
		return nil, err
	}
	if tbl == nil {
		tbl = &LiveTable{Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}
	}
	tbl.Mode = mode
	p.tbl = tbl
	// Расширенная лестница гейтов: состав из сохранённого состояния (--tune-gates).
	p.gateLadder = buildGateLadder(tbl.GateLadder)
	// Роллинг-кривая самоокупаемости восстанавливается с диска: окно 20 торговых
	// дней не должно обнуляться при каждом рестарте движка.
	p.ledger = loadLedger(p.ledgerPath)
	// Закреплённая гридом база восстанавливается с диска; применяется только
	// если флаги запуска не изменились (сверка — в SetBases, который движок
	// и дашборд вызывают со своими флагами сразу после создания провайдера).
	if pin, ok := loadBasesPin(p.basesPath); ok {
		p.savedPinned, p.savedFlags, p.hasSavedPin = pin.Pinned, pin.Flags, true
	}
	// Авто-исцеление застоявшейся деградации: профиль в apply, а флаг деградации
	// висит с прошлого запуска (05.10.2026 — ложная «деградация» окна без
	// убытков, PF 0.00). Если текущее окно окупается — снимаем флаг сразу, не
	// заставляя оператора ждать кулдауна или щёлкать режим в интерфейсе.
	if p.mode == ModeApply && tbl.Sustain != nil && tbl.Sustain.Degraded {
		if m, _ := p.rollingMetrics(); sustainableNow(m) {
			tbl.Sustain.Degraded = false
			tbl.Sustain.Sustainable = true
			tbl.Sustain.Status = ModeApply
			tbl.Sustain.CooldownUntil = ""
			tbl.Sustain.Reason = "застарелая деградация снята на старте: текущее окно самоокупаемости зелёное"
			p.dirty = true
		}
	}
	if seedBootstrap {
		// Предпочитаем bootstrap по ГОДУ симуляции (--tune-sim-days 365), если он
		// построен: статистика ячеек на году надёжнее, чем на месяце живой истории.
		bootPath := filepath.Join(dataDir, "tune", "tune-config-sim.json")
		if _, err := os.Stat(bootPath); err != nil {
			bootPath = filepath.Join(dataDir, "tune", "tune-config.json")
		}
		if n := p.seedFromBootstrap(bootPath); n > 0 {
			p.dirty = true
		}
	}
	if p.jrnl, err = newJournalWriter(filepath.Join(dataDir, "tune", "param_journal.jsonl")); err != nil {
		return nil, err
	}
	p.wg.Add(1)
	go p.flusher()
	return p, nil
}

// Close останавливает фоновый сброс, сохраняет таблицу и закрывает журнал.
func (p *LiveProvider) Close() {
	p.closeOnce.Do(func() {
		close(p.stop)
		p.wg.Wait()
		p.mu.Lock()
		p.saveLocked()
		p.mu.Unlock()
		p.jrnl.Close()
	})
}

func (p *LiveProvider) flusher() {
	defer p.wg.Done()
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-tk.C:
			nowT := time.Now()
			p.mu.Lock()
			if p.dirty {
				p.dirty = false
				p.saveLocked()
			}
			// Переоценка запретов по TTL — без привязки к сделкам: запрещённая
			// ячейка сделок не порождает, maybeAct её никогда не увидит
			// («запрет-вампир», разбор 19.10.2026).
			if nowT.Sub(p.lastTTLSweep) >= ttlSweepInterval {
				p.lastTTLSweep = nowT
				p.relaxExpiredForbidden(nowT)
			}
			p.mu.Unlock()
		}
	}
}

func (p *LiveProvider) saveLocked() {
	p.tbl.Updated = time.Now().Format(time.RFC3339)
	data, err := json.MarshalIndent(p.tbl, "", "  ")
	if err != nil {
		return
	}
	tmp := p.tblPath + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, p.tblPath)
	}
}

// LoadTable — экспортированный загрузчик таблицы профиля (для метанаблюдателя
// и CLI; nil без ошибки, если файла нет).
func LoadTable(path string) (*LiveTable, error) {
	return loadLiveTable(path)
}

// SnapshotTable — копия текущей таблицы под мьютексом (для отчётов вне движка).
func (p *LiveProvider) SnapshotTable() *LiveTable {
	p.mu.Lock()
	defer p.mu.Unlock()
	cp := *p.tbl
	cp.Cells = copyStates(p.tbl.Cells)
	cp.Axes = copyStates(p.tbl.Axes)
	if p.tbl.Global != nil {
		g := *p.tbl.Global
		cp.Global = &g
	}
	return &cp
}

func loadLiveTable(path string) (*LiveTable, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t LiveTable
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("tune: %s: %w", path, err)
	}
	if t.Cells == nil {
		t.Cells = map[string]*CellState{}
	}
	if t.Axes == nil {
		t.Axes = map[string]*CellState{}
	}
	// Канарейка после рестарта начинается заново: кривые P/L в памяти, и
	// «недосмотренное» окно нельзя достраивать из половины сделок — это
	// исказило бы вердикт 4.3. Дни и статус кандидата сохраняются.
	if t.Candidate != nil && t.Candidate.Status == "shadow" {
		t.Candidate.Days = nil
		t.Candidate.LiveN, t.Candidate.AdaptN = 0, 0
	}
	return &t, nil
}

// seedFromBootstrap переносит правила артефакта этапа 3 в начальные ступени
// бандита (идемпотентно: только вверх). Каждое перенесённое правило — запись
// в журнале (source "bootstrap", status "seeded").
func (p *LiveProvider) seedFromBootstrap(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0 // артефакта нет — стартуем с нуля (легально)
	}
	var bt Table
	if json.Unmarshal(data, &bt) != nil {
		return 0 // формат не совпал — игнорируем, не падаем
	}
	n := 0
	seed := func(m map[string]CellPolicy, dst map[string]*CellState, label string) {
		for key, pol := range m {
			st := dst[key]
			if st == nil {
				st = &CellState{}
				dst[key] = st
			}
			cell := label + " " + key
			if pol.Forbidden && !st.Forbidden {
				st.Forbidden = true
				n++
				p.jrnl.log(JournalEntry{Ts: now(), Param: "запрет входа", New: 1, Cell: cell,
					Reason: "правило bootstrap (N=" + itoa(pol.N) + ", WR=" + pctStr(pol.N, pol.Wins) + ")", Source: "bootstrap", Status: "seeded"})
			}
			if pol.MinScoreAdd > 0 {
				steps := int(math.Round(pol.MinScoreAdd / StepMinScore))
				if steps > st.MinScoreSteps {
					old := float64(st.MinScoreSteps) * StepMinScore
					st.MinScoreSteps = steps
					n++
					p.jrnl.log(JournalEntry{Ts: now(), Param: "min-score-add", Old: old, New: float64(steps) * StepMinScore,
						Cell: cell, Reason: "правило bootstrap", Source: "bootstrap", Status: "seeded"})
				}
			}
			if pol.RVOLAdd > 0 {
				steps := int(math.Round(pol.RVOLAdd / StepRVOL))
				if steps > st.RVOLSteps {
					old := float64(st.RVOLSteps) * StepRVOL
					st.RVOLSteps = steps
					n++
					p.jrnl.log(JournalEntry{Ts: now(), Param: "rvol-add", Old: old, New: float64(steps) * StepRVOL,
						Cell: cell, Reason: "правило bootstrap", Source: "bootstrap", Status: "seeded"})
				}
			}
		}
	}
	seed(bt.Cells, p.tbl.Cells, "ячейка")
	seed(bt.Axes, p.tbl.Axes, "ось")
	return n
}

// ctxKeys — ключи иерархии контекста (тот же порядок, что в bootstrap policyFor).
func ctxKeys(c EntryCtx) []string {
	cell := Cell{Hour: c.Hour, Regime: c.Regime, Liquidity: LiquidityCluster(c.Turnover), Vol: VolCluster(c.Vol)}
	keys := []string{
		cell.String(),
	}
	// Ось тикера (правила грида самонастройки «Подобрать сейчас»): для каждой акции
	// свой порог балла входа. Пустой тикер — ось отсутствует (старые вызовы).
	if c.Ticker != "" {
		keys = append(keys, "тикер "+c.Ticker)
	}
	keys = append(keys,
		fmt.Sprintf("час %02d", c.Hour),
		// Ось «час+режим» (грид самонастройки): сочетание времени суток и режима рынка.
		fmt.Sprintf("%02dч %s", c.Hour, orNone(c.Regime)),
		"ликв "+cell.Liquidity,
		"режим "+orNone(c.Regime),
		"волат "+cell.Vol,
	)
	return keys
}

// Active возвращает активные пороги для контекста: глобальная базовая линия
// контура 2 (ночной sweep) + ПЕРВОЕ специфичное правило ячейки/оси по иерархии
// (аддитивно: ячейка ужесточает глобальную линию, никогда не ослабляет).
func (p *LiveProvider) Active(c EntryCtx) Thresholds {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.activeLocked(c)
}

// activeLocked — тело Active под уже взятым мьютексом (для внутренних
// вызовов из функций, которые держат блокировку сами).
func (p *LiveProvider) activeLocked(c EntryCtx) Thresholds {
	// off — выключено полностью: провайдер инертен и для ЖИВЫХ порогов, а не
	// только для новых изменений (maybeAct). Иначе сохранённые запреты/ужесточения
	// из прошлых прогонов apply продолжали бы резать входы даже при --auto-tune=off
	// (свинг-профиль 29.10.2026: off задан, но «ячейка контекста запрещена
	// самонастройкой» всё равно блокировала все входы). Дашборд при этом по-прежнему
	// показывает таблицу через SnapshotTable — отображение не затрагивается.
	if p.mode == ModeOff {
		return Thresholds{}
	}
	th := Thresholds{}
	if g := p.tbl.Global; g != nil && g.tightened() {
		th.MinScoreAdd = round2(float64(g.MinScoreSteps) * StepMinScore)
		th.RVOLAdd = round2(float64(g.RVOLSteps) * StepRVOL)
		th.TurnMult = turnMult(g.TurnSteps)
		th.Forbidden = g.Forbidden
	}
	// Ось «тикер X» — ИНДИВИДУАЛЬНАЯ настройка бумаги (stock-tune 14.10.2026,
	// «автонастройка должна быть индивидуальной для каждой акции»): паспорт
	// бумаги — свойство тикера, а не ячейки контекста, поэтому применяется
	// ВСЕГДА, аддитивно к контекстным правилам (клампы ниже не дают абсурда).
	if c.Ticker != "" {
		if st := p.tbl.Axes["тикер "+c.Ticker]; st != nil && st.tightened() {
			th.MinScoreAdd = round2(th.MinScoreAdd + float64(st.MinScoreSteps)*StepMinScore)
			th.RVOLAdd = round2(th.RVOLAdd + float64(st.RVOLSteps)*StepRVOL)
			if m := turnMult(st.TurnSteps); m > 1 {
				if th.TurnMult < 1 {
					th.TurnMult = 1
				}
				th.TurnMult = round2(th.TurnMult * m)
			}
			th.addGateThresholds(&st.Gates)
			// Запрет бумаги (stock-tune 15.10.2026): ось тикера с Forbidden
			// запрещает входы по этой бумаге целиком (tu.forbidden в decide).
			if st.Forbidden {
				th.Forbidden = true
			}
		}
	}
	for i, key := range ctxKeys(c) {
		if strings.HasPrefix(key, "тикер ") {
			continue // ось тикера применена выше (индивидуальная настройка бумаги)
		}
		var st *CellState
		if i == 0 {
			st = p.tbl.Cells[key]
		} else {
			st = p.tbl.Axes[key]
		}
		if !st.tightened() {
			continue
		}
		th.MinScoreAdd = round2(th.MinScoreAdd + float64(st.MinScoreSteps)*StepMinScore)
		th.RVOLAdd = round2(th.RVOLAdd + float64(st.RVOLSteps)*StepRVOL)
		if m := turnMult(st.TurnSteps); m > 1 {
			if th.TurnMult < 1 {
				th.TurnMult = 1
			}
			th.TurnMult = round2(th.TurnMult * m)
		}
		th.Forbidden = th.Forbidden || st.Forbidden
		// Расширенная лестница: накопленные добавки гейтов ячейки/оси суммируются
		// с глобальной линией (та несёт только базовую тройку).
		th.addGateThresholds(&st.Gates)
		break // первое специфичное правило — дальше иерархия не смотрится
	}
	// Клампы от абсурда: аддитивность (глобальная линия + ячейка + индивидуальная
	// ось тикера) не должна выйти за капы ступеней (T285, 27.10.2026: кап —
	// «жёсткий» максимум, лестница ужесточения доходит до него перед запретом).
	if th.MinScoreAdd > HardMinScoreAdd {
		th.MinScoreAdd = HardMinScoreAdd
	}
	if th.RVOLAdd > HardRVOLAdd {
		th.RVOLAdd = HardRVOLAdd
	}
	if th.TurnMult < 1 {
		th.TurnMult = 1
	}
	// Ослабление простоя (IdleRelax) применяется ПОСЛЕДНИМ: вычитается из
	// накопленных ужесточений, но не уводит пороги ниже жёстких полов.
	p.applyRelaxLocked(&th)
	return th
}

// addGateThresholds — суммирование добавок гейтов (глобальная линия + ячейка).
func (th *Thresholds) addGateThresholds(g *Thresholds) {
	th.CompositeGateSub = round2(th.CompositeGateSub + g.CompositeGateSub)
	th.ConflictSub = round2(th.ConflictSub + g.ConflictSub)
	th.BreadthAdd = round2(th.BreadthAdd + g.BreadthAdd)
	th.MaxVolSub = round2(th.MaxVolSub + g.MaxVolSub)
	th.PeakSub = round2(th.PeakSub + g.PeakSub)
	th.KnifeSub = round2(th.KnifeSub + g.KnifeSub)
	th.MinPriceMult *= or1(g.MinPriceMult)
	th.NoEntryAdd += g.NoEntryAdd
	th.EntriesDaySub += g.EntriesDaySub
	th.CooldownMult *= or1(g.CooldownMult)
	th.WeakRvolAdd = round2(th.WeakRvolAdd + g.WeakRvolAdd)
	th.WeakCompAdd = round2(th.WeakCompAdd + g.WeakCompAdd)
	th.AIMinCompAdd = round2(th.AIMinCompAdd + g.AIMinCompAdd)
	th.AIMinRvolAdd = round2(th.AIMinRvolAdd + g.AIMinRvolAdd)
	th.AIMaxVolSub = round2(th.AIMaxVolSub + g.AIMaxVolSub)
	th.AIConfirmAdd += g.AIConfirmAdd
	th.AIGateVetoSub += g.AIGateVetoSub
	th.StopVetoAdd = round2(th.StopVetoAdd + g.StopVetoAdd)
}

// or1 — множитель, пустое значение трактуется как 1 (без изменения).
func or1(x float64) float64 {
	if x <= 0 {
		return 1
	}
	return x
}

// round2 — округление добавок до 0.01 (устраняет накопление погрешности float
// при умножении ступеней: 6×0.05 → 0.30000000000000004).
func round2(x float64) float64 { return math.Round(x*100) / 100 }

func turnMult(steps int) float64 {
	m := 1.0
	for i := 0; i < steps; i++ {
		m *= StepTurnMult
		if m >= MaxTurnMult {
			return MaxTurnMult
		}
	}
	return m
}

// Observe учитывает исход закрытой сделки: статистика ячейки и всех осей +
// глобальный бенчмарк; затем проверка условий изменения для каждого состояния.
func (p *LiveProvider) Observe(c EntryCtx, o Outcome, nowT time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.globalN++
	if o.Win {
		p.globalWins++
	}
	keys := ctxKeys(c)
	states := make([]*CellState, len(keys))
	for i, key := range keys {
		m := p.tbl.Axes
		if i == 0 {
			m = p.tbl.Cells
		}
		st := m[key]
		if st == nil {
			st = &CellState{}
			m[key] = st
		}
		st.N++
		st.PnL += o.PnL
		g := o.grossOf()
		st.GrossSum += g
		st.GrossSq += g * g
		st.SinceChange++
		st.NoSignal = CellNoSignal(st.N, st.GrossSum, st.GrossSq)
		if o.Win {
			st.Wins++
		} else {
			st.RecentLosses = append(st.RecentLosses, o.TradeID)
			if len(st.RecentLosses) > 3 {
				st.RecentLosses = st.RecentLosses[len(st.RecentLosses)-3:]
			}
		}
		states[i] = st
	}
	// «За раз меняется один параметр» (раздел 2 ТЗ): не более одного изменения
	// на сделку — первое сработавшее состояние закрывает бандит-цикл.
	for i, st := range states {
		if p.maybeAct(st, keys[i], nowT) {
			break
		}
	}
	// Анти-качели контура ослабления: исход сделки при активном ослаблении
	// ведёт серию убытков (3 подряд → откат всех шагов + cooldown).
	if p.tbl.Relax != nil && len(p.tbl.Relax.Steps) > 0 {
		p.relaxFeedbackLocked(o.Win, nowT)
	}
	p.shadowStep(c, o, nowT)
}

// shadowStep — шаг канарейки: контрфактическая оценка кандидата контура 2 на
// живых сделках; после ShadowDays торговых дней — вердикт apply/reject.
func (p *LiveProvider) shadowStep(c EntryCtx, o Outcome, nowT time.Time) {
	sh := p.tbl.Candidate
	if sh == nil || sh.Status != "shadow" || p.mode != ModeApply {
		return
	}
	// Новый торговый день закрытий → окно канарейки растёт.
	day := nowT.Format("2006-01-02")
	found := false
	for _, d := range sh.Days {
		if d == day {
			found = true
			break
		}
	}
	if !found {
		sh.Days = append(sh.Days, day)
	}
	// Кривые P/L: живая — все сделки; адаптированная — только пропущенные
	// кандидатом (кандидат — чистое ужесточение, его сделки ⊆ живых).
	sh.livePnL = append(sh.livePnL, o.PnL)
	sh.LiveN++
	cand := &Candidate{MinScoreAdd: sh.MinScoreAdd, RVOLAdd: sh.RVOLAdd, TurnMult: sh.TurnMult}
	tr := trades.Trade{Score: c.Score, EntryRvol: c.RVOL, EntryTurnover: c.Turnover}
	if candidateAllows(p.bases, cand, tr) {
		sh.adaptPnL = append(sh.adaptPnL, o.PnL)
		sh.AdaptN++
	}
	if len(sh.Days) < ShadowDays {
		return
	}
	// — Вердикт канарейки (раздел 4.3 ТЗ: shadow стабильно лучше живого по
	// net P&L после издержек и не хуже по просадке; PF сравнивать нельзя, когда
	// у кандидата нет убытков в окне — PF=0 формально) —
	mb, mc := metricsFromPnL(sh.livePnL), metricsFromPnL(sh.adaptPnL)
	reason := fmt.Sprintf("shadow %d торг. дней: live N=%d P/L %+.0f₽ PF %.2f DD %.0f₽ | кандидат N=%d P/L %+.0f₽ PF %.2f DD %.0f₽",
		len(sh.Days), mb.N, mb.PnL, mb.PF, mb.MaxDD, mc.N, mc.PnL, mc.PF, mc.MaxDD)
	if mc.PnL >= mb.PnL && mc.MaxDD <= mb.MaxDD {
		// Применение: кандидат становится глобальной базовой линией (ступени);
		// текущее состояние уходит в цепочку версий.
		p.snapshotLocked("перед применением кандидата контура 2 (shadow)")
		g := &CellState{}
		g.MinScoreSteps = int(math.Round(sh.MinScoreAdd / StepMinScore))
		g.RVOLSteps = int(math.Round(sh.RVOLAdd / StepRVOL))
		for mult := sh.TurnMult; mult > 1.01; mult /= StepTurnMult {
			g.TurnSteps++
		}
		p.tbl.Global = g
		sh.Status = "applied"
		p.tbl.Version++
		p.dirty = true
		p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль контура 2 (глобальная линия)",
			New: 1, Cell: "глобально", Reason: reason + "; основание: night-sweep + walk-forward + shadow лучше живого",
			Source: "night-sweep", Version: p.tbl.Version, Status: "applied"})
	} else {
		sh.Status = "rejected"
		p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль контура 2 (глобальная линия)",
			Cell: "глобально", Reason: reason + "; кандидат отклонён канарейкой",
			Source: "night-sweep", Version: p.tbl.Version, Status: "rejected"})
	}
}

// metricsFromPnL — метрики по кривой P/L сделок (в порядке закрытия).
func metricsFromPnL(pnls []float64) Metrics {
	m := Metrics{N: len(pnls)}
	eq, peak, winSum, lossSum := 0.0, 0.0, 0.0, 0.0
	for _, v := range pnls {
		m.PnL += v
		if v >= 0 {
			m.Wins++
			winSum += v
		} else {
			lossSum -= v
		}
		eq += v
		if eq > peak {
			peak = eq
		}
		if peak-eq > m.MaxDD {
			m.MaxDD = peak - eq
		}
	}
	if lossSum > 0 {
		m.PF = winSum / lossSum
	}
	return m
}

// ProposeCandidate — предложить кандидата контура 2 в shadow-канарейку
// (вызывает ночная горутина после успешного walk-forward гейта; ошибку возвращает,
// если кандидат не прошёл гейт или уже едет другой кандидат).
func (p *LiveProvider) ProposeCandidate(c *Candidate, nowT time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c == nil {
		return fmt.Errorf("tune: пустой кандидат")
	}
	if !c.WFOk {
		p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль контура 2 (глобальная линия)",
			Cell: "глобально", Reason: fmt.Sprintf("отклонён walk-forward: %s", c.String(p.bases)),
			Source: "night-sweep", Version: p.tbl.Version, Status: "rejected"})
		return fmt.Errorf("tune: кандидат не прошёл walk-forward (худшее OOS-окно %+.0f₽)", c.WorstFoldDelta)
	}
	if p.tbl.Candidate != nil && p.tbl.Candidate.Status == "shadow" {
		return fmt.Errorf("tune: кандидат уже на канарейке с %s", p.tbl.Candidate.Started)
	}
	p.tbl.Candidate = &ShadowState{
		MinScoreAdd: c.MinScoreAdd, RVOLAdd: c.RVOLAdd, TurnMult: c.TurnMult,
		Source: c.Source, Started: nowT.Format(time.RFC3339), Status: "shadow",
	}
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль контура 2 (глобальная линия)",
		Cell: "глобально", Reason: fmt.Sprintf("кандидат на канарейку (%d торг. дней): %s", ShadowDays, c.String(p.bases)),
		Source: "night-sweep", Version: p.tbl.Version, Status: "proposed"})
	return nil
}

// maybeAct — бандит-решение по одному состоянию: ужесточение на один ранг при
// UCB ниже бенчмарка, ослабление на один ранг по TTL. В observe — только
// предложение в журнал. Возвращает true, если состояние ИЗМЕНИЛОСЬ (apply).
func (p *LiveProvider) maybeAct(st *CellState, key string, nowT time.Time) bool {
	if p.mode == ModeOff {
		return false // off — выключено: ни изменений, ни предложений (только статистика)
	}
	if st.N < MinCellN {
		return false
	}
	// Мораторий (фаза 5, 07.10.2026): новое правило входа принимается только на
	// ≥ EvidenceMinTrades сделках и агрегатной статистике (t-оценка брутто-исходов),
	// а не на единичном инциденте. Сделок меньше минимума — правило НЕ принимается
	// и помечается «недостаточно данных» в журнале.
	if st.N < EvidenceMinTrades {
		if p.mode == ModeApply && st.LastChange == "" {
			p.record(st, key, "мораторий", 0, 0,
				fmt.Sprintf("недостаточно данных: N=%d < %d — правило не принимается (фаза 5: агрегат, не инцидент)", st.N, EvidenceMinTrades),
				nowT, false)
		}
		return false
	}
	lastChange := parseOr(st.LastChange, time.Time{})
	since := nowT.Sub(lastChange)
	if st.LastChange != "" && (since < ObsWindow || st.SinceChange < MinTradesObs) {
		return false // окно наблюдения: атрибуция предыдущего изменения не завершена
	}
	ucb := WilsonUCB(st.Wins, st.N)
	benchmark := 0.0
	if p.globalN > 0 {
		benchmark = float64(p.globalWins) / float64(p.globalN)
	}
	reason := fmt.Sprintf("N=%d WR=%.0f%% UCB=%.2f < бенчмарк %.0f%%; доказательства: %s",
		st.N, 100*float64(st.Wins)/float64(st.N), ucb, 100*benchmark, strings.Join(st.RecentLosses, ", "))
	if ucb < benchmark {
		if p.mode == ModeApply {
			// Снапшот ДО мутации: в цепочку версий уходит состояние, к которому
			// возможен откат (иначе откат вернул бы уже изменённый профиль).
			p.snapshotLocked(fmt.Sprintf("перед ужесточением [%s]", key))
			if param, old, newv, ok := p.tighten(st); ok {
				p.record(st, key, param, old, newv, reason, nowT, true)
				return true
			}
			return false
		}
		// observe: пороги не трогаем — считаем, что было бы, на КОПИИ состояния.
		snap := *st
		if param, old, newv, ok := p.tighten(&snap); ok {
			p.propose(st, key, param, old, newv, reason, nowT)
		}
		return false
	}
	// Ослабление по «времени жизни»: долго без нового ужесточения — рынок
	// сместился, отпускаем один ранг. Полный запрет ячейки живёт КОРОЧЕ
	// (RelaxForbiddenAfterDays): переоценивается ежедневно, а не раз в неделю.
	lastTighten := parseOr(st.LastTighten, time.Time{})
	ttlDays := RelaxAfterDays
	if st.Forbidden {
		ttlDays = RelaxForbiddenAfterDays
	}
	if st.tightened() && !lastTighten.IsZero() && nowT.Sub(lastTighten) > time.Duration(ttlDays)*24*time.Hour {
		reasonRelax := fmt.Sprintf("TTL %d дн. без ужесточения (N=%d WR=%.0f%%) — ослабление", ttlDays, st.N, 100*float64(st.Wins)/float64(st.N))
		if p.mode == ModeApply {
			p.snapshotLocked(fmt.Sprintf("перед ослаблением [%s]", key))
			if param, old, newv, ok := p.relax(st); ok {
				p.record(st, key, param, old, newv, reasonRelax, nowT, false)
				return true
			}
			return false
		}
		snap := *st
		if param, old, newv, ok := p.relax(&snap); ok {
			p.propose(st, key, param, old, newv, reasonRelax, nowT)
		}
	}
	return false
}

// tighten — один ранг вверх по лестнице (первый не на максимуме). Порядок:
// базовая тройка порогов → расширенные ступени гейтов (--tune-gates) → запрет ячейки.
func (p *LiveProvider) tighten(st *CellState) (param string, old, newv float64, ok bool) {
	switch {
	case round2(float64(st.MinScoreSteps)*StepMinScore) < MaxMinScoreAdd:
		old = round2(float64(st.MinScoreSteps) * StepMinScore)
		st.MinScoreSteps++
		newv = round2(float64(st.MinScoreSteps) * StepMinScore)
		return "min-score-add", old, newv, true
	case round2(float64(st.RVOLSteps)*StepRVOL) < MaxRVOLAdd:
		old = round2(float64(st.RVOLSteps) * StepRVOL)
		st.RVOLSteps++
		newv = round2(float64(st.RVOLSteps) * StepRVOL)
		return "rvol-add", old, newv, true
	case turnMult(st.TurnSteps) < MaxTurnMult:
		old := turnMult(st.TurnSteps)
		st.TurnSteps++
		return "turnover-mult", old, turnMult(st.TurnSteps), true
	case len(p.gateLadder) > 0 && !gatesMaxed(p.gateLadder, st):
		return tightenGates(p.gateLadder, st)
	// «Жёсткие» ступени порогов (T285, 27.10.2026) — перед полным запретом:
	// ужесточаем пороги дальше мягкого капа, полный бан — только после них.
	case round2(float64(st.MinScoreSteps)*StepMinScore) < HardMinScoreAdd:
		old = round2(float64(st.MinScoreSteps) * StepMinScore)
		st.MinScoreSteps++
		newv = round2(float64(st.MinScoreSteps) * StepMinScore)
		return "min-score-add (жёсткая)", old, newv, true
	case round2(float64(st.RVOLSteps)*StepRVOL) < HardRVOLAdd:
		old = round2(float64(st.RVOLSteps) * StepRVOL)
		st.RVOLSteps++
		newv = round2(float64(st.RVOLSteps) * StepRVOL)
		return "rvol-add (жёсткая)", old, newv, true
	case !st.Forbidden:
		st.Forbidden = true
		return "запрет входа", 0, 1, true
	default:
		return "", 0, 0, false // дно лестницы
	}
}

// relax — один ранг вниз (обратный порядок).
func (p *LiveProvider) relax(st *CellState) (param string, old, newv float64, ok bool) {
	switch {
	case st.Forbidden:
		st.Forbidden = false
		return "запрет входа", 1, 0, true
	// Зеркало «жёстких» ступеней (T285, 27.10.2026): после снятия запрета
	// unwind идёт с жёстких ступеней (обратный порядок лестницы tighten).
	case round2(float64(st.RVOLSteps)*StepRVOL) > MaxRVOLAdd+1e-9:
		old := round2(float64(st.RVOLSteps) * StepRVOL)
		st.RVOLSteps--
		newv := round2(float64(st.RVOLSteps) * StepRVOL)
		return "rvol-add (жёсткая)", old, newv, true
	case round2(float64(st.MinScoreSteps)*StepMinScore) > MaxMinScoreAdd+1e-9:
		old := round2(float64(st.MinScoreSteps) * StepMinScore)
		st.MinScoreSteps--
		newv := round2(float64(st.MinScoreSteps) * StepMinScore)
		return "min-score-add (жёсткая)", old, newv, true
	case len(p.gateLadder) > 0 && st.ExtraSteps > 0:
		return relaxGates(p.gateLadder, st)
	case st.TurnSteps > 0:
		old := turnMult(st.TurnSteps)
		st.TurnSteps--
		return "turnover-mult", old, turnMult(st.TurnSteps), true
	case st.RVOLSteps > 0:
		old := round2(float64(st.RVOLSteps) * StepRVOL)
		st.RVOLSteps--
		newv := round2(float64(st.RVOLSteps) * StepRVOL)
		return "rvol-add", old, newv, true
	case st.MinScoreSteps > 0:
		old := round2(float64(st.MinScoreSteps) * StepMinScore)
		st.MinScoreSteps--
		newv := round2(float64(st.MinScoreSteps) * StepMinScore)
		return "min-score-add", old, newv, true
	default:
		return "", 0, 0, false
	}
}

// record фиксирует ПРИМЕНЁННОЕ изменение (apply): в состояние (+версия, dirty).
// Перед применением текущее состояние уходит в цепочку версий (rollback, 4.4).
func (p *LiveProvider) record(st *CellState, key, param string, old, newv float64, reason string, nowT time.Time, tighten bool) {
	ts := nowT.Format(time.RFC3339)
	st.LastChange = ts
	st.SinceChange = 0
	if tighten {
		st.LastTighten = ts
	}
	p.tbl.Version++
	p.tbl.Updated = ts
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: ts, Param: param, Old: old, New: newv, Cell: key,
		Reason: reason, Source: "бандит", Version: p.tbl.Version, Status: "applied"})
}

// propose — предложение изменения в observe-режиме (состояние не трогается,
// кроме анти-спам метки LastProposed); статус "proposed" в журнале.
func (p *LiveProvider) propose(st *CellState, key, param string, old, newv float64, reason string, nowT time.Time) {
	ts := nowT.Format(time.RFC3339)
	if st.LastProposed != "" && nowT.Sub(parseOr(st.LastProposed, time.Time{})) < ObsWindow {
		return
	}
	st.LastProposed = ts
	p.jrnl.log(JournalEntry{Ts: ts, Param: param, Old: old, New: newv, Cell: key,
		Reason: reason, Source: "бандит", Version: p.tbl.Version, Status: "proposed"})
}

// SetMode — горячее переключение режима (off|observe|apply) из интерфейса
// без рестарта: в журнал пишется запись с источником "ui". Переключение в apply
// активирует корректировки немедленно (Active читает состояние под мьютексом)
// и снимает застарелую деградацию самоокупаемости: ручное включение apply —
// осознанное решение оператора, а окно самоокупаемости само докажет обратное
// при следующей сделке (05.10.2026: после фикса «PF 0.00 у окна без убытков»
// профиль зависал в observe до конца кулдауна, хотя метрики были зелёные).
func (p *LiveProvider) SetMode(mode string) error {
	switch mode {
	case ModeOff, ModeObserve, ModeApply:
	default:
		return fmt.Errorf("tune: недопустимый режим %q (off|observe|apply)", mode)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode == mode {
		return nil
	}
	old := p.mode
	p.mode = mode
	p.tbl.Mode = mode
	if mode == ModeApply && p.tbl.Sustain != nil && p.tbl.Sustain.Degraded {
		p.tbl.Sustain.Degraded = false
		p.tbl.Sustain.Sustainable = true
		p.tbl.Sustain.Status = ModeApply
		p.tbl.Sustain.CooldownUntil = ""
		p.tbl.Sustain.Reason = "деградация снята ручным включением apply из интерфейса — окно самоокупаемости переоткрывается"
	}
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: now(), Param: "режим самонастройки", Cell: "глобально",
		Reason: fmt.Sprintf("переключение %s → %s из интерфейса (dashboard /auto-tune)", old, mode),
		Source: "ui", Version: p.tbl.Version, Status: "applied"})
	return nil
}

// Mode — текущий режим контура (для UI и ночной горутины).
func (p *LiveProvider) Mode() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mode
}

// Rolling — роллинг-метрики самоокупаемости и средний R (для страницы
// /auto-tune; окно 20 торговых дней по закрытым сделкам).
func (p *LiveProvider) Rolling() (Metrics, float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rollingMetrics()
}

// Bases — флаговые дефолты, переданные движком (для офлайн-инструментов UI).
func (p *LiveProvider) Bases() Bases {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bases
}

// RollbackLast — откат последнего применённого пакета корректировок (кнопка
// Rollback в UI). Возвращает false, если откатывать нечего.
func (p *LiveProvider) RollbackLast(reason string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rollbackLocked(time.Now(), reason)
}

// Version — версия активного профиля (в сделки: trades.Trade.ProfileVersion).
func (p *LiveProvider) Version() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode == ModeObserve {
		return "observe"
	}
	return fmt.Sprintf("t%d", p.tbl.Version)
}

func parseOr(s string, def time.Time) time.Time {
	if s == "" {
		return def
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return def
	}
	return t
}

func now() string { return time.Now().Format(time.RFC3339) }

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func pctStr(n, wins int) string {
	if n == 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(wins)/float64(n))
}

// WilsonUCB — верхняя граница 95% доверительного интервала биномиального
// винрейта (Уилсон). N=0 → 0 (нет данных — ничего не доказано).
func WilsonUCB(wins, n int) float64 {
	if n == 0 {
		return 0
	}
	z := z95
	p := float64(wins) / float64(n)
	nn := float64(n)
	den := 1 + z*z/nn
	center := p + z*z/(2*nn)
	rad := z * math.Sqrt(p*(1-p)/nn+z*z/(4*nn*nn))
	return (center + rad) / den
}

// BlockedAxes — тикер → причина запрета входов: оси «тикер X» с Forbidden
// (самонастройка/поведение). Для API ИИ-агента: агент не торгует запрещённое.
func (p *LiveProvider) BlockedAxes() map[string]string {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]string{}
	for key, st := range p.tbl.Axes {
		if st == nil || !st.Forbidden {
			continue
		}
		// Ключ оси «тикер X» — выбираем имя тикера после маркера.
		if i := strings.Index(key, "тикер "); i >= 0 {
			out[strings.TrimSpace(key[i+len("тикер "):])] = "запрет самонастройки: " + key
		}
	}
	return out
}
