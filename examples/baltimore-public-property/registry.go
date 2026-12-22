package baltimorepublicproperty

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const baltimoreRead = "baltimore.open_bid@1.0.0"
const baltimorePrimary = "egis.baltimorecity.gov"
const baltimoreLegacy = "geodata.baltimorecity.gov"
const baltimoreLayerPath = "/egis/rest/services/Housing/dmxLandTransactions/MapServer/4/query"
const publicPropertyMax = 512 << 10
const baltimoreRowsMax = 1000

func baltimoreEndpoint(host string) string {
	if host != baltimorePrimary && host != baltimoreLegacy {
		return ""
	}
	q := url.Values{"where": {"1=1"}, "outFields": {"BlockLot,FullAddress,DispoOccupancyType,Neighborhood"},
		"returnGeometry": {"false"}, "orderByFields": {"BlockLot ASC"}, "resultRecordCount": {"1000"}, "f": {"json"}}
	return (&url.URL{Scheme: "https", Host: host, Path: baltimoreLayerPath, RawQuery: q.Encode()}).String()
}

func parseBaltimoreOpenBid(b []byte) (any, error) {
	if len(b) > publicPropertyMax {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.Valid(b) {
		return nil, al.Reject(al.Invalid)
	}
	// ArcGIS envelope metadata can contain decimals unrelated to the rows.
	// Project only fields we use; keep exact, duplicate-checked AtomLoom
	// decoding for the actual records and completeness flag.
	d := json.NewDecoder(bytes.NewReader(b))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, al.Reject(al.Invalid)
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		var raw json.RawMessage
		if _, duplicate := fields[name]; err != nil || !ok || duplicate || d.Decode(&raw) != nil {
			return nil, al.Reject(al.Invalid)
		}
		fields[name] = raw
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return nil, al.Reject(al.Invalid)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, al.Reject(al.Invalid)
	}
	if raw, has := fields["error"]; has && string(bytes.TrimSpace(raw)) != "null" {
		return nil, sourceFailure(al.Invalid, "api_rejected")
	}
	data := al.Inputs{}
	for _, name := range []string{"features", "exceededTransferLimit"} {
		if raw, has := fields[name]; has {
			value, err := al.Decode(raw)
			if err != nil {
				return nil, err
			}
			data[name] = value
		}
	}
	items, has := data["features"].([]any)
	if !has {
		return nil, al.Reject(al.Invalid)
	}
	// A full cap at the endpoint limit cannot prove the snapshot is complete.
	// Do not make removals against a truncated or uncertain response.
	if data["exceededTransferLimit"] == true || len(items) >= baltimoreRowsMax {
		return nil, al.Reject(al.Limit)
	}
	if flag, exists := data["exceededTransferLimit"]; exists && flag != false {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		v, _ := item.(al.Inputs)
		attr, ok := v["attributes"].(al.Inputs)
		id, idOK := attr["BlockLot"].(string)
		address, addressOK := attr["FullAddress"].(string)
		id, address = strings.TrimSpace(id), strings.TrimSpace(address)
		if !ok || !idOK || id == "" || len(id) > 50 || seen[id] || !addressOK || address == "" || len(address) > 150 {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		row := al.Inputs{"id": id, "address": address}
		for name, field := range map[string]string{"occupancy": "DispoOccupancyType", "neighborhood": "Neighborhood"} {
			value, exists := attr[field]
			if !exists {
				return nil, al.Reject(al.Invalid)
			}
			if value != nil {
				s, ok := value.(string)
				if !ok || len(s) > 100 {
					return nil, al.Reject(al.Invalid)
				}
				value = strings.TrimSpace(s)
			}
			row[name] = value
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b any) int {
		return strings.Compare(a.(al.Inputs)["id"].(string), b.(al.Inputs)["id"].(string))
	})
	return rows, nil
}

// Refresh fetches the fixed public source once and atomically updates the registry.
func Refresh(ctx context.Context, path string) (al.Inputs, error) {
	return RefreshObserved(ctx, path, nil)
}

// RefreshObserved reports completed, top-level formula steps before the registry
// commit. A callback is not evidence that the registry write succeeded.
func RefreshObserved(ctx context.Context, path string, onStep func(string, int, int)) (al.Inputs, error) {
	return refreshObserved(ctx, path, onStep, readBaltimoreOpenBid)
}

func refreshObserved(ctx context.Context, path string, onStep func(string, int, int), read func(context.Context, string) (any, error)) (al.Inputs, error) {
	if !filepath.IsAbs(path) {
		return nil, al.Reject(al.Invalid)
	}
	return publicPropertyRun(ctx, path, func(ctx context.Context, prior al.Inputs) (al.Inputs, error) {
		host := prior["source_host"].(string)
		var readError error
		p, err := buildBaltimorePlan(func(ctx context.Context, _ al.Inputs) (any, error) {
			var result any
			result, readError = read(ctx, host)
			return result, readError
		})
		if err != nil {
			return nil, err
		}
		out, err := executeBaltimorePublicProperty(ctx, host, prior["listings"].([]any), p, onStep)
		if err != nil && readError != nil {
			return nil, readError
		}
		return out, err
	})
}

// Diagnostic returns a bounded identifier, never the upstream body, URL,
// headers, filesystem location or raw error text.
func Diagnostic(err error) string {
	var problem *al.Error
	if errors.As(err, &problem) && problem != nil {
		switch problem.Stage {
		case "property_source":
			switch problem.Node {
			case "timeout", "connect_timeout", "connect", "http_status", "response_format", "response_read", "api_rejected", "invalid_records", "incomplete":
				return problem.Node
			}
		case "property_registry":
			switch problem.Node {
			case "registry_read", "registry_write":
				return problem.Node
			}
		}
		if problem.Stage == "run" && problem.Node == "changes" {
			return "compare"
		}
	}
	return ""
}

func sourceFailure(code al.Code, reason string) error {
	return &al.Error{Code: code, Stage: "property_source", Node: reason, Message: "public property lookup failed"}
}

func registryFailure(err error, reason string) error {
	return &al.Error{Code: al.CodeOf(err), Stage: "property_registry", Node: reason, Message: "local property registry operation failed"}
}

func readBaltimoreOpenBid(ctx context.Context, host string) (any, error) {
	client := &http.Client{Timeout: 24 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}, Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 20 * time.Second, DisableKeepAlives: true,
	}}
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baltimoreEndpoint(host), nil)
	if err != nil {
		return nil, sourceFailure(al.Invalid, "connect")
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.5")
	res, err := client.Do(req)
	if err != nil {
		var timeout interface{ Timeout() bool }
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
			if !connected.Load() {
				return nil, sourceFailure(al.Unavailable, "connect_timeout")
			}
			return nil, sourceFailure(al.Unavailable, "timeout")
		}
		return nil, sourceFailure(al.Unavailable, "connect")
	}
	defer res.Body.Close()
	return parseBaltimoreResponse(res)
}

