"""Маршрутизация обновлений Telegram (T953): команды, callback-кнопки,
флоу ввода (новая задача, уточнение, параметры навыка).

Безопасность: каждый update проверяется auth.is_allowed; каждое действие
кнопкой перепроверяет актуальный статус объекта (устаревшая кнопка после
изменения объекта не срабатывает); создание задачи идемпотентно по
update_id (state.offset). Ответ на callback отправляется сразу.
"""
from __future__ import annotations

import logging
import re

from server.telegram import auth, state, stt, views
from server.telegram.client import TgClient
from server import config, digests as digests_mod, voice

log = logging.getLogger("telegram")

_INTENT_LABEL = {
    "new_task": "новая задача",
    "add_note": "уточнение к задаче",
    "show_status": "статус задачи",
    "draft_response": "черновик ответа",
}

NOTE_RE = re.compile(
    r"^([A-Za-z]?\d{4}-\d{1,2}-\S+|T[\w-]+)\s*[:\-–]\s*(.+)$", re.S)
PHOTO_TASK_RE = re.compile(r"^(\d{4}-\d{2}-\d{2}-T\d+)(?:\s*:\s*(.*))?$", re.S)


async def create_task(text: str, attachments: list[str] | None = None) \
        -> tuple[int, dict]:
    payload = dict(text=text, source="telegram")
    if attachments:
        payload.update(attachments=list(attachments))
    return await views.api("POST", "/api/tasks", payload)


def _created_kb(tid: str) -> dict:
    return views.kb([
        [("📂 Открыть задачу", f"b:task:{tid}")],
        [("➕ Ещё задача", "b:new"), ("🏠 Меню", "b:menu")],
    ])


async def _note_receipt(chat: str, tid: str, text: str, cl: TgClient) -> None:
    row = [("📂 Открыть задачу", f"b:task:{tid}")]
    if state.get(chat).get("mode") == "note":
        row.append(("Готово", f"b:task:{tid}:note_done"))
    sent = await cl.send_message(chat, text, views.kb([row]))
    if sent and sent.get("message_id"):
        state.bind_message(chat, sent["message_id"], tid)


async def handle_message(msg: dict, cl: TgClient, update_id: int = 0) -> None:
    """Обычное сообщение: команды, флоу ввода, «ID: текст»."""
    chat = str((msg.get("chat") or {}).get("id") or "")
    text = str(msg.get("text") or "").strip()
    user = str(((msg.get("from") or {}).get("id")) or "")
    if not chat:
        return
    cfg = auth._tg_section()
    if not auth.is_allowed(user, chat, cfg):
        await cl.send_message(chat, "⛔ Это личный ассистент — доступ "
                                    "только для владельца.")
        return
    if text.split(maxsplit=1)[:1] == ["/loom"]:
        from server.telegram import loom
        await loom.handle(msg, user, chat, cfg, text, cl)
        return
    voice = msg.get("voice") or msg.get("audio")
    if voice and not text:
        await _voice_input(chat, voice, cl, user=user, update_id=update_id)
        return
    photo = msg.get("photo") or []
    doc = msg.get("document")
    if photo or (doc and str(doc.get("mime_type") or "").startswith("image/")):
        # бага T1245: фото владельца раньше молча терялись здесь
        await _photo_input(chat, msg, cl)
        return
    if not text:
        return
    reply = (msg.get("reply_to_message") or {}).get("message_id")
    if reply and not text.startswith("/"):
        tid = state.task_for_reply(chat, int(reply or 0))
        if tid:
            http, _r = await views.api(
                "POST", f"/api/tasks/{tid}/note",
                dict(text=text, resume=True))
            if http == 200:
                await _note_receipt(chat, tid, f"✅ Уточнение добавлено к {views.short_id(tid)}.", cl)
            else:
                await cl.send_message(
                    chat, f"Не получилось (HTTP {http}). "
                          f"Задача: {views.short_id(tid)}")
            return
    if text.split(maxsplit=1)[0].split("@")[0].lower() in {
        "/affairs", "/affair", "/affair_status", "/affair_decide",
    }:
        if (msg.get("chat") or {}).get("type") != "private":
            await cl.send_message(chat, "Команды «Мои дела» доступны в личном чате с ботом.")
        elif not auth.is_owner(user, chat, cfg):
            await cl.send_message(chat, "Раздел «Мои дела» доступен владельцу.")
        else:
            await _chief_command(text, chat, str(msg.get("message_id") or ""), cl)
        return
    if text.startswith("/"):
        await _command(text, chat, cl)
        return
    m = NOTE_RE.match(text)
    if m:
        reply = await _legacy_command(f"/note {m.group(1)} {m.group(2)}")
        await cl.send_message(chat, reply)
        return
    st_ = state.get(chat)
    mode = st_.get("mode") or ""
    if mode == "new_task":
        files = list(st_.get("files") or [])
        http, t = await create_task(text, files or None)
        if http == 200 and t.get("id"):
            state.clear(chat)
            await cl.send_message(
                chat, f"✅ <b>Задача создана</b>\n"
                      f"{views.short_id(t['id'])} — "
                      f"{views.STATUS_RU.get(t.get('status'), 'в очереди')}\n",
                _created_kb(t["id"]))
        else:
            await cl.send_message(chat, f"Не удалось создать задачу "
                                        f"(HTTP {http}). Попробуйте ещё раз.")
        return
    if mode == "note":
        tid = st_.get("task_id") or ""
        http, _ = await views.api("POST", f"/api/tasks/{tid}/note",
                                  dict(text=text, resume=True))
        if http == 200:
            state.set(chat)
            await _note_receipt(chat, tid, f"✅ Уточнение добавлено к {views.short_id(tid)}.", cl)
        else:
            await cl.send_message(chat, f"Не получилось (HTTP {http}). "
                                        f"Проверьте задачу: {views.short_id(tid)}")
        return
    if mode == "skill":
        await _skill_input(chat, text, cl)
        return
    # ТЗ п.8.1 (уточнение владельца 14.11): полноценный текст = новая задача,
    # без пошаговой формы и без меню-угадайки.
    await _quick_create(chat, text, cl)


