# Кнопка «Обработать по правилам» — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Владелец может принудительно прогнать правила инбокса по одному элементу (кнопка в UI), включая скил-правила с обходом `since`.

**Architecture:** Новый метод `inbox.apply_rules_now()` повторяет пайплайн сбора для одного элемента: legacy-правила применяются через существующий `_store_incoming`, скил-правила становятся в очередь через `inbox_automation.capture(..., ignore_since=True)` (существующий worker доставит). Эндпоинт + кнопка в `InboxPage`.

**Tech Stack:** Python (FastAPI, pytest), React/TypeScript (vitest).

**Spec:** `docs/superpowers/specs/2026-12-21-inbox-apply-rules-button-design.md`

## Global Constraints

- Обход `since` — только в явной ветке кнопки: новый параметр `ignore_since` у `capture`, поведение по умолчанию не меняется.
- Эндпоинт — только владелец (`security_mod.require_owner_decision`), только элементы `processing_status == "new"` и не в снузе.
- Дедуп скил-событий не трогать: повторный клик не создаёт второй очереди (`repo.get` по тому же ключу).
- Несовпавшее правило никогда не применяется.
- Коммиты — в конце каждой задачи; пуш и финальный коммит — только после явного апрува владельца (конвенция репозитория). Атрибуция: `Co-Authored-By: O3 Agent Claude <noreply@ozon.ru>`.

## Review Focus

- Пост старше `since` при обычном сборе — не доставляется (регресс `since` недопустим). Тест: Task 1, шаг 1 (`test_capture_respects_since_by_default`).
- Повторный клик по кнопке не ставит второй скил-эвент. Тест: Task 2 (`test_apply_rules_now_skill_dedup`).
- Несовпавшее правило не применяется ни в каком режиме. Тест: Task 2 (`test_apply_rules_now_skips_non_matching`).
- Элемент не в `new` (archived/snoozed) — контролируемый отказ, без побочных эффектов. Тесты: Task 2 (`test_apply_rules_now_rejects_processed`), Task 3 (404/400 через API).
- Агент не может вызвать эндпоинт за владельца (X-Assistant-Agent → 403). Тест: Task 3 (`test_apply_rules_endpoint_owner_only`).

---

### Task 1: `capture(..., ignore_since)` в inbox_automation

**Files:**
- Modify: `assistant/server/inbox_automation.py` (функция `capture`, ~строка 603)
- Test: `assistant/tests/test_inbox_automation.py` (создать)

**Interfaces:**
- Produces: `capture(item: dict, *, ignore_since: bool = False) -> None` — Task 2 вызывает с `ignore_since=True`.
- Consumes: существующие `inbox_automation._active()`, `predicates.evaluate`, `repo.save("incoming", ...)` — не менять.

- [ ] **Step 1: Write the failing test**

```python
# assistant/tests/test_inbox_automation.py
import json
import pytest
from datetime import datetime, timedelta, timezone

from server import inbox_automation, inbox_rules


def _skill_rule(since: str) -> dict:
    return {"id": "trigger-test", "rev": 1, "enabled": True, "name": "t",
            "source": "chatzone", "action": "skill", "skill": "oms-mr-approve",
            "since": since,
            "groups": [[{"field": "channel_type", "op": "equals", "value": "direct"}]]}


def _cz_item(received: str) -> dict:
    return {"item_id": "inb-0000000001", "source": "chatzone",
            "processing_status": "new", "received_at": received,
            "channel_type": "direct", "channel": "x", "channel_id": "c1",
            "title": "MR", "body": "https://gitlab.ozon.ru/g/p/-/merge_requests/1"}


def test_capture_respects_since_by_default(monkeypatch):
    monkeypatch.setattr(inbox_automation, "_active", lambda: [_skill_rule("2099-01-01T00:00:00+00:00")])
    inbox_automation.capture(_cz_item("2026-12-21T18:00:00+00:00"))
    assert inbox_automation.repo.get("incoming", "any", optional=True) is None


def test_capture_ignore_since_queues_old_item(monkeypatch):
    rule = _skill_rule("2099-01-01T00:00:00+00:00")
    monkeypatch.setattr(inbox_automation, "_active", lambda: [rule])
    item = _cz_item("2026-12-21T18:00:00+00:00")
    inbox_automation.capture(item, ignore_since=True)
    saved = [inbox_automation.repo.get("incoming", k, optional=True)
             for k in [inbox_automation.repo.key("chatzone", item["item_id"], rule["id"])]]
    assert saved[0] and saved[0]["status"] == "queued"
```

