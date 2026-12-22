package process

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxJSONLFileBytes = 64 << 20

var jsonlLeaf = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type jsonlFileWriter struct {
	f         *os.File
	remaining int64
	over      bool
}

func (w *jsonlFileWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.remaining {
		w.over = true
		return 0, al.Reject(al.Limit)
	}
	n, e := w.f.Write(b)
	w.remaining -= int64(n)
	return n, e
}

// RunPureJSONLToFile publishes an entire clean stream to a new leaf in a
// caller-owned trusted root. It does not overwrite, close the root, guarantee
// power-loss durability, or preempt a caller's blocked input.
func RunPureJSONLToFile(ctx context.Context, p *al.Plan, expectPlan string, in io.Reader, root *os.Root, leaf string, maxRecords int, maxBytes int64) error {
	if ctx == nil || p == nil || in == nil || root == nil || !jsonlLeaf.MatchString(leaf) || maxRecords < 1 || maxBytes < 1 {
		return al.Reject(al.Invalid)
	}
	if maxRecords > MaxJSONLRecords || maxBytes > MaxJSONLFileBytes {
		return al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if expectPlan == "" || p.Hash() != expectPlan {
		return al.Reject(al.Conflict)
	}
	if e := p.RequirePure(); e != nil {
		return al.Reject(al.CodeOf(e))
	}
	if _, e := root.Lstat(leaf); e == nil {
		return al.Reject(al.Conflict)
	} else if !errors.Is(e, os.ErrNotExist) {
		return al.Reject(al.Unavailable)
	}
	temp := ".atomloom-jsonl-" + rand.Text()
	f, e := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer root.Remove(temp)
	defer f.Close()
	w := &jsonlFileWriter{f: f, remaining: maxBytes}
	if e = RunPureJSONL(ctx, p, expectPlan, in, w, maxRecords); e != nil {
		if w.over {
			return al.Reject(al.Limit)
		}
		return e
	}
	if e = f.Sync(); e != nil {
		return al.Reject(al.Unavailable)
	}
	if e = f.Close(); e != nil {
		return al.Reject(al.Unavailable)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if e = root.Link(temp, leaf); e != nil {
		if errors.Is(e, os.ErrExist) {
			return al.Reject(al.Conflict)
		}
		return al.Reject(al.Unavailable)
	}
	return nil
}
