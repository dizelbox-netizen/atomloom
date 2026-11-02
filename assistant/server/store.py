import ast
import hashlib
import json
import os
import re
import shutil
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config
from server.schedule import cron_expr_valid, next_run, parse_schedule


# Все read-modify-write операции над файлами состояния (счётчик id, frontmatter
# задач, логи) сериализуются этим локом: без него два одновременных запроса
# (например, claim и уточнение по одной задаче) теряли бы поля друг друга —
# каждый пишет файл ЦЕЛИКОМ, последний побеждает.
_WRITE_LOCK = threading.RLock()


def atomic_write_text(path: Path, text: str) -> None:
    """Запись состояния без риска усечённого файла: сначала tmp-файл в том же
    каталоге, затем атомарный os.replace. Краш посреди записи не оставляет
    обрывок на месте живого файла (образец — settings.write_settings)."""
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    os.replace(tmp, path)


def now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def parse_dt(s: str) -> datetime:
    dt = datetime.fromisoformat(s)
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt


def fmt_dt(dt: datetime) -> str:
    return dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def _today_str() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%d")


def next_task_id() -> str:
    """Сквозная нумерация (T004 24.10): номер задачи больше не сбрасывается на
    новый день. Формат id сохраняем «ГГГГ-ММ-ДД-T<n>» (на нём держатся пути
    файлов и группировка в UI), но <n> — глобальный и продолжается с
    максимального существующего T<n> по всем задачам: даже при потере/порче
    счётчика (task_counter.json) с начала не начинаем."""
    config.META.mkdir(parents=True, exist_ok=True)
    cpath = config.META / "task_counter.json"
    day = _today_str()
    try:
        data = json.loads(cpath.read_text())
    except (OSError, json.JSONDecodeError):
        data = {}
    count = int(data.get("count") or 0)
    if config.TASKS.exists():
        import re
        mx = 0
        for p in config.TASKS.rglob("*.md"):
            m = re.search(r"T(\d+)\.md$", p.name)
            if m:
                n = int(m.group(1))
                if n > mx:
                    mx = n
        if mx > count:
            count = mx
    count += 1
    atomic_write_text(cpath, json.dumps(
        {"day": day, "count": count}, ensure_ascii=False))
    return f"{day}-T{count:03d}"


# --- Дедупликация -------------------------------------------------------

def content_hash(text: str, attachments: list[str] | None = None) -> str:
    norm = " ".join(text.split()).lower()
    parts = [norm] + sorted(attachments or [])
    return hashlib.sha256("\n".join(parts).encode("utf-8")).hexdigest()


def _dupes_path() -> Path:
    config.META.mkdir(parents=True, exist_ok=True)
    return config.META / "dupes.json"


def find_duplicate(text: str, attachments: list[str] | None) -> str | None:
    try:
        data = json.loads(_dupes_path().read_text())
    except (OSError, json.JSONDecodeError):
        return None
    return data.get(content_hash(text, attachments))


def _record_dupe(text: str, attachments: list[str] | None, task_id: str) -> None:
    data = {}
    p = _dupes_path()
    if p.exists():
        try:
            data = json.loads(p.read_text())
        except (json.JSONDecodeError, OSError):
            data = {}
    data[content_hash(text, attachments)] = task_id
    atomic_write_text(p, json.dumps(data, ensure_ascii=False, indent=2))


# --- Frontmatter -----------------------------------------------------------

def _parse_frontmatter(text: str) -> tuple[dict, str]:
    meta: dict = {}
    if not text.startswith("---"):
        return meta, text
    # закрывающий «---» ищем только отдельной строкой: иначе «---» внутри
    # значения (даже в JSON-строке с экранированным \n) разрывает frontmatter
    end = text.find("\n---\n", 3)
    if end == -1:
        return meta, text
    for line in text[3:end].strip().splitlines():
        if ":" not in line:
            continue
        key, _, value = line.partition(":")
        key = key.strip()
        value = value.strip()
        if value.startswith('"') and value.endswith('"'):
            try:
                meta[key] = json.loads(value)
            except json.JSONDecodeError:
                meta[key] = value
        elif value.startswith(("[", "{")):
            try:
                meta[key] = json.loads(value)
            except (json.JSONDecodeError, TypeError):
                meta[key] = value  # не валидный JSON — литерал ниже не поможет
        else:
            try:
                meta[key] = ast.literal_eval(value)
            except (ValueError, SyntaxError):
                meta[key] = value
    body = text[end + 4:].strip()
    return meta, body


def _dump_frontmatter(meta: dict) -> str:
    lines = ["---"]
    for key, value in meta.items():
        if isinstance(value, (list, dict)):
            lines.append(f"{key}: {json.dumps(value, ensure_ascii=False)}")
        elif isinstance(value, bool) or isinstance(value, (int, float)):
            lines.append(f"{key}: {value}")
        else:
            s = str(value)
            # значения, ломающие построчный frontmatter (\n, ": "), пишем JSON-строкой
            if "\n" in s or "\r" in s or ": " in s or s.startswith(("---", "{", '"')):
                lines.append(f"{key}: {json.dumps(s, ensure_ascii=False)}")
            else:
                lines.append(f"{key}: {s}")
    lines.append("---")
    return "\n".join(lines)


def _task_path(task_id: str) -> Path:
    """Путь файла задачи (T046): группировка по каталогам год/месяц/день.

    Дата берётся из префикса id («2026-10-20-T030» → state/tasks/2026/10/20/).
    Не-датированные id (вдруг появятся) остаются плоско в state/tasks/."""
    m = re.match(r"^(\d{4})-(\d{2})-(\d{2})-", task_id)
    if m:
        return config.TASKS / m.group(1) / m.group(2) / m.group(3) / f"{task_id}.md"
    return config.TASKS / f"{task_id}.md"


def _user_text(body: str) -> str:
    """Текст задачи без служебных секций (заголовка, вложений, журнала)."""
    b = body
    if b.startswith("## Что нужно сделать"):
        b = b.split("## Что нужно сделать", 1)[1]
    for marker in ("## Вложения", "## Журнал"):
        if marker in b:
            b = b.split(marker, 1)[0]
    return b.strip()


def _skill_task_text(raw: str) -> str:
    """Тело шаблона навыка (skill.md) — только «Что нужно сделать».

    skill.md начинается с frontmatter (--- ... ---) и служебных секций;
    задаче-экземпляру нужен чистый текст задания, без frontmatter и
    «## Шаги-подсказки»."""
    _, body = _parse_frontmatter(raw)
    if "## Что нужно сделать" in body:
        body = body.split("## Что нужно сделать", 1)[1]
    for marker in ("## Шаги-подсказки", "## Уточнения", "## Вложения", "## Журнал"):
        if marker in body:
            body = body.split(marker, 1)[0]
    return body.strip()


# --- Задачи ---------------------------------------------------------------

def _index_upsert(task: dict | None) -> None:
    """SQLite/WAL-индекс не обязателен для работы очереди; сбой не роняет файл."""
    if not task:
        return
    try:
        from server import search_index
        search_index.upsert_task(task)
    except Exception:
        pass


def create_task(*, text: str, attachments: list[str] | None = None,
                source: str = "web", importance: str = "normal",
                tags: list[str] | None = None, context_links: list[str] | None = None,
                priority: float | None = None,
                schedule: str | None = None,
                interval_s: int | None = None,
                schedule_parent: str | None = None,
                needs: str | list[str] | None = None,
                runner: str | None = None,
                kind: str | None = None,
                skill: str | None = None,
                enabled: bool | None = None,
                run_mode: str | None = None,
                schedule_text: str | None = None,
                duration_min: int | None = None,
                schedule_occurrence: str | None = None,
                skill_inputs: dict | None = None,
                allow_duplicate: bool = False) -> dict:
    text = (text or "").strip()
    if not text:
        raise ValueError("text must not be empty")
    # лок на весь цикл создания: счётчик id read-modify-write (без лока два
    # одновременных POST получали один и тот же id и затирали задачи)
    with _WRITE_LOCK:
        return _create_task_locked(text=text, attachments=attachments,
                                   source=source, importance=importance,
                                   tags=tags, context_links=context_links,
                                   priority=priority, schedule=schedule,
                                   interval_s=interval_s,
                                   schedule_parent=schedule_parent,
                                   needs=needs, runner=runner,
                                   kind=kind, skill=skill,
                                   enabled=enabled, run_mode=run_mode,
                                   schedule_text=schedule_text,
                                   duration_min=duration_min,
                                   schedule_occurrence=schedule_occurrence,
                                   skill_inputs=skill_inputs,
                                   allow_duplicate=allow_duplicate)


