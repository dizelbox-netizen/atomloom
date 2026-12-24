package std

import (
	"context"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerBibliographyWave131(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"bibliography.audit_declared_identifier_checksums", al.Ports{"identifiers": al.Records}, b131Identifiers},
		{"bibliography.finite_cited_core_indices_int", al.Ports{"counts": al.Array}, b131Indices},
		{"bibliography.observed_citation_age_coverage_int", al.Ports{"works": al.Records, "citations": al.Records, "cutoff_year": al.Int, "age_starts": al.Array}, b131Age},
		{"bibliography.fractional_paper_citation_credit_int", al.Ports{"papers": al.Records}, b131Credit},
		{"bibliography.reference_field_year_normalization_int", al.Ports{"reference": al.Records, "targets": al.Records}, b131Normalize},
		{"bibliography.fractional_cocitation_pair_support", al.Ports{"papers": al.Records}, b131Cocitation},
		{"bibliography.inverse_frequency_weighted_coupling", al.Ports{"papers": al.Records}, b131Coupling},
		{"bibliography.classify_declared_citation_author_overlap", al.Ports{"works": al.Records, "citations": al.Records}, b131Overlap},
		{"bibliography.rao_stirling_reference_diversity_int", al.Ports{"categories": al.Array, "distances": al.Array, "observations": al.Array}, b131Diversity},
		{"bibliography.finite_citation_disruption_contrast_int", al.Ports{"papers": al.Records, "focal": al.String, "end_year": al.Int}, b131Disruption},
		{"bibliography.corrected_review_study_overlap", al.Ports{"reviews": al.Records}, b131Review},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func b131fail(code al.Code) (any, error) { return nil, al.Reject(code) }
func b131start(c context.Context, i al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(i) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(i)
}
func b131obj(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || m == nil || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok = m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func b131arr(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || a == nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func b131str(v any) (string, error) {
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func b131nonneg(v any) (int64, error) {
	n, ok := v.(int64)
	if !ok || n < 0 {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}
func b131year(v any) (int64, error) {
	n, e := b131nonneg(v)
	if e != nil {
		return 0, e
	}
	if n == 0 || n > 9999 {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}
func b131strings(v any, cap int) ([]string, error) {
	a, e := b131arr(v, cap)
	if e != nil {
		return nil, e
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, v := range a {
		s, e := b131str(v)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func b131ordered(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
func b131set(a []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range a {
		m[v] = true
	}
	return m
}
func b131intersection(a, b []string) []string {
	seen := b131set(a)
	out := []string{}
	for _, v := range b {
		if seen[v] {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
func b131rat(n, d int64) *big.Rat { return new(big.Rat).SetFrac64(n, d) }
func b131rstr(x *big.Rat) string  { return x.RatString() }
func b131ratio(n, d int64) any {
	if d == 0 {
		return nil
	}
	return b131rstr(b131rat(n, d))
}
func b131big(x int64) *big.Int { return big.NewInt(x) }
func b131digit(c byte) int {
	if c >= '0' && c <= '9' {
		return int(c - '0')
	}
	return -1
}
func b131check(kind, s string) (bool, any) {
	// Canonical shape: ISBN digits only; ISSN has one hyphen; ORCID four groups.
	var digits string
	switch kind {
	case "isbn10":
		if len(s) != 10 {
			return false, nil
		}
		digits = s
	case "isbn13":
		if len(s) != 13 || (!strings.HasPrefix(s, "978") && !strings.HasPrefix(s, "979")) {
			return false, nil
		}
		digits = s
	case "issn":
		if len(s) != 9 || s[4] != '-' {
			return false, nil
		}
		digits = s[:4] + s[5:]
	case "orcid":
		if len(s) != 19 || s[4] != '-' || s[9] != '-' || s[14] != '-' {
			return false, nil
		}
		digits = s[:4] + s[5:9] + s[10:14] + s[15:]
	default:
		return false, nil
	}
	n := len(digits)
	v := make([]int, n)
	for j := range digits {
		x := b131digit(digits[j])
		if x < 0 && j == n-1 && kind != "isbn13" && digits[j] == 'X' {
			x = 10
		}
		if x < 0 {
			return false, nil
		}
		v[j] = x
	}
	sum := 0
	switch kind {
	case "isbn10", "issn":
		for j, x := range v {
			sum += (n - j) * x
		}
		return true, sum%11 == 0
	case "isbn13":
		for j, x := range v {
			if j%2 == 1 {
				x *= 3
			}
			sum += x
		}
		return true, sum%10 == 0
	case "orcid":
		for _, x := range v[:n-1] {
			sum = (sum + x) * 2 % 11
		}
		return true, (12-sum)%11 == v[n-1]
	}
	return false, nil
}
func b131Identifiers(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 1); e != nil {
		return nil, e
	}
	a, e := b131arr(i["identifiers"], 512)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for j, v := range a {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		m, e := b131obj(v, "kind", "value")
		if e != nil {
			return nil, e
		}
		k, e := b131str(m["kind"])
		if e != nil {
			return nil, e
		}
		if k != "isbn10" && k != "isbn13" && k != "issn" && k != "orcid" {
			return b131fail(al.Invalid)
		}
		s, e := b131str(m["value"])
		if e != nil {
			return nil, e
		}
		shape, valid := b131check(k, s)
		out = append(out, al.Inputs{"ordinal": int64(j), "shape_valid": shape, "checksum_valid": valid})
	}
	return wave12Finish(c, al.Inputs{"identifiers": out})
}
func b131Indices(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 1); e != nil {
		return nil, e
	}
	a, e := b131arr(i["counts"], 512)
	if e != nil {
		return nil, e
	}
	type row struct {
		v int64
		j int
	}
	rows := make([]row, 0, len(a))
	for j, v := range a {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		n, e := b131nonneg(v)
		if e != nil {
			return nil, e
		}
		rows = append(rows, row{n, j})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].v == rows[j].v {
			return rows[i].j < rows[j].j
		}
		return rows[i].v > rows[j].v
	})
	h, g := 0, 0
	sum := new(big.Int)
	core := new(big.Int)
	ord := []any{}
	for j, r := range rows {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		k := j + 1
		sum.Add(sum, b131big(r.v))
		if r.v >= int64(k) {
			h = k
			core.Set(sum)
			ord = append(ord, int64(r.j))
		}
		if sum.Cmp(b131big(int64(k*k))) >= 0 {
			g = k
		}
	}
	return wave12Finish(c, al.Inputs{"h": int64(h), "g": int64(g), "h_core_ordinals": ord, "h_core_citations": core.String(), "h_core_excess": new(big.Int).Sub(core, b131big(int64(h*h))).String(), "total_citations": sum.String()})
}

type b131edge struct{ citing, cited string }

func b131edges(c context.Context, v any) ([]b131edge, error) {
	a, e := b131arr(v, 2048)
	if e != nil {
		return nil, e
	}
	seen := map[b131edge]bool{}
	out := make([]b131edge, 0, len(a))
	for _, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, e := b131obj(v, "citing", "cited")
		if e != nil {
			return nil, e
		}
		x, e := b131str(m["citing"])
		if e != nil {
			return nil, e
		}
		y, e := b131str(m["cited"])
		if e != nil {
			return nil, e
		}
		q := b131edge{x, y}
		if x == y || seen[q] {
			return nil, al.Reject(al.Conflict)
		}
		seen[q] = true
		out = append(out, q)
	}
	return out, nil
}
func b131Age(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 4); e != nil {
		return nil, e
	}
	w, e := b131arr(i["works"], 512)
	if e != nil {
		return nil, e
	}
	years := map[string]int64{}
	seen := map[string]bool{}
	for _, v := range w {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		m, e := b131obj(v, "id", "year")
		if e != nil {
			return nil, e
		}
		id, e := b131str(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return b131fail(al.Conflict)
		}
		seen[id] = true
		if m["year"] != nil {
			years[id], e = b131year(m["year"])
			if e != nil {
				return nil, e
			}
		}
	}
	cutoff, e := b131year(i["cutoff_year"])
	if e != nil {
		return nil, e
	}
	a, e := b131arr(i["age_starts"], 64)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return b131fail(al.Invalid)
	}
	starts := make([]int64, len(a))
	for j, v := range a {
		n, e := b131nonneg(v)
		if e != nil {
			return nil, e
		}
		if n > 9998 || (j == 0 && n != 0) || (j > 0 && n <= starts[j-1]) {
			return b131fail(al.Invalid)
		}
		starts[j] = n
	}
	edges, e := b131edges(c, i["citations"])
	if e != nil {
		return nil, e
	}
	bins := make([]int64, len(a))
	unknownEndpoint, unknownYear, afterCutoff, chronology := int64(0), int64(0), int64(0), int64(0)
	rows := []any{}
	observed := int64(0)
	for j, q := range edges {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		x, y := years[q.citing], years[q.cited]
		status := "observed"
		var age any
		var bucket any
		switch {
		case !seen[q.citing] || !seen[q.cited]:
			status = "unknown_endpoint"
			unknownEndpoint++
		case x == 0 || y == 0:
			status = "unknown_year"
			unknownYear++
		case x > cutoff || y > cutoff:
			status = "after_cutoff"
			afterCutoff++
		case x < y:
			status = "chronology_conflict"
			chronology++
		default:
			n := x - y
			k := sort.Search(len(starts), func(j int) bool { return starts[j] > n }) - 1
			bins[k]++
			observed++
			age = n
			bucket = int64(k)
		}
		rows = append(rows, al.Inputs{"ordinal": int64(j), "status": status, "age": age, "bin": bucket})
	}
	out := []any{}
	for j, n := range bins {
		var end any
		if j+1 < len(starts) {
			end = starts[j+1]
		}
		out = append(out, al.Inputs{"start": starts[j], "end": end, "count": n})
	}
	return wave12Finish(c, al.Inputs{"observed_count": observed, "unknown_endpoint_count": unknownEndpoint, "unknown_year_count": unknownYear, "after_cutoff_count": afterCutoff, "chronology_conflict_count": chronology, "bins": out, "citations": rows})
}
func b131Credit(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 1); e != nil {
		return nil, e
	}
	a, e := b131arr(i["papers"], 256)
	if e != nil {
		return nil, e
	}
	type cred struct{ papers, citations *big.Rat }
	by := map[string]cred{}
	seen := map[string]bool{}
	total := new(big.Int)
	for _, v := range a {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		m, e := b131obj(v, "id", "authors", "citations")
		if e != nil {
			return nil, e
		}
		id, e := b131str(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return b131fail(al.Conflict)
		}
		seen[id] = true
		authors, e := b131strings(m["authors"], 32)
		if e != nil {
			return nil, e
		}
		if len(authors) == 0 {
			return b131fail(al.Invalid)
		}
		n, e := b131nonneg(m["citations"])
		if e != nil {
			return nil, e
		}
		total.Add(total, b131big(n))
		for _, id := range authors {
			q, ok := by[id]
			if !ok {
				q = cred{new(big.Rat), new(big.Rat)}
				by[id] = q
				if len(by) > 1024 {
					return b131fail(al.Limit)
				}
			}
			q.papers.Add(q.papers, b131rat(1, int64(len(authors))))
			q.citations.Add(q.citations, b131rat(n, int64(len(authors))))
		}
	}
	keys := map[string]bool{}
	for k := range by {
		keys[k] = true
	}
	out := []any{}
	for _, k := range b131ordered(keys) {
		q := by[k]
		out = append(out, al.Inputs{"author": k, "paper_credit": b131rstr(q.papers), "citation_credit": b131rstr(q.citations)})
	}
	return wave12Finish(c, al.Inputs{"authors": out, "paper_count": int64(len(a)), "citation_count": total.String()})
}

type b131cohortKey struct {
	field string
	year  int64
}
type b131cohortRow struct {
	id string
	k  b131cohortKey
	n  int64
}

func b131cohort(c context.Context, v any) ([]b131cohortRow, error) {
	a, e := b131arr(v, 512)
	if e != nil {
		return nil, e
	}
	out := make([]b131cohortRow, 0, len(a))
	seen := map[string]bool{}
	for _, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, e := b131obj(v, "id", "field", "year", "citations")
		if e != nil {
			return nil, e
		}
		id, e := b131str(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		f, e := b131str(m["field"])
		if e != nil {
			return nil, e
		}
		y, e := b131year(m["year"])
		if e != nil {
			return nil, e
		}
		n, e := b131nonneg(m["citations"])
		if e != nil {
			return nil, e
		}
		out = append(out, b131cohortRow{id, b131cohortKey{f, y}, n})
	}
	return out, nil
}
func b131Normalize(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 2); e != nil {
		return nil, e
	}
	ref, e := b131cohort(c, i["reference"])
	if e != nil {
		return nil, e
	}
	targets, e := b131cohort(c, i["targets"])
	if e != nil {
		return nil, e
	}
	by := map[b131cohortKey][]int64{}
	ids := map[string]bool{}
	for _, q := range ref {
		ids[q.id] = true
		by[q.k] = append(by[q.k], q.n)
	}
	out := []any{}
	for _, q := range targets {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		if ids[q.id] {
			return b131fail(al.Conflict)
		}
		rs := by[q.k]
		var mean, ratio, rank any
		if len(rs) > 0 {
			sum := new(big.Int)
			less, equal := int64(0), int64(0)
			for _, v := range rs {
				sum.Add(sum, b131big(v))
				if v < q.n {
					less++
				}
				if v == q.n {
					equal++
				}
			}
			mr := new(big.Rat).SetFrac(sum, b131big(int64(len(rs))))
			mean = b131rstr(mr)
			if sum.Sign() > 0 {
				ratio = b131rstr(new(big.Rat).Quo(new(big.Rat).SetInt64(q.n), mr))
			}
			rank = b131ratio(2*less+equal, 2*int64(len(rs)))
		}
		out = append(out, al.Inputs{"id": q.id, "reference_count": int64(len(rs)), "reference_mean": mean, "ratio": ratio, "midrank_fraction": rank})
	}
	return wave12Finish(c, al.Inputs{"targets": out})
}

type b131paper struct {
	id   string
	refs []string
	year int64
}

func b131papers(c context.Context, v any, withYear bool) ([]b131paper, error) {
	a, e := b131arr(v, 128)
	if e != nil {
		return nil, e
	}
	out := make([]b131paper, 0, len(a))
	seen := map[string]bool{}
	for _, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		keys := []string{"id", "references"}
		if withYear {
			keys = append(keys, "year")
		}
		m, e := b131obj(v, keys...)
		if e != nil {
			return nil, e
		}
		id, e := b131str(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		rs, e := b131strings(m["references"], 32)
		if e != nil {
			return nil, e
		}
		for _, s := range rs {
			if s == id {
				return nil, al.Reject(al.Conflict)
			}
		}
		sort.Strings(rs)
		p := b131paper{id: id, refs: rs}
		if withYear {
			p.year, e = b131year(m["year"])
			if e != nil {
				return nil, e
			}
		}
		out = append(out, p)
	}
	return out, nil
}

type b131pair struct{ x, y string }

func b131Cocitation(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 1); e != nil {
		return nil, e
	}
	papers, e := b131papers(c, i["papers"], false)
	if e != nil {
		return nil, e
	}
	type support struct {
		n        int64
		fraction *big.Rat
	}
	by := map[b131pair]support{}
	eligible := int64(0)
	for _, p := range papers {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		k := len(p.refs)
		if k < 2 {
			continue
		}
		eligible++
		w := b131rat(2, int64(k*(k-1)))
		for a, x := range p.refs {
			for _, y := range p.refs[a+1:] {
				q := b131pair{x, y}
				s, ok := by[q]
				if !ok {
					s.fraction = new(big.Rat)
					if len(by) >= 4096 {
						return b131fail(al.Limit)
					}
				}
				s.n++
				s.fraction.Add(s.fraction, w)
				by[q] = s
			}
		}
	}
	keys := make([]b131pair, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].x == keys[j].x {
			return keys[i].y < keys[j].y
		}
		return keys[i].x < keys[j].x
	})
	out := []any{}
	for _, q := range keys {
		s := by[q]
		out = append(out, al.Inputs{"left": q.x, "right": q.y, "count": s.n, "fractional_support": b131rstr(s.fraction)})
	}
	return wave12Finish(c, al.Inputs{"eligible_paper_count": eligible, "pairs": out})
}
func b131Coupling(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 1); e != nil {
		return nil, e
	}
	papers, e := b131papers(c, i["papers"], false)
	if e != nil {
		return nil, e
	}
	if len(papers) > 64 {
		return b131fail(al.Limit)
	}
	df := map[string]int64{}
	for _, p := range papers {
		for _, s := range p.refs {
			df[s]++
		}
	}
	norms := make([]*big.Rat, len(papers))
	for j, p := range papers {
		n := new(big.Rat)
		for _, s := range p.refs {
			n.Add(n, b131rat(1, df[s]*df[s]))
		}
		norms[j] = n
	}
	out := []any{}
	for j, p := range papers {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		for k := j + 1; k < len(papers); k++ {
			q := papers[k]
			common := b131intersection(p.refs, q.refs)
			dot := new(big.Rat)
			for _, s := range common {
				dot.Add(dot, b131rat(1, df[s]*df[s]))
			}
			var score any
			if norms[j].Sign() > 0 && norms[k].Sign() > 0 {
				num := new(big.Rat).Mul(dot, dot)
				den := new(big.Rat).Mul(norms[j], norms[k])
				score = b131rstr(num.Quo(num, den))
			}
			out = append(out, al.Inputs{"left": p.id, "right": q.id, "common_references": common, "weighted_squared_cosine": score})
		}
	}
	return wave12Finish(c, al.Inputs{"pairs": out})
}
func b131Overlap(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 2); e != nil {
		return nil, e
	}
	w, e := b131arr(i["works"], 512)
	if e != nil {
		return nil, e
	}
	authors := map[string][]string{}
	seen := map[string]bool{}
	for _, v := range w {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		m, e := b131obj(v, "id", "authors")
		if e != nil {
			return nil, e
		}
		id, e := b131str(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return b131fail(al.Conflict)
		}
		seen[id] = true
		if m["authors"] != nil {
			a, e := b131strings(m["authors"], 32)
			if e != nil {
				return nil, e
			}
			if len(a) == 0 {
				return b131fail(al.Invalid)
			}
			authors[id] = a
		}
	}
	es, e := b131edges(c, i["citations"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	overlap, disjoint, unknown := int64(0), int64(0), int64(0)
	for j, q := range es {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		var common any
		status := "unknown"
		a, b := authors[q.citing], authors[q.cited]
		if a == nil || b == nil {
			unknown++
		} else {
			x := b131intersection(a, b)
			common = x
			if len(x) > 0 {
				status = "overlap"
				overlap++
			} else {
				status = "disjoint"
				disjoint++
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(j), "status": status, "common_authors": common})
	}
	return wave12Finish(c, al.Inputs{"overlap_count": overlap, "disjoint_count": disjoint, "unknown_count": unknown, "citations": out})
}
func b131Diversity(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 3); e != nil {
		return nil, e
	}
	cats, e := b131strings(i["categories"], 32)
	if e != nil {
		return nil, e
	}
	if len(cats) == 0 {
		return b131fail(al.Invalid)
	}
	n := len(cats)
	m, e := b131arr(i["distances"], 32)
	if e != nil {
		return nil, e
	}
	if len(m) != n {
		return b131fail(al.Invalid)
	}
	d := make([][]int64, n)
	for j, v := range m {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		a, e := b131arr(v, 32)
		if e != nil {
			return nil, e
		}
		if len(a) != n {
			return b131fail(al.Invalid)
		}
		d[j] = make([]int64, n)
		for k, v := range a {
			x, e := b131nonneg(v)
			if e != nil {
				return nil, e
			}
			if j == k && x != 0 {
				return b131fail(al.Invalid)
			}
			d[j][k] = x
		}
	}
	for j := 0; j < n; j++ {
		for k := j + 1; k < n; k++ {
			if d[j][k] != d[k][j] {
				return b131fail(al.Invalid)
			}
		}
	}
	obs, e := b131arr(i["observations"], 2048)
	if e != nil {
		return nil, e
	}
	by := map[string]int{}
	for j, s := range cats {
		by[s] = j
	}
	counts := make([]int64, n)
	for _, v := range obs {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		s, e := b131str(v)
		if e != nil {
			return nil, e
		}
		j, ok := by[s]
		if !ok {
			return b131fail(al.Invalid)
		}
		counts[j]++
	}
	out := []any{}
	for j, s := range cats {
		out = append(out, al.Inputs{"category": s, "count": counts[j]})
	}
	var rao, simpson any
	if len(obs) > 0 {
		sum := new(big.Int)
		sq := int64(0)
		for j, x := range counts {
			if c.Err() != nil {
				return b131fail(al.Canceled)
			}
			sq += x * x
			for k, y := range counts {
				sum.Add(sum, new(big.Int).Mul(b131big(x*y), b131big(d[j][k])))
			}
		}
		den := int64(len(obs)) * int64(len(obs))
		rao = b131rstr(new(big.Rat).SetFrac(sum, b131big(den)))
		simpson = b131ratio(den-sq, den)
	}
	return wave12Finish(c, al.Inputs{"counts": out, "rao_stirling": rao, "simpson_complement": simpson})
}
func b131Disruption(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 3); e != nil {
		return nil, e
	}
	ps, e := b131papers(c, i["papers"], true)
	if e != nil {
		return nil, e
	}
	f, e := b131str(i["focal"])
	if e != nil {
		return nil, e
	}
	end, e := b131year(i["end_year"])
	if e != nil {
		return nil, e
	}
	var focal *b131paper
	years := map[string]int64{}
	for j := range ps {
		p := &ps[j]
		years[p.id] = p.year
		if p.id == f {
			focal = p
		}
	}
	if focal == nil || end < focal.year {
		return b131fail(al.Invalid)
	}
	// For declared endpoints only, refuse forward-in-time references. Unknown
	// linked identifiers are allowed as declared reference labels, not records.
	for _, p := range ps {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		for _, id := range p.refs {
			if years[id] > p.year {
				return b131fail(al.Conflict)
			}
		}
	}
	pred := b131set(focal.refs)
	only, both, prior, neither, outside := int64(0), int64(0), int64(0), int64(0), int64(0)
	rows := []any{}
	for _, p := range ps {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		if p.id == f {
			continue
		}
		if p.year <= focal.year || p.year > end {
			outside++
			continue
		}
		hasF, hasP := false, false
		for _, s := range p.refs {
			if s == f {
				hasF = true
			}
			if pred[s] {
				hasP = true
			}
		}
		status := "neither"
		switch {
		case hasF && hasP:
			both++
			status = "both"
		case hasF:
			only++
			status = "focal_only"
		case hasP:
			prior++
			status = "predecessor_only"
		default:
			neither++
		}
		rows = append(rows, al.Inputs{"id": p.id, "status": status})
	}
	return wave12Finish(c, al.Inputs{"focal_only": only, "both": both, "predecessor_only": prior, "neither": neither, "outside": outside, "contrast": b131ratio(only-both, only+both+prior), "papers": rows})
}
func b131Review(c context.Context, i al.Inputs) (any, error) {
	if e := b131start(c, i, 1); e != nil {
		return nil, e
	}
	a, e := b131arr(i["reviews"], 64)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	all := map[string]bool{}
	type review struct {
		id      string
		studies []string
	}
	known := []review{}
	unknown := []string{}
	total := int64(0)
	for _, v := range a {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		m, e := b131obj(v, "id", "studies")
		if e != nil {
			return nil, e
		}
		id, e := b131str(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return b131fail(al.Conflict)
		}
		seen[id] = true
		if m["studies"] == nil {
			unknown = append(unknown, id)
			continue
		}
		s, e := b131strings(m["studies"], 128)
		if e != nil {
			return nil, e
		}
		known = append(known, review{id, s})
		total += int64(len(s))
		for _, k := range s {
			all[k] = true
			if len(all) > 4096 {
				return b131fail(al.Limit)
			}
		}
	}
	pairs := []any{}
	for j, p := range known {
		if c.Err() != nil {
			return b131fail(al.Canceled)
		}
		for k := j + 1; k < len(known); k++ {
			q := known[k]
			common := b131intersection(p.studies, q.studies)
			pairs = append(pairs, al.Inputs{"left": p.id, "right": q.id, "common_count": int64(len(common)), "union_count": int64(len(p.studies) + len(q.studies) - len(common))})
		}
	}
	r := int64(len(all))
	n := int64(len(known))
	return wave12Finish(c, al.Inputs{"known_review_count": n, "unknown_reviews": unknown, "unique_studies": r, "inclusion_count": total, "corrected_covered_area": b131ratio(total-r, r*(n-1)), "pairs": pairs})
}