(Пути repo при `_prep`-фикстуре из `tests/test_inbox.py` указывают в tmp; переиспользуйте ту же `_prep`/`client`-подготовку или локальный `tmp_path`-фикстур по образцу соседних тестов.)

- [ ] **Step 2: Run test to verify it fails**

Run: `cd assistant && .venv/bin/python -m pytest tests/test_inbox_automation.py -v`
Expected: FAIL — `capture() got an unexpected keyword argument 'ignore_since'`

- [ ] **Step 3: Implement**

В `capture` добавить параметр и условие (тело цикла не трогать):

```python
def capture(item, *, ignore_since: bool = False):
    ...
        if not ignore_since:
            since = datetime.fromisoformat(rule["since"])
            timestamp = item["received_at"] if item["source"] == "chatzone" else item["created"]
            if inbox._parse_ts(timestamp) < (since if item["source"] == "chatzone" else since.replace(microsecond=0)):
                continue
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd assistant && .venv/bin/python -m pytest tests/test_inbox_automation.py tests/test_inbox_collector.py -v`
Expected: PASS (регрессий коллектора нет)

- [ ] **Step 5: Commit**

```bash
git add assistant/server/inbox_automation.py assistant/tests/test_inbox_automation.py
git commit -m "feat(inbox): capture(ignore_since) — точечный обход since для принудительного прогона"
```

### Task 2: `apply_rules_now` в server/inbox.py

**Files:**
- Modify: `assistant/server/inbox.py` (после `apply_pending_rule`, ~строка 395)
- Test: `assistant/tests/test_inbox.py` (добавить в конец секции правил)

**Interfaces:**
- Consumes: `capture(item, ignore_since=True)` из Task 1; `inbox_rules.load_rules()`, `inbox_rules.ACTIONS`, `inbox_rules.matches`, `inbox_triggers.evaluate`, локальные `get`, `_store_incoming`, `_bump` (`inbox.py:153`).
- Produces: `apply_rules_now(item_id: str, *, actor: str = "owner") -> dict` с ключами `applied: list[str]` (legacy), `queued: list[str]` (скил), `skipped: list[dict]` (`{"id", "reason"}`).

- [ ] **Step 1: Write the failing tests**

