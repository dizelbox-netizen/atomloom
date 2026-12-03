package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func consumedSourceCatalogue(t *testing.T, a *adaptive) []byte {
	t.Helper()
	raw, ref, err := a.sourceEvidence()
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(runtimeAdaptiveSources{Schema: runtimeAdaptiveSourcesSchema,
		Epochs: []runtimeAdaptiveEpoch{{Epoch: ref.Epoch, Journal: string(raw)}}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func consumedSourceReads(t *testing.T, later bool) (*adaptive, runtimeChainInputs, []string, map[string]*runtimeCycle, map[string]entryPreflightPair) {
	t.Helper()
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5, BlockWR: .5, MinTrades: 2})
	a.account(admittedLearningTrade("read-first", -10, time.Now().Add(-time.Second)))
	e.SetAdaptive(a)
	_, blocking := e.adaptiveBlocksObserved([]Quote{{Ticker: "A", Price: 100}}, time.Now(), true)
	if later {
		a.account(admittedLearningTrade("read-second", -10, time.Now().Add(-time.Second)))
	}
	_, sized := e.adaptiveSizeObserved(11, true)
	sizing := sized.read
	if later && !a.unblock("A") {
		t.Fatal("native reset absent")
	}
	_, final, err := e.adaptiveEntryControlObserved(Action{Ticker: "A", IsBuy: true, Shares: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	cycles := map[string]*runtimeCycle{"cycle": {profile: decisionParameterAuditRecord{AdaptiveObservation: blocking},
		sizing: map[int]decisionAuditRecord{0: {AdaptiveSizing: sizing}}}}
	pairs := map[string]entryPreflightPair{"request": {Concluded: entryPreflightRecord{
		AdaptiveChecks: []adaptiveCapitalCheck{{Control: final}}}}}
	if later {
		a.account(admittedLearningTrade("read-later-win", 10, time.Now().Add(-time.Second)))
	}
	return a, runtimeChainInputs{AdaptiveSourceReplay: true, AdaptiveSources: consumedSourceCatalogue(t, a)}, []string{"cycle"}, cycles, pairs
}

func TestAdaptiveConsumedSourceDifferentOriginalPrefixesSurviveLaterTransitions(t *testing.T) {
	_, in, order, cycles, pairs := consumedSourceReads(t, true)
	result, gaps := runtimeChainResult{}, map[string]bool{}
	if err := verifyRuntimeAdaptiveSources(in, order, cycles, pairs, &result, gaps); err != nil {
		t.Fatal(err)
	}
	if len(result.AdaptiveSources) != 3 {
		t.Fatal("one of the original read stages was omitted", result)
	}
	for i, binding := range result.AdaptiveSources {
		if !binding.OriginalTransitionsReplayed || !binding.SnapshotMatched || binding.Source.Records != 4+2*i || binding.FullAdmissionProvenance {
			t.Fatal("later state replaced an original prefix", binding)
		}
	}
	var blocking adaptiveBlockingRead
	_ = json.Unmarshal([]byte(cycles["cycle"].profile.AdaptiveObservation), &blocking)
	if blocking.ObservedScale != 1 || cycles["cycle"].sizing[0].AdaptiveSizing.Scale != .5 || pairs["request"].Concluded.AdaptiveChecks[0].Control.Scale != .5 {
		t.Fatal("manual original scales differ")
	}
	if !gaps["adaptive_admission_and_hold_provenance"] || !gaps["adaptive_checkpoint_epoch_and_independent_hold_lineage"] || result.ExecutionAuthorized {
		t.Fatal("prefix matching removed independent provenance requirements")
	}
}

func TestAdaptiveConsumedSourceRejectsCoherentReadAndCatalogueMutations(t *testing.T) {
	_, original, order, cycles, pairs := consumedSourceReads(t, true)
	for _, kind := range []string{"state", "epoch", "bytes", "state-pin", "prefix-pin", "head", "record-count", "reference-clock", "stale-read-clock", "source-issue", "uncaptured-reference", "missing-epoch", "repeated-epoch", "unconsumed-epoch", "schema", "partial-boundary", "wrong-next-identity"} {
		t.Run(kind, func(t *testing.T) {
			in := original
			var r adaptiveBlockingRead
			_ = json.Unmarshal([]byte(cycles["cycle"].profile.AdaptiveObservation), &r)
			var catalogue runtimeAdaptiveSources
			_ = json.Unmarshal(in.AdaptiveSources, &catalogue)
			switch kind {
			case "state":
				r.State = strings.Replace(r.State, `"lossStreak":1`, `"lossStreak":0`, 1)
			case "epoch":
				r.Source.Epoch = strings.Repeat("f", 64)
			case "bytes":
				r.Source.Bytes--
			case "state-pin":
				r.Source.StateSHA256 = strings.Repeat("f", 64)
			case "prefix-pin":
				r.Source.PrefixSHA256 = strings.Repeat("f", 64)
			case "head":
				r.Source.HeadSHA256 = strings.Repeat("f", 64)
			case "record-count":
				r.Source.Records += 2
			case "reference-clock":
				r.Source.LastAt = r.CapturedAt.Add(time.Hour)
			case "stale-read-clock":
				r.CapturedAt = time.Now()
			case "source-issue":
				r.SourceIssue = "unavailable"
			case "uncaptured-reference":
				r.Mode = "UNAVAILABLE"
			case "missing-epoch":
				catalogue.Epochs = []runtimeAdaptiveEpoch{}
			case "repeated-epoch":
				catalogue.Epochs = append(catalogue.Epochs, catalogue.Epochs[0])
			case "unconsumed-epoch":
				other := NewAdaptive(adaptiveConfig{Scale: .5})
				journal, ref, err := other.sourceEvidence()
				if err != nil {
					t.Fatal(err)
				}
				catalogue.Epochs = append(catalogue.Epochs, runtimeAdaptiveEpoch{Epoch: ref.Epoch, Journal: string(journal)})
			case "schema":
				catalogue.Schema = "future-unqualified-policy"
			case "partial-boundary":
				catalogue.Epochs[0].Journal = catalogue.Epochs[0].Journal[:r.Source.Bytes] + "{\n"
			case "wrong-next-identity":
				rows := adaptiveSourceRows(t, []byte(catalogue.Epochs[0].Journal))
				rows[r.Source.Records].ObservedAt = rows[r.Source.Records].ObservedAt.Add(time.Second)
				var journal bytes.Buffer
				for _, row := range rows {
					raw, _ := json.Marshal(row)
					journal.Write(raw)
					journal.WriteByte('\n')
				}
				catalogue.Epochs[0].Journal = journal.String()
			}
			in.AdaptiveSources, _ = json.Marshal(catalogue)
			raw, _ := json.Marshal(r)
			copyCycle := *cycles["cycle"]
			copyCycle.profile.AdaptiveObservation = string(raw)
			changed := map[string]*runtimeCycle{"cycle": &copyCycle}
			result, gaps := runtimeChainResult{}, map[string]bool{}
			if err := verifyRuntimeAdaptiveSources(in, order, changed, pairs, &result, gaps); err == nil {
				t.Fatal("changed original source read accepted", kind)
			}
		})
	}
}

func TestAdaptiveConsumedSourceLegacyWithoutReferencesCannotGainCoverage(t *testing.T) {
	_, in, order, cycles, pairs := consumedSourceReads(t, false)
	var block adaptiveBlockingRead
	_ = json.Unmarshal([]byte(cycles["cycle"].profile.AdaptiveObservation), &block)
	block.Source = nil
	raw, _ := json.Marshal(block)
	cycles["cycle"].profile.AdaptiveObservation = string(raw)
	cycles["cycle"].sizing[0].AdaptiveSizing.Source = nil
	pair := pairs["request"]
	pair.Concluded.AdaptiveChecks[0].Control.Source = nil
	pairs["request"] = pair
	in.AdaptiveSources = []byte(`{"Schema":"original-adaptive-epochs-v1","Epochs":[]}`)
	result, gaps := runtimeChainResult{}, map[string]bool{}
	if err := verifyRuntimeAdaptiveSources(in, order, cycles, pairs, &result, gaps); err != nil {
		t.Fatal(err)
	}
	if len(result.AdaptiveSources) != 3 || !gaps["adaptive_original_reference_unverified"] {
		t.Fatal("legacy source coverage manufactured", result, gaps)
	}
	for _, b := range result.AdaptiveSources {
		if b.Source != nil || b.OriginalTransitionsReplayed || b.SnapshotMatched || b.Issue != "legacy_original_reference_unavailable" {
			t.Fatal(b)
		}
	}
}

func TestAdaptiveConsumedSourceCoherentlyRehashedWrongReasonFailsRuntimeJoin(t *testing.T) {
	_, in, order, cycles, _ := consumedSourceReads(t, false)
	var read adaptiveBlockingRead
	_ = json.Unmarshal([]byte(cycles["cycle"].profile.AdaptiveObservation), &read)
	var catalogue runtimeAdaptiveSources
	_ = json.Unmarshal(in.AdaptiveSources, &catalogue)
	rows := adaptiveSourceRows(t, []byte(catalogue.Epochs[0].Journal))
	if rows[3].Reason != "accepted" {
		t.Fatal("fixture must contain an actual accepted outcome")
	}
	rows[3].Reason = "duplicate"
	forged, ref := adaptiveSourceCoherent(rows, *read.Source)
	read.Source = &ref
	raw, _ := json.Marshal(read)
	cycles["cycle"].profile.AdaptiveObservation = string(raw)
	cycles["cycle"].sizing = map[int]decisionAuditRecord{}
	in.AdaptiveSources, _ = json.Marshal(runtimeAdaptiveSources{Schema: runtimeAdaptiveSourcesSchema,
		Epochs: []runtimeAdaptiveEpoch{{Epoch: ref.Epoch, Journal: string(forged)}}})
	result, gaps := runtimeChainResult{}, map[string]bool{}
	err := verifyRuntimeAdaptiveSources(in, order, cycles, nil, &result, gaps)
	if err == nil || !strings.Contains(err.Error(), "adaptive source result or reason differs") {
		t.Fatal("coherent source mutation did not reach semantic runtime rejection", err)
	}
}

func TestAdaptiveConsumedSourceCheckpointInputDoesNotProvePriorAuthenticity(t *testing.T) {
	prior := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	prior.account(admittedLearningTrade("checkpoint-loss", -10, time.Now().Add(-time.Second)))
	restored := NewAdaptive(prior.cfg)
	restored.restore(prior.stateJSON())
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetAdaptive(restored)
	_, raw := e.adaptiveBlocksObserved([]Quote{{Ticker: "A", Price: 100}}, time.Now(), true)
	cycles := map[string]*runtimeCycle{"cycle": {profile: decisionParameterAuditRecord{AdaptiveObservation: raw},
		sizing: map[int]decisionAuditRecord{}}}
	in := runtimeChainInputs{AdaptiveSources: consumedSourceCatalogue(t, restored), AdaptiveSourceReplay: true}
	result, gaps := runtimeChainResult{}, map[string]bool{}
	if err := verifyRuntimeAdaptiveSources(in, []string{"cycle"}, cycles, nil, &result, gaps); err != nil {
		t.Fatal(err)
	}
	if len(result.AdaptiveSources) != 1 || !result.AdaptiveSources[0].CheckpointInputsObserved ||
		!result.AdaptiveSources[0].SnapshotMatched || result.AdaptiveSources[0].FullAdmissionProvenance ||
		!gaps["adaptive_checkpoint_epoch_and_independent_hold_lineage"] {
		t.Fatal("current checkpoint consumption became prior source authenticity", result, gaps)
	}
}

func TestAdaptiveConsumedSourceUnloggedMutationLatchesIndependentHold(t *testing.T) {
	for _, kind := range []string{"configuration", "pending", "seen"} {
		t.Run(kind, func(t *testing.T) {
			e, a, _, _ := adaptiveOutboxEngine(t, false)
			a.mu.Lock()
			switch kind {
			case "configuration":
				a.cfg.MinTrades++
			case "pending":
				_ = a.beginSourceLocked("DAY", nil, time.Now(), "CONTROLLER")
			case "seen":
				for id, row := range a.seen {
					row.Reason = "unobserved"
					a.seen[id] = row
					break
				}
			}
			a.mu.Unlock()
			_, raw := e.adaptiveBlocksObserved([]Quote{{Ticker: "OTHER", Price: 100}}, time.Now(), true)
			var read adaptiveBlockingRead
			if json.Unmarshal([]byte(raw), &read) != nil || read.Source != nil || read.SourceIssue != "original_transition_reference_unavailable" || !a.status().NeedsRebuild {
				t.Fatal("unlogged source granted an original reference", raw)
			}
			if e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("disabled sizing bypassed independent entry hold")
			}
		})
	}
}

func TestAdaptiveConsumedSourceConcurrentNativeReadsRetainExactPrefixes(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	row := admittedLearningTrade("concurrent-source", -10, time.Now().Add(-time.Second))
	a.account(row)
	e.SetAdaptive(a)
	cycles := map[string]*runtimeCycle{}
	order := []string{}
	var done sync.WaitGroup
	done.Add(1)
	go func() {
		defer done.Done()
		for i := 0; i < 20; i++ {
			a.account(row)
		}
	}()
	for i := 0; i < 20; i++ {
		_, raw := e.adaptiveBlocksObserved([]Quote{{Ticker: "A", Price: 100}}, time.Now(), true)
		key := string(rune('A' + i))
		order = append(order, key)
		cycles[key] = &runtimeCycle{profile: decisionParameterAuditRecord{AdaptiveObservation: raw}, sizing: map[int]decisionAuditRecord{}}
	}
	done.Wait()
	in := runtimeChainInputs{AdaptiveSources: consumedSourceCatalogue(t, a), AdaptiveSourceReplay: true}
	result, gaps := runtimeChainResult{}, map[string]bool{}
	if err := verifyRuntimeAdaptiveSources(in, order, cycles, nil, &result, gaps); err != nil || len(result.AdaptiveSources) != 20 {
		t.Fatal("concurrent source replaced consumed prefix", err)
	}
	for _, b := range result.AdaptiveSources {
		if !b.SnapshotMatched || !b.OriginalTransitionsReplayed {
			t.Fatal(b)
		}
	}
}

func TestAdaptiveConsumedSourceNativeFullChainAndStrictCLI(t *testing.T) {
	in := runtimeOpeningFixture(t, false, "new-order", "original-source")
	in.AdaptiveReplay = true
	result, err := verifyRuntimeChain(in)
	if err != nil || result.Schema != "recorded-runtime-chain-v5-original-adaptive-sources" || !result.ClosingAccountMatched {
		t.Fatal("original source chain failed", err)
	}
	seen := map[string]bool{}
	for _, b := range result.AdaptiveSources {
		if !b.OriginalTransitionsReplayed || !b.SnapshotMatched || b.Source == nil || !b.Source.Durable || b.FullAdmissionProvenance {
			t.Fatal(b)
		}
		seen[b.Consumer] = true
	}
	for _, consumer := range []string{"adaptive_blocking", "adaptive_sizing", "adaptive_final_capital"} {
		if !seen[consumer] {
			t.Fatal("native source stage omitted", consumer)
		}
	}
	if result.ExecutionAuthorized || result.FullProfileReady || result.ValidatedOOS || result.LiveApproved {
		t.Fatal("original prefix replay granted trading authority")
	}
	exportRuntimeChain(t, in, result, "adaptive-original-sources")
	root := t.TempDir()
	args := []string{"--code-sha256", in.CodeID, "--adaptive-replay", "--adaptive-source-replay"}
	files := map[string][]byte{"audit": in.Events, "profiles": in.Profiles, "preflights": in.Preflights,
		"submissions": in.Submissions, "fills": in.Fills, "checkpoint": in.Checkpoint, "opening": in.Opening,
		"outcome-histories": in.OutcomeHistories, "adaptive-sources": in.AdaptiveSources}
	for _, name := range []string{"audit", "profiles", "preflights", "submissions", "fills", "checkpoint", "opening", "outcome-histories", "adaptive-sources"} {
		path := filepath.Join(root, name+".json")
		if err := os.WriteFile(path, files[name], 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--"+name, path, "--expected-"+name+"-sha256", adaptiveSourceHash(files[name]))
	}
	var out, stderr bytes.Buffer
	if err := runRuntimeChainCheck(args, &out, &stderr); err != nil {
		t.Fatal(err, stderr.String())
	}
	var actual runtimeChainResult
	if json.Unmarshal(out.Bytes(), &actual) != nil || !reflect.DeepEqual(actual, result) {
		t.Fatal("CLI report differs from native source chain")
	}
	for _, kind := range []string{"pin", "missing-source", "missing-optin", "trade", "live", "sandbox"} {
		changed := append([]string(nil), args...)
		for i, arg := range changed {
			if kind == "pin" && arg == "--expected-adaptive-sources-sha256" {
				changed[i+1] = strings.Repeat("f", 64)
			}
			if kind == "missing-source" && arg == "--adaptive-sources" {
				changed = append(changed[:i], changed[i+2:]...)
				break
			}
			if kind == "missing-optin" && arg == "--adaptive-source-replay" {
				changed = append(changed[:i], changed[i+1:]...)
				break
			}
		}
		if kind == "trade" || kind == "live" || kind == "sandbox" {
			changed = append(changed, "--"+kind)
		}
		out.Reset()
		stderr.Reset()
		if err := runRuntimeChainCheck(changed, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("unsafe or incomplete source CLI accepted", kind)
		}
	}
	noOptin := in
	noOptin.AdaptiveSourceReplay, noOptin.AdaptiveSources = false, nil
	legacy, err := verifyRuntimeChain(noOptin)
	if err != nil || legacy.Schema != "recorded-runtime-chain-v4-adaptive-replay" || legacy.AdaptiveSources != nil {
		t.Fatal("stronger source replay leaked into old opt-in", err)
	}
}

func TestAdaptiveConsumedSourceCatalogueAndOptinBudgets(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte(`{}`), []byte(`{"Schema":"original-adaptive-epochs-v1","Epochs":null}`),
		[]byte(`{"Schema":"original-adaptive-epochs-v1","Epochs":[],"extra":true}`),
		[]byte(`{"Schema":"original-adaptive-epochs-v1","Schema":"original-adaptive-epochs-v1","Epochs":[]}`)} {
		if _, err := parseRuntimeAdaptiveSources(raw); err == nil {
			t.Fatal("invalid source catalogue accepted", string(raw))
		}
	}
	catalogue := runtimeAdaptiveSources{Schema: runtimeAdaptiveSourcesSchema}
	for i := 0; i < 33; i++ {
		catalogue.Epochs = append(catalogue.Epochs, runtimeAdaptiveEpoch{
			Epoch: adaptiveSourceHash([]byte{byte(i)}), Journal: "{}\n"})
	}
	raw, _ := json.Marshal(catalogue)
	if _, err := parseRuntimeAdaptiveSources(raw); err == nil {
		t.Fatal("epoch budget bypassed")
	}
	for _, in := range []runtimeChainInputs{{AdaptiveSourceReplay: true}, {AdaptiveSources: []byte(`{}`)}} {
		if _, err := verifyRuntimeChain(in); err == nil {
			t.Fatal("source replay did not require exact opt-in and input")
		}
	}
}
