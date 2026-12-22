package kirovhouses

import (
	"reflect"
	"strings"

	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/connectors"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
	"maps"
	"slices"
)

func (spec sourceDoc) bundleKey() string {
	return "kirov." + spec.site + "_" + spec.phase + "@1.0.0"
}

// WorkflowFormula is the single source document for the four page formulas
// and the reconciliation entry. The host still owns iteration and storage.
func WorkflowFormula() string {
	var source strings.Builder
	source.WriteString("loom bundle 1;\n# Единый документ: чтение, циклы каталогов, очереди, сверка и сохранение.\n# Параллельный запуск и обработка отказа ветки видны ниже. Оболочка проверяет полномочия и подаёт метрики.\n")
	for _, spec := range documentSpecs() {
		source.WriteString("\n" + "def " + spec.bundleKey() + " {\n" + spec.formula() + "}\n")
		if spec.phase == "catalog" {
			page, walk := spec.paginationKeys()
			source.WriteString("\ndef " + page + " {\n" + spec.pageFormula() + "}\n")
			source.WriteString("\ndef " + walk + " {\n" + spec.iteratorFormula() + "}\n")
		} else {
			item, queue := spec.queueKeys()
			source.WriteString("\ndef " + item + " {\n" + spec.queueItemFormula() + "}\n")
			source.WriteString("\ndef " + queue + " {\n" + spec.queueFormula() + "}\n")
		}
	}
	parallel := defaultCombinedProgram()
	for _, key := range slices.Sorted(maps.Keys(parallel)) {
		source.WriteString("\ndef " + key + " {\n" + parallel[key] + "}\n")
	}
	source.WriteString("\ndef " + readRegistryKey + " {\n" + readRegistryFormula + "}\n")
	source.WriteString("\ndef " + prepareKey + " {\n" + prepareFormula + "}\n")
	source.WriteString("\ndef " + publishKey + " {\n" + publishFormula + "}\n")
	source.WriteString("\ndef " + reconciliationKey + " {\n" + Formula() + "}\n")
	source.WriteString("\nentry {\n" + transactionFormula + "}\n")
	return source.String()
}

const MaxWorkflowSource = 64 << 10

func workflowParts(source string) (entry string, specs []sourceDoc, err error) {
	specs = documentSpecs()
	if !textdsl.IsBundle([]byte(source)) {
		return source, specs, nil
	}
	if len(source) > MaxWorkflowSource {
		return "", nil, al.Reject(al.Limit)
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return "", nil, e
	}
	definitionCount := len(b.Definitions)
	_, modern := b.Definitions[reconciliationKey]
	if modern {
		definitionCount--
	}
	if _, present := b.Definitions[publishKey]; present {
		definitionCount--
	}
	if _, present := b.Definitions[readRegistryKey]; present {
		definitionCount--
	}
	if _, present := b.Definitions[prepareKey]; present {
		definitionCount--
	}
	parallelProgram, err := combinedFromBundle(b, source)
	if err != nil {
		return "", nil, err
	}
	definitionCount -= len(parallelProgram)
	queuePresent := definitionCount == len(specs)+8
	paginationPresent := definitionCount == len(specs)+4 || queuePresent
	if definitionCount != len(specs) && !paginationPresent {
		return "", nil, al.Reject(al.Invalid)
	}
	blocks := map[string]string{}
	for _, section := range b.Declarations {
		blocks[section.Key] = source[section.Start:section.End]
	}
	if read, exists := blocks[readRegistryKey]; exists {
		if e = checkRegistryRead(read); e != nil {
			return "", nil, e
		}
	}
	if prepare, exists := blocks[prepareKey]; exists {
		if _, e = compilePreparation(prepare); e != nil {
			return "", nil, e
		}
	}
	if publish, exists := blocks[publishKey]; exists {
		if e = checkPublication(publish); e != nil {
			return "", nil, e
		}
	}
	for i, spec := range specs {
		key := spec.bundleKey()
		edited, found := b.Definitions[key]
		if !found {
			return "", nil, al.Reject(al.Invalid)
		}
		original, e := textdsl.Parse([]byte(spec.formula()))
		if e != nil {
			return "", nil, e
		}
		if edited.Name != original.Name || !reflect.DeepEqual(edited.Inputs, original.Inputs) {
			return "", nil, al.Reject(al.Invalid)
		}
		// Exactly one unchanged guarded read. Operators cannot acquire extra
		// requests by moving the read into a control branch, cache, retry or MAP.
		allowed := false
		for _, step := range edited.Steps {
			if step.Control != nil {
				for _, use := range step.Control.Cases {
					if use == readDocumentKey {
						return "", nil, al.Reject(al.Denied)
					}
				}
			}
			if step.Use != readDocumentKey {
				continue
			}
			for _, baseline := range original.Steps {
				if baseline.ID == "html" && reflect.DeepEqual(baseline, step) && !allowed {
					allowed = true
					goto next
				}
			}
			return "", nil, al.Reject(al.Denied)
		next:
		}
		if !allowed {
			return "", nil, al.Reject(al.Denied)
		}
		specs[i].override = blocks[key]
		plan, e := specs[i].compile(nil)
		if e != nil {
			return "", nil, e
		}
		baseline, e := spec.compile(nil)
		if e != nil {
			return "", nil, e
		}
		if !reflect.DeepEqual(plan.Explain().Outputs, baseline.Explain().Outputs) {
			return "", nil, al.Reject(al.Invalid)
		}
		if spec.phase == "catalog" && paginationPresent {
			page, walk := spec.paginationKeys()
			if blocks[page] == "" || blocks[walk] == "" {
				return "", nil, al.Reject(al.Invalid)
			}
			specs[i].pageOverride, specs[i].iteratorOverride = blocks[page], blocks[walk]
			if _, e = specs[i].compilePagination(nil); e != nil {
				return "", nil, e
			}
		}

		if spec.phase == "card" && queuePresent {
			item, queue := spec.queueKeys()
			if blocks[item] == "" || blocks[queue] == "" {
				return "", nil, al.Reject(al.Invalid)
			}
			specs[i].queueItemOverride, specs[i].queueOverride = blocks[item], blocks[queue]
			if _, e = specs[i].compileQueue(nil); e != nil {
				return "", nil, e
			}
		}

	}
	if len(parallelProgram) > 0 {
		if !queuePresent {
			return "", nil, al.Reject(al.Invalid)
		}
		if _, e = compileScopedParallel(specs, nil, nil, nil, parallelProgram); e != nil {
			return "", nil, e
		}
	}
	if modern {
		if len(parallelProgram) == 0 || blocks[readRegistryKey] == "" || blocks[prepareKey] == "" || blocks[publishKey] == "" {
			return "", nil, al.Reject(al.Invalid)
		}
		if e = checkTransaction(blocks[""]); e != nil {
			return "", nil, e
		}
		return blocks[reconciliationKey], specs, nil
	}
	return blocks[""], specs, nil
}

