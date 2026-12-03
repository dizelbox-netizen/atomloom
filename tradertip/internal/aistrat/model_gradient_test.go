package aistrat

import (
	"context"
	"encoding/json"
	"math"
	"math/rand"
	"testing"
	"time"
)

func TestModelGBMLogisticResidualsHandCalculated(t *testing.T) {
	rows := []sample{{x: []float64{0}, y: 0, w: 1}, {x: []float64{1}, y: 1, w: 1}}
	trees, base := fitBoost(rows, 2, 1, .1, 1, rand.New(rand.NewSource(1)))
	if math.Abs(base) > 1e-12 || len(trees) != 2 {
		t.Fatal("balanced initial intercept", base)
	}
	// Initial p=.5. The first negative/positive gradients are -.5/+.5.
	// The next positive gradient is 1-sigmoid(.05), not the original target1.
	checks := []struct {
		tree    int
		x, want float64
	}{{0, 0, -.05}, {0, 1, .05}, {1, 0, -.04875026035157897}, {1, 1, .04875026035157897}}
	for _, c := range checks {
		if got := predictTree(trees[c.tree], []float64{c.x}); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("tree%d x%.0f: got%.15f want%.15f", c.tree, c.x, got, c.want)
		}
	}
}

func TestModelGBMTrainingMethodLineageIsExplicitAndLegacyReadable(t *testing.T) {
	rows := []LabeledBar{{BarRecord: BarRecord{Ticker: "X", Bar: Bar{Time: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}}, LabelKnownAt: time.Date(2026, 1, 1, 10, 5, 0, 0, time.UTC)}}
	fit, err := fitLineage(context.Background(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if fit == nil || fit.Method != classifierTrainingMethod || fit.validate() != nil {
		t.Fatal("new fit has no algorithm identity", fit)
	}
	raw, err := json.Marshal(fit)
	if err != nil {
		t.Fatal(err)
	}
	var restored FitLineage
	if json.Unmarshal(raw, &restored) != nil || restored.Method != classifierTrainingMethod || restored.validate() != nil {
		t.Fatal("training method lost during serialization")
	}
	restored.Method = ""
	restored.TrainingRange = nil
	if restored.validate() != nil {
		t.Fatal("historical model became unreadable")
	}
	restored.Method = "unrecognized"
	if restored.validate() == nil {
		t.Fatal("unrecognized training method accepted")
	}
}

func TestModelGBMWeightedInterceptIsLossMinimum(t *testing.T) {
	rows := []sample{{x: []float64{0}, y: 1, w: 3}, {x: []float64{0}, y: 0, w: 1}}
	trees, base := fitBoost(rows, 1, 0, .1, 1, rand.New(rand.NewSource(1)))
	// At p=3/4, 3*(1-p)+(0-p)=0. Identical inputs contain no further information.
	if math.Abs(base-math.Log(3)) > 1e-12 || math.Abs(predictTree(trees[0], []float64{0})) > 1e-12 {
		t.Fatalf("weighted constant optimum: base%.15f update%.15f", base, predictTree(trees[0], []float64{0}))
	}
}

func TestModelGBMWeightsAppliedOnceToResidualLoss(t *testing.T) {
	rows := []sample{{x: []float64{0}, y: 0, w: 3}, {x: []float64{0}, y: 1, w: 1}, {x: []float64{1}, y: 1, w: 3}, {x: []float64{1}, y: 0, w: 1}}
	trees, base := fitBoost(rows, 1, 1, .1, 1, rand.New(rand.NewSource(1)))
	// Global weighted p=.5; leaf gradients are (-.5*3+.5)/4=-.25
	// and (.5*3-.5)/4=.25. Learning rate .1 gives -.025/+.025.
	if math.Abs(base) > 1e-12 || math.Abs(predictTree(trees[0], []float64{0})+.025) > 1e-12 || math.Abs(predictTree(trees[0], []float64{1})-.025) > 1e-12 {
		t.Fatalf("weights counted incorrectly: base%g negative%g positive%g", base, predictTree(trees[0], []float64{0}), predictTree(trees[0], []float64{1}))
	}
}

func TestModelGBMLearningRateAppliesToEveryTerminalDepth(t *testing.T) {
	tree := &gbNode{Feat: 0, Thr: 1, Left: &gbNode{Feat: 0, Thr: 0, Left: &gbNode{Leaf: -.5}, Right: &gbNode{Leaf: .5}}, Right: &gbNode{Leaf: .25}}
	scaleTreeLeaves(tree, .1)
	for _, c := range []struct{ x, want float64 }{{-1, -.05}, {.5, .05}, {2, .025}} {
		if got := predictTree(tree, []float64{c.x}); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("depth-dependent learning rate: x%g got%g want%g", c.x, got, c.want)
		}
	}
}