async def _quick_create(chat: str, text: str, cl: TgClient) -> None:
    """Быстрое создание: текст владельца = новая задача (ТЗ п.8.1)."""
    http, t = await create_task(text)
    if http == 200 and t.get("id"):
        state.clear(chat)
        await cl.send_message(
            chat, f"✅ <b>Задача создана</b>\n"
                  f"{views.short_id(t['id'])} — "
                  f"{views.STATUS_RU.get(t.get('status'), 'в очереди')}\n",
            _created_kb(t["id"]))
    else:
        await cl.send_message(
            chat, f"⚠️ Не удалось создать задачу (HTTP {http}). "
                  "Попробуйте ещё раз или нажмите «➕ Новая задача».",
            views.kb([[("➕ Новая задача", "b:new")], [("🏠 Меню", "b:menu")]]))


async def _download_image(cl: TgClient, file_id: str) -> tuple[str, str] | None:
    """Скачать фото/изображение из Telegram и сохранить в state/inbox
    (бага T1245: фото от владельца раньше терялись молча).
    Возвращает (имя файла, rel внутри inbox) или None при сбое."""
    name, data = await cl.get_file(file_id)
    if not data:
        return None
    from server import store
    rel = store.save_inbox_attachment(name or "photo.jpg", data)
    return (name or "photo.jpg", rel)


async def _photo_input(chat: str, m: dict, cl: TgClient) -> None:
    """Фото/изображение от владельца: скачать в inbox и прицепить —
    как уточнение к задаче (reply или mode=note), к новой задаче
    (mode=new_task — копим до текста), по подписи — новая задача,
    одиночное фото без контекста — подсказка."""
    photo = m.get("photo") or []
    doc = m.get("document")
    caption = str(m.get("caption") or "").strip()
    group = str(m.get("media_group_id") or "")
    album_key = f"album:{group}" if group else ""
    caption_task = PHOTO_TASK_RE.fullmatch(caption)
    reply = (m.get("reply_to_message") or dict()).get("message_id")
    tid = state.task_for_reply(chat, reply) if reply else ""
    if caption_task:
        tid, caption = caption_task[1], caption_task[2] or ""
    elif not tid and album_key:
        tid = state.task_for_reply(chat, album_key)
    st_ = state.get(chat)
    if not tid and st_.get("mode") == "note":
        tid = st_.get("task_id") or ""
    if photo:  # массив размеров отсортирован по возрастанию — берём наибольший
        file_id = str((photo[-1] or dict()).get("file_id") or "")
    else:
        file_id = str(doc.get("file_id") or "")
    got = await _download_image(cl, file_id) if file_id else None
    if not got:
        await cl.send_message(
            chat, "⚠️ Не удалось скачать фото из Telegram. "
                  "Попробуйте отправить ещё раз.")
        return
    name, rel = got
    if tid:
        note_text = "📷 Фото от владельца"
        if caption:
            note_text += ": " + caption
        note_text += f"\n\n![Фото от владельца](/api/inbox/{rel})"
        http, _r = await views.api(
            "POST", f"/api/tasks/{tid}/note",
            dict(text=note_text, attachments=[rel], resume=True))
        if http == 200:
            if album_key:
                state.bind_message(chat, album_key, tid)
            if st_.get("mode") == "note" and st_.get("task_id") == tid:
                state.set(chat)
            await _note_receipt(chat, tid, f"📷 Фото добавлено к {views.short_id(tid)}.", cl)
        else:
            await cl.send_message(
                chat, f"Фото скачано, но добавить к {views.short_id(tid)} "
                      f"не получилось (HTTP {http}).")
        return
    if (st_.get("mode") or "") == "new_task":
        files = list(st_.get("files") or []) + [rel]
        state.set(chat, files=files)
        await cl.send_message(
            chat, f"📷 Фото сохранено ({views.esc(name)}).\n"
                  "Теперь пришлите <b>текст задачи</b> — фото приложится "
                  "к ней автоматически.")
        return
    if caption:
        http, t = await create_task(caption, [rel])
        if http == 200 and t.get("id"):
            state.clear(chat)
            if album_key:
                state.bind_message(chat, album_key, t["id"])
            await cl.send_message(
                chat, f"✅ <b>Задача создана</b> (с фото)\n"
                      f"{views.short_id(t['id'])}",
                _created_kb(t["id"]))
        else:
            await cl.send_message(
                chat, f"Фото получено, но задачу создать не удалось "
                      f"(HTTP {http}). Попробуйте ещё раз.")
        return
    await cl.send_message(
        chat, f"📷 Фото сохранено ({views.esc(name)}).\n"
              "Как его использовать:\n"
              "• ответьте <b>реплаем</b> на сообщение нужной задачи — фото "
              "уйдёт туда уточнением;\n"
              "• или пришлите фото ещё раз <b>с подписью</b> — создам новую "
              "задачу с этим фото.")


