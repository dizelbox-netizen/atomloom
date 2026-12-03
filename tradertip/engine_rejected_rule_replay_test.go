package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRejectedDecisionReplaySkipsOnlyTheRecordedLongRule(t *testing.T) {
	for _, withSecondVeto := range []bool{false, true} {
		a := decisionTestArguments()
		a.Config.NoteReject = func(string, string, string) {}
		a.Config.AvoidSideways = true
		a.Config.RangeGuard = withSecondVeto
		a.Config.RangeMinScore = .9
		a.Quotes[0].Regime, a.Quotes[0].Score = "боковик", .7
		env := decisionTestCapture(t, a, decisionDependencies{}, nil)
		if len(env.Output.Candidates) != 1 || len(env.Output.Rejections) != 1 {
			t.Fatalf("wanted exactly one archived rejection: %+v", env.Output)
		}
		origin := rejectedBookOrigin{Ticker: "SBER", Tag: rejectedBookTag, DecisionAt: a.At,
			Score: a.Quotes[0].Score, BuyLimit: a.Quotes[0].BuyLimit,
			Reason: env.Output.Rejections[0].Reason, CodeID: env.CodeID, EnvelopeDigest: env.Digest}
		got := replayRejectedDecision(env, origin, rejectedProactiveEvidence{})
		if withSecondVeto {
			if got.Status != rejectedReplayBlocked || got.NextReason == "" || got.NextReason == origin.Reason {
				t.Fatalf("the remaining filter must decide: %+v", got)
			}
		} else if got.Status != rejectedReplayBuy || got.Shares != 20 || got.BuyLimit != origin.BuyLimit {
			t.Fatalf("expected the decision's limit and size: %+v", got)
		}
		origin.BuyLimit++
		if got := replayRejectedDecision(env, origin, rejectedProactiveEvidence{}); got.Status != rejectedReplayUnknown {
			t.Fatalf("changed sample must not be verified: %+v", got)
		}
	}
}

func TestRejectedDecisionReplaySupportsSampledLongFilters(t *testing.T) {
	tests := []struct {
		tag     string
		arrange func(*EngineConfig, *Quote)
	}{
		{"режим", func(c *EngineConfig, q *Quote) {
			c.RangeGuard, c.RangeMinScore, q.Regime = true, .9, "боковик"
		}},
		{"min-score", func(c *EngineConfig, q *Quote) { c.MinEntryScore = .9 }},
		{"конфликт", func(c *EngineConfig, q *Quote) {
			c.ContradictThr, q.StratsMap = .6, map[string]float64{"counter-signal": -.8}
		}},
		{"обороты", func(c *EngineConfig, q *Quote) { c.MinTurnover, q.TurnoverPM = 1000, 500 }},
		{"фильтр-тренд", func(c *EngineConfig, q *Quote) { c.TrendBars, q.TrendOK = 5, false }},
		{"RVOL", func(c *EngineConfig, q *Quote) { c.RVOLMin, q.RVOL = 1.5, .8 }},
	}
	for _, tc := range tests {
		t.Run(tc.tag, func(t *testing.T) {
			a := decisionTestArguments()
			a.Config.NoteReject = func(string, string, string) {}
			a.Quotes[0].Score = .7
			tc.arrange(&a.Config, &a.Quotes[0])
			env := decisionTestCapture(t, a, decisionDependencies{}, nil)
			if len(env.Output.Candidates) != 1 || env.Output.Candidates[0].Tag != tc.tag || len(env.Output.Rejections) != 1 {
				t.Fatalf("unexpected original rejection: candidates=%+v rejections=%+v", env.Output.Candidates, env.Output.Rejections)
			}
			origin := rejectedBookOrigin{Ticker: "SBER", Tag: tc.tag, DecisionAt: a.At,
				Score: a.Quotes[0].Score, BuyLimit: a.Quotes[0].BuyLimit,
				Reason: env.Output.Rejections[0].Reason, CodeID: env.CodeID, EnvelopeDigest: env.Digest}
			if got := replayRejectedDecision(env, origin, rejectedProactiveEvidence{}); got.Status != rejectedReplayBuy || got.Shares != 20 {
				t.Fatalf("expected an isolated alternate order: %+v", got)
			}
		})
	}
}

