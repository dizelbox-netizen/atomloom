// Contextual trading research diagnostics. Unique admitted financial outcomes
// supply the entry snapshot and rebuild all counters, including the benchmark.
// Cached aggregates and legacy numeric observations are not training authority.
// Wilson scores and TTL propose research hypotheses; neither counts nor a
// positive diagnostic can release a strategy or change execution restrictions.
// Risk limits remain outside this research ladder. Entry safety holds survive
// tuning-mode changes. The legacy apply name does not authorize publication.
//
// Active reads an in-memory policy. Durable research-proposal writes currently
// share the provider lock; isolating that I/O remains a release requirement.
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

	"tradertip/internal/durablefile"
	"tradertip/internal/simarchive"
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

// EvidenceMinTrades is a minimum size for a diagnostic hypothesis, not proof
// of independence, walk-forward validation, or statistical trading advantage.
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
	StopVetoAdd      float64 // deprecated serialized field, ignored by execution
}

// Outcome — исход закрытой сделки.
type Outcome struct {
	TradeID string
	PnL     float64
	Win     bool
	// Notional is checked against the admitted financial outcome. It never
	// supplies an estimated commission or another training observation.
	Notional float64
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

// FinancialTradeReporter receives the provenance that the numeric Report
// method cannot verify. Retrying the same confirmed outcome must be idempotent.
type FinancialTradeReporter interface {
	ReportTrade(trades.Trade, time.Time) error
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
	// Legacy JSON names: sum/squared sum of PnL + recorded broker commission.
	// Spread/slippage in fill prices remain included. These are diagnostics.
	GrossSum     float64  `json:"grossSum,omitempty"`
	GrossSq      float64  `json:"grossSq,omitempty"`
	NoSignal     bool     `json:"noSignal,omitempty"`     // legacy cache only; derived views keep false
	SinceChange  int      `json:"sinceChange,omitempty"`  // сделок с последнего изменения
	RecentLosses []string `json:"recentLosses,omitempty"` // сделки-доказательства (до 3)

	LastChange       string `json:"lastChange,omitempty"`   // последнее изменение (любое)
	LastTighten      string `json:"lastTighten,omitempty"`  // последнее УЖЕСТОЧЕНИЕ (для TTL)
	LastProposed     string `json:"lastProposed,omitempty"` // анти-спам предложений в observe
	LastInsufficient string `json:"lastInsufficient,omitempty"`

	// StockSrc preserves legacy origin metadata; it authorizes neither
	// replacement nor removal of restrictions.

	StockSrc bool `json:"stockSrc,omitempty"`
}

// MinSignalN — минимум наблюдений для t-оценки «нет сигнала» (фаза 2):
// ниже — выборка мала, метка не ставится («недостаточно данных»).
const MinSignalN = 10

// CellNoSignal retains a legacy arithmetic heuristic for diagnostic callers.
// It assumes independent samples and is not used to certify online signals.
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
	return s != nil && (s.Forbidden || s.MinScoreSteps != 0 || s.RVOLSteps != 0 || s.TurnSteps != 0 || thresholdAdjustmentsPresent(s.Gates))
}

