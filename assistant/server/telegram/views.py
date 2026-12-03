"""Экраны и клавиатуры бота (T953): главное меню, задачи, навыки, агенты,
система. Каждый экран возвращает (текст, клавиатура); данные — только из
реального API ассистента, фиктивные значения запрещены (п.10 ТЗ).
Навигация редактирует сообщение (editMessageText), чат не засоряется.
"""
from __future__ import annotations

import html

import httpx

from server import note_kind

API = "http://127.0.0.1:8700"

PAGE_SIZE = 5
STATUSES = ("active", "open", "blocked", "done", "all")

MARK = dict(open="•", in_progress="▶️", done="✅", blocked="⛔", waits_owner="✋",
            scheduled="⏰", archived="📦")
STATUS_RU = dict(open="В очереди", in_progress="Выполняется", done="Завершена",
                 blocked="Заблокирована", waits_owner="Нужен ваш ответ", scheduled="По расписанию",
                 archived="В архиве")


def esc(s) -> str:
    return html.escape(str(s or ""), quote=False)


def short_id(tid: str) -> str:
    """2026-11-13-T893 -> T893 (короткий id для кнопок и заголовков)."""
    tid = str(tid or "")
    return "T" + tid.rsplit("-T", 1)[-1] if "-T" in tid else tid


def kb(rows: list) -> dict:
    return dict(inline_keyboard=[
        [dict(text=t, callback_data=d) for t, d in row] for row in rows
    ])


async def api(method: str, path: str,
              payload: dict | None = None) -> tuple[int, dict]:
    """Локальный HTTP API ассистента (как notify._api)."""
    async with httpx.AsyncClient(timeout=20) as cl:
        r = await cl.request(method, API + path, json=payload)
        try:
            return r.status_code, r.json()
        except Exception:
            return r.status_code, dict()


def fmt_dt(iso: str) -> str:
    """RFC 3339 -> «14.11, 10:29» по МСК (правило T674)."""
    from datetime import datetime
    from zoneinfo import ZoneInfo
    try:
        dt = datetime.fromisoformat(str(iso or ""))
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=ZoneInfo("UTC"))
        msk = dt.astimezone(ZoneInfo("Europe/Moscow"))
        return msk.strftime("%d.%m, %H:%M")
    except Exception:
        return "—"


def _plan_progress(t: dict) -> str:
    plan = t.get("plan") or []
    flat = []

    def walk(items):
        for it in items or []:
            flat.append(it)
            walk(it.get("children"))
    walk(plan)
    if not flat:
        return ""
    done = sum(1 for it in flat if it.get("done"))
    return f"\n📋 План: {done}/{len(flat)} шагов выполнено"


def main_menu() -> tuple[str, dict]:
    """Главный экран: краткий статус + основные действия (синхронно данные
    не тянет — счётчики заполняет refresh ниже; первый показ не блокирует)."""
    text = ("🤖 <b>Ассистент</b>\n"
            "Управление задачами, навыками и агентами.\n"
            "<i>Нажмите 🔄 Обновить для актуальных счётчиков.</i>")
    return text, kb([
        [("➕ Новая задача", "b:new"), ("📋 Задачи", "b:tasks:active:0")],
        [("🧠 Навыки", "b:skills"), ("🤖 Агенты", "b:agents")],
        [("Мои дела", "b:chief")],
        [("📊 Система", "b:system"), ("🔔 Настройки", "b:settings")],
        [("ℹ️ Справка", "b:help")],
    ])


