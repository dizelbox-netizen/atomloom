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
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import leases, observability, queue_service, store
from server.schedule import next_run

# Порог суточности навыка (сек): период расписания, с которого новый
# плановый экземпляр считает прошлые экземпляры устаревшими. Суточные
# навыки (анализ-ассистента, путь-к-миллиарду, дачи) — да; частые
# (контроль-очереди каждые 5 мин, дежурства) — нет: там долгий in_progress
# легален, погашать его каждым запуском нельзя.
SUPERSEDE_MIN_PERIOD_S = 20 * 3600
_TICK_LOCK = threading.Lock()


def _autosolve(task_id: str, script_path: Path) -> None:
    """Быстрое решение экземпляра навыка скриптом, без LLM-агента.

    Навык с solve_script (напр. контроль-очереди) — детерминированная
    проверка; держать её полчаса в очереди/в headless-сессии бессмысленно.
    Скрипт запускается сразу: статус in_progress (assignee fastpath),
    stdout — заметкой в чат задачи и в result, статус done. Не удался —
    задача возвращается в очередь (open), решат агенты как обычно."""
    try:
        task = store.read_task(task_id) or {}
        try:
            lease = leases.claim(task_id, "fastpath", pid=os.getpid())
        except (leases.LeaseHeld, leases.TooManyAttempts):
            store.append_log(task_id, "fastpath: задачу уже взял другой исполнитель")
            return
        queue_service.append_history(
            task_id, from_status=task.get("status"), to_status="in_progress",
            actor="fastpath", reason="claim deterministic skill script")
        store.append_log(task_id, f"▶ Задачу взял fastpath (lease до {lease.get('lease_until')})")
        out = ""
        err = ""
        timed_out = False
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
            timed_out = True
            # добиваем всю группу (внуков, переживших kill bash)
            try:
                os.killpg(p.pid, 9)
            except (OSError, ValueError):
                pass
            try:
                out, err = p.communicate(timeout=10)
            except (OSError, ValueError):
                out, err = "", ""
        out = (out or "").strip()
        exit_code = p.poll()
        if timed_out or exit_code != 0 or not out:
            reason = ("таймаут 300 с" if timed_out else
                      f"код завершения {exit_code}" if exit_code != 0 else
                      "пустой stdout")
            detail = f"fastpath: {reason}; stderr={(err or '')[-300:]}"
            store.append_log(task_id, detail + " — возвращаю в очередь")
            queue_service.finish_fastpath(
                task_id, status="open", result=detail[:2000])
            return
        store.append_note(task_id, out)
        if not queue_service.finish_fastpath(task_id, status="done", result=out):
            store.append_log(task_id,
                             "fastpath: lease потерян до завершения; итог не применён")
            return
        store.append_log(task_id, f"⚡ быстрое решение скриптом ({script_path.name}): {out[:120]}")
    except Exception as e:  # BaseException-уровень: задача НЕ должна застревать in_progress
        try:
            detail = f"autosolve: ошибка {e}"
            store.append_log(task_id, detail + " — возвращаю в очередь")
            queue_service.finish_fastpath(
                task_id, status="open", result=detail[:2000])
        except Exception:
            pass


def _maybe_autosolve(inst: dict | None, skill_name: str) -> None:
    """Если у навыка объявлен solve_script — решаем экземпляр в фоне."""
    if not inst:
        return
    if inst.get("formula_pin") or inst.get("loom_run"):
        return
    try:
        script = store.skill_solve_script(skill_name)
    except (OSError, ValueError):
        return
    if script:
        threading.Thread(target=_autosolve, args=(inst["id"], script),
                         daemon=True).start()


# 30.10-01.11: T338 (анализ за 30.10) и T340 (навигатор за 31.10) висели
# in_progress 30+ часов — их сутки давно закончились, а планировщик уже
# породил следующий экземпляр (T342/T345): два агента параллельно делали
# одну работу, оба слота claude заняты одним навыком. Поэтому новый плановый
# запуск суточного навыка закрывает незакрытые прошлые экземпляры (dropped +
# заметка в чат). Экземпляры моложе 3/4 периода (в т.ч. ручные запуски) не
# трогаем; навыки с периодом < SUPERSEDE_MIN_PERIOD_S не затрагиваются вовсе.
def _supersede_stale(skill: str, new_id: str, now: datetime) -> list[str]:
    sk = store.read_skill(skill)
    spec = ""
    if sk:
        spec = str(sk.get("schedule") or "")
    if not spec:
        return []
    try:
        nxt = next_run(spec, now)
        period_s = (next_run(spec, nxt) - nxt).total_seconds()
    except ValueError:
        return []
    if period_s < SUPERSEDE_MIN_PERIOD_S:
        return []
    horizon = now - timedelta(seconds=period_s * 0.75)
    out: list[str] = []
    for t in store.list_tasks():
        tid = str(t.get("id") or "")
        if not tid or tid == new_id or t.get("skill") != skill:
            continue
        prev_status = str(t.get("status") or "")
        if prev_status not in ("open", "in_progress"):
            continue
        try:
            if store.parse_dt(str(t.get("created") or "")) > horizon:
                continue
        except (ValueError, TypeError):
            continue
        try:
            owner = leases.info(tid)
            agent = ""
            if owner:
                # Не снимать живую аренду: исполнитель мог продолжать работу,
                # даже если задача превысила расчётный срок. В таком случае
                # новый запуск обработает обычная concurrency/misfire-политика.
                if not owner.get("stale"):
                    continue
                agent = str(owner.get("agent") or "")
            if agent:
                leases.release(tid, agent,
                               run_id=str(owner.get("run_id") or ""))
            store.update_task(tid, status="dropped",
                              result="заменён плановым экземпляром " + new_id)
            store.append_note(tid, "[агент] Экземпляр закрыт планировщиком: "
                                   "его сутки истекли, создан новый плановый "
                                   "экземпляр " + new_id + " этого навыка.")
            store.append_log(tid, "заменён плановым экземпляром " + new_id)
            from server import queue_service
            queue_service.append_history(tid, from_status=prev_status,
                                         to_status="dropped",
                                         actor="scheduler",
                                         reason="устарел: новый плановый экземпляр")
        except (KeyError, OSError, ValueError):
            continue
        out.append(tid)
    return out


