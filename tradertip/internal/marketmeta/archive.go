package marketmeta

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const ArchiveSchema = "moex-raw-archive-observation-v1"
const ArchiveSplits = "splits"
const ArchiveListing = "listing"
const MaxArchiveSourceBytes = 8 << 20
const MaxArchiveArtifactBytes = 12 << 20

type archiveArtifact struct {
	Schema       string    `json:"schema"`
	Kind         string    `json:"kind"`
	Start        int       `json:"start"`
	SourceURL    string    `json:"sourceUrl"`
	StartedAt    time.Time `json:"startedAt"`
	CapturedAt   time.Time `json:"capturedAt"`
	HTTPStatus   int       `json:"httpStatus"`
	ReadIssue    string    `json:"readIssue"`
	SourceSHA256 string    `json:"sourceSha256"`
	SourceBase64 string    `json:"sourceBase64"`
}

// ArchiveInfo describes one observed response, including rejected/partial ones.
// A valid JSON table is not proof of historical publication or full coverage.
type ArchiveInfo struct {
	ID, Kind, SourceURL, SourceSHA256 string
	StartedAt, CapturedAt             time.Time
	Start, HTTPStatus, SourceBytes    int
	ReadIssue, StructureIssue         string
	Columns                           []string
	Rows                              int
	SourceComplete, StructureOK       bool
	HistoricalAvailabilityVerified    bool
	HistoricalUniverseComplete        bool
	CorporateActionsValidated         bool
	EconomicsValidated                bool
	ExecutionAuthorized               bool
	LiveAuthorized                    bool
}

// Archive deliberately cannot supply Snapshot.Coverage, lots or price ticks.
// Availability is only the response receipt time; no past known_at is invented.
type Archive struct {
	artifact, source string
	info             ArchiveInfo
}

// ArchiveURL only permits two official, non-price sources. Each call captures
// one page. Even an empty listing page cannot attest a historical universe.
func ArchiveURL(kind string, start int) (string, error) {
	q := url.Values{"iss.meta": {"off"}}
	path := ""
	switch kind {
	case ArchiveSplits:
		if start != 0 {
			return "", fmt.Errorf("split archive does not accept an offset")
		}
		path = "/iss/statistics/engines/stock/splits.json"
		q.Set("iss.only", "splits")
	case ArchiveListing:
		if start < 0 || start > 10_000_000 {
			return "", fmt.Errorf("listing offset outside budget")
		}
		path = "/iss/history/engines/stock/markets/shares/boards/TQBR/listing.json"
		q.Set("iss.only", "securities,securities.cursor")
		q.Set("limit", "1000")
		q.Set("start", strconv.Itoa(start))
	default:
		return "", fmt.Errorf("unsupported archive source")
	}
	return "https://iss.moex.com" + path + "?" + q.Encode(), nil
}

type archiveSourceTable struct {
	Columns []string            `json:"columns"`
	Data    [][]json.RawMessage `json:"data"`
}

func parseArchiveTable(source []byte, kind string) (archiveSourceTable, string) {
	key, maxRows := "splits", 100_000
	if kind == ArchiveListing {
		key, maxRows = "securities", 1000
	}
	return parseObservedTable(source, key, maxRows)
}

// parseObservedTable preserves the historical archive rejection codes while
// sharing structural checks with narrowly scoped source diagnostics.
func parseObservedTable(source []byte, key string, maxRows int) (archiveSourceTable, string) {
	if len(source) == 0 || strictjson.Check(source) != nil {
		return archiveSourceTable{}, "archive_source_json_invalid"
	}
	var tables map[string]json.RawMessage
	if json.Unmarshal(source, &tables) != nil {
		return archiveSourceTable{}, "archive_source_table_missing"
	}
	var table archiveSourceTable
	if json.Unmarshal(tables[key], &table) != nil || len(table.Columns) == 0 || len(table.Columns) > 128 || table.Data == nil {
		return archiveSourceTable{}, "archive_source_table_invalid"
	}
	seen := map[string]bool{}
	for _, column := range table.Columns {
		if column == "" || len(column) > 128 || strings.TrimSpace(column) != column || seen[column] {
			return archiveSourceTable{}, "archive_source_column_invalid"
		}
		seen[column] = true
	}
	if len(table.Data) > maxRows {
		return archiveSourceTable{}, "archive_source_rows_outside_budget"
	}
	for _, row := range table.Data {
		if len(row) != len(table.Columns) {
			return archiveSourceTable{}, "archive_source_row_width_invalid"
		}
		for _, cell := range row {
			// Preserve scalar values without interpreting dates, units or events.
			v := strings.TrimSpace(string(cell))
			if len(v) == 0 || v[0] == '{' || v[0] == '[' {
				return archiveSourceTable{}, "archive_source_cell_not_scalar"
			}
		}
	}
	return table, ""
}

