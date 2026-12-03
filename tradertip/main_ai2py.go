package main

// Файл main_ai2py.go — автозапуск python-ансамбля ИИ2 (trading_system/) из основной
// программы: фоновая горутина обновляет CSV и периодически запускает main.py. Питон пишет
// predictions.json, движок читает его через AI2 (main_ai2.go) — стратегии
// «ИИ2-модуль»/«ИИ2-прогноз». Ошибки прогона не фатальны: цикл повторится после паузы.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ai2RunLockPath — файл-замок прогона питона: <каталог predictions.json>/py-run.lock.
func ai2RunLockPath(outPath string) string {
	return filepath.Join(filepath.Dir(outPath), "py-run.lock")
}

// Run the exporter before requesting inference. A file-level publication
// timestamp cannot establish which tickers have a new closed candle.
func runAI2PythonLoop(ctx context.Context, pyDir, csvDir, supplementalDir, outPath string, period time.Duration, extraArgs string, export func(), rangeCalendar func() ai2RangeCalendar, closeSource CandleSource) {
	if period <= 0 {
		period = 5 * time.Minute
	}
	// Питону передаём АБСОЛЮТНЫЕ пути: cmd.Dir = pyDir, относительные сломались бы.
	pyDir, _ = filepath.Abs(pyDir)
	csvDir, _ = filepath.Abs(csvDir)
	outPath, _ = filepath.Abs(outPath)
	lockPath := ai2RunLockPath(outPath)

	var py string
	args := append(buildAI2PyArgs(csvDir, outPath, extraArgs), "--follow-closed")
	if supplementalDir != "" {
		supplementalDir, _ = filepath.Abs(supplementalDir)
		args = append(args, "--sandbox-research-dir", supplementalDir, "--sandbox-workers", "6", "--sandbox-reuse-fit")
	}
	rangeEnabled := slices.Contains(args, "--sandbox-range")
	if rangeEnabled && supplementalDir != "" {
		root := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".sandbox.range"
		recoveries := []ai2RangeCloseRecovery{{root: root, csvDir: supplementalDir, source: closeSource, clock: time.Now}}
		if info, err := os.Lstat(filepath.Join(pyDir, "range-evening.json")); err == nil && info.Mode().IsRegular() {
			recoveries = append(recoveries, ai2RangeCloseRecovery{root: root + "-evening", csvDir: supplementalDir, source: closeSource, clock: time.Now})
		}
		update := export
		first := true
		settle := func(days int) {
			for _, journal := range recoveries {
				count, err := settleAI2RangeArchive(ctx, journal.root, supplementalDir, time.Now(), days)
				if err != nil && ctx.Err() == nil {
					log.Printf("[ai2-py] журнал %s требует сверки: %v", filepath.Base(journal.root), err)
				} else if count > 0 {
					log.Printf("[ai2-py] журнал %s: записана сверка %d диапазонов", filepath.Base(journal.root), count)
				}
			}
		}
		export = func() {
			if first {
				first = false
				settle(ai2RangeStartupSettlementDays)
			}
			update()
			settle(ai2RangeSettlementDays)
			if closeSource != nil && rangeCalendar != nil && !rangeCalendar().hasOpenPhase() {
				for i := range recoveries {
					journal := &recoveries[i]
					if count := journal.run(ctx); count > 0 {
						log.Printf("[ai2-py] журнал %s: восстановлены закрытия %d диапазонов по квитанциям брокера", filepath.Base(journal.root), count)
					}
				}
			}
		}
	}
	exportDelay := func(time.Time) time.Duration { return period }
	wallCheck := time.Duration(0)
	if supplementalDir != "" {
		exportDelay = func(now time.Time) time.Duration { return sandboxAI2ExportDelay(now, period) }
		wallCheck = 2 * time.Second
	}
	waitingForCandle := false
	readForecastCalendar := func() (ai2RangeCalendar, bool) {
		if rangeCalendar == nil {
			return ai2RangeCalendar{}, true
		}
		snapshot := rangeCalendar()
		ready := snapshot.readyForPrediction()
		if waiting := !ready; waiting != waitingForCandle {
			waitingForCandle = waiting
			if waiting {
				log.Print("[ai2-py] публикации ожидают закрытую M15 в подтверждённой фазе торгов")
			} else {
				log.Print("[ai2-py] подтверждённая фаза допускает расчёт по закрытой M15")
			}
		}
		return snapshot, ready
	}
	launch := func(lock string, command []string, hasInput func() bool, withRangeCalendar bool) func() bool {
		lastBusyPID := -1
		return func() bool {
			snapshot, ready := readForecastCalendar()
			if !ready || !hasInput() {
				return true
			}
			if py == "" {
				interpreter, err := ensureAI2Venv(ctx, pyDir)
				if err != nil {
					log.Printf("[ai2-py] python-окружение недоступно: %v", err)
					return true
				}
				py = interpreter
				log.Printf("[ai2-py] автозапуск ИИ2 включён: %s main.py (обновление свечей каждые %s)", py, period)
				if snapshot, ready = readForecastCalendar(); !ready {
					return true
				}
			}
			if ctx.Err() != nil {
				return true
			}
			lease, pid, err := ai2TryRunLock(lock)
			if err != nil {
				log.Printf("[ai2-py] замок прогона %s недоступен: %v", filepath.Base(lock), err)
				return false
			}
			if lease == nil {
				if pid != lastBusyPID {
					lastBusyPID = pid
					if pid > 0 {
						log.Printf("[ai2-py] прогон %s уже идёт (PID %d)", filepath.Base(lock), pid)
					} else {
						log.Printf("[ai2-py] прогон %s уже идёт", filepath.Base(lock))
					}
				}
				return false
			}
			lastBusyPID = -1
			var extraEnv []string
			if withRangeCalendar && rangeCalendar != nil {
				if raw, err := json.Marshal(snapshot); err == nil {
					extraEnv = []string{"TRADERTIP_AI2_RANGE_CALENDAR=" + string(raw)}
				}
			}
			go runAI2PythonOnce(py, pyDir, command, lease, extraEnv...)
			return true
		}
	}

	var launchers []func() bool
	if rangeEnabled && supplementalDir != "" {
		// A long ensemble fit can span the next M15. The range needs its
		// own run lock to publish before its target closes.
		rangeArgs := append(slices.Clone(args), "--sandbox-range-only")
		args = slices.DeleteFunc(args, func(arg string) bool { return arg == "--sandbox-range" })
		rangeLock := filepath.Join(filepath.Dir(outPath), "py-range-run.lock")
		launchers = append(launchers, launch(rangeLock, rangeArgs, func() bool { return hasAI2CSV(supplementalDir) }, true))
	}
	launchers = append(launchers, launch(lockPath, args, func() bool {
		return hasAI2CSV(csvDir) || (supplementalDir != "" && hasAI2CSV(supplementalDir))
	}, false))
	runAI2ExportLoop(ctx, exportDelay, 10*time.Second, wallCheck, time.Now, export, launchers...)
}

