//go:build !atomloom_experimental_no_legacy_gallery

package studio

import (
	"encoding/json"

	addresskeyreview "github.com/dizelbox-netizen/atomloom/examples/address-key-review"
	benchmarkedfrontier "github.com/dizelbox-netizen/atomloom/examples/benchmarked-frontier"
	calendarexport "github.com/dizelbox-netizen/atomloom/examples/calendar-export"
	calendarutcoverlaps "github.com/dizelbox-netizen/atomloom/examples/calendar-utc-overlaps"
	capacitygrid "github.com/dizelbox-netizen/atomloom/examples/capacity-grid"
	columntextaudit "github.com/dizelbox-netizen/atomloom/examples/column-text-audit"
	declaredapifielddiff "github.com/dizelbox-netizen/atomloom/examples/declared-api-field-diff"
	delimitedtable "github.com/dizelbox-netizen/atomloom/examples/delimited-table-transfer"
	dsvdelimiteraudit "github.com/dizelbox-netizen/atomloom/examples/dsv-delimiter-audit"
	eventsessions "github.com/dizelbox-netizen/atomloom/examples/event-sessions"
	explicitdecimalimport "github.com/dizelbox-netizen/atomloom/examples/explicit-decimal-import"
	fixedwidthaudit "github.com/dizelbox-netizen/atomloom/examples/fixedwidth-audit"
	geojsonpointcollectionfilter "github.com/dizelbox-netizen/atomloom/examples/geojson-point-collection-filter"
	geojsonpolygonfilter "github.com/dizelbox-netizen/atomloom/examples/geojson-polygon-filter"
	groupedexportfill "github.com/dizelbox-netizen/atomloom/examples/grouped-export-fill"
	housepolygonregistry "github.com/dizelbox-netizen/atomloom/examples/house-polygon-registry"
	ifbranchreport "github.com/dizelbox-netizen/atomloom/examples/if-branch-report"
	inisnapshotsummary "github.com/dizelbox-netizen/atomloom/examples/ini-snapshot-summary"
	inventory "github.com/dizelbox-netizen/atomloom/examples/inventory-loss-scan"
	invoicetotal "github.com/dizelbox-netizen/atomloom/examples/invoice-total"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	kirovobservationreconcile "github.com/dizelbox-netizen/atomloom/examples/kirov-observation-reconcile"
	kirovtwocardreplay "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	libreofficeworksheet "github.com/dizelbox-netizen/atomloom/examples/libreoffice-worksheet"
	listingshtmlworkflow "github.com/dizelbox-netizen/atomloom/examples/listings-html-workflow"

	lockedmcpstudio "github.com/dizelbox-netizen/atomloom/examples/locked-mcp-studio"
	nestedrecordprojection "github.com/dizelbox-netizen/atomloom/examples/nested-record-projection"
	newopenitems "github.com/dizelbox-netizen/atomloom/examples/new-open-items"

	pngcontactsheet "github.com/dizelbox-netizen/atomloom/examples/png-contact-sheet"
	purefold "github.com/dizelbox-netizen/atomloom/examples/pure-fold"
	purescan "github.com/dizelbox-netizen/atomloom/examples/pure-scan"
	releaseawaremonitoring "github.com/dizelbox-netizen/atomloom/examples/release-aware-monitoring"
	scheduledcapacity "github.com/dizelbox-netizen/atomloom/examples/scheduled-capacity"

	sourcecoverage "github.com/dizelbox-netizen/atomloom/examples/source-coverage"
	sparseworksheet "github.com/dizelbox-netizen/atomloom/examples/sparse-worksheet"
	sparseworksheetpivot "github.com/dizelbox-netizen/atomloom/examples/sparse-worksheet-pivot"
	sqlitepreparebatch "github.com/dizelbox-netizen/atomloom/examples/sqlite-prepare-batch"
	textfilter "github.com/dizelbox-netizen/atomloom/examples/text-filter"
	typedcolumnaliases "github.com/dizelbox-netizen/atomloom/examples/typed-column-aliases"
	typedxmlexport "github.com/dizelbox-netizen/atomloom/examples/typed-xml-export"
	utf16tsvexport "github.com/dizelbox-netizen/atomloom/examples/utf16-tsv-export"
	utf16tsvimport "github.com/dizelbox-netizen/atomloom/examples/utf16-tsv-import"
	weightedcapacity "github.com/dizelbox-netizen/atomloom/examples/weighted-capacity"
	xlscsv "github.com/dizelbox-netizen/atomloom/examples/xlsx-csv-reconcile"
	ziptextbundle "github.com/dizelbox-netizen/atomloom/examples/zip-text-bundle"
)

