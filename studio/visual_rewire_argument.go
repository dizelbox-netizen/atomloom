package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualRewireArgument(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	source, sok := m["formula"].(string)
	pin, pok := m["expected_plan"].(string)
	step, stok := m["step"].(string)
	port, portOK := m["port"].(string)
	ref, rok := m["ref"].(string)
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, 403, al.Reject(al.Denied))
		return
	}
	bundled := textdsl.IsBundle([]byte(source))
	section, sectionOK := m["section"].(string)
	bundlePin, bundlePinOK := m["expected_bundle"].(string)
	shaped := !bundled && len(m) == 6 || bundled && len(m) == 8 && sectionOK &&
		al.ValidOperationKey(section) && bundlePinOK && labSplitPin(bundlePin)
	if !shaped || !sok || !pok || !stok || !portOK || !rok || !labSplitPin(pin) ||
		!authorID.MatchString(step) || !authorID.MatchString(port) || !directOutputReference.MatchString(ref) ||
		!isTextFormula(source) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula {
		respondError(w, 413, al.Reject(al.Limit))
		return
	}
	reject := func(e error) { respondError(w, 422, al.Reject(al.CodeOf(e))) }
	if bundled && visualBundleIdentity(source) != bundlePin {
		reject(al.Reject(al.Conflict))
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	body := source
	compiler := base
	var span textdsl.BundleDeclaration
	var doc al.Formula
	var plan *al.Plan
	var err error
	if bundled {
		parsed, e := textdsl.ParseBundle([]byte(source))
		if e != nil {
			reject(e)
			return
		}
		var ok bool
		doc, ok = parsed.Definitions[section]
		if !ok {
			reject(al.Reject(al.Invalid))
			return
		}
		for _, d := range parsed.Declarations {
			if d.Key == section {
				span = d
				break
			}
		}
		body = source[span.Start:span.End]
		compiler, plan, err = pureRewireBundlePlans(parsed, base, section)
	} else {
		doc, err = textdsl.Parse([]byte(source))
		if err == nil {
			if len(doc.Steps) > maxSteps {
				reject(al.Reject(al.Limit))
				return
			}
			plan, err = compiler.Compile(doc)
		}
	}
	if err != nil {
		reject(err)
		return
	}
	if !rewireLetsOnly(doc) {
		reject(al.Reject(al.Denied))
		return
	}
	if err = plan.RequirePure(); err != nil {
		reject(err)
		return
	}
	if plan.Hash() != pin {
		reject(al.Reject(al.Conflict))
		return
	}

	i := slices.IndexFunc(doc.Steps, func(s al.Step) bool { return s.ID == step })
	if i < 0 || doc.Steps[i].Control != nil {
		reject(al.Reject(al.Invalid))
		return
	}
	node := doc.Steps[i]
	spec, ok := wb.snapshot.Lookup(node.Use)
	if !ok || !stockAtomContract(wb.snapshot, spec) {
		reject(al.Reject(al.Denied))
		return
	}
	kind := spec.Inputs[port]
	raw, err := json.Marshal(node.With[port])
	var expression struct{ Ref string }
	if err != nil || json.Unmarshal(raw, &expression) != nil || kind == "" || expression.Ref == "" || expression.Ref == ref[1:] {
		reject(al.Reject(al.Invalid))
		return
	}

	// The final compiler remains authoritative for transitive dependencies,
	// including explicit after edges. The exact signature guards the port.
	var nextKind al.Kind
	if name, ok := strings.CutPrefix(ref, "$inputs."); ok {
		nextKind = plan.Inputs()[name]
	} else if name, ok := strings.CutPrefix(ref, "$steps."); ok {
		for _, producer := range plan.Explain().Nodes {
			if producer.ID == name {
				nextKind = producer.Atom.Output
				break
			}
		}
	}
	if nextKind != kind {
		reject(al.Reject(al.Invalid))
		return
	}

	next, err := textdsl.RewireLetReference([]byte(body), step, port, "$"+expression.Ref, ref)
	if err != nil {
		reject(err)
		return
	}
	if len(next) > maxFormula {
		reject(al.Reject(al.Limit))
		return
	}
	candidate, err := textdsl.Parse(next)
	if err != nil {
		reject(err)
		return
	}
	// Check the semantic edit too: no literal, operation version, declaration,
	// dependency, or output reference may change as a side effect.
	doc.Steps[i].With = maps.Clone(node.With)
	doc.Steps[i].With[port] = al.Ref(ref[1:])
	if !reflect.DeepEqual(doc, candidate) {
		reject(al.Reject(al.Invalid))
		return
	}
	var updated *al.Plan
	finished := string(next)
	if bundled {
		finished = source[:span.Start] + finished + source[span.End:]
		if len(finished) > maxFormula {
			reject(al.Reject(al.Limit))
			return
		}
		bundle, e := textdsl.ParseBundle([]byte(finished))
		if e != nil {
			reject(e)
			return
		}
		_, updated, err = pureRewireBundlePlans(bundle, base, section)
	} else {
		updated, err = compiler.Compile(candidate)
	}
	if err != nil {
		reject(err)
		return
	}
	if err = updated.RequirePure(); err != nil {
		reject(err)
		return
	}
	if !maps.Equal(plan.Inputs(), updated.Inputs()) || !maps.Equal(plan.Outputs(), updated.Outputs()) {
		reject(al.Reject(al.Invalid))
		return
	}
	respondJSON(w, al.Inputs{"formula": finished, "hash": updated.Hash()})
}

func visualBundleIdentity(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

func rewireLetsOnly(f al.Formula) bool {
	return !slices.ContainsFunc(f.Steps, func(s al.Step) bool { return s.Control != nil })
}

// Compile every named definition, including unused siblings, with the same
// closed stock snapshot and local version resolution used by the entry.
func pureRewireBundlePlans(bundle textdsl.Bundle, base al.Compiler, selected string) (al.Compiler, *al.Plan, error) {
	compiler, err := bundle.Compiler(base)
	if err != nil {
		return al.Compiler{}, nil, err
	}
	check := func(f al.Formula) (*al.Plan, error) {
		if len(f.Steps) > maxSteps {
			return nil, al.Reject(al.Limit)
		}
		p, e := compiler.Compile(f)
		if e != nil {
			return nil, e
		}
		if e = p.RequirePure(); e != nil {
			return nil, e
		}
		return p, nil
	}
	var chosen *al.Plan
	for _, key := range slices.Sorted(maps.Keys(bundle.Definitions)) {
		p, e := check(bundle.Definitions[key])
		if e != nil {
			return al.Compiler{}, nil, e
		}
		if key == selected {
			chosen = p
		}
	}
	entry, e := check(bundle.Entry)
	if e != nil {
		return al.Compiler{}, nil, e
	}
	if selected == "" {
		chosen = entry
	}
	if chosen == nil {
		return al.Compiler{}, nil, al.Reject(al.Invalid)
	}
	return compiler, chosen, nil
}
