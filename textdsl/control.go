package textdsl

import al "github.com/dizelbox-netizen/atomloom"

func (p *parser) at(c byte) bool {
	p.skip()
	return p.i < len(p.b) && p.b[p.i] == c
}

func (p *parser) namedArgs(reserveWhen bool) (al.Args, error) {
	return p.namedArgsWithSpan(reserveWhen, nil)
}

func (p *parser) namedArgsWithSpan(reserveWhen bool, span func(string, int, int)) (al.Args, error) {
	args := al.Args{}
	if e := p.need('('); e != nil {
		return nil, e
	}
	if !p.at(')') {
		for {
			if len(args) >= 128 || reserveWhen && len(args) >= 127 {
				return nil, p.fail(al.Limit, "too many arguments")
			}
			p.skip()
			keyStart := p.i
			key, e := p.name()
			if e != nil {
				return nil, e
			}
			p.rename.collectBinding(key, keyStart, p.i)
			if reserveWhen && key == "when" {
				return nil, p.fail(al.Invalid, "reserved argument when")
			}
			if _, ok := args[key]; ok {
				return nil, p.fail(al.Invalid, "duplicate argument")
			}
			if e = p.need('='); e != nil {
				return nil, e
			}
			p.skip()
			start := p.i
			value, e := p.expr()
			if e != nil {
				return nil, e
			}
			if span != nil {
				span(key, start, p.i)
			}
			args[key] = value
			if !p.at(',') {
				break
			}
			p.i++
		}
	}
	if e := p.need(')'); e != nil {
		return nil, e
	}
	return args, nil
}

func (p *parser) step(f *al.Formula, keyword, id string) error {
	if keyword == "map" || keyword == "parallel" {
		return p.concurrentStep(f, keyword, id)
	}
	if keyword == "timeout" {
		return p.timeoutStep(f, id)
	}
	if keyword == "retry" || keyword == "fallback" {
		return p.recoveryStep(f, keyword, id)
	}
	if keyword == "iterate" {
		if e := p.word("limit"); e != nil {
			return e
		}
		limit, e := p.count(al.MaxIterations)
		if e != nil {
			return e
		}
		if e = p.word("then"); e != nil {
			return e
		}
		op, e := p.operation()
		if e != nil {
			return e
		}
		args, e := p.namedArgs(false)
		if e != nil {
			return e
		}
		f.Block(id, op, args, al.Control{Op: "iterate", Iterations: limit})
		return nil
	}
	if keyword == "cache" || keyword == "attempt" || keyword == "filter" || keyword == "fold" || keyword == "scan" || keyword == "find" || keyword == "transform" {
		if e := p.word("then"); e != nil {
			return e
		}
		op, e := p.operation()
		if e != nil {
			return e
		}
		args, e := p.namedArgs(false)
		if e != nil {
			return e
		}
		f.Block(id, op, args, al.Control{Op: keyword})
		return nil
	}
	if keyword == "let" {
		if e := p.need('='); e != nil {
			return e
		}
		op, e := p.operation()
		if e != nil {
			return e
		}
		args, e := p.namedArgs(false)
		if e != nil {
			return e
		}
		f.Add(id, op, args)
		return nil
	}
	if e := p.word("when"); e != nil {
		return e
	}
	condition, e := p.expr()
	if e != nil {
		return e
	}
	separation := p.i
	p.skip()
	if p.i == separation {
		return p.fail(al.Invalid, "expected trivia after condition")
	}
	next := "then"
	if keyword == "switch" {
		next = "default"
	}
	if e = p.word(next); e != nil {
		return e
	}
	op, e := p.operation()
	if e != nil {
		return e
	}
	ctrl := al.Control{Op: keyword}
	switch keyword {
	case "if":
		if e = p.word("else"); e != nil {
			return e
		}
		alt, e := p.operation()
		if e != nil {
			return e
		}
		ctrl.Cases = map[string]string{"else": alt}
	case "switch":
		ctrl.Cases, e = p.operationCases()
		if e != nil {
			return e
		}
	}
	args, e := p.namedArgs(true)
	if e != nil {
		return e
	}
	args["when"] = condition
	f.Block(id, op, args, ctrl)
	return nil
}

func (p *parser) operationCases() (map[string]string, error) {
	cases := map[string]string{}
	for !p.at('(') {
		if len(cases) >= 128 {
			return nil, p.fail(al.Limit, "too many cases")
		}
		if e := p.word("case"); e != nil {
			return nil, e
		}
		name, e := p.name()
		if e != nil {
			return nil, e
		}
		if name == "main" {
			return nil, p.fail(al.Invalid, "reserved case label main")
		}
		if _, ok := cases[name]; ok {
			return nil, p.fail(al.Invalid, "duplicate case label")
		}
		if e = p.need('='); e != nil {
			return nil, e
		}
		target, e := p.operation()
		if e != nil {
			return nil, e
		}
		cases[name] = target
	}
	if len(cases) == 0 {
		return nil, p.fail(al.Invalid, "expected at least one case")
	}
	return cases, nil
}