def _create_task_locked(*, text, attachments, source, importance, tags,
                        context_links, priority, schedule, interval_s,
                        schedule_parent, needs, runner, kind, skill,
                        enabled, run_mode, schedule_text, duration_min,
                        schedule_occurrence, skill_inputs,
                        allow_duplicate) -> dict:
    if schedule_parent and schedule_occurrence:
        for existing in list_tasks():
            if (existing.get("schedule_parent") == schedule_parent
                    and existing.get("schedule_occurrence") == schedule_occurrence):
                return existing
    if not allow_duplicate:
        duplicates = attachments or []
        dup = find_duplicate(text, duplicates)
        if dup:
            existing = read_task(dup) or {}
            existing["duplicate_of"] = dup
            return existing
    duplicates = attachments or []
    task_id = next_task_id()
    # защита от перезаписи (T004 24.10): next_task_id обычно уходит от коллизий
    # сканом максимума, но битый rglob/ручная правка счётчика — не повод молча
    # затирать существующую задачу
    if _task_path(task_id).exists():
        raise FileExistsError(
            f"задача {task_id} уже существует — счётчик id не трогаем")
    _task_path(task_id).parent.mkdir(parents=True, exist_ok=True)
    created = now_iso()
    meta = {
        "id": task_id,
        "status": "open",
        "priority": float(priority) if priority is not None else 0.0,
        "importance": importance,
        "tags": list(tags or []),
        "context_links": list(context_links or []),
        "attachments": list(attachments or []),
        "source": source,
        "owner": "agent",
        "created": created,
        "updated": created,
        "kind": "skill" if kind == "skill" else "normal",
    }
    # Типизированная задача («навык»): отдельная группа задач с контекстом
    # «как и что работать» и накоплением опыта (state/skills/<slug>/).
    if meta["kind"] == "skill":
        skill_name = skill or skill_slug_from_text(text)
        if skill_name:
            meta["skill"] = skill_name
            ensure_skill(skill_name, context=text)
        else:
            meta["kind"] = "normal"  # не вышло слаг — обычная задача
    # Расписание: повторяющаяся задача (cron) или фоновый процесс (интервал).
    # Такие задачи сразу помечаем scheduled и считаем следующий запуск.
    spec: str | None = None
    if schedule and schedule.strip():
        spec = schedule.strip()
    elif interval_s:
        if interval_s <= 0:
            raise ValueError("interval_s должен быть > 0")
        spec = str(int(interval_s))
    if spec:
        try:
            meta["schedule"] = spec
            meta["schedule_next"] = fmt_dt(next_run(spec, parse_dt(created)))
            meta["status"] = "scheduled"
        except ValueError as e:
            raise ValueError(f"невалидное расписание: {e}")
        if interval_s:
            meta["interval_s"] = int(interval_s)
    elif interval_s:
        meta["interval_s"] = int(interval_s)
    # Навык v2 (T015): включаемость и тип запуска. Расписание — свободный
    # формат: если строка валидна как cron — точный график; иначе по умолчанию
    # раз в сутки, а schedule_text остаётся для валидации ИИ-агентом при
    # срабатывании (владелец: «расписание в свободном формате»).
    if meta.get("kind") == "skill":
        meta["enabled"] = bool(enabled if enabled is not None else True)
        meta["run_mode"] = run_mode if run_mode in ("manual", "schedule") else "manual"
        if duration_min is not None and int(duration_min) > 0:
            meta["duration_min"] = int(duration_min)
        if meta["run_mode"] == "schedule":
            stxt = (schedule_text or "").strip()
            if stxt:
                meta["schedule_text"] = stxt
                try:
                    fmt = stxt if cron_expr_valid(stxt) else "86400"
                    meta["schedule"] = fmt
                    meta["schedule_next"] = fmt_dt(next_run(fmt, parse_dt(created)))
                    meta["status"] = "scheduled"
                except ValueError as e:
                    raise ValueError(f"невалидное расписание навыка: {e}")
    if schedule_parent:
        meta["schedule_parent"] = schedule_parent
    if schedule_occurrence:
        meta["schedule_occurrence"] = str(schedule_occurrence)
    if skill_inputs:
        meta["skill_inputs"] = skill_inputs
    elif interval_s:
        meta["interval_s"] = int(interval_s)
    # Роутинг исполнителя: `needs` — требования к возможностям агента (напр.
    # "mcp"), `runner` — точное имя исполнителя (claude|opencode|codex|engine).
    if needs:
        meta["needs"] = needs if isinstance(needs, list) else str(needs)
    if runner:
        meta["runner"] = str(runner).strip().lower()
    body = f"## Что нужно сделать\n\n{text}\n"
    if attachments:
        body += "\n## Вложения\n" + "\n".join(f"- {a}" for a in attachments) + "\n"
    body += "\n## Журнал\n\n"
    tp = _task_path(task_id)
    # Защита от коллизии id: битый/сброшенный счётчик (task_counter.json)
    # не должен молча перезаписать существующую задачу.
    if tp.exists():
        raise FileExistsError(f"задача {task_id} уже существует — счётчик id разошёлся")
    atomic_write_text(tp, _dump_frontmatter(meta) + "\n" + body)
    _record_dupe(text, duplicates, task_id)
    result = read_task(task_id)
    _index_upsert(result)
    return result


def delete_task(task_id: str) -> dict:
    """Физическое удаление файла системной задачи (по поручению владельца
    22.10: экземпляры системных навыков, например «контроль-очереди», после
    успешного выполнения удаляются, а не копятся в архиве). Файл .md сносится
    вместе с пустым каталогом дня; запись в поисковом индексе чистит
    search_index.remove_task (вызывает роут)."""
    p = _task_path(task_id)
    if not p.exists():
        raise FileNotFoundError(task_id)
    p.unlink(missing_ok=True)
    # подчищаем пустые каталоги дня (2026/10/22), если ничего не осталось
    try:
        d = p.parent
        for _ in range(3):
            d.rmdir()
            d = d.parent
    except OSError:
        pass
    return {"id": task_id, "deleted": True}


def find_task_by_short_id(short_id: str) -> str | None:
    """«T230» → полный id «2026-10-24-T230» (письма с коротким номером в теме)."""
    m = re.fullmatch(r"T(\d{1,4})", short_id or "", re.IGNORECASE)
    if not m:
        return None
    want = int(m.group(1))
    for p in TASKS.rglob("*.md"):
        mm = re.search(r"T(\d+)\.md$", p.name)
        if mm and int(mm.group(1)) == want:
            return p.stem
    return None


def read_task(task_id: str) -> dict | None:
    p = _task_path(task_id)
    if not p.exists():
        return None
    meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
    text = _user_text(body)
    # body/text — текст задачи без служебных секций; notes — уточнения
    # (отдельным полем, чтобы движок добавил их в контекст при решении).
    meta["body"] = text
    meta["text"] = text
    meta["notes"] = _parse_notes(body)
    meta["plan"] = _parse_plan(body)
    # задача без статуса — активная (по поручению владельца 22.10)
    if not meta.get("status"):
        meta["status"] = "open"
    return meta


def list_tasks(status: str | None = None, tag: str | None = None,
               q: str | None = None) -> list[dict]:
    if not config.TASKS.exists():
        return []
    result = []
    for p in sorted(config.TASKS.rglob("*.md")):
        try:
            meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        except (FileNotFoundError, PermissionError, IsADirectoryError):
            # файл удалён/недоступен между rglob и чтением (гонка архивации
            # или чистки): 25.10 — FileNotFoundError T093.md ронял list_tasks
            # целиком (next/health/UI). Тихо пропускаем пропавший файл.
            continue
        text = _user_text(body)
        meta["body"] = text
        meta["text"] = text
        meta["notes"] = _parse_notes(body)
        meta["plan"] = _parse_plan(body)
        # T300: файл задачи без frontmatter (затёрт журнальной строкой либо
        # осиротевший плоский дубликат старой раскладки) не должен попадать
        # в список безличной записью без id/tags — такая запись роняла фильтр
        # «Ждёт решения» в UI. Канонический путь файла — каталог даты (T046):
        # плоский дубликат без id пропускаем, на каноническом пути id = имя файла.
        if not meta.get("id"):
            if _task_path(p.stem) != p:
                continue
            meta["id"] = p.stem
        # задача без статуса — активная (по поручению владельца 22.10): она
        # обязана либо решаться, либо ждать деятельности, «вне статусов» не бывает
        if not meta.get("status"):
            meta["status"] = "open"
        if status and meta.get("status") != status:
            continue
        tags = meta.get("tags") or []
        if tag and tag not in tags:
            continue
        if q:
            hay = (meta.get("text") or "").lower() + " " + " ".join(tags).lower()
            if q.lower() not in hay:
                continue
        result.append(meta)
    # очередь задач идёт по приоритету (next берёт первую); порядок
    # «по времени обновления» для UI применяется в /api/tasks (main.py)
    result.sort(
        key=lambda t: (float(t.get("priority") or 0.0), t.get("created", "")),
        reverse=True,
    )
    return result


