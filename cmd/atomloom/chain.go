package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Lab inputs are explicit local files, never directories, devices or streams.
func chainFile(path string, max int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, al.Reject(al.Unavailable)
	}
	if info.Size() > max {
		return nil, al.Reject(al.Limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	if int64(len(b)) > max {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}

func chainGoal(path string) (lab.ChainGoal, error) {
	var goal lab.ChainGoal
	b, err := chainFile(path, 64<<10)
	if err != nil {
		return goal, err
	}
	raw, err := al.Decode(b)
	if err != nil {
		return goal, err
	}
	m, ok := raw.(al.Inputs)
	if !ok || len(m) != 5 || m["input"] == nil || m["output"] == nil ||
		m["allow"] == nil || m["max_depth"] == nil || m["max_candidates"] == nil ||
		json.Unmarshal(b, &goal) != nil {
		return goal, al.Reject(al.Invalid)
	}
	return goal, nil
}

func chainExamples(path string) ([]lab.Scenario, error) {
	b, err := chainFile(path, 1<<20)
	if err != nil {
		return nil, err
	}
	return decodeChainExamples(b)
}

func decodeChainExamples(b []byte) ([]lab.Scenario, error) {
	raw, err := al.Decode(b)
	if err != nil {
		return nil, err
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) == 0 || len(rows) > 24 {
		return nil, al.Reject(al.Invalid)
	}
	examples := make([]lab.Scenario, 0, len(rows))
	for _, r := range rows {
		m, ok := r.(al.Inputs)
		if !ok || len(m) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := m["case_id"].(string)
		family, familyOK := m["family"].(string)
		input, inOK := m["input"].(al.Inputs)
		expected, outOK := m["expected"].(al.Inputs)
		if !(idOK && familyOK && inOK && outOK) {
			return nil, al.Reject(al.Invalid)
		}
		examples = append(examples, lab.Scenario{Schema: 1, ID: id, Family: family, Input: input, Expected: expected})
	}
	return examples, nil
}

// Publish a complete artifact or fail without overwriting an existing freeze.
func publishChain(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".atomloom-freeze-*")
	if err != nil {
		return al.Reject(al.Unavailable)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(b); err != nil || tmp.Sync() != nil || tmp.Close() != nil {
		return al.Reject(al.Unavailable)
	}
	if err = os.Link(tmp.Name(), path); os.IsExist(err) {
		return al.Reject(al.Conflict)
	}
	if err != nil {
		return al.Reject(al.Unavailable)
	}
	return nil
}

func chainCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	switch args[0] {
	case "synthesize-chain":
		if len(args) != 8 || args[2] != "--train" || args[4] != "--validation" || args[6] != "--out" {
			return nil, al.Reject(al.Invalid)
		}
		goal, err := chainGoal(args[1])
		if err != nil {
			return nil, err
		}
		train, err := chainExamples(args[3])
		if err != nil {
			return nil, err
		}
		validation, err := chainExamples(args[5])
		if err != nil {
			return nil, err
		}
		draft, err := lab.SynthesizeChain(ctx, s, goal, train, validation)
		if err != nil {
			return nil, err
		}
		b, digest, err := lab.FreezeChain(s, goal, draft)
		if err != nil {
			return nil, err
		}
		if err = publishChain(args[7], b); err != nil {
			return nil, err
		}
		return al.Inputs{"sha256": digest, "plan_sha256": draft.PlanHash, "candidates": draft.Candidates}, nil
	case "verify-chain":
		if len(args) != 6 || args[2] != "--sha256" || args[4] != "--holdout" {
			return nil, al.Reject(al.Invalid)
		}
		b, err := chainFile(args[1], 64<<10)
		if err != nil {
			return nil, err
		}
		f, err := lab.OpenChain(s, b, args[3])
		if err != nil {
			return nil, err
		}
		holdout, err := chainExamples(args[5])
		if err != nil {
			return nil, err
		}
		m, err := f.Verify(ctx, holdout)
		if err != nil {
			return nil, err
		}
		return al.Inputs{"sha256": args[3], "metrics": m, "passed": m.Correct == m.Cases}, nil
	default:
		return nil, al.Reject(al.Invalid)
	}
}
