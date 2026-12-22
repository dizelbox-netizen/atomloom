package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"runtime"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	propertyRegistryKey         = "property-registry/v1"
	propertyRegistryAtom        = "property.reconcile_scan@1.0.0"
	propertyRegistryScanBytes   = 512 << 10
	propertyRegistryStateBytes  = 768 << 10
	propertyRegistryRecordBytes = 3 << 20
	propertyRegistryMaxImports  = 1024
	propertyRegistryMaxListings = 2048
	propertyRegistryPricePoints = 256
)

type propertyRegistryBatch struct {
	CapturedAt int64                `json:"captured_at"`
	Complete   bool                 `json:"complete"`
	Events     []al.Inputs          `json:"events"`
	Run        *propertyWorkflowRun `json:"run,omitempty"`
}

type propertyRegistryRecord struct {
	Schema  int                     `json:"schema"`
	State   al.Inputs               `json:"state"`
	History []propertyRegistryBatch `json:"history"`
}

type propertyRegistryImportReport struct {
	Schema  int                  `json:"schema"`
	State   al.Inputs            `json:"state"`
	Events  []al.Inputs          `json:"events"`
	Imports int                  `json:"imports"`
	Run     *propertyWorkflowRun `json:"run,omitempty"`
}

func propertyRegistryLabel(v any, limit int) bool {
	text, ok := v.(string)
	return ok && len(text) > 0 && len(text) <= limit && utf8.ValidString(text)
}

func propertyRegistryPrice(v any) bool {
	if !al.Matches(al.Money, v) {
		return false
	}
	p := v.(al.Inputs)
	return p["minor"].(int64) >= 0
}

func propertyRegistryState(v any) (al.Inputs, int64, map[string]bool, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 4 || !propertyRegistryLabel(m["source"], 128) || !propertyRegistryLabel(m["scope"], 256) {
		return nil, 0, nil, al.Reject(al.Invalid)
	}
	at, hasAt := m["captured_at"].(int64)
	rows, hasRows := m["listings"].([]any)
	if !hasAt || !hasRows {
		return nil, 0, nil, al.Reject(al.Invalid)
	}
	if len(rows) > propertyRegistryMaxListings {
		return nil, 0, nil, al.Reject(al.Limit)
	}
	ids := make(map[string]bool, len(rows))
	priorID := ""
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || !propertyRegistryLabel(row["external_id"], 256) || !propertyRegistryLabel(row["title"], 1024) ||
			!propertyRegistryPrice(row["price"]) {
			return nil, 0, nil, al.Reject(al.Invalid)
		}
		id := row["external_id"].(string)
		status, statusOK := row["status"].(string)
		first, firstOK := row["first_seen"].(int64)
		last, lastOK := row["last_seen"].(int64)
		points, pointsOK := row["price_history"].([]any)
		if id <= priorID || !statusOK || (status != "active" && status != "missing" && status != "sold_confirmed") ||
			!firstOK || !lastOK || first > last || last > at || !pointsOK || len(points) == 0 {
			return nil, 0, nil, al.Reject(al.Invalid)
		}
		if len(points) > propertyRegistryPricePoints {
			return nil, 0, nil, al.Reject(al.Limit)
		}
		keys := 7
		for _, key := range []string{"listing_ref", "photo_ref"} {
			if ref, exists := row[key]; exists {
				if !propertyRegistryLabel(ref, 1024) {
					return nil, 0, nil, al.Reject(al.Invalid)
				}
				keys++
			}
		}
		if len(row) != keys {
			return nil, 0, nil, al.Reject(al.Invalid)
		}
		var priorAt int64
		var priorPrice any
		for i, raw := range points {
			point, ok := raw.(al.Inputs)
			if !ok || len(point) != 2 || !propertyRegistryPrice(point["price"]) {
				return nil, 0, nil, al.Reject(al.Invalid)
			}
			stamp, ok := point["at"].(int64)
			if !ok || stamp > last || i == 0 && stamp != first ||
				i > 0 && (stamp <= priorAt || reflect.DeepEqual(point["price"], priorPrice)) {
				return nil, 0, nil, al.Reject(al.Invalid)
			}
			priorAt, priorPrice = stamp, point["price"]
		}
		if !reflect.DeepEqual(row["price"], priorPrice) {
			return nil, 0, nil, al.Reject(al.Invalid)
		}
		ids[id], priorID = true, id
	}
	return m, at, ids, nil
}