async def main_menu_refresh() -> tuple[str, dict]:
    """Главное меню с реальными счётчиками (GET /api/tasks, /api/agents)."""
    st, tasks = await api("GET", "/api/tasks")
    st2, ag = await api("GET", "/api/agents")
    if st != 200:
        return "API ассистента недоступен", kb([[("🔄 Обновить", "b:menu")]])
    prog = [t for t in tasks if t.get("status") == "in_progress"]
    open_t = [t for t in tasks if t.get("status") == "open"]
    blocked = [t for t in tasks if t.get("status") == "blocked"]
    agents = ((ag or {}).get("agents") or {})
    working = sum(1 for a in agents.values() if a.get("active"))
    enabled = sum(1 for a in agents.values() if a.get("enabled"))
    text = (f"🤖 <b>Ассистент</b>\n\n"
            f"▶️ В работе: <b>{len(prog)}</b>\n"
            f"• В очереди: <b>{len(open_t)}</b>\n"
            f"⛔ Ждут решения: <b>{len(blocked)}</b>\n"
            f"🤖 Агентов включено: <b>{enabled}</b>, занято: <b>{working}</b>")
    return text, kb([
        [("➕ Новая задача", "b:new"), ("📋 Задачи", "b:tasks:active:0")],
        [("🧠 Навыки", "b:skills"), ("🤖 Агенты", "b:agents")],
        [("Мои дела", "b:chief")],
        [("📊 Система", "b:system"), ("🔔 Настройки", "b:settings")],
        [("🔄 Обновить", "b:menu")],
    ])


def _cat_tasks(tasks: list, cat: str) -> list:
    if cat == "active":
        return [t for t in tasks if t.get("status") == "in_progress"]
    if cat == "blocked":
        return [t for t in tasks if t.get("status") in ("blocked", "waits_owner")]
    return [t for t in tasks if t.get("status") == cat]


def _cat_title(cat: str) -> str:
    return dict(active="Активные", open="В очереди", blocked="Ждут решения",
                done="Завершённые", all="Все задачи").get(cat, cat)


