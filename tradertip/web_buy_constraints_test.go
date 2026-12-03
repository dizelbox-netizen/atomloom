package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type buyConstraintsBroker struct {
	mu              sync.Mutex
	lot, references int
}

func (b *buyConstraintsBroker) Lot(string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.references++
	return b.lot
}
func (*buyConstraintsBroker) Name() string                        { return "synthetic-reference-only" }
func (*buyConstraintsBroker) Accounts() ([]broker.Account, error) { panic("unexpected account read") }
func (*buyConstraintsBroker) Positions() ([]broker.Position, error) {
	panic("unexpected position read")
}
func (*buyConstraintsBroker) Balance() (float64, error) { panic("unexpected cash read") }
func (*buyConstraintsBroker) Buy(string, int, float64) (*broker.Order, error) {
	panic("unexpected buy")
}
func (*buyConstraintsBroker) Sell(string, int, float64) (*broker.Order, error) {
	panic("unexpected sell")
}
func (*buyConstraintsBroker) OrderStatus(string) (string, error)     { panic("unexpected order read") }
func (*buyConstraintsBroker) CancelOrder(string) error               { panic("unexpected cancel") }
func (*buyConstraintsBroker) WorkingOrders() ([]broker.Order, error) { panic("unexpected orders read") }
func (*buyConstraintsBroker) Quote(string) (broker.Quote, error)     { panic("unexpected price read") }

func TestManualBuyConstraintsReadOnlyContract(t *testing.T) {
	for _, minimum := range []float64{0, 1000, 1234.5, -1, math.NaN(), math.Inf(1)} {
		t.Run(strings.ReplaceAll(fmt.Sprint(minimum), "/", "_"), func(t *testing.T) {
			b := &buyConstraintsBroker{lot: 10}
			d := &dashboard{stocks: []Stock{{Ticker: "FESH", Lot: 999}}, br: b, eng: &Engine{cfg: EngineConfig{MinPositionValue: minimum}}}
			w := httptest.NewRecorder()
			d.apiBuyConstraintsHandler(w, httptest.NewRequest(http.MethodGet, "/api/buy/constraints?ticker=%20fesh%20", nil))
			var out struct {
				ReadOnly, ExecutionAuthorized, EngineAvailable bool
				Ticker                                         string
				Lot, MaxShares                                 int
				EntryMinimumValueRUB                           *float64
				RetrievedAt, ValidUntil                        time.Time
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
				t.Fatal(w.Code, w.Body.String(), err)
			}
			if !out.ReadOnly || out.ExecutionAuthorized || !out.EngineAvailable || out.Ticker != "FESH" || out.Lot != 10 || out.MaxShares != maxSharesPerOrder || b.references != 1 {
				t.Fatal("reference contract differs", out)
			}
			if out.ValidUntil.Sub(out.RetrievedAt) != broker.AccountSnapshotTTL || time.Since(out.RetrievedAt) > time.Second || w.Header().Get("Cache-Control") == "" {
				t.Fatal("reference freshness missing", out)
			}
			if nonnegativeEntryAmount(minimum) {
				if out.EntryMinimumValueRUB == nil || *out.EntryMinimumValueRUB != minimum {
					t.Fatal("configured minimum changed", out)
				}
			} else if out.EntryMinimumValueRUB != nil {
				t.Fatal("invalid minimum was replaced", out)
			}
			if len(d.eng.pending) != 0 || len(d.eng.ledger) != 0 {
				t.Fatal("metadata request changed trading state")
			}
		})
	}
}

func TestManualBuyConstraintsUnavailableAndRestricted(t *testing.T) {
	for _, kind := range []string{"unknown", "missing", "post", "no_engine", "no_broker", "unknown_lot", "negative_lot"} {
		t.Run(kind, func(t *testing.T) {
			b := &buyConstraintsBroker{lot: 10}
			d := &dashboard{stocks: []Stock{{Ticker: "FESH"}}, br: b, eng: &Engine{cfg: EngineConfig{MinPositionValue: 1000}}}
			method, url := http.MethodGet, "/api/buy/constraints?ticker=FESH"
			code, calls := 200, 1
			switch kind {
			case "unknown":
				url = "/api/buy/constraints?ticker=NOT_CONFIGURED"
				code, calls = 400, 0
			case "missing":
				url = "/api/buy/constraints"
				code, calls = 400, 0
			case "post":
				method = http.MethodPost
				code, calls = 405, 0
			case "no_engine":
				d.eng = nil
			case "no_broker":
				d.br = nil
				calls = 0
			case "unknown_lot":
				b.lot = 0
			case "negative_lot":
				b.lot = -10
			}
			w := httptest.NewRecorder()
			d.apiBuyConstraintsHandler(w, httptest.NewRequest(method, url, nil))
			if w.Code != code || b.references != calls {
				t.Fatal(w.Code, b.references, w.Body.String())
			}
			if code == 200 {
				var out map[string]any
				if json.Unmarshal(w.Body.Bytes(), &out) != nil || out["executionAuthorized"] != false {
					t.Fatal(w.Body.String())
				}
				if kind == "no_engine" && (out["engineAvailable"] != false || out["entryMinimumValueRUB"] != nil) {
					t.Fatal(out)
				}
				if (kind == "no_broker" || kind == "unknown_lot" || kind == "negative_lot") && out["lot"] != float64(0) {
					t.Fatal(out)
				}
			}
		})
	}
}
