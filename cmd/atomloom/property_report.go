package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const (
	propertyReportPath         = "/report"
	propertyReportRequestBytes = 256 << 10 // apphost request body limit
	propertyReportMaxRows      = 512       // full combined report, never silently truncated
	propertyReportTimeout      = 10 * time.Second
)

type propertyReportResult struct {
	Schema        int    `json:"schema"`
	Status        string `json:"status"`
	CapturedAt    int64  `json:"captured_at"`
	Complete      bool   `json:"complete"`
	Listings      int    `json:"listings"`
	Events        int    `json:"events"`
	AppLockSHA256 string `json:"app_lock_sha256"`
	PlanSHA256    string `json:"plan_sha256"`
	HTML          string `json:"html"`
}

func propertyReportPlan(app *apphost.Application) (string, error) {
	var pin string
	for _, route := range app.Report().Routes {
		if route.Path != propertyReportPath {
			continue // the preset is not a fallback, and is never invoked
		}
		if pin != "" || route.Method != http.MethodPost || route.Format != "html" || route.Output != "page" ||
			!maps.Equal(route.Inputs, al.Ports{"state": al.Object, "events": al.Records}) {
			return "", al.Reject(al.Conflict)
		}
		pin = route.Plan
	}
	if pin == "" {
		return "", al.Reject(al.Conflict)
	}
	return pin, nil
}

func propertyReportInput(record propertyRegistryRecord) ([]byte, int, propertyRegistryBatch, error) {
	var empty propertyRegistryBatch
	latest := record.History[len(record.History)-1] // strictly validated by decodePropertyRegistry
	listings := record.State["listings"].([]any)
	if len(listings)+len(latest.Events) > propertyReportMaxRows {
		return nil, 0, empty, al.Reject(al.Limit)
	}
	projected := make([]al.Inputs, 0, len(listings))
	for _, v := range listings {
		row := v.(al.Inputs)
		// These are the display fields. Do not hand the renderer opaque
		// listing/photo references or complete historical price records.
		projected = append(projected, al.Inputs{
			"external_id": row["external_id"], "title": row["title"],
			"status": row["status"], "price": row["price"],
		})
	}
	raw, err := json.Marshal(al.Inputs{
		"state": al.Inputs{"source": record.State["source"], "scope": record.State["scope"],
			"captured_at": latest.CapturedAt, "listings": projected},
		"events": latest.Events,
	})
	if err != nil {
		return nil, 0, empty, al.Reject(al.Invalid)
	}
	if len(raw) > propertyReportRequestBytes {
		return nil, 0, empty, al.Reject(al.Limit)
	}
	return raw, len(listings), latest, nil
}

func propertyReportHandlerError(observed appShadowResponse) error {
	if observed.media == "application/json" {
		if body, ok := observed.body.(al.Inputs); ok && len(body) == 1 {
			switch body["error"] {
			case "limit", "response_limit", "invalid_or_oversize_body":
				return al.Reject(al.Limit)
			case "invalid_input":
				return al.Reject(al.Invalid)
			case "canceled":
				return al.Reject(al.Canceled)
			}
		}
	}
	return al.Reject(al.Failed)
}

type preparedPropertyReport struct {
	app      *apphost.Application
	manifest []byte
	planPin  string
	lockPin  string
}

func preparePropertyReport(ctx context.Context, atoms al.Snapshot, side appShadowSide) (preparedPropertyReport, error) {
	var empty preparedPropertyReport
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	rawLock, err := readHubFile(side.lock, appLockMaxBytes)
	if err != nil {
		return empty, err
	}
	if appShadowSHA(rawLock) != side.pin {
		return empty, al.Reject(al.Conflict)
	}
	expected, err := decodeAppLock(rawLock)
	if err != nil {
		return empty, err
	}
	manifest, err := readHubFile(side.manifest, appPinnedFileBytes)
	if err != nil {
		return empty, err
	}
	app, err := loadAppCLIFromBytes(ctx, atoms, manifest, appCLIOptions{})
	if err != nil {
		return empty, err
	}
	actual, err := appLockFromReport(manifest, appCLIOptions{}, app.Report())
	if err != nil {
		return empty, err
	}
	if diffAppLocks(expected, actual).Status != "unchanged" {
		return empty, al.Reject(al.Conflict)
	}
	planPin, err := propertyReportPlan(app)
	if err != nil {
		return empty, err
	}
	return preparedPropertyReport{app: app, manifest: manifest, planPin: planPin, lockPin: side.pin}, nil
}

func readPropertyReportRegistry(dir string) (propertyRegistryRecord, error) {
	snapshot, err := readEventStore(dir)
	if err != nil {
		return propertyRegistryRecord{}, err
	}
	raw, err := propertyRegistryOwned(snapshot)
	if err != nil {
		return propertyRegistryRecord{}, err
	}
	return decodePropertyRegistry(raw)
}

func renderPropertyReport(ctx context.Context, dir string, report preparedPropertyReport) (propertyReportResult, error) {
	var empty propertyReportResult
	ctx, cancel := context.WithTimeout(ctx, propertyReportTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	record, err := readPropertyReportRegistry(dir)
	if err != nil {
		return empty, err
	}
	input, listings, last, err := propertyReportInput(record)
	if err != nil {
		return empty, err
	}
	request, err := newAppShadowRequest(ctx, appReplayCase{method: http.MethodPost, target: propertyReportPath, input: input})
	if err != nil {
		return empty, err
	}
	observed, err := observeAppShadowResponse(ctx, report.app, request)
	if err != nil {
		return empty, err
	}
	html, ok := observed.body.(string)
	if observed.status != http.StatusOK || observed.media != "text/html" || !ok {
		return empty, propertyReportHandlerError(observed)
	}
	return propertyReportResult{
		Schema: 1, Status: "rendered", CapturedAt: last.CapturedAt, Complete: last.Complete,
		Listings: listings, Events: len(last.Events), AppLockSHA256: report.lockPin, PlanSHA256: report.planPin, HTML: html,
	}, nil
}

func propertyReportCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	if len(args) != 8 || args[0] != "property-report" ||
		args[1] != "--store" || !packWrapPath(args[2]) ||
		args[3] != "--app" || !packWrapPath(args[4]) ||
		args[5] != "--lock" || !packWrapPath(args[6]) || !formulaPin(args[7]) {
		return fail(al.Reject(al.Invalid))
	}
	ctx, cancel := context.WithTimeout(ctx, propertyReportTimeout)
	defer cancel()

	// Verify the exact pinned local app and report contract before even
	// looking at the private store. There are no pack or listener options.
	side := appShadowSide{manifest: args[4], lock: args[6], pin: args[7]}
	prepared, err := preparePropertyReport(ctx, atoms, side)
	if err != nil {
		return fail(err)
	}
	result, err := renderPropertyReport(ctx, args[2], prepared)
	if err != nil {
		return fail(err)
	}
	return result, nil
}