def update_task(task_id: str, **fields) -> dict:
    p = _task_path(task_id)
    if not p.exists():
        raise KeyError(task_id)
    with _WRITE_LOCK:
        text = p.read_text(encoding="utf-8")
        meta, body = _parse_frontmatter(text)
        # Архив: запоминаем прежний статус, чтобы «вернуть из архива»
        # восстановил его, а не кидал готовую задачу обратно в очередь.
        if fields.get("status") == "archived" and meta.get("status") != "archived":
            meta["archived_from"] = meta.get("status") or "open"
        for key, value in fields.items():
            if key in ("id", "created"):
                continue
            # «↩ Вернуть из архива» (status=open) — восстанавливаем прежний
            # статус задачи (done остаётся done, открытая остаётся открытой).
            if key == "status" and value == "open" and meta.get("status") == "archived":
                value = meta.pop("archived_from", "open")
            # откровенный None очищает поле (не пишем литерал «None»)
            if value is None:
                meta.pop(key, None)
            else:
                meta[key] = value
        meta["updated"] = now_iso()
        atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body)
        result = read_task(task_id)
        _index_upsert(result)
        return result


def recalc_skill(task_id: str) -> dict:
    """Пересчёт параметров навыка (kind=skill) и его расписания после правки
    через PATCH — по тем же правилам, что применяет create_task (T015):
      · run_mode: manual | schedule, enabled — включён/выключен;
      · schedule_text в свободном формате: валидный cron — точный график,
        иначе «раз в сутки»; расписание активно только при run_mode=schedule.
    Возвращает обновлённую задачу."""
    t = read_task(task_id)
    if not t or t.get("kind") != "skill":
        return t
    mode = t.get("run_mode") if t.get("run_mode") in ("manual", "schedule") else "manual"
    fields: dict[str, object] = {"run_mode": mode}
    try:
        dm = int(t.get("duration_min") or 0)
        if dm > 0:
            fields["duration_min"] = dm
    except (TypeError, ValueError):
        pass
    # срок действия и фоновый интервал (T049)
    for k in ("until", "update_interval_min"):
        if t.get(k):
            fields[k] = t[k]
    # архивированный навык не «разархивируется» при сохранении параметров
    # (кнопка «В архив» держит статус, пока владелец не вернёт сам)
    archived = t.get("status") == "archived"
    stxt = (t.get("schedule_text") or "").strip()
    if mode == "schedule" and stxt and not archived:
        fields["schedule_text"] = stxt
        try:
            fmt = stxt if cron_expr_valid(stxt) else "86400"
            fields["schedule"] = fmt
            fields["schedule_next"] = fmt_dt(next_run(fmt, parse_dt(now_iso())))
            fields["status"] = "scheduled"
        except ValueError:
            fields["status"] = "open"
            fields["schedule"] = None
            fields["schedule_next"] = None
    else:
        # нет cron-текста, но задан интервал обновления (фоновый процесс) —
        # периодичность = update_interval_min
        try:
            uim = int(t.get("update_interval_min") or 0)
        except (TypeError, ValueError):
            uim = 0
        if mode == "schedule" and uim > 0 and not archived:
            fields["schedule"] = str(uim * 60)
            fields["schedule_next"] = fmt_dt(next_run(fields["schedule"],
                                                      parse_dt(now_iso())))
            if t.get("status") not in ("done", "blocked", "dropped"):
                fields["status"] = "scheduled"
        else:
            # ручной режим или нет расписания — планирование снимаем, статус НЕ
            # трогаем (неожиданно не возвращаем выполненный навык в очередь)
            fields["schedule"] = None
            fields["schedule_next"] = None
    return update_task(task_id, **fields)


NOTES_MARKER = "## Уточнения"


def _parse_notes(body: str) -> list[str]:
    """Строки уточнений из секции «## Уточнения» (тело задачи, не frontmatter).

    Уточнение может быть многострочным (переносы строк в тексте). Раньше
    каждая строка считалась отдельным уточнением, и одно сообщение с
    переносами превращалось в несколько — читаем продолжения как часть
    того же уточнения:
      · строка с отступом 2 пробела — продолжение (так пишет append_note);
      · строка без «- » в начале — тоже продолжение (старые файлы, где
        перенос уже разбил уточнение на строки).
    Заголовок секции «## …» — только в колонке 0 (иначе сломал бы уточнение
    с переносом внутри, у которого заголовок пишется с отступом)."""
    if NOTES_MARKER not in body:
        return []
    _, rest = body.split(NOTES_MARKER, 1)
    out: list[str] = []
    for raw in rest.splitlines():
        if raw.startswith("## "):
            break
        if raw.startswith("- "):
            out.append(raw[2:].strip())
        elif raw.startswith("  "):  # отступ — continuation многострочного
            if out:
                out[-1] = out[-1] + "\n" + raw[2:]
            else:
                out.append(raw.strip())
        elif not raw.strip():
            continue  # пустая строка-разделитель между уточнениями
        elif out:  # старый формат: строка без маркера — продолжение
            out[-1] = out[-1] + "\n" + raw
        else:
            out.append(raw.strip())
    return out


def _fmt_note(note: str) -> str:
    """Одно уточнение как элементы секции: первая строка с маркером «- »,
    последующие — с отступом 2 пробела (так _parse_notes соберёт их обратно
    в одно сообщение, а не в отдельные уточнения на каждую строку)."""
    lines = note.split("\n")
    return "- " + lines[0] + "".join("\n  " + line for line in lines[1:])


def _strip_notes(body: str) -> str:
    """Убирает секцию «## Уточнения» (пересобираем её целиком при добавлении)."""
    import re
    if NOTES_MARKER not in body:
        return body
    return re.sub(r"\n## Уточнения\n.*?(?=\n## |\Z)", "", body, flags=re.S).rstrip() + "\n"


def append_note(task_id: str, text: str,
                attachments: list[str] | None = None,
                registry_tag: str | None = None) -> dict:
    """Дописывает уточнение/комментарий в задачу (секция «## Уточнения» в теле).
    Тело задачи — контекст для движка: при пере-решении он увидит уточнение.
    Накопленные уточнения сохраняются (добавляем к секции, не заменяя).
    attachments — вложенные файлы: добавляются в список вложений задачи и
    упоминаются в самой уточнении.
    registry_tag — режим «обновляемой заметки»: предыдущая заметка с тем же
    тегом ([registry:<tag>]) ЗАМЕНЯЕТСЯ новой, а не дублируется. Для живых
    реестров (дежурство OMS): одна заметка-реестр на задачу, всегда свежая."""
    p = _task_path(task_id)
    if not p.exists():
        raise KeyError(task_id)
    with _WRITE_LOCK:
        raw = p.read_text(encoding="utf-8")
        meta, body = _parse_frontmatter(raw)
        existing = _parse_notes(body)
        body = _strip_notes(body)
        att = [a for a in (attachments or []) if a]
        # уточнение — ОДНО сообщение: переносы строк сохраняем как есть —
        # _fmt_note пишет продолжения с отступом 2 пробела, _parse_notes
        # собирает их обратно в одно уточнение. Раньше переносы сворачивались
        # в « ⏎ », и многострочные отчёты (markdown-таблицы) в чате задачи
        # превращались в нечитаемую кашу. Старую свёртку в уже накопленных
        # уточнениях разворачиваем обратно в переносы.
        text = text.replace("\r\n", "\n").replace("\r", "\n").strip()
        existing = [re.sub(r"\s*⏎\s*", "\n", n) for n in existing]
        if registry_tag:
            # заметка-реестр: старую с этим тегом убираем, новую добавляем в конец
            marker = f"[registry:{registry_tag}]"
            existing = [n for n in existing if marker not in n]
            text = text + "\n\n" + marker
        note = f"{now_iso()}: {text}"
        if att:
            note += " 📎 " + ", ".join(att)
            meta["attachments"] = sorted(
                set((meta.get("attachments") or []) + att))
        notes = existing + [note]
        section = "\n" + NOTES_MARKER + "\n" + "\n".join(
            _fmt_note(n) for n in notes) + "\n"
        journal = "\n## Журнал\n"
        if journal in body:
            body = body.replace(journal, section + "\n" + journal, 1)
        else:
            body = body.rstrip() + section
        meta["updated"] = now_iso()
        atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body.rstrip() + "\n")
        return read_task(task_id)