async def _voice_input(chat: str, voice_msg: dict, cl: TgClient,
                       user: str = "", update_id: int = 0) -> None:
    """Голосовое/аудио сообщение: конвейер voice (T1512) — STT -> интент ->
    подтверждение -> исполнение. Без настроенного STT — честный отказ,
    а не молчание. Повторная доставка update не создаёт вторую задачу
    (idempotency_key = tg update_id, подтверждение идемпотентно)."""
    actor = f"telegram:{user or 'owner'}"
    vcfg = voice.voice_settings()
    if not vcfg["enabled"]:
        await cl.send_message(
            chat, "🎙 Голосовой ввод отключён настройкой "
                  "<code>voice_input.enabled</code>.\n\nПришлите задачу "
                  "<b>текстом</b> — её я понимаю.")
        return
    if not stt.stt_command():
        await cl.send_message(
            chat, "🎙 Голосовые сообщения пока не распознаю: механизм STT "
                  "не настроен.\n\nПришлите задачу <b>текстом</b> — её я "
                  "понимаю. Настроить распознавание можно в "
                  "<code>notify.telegram.stt_command</code> (например, "
                  "whisper-cli).")
        return
    await cl.send_message(chat, "🎙 Распознаю голосовое сообщение…")
    name, data = await cl.get_file(str(voice_msg.get("file_id") or ""))
    if not data:
        await cl.send_message(
            chat, "⚠️ Не удалось скачать файл из Telegram. "
                  "Пришлите текстом.")
        return
    suffix = ("." + str(name).rsplit(".", 1)[-1]) if "." in str(name) else ".ogg"
    mime = str(voice_msg.get("mime_type") or "")
    duration = voice_msg.get("duration")
    try:
        media = voice.validate_media(len(data), duration, mime, suffix)
        req = voice.create_request(
            source="telegram", actor=actor, media=media, chat=chat,
            idempotency_key=f"tg-update:{update_id}" if update_id else "")
    except voice.VoiceError as e:
        await cl.send_message(chat, f"⚠️ {views.esc(e.message)} "
                                    "Пришлите текстом.")
        return
    if req.get("status") == "confirmed":
        # повторная доставка уже обработанного голосового — дубля не будет
        tid = str(req.get("task_id") or "")
        await cl.send_message(
            chat, "ℹ️ Это голосовое уже обработано"
                  + (f" — задача {views.short_id(tid)}."
                     if tid else "."),
            views.kb([[("📂 Открыть задачу", f"b:task:{tid}")]] if tid else []))
        return
    if req.get("status") == "failed":
        await cl.send_message(
            chat, "⚠️ Не получилось распознать речь. Попробуйте ещё раз "
                  "или пришлите текстом.")
        return
    if req.get("status") != "transcribed":
        req = await voice.transcribe_request(req, data)
    if req["status"] != "transcribed":
        await cl.send_message(
            chat, "⚠️ Не получилось распознать речь. Попробуйте ещё раз "
                  "или пришлите текстом.")
        return
    intent = req.get("intent") or {}
    if not intent.get("requires_confirmation"):
        # например «статус T123» — безопасный интент, исполняем сразу
        try:
            req = voice.confirm(req["request_id"], actor)
        except voice.VoiceError as e:
            await cl.send_message(chat, f"⚠️ {views.esc(e.message)}")
            return
        res = req.get("result") or {}
        if req["status"] == "confirmed" and intent.get("kind") == "show_status":
            await cl.send_message(
                chat, f"🗣 {views.esc(req['transcript'][:200])}\n\n"
                      f"📋 Задача {views.short_id(str(res.get('task_id') or ''))}"
                      f" — статус: <b>{views.STATUS_RU.get(res.get('status'), res.get('status'))}</b>",
                views.kb([[("📂 Открыть задачу",
                            f"b:task:{res.get('task_id')}")]]))
        else:
            await cl.send_message(chat, "⚠️ Не получилось выполнить.")
        return
    state.set(chat, mode="confirm_task", text=req["transcript"],
              voice_request_id=req["request_id"])
    label = _INTENT_LABEL.get(intent.get("kind"), "новая задача")
    await cl.send_message(
        chat, f"🗣 <b>Распознано</b> ({views.esc(label)}):\n"
              f"«{views.esc(req['transcript'][:600])}»\n\n"
              "Выполнить?",
        views.kb([[("✅ Да", "b:confirm")], [("❌ Отмена", "b:cancel")]]))


async def _legacy_command(text: str) -> str:
    """Команды старого парсера (notify.handle_command) — совместимость."""
    from server import notify
    return await notify.handle_command(text, "telegram")


