"""Разбиение больших задач на подзадачи и сборка результатов.

Большая задача (text > MIN_CHARS) при постановке разбивается на смысловые
части: каждая часть — дочерняя задача (tags + "subtask", parent/part_index),
ей назначается исполнитель по кругу из списка ролей exec (см. config.llm_roles).
По завершении ВСЕХ подзадач results собираются в родителя (aggregate): желательно
сводкой модели-советника, при его недоступности — конкатенацией частей.
"""
from __future__ import annotations

import re

from server import config, llm, store

MIN_CHARS = 1200   # ниже — задача решается целиком, без разбиения
MAX_PARTS = 4      # потолок числа подзадач
PART_MAX = 900     # целевая длина части, символов


def decompose_text(text: str, *, min_chars: int = MIN_CHARS,
                   max_parts: int = MAX_PARTS,
                   part_max: int = PART_MAX) -> list[str]:
    """Разбивает большой текст на смысловые части по границам абзацев.

    Режет ТОЛЬКО по границам (абзацов/разделов `##`), никогда внутри абзаца.
    Короткий текст и текст без границ отдаёт целиком.
    """
    text = (text or "").strip()
    if not text or len(text) <= min_chars:
        return [text]
    # единицы: разделы markdown (## ...) и абзацы; заголовок «приклеен» к телу
    units = [u.strip() for u in re.split(r"\n(?=#{1,3}\s)|\n{2,}", text) if u.strip()]
    if len(units) < 2:
        return [text]
    chunks: list[str] = []
    cur: list[str] = []
    cur_len = 0
    for u in units:
        need = cur_len + len(u) + 2
        if cur and need > part_max and len(chunks) < max_parts - 1:
            chunks.append("\n\n".join(cur))
            cur, cur_len = [], 0
        cur.append(u)
        cur_len += len(u) + 2
    if cur:
        chunks.append("\n\n".join(cur))
    # перестраховка от лишних частей (слишком много крупных абзацев) — слить хвост
    while len(chunks) > max_parts:
        chunks[-2] += "\n\n" + chunks.pop()
    return [c for c in chunks if c.strip()]


def _assign_executor(part_index: int) -> dict:
    """Исполнитель для подзадачи i по кругу из списка ролей exec."""
    try:
        roles = config.llm_roles("exec")
    except Exception:
        roles = []
    if not roles:
        return {}
    role = roles[(part_index - 1) % len(roles)]
    return {"provider": role.get("provider", ""), "model": role.get("model", "")}


def create_subtasks(parent: dict, parts: list[str]) -> list[str]:
    """Создаёт задачи-подзадачи; заполняет детей и исполнителей (meta)."""
    ids: list[str] = []
    base = (parent.get("text") or "")[:90]
    for i, part in enumerate(parts, 1):
        t = store.create_task(
            text=f"{part.strip()}\n\n(подзадача запроса «{base}…», соберётся "
                 f"в родителе по завершении)",
            source=parent.get("source") or "web",
            importance=parent.get("importance") or "normal",
            tags=list(parent.get("tags") or []) + ["subtask"],
            priority=float(parent.get("priority") or 0.0),
            needs=parent.get("needs"),
            runner=parent.get("runner"),
            allow_duplicate=True,
        )
        store.update_task(t["id"], parent=parent.get("id") or "",
                          part_index=i, subtask=True,
                          executor=_assign_executor(i))
        ids.append(t["id"])
    store.update_task(parent.get("id") or "", children=ids,
                      tags=list(parent.get("tags") or []) + ["parent"])
    return ids


def maybe_decompose_task(task: dict) -> list[str] | None:
    """Если задача большая — разбивает её на подзадачи и возвращает их id.

    Низkа raskazhna: постановки задачи сервер сам дробИт её на части и
    распределяет исполнителей. Возвращает None, если разбиение не нужно.
    """
    if task.get("children") or task.get("schedule"):
        return None  # уже разбита / по расписанию — не трогаем
    parts = decompose_text(task.get("text") or "")
    if len(parts) < 2:
        return None
    return create_subtasks(task, parts)


def is_parent(task_id: str) -> bool:
    """Задача-родитель (у неё есть подзадачи): сама на исполнение не берётся.
    Перегрузка: принимает id ИЛИ уже прочитанную карточку (dict) — в горячем
    пути очереди карточка уже распарсена, повторное чтение файла лишнее."""
    if isinstance(task_id, dict):
        return bool(task_id.get("children"))
    t = store.read_task(task_id) or {}
    return bool(t.get("children"))


def maybe_aggregate_parent(child_id: str) -> bool:
    """Хук завершения подзадачи: собрать результаты в родителя, если все
    подзадачи уже завершены (иначе — False, ждём остальных)."""
    child = store.read_task(child_id)
    parent_id = (child or {}).get("parent")
    if not parent_id:
        return False
    return aggregate(parent_id)


def _finalize_children(children_ids: list[str]) -> list[tuple[str, str, str]]:
    """Карточки детей: (part_index, status, result) — свежие на момент сборки."""
    out = []
    for cid in children_ids:
        k = store.read_task(cid)
        if not k:
            continue
        res = (k.get("result") or "").strip()
        if k.get("status") != "done":
            res = f"[{k.get('status')}] " + (res or "без результата")
        out.append((str(k.get("part_index") or len(out) + 1),
                    k.get("status") or "open", res))
    return out


def _summary(cards: list[tuple[str, str, str]]) -> str:
    cards = sorted(cards, key=lambda c: int(c[0] or 0))
    return "\n\n".join(f"### Часть {i}\n{res}" for i, _, res in cards)


def aggregate(parent_id: str) -> bool:
    """Собирает результаты подзадач в родителя, если все они завершены.

    Возвращает True, если пока завершилась (сборка выполнена или ещё ждём).
    Итог — сводка советника (если он жив и есть), иначе конкатенация частей.
    """
    parent = store.read_task(parent_id)
    if not parent:
        return False
    children = parent.get("children") or []
    if not children:
        return False
    cards = _finalize_children(children)
    if not cards:
        return False
    if any(st == "open" or st == "in_progress" for _, st, _ in cards):
        return False  # не все подзадачи завершены — ждём
    combined = _summary(cards)
    merged = _llm_merge(combined)
    result = merged or combined
    all_done = all(st == "done" for _, st, _ in cards)
    store.update_task(parent_id, status="done" if all_done else "blocked",
                      result=result)
    # Итоговый ответ обязан быть виден в чате основной задачи (T489): свод
    # только в result родителя владелец в чате не видит. Публикуем как
    # заметку агента — она не возобновляет задачу и не считается уточнением.
    try:
        store.append_note(parent_id, "[агент] " + result)
    except Exception:
        pass
    return True


def _llm_merge(combined: str) -> str | None:
    """Сводка советником; недоступность советника → None (fallback ниже)."""
    try:
        resp = llm.chat_with_fallback("", [{
            "role": "user",
            "content": "Собери единый актуальный ответ из результатов "
                       f"параллельных частей задачи (сохрани факты, ссылки и "
                       f"таблицы; убери дубли и противоречия):\n\n{combined}"}],
            role="adviser", temperature=config.LLM_TEMPERATURE_ADVISER)
        return (resp.text or "").strip() or None
    except Exception:
        return None
