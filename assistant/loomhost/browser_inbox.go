package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// A check for one resource must not be redeemable against another one.
// The persistent operation, in contrast, survives host restarts and retries.
func inboxRevision(revision string, resource int64) string {
	mac := hmac.New(sha256.New, []byte(revision))
	mac.Write([]byte(strconv.FormatInt(resource, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

func inboxOperation(operation, page string) string {
	key := sha256.Sum256([]byte(operation + "\x00" + page))
	return "inbox." + hex.EncodeToString(key[:])
}

var inboxPathSegment = regexp.MustCompile("^[A-Za-z0-9._~-]+$")
var inboxHost = regexp.MustCompile("^[A-Za-z0-9.\\[\\]:-]+$")
var inboxRuleID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

// The compiler also validates each rendered URL and requires one origin.
// Inspect the literal template first: no decoding or path normalization.
func inboxURL(template string, id int64) (string, bool) {
	if id <= 0 || len(template) > 2048 || strings.ContainsAny(template, "?#@%\\") ||
		strings.Count(template, "{id}") != 1 {
		return "", false
	}
	scheme, rest, _ := strings.Cut(template, "://")
	host, path, ok := strings.Cut(rest, "/")
	if !ok || !inboxHost.MatchString(host) {
		return "", false
	}
	for segment := range strings.SplitSeq(path, "/") {
		if segment != "{id}" && (segment == "." || segment == ".." || !inboxPathSegment.MatchString(segment)) {
			return "", false
		}
	}
	rendered := strings.Replace(template, "{id}", strconv.FormatInt(id, 10), 1)
	u, err := url.Parse(rendered)
	if err != nil || len(rendered) > 2048 || u.Host != host || u.User != nil || u.Hostname() == "" || strings.HasSuffix(host, ":") ||
		(scheme != "https" && !(scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "")) {
		return "", false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", false
		}
	}
	return rendered, true
}

type inboxMapping struct {
	page, number string
	templates    al.Inputs
}

func (m *inboxMapping) resolve(inbox, example al.Inputs, resource int64) (al.Inputs, error) {
	deny := al.Reject(al.Denied)
	rule, _ := inbox["rule_id"].(string)
	rev, _ := inbox["rule_rev"].(int64)
	hash, _ := inbox["rule_hash"].(string)
	id, _ := inbox["example_id"].(int64)
	mapping, _ := inbox["mapping"].(al.Inputs)
	m.page, _ = mapping["page"].(string)
	m.templates, _ = mapping["templates"].(al.Inputs)
	if len(inbox) != 5 || !inboxRuleID.MatchString(rule) || rev <= 0 || !planPin.MatchString(hash) || id <= 0 ||
		!connectorName.MatchString(m.page) || len(m.templates) == 0 || len(m.templates) > 9 || m.templates[m.page] == nil {
		return nil, deny
	}
	input := maps.Clone(example)
	if value, ok := mapping["number"]; ok {
		m.number, _ = value.(string)
		if len(mapping) != 3 || !connectorName.MatchString(m.number) || example[m.number] != id {
			return nil, deny
		}
		input[m.number] = resource
	} else if len(mapping) != 2 {
		return nil, deny
	}
	for field, value := range m.templates {
		template, _ := value.(string)
		sample, valid := inboxURL(template, id)
		actual, ok := inboxURL(template, resource)
		if !connectorName.MatchString(field) || !valid || !ok || example[field] != sample {
			return nil, deny
		}
		input[field] = actual
	}
	return input, nil
}

func inputRef(arg any) string {
	port, _ := arg.(al.Inputs)
	ref, _ := port["ref"].(string)
	name, ok := strings.CutPrefix(ref, "inputs.")
	if len(port) != 1 || !ok {
		return ""
	}
	return name
}

// Only an open/get URL port may consume a template directly. The page
// handle is propagated to the DOM actions by the public browser compiler.
func (m inboxMapping) matches(doc, input al.Inputs, enrolled, actual webdata.BrowserPlan) bool {
	if !reflect.DeepEqual(enrolled.Plan, actual.Plan) || enrolled.VerificationStep != actual.VerificationStep ||
		len(enrolled.Actions) != len(actual.Actions) || len(actual.Actions) < 2 {
		return false
	}
	ports := map[string]al.Inputs{}
	steps, _ := doc["steps"].([]any)
	for _, raw := range steps {
		step, _ := raw.(al.Inputs)
		id, _ := step["id"].(string)
		ports[id], _ = step["with"].(al.Inputs)
	}
	used := map[string]bool{}
	for i, action := range enrolled.Actions {
		args := ports[action.Step]
		key := inputRef(args["url"])
		if args == nil || (action.Op == "open" && key != m.page) {
			return false
		}
		for port, arg := range args {
			field := inputRef(arg)
			if field != "" && (field == m.number || m.templates[field] != nil && port != "url") {
				return false
			}
		}
		if action.Op == "open" || action.Op == "get" {
			if _, ok := m.templates[key]; ok {
				used[key] = true
				action.URL = input[key].(string)
			}
		} else {
			action.URL = input[m.page].(string)
		}
		if action != actual.Actions[i] {
			return false
		}
	}
	outputs, _ := doc["outputs"].(al.Inputs)
	for _, arg := range outputs {
		if m.number != "" && inputRef(arg) == m.number {
			return false
		}
	}
	return len(used) == len(m.templates)
}

func inboxBrowserPlan(document []byte, doc, example, inbox al.Inputs, resource int64, enrolled webdata.BrowserPlan) (webdata.BrowserPlan, al.Inputs, error) {
	var mapping inboxMapping
	input, err := mapping.resolve(inbox, example, resource)
	if err != nil {
		return webdata.BrowserPlan{}, nil, err
	}
	plan, err := webdata.PlanBrowser(publicBase(), document, input)
	if err != nil || !mapping.matches(doc, input, enrolled, plan) {
		return webdata.BrowserPlan{}, nil, al.Reject(al.Denied)
	}
	return plan, input, nil
}