// LiveTable — состояние бандита (JSON-артефакт data/tune/tune-live.json).
type LiveTable struct {
	BanditEvidence *BanditEvidence       `json:"banditEvidence,omitempty"`
	SchemaVersion  int                   `json:"schemaVersion"`
	LedgerSHA256   string                `json:"ledgerSHA256,omitempty"`
	EntryHold      *EntryHoldState       `json:"entryHold,omitempty"`
	PolicyReview   *PolicyReview         `json:"policyReview,omitempty"`
	Version        int                   `json:"version"` // растёт с каждым применённым изменением
	Updated        string                `json:"updated"`
	Mode           string                `json:"mode"`
	Cells          map[string]*CellState `json:"cells"` // полные ячейки (ключ Cell.String())
	Axes           map[string]*CellState `json:"axes"`  // оси: "час 10", "режим боковик", "ликв …", "волат …"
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
	MinScoreAdd float64            `json:"minScoreAdd"`
	RVOLAdd     float64            `json:"rvolAdd"`
	TurnMult    float64            `json:"turnMult"`
	Source      string             `json:"source"`
	Started     string             `json:"started"`
	Status      string             `json:"status"` // shadow | review_required | rejected; legacy applied is not validation
	Reason      string             `json:"reason,omitempty"`
	Evidence    HistoricalEvidence `json:"evidence"`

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
	entryHoldErr        error
	mu                  sync.Mutex
	mode                string
	tbl                 *LiveTable
	tblPath             string
	ledgerPath          string // файл роллинг-кривой сделок (переживает рестарт движка)
	jrnl                *journalWriter
	bases               Bases      // флаговые дефолты движка (для фильтра кандидата контура 2)
	expectedPF          float64    // офлайн-ожидание PF (для decay, 4.4)
	ledger              []tradeRec // роллинг-кривая закрытых сделок (4.1, в памяти)
	unverifiedLedger    string
	globalN, globalWins int
	banditByID          map[string]trades.Trade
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
func (p *LiveProvider) SetBases(b Bases) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validBases(b) {
		p.learningHoldLocked("invalid flag bases require configuration review")
		return fmt.Errorf("tune: invalid flag bases")
	}
	p.flagBases = b
	if p.hasSavedPin {
		b = maxBases(b, p.savedPinned)
		if !basesEqual(p.savedFlags, p.flagBases) {
			p.learningHoldLocked("flag bases differ from retained pin; independent policy review required")
		}
	}
	p.bases = b
	return nil
}

// PinBases retains the old interface as a research proposal. It never changes
// execution defaults, writes tune-bases.json, or self-authorizes a release.
func (p *LiveProvider) PinBases(b Bases) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validBases(b) {
		return fmt.Errorf("tune: invalid proposed bases")
	}
	_, err := p.proposePolicyLocked("pinned-bases", struct{ Requested, Monotone Bases }{b, maxBases(p.bases, b)}, time.Now())
	return err
}

// basesPin — файл закреплённой базы: закреплённые пороги + флаговые дефолты,
// поверх которых они закреплены (для распознавания смены флагов рестартом).
type basesPin struct {
	Pinned Bases `json:"pinned"`
	Flags  Bases `json:"flags"`
}

func loadBasesPin(path string) (pin basesPin, ok bool, err error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return pin, false, nil
	}
	if err != nil {
		return pin, false, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(b, &fields); err != nil {
		return pin, false, fmt.Errorf("invalid pinned bases: %w", err)
	}
	if len(fields) != 2 || fields["pinned"] == nil || fields["flags"] == nil || string(fields["pinned"]) == "null" || string(fields["flags"]) == "null" {
		return pin, false, fmt.Errorf("incomplete pinned bases")
	}
	if err = json.Unmarshal(b, &pin); err != nil {
		return pin, false, err
	}
	if !validBases(pin.Pinned) || !validBases(pin.Flags) || pin.Pinned.MinScore < pin.Flags.MinScore || pin.Pinned.RVOLMin < pin.Flags.RVOLMin || pin.Pinned.MinTurnover < pin.Flags.MinTurnover || basesEqual(pin.Pinned, Bases{}) {
		return pin, false, fmt.Errorf("invalid or risk-relaxing pinned bases")
	}
	return pin, true, nil
}

func saveBasesPin(path string, pin basesPin) error {
	if !validBases(pin.Pinned) || !validBases(pin.Flags) {
		return fmt.Errorf("invalid bases pin")
	}
	b, err := json.Marshal(pin)
	if err != nil {
		return err
	}
	return durablefile.Write(path, b, 0600)
}

