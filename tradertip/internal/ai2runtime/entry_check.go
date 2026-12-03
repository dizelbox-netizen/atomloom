package ai2runtime

import (
	"fmt"
	"time"
)

// EntryCheck records the producer's screening outcome. Approval continues to
// depend on the independently verified prediction artifact and runtime policy.
type EntryCheck struct {
	Reason              string  `json:"reason"`
	ConfidenceThreshold float64 `json:"confidence_threshold"`
	Windows             int     `json:"windows"`
	MinimumWindows      int     `json:"minimum_windows"`
	Trades              int     `json:"trades"`
	MinimumTrades       int     `json:"minimum_trades"`
	CompoundedReturn    float64 `json:"compounded_return"`
}

func (r *Record) entryRefusal(verified bool, at time.Time) string {
	if !currentObservation(r, at) || r.EntryCheck == nil || r.PublishedAt == nil || r.PublishedAt.Before(r.AsOf) || r.PublishedAt.After(at) {
		return ""
	}
	c := r.EntryCheck
	if c.Windows < 0 || c.Trades < 0 || c.MinimumWindows < 1 || c.MinimumTrades < 1 || !finite(c.CompoundedReturn) || !finite(c.ConfidenceThreshold) ||
		c.ConfidenceThreshold < 0 || c.ConfidenceThreshold > 1 || (c.Reason == "passed") != r.MetaPass {
		return "данные о проверке сигнала противоречат результату"
	}
	switch c.Reason {
	case "sandbox_independent_review_required":
		return "расчёт использует сверенную историю ISS и свечи Sandbox, для заявок нужен независимый допуск"
	case "input_coverage_unconfirmed":
		return "формат полных 15-минутных свечей не подтверждён"
	case "walk_forward_skipped":
		return "историческая проверка пропущена в этом запуске"
	case "walk_forward_insufficient_data":
		return "не хватило истории для одного проверочного окна"
	case "walk_forward_failed":
		return "ошибка в одном или нескольких проверочных окнах"
	case "walk_forward_unavailable":
		return "историческая проверка недоступна"
	case "confidence_below_threshold":
		return fmt.Sprintf("уверенность модели ниже порога %.2f%%", c.ConfidenceThreshold*100)
	case "regime_negative":
		return "фильтр рынка отклонил покупку из-за исторического убытка после расходов"
	case "regime_insufficient_history":
		return "фильтру рынка не хватило исторических наблюдений для покупки"
	case "market_filter":
		return "рыночные фильтры отклонили сигнал"
	case "no_direction":
		return "модель выбрала ожидание"
	case "too_few_windows":
		return fmt.Sprintf("проверочных окон %d при минимуме %d", c.Windows, c.MinimumWindows)
	case "too_few_trades":
		return fmt.Sprintf("закрытых сделок в проверке %d при минимуме %d", c.Trades, c.MinimumTrades)
	case "nonpositive_return":
		return fmt.Sprintf("доходность на проверочных окнах %.2f%% после расходов", c.CompoundedReturn*100)
	case "passed":
		if r.ValidationStatus == "complete" && (!verified || r.ExecutionApproval != "approved") {
			return "сигнал прошёл проверку модели, для заявки нужен независимый допуск"
		}
	}
	return ""
}
