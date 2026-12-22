package main

import (
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

type formulaPack struct{ path, pin string }

type formulaOptions struct {
	input string
	packs []formulaPack
}

func formulaOptionPath(s string) bool { return s != "" && !strings.HasPrefix(s, "--") }

func formulaPin(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func parseFormulaOptions(args []string, allowInput, needInput bool) (formulaOptions, error) {
	var opts formulaOptions
	for len(args) > 0 {
		switch args[0] {
		case "--input":
			if !allowInput || opts.input != "" || len(args) < 2 || !formulaOptionPath(args[1]) {
				return formulaOptions{}, al.Reject(al.Invalid)
			}
			opts.input = args[1]
			args = args[2:]
		case "--pack":
			if len(args) < 3 || !formulaOptionPath(args[1]) || !formulaPin(args[2]) {
				return formulaOptions{}, al.Reject(al.Invalid)
			}
			if len(opts.packs) == maxHubPacks {
				return formulaOptions{}, al.Reject(al.Limit)
			}
			opts.packs = append(opts.packs, formulaPack{args[1], args[2]})
			args = args[3:]
		default:
			return formulaOptions{}, al.Reject(al.Invalid)
		}
	}
	if needInput && opts.input == "" {
		return formulaOptions{}, al.Reject(al.Invalid)
	}
	return opts, nil
}

func (opts formulaOptions) compiler(atoms al.Snapshot) (al.Compiler, error) {
	if len(opts.packs) == 0 {
		return al.Compiler{Atoms: atoms}, nil
	}
	lib := packs.New(atoms)
	for _, file := range opts.packs {
		raw, err := readHubFile(file.path, 1<<20)
		if err != nil {
			return al.Compiler{}, err
		}
		if err = lib.InstallPinned(raw, file.pin); err != nil {
			return al.Compiler{}, err
		}
	}
	return lib.Compiler(), nil
}
