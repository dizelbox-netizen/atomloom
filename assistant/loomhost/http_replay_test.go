package main

import (
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestOfflineGETCannotGrantNetworkAccess(t *testing.T) {
	s := newService()
	f := al.New("offline", al.Ports{"url": al.String})
	f.Outputs["raw"] = f.Add("get", "http.get@1.0.0", al.Args{"url": al.Ref("inputs.url")})
	target := "https://example.invalid/items/1"
	fields := al.Inputs{"input": al.Inputs{"url": target}, "url": target, "body": ""}
	q := al.Inputs{"protocol": 2, "request_id": "trial", "action": "http_replay", "document": f, "input": fields}
	for _, body := range []string{"", "test", "response"} {
		fields["body"] = body
		r := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
		if r["mode"] != "replay" || r["url"] != target || r["outputs"].(al.Inputs)["raw"] != body ||
			!planPin.MatchString(r["hash"].(string)) || len(r["steps"].([]any)) != 1 || r["steps"].([]any)[0] != "get" {
			t.Fatal(r)
		}
	}
	for _, key := range []string{"live", "bearer", "method", "transport"} {
		fields[key] = "unexpected"
		postJSON(t, s, "/v2", q, 422)
		delete(fields, key)
	}
	delete(fields, "body")
	postJSON(t, s, "/v2", q, 422)
	fields["body"] = nil
	postJSON(t, s, "/v2", q, 422)
	fields["body"] = "data"
	fields["url"] = target + "0"
	postJSON(t, s, "/v2", q, 422)
	fields["url"] = target
	q["run"] = "must-not-create-a-run"
	postJSON(t, s, "/v2", q, 422)
	delete(q, "run")
	q["protocol"] = 1
	postJSON(t, s, "/v1", q, 422)
	if _, ok := s.catalog.Lookup("http.get@1.0.0"); ok || len(s.runs) != 0 {
		t.Fatal("replay changed the live catalog or run list")
	}
}

func TestReplaySequenceRequiresExplicitBodiesAtEveryStep(t *testing.T) {
	s := newService()
	f := al.New("offline", al.Ports{"url": al.String})
	target := "https://example.invalid/42"
	var reads []any
	for _, id := range []string{"first", "second"} {
		f.Outputs[id] = f.Add(id, "http.get@1.0.0", al.Args{"url": al.Ref("inputs.url")})
		reads = append(reads, al.Inputs{"step": id, "url": target, "body": id})
	}
	fields := al.Inputs{"input": al.Inputs{"url": target}, "reads": reads}
	q := al.Inputs{"protocol": 2, "request_id": "trial", "action": "http_sequence_replay", "document": f, "input": fields}
	resp := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if resp["mode"] != "replay" || resp["outputs"].(al.Inputs)["second"] != "second" ||
		len(resp["gets"].([]any)) != 2 || len(resp["steps"].([]any)) != 2 {
		t.Fatal(resp)
	}
	for _, bad := range []any{nil, []any{}, reads[:1], []any{reads[1], reads[0]}, []any{reads[0], reads[0]}} {
		fields["reads"] = bad
		postJSON(t, s, "/v2", q, 422)
	}
	fields["reads"] = reads
	fields["live"] = true
	postJSON(t, s, "/v2", q, 422)
	delete(fields, "live")
	next := reads[1].(al.Inputs)
	delete(next, "body")
	postJSON(t, s, "/v2", q, 422)
	next["body"] = ""
	next["bearer"] = "unexpected"
	postJSON(t, s, "/v2", q, 422)
	delete(next, "bearer")
	postJSON(t, s, "/v2", q, 200)
	q["run"] = "denied"
	postJSON(t, s, "/v2", q, 422)
	delete(q, "run")
	q["protocol"] = 1
	postJSON(t, s, "/v1", q, 422)
	if _, ok := s.catalog.Lookup("http.get@1.0.0"); ok || len(s.runs) != 0 {
		t.Fatal("replay must not grant network access to a live skill")
	}
}

func TestActionReplayRequiresFixturesAndHasNoLiveSwitch(t *testing.T) {
	s := newService()
	q := al.Inputs{"protocol": 2, "request_id": "test-action", "action": "http_profiles"}
	profiles := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	write := profiles["post"].(al.Inputs)
	if write["name"] != "http.post_json_if" || write["effect"] != "external" || write["version"] != "1.0.0" {
		t.Fatal(write)
	}
	q["config"] = nil
	postJSON(t, s, "/v2", q, 422)
	delete(q, "config")
	target := "https://example.invalid/status"
	body := al.Inputs{"set": true}
	f := al.New("flag", al.Ports{"url": al.String})
	before := f.Add("before", "http.get@1.0.0", al.Args{"url": al.Ref("inputs.url")})
	missing := f.Add("missing", "logic.equal_string@1.0.0", al.Args{"a": before, "b": al.Value("off")})
	f.Add("update", "http.post_json_if@1.0.0", al.Args{"url": al.Ref("inputs.url"), "body": al.Value(body), "enabled": missing})
	after := f.Add("after", "http.get@1.0.0", al.Args{"url": al.Ref("inputs.url")}, "update")
	f.Outputs["verified"] = f.Add("check", "logic.equal_string@1.0.0", al.Args{"a": after, "b": al.Value("on")})
	first := al.Inputs{"step": "before", "url": target, "body": "off"}
	last := al.Inputs{"step": "after", "url": target, "body": "on"}
	post := al.Inputs{"step": "update", "url": target, "body": body}
	fields := al.Inputs{"input": al.Inputs{"url": target}, "reads": []any{first, last}, "post": post}
	q["action"], q["input"], q["document"] = "http_action_replay", fields, f
	for _, tc := range []struct {
		before, after, delivery string
		verified                bool
	}{{"off", "on", "simulated", true}, {"on", "on", "skipped", true}, {"off", "off", "simulated", false}} {
		first["body"], last["body"] = tc.before, tc.after
		r := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
		if r["delivery"] != tc.delivery || r["mode"] != "replay" || r["outputs"].(al.Inputs)["verified"] != tc.verified {
			t.Fatal(r)
		}
	}
	for _, obj := range []al.Inputs{q, fields, post, first, last} {
		for _, key := range []string{"bearer", "operation", "store", "live", "run", "config", "headers"} {
			obj[key] = "bad"
			postJSON(t, s, "/v2", q, 422)
			delete(obj, key)
		}
	}
	for _, bad := range []any{nil, []any{first}, []any{last, first}} {
		fields["reads"] = bad
		postJSON(t, s, "/v2", q, 422)
	}
	fields["reads"] = []any{first, last}
	for _, bad := range []any{nil, al.Inputs{"set": 1}, "body"} {
		post["body"] = bad
		postJSON(t, s, "/v2", q, 422)
	}
	post["body"] = body
	q["action"] = "http_sequence_replay"
	postJSON(t, s, "/v2", q, 422)
	delete(fields, "post")
	postJSON(t, s, "/v2", q, 422)
	q["action"] = "http_action_replay"
	postJSON(t, s, "/v2", q, 422)
	q["protocol"] = 1
	fields["post"] = post
	postJSON(t, s, "/v1", q, 422)
	if _, ok := s.catalog.Lookup("http.post_json_if@1.0.0"); ok || len(s.runs) != 0 {
		t.Fatal("replay leaked execution rights")
	}
}

func TestHTTPPlanInspectsButCannotGrantOrRun(t *testing.T) {
	s := newService()
	f := al.New("example", al.Ports{"url": al.String})
	f.Outputs["answer"] = f.Add("read", "http.get@1.0.0", al.Args{"url": al.Ref("inputs.url")})
	target := "https://example.invalid/a"
	get := al.Inputs{"step": "read", "url": target}
	input := al.Inputs{"url": target}
	fields := al.Inputs{"input": input, "gets": []any{get}}
	q := al.Inputs{"protocol": 2, "request_id": "check", "action": "http_plan", "document": f, "input": fields}
	r := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if r["inputs_checked"] != true || r["plan_sha256"] != r["plan"].(al.Inputs)["hash"] ||
		r["requests"].([]any)[0].(al.Inputs)["method"] != "GET" || r["outputs"].(al.Inputs)["answer"] != "string" {
		t.Fatal(r)
	}
	for _, obj := range []al.Inputs{q, fields, get} {
		for _, k := range []string{"body", "replay", "live", "bearer", "headers", "operation", "run", "config", "store"} {
			obj[k] = "bad"
			postJSON(t, s, "/v2", q, 422)
			delete(obj, k)
		}
	}
	input["url"] = false
	postJSON(t, s, "/v2", q, 422)
	input["url"] = target
	fields["post"] = nil
	postJSON(t, s, "/v2", q, 422)
	delete(fields, "post")
	q["protocol"] = 1
	postJSON(t, s, "/v1", q, 422)
	if _, ok := s.catalog.Lookup("http.get@1.0.0"); ok || len(s.runs) != 0 {
		t.Fatal("plan granted an action")
	}
}