def delete_note(task_id: str, index: int) -> dict:
    """Удаляет уточнение по индексу (порядок как в GET /api/tasks/<id>)."""
    p = _task_path(task_id)
    if not p.exists():
        raise KeyError(task_id)
    with _WRITE_LOCK:
        raw = p.read_text(encoding="utf-8")
        meta, body = _parse_frontmatter(raw)
        existing = _parse_notes(body)
        if index < 0 or index >= len(existing):
            raise IndexError(index)
        existing = [n for i, n in enumerate(existing) if i != index]
        body = _strip_notes(body)
        section = ""
        if existing:
            section = "\n" + NOTES_MARKER + "\n" + "\n".join(
                _fmt_note(n) for n in existing) + "\n"
        journal = "\n## Журнал\n"
        if journal in body:
            body = body.replace(journal, section + "\n" + journal, 1)
        else:
            body = body.rstrip() + section
        meta["updated"] = now_iso()
        atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body.rstrip() + "\n")
    return read_task(task_id)


# --- План задачи (чек-лист агента) -------------------------------------------

PLAN_MARKER = "## План"


def _parse_plan(body: str) -> list[dict]:
    """Дерево пунктов плана из секции «## План» (тело задачи).

    Формат в файле — чекбоксы markdown:
      - [ ] текст пункта
      - [x] выполненный пункт
      - [ ] вложенный пункт (отступ 2 пробела на каждый уровень)
    Возвращает список узлов {text, done, children: [...]}."""
    if PLAN_MARKER not in body:
        return []
    _, rest = body.split(PLAN_MARKER, 1)
    entries: list[tuple[int, str, bool]] = []
    for raw in rest.splitlines():
        if raw.startswith("## "):
            break
        m = re.match(r"^(\s*)- \[( |x|X)\] (.*)$", raw)
        if not m:
            continue  # пустые строки и мусор между пунктами пропускаем
        indent = len(m.group(1).expandtabs(2))
        entries.append((indent // 2, m.group(3).strip(), m.group(2).lower() == "x"))
    return _parse_plan_entries(entries, -1)


def _parse_plan_entries(entries: list[tuple[int, str, bool]], base: int) -> list[dict]:
    """Рекурсия разбора вложенности: собирает цепочку пунктов с уровнем > base;
    строки с бо́льшим уровнем уходят в children своего родителя."""
    out: list[dict] = []
    i = 0
    while i < len(entries):
        lvl, text, done = entries[i]
        if lvl <= base:
            i += 1
            continue
        node = {"text": text, "done": done, "children": []}
        i += 1
        child_entries = []
        while i < len(entries) and entries[i][0] > lvl:
            child_entries.append(entries[i])
            i += 1
        node["children"] = _parse_plan_entries(child_entries, lvl)
        out.append(node)
    return out


def _normalize_plan(items: list, depth: int = 0) -> list[dict]:
    """Приводит присланный JSON-план к каноническому виду дерева
    {text, done, children} (принимает и плоский список строк)."""
    out: list[dict] = []
    for it in items or []:
        if isinstance(it, str):
            node = {"text": it, "done": False, "children": []}
        elif isinstance(it, dict):
            kids = it.get("children") or []
            node = {"text": str(it.get("text") or "").strip(),
                    "done": bool(it.get("done")),
                    "children": _normalize_plan(kids, depth + 1)}
        else:
            continue
        if not node["text"] and not node["children"]:
            continue
        out.append(node)
    return out


def _fmt_plan(items: list[dict]) -> str:
    """Дерево плана обратно в текст секции (чекбоксы, отступ 2 пробела/уровень)."""
    lines: list[str] = []
    def walk(nodes: list[dict], lvl: int) -> None:
        for n in nodes:
            mark = "x" if n.get("done") else " "
            lines.append("  " * lvl + f"- [{mark}] {n['text']}")
            walk(n.get("children") or [], lvl + 1)
    walk(items, 0)
    return "\n".join(lines)


def _strip_plan(body: str) -> str:
    """Убирает секцию «## План» (пересобираем её целиком при записи)."""
    if PLAN_MARKER not in body:
        return body
    return re.sub(r"\n## План\n.*?(?=\n## |\Z)", "", body, flags=re.S).rstrip() + "\n"


def _insert_plan_section(body: str, section: str) -> str:
    """Вставляет секцию «## План» в тело задачи — сразу после описания,
    перед первой служебной секцией (Уточнения/Журнал пишутся ПОСЛЕ описания,
    append_note вставляет Уточнения перед первым «## Журнал» — план на конце
    тела оказался бы за журналом). Нет служебных секций — план в конец."""
    m = re.search(r"\n## ", body)
    if not m:
        return body.rstrip() + section
    pos = m.start()
    return body[:pos] + section + body[pos:]


def set_plan(task_id: str, items: list) -> dict:
    """Полностью заменяет план задачи (дерево пунктов). План живёт в теле
    задачи (секция «## План») — пере-решающий агент увидит его в контексте."""
    p = _task_path(task_id)
    if not p.exists():
        raise KeyError(task_id)
    norm = _normalize_plan(items)
    with _WRITE_LOCK:
        raw = p.read_text(encoding="utf-8")
        meta, body = _parse_frontmatter(raw)
        body = _strip_plan(body)
        section = ""
        if norm:
            section = "\n" + PLAN_MARKER + "\n" + _fmt_plan(norm) + "\n"
        body = _insert_plan_section(body, section)
        meta["updated"] = now_iso()
        atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body.rstrip() + "\n")
    return read_task(task_id)


def toggle_plan(task_id: str, path: list[int], done: bool) -> dict:
    """Отмечает пункт плана выполненным/невыполненным по пути индексов
    [2, 0, 1] = 3-й пункт верхнего уровня → 1-й вложенный → 2-й глубже."""
    p = _task_path(task_id)
    if not p.exists():
        raise KeyError(task_id)
    with _WRITE_LOCK:
        raw = p.read_text(encoding="utf-8")
        meta, body = _parse_frontmatter(raw)
        tree = _parse_plan(body)
        node = tree
        cur = None
        for idx in path:
            if not isinstance(idx, int) or idx < 0 or idx >= len(node):
                raise IndexError(path)
            cur = node[idx]
            node = cur["children"]
        if cur is None:
            raise IndexError(path)
        cur["done"] = bool(done)
        body = _strip_plan(body)
        section = "\n" + PLAN_MARKER + "\n" + _fmt_plan(tree) + "\n"
        body = _insert_plan_section(body, section)
        meta["updated"] = now_iso()
        atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body.rstrip() + "\n")
    return read_task(task_id)


# --- Типизированные задачи (навыки) -----------------------------------------

def _safe_slug(name: str) -> str:
    """Безопасное имя навыка: только буквы/цифры/дефис (он же имя папки)."""
    slug = re.sub(r"[^\wа-яё0-9]+", "-", str(name).strip().lower())
    slug = re.sub(r"[-_]+", "-", slug).strip("-")
    return slug[:60] or "skill"


def skill_slug_from_text(text: str) -> str:
    """Имя навыка из текста задачи, если владелец не задал name явно."""
    first = text.splitlines()[0].strip()
    return _safe_slug(first)


def _skill_dir(name: str) -> Path:
    slug = _safe_slug(name)
    base = config.SKILLS.resolve()
    d = (base / slug).resolve()
    if d.parent != base:
        raise ValueError("wrong skill name")
    return d


def _version_skill(skill_p: Path) -> None:
    """Снапшот шаблона перед правкой: история изменений skill.md."""
    versions = skill_p.parent / "versions"
    versions.mkdir(parents=True, exist_ok=True)
    stamp = now_iso().replace(":", "").replace("-", "")
    atomic_write_text(versions / f"{stamp}-skill.md",
                      skill_p.read_text(encoding="utf-8"))


