package tune

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

const PolicyProposalVersion = 1

// PolicyProposal is a reproducible research request, not a release certificate.
// No booleans or metrics supplied by its producer can authorize execution.
type PolicyProposal struct {
	Version        int             `json:"version"`
	ID             string          `json:"id"`
	Source         string          `json:"source"`
	Day            string          `json:"day"`
	Stage          string          `json:"stage"`
	BaseVersion    int             `json:"baseVersion"`
	BeforeSHA256   string          `json:"beforeSHA256"`
	Payload        json.RawMessage `json:"payload"`
	ReleaseAllowed bool            `json:"releaseAllowed"`
	Reason         string          `json:"reason"`
}

type PolicyReview struct {
	ID             string `json:"id,omitempty"`
	Source         string `json:"source"`
	Stage          string `json:"stage"`
	ReleaseAllowed bool   `json:"releaseAllowed"`
	Reason         string `json:"reason"`
	Error          string `json:"error,omitempty"`
}

func (p *LiveProvider) policyFailureLocked(source string, err error) {
	p.tbl.PolicyReview = &PolicyReview{Source: source, Stage: "IMPLEMENTED", Reason: "Предложение не допущено к применению.", Error: err.Error()}
	p.dirty = true
}

func (p *LiveProvider) ProposePolicyChange(source string, payload any, at time.Time) (*PolicyProposal, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.proposePolicyLocked(source, payload, at)
}

func (p *LiveProvider) proposePolicyLocked(source string, payload any, at time.Time) (*PolicyProposal, error) {
	review := &PolicyReview{Source: source, Stage: "IMPLEMENTED", Reason: "Нужны независимая проверка портфеля и контролируемый выпуск. Торговый профиль не изменён."}
	fail := func(err error) (*PolicyProposal, error) {
		review.Error = err.Error()
		p.tbl.PolicyReview = review
		p.dirty = true
		return nil, err
	}
	if at.IsZero() || source == "" {
		return fail(fmt.Errorf("policy proposal requires source and observation time"))
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fail(fmt.Errorf("invalid policy proposal: %w", err))
	}
	before, err := json.Marshal(struct {
		Bases       Bases
		Global      *CellState
		Cells, Axes map[string]*CellState
	}{p.bases, p.tbl.Global, p.tbl.Cells, p.tbl.Axes})
	if err != nil {
		return fail(fmt.Errorf("execution policy cannot be identified: %w", err))
	}
	proposal := &PolicyProposal{Version: PolicyProposalVersion, Source: source, Day: dayOf(at), Stage: "IMPLEMENTED", BaseVersion: p.tbl.Version, BeforeSHA256: historicalHash(before), Payload: data, Reason: review.Reason}
	canonical, err := json.Marshal(proposal)
	if err != nil {
		return fail(err)
	}
	proposal.ID = historicalHash(canonical)
	data, err = json.MarshalIndent(proposal, "", "  ")
	if err != nil {
		return fail(err)
	}
	path := filepath.Join(filepath.Dir(p.tblPath), "policy-proposals", proposal.ID+".json")
	old, err := os.ReadFile(path)
	if err == nil {
		if !bytes.Equal(old, data) {
			return fail(fmt.Errorf("policy proposal artifact was modified: %s", proposal.ID))
		}
	} else {
		if !os.IsNotExist(err) {
			return fail(err)
		}
		if err := durablefile.Write(path, data, 0600); err != nil {
			return fail(fmt.Errorf("policy proposal persistence: %w", err))
		}
	}
	review.ID = proposal.ID
	p.tbl.PolicyReview = review
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: at.Format(time.RFC3339), Param: "исследовательское предложение", Cell: "global", Reason: review.Reason + " ID=" + proposal.ID, Source: source, Version: p.tbl.Version, Status: "proposed"})
	return proposal, nil
}

func clonePolicyTable(t *LiveTable) *LiveTable {
	c := *t
	c.Cells = copyStates(t.Cells)
	c.Axes = copyStates(t.Axes)
	if t.Global != nil {
		g := *t.Global
		c.Global = &g
	}
	return &c
}

type PolicyDelta struct {
	Scope  string    `json:"scope"`
	Key    string    `json:"key"`
	Before CellState `json:"before"`
	After  CellState `json:"after"`
}
