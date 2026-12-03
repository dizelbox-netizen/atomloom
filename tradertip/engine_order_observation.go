package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/broker"
)

// Validate an observation before it can replace a pending order or consume a
// cumulative fill. A transport success is not confirmation of execution.
func checkedEngineObservation(p *PendingOrder, os *broker.OrderState) (string, error) {
	if os == nil {
		return "", fmt.Errorf("missing order observation")
	}
	status := mapStatus(os.Status)
	if status == "" {
		return "", fmt.Errorf("unsupported order status")
	}
	if p.Shares <= 0 || p.Filled < 0 || os.FilledShares < p.Filled || os.FilledShares > p.Shares {
		return "", fmt.Errorf("cumulative quantity contradicts requested or previously verified quantity")
	}
	if (status == statusFilled && os.FilledShares != p.Shares) ||
		(status == statusPartial && os.FilledShares == 0) ||
		(status == statusError && os.FilledShares != 0) {
		return "", fmt.Errorf("status contradicts cumulative quantity")
	}
	if math.IsNaN(os.Price) || math.IsInf(os.Price, 0) || os.Price < 0 || (os.FilledShares > 0 && os.Price <= 0) {
		return "", fmt.Errorf("invalid executed price")
	}
	if os.FilledShares > 0 {
		notional := float64(os.FilledShares) * os.Price
		if math.IsInf(notional, 0) || (os.FilledShares > p.Filled && notional <= p.FilledNotional) {
			return "", fmt.Errorf("invalid incremental executed value")
		}
		if p.ExecutionType == "limit" {
			request := broker.OrderRequest{IsBuy: p.IsBuy, Limit: p.Price}
			if p.Price <= 0 || !request.AllowsPrice(os.Price) {
				return "", fmt.Errorf("average execution price outside submitted limit")
			}
			if p.Filled > 0 && os.FilledShares > p.Filled {
				// Compare totals to avoid dividing the difference of two rounded
				// cumulative amounts. Allow rounding of both observations.
				bound := math.FMA(float64(os.FilledShares-p.Filled), p.Price, p.FilledNotional)
				direction := math.Inf(1)
				if !p.IsBuy {
					direction = math.Inf(-1)
				}
				bound = math.Nextafter(math.Nextafter(bound, direction), direction)
				if p.IsBuy && notional > bound || !p.IsBuy && notional < bound {
					return "", fmt.Errorf("incremental execution price outside submitted limit")
				}
			}
		}
	}
	if os.Commission != nil && (math.IsNaN(*os.Commission) || math.IsInf(*os.Commission, 0) || *os.Commission < 0) {
		return "", fmt.Errorf("invalid cumulative commission")
	}
	// Some sandbox replies lag behind the verified fill count. Never normalise
	// an unknown or contradictory terminal status into a successful outcome.
	if (status == statusWorking || status == statusPartial) && os.FilledShares > 0 {
		status = statusPartial
		if os.FilledShares == p.Shares {
			status = statusFilled
		}
	}
	return status, nil
}

func submittedObservation(o *broker.Order) *broker.OrderState {
	if o == nil {
		return nil
	}
	price := o.Price // submission API returns executed average in Price
	if o.FilledPrice != 0 {
		price = o.FilledPrice
	}
	return &broker.OrderState{Status: o.Status, FilledShares: o.FilledShares, Price: price, Commission: o.Commission}
}

func checkedSubmittedOrder(request broker.OrderRequest, o *broker.Order) (string, error) {
	if o == nil || strings.TrimSpace(o.ID) == "" {
		return "", fmt.Errorf("missing submitted order or broker ID")
	}
	if o.Ticker != request.Ticker || o.IsBuy != request.IsBuy || o.Shares != request.Shares {
		return "", fmt.Errorf("submitted order identity differs from request")
	}
	p := PendingOrder{Shares: request.Shares, IsBuy: request.IsBuy, Price: request.Limit}
	if request.Limit > 0 {
		p.ExecutionType = "limit"
	}
	return checkedEngineObservation(&p, submittedObservation(o))
}

// Caller holds e.mu. Preserve a rejected observation separately, including
// non-finite numeric evidence. It must never become ledger money or disappear
// because JSON cannot encode NaN. This journal does not clear a risk hold.
func (e *Engine) recordRejectedObservationLocked(p *PendingOrder, os *broker.OrderState, source string, cause error, rawOrder *broker.Order) {
	if e.statePath == "" {
		return
	}
	type observation struct {
		Status     string  `json:"status"`
		Filled     int     `json:"filled"`
		Price      string  `json:"price"`
		Commission *string `json:"commission"`
	}
	var reported *observation
	if os != nil {
		reported = &observation{Status: os.Status, Filled: os.FilledShares, Price: strconv.FormatFloat(os.Price, 'g', -1, 64)}
		if os.Commission != nil {
			fee := strconv.FormatFloat(*os.Commission, 'g', -1, 64)
			reported.Commission = &fee
		}
	}
	type identity struct {
		ID        string `json:"id"`
		Ticker    string `json:"ticker"`
		Buy       bool   `json:"buy"`
		Requested int    `json:"requested"`
	}
	var rawIdentity *identity
	if rawOrder != nil {
		rawIdentity = &identity{rawOrder.ID, rawOrder.Ticker, rawOrder.IsBuy, rawOrder.Shares}
	}
	err := appendAccountingJSON(e.statePath+".rejected-order-observations.jsonl", struct {
		Version          int          `json:"version"`
		At               time.Time    `json:"at"`
		Source           string       `json:"source"`
		Expected         identity     `json:"expected"`
		PreviousStatus   string       `json:"previous_status"`
		PreviousFilled   int          `json:"previous_filled"`
		PreviousNotional string       `json:"previous_notional"`
		Reported         *observation `json:"reported"`
		ReportedIdentity *identity    `json:"reported_identity,omitempty"`
		Reason           string       `json:"reason"`
	}{1, time.Now().UTC(), source, identity{p.OrderID, p.Ticker, p.IsBuy, p.Shares}, p.Status, p.Filled,
		strconv.FormatFloat(p.FilledNotional, 'g', -1, 64), reported, rawIdentity, cause.Error()})
	if err != nil {
		e.uncertainExecutionLocked("*", "cannot preserve rejected order observation")
	}
}

func (e *Engine) rejectOrderObservationLocked(p *PendingOrder, os *broker.OrderState, source string, cause error) {
	e.recordRejectedObservationLocked(p, os, source, cause, nil)
	e.uncertainExecutionLocked(p.Ticker, p.OrderID)
}