async def _chief_command(text: str, chat: str, message_id: str, cl: TgClient) -> None:
    from server import chief_api, chief_of_staff as chief

    command, _, argument = text.partition(" ")
    command = command.split("@")[0].lower()
    keyboard = None
    try:
        if command == "/affair":
            if not argument.strip() or not message_id:
                raise ValueError("Напишите /affair и название дела. Для личного дела добавьте personal.")
            area = "personal" if argument.startswith("personal ") else "work"
            title = argument.removeprefix("personal ").strip()
            entry = chief.Entry(type="Idea", area=area, source="telegram", title=title,
                                event_id=f"{chat}:{message_id}")
            row = chief.ingest(entry, "owner:telegram", owner=True)["entry"]
            output = f"Добавлено во входящие: {views.esc(row['title'])}"
        elif command == "/affair_status":
            row = chief.details(argument.strip())["entry"]
            lines = [f"<b>{views.esc(row['title'])}</b>"]
            statuses = {"INBOX": "Входящие", "NEEDS_CLARIFICATION": "Нужно уточнение",
                        "WAITING_OWNER": "Нужно решение", "WAITING_EXTERNAL": "Жду ответа",
                        "PLANNED": "Запланировано", "IN_PROGRESS": "В работе",
                        "VERIFYING": "На проверке", "DONE": "Готово", "DEFERRED": "Отложено",
                        "CANCELLED": "Отменено", "ARCHIVED": "В архиве"}
            lines.append(statuses[row["status"]])
            if row.get("task_id"):
                lines.append(f"Задача {views.esc(row['task_id'])}")
            for key in ("description", "next_action", "question"):
                if row.get(key):
                    lines.append(views.esc(row[key][:500]))
            lines.extend(views.esc(s["url"]) for s in row["sources"][-1:] if s["url"])
            if row["draft"]:
                draft = row["draft"]
                lines.append(f"Кому: {views.esc(draft['to'])}\nТема: {views.esc(draft['subject'])}")
                if row.get("dispatch") == "accepted":
                    lines.append("SMTP принял письмо.")
                elif row.get("dispatch") in {"unknown", "sending"}:
                    lines.append("Исход отправки уточняется.")
                elif row.get("dispatch") != "failed":
                    lines.append("Текст и отправка согласуются в разделе «Мои дела» в веб-приложении.")
                else:
                    lines.append("Проверка подтвердила сбой отправки.")
                await cl.send_message(chat, "\n".join(lines))
                body = draft["body"]
                escaped = views.esc(body)
                if len(escaped) <= 4000:
                    await cl.send_message(chat, escaped)
                else:
                    for start in range(0, len(body), 650):
                        await cl.send_message(chat, views.esc(body[start:start + 650]))
                return
            output = "\n".join(lines)
        elif command == "/affair_decide":
            params = argument.split()
            if len(params) != 3:
                raise ValueError("Формат: /affair_decide ID РЕВИЗИЯ approve|reject|defer")
            entry_id, revision, decision = params
            if chief.details(entry_id)["entry"]["action"] == "email_send" and decision == "approve":
                raise ValueError("Точный текст и отправка письма доступны в разделе «Мои дела» в веб-приложении.")
            row = chief.decide(entry_id, int(revision), decision)
            if row["action"] == "internal_task":
                row, task = chief.execute_internal(entry_id)
                chief_api.announce_task(task)
            output = f"Решение сохранено: {views.esc(row['title'])}"
            if row.get("task_id"):
                output += f" · задача {views.esc(row['task_id'])}"
        else:
            flags = argument.split()
            area = "personal" if "personal" in flags else "work"
            mode = next((flag for flag in flags if flag != "personal"), "")
            statuses = {
                "waiting": {"WAITING_EXTERNAL"},
                "decisions": {"WAITING_OWNER", "NEEDS_CLARIFICATION", "INBOX", "VERIFYING"},
            }.get(mode, {"IN_PROGRESS", "PLANNED", "WAITING_OWNER", "WAITING_EXTERNAL"})
            rows = [e for e in chief.view(area)["entries"] if e["status"] in statuses]
            lines = ["<b>Мои дела</b>"]
            buttons = [[("Нужно решение", "b:chief:decisions"), ("Жду ответа", "b:chief:waiting")]]
            for row in rows[:6]:
                lines.append(f"• {views.esc(row['title'][:100])}")
                if mode == "decisions":
                    if row["draft"]:
                        buttons.append([(f"Открыть письмо · {row['title'][:25]}", f"b:chief_item:{row['id']}")])
                    elif not row.get("task_id"):
                        base = f"b:chief_decide:{row['id']}:{row['revision']}"
                        buttons.append([(f"Подтвердить · {row['title'][:24]}", base + ":approve"),
                                        ("Отложить", base + ":defer")])
                        lines.append(f"<code>/affair_decide {row['id']} {row['revision']} approve</code>")
                    if row.get("question"):
                        lines.append(views.esc(row["question"][:200]))
                elif row.get("next_action"):
                    lines.append(views.esc(row["next_action"][:150]))
            if not rows:
                lines.append("В этом представлении пока нет дел.")
            if area == "work":
                keyboard = views.kb(buttons)
            output = "\n".join(lines)
    except (ValueError, KeyError) as exc:
        output = views.esc(str(exc))
    await cl.send_message(chat, output, keyboard)


