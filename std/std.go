// Package std supplies explicitly registered, deterministic data operations.
package std

import (
	"cmp"
	"context"
	"reflect"
	"sort"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

type handler func(al.Inputs) (any, error)

func add(r *al.Registry, name string, ports al.Ports, out al.Kind, fn handler) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: ports, Output: out, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) { return fn(i) }})
}

func Registry() *al.Registry {
	r := new(al.Registry)
	if err := Register(r); err != nil {
		panic(err)
	}
	return r
}

func Register(r *al.Registry) error {
	if e := registerSVGBar(r); e != nil {
		return e
	}
	if e := registerWordMLTextDOCX(r); e != nil {
		return e
	}
	if e := registerMailReportEML(r); e != nil {
		return e
	}
	if e := registerXLSXText(r); e != nil {
		return e
	}
	if e := registerWAVPCM16MonoSummary(r); e != nil {
		return e
	}
	if e := registerWAVPCM16StereoBalance(r); e != nil {
		return e
	}
	if e := registerWAVPCM16Quiet(r); e != nil {
		return e
	}
	if e := registerWAVPCM16Levels(r); e != nil {
		return e
	}
	if e := registerWAVPCM16(r); e != nil {
		return e
	}
	if e := registerGeoAreas(r); e != nil {
		return e
	}
	if e := registerODFText(r); e != nil {
		return e
	}
	if e := registerWordML(r); e != nil {
		return e
	}
	if e := registerCivilWallMinutes(r); e != nil {
		return e
	}
	if e := registerCivilRecurrence(r); e != nil {
		return e
	}
	if e := registerPrometheusText(r); e != nil {
		return e
	}
	if e := registerSQLiteIndexProjection(r); e != nil {
		return e
	}
	if e := registerSQLiteForeignKeyProjection(r); e != nil {
		return e
	}
	if e := registerSQLiteSchemaProjection(r); e != nil {
		return e
	}
	if e := registerSQLitePlans(r); e != nil {
		return e
	}
	if e := registerRecordFrontier(r); e != nil {
		return e
	}
	if e := registerWorkCalendar(r); e != nil {
		return e
	}
	if e := registerIntegerSeries(r); e != nil {
		return e
	}
	if e := registerCPIONewc(r); e != nil {
		return e
	}
	if e := registerTAR(r); e != nil {
		return e
	}
	if e := registerTextNormalize(r); e != nil {
		return e
	}
	if e := registerGeoProximity(r); e != nil {
		return e
	}
	if err := registerSourceAgreement(r); err != nil {
		return err
	}
	if err := registerScopedPresence(r); err != nil {
		return err
	}
	if err := registerMetricsFreshness(r); err != nil {
		return err
	}
	if err := registerCapacitySchedule(r); err != nil {
		return err
	}
	if err := registerArrayMatrix(r); err != nil {
		return err
	}
	if err := registerArraySequence(r); err != nil {
		return err
	}
	if err := registerRecordPivot(r); err != nil {
		return err
	}
	if err := registerSparsePivot(r); err != nil {
		return err
	}
	if err := registerGraphCycleImpact(r); err != nil {
		return err
	}
	if err := registerGraphComponents(r); err != nil {
		return err
	}
	if err := registerBipartiteMinCost(r); err != nil {
		return err
	}
	if err := registerBipartiteMatch(r); err != nil {
		return err
	}
	if err := registerGraphPathDiagnostics(r); err != nil {
		return err
	}
	if err := registerGraphCheckSchedule(r); err != nil {
		return err
	}
	if err := registerGraphListSchedule(r); err != nil {
		return err
	}
	if err := registerDependencyGraph(r); err != nil {
		return err
	}
	if err := registerObservedSchema(r); err != nil {
		return err
	}
	if err := registerRecordOrder(r); err != nil {
		return err
	}
	if err := registerRecordShape(r); err != nil {
		return err
	}
	if err := registerHistogram(r); err != nil {
		return err
	}
	if err := registerLatestRecords(r); err != nil {
		return err
	}
	if err := registerDistinctGroups(r); err != nil {
		return err
	}
	if err := registerRecordGroupStats(r); err != nil {
		return err
	}
	if err := registerRecordContractAudit(r); err != nil {
		return err
	}
	if err := registerCompoundReferenceAudit(r); err != nil {
		return err
	}
	if err := registerFunctionalDependency(r); err != nil {
		return err
	}
	if err := registerSequenceReconciliation(r); err != nil {
		return err
	}
	if err := registerRollforward(r); err != nil {
		return err
	}
	if err := registerPortablePathAudit(r); err != nil {
		return err
	}
	if err := registerJoinPreflight(r); err != nil {
		return err
	}
	if err := registerTagOverlap(r); err != nil {
		return err
	}
	if err := registerRecordsJoins(r); err != nil {
		return err
	}
	if err := registerReleaseDeadlines(r); err != nil {
		return err
	}
	if err := registerObservationRevisions(r); err != nil {
		return err
	}
	if err := registerRecordsKnownAsOf(r); err != nil {
		return err
	}
	if err := registerRecordsAsOf(r); err != nil {
		return err
	}
	if err := registerHistory(r); err != nil {
		return err
	}
	if err := registerScalarExtract(r); err != nil {
		return err
	}
	if err := registerRecordPointerStrings(r); err != nil {
		return err
	}
	if err := registerRecordAlignment(r); err != nil {
		return err
	}
	if err := registerSnapshotDiff(r); err != nil {
		return err
	}
	if err := registerSnapshotFieldChanges(r); err != nil {
		return err
	}
	if err := registerSnapshotFieldSummary(r); err != nil {
		return err
	}
	if err := registerObservationHistory(r); err != nil {
		return err
	}
	if err := registerUTF16Decode(r); err != nil {
		return err
	}
	if err := registerWindows1251Decode(r); err != nil {
		return err
	}
	if err := registerUTF16Encode(r); err != nil {
		return err
	}
	if err := registerGeoPointsJSON(r); err != nil {
		return err
	}
	if err := registerGeoPolygonJSON(r); err != nil {
		return err
	}
	if err := registerINI(r); err != nil {
		return err
	}
	if err := registerCalendarICS(r); err != nil {
		return err
	}
	if err := registerVCard(r); err != nil {
		return err
	}
	if err := registerXMLImport(r); err != nil {
		return err
	}
	if err := registerXMLExport(r); err != nil {
		return err
	}
	if err := registerSnapshotApply(r); err != nil {
		return err
	}
	if err := registerJSONPathProfile(r); err != nil {
		return err
	}
	if err := registerJSONIntake(r); err != nil {
		return err
	}
	if err := registerJSONSeq(r); err != nil {
		return err
	}
	if err := registerJSONLinesEncode(r); err != nil {
		return err
	}
	if err := registerJSONStructureValidation(r); err != nil {
		return err
	}
	if err := registerMailHeaders(r); err != nil {
		return err
	}
	if err := registerMailMultipartInventory(r); err != nil {
		return err
	}
	if err := registerMailPlainBody(r); err != nil {
		return err
	}
	if err := registerJSONLeafEdits(r); err != nil {
		return err
	}
	if err := registerRecordsThreeWayMerge(r); err != nil {
		return err
	}
	if err := registerJSONThreeWayMerge(r); err != nil {
		return err
	}
	if err := registerJSONPaths(r); err != nil {
		return err
	}
	if err := registerZIPChanges(r); err != nil {
		return err
	}
	if err := registerZIP(r); err != nil {
		return err
	}
	if err := registerZIPCreate(r); err != nil {
		return err
	}
	if err := registerGZIP(r); err != nil {
		return err
	}
	if err := moneyArithmetic(r); err != nil {
		return err
	}
	if err := moneyAllocation(r); err != nil {
		return err
	}
	if err := metricSamples(r); err != nil {
		return err
	}
	if err := registerRecordCoalesce(r); err != nil {
		return err
	}
	if err := registerAliasChains(r); err != nil {
		return err
	}
	if err := registerValueAliases(r); err != nil {
		return err
	}
	if err := registerIntervalPairing(r); err != nil {
		return err
	}
	if e := registerIntervalOverlapCount(r); e != nil {
		return e
	}
	if err := registerIntervalAllPairing(r); err != nil {
		return err
	}
	if err := registerCompoundCount(r); err != nil {
		return err
	}
	if err := registerRecordMultisetDiff(r); err != nil {
		return err
	}
	if err := registerRecordPointers(r); err != nil {
		return err
	}
	if err := registerTextLineRecords(r); err != nil {
		return err
	}
	if err := registerGroupLag(r); err != nil {
		return err
	}
	if err := registerGroupRollingSum(r); err != nil {
		return err
	}
	if err := registerGroupRunningSum(r); err != nil {
		return err
	}
	if err := registerGroupedWeightedMean(r); err != nil {
		return err
	}
	if err := registerLocalDecimal(r); err != nil {
		return err
	}
	if err := registerDeclaredFieldChanges(r); err != nil {
		return err
	}
	if err := registerRecordsForwardFill(r); err != nil {
		return err
	}
	if err := registerDependencyReadyAfter(r); err != nil {
		return err
	}
	if err := registerImageDimensions(r); err != nil {
		return err
	}
	if err := registerNetpbmPNG(r); err != nil {
		return err
	}
	if err := registerResizePNG(r); err != nil {
		return err
	}
	if err := registerPNGDiff(r); err != nil {
		return err
	}
	if err := registerPNGAlphaPad(r); err != nil {
		return err
	}
	if err := registerCropPNG(r); err != nil {
		return err
	}
	if err := registerRotatePNG(r); err != nil {
		return err
	}
	if err := registerTilePNG(r); err != nil {
		return err
	}
	if err := registerJPEGOrientation(r); err != nil {
		return err
	}
	if err := registerRasterHeader(r); err != nil {
		return err
	}
	if err := registerColumnTextProfile(r); err != nil {
		return err
	}
	if err := trailingTimeMetrics(r); err != nil {
		return err
	}
	if err := timeSessions(r); err != nil {
		return err
	}
	if err := metricSeries(r); err != nil {
		return err
	}
	if err := registerParcel(r); err != nil {
		return err
	}
	if err := registerUnitConversion(r); err != nil {
		return err
	}
	if err := registerBivariateInt(r); err != nil {
		return err
	}
	if err := registerKaplanMeier(r); err != nil {
		return err
	}
	if err := registerMetricsHysteresis(r); err != nil {
		return err
	}
	if err := registerPairedOrder(r); err != nil {
		return err
	}
	if err := registerBinaryScoreMetrics(r); err != nil {
		return err
	}
	if err := registerClassificationConfusion(r); err != nil {
		return err
	}
	if err := registerMetricsCUSUM(r); err != nil {
		return err
	}
	if err := registerRobustMetrics(r); err != nil {
		return err
	}
	if err := registerFreshBandRuns(r); err != nil {
		return err
	}
	if err := registerTimeWeightedQuantiles(r); err != nil {
		return err
	}
	if err := registerStepSeries(r); err != nil {
		return err
	}
	if err := registerMetricReconciliation(r); err != nil {
		return err
	}
	if err := registerTimeBuckets(r); err != nil {
		return err
	}
	if err := registerRegularBuckets(r); err != nil {
		return err
	}
	if err := registerWeightedRank(r); err != nil {
		return err
	}
	if err := registerTraceContext(r); err != nil {
		return err
	}
	if err := registerSSE(r); err != nil {
		return err
	}
	if err := registerSyslog(r); err != nil {
		return err
	}
	if err := registerTimeAvailability(r); err != nil {
		return err
	}
	if err := registerWeightedCapacity(r); err != nil {
		return err
	}
	if err := registerSequenceAudit(r); err != nil {
		return err
	}
	if err := registerStateTransitions(r); err != nil {
		return err
	}
	if err := registerStateCompare(r); err != nil {
		return err
	}
	if err := registerInternalIntervalGaps(r); err != nil {
		return err
	}
	if err := registerIntervalTime(r); err != nil {
		return err
	}
	if err := registerCivilInterop(r); err != nil {
		return err
	}
	if err := registerCivil(r); err != nil {
		return err
	}
	if err := registerPlainMarkdown(r); err != nil {
		return err
	}
	if err := registerSRT(r); err != nil {
		return err
	}
	if err := registerVTT(r); err != nil {
		return err
	}
	if err := registerCSVEscapeLocations(r); err != nil {
		return err
	}
	if err := registerCSVSchema(r); err != nil {
		return err
	}
	if err := registerWordText(r); err != nil {
		return err
	}
	if err := registerLineDiff(r); err != nil {
		return err
	}
	if err := registerPropertyCardsRows(r); err != nil {
		return err
	}
	if err := registerPropertyHouses(r); err != nil {
		return err
	}
	if err := registerPropertyScanRows(r); err != nil {
		return err
	}
	if err := registerPropertyReconciliation(r); err != nil {
		return err
	}
	if err := registerMRReference(r); err != nil {
		return err
	}
	if err := registerMRPolicy(r); err != nil {
		return err
	}
	if err := registerFixedWidth(r); err != nil {
		return err
	}
	if err := registerTextRedaction(r); err != nil {
		return err
	}
	if err := registerEditDistance(r); err != nil {
		return err
	}
	if err := registerGitNumstat(r); err != nil {
		return err
	}
	if err := registerGitStatus(r); err != nil {
		return err
	}
	if err := registerTextQuality(r); err != nil {
		return err
	}
	if err := dataQuality(r); err != nil {
		return err
	}
	if err := collections(r); err != nil {
		return err
	}
	if err := utilities(r); err != nil {
		return err
	}
	if e := transforms(r); e != nil {
		return e
	}
	if e := dataOps(r); e != nil {
		return e
	}
	if e := logic(r); e != nil {
		return e
	}
	for _, x := range []struct {
		name string
		p    al.Ports
		k    al.Kind
		run  handler
	}{
		{"text.trim", al.Ports{"text": al.String}, al.String, func(i al.Inputs) (any, error) { return strings.TrimSpace(i["text"].(string)), nil }},
		{"text.contains", al.Ports{"text": al.String, "part": al.String}, al.Bool, func(i al.Inputs) (any, error) { return strings.Contains(i["text"].(string), i["part"].(string)), nil }},
		{"json.decode", al.Ports{"text": al.String}, al.Object, func(i al.Inputs) (any, error) { return al.Decode([]byte(i["text"].(string))) }},
		{"records.count", al.Ports{"rows": al.Records}, al.Int, func(i al.Inputs) (any, error) { return int64(len(rows(i))), nil }},
		{"records.where_equal", al.Ports{"rows": al.Records, "field": al.String, "equals": al.String}, al.Records, where},
		{"records.where_bool", al.Ports{"rows": al.Records, "field": al.String, "equals": al.Bool}, al.Records, whereBool},
		{"records.difference_by", al.Ports{"rows": al.Records, "exclude": al.Records, "key": al.String}, al.Records, difference},
		{"records.unique_by", al.Ports{"rows": al.Records, "key": al.String, "policy": al.String}, al.Records, unique},
		{"records.group_count", al.Ports{"rows": al.Records, "key": al.String}, al.Object, group},
		{"records.sort_by", al.Ports{"rows": al.Records, "key": al.String}, al.Records, sortBy},
	} {
		if e := add(r, x.name, x.p, x.k, x.run); e != nil {
			return e
		}
	}
	return nil
}

