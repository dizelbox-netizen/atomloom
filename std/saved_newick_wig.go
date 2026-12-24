package std

import (
	"context"
	"math"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedFormatsWave49(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_newick_labeled_tree", al.Ports{"text": al.String}, al.Records, savedWave49NewickRead},
		{"file.encode_newick_labeled_tree", al.Ports{"nodes": al.Records}, al.String, savedWave49NewickWrite},
		{"file.decode_wig_fixed_step_int", al.Ports{"text": al.String}, al.Records, savedWave49WIGRead},
		{"file.encode_wig_fixed_step_int", al.Ports{"blocks": al.Records}, al.String, savedWave49WIGWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedWave49LabelByte(c byte, wig bool) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || wig && (c == '_' || c == ':')
}
func savedWave49Label(s string, wig bool) bool {
	if len(s) > 256 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !savedWave49LabelByte(s[i], wig) {
			return false
		}
	}
	return true
}

type savedWave49TreeParser struct {
	ctx  context.Context
	text string
	pos  int
	rows []any
}

func (p *savedWave49TreeParser) subtree(parent int64, depth int) error {
	if p.ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if depth > 64 || len(p.rows) >= 4096 {
		return al.Reject(al.Limit)
	}
	if p.pos >= len(p.text) {
		return bad
	}
	ordinal := int64(len(p.rows))
	row := al.Inputs{"parent": parent, "label": ""}
	p.rows = append(p.rows, row)
	internal := p.text[p.pos] == '('
	if internal {
		p.pos++
		count := 0
		for {
			if e := p.subtree(ordinal, depth+1); e != nil {
				return e
			}
			count++
			if p.pos >= len(p.text) {
				return bad
			}
			c := p.text[p.pos]
			p.pos++
			if c == ')' {
				break
			}
			if c != ',' {
				return bad
			}
		}
		if count < 2 {
			return bad
		}
	}
	start := p.pos
	for p.pos < len(p.text) && savedWave49LabelByte(p.text[p.pos], false) {
		p.pos++
		if p.pos-start > 256 {
			return al.Reject(al.Limit)
		}
	}
	label := p.text[start:p.pos]
	if label == "" && !internal {
		return bad
	}
	row["label"] = label
	return nil
}
func savedWave49NewickRead(ctx context.Context, in al.Inputs) (any, error) {
	text, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	p := savedWave49TreeParser{ctx: ctx, text: text, rows: []any{}}
	if e := p.subtree(-1, 1); e != nil {
		return nil, e
	}
	if text[p.pos:] != ";\n" {
		return nil, al.Reject(al.Invalid)
	}
	return savedLegacyWriterOut(ctx, p.rows)
}
func savedWave49NewickWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	nodes, ok := in["nodes"].([]any)
	if !ok || len(in) != 1 || len(nodes) == 0 {
		return nil, bad
	}
	if len(nodes) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	children := make([][]int, len(nodes))
	labels := make([]string, len(nodes))
	for i, raw := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		parent, pok := row["parent"].(int64)
		label, lok := row["label"].(string)
		if !pok || !lok || !savedWave49Label(label, false) {
			return nil, bad
		}
		if i == 0 && parent != -1 || i > 0 && (parent < 0 || parent >= int64(i)) {
			return nil, bad
		}
		if i > 0 {
			children[parent] = append(children[parent], i)
		}
		labels[i] = label
	}
	var out strings.Builder
	next := 0
	var visit func(int, int) error
	visit = func(i, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if depth > 64 {
			return al.Reject(al.Limit)
		}
		if i != next {
			return bad
		}
		next++
		count := len(children[i])
		if count == 0 && labels[i] == "" || count == 1 {
			return bad
		}
		if count > 0 {
			out.WriteByte('(')
			for j, child := range children[i] {
				if j > 0 {
					out.WriteByte(',')
				}
				if e := visit(child, depth+1); e != nil {
					return e
				}
			}
			out.WriteByte(')')
		}
		out.WriteString(labels[i])
		if out.Len() > savedLegacyWriterCap-2 {
			return al.Reject(al.Limit)
		}
		return nil
	}
	if e := visit(0, 1); e != nil {
		return nil, e
	}
	if next != len(nodes) {
		return nil, bad
	}
	out.WriteString(";\n")
	return savedLegacyWriterText(ctx, out.String())
}
func savedWave49Int(s string) (int64, bool) {
	if len(s) == 0 || len(s) > 20 {
		return 0, false
	}
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && strconv.FormatInt(n, 10) == s
}
func savedWave49WIGBlock(ctx context.Context, r al.Inputs) (string, int64, int64, int64, []any, error) {
	bad := al.Reject(al.Invalid)
	if len(r) != 5 {
		return "", 0, 0, 0, nil, bad
	}
	chrom, cok := r["chrom"].(string)
	start, sok := r["start"].(int64)
	step, tok := r["step"].(int64)
	span, pok := r["span"].(int64)
	samples, vok := r["samples"].([]any)
	if !cok || !sok || !tok || !pok || !vok || chrom == "" || !savedWave49Label(chrom, true) || start <= 0 || step <= 0 || span <= 0 || len(samples) == 0 {
		return "", 0, 0, 0, nil, bad
	}
	if len(samples) > 4096 {
		return "", 0, 0, 0, nil, al.Reject(al.Limit)
	}
	// Ensure the last covered 1-based position lies within signed int64.
	if span-1 > math.MaxInt64-start || int64(len(samples)-1) > (math.MaxInt64-start-(span-1))/step {
		return "", 0, 0, 0, nil, bad
	}
	for _, v := range samples {
		if ctx.Err() != nil {
			return "", 0, 0, 0, nil, al.Reject(al.Canceled)
		}
		if _, ok := v.(int64); !ok {
			return "", 0, 0, 0, nil, bad
		}
	}
	return chrom, start, step, span, samples, nil
}
func savedWave49WIGRead(ctx context.Context, in al.Inputs) (any, error) {
	text, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	rows := []any{}
	var current al.Inputs
	total := 0
	flush := func() error {
		if current == nil {
			return nil
		}
		if _, _, _, _, _, e := savedWave49WIGBlock(ctx, current); e != nil {
			return e
		}
		rows = append(rows, current)
		return nil
	}
	for len(text) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return nil, bad
		}
		text = rest
		if strings.HasPrefix(line, "fixedStep ") {
			if e := flush(); e != nil {
				return nil, e
			}
			if len(rows) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			f := strings.Split(line, " ")
			if len(f) != 5 || !strings.HasPrefix(f[1], "chrom=") || !strings.HasPrefix(f[2], "start=") || !strings.HasPrefix(f[3], "step=") || !strings.HasPrefix(f[4], "span=") {
				return nil, bad
			}
			start, sok := savedWave49Int(f[2][6:])
			step, tok := savedWave49Int(f[3][5:])
			span, pok := savedWave49Int(f[4][5:])
			if !sok || !tok || !pok {
				return nil, bad
			}
			current = al.Inputs{"chrom": f[1][6:], "start": start, "step": step, "span": span, "samples": []any{}}
		} else {
			if current == nil {
				return nil, bad
			}
			v, ok := savedWave49Int(line)
			if !ok {
				return nil, bad
			}
			if total >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			current["samples"] = append(current["samples"].([]any), v)
			total++
		}
	}
	if e := flush(); e != nil {
		return nil, e
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave49WIGWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["blocks"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	total := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, bad
		}
		chrom, start, step, span, samples, e := savedWave49WIGBlock(ctx, r)
		if e != nil {
			return nil, e
		}
		if len(samples) > 4096-total {
			return nil, al.Reject(al.Limit)
		}
		total += len(samples)
		out.WriteString("fixedStep chrom=" + chrom + " start=" + strconv.FormatInt(start, 10) + " step=" + strconv.FormatInt(step, 10) + " span=" + strconv.FormatInt(span, 10) + "\n")
		for _, v := range samples {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			out.WriteString(strconv.FormatInt(v.(int64), 10))
			out.WriteByte('\n')
			if out.Len() > savedLegacyWriterCap {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return savedLegacyWriterText(ctx, out.String())
}