async def _command(text: str, chat: str, cl: TgClient) -> None:
    parts = text.split(maxsplit=1)
    cmd = parts[0].lower().lstrip("/").split("@")[0]
    arg = (parts[1].strip() if len(parts) > 1 else "")
    if cmd in ("start", "menu"):
        t, kb_ = await views.main_menu_refresh()
        await cl.send_message(chat, t, kb_)
        state.set(chat, mode="menu")
    elif cmd == "help":
        await cl.send_message(chat, views.HELP)
    elif cmd == "new":
        if arg:
            http, t = await create_task(arg)
            if http == 200 and t.get("id"):
                state.clear(chat)
                await cl.send_message(
                    chat, f"✅ <b>Задача создана</b>\n{views.short_id(t['id'])}",
                    _created_kb(t["id"]))
            else:
                await cl.send_message(chat, f"Не удалось создать задачу (HTTP {http})")
        else:
            state.set(chat, mode="new_task")
            await cl.send_message(
                chat, "📝 <b>Новая задача</b>\nПришлите текст задачи следующим "
                      "сообщением.",
                views.kb([[("❌ Отмена", "b:cancel")]]))
    elif cmd in ("tasks", "list", "active"):
        cat = "active" if cmd == "active" else "active"
        t, kb_ = await views.task_list(cat, 0)
        await cl.send_message(chat, t, kb_)
    elif cmd == "skills":
        t, kb_ = await views.skills_list()
        await cl.send_message(chat, t, kb_)
    elif cmd == "agents":
        t, kb_ = await views.agents_view()
        await cl.send_message(chat, t, kb_)
    elif cmd == "digest":
        # Умные дайджесты (промпт 12/30, T1508): свежий preview в чат
        # владельца (владелец запрашивает сам — нового действия нет)
        if not config.DIGESTS_ENABLED:
            await cl.send_message(chat, "Дайджесты выключены.")
        else:
            try:
                dig = await _digest_preview()
                await cl.send_message(chat, dig)
            except Exception as exc:
                await cl.send_message(chat, views.esc("Дайджест не удался: " + str(exc)))
    elif cmd == "dayplan":
        # Автопланировщик дня (промпт 14/30, T1510): короткий план «Сегодня»
        t, kb_ = await _dayplan_view()
        await cl.send_message(chat, t, kb_)
    elif cmd == "status":
        t, kb_ = await views.system_view()
        await cl.send_message(chat, t, kb_)
    elif cmd == "settings":
        t, kb_ = await views.settings_view()
        await cl.send_message(chat, t, kb_)
    elif cmd == "cancel":
        state.clear(chat)
        await cl.send_message(chat, "Ок, ввод отменён.")
    elif cmd in ("task", "note", "done", "open", "ping"):
        await cl.send_message(chat, await _legacy_command(text))
    else:
        await cl.send_message(chat, await _legacy_command(text))


async def _skill_input(chat: str, text: str, cl: TgClient) -> None:
    """Пошаговый ввод параметров навыка (mode=skill)."""
    st_ = state.get(chat)
    name = st_.get("skill") or ""
    step = int(st_.get("step") or 0)
    values = st_.get("values") or dict()
    fields = st_.get("fields") or []
    if step < len(fields):
        f = fields[step]
        raw = text.strip()
        val = raw
        if f.get("type") in ("integer", "number"):
            try:
                val = int(raw) if f["type"] == "integer" else float(raw)
            except ValueError:
                await cl.send_message(chat, f"Нужно число для «{f.get('name')}». "
                                            f"Попробуйте ещё раз (или /cancel).")
                return
        elif f.get("type") == "boolean":
            val = raw.lower() in ("да", "yes", "true", "1", "y")
        values[f["name"]] = val
        step += 1
        state.set(chat, step=step, values=values)
    await _skill_next_or_run(chat, name, fields, values, cl)


async def _skill_next_or_run(chat: str, name: str, fields: list,
                             values: dict, cl: TgClient,
                             edit: dict | None = None) -> None:
    """Следующий незаполненный параметр или запуск навыка."""
    if fields:
        pending = [f for f in fields
                   if f.get("name") not in values and f.get("default") is None]
        if pending:
            f = pending[0]
            state.set(chat, mode="skill", skill=name, step=0, values=values,
                      fields=fields)
            hint = f" (по умолчанию: {f.get('default')})" if f.get("default") else ""
            await cl.send_message(
                chat, f"🧠 Запуск навыка «{views.esc(name)}»\n"
                      f"Параметр <b>{views.esc(str(f.get('name')))}</b>"
                      f"{views.esc(hint)}:\n"
                      f"<i>Введите значение ({f.get('type') or 'string'})."
                      f" /cancel — отмена.</i>")
            return
    state.clear(chat)
    st, r = await views.api("POST", f"/api/skills/{name}/run", dict(inputs=values))
    if st == 429:
        text, kb_ = "⏳ Навык недавно запускался (защита от дубля).", \
            views.kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    elif st == 400:
        msg = views.esc(str((r or {}).get("detail") or "ошибка параметров")[:200])
        text, kb_ = f"Не запущено: {msg}", \
            views.kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    elif st == 200 and (r or {}).get("id"):
        tid = r["id"]
        text = f"✅ <b>Задача навыка создана</b>\n{views.short_id(tid)}"
        kb_ = _created_kb(tid)
    else:
        text, kb_ = f"ошибка API: {st}", views.kb([[("🏠 Меню", "b:menu")]])
    if edit:
        await cl.edit_message(edit["chat"], edit["message_id"], text, kb_)
    else:
        await cl.send_message(chat, text, kb_)