def due_scheduled(now: datetime | None = None) -> list[dict]:
    """Задачи-шаблоны, у которых наступило время очередного запуска."""
    now = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    out: list[dict] = []
    for t in store.list_tasks(status="scheduled", queue_order=False):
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

    Возвращает id/имена обработанных шаблонов (задачи + навыки).

    Внутрипроцессный lock и ключ occurrence делают повторный тик после сбоя
    безопасным: уже созданный экземпляр будет найден, а расписание продвинется.
    """
    with _TICK_LOCK:
        return _tick_locked(now)


def _tick_locked(now: datetime | None = None) -> list[str]:
    now = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    created: list[str] = []

    # Навыки-шаблоны (T030): skill.md c run_mode=schedule — каждый созревший
    # запуск порождает новую задачу-экземпляр, schedule_next двигается вперёд.
    for s in store.due_skills(now):
        occurrence = str(s.get("schedule_next") or "")
        parent = f"skill:{s['name']}"
        inst = store.find_scheduled_occurrence(parent, occurrence) if occurrence else None
        occurrence_existed = inst is not None
        superseded: list[str] = []
        if inst is None:
            try:
                superseded = _supersede_stale(s["name"], "", now)
            except Exception:
                pass
        try:
            if inst is None:
                inst = store.run_skill(s["name"], schedule_occurrence=occurrence,
                                       trigger="schedule")
            elif inst.get("formula_pin"):
                from server import loom
                inst = loom.resume_scheduled(inst, s["name"])
        except (ValueError, OSError):
            # Invalid scheduled inputs are not task outcomes; do not pollute
            # the learned skill experience with scheduler errors.
            store.bump_skill_schedule(s["name"], now)
            continue
        store.bump_skill_schedule(s["name"], now)
        created.append(s["name"])
        created.extend(superseded)
        if not inst:
            continue
        if inst:
            if not occurrence_existed:
                _maybe_autosolve(inst, s["name"])

    for t in due_scheduled(now):
        spec = str(t["schedule"])
        occurrence = str(t.get("schedule_next") or "")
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
                inst2 = store.run_skill(t.get("skill") or t["id"],
                                        schedule_occurrence=occurrence,
                                        trigger="schedule")
                if inst2:
                    _maybe_autosolve(inst2, t.get("skill") or t["id"])
            else:
                inst3 = store.create_task(
                    text=(t.get("text") or t.get("body") or "").strip() or "Повторяющаяся задача",
                    attachments=(t.get("attachments") or None),
                    source="schedule",
                    importance=t.get("importance", "normal"),
                    tags=(t.get("tags") or None),
                    context_links=(t.get("context_links") or None),
                    needs=t.get("needs"),
                    runner=t.get("runner"),
                    schedule_parent=t["id"],
                    schedule_occurrence=occurrence,
                    allow_duplicate=True,
                )
                # Просроченные напоминания (T427/P0-6, случай T269): если
                # запуск созрел давно, экземпляр уходит с пометкой
                # «ПРОСРОЧЕНО» — владелец видит, что напоминание опоздало,
                # а не молча сработало вовремя.
                try:
                    lateness_s = (now - store.parse_dt(occurrence or "")).total_seconds() \
                        if occurrence else 0.0
                except (ValueError, TypeError):
                    lateness_s = 0.0
                if inst3 and lateness_s > 1800:
                    late = store.fmt_dt(store.parse_dt(occurrence))
                    store.append_note(
                        inst3["id"],
                        "⏰ НАПОМИНАНИЕ ПРОСРОЧЕНО: должно было сработать "
                        + late + ", сработало " + store.fmt_dt(now)
                        + " (опоздание ~" + str(int(lateness_s // 60)) + " мин)")
        except ValueError:
            continue
        store.update_task(t["id"], schedule_next=store.fmt_dt(nxt))
        # Разовое напоминание (T427/P0-6, случай T269: шаблон «сегодня 30.10»
        # перескочил на 2027 год и висел в scheduled): после срабатывания
        # шаблон уходит в архив — cron-рекуррентность для разовых напоминаний
        # не имеет смысла.
        if t.get("kind") != "skill":
            body = str(t.get("text") or "").lower()
            tags = " ".join(str(x) for x in (t.get("tags") or [])).lower()
            if "разовое" in body or "разовое" in tags:
                store.update_task(t["id"], status="archived",
                                  result="разовое напоминание сработало — шаблон в архив")
        created.append(t["id"])
    # Фаза 3 (T384): обслуживание workflow-этапов (tool/gate/approval/run_if)
    try:
        from server import workflow
        workflow.maintenance_tick()
    except Exception:
        observability.record_fail("workflow", "сбой тика workflow-этапов")
    # Автономный контур целей (2026-12-02-T2397, фаза 0): наблюдение за
    # итерациями, автопроверка результата, адаптация при блокировке.
    try:
        from server import goal_loop
        goal_loop.tick_goals()
    except Exception:
        observability.record_fail("goals", "сбой тика целей")
    return created