func archiveTable(source []byte, kind string) ([]string, int, string) {
	table, issue := parseArchiveTable(source, kind)
	return table.Columns, len(table.Data), issue
}

func newArchive(kind string, start, status int, source []byte, started, captured time.Time, readIssue string) (*Archive, error) {
	endpoint, err := ArchiveURL(kind, start)
	if err != nil {
		return nil, err
	}
	doc := archiveArtifact{Schema: ArchiveSchema, Kind: kind, Start: start, SourceURL: endpoint,
		StartedAt: started.UTC().Round(0), CapturedAt: captured.UTC().Round(0), HTTPStatus: status, ReadIssue: readIssue,
		SourceSHA256: digest(source), SourceBase64: base64.StdEncoding.EncodeToString(source)}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("archive header cannot be encoded")
	}
	return ParseArchive(raw)
}

// ParseArchive verifies an exact, bounded receipt. Source rejection is retained
// as data, while a forged/malformed receipt is an error. Hashes are not signatures.
func ParseArchive(raw []byte) (*Archive, error) {
	var doc archiveArtifact
	if err := decode(raw, MaxArchiveArtifactBytes, &doc); err != nil {
		return nil, err
	}
	endpoint, err := ArchiveURL(doc.Kind, doc.Start)
	if err != nil || doc.Schema != ArchiveSchema || endpoint != doc.SourceURL || doc.HTTPStatus < 100 || doc.HTTPStatus > 599 ||
		doc.StartedAt.IsZero() || doc.CapturedAt.IsZero() || doc.StartedAt.Year() < 1 || doc.CapturedAt.Year() > 9999 ||
		doc.CapturedAt.Before(doc.StartedAt) || doc.CapturedAt.Sub(doc.StartedAt) > time.Minute {
		return nil, fmt.Errorf("archive identity or receipt clock invalid")
	}
	if doc.ReadIssue != "" && doc.ReadIssue != "archive_body_incomplete" && doc.ReadIssue != "archive_body_truncated" {
		return nil, fmt.Errorf("archive read status invalid")
	}
	source, err := base64.StdEncoding.Strict().DecodeString(doc.SourceBase64)
	if err != nil || len(source) > MaxArchiveSourceBytes || digest(source) != doc.SourceSHA256 ||
		doc.ReadIssue == "archive_body_truncated" && len(source) != MaxArchiveSourceBytes {
		return nil, fmt.Errorf("archive source identity or budget invalid")
	}
	info := ArchiveInfo{ID: digest(raw), Kind: doc.Kind, Start: doc.Start, SourceURL: endpoint,
		SourceSHA256: doc.SourceSHA256, SourceBytes: len(source), StartedAt: doc.StartedAt, CapturedAt: doc.CapturedAt,
		HTTPStatus: doc.HTTPStatus, ReadIssue: doc.ReadIssue, SourceComplete: doc.ReadIssue == ""}
	switch {
	case doc.ReadIssue != "":
		info.StructureIssue = doc.ReadIssue
	case doc.HTTPStatus != http.StatusOK:
		info.StructureIssue = "archive_http_not_ok"
	default:
		info.Columns, info.Rows, info.StructureIssue = archiveTable(source, doc.Kind)
	}
	info.StructureOK = info.StructureIssue == ""
	return &Archive{artifact: string(raw), source: string(source), info: info}, nil
}

func (a *Archive) Info() ArchiveInfo {
	if a == nil {
		return ArchiveInfo{}
	}
	info := a.info
	info.Columns = append([]string(nil), info.Columns...)
	return info
}

func (a *Archive) Artifact() []byte {
	if a == nil {
		return nil
	}
	return []byte(a.artifact)
}

func (a *Archive) Source() []byte {
	if a == nil {
		return nil
	}
	return []byte(a.source)
}
