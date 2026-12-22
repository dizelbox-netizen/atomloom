// Package metrapi reads the provider's documented listing API. It doesn't use
// the web UI, activate a subscription, contact sellers or refresh source sites.
package metrapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const apiHost = "api.metrapi.ru"
const responseMax = 1 << 20
const maxPages = 8
const pageSize = 50

type Point struct{ LatE6, LonE6 int64 }

var keyPattern = regexp.MustCompile(`^metrapi_[A-Za-z0-9_-]{8,160}$`)
var listingID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}:[A-Za-z0-9_-]{1,100}$`)

type House struct {
	Source      string          `json:"source"`
	SourceID    string          `json:"source_id"`
	GroupRaw    json.RawMessage `json:"group_id"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Address     string          `json:"address"`
	Deal        string          `json:"deal_type"`
	Kind        string          `json:"realty_type"`
	Price       *json.Number    `json:"price"`
	Lat         *json.Number    `json:"lat"`
	Lon         *json.Number    `json:"lon"`
	URL         string          `json:"url"`
	Photos      []string        `json:"photos"`
	DelistedAt  *string         `json:"delisted_at"`
}

func query(poly []Point, cursor string) (string, error) {
	if len(poly) < 3 || len(poly) > 50 || len(cursor) > 4096 {
		return "", al.Reject(al.Invalid)
	}
	parts := make([]string, len(poly))
	for i, p := range poly {
		if p.LatE6 < -90_000_000 || p.LatE6 > 90_000_000 || p.LonE6 < -180_000_000 || p.LonE6 > 180_000_000 {
			return "", al.Reject(al.Invalid)
		}
		parts[i] = strconv.FormatFloat(float64(p.LatE6)/1e6, 'f', 6, 64) + "," + strconv.FormatFloat(float64(p.LonE6)/1e6, 'f', 6, 64)
	}
	values := url.Values{
		"poly": {strings.Join(parts, ";")}, "deal_type": {"sale"}, "realty_type": {"house"},
		"region": {"Кировская область"}, "format": {"json"}, "limit": {strconv.Itoa(pageSize)},
		"fields": {"source,source_id,group_id,title,description,address,deal_type,realty_type,price,lat,lon,url,photos,delisted_at"},
	}
	if cursor != "" {
		values.Set("cursor", cursor)
	}
	return (&url.URL{Scheme: "https", Host: apiHost, Path: "/v1/items", RawQuery: values.Encode()}).String(), nil
}

// FetchHouses uses a caller-owned key only on the fixed HTTPS API. A failed,
// incomplete or repeated page returns no partial rows.
func FetchHouses(ctx context.Context, apiKey string, poly []Point) ([]House, error) {
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 6 * time.Second}).DialContext,
		TLSHandshakeTimeout: 6 * time.Second, ResponseHeaderTimeout: 10 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return fetch(ctx, apiKey, poly, client, func(ctx context.Context) error {
		timer := time.NewTimer(2100 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	})
}

func fetch(ctx context.Context, key string, poly []Point, client *http.Client, wait func(context.Context) error) ([]House, error) {
	if !keyPattern.MatchString(key) {
		return nil, al.Reject(al.Denied)
	}
	var cursor string
	cursors, ids := map[string]bool{}, map[string]bool{}
	out := []House{}
	for page := 0; page < maxPages; page++ {
		if page > 0 {
			if err := wait(ctx); err != nil {
				return nil, al.Reject(al.Canceled)
			}
		}
		endpoint, err := query(poly, cursor)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		req.Header.Set("X-Api-Key", key)
		req.Header.Set("Accept", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return nil, al.Reject(al.Unavailable)
		}
		rows, next, err := readPage(res)
		if err != nil {
			return nil, err
		}
		for _, item := range rows {
			id := item.Source + ":" + item.SourceID
			if !listingID.MatchString(id) || ids[id] || item.Deal != "sale" || item.Kind != "house" ||
				item.Lat == nil || item.Lon == nil {
				return nil, al.Reject(al.Invalid)
			}
			ids[id] = true
			out = append(out, item)
		}
		if next == "" {
			return out, nil
		}
		if cursors[next] {
			return nil, al.Reject(al.Conflict)
		}
		cursor, cursors[next] = next, true
	}
	return nil, al.Reject(al.Limit)
}

func readPage(res *http.Response) ([]House, string, error) {
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 401, 403:
		return nil, "", al.Reject(al.Denied)
	case 429:
		return nil, "", al.Reject(al.Temporary)
	default:
		return nil, "", al.Reject(al.Unavailable)
	}
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return nil, "", al.Reject(al.Invalid)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, responseMax+1))
	if err != nil {
		return nil, "", al.Reject(al.Unavailable)
	}
	if len(b) > responseMax {
		return nil, "", al.Reject(al.Limit)
	}
	var reply struct {
		Items []House         `json:"items"`
		Next  json.RawMessage `json:"next_cursor"`
	}
	if json.Unmarshal(b, &reply) != nil || reply.Items == nil || len(reply.Items) > pageSize || len(reply.Next) == 0 {
		return nil, "", al.Reject(al.Invalid)
	}
	var next string
	if !bytes.Equal(bytes.TrimSpace(reply.Next), []byte("null")) {
		if json.Unmarshal(reply.Next, &next) != nil || next == "" || len(next) > 4096 {
			return nil, "", al.Reject(al.Invalid)
		}
	}
	return reply.Items, next, nil
}
