package aistrat

import (
	"sync"
	"testing"
	"time"
)

func TestForecastIntegrityConcurrentAnalogColdCache(t *testing.T) {
	day := time.Date(2026, 9, 21, 0, 0, 0, 0, mskZone)
	days := make([]dayL, 12)
	for i := range days {
		date := day.AddDate(0, 0, i-20)
		days[i] = dayL{date: date, dow: date.Weekday(), closes: make([]float64, 40), mins: make([]int, 40)}
		for j := range days[i].closes {
			days[i].closes[j] = 100 + float64(j)*.01
			days[i].mins[j] = 600 + j*5
		}
	}
	sp := buildShapeProfile("SBER", days, 5, 3, 3, 0, 0)
	today := append([]float64(nil), days[0].closes[:18]...)
	mins := append([]int(nil), days[0].mins[:18]...)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 12; j++ {
				got := analogCandsOf(sp, ShapeCfg{AnalogK: 4}, today, mins, mins[len(mins)-1], .001)
				if len(got) == 0 {
					t.Error("fixture has no analog candidates")
				}
			}
		}()
	}
	close(start)
	wg.Wait()
}
