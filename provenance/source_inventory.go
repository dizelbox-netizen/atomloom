package provenance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxSourcePolicyBytes         = 16 << 10
	MaxSourceManifestBytes       = 128 << 10
	MaxSourceCount               = 64
	MaxSourceEvidenceBytes       = 4 << 20
	MaxSourceEvidenceTotal       = 16 << 20
	maxSourcePolicyEntries       = 32
	maxSourceUnix          int64 = 253402300799
)

// SourceEvidence holds exact bytes explicitly supplied by the caller. Nil
// Bytes is valid evidence for an empty file; omission means no evidence.
type SourceEvidence struct {
	ID    string
	Bytes []byte
}

type SourceInventoryItem struct {
	ID                 string   `json:"id"`
	Eligibility        string   `json:"eligibility"`
	EligibilityReasons []string `json:"eligibility_reasons"`
	Proof              string   `json:"proof"`
	Ready              bool     `json:"ready"`
}

type SourceInventoryReport struct {
	Schema         int                   `json:"schema"`
	ManifestSHA256 string                `json:"manifest_sha256"`
	Sources        []SourceInventoryItem `json:"sources"`
	Ready          int                   `json:"ready"`
}

type sourceInterval struct {
	Start int64 `json:"start_unix"`
	End   int64 `json:"end_unix"`
}

type sourcePolicy struct {
	Schema    int            `json:"schema"`
	Origins   []string       `json:"allowed_origins"`
	Formats   []string       `json:"allowed_formats"`
	Coverage  sourceInterval `json:"coverage"`
	Reference int64          `json:"reference_unix"`
	MaxAge    int64          `json:"max_age_seconds"`
}

type sourceRecord struct {
	ID       string         `json:"id"`
	Origin   string         `json:"origin"`
	Format   string         `json:"format"`
	Revision string         `json:"revision"`
	Acquired int64          `json:"acquired_unix"`
	Coverage sourceInterval `json:"coverage"`
	SHA256   string         `json:"sha256"`
}

type sourceManifest struct {
	Schema  int            `json:"schema"`
	Sources []sourceRecord `json:"sources"`
}

// InspectSourceInventory checks declared eligibility separately from proof of
// exact local bytes. Ready does not attest factual provenance or grant authority.
func InspectSourceInventory(policyRaw, manifestRaw []byte, manifestSHA256 string, evidence []SourceEvidence) (SourceInventoryReport, error) {
	var zero SourceInventoryReport
	if len(policyRaw) > MaxSourcePolicyBytes || len(manifestRaw) > MaxSourceManifestBytes || len(evidence) > MaxSourceCount {
		return zero, al.Reject(al.Limit)
	}
	if !validSourceDigest(manifestSHA256) {
		return zero, al.Reject(al.Invalid)
	}
	if sourceDigest(manifestRaw) != manifestSHA256 {
		return zero, al.Reject(al.Conflict)
	}
	p, origins, formats, err := parseSourcePolicy(policyRaw)
	if err != nil {
		return zero, err
	}
	rows, err := parseSourceManifest(manifestRaw)
	if err != nil {
		return zero, err
	}
	known := make(map[string]bool, len(rows))
	for _, row := range rows {
		known[row.ID] = true
	}
	local := make(map[string][]byte, len(evidence))
	total := 0
	for _, item := range evidence {
		_, duplicate := local[item.ID]
		if !known[item.ID] || duplicate {
			return zero, al.Reject(al.Invalid)
		}
		if len(item.Bytes) > MaxSourceEvidenceBytes || len(item.Bytes) > MaxSourceEvidenceTotal-total {
			return zero, al.Reject(al.Limit)
		}
		total += len(item.Bytes)
		local[item.ID] = item.Bytes
	}

	report := SourceInventoryReport{Schema: 1, ManifestSHA256: manifestSHA256, Sources: make([]SourceInventoryItem, 0, len(rows))}
	for _, row := range rows {
		item := SourceInventoryItem{ID: row.ID, Eligibility: "eligible", EligibilityReasons: []string{}, Proof: "missing_local_evidence"}
		if !origins[row.Origin] {
			item.EligibilityReasons = append(item.EligibilityReasons, "origin_not_allowed")
		}
		if !formats[row.Format] {
			item.EligibilityReasons = append(item.EligibilityReasons, "format_not_allowed")
		}
		if row.Coverage.Start > p.Coverage.Start || row.Coverage.End < p.Coverage.End {
			item.EligibilityReasons = append(item.EligibilityReasons, "coverage_incomplete")
		}
		switch {
		case row.Acquired > p.Reference:
			item.EligibilityReasons = append(item.EligibilityReasons, "acquired_after_reference")
		case p.Reference-row.Acquired > p.MaxAge:
			item.EligibilityReasons = append(item.EligibilityReasons, "acquisition_too_old")
		}
		if len(item.EligibilityReasons) > 0 {
			item.Eligibility = "ineligible"
		}
		if data, exists := local[row.ID]; exists {
			if sourceDigest(data) == row.SHA256 {
				item.Proof = "verified_local_bytes"
			} else {
				item.Proof = "digest_mismatch"
			}
		}
		item.Ready = item.Eligibility == "eligible" && item.Proof == "verified_local_bytes"
		if item.Ready {
			report.Ready++
		}
		report.Sources = append(report.Sources, item)
	}
	return report, nil
}

