package main

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// demoGenerator рисует процедурную «заглушку» по описанию: градиентный фон,
// декоративные плитки из слов промпта и сам текст описания. Не требует модели
// и внешних вызовов — используется как реализация по умолчанию и в тестах.
type demoGenerator struct{}

// Generate рисует демо-картинку и сохраняет её в outPath (валидный PNG).
func (d *demoGenerator) Generate(_ context.Context, p Prompt, outPath string) (string, error) {
	if p.W <= 0 {
		p.W = 512
	}
	if p.H <= 0 {
		p.H = 512
	}

	// Детерминированная последовательность цветов по seed, чтобы повторные
	// запуски с тем же seed давали одинаковый результат.
	rnd := rand.New(rand.NewSource(int64(p.Seed)))

	img := image.NewRGBA(image.Rect(0, 0, p.W, p.H))
	drawGradient(img, p.W, p.H)

	// Рисуем несколько цветных пятен — абстрактную «композицию изображения».
	for i := 0; i < 6; i++ {
		r := 20 + rnd.Intn(p.H/8)
		fillCircle(img, rnd.Intn(p.W), rnd.Intn(p.H), r, randomColor(rnd))
	}

	// Подпись поверх — переносим текст описания по строкам, чтобы он поместился.
	drawLabel(img, p.Text, p.W, p.H)

	if err := savePNG(img, outPath); err != nil {
		return "", err
	}
	return outPath, nil
}

// drawGradient заполняет изображение вертикальным градиентом между двумя цветами.
func drawGradient(img *image.RGBA, w, h int) {
	top := color.RGBA{0x2a, 0x2a, 0x4a, 0xff}
	bottom := color.RGBA{0x7a, 0x3a, 0x8a, 0xff}
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		c := color.RGBA{
			R: uint8(float64(top.R)*(1-t) + float64(bottom.R)*t),
			G: uint8(float64(top.G)*(1-t) + float64(bottom.G)*t),
			B: uint8(float64(top.B)*(1-t) + float64(bottom.B)*t),
			A: 0xff,
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// randomColor возвращает случайный яркий цвет.
func randomColor(rnd *rand.Rand) color.RGBA {
	return color.RGBA{
		R: 60 + uint8(rnd.Intn(140)),
		G: 60 + uint8(rnd.Intn(140)),
		B: 60 + uint8(rnd.Intn(140)),
		A: 0xa0,
	}
}

// fillCircle рисует закрашенный круг заданного радиуса.
func fillCircle(img *image.RGBA, cx, cy, r int, c color.RGBA) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= r*r {
				if x >= 0 && y >= 0 && x < img.Rect.Dx() && y < img.Rect.Dy() {
					img.SetRGBA(x, y, c)
				}
			}
		}
	}
}

// drawLabel печатает многострочный текст описания в центре изображения.
func drawLabel(img *image.RGBA, text string, w, h int) {
	face := basicfont.Face7x13
	lines := wrap(text, w/7) // примерно 7px на символ для Face7x13
	lineH := face.Metrics().Height
	y0 := h/2 - lineH.Ceil()*len(lines)/2
	for _, ln := range lines {
		adv := font.MeasureString(face, ln)
		x := fixed.I(w/2) - adv/2
		d := &font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(color.RGBA{0xff, 0xff, 0xff, 0xee}),
			Face: face,
			Dot:  fixed.P(x.Round(), y0),
		}
		d.DrawString(ln)
		y0 += lineH.Ceil() + 2
	}
}

// wrap разбивает текст на строки не длиннее max символов (грубо-перенос по пробелам).
func wrap(text string, max int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len(cur)+1+len(w) <= max {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}

// savePNG записывает изображение в файл, создав при необходимости каталог.
func savePNG(img image.Image, outPath string) error {
	if dir := dirOf(outPath); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("не удалось создать %s: %w", outPath, err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	if err := png.Encode(w, img); err != nil {
		return fmt.Errorf("не удалось сохранить PNG: %w", err)
	}
	return w.Flush()
}

// dirOf возвращает каталог пути outPath (пустую строку, если каталога нет).
func dirOf(outPath string) string {
	i := strings.LastIndexByte(outPath, '/')
	if i < 0 {
		return ""
	}
	return outPath[:i]
}
