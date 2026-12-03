package strategy

import "math"

type externalProvider struct {
	name string
	call func(string) Result
}

func providerHold(name, code string) Result {
	return Result{Name: name, Signal: Hold, Detail: "NO_TRADE: " + providerIssueDetail(code), providerIssue: code}
}

// evaluate isolates a failing source. The panic payload may contain private
// provider details: it is never returned or logged. This is not a broker error
// recovery policy and never clears an execution/risk hold.
func (p externalProvider) evaluate(ticker string) (result Result) {
	defer func() {
		if recover() != nil {
			result = providerHold(p.name, "provider_failure")
		}
	}()
	return checkedProviderResult(p.name, p.call(ticker))
}

func checkedProviderResult(expected string, r Result) Result {
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if r.Name != expected || !finite(r.Score) || math.Abs(r.Score) > 1 ||
		!finite(r.TP) || r.TP < 0 || !finite(r.SL) || r.SL < 0 || len(r.Components) != 0 {
		return providerHold(expected, "provider_result_invalid")
	}
	if r.Signal == "" && !r.Fired {
		r.Signal = Hold // legacy neutral provider response
	}
	if r.Fired {
		if !((r.Signal == Buy && r.Score > 0) || (r.Signal == Sell && r.Score < 0)) {
			return providerHold(expected, "provider_direction_invalid")
		}
	} else if r.Signal != Hold {
		return providerHold(expected, "provider_state_invalid")
	}
	return r
}
