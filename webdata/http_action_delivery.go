package webdata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

func actionHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (a *httpAction) intentKey() string {
	return (al.Request{Identity: a.identity, Path: a.opts.Post.Step + ".main"}).Key()
}

// The core guard keys an intent by step path. Reserve a second, path-independent
// key before *any* request. A crash before submission consumes the operation
// conservatively. A subsequent execution can only recheck the resource.
func (a *httpAction) bind(source []byte, input al.Inputs) error {
	a.identity = al.Identity{Host: "atomloom.http-action.v1", Subject: "host", Run: "replay", Operation: "replay"}
	if a.opts.Replay != nil {
		return nil
	}
	raw, err := json.Marshal([]any{"http-action/v1", actionHash(source), a.plan, a.opts.Gets, a.opts.Post.Step, a.opts.Post.URL, actionHash(a.body), input})
	if err != nil {
		return al.Reject(al.Invalid)
	}
	a.identity.Run = actionHash(raw)
	a.identity.Operation = actionHash([]byte(a.opts.Operation))
	key := "http-action/v1/" + a.identity.Operation
	return reserveOperation(a.opts.Store, key, a.identity.Run, a.intentKey(), &a.previous)
}

// Reserve across paths before the first read. A racing or recovering runner
// may observe state, but may never initiate a second submission.
func reserveOperation(store al.Store, key, scope, intent string, previous *bool) error {
	value, _ := json.Marshal(scope)
	check := func(s al.State) error {
		if s.Data == nil || s.Intents == nil {
			return al.Reject(al.Conflict)
		}
		if prior, ok := s.Data[key]; ok {
			if !bytes.Equal(prior, value) {
				return al.Reject(al.Conflict)
			}
			*previous = true
		} else if _, orphan := s.Intents[intent]; orphan {
			return al.Reject(al.Conflict)
		}
		return nil
	}
	if err := store.View(check); err != nil || *previous {
		return err
	}
	return store.Update(func(s *al.State) error {
		if err := check(*s); err != nil {
			return err
		}
		if !*previous {
			s.Data[key] = value
		}
		return nil
	})
}

// Confirm only a transport label so the guarded plan can perform its mandatory
// post-check. The receipt carries no claim about the remote state.
func (a *httpAction) receipt(label string) (al.Receipt, error) {
	a.delivery = label
	return al.Receipt{Value: label, Confirmed: true}, nil
}

func (a *httpAction) Lookup(_ context.Context, key string) (al.Receipt, error) {
	if key != a.intentKey() || a.opts.Store == nil {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	label := "unknown"
	err := a.opts.Store.View(func(s al.State) error {
		if row, ok := s.Intents[key]; ok && row.Status == "confirmed" {
			if json.Unmarshal(row.Result, &label) != nil || (label != "attempted" && label != "unknown" && label != "skipped") {
				return al.Reject(al.Conflict)
			}
		}
		return nil
	})
	if err != nil {
		return al.Receipt{}, err
	}
	return a.receipt(label)
}

func (a *httpAction) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	if key != a.intentKey() || !a.matches(in) || a.delivery != "" {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	if a.previous {
		return a.Lookup(ctx, key)
	}
	if !in["enabled"].(bool) {
		return a.receipt("skipped")
	}
	if a.opts.Replay != nil {
		return a.receipt("simulated")
	}
	// Guard has durably committed its intent before entering Apply. Do not
	// expose the response or its HTTP status to the verification predicate.
	req, err := http.NewRequestWithContext(oneHTTPConnection(ctx), http.MethodPost, a.opts.Post.URL, bytes.NewReader(a.body))
	if err != nil {
		return a.receipt("unknown")
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	if a.opts.Bearer != "" {
		req.Header.Set("Authorization", "Bearer "+a.opts.Bearer)
	}
	if err := authorizeHTTP(ctx, a.opts.Post.Step); err != nil {
		a.authorizationErr = err
		return al.Receipt{}, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return a.receipt("unknown")
	}
	resp.Body.Close()
	return a.receipt("attempted")
}
