package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/model"
	"tradertip/internal/proactive"
	"tradertip/internal/strictjson"
	"tradertip/internal/tune"
)

type platformComponentInspection struct {
	Schema                string    `json:"schema"`
	Kind                  string    `json:"kind"`
	Status                string    `json:"status"`
	SourceSHA256          string    `json:"sourceSHA256"`
	Bytes                 int       `json:"bytes"`
	ObservedAt            time.Time `json:"observedAt"`
	ReadOnly              bool      `json:"readOnly"`
	NativeReaderMatched   bool      `json:"nativeReaderMatched"`
	Records               int       `json:"records"`
	ResolvedRoot          string    `json:"resolvedRoot,omitempty"`
	Review                []string  `json:"review"`
	TrainingEligible      bool      `json:"trainingEligible"`
	ExecutionAuthorized   bool      `json:"executionAuthorized"`
	BrokerReconciled      bool      `json:"brokerReconciled"`
	ValidatedOOS          bool      `json:"validatedOOS"`
	LiveApproved          bool      `json:"liveApproved"`
	WholePlatformMigrated bool      `json:"wholePlatformMigrated"`
}

func platformHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

var platformProfileFlagName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func platformJSON(raw []byte, out any) error {
	if strictjson.Check(raw) != nil {
		return fmt.Errorf("JSON_INVALID")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

// No runtime constructors, files repaired, model training or broker/provider
// callbacks. The captured observation is reused during independent verification.
func inspectPlatformComponent(kind, path, resolveBase string, at time.Time) (platformComponentInspection, error) {
	r := platformComponentInspection{Schema: "platform-component-inspection-v1", Kind: kind, Status: "REVIEW_REQUIRED", ObservedAt: at.UTC(), ReadOnly: true, Review: []string{"copy_is_not_reconciled_or_released"}}
	bad := func(code string) (platformComponentInspection, error) {
		r.Review = append(r.Review, code)
		return r, fmt.Errorf("platform component: REVIEW_REQUIRED")
	}
	if at.IsZero() {
		return bad("observation_time_required")
	}
	limit := int64(64 << 20)
	if kind == "risk-config" {
		limit = 1 << 20
	}
	raw, err := behavior.ReadStudyMember(path, limit)
	if err != nil {
		return bad("source_unavailable_unsafe_or_over_budget")
	}
	r.Bytes = len(raw)
	r.SourceSHA256 = platformHash(raw)
	switch kind {
	case "risk-config":
		profile, e := decodeStartupRiskConfiguration(raw, nil)
		if e != nil {
			return bad("risk_configuration_native_read_failed")
		}
		r.Records = len(profile.Flags)
		r.Review = append(r.Review, "risk_source_preserved_runtime_binding_not_attested")
	case "account-model":
		view, e := model.InspectCheckpoint(raw, at)
		if e != nil {
			return bad("account_model_native_read_failed")
		}
		r.Records = view.Records
		if view.NeedsRebuild {
			r.Review = append(r.Review, "existing_model_rebuild_required")
		}
	case "ai-config":
		cfg, evidence, e := aistrat.ReadConfigSource(path)
		if e != nil || evidence.SourceSHA256 == nil || *evidence.SourceSHA256 != r.SourceSHA256 {
			return bad("ai_config_invalid_or_changed")
		}
		root := cfg.BaseDir()
		if !filepath.IsAbs(root) {
			if !filepath.IsAbs(resolveBase) {
				return bad("explicit_resolution_base_required")
			}
			root = filepath.Join(resolveBase, root)
		}
		r.ResolvedRoot = filepath.Clean(root)
	case "behavior":
		_, evidence, e := behavior.DecodeSource(raw, at)
		if e != nil {
			return bad("behavior_native_read_failed")
		}
		r.Records = *evidence.Passports
	case "proactive":
		if _, e := proactive.DecodeSettings(raw, true); e != nil {
			return bad("proactive_native_read_failed")
		}
	case "policy":
		members := map[string][]byte{}
		for _, name := range []string{"tune-live.json", "trade_ledger.json", "tune-bases.json", "entry-hold.json"} {
			data, e := behavior.ReadStudyMember(filepath.Join(filepath.Dir(path), name), 64<<20)
			if e != nil && !os.IsNotExist(e) {
				return bad("policy_family_unavailable_or_unsafe")
			}
			members[name] = data
		}
		view, e := tune.InspectTransferState(members["tune-live.json"], members["trade_ledger.json"], members["tune-bases.json"], members["entry-hold.json"], at)
		if e != nil {
			return bad("policy_family_native_read_failed")
		}
		r.Records = view.LedgerRecords
		r.Review = append(r.Review, view.Review...)
	case "checkpoint":
		st, e := decodeEngineCheckpoint(raw)
		if e != nil || st == nil || st.SavedAt.After(at) {
			return bad("engine_checkpoint_native_read_failed")
		}
		r.Records = len(st.Ledger) + len(st.Pending)
	case "accuracy":
		store := aistrat.NewTickerAccuracyStore(path)
		if store.Load() != nil || store.IntegrityIssue() != "" {
			return bad("accuracy_native_read_failed")
		}
	case "forecast-buffer":
		var state forecastBufferJSON
		if platformJSON(raw, &state) != nil || state.SavedAt.After(at) || len(state.Tasks) > 8192 || len(state.LastFeed) > 8192 {
			return bad("forecast_buffer_native_fields_invalid")
		}
		for ticker, p := range state.Tasks {
			if ticker != p.Ticker || p.Ticker == "" || (p.Signal != "BUY" && p.Signal != "SELL") || p.EntryAt.IsZero() || p.Created.After(at) || p.AvailableAt.After(at) || math.IsNaN(p.Score) || math.IsInf(p.Score, 0) {
				return bad("forecast_buffer_task_invalid")
			}
			if p.Origin != "" {
				origin, e := aistrat.ParseForecastOrigin([]byte(p.Origin))
				if e != nil {
					return bad("forecast_origin_invalid")
				}
				task := &aiBufTask{Ticker: p.Ticker, Signal: p.Signal, Score: p.Score, EntryAt: p.EntryAt, ExitAt: p.ExitAt, Created: p.Created, AvailableAt: p.AvailableAt, ValidUntil: p.ValidUntil, Reason: p.Reason, Source: p.Source}
				if task.Source == "" {
					task.Source = "ai"
				}
				if checkForecastTaskOrigin(bufferTaskView(task), origin) != nil {
					return bad("forecast_origin_task_mismatch")
				}
			}
		}
		for _, stamp := range state.LastFeed {
			if stamp.After(at) {
				return bad("forecast_buffer_feed_in_future")
			}
		}
		r.Records = len(state.Tasks)
		r.Review = append(r.Review, "advisory_queue_requires_current_market_and_position_observations")
	case "ai2":
		var file ai2File
		if platformJSON(raw, &file) != nil || file.Tickers == nil || len(file.Tickers) > 8192 {
			return bad("ai2_native_fields_invalid")
		}
		stamp, e := time.Parse(time.RFC3339Nano, file.GeneratedAt)
		if e != nil || stamp.After(at) {
			return bad("ai2_publication_time_invalid")
		}
		r.Records = len(file.Tickers)
		r.Review = append(r.Review, "ai2_owner_policy_and_current_observations_not_supplied")
	case "profile":
		var profile profileSpec
		if platformJSON(raw, &profile) != nil || profile.Flags == nil {
			return bad("profile_fields_invalid")
		}
		var fields map[string]json.RawMessage
		var values map[string]*string
		if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields["flags"], &values) != nil {
			return bad("profile_fields_invalid")
		}
		for _, value := range fields {
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return bad("profile_fields_invalid")
			}
		}
		for name := range profile.Flags {
			if ownerOnlyProfileFlag(strings.ToLower(strings.TrimLeft(name, "-"))) {
				return bad("profile_contains_owner_only_flag")
			}
			if !platformProfileFlagName.MatchString(name) || values[name] == nil {
				return bad("profile_flag_name_or_value_invalid")
			}
		}
		r.Review = append(r.Review, "owner_startup_flag_validation_still_required")
	case "archive-json":
		if strictjson.Check(raw) != nil {
			return bad("preserved_archive_json_invalid")
		}
		r.Status = "BYTES_PRESERVED_SYNTAX_ONLY"
		r.Review = append(r.Review, "archive_semantics_not_attested")
		return r, nil
	default:
		return bad("unsupported_component_kind")
	}
	r.NativeReaderMatched = true
	r.Status = "NATIVE_READ_INSPECTED_NOT_RELEASED"
	return r, nil
}

func runPlatformComponentCheck(args []string, out, errOut io.Writer) error {
	f := flag.NewFlagSet("--platform-component-check", flag.ContinueOnError)
	f.SetOutput(errOut)
	kind := f.String("kind", "", "recognized native component")
	file := f.String("file", "", "explicit offline regular file")
	base := f.String("resolve-against", "", "original working directory, lexical resolution only")
	stamp := f.String("at", "", "explicit RFC3339 observation")
	if f.Parse(args) != nil || f.NArg() != 0 || *kind == "" || *file == "" || *stamp == "" {
		return fmt.Errorf("platform component: explicit kind, file and observation required")
	}
	at, err := time.Parse(time.RFC3339Nano, *stamp)
	if err != nil {
		return fmt.Errorf("platform component: invalid observation")
	}
	view, inspectErr := inspectPlatformComponent(*kind, *file, *base, at)
	if json.NewEncoder(out).Encode(view) != nil {
		return fmt.Errorf("platform component: output failed")
	}
	return inspectErr
}
