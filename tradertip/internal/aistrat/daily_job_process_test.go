package aistrat

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyJobRecoveryProcessHelper(t *testing.T) {
	root, phase := os.Getenv("TRADERTIP_DAILY_JOB_FIXTURE"), os.Getenv("TRADERTIP_DAILY_JOB_PHASE")
	if root == "" {
		t.Skip("isolated daily-job child fixture required")
	}
	if !filepath.IsAbs(root) || !strings.HasPrefix(filepath.Base(root), "tradertip-daily-job-") {
		t.Fatal("isolated fixture required")
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	cfg.Model.ValDays = 1
	cfg.Model.Trees = 8
	cfg.Model.Depth = 2
	s := NewAIStrategy(cfg, nil)
	raw, _ := cfg.Dir("raw")
	for i := 1; i <= 3; i++ {
		writeWSDay(t, raw, forecastDate(time.Now()).AddDate(0, 0, -i), "SBER", vsDay(100+float64(i)))
	}
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	s.log = func(line string) {
		if phase == "start" && strings.Contains(line, "daily research start evidence committed") || phase == "terminal" && strings.Contains(line, "daily research terminal evidence committed") {
			os.Exit(73)
		}
	}
	if err := s.ResearchDayContext(context.Background(), forecastDate(time.Now()).AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	t.Fatal("crash barrier not reached")
}

func TestDailyJobRecoveryProcessCrashBoundaries(t *testing.T) {
	for _, phase := range []string{"start", "terminal"} {
		t.Run(phase, func(t *testing.T) {
			root, err := os.MkdirTemp(t.TempDir(), "tradertip-daily-job-")
			if err != nil {
				t.Fatal(err)
			}
			bin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "-test.run=^TestDailyJobRecoveryProcessHelper$", "-test.v")
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_DAILY_JOB_FIXTURE=" + root, "TRADERTIP_DAILY_JOB_PHASE=" + phase}
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 73 {
				t.Fatalf("crash barrier not reached: %v\n%s", err, out)
			}
			cfg := DefaultConfig()
			cfg.Storage.Path = root
			cfg.Model.ValDays = 1
			cfg.Model.Trees = 8
			cfg.Model.Depth = 2
			s, err := StartAIStrategyContext(context.Background(), cfg, nil)
			if phase == "start" && !errors.Is(err, ErrDailyResearchReview) || phase == "terminal" && err != nil {
				t.Fatal(err)
			}
			defer s.FlushRecordingContext(context.Background())
			day := forecastDate(time.Now()).AddDate(0, 0, -1)
			before, _ := readDailyJob(context.Background(), cfg, day, true)
			err = s.ResearchDayContext(context.Background(), day)
			after, readErr := readDailyJob(context.Background(), cfg, day, true)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if phase == "start" {
				if !errors.Is(err, ErrDailyResearchReview) || after.last.Kind != "review" {
					t.Fatal("crash bypassed unresolved job review", err)
				}
			} else if err != nil || after.head != before.head {
				t.Fatal("acknowledged crash replayed job", err)
			}
		})
	}
}
