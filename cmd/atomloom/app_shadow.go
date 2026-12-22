package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const (
	appShadowTimeout      = 30 * time.Second
	appShadowMaxBodyBytes = 1 << 20 // same response cap as the local app profile
)

type appShadowSide struct {
	manifest, lock, pin string
	opts                appCLIOptions
}

type appShadowArgs struct {
	suite               string
	baseline, candidate appShadowSide
}

type appShadowReport struct {
	Schema              int    `json:"schema"`
	Status              string `json:"status"`
	SuiteSHA256         string `json:"suite_sha256"`
	BaselineLockSHA256  string `json:"baseline_lock_sha256"`
	CandidateLockSHA256 string `json:"candidate_lock_sha256"`
	Cases               int    `json:"cases"`
	BaselineMatches     int    `json:"baseline_matches"`
	CandidateMatches    int    `json:"candidate_matches"`
	BothMatch           int    `json:"both_match"`
	BothMiss            int    `json:"both_miss"`
	Regressions         int    `json:"regressions"`
	Improvements        int    `json:"improvements"`
	StatusDisagreements int    `json:"status_disagreements"`
	FormatDisagreements int    `json:"format_disagreements"`
	BodyDisagreements   int    `json:"body_disagreements"`
}

func parseAppShadowArgs(args []string) (appShadowArgs, error) {
	if len(args) < 2 || args[0] != "compare-app-replay" || !packWrapPath(args[1]) {
		return appShadowArgs{}, al.Reject(al.Invalid)
	}
	out, err := parseAppComparisonSides(args[2:])
	if err != nil {
		return appShadowArgs{}, err
	}
	out.suite = args[1]
	return out, nil
}

func parseAppComparisonSides(args []string) (appShadowArgs, error) {
	var out appShadowArgs
	if len(args) < 8 || args[0] != "--baseline" || args[4] != "--candidate" {
		return out, al.Reject(al.Invalid)
	}
	for _, side := range []struct {
		dst   *appShadowSide
		start int
	}{{&out.baseline, 1}, {&out.candidate, 5}} {
		start := side.start
		if !packWrapPath(args[start]) || !packWrapPath(args[start+1]) || !formulaPin(args[start+2]) {
			return appShadowArgs{}, al.Reject(al.Invalid)
		}
		side.dst.manifest, side.dst.lock, side.dst.pin = args[start], args[start+1], args[start+2]
	}
	for flags := args[8:]; len(flags) > 0; flags = flags[3:] {
		if len(flags) < 3 || !packWrapPath(flags[1]) || !formulaPin(flags[2]) {
			return appShadowArgs{}, al.Reject(al.Invalid)
		}
		var side *appShadowSide
		switch flags[0] {
		case "--baseline-pack":
			side = &out.baseline
		case "--candidate-pack":
			side = &out.candidate
		default:
			return appShadowArgs{}, al.Reject(al.Invalid)
		}
		if len(side.opts.pinned) == maxHubPacks {
			return appShadowArgs{}, al.Reject(al.Limit)
		}
		side.opts.pinned = append(side.opts.pinned, formulaPack{path: flags[1], pin: flags[2]})
	}
	return out, nil
}

