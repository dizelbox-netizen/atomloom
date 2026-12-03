package broker

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	"google.golang.org/grpc"
	"tradertip/internal/datacenter"
)

// EvidenceClient deliberately has no order, account creation or funding API.
// It also never loads a portfolio, journal or instrument cache from disk.
type EvidenceClient struct {
	reader *Tinkoff
	close  func() error
	conn   grpc.ClientConnInterface
}

type EvidenceConfig struct {
	Token, Endpoint, AccountID string
	RPS                        float64
}

func validateEvidenceConfig(cfg EvidenceConfig) error {
	if strings.TrimSpace(cfg.AccountID) == "" || cfg.AccountID != strings.TrimSpace(cfg.AccountID) {
		return fmt.Errorf("evidence requires an explicit existing account")
	}
	if cfg.Token == "" || (cfg.Endpoint != "" && cfg.Endpoint != EndpointSandbox && cfg.Endpoint != EndpointProd) {
		return fmt.Errorf("evidence requires credentials and an official endpoint")
	}
	if math.IsNaN(cfg.RPS) || math.IsInf(cfg.RPS, 0) || cfg.RPS < 0 {
		return fmt.Errorf("invalid evidence read rate")
	}
	return nil
}

func NewEvidenceClient(ctx context.Context, cfg EvidenceConfig) (*EvidenceClient, error) {
	if err := validateEvidenceConfig(cfg); err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("evidence connection context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("evidence connection cancelled")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = EndpointSandbox
	}
	// SDK NewClient can create an account when AccountId is absent. Validation
	// above prevents that path. No convenience SDK service is constructed.
	client, err := investgo.NewClient(ctx, investgo.Config{
		Token: cfg.Token, EndPoint: cfg.Endpoint, AccountId: cfg.AccountID,
		AppName: "tradertip-evidence", DisableAllRetry: true, DisableResourceExhaustedRetry: true,
	}, sdkLogger{})
	if err != nil {
		return nil, fmt.Errorf("evidence connection unavailable")
	}
	r := &Tinkoff{accID: cfg.AccountID, sandbox: cfg.Endpoint == EndpointSandbox,
		evidenceReads: newEvidenceReads(client.Conn, cfg.Endpoint == EndpointSandbox)}
	if cfg.RPS > 0 {
		r.limiter = datacenter.NewRateLimiter(cfg.RPS)
	}
	return &EvidenceClient{reader: r, close: client.Conn.Close, conn: client.Conn}, nil
}

func (c *EvidenceClient) ReadAccountEvidence(ctx context.Context, from, to time.Time) (AccountEvidence, error) {
	return c.reader.ReadAccountEvidence(ctx, from, to)
}

func (c *EvidenceClient) Close() error { return c.close() }
