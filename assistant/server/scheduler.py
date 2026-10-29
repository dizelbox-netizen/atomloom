"""Планировщик повторяющихся задач.

Задача со статусом `scheduled` + полем `schedule` (cron-строка или число
секунд интервала) — это «шаблон»: по наступлению `schedule_next` планировщик
создаёт НОВУЮ задачу-экземпляр (status=open, source=schedule), которую берёт
в работу агент, и сразу продвигает `schedule_next` на следующий запуск.
"""

from __future__ import annotations

import os
import subprocess
import threading
from datetime import datetime, timezone
from pathlib import Path

from server import store
from server.schedule import next_run


def _autosolve(task_id: str, script_path: Path) -> None:
    """Быстрое решение экземпляра навыка скриптом, без LLM-агента.

    Навык с solve_script (напр. контроль-очереди) — детерминированная
    проверка; держать её полчаса в очереди/в headless-сессии бессмысленно.
    Скрипт запускается сразу: статус in_progress (assignee fastpath),
    stdout — заметкой в чат задачи и в result, статус done. Не удался —
    задача возвращается в очередь (open), решат агенты как обычно."""
    try:
        store.update_task(task_id, status="in_progress", assignee="fastpath")
        out = ""
        r = None
        try:
            # cwd = корень assistant/ (state/skills/<навык>/scripts/x.sh → parents[4]);
            # сами скрипты навыков дополнительно делают cd "$(dirname $0)/../../.."
            cwd = str(script_path.parents[4])
        except IndexError:
            cwd = "."
        # start_new_session + killpg: на таймауте убиваем ВСЁ дерево процессов.
        # subprocess.run не отдаёт pid потомка, а TimeoutExpired.args[1] — это
        # ТАЙМАУТ, а не pid: прежний os.killpg(os.getpgid(e.args[1])) брал
        # pgid случайного процесса (или ProcessLookupError) — скрейперы
        # навыков переживали таймаут и крутились сиротами часами
        # (27.10, T264: осиротевший обход Авито жил 05:28→09:17, ~4 ч).
        # Держим Popen явно: при start_new_session pgid == pid лидера.
        p = subprocess.Popen(["bash", str(script_path)], stdout=subprocess.PIPE,
                             stderr=subprocess.PIPE, text=True, cwd=cwd,
                             start_new_session=True)
        try:
            out, err = p.communicate(timeout=300)
        except subprocess.TimeoutExpired:
            # добиваем всю группу (внуков, переживших kill bash)
            try:
                os.killpg(p.pid, 9)
            except (OSError, ValueError):
                pass
            try:
                out, err = p.communicate(timeout=10)
            except (OSError, ValueError):
                out, err = "", ""
        r = None
        out = (out or "").strip()
        # Критерий успеха — непустой stdout с вердиктом; rc игнорируем: скрипты
        # навыков идут с pipefail, и косметический rc=2 сопровождает годной вывод.
        if not out:
            store.append_log(task_id,
                             f"fastpath: скрипт не дал вывода (rc={getattr(r, 'returncode', '?')}, "
                             f"stderr={(r.stderr or '')[-200:] if r else ''}) — возвращаю в очередь")
            store.update_task(task_id, status="open", assignee="")
            return
        store.append_note(task_id, out)
        store.update_task(task_id, status="done", result=out[:500])
        store.append_log(task_id, f"⚡ быстрое решение скриптом ({script_path.name}): {out[:120]}")
    except Exception as e:  # BaseException-уровень: задача НЕ должна застревать in_progress
        try:
            store.append_log(task_id, f"autosolve: ошибка {e} — возвращаю в очередь")
            store.update_task(task_id, status="open", assignee="")
        except Exception:
            pass


def _maybe_autosolve(inst: dict | None, skill_name: str) -> None:
    """Если у навыка объявлен solve_script — решаем экземпляр в фоне."""
    if not inst:
        return
    try:
        script = store.skill_solve_script(skill_name)
    except (OSError, ValueError):
        return
    if script:
        threading.Thread(target=_autosolve, args=(inst["id"], script),
                         daemon=True).start()


def due_scheduled(now: datetime | None = None) -> list[dict]:
    """Задачи-шаблоны, у которых наступило время очередного запуска."""
    now = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    out: list[dict] = []
    for t in store.list_tasks():
        if t.get("status") != "scheduled" or not t.get("schedule"):
            continue
        # навык может быть выключен (T015): планирование не генерируем
        if t.get("kind") == "skill" and t.get("enabled") is False:
            continue
        nxt = t.get("schedule_next")
        if not nxt:
            continue
        try:
            if store.parse_dt(nxt) <= now:
                out.append(t)
        except (ValueError, TypeError):
            continue
    return out


def tick(now: datetime | None = None) -> list[str]:
    """Один проход планировщика: породить экземпляры созревших шаблонов.

    Возвращает id/имена созданных шаблонов (задачи + навыки)."""
    now = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    created: list[str] = []

    # Навыки-шаблоны (T030): skill.md c run_mode=schedule — каждый созревший
    # запуск порождает новую задачу-экземпляр, schedule_next двигается вперёд.
    for s in store.due_skills(now):
        try:
            inst = store.run_skill(s["name"])
        except (ValueError, OSError):
            continue
        if inst:
            store.bump_skill_schedule(s["name"], now)
            created.append(s["name"])
            _maybe_autosolve(inst, s["name"])

    for t in due_scheduled(now):
        spec = str(t["schedule"])
        try:
            nxt = next_run(spec, now)
        except ValueError:
            store.update_task(t["id"], status="blocked",
                              result=f"Невалидное расписание: {spec}")
            continue
        try:
            if t.get("kind") == "skill":
                # навык-шаблон (T030): экземпляр создаётся из skill.md —
                # настройки (текст/runner/needs/importance) берём оттуда
                inst2 = store.run_skill(t.get("skill") or t["id"])
                if inst2:
                    _maybe_autosolve(inst2, t.get("skill") or t["id"])
            else:
                store.create_task(
                    text=(t.get("text") or t.get("body") or "").strip() or "Повторяющаяся задача",
                    attachments=(t.get("attachments") or None),
                    source="schedule",
                    importance=t.get("importance", "normal"),
                    tags=(t.get("tags") or None),
                    context_links=(t.get("context_links") or None),
                    schedule_parent=t["id"],
                    allow_duplicate=True,
                )
        except ValueError:
            continue
        store.update_task(t["id"], schedule_next=store.fmt_dt(nxt))
        created.append(t["id"])
    return created
