package std

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sourceAgreementRows        = 4096
	sourceAgreementSources     = 16
	sourceAgreementCells       = 16384
	sourceAgreementOutputBytes = 512 << 10
	sourceAgreementNameBytes   = 120
	sourceAgreementKeyBytes    = 256
	sourceAgreementValueBytes  = 4096
)

func registerSourceAgreement(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "records.audit_source_agreement", Version: "1.0.0", Inputs: al.Ports{
			"rows": al.Records, "sources": al.Array, "key_field": al.String, "source_field": al.String, "value_field": al.String, "kind": al.String,
		}, Output: al.Records, Effect: al.Pure},
		Apply: auditSourceAgreement,
	})
}

func sourceAgreementLiteral(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func auditSourceAgreement(ctx context.Context, in al.Inputs) (any, error) {
	refuse := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	rows, rok := in["rows"].([]any)
	rawSources, sok := in["sources"].([]any)
	kf, kok := in["key_field"].(string)
	sf, fok := in["source_field"].(string)
	vf, vok := in["value_field"].(string)
	rawKind, kindOK := in["kind"].(string)
	kind := al.Kind(rawKind)
	if !rok || !sok || !kok || !fok || !vok || !kindOK || len(rawSources) < 2 ||
		(kind != al.Int && kind != al.Bool && kind != al.String) || kf == sf || kf == vf || sf == vf {
		return refuse(al.Invalid)
	}
	if len(rows) > sourceAgreementRows || len(rawSources) > sourceAgreementSources {
		return refuse(al.Limit)
	}
	for _, f := range []string{kf, sf, vf} {
		if !sourceAgreementLiteral(f) {
			return refuse(al.Invalid)
		}
		if len(f) > sourceAgreementNameBytes {
			return refuse(al.Limit)
		}
	}
	sources := make([]string, 0, len(rawSources))
	indices := make(map[string]uint, len(rawSources))
	for j, x := range rawSources {
		label, ok := x.(string)
		if !ok || !sourceAgreementLiteral(label) {
			return refuse(al.Invalid)
		}
		if len(label) > sourceAgreementNameBytes {
			return refuse(al.Limit)
		}
		if _, exists := indices[label]; exists {
			return refuse(al.Invalid)
		}
		indices[label] = uint(j)
		sources = append(sources, label)
	}
	type group struct {
		key, first            any
		supplied, known, null uint16
		knownCount            int
		disagrees             bool
	}
	groups := make([]group, 0, min(len(rows), sourceAgreementCells/len(sources)))
	keyIndex := make(map[any]int)
	var keyKind al.Kind
	for _, x := range rows {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		row, ok := x.(al.Inputs)
		if !ok {
			return refuse(al.Invalid)
		}
		key := row[kf]
		k := al.KindOf(key)
		if (k != al.Int && k != al.String) || (keyKind != "" && k != keyKind) {
			return refuse(al.Invalid)
		}
		if s, ok := key.(string); ok {
			if !sourceAgreementLiteral(s) {
				return refuse(al.Invalid)
			}
			if len(s) > sourceAgreementKeyBytes {
				return refuse(al.Limit)
			}
		}
		keyKind = k
		source, ok := row[sf].(string)
		pos, allowed := indices[source]
		if !ok || !allowed {
			return refuse(al.Invalid)
		}
		index, exists := keyIndex[key]
		if !exists {
			if len(groups) >= sourceAgreementCells/len(sources) {
				return refuse(al.Limit)
			}
			index = len(groups)
			keyIndex[key] = index
			groups = append(groups, group{key: key})
		}
		g := &groups[index]
		bit := uint16(1) << pos
		if g.supplied&bit != 0 {
			return refuse(al.Conflict)
		}
		g.supplied |= bit
		v, exists := row[vf]
		if !exists {
			continue
		}
		if v == nil {
			g.null |= bit
			continue
		}
		if !al.Matches(kind, v) {
			return refuse(al.Invalid)
		}
		if s, ok := v.(string); ok {
			if len(s) > sourceAgreementValueBytes {
				return refuse(al.Limit)
			}
			if !utf8.ValidString(s) {
				return refuse(al.Invalid)
			}
		}
		if g.knownCount == 0 {
			g.first = v
		} else if g.first != v {
			g.disagrees = true
		}
		g.knownCount++
		g.known |= bit
	}

	out := make([]any, 0, len(groups))
	total := 2
	for _, g := range groups {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		known, null, missing, unsupplied := []any{}, []any{}, []any{}, []any{}
		for j, label := range sources {
			bit := uint16(1) << uint(j)
			switch {
			case g.known&bit != 0:
				known = append(known, label)
			case g.null&bit != 0:
				null = append(null, label)
			case g.supplied&bit != 0:
				missing = append(missing, label)
			default:
				unsupplied = append(unsupplied, label)
			}
		}
		status := "insufficient"
		if g.disagrees {
			status = "disagrees"
		} else if g.knownCount >= 2 {
			status = "agrees"
		}
		r := al.Inputs{"key": g.key, "status": status, "known_sources": known, "null_sources": null,
			"missing_field_sources": missing, "not_supplied_sources": unsupplied}
		raw, e := json.Marshal(r)
		if e != nil {
			return refuse(al.Failed)
		}
		total += len(raw)
		if len(out) > 0 {
			total++
		}
		if total > sourceAgreementOutputBytes {
			return refuse(al.Limit)
		}
		out = append(out, r)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return out, nil
}