```python
def test_apply_rules_now_applies_legacy_and_records_history(client):
    from server import inbox, inbox_rules
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="noreply@ozon.ru", action="archive"))
    iid = inbox.ingest(_letter(external_id="a@mail", sender="noreply@ozon.ru"))["item"]["item_id"]
    res = inbox.apply_rules_now(iid)
    assert res["applied"] and not res["queued"]
    entry = inbox.get(iid)
    assert entry["processing_status"] == "archived"
    assert any(h.get("action") == "rules_applied_forced" for h in entry["history"])


def test_apply_rules_now_skill_queues_despite_since(client, monkeypatch):
    from server import inbox, inbox_triggers, skill_routes
    rule = {"id": "trigger-x", "rev": 1, "enabled": True, "name": "t",
            "source": "chatzone", "action": "skill", "skill": "oms-mr-approve",
            "since": "2099-01-01T00:00:00+00:00",
            "groups": [[{"field": "channel_type", "op": "equals", "value": "direct"}]]}
    monkeypatch.setattr(inbox_rules, "load_rules", lambda: [rule])
    iid = inbox.ingest(_letter(source="chatzone", external_id="v-test",
                               received_at="2026-12-21T18:00:00+00:00",
                               text="https://gitlab.ozon.ru/g/p/-/merge_requests/1",
                               title="MR"))["item"]["item_id"]
    res = inbox.apply_rules_now(iid)
    assert res["queued"] == ["trigger-x"]
    assert inbox_rules.matches  # правило legacy не применено: источник другой
    entry = inbox.get(iid)
    assert entry["processing_status"] == "new"  # скил сам решит исход


def test_apply_rules_now_skips_non_matching(client):
    from server import inbox, inbox_rules
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="other@x.ru", action="archive"))
    iid = inbox.ingest(_letter(external_id="b@mail"))["item"]["item_id"]
    res = inbox.apply_rules_now(iid)
    assert not res["applied"] and not res["queued"]
    assert res["skipped"] and inbox.get(iid)["processing_status"] == "new"


def test_apply_rules_now_skill_dedup(client, monkeypatch):
    """Повторный клик не ставит второй скил-эвент (дедуп capture)."""
    from server import inbox, inbox_rules
    rule = {"id": "trigger-x", "rev": 1, "enabled": True, "name": "t",
            "source": "chatzone", "action": "skill", "skill": "oms-mr-approve",
            "since": "2099-01-01T00:00:00+00:00",
            "groups": [[{"field": "channel_type", "op": "equals", "value": "direct"}]]}
    monkeypatch.setattr(inbox_rules, "load_rules", lambda: [rule])
    iid = inbox.ingest(_letter(source="chatzone", external_id="v-dup",
                               received_at="2026-12-21T18:00:00+00:00",
                               text="https://gitlab.ozon.ru/g/p/-/merge_requests/2",
                               title="MR"))["item"]["item_id"]
    inbox.apply_rules_now(iid)
    res2 = inbox.apply_rules_now(iid)
    assert res2["queued"] == ["trigger-x"]
    from server import inbox_automation
    saved = inbox_automation.repo.get(
        "incoming", inbox_automation.repo.key("chatzone", iid, "trigger-x"), optional=True)
    assert saved and saved["status"] in ("queued", "processed")


def test_apply_rules_now_rejects_processed(client):
    from server import inbox
    iid = inbox.ingest(_letter(external_id="c@mail"))["item"]["item_id"]
    inbox.archive(iid, actor="owner")
    with pytest.raises(ValueError):
        inbox.apply_rules_now(iid)
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd assistant && .venv/bin/python -m pytest tests/test_inbox.py -k apply_rules_now -v`
Expected: FAIL — `AttributeError: ... has no attribute 'apply_rules_now'`

- [ ] **Step 3: Implement `apply_rules_now` в `assistant/server/inbox.py`**

Сигнатура выше. Тело: под `_LOCK` — `entry = get(item_id)` (нет → `LookupError`); `processing_status != "new"` или `snoozed_until` → `ValueError("элемент уже обработан")` / `ValueError("элемент отложен")`. Затем: legacy-совпавшие (`load_rules()` + `matches` + действие в `ACTIONS`), скил-совпавшие (`"groups" in r`, `action == "skill"`, источник подходит, `inbox_triggers.evaluate(r, entry)["candidates"]` непуст). Порядок: сначала `capture(entry, ignore_since=True)` (пока элемент ещё `new`), затем `_store_incoming(entry, matched_legacy)`, затем `_bump(entry, "rules_applied_forced", actor, dict(rule_ids=applied + queued))`. `skipped` — включённые правила подходящего источника без совпадения, причина «условия не совпали».

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd assistant && .venv/bin/python -m pytest tests/test_inbox.py -v`
Expected: PASS, старые тесты зелёные

- [ ] **Step 5: Commit**

```bash
git add assistant/server/inbox.py assistant/tests/test_inbox.py
git commit -m "feat(inbox): apply_rules_now — принудительный прогон правил по элементу"
```

### Task 3: Эндпоинт POST /api/inbox/{item_id}/apply-rules

**Files:**
- Modify: `assistant/server/main.py` (после `inbox_snooze`, ~строка 5660)
- Test: `assistant/tests/test_inbox.py`

**Interfaces:**
- Consumes: `inbox.apply_rules_now` из Task 2; `security_mod.require_owner_decision` (паттерн `inbox.snooze`, main.py:5646).
- Produces: HTTP-ответ `{"applied": [...], "queued": [...], "skipped": [...]}`; 404 — нет элемента, 400 — ValueError.

- [ ] **Step 1: Write the failing test**

```python
def test_apply_rules_endpoint_owner_only(client):
    from server import inbox, inbox_rules
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="noreply@ozon.ru", action="archive"))
    iid = inbox.ingest(_letter(external_id="d@mail", sender="noreply@ozon.ru"))["item"]["item_id"]
    r = client.post(f"/api/inbox/{iid}/apply-rules")
    assert r.status_code == 200
    assert r.json()["applied"]
    # агент решать за владельца не может
    r2 = client.post(f"/api/inbox/{iid}/apply-rules", headers=_agent_headers())
    assert r2.status_code in (403, 400, 404)
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd assistant && .venv/bin/python -m pytest tests/test_inbox.py::test_apply_rules_endpoint_owner_only -v`
Expected: FAIL — 404 Not Found (эндпоинта нет)

- [ ] **Step 3: Implement в `main.py` рядом с `inbox_snooze`**

Тот же паттерн: `security_mod.require_owner_decision(request, "inbox.apply_rules")`; `LookupError → HTTPException(404, ...)`, `ValueError → HTTPException(400, str(e))`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd assistant && .venv/bin/python -m pytest tests/test_inbox.py tests/test_api.py -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add assistant/server/main.py assistant/tests/test_inbox.py
git commit -m "feat(inbox): POST /api/inbox/{id}/apply-rules — только владелец"
```