async def _cb_task(data: str, chat: str, msg_id: int, cl: TgClient) -> None:
    """Кнопки карточки задачи: действия с перепроверкой статуса."""
    parts = data.split(":")  # b:task:<id>[:action[:ok]]
    tid = parts[2]
    action = parts[3] if len(parts) > 3 else ""
    is_ok = len(parts) > 4 and parts[4] == "ok"
    st, t = await views.api("GET", f"/api/tasks/{tid}")
    if st != 200:
        await cl.edit_message(
            chat, msg_id, f"Задача {views.short_id(tid)} не найдена (устаревшая кнопка).",
            views.kb([[("⬅️ К списку", "b:tasks:active:0"), ("🏠 Меню", "b:menu")]]))
        return
    status = t.get("status")
    if action in ("", "refresh", "note_done"):
        if action == "note_done" and state.get(chat).get("task_id") == tid:
            state.clear(chat)
        text, kb_ = await views.task_card(tid)
        if await cl.edit_message(chat, msg_id, text, kb_):
            state.bind_message(chat, msg_id, tid)
    elif action == "plan":
        text, kb_ = await views.task_plan(tid)
        await cl.edit_message(chat, msg_id, text, kb_)
    elif action == "result":
        text, kb_, rest = await views.task_result(tid)
        await cl.edit_message(chat, msg_id, text, kb_)
        # T981: полный контент решения — хвост отдельными сообщениями
        await views.send_result_rest(tid, chat, cl, rest)
    elif action == "note":
        if status in ("archived", "dropped"):
            await cl.send_message(chat, "Эта задача закрыта — уточнения не принимаются.")
            return
        state.set(chat, mode="note", task_id=tid)
        sent = await cl.send_message(
            chat, f"💬 Уточнение для {views.short_id(tid)}:\n"
                  "Пришлите текст или фото. Когда закончите, нажмите «Готово».",
            views.kb([[("Готово", f"b:task:{tid}:note_done")]]))
        if sent and sent.get("message_id"):
            state.bind_message(chat, sent["message_id"], tid)
    elif action == "done" and is_ok:
        if status not in ("open", "in_progress", "blocked"):
            await cl.send_message(
                chat, f"Задача уже {views.STATUS_RU.get(status, status)} — "
                      "подтверждение устарело.")
            return
        http, _r = await views.api("POST", f"/api/tasks/{tid}/claim",
                                   dict(agent="telegram"))
        if http == 200:
            http2, _r2 = await views.api(
                "POST", f"/api/tasks/{tid}/release",
                dict(agent="telegram", status="done",
                     result="закрыто владельцем из Telegram"))
            ok = http2 == 200
        else:
            ok = False
        text = (f"✅ {views.short_id(tid)} — закрыта" if ok
                else "Не удалось закрыть: задача в работе у агента. "
                     "Подождите завершения или верните в очередь.")
        await cl.edit_message(chat, msg_id, text,
                              views.kb([[("📂 Открыть задачу", f"b:task:{tid}")],
                                        [("🏠 Меню", "b:menu")]]))
    elif action == "done":
        if status not in ("open", "in_progress", "blocked"):
            text, kb_ = await views.task_card(tid)
            await cl.edit_message(chat, msg_id, text, kb_)
            return
        await cl.edit_message(
            chat, msg_id,
            f"⚠️ Закрыть задачу {views.short_id(tid)}?\n"
            "<i>Задача получит статус done. Действие подтвердите явно.</i>",
            views.kb([[("✅ Да, закрыть", f"b:task:{tid}:done:ok")],
                      [("❌ Отмена", f"b:task:{tid}")]]))

    elif action == "open":
        if status not in ("done", "blocked"):
            text, kb_ = await views.task_card(tid)
            await cl.edit_message(chat, msg_id, text, kb_)
            return
        http, _r = await views.api("POST", f"/api/tasks/{tid}/claim",
                                   dict(agent="telegram"))
        ok = False
        if http == 200:
            http2, _r2 = await views.api(
                "POST", f"/api/tasks/{tid}/release",
                dict(agent="telegram", status="open"))
            ok = http2 == 200
        text = (f"↩️ {views.short_id(tid)} — возвращена в очередь" if ok
                else "Не удалось: чужая активная аренда — подождите агента.")
        await cl.edit_message(chat, msg_id, text,
                              views.kb([[("📂 Открыть задачу", f"b:task:{tid}")],
                                        [("🏠 Меню", "b:menu")]]))


async def _cb_agent(data: str, chat: str, msg_id: int, cl: TgClient) -> None:
    """Кнопки агентов: вкл/выкл с подтверждением (POST /api/agents/<n>/enabled)."""
    parts = data.split(":")
    name = parts[2]
    action = parts[1]  # agent | agenton | agentoff
    if action == "agent":
        text, kb_ = await views.agent_card(name)
        await cl.edit_message(chat, msg_id, text, kb_)
        return
    turn_on = action == "agenton"
    if len(parts) < 4 or parts[3] != "ok":
        if turn_on:
            warn = "Включить агента — он снова начнёт брать задачи из очереди."
        else:
            warn = ("⚠️ Отключить агента? Новые задачи он брать перестанет; "
                    "начатая задача дорешается.")
        await cl.edit_message(
            chat, msg_id, f"🤖 Агент <b>{views.esc(name)}</b>. {warn}",
            views.kb([[("✅ Да", f"b:agent{'on' if turn_on else 'off'}:{name}:ok")],
                      [("❌ Отмена", f"b:agent:{name}")]]))
        return
    http, _r = await views.api("POST", f"/api/agents/{name}/enabled",
                               dict(enabled=turn_on))
    text = (f"🤖 {views.esc(name)} — {'включён' if turn_on else 'отключён'}"
            if http == 200 else f"Не удалось (HTTP {http}).")
    await cl.edit_message(chat, msg_id, text,
                          views.kb([[("⬅️ К агентам", "b:agents")]]))