func appShadowSHA(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func loadAppShadowSide(ctx context.Context, atoms al.Snapshot, side appShadowSide) (*apphost.Application, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(side.lock, appLockMaxBytes)
	if err != nil {
		return nil, err
	}
	if appShadowSHA(raw) != side.pin {
		return nil, al.Reject(al.Conflict)
	}
	expected, err := decodeAppLock(raw)
	if err != nil {
		return nil, err
	}
	app, actual, err := rebuildAppLock(ctx, atoms, side.manifest, side.opts)
	if err != nil {
		return nil, err
	}
	if diffAppLocks(expected, actual).Status != "unchanged" {
		return nil, al.Reject(al.Conflict)
	}
	return app, nil
}

func newAppShadowRequest(ctx context.Context, tc appReplayCase) (*http.Request, error) {
	// This URL sets request metadata only; a transport or listener is
	// never created. The same bounded replay parser validates every target.
	req, err := http.NewRequestWithContext(ctx, tc.method, "http://replay.invalid"+tc.target, bytes.NewReader(tc.input))
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if tc.method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

type appShadowResponse struct {
	status int
	media  string
	body   any
}

func observeAppShadowResponse(ctx context.Context, app *apphost.Application, request *http.Request) (appShadowResponse, error) {
	var result appShadowResponse
	if ctx.Err() != nil {
		return result, al.Reject(al.Canceled)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, request)
	if ctx.Err() != nil {
		return result, al.Reject(al.Canceled)
	}
	if rec.Body.Len() > appShadowMaxBodyBytes {
		return result, al.Reject(al.Limit)
	}
	media, _, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
	if err != nil || rec.Code < 200 || rec.Code > 599 {
		return result, al.Reject(al.Invalid)
	}
	result.status, result.media = rec.Code, media
	switch media {
	case "application/json":
		result.body, err = al.Decode(rec.Body.Bytes())
		if err != nil {
			return appShadowResponse{}, err
		}
	case "text/plain", "text/html":
		result.body = rec.Body.String()
	default:
		return appShadowResponse{}, al.Reject(al.Invalid)
	}
	return result, nil
}

func (r appShadowResponse) matches(tc appReplayCase) bool {
	var media string
	switch tc.format {
	case "json":
		media = "application/json"
	case "text":
		media = "text/plain"
	case "html":
		media = "text/html"
	default:
		return false
	}
	return r.status == tc.status && r.media == media && reflect.DeepEqual(r.body, tc.expected)
}

func (report *appShadowReport) add(left, right appShadowResponse, tc appReplayCase) {
	l, r := left.matches(tc), right.matches(tc)
	if l {
		report.BaselineMatches++
	}
	if r {
		report.CandidateMatches++
	}
	switch {
	case l && r:
		report.BothMatch++
	case l:
		report.Regressions++
	case r:
		report.Improvements++
	default:
		report.BothMiss++
	}
	if left.status != right.status {
		report.StatusDisagreements++
	}
	if left.media != right.media {
		report.FormatDisagreements++
	} else if !reflect.DeepEqual(left.body, right.body) {
		report.BodyDisagreements++
	}
}

func appShadowCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, appShadowTimeout)
	defer cancel()
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	opts, err := parseAppShadowArgs(args)
	if err != nil {
		return fail(err)
	}
	raw, err := readHubFile(opts.suite, appReplaySuiteBytes)
	if err != nil {
		return fail(err)
	}
	v, err := al.Decode(raw)
	if err != nil {
		return fail(err)
	}
	cases, err := parseAppReplaySuite(v)
	if err != nil {
		return fail(err)
	}
	left, err := loadAppShadowSide(ctx, atoms, opts.baseline)
	if err != nil {
		return fail(err)
	}
	right, err := loadAppShadowSide(ctx, atoms, opts.candidate)
	if err != nil {
		return fail(err)
	}
	// Preflight request construction for the entire suite, not only each
	// case in turn. Neither side dispatches on a stale lock or bad suite.
	requests := make([][2]*http.Request, len(cases))
	for i, tc := range cases {
		for j := range requests[i] {
			req, err := newAppShadowRequest(ctx, tc)
			if err != nil {
				return fail(err)
			}
			requests[i][j] = req
		}
	}
	report := appShadowReport{
		Schema: 1, Status: "compared", SuiteSHA256: appShadowSHA(raw), BaselineLockSHA256: opts.baseline.pin,
		CandidateLockSHA256: opts.candidate.pin, Cases: len(cases),
	}
	// No network and no concurrent app executions: one local request per
	// side and case, paired in deterministic suite order.
	for i, tc := range cases {
		l, err := observeAppShadowResponse(ctx, left, requests[i][0])
		if err != nil {
			return fail(err)
		}
		r, err := observeAppShadowResponse(ctx, right, requests[i][1])
		if err != nil {
			return fail(err)
		}
		report.add(l, r, tc)
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return report, nil
}
