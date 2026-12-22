package atomloom

import (
	"bytes"
	"context"
	"sync"
)

const (
	cacheMaxEntries = 256
	cacheMaxBytes   = 1 << 20 // retained key and result payload, across all entries
)

type cacheKey struct{ atom, input string }

// executionCache is never included in Checkpoint or shared across executions.
// Bytes are immutable and private: hits decode a fresh detached value.
type executionCache struct {
	mu      sync.Mutex
	entries map[cacheKey][]byte
	bytes   int
}

func cacheTarget(t target) bool {
	return t.plan == nil && t.b.atom != nil && t.b.spec.Effect == Pure && len(t.b.spec.Capabilities) == 0
}

func (m *executionCache) get(key cacheKey) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.entries[key]
	return b, ok
}

func (m *executionCache) put(ctx context.Context, key cacheKey, output []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(key.atom) + len(key.input) + len(output)
	if ctx.Err() != nil || len(m.entries) >= cacheMaxEntries || n > cacheMaxBytes-m.bytes {
		return
	}
	if _, exists := m.entries[key]; exists {
		return // independent concurrent misses may both execute; first success wins
	}
	if m.entries == nil {
		m.entries = make(map[cacheKey][]byte)
	}
	m.entries[key] = bytes.Clone(output)
	m.bytes += n
}

func (r *execution) callCached(ctx context.Context, t target, in Inputs) (any, error) {
	if !cacheTarget(t) {
		return nil, Reject(Denied)
	}
	if err := r.beginCall(ctx); err != nil {
		return nil, err
	}
	arg, input, err := encodeValue(in)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	atom := t.b.spec.Key()
	var key cacheKey
	canCache := len(atom)+len(input) < cacheMaxBytes
	if canCache {
		// JSON encodes the whole validated input in sorted object-key order.
		// Compare exact bytes, not a digest or reinterpreted numeric values.
		key = cacheKey{atom, string(input)}
		if output, ok := r.cache.get(key); ok {
			value, err := Decode(output)
			if err != nil {
				return nil, err
			}
			if err = r.finishCachedCall(ctx, len(output)); err != nil {
				return nil, err
			}
			if r.measured != nil {
				r.measured.cacheHits.Add(1)
			}
			return value, nil
		}
	}
	raw, err := r.invokePure(ctx, t.b.atom, arg.(Inputs))
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	value, output, err := encodeValue(raw)
	if err != nil {
		return nil, err
	}
	if !Matches(t.b.spec.Output, value) {
		return nil, Reject(Invalid)
	}
	if err = r.finishCachedCall(ctx, len(output)); err != nil {
		return nil, err
	}
	if canCache {
		r.cache.put(ctx, key, output)
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	return value, nil
}

func (r *execution) finishCachedCall(ctx context.Context, n int) error {
	if ctx.Err() != nil {
		return Reject(Canceled)
	}
	if err := r.spend(ctx, n); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return Reject(Canceled)
	}
	return nil
}