async def handle_callback(cb: dict, cl: TgClient) -> None:
    """Нажатие inline-кнопки: мгновенный answerCallbackQuery, проверка прав,
    роутинг b:* (новый) и a:* (совместимость)."""
    await cl.answer_callback(cb.get("id") or "")
    msg = cb.get("message") or {}
    chat = str((msg.get("chat") or {}).get("id") or "")
    msg_id = int(msg.get("message_id") or 0)
    data = str(cb.get("data") or "").strip()
    user = str(((cb.get("from") or {}).get("id")) or "")
    if not chat or not data:
        return
    cfg = auth._tg_section()
    if not auth.is_allowed(user, chat, cfg):
        await cl.send_message(chat, "⛔ Это личный ассистент — доступ "
                                    "только для владельца.")
        return
    if data.startswith("loom:"):
        from server.telegram import loom
        await loom.handle(msg, user, chat, cfg, data, cl, callback=True)
        return
    if data.startswith("a:"):
        from server import notify
        text, kb_ = await notify.handle_callback(data, "telegram", chat=chat)
        await cl.edit_message(chat, msg_id, text, kb_)
        return
    parts = data.split(":")
    key = parts[0]
    if key == "b":
        key = parts[1] if len(parts) > 1 else "menu"
    if key != "task":
        state.unbind_message(chat, msg_id)
    if key in ("menu", "start"):
        text, kb_ = await views.main_menu_refresh()
        await cl.edit_message(chat, msg_id, text, kb_)
        state.set(chat, mode="menu")
    elif key in {"chief", "chief_decide", "chief_item"}:
        if (msg.get("chat") or {}).get("type") != "private":
            await cl.send_message(chat, "Раздел «Мои дела» доступен в личном чате.")
        elif not auth.is_owner(user, chat, cfg):
            await cl.send_message(chat, "Раздел «Мои дела» доступен владельцу.")
        elif key == "chief":
            await _chief_command("/affairs " + (parts[2] if len(parts) == 3 else ""), chat, "", cl)
        elif key == "chief_item" and len(parts) == 3:
            await _chief_command("/affair_status " + parts[2], chat, "", cl)
        elif key == "chief_decide" and len(parts) == 5:
            await _chief_command("/affair_decide " + " ".join(parts[2:]), chat, "", cl)
    elif key in ("dayplan_replan", "dayplan_skip", "dayplan_accept"):
        if not auth.is_owner(user, chat, cfg):
            await cl.send_message(chat, "План дня доступен владельцу.")
        else:
            t, kb_ = await _dayplan_action(key, chat)
            await cl.send_message(chat, t, kb_)
    elif key == "help":
        await cl.edit_message(chat, msg_id, views.HELP,
                              views.kb([[("🏠 Меню", "b:menu")]]))
    elif key == "tasks":
        cat = parts[2] if len(parts) > 2 else "active"
        page = int(parts[3]) if len(parts) > 3 else 0
        text, kb_ = await views.task_list(cat, page)
        await cl.edit_message(chat, msg_id, text, kb_)
    elif key == "task":
        await _cb_task(data, chat, msg_id, cl)
    elif key == "new":
        state.set(chat, mode="new_task")
        await cl.send_message(
            chat, "📝 <b>Новая задача</b>\nПришлите текст задачи следующим "
                  "сообщением.",
            views.kb([[("❌ Отмена", "b:cancel")]]))
    elif key == "confirm":
        st_ = state.get(chat)
        vid = str(st_.get("voice_request_id") or "")
        text = str(st_.get("text") or "")
        state.clear(chat)
        if vid:
            actor = f"telegram:{user or 'owner'}"
            try:
                req = voice.confirm(vid, actor)
            except voice.VoiceError as e:
                await cl.edit_message(
                    chat, msg_id, f"⚠️ {views.esc(e.message)}",
                    views.kb([[("🏠 Меню", "b:menu")]]))
                return
            res = req.get("result") or {}
            tid = str(res.get("task_id") or "")
            if req["status"] != "confirmed" or not tid:
                await cl.edit_message(
                    chat, msg_id, "Не получилось выполнить. Пришлите "
                    "сообщение ещё раз.",
                    views.kb([[("🏠 Меню", "b:menu")]]))
                return
            if res.get("already_done"):
                await cl.edit_message(
                    chat, msg_id, "ℹ️ Уже выполнено ранее — дубль не создан.",
                    views.kb([[("📂 Открыть задачу", f"b:task:{tid}")],
                              [("🏠 Меню", "b:menu")]]))
                return
            await cl.edit_message(
                chat, msg_id, f"✅ Готово.\nЗадача {views.short_id(tid)}.",
                views.kb([[("📂 Открыть задачу", f"b:task:{tid}")],
                          [("🏠 Меню", "b:menu")]]))
            return
        if not text:
            await cl.edit_message(chat, msg_id,
                                  "Распознанный текст устарел — пришлите "
                                  "сообщение ещё раз.",
                                  views.kb([[("🏠 Меню", "b:menu")]]))
            return
        await _quick_create(chat, text, cl)
    elif key == "cancel":
        st_ = state.get(chat)
        vid = str(st_.get("voice_request_id") or "")
        if vid:
            try:
                voice.confirm(vid, f"telegram:{user or 'owner'}",
                              action="cancel")
            except voice.VoiceError:
                pass
        state.clear(chat)
        await cl.edit_message(chat, msg_id, "Ок, отменил.",
                              views.kb([[("🏠 Меню", "b:menu")]]))
    elif key == "skills":
        text, kb_ = await views.skills_list()
        await cl.edit_message(chat, msg_id, text, kb_)
    elif key == "skill":
        text, kb_ = await views.skill_card(parts[2])
        await cl.edit_message(chat, msg_id, text, kb_)
    elif key == "skillrun":
        await _cb_skillrun(parts[2], chat, msg_id, cl)
    elif key == "skillinfo":
        text, kb_ = await views.skill_card(parts[2])
        await cl.edit_message(chat, msg_id, text, kb_)
    elif key == "agents":
        text, kb_ = await views.agents_view()
        await cl.edit_message(chat, msg_id, text, kb_)
    elif key in ("agent", "agenton", "agentoff"):
        await _cb_agent(data if data.startswith("b:agent")
                        else "b:" + data, chat, msg_id, cl)
    elif key == "system":
        text, kb_ = await views.system_view()
        await cl.edit_message(chat, msg_id, text, kb_)
    elif key == "settings":
        text, kb_ = await views.settings_view()
        await cl.edit_message(chat, msg_id, text, kb_)
    else:
        await cl.edit_message(chat, msg_id, "Не понял кнопку 🤔",
                              views.kb([[("🏠 Меню", "b:menu")]]))


