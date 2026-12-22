package packs

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// Query filters operation keys by ASCII case-insensitive substring and,
// optionally, exact pack ID and operation version.
type Query struct {
	Text    string
	Pack    string
	Version string
}

// Match identifies both the compiled plan and the exact source manifest.
type Match struct {
	Entry
	ManifestSHA256 string `json:"manifest_sha256"`
}

// Search lists matching installed operations in lexical key order.
func (l *Library) Search(q Query) []Match {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Match, 0)
	needle := strings.ToLower(q.Text)
	for _, k := range slices.Sorted(maps.Keys(l.current.entries)) {
		e := l.current.entries[k]
		_, version, _ := strings.Cut(k, "@")
		if !strings.Contains(strings.ToLower(k), needle) || (q.Pack != "" && e.Pack != q.Pack) || (q.Version != "" && version != q.Version) {
			continue
		}
		out = append(out, Match{Entry: e, ManifestSHA256: l.current.digests[e.Pack]})
	}
	return out
}

// InterfaceQuery adds typed input/output subsets and an exclusive key cursor.
type InterfaceQuery struct {
	Query
	Inputs  al.Ports
	Outputs al.Ports
	After   string
	Limit   int
}

// InterfaceMatch returns the full type boundary and both plan and manifest pins.
type InterfaceMatch struct {
	Match
	Inputs  al.Ports `json:"inputs"`
	Outputs al.Ports `json:"outputs"`
}

type InterfacePage struct {
	Operations []InterfaceMatch `json:"operations"`
	Total      int              `json:"total"`
	Next       string           `json:"next,omitempty"`
}

// SearchInterface inspects installed plans without data or dispatch, using
// lexical order for reproducible paging with the same installed packs.
func (l *Library) SearchInterface(q InterfaceQuery) (InterfacePage, error) {
	if len(q.Text) > 128 || !utf8.ValidString(q.Text) || strings.IndexFunc(q.Text, unicode.IsControl) >= 0 ||
		len(q.Inputs) > 16 || len(q.Outputs) > 16 || (q.Inputs != nil && !al.ValidPorts(q.Inputs)) ||
		(q.Outputs != nil && !al.ValidPorts(q.Outputs)) || (q.Pack != "" && !al.ValidOperationKey(q.Pack)) ||
		(q.Version != "" && !al.ValidOperationKey("hub@"+q.Version)) ||
		(q.After != "" && !al.ValidOperationKey(q.After)) || q.Limit < 0 || q.Limit > 128 {
		return InterfacePage{}, al.Reject(al.Invalid)
	}
	if q.Limit == 0 {
		q.Limit = 32
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	needle := strings.ToLower(q.Text)
	page := InterfacePage{Operations: make([]InterfaceMatch, 0, q.Limit)}
	for _, k := range slices.Sorted(maps.Keys(l.current.entries)) {
		e := l.current.entries[k]
		_, version, _ := strings.Cut(k, "@")
		if !strings.Contains(strings.ToLower(k), needle) || (q.Pack != "" && q.Pack != e.Pack) || (q.Version != "" && q.Version != version) {
			continue
		}
		plan := l.current.plans[k]
		if !plan.MatchesInterface(q.Inputs, q.Outputs) {
			continue
		}
		page.Total++
		if k <= q.After {
			continue
		}
		if len(page.Operations) == q.Limit {
			page.Next = page.Operations[q.Limit-1].Key
			continue
		}
		page.Operations = append(page.Operations, InterfaceMatch{Match{Entry: e, ManifestSHA256: l.current.digests[e.Pack]}, plan.Inputs(), plan.Outputs()})
	}
	return page, nil
}