func propertyRegistryEvents(v any, ids map[string]bool) ([]al.Inputs, error) {
	rows, ok := v.([]any)
	if !ok || len(rows) > propertyRegistryMaxListings {
		return nil, al.Reject(al.Invalid)
	}
	events := make([]al.Inputs, 0, len(rows))
	priorID := ""
	for _, raw := range rows {
		event, ok := raw.(al.Inputs)
		if !ok || len(event) != 2 || !propertyRegistryLabel(event["external_id"], 256) {
			return nil, al.Reject(al.Invalid)
		}
		id := event["external_id"].(string)
		kind, ok := event["kind"].(string)
		if !ids[id] || id <= priorID || !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "new", "changed", "missing", "reappeared", "sold_confirmed":
		default:
			return nil, al.Reject(al.Invalid)
		}
		events, priorID = append(events, event), id
	}
	return events, nil
}

func propertyRegistryOwned(s al.State) ([]byte, error) {
	// Never adopt or inspect another app's managed store records.
	if len(s.Intents) != 0 || len(s.Grants) != 0 || len(s.Spent) != 0 || len(s.Data) > 1 {
		return nil, al.Reject(al.Denied)
	}
	if len(s.Data) == 0 {
		return nil, nil
	}
	raw, ok := s.Data[propertyRegistryKey]
	if !ok {
		return nil, al.Reject(al.Denied)
	}
	return raw, nil
}