def ensure_skill(name: str, *, context: str | None = None) -> dict:
    """Создаёт каркас навыка-шаблона (T030), если его ещё нет.

    skill.md — шаблон задачи (frontmatter: enabled, run_mode, schedule_text,
    runner, needs, importance… + тело «что нужно сделать»); experience.md —
    накопленный опыт решений; scripts/ — рабочий каталог для скриптов,
    описаний и алгоритмов агента."""
    d = _skill_dir(name)
    slug = d.name
    skill_p = d / "skill.md"
    exp_p = d / "experience.md"
    scripts_d = d / "scripts"
    if not skill_p.exists():
        d.mkdir(parents=True, exist_ok=True)
        title = slug.replace("-", " ").strip().title()
        ctx = (context or "").strip()
        # Шаблон задачи: frontmatter с настройками запуска + тело — что делать
        meta = {
            "name": slug,
            "title": title,
            "enabled": True,
            "run_mode": "manual",
            "inputs": [],
            "success_criteria": [],
            "max_concurrent": 1,
            "misfire_policy": "skip",
            "created": now_iso(),
        }
        body = f"## Что нужно сделать\n\n{ctx}\n"
        body += "\n## Шаги-подсказки\n\n(заполняются из опыта)\n"
        atomic_write_text(skill_p, _dump_frontmatter(meta) + "\n" + body)
    if not exp_p.exists():
        d.mkdir(parents=True, exist_ok=True)
        atomic_write_text(exp_p, "# Опыт решения типизированной задачи\n\n")
    if not scripts_d.exists():
        d.mkdir(parents=True, exist_ok=True)
        scripts_d.mkdir(exist_ok=True)
        atomic_write_text(scripts_d / "README.md",
            "# Скрипты и алгоритмы навыка\n\n"
            "Сюда ИИ-агент складывает готовые скрипты, описания, алгоритмы\n"
            "и накопленные значения, накопленные при решении задач этого навыка.\n")
    _invalidate_due_skills_cache()
    return read_skill(slug)


def append_experience(skill: str, task_id: str, text: str) -> dict | None:
    """Дописывает запись в опыт навыка: '- <now> (<task_id>): <text>'.
    Так решения типизированных задач накапливаются и следующие запуски
    идут уже с опытом (агент читает experience.md перед решением)."""
    if not (text or "").strip():
        return read_skill(skill)
    ensure_skill(skill)
    exp_p = _skill_dir(skill) / "experience.md"
    entry = f"- {now_iso()} ({task_id}): {text.strip()}"
    with exp_p.open("a", encoding="utf-8") as f:
        f.write(entry + "\n")
    return read_skill(skill)


def _skill_input_definitions(definitions) -> dict[str, dict]:
    definitions = definitions or []
    if not isinstance(definitions, list) or len(definitions) > 20:
        raise ValueError("skill inputs must be a list of at most 20 fields")
    by_name: dict[str, dict] = {}
    for item in definitions:
        if not isinstance(item, dict):
            raise ValueError("each skill input must be an object")
        field_name = str(item.get("name") or "").strip()
        if not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,63}", field_name):
            raise ValueError(f"invalid skill input name: {field_name!r}")
        if field_name in by_name:
            raise ValueError(f"duplicate skill input: {field_name}")
        field_type = str(item.get("type") or "string")
        if field_type not in ("string", "number", "integer", "boolean"):
            raise ValueError(f"unsupported input type for {field_name}")
        by_name[field_name] = {**item, "name": field_name, "type": field_type}
    return by_name


def _validated_skill_inputs(meta: dict, supplied: dict | None) -> dict:
    if supplied is None:
        supplied = {}
    if not isinstance(supplied, dict):
        raise ValueError("inputs must be an object")
    by_name = _skill_input_definitions(meta.get("inputs"))
    unknown = set(supplied) - set(by_name)
    if unknown:
        raise ValueError("unknown skill input(s): " + ", ".join(sorted(unknown)))
    values: dict = {}
    for field_name, definition in by_name.items():
        value = supplied.get(field_name, definition.get("default"))
        if value is None:
            if definition.get("required"):
                raise ValueError(f"missing required skill input: {field_name}")
            continue
        field_type = definition["type"]
        valid = (
            isinstance(value, str) if field_type == "string" else
            isinstance(value, bool) if field_type == "boolean" else
            isinstance(value, int) and not isinstance(value, bool) if field_type == "integer" else
            isinstance(value, (int, float)) and not isinstance(value, bool)
        )
        if not valid:
            raise ValueError(f"skill input {field_name} must be {field_type}")
        if isinstance(value, str) and len(value) > 4000:
            raise ValueError(f"skill input {field_name} exceeds 4000 characters")
        values[field_name] = value
    return values


def find_scheduled_occurrence(parent: str, occurrence: str) -> dict | None:
    return next((t for t in list_tasks()
                 if t.get("schedule_parent") == parent
                 and t.get("schedule_occurrence") == occurrence), None)


def preview_skill(name: str, inputs: dict | None = None) -> dict | None:
    if not re.fullmatch(r"[a-zа-яё0-9-]+", str(name).strip()):
        return None
    slug = _safe_slug(name)
    skill_p = _skill_dir(slug) / "skill.md"
    if not skill_p.exists():
        return None
    meta, body = _parse_frontmatter(skill_p.read_text(encoding="utf-8"))
    values = _validated_skill_inputs(meta, inputs)
    text = _skill_task_text(body)
    if values:
        text += "\n\n## Параметры запуска\n\n```json\n" + \
            json.dumps(values, ensure_ascii=False, indent=2) + "\n```"
    criteria = meta.get("success_criteria") or []
    if criteria:
        text += "\n\n## Критерии готовности\n\n" + "\n".join(
            f"- {item}" for item in criteria)
    return {"name": slug, "text": text, "inputs": values,
            "success_criteria": criteria}


def run_skill(name: str, *, inputs: dict | None = None,
              schedule_occurrence: str | None = None,
              trigger: str = "manual") -> dict | None:
    """Создаёт экземпляр задачи из шаблона навыка (T030).

    Шаблон хранит текст задачи, расписание (schedule_text) и параметры в
    frontmatter файла skill.md; по запуску (вручную или по расписанию) из
    него создаётся НОВАЯ задача (status=open, source=skill, skill=<name>),
    которую агент решает штатно в текущих процессах. Опыт и рабочие файлы
    (скрипты, алгоритмы, значения) накапливаются в каталоге навыка
    state/skills/<name>/ и подставляются агенту при решении."""
    if not re.fullmatch(r"[a-zа-яё0-9-]+", str(name).strip()):
        return None
    slug = _safe_slug(name)
    d = _skill_dir(slug)
    skill_p = d / "skill.md"
    if not skill_p.exists():
        return None
    meta, _ = _parse_frontmatter(skill_p.read_text(encoding="utf-8"))
    schedule_parent = f"skill:{slug}" if schedule_occurrence else None
    if schedule_parent and schedule_occurrence:
        existing = find_scheduled_occurrence(schedule_parent, schedule_occurrence)
        if existing:
            return existing
    prepared = preview_skill(slug, inputs)
    if not prepared:
        return None
    text = prepared["text"]
    if not text:
        return None
    max_concurrent = max(1, int(meta.get("max_concurrent") or 1))
    outstanding = [t for t in list_tasks()
                   if t.get("skill") == slug
                   and t.get("status") in ("open", "in_progress")]
    if len(outstanding) >= max_concurrent:
        if trigger == "schedule" and meta.get("misfire_policy", "skip") == "skip":
            return None
        if trigger == "manual":
            raise ValueError(f"skill already has {len(outstanding)} active task(s)")
    # Текст экземпляра: шаблон + ссылка на рабочий каталог навыка, где лежат
    # скрипты/опыт/накопленные значения — агент читает их перед решением.
    run_text = f"{text}\n\nНавык: {slug} (каталог state/skills/{slug}/ — " \
               f"skill.md, experience.md, скрипты и накопленные значения)."
    # runner/needs из шаблона прокидываем на экземпляр
    runner = meta.get("runner") if meta.get("runner") else None
    needs = meta.get("needs") if meta.get("needs") else None
    importance = meta.get("importance") if meta.get("importance") else "normal"
    t = create_task(
        text=run_text,
        source="skill",
        importance=importance,
        priority=meta.get("priority") if meta.get("priority") is not None else None,
        tags=meta.get("tags") or None,
        context_links=meta.get("context_links") or None,
        needs=needs,
        runner=runner,
        kind="normal",
        schedule_parent=schedule_parent,
        schedule_occurrence=schedule_occurrence,
        skill_inputs=prepared["inputs"] or None,
        allow_duplicate=True,
    )
    # привязываем экземпляр к навыку — для накопления опыта в release и UI
    t = update_task(t["id"], skill=slug)
    # галочка «результат на e-mail» из шаблона (T237 24.10): после done
    # экземпляра результат уходит письмом получателям из настроек
    if meta.get("email_result"):
        t = update_task(t["id"], email_result=True)
    append_experience(slug, t["id"], "запуск экземпляра задачи")
    runs_p = d / "runs.jsonl"
    row = {"at": now_iso(), "task_id": t["id"], "trigger": trigger,
           "schedule_occurrence": schedule_occurrence}
    try:
        with runs_p.open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass
    return t


