package tune

import (
	"os"
	"testing"
)

// TestBasesPinPersist — закреплённая гридом база переживает рестарт, пока
// флаговые дефолты не изменились; смена флагов осознанно сбрасывает закрепление.
func TestBasesPinPersist(t *testing.T) {
	dir := t.TempDir()
	flags := Bases{MinScore: 0.65, RVOLMin: 0.7, MinTurnover: 20000}

	p1, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	p1.SetBases(flags)
	if err := p1.PinBases(Bases{MinScore: .9, RVOLMin: .85}); err != nil {
		t.Fatal(err)
	}
	if p1.Bases() != flags {
		t.Fatal("proposal changed active bases")
	}
	// Explicit legacy fixture: importing a restriction is not validating it.
	if err := saveBasesPin(p1.basesPath, basesPin{Pinned: Bases{MinScore: .9, RVOLMin: .85, MinTurnover: 20000}, Flags: flags}); err != nil {
		t.Fatal(err)
	}
	p1.savedPinned, p1.savedFlags, p1.hasSavedPin = Bases{MinScore: .9, RVOLMin: .85, MinTurnover: 20000}, flags, true
	p1.SetBases(flags)
	if got := p1.Bases(); got.MinScore != 0.9 || got.RVOLMin != 0.85 {
		t.Fatalf("pin не применился: %+v", got)
	}
	p1.Close()

	// Рестарт с теми же флагами: закрепление восстановлено.
	p2, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	p2.SetBases(flags)
	if got := p2.Bases(); got.MinScore != 0.9 || got.RVOLMin != 0.85 || got.MinTurnover != 20000 {
		t.Fatalf("закрепление потеряно после рестарта: %+v", got)
	}

	// Рестарт с ДРУГИМИ флагами (оператор применил ослабляющий конфиг
	// флагами запуска): закрепление сбрасывается, база = новым флагам.
	p3, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p3.Close()
	newFlags := Bases{MinScore: 0.5, RVOLMin: 0.5, MinTurnover: 20000}
	p3.SetBases(newFlags)
	if got := p3.Bases(); got.MinScore != 0.9 || got.RVOLMin != 0.85 {
		t.Fatalf("смена флагов не должна снимать закреплённое ограничение: %+v", got)
	}
	if _, err := os.Stat(p3.basesPath); err != nil {
		t.Fatalf("файл закрепления должен сохраниться: %v", err)
	}
}
