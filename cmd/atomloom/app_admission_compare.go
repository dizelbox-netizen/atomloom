package main

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const appAdmissionCompareMaxCases = 32
const appAdmissionCompareSuiteBytes = 256 << 10
const appAdmissionCompareCaseBytes = 64 << 10

type appAdmissionCase struct {
	Index  int    `json:"index"`
	Status string `json:"status"`
}

type appAdmissionCompareReport struct {
	Schema              int                `json:"schema"`
	Status              string             `json:"status"`
	Method              string             `json:"method"`
	Path                string             `json:"path"`
	BaselineLockSHA256  string             `json:"baseline_lock_sha256"`
	CandidateLockSHA256 string             `json:"candidate_lock_sha256"`
	BaselinePlanSHA256  string             `json:"baseline_plan_sha256"`
	CandidatePlanSHA256 string             `json:"candidate_plan_sha256"`
	SuiteSHA256         string             `json:"suite_sha256"`
	Cases               int                `json:"cases"`
	BothAdmitted        int                `json:"both_admitted"`
	BaselineOnly        int                `json:"baseline_only"`
	CandidateOnly       int                `json:"candidate_only"`
	NeitherAdmitted     int                `json:"neither_admitted"`
	Outcomes            []appAdmissionCase `json:"outcomes"`
}

func decodeAppAdmissionSuite(ctx context.Context, raw []byte) ([]al.Inputs, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > appAdmissionCompareSuiteBytes {
		return nil, al.Reject(al.Limit)
	}
	decoded, e := al.Decode(raw)
	if e != nil {
		return nil, e
	}
	doc, ok := decoded.(al.Inputs)
	if !ok || len(doc) != 2 || doc["schema"] != int64(1) {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := doc["inputs"].([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > appAdmissionCompareMaxCases {
		return nil, al.Reject(al.Limit)
	}
	out := make([]al.Inputs, 0, len(rows))
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		input, ok := row.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		// Bound the representation used by the existing typed normalizer.
		b, e := json.Marshal(input)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(b) > appAdmissionCompareCaseBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, input)
	}
	return out, nil
}

func compareOneAppAdmission(ctx context.Context, app *apphost.Application, path, pin string, input al.Inputs) (bool, error) {
	err := app.CheckPOSTRequest(ctx, path, pin, input)
	if err == nil {
		return true, nil
	}
	// Cases were decoded at a deeper level inside the suite and limited to
	// 64KiB after normalization. Thus the native JSON size/depth limit is
	// unreachable here; a Limit is the declared record max_items guard.
	switch al.CodeOf(err) {
	case al.Invalid, al.Limit:
		return false, nil
	default:
		return false, err
	}
}

func appAdmissionCompareCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	if ctx == nil {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	if len(args) < 14 || !packWrapPath(args[0]) || !formulaPin(args[1]) || args[2] != "POST" ||
		!appLockPath(args[3]) || !formulaPin(args[4]) || !formulaPin(args[5]) {
		return fail(al.Reject(al.Invalid))
	}
	opts, err := parseAppComparisonSides(args[6:])
	if err != nil {
		return fail(err)
	}
	path := args[3]
	left, err := loadAppShadowSide(ctx, atoms, opts.baseline)
	if err != nil {
		return fail(err)
	}
	right, err := loadAppShadowSide(ctx, atoms, opts.candidate)
	if err != nil {
		return fail(err)
	}
	if err = left.CheckPureJSONRoute(ctx, "POST", path, args[4]); err != nil {
		return fail(err)
	}
	if err = right.CheckPureJSONRoute(ctx, "POST", path, args[5]); err != nil {
		return fail(err)
	}
	raw, err := readHubFile(args[0], appAdmissionCompareSuiteBytes)
	if err != nil {
		return fail(err)
	}
	if appShadowSHA(raw) != args[1] {
		return fail(al.Reject(al.Conflict))
	}
	inputs, err := decodeAppAdmissionSuite(ctx, raw)
	if err != nil {
		return fail(err)
	}
	out := appAdmissionCompareReport{Schema: 1, Status: "compared_admission", Method: "POST", Path: path,
		BaselineLockSHA256: opts.baseline.pin, CandidateLockSHA256: opts.candidate.pin,
		BaselinePlanSHA256: args[4], CandidatePlanSHA256: args[5], SuiteSHA256: args[1],
		Cases: len(inputs), Outcomes: make([]appAdmissionCase, 0, len(inputs))}
	for i, input := range inputs {
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		a, err := compareOneAppAdmission(ctx, left, path, args[4], input)
		if err != nil {
			return fail(err)
		}
		b, err := compareOneAppAdmission(ctx, right, path, args[5], input)
		if err != nil {
			return fail(err)
		}
		status := "neither_admitted"
		switch {
		case a && b:
			out.BothAdmitted++
			status = "both_admitted"
		case a:
			out.BaselineOnly++
			status = "baseline_only"
		case b:
			out.CandidateOnly++
			status = "candidate_only"
		default:
			out.NeitherAdmitted++
		}
		out.Outcomes = append(out.Outcomes, appAdmissionCase{Index: i + 1, Status: status})
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return out, nil
}
