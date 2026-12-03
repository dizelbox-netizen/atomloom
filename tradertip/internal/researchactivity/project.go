package researchactivity

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/strictjson"
)

// Facts are derived from the saved producer bytes, never from editable display
// counters. All results in this feed are research observations, not authority.
type Facts struct {
	Scope       string       `json:"scope"`
	Outcome     string       `json:"outcome,omitempty"`
	CodeID      string       `json:"codeID,omitempty"`
	SourceID    string       `json:"sourceID,omitempty"`
	Engineering *Engineering `json:"engineering,omitempty"`
	Runs        []Run        `json:"runs,omitempty"`
	Diagnosis   *Diagnosis   `json:"diagnosis,omitempty"`
	PriceStudy  *PriceStudy  `json:"priceStudy,omitempty"`
	VolumeStudy *VolumeStudy `json:"volumeStudy,omitempty"`
}
type Engineering struct {
	Commands        int   `json:"commands"`
	FailedCommands  int   `json:"failedCommands"`
	Packages        int   `json:"packages"`
	SelectedTests   *int  `json:"selectedTests"`
	SelectedSkipped *int  `json:"selectedSkipped"`
	BrowserChecks   *int  `json:"browserChecks"`
	Vet             *bool `json:"vet"`
	Build           *bool `json:"build"`
	Race            bool  `json:"race"`
}
type Run struct {
	ID           string    `json:"id"`
	Window       string    `json:"window"`
	Arm          string    `json:"arm"`
	Replay       bool      `json:"replay"`
	From         time.Time `json:"from"`
	Until        time.Time `json:"until"`
	CapitalRub   string    `json:"capitalRub"`
	NetRub       string    `json:"netRub"`
	ReturnPct    string    `json:"returnPct"`
	DrawdownPct  float64   `json:"drawdownPct"`
	Trades       int       `json:"trades"`
	DataID       string    `json:"dataID"`
	ParametersID string    `json:"parametersID"`
	ResultID     string    `json:"resultID"`
	CodeID       string    `json:"codeID"`
}
type Decomposition struct {
	Window             string    `json:"window"`
	Arm                string    `json:"arm"`
	From               time.Time `json:"from"`
	Until              time.Time `json:"until"`
	CapitalRub         string    `json:"capitalRub"`
	Cycles             int       `json:"cycles"`
	NetRub             string    `json:"netRub"`
	OpenGrossRub       string    `json:"openGrossRub"`
	MinuteAdverseRub   string    `json:"minuteAdverseRub"`
	ModeledPenaltyRub  string    `json:"modeledPenaltyRub"`
	CommissionRub      string    `json:"commissionRub"`
	MeanHoldingMinutes *float64  `json:"meanHoldingMinutes"`
}
type Diagnosis struct {
	SourceCells  int             `json:"sourceCells"`
	ClosedCycles int             `json:"closedCycles"`
	Rows         []Decomposition `json:"rows"`
}
type command struct {
	Name      string   `json:"name"`
	Command   []string `json:"command"`
	Exit      *int     `json:"exit"`
	Expected  *int     `json:"expected"`
	SourceID  string   `json:"source_id"`
	LogSHA256 string   `json:"log_sha256"`
}