// WorkflowEditorCompiler resolves capabilities for inspection only. The
// synthetic read atom always denies execution. Real I/O remains with Refresh.
func WorkflowEditorCompiler() (al.Compiler, error) {
	r := std.Registry()
	if e := webdata.Register(r); e != nil {
		return al.Compiler{}, e
	}
	for _, spec := range []al.Spec{
		{Name: "source.http_read_html", Version: "1.0.0", Inputs: al.Ports{"url": al.String, "origin": al.String, "limit_bytes": al.Int}, Output: al.String, Effect: al.Read, Capabilities: []string{"https.read"}},
		{Name: "kirov.group_addresses", Version: "1.0.0", Inputs: al.Ports{"listings": al.Records}, Output: al.Records, Effect: al.Pure},
	} {
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { return nil, al.Reject(al.Denied) }}); e != nil {
			return al.Compiler{}, e
		}
	}
	if e := registerTransactionValidation(r, nil); e != nil {
		return al.Compiler{}, e
	}
	if e := registerRegistryRead(r, nil); e != nil {
		return al.Compiler{}, e
	}
	if e := connectors.RegisterBoundJSONReplace(r); e != nil {
		return al.Compiler{}, e
	}
	return al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true, al.Write: true}}, nil
}

func combinedFromBundle(bundle textdsl.Bundle, source string) (combinedProgram, error) {
	expected := defaultCombinedProgram()
	p := combinedProgram{}
	for _, d := range bundle.Declarations {
		if _, ok := expected[d.Key]; ok {
			p[d.Key] = source[d.Start:d.End]
		}
	}
	if len(p) != 0 && len(p) != len(expected) {
		return nil, al.Reject(al.Invalid)
	}
	return p, nil
}

func combinedSource(source string) (combinedProgram, error) {
	if !textdsl.IsBundle([]byte(source)) {
		return nil, nil
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return nil, e
	}
	return combinedFromBundle(b, source)
}

func transactionStages(source string) (map[string]string, error) {
	if !textdsl.IsBundle([]byte(source)) {
		return nil, nil
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return nil, e
	}
	if _, ok := b.Definitions[reconciliationKey]; !ok {
		return nil, nil
	}
	wanted := map[string]bool{"": true, reconciliationKey: true, readRegistryKey: true, prepareKey: true, publishKey: true, parallelKey: true}
	result := map[string]string{}
	for _, d := range b.Declarations {
		if !wanted[d.Key] {
			continue
		}
		key := d.Key
		if key == "" {
			key = transactionKey
		}
		result[key] = source[d.Start:d.End]
	}
	if len(result) != len(wanted) {
		return nil, al.Reject(al.Invalid)
	}
	return result, nil
}