func (p *parser) optionalWord(w string) bool {
	pos := p.i
	n, e := p.name()
	if e == nil && n == w {
		return true
	}
	p.i = pos
	return false
}

func (p *parser) count(max int) (int, error) {
	return p.countIn(1, max)
}

func (p *parser) countIn(min, max int) (int, error) {
	pos := p.i
	p.skip()
	if p.i == pos || p.i == len(p.b) || !digit(p.b[p.i]) {
		if min == 0 {
			return 0, p.fail(al.Invalid, "expected separated nonnegative integer")
		}
		return 0, p.fail(al.Invalid, "expected separated positive integer")
	}
	start := p.i
	n := 0
	for p.i < len(p.b) && digit(p.b[p.i]) {
		n = 10*n + int(p.b[p.i]-'0')
		p.i++
		if n > max {
			return 0, p.fail(al.Limit, "control value out of range")
		}
	}
	if p.i-start > 1 && p.b[start] == '0' {
		return 0, p.fail(al.Invalid, "unexpected leading zero")
	}
	if n < min {
		return 0, p.fail(al.Limit, "control value out of range")
	}
	end := p.i
	p.skip()
	if end == p.i {
		return 0, p.fail(al.Invalid, "expected trivia after control value")
	}
	return n, nil
}

func (p *parser) concurrentStep(f *al.Formula, keyword, id string) error {
	ctrl := al.Control{Op: keyword}
	if e := p.word("workers"); e != nil {
		return e
	}
	var e error
	ctrl.Workers, e = p.count(128)
	if e != nil {
		return e
	}
	next := "first"
	if keyword == "map" {
		next = "then"
		if e = p.word("batch"); e != nil {
			return e
		}
		ctrl.Batch, e = p.count(10000)
		if e != nil {
			return e
		}
		if p.optionalWord("rate") {
			ctrl.Rate, e = p.count(100000)
			if e != nil {
				return e
			}
		}
		ctrl.Collect = p.optionalWord("collect")
	}
	if e = p.word(next); e != nil {
		return e
	}
	op, e := p.operation()
	if e != nil {
		return e
	}
	if keyword == "parallel" {
		ctrl.Cases, e = p.operationCases()
		if e != nil {
			return e
		}
	}
	args, e := p.namedArgs(false)
	if e != nil {
		return e
	}
	if keyword == "map" {
		if _, ok := args["items"]; !ok {
			return p.fail(al.Invalid, "map requires items argument")
		}
		if _, ok := args["item"]; ok {
			return p.fail(al.Invalid, "reserved map argument item")
		}
	}
	f.Block(id, op, args, ctrl)
	return nil
}

func (p *parser) timeoutStep(f *al.Formula, id string) error {
	if e := p.word("within_ms"); e != nil {
		return e
	}
	ms, e := p.count(al.MaxStepTimeoutMS)
	if e != nil {
		return e
	}
	if e = p.word("then"); e != nil {
		return e
	}
	op, e := p.operation()
	if e != nil {
		return e
	}
	args, e := p.namedArgs(false)
	if e != nil {
		return e
	}
	f.Block(id, op, args, al.Control{Op: "timeout", TimeoutMS: ms})
	return nil
}

func (p *parser) recoveryStep(f *al.Formula, keyword, id string) error {
	ctrl := al.Control{Op: keyword}
	switch keyword {
	case "retry":
		if e := p.word("attempts"); e != nil {
			return e
		}
		var e error
		ctrl.Attempts, e = p.count(10)
		if e != nil {
			return e
		}
		if p.optionalWord("delay_ms") {
			ctrl.DelayMS, e = p.countIn(0, 60_000)
			if e != nil {
				return e
			}
		}
		if e = p.word("then"); e != nil {
			return e
		}
	case "fallback":
		if e := p.word("first"); e != nil {
			return e
		}
	}
	op, e := p.operation()
	if e != nil {
		return e
	}
	if keyword == "fallback" {
		if e = p.word("else"); e != nil {
			return e
		}
		alt, e := p.operation()
		if e != nil {
			return e
		}
		ctrl.Cases = map[string]string{"else": alt}
	}
	args, e := p.namedArgs(false)
	if e != nil {
		return e
	}
	f.Block(id, op, args, ctrl)
	return nil
}