async def task_list(cat: str = "active", page: int = 0) -> tuple[str, dict]:
    """Список задач категории с пагинацией (5 на страницу)."""
    cat = cat if cat in STATUSES else "active"
    st, tasks = await api("GET", "/api/tasks")
    if st != 200:
        return f"ошибка API: {st}", kb([[("🏠 Меню", "b:menu")]])
    sel = _cat_tasks(tasks, cat) if cat != "all" else list(tasks)
    sel.sort(key=lambda t: str(t.get("updated") or ""), reverse=True)
    total = len(sel)
    pages = max(1, (total + PAGE_SIZE - 1) // PAGE_SIZE)
    page = max(0, min(page, pages - 1))
    chunk = sel[page * PAGE_SIZE:(page + 1) * PAGE_SIZE]
    head = f"📋 <b>{_cat_title(cat)}</b> — всего: <b>{total}</b>"
    if cat == "active":
        open_n = len(_cat_tasks(tasks, "open"))
        if open_n:
            head += f", в очереди ещё {open_n}"
    if not chunk:
        text = head + "\n<i>Пусто.</i>"
    else:
        lines = [head, "<i>Нажмите на задачу — карточка и действия</i>"]
        for t in chunk:
            mark = MARK.get(t.get("status"), "•")
            assignee = t.get("assignee") or "—"
            label = f"{mark} {short_id(t['id'])} — {esc((t.get('title') or t.get('body') or '')[:48])}"
            lines.append(label)
    rows = []
    if chunk:
        rows.append([(short_id(t["id"]), f"b:task:{t['id']}") for t in chunk])
    nav = []
    if page > 0:
        nav.append(("◀️", f"b:tasks:{cat}:{page - 1}"))
    if page < pages - 1:
        nav.append(("▶️", f"b:tasks:{cat}:{page + 1}"))
    if nav:
        rows.append(nav)
    cats = [(t, f"b:tasks:{c}:{0}")
            for t, c in (("Актив", "active"), ("Очередь", "open"),
                         ("Ждут", "blocked"), ("Все", "all")) if c != cat]
    if cats:
        rows.append(cats)
    rows.append([("🏠 Меню", "b:menu")])
    return "\n".join(lines) if chunk else text, kb(rows)


def _task_kb(t: dict) -> dict:
    """Контекстные кнопки карточки: только применимые к статусу (п.10 ТЗ)."""
    tid = t["id"]
    status = t.get("status")
    rows = []
    # Уточнить можно и завершённую: API возвращает её в работу (main.py note)
    if status in ("open", "in_progress", "blocked", "waits_owner", "done"):
        rows.append([("💬 Уточнить", f"b:task:{tid}:note")])
    if t.get("plan"):
        rows.append([("📋 План", f"b:task:{tid}:plan")])
    if t.get("result"):
        rows.append([("📄 Результат", f"b:task:{tid}:result")])
    act = []
    if status in ("open", "in_progress", "blocked"):
        act.append(("⏹ Закрыть", f"b:task:{tid}:done"))
    if status in ("done", "blocked"):
        act.append(("↩️ В очередь", f"b:task:{tid}:open"))
    if act:
        rows.append(act)
    rows.append([("🔄 Обновить", f"b:task:{tid}"),
                 ("⬅️ К списку", "b:tasks:active:0")])
    rows.append([("🏠 Меню", "b:menu")])
    return kb(rows)


async def task_card(tid: str) -> tuple[str, dict | None]:
    """Карточка задачи: статус, исполнитель, описание, прогресс, итог."""
    st, t = await api("GET", f"/api/tasks/{tid}")
    if st != 200:
        return f"Задача {short_id(tid)} не найдена (возможно, удалена)", \
            kb([[("⬅️ К списку", "b:tasks:active:0"), ("🏠 Меню", "b:menu")]])
    mark = MARK.get(t.get("status"), "•")
    body = esc((t.get("title") or t.get("body") or "").strip()[:300])
    if (t.get("body") or "").strip() and len(t["body"]) > 300:
        body += "…"
    lines = [f"📌 <b>{short_id(tid)}</b> — {body}",
             f"Статус: {mark} {STATUS_RU.get(t.get('status'), t.get('status'))}",
             f"Исполнитель: {esc(t.get('assignee') or '—')}",
             f"Создана: {fmt_dt(t.get('created'))}"]
    if t.get("body") and t.get("title"):
        lines.append("\n" + esc(t["body"].strip()[:300]))
    lines.append(_plan_progress(t))
    if t.get("result"):
        lines.append(f"\n<b>Итог:</b> {esc(str(t['result'])[:300])}"
                     + ("…" if len(str(t['result'])) > 300 else ""))
    notes = t.get("notes") or []
    if notes:
        lines.append(f"\n💬 Сообщений в задаче: {len(notes)}")
        texts = [str(n.get("text") if isinstance(n, dict) else n) for n in notes]
        recent_owner = note_kind.owner_updates({"notes": texts})[-3:]
        show = {row["index"] for row in recent_owner} | set(range(max(0, len(notes) - 2), len(notes)))
        for i in sorted(show):
            raw = texts[i]
            owner = note_kind.is_owner_note(raw)
            one = " ".join(note_kind.content(raw).removeprefix("[агент]").split())
            who = "👤" if owner else "🤖"
            lines.append(f"{who} {esc(one[:140])}"
                         + ("…" if len(one) > 140 else ""))
    if attachments := t.get("attachments"):
        lines.append(f"📎 Вложений: {len(attachments)}")
    return "\n".join(lines), _task_kb(t)


async def task_plan(tid: str) -> tuple[str, dict]:
    st, t = await api("GET", f"/api/tasks/{tid}")
    if st != 200:
        return "Задача не найдена", kb([[("🏠 Меню", "b:menu")]])
    plan = t.get("plan") or []
    if not plan:
        return (f"📋 {short_id(tid)}: плана пока нет\n"
                "<i>Появится, когда исполнитель составит его.</i>"), \
            kb([[("⬅️ К задаче", f"b:task:{tid}")]])
    lines = [f"📋 <b>План {short_id(tid)}</b>"]

    def walk(items, depth):
        for it in items or []:
            box = "☑" if it.get("done") else "☐"
            lines.append("  " * depth + f"{box} {esc((it.get('text') or '')[:60])}")
            walk(it.get("children"), depth + 1)
    walk(plan, 0)
    return "\n".join(lines[:40]), kb([[("⬅️ К задаче", f"b:task:{tid}")]])


async def _report_full(tid: str) -> str:
    """Полный текст итогового отчёта (T981): GET /api/tasks/<id>/report
    (state/runtime/<id>-report.md, фолбэк result). Недоступен/пуст — ''."""
    st, r = await api("GET", f"/api/tasks/{tid}/report")
    if st == 200:
        return str((r or {}).get("text") or "").strip()
    return ""


def split_chunks(text: str, size: int = 3800) -> list[str]:
    """Нарезка длинного текста по строкам под лимит сообщения (4096).
    Общий хелпер — используется и ботом (кнопка «Результат»), и каналом
    уведомлений (notify.tg_send_long, T981)."""
    text = str(text or "").strip()
    if len(text) <= size:
        return [text] if text else []
    chunks: list[str] = []
    cur = ""
    for line in text.splitlines(keepends=True):
        while len(line) > size:
            chunks.append(line[:size])
            line = line[size:]
        if len(cur) + len(line) > size:
            chunks.append(cur)
            cur = ""
        cur += line
    if cur.strip():
        chunks.append(cur)
    return chunks


async def task_result(tid: str) -> tuple[str, dict, list[str]]:
    """Полный результат задачи (T981): источник — отчёт /report, фолбэк —
    result. Первая часть возвращается для edit_message, хвост — список
    строк для отправки отдельными сообщениями (send_result_rest)."""
    st, t = await api("GET", f"/api/tasks/{tid}")
    if st != 200:
        return "Задача не найдена", kb([[("🏠 Меню", "b:menu")]]), []
    res = (await _report_full(tid)) or str(t.get("result") or "").strip()
    if not res:
        return (f"📄 {short_id(tid)}: результата пока нет"
                + (" — задача ещё в работе." if t.get("status") == "in_progress"
                   else ".")), kb([[("⬅️ К задаче", f"b:task:{tid}")]]), []
    # F001 (rework T981): экранируем ДО нарезки — esc раздувает спецсимволы
    # (&, <, >) до 4×, и кусок 3800 знаков после esc перерастал лимит 4000
    # (send_message режет text[:4000] — тихая потеря хвоста сообщения).
    parts = split_chunks(esc(res))
    head = f"📄 <b>Результат {short_id(tid)}</b>"
    if len(parts) > 1:
        head += f" — часть 1/{len(parts)}"
    nav = kb([[("⬅️ К задаче", f"b:task:{tid}")], [("🏠 Меню", "b:menu")]])
    return head + "\n\n" + parts[0], nav, parts[1:]


async def send_result_rest(tid: str, chat: str, cl: "TgClient",
                           parts: list[str]) -> None:
    """Хвост результата отдельными сообщениями (T981): Telegram не умеет
    скроллить длинный текст в одном сообщении — части шлём следом."""
    total = len(parts) + 1
    for i, ch in enumerate(parts, 2):
        # куски уже экранированы (esc до нарезки, F001 rework T981)
        await cl.send_message(
            chat, f"📄 <b>Результат {short_id(tid)}</b> — часть {i}/{total}\n\n"
                  + ch)


async def skills_list() -> tuple[str, dict]:
    """Каталог навыков (только включённые), кнопка на каждый."""
    st, items = await api("GET", "/api/skills")
    if st != 200:
        return f"ошибка API: {st}", kb([[("🏠 Меню", "b:menu")]])
    skills = [s for s in items if s.get("enabled") is not False]
    skills.sort(key=lambda s: str(s.get("name") or ""))
    lines = [f"🧠 <b>Навыки</b> — доступно: <b>{len(skills)}</b>",
             "<i>Нажмите на навык — описание и запуск</i>"]
    for s in skills[:12]:
        title = s.get("title") or s.get("name")
        lines.append(f"• {esc(str(title)[:50])}")
    if len(skills) > 12:
        lines.append(f"<i>…и ещё {len(skills) - 12}</i>")
    rows = [[(short_skill_label(s), f"b:skill:{s['name']}")]
            for s in skills[:12]]
    rows.append([("🏠 Меню", "b:menu")])
    return "\n".join(lines), kb(rows)


def short_skill_label(s: dict) -> str:
    return esc(str(s.get("title") or s.get("name") or "")[:36])


async def skill_card(name: str) -> tuple[str, dict | None]:
    """Карточка навыка: описание, расписание, параметры, запуск."""
    st, s = await api("GET", f"/api/skills/{name}")
    if st != 200:
        return f"Навык «{esc(name)}» не найден", kb([[("⬅️ К навыкам", "b:skills")]])
    title = s.get("title") or name
    lines = [f"🧠 <b>{esc(str(title)[:60])}</b>"]
    body = (s.get("text") or "").strip()
    if body:
        lines.append("\n" + esc(body[:400]) + ("…" if len(body) > 400 else ""))
    meta_bits = []
    if s.get("run_mode"):
        meta_bits.append(f"режим: {s['run_mode']}")
    if s.get("schedule_text"):
        meta_bits.append(f"расписание: {s['schedule_text']}")
    if s.get("duration_min"):
        meta_bits.append(f"~{s['duration_min']} мин")
    if meta_bits:
        lines.append("\n" + esc(" · ".join(meta_bits)))
    inputs = s.get("inputs") or []
    req = [i for i in inputs if i.get("required")]
    if inputs:
        lines.append(f"\nПараметров: {len(inputs)}"
                     + (f", обязательных: {len(req)}" if req else " (все опциональны)"))
    rows = [[("▶️ Запустить", f"b:skillrun:{name}")]]
    if s.get("schedule_text"):
        rows.append([("⏰ Расписание", f"b:skillinfo:{name}")])
    rows.append([("⬅️ К навыкам", "b:skills"), ("🏠 Меню", "b:menu")])
    return "\n".join(lines), kb(rows)


async def skill_run(name: str) -> tuple[str, dict]:
    """Запуск навыка: обязательные параметры без значений по умолчанию
    запрашиваются пошагово (это делает router); здесь — запуск с тем,
    что передано. Возвращает (текст, клавиатура)."""
    st, r = await api("POST", f"/api/skills/{name}/run", dict(inputs=None))
    if st == 429:
        return ("⏳ Этот навык недавно запускался — защита от дубля.\n"
                "Повторите через минуту."), kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    if st == 400:
        msg = esc(str((r or {}).get("detail") or "не удалось создать задачу")[:200])
        return f"Не запущено: {msg}", kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    if st != 200:
        return f"ошибка API: {st}", kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    tid = r.get("id")
    return (f"✅ <b>Задача навыка создана</b>\n"
            f"{short_id(tid)} — поставлена в очередь."), \
        kb([[("📂 Открыть задачу", f"b:task:{tid}")],
            [("➕ Ещё навык", "b:skills"), ("🏠 Меню", "b:menu")]])


async def agents_view() -> tuple[str, dict]:
    """Состояние агентов: enabled/занятость/слоты (п.14 ТЗ — не путать
    «включён» с «работает»)."""
    st, ag = await api("GET", "/api/agents")
    if st != 200:
        return f"ошибка API: {st}", kb([[("🏠 Меню", "b:menu")]])
    agents = (ag or {}).get("agents") or {}
    lines = ["🤖 <b>Агенты</b>"]
    rows = []
    for name in sorted(agents):
        a = agents[name] or dict()
        active = int(a.get("active") or 0)
        if not a.get("enabled"):
            mark = "⚪ отключён"
        elif active:
            mark = f"🟢 работает ({active})"
        else:
            mark = "🟢 свободен"
        caps = ",".join(a.get("caps") or [])
        lines.append(f"{mark} <b>{esc(name)}</b> <i>{esc(caps)}</i>")
        rows.append([(name, f"b:agent:{name}")])
    rows.append([("🔄 Обновить", "b:agents"), ("🏠 Меню", "b:menu")])
    return "\n".join(lines), kb(rows)


async def agent_card(name: str) -> tuple[str, dict]:
    st, ag = await api("GET", "/api/agents")
    if st != 200:
        return f"ошибка API: {st}", kb([[("⬅️ К агентам", "b:agents")]])
    a = ((ag or {}).get("agents") or {}).get(name)
    if a is None:
        return f"Агент «{esc(name)}» не найден", kb([[("⬅️ К агентам", "b:agents")]])
    enabled = bool(a.get("enabled"))
    active = int(a.get("active") or 0)
    if not enabled:
        state = "⚪ Отключён (новые задачи не берёт)"
    elif active:
        state = f"🟢 Работает — активных задач: {active}"
    else:
        state = "🟢 Включён, свободен"
    lines = [f"🤖 <b>{esc(name)}</b>",
             state,
             f"Возможности: {esc(','.join(a.get('caps') or []) or '—')}",
             f"Слоты живые: {','.join(map(str, a.get('alive_slots') or [])) or '—'}"]
    if a.get("load") is not None:
        lines.append(f"Загрузка: {a.get('load')}")
    rows = []
    if enabled:
        rows.append([("⏸ Отключить", f"b:agentoff:{name}")])
    else:
        rows.append([("▶️ Включить", f"b:agenton:{name}")])
    rows.append([("⬅️ К агентам", "b:agents"), ("🏠 Меню", "b:menu")])
    return "\n".join(lines), kb(rows)


async def system_view() -> tuple[str, dict]:
    """Состояние системы (GET /api/health): сервис, циклы, очередь."""
    st, h = await api("GET", "/api/health")
    if st != 200:
        return f"API недоступен: HTTP {st}", kb([[("🔄 Обновить", "b:system")],
                                                [("🏠 Меню", "b:menu")]])
    ok = bool(h.get("ok"))
    q = h.get("search_index") or dict()
    by = q.get("by_status") or dict()
    lines = ["📊 <b>Система</b>",
             f"Сервис: {'🟢 работает' if ok else '🔴 проблемы'}",
             f"Задач в работе: <b>{by.get('in_progress', 0)}</b>"
             f" · в очереди: <b>{by.get('open', 0)}</b>"
             f" · ждут: <b>{by.get('blocked', 0)}</b>",
             f"Всего задач: {q.get('tasks', 0)}"]
    if h.get("loop_alive"):
        lines.append("Фоновые циклы: 🟢 живы")
    else:
        lines.append("Фоновые циклы: 🔴 не отвечают")
    if h.get("code", dict()).get("restart_needed"):
        lines.append("⚠️ Есть неприменённые правки кода (нужен рестарт)")
    stuck = (h.get("stuck_tasks") or dict()).get("total") or 0
    if stuck:
        lines.append(f"⚠️ Подозрительных задач: {stuck}")
    return "\n".join(lines), kb([[("🔄 Обновить", "b:system")],
                                 [("🏠 Меню", "b:menu")]])


HELP = (
    "ℹ️ <b>Как пользоваться</b>\n"
    "➕ Новая задача — отправьте текст поручения одним сообщением.\n"
    "📋 Задачи — список по категориям, карточка с действиями:\n"
    "   уточнить, план, результат, закрыть, вернуть в очередь.\n"
    "🧠 Навыки — запуск типовых сценариев с параметрами.\n"
    "🤖 Агенты — кто включён и чем занят.\n"
    "📊 Система — состояние сервиса.\n\n"
    "Текстовые команды тоже работают: /list /task /new /note /done /open\n"
    "📅 /dayplan — план «Сегодня» с кнопкой перестройки.\n"
    "«ID: текст» — быстрое уточнение к задаче.\n\n"
    "<i>Меню навигации редактирует одно сообщение — чат остаётся чистым.</i>"
)


async def settings_view() -> tuple[str, dict]:
    """Настройки уведомлений (просмотр; правка — в веб-панели /api/settings)."""
    from server.telegram import auth as auth_mod
    tg = auth_mod._tg_section()
    lines = ["🔔 <b>Настройки уведомлений</b>",
             f"Telegram: {'🟢 включён' if tg.get('enabled') else '⚪ выключен'}",
             f"Доверенный чат: {tg.get('chat_id') or '— (выучится с первого сообщения)'}"]
    users = auth_mod.allowed_users()
    if users:
        lines.append(f"Allowlist user_id: {len(users)} шт.")
    lines.append("\nПолная настройка каналов — веб-панель: «⚙ Подключения».")
    return "\n".join(lines), kb([[("🏠 Меню", "b:menu")]])