func validBases(b Bases) bool {
	for _, v := range []float64{b.MinScore, b.RVOLMin, b.MinTurnover} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return false
		}
	}
	return true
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
		tbl = &LiveTable{SchemaVersion: PolicyStateSchema, Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}
	}
	tbl.Mode = mode
	p.tbl = tbl
	marker, err := readEntryHold(p.entryHoldPath())
	if err != nil {
		return nil, fmt.Errorf("entry hold unavailable: %w", err)
	}
	if marker != nil {
		tbl.EntryHold = marker
	}
	// Расширенная лестница гейтов: состав из сохранённого состояния (--tune-gates).
	p.gateLadder = buildGateLadder(tbl.GateLadder)
	// Роллинг-кривая самоокупаемости восстанавливается с диска: окно 20 торговых
	// дней не должно обнуляться при каждом рестарте движка.
	p.ledger, p.unverifiedLedger, err = readLearningLedger(p.ledgerPath)
	if err != nil {
		return nil, err
	}
	if len(p.ledger) > 0 || tbl.LedgerSHA256 != "" {
		digest, err := p.learningLedgerFingerprintLocked()
		if err != nil {
			return nil, err
		}
		if tbl.LedgerSHA256 != digest {
			p.learningHoldLocked("financial history and policy checkpoint require reconciliation")
		}
	}
	if p.unverifiedLedger != "" {
		p.learningHoldLocked("legacy performance ledger requires current execution-source reconciliation")
	}
	if info, statErr := os.Stat(p.ledgerPath + ".rejections.jsonl"); statErr == nil && info.Size() > 0 {
		p.learningHoldLocked("rejected learning outcomes require explicit review")
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return nil, statErr
	}
	// Закреплённая гридом база восстанавливается с диска; применяется только
	// если флаги запуска не изменились (сверка — в SetBases, который движок
	// и дашборд вызывают со своими флагами сразу после создания провайдера).
	if pin, ok, err := loadBasesPin(p.basesPath); err != nil {
		return nil, err
	} else if ok {
		p.savedPinned, p.savedFlags, p.hasSavedPin = pin.Pinned, pin.Flags, true
		p.bases, p.flagBases = maxBases(pin.Pinned, pin.Flags), pin.Flags
	}
	// A restart is not independent validation of a degraded strategy.
	if p.mode == ModeApply && tbl.Sustain != nil && tbl.Sustain.Degraded {
		p.mode, tbl.Mode = ModeObserve, ModeObserve
		tbl.Sustain.Status = ModeObserve
		p.dirty = true
	}
	if tbl.EntryHold != nil || (tbl.Sustain != nil && tbl.Sustain.Degraded) {
		reason := p.entryBlockReasonLocked()
		if err := p.recordEntryHoldLocked(reason); err != nil {
			return nil, fmt.Errorf("entry hold persistence: %w", err)
		}
	}
	if p.entryHoldErr != nil {
		return nil, p.entryHoldErr
	}
	if err := p.restoreBanditViewLocked(); err != nil {
		return nil, fmt.Errorf("bandit evidence restore: %w", err)
	}
	if p.jrnl, err = newJournalWriter(filepath.Join(dataDir, "tune", "param_journal.jsonl")); err != nil {
		return nil, err
	}
	if seedBootstrap {
		p.reviewSimulationBootstrap(dataDir)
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
				p.dirty = p.saveLocked() != nil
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

func (p *LiveProvider) saveLocked() error {
	p.tbl.SchemaVersion = PolicyStateSchema
	p.tbl.Updated = time.Now().Format(time.RFC3339)
	if err := validatePolicyTable(p.tbl); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p.tbl, "", "  ")
	if err != nil {
		return err
	}
	return durablefile.Write(p.tblPath, data, 0600)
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
	cp.BanditEvidence = cloneBanditEvidence(p.tbl.BanditEvidence)
	if p.tbl.EntryHold != nil {
		hold := *p.tbl.EntryHold
		cp.EntryHold = &hold
	}
	cp.Versions = make([]ProfileSnapshot, len(p.tbl.Versions))
	for i, v := range p.tbl.Versions {
		cp.Versions[i] = cloneProfileSnapshot(v)
	}

	if p.tbl.Relax != nil {
		r := *p.tbl.Relax
		r.Steps = append([]RelaxStep(nil), r.Steps...)
		r.ProposedSteps = append([]RelaxStep(nil), r.ProposedSteps...)
		cp.Relax = &r
	}
	if p.tbl.Candidate != nil {
		c := *p.tbl.Candidate
		c.Evidence = copyHistoricalEvidence(c.Evidence)
		c.Days = append([]string(nil), c.Days...)
		c.livePnL, c.adaptPnL = nil, nil
		cp.Candidate = &c
	}
	if p.tbl.Sustain != nil {
		sustain := *p.tbl.Sustain
		cp.Sustain = &sustain
	}
	if p.tbl.PolicyReview != nil {
		r := *p.tbl.PolicyReview
		cp.PolicyReview = &r
	}
	cp.Cells = copyStates(p.tbl.Cells)
	cp.Axes = copyStates(p.tbl.Axes)
	cp.Global = cloneCell(p.tbl.Global)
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
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil || fields["version"] == nil || string(fields["version"]) == "null" || fields["cells"] == nil || string(fields["cells"]) == "null" || fields["axes"] == nil || string(fields["axes"]) == "null" || string(fields["schemaVersion"]) == "null" {
		return nil, fmt.Errorf("tune: missing or invalid policy version in %s", path)
	}
	var t LiveTable
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("tune: %s: %w", path, err)
	}
	if err := validatePolicyTable(&t); err != nil {
		return nil, fmt.Errorf("tune: %s: %w", path, err)
	}
	t.SchemaVersion = PolicyStateSchema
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

