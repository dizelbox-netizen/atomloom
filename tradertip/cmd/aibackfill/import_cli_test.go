package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

type importCLITransport func(*http.Request) (*http.Response, error)

func (f importCLITransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type importCLIWriter struct{ phase string }

func (w importCLIWriter) Write(p []byte) (int, error) {
	n, err := os.Stdout.Write(p)
	text := string(p)
	if w.phase == "after_cli_ack" && strings.Contains(text, "import progress committed ticker=AFKS") || w.phase == "before_cli_ack" && strings.Contains(text, "historical import day committed") {
		os.Exit(73)
	}
	return n, err
}

func TestImportCLIProcessHelper(t *testing.T) {
	config := os.Getenv("TRADERTIP_IMPORT_CLI_CONFIG")
	if config == "" {
		t.Skip("explicit isolated CLI child")
	}
	trace := os.Getenv("TRADERTIP_IMPORT_CLI_TRACE")
	http.DefaultTransport = importCLITransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "iss.moex.com" {
			return nil, fmt.Errorf("unexpected synthetic host")
		}
		ticker := "SBER"
		if strings.Contains(r.URL.Path, "AFKS") {
			ticker = "AFKS"
		}
		f, err := os.OpenFile(trace, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		_, err = fmt.Fprintln(f, ticker, r.URL.Query().Get("start"))
		f.Close()
		if err != nil {
			return nil, err
		}
		var data [][]any
		start := time.Now().In(time.FixedZone("MSK", 10800)).AddDate(0, 0, -4)
		start = time.Date(start.Year(), start.Month(), start.Day(), 10, 0, 0, 0, start.Location())
		for d := 0; d < 3; d++ {
			for i := 0; i < 600; i++ {
				p := 100 + .02*float64(i) + math.Sin(float64(i))*.2
				at := start.AddDate(0, 0, d).Add(time.Duration(i) * time.Minute)
				data = append(data, []any{p, p + .05, p + .3, p - .3, 1000 + i, at.Format("2006-01-02 15:04:05")})
			}
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("start"))
		if offset > len(data) {
			offset = len(data)
		}
		end := offset + 500
		if end > len(data) {
			end = len(data)
		}
		raw, _ := json.Marshal(map[string]any{"candles": map[string]any{"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": data[offset:end]}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header), Request: r}, nil
	})
	log.SetOutput(importCLIWriter{os.Getenv("TRADERTIP_IMPORT_CLI_CRASH")})
	flag.CommandLine = flag.NewFlagSet("aibackfill", flag.ContinueOnError)
	os.Args = []string{os.Args[0], "--ai-config", config, "--list", "AFKS,SBER", "--interval", "1", "--days", "4"}
	if os.Getenv("TRADERTIP_IMPORT_CLI_RESUME") == "1" {
		os.Args = append(os.Args, "--resume")
	}
	if os.Getenv("TRADERTIP_IMPORT_CLI_RETRAIN") == "1" {
		os.Args = append(os.Args, "--retrain-only")
	}
	main()
}

func TestImportCLIActualDeathAndResume(t *testing.T) {
	for _, phase := range []string{"after_cli_ack", "before_cli_ack"} {
		t.Run(phase, func(t *testing.T) {
			cfg := aistrat.DefaultConfig()
			cfg.Storage.Path = filepath.Join(t.TempDir(), "synthetic-data")
			cfg.AnalysisIntervalMin = 1
			cfg.Model.Trees, cfg.Model.Depth = 4, 2
			cfg.Model.ValDays = 0
			cfg.CatchUpWork.MaxDays = 1
			config, trace := filepath.Join(t.TempDir(), "ai-config.json"), filepath.Join(t.TempDir(), "http-trace.txt")
			raw, _ := json.Marshal(cfg)
			if err := os.WriteFile(config, raw, 0600); err != nil {
				t.Fatal(err)
			}
			call := func(crash string, resume bool) ([]byte, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestImportCLIProcessHelper$", "-test.count=1")
				cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_IMPORT_CLI_CONFIG=" + config, "TRADERTIP_IMPORT_CLI_TRACE=" + trace, "TRADERTIP_IMPORT_CLI_CRASH=" + crash}
				if resume {
					cmd.Env = append(cmd.Env, "TRADERTIP_IMPORT_CLI_RESUME=1")
				}
				return cmd.CombinedOutput()
			}
			output, err := call(phase, false)
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("actual CLI did not die at boundary: %v %s", err, output)
			}
			if phase == "before_cli_ack" {
				output, err = call("", true)
				if err == nil || !strings.Contains(string(output), aistrat.ErrDailyResearchReview.Error()) || strings.Contains(string(output), "Готово: job=") {
					t.Fatalf("unreviewed death admitted: %v %s", err, output)
				}
				loaded, err := aistrat.Load(config)
				if err != nil {
					t.Fatal(err)
				}
				ai := aistrat.NewAIStrategy(loaded, nil)
				proposal, err := ai.InspectResearchReviewContext(context.Background())
				if err != nil || !proposal.EligibleForAbandonment {
					t.Fatal(proposal, err)
				}
				if _, err := ai.AbandonResearchReviewContext(context.Background(), proposal.ID, "synthetic CLI process death explicitly reviewed"); err != nil {
					t.Fatal(err)
				}
			}
			output, err = call("", true)
			if err != nil || !strings.Contains(string(output), "Готово: job=") || !strings.Contains(string(output), "импорт 2/2") {
				t.Fatalf("actual CLI resume incomplete: %v %s", err, output)
			}
			requests, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			// Three synthetic days *600 rows: four data pages and one verified
			// empty page per ticker. Resume must not repeat any saved-source page.
			wantRequests := "AFKS 0\nAFKS 500\nAFKS 1000\nAFKS 1500\nAFKS 1800\nSBER 0\nSBER 500\nSBER 1000\nSBER 1500\nSBER 1800\n"
			if string(requests) != wantRequests {
				t.Fatal("fixed source repeated or pagination completeness lost", string(requests))
			}
			// Explicit disk-only training must load an already saved model's
			// identity, rather than fail its own stale-model guard or use HTTP.
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestImportCLIProcessHelper$", "-test.count=1")
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_IMPORT_CLI_CONFIG=" + config, "TRADERTIP_IMPORT_CLI_TRACE=" + trace, "TRADERTIP_IMPORT_CLI_RETRAIN=1"}
			output, err = cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(output), "Готово (retrain-only)") {
				t.Fatalf("saved-model disk retraining failed: %v %s", err, output)
			}
			afterRequests, err := os.ReadFile(trace)
			if err != nil || string(afterRequests) != string(requests) {
				t.Fatal("disk-only command used network", err)
			}
		})
	}
}
