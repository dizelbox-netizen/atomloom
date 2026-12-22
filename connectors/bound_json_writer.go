package connectors

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const BoundJSONReplaceKey = "state.replace_bound_json@1.0.0"

// BoundJSONWriter is scoped by the host to one already authorized root,
// filename and expected document. Formula input cannot choose a path.
type BoundJSONWriter struct {
	files Files
	name  string
	body  []byte
}

func NewBoundJSONWriter(files Files, name string, document al.Inputs) (*BoundJSONWriter, error) {
	if files.Root == nil || !files.Overwrite || !nameOK(name) || document == nil {
		return nil, al.Reject(al.Denied)
	}
	body, e := json.Marshal(document)
	if e != nil || len(body) > al.MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode(body)
	if e != nil || !al.Matches(al.Object, v) {
		return nil, al.Reject(al.Invalid)
	}
	return &BoundJSONWriter{files: files, name: name, body: body}, nil
}

func (b *BoundJSONWriter) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	if ctx.Err() != nil {
		return al.Receipt{}, al.Reject(al.Canceled)
	}
	document, ok := in["document"].(al.Inputs)
	if key == "" || !ok || len(in) != 1 {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	raw, e := json.Marshal(document)
	if e != nil || !bytes.Equal(raw, b.body) {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	rec, e := b.Lookup(ctx, key)
	if e != nil {
		return al.Receipt{}, e
	}
	if rec.Confirmed {
		return rec, nil
	}
	if ctx.Err() != nil {
		return al.Receipt{}, al.Reject(al.Canceled)
	}
	if e = b.files.Write(b.name, b.body); e != nil {
		return al.Receipt{}, e
	}
	return b.Lookup(ctx, key)
}

func (b *BoundJSONWriter) Lookup(ctx context.Context, key string) (al.Receipt, error) {
	if key == "" {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	if ctx.Err() != nil {
		return al.Receipt{}, al.Reject(al.Canceled)
	}
	found, e := b.files.Read(b.name)
	if al.Is(e, al.Denied) {
		return al.Receipt{}, nil
	}
	if e != nil {
		return al.Receipt{}, e
	}
	if !bytes.Equal([]byte(found), b.body) {
		return al.Receipt{}, nil
	}
	root, e := b.files.Root.Open(".")
	if e != nil {
		return al.Receipt{}, al.Reject(al.Unavailable)
	}
	defer root.Close()
	if e = root.Sync(); e != nil {
		return al.Receipt{}, al.Reject(al.Unavailable)
	}
	return al.Receipt{Value: true, Confirmed: true}, nil
}

func RegisterBoundJSONReplace(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "state.replace_bound_json", Version: "1.0.0",
		Inputs: al.Ports{"document": al.Object}, Output: al.Bool, Effect: al.Write, Capabilities: []string{"local.state.replace"}},
		Apply: func(context.Context, al.Inputs) (any, error) { return nil, al.Reject(al.Denied) },
	})
}
