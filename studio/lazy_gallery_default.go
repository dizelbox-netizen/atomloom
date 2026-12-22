//go:build !atomloom_experimental_no_legacy_gallery

package studio

import (
	al "github.com/dizelbox-netizen/atomloom"
	calendarutcoverlaps "github.com/dizelbox-netizen/atomloom/examples/calendar-utc-overlaps"
	geojsonpointcollectionfilter "github.com/dizelbox-netizen/atomloom/examples/geojson-point-collection-filter"
	geojsonpolygonfilter "github.com/dizelbox-netizen/atomloom/examples/geojson-polygon-filter"
	inisnapshotsummary "github.com/dizelbox-netizen/atomloom/examples/ini-snapshot-summary"
	kirovsavedbatch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
	kirovtwocardreplay "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	releaseawaremonitoring "github.com/dizelbox-netizen/atomloom/examples/release-aware-monitoring"
	xlscsv "github.com/dizelbox-netizen/atomloom/examples/xlsx-csv-reconcile"
	"strings"
)

const noLegacyGallery = false

func loadLegacyGallery(id string) (formula, inputs string, found bool, result error) {
	switch id {
	case lazyGalleryID:
		formula, inputs = kirovtwocardreplay.Fixture()
	case lazyKirovSavedBatchID:
		var err error
		formula, inputs, err = kirovsavedbatch.Fixture()
		if err != nil {
			return "", "", true, err
		}
	case lazyReconcileID:
		formula, inputs = xlscsv.Fixture()
	case lazyCalendarOverlapID:
		formula, inputs = calendarutcoverlaps.Fixture()
	case lazyINISummaryID:
		formula, inputs = inisnapshotsummary.Fixture()
	case lazyReleaseAwareID:
		formula, inputs = releaseawaremonitoring.Fixture()
	case lazyGeoJSONPointsID:
		formula, inputs = geojsonpointcollectionfilter.Fixture()
	case lazyGeoJSONPolygonID:
		formula, inputs = geojsonpolygonfilter.Fixture()
	default:
		if prefix, fixture := legacyDeferredGallery(id); fixture != nil {
			formula, inputs = fixture()
			if !strings.HasPrefix(formula, prefix) {
				return "", "", true, al.Reject(al.Invalid)
			}
			break
		}
		return "", "", false, nil
	}
	return formula, inputs, true, nil
}
