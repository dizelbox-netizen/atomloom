package studio

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Offers are only same-name versions with identical named input/output ports.
// Checking the call's outer 'object' kind would miss nested field type drift.
func visualLocalCallPlans(b textdsl.Bundle, base al.Compiler) (map[string]*al.Plan, error) {
	c, err := b.Compiler(base)
	if err != nil {
		return nil, err
	}
	plans := make(map[string]*al.Plan, len(b.Definitions))
	for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
		f := b.Definitions[key]
		if len(f.Steps) > maxSteps {
			return nil, al.Reject(al.Limit)
		}
		p, err := c.Compile(f)
		if err != nil {
			return nil, err
		}
		if err := p.RequirePure(); err != nil {
			return nil, err
		}
		plans[key] = p
	}
	return plans, nil
}

func visualCanSwitchLocalCall(plans map[string]*al.Plan, old, next string) bool {
	a, z := plans[old], plans[next]
	name, _, _ := strings.Cut(old, "@")
	nextName, _, _ := strings.Cut(next, "@")
	return a != nil && z != nil && old != next && name == nextName && z.MatchesInterface(a.Inputs(), a.Outputs())
}

func (wb *local) visualSwitchLocalCall(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	source, ok := m["formula"].(string)
	bundlePin, bundleOK := m["expected_bundle"].(string)
	planPin, planOK := m["expected_plan"].(string)
	step, stepOK := m["step"].(string)
	old, oldOK := m["expected_operation"].(string)
	next, nextOK := m["operation"].(string)
	section, named := m["section"].(string)
	entryPin, hasEntryPin := m["expected_entry_plan"].(string)
	fields := 7
	if named {
		if !al.ValidOperationKey(section) || !hasEntryPin || !labSplitPin(entryPin) {
			fail(400, al.Invalid)
			return
		}
		fields += 2
	}
	if len(m) != fields || m["action"] != "visual_switch_local_call" || !ok || !bundleOK || !planOK || !stepOK ||
		!oldOK || !nextOK || !labSplitPin(bundlePin) || !labSplitPin(planPin) ||
		!authorID.MatchString(step) || !al.ValidOperationKey(old) || !al.ValidOperationKey(next) {
		fail(400, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		fail(413, al.Limit)
		return
	}
	reject := func(code al.Code) { fail(422, code) }
	if r.Context().Err() != nil {
		reject(al.Canceled)
		return
	}
	if visualBundleIdentity(source) != bundlePin {
		reject(al.Conflict)
		return
	}
	b, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	if !definitionDraftBundleFits(b) {
		reject(al.Limit)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	before, err := b.Compile(base)
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	if (!named && before.Hash() != planPin) || (named && before.Hash() != entryPin) {
		reject(al.Conflict)
		return
	}
	if err := before.RequirePure(); err != nil {
		reject(al.CodeOf(err))
		return
	}
	plans, err := visualLocalCallPlans(b, base)
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	selectedBefore := before
	if named {
		selectedBefore = plans[section]
		if selectedBefore == nil || selectedBefore.Hash() != planPin {
			reject(al.Conflict)
			return
		}
	}
	if next == section || !visualCanSwitchLocalCall(plans, old, next) {
		reject(al.Invalid)
		return
	}
	var target textdsl.BundleDeclaration
	for _, d := range b.Declarations {
		if d.Key == section {
			target = d
			break
		}
	}
	if target.Start >= target.End || target.End >= len(source) {
		reject(al.Invalid)
		return
	}
	draft, err := textdsl.RewireLetOperation([]byte(source[target.Start:target.End]), step, old, next)
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	updated := source[:target.Start] + string(draft) + source[target.End:]
	if len(updated) > maxFormula {
		reject(al.Limit)
		return
	}
	candidate, err := textdsl.ParseBundle([]byte(updated))
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	after, err := candidate.Compile(base)
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	if err := after.RequirePure(); err != nil {
		reject(al.CodeOf(err))
		return
	}
	if !after.MatchesInterface(before.Inputs(), before.Outputs()) {
		reject(al.Conflict)
		return
	}
	selectedAfter := after
	if named {
		plansAfter, err := visualLocalCallPlans(candidate, base)
		if err != nil {
			reject(al.CodeOf(err))
			return
		}
		selectedAfter = plansAfter[section]
		if selectedAfter == nil || !selectedAfter.MatchesInterface(selectedBefore.Inputs(), selectedBefore.Outputs()) {
			reject(al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		reject(al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"formula": updated, "hash": selectedAfter.Hash()})
}
