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

// ai2RunLockStale — замок прогона старше этого срока считается зависшим и
// перехватывается даже при «живом» PID (штатный прогон занимает ~1-1.5 ч).
const ai2RunLockStale = 3 * time.Hour

// ai2RunLockPath — файл-замок прогона питона: <каталог predictions.json>/py-run.lock.
func ai2RunLockPath(outPath string) string {
	return filepath.Join(filepath.Dir(outPath), "py-run.lock")
}

// ai2TryRunLock — атомарный захват замка прогона. Возвращает (PID владельца, удалось ли).
// Замок с ЖИВЫМ PID не даёт стартовать второй прогон параллельно: питон переживает
// рестарт движка (см. runAI2PythonOnce — запуск БЕЗ привязки к контексту), дорабатывает
// и атомарно дописывает predictions.json, а новый движок не плодит дубли. Замок с
// мёртвым PID (жёсткое убийство питона) или старше ai2RunLockStale — перехватывается.
func ai2TryRunLock(path string) (int, bool) {
	if data, err := os.ReadFile(path); err == nil {
		pid, at := parseAI2RunLock(data)
		if pid > 0 && ai2ProcessAlive(pid) && time.Since(at) < ai2RunLockStale {
			return pid, false
		}
		_ = os.Remove(path) // мёртвый/зависший владелец — перехватываем
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, false // проиграли гонку за замок
	}
	fmt.Fprintf(f, "%d %s\n", os.Getpid(), time.Now().Format(time.RFC3339))
	f.Close()
	return os.Getpid(), true
}

// ai2UpdateRunLock — переписать замок PID'ом питон-процесса: дальше замок держит
// именно питон — движок может перезапуститься, а прогон доработает под своим замком.
func ai2UpdateRunLock(path string, pid int) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%d %s\n", pid, time.Now().Format(time.RFC3339))
	f.Close()
}

// ai2ReleaseRunLock — снять замок прогона (по завершении питон-процесса).
func ai2ReleaseRunLock(path string) { _ = os.Remove(path) }

// parseAI2RunLock — PID и время старта из файла замка («PID RFC3339»).
func parseAI2RunLock(data []byte) (int, time.Time) {
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, time.Time{}
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, time.Time{}
	}
	if len(fields) > 1 {
		if at, err := time.Parse(time.RFC3339, fields[1]); err == nil {
			return pid, at
		}
	}
	return pid, time.Time{}
}

// Run the exporter before requesting inference. A file-level publication
// timestamp cannot establish which tickers have a new closed candle.
func runAI2PythonLoop(ctx context.Context, pyDir, csvDir, supplementalDir, outPath string, period time.Duration, extraArgs string, export func(), rangeCalendar func() ai2RangeCalendar) {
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
		update := export
		first := true
		settle := func() {
			count, err := settleAI2RangeArchive(ctx, root, supplementalDir, time.Now())
			if err != nil && ctx.Err() == nil {
				log.Printf("[ai2-py] журнал закрытий требует сверки: %v", err)
			} else if count > 0 {
				log.Printf("[ai2-py] записана сверка %d опубликованных диапазонов", count)
			}
		}
		export = func() {
			if first {
				first = false
				settle()
			}
			update()
			settle()
		}
	}
	exportDelay := func() time.Duration { return period }
	if supplementalDir != "" {
		exportDelay = func() time.Duration { return sandboxAI2ExportDelay(time.Now(), period) }
	}
	lastBusyPID := -1
	runAI2ExportLoop(ctx, exportDelay, 10*time.Second, export, func() bool {
		if !hasAI2CSV(csvDir) && (supplementalDir == "" || !hasAI2CSV(supplementalDir)) {
			return true
		}
		if py == "" {
			ready, err := ensureAI2Venv(ctx, pyDir)
			if err != nil {
				log.Printf("[ai2-py] python-окружение недоступно: %v", err)
				return true
			}
			py = ready
			log.Printf("[ai2-py] автозапуск python-ансамбля включён: %s main.py (обновление свечей каждые %s)", py, period)
		}
		if ctx.Err() != nil {
			return true
		}
		pid, acquired := ai2TryRunLock(lockPath)
		if !acquired {
			if pid != lastBusyPID {
				lastBusyPID = pid
				log.Printf("[ai2-py] прогон питона уже идёт (PID %d)", pid)
			}
			return false
		}
		lastBusyPID = -1
		var extraEnv []string
		if rangeEnabled {
			snapshot := ""
			if rangeCalendar != nil {
				if raw, err := json.Marshal(rangeCalendar()); err == nil {
					snapshot = string(raw)
				}
			}
			extraEnv = []string{"TRADERTIP_AI2_RANGE_CALENDAR=" + snapshot}
		}
		go runAI2PythonOnce(py, pyDir, args, lockPath, extraEnv...)
		return true
	})
}

// A false launch result means an earlier process still holds the run lock.
// Retry the prepared snapshot without another broker sweep.
func runAI2ExportLoop(ctx context.Context, exportDelay func() time.Duration, busyRetry time.Duration, export func(), launch func() bool) {
	nextExport := time.After(0)
	var retry <-chan time.Time
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-nextExport:
			export()
			nextExport = time.After(exportDelay())
		case <-retry:
			retry = nil
		}
		if ctx.Err() != nil {
			return
		}
		if launch() {
			retry = nil
		} else if retry == nil {
			retry = time.After(busyRetry)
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
// замок py-run.lock в начале держит движок, после cmd.Start() — PID питона.
func runAI2PythonOnce(py, pyDir string, args []string, lockPath string, extraEnv ...string) {
	t0 := time.Now()
	logPath := strings.TrimSuffix(lockPath, ".lock") + ".log"
	var startOff int64
	if st, err := os.Stat(logPath); err == nil {
		startOff = st.Size()
	}
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("[ai2-py] лог прогона недоступен (%v) — вывод питона теряется", err)
	}
	cmd := exec.Command(py, args...)
	cmd.Dir = pyDir
	cmd.Env = append(cmd.Environ(), "OMP_NUM_THREADS=1", "OPENBLAS_NUM_THREADS=1", "VECLIB_MAXIMUM_THREADS=1")
	cmd.Env = append(cmd.Env, extraEnv...)
	ai2DetachChild(cmd)
	if lf != nil {
		cmd.Stdout, cmd.Stderr = lf, lf
	}
	if err := cmd.Start(); err != nil {
		log.Printf("[ai2-py] прогон не запустился: %v", err)
		ai2ReleaseRunLock(lockPath)
		if lf != nil {
			lf.Close()
		}
		return
	}
	// Замок теперь держит питон: движок может перезапуститься — прогон доработает,
	// а новый движок увидит живой PID и не стартует второй параллельный прогон.
	ai2UpdateRunLock(lockPath, cmd.Process.Pid)
	log.Printf("[ai2-py] прогон запущен (PID %d, переживает рестарт движка; лог %s): %s",
		cmd.Process.Pid, filepath.Base(logPath), strings.Join(args, " "))
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	err = tailAI2RunLog(logPath, startOff, done)
	if lf != nil {
		lf.Close()
	}
	ai2ReleaseRunLock(lockPath)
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
