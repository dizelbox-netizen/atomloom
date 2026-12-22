package lab

import "github.com/dizelbox-netizen/atomloom/provenance"

const (
	MaxSourcePolicyBytes   = provenance.MaxSourcePolicyBytes
	MaxSourceManifestBytes = provenance.MaxSourceManifestBytes
	MaxSourceCount         = provenance.MaxSourceCount
	MaxSourceEvidenceBytes = provenance.MaxSourceEvidenceBytes
	MaxSourceEvidenceTotal = provenance.MaxSourceEvidenceTotal
)

type (
	SourceEvidence        = provenance.SourceEvidence
	SourceInventoryItem   = provenance.SourceInventoryItem
	SourceInventoryReport = provenance.SourceInventoryReport
)

// InspectSourceInventory preserves the Lab entry point for the offline
// provenance gate. It only uses explicit caller-supplied byte snapshots.
func InspectSourceInventory(policyRaw, manifestRaw []byte, manifestSHA256 string, evidence []SourceEvidence) (SourceInventoryReport, error) {
	return provenance.InspectSourceInventory(policyRaw, manifestRaw, manifestSHA256, evidence)
}