func TestRejectedDecisionReplayUsesTheCommittedProactiveState(t *testing.T) {
	for _, limited := range []bool{false, true} {
		name := "alternate purchase"
		if limited {
			name = "next filter blocks purchase"
		}
		t.Run(name, func(t *testing.T) {
			at := proactiveRuntimeAt()
			controller := proactiveRuntimeController(t, at)
			controller.SetBudget(.01, 10000)
			if limited {
				controller.OnRealized(-150)
			}
			snapshot, err := controller.TrySnapshotRuntime()
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(t.TempDir(), "audit")
			br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
			e := recoveryEngine(t, "", br, nil)
			e.cfg = EngineConfig{MaxShare: .2, MinEntryScore: .9, StepMins: 5, Proactive: controller,
				NoteReject: func(string, string, string) {}}
			if err := configureDecisionAudit(e, root, decisionTestCode, 2<<20); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = e.closeDecisionAudit() })
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			sampling := &candidateBookSampling{ctx: ctx, cancel: cancel}
			e.decisionAudit.books, err = newCandidateBookSampler(root, &researchBookFixture{}, map[string]bool{"SBER": true}, sampling)
			if err != nil {
				t.Fatal(err)
			}
			args := decisionTestArguments()
			args.At, args.Config = at, e.cfg
			args.Quotes[0].Score = .7
			actions, trace := e.decisionAudit.decide(args, func(string) int { return 1 }, productionDecisionDependencies(e.cfg), nil)
			trace.stage("after_rebalance", actions)
			trace.stage("execution_candidates", actions)
			trace.end()
			if len(actions) != 0 || trace.envelope == nil || len(trace.envelope.Output.Rejections) != 1 {
				t.Fatalf("original decision did not stop before proactive: %+v", actions)
			}
			evidence := trace.rejectedProactive
			data, err := os.ReadFile(filepath.Join(root, "parameter-profiles.jsonl"))
			var row decisionParameterAuditRecord
			if err != nil || json.Unmarshal(data, &row) != nil || row.ProactiveBeforeGzip != evidence.snapshot ||
				row.Digest != evidence.parameterDigest || !decisionValidHash(row.Digest) {
				t.Fatalf("missing committed proactive state: %v", err)
			}
			origin := rejectedBookOrigin{Ticker: "SBER", Tag: "min-score", DecisionAt: at, SampleAt: at,
				BarBegin: at.Add(-5 * time.Minute), EntryDeadline: at.Add(time.Minute), PhaseEnd: at.Add(time.Hour),
				Reason: trace.envelope.Output.Rejections[0].Reason, BuyLimit: args.Quotes[0].BuyLimit, Score: .7,
				Cycle: trace.id, CodeID: trace.envelope.CodeID, EnvelopeDigest: trace.envelope.Digest,
				CycleEndDigest: trace.endHash, VolumeReceiptID: decisionTestCode, Direction: "long"}
			if got := replayRejectedDecision(trace.envelope, origin, rejectedProactiveEvidence{}); got.Status != rejectedReplayUnknown {
				t.Fatalf("ordered transcript alone should not answer a new proactive call: %+v", got)
			}
			corrupted := evidence
			corrupted.snapshot = "invalid"
			if got := replayRejectedDecision(trace.envelope, origin, corrupted); got.Status != rejectedReplayUnknown {
				t.Fatalf("corrupted snapshot supplied evidence: %+v", got)
			}
			controller.OnRealized(-10000)
			entry := rejectedBookSample{Schema: rejectedBookSchemaFor(origin.Tag), Origin: origin, TargetAt: at,
				FinishedAt: at.Add(time.Second), Status: "read_failed"}
			replay := replayRejectedDecision(trace.envelope, origin, trace.rejectedProactive)
			e.decisionAudit.books.recordRejectedBookOutcome(&entry, nil, nil, replay)
			raw, err := os.ReadFile(filepath.Join(root, "rejected-books", "outcomes", rejectedBookID(origin)+".json"))
			var outcome rejectedBookOutcome
			if err != nil || json.Unmarshal(raw, &outcome) != nil || outcome.DecisionReplay == nil {
				t.Fatalf("missing stored replay: %v", err)
			}
			got := outcome.DecisionReplay
			if got.ProactiveState != snapshot.ID() || got.ParameterDigest != evidence.parameterDigest {
				t.Fatalf("outcome not bound to the stored state: %+v", got)
			}
			if limited {
				if got.Status != rejectedReplayBlocked || got.NextReason == "" || got.NextReason == origin.Reason {
					t.Fatalf("proactive budget did not block the alternate purchase: %+v", got)
				}
			} else if got.Status != rejectedReplayBuy || got.Shares <= 0 || got.BuyLimit != origin.BuyLimit {
				t.Fatalf("valid alternate purchase did not survive later live state: %+v", got)
			}
		})
	}
}
