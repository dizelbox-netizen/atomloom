package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestAI2ExportLoopRetriesBusyRunBeforeTheNextExport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	exports, launches := 0, 0
	runAI2ExportLoop(ctx, func() time.Duration { return time.Hour }, time.Millisecond, func() { exports++ }, func() bool {
		launches++
		if launches == 1 {
			return false
		}
		cancel()
		return true
	})
	if exports != 1 || launches != 2 {
		t.Fatalf("expected one export and two launch attempts, got %d and %d", exports, launches)
	}
}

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

// TestAI2RunLock — файл-замок прогона питона (py-run.lock): живой владелец
// блокирует второй прогон, мёртвый (жёстко убитый) — перехватывается, после
// Release замок снова свободен. Так прогон питона переживает рестарт движка
// (питон не привязан к его контексту), а новый движок не плодит дубли.
func TestAI2RunLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "py-run.lock")
	// Живой владелец (наш PID) — захват и отказ в повторном.
	if pid, ok := ai2TryRunLock(path); !ok || pid != os.Getpid() {
		t.Fatalf("свободный замок должен захватываться нашим PID, got %d %v", pid, ok)
	}
	if _, ok := ai2TryRunLock(path); ok {
		t.Fatal("повторный захват живого замка должен отказывать")
	}
	// Чужой живой PID в замке — тоже отказ.
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d %s\n", os.Getpid(), time.Now().Format(time.RFC3339))), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := ai2TryRunLock(path); ok {
		t.Fatal("чужой живой замок должен отказывать")
	}
	// Мёртвый PID — перехват: запускаем и дожидаемся процесс, его PID мёртв.
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Skipf("не удалось запустить тестовый процесс: %v", err)
	}
	dead := cmd.Process.Pid
	if ai2ProcessAlive(dead) {
		t.Skip("PID переработан системой — проверка живости ненадёжна в этом окружении")
	}
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d %s\n", dead, time.Now().Format(time.RFC3339))), 0o644); err != nil {
		t.Fatal(err)
	}
	if pid, ok := ai2TryRunLock(path); !ok {
		t.Fatalf("замок мёртвого PID %d должен перехватываться (got pid=%d ok=%v)", dead, pid, ok)
	}
	// Освобождение: файл удалён, замок снова свободен.
	ai2ReleaseRunLock(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("после Release файла замка быть не должно")
	}
	if _, ok := ai2TryRunLock(path); !ok {
		t.Fatal("после Release замок должен захватываться")
	}
	// Зависший замок (старше ai2RunLockStale) — перехват даже с живым PID.
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d %s\n", os.Getpid(), time.Now().Add(-4*time.Hour).Format(time.RFC3339))), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := ai2TryRunLock(path); !ok {
		t.Fatal("замок старше ai2RunLockStale должен перехватываться")
	}
	ai2ReleaseRunLock(path)
	// Битое содержимое без времени — парсится с нулевым временем; живой PID свежего
	// битого замка всё равно блокирует (сталк-защита от двойного прогона).
	if err := os.WriteFile(path, []byte("9999999999"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pid, at := parseAI2RunLock([]byte("9999999999")); pid == 0 || !at.IsZero() {
		t.Fatalf("битый замок: ожидали PID без времени, got %d %v", pid, at)
	}
	ai2ReleaseRunLock(path)
}
