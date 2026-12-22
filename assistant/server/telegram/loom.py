"""Owner-only AtomLoom views for the existing Telegram bot."""
from __future__ import annotations

import asyncio
import re
import secrets
import time

from server import approval_skill, loom, loom_planner, loom_repo as repo, results, security, store
from server.loom_client import LoomError, enabled
from server.telegram import auth, views

_TTL = 600
# One bot, one owner chat. Serialize updates to its cards through delivery,
# without holding the repository lock during any Telegram request.
_DELIVERY = asyncio.Lock()
_STATES = {"running": "Выполняется", "waiting": "Нужно решение", "paused": "На паузе",
           "canceled": "Остановлено", "failed": "Ошибка", "stale": "Запуск устарел"}
_REASONS = {
    "no_button": "Нет доступной кнопки Approve.",
    "not_open": "MR закрыт или в черновиках.",
    "reaction_failed": "ChatZone не подтвердил реакцию.",
    "missing_confirmation": "Нет подтверждения всех действий.",
    "wrong_account": "В Safari открыта другая учётная запись.",
    "safari_unavailable": "Safari недоступен.",
    "review_changed": "Изменилась версия MR.",
    "message_changed": "Исходное сообщение изменилось.",
    "unknown_outcome": "Исход действия неизвестен. Проверьте его перед повтором.",
    "task_changed": "Задача изменилась.",
    "permissions_changed": "Изменились разрешения формулы.",
    "lease_lost": "Истекло время выполнения задачи.",
    "interrupted": "Работа прервалась.",
    "verification_failed": "Результат не совпал с эталоном.",
    "output_mismatch": "Результат не соответствует формату формулы.",
}
_STEPS = {"safari.inspect": "Проверяю сообщение и MR в Safari",
          "safari.approve": "Проверяю кнопку Approve и одобрение MR",
          "safari.confirmed": "GitLab подтвердил одобрение",
          "chatzone.approved": "Проверяю реакцию approved в ChatZone",
          "chatzone.confirmed": "ChatZone подтвердил реакцию",
          "inbox.resolve": "Закрываю входящее",
          "inbox.confirmed": "Входящее закрыто"}


def _outcome(run):
    """Only show the registered result of the current attempt. Never relay raw outputs."""
    task = store.read_task(run["task"]) or {}
    record = results.read_result_full(run["task"]) or {}
    result = record.get("result", {})
    if (not run.get("verified") or not run.get("attempt") or task.get("status") != "done"
            or task.get("loom_run") != run["id"]
            or record.get("meta", {}).get("attempt_id") != run["attempt"]
            or result.get("outcome") not in ("completed_unverified", "verified")):
        return "Нет актуального результата для этой попытки."
    if run.get("managed"):
        receipt = run.get("receipt")
        evidence = run.get("evidence") or {}
        if (not isinstance(receipt, str) or result.get("summary") != receipt
                or evidence.get("approval") not in ("approved", "existing")
                or evidence.get("verified") is False
                or not all(evidence.get(k) for k in ("sha", "iid", "repository", "reaction", "resolved"))
                or not approval_skill.is_approval_receipt(task, receipt)
                or approval_skill.approval_summary(run) != receipt):
            return "Нет подтверждения всех действий."
        approval = ("MR уже был одобрен" if run["evidence"]["approval"] == "existing"
                    else "GitLab подтвердил одобрение MR")
        return f"{approval}. Реакция approved подтверждена. Входящее закрыто."
    outputs = run.get("outputs", {})
    if (run["name"] == "new-open-items" and run.get("matched_reference")
            and outputs == loom_planner.template()["expected"]):
        ids = ", ".join(row["id"] for row in outputs["items"])
        return f'Новых обращений — {outputs["count"]} · {ids}. Результат совпал с эталоном.'
    return "Выполнено. Результат сохранён в задаче."


