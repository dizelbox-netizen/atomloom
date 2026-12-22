package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxHandoffContractBytes  = 64 << 10
	MaxHandoffCandidateBytes = MaxDraftBytes
	MaxHandoffOracleBytes    = 1 << 20
	MaxHandoffJobBytes       = (512 << 10) + (4 << 10)
	MaxHandoffReviewBytes    = 8 << 10

	LocalHandoffPurpose = "pure-local-worker-handoff"
)

// LocalHandoffSources are the exact owner-supplied document bytes. The caller
// must not mutate them concurrently with verification. No source path is
// accepted or discovered by this package.
type LocalHandoffSources struct {
	Contract, Candidate, Oracle, Job, Review []byte
}

// LocalHandoffReview binds exact document bytes and a compiled plan. It is an
// operator-provided local record, not an authenticated identity or signature.
type LocalHandoffReview struct {
	Schema          int    `json:"schema"`
	Purpose         string `json:"purpose"`
	ContractSHA256  string `json:"contract_sha256"`
	CandidateSHA256 string `json:"candidate_sha256"`
	OracleSHA256    string `json:"oracle_sha256"`
	JobSHA256       string `json:"job_sha256"`
	PlanSHA256      string `json:"plan_sha256"`
}

type LocalHandoffReport struct {
	Status       string `json:"status"`
	PlanSHA256   string `json:"plan_sha256"`
	ReviewSHA256 string `json:"review_sha256"`
	CaseCount    int    `json:"case_count"`
}

