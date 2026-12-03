package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"tradertip/internal/broker"
)

type identityFixture struct {
	closed, read bool
	mode         string
}

func (c *identityFixture) ReadSandboxIdentity(context.Context) (broker.SandboxIdentity, error) {
	c.read = true
	r := broker.SandboxIdentity{Schema: "sandbox-identity-v1", ReadOnly: true, Decision: "NO_TRADE", ChecksPassed: c.mode != "refusal"}
	if c.mode == "refusal" {
		return r, errors.New("private-secret")
	}
	return r, nil
}
func (c *identityFixture) Close() error {
	c.closed = true
	if c.mode == "close" {
		return errors.New("private-secret")
	}
	return nil
}

func TestIdentityCLIRejectsUnsafeOptionsBeforeCredentialOrConnection(t *testing.T) {
	for _, args := range [][]string{nil, {"--account= "}, {"--account=fixture", "--live"}, {"--account=fixture", "--endpoint=" + broker.EndpointProd},
		{"--account=fixture", "--token=private-secret"}, {"--account=fixture", "--tickers=SBER"}, {"--account=fixture", "extra"}} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), args, &out, &errOut,
			func(string) string { t.Fatal("credential access"); return "" },
			func(context.Context, broker.EvidenceConfig) (identityReader, error) {
				t.Fatal("network access")
				return nil, nil
			})
		if code != 2 || out.Len() != 0 || strings.Contains(errOut.String(), "private-secret") {
			t.Fatal("unsafe invocation", code)
		}
	}
}

func TestIdentityCLIUsesSandboxClosesAndRedactsFailures(t *testing.T) {
	for _, mode := range []string{"pass", "refusal", "close", "connect", "missing"} {
		t.Run(mode, func(t *testing.T) {
			c := &identityFixture{mode: mode}
			var out, errOut bytes.Buffer
			code := run(context.Background(), []string{"--account=fixture"}, &out, &errOut,
				func(key string) string {
					if key != "TINKOFF_TOKEN" {
						t.Fatal("unexpected environment access")
					}
					if mode == "missing" {
						return ""
					}
					return "private-secret"
				},
				func(ctx context.Context, cfg broker.EvidenceConfig) (identityReader, error) {
					if cfg.Endpoint != broker.EndpointSandbox || cfg.AccountID != "fixture" || cfg.Token != "private-secret" {
						t.Fatal("unsafe endpoint/config")
					}
					if _, ok := ctx.Deadline(); !ok {
						t.Fatal("unbounded read")
					}
					if mode == "connect" {
						return nil, errors.New("private-secret")
					}
					return c, nil
				})
			want := map[string]int{"pass": 0, "refusal": 3, "close": 3, "connect": 2, "missing": 2}[mode]
			if code != want || strings.Contains(out.String()+errOut.String(), "private-secret") {
				t.Fatal("unsafe result", code, want)
			}
			if mode != "connect" && mode != "missing" && (!c.closed || !c.read) {
				t.Fatal("connection leaked")
			}
		})
	}
}
