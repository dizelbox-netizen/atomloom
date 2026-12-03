package forecastbuffer

import (
	"fmt"
	"math"
	"time"
)

type Entry struct {
	Offered bool    `json:"offered"`
	Signal  string  `json:"signal"`
	Score   float64 `json:"score"`
	Detail  string  `json:"detail"`
	Issue   string  `json:"issue"`
}
type Exit struct {
	Ticker string `json:"ticker"`
	Buy    bool   `json:"buy"`
	Short  bool   `json:"short"`
	Shares int    `json:"shares"`
	Reason string `json:"reason"`
}

func SourceName(src string) string {
	if src == "ai2" {
		return "ИИ2-прогноз"
	}
	return "ИИ-прогноз"
}
func TaskIssue(t *Task, at time.Time) string {
	if t == nil {
		return "buffer_task_missing"
	}
	if t.Source != "" && t.Source != "ai" && t.Source != "ai2" {
		return "buffer_source_invalid"
	}
	if t.Signal != "BUY" && t.Signal != "SELL" || t.EntryAt.IsZero() || t.Created.IsZero() || math.IsNaN(t.Score) || math.IsInf(t.Score, 0) || math.Abs(t.Score) > 1 {
		return "buffer_task_invalid"
	}
	if at.IsZero() || t.Created.After(at) || !t.AvailableAt.IsZero() && t.AvailableAt.After(at) {
		return "buffer_task_not_available"
	}
	if !t.AvailableAt.IsZero() && t.AvailableAt.Before(t.Created) {
		return "buffer_receipt_before_request"
	}
	return ""
}

// ai2Allowed is an explicit observation supplied by native verification. Pure
// research replay does not authenticate it; nil always refuses an AI2 entry.
func EntryFor(t *Task, held int, at time.Time, ai2Allowed *bool) Entry {
	refuse := func(issue string) Entry { return Entry{Issue: issue} }
	if t != nil && t.OriginIssue != "" {
		return refuse("buffer_forecast_origin_invalid")
	}
	if issue := TaskIssue(t, at); issue != "" {
		return refuse(issue)
	}
	if held != 0 {
		return refuse("buffer_position_already_held")
	}
	if t.Source == "ai2" {
		if t.ValidUntil.IsZero() || !at.Before(t.ValidUntil) {
			return refuse("buffer_original_forecast_expired")
		}
		if ai2Allowed == nil {
			return refuse("buffer_ai2_authority_unobserved")
		}
		if !t.AuthorityPresent {
			return refuse("buffer_ai2_authority_absent")
		}
		if !*ai2Allowed {
			return refuse("buffer_ai2_authority_refused")
		}
	}
	if at.Before(t.EntryAt) {
		return refuse("buffer_entry_deferred")
	}
	if at.After(t.EntryAt.Add(EntryWindow)) {
		return refuse("buffer_entry_window_expired")
	}
	return Entry{true, t.Signal, t.Score, "ИИ-прогноз: буферная заявка — вход по времени прогноза " + t.EntryAt.In(msk).Format("15:04") + " (" + t.Reason + ")", ""}
}
func (v *Snapshot) EntryAt(ticker string, at time.Time, ai2Allowed *bool) (Entry, error) {
	if e := v.AvailableAt(at); e != nil {
		return Entry{}, e
	}
	return EntryFor(v.state.Tasks[ticker], v.state.Held[ticker], at, ai2Allowed), nil
}
func ExitFor(ticker string, t *Task, held int, at time.Time, price, average float64) *Exit {
	if TaskIssue(t, at) != "" || t.ExitAt.IsZero() || at.Before(t.ExitAt) {
		return nil
	}
	hm := t.ExitAt.In(msk).Format("15:04")
	if t.Signal == "SELL" {
		if average > 0 && price > 0 && price > average {
			return nil
		}
		if held < 0 {
			return &Exit{ticker, true, true, -held, "закрытие шорта по сигналу покупки — " + SourceName(t.Source) + ": буферное покрытие в " + hm}
		}
		return nil
	}
	if average > 0 && price > 0 && price < average {
		return nil
	}
	if held > 0 {
		return &Exit{ticker, false, false, held, "сигнал продажи — " + SourceName(t.Source) + ": буферный выход из лонга в " + hm}
	}
	return nil
}
func (v *Snapshot) ExitsAt(at time.Time, prices, averages map[string]float64) ([]Exit, error) {
	if e := v.AvailableAt(at); e != nil {
		return nil, e
	}
	for _, m := range []map[string]float64{prices, averages} {
		for _, value := range m {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fmt.Errorf("buffer_exit_price_nonfinite")
			}
		}
	}
	result := []Exit{}
	for _, ticker := range v.Tickers() {
		if exit := ExitFor(ticker, v.state.Tasks[ticker], v.state.Held[ticker], at, prices[ticker], averages[ticker]); exit != nil {
			result = append(result, *exit)
		}
	}
	return result, nil
}