func handoffObject(raw []byte, fields int) (al.Inputs, error) {
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != fields {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}

func parseLocalHandoffReview(raw []byte) (LocalHandoffReview, error) {
	m, e := handoffObject(raw, 7)
	if e != nil {
		return LocalHandoffReview{}, e
	}
	purpose, ok := m["purpose"].(string)
	if m["schema"] != int64(1) || !ok || purpose != LocalHandoffPurpose {
		return LocalHandoffReview{}, al.Reject(al.Invalid)
	}
	fields := []string{"contract_sha256", "candidate_sha256", "oracle_sha256", "job_sha256", "plan_sha256"}
	digests := [5]string{}
	for i, key := range fields {
		d, ok := m[key].(string)
		if !ok || !validDigest(d) {
			return LocalHandoffReview{}, al.Reject(al.Invalid)
		}
		digests[i] = d
	}
	return LocalHandoffReview{1, purpose, digests[0], digests[1], digests[2], digests[3], digests[4]}, nil
}

func parseHandoffContract(raw []byte) (DraftContract, error) {
	m, e := handoffObject(raw, 4)
	if e != nil {
		return DraftContract{}, e
	}
	desc, descOK := m["description"].(string)
	ins, inOK := m["inputs"].(al.Inputs)
	outs, outOK := m["outputs"].(al.Inputs)
	keys, allowOK := m["allow"].([]any)
	if !descOK || !inOK || !outOK || !allowOK {
		return DraftContract{}, al.Reject(al.Invalid)
	}
	if len(ins) > 128 || len(outs) > 128 || len(keys) > 128 {
		return DraftContract{}, al.Reject(al.Limit)
	}
	ports := func(in al.Inputs) (al.Ports, error) {
		out := make(al.Ports, len(in))
		for k, v := range in {
			kind, ok := v.(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			out[k] = al.Kind(kind)
		}
		return out, nil
	}
	i, e := ports(ins)
	if e != nil {
		return DraftContract{}, e
	}
	o, e := ports(outs)
	if e != nil {
		return DraftContract{}, e
	}
	allow := make([]string, 0, len(keys))
	for _, v := range keys {
		k, ok := v.(string)
		if !ok {
			return DraftContract{}, al.Reject(al.Invalid)
		}
		allow = append(allow, k)
	}
	return DraftContract{Description: desc, Inputs: i, Outputs: o, Allow: allow}, nil
}

func parseHandoffOracle(raw []byte) ([]Scenario, error) {
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > MaxDraftCases {
		return nil, al.Reject(al.Limit)
	}
	cases := make([]Scenario, 0, len(rows))
	for _, v := range rows {
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := row["case_id"].(string)
		in, inOK := row["input"].(al.Inputs)
		out, outOK := row["expected"].(al.Inputs)
		if !idOK || !inOK || !outOK {
			return nil, al.Reject(al.Invalid)
		}
		cases = append(cases, Scenario{Schema: 1, ID: id, Input: in, Expected: out})
	}
	return cases, nil
}

type localHandoffJob struct {
	formula []byte
	input   al.Inputs
}

// This is the public local queue-submit v1 manifest: a genuine Job to
// validate, not a fixture with an expected operational result attached.
func parseHandoffJob(raw []byte) (localHandoffJob, error) {
	m, e := handoffObject(raw, 5)
	if e != nil {
		return localHandoffJob{}, e
	}
	id, idOK := m["id"].(string)
	attempts, attemptOK := m["max_attempts"].(int64)
	f, formulaOK := m["formula"].(al.Inputs)
	input, inputOK := m["inputs"].(al.Inputs)
	if m["schema"] != int64(1) || !idOK || len(id) > 64 || strings.Contains(id, ".") ||
		!al.ValidOperationKey(id+"@1.0.0") || !attemptOK || attempts < 1 || attempts > 16 || !formulaOK || !inputOK {
		return localHandoffJob{}, al.Reject(al.Invalid)
	}
	formula, e := json.Marshal(f)
	if e != nil {
		return localHandoffJob{}, al.Reject(al.Invalid)
	}
	if len(formula) > MaxDraftBytes {
		return localHandoffJob{}, al.Reject(al.Limit)
	}
	return localHandoffJob{formula, input}, nil
}

// VerifyLocalHandoff checks the externally supplied pin for a manual local
// review and its exact target bytes before compiling any formula. It checks
// equivalence of the candidate and intended queue plan, validates (but never
// invokes on) the job's typed input, then executes only the disjoint oracle.
// The result is evidence about this local review, not authentication,
// approval, promotion, submission, or proof of correctness on the job input.
func VerifyLocalHandoff(ctx context.Context, s al.Snapshot, sources LocalHandoffSources, reviewPin string) (LocalHandoffReport, error) {
	fail := func(code al.Code) (LocalHandoffReport, error) { return LocalHandoffReport{}, al.Reject(code) }
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if !validDigest(reviewPin) {
		return fail(al.Invalid)
	}
	if len(sources.Contract) > MaxHandoffContractBytes || len(sources.Candidate) > MaxHandoffCandidateBytes ||
		len(sources.Oracle) > MaxHandoffOracleBytes || len(sources.Job) > MaxHandoffJobBytes || len(sources.Review) > MaxHandoffReviewBytes {
		return fail(al.Limit)
	}
	sources = LocalHandoffSources{bytes.Clone(sources.Contract), bytes.Clone(sources.Candidate), bytes.Clone(sources.Oracle), bytes.Clone(sources.Job), bytes.Clone(sources.Review)}
	if chainDigest(sources.Review) != reviewPin {
		return fail(al.Conflict)
	}
	review, e := parseLocalHandoffReview(sources.Review)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if chainDigest(sources.Contract) != review.ContractSHA256 || chainDigest(sources.Candidate) != review.CandidateSHA256 ||
		chainDigest(sources.Oracle) != review.OracleSHA256 || chainDigest(sources.Job) != review.JobSHA256 {
		return fail(al.Conflict)
	}
	contract, e := parseHandoffContract(sources.Contract)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	oracle, e := parseHandoffOracle(sources.Oracle)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	job, e := parseHandoffJob(sources.Job)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	g, e := newDraftGate(ctx, s, contract, oracle)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	p, e := g.compile(ctx, s, sources.Candidate)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	d, e := g.compile(ctx, s, job.formula)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	candidatePlan, jobPlan := p.Canonical(), d.Canonical()
	if len(candidatePlan) > MaxDraftBytes || len(jobPlan) > MaxDraftBytes {
		return fail(al.Limit)
	}
	if p.Hash() != review.PlanSHA256 || d.Hash() != p.Hash() || !bytes.Equal(candidatePlan, jobPlan) {
		return fail(al.Conflict)
	}
	frozen, _, e := draftData(job.input, g.in)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if e = d.ValidateInputs(frozen); e != nil {
		return fail(al.CodeOf(e))
	}
	input, e := json.Marshal(frozen)
	if e != nil {
		return fail(al.Invalid)
	}
	for _, ex := range g.cases {
		raw, e := json.Marshal(ex.Input)
		if e != nil {
			return fail(al.Invalid)
		}
		if bytes.Equal(raw, input) {
			return fail(al.Conflict)
		}
	}
	report, e := g.check(ctx, s, sources.Candidate)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if report.PlanHash != p.Hash() {
		return fail(al.Conflict)
	}
	return LocalHandoffReport{"review_checked", p.Hash(), reviewPin, report.Cases}, nil
}
