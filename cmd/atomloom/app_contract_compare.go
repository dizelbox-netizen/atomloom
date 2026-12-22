package main

import (
	"cmp"
	"context"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

type appContractRouteChange struct {
	Method  string   `json:"method"`
	Path    string   `json:"path"`
	Reasons []string `json:"reasons"`
}

type appContractCompareReport struct {
	Schema                 int                      `json:"schema"`
	Status                 string                   `json:"status"`
	BaselineLockSHA256     string                   `json:"baseline_lock_sha256"`
	CandidateLockSHA256    string                   `json:"candidate_lock_sha256"`
	StructuralChanged      bool                     `json:"structural_changed"`
	SharedRoutePlanChanged bool                     `json:"shared_route_plan_changed"`
	Routes                 []appContractRouteChange `json:"routes"`
}

func appContractCompareCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	opts, err := parseAppComparisonSides(args)
	if err != nil {
		return fail(err)
	}
	baseline, err := loadAppShadowSide(ctx, atoms, opts.baseline)
	if err != nil {
		return fail(err)
	}
	candidate, err := loadAppShadowSide(ctx, atoms, opts.candidate)
	if err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return compareAppContracts(baseline.Contract(), candidate.Contract(), opts.baseline.pin, opts.candidate.pin), nil
}

func compareAppContracts(before, after apphost.AppContract, beforePin, afterPin string) appContractCompareReport {
	out := appContractCompareReport{Schema: 1, Status: "unchanged", BaselineLockSHA256: beforePin,
		CandidateLockSHA256: afterPin, Routes: []appContractRouteChange{}}
	type routeID struct{ method, path string }
	index := func(routes []apphost.RouteContract) map[routeID]apphost.RouteContract {
		m := make(map[routeID]apphost.RouteContract, len(routes))
		for _, route := range routes {
			m[routeID{route.Method, route.Path}] = route
		}
		return m
	}

	old, new := index(before.Routes), index(after.Routes)
	for key, b := range old {
		a, ok := new[key]
		row := appContractRouteChange{Method: key.method, Path: key.path}
		if !ok {
			row.Reasons = []string{"removed"}
		} else {
			if b.Request != a.Request {
				row.Reasons = append(row.Reasons, "request_encoding_changed")
			}
			if !reflect.DeepEqual(b.InputSchema, a.InputSchema) {
				row.Reasons = append(row.Reasons, "request_schema_changed")
			}
			if b.ResponseType != a.ResponseType {
				row.Reasons = append(row.Reasons, "response_media_changed")
			}
			if !reflect.DeepEqual(b.OutputSchema, a.OutputSchema) {
				row.Reasons = append(row.Reasons, "response_schema_changed")
			}
		}
		out.StructuralChanged = out.StructuralChanged || len(row.Reasons) > 0
		if ok && b.PlanHash != a.PlanHash {
			out.SharedRoutePlanChanged = true
			row.Reasons = append(row.Reasons, "plan_changed")
		}
		if len(row.Reasons) > 0 {
			out.Routes = append(out.Routes, row)
		}
	}
	for key := range new {
		if _, ok := old[key]; !ok {
			out.StructuralChanged = true
			out.Routes = append(out.Routes, appContractRouteChange{key.method, key.path, []string{"added"}})
		}
	}
	if len(out.Routes) > 0 {
		out.Status = "changed"
	}
	slices.SortFunc(out.Routes, func(a, b appContractRouteChange) int {
		if n := cmp.Compare(a.Method, b.Method); n != 0 {
			return n
		}
		return cmp.Compare(a.Path, b.Path)
	})
	return out
}