async def _cb_skillrun(name: str, chat: str, msg_id: int, cl: TgClient) -> None:
    """Запуск навыка по кнопке: обязательные параметры без дефолта —
    пошаговый ввод; иначе запуск сразу."""
    st, s = await views.api("GET", f"/api/skills/{name}")
    if st != 200:
        await cl.edit_message(chat, msg_id,
                              f"Навык «{views.esc(name)}» не найден.",
                              views.kb([[("⬅️ К навыкам", "b:skills")]]))
        return
    inputs = s.get("inputs") or []
    fields = []
    for f in inputs:
        if f.get("required") and f.get("default") is None:
            fields.append(f)
    if fields:
        await _skill_next_or_run(chat, name, fields, dict(), cl,
                                 edit=dict(chat=chat, message_id=msg_id))
        return
    state.clear(chat)
    st, r = await views.api("POST", f"/api/skills/{name}/run", dict(inputs=None))
    if st == 429:
        text = "⏳ Навык недавно запускался — защита от дубля. Повторите позже."
        kb_ = views.kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    elif st == 400:
        msg = views.esc(str((r or {}).get("detail") or "не удалось создать задачу")[:200])
        text, kb_ = f"Не запущено: {msg}", \
            views.kb([[("⬅️ К навыку", f"b:skill:{name}")]])
    elif st == 200 and (r or {}).get("id"):
        tid = r["id"]
        text = f"✅ <b>Задача навыка создана</b>\n{views.short_id(tid)}"
        kb_ = _created_kb(tid)
    else:
        text, kb_ = f"ошибка API: {st}", views.kb([[("🏠 Меню", "b:menu")]])
    await cl.edit_message(chat, msg_id, text, kb_)


async def handle_update(upd: dict, cl: TgClient) -> None:
    """Одно обновление Telegram: дедуп по update_id (переживает перезапуск),
    маршрутизация message / callback_query."""
    uid = int(upd.get("update_id") or 0)
    if uid and uid <= state.get_offset():
        return  # повторная доставка — уже обработано
    try:
        cbq = upd.get("callback_query")
        if cbq:
            await handle_callback(cbq, cl)
        elif upd.get("message"):
            await handle_message(upd["message"], cl, update_id=uid)
    except Exception as e:
        # имя типа обязательно: str(TimeoutError) и str(httpx.ConnectTimeout)
        # пусты (T953) — «telegram update: » без причины вводит в заблуждение
        log.warning("telegram update: %s: %s", type(e).__name__, str(e)[:200])
        # уточнение владельца 14.11: сбой handler на нажатии кнопки раньше
        # терялось молча — часы-песочные висели до таймаута Telegram. Отвечаем
        # с ошибкой (спиннер останавливается, владелец видит отзыв и жмёт снова)
        cbq = upd.get("callback_query")
        if cbq and cbq.get("id"):
            try:
                await cl.answer_callback(cbq["id"], text="Ошибка, попробуйте ещё раз")
            except Exception:
                pass
        elif msg := upd.get("message"):
            chat = str((msg.get("chat") or {}).get("id") or "")
            if chat:
                try:
                    await cl.send_message(chat, "Связь прервалась. Проверьте карточку задачи перед повторной отправкой.")
                except Exception:
                    pass
    if uid:
        state.set_offset(uid)

async def _dayplan_view() -> tuple[str, dict | None]:
    """План «Сегодня»: нет плана — собирается автоматически."""
    http, data = await views.api("GET", "/api/day-plan")
    if http != 200:
        return "Не удалось получить план (HTTP %s)." % http, None
    plan = (data or {}).get("plan")
    if not plan:
        http, data = await views.api("POST", "/api/day-plan/generate",
                                     dict(by="telegram"))
        if http != 200:
            return "Не удалось собрать план (HTTP %s)." % http, None
        plan = (data or {}).get("plan")
    return _dayplan_render(plan), _dayplan_kb()


def _dayplan_render(plan: dict) -> str:
    from server import day_planner
    text = day_planner.summary_text(plan or dict())
    text = text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    return text


def _dayplan_kb() -> dict:
    return views.kb([[("🔄 Перестроить", "b:dayplan_replan"),
                      ("✅ Принять план", "b:dayplan_accept")]])


async def _dayplan_action(key: str, chat: str) -> tuple[str, dict | None]:
    http, data = await views.api("GET", "/api/day-plan")
    plan = (data or {}).get("plan")
    if http != 200 or not plan:
        return "Плана на сегодня нет — сформируйте: /dayplan", None
    rev = plan.get("revision")
    if key == "dayplan_replan":
        http, data = await views.api("POST", "/api/day-plan/%s/replan" % plan["day"],
                                     dict(revision=rev, reason="кнопка Telegram",
                                          by="owner"))
    elif key == "dayplan_accept":
        http, data = await views.api("POST", "/api/day-plan/%s/accept" % plan["day"],
                                     dict(revision=rev, by="owner"))
    if http != 200:
        detail = ""
        try:
            detail = str((data or {}).get("detail") or "")
        except Exception:
            pass
        return "Не удалось: HTTP %s %s" % (http, detail), _dayplan_kb()
    plan = (data or {}).get("plan") or plan
    return _dayplan_render(plan), _dayplan_kb()


async def _digest_preview() -> str:
    import asyncio
    return await asyncio.to_thread(digests_mod.render_text, digests_mod.preview(24))

