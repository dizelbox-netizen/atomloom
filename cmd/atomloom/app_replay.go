package main

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	appReplayMaxCases   = 32
	appReplaySuiteBytes = 512 << 10
)

type appReplayCase struct {
	method, target string
	input          []byte
	status         int
	format         string
	expected       any
}

func parseAppReplaySuite(src any) ([]appReplayCase, error) {
	doc, ok := src.(al.Inputs)
	if !ok || len(doc) != 2 || doc["schema"] != int64(1) {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := doc["cases"].([]any)
	if !ok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > appReplayMaxCases {
		return nil, al.Reject(al.Limit)
	}
	cases := make([]appReplayCase, 0, len(raw))
	for _, value := range raw {
		m, ok := value.(al.Inputs)
		if !ok || len(m) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		method, methodOK := m["method"].(string)
		target, targetOK := m["target"].(string)
		status, statusOK := m["status"].(int64)
		format, formatOK := m["format"].(string)
		input, inputOK := m["input"]
		expected, expectedOK := m["expected"]
		if !methodOK || !targetOK || !statusOK || !formatOK || !inputOK || !expectedOK || status < 200 || status > 599 ||
			(method != http.MethodGet && method != http.MethodPost) {
			return nil, al.Reject(al.Invalid)
		}
		if len(target) > 8192 {
			return nil, al.Reject(al.Limit)
		}
		u, e := url.ParseRequestURI(target)
		if e != nil || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") ||
			u.IsAbs() || u.Host != "" || u.Fragment != "" || strings.ContainsAny(target, "#\\\r\n\t") {
			return nil, al.Reject(al.Invalid)
		}
		var body []byte
		if method == http.MethodPost {
			if _, ok := input.(al.Inputs); !ok || u.RawQuery != "" {
				return nil, al.Reject(al.Invalid)
			}
			body, e = json.Marshal(input)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
		} else if input != nil {
			return nil, al.Reject(al.Invalid)
		}
		switch format {
		case "json":
		case "text", "html":
			if _, ok := expected.(string); !ok {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		cases = append(cases, appReplayCase{method, target, body, int(status), format, expected})
	}
	return cases, nil
}

func appReplayMatches(w *httptest.ResponseRecorder, tc appReplayCase) bool {
	if w.Code != tc.status {
		return false
	}
	contentType, _, e := mime.ParseMediaType(w.Header().Get("Content-Type"))
	if e != nil {
		return false
	}
	switch tc.format {
	case "json":
		if contentType != "application/json" {
			return false
		}
		value, e := al.Decode(w.Body.Bytes())
		return e == nil && reflect.DeepEqual(value, tc.expected)
	case "text":
		return contentType == "text/plain" && w.Body.String() == tc.expected
	case "html":
		return contentType == "text/html" && w.Body.String() == tc.expected
	default:
		return false
	}
}

func appReplayCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) < 3 {
		return nil, al.Reject(al.Invalid)
	}
	flags := args[3:]
	var lockPath string
	if len(flags) >= 1 && flags[0] == "--lock" {
		if len(flags) < 2 || !formulaOptionPath(flags[1]) || strings.IndexByte(flags[1], 0) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		lockPath, flags = flags[1], flags[2:]
	}
	opts, e := parseAppCLIOptions("check-app", flags)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if len(opts.legacy) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	v, e := draftJSON(args[2], appReplaySuiteBytes)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	cases, e := parseAppReplaySuite(v)
	if e != nil {
		return nil, e
	}
	var old appLock
	if lockPath != "" {
		data, err := readHubFile(lockPath, appLockMaxBytes)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		old, e = decodeAppLock(data)
		if e != nil {
			return nil, al.Reject(al.CodeOf(e))
		}
	}
	manifest, e := readHubFile(args[1], appPinnedFileBytes)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	app, e := loadAppCLIFromBytes(ctx, s, manifest, opts)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if lockPath != "" {
		actual, err := appLockFromReport(manifest, opts, app.Report())
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if diffAppLocks(old, actual).Status != "unchanged" {
			return nil, al.Reject(al.Conflict)
		}
	}
	mismatches := []int{}
	for i, tc := range cases {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		req, e := http.NewRequestWithContext(ctx, tc.method, "http://replay.invalid"+tc.target, bytes.NewReader(tc.input))
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if tc.method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if !appReplayMatches(w, tc) {
			mismatches = append(mismatches, i+1)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"passed": len(mismatches) == 0, "cases": len(cases), "mismatches": mismatches}, nil
}
