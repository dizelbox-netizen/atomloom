package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

type propertyCapacityReport struct {
	ImportsUsed         int   `json:"imports_used"`
	ImportsMax          int   `json:"imports_max"`
	LastCommittedAt     int64 `json:"last_committed_captured_at"`
	BatchCapReached     bool  `json:"batch_cap_reached"`
	ScanBytesMax        int   `json:"scan_bytes_max"`
	StateBytesMax       int   `json:"state_bytes_max"`
	RecordBytesMax      int   `json:"record_bytes_max"`
	ListingCountMax     int   `json:"listing_count_max"`
	PricePointsMax      int   `json:"price_points_per_listing_max"`
	HTMLCombinedRowsMax int   `json:"html_combined_rows_max"`
}

func propertyCapacityCommand(ctx context.Context, args []string) (any, error) {
	if len(args) != 3 || args[0] != "property-capacity" || args[1] != "--store" || !packWrapPath(args[2]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	record, err := readPropertyReportRegistry(args[2])
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	used := len(record.History) // the existing store decoder requires nonempty history
	return propertyCapacityReport{
		ImportsUsed:         used,
		ImportsMax:          propertyRegistryMaxImports,
		LastCommittedAt:     record.History[used-1].CapturedAt,
		BatchCapReached:     used == propertyRegistryMaxImports,
		ScanBytesMax:        propertyRegistryScanBytes,
		StateBytesMax:       propertyRegistryStateBytes,
		RecordBytesMax:      propertyRegistryRecordBytes,
		ListingCountMax:     propertyRegistryMaxListings,
		PricePointsMax:      propertyRegistryPricePoints,
		HTMLCombinedRowsMax: propertyReportMaxRows,
	}, nil
}