// legacyDeferredGallery is the closed set of previously inline ordinary
// cards eligible for the unchanged builtin_example response. The cards keep
// their existing static presentation and exact embedded source/sample bytes.
func legacyDeferredGallery(key string) (string, func() (string, string)) {
	switch key {
	case "address-key-review":
		return "loom bundle 1;", addresskeyreview.Fixture
	case "address-pair-review":
		return "loom bundle 1;", addresskeyreview.PairFixture
	case "kirov-observation-reconcile":
		return "loom bundle 1;", kirovobservationreconcile.Fixture
	case "capacity-grid":
		return "loom bundle 1;", capacitygrid.Fixture
	case "scheduled-capacity":
		return "loom 1;", scheduledcapacity.Fixture
	default:
		return "", nil
	}
}

func isLazyGalleryID(key string) bool {
	if _, ok := managedGallery[key]; ok {
		return true
	}
	_, deferred := legacyDeferredGallery(key)
	return deferred != nil || key == lazyGalleryID || key == lazyKirovSavedBatchID || key == lazyReconcileID || key == lazyCalendarOverlapID || key == lazyINISummaryID || key == lazyGeoJSONPolygonID || key == lazyGeoJSONPointsID || key == lazyReleaseAwareID
}

func galleryExamples() map[string]galleryExample {
	fixedFormula, fixedInput := fixedwidthaudit.Fixture()
	capacityFormula, capacityInput := weightedcapacity.Fixture()
	schedule, scheduleInput := scheduledcapacity.Fixture()
	openFormula, openInput := newopenitems.Fixture()
	listingFormula, listingInput := listingshtmlworkflow.Fixture()
	text, input := inventory.Fixture()
	addressFormula, addressInput := addresskeyreview.Fixture()
	pairs, pairInput := addresskeyreview.PairFixture()
	gridFormula, gridInput := capacitygrid.Fixture()
	frontFormula, frontInput := benchmarkedfrontier.Fixture()
	sqlFormula, sqlInput := sqlitepreparebatch.Fixture()
	sourceFormula, sourceInput := sourcecoverage.Fixture()
	invoiceFormula, invoiceInputs := invoicetotal.Fixture()
	delimitedFormula, delimitedInput := delimitedtable.Fixture()
	events, eventInputs := eventsessions.Fixture()
	qualityFormula, qualityInput := columntextaudit.Fixture()
	rasterFormula, rasterInputs := pngResizeSample()
	filterFormula, filterInputs := textfilter.Fixture()
	groupedFormula, groupedInputs := groupedexportfill.Fixture()
	apiDiffFormula, apiDiffInputs := declaredapifielddiff.Fixture()
	decimalFormula, decimalInput := explicitdecimalimport.Fixture()
	nestedFormula, nestedInput := nestedrecordprojection.Fixture()
	aliasFormula, aliasInput := typedcolumnaliases.Fixture()
	foldFormula, foldInput := purefold.Fixture()
	scanFormula, scanInput := purescan.Fixture()
	auditFormula, auditInputs := dsvdelimiteraudit.Fixture()
	cropFormula, cropInputs := pngCropSample()
	prepareFormula, prepareInputs := pngPreparationSample()
	contactFormula, contactInputs := pngcontactsheet.Fixture()
	utf16Formula, utf16Inputs := utf16tsvimport.Fixture()
	exportFormula, exportInputs := utf16tsvexport.Fixture()
	zipFormula, zipInputs := ziptextbundle.Fixture()
	twoCards, twoInputs := kirovtwocardreplay.Fixture()
	observationReconcile, reconcileInputs := kirovobservationreconcile.Fixture()
	xmlExportFormula, xmlExportInputs := typedxmlexport.Fixture()
	worksheetFormula, worksheetInputs := sparseworksheet.Fixture()
	pivotFormula, pivotInputs := sparseworksheetpivot.Fixture()
	xlsxFormula, xlsxInputs := libreofficeworksheet.Fixture()
	reconcileXLSX, reconcileCSV := xlscsv.Fixture()
	ifFormula, ifInputs := ifbranchreport.Fixture()
	calendarExportFormula, calendarExportInputs := calendarexport.Fixture()
	capacityWorkspaceFormula, capacityWorkspaceInputs := lockedmcpstudio.Fixture()
	iniSummary, iniInputs := inisnapshotsummary.Fixture()
	pointsFormula, pointsInputs := geojsonpointcollectionfilter.Fixture()
	polygonFormula, polygonInputs := geojsonpolygonfilter.Fixture()
	releaseFormula, releaseInputs := releaseawaremonitoring.Fixture()
	overlapFormula, overlapInputs := calendarutcoverlaps.Fixture()
	return map[string]galleryExample{
		"if-branch-report":            {Formula: ifFormula, Inputs: ifInputs},
		lazyCalendarOverlapID:         {Formula: overlapFormula, Inputs: overlapInputs},
		lazyReleaseAwareID:            {Formula: releaseFormula, Inputs: releaseInputs},
		lazyGeoJSONPointsID:           {Formula: pointsFormula, Inputs: pointsInputs},
		lazyGeoJSONPolygonID:          {Formula: polygonFormula, Inputs: polygonInputs},
		lazyINISummaryID:              {Formula: iniSummary, Inputs: iniInputs},
		"locked-mcp-studio":           {Formula: capacityWorkspaceFormula, Inputs: capacityWorkspaceInputs},
		"calendar-export":             {Formula: calendarExportFormula, Inputs: calendarExportInputs},
		lazyReconcileID:               {Formula: reconcileXLSX, Inputs: reconcileCSV},
		"libreoffice-worksheet":       {Formula: xlsxFormula, Inputs: xlsxInputs},
		"sparse-worksheet-pivot":      {Formula: pivotFormula, Inputs: pivotInputs},
		"sparse-worksheet":            {Formula: worksheetFormula, Inputs: worksheetInputs},
		"typed-xml-export":            {Formula: xmlExportFormula, Inputs: xmlExportInputs},
		"kirov-observation-reconcile": {Formula: observationReconcile, Inputs: reconcileInputs},
		lazyGalleryID:                 {Formula: twoCards, Inputs: twoInputs},
		lazyKirovSavedBatchID:         {Lazy: true},
		"zip-text-bundle":             {Formula: zipFormula, Inputs: zipInputs},
		"utf16-tsv-export":            {Formula: exportFormula, Inputs: exportInputs},
		"utf16-tsv-import":            {Formula: utf16Formula, Inputs: utf16Inputs},
		"png-contact-sheet":           {Formula: contactFormula, Inputs: contactInputs},
		"png-preparation":             {Formula: prepareFormula, Inputs: prepareInputs},
		"png-pixel-crop":              {Formula: cropFormula, Inputs: cropInputs},
		"dsv-delimiter-audit":         {Formula: auditFormula, Inputs: auditInputs},
		"pure-scan":                   {Formula: scanFormula, Inputs: scanInput},
		"pure-fold":                   {Formula: foldFormula, Inputs: foldInput},
		"typed-column-aliases":        {Formula: aliasFormula, Inputs: aliasInput},
		"nested-record-projection":    {Formula: nestedFormula, Inputs: nestedInput},
		"explicit-decimal-import":     {Formula: decimalFormula, Inputs: decimalInput},
		"declared-api-field-diff":     {Formula: apiDiffFormula, Inputs: apiDiffInputs},
		"grouped-export-fill":         {Formula: groupedFormula, Inputs: groupedInputs},
		"text-filter":                 {Formula: filterFormula, Inputs: filterInputs},
		"raster-pixel-resize":         {Formula: rasterFormula, Inputs: rasterInputs},
		"column-text-audit":           {Formula: qualityFormula, Inputs: qualityInput},
		"event-sessions":              {Formula: events, Inputs: eventInputs},
		"delimited-table-transfer":    {Formula: delimitedFormula, Inputs: delimitedInput},
		"invoice-total":               {Formula: invoiceFormula, Inputs: invoiceInputs},
		"source-coverage":             {Formula: sourceFormula, Inputs: sourceInput},
		"sqlite-prepare-batch":        {Formula: sqlFormula, Inputs: sqlInput},
		"lab-frontier":                {Formula: frontFormula, Inputs: frontInput},
		"capacity-grid":               {Formula: gridFormula, Inputs: gridInput},
		"address-pair-review":         {Formula: pairs, Inputs: pairInput},
		"address-key-review":          {Formula: addressFormula, Inputs: addressInput},
		"inventory-loss":              {Formula: text, Inputs: input},
		"kirov-live":                  {Formula: kirov.WorkflowFormula(), Inputs: "{}"},
		"house-polygon-registry":      {Formula: housepolygonregistry.Formula()},
		"house-kirov-prepared":        {Formula: housepolygonregistry.Formula(), Inputs: housepolygonregistry.KirovPrepared()},
		"fixedwidth-audit":            {Formula: fixedFormula, Inputs: fixedInput},
		"scheduled-capacity":          {Formula: schedule, Inputs: scheduleInput},
		"weighted-capacity":           {Formula: capacityFormula, Inputs: capacityInput},
		"listings-html-workflow":      {Formula: listingFormula, Inputs: listingInput},
		"new-open-items":              {Formula: openFormula, Inputs: openInput},
	}
}

func galleryPayload() ([]byte, error) {
	all := galleryExamples()
	// Managed examples are listed as bounded metadata by gallery_list_v1.
	// Keep the curated static/legacy bootstrap independent of roster size.
	projected := make(map[string]any, len(all))
	for key, fixture := range all {
		if isLazyGalleryID(key) {
			projected[key] = map[string]bool{"lazy": true}
		} else {
			projected[key] = fixture
		}
	}
	return json.Marshal(projected)
}