func decodePropertyRegistry(raw []byte) (propertyRegistryRecord, error) {
	var empty propertyRegistryRecord
	if len(raw) == 0 {
		return empty, al.Reject(al.Unavailable)
	}
	if len(raw) > propertyRegistryRecordBytes {
		return empty, al.Reject(al.Limit)
	}
	v, err := al.Decode(raw)
	if err != nil {
		return empty, al.Reject(al.Conflict)
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 3 || m["schema"] != int64(1) {
		return empty, al.Reject(al.Conflict)
	}
	state, at, ids, err := propertyRegistryState(m["state"])
	if err != nil {
		return empty, al.Reject(al.Conflict)
	}
	rawHistory, ok := m["history"].([]any)
	if !ok || len(rawHistory) < 1 || len(rawHistory) > propertyRegistryMaxImports {
		return empty, al.Reject(al.Conflict)
	}
	r := propertyRegistryRecord{Schema: 1, State: state, History: make([]propertyRegistryBatch, 0, len(rawHistory))}
	var previousAt int64
	var htmlPricing *propertyWorkflowHTMLPricing
	for i, rawBatch := range rawHistory {
		batch, ok := rawBatch.(al.Inputs)
		if !ok || len(batch) < 3 || len(batch) > 4 {
			return empty, al.Reject(al.Conflict)
		}
		ts, hasTS := batch["captured_at"].(int64)
		complete, hasComplete := batch["complete"].(bool)
		events, err := propertyRegistryEvents(batch["events"], ids)
		if err != nil || !hasTS || !hasComplete || i > 0 && ts <= previousAt {
			return empty, al.Reject(al.Conflict)
		}
		var run *propertyWorkflowRun
		if rawRun, exists := batch["run"]; exists {
			run, err = decodePropertyWorkflowRun(rawRun)
			if err != nil {
				return empty, err
			}
			if run.HTMLProfile != nil {
				if complete || !propertyHTMLWorkflowEventsAllowed(events) ||
					htmlPricing != nil && *htmlPricing != *run.HTMLProfile {
					return empty, al.Reject(al.Conflict)
				}
				htmlPricing = run.HTMLProfile
			}
		} else if len(batch) != 3 {
			return empty, al.Reject(al.Conflict)
		}
		r.History = append(r.History, propertyRegistryBatch{CapturedAt: ts, Complete: complete, Events: events, Run: run})
		previousAt = ts
	}
	canonical, err := json.Marshal(r)
	if err != nil || at != previousAt || !bytes.Equal(canonical, raw) {
		return empty, al.Reject(al.Conflict)
	}
	return r, nil
}

func propertyRegistryScan(path string) (al.Inputs, error) {
	raw, err := readHubFile(path, propertyRegistryScanBytes)
	if err != nil {
		return nil, err
	}
	v, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 5 || !propertyRegistryLabel(m["source"], 128) || !propertyRegistryLabel(m["scope"], 256) {
		return nil, al.Reject(al.Invalid)
	}
	_, hasTS := m["captured_at"].(int64)
	_, hasComplete := m["complete"].(bool)
	_, hasRows := m["listings"].([]any)
	if !hasTS || !hasComplete || !hasRows {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}

func reconcilePropertyRegistry(ctx context.Context, s al.Snapshot, prior propertyRegistryRecord, scan al.Inputs) (
	propertyRegistryRecord, propertyRegistryBatch, error,
) {
	var empty propertyRegistryRecord
	var noBatch propertyRegistryBatch
	if len(prior.History) >= propertyRegistryMaxImports {
		return empty, noBatch, al.Reject(al.Limit)
	}
	a, exists := s.Lookup(propertyRegistryAtom)
	if !exists {
		return empty, noBatch, al.Reject(al.Version)
	}
	if a.Effect != al.Pure || len(a.Capabilities) != 0 {
		return empty, noBatch, al.Reject(al.Denied)
	}
	if a.Output != al.Object || len(a.Inputs) != 2 || a.Inputs["previous"] != al.Object || a.Inputs["scan"] != al.Object {
		return empty, noBatch, al.Reject(al.Conflict)
	}
	previous := prior.State
	if previous == nil {
		previous = al.Inputs{"source": scan["source"], "scope": scan["scope"], "captured_at": nil, "listings": []any{}}
	}
	out, err := (al.Compiler{Atoms: s}).Invoke(ctx, propertyRegistryAtom, al.Inputs{"previous": previous, "scan": scan},
		al.Limits{Steps: 8, Bytes: 4 << 20, Timeout: 5 * time.Second})
	if err != nil {
		return empty, noBatch, err
	}
	return propertyRegistryApplyResult(prior, scan, out, nil)
}

func propertyRegistryApplyResult(prior propertyRegistryRecord, scan al.Inputs, out any, run *propertyWorkflowRun) (
	propertyRegistryRecord, propertyRegistryBatch, error,
) {
	var empty propertyRegistryRecord
	var noBatch propertyRegistryBatch
	result, ok := out.(al.Inputs)
	if !ok || len(result) != 2 {
		return empty, noBatch, al.Reject(al.Invalid)
	}
	state, timeAt, ids, err := propertyRegistryState(result["state"])
	if err != nil {
		return empty, noBatch, err
	}
	if timeAt != scan["captured_at"] || state["source"] != scan["source"] || state["scope"] != scan["scope"] {
		return empty, noBatch, al.Reject(al.Conflict)
	}
	stateBytes, err := json.Marshal(state)
	if err != nil || len(stateBytes) > propertyRegistryStateBytes {
		return empty, noBatch, al.Reject(al.Limit)
	}
	events, err := propertyRegistryEvents(result["events"], ids)
	if err != nil {
		return empty, noBatch, err
	}
	batch := propertyRegistryBatch{CapturedAt: timeAt, Complete: scan["complete"].(bool), Events: events, Run: run}
	return propertyRegistryRecord{Schema: 1, State: state, History: append(prior.History, batch)}, batch, nil
}

func propertyRegistryImport(ctx context.Context, s al.Snapshot, dir, scanPath string) (propertyRegistryImportReport, error) {
	scan, err := propertyRegistryScan(scanPath)
	if err != nil {
		return propertyRegistryImportReport{}, err
	}
	return propertyRegistryCommit(ctx, dir, func(prior propertyRegistryRecord) (propertyRegistryRecord, propertyRegistryBatch, error) {
		return reconcilePropertyRegistry(ctx, s, prior, scan)
	})
}

func propertyRegistryCommit(ctx context.Context, dir string, transition func(propertyRegistryRecord) (
	propertyRegistryRecord, propertyRegistryBatch, error,
)) (propertyRegistryImportReport, error) {
	var empty propertyRegistryImportReport
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	var prior propertyRegistryRecord
	var previousBytes []byte
	var db al.Store
	var closeStore func() error
	// Existing stores must pass the owner's private directory and state
	// checks. Do not initialize an existing arbitrary directory.
	if _, err := os.Lstat(dir); err == nil {
		db, closeStore, err = openExistingEventStore(dir)
		if err != nil {
			return empty, err
		}
		defer closeStore()
		err = db.View(func(state al.State) error {
			raw, err := propertyRegistryOwned(state)
			if err != nil || raw == nil {
				return err
			}
			previousBytes = bytes.Clone(raw)
			prior, err = decodePropertyRegistry(raw)
			return err
		})
		if err != nil {
			return empty, err
		}
	} else if !os.IsNotExist(err) {
		return empty, al.Reject(al.Unavailable)
	}
	next, batch, err := transition(prior)
	if err != nil {
		return empty, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return empty, al.Reject(al.Invalid)
	}
	if len(raw) > propertyRegistryRecordBytes {
		return empty, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	if db == nil {
		// Native validation and serialization happen before touching a
		// new path. Atomically claim only this directory, so a concurrent
		// creator cannot make us adopt an ordinary existing directory.
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "freebsd" {
			return empty, al.Reject(al.Unavailable)
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			if os.IsExist(err) {
				return empty, al.Reject(al.Conflict)
			}
			return empty, al.Reject(al.Unavailable)
		}
		db, closeStore, err = openWatchStore(dir)
		if err != nil {
			return empty, err
		}
		defer closeStore()
	}
	err = db.Update(func(state *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		current, err := propertyRegistryOwned(*state)
		if err != nil {
			return err
		}
		if !bytes.Equal(previousBytes, current) {
			return al.Reject(al.Conflict)
		}
		state.Data[propertyRegistryKey] = raw
		return nil
	})
	if err != nil {
		return empty, err
	}
	return propertyRegistryImportReport{Schema: 1, State: next.State, Events: batch.Events, Imports: len(next.History), Run: batch.Run}, nil
}

func propertyRegistryCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	if len(args) < 3 || args[1] != "--store" || !packWrapPath(args[2]) {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	switch args[0] {
	case "property-import":
		if len(args) >= 4 && (args[3] == "--workflow" || args[3] == "--html-workflow") {
			r, err := propertyWorkflowImport(ctx, s, args)
			if err != nil {
				return fail(err)
			}
			return r, nil
		}
		if len(args) != 5 || args[3] != "--scan" || !packWrapPath(args[4]) {
			return fail(al.Reject(al.Invalid))
		}
		r, err := propertyRegistryImport(ctx, s, args[2], args[4])
		if err != nil {
			return fail(err)
		}
		return r, nil
	case "property-status":
		if len(args) != 3 {
			return fail(al.Reject(al.Invalid))
		}
		state, err := readEventStore(args[2])
		if err != nil {
			return fail(err)
		}
		raw, err := propertyRegistryOwned(state)
		if err != nil {
			return fail(err)
		}
		r, err := decodePropertyRegistry(raw)
		if err != nil {
			return fail(err)
		}
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		return r, nil
	default:
		return fail(al.Reject(al.Invalid))
	}
}
