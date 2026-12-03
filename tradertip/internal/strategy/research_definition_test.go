package strategy

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestResearchDefinitionDeterministicAndBreakoutStateIndependent(t *testing.T) {
	a, b := NewSet(SetConfig{}), NewSet(SetConfig{})
	a.SetBreakoutWindow(true)
	b.SetBreakoutWindow(false)
	x, err := a.ResearchDefinition()
	if err != nil {
		t.Fatal(err)
	}
	y, err := b.ResearchDefinition()
	if err != nil || !bytes.Equal(x, y) || !json.Valid(x) {
		t.Fatalf("identical definitions depend on runtime window: %s %s %v", x, y, err)
	}
}

func TestResearchDefinitionCapturesEveryCompositeParameter(t *testing.T) {
	original := NewComposite()
	base, err := NewSet(SetConfig{Composite: original}).ResearchDefinition()
	if err != nil {
		t.Fatal(err)
	}
	typ := reflect.TypeOf(*original)
	for i := 0; i < typ.NumField(); i++ {
		t.Run(typ.Field(i).Name, func(t *testing.T) {
			copy := *original
			field := reflect.ValueOf(&copy).Elem().Field(i)
			switch field.Kind() {
			case reflect.Int:
				field.SetInt(field.Int() + 1)
			case reflect.Float64:
				field.SetFloat(field.Float() + .123)
			case reflect.String:
				field.SetString(field.String() + "RSI2")
			default:
				t.Fatalf("new parameter kind requires a definition test")
			}
			raw, err := NewSet(SetConfig{Composite: &copy}).ResearchDefinition()
			if err != nil || bytes.Equal(base, raw) {
				t.Fatalf("changed parameter omitted from definition: %s %v", raw, err)
			}
		})
	}
}

func TestResearchDefinitionCapturesBuiltinParametersAndOrder(t *testing.T) {
	base := NewSet(SetConfig{})
	x, _ := base.ResearchDefinition()
	changed := NewSet(SetConfig{})
	changed.breakout.RVOLThr = 2
	y, _ := changed.ResearchDefinition()
	if bytes.Equal(x, y) {
		t.Fatal("breakout static parameters absent")
	}
	for i, item := range base.list {
		if _, ok := item.(patterns); ok {
			continue
		}
		if _, ok := item.(compositeNamed); ok {
			continue
		}
		if _, ok := item.(*breakout); ok {
			continue
		}
		mutated := NewSet(SetConfig{})
		value := reflect.ValueOf(mutated.list[i])
		copy := reflect.New(value.Type()).Elem()
		copy.Set(value)
		field := copy.Field(0)
		switch field.Kind() {
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.Float64:
			field.SetFloat(field.Float() + .1)
		default:
			t.Fatalf("new built-in adapter test required: %T", item)
		}
		mutated.list[i] = copy.Interface().(NamedStrategy)
		raw, err := mutated.ResearchDefinition()
		if err != nil || bytes.Equal(x, raw) {
			t.Fatalf("built-in parameters omitted: %T %v", item, err)
		}
	}
	base.list[0], base.list[1] = base.list[1], base.list[0]
	y, _ = base.ResearchDefinition()
	if bytes.Equal(x, y) {
		t.Fatal("component order absent")
	}
}

func TestResearchDefinitionEnabledSetAndReturnedBytesAreIndependent(t *testing.T) {
	a := NewSet(SetConfig{})
	x, _ := a.ResearchDefinition()
	b := NewSet(SetConfig{Enabled: map[string]bool{"композит": true}})
	y, _ := b.ResearchDefinition()
	if bytes.Equal(x, y) {
		t.Fatal("enabled strategy selection absent")
	}
	x[0] = '!'
	z, err := a.ResearchDefinition()
	if err != nil || !json.Valid(z) {
		t.Fatal("returned bytes alias the definition")
	}
}

type unsupportedResearchStrategy struct{}

func (unsupportedResearchStrategy) Name() string             { return "unsupported" }
func (unsupportedResearchStrategy) Evaluate([]Candle) Result { panic("must not evaluate") }

func TestResearchDefinitionRejectsUnknownAndNonfiniteAdapters(t *testing.T) {
	var absent *Set
	if _, err := absent.ResearchDefinition(); err == nil {
		t.Fatal("nil set received a definition")
	}
	s := NewSet(SetConfig{})
	s.list = append(s.list, unsupportedResearchStrategy{})
	if _, err := s.ResearchDefinition(); err == nil {
		t.Fatal("unsupported adapter silently omitted")
	}
	for _, value := range []float64{math.NaN(), math.Inf(1)} {
		c := NewComposite()
		c.BuyThr = value
		if _, err := NewSet(SetConfig{Composite: c}).ResearchDefinition(); err == nil {
			t.Fatal("nonfinite definition accepted")
		}
	}
}

func TestResearchDefinitionDoesNotClaimExternalProviders(t *testing.T) {
	a := NewSet(SetConfig{})
	x, _ := a.ResearchDefinition()
	a.SetAISignal(func(string) Result { panic("external AI must not be called") })
	a.SetAIProgSignal(func(string) Result { panic("external forecast must not be called") })
	y, err := a.ResearchDefinition()
	if err != nil || !bytes.Equal(x, y) {
		t.Fatal("OHLCV definition invoked or claimed unrelated AI provider state")
	}
}