# --- Редактирование шаблона навыка -------------------------------------------

def _as_int_or_0(v, name: str) -> int:
    """Строгое целое (допустима строка из формы); 0 = снять параметр."""
    try:
        return int(str(v).strip())
    except (TypeError, ValueError) as e:
        raise ValueError(f"{name}: целое число (минуты)") from e


def _parse_user_dt(s: str) -> datetime:
    """Дата/время от владельца: ГГГГ-ММ-ДД [ЧЧ:ММ], ДД.ММ.ГГГГ [ЧЧ:ММ] или ISO.
    Наивное время считается локальным (машина владельца)."""
    s = str(s).strip()
    for f in ("%Y-%m-%dT%H:%M", "%Y-%m-%d %H:%M", "%Y-%m-%d",
              "%d.%m.%Y %H:%M", "%d.%m.%Y"):
        try:
            d = datetime.strptime(s, f)
            if d.tzinfo is None:
                d = d.astimezone()
            return d
        except ValueError:
            continue
    return parse_dt(s)


def skill_active_until(s: dict) -> datetime | None:
    """Окончание срока действия навыка (T049): until, либо
    создание + duration_min. None — бессрочно."""
    if s.get("until"):
        try:
            return parse_dt(s["until"])
        except (ValueError, TypeError):
            return None
    dm = s.get("duration_min")
    if not dm:
        return None
    base = None
    if s.get("created"):
        try:
            base = parse_dt(s["created"])
        except (ValueError, TypeError):
            base = None
    if base is None:
        try:
            p = _skill_dir(s["name"]) / "skill.md"
            base = datetime.fromtimestamp(p.stat().st_mtime, tz=timezone.utc)
        except OSError:
            return None
    try:
        return base + timedelta(minutes=int(dm))
    except (TypeError, ValueError):
        return None

def update_skill(name: str, *, title: str | None = None,
                 text: str | None = None,
                 enabled: bool | None = None,
                 run_mode: str | None = None,
                 schedule_text: str | None = None,
                 importance: str | None = None,
                 priority: float | None = None,
                 tags: list[str] | None = None,
                 context_links: list[str] | None = None,
                 runner: str | None = None,
                 needs: str | list[str] | None = None,
                 duration_min: int | str | None = None,
                 until: str | None = None,
                 update_interval_min: int | str | None = None,
                 email_result: bool | None = None,
                 inputs: list[dict] | None = None,
                 success_criteria: list[str] | None = None,
                 max_concurrent: int | str | None = None,
                 misfire_policy: str | None = None) -> dict | None:
    """Редактирует шаблон навыка (skill.md, T030): тело задачи и настройки
    запуска (enabled/run_mode/schedule_text/…). Настройки хранятся во
    frontmatter skill.md и применяются при каждом создании экземпляра.

    Срок действия (T049):
      · duration_min — сколько должен выполняться навык (минут от создания);
      · until — «до скольки времени» (явная дата/время окончания);
      · update_interval_min — интервал обновления фонового процесса (мин):
        при run_mode=schedule без schedule_text задаёт периодичность запусков."""
    if not re.fullmatch(r"[a-zа-яё0-9-]+", str(name).strip()):
        return None
    slug = _safe_slug(name)
    d = _skill_dir(slug)
    skill_p = d / "skill.md"
    if not skill_p.exists():
        return None
    _version_skill(skill_p)
    with _WRITE_LOCK:
        meta, body = _parse_frontmatter(skill_p.read_text(encoding="utf-8"))
        if title is not None:
            meta["title"] = str(title).strip()
        if enabled is not None:
            meta["enabled"] = bool(enabled)
        if run_mode is not None:
            if run_mode not in ("manual", "schedule"):
                raise ValueError("run_mode: manual|schedule")
            meta["run_mode"] = run_mode
        if schedule_text is not None:
            stxt = str(schedule_text).strip()
            if stxt:
                # свободный ввод: cron (5 полей), интервал в секундах или
                # словами («каждый день в 10:00») — канон для планировщика.
                canon = parse_schedule(stxt)
                if not canon:
                    raise ValueError(
                        "schedule_text: cron (5 полей), интервал в сек "
                        "или словами (например «каждый день в 10:00»)")
                meta["schedule_text"] = stxt  # храним исходный ввод
                meta["schedule"] = canon      # каноническое для next_run
                meta.pop("schedule_next", None)  # пересчитаем ниже
            else:
                meta.pop("schedule_text", None)
                meta.pop("schedule", None)
                meta.pop("schedule_next", None)
        if importance is not None:
            meta["importance"] = str(importance)
        if priority is not None:
            meta["priority"] = float(priority)
        if tags is not None:
            meta["tags"] = list(tags)
        if context_links is not None:
            meta["context_links"] = list(context_links)
        if runner is not None:
            # T352: исполнитель шаблона навыка (пусто/any — любой агент);
            # наследуется каждым экземпляром задачи при запуске
            r = str(runner).strip().lower()
            if r and r != "any":
                meta["runner"] = r
            else:
                meta.pop("runner", None)
        if needs is not None:
            needs = needs if isinstance(needs, list) else str(needs).strip()
            if isinstance(needs, list) and needs or isinstance(needs, str) and needs:
                meta["needs"] = needs
            else:
                meta.pop("needs", None)
        if duration_min is not None:
            dm = _as_int_or_0(duration_min, "duration_min")
            if dm > 0:
                meta["duration_min"] = dm
            else:
                meta.pop("duration_min", None)
        if update_interval_min is not None:
            ui = _as_int_or_0(update_interval_min, "update_interval_min")
            if ui > 0:
                meta["update_interval_min"] = ui
            else:
                meta.pop("update_interval_min", None)
        if email_result is not None:
            # T237 24.10: галочка «результат на e-mail» — экземпляр наследует её,
            # после done письма-результат уходят получателям из настроек
            if email_result:
                meta["email_result"] = True
            else:
                meta.pop("email_result", None)
        if inputs is not None:
            _skill_input_definitions(inputs)
            meta["inputs"] = inputs
        if success_criteria is not None:
            if not isinstance(success_criteria, list) or len(success_criteria) > 20:
                raise ValueError("success_criteria must be a list of at most 20 items")
            criteria = [str(item).strip() for item in success_criteria]
            if any(not item or len(item) > 500 for item in criteria):
                raise ValueError("each success criterion must contain 1..500 characters")
            meta["success_criteria"] = criteria
        if max_concurrent is not None:
            try:
                limit = int(max_concurrent)
            except (TypeError, ValueError) as e:
                raise ValueError("max_concurrent must be an integer from 1 to 20") from e
            if not 1 <= limit <= 20:
                raise ValueError("max_concurrent must be an integer from 1 to 20")
            meta["max_concurrent"] = limit
        if misfire_policy is not None:
            if misfire_policy not in ("skip", "queue"):
                raise ValueError("misfire_policy: skip|queue")
            meta["misfire_policy"] = misfire_policy
        if meta.get("run_mode") == "schedule":
            required_without_default = [
                field["name"] for field in
                _skill_input_definitions(meta.get("inputs")).values()
                if field.get("required") and "default" not in field
            ]
            if required_without_default:
                raise ValueError(
                    "scheduled skills need defaults for required inputs: "
                    + ", ".join(required_without_default))
        if until is not None:
            u = str(until).strip()
            if not u:
                meta.pop("until", None)
            else:
                try:
                    meta["until"] = fmt_dt(_parse_user_dt(u))
                except ValueError as e:
                    raise ValueError(
                        "until: дата/время (ГГГГ-ММ-ДД ЧЧ:ММ или ГГГГ-ММ-ДД)") from e
        if text is not None:
            # тело шаблона: сохраняем служебные секции (Шаги-подсказки)
            hints = ""
            if "## Шаги-подсказки" in body:
                hints = "\n## Шаги-подсказки\n" + body.split(
                    "## Шаги-подсказки", 1)[1]
            # защита от двойного заголовка, если клиент прислал текст целиком
            t = str(text).strip()
            if "## Что нужно сделать" in t:
                t = t.split("## Что нужно сделать", 1)[1].strip()
            body = f"## Что нужно сделать\n\n{t}\n{hints}"
        # Расписание навыка (T030): run_mode=schedule + расписание ->
        # считаем schedule_next во frontmatter skill.md; планировщик
        # (scheduler.tick) опрашивает каталоги навыков и создаёт экземпляры.
        canon = meta.get("schedule") or (
            parse_schedule(meta["schedule_text"]) if meta.get("schedule_text")
            else None)
        if not canon and meta.get("run_mode") == "schedule" \
                and meta.get("update_interval_min"):
            # фоновый процесс без cron: просто интервал обновления в минутах
            canon = str(int(meta["update_interval_min"]) * 60)
        if meta.get("run_mode") == "schedule" and canon and meta.get("enabled", True):
            meta["schedule"] = canon
            try:
                if not meta.get("schedule_next"):
                    meta["schedule_next"] = fmt_dt(next_run(canon, parse_dt(now_iso())))
            except ValueError:
                meta.pop("schedule", None)
                meta.pop("schedule_next", None)
        else:
            meta.pop("schedule", None)
            meta.pop("schedule_next", None)
        atomic_write_text(skill_p, _dump_frontmatter(meta) + "\n" + body)
    _invalidate_due_skills_cache()
    return read_skill(slug)


