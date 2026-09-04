// text2image — генерирует изображение по текстовому описанию.
//
// Примеры:
//
//	go run . --prompt "рыжий кот в скафандре" --out cat.png
//	go run . --prompt "горный пейзаж на рассвете" --web
//
// Без модели работает демо-заглушка; для локального Stable Diffusion см. README.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"regexp"
	"strings"
)

func main() {
	var (
		prompt   = flag.String("prompt", "", "текстовое описание изображения")
		neg      = flag.String("neg", "", "негативный промпт (чего быть не должно)")
		out      = flag.String("out", "", "путь для сохранения PNG (по умолчанию из описания)")
		backend  = flag.String("backend", "auto", "реализация: auto | local | demo")
		model    = flag.String("model", "", "путь к GGUF-модели stable-diffusion.cpp")
		sdBinary = flag.String("sd-binary", "sd", "имя/путь бинаря stable-diffusion.cpp")
		width    = flag.Int("width", 512, "ширина изображения, px")
		height   = flag.Int("height", 512, "высота изображения, px")
		steps    = flag.Int("steps", 20, "число шагов диффузии")
		seed     = flag.Int("seed", -1, "зерно случайности (-1 — случайное)")
		cfg      = flag.Float64("cfg", 7.5, "сила следования промпту (cfg-scale)")
		sampler  = flag.String("sampler", "", "сэмплер stable-diffusion.cpp, например euler_a")
		web      = flag.Bool("web", false, "запустить веб-интерфейс")
		listen   = flag.String("listen", ":8080", "адрес HTTP-сервера для --web")
		outDir   = flag.String("out-dir", "./outputs", "каталог для картинок в веб-режиме")
	)
	flag.Parse()

	if *prompt == "" && !*web {
		log.Fatal("укажите описание: --prompt \"...\" (или используйте --web)")
	}

	gen, err := New(Backend(*backend), *model, *sdBinary)
	if err != nil {
		log.Fatal(err)
	}

	if *web {
		if err := runServer(gen, *listen, *outDir); err != nil {
			log.Fatal(err)
		}
		return
	}

	// Определяем имя файла по умолчанию из первых слов описания.
	outPath := *out
	if outPath == "" {
		outPath = defaultOutName(*outDir, *prompt)
	}

	p := Prompt{
		Text:    *prompt,
		Neg:     *neg,
		W:       *width,
		H:       *height,
		Steps:   *steps,
		Seed:    *seed,
		Cfg:     *cfg,
		Sampler: *sampler,
	}

	fmt.Printf("🎨 Генерация: %q\n", p.Text)
	path, err := gen.Generate(context.Background(), p, outPath)
	if err != nil {
		log.Fatalf("ошибка генерации: %v", err)
	}
	fmt.Printf("✔ Сохранено: %s\n", path)
}

// slugRe — символы, заменяемые в имени файла на дефис (оставляем буквы, цифры, -_).
var slugRe = regexp.MustCompile(`[^a-zA-Z0-9а-яА-ЯёЁ_-]+`)

// defaultOutName формирует имя PNG из первых слов описания (кириллица допустима в пути).
func defaultOutName(dir, prompt string) string {
	words := strings.Fields(prompt)
	base := strings.Join(words, "-")
	if len(base) > 60 {
		base = base[:60]
	}
	base = slugRe.ReplaceAllString(base, "-")
	return fmt.Sprintf("%s/%s.png", strings.TrimSuffix(dir, "/"), base)
}