func rows(i al.Inputs) []any { return i["rows"].([]any) }
func bad() (any, error)      { return nil, al.Reject(al.Invalid) }
func where(i al.Inputs) (any, error) {
	out := []any{}
	for _, row := range rows(i) {
		v, ok := row.(al.Inputs)[i["field"].(string)].(string)
		if !ok {
			return bad()
		}
		if v == i["equals"] {
			out = append(out, row)
		}
	}
	return out, nil
}

func whereBool(in al.Inputs) (any, error) {
	field, expected := in["field"].(string), in["equals"].(bool)
	if field == "" {
		return bad()
	}
	out := []any{}
	for _, raw := range rows(in) {
		value, ok := raw.(al.Inputs)[field].(bool)
		if !ok {
			return bad()
		}
		if value == expected {
			out = append(out, raw)
		}
	}
	return out, nil
}

func keys(a []any, k string) ([]any, error) {
	out := make([]any, len(a))
	var kind al.Kind
	for j, x := range a {
		v := x.(al.Inputs)[k]
		n := al.KindOf(v)
		if n != al.Int && n != al.String || kind != "" && kind != n {
			return nil, al.Reject(al.Invalid)
		}
		kind = n
		out[j] = v
	}
	return out, nil
}

func index(a []any, k string, policy string) (map[any]int, error) {
	if policy != "first" && policy != "last" && policy != "error" {
		return nil, al.Reject(al.Invalid)
	}
	xs, e := keys(a, k)
	if e != nil {
		return nil, e
	}
	idx := map[any]int{}
	for j, v := range xs {
		if _, dup := idx[v]; dup {
			if policy == "error" {
				return nil, al.Reject(al.Conflict)
			}
			if policy == "first" {
				continue
			}
		}
		idx[v] = j
	}
	return idx, nil
}

