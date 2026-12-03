package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type dashboardQuoteFeed struct {
	url    string
	client *http.Client
}

func newDashboardQuoteFeed(origin string) (*dashboardQuoteFeed, error) {
	if origin == "" {
		return nil, nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, fmt.Errorf("для публичного обзора нужен локальный HTTP-адрес с портом")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("для публичного обзора нужен явный TCP-порт")
	}
	u.Path = "/api/quotes"
	return &dashboardQuoteFeed{url: u.String(), client: &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}, nil
}

func (f *dashboardQuoteFeed) load(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return nil, err
	}
	res, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || media != "application/json" {
		return nil, fmt.Errorf("quote feed unavailable")
	}
	const maxQuotes = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxQuotes+1))
	if err != nil {
		return nil, err
	}
	data := bytes.TrimSpace(raw)
	if len(data) == 0 || len(raw) > maxQuotes || data[0] != '[' || !json.Valid(data) {
		return nil, fmt.Errorf("invalid quote feed")
	}
	return raw, nil
}