def _summary(run, *, detail):
    title = f'<b>{views.esc(run["name"])}</b> v{run["version"]} · {views.esc(run["task"])}'
    if loom.public(run).get("plan_only"):
        return title + "\nТолько проверка плана. Одобрение MR не выполнялось."
    progress = "Шагов в плане" if run.get("managed") else "Выполнено шагов"
    status = _outcome(run) if run["status"] == "succeeded" else _STATES[run["status"]]
    lines = [title, f'{progress} {run["completed"]}/{run["total"]} · {status}']
    if not detail:
        return "\n".join(lines)
    if run["status"] == "running" and run.get("managed"):
        stage = (run.get("history") or [{}])[-1].get("status")
        lines.append(_STEPS.get(stage, "Проверяю условия запуска"))
    elif run.get("step"):
        op = run.get("question", {}).get("op")
        label = {"assistant.owner": "Ответ владельца", "assistant.reason": "Оценка модели"}.get(op)
        lines.append((label or "Шаг") + " · " + views.esc(run["step"]))
    elif run.get("steps") and not run.get("managed"):
        steps = run["steps"]
        labels = {}
        if run["name"] == "new-open-items" and run.get("matched_reference"):
            labels = {"oldOpen": "Открытые раньше", "newOpen": "Открытые сейчас",
                      "delta": "Только новые", "size": "Количество"}
        lines.append(" → ".join(views.esc(labels.get(step, step)) for step in steps[:8])
                     + (" → …" if len(steps) > 8 else ""))
    if run["status"] == "waiting":
        lines.append("Откройте «Ждут решения» в ассистенте. " + views.API + "/?page=attention")
    if run.get("reason"):
        lines.append(_REASONS.get(run["reason"], "Причина остановки указана в задаче."))
    if run.get("managed") and run["status"] in ("failed", "stale", "canceled"):
        evidence = run.get("evidence", {})
        if evidence.get("approval") and evidence.get("sha") and evidence.get("verified") is not False:
            lines.append("GitLab подтвердил одобрение MR.")
        if evidence.get("reaction"):
            lines.append("ChatZone подтвердил реакцию approved.")
    return "\n".join(lines)


def _row(run, user, chat, message_id, *, listing=False):
    def button(label, action):
        key = "b" + secrets.token_hex(12)
        repo.save("callbacks", dict(id=key, run=run["id"], user=user, chat=chat,
                                    message=message_id, action=action, revision=run["rev"],
                                    expires=time.time() + _TTL))
        return label, "loom:" + key

    if listing:
        return [button(run["task"] + " · Подробнее", "detail")]
    if run["status"] in loom.FINAL:
        return []
    buttons = [button("Подробнее", "detail")]
    if not run.get("managed"):
        if run["status"] in ("running", "waiting"):
            buttons.append(button("Приостановить", "pause"))
        buttons.append(button("Остановить", "stop"))
    return buttons


def _callback(token, user, chat, message_id):
    with repo.LOCK:
        if not re.fullmatch("b[0-9a-f]{24}", token):
            raise LoomError("invalid_button")
        cb = repo.get("callbacks", token)
        if (cb["user"] != user or cb["chat"] != chat or not message_id
                or cb.get("message") != message_id or cb["action"] not in ("detail", "pause", "stop")):
            raise LoomError("invalid_button")
        if time.time() >= cb["expires"]:
            security.audit("atomloom.telegram.callback", ok=False, error="expired")
            # A sibling button may have replaced this card with a newer result.
            # An expired command must not erase it or reveal any new run data.
            if cb.get("delivered") or repo.get("runs", cb["run"])["rev"] != cb["revision"]:
                return None, None
            return "Срок действия кнопки истёк. Обновите список командой /loom.", None
        run = repo.get("runs", cb["run"])
        if not cb.get("used"):
            # Consume before control. An interrupted reply or a restart may refresh
            # the card but must never dispatch the same cancellation twice.
            cb["used"] = True
            repo.save("callbacks", cb)
            try:
                repo.check_rev(run, cb["revision"])
                if cb["action"] != "detail":
                    run = loom.control(run["id"], cb["revision"], cb["action"])
            except LoomError as exc:
                cb["notice"] = ("Кнопка устарела. Показано текущее состояние."
                                if exc.code == "stale" else "Не удалось выполнить команду.")
                repo.save("callbacks", cb)
                security.audit("atomloom.telegram." + cb["action"], ok=False, error=exc.code)
                run = repo.get("runs", cb["run"])
            else:
                security.audit("atomloom.telegram." + cb["action"])
        body = _summary(run, detail=True)
        if cb.get("notice"):
            body = cb["notice"] + "\n" + body
        if cb.get("delivered") == repo.key(body):
            return None, None
        row = _row(run, user, chat, message_id)
        return body, views.kb([row]) if row else None


