package strategyformula

import (
	"math"
	"testing"
	"time"
)

func TestEventCountInheritsOnlyOperandRounding(t *testing.T) {
	for _, tc := range []struct {
		source string
		phase  int
	}{
		{"sumw(when(bars.close>0,1,0),256)", 1},
		{"sumw(when(sumw(bars.close,7)>0,1,0),256)", 4},
		{"sumw(when(bars.close>0,0.1,0),256)", 0},
		{"sumw(when(bars.close>0,1,0.1),256)", 0},
		{"sumw(bars.close,256)", 0},
	} {
		e, err := CompileExpression(tc.source, Fields{"bars": {"close": "RUB"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		root := e.root
		root.memoWidth, root.work = 512, 200
		var plans [maxReplayWindows]replayWindowPlan
		planClosedBarWindows(root, true, &plans)
		phase := 0
		if root.replayWindow > 0 {
			phase = plans[root.replayWindow-1].phase
		}
		if phase != tc.phase {
			t.Errorf("%s: phase %d, want %d", tc.source, phase, tc.phase)
		}
	}
}

func TestDenseSumRetainsRecursiveValuesEvidenceAndCallBudget(t *testing.T) {
	const width, base = 512, 60
	r := &ClosedBarReplay{capacity: width}
	w := &r.windows[0]
	w.replayWindowPlan = replayWindowPlan{phase: 1, feeds: replayBars, span: 1}
	w.slots = width
	w.memo, w.pool = acquireOffsetMemo(width)
	defer r.Close()
	n := &node{op: "field", name: "bars.close", aliases: []string{"bars"}, memoize: true, memoWidth: width, sumBlocks: base, replayWindow: 1}
	for i := 0; i < width; i++ {
		num := []float64{1e15, -1e15, 1.0 / 7, 0.003, -0.1, 0.6, 0.02}[i%7]
		w.memo.set(i, Value{Number: num, FromAt: time.Unix(int64((i*7)%79), 0), KnownAt: time.Unix(int64((i*13)%41+100), 0)})
	}
	makeFrame := func() *frame {
		blocks, pool := acquireOffsetMemo(base + windowBlockCount(width))
		offsets, offsetPool := acquireOffsetMemo(width)
		t.Cleanup(func() { pool.Put(blocks); offsetPool.Put(offsets) })
		return &frame{reuseOffsets: true, blockSums: true, windowMemo: blocks, offsetMemo: offsets, replay: r, replayLengths: [2]int{width}}
	}
	for _, size := range []int{8, 16, 64, 128, 256} {
		start := size
		fast, slow := makeFrame(), makeFrame()
		if !fast.fillCachedSumTree(n, start, size) {
			t.Fatal("dense subtree was skipped")
		}
		// The reference path reads the very same values from its per-decision memo.
		slow.replay = nil
		for i := start; i < start+size; i++ {
			slow.offsetMemo.set(i, w.memo.values[width-1-i])
		}
		if _, err := slow.windowBlock(n, start, size, true); err != nil {
			t.Fatal(err)
		}
		if fast.calls != size || fast.calls != slow.calls || fast.steps != slow.steps {
			t.Fatalf("different call budgets: %d/%d", fast.calls, slow.calls)
		}
		for i := 0; i < base+windowBlockCount(width); i++ {
			a, ok := fast.windowMemo.get(i)
			b, want := slow.windowMemo.get(i)
			if ok != want || (ok && (a != b || math.Float64bits(a.Number) != math.Float64bits(b.Number))) {
				t.Fatalf("block %d, size %d: %+v (%v) vs %+v (%v)", i, size, a, ok, b, want)
			}
		}
		if fast.fillCachedSumTree(n, start, size) {
			t.Fatal("a partial or complete block must not be charged twice")
		}
	}
	f := makeFrame()
	f.windowMemo.set(windowBlockIndex(base, width, 16, 2), Value{Number: 17})
	if f.fillCachedSumTree(n, 0, 64) || f.calls != 0 {
		t.Fatal("partial block reused")
	}
	f = makeFrame()
	r.bases[0] = 17
	if f.fillCachedSumTree(n, 0, 64) {
		t.Fatal("ring wrap needs the fallback")
	}
	r.bases[0] = 0
	w.phase = 2
	if f.fillCachedSumTree(n, 0, 64) {
		t.Fatal("phase-dependent operand reused")
	}
	w.phase = 1
	f.calls = maxCachedEvaluationCalls - 63
	if _, err := f.windowBlock(n, 0, 64, true); err == nil {
		t.Fatal("cached tree exceeded the call budget")
	}
	w.memo.clearRange(width-23, width-22)
	if makeFrame().fillCachedSumTree(n, 0, 64) {
		t.Fatal("missing leaf reused")
	}
}