var commandName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
var decimalPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]{1,50})?$`)

func money(s string) (*big.Rat, error) {
	if !decimalPattern.MatchString(s) {
		return nil, fmt.Errorf("activity financial value invalid")
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("activity financial value invalid")
	}
	return v, nil
}
func checkedJSON(raw []byte, v any) error {
	if len(raw) == 0 || len(raw) > MaxObjectBytes || strictjson.Check(raw) != nil || json.Unmarshal(raw, v) != nil {
		return fmt.Errorf("activity producer JSON invalid")
	}
	return nil
}
func isFalse(v *bool) bool { return v != nil && !*v }
func parseCommands(raw []byte) ([]command, error) {
	var rows []command
	if e := checkedJSON(raw, &rows); e != nil || len(rows) == 0 || len(rows) > 32 {
		return nil, fmt.Errorf("activity command evidence absent or too large")
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if !commandName.MatchString(r.Name) || seen[r.Name] || r.Exit == nil || r.Expected == nil || *r.Exit < -1 || *r.Exit > 255 || *r.Expected < 0 || *r.Expected > 255 || !digest(r.SourceID) || !digest(r.LogSHA256) || len(r.Command) == 0 || len(r.Command) > 64 {
			return nil, fmt.Errorf("activity command evidence invalid")
		}
		seen[r.Name] = true
	}
	return rows, nil
}
func commandLog(s *snapshot, role string, c command) ([]byte, error) {
	key := role + ".log." + c.Name
	ref, ok := s.refs[key]
	raw := s.objects[key]
	if !ok || ref.SHA256 != c.LogSHA256 || Hash(raw) != c.LogSHA256 {
		return nil, fmt.Errorf("activity command log differs")
	}
	return raw, nil
}
func project(in Input, s *snapshot) (Facts, string, error) {
	for _, role := range []string{"result", "registration", "summary"} {
		if raw, ok := s.objects[role]; ok {
			if e := rejectAuthority(raw); e != nil {
				return Facts{}, "", e
			}
		}
	}

	switch in.Kind {
	case "ENGINEERING":
		return engineering(in, s)
	case "BACKTEST":
		return backtest(s)
	case "DIAGNOSTIC":
		var schema struct {
			Schema string `json:"schema"`
		}
		if checkedJSON(s.objects["result"], &schema) != nil {
			return Facts{}, "", fmt.Errorf("activity diagnosis schema invalid")
		}
		if schema.Schema == VolumeDiagnosticSchema {
			return volumeStudy(s)
		}
		if schema.Schema == "saved-entry-price-markout-v1" || schema.Schema == "saved-entry-stage-attribution-v1" || schema.Schema == "saved-signal-cohort-markout-v1" {
			return priceStudy(s)
		}
		return diagnosis(s)
	}
	return Facts{}, "", fmt.Errorf("activity kind unavailable")
}
func engineering(in Input, s *snapshot) (Facts, string, error) {
	f := Facts{Scope: "PROGRAM_CHECKS"}
	e := &Engineering{}
	f.Engineering = e
	code, ok := s.refs["code"]
	if !ok {
		return f, "", fmt.Errorf("activity code identity missing")
	}
	f.SourceID = code.SHA256
	var inventory map[string]string
	if checkedJSON(s.objects["code"], &inventory) != nil || len(inventory) == 0 || len(inventory) > 20000 {
		return f, "", fmt.Errorf("activity source manifest invalid")
	}
	for name, hash := range inventory {
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || !digest(hash) {
			return f, "", fmt.Errorf("activity source manifest invalid")
		}
		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, ".") {
				return f, "", fmt.Errorf("activity source manifest restricted")
			}
		}
	}
	rows, err := parseCommands(s.objects["result"])
	if err != nil {
		return f, "", err
	}
	e.Commands = len(rows)
	for _, c := range rows {
		if c.SourceID != code.SHA256 {
			return f, "", fmt.Errorf("activity command/code binding differs")
		}
		raw, err := commandLog(s, "result", c)
		if err != nil {
			return f, "", err
		}
		passed := *c.Exit == *c.Expected
		if !passed {
			e.FailedCommands++
		}
		if len(c.Command) >= 2 && c.Command[0] == "go" {
			if (c.Command[1] == "test" || c.Command[1] == "vet" || c.Command[1] == "build") && *c.Expected != 0 {
				return f, "", fmt.Errorf("program check expects failure instead of success")
			}
			switch c.Command[1] {
			case "vet":
				v := passed
				e.Vet = &v
			case "build":
				if c.Name == "go-build" {
					v := passed
					e.Build = &v
				}
			case "test":
				e.Packages = len(regexp.MustCompile(`(?m)^ok\s+\S+`).FindAll(raw, -1))
				for _, arg := range c.Command {
					if arg == "-race" {
						e.Race = true
					}
				}
			}
		}
	}
	if raw, ok := s.objects["targeted"]; ok {
		rows, err := parseCommands(raw)
		if err != nil {
			return f, "", err
		}
		for _, c := range rows {
			e.Commands++
			if *c.Exit != *c.Expected {
				e.FailedCommands++
			}
			if c.SourceID != code.SHA256 {
				return f, "", fmt.Errorf("activity targeted/code binding differs")
			}
			log, err := commandLog(s, "targeted", c)
			if err != nil {
				return f, "", err
			}
			if c.Name == "go-test" {
				passed := len(regexp.MustCompile(`(?m)^--- PASS:`).FindAll(log, -1))
				skipped := len(regexp.MustCompile(`(?m)^--- SKIP:`).FindAll(log, -1))
				e.SelectedTests = &passed
				e.SelectedSkipped = &skipped
			}
		}
	}
	count, hasBrowsers := 0, false
	for _, role := range []string{"browser0", "browser1", "browser2"} {
		if raw, ok := s.objects[role]; ok {
			var b struct {
				Status string            `json:"status"`
				Checks []string          `json:"checks"`
				Errors []json.RawMessage `json:"errors"`
			}
			if checkedJSON(raw, &b) != nil || !strings.HasPrefix(b.Status, "PASS") || b.Checks == nil || b.Errors == nil || len(b.Errors) > 0 || len(b.Checks) > 200 {
				return f, "", fmt.Errorf("activity browser evidence invalid")
			}
			count += len(b.Checks)
			hasBrowsers = true
		}
	}
	if hasBrowsers {
		e.BrowserChecks = &count
	}
	if raw, ok := s.objects["summary"]; ok {
		var sum struct {
			SourceID string `json:"source_id"`
			Packages int    `json:"full_packages"`
			Tests    int    `json:"targeted_pass_functions"`
			Browser  int    `json:"browser_cases"`
			NewRuns  *int   `json:"new_financial_runs"`
			OOS      *bool  `json:"validated_oos"`
			Live     *bool  `json:"live_approved"`
			Complete *bool  `json:"whole_platform_complete"`
		}
		if checkedJSON(raw, &sum) != nil || sum.SourceID != code.SHA256 || sum.NewRuns == nil || *sum.NewRuns != 0 || !isFalse(sum.OOS) || !isFalse(sum.Live) || !isFalse(sum.Complete) || sum.Packages != e.Packages || e.SelectedTests == nil || sum.Tests != *e.SelectedTests || e.BrowserChecks == nil || sum.Browser != *e.BrowserChecks {
			return f, "", fmt.Errorf("activity summary is not supported by command evidence")
		}
	}
	state := "RECORDED_PASS"
	if e.FailedCommands > 0 {
		state = "RECORDED_FAILURE"
	}
	return f, state, nil
}

func backtest(s *snapshot) (Facts, string, error) {
	f := Facts{Scope: "DEVELOPMENT_BACKTEST", Runs: []Run{}}
	var report struct {
		Schema      string `json:"schema"`
		Disposition string `json:"disposition"`
		SourceID    string `json:"source_id"`
		CodeID      string `json:"code_id"`
		Runs        []struct {
			ID           string      `json:"recorded_attempt_id"`
			Window       string      `json:"window"`
			Arm          string      `json:"arm"`
			Run          string      `json:"run"`
			From         time.Time   `json:"from_inclusive"`
			Until        time.Time   `json:"until_exclusive"`
			Capital      json.Number `json:"capital"`
			Net          string      `json:"net_rub"`
			Return       string      `json:"actual_return_pct"`
			Drawdown     *float64    `json:"minute_close_max_drawdown_pct"`
			Trades       *int        `json:"trades"`
			DataID       string      `json:"data_id"`
			ParametersID string      `json:"parameters_id"`
			ResultID     string      `json:"result_id"`
			CodeID       string      `json:"source_code_id"`
			OOS          *bool       `json:"validated_oos"`
		} `json:"runs"`
		Count *int  `json:"financial_portfolio_runs"`
		OOS   *bool `json:"validated_oos"`
		Live  *bool `json:"live_approved"`
	}
	var reg struct {
		Schema       string `json:"schema"`
		ID           string `json:"id"`
		SourceID     string `json:"source_id"`
		CodeID       string `json:"declared_go_code_id"`
		Primary      string `json:"primary_label"`
		Replay       string `json:"replay_label"`
		PrimaryCells *int   `json:"primary_cells"`
		ReplayCells  *int   `json:"replay_cells"`
		MaxRuns      *int   `json:"max_actual_portfolio_runs"`
		OOS          *bool  `json:"validated_oos"`
		Live         *bool  `json:"live_authorized"`
	}
	if checkedJSON(s.objects["result"], &report) != nil || checkedJSON(s.objects["registration"], &reg) != nil || report.Schema != "vw4-evaluation-v1" || reg.Schema != "vw4-preregistered-development-v1" || report.Disposition != "REJECTED_DIAGNOSTIC" || !digest(report.SourceID) || !digest(report.CodeID) || report.SourceID != reg.SourceID || report.CodeID != reg.CodeID || reg.ID == "" || reg.Primary == "" || reg.Replay == "" || reg.Primary == reg.Replay ||
		!isFalse(report.OOS) || !isFalse(report.Live) || !isFalse(reg.OOS) || !isFalse(reg.Live) || report.Count == nil || reg.MaxRuns == nil || reg.PrimaryCells == nil || reg.ReplayCells == nil || len(report.Runs) > 1000 || len(report.Runs) != *report.Count || *reg.PrimaryCells < 0 || *reg.ReplayCells < 0 || *reg.PrimaryCells+*reg.ReplayCells != *report.Count || *report.Count > *reg.MaxRuns {
		return f, "", fmt.Errorf("activity backtest scope or registration invalid")
	}
	f.Outcome = report.Disposition
	f.SourceID = report.SourceID
	f.CodeID = report.CodeID
	seen := map[string]bool{}
	primary, replays := 0, 0
	for _, r := range report.Runs {
		id, err := uuid.Parse(r.ID)
		capital, ce := money(r.Capital.String())
		net, ne := money(r.Net)
		ret, re := money(r.Return)
		if err != nil || id.String() != r.ID || seen[r.ID] || r.From.IsZero() || !r.Until.After(r.From) || r.Window == "" || len(r.Window) > 40 || r.Arm == "" || len(r.Arm) > 120 || ce != nil || ne != nil || re != nil || capital.Sign() <= 0 || r.Trades == nil || *r.Trades < 0 || *r.Trades > 10000000 || !isFalse(r.OOS) || !digest(r.DataID) || !digest(r.ParametersID) || !digest(r.ResultID) || r.CodeID != report.CodeID || r.Drawdown == nil || math.IsNaN(*r.Drawdown) || math.IsInf(*r.Drawdown, 0) || *r.Drawdown < 0 || *r.Drawdown > 100 {
			return f, "", fmt.Errorf("activity backtest row invalid")
		}
		expected := new(big.Rat).Quo(new(big.Rat).Mul(net, big.NewRat(100, 1)), capital)
		difference := new(big.Rat).Abs(new(big.Rat).Sub(expected, ret))
		if difference.Cmp(big.NewRat(1, 100000000)) > 0 {
			return f, "", fmt.Errorf("activity backtest return/capital differs")
		}
		seen[r.ID] = true
		replay := false
		if r.Run == reg.Primary {
			primary++
		} else if r.Run == reg.Replay {
			replays++
			replay = true
		} else {
			return f, "", fmt.Errorf("activity backtest run label unregistered")
		}
		f.Runs = append(f.Runs, Run{r.ID, r.Window, r.Arm, replay, r.From, r.Until, r.Capital.String(), r.Net, r.Return, *r.Drawdown, *r.Trades, r.DataID, r.ParametersID, r.ResultID, r.CodeID})
	}
	if primary != *reg.PrimaryCells || replays != *reg.ReplayCells {
		return f, "", fmt.Errorf("activity primary/replay count differs")
	}
	return f, "RECORDED_RESEARCH", nil
}

func diagnosis(s *snapshot) (Facts, string, error) {
	f := Facts{Scope: "SAVED_FILL_DIAGNOSTICS"}
	d := &Diagnosis{Rows: []Decomposition{}}
	f.Diagnosis = d
	var r struct {
		Schema      string `json:"schema"`
		Status      string `json:"status"`
		SourceID    string `json:"parent_source_id"`
		CodeID      string `json:"source_code_id"`
		Cells       *int   `json:"source_cells"`
		NewRuns     *int   `json:"new_financial_runs"`
		Search      *int   `json:"new_parameter_search"`
		Independent *int   `json:"new_independent_observations"`
		Executable  *bool  `json:"open_price_identity_is_executable_backtest"`
		OOS         *bool  `json:"validated_oos"`
		Live        *bool  `json:"live_approved"`
		Execution   *bool  `json:"execution_authorized"`
		Rows        []struct {
			Window     string    `json:"window"`
			Arm        string    `json:"arm"`
			From       time.Time `json:"from_inclusive"`
			Until      time.Time `json:"until_exclusive"`
			Capital    string    `json:"capital_rub"`
			Cycles     *int      `json:"cycles"`
			Net        string    `json:"net_rub"`
			Open       string    `json:"open_gross_rub"`
			Minute     string    `json:"minute_adverse_rub"`
			Penalty    string    `json:"modeled_penalty_rub"`
			Commission string    `json:"commission_rub"`
			Holding    *float64  `json:"mean_holding_minutes"`
		} `json:"summaries"`
	}
	if checkedJSON(s.objects["result"], &r) != nil || r.Schema != "saved-fill-exit-diagnosis-v1" || r.Status != "DESCRIPTIVE_DIAGNOSTICS" || !digest(r.CodeID) || !digest(r.SourceID) || r.Cells == nil || *r.Cells != len(r.Rows) || len(r.Rows) > 1000 || r.NewRuns == nil || *r.NewRuns != 0 || r.Search == nil || *r.Search != 0 || r.Independent == nil || *r.Independent != 0 || !isFalse(r.Executable) || !isFalse(r.OOS) || !isFalse(r.Live) || !isFalse(r.Execution) {
		return f, "", fmt.Errorf("activity diagnosis scope invalid")
	}
	f.SourceID = r.SourceID
	f.CodeID = r.CodeID
	d.SourceCells = len(r.Rows)
	seen := map[string]bool{}
	for _, row := range r.Rows {
		values := []string{row.Capital, row.Net, row.Open, row.Minute, row.Penalty, row.Commission}
		numbers := make([]*big.Rat, len(values))
		for i, v := range values {
			n, e := money(v)
			if e != nil {
				return f, "", e
			}
			numbers[i] = n
		}
		key := row.Window + "\x00" + row.Arm
		if row.Window == "" || len(row.Window) > 40 || row.Arm == "" || len(row.Arm) > 120 || seen[key] || row.From.IsZero() || !row.Until.After(row.From) || row.Cycles == nil || *row.Cycles < 0 || *row.Cycles > 10000000 || numbers[0].Sign() <= 0 || numbers[3].Sign() < 0 || numbers[4].Sign() < 0 || numbers[5].Sign() < 0 || row.Holding != nil && (math.IsNaN(*row.Holding) || math.IsInf(*row.Holding, 0) || *row.Holding < 0) || *row.Cycles > 0 && row.Holding == nil {
			return f, "", fmt.Errorf("activity diagnosis row invalid")
		}
		expected := new(big.Rat).Set(numbers[2])
		for _, n := range numbers[3:] {
			expected.Sub(expected, n)
		}
		if expected.Cmp(numbers[1]) != 0 {
			return f, "", fmt.Errorf("activity diagnosis identity differs")
		}
		seen[key] = true
		d.ClosedCycles += *row.Cycles
		d.Rows = append(d.Rows, Decomposition{row.Window, row.Arm, row.From, row.Until, row.Capital, *row.Cycles, row.Net, row.Open, row.Minute, row.Penalty, row.Commission, row.Holding})
	}
	return f, "RECORDED_DIAGNOSTIC", nil
}

// Imported observations cannot carry execution authority, even in otherwise
// unknown producer fields. These are observations rather than release records.
func rejectAuthority(raw []byte) error {
	var value any
	if checkedJSON(raw, &value) != nil {
		return fmt.Errorf("activity producer JSON invalid")
	}
	names := map[string]bool{"live_approved": true, "live_authorized": true, "execution_authorized": true, "validated_oos": true, "liveApproved": true, "liveAuthorized": true, "executionAuthorized": true, "validatedOOS": true, "training_eligible": true}
	var walk func(any) error
	walk = func(v any) error {
		switch node := v.(type) {
		case map[string]any:
			for key, item := range node {
				if names[key] {
					if b, ok := item.(bool); !ok || b {
						return fmt.Errorf("activity cannot import trading or validation authority")
					}
				}
				if e := walk(item); e != nil {
					return e
				}
			}
		case []any:
			for _, item := range node {
				if e := walk(item); e != nil {
					return e
				}
			}
		}
		return nil
	}
	return walk(value)
}
