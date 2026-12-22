package textdsl

import (
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

// RewriteIterateLimit changes one ITERATE count token in a flat textual
// formula body. It preserves every other byte, including count-adjacent
// whitespace and comments. Callers must validate original and updated plans.
func RewriteIterateLimit(raw []byte, step string, old, next int) ([]byte, error) {
	if !validRenameName(step) || old < 1 || old > al.MaxIterations || next < 1 || next > al.MaxIterations || old == next {
		return nil, al.Reject(al.Invalid)
	}
	rows, err := Declarations(raw)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Keyword != "iterate" || row.Name != step {
			continue
		}
		p := parser{b: raw[row.Start:row.End]}
		if err = p.word("iterate"); err != nil {
			return nil, err
		}
		if id, e := p.name(); e != nil || id != step {
			return nil, al.Reject(al.Invalid)
		}
		if err = p.word("limit"); err != nil {
			return nil, err
		}
		start := p
		start.skip()
		limit, e := p.count(al.MaxIterations)
		if e != nil {
			return nil, e
		}
		if limit != old {
			return nil, al.Reject(al.Conflict)
		}
		// count consumes following trivia and accepts no leading zero.
		// The exact canonical token length excludes all trailing trivia.
		left, right := row.Start+start.i, row.Start+start.i+len(strconv.Itoa(limit))
		if right > row.End || string(raw[left:right]) != strconv.Itoa(limit) {
			return nil, al.Reject(al.Invalid)
		}
		out := make([]byte, 0, len(raw)+len(strconv.Itoa(next))-(right-left))
		out = append(out, raw[:left]...)
		out = strconv.AppendInt(out, int64(next), 10)
		out = append(out, raw[right:]...)
		if _, err = Parse(out); err != nil {
			return nil, err
		}
		return out, nil
	}
	return nil, al.Reject(al.Invalid)
}