func parseBaltimoreResponse(res *http.Response) (any, error) {
	if res.StatusCode != http.StatusOK {
		return nil, sourceFailure(al.Unavailable, "http_status")
	}
	// For this fixed public JSON endpoint, a plain-text JSON body is accepted
	// only after the same structural validation as application/json.
	media, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	charset := strings.ToLower(params["charset"])
	if err != nil || (media != "application/json" && media != "text/plain") || (charset != "" && charset != "utf-8") {
		return nil, sourceFailure(al.Invalid, "response_format")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, publicPropertyMax+1))
	if err != nil {
		return nil, sourceFailure(al.Unavailable, "response_read")
	}
	out, err := parseBaltimoreOpenBid(body)
	if err != nil {
		if reason := Diagnostic(err); reason != "" {
			return nil, err
		}
		if al.Is(err, al.Limit) {
			return nil, sourceFailure(al.Limit, "incomplete")
		}
		return nil, sourceFailure(al.Invalid, "invalid_records")
	}
	return out, nil
}

func buildBaltimorePlan(read func(context.Context, al.Inputs) (any, error)) (*al.Plan, error) {
	r := std.Registry()
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "baltimore.open_bid", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Records,
			Effect: al.Read, Capabilities: []string{"https.read"}},
		Apply: read,
	})
	if err != nil {
		return nil, err
	}
	f, err := textdsl.Parse([]byte(Formula()))
	if err != nil {
		return nil, err
	}
	return (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}).Compile(f)
}

// ReadSaved reads the last committed registry without compiling or executing
// the formula. found distinguishes a missing file from a valid empty snapshot.
func ReadSaved(path string) (state al.Inputs, found bool, err error) {
	if !filepath.IsAbs(path) {
		return nil, false, al.Reject(al.Invalid)
	}
	state, err = readPublicPropertyState(path)
	return state, state != nil, err
}

