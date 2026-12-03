package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
)

// Publication depends only on a report store, never on a broker or strategy.
// The production store is the existing selected-directory durable writer.
type optimizerReportWriter interface{ Save(optState) error }
type optimizerDiskReports struct{ root string }

func (s optimizerDiskReports) Save(st optState) error { return optSaveReport(st, s.root) }

func optimizerContext(contexts []context.Context) context.Context {
	if len(contexts) == 0 {
		return context.Background()
	}
	return contexts[0]
}
func optimizerContextErr(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("optimizer context unavailable")
	}
	return ctx.Err()
}
func cloneOptimizerCfg(cfg optCfg) optCfg {
	cfg.Strategies = append([]string(nil), cfg.Strategies...)
	cfg.ATRStopKs = append([]float64(nil), cfg.ATRStopKs...)
	cfg.ATRTakeKs = append([]float64(nil), cfg.ATRTakeKs...)
	cfg.ATRTrailKs = append([]float64(nil), cfg.ATRTrailKs...)
	return cfg
}
func (d *dashboard) claimOptimizerJob(days, top int, cfg optCfg) (*optJob, context.Context, error) {
	if err := validateOptCfg(cfg); err != nil {
		return nil, nil, err
	}
	return d.claimOptimizer(optimizerRunStart{Days: days, Top: top, Configuration: cloneOptimizerCfg(cfg)})
}

func (d *dashboard) claimOptimizer(start optimizerRunStart) (*optJob, context.Context, error) {
	limits, err := sandboxOptimizerLimits(d.eng)
	if err != nil {
		return nil, nil, err
	}
	d.optMu.Lock()
	defer d.optMu.Unlock()
	if d.optJob != nil && d.optJob.busy() {
		return nil, nil, fmt.Errorf("оптимизатор уже запущен")
	}
	start.ID, start.SandboxLimits = uuid.NewString(), limits
	if d.optArchive != nil {
		start.Source = &d.optArchive.view
		if start.RetryOf == "" && start.Configuration.RandomSeed == "" {
			_, seed, err := optimizerRandom(start.Configuration)
			if err != nil {
				return nil, nil, err
			}
			start.Configuration.RandomSeed = seed
		}
	}
	run, err := beginOptimizerRun(d.tuneDataDir, start)
	if err != nil {
		return nil, nil, fmt.Errorf("optimizer start not recorded: %w", err)
	}
	start = run.start
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(start.Configuration.MaxMinutes)*time.Minute)
	job := &optJob{cancel: cancel, d: d, runStore: run, st: optState{RunID: start.ID, RetryOf: start.RetryOf, Running: true,
		Phase: "загрузка данных", Days: start.Days, Configuration: &start.Configuration, Source: start.Source, SandboxLimits: start.SandboxLimits}}
	d.optJob = job
	return job, ctx, nil
}
func (g *optJob) beginExecution(cfg optCfg) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active || g.finishing || g.finished {
		return false
	}
	owned := cloneOptimizerCfg(cfg)
	g.st.Configuration = &owned
	if g.st.RunID == "" {
		g.st.RunID = uuid.NewString()
	}
	g.active = true
	g.st.Running = true
	return true
}
func (g *optJob) busy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active || g.finishing || g.st.Running
}
func saveOptimizerTerminal(writer optimizerReportWriter, state optState) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("optimizer report writer panicked")
		}
	}()
	return writer.Save(state)
}

// The final decision and acceptance of cancellation share one lock. Once
// finishing begins cancellation is refused, and a new start stays refused until
// persistence returns. Each start owns a separate optJob, context and run ID.
func (g *optJob) publishTerminal(ctx context.Context, root string) error {
	g.mu.Lock()
	if g.finishing || g.finished {
		g.mu.Unlock()
		return fmt.Errorf("optimizer terminal publication already owned")
	}
	if g.st.RunID == "" {
		g.st.RunID = uuid.NewString()
	}
	terminal := g.st
	if g.control != nil {
		terminal.ResearchBudget = g.control.snapshot()
		terminal.Runs = terminal.ResearchBudget.Started
		if terminal.Error == "" {
			terminal.Error = terminal.ResearchBudget.Error
		}
	}
	terminal.Running = false
	if err := optimizerContextErr(ctx); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			terminal.Cancelled = true
		} else {
			terminal.Error = err.Error()
		}
	}
	switch {
	case terminal.Cancelled:
		terminal.Phase = "отменено"
		if terminal.Verdict != "" {
			terminal.Warn = append(append([]string(nil), terminal.Warn...), terminal.Verdict)
		}
		terminal.Verdict = "Исследование отменено. Сохранены промежуточные результаты; торговый допуск отсутствует."
	case terminal.Error != "":
		terminal.Phase = "ошибка"
	default:
		terminal.Phase = "готово"
	}
	g.finishing = true
	g.active = true
	g.st.Running = true
	g.st.Phase = "сохранение отчёта"
	writer := g.reports
	if writer == nil {
		if g.runStore != nil {
			writer = g.runStore
		} else {
			writer = optimizerDiskReports{root: root}
		}
	}
	g.mu.Unlock()
	err := saveOptimizerTerminal(writer, terminal)
	if g.runStore != nil {
		g.runStore.lock.Close()
	}
	if err != nil {
		message := "optimizer report persistence failed: " + err.Error()
		if terminal.Error != "" {
			message = terminal.Error + "; " + message
		}
		terminal.Error = message
		terminal.Phase = "ошибка"
	}
	g.mu.Lock()
	g.st = terminal
	g.finishing = false
	g.active = false
	g.finished = true
	cancel := g.cancel
	g.cancel = nil
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if terminal.Error != "" {
		log.Printf("[opt] задание %s: %s", terminal.RunID, terminal.Error)
	}
	return err
}
