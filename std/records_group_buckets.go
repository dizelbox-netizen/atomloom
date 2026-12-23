package std

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	groupBucketRows   = 8192
	groupBucketGroups = 4096
	groupBucketOutput = 1 << 20
)

func registerGroupBuckets(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "records.assign_group_buckets", Version: "1.0.0",
		Inputs: al.Ports{"rows": al.Records, "field": al.String, "namespace": al.String, "bucket_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: assignGroupBuckets})
}
func validGroupBucketString(s string, limit int) error {
	if len(s) > limit {
		return al.Reject(al.Limit)
	}
	// The stock JSON decoder replaces malformed surrogate escapes. Refuse
	// ambiguous replacement characters in identity fields; no normalization.
	if s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return al.Reject(al.Invalid)
	}
	return nil
}
func groupBucket(namespace, key string, n int64) int64 {
	h := sha256.New()
	h.Write([]byte("atomloom/records/group-buckets/v1\x00"))
	var size [4]byte
	for _, s := range []string{namespace, key} {
		binary.BigEndian.PutUint32(size[:], uint32(len(s)))
		h.Write(size[:])
		h.Write([]byte(s))
	}
	var index int64
	for _, b := range h.Sum(nil) {
		index = (index*256 + int64(b)) % n
	}
	return index
}
func assignGroupBuckets(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	field, fo := in["field"].(string)
	ns, no := in["namespace"].(string)
	n, ni := in["bucket_count"].(int64)
	if !ok || !fo || !no || !ni || n < 2 || n > 128 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > groupBucketRows {
		return nil, al.Reject(al.Limit)
	}
	if e := validGroupBucketString(field, 128); e != nil {
		return nil, e
	}
	if e := validGroupBucketString(ns, 256); e != nil {
		return nil, e
	}
	count := map[string]int64{}
	keys := make([]string, 0, min(len(rows), groupBucketGroups))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		key, ok := row[field].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if e := validGroupBucketString(key, 128); e != nil {
			return nil, e
		}
		if _, found := count[key]; !found {
			if len(keys) == groupBucketGroups {
				return nil, al.Reject(al.Limit)
			}
			keys = append(keys, key)
		}
		count[key]++
	}
	slices.Sort(keys)
	out := make([]any, 0, len(keys))
	size := 2
	for _, key := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := al.Inputs{"group": key, "bucket": groupBucket(ns, key, n), "count": count[key]}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(out) > 0 {
			size++
		}
		size += len(wire)
		if size > groupBucketOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
