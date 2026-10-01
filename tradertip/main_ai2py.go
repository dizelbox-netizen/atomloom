package main

// Файл main_ai2py.go — автозапуск python-ансамбля ИИ2 (trading_system/) из основной
// программы: фоновая горутина ждёт появления CSV от экспорта (runAI2Export), находит
// или создаёт .venv (зеркало run.sh) и периодически запускает main.py. Питон пишет
// predictions.json, движок читает его через AI2 (main_ai2.go) — стратегии
// «ИИ2-модуль»/«ИИ2-прогноз». Ошибки прогона не фатальны: цикл повторится после паузы.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ai2PyPollCSV — интервал опроса появления CSV перед первым прогоном питона
// (экспорт raw→CSV идёт в соседней горутине и на пустом старте запаздывает).
const ai2PyPollCSV = 30 * time.Second

// runAI2PythonLoop — фоновый автозапуск питон-ансамбля: если predictions.json свежее
// period, прогон пропускается (не греем CPU после рестарта впустую); иначе запускает
// main.py и повторяет после паузы period, пока не отменён контекст.
func runAI2PythonLoop(ctx context.Context, pyDir, csvDir, outPath string, period time.Duration, extraArgs string) {
	if period <= 0 {
		period = time.Hour
	}
	// Питону передаём АБСОЛЮТНЫЕ пути: cmd.Dir = pyDir, относительные сломались бы.
	pyDir, _ = filepath.Abs(pyDir)
	csvDir, _ = filepath.Abs(csvDir)
	outPath, _ = filepath.Abs(outPath)

	py, err := ensureAI2Venv(ctx, pyDir)
	if err != nil {
		log.Printf("[ai2-py] python-окружение недоступно: %v — автозапуск ИИ2 отключён (вручную: cd %s && ./run.sh)", err, pyDir)
		return
	}
	log.Printf("[ai2-py] автозапуск python-ансамбля включён: %s main.py (повтор каждые %s)", py, period)
	// Ждём первые CSV от экспорта (на пустом старте данных ещё нет).
	waitLogged := false
	for !hasAI2CSV(csvDir) {
		if ctx.Err() != nil {
			return
		}
		if !waitLogged {
			log.Printf("[ai2-py] жду экспорт CSV (%s)…", csvDir)
			waitLogged = true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(ai2PyPollCSV):
		}
	}
	for ctx.Err() == nil {
		if st, err := os.Stat(outPath); err == nil && time.Since(st.ModTime()) < period {
			log.Printf("[ai2-py] прогнозы свежие (%s назад) — прогон пропущен",
				time.Since(st.ModTime()).Round(time.Second))
		} else {
			runAI2PythonOnce(ctx, py, pyDir, buildAI2PyArgs(csvDir, outPath, extraArgs))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(period):
		}
	}
}

// buildAI2PyArgs — командная строка main.py: каталог CSV (прод-режим), файл прогнозов
// для движка и доп. аргументы пользователя (--ai2-py-args, напр. "--quick").
func buildAI2PyArgs(csvDir, outPath, extraArgs string) []string {
	args := []string{"main.py", "--dir", csvDir, "--out", outPath}
	return append(args, strings.Fields(extraArgs)...)
}

// hasAI2CSV — есть ли в каталоге хотя бы один CSV-файл с данными тикеров.
func hasAI2CSV(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".csv") {
			return true
		}
	}
	return false
}

// runAI2PythonOnce — один прогон main.py; вывод питона строчится в лог с [ai2-py].
func runAI2PythonOnce(ctx context.Context, py, pyDir string, args []string) {
	t0 := time.Now()
	log.Printf("[ai2-py] прогон: %s", strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, py, args...)
	cmd.Dir = pyDir
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	scDone := make(chan struct{})
	go func() {
		defer close(scDone)
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			log.Printf("[ai2-py] %s", sc.Text())
		}
	}()
	err := cmd.Run()
	w.Close()
	<-scDone
	switch {
	case ctx.Err() != nil:
		log.Printf("[ai2-py] прогон прерван: %v", ctx.Err())
	case err != nil:
		log.Printf("[ai2-py] прогон с ошибкой за %s: %v", time.Since(t0).Round(time.Second), err)
	default:
		log.Printf("[ai2-py] прогон готов за %s", time.Since(t0).Round(time.Second))
	}
}

// ensureAI2Venv — находит интерпретатор для ИИ2: готовый .venv или системный
// python 3.11+ (тогда создаёт .venv и ставит зависимости — зеркало run.sh).
func ensureAI2Venv(ctx context.Context, pyDir string) (string, error) {
	for _, rel := range []string{filepath.Join(".venv", "bin", "python"), filepath.Join(".venv", "Scripts", "python.exe")} {
		p := filepath.Join(pyDir, rel)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	sys, err := findSystemPython311()
	if err != nil {
		return "", err
	}
	log.Printf("[ai2-py] создаю .venv и ставлю зависимости (pandas/numpy/scikit-learn; lightgbm/torch/matplotlib — опционально)…")
	if err := runAI2Cmd(ctx, pyDir, sys, "-m", "venv", ".venv"); err != nil {
		return "", fmt.Errorf("создание .venv: %w", err)
	}
	pip := filepath.Join(pyDir, ".venv", "bin", "pip")
	if err := runAI2Cmd(ctx, pyDir, pip, "install", "--quiet", "--disable-pip-version-check", "-r", "requirements.txt"); err != nil {
		log.Printf("[ai2-py] requirements.txt не установился (%v) — ставлю минимальный набор", err)
		if err := runAI2Cmd(ctx, pyDir, pip, "install", "--quiet", "pandas", "numpy", "scipy", "scikit-learn", "joblib"); err != nil {
			return "", fmt.Errorf("pip install: %w", err)
		}
	}
	return filepath.Join(pyDir, ".venv", "bin", "python"), nil
}

// findSystemPython311 — ищет в PATH python 3.11+ (как run.sh: 3.13/3.12/3.11/python3).
func findSystemPython311() (string, error) {
	for _, cand := range []string{"python3.13", "python3.12", "python3.11", "python3"} {
		p, err := exec.LookPath(cand)
		if err != nil {
			continue
		}
		out, err := exec.Command(p, "-c", "import sys; print('%d.%d' % sys.version_info[:2])").Output()
		if err != nil {
			continue
		}
		if major, minor, ok := parsePyVersion(string(out)); ok && major == 3 && minor >= 11 {
			return p, nil
		}
	}
	return "", fmt.Errorf("не найден python 3.11+ в PATH")
}

// parsePyVersion — разбор вывода «major.minor».
func parsePyVersion(s string) (int, int, bool) {
	parts := strings.SplitN(strings.TrimSpace(s), ".", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return major, minor, err1 == nil && err2 == nil
}

// runAI2Cmd — вспомогательная команда подготовки окружения; вывод — в лог.
func runAI2Cmd(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("[ai2-py] %s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return err
}
