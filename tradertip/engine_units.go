package main

// One decision uses one observed lot per instrument. Submission independently
// checks the then-current broker metadata; this is not a freshness attestation.
func decisionLots(source func(string) int) func(string) int {
	seen := map[string]int{}
	return func(ticker string) int {
		if lot, ok := seen[ticker]; ok {
			return lot
		}
		lot := 0
		if source != nil {
			lot = source(ticker)
			if lot < 1 {
				lot = 0
			}
		}
		seen[ticker] = lot
		return lot
	}
}

func roundToLot(lot, qty int) int {
	if lot <= 0 || qty <= 0 {
		return 0
	}
	return (qty / lot) * lot
}