// A false result means a producer is busy. Retry that producer without
// repeating the broker sweep or restarting producers that already accepted it.
func runAI2ExportLoop(ctx context.Context, exportDelay func(time.Time) time.Duration,
	busyRetry, wallCheck time.Duration, clock func() time.Time, export func(), launchers ...func() bool) {
	nextExport := time.NewTimer(0)
	defer nextExport.Stop()
	resetExport := func(delay time.Duration) {
		if wallCheck > 0 && delay > wallCheck {
			delay = wallCheck
		}
		nextExport.Reset(delay)
	}
	var due time.Time
	var retry <-chan time.Time
	pending := make([]bool, len(launchers))
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-nextExport.C:
			if ctx.Err() != nil {
				return
			}
			if wallCheck > 0 {
				// Some hosts stop their monotonic clock during sleep. Compare the
				// scheduled sweep with wall time soon after the host resumes.
				if remaining := due.Sub(clock().Round(0)); remaining > 0 {
					resetExport(remaining)
					continue
				}
			}
			export()
			now := clock()
			delay := exportDelay(now)
			if wallCheck > 0 {
				due = now.Round(0).Add(delay)
			}
			resetExport(delay)
			for i := range pending {
				pending[i] = true
			}
		case <-retry:
			retry = nil
			if wallCheck > 0 && !clock().Round(0).Before(due) {
				resetExport(0)
				continue
			}
		}
		if ctx.Err() != nil {
			return
		}
		waiting := false
		for i, launch := range launchers {
			if pending[i] && ctx.Err() == nil {
				pending[i] = !launch()
			}
			waiting = waiting || pending[i]
		}
		if waiting && retry == nil {
			retry = time.After(busyRetry)
		} else if !waiting {
			retry = nil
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

// runAI2PythonOnce — один прогон main.py. Прогон НАМЕРЕННО не привязан к контексту
// движка: рестарт основной программы НЕ убивает питон — он дорабатывает и атомарно
// допишет predictions.json (реплей якоря делает уровень прогноза актуальным в любом
// случае). Отсюда два следствия: вывод питона идёт в ФАЙЛ (сломанная труба убила бы
// осиротевший питон), а движковый лог строкится хвост-сканером, пока движок жив;
// Python наследует дескриптор замка при запуске и удерживает его до выхода.
func runAI2PythonOnce(py, pyDir string, args []string, lease *ai2RunLease, extraEnv ...string) {
	defer lease.release()
	t0 := time.Now()
	logPath := strings.TrimSuffix(lease.ownerPath, ".lock") + ".log"
	var startOff int64
	if st, err := os.Stat(logPath); err == nil {
		startOff = st.Size()
	}
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("[ai2-py] лог прогона недоступен (%v) — вывод питона теряется", err)
	}
	if lf != nil {
		defer lf.Close()
	}
	cmd := exec.Command(py, args...)
	cmd.Dir = pyDir
	cmd.Env = append(cmd.Environ(), "OMP_NUM_THREADS=1", "OPENBLAS_NUM_THREADS=1", "VECLIB_MAXIMUM_THREADS=1")
	cmd.Env = append(cmd.Env, extraEnv...)
	ai2DetachChild(cmd)
	ai2InheritRunLease(cmd, lease.file)
	if lf != nil {
		cmd.Stdout, cmd.Stderr = lf, lf
	}
	if err := cmd.Start(); err != nil {
		log.Printf("[ai2-py] прогон не запустился: %v", err)
		return
	}
	if err := lease.writeOwner(cmd.Process.Pid); err != nil {
		log.Printf("[ai2-py] не удалось обновить PID владельца замка: %v", err)
	}
	log.Printf("[ai2-py] прогон запущен (PID %d, переживает рестарт движка; лог %s): %s",
		cmd.Process.Pid, filepath.Base(logPath), strings.Join(args, " "))
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	err = tailAI2RunLog(logPath, startOff, done)
	if err != nil {
		log.Printf("[ai2-py] прогон с ошибкой за %s: %v", time.Since(t0).Round(time.Second), err)
	} else {
		log.Printf("[ai2-py] прогон готов за %s", time.Since(t0).Round(time.Second))
	}
}

// tailAI2RunLog — хвостит файл лога прогона в движковый лог (строки «[ai2-py] …»),
// пока питон пишет; при завершении движка горутина умрёт вместе с процессом, а
// питон продолжит писать в файл уже без нас. При завершении прогона — финальный дочит.
// Результат Wait потребляется один раз и возвращается владельцу прогона.
func tailAI2RunLog(path string, off int64, done <-chan error) error {
	f, err := os.Open(path)
	if err != nil {
		return <-done
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return <-done
	}
	r := bufio.NewReader(f)
	var pend string
	read := func() {
		for {
			chunk, err := r.ReadString('\n')
			pend += chunk
			if i := strings.LastIndex(pend, "\n"); i >= 0 {
				for _, ln := range strings.Split(pend[:i], "\n") {
					if ln != "" {
						log.Printf("[ai2-py] %s", ln)
					}
				}
				pend = pend[i+1:]
			}
			if err != nil {
				return
			}
		}
	}
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			read() // финальный дочит после Wait()
			return err
		case <-tick.C:
			read()
		}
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
