"""Knowledge Integration (фаза 6 задания 2026-12-02-T2594) — долговременная
память стратегий поверх существующих knowledge.py и decisions.py.

§6.1: перед планированием и перепланированием подбираются знания по
предметной области: памятки-неудачи (kind=pitfall), отвергнутые решения
реестра (decisions.search), удачные практики. Отбор — по пересечению
ключевых слов с текстом цели (без LLM), персональная память агентов не
подмешивается, невидимые статусы не выдаются.

§6.2: после значимой итерации фиксируется урок (record_lesson):
проверенная гипотеза, результат измерения, установленная причина неудачи,
применённый инструмент, ограничения, ссылки на доказательства и условия
повторного применения. Неподтверждённые выводы НЕ получают статус
проверенных знаний: агентские записи создаются в status=proposed и ждут
валидации владельца (семантика knowledge.py), доказательства измерения —
в refs.

§6.3: выводы о подходах — только для класса задач (scope задачи и метка
класса), одна успешная попытка не даёт глобального вывода: в записи
указывается, что наблюдение единично.
"""
from __future__ import annotations

import re

_LESSON_TITLE_MAX = 200


def _tokens(text: str) -> set[str]:
    return set(re.findall(r"[а-яёa-z0-9]{4,}", (text or "").lower()))


def record_lesson(goal_id: str, *, strategy: str, outcome: str,
                  hypothesis: str = "", observed=None, target=None,
                  cause: dict | None = None, tools: list[str] | None = None,
                  constraints: list[str] | None = None,
                  evidence_refs: list[str] | None = None,
                  task_class: str = "", actor: str = "goal-loop") -> dict | None:
    """Сохранить опыт значимой итерации (§6.2). outcome="failed" — памятка-
    неудача (pitfall), outcome="success" — удачный подход (practice,
    с пометкой о единичности наблюдения). Возвращает запись knowledge."""
    try:
        from server import knowledge
        scope = f"task:{goal_id}"
        refs = [r for r in (evidence_refs or []) if str(r).strip()][:10]
        if outcome == "success":
            title = (f"Подход «{strategy}» дал целевой эффект "
                     f"(цель {goal_id})")[:_LESSON_TITLE_MAX]
            body = (f"Единичное наблюдение: подход «{strategy}» достиг "
                    f"критерия (observed={observed}, target={target}). "
                    "Не глобальный вывод: одна успешная попытка. "
                    "Применимость — для класса задач: "
                    f"{task_class or 'уточнить по следующим целям'}.")
            payload_kind = "practice"
        else:
            label = (cause or {}).get("label") or "причина не установлена"
            obs = "; ".join((cause or {}).get("observations") or [])[:600]
            title = (f"Стратегия «{strategy}» неэффективна: {label} "
                     f"(цель {goal_id})")[:_LESSON_TITLE_MAX]
            body = (f"Гипотеза: {hypothesis or '—'}. "
                    f"Результат измерения: observed={observed}, "
                    f"target={target}. Причина: {label}. Наблюдения: "
                    f"{obs or '—'}. Инструменты: "
                    f"{', '.join(tools or []) or '—'}. "
                    f"Доказательства: {', '.join(refs) or '—'}. "
                    "Не повторять идентичную попытку без новых обстоятельств.")
            payload_kind = "pitfall"
        return knowledge.create(dict(
            scope=scope,
            kind=payload_kind,
            status="proposed",  # §6.2: не «проверенное знание» без валидации
            title=title,
            body=body,
            source_task=goal_id,
            source="goal-run",
            refs=refs,
            applies_to=[task_class] if task_class else [],
            constraints=[str(c) for c in (constraints or [])][:10],
            revisit_if=("новые обстоятельства: изменение системы/данных, "
                        "другой вкладчик метрики"),
            tags=["goal-lesson", outcome],
            actor=actor))
    except Exception:
        return None


def lessons_for(goal_text: str, limit: int = 5) -> list[dict]:
    """Знания для планирования (§6.1): памятки-неудачи и удачные подходы,
    релевантные тексту цели, + отвергнутые решения реестра. Только видимые
    статусы; персональные области исключены."""
    out: list[dict] = []
    q = _tokens(goal_text)
    try:
        from server import knowledge
        for e in knowledge.list_entries(kind="pitfall") + \
                knowledge.list_entries(kind="practice"):
            if str(e.get("status") or "") not in knowledge.VISIBLE_STATUSES:
                continue
            if knowledge.is_personal_scope(e.get("scope")):
                continue
            blob = " ".join([str(e.get("title") or ""),
                             str(e.get("body") or ""),
                             " ".join(e.get("applies_to") or [])])
            if q & _tokens(blob):
                out.append(dict(
                    kid=e.get("id"), kind=e.get("kind"),
                    title=str(e.get("title") or ""),
                    body=str(e.get("body") or "")[:400],
                    status=e.get("status"), scope=e.get("scope"),
                    refs=list(e.get("refs") or [])))
    except Exception:
        pass
    try:
        from server import decisions
        for r in decisions.search(query=goal_text, limit=limit):
            if str(r.get("kind") or "") == "rejected":
                out.append(dict(
                    kid=r.get("id"), kind="rejected",
                    title=str(r.get("title") or r.get("topic") or ""),
                    body=str(r.get("body") or "")[:400],
                    status=r.get("status"), scope=r.get("scope"),
                    revisit_if=r.get("revisit_if") or "",
                    refs=[]))
    except Exception:
        pass
    return out[:limit]


def filter_skills(skills: list[dict], lessons: list[dict]) -> tuple[
        list[dict], list[str]]:
    """§6.4: навыки/стратегии из памяток-неудач не предлагаются без новых
    обстоятельств. Возвращает (оставшиеся навыки, предупреждения)."""
    kept, warnings = [], []
    for sk in skills or []:
        name = str(sk.get("name") or "")
        name_l = name.lower()
        variants = {name_l, name_l.replace("-", " "),
                    name_l.replace("_", " ")}
        hit = None
        for l in lessons:
            blob = f"{l.get('title') or ''} {l.get('body') or ''}".lower()
            if name and any(v and v in blob for v in variants):
                hit = l
                break
        if hit:
            warnings.append(
                f"навык «{name}» упомянут в опыте неудач ({hit.get('kid')}): "
                f"{(hit.get('title') or '')[:120]} — не предлагать без новых "
                "обстоятельств (§6.4)")
        else:
            kept.append(sk)
    return kept, warnings