func difference(i al.Inputs) (any, error) {
	k := i["key"].(string)
	a := rows(i)
	b := i["exclude"].([]any)
	seen, e := index(b, k, "error")
	if e != nil {
		return nil, e
	}
	if _, e = index(a, k, "error"); e != nil {
		return nil, e
	}
	if len(a) > 0 && len(b) > 0 && reflect.TypeOf(a[0].(al.Inputs)[k]) != reflect.TypeOf(b[0].(al.Inputs)[k]) {
		return bad()
	}
	out := []any{}
	for _, x := range a {
		if _, ok := seen[x.(al.Inputs)[k]]; !ok {
			out = append(out, x)
		}
	}
	return out, nil
}

func unique(i al.Inputs) (any, error) {
	k := i["key"].(string)
	idx, e := index(rows(i), k, i["policy"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for j, x := range rows(i) {
		if idx[x.(al.Inputs)[k]] == j {
			out = append(out, x)
		}
	}
	return out, nil
}

func group(i al.Inputs) (any, error) {
	counts := map[string]int64{}
	for _, x := range rows(i) {
		k, ok := x.(al.Inputs)[i["key"].(string)].(string)
		if !ok {
			return bad()
		}
		counts[k]++
	}
	return counts, nil
}

func sortBy(i al.Inputs) (any, error) {
	k := i["key"].(string)
	a := rows(i)
	if _, e := keys(a, k); e != nil {
		return nil, e
	}
	sort.SliceStable(a, func(x, y int) bool {
		l, r := a[x].(al.Inputs)[k], a[y].(al.Inputs)[k]
		if s, ok := l.(string); ok {
			return cmp.Less(s, r.(string))
		}
		return l.(int64) < r.(int64)
	})
	return a, nil
}