// seedFromBootstrap retains the legacy entry point but records a review
// decision: historical proposals cannot seed active rules without a release.
func (p *LiveProvider) seedFromBootstrap(path string) int {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	p.reviewBootstrapBytes(data, err, "")
	return 0
}

func (p *LiveProvider) reviewSimulationBootstrap(dataDir string) {
	snapshot, err := simarchive.Read(dataDir)
	if err != nil {
		p.reviewBootstrapBytes(nil, err, "simulation selection unavailable")
		return
	}
	if snapshot != nil {
		p.reviewBootstrapBytes(snapshot.Files["bootstrap.json"], nil, "simulation report "+snapshot.Reference.SHA256)
		return
	}
	bootPath := filepath.Join(dataDir, "tune", "tune-config-sim.json")
	if _, err := os.Lstat(bootPath); os.IsNotExist(err) {
		bootPath = filepath.Join(dataDir, "tune", "tune-config.json")
	}
	p.seedFromBootstrap(bootPath)
}

func (p *LiveProvider) reviewBootstrapBytes(data []byte, err error, source string) {
	reason := "bootstrap is a historical proposal, not an independently validated release"
	if err != nil {
		reason = "bootstrap unreadable: " + err.Error()
	} else {
		var bt Table
		if err := json.Unmarshal(data, &bt); err != nil {
			reason = "bootstrap malformed: " + err.Error()
		}
	}
	if source != "" {
		reason = source + ": " + reason
	}
	// Even a legacy self-declared status=applied is not a release certificate.
	// Preserve the file and every existing restriction; never seed a new rule.
	p.jrnl.log(JournalEntry{Ts: now(), Param: "bootstrap review", Cell: "global",
		Reason: reason, Source: "bootstrap", Version: p.tbl.Version, Status: "review_required"})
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
	if p.entryBlockReasonLocked() != "" {
		return Thresholds{Forbidden: true}
	}
	if p.mode == ModeOff {
		return Thresholds{}
	}
	th, err := resolvePolicyThresholds(p.tbl, c)
	if err != nil {
		p.learningHoldLocked("invalid execution policy composition: " + err.Error())
		return Thresholds{Forbidden: true}
	}
	return th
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

// Observe is a compatibility assertion, not a second source of observations.
// ReportTrade alone admits unique outcomes and derives their entry context.
func (p *LiveProvider) Observe(c EntryCtx, o Outcome, nowT time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	tr, ok := p.banditByID[o.TradeID]
	expected, reason := banditContextOf(tr)
	exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
	if !ok || reason != "" || nowT.IsZero() || nowT.Before(exit) || c != expected || o != banditSourceOutcomeFromTrade(tr) {
		p.learningHoldLocked("bandit observation does not match admitted financial identity and entry snapshot")
	}
}

// shadowStep collects diagnostic outcomes; a completed window can only
// require review or reject a candidate, never change a trading profile.
func (p *LiveProvider) shadowStep(c EntryCtx, o Outcome, nowT time.Time) {
	sh := p.tbl.Candidate
	if sh == nil || sh.Status != "shadow" || p.mode == ModeOff {
		return
	}
	day := nowT.In(moscow).Format("2006-01-02")
	// A one-day window is complete only when the next day's observation arrives,
	// not on the first closed trade. The incoming outcome is not part of it.
	if len(sh.Days) >= ShadowDays && day > sh.Days[len(sh.Days)-1] {
		mb, mc := metricsFromPnL(sh.livePnL), metricsFromPnL(sh.adaptPnL)
		sh.Reason = fmt.Sprintf("diagnostic closed-trade subset: completed days %d, base N=%d P/L %+.2f DD %.2f; candidate N=%d P/L %+.2f DD %.2f; independent portfolio validation and release required",
			len(sh.Days), mb.N, mb.PnL, mb.MaxDD, mc.N, mc.PnL, mc.MaxDD)
		sh.Status = "rejected"
		if mc.PnL >= mb.PnL && mc.MaxDD <= mb.MaxDD {
			sh.Status = "review_required"
		}
		// No Global, Cells, Axes, Versions or trading-mode mutation here, including
		// for candidates restored from an older version without evidence metadata.
		p.dirty = true
		p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "candidate diagnostic", Cell: "global",
			Reason: sh.Reason, Source: "night-sweep", Version: p.tbl.Version, Status: sh.Status})
		return
	}
	if len(sh.Days) > 0 && day < sh.Days[len(sh.Days)-1] {
		return
	}
	if math.IsNaN(o.PnL) || math.IsInf(o.PnL, 0) {
		sh.Status, sh.Reason = "rejected", "non-finite shadow outcome"
		p.dirty = true
		return
	}
	if len(sh.Days) == 0 || day != sh.Days[len(sh.Days)-1] {
		sh.Days = append(sh.Days, day)
	}
	sh.livePnL = append(sh.livePnL, o.PnL)
	sh.LiveN++
	cand := &Candidate{MinScoreAdd: sh.MinScoreAdd, RVOLAdd: sh.RVOLAdd, TurnMult: sh.TurnMult}
	tr := trades.Trade{Score: c.Score, EntryRvol: c.RVOL, EntryTurnover: c.Turnover}
	if candidateAllows(p.bases, cand, tr) {
		sh.adaptPnL = append(sh.adaptPnL, o.PnL)
		sh.AdaptN++
	}
	p.dirty = true
}

