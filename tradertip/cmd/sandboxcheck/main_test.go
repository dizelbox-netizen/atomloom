package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"

	"tradertip/internal/broker"
)

type fixtureReader struct {
	closed, read      bool
	readErr, closeErr error
	quotes, holdings  []broker.Ref
}

func (f *fixtureReader) ReadSandboxHealth(ctx context.Context, refs []broker.Ref) (broker.SandboxHealth, error) {
	f.read = true
	return broker.SandboxHealth{Schema: "sandbox-health-v1", Environment: "SANDBOX", Decision: "NO_TRADE", ReadOnly: true,
		ChecksPassed: f.readErr == nil, Failure: map[bool]string{true: "fixture_refusal"}[f.readErr != nil]}, f.readErr
}
func (f *fixtureReader) Close() error { f.closed = true; return f.closeErr }

func (f *fixtureReader) ReadSandboxHealthWithHoldings(ctx context.Context, refs, holdings []broker.Ref) (broker.SandboxHealth, error) {
	f.quotes, f.holdings = append([]broker.Ref{}, refs...), append([]broker.Ref{}, holdings...)
	return f.ReadSandboxHealth(ctx, refs)
}

func TestSandboxCheckExplicitAdditionalHoldings(t *testing.T) {
	for _, held := range []string{"AFKS", "SBER", "AFKS,AFKS", "A,B,C,D", "AFKS,"} {
		t.Run(held, func(t *testing.T) {
			f := &fixtureReader{}
			var out, errOut bytes.Buffer
			valid := held == "AFKS"
			code := run(context.Background(), []string{"--account=fixture", "--tickers=SBER,GAZP,LKOH", "--holdings=" + held}, &out, &errOut,
				func(string) string {
					if !valid {
						t.Fatal("credential access before validation")
					}
					return "fixture-secret"
				},
				func(context.Context, broker.EvidenceConfig) (healthReader, error) {
					if !valid {
						t.Fatal("connect before validation")
					}
					return f, nil
				})
			if valid {
				if code != 0 || len(f.quotes) != 3 || len(f.holdings) != 1 || f.holdings[0].Ticker != "AFKS" || !f.closed {
					t.Fatal("holdings were not passed separately", code, f)
				}
			} else if code != 2 || f.read {
				t.Fatal("unsafe holdings accepted", code)
			}
		})
	}
}

func TestSandboxCheckRejectsUnsafeArgsBeforeCredentialAccessOrConnect(t *testing.T) {
	for _, args := range [][]string{nil, {"--account", "fixture"}, {"--account", "fixture", "--tickers", "SBER,SBER"},
		{"--account", "fixture", "--tickers", "SBER", "--live"}, {"--endpoint", broker.EndpointProd}, {"--trade"}, {"--token=private-secret"},
		{"--account", "fixture", "--tickers", "SBER", "--rps=NaN"}, {"--account", "fixture", "--tickers", "SBER", "--rps=0"},
		{"--account", "fixture", "--tickers", "SBER", "--rps=+Inf"}, {"--account", "fixture", "--tickers", "SBER", "positional"}} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), args, &out, &errOut,
			func(string) string { t.Fatal("credentials requested for invalid invocation"); return "" },
			func(context.Context, broker.EvidenceConfig) (healthReader, error) {
				t.Fatal("connection attempted")
				return nil, nil
			})
		if code != 2 || out.Len() != 0 || strings.Contains(errOut.String(), "private-secret") {
			t.Fatal("unsafe invocation", args, code, errOut.String())
		}
	}
}

func TestSandboxCheckUsesOnlySandboxEnvironmentAndClosesOnAllOutcomes(t *testing.T) {
	for _, mode := range []string{"pass", "refusal", "close failure", "connection failure", "output failure", "missing credential"} {
		t.Run(mode, func(t *testing.T) {
			f := &fixtureReader{}
			if mode == "refusal" {
				f.readErr = errors.New("private-secret")
			}
			if mode == "close failure" {
				f.closeErr = errors.New("private-secret")
			}
			var out, errOut bytes.Buffer
			var writer io.Writer = &out
			if mode == "output failure" {
				writer = failingWriter{}
			}
			code := run(context.Background(), []string{"--account", "fixture", "--tickers", "SBER,GAZP"}, writer, &errOut,
				func(key string) string {
					if key != "TINKOFF_TOKEN" {
						t.Fatal("unexpected env read")
					}
					if mode == "missing credential" {
						return ""
					}
					return "private-secret"
				},
				func(ctx context.Context, cfg broker.EvidenceConfig) (healthReader, error) {
					if mode == "missing credential" {
						t.Fatal("connected without credentials")
					}
					if cfg.Endpoint != broker.EndpointSandbox || cfg.AccountID != "fixture" || cfg.RPS != 10 || cfg.Token != "private-secret" {
						t.Fatal("unsafe config")
					}
					if _, ok := ctx.Deadline(); !ok {
						t.Fatal("missing deadline")
					}
					if mode == "connection failure" {
						return nil, errors.New("private-secret")
					}
					return f, nil
				})
			want := map[string]int{"pass": 0, "refusal": 3, "close failure": 3, "connection failure": 2, "output failure": 2, "missing credential": 2}[mode]
			if code != want || strings.Contains(out.String()+errOut.String(), "private-secret") {
				t.Fatal(code, want, out.String(), errOut.String())
			}
			if mode != "connection failure" && mode != "missing credential" && (!f.closed || !f.read) {
				t.Fatal("reader leaked")
			}
			if out.Len() != 0 {
				var r struct {
					Health broker.SandboxHealth `json:"health"`
				}
				if json.Unmarshal(out.Bytes(), &r) != nil || r.Health.ExecutionAuthorized || r.Health.LiveApproved || r.Health.Decision != "NO_TRADE" {
					t.Fatal("bad report")
				}
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("fixture output unavailable") }

// The diagnostic read-rate starts with the existing application's flag value,
// never with synthetic fixture limits or a newly invented trading threshold.
func TestSandboxCheckReadRateMatchesExistingApplicationDefault(t *testing.T) {
	raw, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) < 2 {
			return true
		}
		s, ok := c.Args[0].(*ast.BasicLit)
		if !ok || s.Kind != token.STRING {
			return true
		}
		name, _ := strconv.Unquote(s.Value)
		if name != "rps" {
			return true
		}
		lit, ok := c.Args[1].(*ast.BasicLit)
		if !ok || lit.Value != "10" {
			t.Fatal("application read-rate default changed; update diagnostic default")
		}
		found = true
		return true
	})
	if !found {
		t.Fatal("application rps default not found")
	}
}