def rename_skill(name: str, new_name: str) -> dict | None:
    """Переименовать навык (T043): переносит каталог state/skills/<old>/
    целиком в <new>/ (skill.md, опыт, скрипты, версии) и перепривязывает
    экземпляры-задачи: frontmatter skill= и упоминания каталога в тексте.
    Ввод свободный: пробелы и спецсимволы сами режутся в безопасный slug
    («контроль очереди» → «контроль-очереди»). Возвращает сводку нового
    навыка; None — навыка с таким именем нет."""
    slug_old = _safe_slug(name)
    proposed = str(new_name).strip()
    if not proposed:
        raise ValueError("имя не задано")
    slug_new = _safe_slug(proposed)
    if slug_new == "skill":
        raise ValueError("слишком короткое или пустое имя")
    # то же имя (ввод слилась прежнему слагу) — просто возвращаем без правок
    if slug_new == slug_old:
        return read_skill(slug_old)
    d_old = _skill_dir(slug_old)
    d_new = _skill_dir(slug_new)
    if not d_old.is_dir():
        return None
    if d_new.exists():
        raise ValueError(f"навык «{slug_new}» уже существует")
    with _WRITE_LOCK:
        d_new.parent.mkdir(parents=True, exist_ok=True)
        shutil.move(str(d_old), str(d_new))
        skill_p = d_new / "skill.md"
        if skill_p.exists():
            meta, body = _parse_frontmatter(skill_p.read_text(encoding="utf-8"))
            meta["name"] = slug_new
            meta["title"] = slug_new.replace("-", " ").strip().title()
            atomic_write_text(skill_p, _dump_frontmatter(meta) + "\n" + body)
        # перепривязка экземпляров: поле skill + каталог/«Навык:» в тексте
        for p in sorted(config.TASKS.rglob("*.md")):
            try:
                raw = p.read_text(encoding="utf-8")
                meta, body = _parse_frontmatter(raw)
            except Exception:
                continue
            changed = False
            if meta.get("skill") == slug_old:
                meta["skill"] = slug_new
                changed = True
            if body and f"state/skills/{slug_old}/" in body:
                body = body.replace(f"state/skills/{slug_old}/",
                                    f"state/skills/{slug_new}/")
                body = body.replace(f"Навык: {slug_old}", f"Навык: {slug_new}")
                changed = True
            if changed:
                meta["updated"] = now_iso()
                atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body)
                _index_upsert(read_task(p.stem))
    return read_skill(slug_new)


def skill_solve_script(name: str) -> Path | None:
    """Скрипт авто-решения экземпляров навыка (frontmatter solve_script).

    Если навык декларирует solve_script, его экземпляры решаются сервером
    БЕЗ LLM-агента: скрипт (в каталоге scripts/ навыка) запускается сразу
    после создания экземпляра, его stdout публикуется заметкой и становится
    result'ом. Для детерминированных проверок (контроль-очереди) — секунды
    вместо получаса ожидания headless-цикла. Имя валидируется: без путей."""
    if not re.fullmatch(r"[a-zа-яё0-9-]+", str(name).strip()):
        return None
    raw = ""
    try:
        d = _skill_dir(_safe_slug(name))
        meta, _ = _parse_frontmatter((d / "skill.md").read_text(encoding="utf-8"))
        raw = str(meta.get("solve_script") or "").strip()
    except (OSError, ValueError):
        return None
    if not raw or not re.fullmatch(r"[A-Za-z0-9._-]+", raw):
        return None
    p = d / "scripts" / raw
    return p if p.exists() else None


def read_skill(name: str) -> dict | None:
    """Сводка навыка: skill.md, experience.md, число запусков и последняя задача."""
    d = _skill_dir(name)
    skill_p = d / "skill.md"
    if not skill_p.exists():
        return None
    exp_p = d / "experience.md"
    experience = exp_p.read_text(encoding="utf-8") if exp_p.exists() else ""
    versions_dir = d / "versions"
    versions = sorted([p.name for p in versions_dir.glob("*-skill.md")],
                      reverse=True) if versions_dir.exists() else []
    body = skill_p.read_text(encoding="utf-8")
    meta, sb = _parse_frontmatter(body)
    text = _skill_task_text(body)
    runs = 0
    last = ""
    for line in experience.splitlines():
        m = re.match(r"^-\s+\S+\s+\(([^)]+)\):", line)
        if m:
            runs += 1
            last = m.group(1)
    return {
        "name": d.name,
        "title": meta.get("title") or d.name,
        "text": text,
        "skill": body,
        "experience": experience,
        "versions": versions,
        "runs": runs,
        "last": last,
        # настройки запуска шаблона (frontmatter skill.md)
        "enabled": meta.get("enabled", True),
        "run_mode": meta.get("run_mode", "manual"),
        "schedule_text": meta.get("schedule_text"),
        "schedule": str(meta["schedule"]) if meta.get("schedule") is not None else None,
        "schedule_next": meta.get("schedule_next"),
        "duration_min": meta.get("duration_min"),
        "until": meta.get("until"),
        "update_interval_min": meta.get("update_interval_min"),
        "email_result": bool(meta.get("email_result")),
        "created": meta.get("created"),
        "importance": meta.get("importance"),
        "priority": meta.get("priority"),
        "tags": meta.get("tags") or [],
        "context_links": meta.get("context_links") or [],
        "runner": meta.get("runner"),
        "needs": meta.get("needs"),
        "inputs": meta.get("inputs") or [],
        "success_criteria": meta.get("success_criteria") or [],
        "max_concurrent": int(meta.get("max_concurrent") or 1),
        "misfire_policy": meta.get("misfire_policy") or "skip",
    }


def list_skills() -> list[dict]:
    """Все навыки (без полного опыта — только сводки): имя, число запусков…"""
    if not config.SKILLS.exists():
        return []
    out = []
    for p in sorted(config.SKILLS.iterdir()):
        if not p.is_dir():
            continue
        data = read_skill(p.name)
        if data:
            data.pop("experience", None)
            out.append(data)
    out.sort(key=lambda s: s["name"])
    return out


_DUE_SKILLS_CACHE: dict = {"at": 0.0, "items": []}
_DUE_SKILLS_TTL_S = 30.0


def _invalidate_due_skills_cache() -> None:
    _DUE_SKILLS_CACHE["at"] = 0.0
    _DUE_SKILLS_CACHE["items"] = []