// metricsFromPnL — метрики по кривой P/L сделок (в порядке закрытия).
func metricsFromPnL(pnls []float64) Metrics {
	m := Metrics{N: len(pnls)}
	eq, peak, winSum, lossSum := 0.0, 0.0, 0.0, 0.0
	for _, v := range pnls {
		m.PnL += v
		if v > 0 {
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
	if c.Evidence.Version != HistoricalDiagnosticVersion || c.Evidence.Scope != ClosedTradeSubsetScope ||
		!validHistoricalHash(c.Evidence.DataSHA256) || !validHistoricalHash(c.Evidence.ConfigSHA256) || !validHistoricalHash(c.Evidence.CandidateSHA256) ||
		c.Evidence.CandidateSHA256 != candidateHash(c, p.bases) || c.Source != "night-sweep" ||
		c.MinScoreAdd < 0 || c.RVOLAdd < 0 || c.TurnMult < 1 {
		return fmt.Errorf("tune: candidate diagnostic provenance missing or mismatched")
	}
	if built, err := time.Parse(time.RFC3339Nano, c.BuiltAt); err != nil || built.After(nowT) {
		return fmt.Errorf("tune: candidate build time missing or unavailable")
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
		Source: c.Source, Started: nowT.Format(time.RFC3339), Status: "shadow", Evidence: copyHistoricalEvidence(c.Evidence),
		Reason: "diagnostic observation only; no automatic profile release",
	}
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль контура 2 (глобальная линия)",
		Cell: "глобально", Reason: fmt.Sprintf("кандидат на канарейку (%d торг. дней): %s", ShadowDays, c.String(p.bases)),
		Source: "night-sweep", Version: p.tbl.Version, Status: "proposed"})
	return nil
}

