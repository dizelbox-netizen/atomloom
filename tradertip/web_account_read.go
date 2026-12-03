package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"tradertip/internal/broker"
)

type dashboardAccountObservation struct {
	snapshot broker.AccountSnapshot
	basis    map[string]positionBasis
}

type dashboardAccountRead struct {
	done        chan struct{}
	observation dashboardAccountObservation
	err         error
}

func dashboardAccountPoll(r *http.Request) bool {
	return r.URL.Query().Get("poll") == "1"
}

func (d *dashboard) captureDashboardAccount(ctx context.Context) (dashboardAccountObservation, error) {
	var observation dashboardAccountObservation
	if d.eng != nil {
		observation.basis = d.eng.positionPublicationBasis()
	}
	var err error
	observation.snapshot, err = broker.ReadAccountSnapshotContext(ctx, d.br)
	return observation, err
}

// Dashboard polling can share an in-flight observation. Explicit reads and
// the trading engine obtain their own snapshots. Capture the ledger basis
// before the shared RPC so a later joining caller cannot rebind an old
// observation to a position which closed and reopened in the meantime.
func (d *dashboard) readDashboardAccount(ctx context.Context, poll bool) (dashboardAccountObservation, error) {
	if _, ok := d.br.(broker.AccountSnapshotter); !ok {
		return dashboardAccountObservation{}, fmt.Errorf("broker disconnected")
	}
	if err := ctx.Err(); err != nil {
		return dashboardAccountObservation{}, err
	}
	if _, native := d.br.(broker.ContextAccountSnapshotter); !poll || d.ctx == nil || !native {
		return d.captureDashboardAccount(ctx)
	}

	d.accountReadMu.Lock()
	read := d.accountRead
	if read == nil {
		read = &dashboardAccountRead{done: make(chan struct{})}
		d.accountRead = read
		go d.pollDashboardAccount(read)
	}
	d.accountReadMu.Unlock()

	select {
	case <-ctx.Done():
		return dashboardAccountObservation{}, ctx.Err()
	case <-read.done:
		if err := ctx.Err(); err != nil {
			return dashboardAccountObservation{}, err
		}
		if read.err != nil {
			return dashboardAccountObservation{}, read.err
		}
		if err := read.observation.snapshot.Validate(time.Now()); err != nil {
			return dashboardAccountObservation{}, err
		}
		return read.observation, nil
	}
}

func (d *dashboard) pollDashboardAccount(read *dashboardAccountRead) {
	ctx, cancel := context.WithTimeout(d.ctx, broker.AccountSnapshotTTL)
	defer cancel()
	read.observation, read.err = d.captureDashboardAccount(ctx)

	d.accountReadMu.Lock()
	d.accountRead = nil
	close(read.done)
	d.accountReadMu.Unlock()
}
