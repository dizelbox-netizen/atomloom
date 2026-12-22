package main

import (
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func formulaContractCommand(atoms al.Snapshot, args []string) (any, error) {
	if len(args) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	opts, err := parseFormulaOptions(args[2:], false, false)
	if err != nil {
		return nil, err
	}
	compiler, err := opts.compiler(atoms)
	if err != nil {
		return nil, err
	}
	var plan *al.Plan
	if args[0] == "contract-text" {
		raw, err := readHubFile(args[1], textdsl.MaxBytes)
		if err != nil {
			return nil, err
		}
		if textdsl.IsBundle(raw) {
			b, e := textdsl.ParseBundle(raw)
			if e != nil {
				return nil, e
			}
			plan, err = b.Compile(compiler)
		} else {
			formula, e := textdsl.Parse(raw)
			if e != nil {
				return nil, e
			}
			plan, err = compiler.Compile(formula)
		}
		if err != nil {
			return nil, err
		}
	} else {
		raw, err := read(args[1])
		if err != nil {
			return nil, err
		}
		plan, err = textdsl.CompileDocumentJSON(raw, compiler)
		if err != nil {
			return nil, err
		}
	}
	return plan.Contract(), nil
}