// maybeAct plans a single-rung research hypothesis without publishing it.
// True means one tightening hypothesis was saved, ending this outcome's loop.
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
		if st.LastInsufficient == "" || nowT.Sub(parseOr(st.LastInsufficient, time.Time{})) >= ObsWindow {
			st.LastInsufficient = nowT.Format(time.RFC3339)
			p.dirty = true
			p.jrnl.log(JournalEntry{Ts: st.LastInsufficient, Param: "insufficient observations", Cell: key, Reason: fmt.Sprintf("недостаточно данных: N=%d < %d; профиль не изменён", st.N, EvidenceMinTrades), Source: "bandit", Version: p.tbl.Version, Status: "proposed"})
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
		if st.LastProposed != "" && nowT.Sub(parseOr(st.LastProposed, time.Time{})) < ObsWindow {
			return false
		}
		planned := *cloneCell(st)
		if param, old, newv, ok := p.tighten(&planned); ok {
			if _, err := p.proposePolicyLocked("bandit-tighten", PolicyDelta{Scope: "context", Key: key, Before: *cloneCell(st), After: planned}, nowT); err == nil {
				p.propose(st, key, param, old, newv, reason+"; independent portfolio validation required", nowT)
				return true // one hypothesis, no execution mutation
			}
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

		snap := *st
		if param, old, newv, ok := p.relax(&snap); ok {
			p.proposePolicyLocked("bandit-ttl", PolicyDelta{Scope: "context", Key: key, Before: *st, After: snap}, nowT)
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

// SetMode changes operation, but cannot clear a failed evaluation. A degraded
// policy requires a separately evaluated replacement before apply is available.
func (p *LiveProvider) SetMode(mode string) error {
	switch mode {
	case ModeOff, ModeObserve, ModeApply:
	default:
		return fmt.Errorf("tune: недопустимый режим %q (off|observe|apply)", mode)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if mode == ModeApply && p.entryBlockReasonLocked() != "" {
		return fmt.Errorf("tune: degraded policy requires independent revalidation before apply")
	}
	if p.mode == mode {
		return nil
	}
	old := p.mode
	p.mode = mode
	p.tbl.Mode = mode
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
	p.ProposeRollback(reason)
	return false
}

func (p *LiveProvider) ProposeRollback(reason string) (*PolicyProposal, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.proposeRollbackLocked(time.Now(), reason)
}

// Version — версия активного профиля (в сделки: trades.Trade.ProfileVersion).
func (p *LiveProvider) Version() string {
	p.mu.Lock()
	defer p.mu.Unlock()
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
