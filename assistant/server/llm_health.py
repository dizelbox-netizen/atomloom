"""Health-зонд LLM-провайдеров (T699, пункт 3.1 плана доработок).

Повторный сбой пары provider/model (HTTP 404/403, таймаут) открывает
circuit breaker (llm._record_failure) и исключает модель из роутинга:
readiness пары становится UNAVAILABLE, model_router её отбрасывает,
chat/chat_with_fallback не зовут. Одновременно создаётся задача в очереди
с точной причиной — владелец видит, какая модель выпала и почему.

Восстановление — обратным зондом: цикл _llm_probe_loop (main.py) раз в
LLM_PROBE_INTERVAL_S делает дешёвый вызов llm.probe() по каждой исключённой
паре (force=True сквозь breaker); успех чистит excluded и возвращает модель
в роутинг, задача-исключение получает запись в журнал.
"""
from __future__ import annotations

from server import config, llm, store

TAG = "llm-health"


def on_model_excluded(provider: str, model: str, error: str = "") -> None:
    """Задача в очереди при исключении модели (одна на пару: дедуп по тегу
    и вхождению provider/model в текст открытых задач)."""
    key = f"{provider}/{model}"
    try:
        for t in store.list_tasks():
            if t.get("status") not in ("open", "in_progress"):
                continue
            if TAG in (t.get("tags") or []) and key in str(t.get("text") or ""):
                return  # задача по этой паре уже открыта
        reason = (error or "повторные сбои").strip()[:300]
        text = (
            f"LLM-модель {key} исключена из роутинга health-зондом.\n\n"
            f"Причина: {reason}\n\n"
            "## Что нужно сделать\n\n"
            "- проверить провайдера (ключ, доступность модели, лимиты) и "
            "решить — чинить или убрать пару из ролей;\n"
            "- автоматический обратный зонд вернёт модель в роутинг при "
            "первом успешном пробе (каждые "
            f"{max(60, config.LLM_PROBE_INTERVAL_S)} с), отдельно делать "
            "ничего не нужно, если сбой был разовым.")
        # T984: параметра priority нет — наверх очереди зонд выводят
        # importance=high и пуш-тег «срочно» (вес считается на лету)
        store.create_task(text=text, source="system", importance="high",
                          tags=[TAG, "срочно"])
    except Exception:
        pass  # задача — уведомление: сбой её создания исключение не отменяет


def probe_tick() -> dict:
    """Один тик обратного зонда: проба каждой исключённой пары.

    Успешный llm.probe() сам чистит excluded (record_success) и пишет
    свежую метрику — readiness снова видит пару живой. Провайдеров,
    выключенных владельцем (llm.disabled), не зондируем — они вернутся
    только после включения."""
    pairs = llm.excluded_pairs()
    disabled = getattr(config, "LLM_DISABLED", set()) or set()
    recovered, failed, skipped = [], [], []
    for p in pairs:
        prov, model = p["provider"], p["model"]
        key = f"{prov}/{model}"
        if prov.strip().lower() in disabled:
            skipped.append(key)
            continue
        try:
            res = llm.probe(prov, model)
        except Exception as e:
            res = dict(ok=False, error=str(e)[:300])
        if res.get("ok"):
            recovered.append(key)
            _note_recovered(key, p.get("excluded_at"))
        else:
            failed.append(dict(pair=key, error=str(res.get("error") or "")[:200]))
    return dict(probed=len(pairs), recovered=recovered,
                failed=failed, skipped=skipped)


def _note_recovered(key: str, excluded_at) -> None:
    """Отметка о восстановлении в журнале задачи-исключения (если жива)."""
    try:
        for t in store.list_tasks():
            if TAG not in (t.get("tags") or []):
                continue
            if key not in str(t.get("text") or ""):
                continue
            if t.get("status") in ("open", "in_progress"):
                store.append_log(t["id"],
                                 f"health-зонд: модель {key} восстановлена "
                                 "обратным пробом, возвращена в роутинг")
    except Exception:
        pass
