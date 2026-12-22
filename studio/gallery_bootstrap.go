package studio

import "bytes"

const galleryMarker = "ATOMLOOM_EMBEDDED_EXAMPLE_DATA"
const maxGalleryBytes = 128 << 10
const lazyGalleryID = "kirov-two-card-replay"
const lazyKirovSavedBatchID = "kirov-saved-card-batch"
const lazyReconcileID = "xlsx-csv-reconcile"
const lazyCalendarOverlapID = "calendar-utc-overlaps"
const lazyINISummaryID = "ini-snapshot-summary"
const lazyGeoJSONPointsID = "geojson-point-collection-filter"
const lazyReleaseAwareID = "release-aware-monitoring"
const lazyGeoJSONPolygonID = "geojson-polygon-filter"

const maxLazyGalleryFormula = 24 << 10
const maxLazyGalleryInputs = 12 << 10

type galleryExample struct {
	Formula   string `json:"formula"`
	Inputs    string `json:"inputs"`
	Alternate string `json:"alternate,omitempty"`
	Lazy      bool   `json:"lazy,omitempty"`
}

func embedGallery(page []byte) []byte {
	// Use the default HTML-safe marshaler: the JSON data block is inert and
	// no embedded fixture string can terminate it. This does not require an
	// inline-script CSP exception or an extra resource request.
	data, err := galleryPayload()
	if err != nil || len(data) > maxGalleryBytes {
		data = []byte("{}")
	}
	return bytes.Replace(page, []byte(galleryMarker), data, 1)
}