def due_skills(now: datetime | None = None) -> list[dict]:
    """Шаблоны навыков (skill.md), у которых наступило время запуска.

    run_mode=schedule, enabled, schedule_next во frontmatter skill.md.
    Кэш 30 с: планировщик тикает каждые 15 с, а полный разбор всех skill.md
    + experience.md на каждый тик — лишний IO (фикс 23.10). Инвалидация —
    по TTL; точность ±30 с для расписаний навыков несущественна."""
    now = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    import time as _time
    ts = _time.monotonic()
    if ts - _DUE_SKILLS_CACHE["at"] < _DUE_SKILLS_TTL_S:
        return list(_DUE_SKILLS_CACHE["items"])
    out: list[dict] = []
    for s in list_skills():
        if s.get("enabled") is False:
            continue
        if s.get("run_mode") != "schedule" or not s.get("schedule"):
            continue
        # срок действия (T049): до скольки времени / сколько должен длиться.
        # Истёк — авто-выключаем навык (в опыт пишем причину), запусков нет.
        until = skill_active_until(s)
        if until is not None and now >= until:
            update_skill(s["name"], enabled=False)
            append_experience(s["name"], "scheduler",
                              f"автовыключение: срок действия навыка истёк "
                              f"({fmt_dt(until)})")
            continue
        nxt = s.get("schedule_next")
        if not nxt:
            continue
        try:
            if parse_dt(nxt) <= now:
                out.append(s)
        except (ValueError, TypeError):
            continue
    _DUE_SKILLS_CACHE["at"] = ts
    _DUE_SKILLS_CACHE["items"] = list(out)
    return out


def bump_skill_schedule(name: str, after: datetime) -> str | None:
    """Продвигает schedule_next навыка на следующий запуск после `after`.

    Возвращает новое schedule_next (или None, если расписание снялось)."""
    sk = read_skill(name)
    if not sk or not sk.get("schedule"):
        return None
    try:
        nxt = next_run(str(sk["schedule"]), after)
    except ValueError:
        update_skill(name, schedule_text="")
        return None
    with _WRITE_LOCK:
        p = _skill_dir(name) / "skill.md"
        meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        meta["schedule_next"] = fmt_dt(nxt)
        atomic_write_text(p, _dump_frontmatter(meta) + "\n" + body)
    _invalidate_due_skills_cache()
    return fmt_dt(nxt)


# --- Лог агента ------------------------------------------------------------

def append_log(task_id: str, line: str) -> None:
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    p = config.RUNTIME / f"{task_id}.log"
    with p.open("a", encoding="utf-8") as f:
        f.write(line.rstrip("\n") + "\n")


def read_log(task_id: str, tail: int | None = None) -> str:
    """Лог задачи; tail=N — только последние N строк (для тяжёлых хвостов).
    Полный лог в карточку задачи НЕ включается с 23.10 (read_task больше не
    читает лог — list_tasks(N) не делает N чтений логов)."""
    p = config.RUNTIME / f"{task_id}.log"
    if not p.exists():
        return ""
    if tail is None:
        return p.read_text(encoding="utf-8").rstrip("\n")
    with p.open("r", encoding="utf-8", errors="replace") as f:
        lines = f.readlines()
    return "".join(lines[-max(1, tail):]).rstrip("\n")


def merge_log(task_id: str) -> None:
    with _WRITE_LOCK:
        p = config.RUNTIME / f"{task_id}.log"
        if not p.exists():
            return
        content = p.read_text(encoding="utf-8").rstrip("\n")
        if content:
            tpath = _task_path(task_id)
            text = tpath.read_text(encoding="utf-8")
            journal_marker = "\n## Журнал\n\n"
            if journal_marker in text:
                text += "\n" + content + "\n"
            else:
                text += journal_marker + content + "\n"
            atomic_write_text(tpath, text)
        p.unlink(missing_ok=True)


def archive_log(task_id: str) -> None:
    """Завершение прогона: сырой лог шагов уходит в архив
    (state/runtime/archive/<id>.log) и «## Журнал» задачи, живой лог
    удаляется. Промежуточные ходы рассуждений нужны в чате задачи только
    на время решения — после публикации готового ответа чат очищается
    (уточнение владельца 30.10, T331)."""
    p = config.RUNTIME / f"{task_id}.log"
    if not p.exists():
        return
    content = p.read_text(encoding="utf-8").rstrip("\n")
    if content:
        arch = config.RUNTIME / "archive"
        arch.mkdir(parents=True, exist_ok=True)
        with (arch / f"{task_id}.log").open("a", encoding="utf-8") as f:
            ts = datetime.now().strftime("%Y-%m-%dT%H:%M:%S")
            f.write(f"\n===== прогон {ts} =====\n{content}\n")
    merge_log(task_id)  # дописывает в «## Журнал» и удаляет живой лог


# --- Вложения --------------------------------------------------------------

def save_inbox_attachment(filename: str, data: bytes) -> str:
    # Вложения складываются в подкаталоги год/месяц/день (2026/10/22/…): в корне
    # inbox за месяц набегают сотни файлов (845 на 22.10), читать и бэкапить
    # одним каталогом неудобно. Возвращаемый rel включает путь — все ссылки
    # (/api/inbox/<rel> и attachments в задачах) работают как раньше.
    now = datetime.now()
    sub = config.INBOX / f"{now.year:04d}" / f"{now.month:02d}" / f"{now.day:02d}"
    sub.mkdir(parents=True, exist_ok=True)
    safe = re.sub(r"[^\w.\-]+", "_", Path(filename).name)
    base, ext = Path(safe).stem, Path(safe).suffix
    rel = f"{now.year:04d}/{now.month:02d}/{now.day:02d}/{base}{ext}"
    p = sub / f"{base}{ext}"
    n = 1
    while p.exists():
        rel = f"{now.year:04d}/{now.month:02d}/{now.day:02d}/{base}-{n}{ext}"
        p = sub / f"{base}-{n}{ext}"
        n += 1
    p.write_bytes(data)
    return rel


# --- Знания и контекст -------------------------------------------------------

def read_knowledge() -> list[dict]:
    if not config.KNOWLEDGE.exists():
        return []
    out = []
    for p in sorted(config.KNOWLEDGE.glob("*.md")):
        meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        meta["file"] = p.name
        meta["body"] = body
        out.append(meta)
    return out


def read_context() -> list[dict]:
    if not config.CONTEXT.exists():
        return []
    out = []
    for p in sorted(config.CONTEXT.glob("*.md"), reverse=True)[:30]:
        meta, body = _parse_frontmatter(p.read_text(encoding="utf-8"))
        meta["file"] = p.name
        meta["body"] = body[:2000]
        out.append(meta)
    return out


def read_context_file(rel: str) -> str:
    """Читает markdown-файл знаний/контекста/инбокса/навыков (T048: поиск в
    сайдбаре находит файлы всех этих каталогов, их нужно открывать). Принимает
    путь и от ROOT («state/knowledge/…»), и относительно state/context/
    («2026-10-18.md» — так зашиты дайджесты). Только .md внутри разрешённых
    корней — защита от выхода за пределы и от чтения секретов."""
    rel = (rel or "").lstrip("/")
    if not rel.endswith(".md"):
        raise ValueError("wrong path")
    allowed = [config.CONTEXT, config.KNOWLEDGE, config.INBOX, config.SKILLS]
    # Кандидаты: и как имя внутри state/context/ («2026-10-18.md»), и как путь
    # от ROOT («state/knowledge/…» — так их отдаёт поиск T048). Проверка
    # allowed-корней ниже отсекает всё лишнее, поэтому добавляем оба варианта.
    candidates = [(config.CONTEXT / rel).resolve(), (config.ROOT / rel).resolve()]
    for p in candidates:
        if not any(p == a or a in p.parents for a in allowed):
            continue
        if p.is_file():
            return p.read_text(encoding="utf-8")
    raise ValueError("wrong path")


def inbox_file_path(rel: str) -> Path:
    """Путь к вложению из inbox с защитой от выхода за пределы каталога."""
    p = (config.INBOX / rel).resolve()
    if config.INBOX not in p.parents:
        raise ValueError("wrong path")
    return p


def harvest_state() -> dict:
    p = config.META / "harvest-state.json"
    try:
        return json.loads(p.read_text())
    except (OSError, json.JSONDecodeError):
        return {}


def set_harvest_state(data: dict) -> None:
    config.META.mkdir(parents=True, exist_ok=True)
    atomic_write_text(config.META / "harvest-state.json",
                      json.dumps(data, ensure_ascii=False, indent=2))
