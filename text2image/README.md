# text2image

Генерация изображения по текстовому описанию на Go. По строке описания создаёт PNG
и сохраняет его в файл или показывает в локальном веб-интерфейсе.

Программа работает в двух режимах генератора:

- **demo** — процедурная «заглушка» на чистом Go (без модели и внешних вызовов).
  Используется по умолчанию, когда модель не задана, и в тестах.
- **local** — настоящий локальный Stable Diffusion через внешний бинарь
  [stable-diffusion.cpp](https://github.com/leejet/stable-diffusion.cpp)
  (умеет Metal-ускорение на Apple Silicon). Требует установленного бинаря `sd` и
  модели в формате GGUF.

## Запуск

```bash
# CLI, демо-режим (без модели)
go run . --prompt "рыжий кот в скафандре летит к луне" --out cat.png

# CLI, реальный Stable Diffusion
go run . --prompt "горный пейзаж на рассвете" --model ./sd.gguf --out peak.png

# Веб-интерфейс на http://127.0.0.1:8080
go run . --web --model ./sd.gguf
```

## Флаги

| Флаг | По умолчанию | Описание |
|------|-------------|----------|
| `--prompt` | — | текстовое описание изображения |
| `--neg` | — | негативный промпт (чего быть не должно) |
| `--out` | из описания | путь для сохранения PNG |
| `--backend` | `auto` | `auto`, `local` или `demo` |
| `--model` | — | путь к GGUF-модели stable-diffusion.cpp |
| `--sd-binary` | `sd` | имя/путь бинаря stable-diffusion.cpp |
| `--width`, `--height` | `512` | размер изображения, px |
| `--steps` | `20` | число шагов диффузии |
| `--seed` | `-1` | зерно случайности (≤0 — случайное) |
| `--cfg` | `7.5` | сила следования промпту (cfg-scale) |
| `--sampler` | — | сэмплер, например `euler_a` |
| `--web` | — | запустить веб-интерфейс |
| `--listen` | `:8080` | адрес HTTP-сервера |
| `--out-dir` | `./outputs` | каталог для картинок в веб-режиме |

## Установка Stable Diffusion (локальный режим)

1. Скачайте бинарь `stable-diffusion.cpp` для вашей ОС (macOS arm64 — со сборкой Metal)
   и положите его в `PATH` или укажите `--sd-binary`.
2. Скачайте модель в формате GGUF. Для Apple Silicon подходят небольшие fp16-модели,
   совместимые со stable-diffusion.cpp (например SD 1.5/2.1 в `.gguf`, ~1–3 ГБ).
3. Запуск: `go run . --prompt "..." --model ./sd.gguf`

Без модели программа работает в демо-режиме и подскажет, как включить локальный SD.

## Проверка

```bash
go build ./...
go vet ./...
go test ./...            # unit-тесты demo-генератора и фабрики
go run . --backend demo --prompt "кот" --out out.png
go run . --backend demo --web   # открыть http://127.0.0.1:8080
```

REST-проверка веб-сервера:

```bash
curl -X POST localhost:8080/api/generate -d '{"prompt":"a cat"}'
# → {"job_id":"job-7"}
curl localhost:8080/api/job/job-7
# → {"id":"job-7","status":"done","path":"...","url":"/outputs/job-7.png","err":""}
```

## Структура

- `backend.go` — интерфейс `Generator`, тип `Prompt`, фабрика `New` (auto/local/demo).
- `local.go` — генератор поверх внешнего бинаря stable-diffusion.cpp.
- `demo.go` — процедурная заглушка (демо-режим, используется в тестах).
- `main.go` — CLI: флаги, выбор генератора, сохранение PNG.
- `web.go` + `webui/index.html` — веб-интерфейс: `POST /api/generate`, статус задачи,
  раздача готовых PNG.