func sourceKeys(v any, keys ...string) bool {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, exists := m[key]; !exists {
			return false
		}
	}
	return true
}

func sourceIdentifier(s string) bool {
	return len(s) <= 64 && al.ValidOperationKey(s+"@1.0.0") && !strings.Contains(s, ".")
}

func sourceValidFormat(s string) bool {
	switch s {
	case "csv", "json", "jsonl", "parquet", "tsv", "xml", "text":
		return true
	default:
		return false
	}
}

func sourceIntervalShape(v any) bool {
	return sourceKeys(v, "start_unix", "end_unix") && sourceRequiredIntegers(v.(al.Inputs), "start_unix", "end_unix")
}

func (i sourceInterval) ordered() bool {
	return i.Start >= 0 && i.End <= maxSourceUnix && i.Start < i.End
}

func sourceOrigin(s string) (string, bool) {
	raw, ok := strings.CutPrefix(s, "https://")
	if !ok || len(s) > 264 {
		return "", false
	}
	host := strings.TrimSuffix(raw, ":443")
	if len(host) > 253 {
		return "", false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", false
	}
	alphaInLast := false
	for i, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, c := range label {
			alpha := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
			if !alpha && !(c >= '0' && c <= '9') && c != '-' {
				return "", false
			}
			if i == len(labels)-1 && alpha {
				alphaInLast = true
			}
		}
	}
	if !alphaInLast {
		return "", false
	}
	return "https://" + strings.ToLower(host), true
}

func parseSourcePolicy(raw []byte) (sourcePolicy, map[string]bool, map[string]bool, error) {
	fail := func(code al.Code) (sourcePolicy, map[string]bool, map[string]bool, error) {
		return sourcePolicy{}, nil, nil, al.Reject(code)
	}
	v, err := al.Decode(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if !sourceKeys(v, "schema", "allowed_origins", "allowed_formats", "coverage", "reference_unix", "max_age_seconds") {
		return fail(al.Invalid)
	}
	m := v.(al.Inputs)
	if !sourceIntervalShape(m["coverage"]) ||
		!sourceRequiredIntegers(m, "schema", "reference_unix", "max_age_seconds") {
		return fail(al.Invalid)
	}
	var p sourcePolicy
	if json.Unmarshal(raw, &p) != nil || p.Schema != 1 || !p.Coverage.ordered() ||
		p.Reference < p.Coverage.End || p.Reference > maxSourceUnix || p.MaxAge < 0 || p.MaxAge > maxSourceUnix ||
		len(p.Origins) == 0 || len(p.Formats) == 0 {
		return fail(al.Invalid)
	}
	if len(p.Origins) > maxSourcePolicyEntries || len(p.Formats) > maxSourcePolicyEntries {
		return fail(al.Limit)
	}
	origins, formats := map[string]bool{}, map[string]bool{}
	for _, rawOrigin := range p.Origins {
		origin, ok := sourceOrigin(rawOrigin)
		if !ok || origins[origin] {
			return fail(al.Invalid)
		}
		origins[origin] = true
	}
	for _, format := range p.Formats {
		if !sourceValidFormat(format) || formats[format] {
			return fail(al.Invalid)
		}
		formats[format] = true
	}
	return p, origins, formats, nil
}

func sourceRequiredIntegers(m al.Inputs, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k].(int64); !ok {
			return false
		}
	}
	return true
}

func parseSourceManifest(raw []byte) ([]sourceRecord, error) {
	v, err := al.Decode(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if !sourceKeys(v, "schema", "sources") {
		return nil, al.Reject(al.Invalid)
	}
	m := v.(al.Inputs)
	list, ok := m["sources"].([]any)
	if !ok || m["schema"] != int64(1) || len(list) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(list) > MaxSourceCount {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range list {
		if !sourceKeys(v, "id", "origin", "format", "revision", "acquired_unix", "coverage", "sha256") {
			return nil, al.Reject(al.Invalid)
		}
		m := v.(al.Inputs)
		if !sourceRequiredIntegers(m, "acquired_unix") || !sourceIntervalShape(m["coverage"]) {
			return nil, al.Reject(al.Invalid)
		}
	}
	var manifest sourceManifest
	if json.Unmarshal(raw, &manifest) != nil {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[string]bool{}
	for i, row := range manifest.Sources {
		origin, ok := sourceOrigin(row.Origin)
		if !ok || !sourceIdentifier(row.ID) || !sourceIdentifier(row.Revision) || seen[row.ID] ||
			!sourceValidFormat(row.Format) || !validSourceDigest(row.SHA256) || !row.Coverage.ordered() ||
			row.Acquired < row.Coverage.End || row.Acquired > maxSourceUnix {
			return nil, al.Reject(al.Invalid)
		}
		manifest.Sources[i].Origin = origin
		seen[row.ID] = true
	}
	slices.SortFunc(manifest.Sources, func(a, b sourceRecord) int { return strings.Compare(a.ID, b.ID) })
	return manifest.Sources, nil
}

func sourceDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func validSourceDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == sha256.Size && hex.EncodeToString(b) == s
}
