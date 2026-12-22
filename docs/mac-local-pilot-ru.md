# Первый запуск AtomLoom на Mac

На учебном примере сравним два снимка индекса SQLite. Studio покажет шаги
формулы, установленный Python SDK соберёт задание из той же рабочей области,
а Worker по отдельной команде проверит результат. Подключение к SQLite,
аккаунтам и внешним сервисам не требуется. Это запуск из исходников, не
установщик и не обещание поддержки очереди на Windows.
Команды сборки, установки SDK и запуска Worker проверены на Mac с Apple
Silicon, Go 1.27.2 и Python 3.11.18.

## 1. Соберите CLI и установите SDK без сети

Нужны Go 1.25+, CPython 3.10+ с рабочим `venv`, pip, setuptools 61+ и wheel
в выбранном Python. Зависимости Go уже должны быть в кэше модулей (`GOMODCACHE`);
готовый кэш сборки не требуется.
На новом Mac их нужно подготовить заранее: команды ниже ничего не скачивают.
Запустите их из корня доверенной копии AtomLoom и продолжайте только после
успешной установки. Вместо `python3` можно задать абсолютный путь:
`export PYTHON=/абсолютный/путь/к/python3` в той же оболочке.

```sh
repo=$(pwd -P)
umask 077
pilot=$(mktemp -d "${TMPDIR:-/tmp}/atomloom-pilot.XXXXXXXX")
(
  set -eu
  export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOAUTH=off
  export GOFLAGS=-mod=readonly CGO_ENABLED=0 GOPRIVATE= GONOPROXY=none GONOSUMDB=none
  unset GOOS GOARCH GOEXPERIMENT GOCACHEPROG
  go build -trimpath -buildvcs=false -o "$pilot/atomloom" ./cmd/atomloom
  mkdir "$pilot/src" "$pilot/wheels"
  cp "$repo/python/pyproject.toml" "$repo/python/README.md" "$pilot/src/"
  cp -R "$repo/python/atomloom" "$pilot/src/"
  "${PYTHON:-python3}" -I -m pip --isolated --disable-pip-version-check --no-cache-dir wheel --no-index --no-deps \
    --no-build-isolation --wheel-dir "$pilot/wheels" "$pilot/src"
  "${PYTHON:-python3}" -I -m venv "$pilot/venv"
  "$pilot/venv/bin/python" -I -m pip --isolated --disable-pip-version-check --no-cache-dir install --no-index --no-deps \
    "$pilot"/wheels/atomloom-*.whl
)
```

## 2. Откройте формулу в Studio

Это отдельный, необязательный запуск. Проверьте порт командой
`lsof -nP -iTCP:7071 -sTCP:LISTEN`. Если есть слушатель, не завершайте
его и не меняйте порт: пропустите шаг до освобождения 7071. Если порт
свободен, запустите `"$pilot/atomloom" studio`. Откройте на Mac
[127.0.0.1:7071](http://127.0.0.1:7071/#editor).

Выберите **Перенести формулу вместе со входами → Открыть файл формулы и
входов** и откройте [учебную рабочую область SQLite](../examples/sqlite-index-audit/AtomLoom-Saved-SQLite-Index-Audit-Workspace.json)
из вашей копии репозитория. Нажмите **Инспектировать формулу**: увидите две
проекции индекса и шаг сравнения. Импорт и инспекция ничего не вычисляют.
**Preview** запускает только учебную формулу, не очередь Worker.
Когда закончите, нажмите Ctrl+C в терминале, где запустили свою Studio.

## 3. Подготовьте учебное задание без запуска

Продолжайте в той же оболочке. SDK использует тот же бинарник. Один хеш
закрепляет байты учебной рабочей области, второй — скомпилированный план.
Задание содержит формулу и входные данные: файл создаётся с доступом
только для владельца, его содержимое не выводится.

```sh
"$pilot/venv/bin/python" -IB - "$pilot" "$repo" <<'PY'
import os
from pathlib import Path
import sys
from atomloom import Engine

pilot, repo = map(Path, sys.argv[1:])
engine = Engine(pilot / "atomloom")
workspace = (repo / "examples/sqlite-index-audit"
             / "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json")
plan = "ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d"
job = engine.build_workspace_job(
    workspace,
    expect_workspace="4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4",
    expect_plan=plan, job_id="sqlite-audit-review", max_attempts=1,
)
out = pilot / "sqlite-job.json"
with os.fdopen(os.open(out, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as stream:
    stream.write(job)
assert engine.queue_check_job(out).plan_sha256 == plan
print("Учебное задание проверено. Очередь не открывалась.")
PY
```

## 4. По желанию: выполните одно задание в новой очереди

Следующая команда создаёт очередь в каталоге пилота и явно запускает Worker
один раз. Не подставляйте путь существующей очереди. Результат сверяется
целиком с учебным эталоном: один вариант индекса удалён, один добавлен.

```sh
"$pilot/venv/bin/python" -IB - "$pilot" "$repo" <<'PY'
import json
from pathlib import Path
import subprocess
import sys
from atomloom import Engine

pilot, repo = map(Path, sys.argv[1:])
binary = pilot / "atomloom"
engine = Engine(binary)
store, job = pilot / "sqlite-queue", pilot / "sqlite-job.json"
if store.exists() or store.is_symlink():
    raise SystemExit("Каталог очереди уже существует. Не запускаю Worker.")
pins = engine.queue_check_job(job)
submitted = engine.queue_submit_with_identity(store, job)
assert (submitted.job, submitted.plan_sha256, submitted.task_sha256) == (
    "sqlite-audit-review", pins.plan_sha256, pins.task_sha256,
)
subprocess.run([binary, "queue-run", "--dir", store, "--node", "local-a", "--limit", "1"],
               stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, timeout=20, check=True)
result = engine.queue_result_pinned(
    store, submitted.job, expect_plan=pins.plan_sha256, expect_task=pins.task_sha256,
)
expected = json.loads((repo / "examples/sqlite-index-audit/expected.json").read_bytes())
assert result.result == expected
print("Результат совпал: один вариант индекса удалён, один добавлен.")
PY
```

`queue_result_pinned` вызывает CLI-команду `queue-result-pinned` с обоими
хешами. После остановки своей Studio удалите созданный каталог пилота, если
бинарник, окружение и учебная очередь больше не нужны.