### Task 4: Кнопка в UI (api.ts + InboxPage.tsx)

**Files:**
- Modify: `assistant/web/src/api.ts` (рядом с `explainInbox`, ~строка 3659)
- Modify: `assistant/web/src/components/InboxPage.tsx` (ряд кнопок `isNew`, ~строка 737)
- Test: `assistant/web/src/components/InboxPage.test.tsx`

**Interfaces:**
- Consumes: эндпоинт Task 3.
- Produces: `applyInboxRules(id: string) => Promise<{applied: string[]; queued: string[]; skipped: {id: string; reason: string}[]}>` в `api.ts`.

- [ ] **Step 1: Write the failing test** (по образцу существующих тестов кнопок в `InboxPage.test.tsx`): для элемента `processing_status: "new"` рендерится кнопка с текстом «Обработать по правилам»; клик вызывает POST на `/api/inbox/<id>/apply-rules` и после успеха вызывает перезагрузку списка.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd assistant/web && npx vitest run src/components/InboxPage.test.tsx`
Expected: FAIL — кнопка не найдена

- [ ] **Step 3: Implement**

- `api.ts`: `export const applyInboxRules = (id: string) => ownerPost<...>("/api/inbox/" + encodeURIComponent(id) + "/apply-rules", {});`
- `InboxPage.tsx`: обработчик по образцу `doAction` (`setBusy`/`setError`/`setNotice`, затем `reload()`), кнопка в блоке `isNew` рядом с «Создать задачу»:

```tsx
<button onClick={() => void applyRules(it)} className={BTN_PLAIN}
  title="Прогнать правила срабатывания по этому сообщению">Обработать по правилам</button>
```

`ok`-текст: `Применено правил: N, скилов в очереди: M` (N/M из ответа).

- [ ] **Step 4: Run test to verify it passes**

Run: `cd assistant/web && npx vitest run src/components/InboxPage.test.tsx`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add assistant/web/src/api.ts assistant/web/src/components/InboxPage.tsx assistant/web/src/components/InboxPage.test.tsx
git commit -m "feat(web): кнопка «Обработать по правилам» в карточке элемента инбокса"
```

---

## Финальная верификация

- [ ] `cd assistant && .venv/bin/python -m pytest tests/test_inbox.py tests/test_inbox_automation.py tests/test_inbox_collector.py tests/test_api.py -v` — все зелёные.
- [ ] `cd assistant/web && npx vitest run` — зелёные.
- [ ] Ручная проверка: поднять сервер, открыть элемент `inb-07b9d247b1`, нажать кнопку, убедиться что скил-событие попало в очередь (state/atomloom incoming) и в истории элемента появилась запись `rules_applied_forced`.
