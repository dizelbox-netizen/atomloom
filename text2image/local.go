package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
)

// localGenerator запускает локальный Stable Diffusion через внешний бинарь
// stable-diffusion.cpp. Тот умеет Metal-ускорение на Apple Silicon и принимает
// модель в формате GGUF. Путь к бинарю и модели задаются при создании.
type localGenerator struct {
	model    string // путь к GGUF-модели
	sdBinary string // имя/путь исполняемого файла stable-diffusion.cpp (обычно "sd")
}

// newLocalGenerator создаёт генератор поверх stable-diffusion.cpp.
func newLocalGenerator(model, sdBinary string) *localGenerator {
	if sdBinary == "" {
		sdBinary = "sd" // ожидается в PATH
	}
	return &localGenerator{model: model, sdBinary: sdBinary}
}

// Generate собирает аргументы командной строки, запускает sd и ждёт завершения.
// Поток stdout/stderr процесса прозрачно перенаправляется в терминал, чтобы был
// виден прогресс диффузии.
func (g *localGenerator) Generate(ctx context.Context, p Prompt, outPath string) (string, error) {
	if p.Text == "" {
		return "", fmt.Errorf("промпт пуст: передайте описание в --prompt")
	}

	args := []string{
		"-m", g.model,
		"-p", p.Text,
		"-W", strconv.Itoa(p.W),
		"-H", strconv.Itoa(p.H),
		"--cfg-scale", strconv.FormatFloat(p.Cfg, 'f', -1, 64),
		"--steps", strconv.Itoa(p.Steps),
		"--seed", strconv.Itoa(p.Seed),
		"-o", outPath,
	}
	if p.Sampler != "" {
		args = append(args, "--sampling-method", p.Sampler)
	}
	if p.Neg != "" {
		args = append(args, "-n", p.Neg)
	}

	cmd := exec.CommandContext(ctx, g.sdBinary, args...)
	cmd.Stdin = nil
	// Показываем прогресс и сообщения stable-diffusion.cpp прямо в консоль.
	pipeTo(os.Stderr, cmd)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("запуск %s не удался: %w", g.sdBinary, err)
	}
	return outPath, nil
}

// pipeTo подключает stdout и stderr дочернего процесса к заданному потоку.
func pipeTo(w *os.File, cmd *exec.Cmd) {
	stdout, err := cmd.StdoutPipe()
	if err == nil {
		go pump(stdout, w)
	}
	stderr, err := cmd.StderrPipe()
	if err == nil {
		go pump(stderr, w)
	}
}

// pump копирует строки из r в w до конца потока.
func pump(r io.Reader, w io.Writer) {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			w.Write(line)
		}
		if err != nil {
			return
		}
	}
}