func readPublicPropertyState(path string) (al.Inputs, error) {
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil || !info.Mode().IsRegular() {
		return nil, al.Reject(al.Unavailable)
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	if current, e := f.Stat(); e != nil || !current.Mode().IsRegular() {
		return nil, al.Reject(al.Unavailable)
	}
	b, e := io.ReadAll(io.LimitReader(f, publicPropertyMax+1))
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	if len(b) > publicPropertyMax {
		return nil, al.Reject(al.Limit)
	}
	x, e := al.Decode(b)
	state, ok := x.(al.Inputs)
	history, hOK := state["history"].([]any)
	if e != nil || !ok || !validRegistryIdentity(state) ||
		!al.Matches(al.Records, state["listings"]) || !hOK || len(history) > 30 || !al.Matches(al.Records, history) {
		return nil, al.Reject(al.Invalid)
	}
	for _, raw := range history {
		entry := raw.(al.Inputs)
		if len(entry) != 2 || !al.Matches(al.Int, entry["observed_at"]) || !al.Matches(al.Records, entry["changes"]) {
			return nil, al.Reject(al.Invalid)
		}
	}
	return state, nil
}

func validRegistryIdentity(state al.Inputs) bool {
	schema, ok := state["schema"].(int64)
	if !ok {
		return false
	}
	if schema == 1 {
		_, has := state["source_host"]
		return len(state) == 3 && !has
	}
	host, ok := state["source_host"].(string)
	return schema == 2 && len(state) == 4 && ok && baltimoreEndpoint(host) != ""
}

func writePublicPropertyState(path string, rows any) error {
	b, e := json.Marshal(rows)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > publicPropertyMax {
		return al.Reject(al.Limit)
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".atomloom-property-")
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer os.Remove(f.Name())
	_, w := f.Write(b)
	s := f.Sync()
	c := f.Close()
	if w != nil || s != nil || c != nil || os.Rename(f.Name(), path) != nil {
		return al.Reject(al.Unavailable)
	}
	return nil
}

func publicPropertyRun(ctx context.Context, path string, run func(context.Context, al.Inputs) (al.Inputs, error)) (al.Inputs, error) {
	if e := os.Mkdir(path+".lock", 0700); e != nil {
		return nil, al.Reject(al.Conflict)
	}
	defer os.Remove(path + ".lock")
	past, e := readPublicPropertyState(path)
	if e != nil {
		return nil, registryFailure(e, "registry_read")
	}
	if past == nil {
		past = al.Inputs{"schema": int64(2), "source_host": baltimorePrimary, "listings": []any{}, "history": []any{}}
	} else if past["schema"] == int64(1) {
		// Existing registries remain on their original host. Do not compare
		// snapshots across hosts that may be updated at different times.
		past["source_host"] = baltimoreLegacy
	}
	out, e := run(ctx, past)
	if e != nil {
		return nil, e
	}
	if err := ctx.Err(); err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	changes, ok := out["changes"].([]any)
	if !ok || !al.Matches(al.Records, out["listings"]) || !al.Matches(al.Records, changes) {
		return nil, al.Reject(al.Invalid)
	}
	observed := time.Now().UTC().UnixMilli()
	history := past["history"].([]any)
	if len(changes) > 0 {
		history = append(history, al.Inputs{"observed_at": observed, "changes": changes})
		if len(history) > 30 {
			history = history[len(history)-30:]
		}
	}
	if e = writePublicPropertyState(path, al.Inputs{"schema": int64(2), "source_host": past["source_host"], "listings": out["listings"], "history": history}); e != nil {
		return nil, registryFailure(e, "registry_write")
	}
	out["observed_at"], out["retained_change_batches"] = observed, len(history)
	out["source"], out["source_host"] = "Baltimore City: Available Open Bid", past["source_host"]
	out["observation_scope"] = "municipal open-bid availability, not evidence of sale or a local Kirov feed"
	return out, nil
}

func executeBaltimorePublicProperty(ctx context.Context, host string, previous []any, p *al.Plan, onStep func(string, int, int)) (al.Inputs, error) {
	endpoint := baltimoreEndpoint(host)
	if endpoint == "" {
		return nil, al.Reject(al.Denied)
	}
	guard := &al.Guard{Identity: al.Identity{Subject: "local-operator", Host: "atomloom-public-property", Run: "manual", Operation: "read-open-data"},
		Describe: func(a al.Spec, _ al.Inputs) (al.Terms, error) {
			if a.Key() != baltimoreRead {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: endpoint}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == baltimoreRead && q.Resource == endpoint && q.Effect == al.Read {
				return al.Allow
			}
			return al.Deny
		}}
	return p.Execute(ctx, al.Inputs{"previous": previous}, al.Limits{Guard: guard, Timeout: 25 * time.Second, OnStep: onStep})
}