def respond(text, user, chat, message_id=None):
    if not enabled():
        return (None if text.startswith("loom:") else "Формулы отключены."), None
    if text.startswith("loom:"):
        return _callback(text[5:], user, chat, message_id)
    parts = text.split()
    if len(parts) == 1:
        runs = repo.items("runs")[:6]
        if not runs:
            return "Запусков пока нет.", None
        lines = [_summary(run, detail=False) for run in runs]
        rows = [_row(run, user, chat, None, listing=True) for run in runs]
        return "\n\n".join(lines), views.kb(rows)
    # A task can be retried. Follow its current run instead of scanning the
    # whole run archive and relying on modification time to select an attempt.
    arg = parts[1] if len(parts) == 2 else ""
    run = None
    if re.fullmatch(r"r[0-9a-f]{40}", arg):
        run = repo.get("runs", arg, optional=True)
    elif re.fullmatch(r"[a-zA-Z0-9_-]{1,64}", arg):
        ident = (store.read_task(arg) or {}).get("loom_run")
        if ident:
            run = repo.get("runs", ident, optional=True)
            if run and run["task"] != arg:
                raise LoomError("invalid_task")
    if not run:
        return "Запуск не найден. Откройте список командой /loom.", None
    row = _row(run, user, chat, None)
    return _summary(run, detail=True), views.kb([row]) if row else None


def _bind_sent(keyboard, message_id):
    with repo.LOCK:
        for row in keyboard["inline_keyboard"]:
            for button in row:
                cb = repo.get("callbacks", button["callback_data"][5:])
                cb["message"] = message_id
                repo.save("callbacks", cb)


def _delivered(token, body):
    with repo.LOCK:
        cb = repo.get("callbacks", token)
        cb["delivered"] = repo.key(body)
        repo.save("callbacks", cb)


async def handle(msg, user, chat, cfg, text, client, *, callback=False):
    if ((msg.get("chat") or {}).get("type") != "private" or not user or not chat
            or str(cfg.get("owner_user") or "") != user
            or str(cfg.get("chat_id") or "") != chat or not auth.is_owner(user, chat, cfg)):
        security.audit("atomloom.telegram.access", ok=False, error="forbidden")
        await client.send_message(chat, "Доступно только владельцу в личном чате.")
        return
    async with _DELIVERY:
        try:
            mid = int(msg.get("message_id") or 0)
            body, keyboard = await asyncio.to_thread(respond, text, user, chat, mid if callback else None)
            if not body:
                return
            if callback:
                if await client.edit_message(chat, mid, body, keyboard):
                    await asyncio.to_thread(_delivered, text[5:], body)
            else:
                sent = await client.send_message(chat, body, keyboard)
                if keyboard and sent:
                    message_id = sent.get("message_id") if isinstance(sent, dict) else mid
                    if type(message_id) is int and message_id > 0:
                        await asyncio.to_thread(_bind_sent, keyboard, message_id)
        except (LoomError, OSError) as exc:
            # Never let an untrusted callback overwrite an unrelated message.
            security.audit("atomloom.telegram.access", ok=False,
                           error=exc.code if isinstance(exc, LoomError) else "unavailable")
            if not callback:
                await client.send_message(chat, "Не удалось прочитать запуски. Повторите /loom позже.")
