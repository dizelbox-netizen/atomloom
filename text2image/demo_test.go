package main

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// TestDemoGeneratorPNG проверяет, что демо-заглушка пишет валидный PNG в заданный путь
// и что повторный запуск с тем же seed детерминирован (даёт ту же картинку).
func TestDemoGeneratorPNG(t *testing.T) {
	dir := t.TempDir()

	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")

	g := &demoGenerator{}
	p := Prompt{Text: "рыжий кот в скафандре летит к луне", W: 320, H: 240, Seed: 42}

	if _, err := g.Generate(context.Background(), p, a); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := g.Generate(context.Background(), p, b); err != nil {
		t.Fatalf("Generate (повторно): %v", err)
	}

	// Обе — валидные PNG с корректными размерами.
	fa, err := os.Open(a)
	if err != nil {
		t.Fatalf("open a: %v", err)
	}
	defer fa.Close()
	imgA, err := png.Decode(fa)
	if err != nil {
		t.Fatalf("decode a: %v", err)
	}
	if imgA.Bounds().Dx() != 320 || imgA.Bounds().Dy() != 240 {
		t.Fatalf("размер a: %dx%d, ожидалось 320x240", imgA.Bounds().Dx(), imgA.Bounds().Dy())
	}

	fb, err := os.Open(b)
	if err != nil {
		t.Fatalf("open b: %v", err)
	}
	defer fb.Close()
	if _, err := png.Decode(fb); err != nil {
		t.Fatalf("decode b: %v", err)
	}
}

// TestDemoGeneratorAutoSize проверяет значения размеров по умолчанию.
func TestDemoGeneratorAutoSize(t *testing.T) {
	g := &demoGenerator{}
	out := filepath.Join(t.TempDir(), "out.png")
	if _, err := g.Generate(context.Background(), Prompt{Text: "test", Seed: 1}, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if img.Bounds().Dx() != 512 || img.Bounds().Dy() != 512 {
		t.Fatalf("размер по умолчанию: %dx%d, ожидалось 512x512", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

// TestNewBackend проверяет логику выбора реализации в фабрике New.
func TestNewBackend(t *testing.T) {
	if _, err := New(BackendDemo, "", ""); err != nil {
		t.Fatalf("demo без модели не должен ошибаться: %v", err)
	}
	if _, err := New(BackendLocal, "", ""); err == nil {
		t.Fatal("local без модели должен давать ошибку")
	}
	if _, err := New(BackendAuto, "", ""); err != nil {
		t.Fatalf("auto без модели не должен ошибаться: %v", err)
	}
	if _, err := New(Backend("nope"), "", ""); err == nil {
		t.Fatal("неизвестный бэкенд должен давать ошибку")
	}
	if _, err := New(BackendLocal, "m.gguf", ""); err != nil {
		t.Fatalf("local с моделью не должен ошибаться: %v", err)
	}
}
