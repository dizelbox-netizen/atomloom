package regime

import "testing"

func uptrend(n int) []float64 {
	p := make([]float64, n)
	for i := range p {
		p[i] = 100 + float64(i) // монотонный рост → тренд
	}
	return p
}

func choppy(n int) []float64 {
	p := make([]float64, n)
	p[0] = 100
	for i := 1; i < n; i++ {
		p[i] = p[i-1] + float64((i%2)*2-1) // ±1 чередование → боковик
	}
	return p
}

func TestTrendMode(t *testing.T) {
	r := Detect(uptrend(200))
	if r.Mode != Trend {
		t.Fatalf("монотонный рост должен быть трендом, got %s", r.Mode)
	}
	if r.SizeFactor != 1 {
		t.Fatalf("в тренде фактор размера = 1, got %v", r.SizeFactor)
	}
}

func TestRangeMode(t *testing.T) {
	r := Detect(choppy(200))
	if r.Mode == Unknown {
		t.Fatal("боковик не должен быть неопределённым")
	}
}

func TestUnknownShort(t *testing.T) {
	if r := Detect([]float64{1, 2, 3}); r.Mode != Unknown {
		t.Fatalf("короткий ряд → unknown, got %s", r.Mode)
	}
}

func TestModeString(t *testing.T) {
	if Trend.String() != "тренд" || Range.String() != "боковик" || Volatile.String() != "волатильность" {
		t.Fatal("строки режимов не совпадают")
	}
}

func TestFlatMarketIsRangeNotVolatile(t *testing.T) {
	p := make([]float64, 200)
	for i := range p {
		p[i] = 100
	}
	r := Detect(p)
	if r.Mode != Range {
		t.Fatalf("ровный рынок должен быть боковиком, got %s (percentile=%.3f)", r.Mode, r.VolPercentile)
	}
	if r.SizeFactor != 1 {
		t.Fatalf("в боковике без волатильности не нужно резать размер, got %.2f", r.SizeFactor)
	}
}
