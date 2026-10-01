package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestHasAI2CSV — ожидание первого экспорта: CSV в каталоге есть/нет.
func TestHasAI2CSV(t *testing.T) {
	dir := t.TempDir()
	if hasAI2CSV(dir) {
		t.Fatal("в пустом каталоге CSV быть не должно")
	}
	// Подкаталог «csv/» не считается (важны только файлы тикеров).
	if err := os.Mkdir(filepath.Join(dir, "csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasAI2CSV(dir) {
		t.Fatal("txt-файл и каталог не должны считаться CSV")
	}
	if err := os.WriteFile(filepath.Join(dir, "SBER.csv"), []byte("date,open,high,low,close,volume\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasAI2CSV(dir) {
		t.Fatal("CSV-файл не найден")
	}
	// Несуществующий каталог — нет данных, без паники.
	if hasAI2CSV(filepath.Join(dir, "нет_такого")) {
		t.Fatal("несуществующий каталог не должен содержать CSV")
	}
}

// TestBuildAI2PyArgs — командная строка main.py собирается из каталогов и доп. аргументов.
func TestBuildAI2PyArgs(t *testing.T) {
	args := buildAI2PyArgs("/tmp/ai2/csv", "/tmp/ai2/predictions.json", "--quick --tickers SBER,GAZP")
	want := []string{"main.py", "--dir", "/tmp/ai2/csv", "--out", "/tmp/ai2/predictions.json",
		"--quick", "--tickers", "SBER,GAZP"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args: got %v, want %v", args, want)
	}
	if extra := buildAI2PyArgs("/c", "/o", ""); !reflect.DeepEqual(extra, []string{"main.py", "--dir", "/c", "--out", "/o"}) {
		t.Fatalf("args без доп.: %v", extra)
	}
}

// TestParsePyVersion — разбор версии python «major.minor».
func TestParsePyVersion(t *testing.T) {
	if major, minor, ok := parsePyVersion("3.12\n"); !ok || major != 3 || minor != 12 {
		t.Fatalf("3.12 должен разбираться: %d.%d ok=%v", major, minor, ok)
	}
	if _, _, ok := parsePyVersion("мусор"); ok {
		t.Fatal("мусор не должен разбираться")
	}
	if _, _, ok := parsePyVersion("3"); ok {
		t.Fatal("версия без minor не должна разбираться")
	}
}
